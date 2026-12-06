package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnsureFileCreatesStarterConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "configs", "config.yaml")

	created, err := EnsureFile(path)
	if err != nil {
		t.Fatalf("EnsureFile failed: %v", err)
	}
	if !created {
		t.Fatal("expected config file to be created")
	}

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	text := string(content)
	if !strings.Contains(text, "CHANGE_ME_DB_PASSWORD") {
		t.Fatal("starter config should keep database dsn as a placeholder")
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("load generated config: %v", err)
	}
	if len(cfg.Security.EncryptionKey) != 32 {
		t.Fatalf("generated encryption key length = %d, want 32", len(cfg.Security.EncryptionKey))
	}
	if err := ValidateFileReady(path); err == nil {
		t.Fatal("generated config should require editing before service start")
	}
}

func TestEnsureFileKeepsExistingConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("database:\n  dsn: ok\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	created, err := EnsureFile(path)
	if err != nil {
		t.Fatalf("EnsureFile failed: %v", err)
	}
	if created {
		t.Fatal("existing config should not be overwritten")
	}
}

func TestLoadFromEnvOnly(t *testing.T) {
	// 不提供配置文件，仅靠 TMF_* 环境变量启动（Docker Compose 单服务部署方式）。
	t.Chdir(t.TempDir())
	t.Setenv("TMF_DATABASE_DSN", "postgres://u:p@db:5432/tmf?sslmode=disable")
	t.Setenv("TMF_SECURITY_ENCRYPTION_KEY", "0123456789abcdef0123456789abcdef")
	t.Setenv("TMF_DATABASE_AUTO_MIGRATE", "true")
	t.Setenv("TMF_MEDIA_S3_BUCKET", "bucket")

	cfg, err := LoadEnvOnly()
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.Database.DSN != "postgres://u:p@db:5432/tmf?sslmode=disable" {
		t.Fatalf("dsn = %q", cfg.Database.DSN)
	}
	if !cfg.Database.AutoMigrate {
		t.Fatal("auto_migrate should come from env")
	}
	if cfg.Media.S3.Bucket != "bucket" {
		t.Fatalf("s3 bucket = %q", cfg.Media.S3.Bucket)
	}
	if err := ValidateReady(cfg); err != nil {
		t.Fatalf("env-only config should be ready: %v", err)
	}
}

func TestValidateReadyRejectsMissingRequired(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("TMF_DATABASE_DSN", "")
	t.Setenv("TMF_SECURITY_ENCRYPTION_KEY", "")
	cfg, err := LoadEnvOnly()
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if err := ValidateReady(cfg); err == nil {
		t.Fatal("missing dsn should not be ready")
	}
}
