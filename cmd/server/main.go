// Command server 是 HTTP 服务进程入口。
//
// 零配置启动：找不到可用的数据库配置时进入安装模式，在网页上填写数据库连接后
// 自动生成配置文件（含加密密钥）并切换到正式服务。环境变量 TMF_* 优先于配置文件。
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	appauth "telegram-message-forward/internal/app/auth"
	"telegram-message-forward/internal/bootstrap"
	"telegram-message-forward/internal/config"
	"telegram-message-forward/internal/infra/logger"
)

// startRetryInterval 是启动失败（如数据库暂不可用、旧实例仍占用运行锁）后的重试间隔。
const startRetryInterval = 15 * time.Second

func main() {
	configPath := flag.String("config", "", "配置文件路径；默认依次查找 configs/config.yaml、config.yaml、data/config.yaml")
	initConfigPath := flag.String("init-config", "", "初始化配置文件后退出；如果文件已存在则只检查是否可启动")
	flag.Parse()

	if *initConfigPath != "" {
		initConfig(*initConfigPath)
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, *configPath); err != nil {
		log.Fatalf("服务异常退出: %v", err)
	}
}

func initConfig(path string) {
	created, err := config.EnsureFile(path)
	if err != nil {
		log.Fatalf("初始化配置失败: %v", err)
	}
	if created {
		log.Printf("已生成配置文件: %s", path)
	}
	if err := config.ValidateFileReady(path); err != nil {
		log.Printf("配置未就绪: %v。请编辑 %s 后重新启动。", err, path)
		os.Exit(2)
	}
	log.Printf("配置已就绪: %s", path)
}

func run(ctx context.Context, explicitPath string) error {
	path, exists, err := config.ResolvePath(explicitPath)
	if err != nil {
		return err
	}
	cfg, err := config.LoadResolved(path, exists)
	if err != nil {
		return err
	}
	if err := checkEnvValues(cfg); err != nil {
		return err
	}
	log := logger.New(cfg.Log.Level, cfg.Log.Format)

	var setup *bootstrap.SetupServer
	defer func() {
		if setup != nil {
			setup.Stop()
		}
	}()
	startSetup := func(needsSetup bool) error {
		// 只有需要填写配置时才准备初始化码；仅展示启动状态时不接受任何提交。
		if needsSetup && cfg.Security.SetupCode == "" {
			code, err := appauth.NewSetupCode()
			if err != nil {
				return err
			}
			cfg.Security.SetupCode = code
		}
		setup, err = bootstrap.StartSetupServer(bootstrap.SetupOptions{
			Addr:       cfg.Server.Addr,
			WebDir:     cfg.Server.WebDir,
			ConfigPath: path,
			SetupCode:  cfg.Security.SetupCode,
			Config:     cfg,
			NeedsSetup: needsSetup,
			Logger:     log,
		})
		if err != nil {
			return err
		}
		if needsSetup {
			log.Warn("尚未配置数据库：请打开管理后台，按安装向导填写数据库连接（仅本次进程有效）",
				"setup_code", cfg.Security.SetupCode, "addr", cfg.Server.Addr, "config", path)
		}
		return nil
	}

	// 1. 配置未就绪：进入安装向导，等待写入配置文件。
	if config.ValidateReady(cfg) != nil {
		if err := startSetup(true); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-setup.Configured():
		}
		code := cfg.Security.SetupCode
		if cfg, err = config.Load(path); err != nil {
			return err
		}
		if err := config.ValidateReady(cfg); err != nil {
			return err
		}
		// 同一个初始化码继续用于创建首个管理员，用户只需查看一次日志。
		if cfg.Security.SetupCode == "" {
			cfg.Security.SetupCode = code
		}
		log = logger.New(cfg.Log.Level, cfg.Log.Format)
		log.Info("安装向导已写入配置文件，正在启动服务", "config", path)
	}

	// 2. 装配正式服务；失败时保持（或启动）状态页并定时重试，而不是让容器反复崩溃。
	var app *bootstrap.App
	for {
		if setup != nil {
			setup.MarkStarting()
		}
		app, err = bootstrap.Build(cfg)
		if err == nil {
			break
		}
		log.Error("服务启动失败，稍后自动重试", "err", err, "retry_in", startRetryInterval)
		if setup == nil {
			if serr := startSetup(false); serr != nil {
				log.Error("启动状态页失败", "err", serr)
			}
		}
		if setup != nil {
			setup.MarkStartFailed()
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(startRetryInterval):
		}
	}

	// 3. 关闭安装/状态页，释放端口后启动正式服务。
	if setup != nil {
		setup.Stop()
		setup = nil
	}
	return app.Run(ctx)
}

// checkEnvValues 拒绝环境变量中的无效必填值：否则向导写入的文件会被无效的环境变量覆盖。
func checkEnvValues(cfg *config.Config) error {
	if config.EnvProvided(config.EnvDatabaseDSN) && !config.UsableDSN(cfg.Database.DSN) {
		return errors.New("环境变量 TMF_DATABASE_DSN 是占位值，请填写真实连接串或删除该变量")
	}
	if config.EnvProvided(config.EnvEncryptionKey) && !config.ValidEncryptionKey(cfg.Security.EncryptionKey) {
		return errors.New("环境变量 TMF_SECURITY_ENCRYPTION_KEY 必须是 32 个字符")
	}
	return nil
}
