package bootstrap

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"

	"telegram-message-forward/internal/api"
	"telegram-message-forward/internal/api/handler"
	appsetup "telegram-message-forward/internal/app/setup"
	"telegram-message-forward/internal/config"
	"telegram-message-forward/internal/infra/crypto"
	"telegram-message-forward/internal/storage"
)

// SetupOptions 是安装模式的启动参数。
type SetupOptions struct {
	Addr       string
	WebDir     string
	ConfigPath string
	SetupCode  string
	// Config 是当前已加载的配置（可能只有环境变量部分）。
	Config *config.Config
	// NeedsSetup=false 表示配置已就绪，只是服务启动失败，安装页仅展示状态。
	NeedsSetup bool
	Logger     *slog.Logger
}

// SetupServer 是安装模式下的轻量 HTTP 服务，与正式服务监听同一端口、二者不会同时运行。
type SetupServer struct {
	svc    *appsetup.Service
	server *http.Server
	done   chan struct{}
	log    *slog.Logger
}

// StartSetupServer 启动安装模式 HTTP 服务。监听失败会立即返回错误。
func StartSetupServer(opts SetupOptions) (*SetupServer, error) {
	cfg := opts.Config
	svc := appsetup.NewService(appsetup.Options{
		SetupCode:  opts.SetupCode,
		ConfigPath: opts.ConfigPath,
		DSN:        cfg.Database.DSN,
		DSNSource:  valueSource(config.EnvDatabaseDSN, config.UsableDSN(cfg.Database.DSN)),
		Key:        cfg.Security.EncryptionKey,
		KeySource:  valueSource(config.EnvEncryptionKey, config.ValidEncryptionKey(cfg.Security.EncryptionKey)),
		NeedsSetup: opts.NeedsSetup,
		Inspect:    inspectDatabase,
		Write:      config.WriteGenerated,
		NewKey:     config.NewEncryptionKey,
	})

	router := api.NewSetupRouter(api.SetupDeps{
		Logger: opts.Logger,
		WebDir: opts.WebDir,
		Setup:  handler.NewSetupHandler(svc),
	})
	ln, err := net.Listen("tcp", opts.Addr)
	if err != nil {
		return nil, err
	}
	s := &SetupServer{
		svc:    svc,
		server: &http.Server{Handler: router, ReadHeaderTimeout: 10 * time.Second},
		done:   make(chan struct{}),
		log:    opts.Logger,
	}
	go func() {
		defer close(s.done)
		if err := s.server.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.log.Error("安装向导服务异常退出", "err", err)
		}
	}()
	return s, nil
}

// Configured 在向导写入配置文件后关闭。
func (s *SetupServer) Configured() <-chan struct{} { return s.svc.Configured() }

// MarkStarting / MarkStartFailed 更新页面展示的启动阶段。
func (s *SetupServer) MarkStarting()    { s.svc.MarkStarting() }
func (s *SetupServer) MarkStartFailed() { s.svc.MarkStartFailed() }

// Stop 优雅关闭：等待进行中的请求（包括刚提交配置的响应）写完。
func (s *SetupServer) Stop() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = s.server.Shutdown(ctx)
	<-s.done
}

// valueSource 判断配置项来源：环境变量优先，其次配置文件，否则未提供。
func valueSource(envName string, usable bool) string {
	switch {
	case !usable:
		return appsetup.SourceNone
	case config.EnvProvided(envName):
		return appsetup.SourceEnv
	default:
		return appsetup.SourceFile
	}
}

// inspectDatabase 适配 storage 探测与加密校验。
func inspectDatabase(ctx context.Context, dsn, key string) (appsetup.Inspection, error) {
	var decrypt func([]byte) error
	if key != "" {
		cipher, err := crypto.NewCipher([]byte(key))
		if err != nil {
			return appsetup.Inspection{}, appsetup.ErrInvalidKey
		}
		decrypt = func(b []byte) error {
			_, err := cipher.Decrypt(b)
			return err
		}
	}
	res, err := storage.InspectDatabase(ctx, dsn, decrypt)
	if errors.Is(err, storage.ErrEncryptionKeyMismatch) {
		return appsetup.Inspection{}, appsetup.ErrKeyMismatch
	}
	if err != nil {
		return appsetup.Inspection{}, err
	}
	return appsetup.Inspection{Initialized: res.Initialized, HasCiphertext: res.HasCiphertext, KeyVerified: res.KeyVerified}, nil
}
