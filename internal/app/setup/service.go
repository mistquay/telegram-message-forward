// Package setup 实现零配置启动的安装向导：在服务尚未配置数据库时，
// 通过网页收集数据库连接、准备加密密钥并写入配置文件。
package setup

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	appauth "telegram-message-forward/internal/app/auth"
)

// 来源取值：env 表示由环境变量指定，file 表示来自配置文件，none 表示尚未提供。
const (
	SourceEnv  = "env"
	SourceFile = "file"
	SourceNone = "none"
)

// 阶段取值。
const (
	// PhaseSetup 等待用户在向导中提交数据库配置。
	PhaseSetup = "setup"
	// PhaseStarting 配置已就绪，服务正在启动（连接、迁移）。
	PhaseStarting = "starting"
	// PhaseStartFailed 启动失败，正在定时重试；详情见服务日志。
	PhaseStartFailed = "start_failed"
)

var (
	ErrSetupCode         = errors.New("初始化码不正确，请在服务启动日志中查找「首次初始化码」")
	ErrAlreadyConfigured = errors.New("服务已完成配置，无需重复设置")
	ErrInvalidDSN        = errors.New("请填写 PostgreSQL 连接串，例如 postgres://user:pass@host:5432/db?sslmode=require")
	ErrInvalidKey        = errors.New("加密密钥必须是 32 个字符")
	ErrKeyRequired       = errors.New("该数据库已有加密数据，请填写原来的加密密钥（encryption_key），否则已保存的 Telegram session 和渠道密钥将无法解密")
	ErrKeyMismatch       = errors.New("加密密钥与数据库中已有数据不匹配，请确认填写的是原来的 encryption_key")
	ErrBusy              = errors.New("正在处理另一个设置请求，请稍后再试")
)

// DatabaseError 表示数据库连接或探测失败。
type DatabaseError struct{ Err error }

func (e DatabaseError) Error() string { return "无法使用该数据库：" + e.Err.Error() }
func (e DatabaseError) Unwrap() error { return e.Err }

// Inspection 是数据库探测结果。
type Inspection struct {
	Initialized bool
	// HasCiphertext 表示库中已有加密数据，必须使用原密钥。
	HasCiphertext bool
	KeyVerified   bool
}

// InspectFunc 连接数据库并探测；key 非空时需要校验它能解密库中已有密文，
// 不匹配时返回 ErrKeyMismatch。
type InspectFunc func(ctx context.Context, dsn, key string) (Inspection, error)

// WriteFunc 写入配置文件；dsn 或 key 为空表示该项由环境变量提供、不写入。
type WriteFunc func(path, dsn, key string) error

// KeyGenFunc 生成新的加密密钥。
type KeyGenFunc func() (string, error)

// Options 是安装向导的初始状态。
type Options struct {
	SetupCode  string
	ConfigPath string
	// DSN / Key 是已加载到的值（可能来自环境变量或配置文件），DSNSource / KeySource 标明来源。
	DSN       string
	DSNSource string
	Key       string
	KeySource string
	// NeedsSetup=false 表示配置已就绪，向导只用于展示启动状态。
	NeedsSetup bool

	Inspect InspectFunc
	Write   WriteFunc
	NewKey  KeyGenFunc
}

// Status 是向导对外展示的状态，不包含任何连接串或密钥。
type Status struct {
	NeedsSetup     bool
	Phase          string
	DatabaseSource string
	KeySource      string
}

// Input 是提交的数据库配置。
type Input struct {
	SetupCode     string
	DSN           string
	EncryptionKey string
	ClientIP      string
}

// Service 是安装向导服务，进程内单例。
type Service struct {
	opts    Options
	limiter *appauth.SourceLimiter

	mu         sync.Mutex
	needsSetup bool
	busy       bool
	phase      string
	configured chan struct{}
}

// NewService 创建安装向导服务。
func NewService(opts Options) *Service {
	s := &Service{
		opts:       opts,
		limiter:    appauth.NewSourceLimiter("setup"),
		needsSetup: opts.NeedsSetup,
		phase:      PhaseStarting,
		configured: make(chan struct{}),
	}
	if opts.NeedsSetup {
		s.phase = PhaseSetup
	} else {
		close(s.configured)
	}
	return s
}

// Configured 在配置文件写入成功后关闭。
func (s *Service) Configured() <-chan struct{} { return s.configured }

// MarkStarting / MarkStartFailed 由启动流程更新展示阶段。
func (s *Service) MarkStarting()    { s.setPhase(PhaseStarting) }
func (s *Service) MarkStartFailed() { s.setPhase(PhaseStartFailed) }

func (s *Service) setPhase(phase string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.needsSetup {
		s.phase = phase
	}
}

// Status 返回当前状态。
func (s *Service) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Status{
		NeedsSetup:     s.needsSetup,
		Phase:          s.phase,
		DatabaseSource: s.opts.DSNSource,
		KeySource:      s.opts.KeySource,
	}
}

// Configure 校验初始化码，测试数据库并写入配置文件。
//
// 环境变量指定的数据库连接优先于页面输入；已有可用密钥（环境变量或配置文件）时不再接受页面输入。
// 目标库已有本服务数据时必须提供能解密已有密文的原密钥，空库才自动生成新密钥。
func (s *Service) Configure(ctx context.Context, in Input) error {
	if err := s.limiter.Allow(in.ClientIP); err != nil {
		return err
	}
	if !appauth.SetupCodeMatches(s.opts.SetupCode, in.SetupCode) {
		s.limiter.Fail(in.ClientIP)
		return ErrSetupCode
	}
	s.limiter.Succeed(in.ClientIP)

	s.mu.Lock()
	switch {
	case !s.needsSetup:
		s.mu.Unlock()
		return ErrAlreadyConfigured
	case s.busy:
		s.mu.Unlock()
		return ErrBusy
	}
	s.busy = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.busy = false
		s.mu.Unlock()
	}()

	dsn := s.opts.DSN
	if s.opts.DSNSource != SourceEnv {
		dsn = strings.TrimSpace(in.DSN)
		if !validDSN(dsn) {
			return ErrInvalidDSN
		}
	}

	key := s.opts.Key
	if s.opts.KeySource == SourceNone {
		key = strings.TrimSpace(in.EncryptionKey)
		if key != "" && len(key) != 32 {
			return ErrInvalidKey
		}
	}

	inspectCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	result, err := s.opts.Inspect(inspectCtx, dsn, key)
	switch {
	case errors.Is(err, ErrKeyMismatch):
		return ErrKeyMismatch
	case err != nil:
		return DatabaseError{Err: err}
	case result.HasCiphertext && key == "":
		// 只有库里确实存有密文时才要求原密钥；已建表但没有任何加密数据时生成新密钥是安全的。
		return ErrKeyRequired
	}
	if key == "" {
		if key, err = s.opts.NewKey(); err != nil {
			return err
		}
	}

	// 只写入不来自环境变量的项，环境变量继续作为唯一来源。
	writeDSN, writeKey := dsn, key
	if s.opts.DSNSource == SourceEnv {
		writeDSN = ""
	}
	if s.opts.KeySource == SourceEnv {
		writeKey = ""
	}
	if err := s.opts.Write(s.opts.ConfigPath, writeDSN, writeKey); err != nil {
		return fmt.Errorf("写入配置文件失败: %w", err)
	}

	s.mu.Lock()
	s.needsSetup = false
	s.phase = PhaseStarting
	s.mu.Unlock()
	close(s.configured)
	return nil
}

// validDSN 接受 postgres:// / postgresql:// URL 或 libpq 的 key=value 形式。
func validDSN(dsn string) bool {
	if dsn == "" || strings.Contains(dsn, "CHANGE_ME") {
		return false
	}
	if strings.Contains(dsn, "://") {
		u, err := url.Parse(dsn)
		return err == nil && (u.Scheme == "postgres" || u.Scheme == "postgresql") && u.Host != ""
	}
	return strings.Contains(dsn, "host=")
}
