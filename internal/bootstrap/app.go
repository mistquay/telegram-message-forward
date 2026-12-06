// Package bootstrap 装配各层依赖并启动应用。
package bootstrap

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"telegram-message-forward/internal/api"
	"telegram-message-forward/internal/api/handler"
	appaccount "telegram-message-forward/internal/app/account"
	appaidigest "telegram-message-forward/internal/app/aidigest"
	apptoken "telegram-message-forward/internal/app/apitoken"
	appauth "telegram-message-forward/internal/app/auth"
	appbackup "telegram-message-forward/internal/app/backup"
	appchatarchive "telegram-message-forward/internal/app/chatarchive"
	appdashboard "telegram-message-forward/internal/app/dashboard"
	appdelivery "telegram-message-forward/internal/app/delivery"
	appfilter "telegram-message-forward/internal/app/filter"
	appflow "telegram-message-forward/internal/app/flow"
	apphealth "telegram-message-forward/internal/app/health"
	appingest "telegram-message-forward/internal/app/ingest"
	appmessage "telegram-message-forward/internal/app/message"
	appsettings "telegram-message-forward/internal/app/settings"
	appsink "telegram-message-forward/internal/app/sink"
	appsource "telegram-message-forward/internal/app/source"
	apptelegramconfig "telegram-message-forward/internal/app/telegramconfig"
	apptelegramlogin "telegram-message-forward/internal/app/telegramlogin"
	apptemplate "telegram-message-forward/internal/app/template"
	"telegram-message-forward/internal/config"
	"telegram-message-forward/internal/dispatch"
	domainaccount "telegram-message-forward/internal/domain/account"
	"telegram-message-forward/internal/flowengine"
	"telegram-message-forward/internal/infra/clock"
	"telegram-message-forward/internal/infra/crypto"
	"telegram-message-forward/internal/infra/logger"
	"telegram-message-forward/internal/infra/mediastore"
	infratelegram "telegram-message-forward/internal/infra/telegram"
	pluginsource "telegram-message-forward/internal/plugin/source"
	rsssource "telegram-message-forward/internal/plugin/source/rss"
	tgsource "telegram-message-forward/internal/plugin/source/telegram"
	webhooksource "telegram-message-forward/internal/plugin/source/webhook"
	"telegram-message-forward/internal/security"
	"telegram-message-forward/internal/storage"
	storagemigrate "telegram-message-forward/internal/storage/migrate"
	"telegram-message-forward/internal/storage/repository"
	tmpl "telegram-message-forward/internal/template"

	// 通过 blank import 触发内置 Sink 插件的编译期注册。
	_ "telegram-message-forward/internal/plugin/sink/bark"
	_ "telegram-message-forward/internal/plugin/sink/dingtalk"
	_ "telegram-message-forward/internal/plugin/sink/email"
	_ "telegram-message-forward/internal/plugin/sink/feishu"
	_ "telegram-message-forward/internal/plugin/sink/gotify"
	_ "telegram-message-forward/internal/plugin/sink/ntfy"
	_ "telegram-message-forward/internal/plugin/sink/webhook"
	_ "telegram-message-forward/internal/plugin/sink/wecom"
)

// App 持有已装配的运行时依赖。
type App struct {
	cfg         *config.Config
	log         *slog.Logger
	server      *http.Server
	workers     []*dispatch.Worker
	srcManager  *appsource.Manager
	tgLogin     *apptelegramlogin.Service
	auth        *appauth.Service
	aiSched     *appaidigest.Scheduler
	mediaStore  *mediastore.Manager
	settingsSvc *appsettings.Service
	chatArchive *appchatarchive.Service
	db          *sql.DB
	runtimeLock *storage.RuntimeLock
	lockHealthy *atomic.Bool
	deps        *Deps
}

// Deps 汇总各层已装配的依赖，供 API、CLI 等复用。
type Deps struct {
	Cipher *crypto.Cipher
	Clock  clock.Clock

	Accounts     *repository.AccountRepository
	Sources      *repository.SourceRepository
	Sinks        *repository.SinkRepository
	Templates    *repository.TemplateRepository
	Flows        *repository.FlowRepository
	Messages     *repository.MessageRepository
	Deliveries   *repository.DeliveryRepository
	APITokens    *repository.APITokenRepository
	Admins       *repository.AdminRepository
	TelegramApps *repository.TelegramAppRepository
	Proxies      *repository.ProxyConfigRepository

	FlowEngine *flowengine.Engine
	Renderer   *tmpl.Renderer
	Queue      *dispatch.Queue
	Ingest     *appingest.Service
	Delivery   *appdelivery.Service
	AIDigest   *appaidigest.Service
}

// Build 根据配置装配 App。
func Build(cfg *config.Config) (*App, error) {
	log := logger.New(cfg.Log.Level, cfg.Log.Format)

	cipher, err := crypto.NewCipher([]byte(cfg.Security.EncryptionKey))
	if err != nil {
		return nil, fmt.Errorf("初始化加密失败: %w", err)
	}

	db, err := storage.Open(cfg.Database)
	if err != nil {
		return nil, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("获取底层数据库连接失败: %w", err)
	}
	// 装配失败时释放连接池：启动失败后会定时重试，不能每次泄漏一组连接。
	built := false
	defer func() {
		if !built {
			_ = sqlDB.Close()
		}
	}()

	// 先取得单实例锁再迁移：避免两个实例同时执行迁移，也避免新版本在旧实例运行时改动 schema。
	runtimeLock, acquired, err := storage.TryAcquireRuntimeLock(context.Background(), sqlDB)
	if err != nil {
		return nil, err
	}
	if !acquired {
		return nil, errors.New("已有另一个服务实例连接当前数据库，拒绝启动以保护 Telegram session")
	}
	defer func() {
		if !built {
			_ = runtimeLock.Release()
		}
	}()

	if cfg.Database.AutoMigrate {
		if err := storagemigrate.Run(context.Background(), sqlDB, "up"); err != nil {
			return nil, fmt.Errorf("自动迁移失败: %w", err)
		}
		log.Info("数据库自动迁移完成")
	}

	clk := clock.System{}

	// 仓储装配。
	accounts := repository.NewAccountRepository(db, cipher)
	sources := repository.NewSourceRepository(db)
	sinks := repository.NewSinkRepository(db, cipher)
	templates := repository.NewTemplateRepository(db)
	filters := repository.NewFilterRepository(db)
	flows := repository.NewFlowRepository(db)
	messages := repository.NewMessageRepository(db)
	decisions := repository.NewDecisionRepository(db)
	deliveries := repository.NewDeliveryRepository(db)
	peers := repository.NewTelegramPeerRepository(db)
	apiTokens := repository.NewAPITokenRepository(db)
	admins := repository.NewAdminRepository(db)
	telegramApps := repository.NewTelegramAppRepository(db, cipher)
	proxies := repository.NewProxyConfigRepository(db, cipher)
	loginFlows := repository.NewTelegramLoginFlowRepository(db, cipher)
	aiDigests := repository.NewAIDigestRepository(db)
	backups := repository.NewBackupRepository(db, cipher)
	chatArchives := repository.NewChatArchiveRepository(db)
	chatArchiveMessages := repository.NewChatArchiveMessageRepository(db)
	chatExportJobs := repository.NewChatExportJobRepository(db)

	// Flow 引擎、渲染器、投递队列。
	flowEngine := flowengine.NewEngine(flowengine.WithFilterResolver(filters))
	renderer := tmpl.NewRenderer()
	deliveryNotifier := dispatch.NewNotifier()
	queue := dispatch.NewQueue(deliveries, cfg.Dispatch.MaxAttempts, deliveryNotifier).UseSinks(sinks)

	// 媒体存储：设置服务提供生效配置（页面保存的设置优先，配置文件作默认），
	// Manager 支持设置保存后热重载，无需重启。
	settingsRepo := repository.NewSettingRepository(db, cipher)
	settingsSvc := appsettings.NewService(settingsRepo, cfg.Media)
	settingsSvc.SetArchiveStore(appsettings.RepoArchiveStore{
		Deliveries: deliveries,
		Messages:   messages,
	})
	settingsSvc.SetDecisionsCleaner(decisions.DeleteBefore)
	mediaStore := mediastore.NewManager()
	mediaSignKey := []byte(cfg.Security.EncryptionKey)
	// Telegram 下载策略随媒体设置一起热更新：reloadMedia 时刷新，插件通过闭包读取。
	var downloadPolicy atomic.Pointer[tgsource.DownloadPolicy]
	reloadMedia := func(ms appsettings.MediaSettings, s3Secret string) error {
		policy := downloadPolicyFrom(ms)
		downloadPolicy.Store(&policy)
		local := mediastore.NewLocal(ms.Dir, ms.PublicBaseURL, mediaSignKey, ms.URLTTL())
		var store mediastore.Store = local
		if ms.S3.Enabled {
			s3Store, err := mediastore.NewS3(mediaS3Options(ms, s3Secret), local)
			if err != nil {
				return fmt.Errorf("初始化 S3 媒体存储失败: %w", err)
			}
			store = s3Store
		}
		mediaStore.Swap(store, local, ms.Retention())
		return nil
	}
	settingsSvc.SetMediaReloader(reloadMedia)
	settingsSvc.SetMediaTester(func(ctx context.Context, ms appsettings.MediaSettings, s3Secret string) error {
		return mediastore.TestS3(ctx, mediaS3Options(ms, s3Secret))
	})
	settingsSvc.SetMediaCleaner(func(ctx context.Context, retention time.Duration, in appsettings.MediaCleanupInput) (appsettings.MediaCleanupResult, error) {
		result, err := mediaStore.CleanupDetailed(ctx, retention, in.DeleteLocal, in.DeleteRemote)
		if errors.Is(err, mediastore.ErrCleanupInProgress) {
			err = appsettings.ErrCleanupInProgress
		}
		return appsettings.MediaCleanupResult{
			DeletedLocalFiles:    result.DeletedLocalFiles,
			DeletedRemoteObjects: result.DeletedRemoteObjects,
		}, err
	})
	initialMedia, initialS3Secret, _, err := settingsSvc.EffectiveMedia(context.Background())
	if err != nil {
		return nil, fmt.Errorf("加载媒体设置失败: %w", err)
	}
	if err := reloadMedia(initialMedia, initialS3Secret); err != nil {
		// 数据库里存了无效的 S3 配置时不阻止启动，退回本地存储，用户可在页面修复。
		log.Error("媒体存储初始化失败，暂时退回本地存储", "err", err)
		local := mediastore.NewLocal(initialMedia.Dir, initialMedia.PublicBaseURL, mediaSignKey, initialMedia.URLTTL())
		mediaStore.Swap(local, local, initialMedia.Retention())
	}

	ingestSvc := appingest.NewService(messages, flows, flowEngine, queue, clk, log).
		UseMediaStore(mediaStore).
		UseDecisions(decisions).
		UseProcessingTransaction(repository.NewProcessingTransaction(db)).
		UseSourceCursor(sources).
		UseReconcile(decisions)
	deliverySvc := appdelivery.NewService(deliveries, appdelivery.DisplayDeps{
		Messages:  messages,
		Sources:   sources,
		Sinks:     sinks,
		Flows:     flows,
		Templates: templates,
	})
	messageSvc := appmessage.NewService(messages).UseDecisions(decisions)
	backupSvc := appbackup.NewService(backups)
	aiDigestSvc := appaidigest.NewService(appaidigest.Deps{
		Repo:     aiDigests,
		Settings: settingsRepo,
		Messages: messages,
		Sources:  sources,
		Sinks:    sinks,
		Tasks:    deliveries,
		Filters:  filters,
		Clock:    clk,
		Logger:   log,
		Wake:     deliveryNotifier.Notify,
		Media:    mediaStore,
	})
	settingsSvc.SetAIRunsCleaner(func(ctx context.Context, retentionDays int) (int64, error) {
		deleted, err := aiDigestSvc.CleanupRuns(ctx, retentionDays)
		if errors.Is(err, appaidigest.ErrCleanupInProgress) {
			err = appsettings.ErrCleanupInProgress
		}
		return deleted, err
	})
	aiScheduler := appaidigest.NewScheduler(aiDigestSvc, log)
	aiScheduler.SetRetentionDaysFunc(func(ctx context.Context) int {
		dr, _, err := settingsSvc.GetDataRetention(ctx)
		if err != nil {
			return appsettings.DefaultAIRunsRetentionDays
		}
		return dr.AIRunsRetentionDays
	})

	// Telegram Source 插件（deps 注入，避免 plugin 直连存储层）。
	tgPlugin := tgsource.NewPlugin(tgsource.Deps{
		Peers: peers,
		Log:   log,
		DownloadPolicy: func() tgsource.DownloadPolicy {
			if p := downloadPolicy.Load(); p != nil {
				return *p
			}
			return tgsource.DownloadPolicy{}
		},
		LoadSession: func(ctx context.Context, accountID int64) ([]byte, error) {
			acc, err := accounts.GetByID(ctx, accountID)
			if err != nil {
				return nil, err
			}
			return acc.Session, nil
		},
		SaveSession: func(ctx context.Context, accountID int64, sess []byte) error {
			acc, err := accounts.GetByID(ctx, accountID)
			if err != nil {
				return err
			}
			acc.Session = sess
			acc.Status = domainaccount.StatusActive
			return accounts.Update(ctx, acc)
		},
	})
	pluginsource.Register("telegram", func() (pluginsource.Plugin, error) { return tgPlugin, nil })
	rssPlugin := rsssource.New()
	webhookPlugin := webhooksource.New()
	srcManager := appsource.NewManager(accounts, sources, tgPlugin, ingestSvc, log)
	srcManager.RegisterPlugin("rss", rssPlugin)
	srcManager.RegisterPlugin("webhook", webhookPlugin)

	// worker 装配。
	workerCount := cfg.Dispatch.WorkerCount
	if workerCount <= 0 {
		workerCount = 1
	}
	workers := make([]*dispatch.Worker, 0, workerCount)
	// worker id 带进程级随机后缀：任务租约按 locked_by 校验，重启后旧进程遗留的领取记录不会被误认。
	runSuffix := strconv.FormatInt(time.Now().UnixNano()%1_000_000_000, 36)
	for i := 0; i < workerCount; i++ {
		id := fmt.Sprintf("worker-%d-%s", i+1, runSuffix)
		workers = append(workers, dispatch.NewWorker(
			id, cfg.Dispatch, deliveries, sinks, templates, messages, renderer, clk, log, deliveryNotifier,
		).UseMediaStore(mediaStore))
	}

	validator := security.TokenValidator{
		Lookup: func(hash string) (bool, error) {
			now := time.Now()
			sess, user, err := admins.GetActiveSessionByHash(context.Background(), hash, now)
			if err != nil {
				return false, err
			}
			if sess != nil && user != nil {
				if sess.NeedsTouch(now) {
					_ = admins.TouchSession(context.Background(), sess.ID, now)
				}
				return true, nil
			}
			return apiTokens.ExistsActiveHash(context.Background(), hash)
		},
	}

	// 应用服务装配。
	accountSvc := appaccount.NewService(accounts, telegramApps, proxies)
	sinkSvc := appsink.NewService(sinks, deliveries)
	templateSvc := apptemplate.NewService(templates)
	flowSvc := appflow.NewService(flows, flowEngine, appflow.ValidatorDeps{Sources: sources, Sinks: sinks, Templates: templates, Filters: filters, Messages: messages, Tasks: deliveries})
	filterSvc := appfilter.NewService(filters).UseDiagnostics(appfilter.DiagnosticsDeps{Messages: messages, Queries: messages, Decisions: decisions})
	sourceSvc := appsource.NewService(sources, accounts, tgPlugin, srcManager)
	// 聊天归档是独立旁路：不接 ingest、不进 Flow、不产生投递任务。
	chatArchiveSvc := appchatarchive.NewService(
		chatArchives, chatArchiveMessages, chatExportJobs,
		accounts, peers, tgPlugin, clk, log,
	).UseMediaStore(mediaStore)
	sourceSvc.RegisterPlugin("rss", rssPlugin)
	sourceSvc.RegisterPlugin("webhook", webhookPlugin)
	tokenSvc := apptoken.NewService(apiTokens)
	authSvc := appauth.NewService(admins, apiTokens, tokenSvc, cfg.Security.AuthEnabled).
		UseSetupCode(cfg.Security.SetupCode)
	tgConfigSvc := apptelegramconfig.NewService(telegramApps, proxies)
	tgLoginRunner := infratelegram.LoginFlowService{}
	tgQRRunner := infratelegram.NewQRSessionManager()
	tgLoginSvc := apptelegramlogin.NewService(accounts, loginFlows, tgLoginRunner, tgQRRunner, clk, log).
		UseConnectionController(srcManager)

	lockHealthy := &atomic.Bool{}
	lockHealthy.Store(true)
	healthSvc := apphealth.NewService(apphealth.Deps{
		DB:       sqlDB,
		Queue:    deliveries,
		LockHeld: lockHealthy.Load,
		RunnerStatuses: func() []string {
			statuses := sourceSvc.RuntimeStatusBySource()
			out := make([]string, 0, len(statuses))
			for _, st := range statuses {
				out = append(out, st.Status)
			}
			return out
		},
	})

	dashboardSvc := appdashboard.NewService(appdashboard.Deps{
		Deliveries:   appdashboard.DeliveryRepoStats{Repo: deliveries},
		Accounts:     accounts,
		Sources:      sources,
		Sinks:        sinks,
		Flows:        flows,
		TelegramApps: telegramApps,
		Runners: func() []appdashboard.RunnerHealth {
			statuses := tgPlugin.RunnerStatuses()
			out := make([]appdashboard.RunnerHealth, 0, len(statuses))
			for _, st := range statuses {
				out = append(out, appdashboard.RunnerHealth{
					AccountID: st.AccountID, Status: st.Status,
					LastError: st.LastError, SourceCount: len(st.SourceIDs),
				})
			}
			return out
		},
		AI: appdashboard.AIDigestStats{Svc: aiDigestSvc},
		MediaURL: func(ctx context.Context) (bool, error) {
			ms, _, _, err := settingsSvc.EffectiveMedia(ctx)
			if err != nil {
				return false, err
			}
			if strings.TrimSpace(ms.PublicBaseURL) != "" {
				return true, nil
			}
			if ms.S3.Enabled && strings.TrimSpace(ms.S3.PublicBaseURL) != "" {
				return true, nil
			}
			return false, nil
		},
	})

	router := api.NewRouter(api.Deps{
		Logger:         log,
		TokenValidator: validator,
		AuthEnabled:    cfg.Security.AuthEnabled,
		WebDir:         cfg.Server.WebDir,
		TrustedProxies: cfg.Server.TrustedProxies,
		Health:         handler.NewHealthHandler(healthSvc),
		Auth:           handler.NewAuthHandler(authSvc),
		Account:        handler.NewAccountHandler(accountSvc),
		AccountLogin:   handler.NewAccountLoginHandler(tgLoginSvc),
		Sink:           handler.NewSinkHandler(sinkSvc),
		Source:         handler.NewSourceHandler(sourceSvc),
		Template:       handler.NewTemplateHandler(templateSvc),
		Flow:           handler.NewFlowHandler(flowSvc),
		Filter:         handler.NewFilterHandler(filterSvc),
		Delivery:       handler.NewDeliveryHandler(deliverySvc),
		Message:        handler.NewMessageHandler(messageSvc),
		AIDigest:       handler.NewAIDigestHandler(aiDigestSvc),
		Token:          handler.NewTokenHandler(tokenSvc),
		TelegramConfig: handler.NewTelegramConfigHandler(tgConfigSvc),
		Settings:       handler.NewSettingsHandler(settingsSvc),
		Backup:         handler.NewBackupHandler(backupSvc),
		Dashboard:      handler.NewDashboardHandler(dashboardSvc),
		ChatArchive:    handler.NewChatArchiveHandler(chatArchiveSvc),
		Media:          handler.NewMediaHandler(mediaStore),
	})

	server := &http.Server{
		Addr:              cfg.Server.Addr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	deps := &Deps{
		Cipher:       cipher,
		Clock:        clk,
		Accounts:     accounts,
		Sources:      sources,
		Sinks:        sinks,
		Templates:    templates,
		Flows:        flows,
		Messages:     messages,
		Deliveries:   deliveries,
		APITokens:    apiTokens,
		Admins:       admins,
		TelegramApps: telegramApps,
		Proxies:      proxies,
		FlowEngine:   flowEngine,
		Renderer:     renderer,
		Queue:        queue,
		Ingest:       ingestSvc,
		Delivery:     deliverySvc,
		AIDigest:     aiDigestSvc,
	}

	built = true
	return &App{
		cfg: cfg, log: log, server: server, workers: workers, runtimeLock: runtimeLock, lockHealthy: lockHealthy,
		srcManager: srcManager, tgLogin: tgLoginSvc, auth: authSvc, aiSched: aiScheduler,
		mediaStore: mediaStore, settingsSvc: settingsSvc, chatArchive: chatArchiveSvc,
		db: sqlDB, deps: deps,
	}, nil
}

// announceSetupCode 在尚无管理员时通过启动日志告知一次性初始化码。
// 初始化码只用于创建首个管理员，创建成功后立即失效，重启会重新生成。
func (a *App) announceSetupCode(ctx context.Context) {
	if a.auth == nil {
		return
	}
	code, needed, generated, err := a.auth.EnsureSetupCode(ctx)
	switch {
	case err != nil:
		a.log.Error("准备首次初始化码失败", "err", err)
	case !needed:
		return
	case generated:
		a.log.Warn("尚未创建管理员：请在管理后台输入首次初始化码完成初始化（仅本次进程有效，初始化后失效）", "setup_code", code)
	default:
		a.log.Warn("尚未创建管理员：请使用安装向导中的初始化码（或部署配置中的 security.setup_code）完成初始化")
	}
}

// Handler 返回已装配的 HTTP handler，供集成测试使用。
func (a *App) Handler() http.Handler {
	return a.server.Handler
}

// Deps 返回已装配的依赖，供集成测试使用。
func (a *App) Dependencies() *Deps {
	return a.deps
}

// downloadPolicyFrom 把媒体设置的下载策略段转换为 Telegram 插件的下载策略（MB → 字节）。
func downloadPolicyFrom(ms appsettings.MediaSettings) tgsource.DownloadPolicy {
	toBytes := func(mb float64) int64 {
		if mb <= 0 {
			return 0
		}
		return int64(mb * 1024 * 1024)
	}
	return tgsource.DownloadPolicy{
		ImageMaxBytes: toBytes(ms.Download.ImageMaxMB),
		FileMaxBytes:  toBytes(ms.Download.FileMaxMB),
		FileTypes:     ms.Download.FileTypes,
	}
}

// mediaS3Options 把媒体设置转换为 mediastore 的 S3 连接参数。
func mediaS3Options(ms appsettings.MediaSettings, s3Secret string) mediastore.S3Options {
	return mediastore.S3Options{
		Endpoint:      ms.S3.Endpoint,
		Region:        ms.S3.Region,
		Bucket:        ms.S3.Bucket,
		AccessKey:     ms.S3.AccessKey,
		SecretKey:     s3Secret,
		UseSSL:        ms.S3.UseSSL,
		KeyPrefix:     ms.S3.KeyPrefix,
		PublicBaseURL: ms.S3.PublicBaseURL,
		URLTTL:        ms.URLTTL(),
		AutoCleanup:   ms.S3.AutoCleanup,
	}
}

// runMediaCleanup 启动时先清理一次超过保留期的媒体，之后每小时清理一次。
// 保留期从设置热读取；<=0 时跳过（页面可随时开关，无需重启）。
func (a *App) runMediaCleanup(ctx context.Context) {
	cleanup := func() {
		retention := a.mediaStore.Retention()
		if retention <= 0 {
			return
		}
		removed, err := a.mediaStore.Cleanup(ctx, retention)
		if err != nil {
			a.log.Warn("清理媒体缓存失败", "err", err)
		}
		if removed > 0 {
			a.log.Info("已清理过期媒体文件", "count", removed)
		}
	}
	cleanup()

	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cleanup()
		}
	}
}

// runDataArchiveCleanup 启动时与每小时按保留天数分批清理消息与终态投递任务。
// 保留策略热读取；0 表示不清理。
func (a *App) runDataArchiveCleanup(ctx context.Context) {
	if a.settingsSvc == nil {
		return
	}
	cleanup := func() {
		res, err := a.settingsSvc.RunArchiveCleanup(ctx)
		if err != nil {
			a.log.Warn("归档清理失败", "err", err)
			return
		}
		if res.DeletedMessages > 0 || res.DeletedDeliveryTasks > 0 || res.DeletedDecisions > 0 {
			a.log.Info("已清理过期消息与投递记录",
				"messages", res.DeletedMessages,
				"delivery_tasks", res.DeletedDeliveryTasks,
				"decisions", res.DeletedDecisions,
			)
		}
	}
	cleanup()

	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cleanup()
		}
	}
}

// Run 启动投递 worker 与 HTTP 服务，阻塞直到 ctx 取消后优雅关闭。
func (a *App) Run(parent context.Context) error {
	ctx, cancel := context.WithCancelCause(parent)
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		a.watchRuntimeLock(ctx, cancel)
	}()
	defer func() {
		cancel(nil)
		<-watchDone
		a.Close()
	}()

	a.announceSetupCode(ctx)

	// 已持有单实例锁，所有 processing 任务都是上次运行遗留的：立即回收，无需等待可见性超时。
	if n, err := a.deps.Deliveries.RecoverStale(ctx, time.Now().Add(time.Minute)); err != nil {
		a.log.Error("回收上次运行遗留的投递任务失败", "err", err)
	} else if n > 0 {
		a.log.Warn("已回收上次运行中断的投递任务", "count", n)
	}

	var wg sync.WaitGroup
	for _, w := range a.workers {
		wg.Add(1)
		go func(worker *dispatch.Worker) {
			defer wg.Done()
			worker.Run(ctx)
		}(w)
	}
	a.log.Info("投递 worker 已启动", "count", len(a.workers))

	// 清理服务重启前遗留的过期登录 flow。
	if err := a.tgLogin.RecoverStale(ctx); err != nil {
		a.log.Error("清理过期登录 flow 失败", "err", err)
	}

	// 回收上次残留的归档任务：进程已退出，任务不可能还在跑。
	// 只标失败并保留断点，不自动续跑（避免在用户不知情时打 Telegram 接口）。
	if a.chatArchive != nil {
		if err := a.chatArchive.RecoverActive(ctx); err != nil {
			a.log.Error("回收残留聊天归档任务失败", "err", err)
		}
	}

	// 启动已启用且账号可用的监听源。
	if err := a.srcManager.StartAll(ctx); err != nil {
		a.log.Error("启动监听源失败", "err", err)
	}

	// 定期补处理近期处理失败或中断的消息。
	wg.Add(1)
	go func() {
		defer wg.Done()
		a.deps.Ingest.RunReconcile(ctx)
	}()

	// 异常退出的账号监听按退避自动重启。
	wg.Add(1)
	go func() {
		defer wg.Done()
		a.srcManager.Supervise(ctx)
	}()

	// 按保留期定时清理本地媒体缓存（保留期在设置里动态调整）。
	wg.Add(1)
	go func() {
		defer wg.Done()
		a.runMediaCleanup(ctx)
	}()

	// 按保留天数分批清理消息与终态投递任务（设置页热生效）。
	wg.Add(1)
	go func() {
		defer wg.Done()
		a.runDataArchiveCleanup(ctx)
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		a.aiSched.Run(ctx)
	}()

	errCh := make(chan error, 1)
	go func() {
		a.log.Info("HTTP 服务启动", "addr", a.cfg.Server.Addr)
		if err := a.server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		cause := context.Cause(ctx)
		if errors.Is(cause, errRuntimeLockLost) {
			a.log.Error("运行时单实例锁已丢失，停止服务以避免多实例同时运行", "err", cause)
		} else {
			a.log.Info("收到关闭信号，正在优雅关闭")
		}
		a.srcManager.StopAll(context.Background())
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err := a.server.Shutdown(shutdownCtx)
		wg.Wait() // 等待 worker 收到 ctx 取消后退出
		if errors.Is(cause, errRuntimeLockLost) {
			return cause
		}
		return err
	}
}

// Close 释放运行时单实例锁。Run 退出时自动调用；只 Build 不 Run 的调用方需自行调用。
func (a *App) Close() {
	if a.runtimeLock == nil {
		return
	}
	if err := a.runtimeLock.Release(); err != nil {
		a.log.Warn("释放运行时单实例锁失败", "err", err)
	}
	a.runtimeLock = nil
}

var errRuntimeLockLost = errors.New("运行时单实例锁丢失")

const (
	runtimeLockCheckInterval = 15 * time.Second
	// runtimeLockMaxFailures 是连续无法确认持锁的最大次数（约 2 分钟），超过后停止服务。
	runtimeLockMaxFailures = 8
)

// watchRuntimeLock 定期确认单实例锁仍由本进程持有。
//
// 持锁连接断开时数据库会自动释放 advisory lock，此时尝试在新连接上重新获取；
// 锁已被其他实例取得则立即停止服务；数据库暂时不可达时容忍有限次数的失败。
func (a *App) watchRuntimeLock(ctx context.Context, stop context.CancelCauseFunc) {
	ticker := time.NewTicker(runtimeLockCheckInterval)
	defer ticker.Stop()
	failures := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		held, err := a.runtimeLock.Held(checkCtx)
		cancel()
		if err == nil && held {
			failures = 0
			a.lockHealthy.Store(true)
			continue
		}
		a.lockHealthy.Store(false)
		a.log.Warn("单实例锁连接异常，尝试重新获取", "err", err)
		_ = a.runtimeLock.Release()
		lock, acquired, lockErr := storage.TryAcquireRuntimeLock(ctx, a.db)
		switch {
		case lockErr == nil && acquired:
			a.runtimeLock = lock
			failures = 0
			a.lockHealthy.Store(true)
			a.log.Info("已重新获取运行时单实例锁")
		case lockErr == nil && !acquired:
			stop(fmt.Errorf("%w：已被其他实例持有", errRuntimeLockLost))
			return
		default:
			failures++
			if failures >= runtimeLockMaxFailures {
				stop(fmt.Errorf("%w：连续 %d 次无法确认: %v", errRuntimeLockLost, failures, lockErr))
				return
			}
		}
	}
}
