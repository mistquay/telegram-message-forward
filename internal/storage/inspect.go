package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"telegram-message-forward/internal/config"
)

// ErrEncryptionKeyMismatch 表示库中已有密文无法用给定密钥解密。
var ErrEncryptionKeyMismatch = errors.New("加密密钥与数据库中已有数据不匹配")

// DatabaseInspection 是安装向导对目标数据库的探测结果。
type DatabaseInspection struct {
	// Initialized 表示库中已有本服务的 schema（执行过迁移），可能存有加密数据。
	Initialized bool
	// HasCiphertext 表示库中已有加密数据：此时必须使用原密钥，否则这些数据无法解密。
	HasCiphertext bool
	// KeyVerified 表示已抽样解密成功；库中没有任何密文或未提供密钥时为 false。
	KeyVerified bool
}

// encryptedColumns 是存放 AES-GCM 密文的列，用于抽样校验加密密钥。
var encryptedColumns = []struct{ table, column string }{
	{"accounts", "session_encrypted"},
	{"accounts", "app_hash_encrypted"},
	{"telegram_apps", "app_hash_encrypted"},
	{"proxy_configs", "password_encrypted"},
	{"sinks", "config_encrypted"},
	{"sinks", "secret_encrypted"},
	{"settings", "secret_encrypted"},
}

// InspectDatabase 连接 dsn 并探测：能否连通、是否已初始化、是否已有密文；
// decrypt 非 nil 时用抽到的密文校验密钥。
//
// 只做只读查询，不执行迁移、不获取运行时锁。
func InspectDatabase(ctx context.Context, dsn string, decrypt func([]byte) error) (DatabaseInspection, error) {
	var out DatabaseInspection
	db, err := Open(config.DatabaseConfig{DSN: dsn, MaxOpenConns: 1, MaxIdleConns: 1})
	if err != nil {
		return out, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return out, fmt.Errorf("获取底层 sql.DB 失败: %w", err)
	}
	defer func() { _ = sqlDB.Close() }()

	if err := sqlDB.PingContext(ctx); err != nil {
		return out, fmt.Errorf("连接数据库失败: %w", err)
	}

	if err := sqlDB.QueryRowContext(ctx,
		`SELECT to_regclass('goose_db_version') IS NOT NULL OR to_regclass('admin_users') IS NOT NULL`,
	).Scan(&out.Initialized); err != nil {
		return out, fmt.Errorf("检查数据库结构失败: %w", err)
	}
	if !out.Initialized {
		return out, nil
	}

	for _, col := range encryptedColumns {
		sample, err := sampleCiphertext(ctx, sqlDB, col.table, col.column)
		if err != nil {
			return out, err
		}
		if sample == nil {
			continue
		}
		out.HasCiphertext = true
		if decrypt == nil {
			return out, nil
		}
		if err := decrypt(sample); err != nil {
			return out, ErrEncryptionKeyMismatch
		}
		out.KeyVerified = true
		return out, nil
	}
	return out, nil
}

// sampleCiphertext 取一条非空密文；表或列不存在时返回 nil。
func sampleCiphertext(ctx context.Context, db *sql.DB, table, column string) ([]byte, error) {
	var exists bool
	if err := db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM information_schema.columns
		  WHERE table_schema = current_schema() AND table_name = $1 AND column_name = $2)`,
		table, column,
	).Scan(&exists); err != nil {
		return nil, fmt.Errorf("检查加密列失败: %w", err)
	}
	if !exists {
		return nil, nil
	}
	// 表名和列名来自固定白名单，不来自用户输入。
	query := fmt.Sprintf(`SELECT %s FROM %s WHERE %s IS NOT NULL AND octet_length(%s) > 0 LIMIT 1`,
		column, table, column, column)
	var sample []byte
	switch err := db.QueryRowContext(ctx, query).Scan(&sample); {
	case errors.Is(err, sql.ErrNoRows):
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("读取加密数据失败: %w", err)
	}
	return sample, nil
}
