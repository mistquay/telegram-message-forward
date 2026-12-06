package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

// 环境变量名：设置后优先于配置文件，安装向导据此识别「由环境变量指定」。
const (
	EnvDatabaseDSN   = "TMF_DATABASE_DSN"
	EnvEncryptionKey = "TMF_SECURITY_ENCRYPTION_KEY"
)

// DefaultDataConfigPath 是安装向导生成配置文件的默认位置（位于数据卷内，容器内可写）。
const DefaultDataConfigPath = "data/config.yaml"

// legacyConfigPaths 是兼容旧部署与源码运行的配置文件位置，按优先级排列。
var legacyConfigPaths = []string{"configs/config.yaml", "config.yaml"}

// ResolvePath 返回本次启动使用的配置文件路径以及它是否已存在。
//
// 显式指定路径时只看该路径；否则依次查找 configs/config.yaml、config.yaml、data/config.yaml，
// 都不存在时返回 data/config.yaml，供安装向导写入。
func ResolvePath(explicit string) (string, bool, error) {
	if p := strings.TrimSpace(explicit); p != "" {
		exists, err := fileExists(p)
		return p, exists, err
	}
	for _, p := range append(legacyConfigPaths, DefaultDataConfigPath) {
		exists, err := fileExists(p)
		if err != nil {
			return "", false, err
		}
		if exists {
			return p, true, nil
		}
	}
	return DefaultDataConfigPath, false, nil
}

// LoadResolved 加载已定位的配置：文件不存在时只使用默认值与环境变量。
func LoadResolved(path string, exists bool) (*Config, error) {
	if exists {
		return Load(path)
	}
	return LoadEnvOnly()
}

func fileExists(path string) (bool, error) {
	info, err := os.Stat(path)
	switch {
	case err == nil:
		if info.IsDir() {
			return false, fmt.Errorf("配置文件路径是目录: %s", path)
		}
		return true, nil
	case errors.Is(err, os.ErrNotExist):
		return false, nil
	default:
		return false, fmt.Errorf("检查配置文件失败: %w", err)
	}
}

// EnvProvided 报告环境变量是否设置了非空值。
func EnvProvided(name string) bool {
	v, ok := os.LookupEnv(name)
	return ok && strings.TrimSpace(v) != ""
}

// NewEncryptionKey 生成 32 字节（32 个十六进制字符）的随机加密主密钥。
func NewEncryptionKey() (string, error) { return randomKey() }

// UsableDSN 报告数据库连接串是否已填写且不是生成模板中的占位值。
func UsableDSN(dsn string) bool {
	return strings.TrimSpace(dsn) != "" && !strings.Contains(dsn, "CHANGE_ME")
}

// ValidEncryptionKey 报告密钥是否满足 32 字节要求。
func ValidEncryptionKey(key string) bool {
	return len(key) == 32 && !strings.Contains(key, "CHANGE_ME")
}

// WriteGenerated 写入安装向导生成的最小配置文件。
//
// dsn 或 key 为空表示该项由环境变量提供，不写入文件。文件先写临时文件再改名，权限 0600。
func WriteGenerated(path, dsn, key string) error {
	for name, v := range map[string]string{"database.dsn": dsn, "security.encryption_key": key} {
		if strings.IndexFunc(v, unicode.IsControl) >= 0 {
			return fmt.Errorf("%s 不能包含控制字符", name)
		}
	}

	var b strings.Builder
	b.WriteString("# 由安装向导生成。\n")
	b.WriteString("# security.encryption_key 用于加密 Telegram session 与渠道密钥：务必备份，生成后不要修改。\n")
	b.WriteString("# 环境变量 TMF_DATABASE_DSN / TMF_SECURITY_ENCRYPTION_KEY 设置时优先于本文件。\n\n")
	b.WriteString("database:\n")
	if dsn != "" {
		b.WriteString("  dsn: " + strconv.Quote(dsn) + "\n")
	}
	b.WriteString("  auto_migrate: true\n")
	if key != "" {
		b.WriteString("\nsecurity:\n")
		b.WriteString("  encryption_key: " + strconv.Quote(key) + "\n")
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("创建配置目录失败: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".config-*.yaml")
	if err != nil {
		return fmt.Errorf("创建临时配置文件失败: %w", err)
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, err := tmp.WriteString(b.String()); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("写入配置文件失败: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("设置配置文件权限失败: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("写入配置文件失败: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("保存配置文件失败: %w", err)
	}
	return nil
}
