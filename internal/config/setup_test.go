package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolvePathFallsBackToDataDir(t *testing.T) {
	t.Chdir(t.TempDir())

	path, exists, err := ResolvePath("")
	if err != nil || exists || path != DefaultDataConfigPath {
		t.Fatalf("ResolvePath = %q, %v, %v; want data path, not exists", path, exists, err)
	}

	if err := os.MkdirAll("configs", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("configs", "config.yaml"), []byte("log:\n  level: info\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	path, exists, err = ResolvePath("")
	if err != nil || !exists || path != "configs/config.yaml" {
		t.Fatalf("legacy config should win: %q, %v, %v", path, exists, err)
	}
}

func TestWriteGeneratedRoundTrip(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv(EnvDatabaseDSN, "")
	t.Setenv(EnvEncryptionKey, "")
	path := filepath.Join("data", "config.yaml")
	dsn := `postgres://u:p"a\ss#x@db:5432/tmf?sslmode=require`
	key := "0123456789abcdef0123456789abcdef"

	if err := WriteGenerated(path, dsn, key); err != nil {
		t.Fatalf("WriteGenerated: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm&0o077 != 0 && os.PathSeparator == '/' {
		t.Fatalf("config permission = %v, want 0600", perm)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Database.DSN != dsn || cfg.Security.EncryptionKey != key || !cfg.Database.AutoMigrate {
		t.Fatalf("round trip mismatch: %+v", cfg.Database)
	}
	if err := ValidateReady(cfg); err != nil {
		t.Fatalf("generated config should be ready: %v", err)
	}
}

func TestWriteGeneratedOmitsEnvProvidedValues(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv(EnvDatabaseDSN, "postgres://u:p@db:5432/tmf")
	t.Setenv(EnvEncryptionKey, "")
	path := filepath.Join("data", "config.yaml")

	if err := WriteGenerated(path, "", "0123456789abcdef0123456789abcdef"); err != nil {
		t.Fatalf("WriteGenerated: %v", err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(content), "dsn:") {
		t.Fatalf("env-provided dsn should not be written:\n%s", content)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Database.DSN != "postgres://u:p@db:5432/tmf" {
		t.Fatalf("env dsn should take effect, got %q", cfg.Database.DSN)
	}
}

func TestWriteGeneratedRejectsControlChars(t *testing.T) {
	if err := WriteGenerated(filepath.Join(t.TempDir(), "c.yaml"), "postgres://h/db\nsecurity:", ""); err == nil {
		t.Fatal("dsn with newline should be rejected")
	}
}
