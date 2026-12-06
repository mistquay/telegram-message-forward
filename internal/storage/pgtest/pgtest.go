// Package pgtest 提供 PostgreSQL 集成测试工具：每个测试使用独立 schema 并执行正式迁移。
//
// 只允许连接显式指定的本机数据库（127.0.0.1 / localhost），从不读取服务配置文件，
// 避免误连生产库。未设置 DSN 时测试自动跳过。
package pgtest

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"telegram-message-forward/internal/storage/migrate"
)

// EnvDSN 是集成测试数据库地址的环境变量，例如 postgres://postgres:postgres@127.0.0.1:5432/postgres?sslmode=disable。
const EnvDSN = "TMF_TEST_DSN"

// legacyEnvDSN 是早期按功能区分的变量名，保持兼容。
var legacyEnvDSN = []string{"TMF_FILTER_TEST_DSN", "TMF_AUTH_TEST_DSN"}

// DSN 返回本机测试数据库地址；未配置时跳过测试，配置了非本机地址时直接失败。
func DSN(t testing.TB) string {
	t.Helper()
	raw := os.Getenv(EnvDSN)
	for _, name := range legacyEnvDSN {
		if raw == "" {
			raw = os.Getenv(name)
		}
	}
	if raw == "" {
		t.Skipf("设置 %s 为本机 PostgreSQL URL 运行数据库集成测试", EnvDSN)
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || (u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost") {
		t.Fatalf("数据库集成测试只允许显式指定本机 postgres:// URL")
	}
	return raw
}

// SchemaDSN 创建独立 schema 并执行全部正式迁移，返回 search_path 指向该 schema 的连接地址。
// 测试结束时删除 schema。适合需要按配置自行建立连接的场景（例如完整装配应用）。
func SchemaDSN(t testing.TB) string {
	t.Helper()
	raw := DSN(t)
	admin := open(t, raw)
	adminDB, _ := admin.DB()
	defer adminDB.Close()
	// 扩展是库级对象，放在 public，供各测试 schema 共用。
	if err := admin.Exec("CREATE EXTENSION IF NOT EXISTS pg_trgm WITH SCHEMA public").Error; err != nil {
		t.Fatalf("创建 pg_trgm 扩展失败: %v", err)
	}
	schema := fmt.Sprintf("tmf_test_%d", time.Now().UnixNano())
	if err := admin.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatalf("创建测试 schema 失败: %v", err)
	}
	t.Cleanup(func() {
		cleanup := open(t, raw)
		if c, err := cleanup.DB(); err == nil {
			_ = cleanup.Exec("DROP SCHEMA IF EXISTS " + schema + " CASCADE").Error
			_ = c.Close()
		}
	})

	u, _ := url.Parse(raw)
	q := u.Query()
	q.Set("search_path", schema+",public")
	u.RawQuery = q.Encode()
	dsn := u.String()

	db := open(t, dsn)
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	if err := migrate.Run(context.Background(), sqlDB, "up"); err != nil {
		t.Fatalf("执行迁移失败: %v", err)
	}
	return dsn
}

// Open 创建已迁移的独立 schema，并返回连接。连接池可并发使用，适合验证锁与并发语义。
func Open(t testing.TB) *gorm.DB {
	t.Helper()
	db := open(t, SchemaDSN(t))
	sqlDB, _ := db.DB()
	// 注册在 schema 清理之后执行（Cleanup 后进先出），先关闭连接再删除 schema。
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

// EncryptionKey 返回测试用的 32 字节加密主密钥。
func EncryptionKey() string { return "tmf-integration-test-key-32bytes" }

func open(t testing.TB, dsn string) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("连接测试数据库失败: %v", err)
	}
	return db
}
