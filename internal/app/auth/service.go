// Package auth 提供管理后台登录相关的应用服务。
package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	apptoken "telegram-message-forward/internal/app/apitoken"
	domainadmin "telegram-message-forward/internal/domain/admin"
	domainapitoken "telegram-message-forward/internal/domain/apitoken"
	"telegram-message-forward/internal/security"

	"golang.org/x/crypto/bcrypt"
)

// Service 是管理后台登录应用服务。
type Service struct {
	admins      domainadmin.Repository
	apiTokens   domainapitoken.Repository
	tokens      *apptoken.Service
	authEnabled bool
	sessionTTL  time.Duration

	setupMu   sync.Mutex
	setupCode string

	guard *attemptGuard
}

// NewService 创建登录服务。authEnabled 表示 /api/v1 是否启用 Bearer Token 鉴权。
func NewService(admins domainadmin.Repository, apiTokens domainapitoken.Repository, tokens *apptoken.Service, authEnabled bool) *Service {
	return &Service{
		admins:      admins,
		apiTokens:   apiTokens,
		tokens:      tokens,
		authEnabled: authEnabled,
		sessionTTL:  30 * 24 * time.Hour,
		guard:       newAttemptGuard(),
	}
}

// BootstrapStatus 描述首次初始化管理凭证的可用性。
type BootstrapStatus struct {
	// AuthEnabled 表示当前是否启用鉴权。
	AuthEnabled bool
	// CanBootstrap 表示当前没有任何 active token，可创建首个管理凭证。
	CanBootstrap bool
}

// BootstrapStatus 返回 bootstrap 可用性。
func (s *Service) BootstrapStatus(ctx context.Context) (*BootstrapStatus, error) {
	can, err := s.canBootstrap(ctx)
	if err != nil {
		return nil, err
	}
	return &BootstrapStatus{AuthEnabled: s.authEnabled, CanBootstrap: can}, nil
}

// canBootstrap 判断是否没有任何 active token。
func (s *Service) canBootstrap(ctx context.Context) (bool, error) {
	count, err := s.admins.CountActiveUsers(ctx)
	if err != nil {
		return false, err
	}
	return count == 0, nil
}

// ErrBootstrapClosed 表示已存在 active token，bootstrap 入口已关闭。
type ErrBootstrapClosed struct{}

func (ErrBootstrapClosed) Error() string { return "已存在管理凭证，初始化入口已关闭" }

// ErrInvalidCredential 表示用户名或密码错误。
var ErrInvalidCredential = errors.New("用户名或密码错误")

var (
	ErrSessionRequired = errors.New("请使用管理员账号重新登录后修改账户信息")
	ErrCurrentPassword = errors.New("当前密码不正确")
	ErrNewPassword     = errors.New("新密码至少需要 16 个字符，且不能超过 72 字节")
	ErrSamePassword    = errors.New("新密码不能与当前密码相同")
	ErrNewUsername     = errors.New("用户名需要 3～64 个字符，不能包含空白或控制字符")
	ErrSameUsername    = errors.New("新用户名不能与当前用户名相同")
	ErrSetupCode       = errors.New("初始化码不正确，请在服务启动日志中查找「首次初始化码」")
	ErrInitialPassword = errors.New("密码至少需要 16 个字符，且不能超过 72 字节")
)

// UseSetupCode 使用部署方预先配置的初始化码（例如环境变量），不再随机生成。
func (s *Service) UseSetupCode(code string) *Service {
	s.setupMu.Lock()
	s.setupCode = strings.TrimSpace(code)
	s.setupMu.Unlock()
	return s
}

// EnsureSetupCode 在尚无管理员时准备首次初始化码。
//
// 返回 needed=false 表示已初始化，无需初始化码；generated=true 表示本次随机生成，
// 调用方需要通过启动日志告知部署者。初始化码只保存在进程内存中，重启后重新生成。
func (s *Service) EnsureSetupCode(ctx context.Context) (code string, needed, generated bool, err error) {
	can, err := s.canBootstrap(ctx)
	if err != nil || !can {
		return "", false, false, err
	}
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	if s.setupCode != "" {
		return s.setupCode, true, false, nil
	}
	code, err = NewSetupCode()
	if err != nil {
		return "", true, false, err
	}
	s.setupCode = code
	return code, true, true, nil
}

func (s *Service) checkSetupCode(code string) bool {
	s.setupMu.Lock()
	expected := s.setupCode
	s.setupMu.Unlock()
	return SetupCodeMatches(expected, code)
}

// SetupCodeMatches 以常量时间比较初始化码（忽略大小写与首尾空白）；expected 为空时总是不匹配。
func SetupCodeMatches(expected, given string) bool {
	given = strings.ToUpper(strings.TrimSpace(given))
	return expected != "" && subtle.ConstantTimeCompare([]byte(given), []byte(strings.ToUpper(expected))) == 1
}

// setupCodeAlphabet 去掉了易混淆的 0/O、1/I/L。
const setupCodeAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

// NewSetupCode 生成形如 XXXX-XXXX-XXXX 的随机初始化码（约 59 bit 熵）。
// 安装向导在连接数据库之前就需要它，因此由进程级生成后再交给本服务。
func NewSetupCode() (string, error) {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	var b strings.Builder
	for i, v := range buf {
		if i > 0 && i%4 == 0 {
			b.WriteByte('-')
		}
		b.WriteByte(setupCodeAlphabet[int(v)%len(setupCodeAlphabet)])
	}
	return b.String(), nil
}

func validPassword(password string) bool {
	return utf8.RuneCountInString(password) >= 16 && len(password) <= 72 && strings.TrimSpace(password) != ""
}

func validUsername(username string) bool {
	length := utf8.RuneCountInString(username)
	return length >= 3 && length <= 64 && strings.IndexFunc(username, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) < 0
}

// LoginResult 是登录/初始化成功后的浏览器会话结果。
type LoginResult struct {
	Authenticated bool
	Token         string
	Username      string
	ExpiresAt     time.Time
}

// Bootstrap 在没有任何 active 管理员时创建首个管理员，并签发浏览器会话。
// 必须提供启动日志中的一次性初始化码，防止公网部署时被他人抢先初始化。
func (s *Service) Bootstrap(ctx context.Context, username, password, setupCode string) (*LoginResult, error) {
	can, err := s.canBootstrap(ctx)
	if err != nil {
		return nil, err
	}
	if !can {
		return nil, ErrBootstrapClosed{}
	}
	if !s.checkSetupCode(setupCode) {
		return nil, ErrSetupCode
	}
	// 用户名必填，不再回落到固定的 "admin"，避免可预测的管理员账号名。
	username = strings.TrimSpace(username)
	if !validUsername(username) {
		return nil, ErrNewUsername
	}
	if !validPassword(password) {
		return nil, ErrInitialPassword
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	user := &domainadmin.User{Username: username, PasswordHash: string(hash), Active: true}
	ok, err := s.admins.CreateUserIfNoneActive(ctx, user)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrBootstrapClosed{}
	}
	return s.createSession(ctx, user)
}

// BootstrapFrom 是带来源防护的 Bootstrap：同一来源多次输错初始化码后暂时锁定。
func (s *Service) BootstrapFrom(ctx context.Context, clientIP, username, password, setupCode string) (*LoginResult, error) {
	keys := []string{ipKey("bootstrap", clientIP)}
	if err := s.guard.allow(keys...); err != nil {
		return nil, err
	}
	res, err := s.Bootstrap(ctx, username, password, setupCode)
	switch {
	case errors.Is(err, ErrSetupCode):
		s.guard.fail(keys...)
	case err == nil:
		s.guard.succeed(keys...)
	}
	return res, err
}

// LoginFrom 是带来源防护的 Login：同一来源 IP 连续失败后指数退避锁定。
func (s *Service) LoginFrom(ctx context.Context, clientIP, username, password string) (*LoginResult, error) {
	keys := []string{ipKey("login", clientIP)}
	if err := s.guard.allow(keys...); err != nil {
		return nil, err
	}
	res, err := s.Login(ctx, username, password)
	switch {
	case errors.Is(err, ErrInvalidCredential):
		s.guard.fail(keys...)
	case err == nil:
		s.guard.succeed(keys...)
	}
	return res, err
}

// dummyPasswordHash 用于用户不存在时执行等价的 bcrypt 校验，避免通过响应时间探测用户名。
var dummyPasswordHash = sync.OnceValue(func() []byte {
	hash, err := bcrypt.GenerateFromPassword([]byte("telegram-message-forward-dummy"), bcrypt.DefaultCost)
	if err != nil {
		return nil
	}
	return hash
})

// Login 校验用户名密码并签发浏览器会话。
func (s *Service) Login(ctx context.Context, username, password string) (*LoginResult, error) {
	user, err := s.admins.GetUserByUsername(ctx, strings.TrimSpace(username))
	if err != nil {
		return nil, err
	}
	hash := dummyPasswordHash()
	if user != nil {
		hash = []byte(user.PasswordHash)
	}
	var matchErr error
	if err := s.guard.withHashSlot(ctx, func() {
		matchErr = bcrypt.CompareHashAndPassword(hash, []byte(password))
	}); err != nil {
		return nil, err
	}
	if user == nil || matchErr != nil {
		return nil, ErrInvalidCredential
	}
	return s.createSession(ctx, user)
}

func (s *Service) createSession(ctx context.Context, user *domainadmin.User) (*LoginResult, error) {
	token, err := security.GenerateToken()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	expires := now.Add(s.sessionTTL)
	sess := &domainadmin.Session{
		UserID:    user.ID,
		TokenHash: security.HashToken(token),
		ExpiresAt: expires,
	}
	if err := s.admins.CreateSession(ctx, sess, user.Username, user.PasswordHash); err != nil {
		return nil, err
	}
	if err := s.admins.MarkUserLogin(ctx, user.ID, now); err != nil {
		return nil, err
	}
	return &LoginResult{Authenticated: true, Token: token, Username: user.Username, ExpiresAt: expires}, nil
}

// ChangePassword 仅允许有效浏览器会话修改自身密码，API token 和免鉴权模式不能代替登录。
func (s *Service) ChangePassword(ctx context.Context, token, currentPassword, newPassword string) error {
	user, err := s.userForCredentialChange(ctx, token, currentPassword)
	if err != nil {
		return err
	}
	if !validPassword(newPassword) {
		return ErrNewPassword
	}
	if newPassword == currentPassword {
		return ErrSamePassword
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	changed, err := s.admins.ChangePassword(ctx, user.ID, user.Username, user.PasswordHash, string(hash))
	if err != nil {
		return err
	}
	if !changed {
		return ErrSessionRequired
	}
	return nil
}

// ChangeUsername 只修改当前会话所属账号，不允许指定其他用户。
func (s *Service) ChangeUsername(ctx context.Context, token, currentPassword, newUsername string) error {
	user, err := s.userForCredentialChange(ctx, token, currentPassword)
	if err != nil {
		return err
	}
	newUsername = strings.TrimSpace(newUsername)
	if !validUsername(newUsername) {
		return ErrNewUsername
	}
	if newUsername == user.Username {
		return ErrSameUsername
	}
	changed, err := s.admins.ChangeUsername(ctx, user.ID, user.Username, user.PasswordHash, newUsername)
	if err != nil {
		return err
	}
	if !changed {
		return ErrSessionRequired
	}
	return nil
}

func (s *Service) userForCredentialChange(ctx context.Context, token, currentPassword string) (*domainadmin.User, error) {
	if strings.TrimSpace(token) == "" {
		return nil, ErrSessionRequired
	}
	sess, user, err := s.admins.GetActiveSessionByHash(ctx, security.HashToken(token), time.Now())
	if err != nil {
		return nil, err
	}
	if sess == nil || user == nil {
		return nil, ErrSessionRequired
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(currentPassword)); err != nil {
		return nil, ErrCurrentPassword
	}
	return user, nil
}

// ValidateToken 校验浏览器会话 token 或运维 API token 是否有效。
func (s *Service) ValidateToken(ctx context.Context, token string) (*Identity, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return &Identity{AuthEnabled: s.authEnabled}, nil
	}
	hash := security.HashToken(token)
	now := time.Now()
	sess, user, err := s.admins.GetActiveSessionByHash(ctx, hash, now)
	if err != nil {
		return nil, err
	}
	if sess != nil && user != nil {
		if sess.NeedsTouch(now) {
			_ = s.admins.TouchSession(ctx, sess.ID, now)
		}
		return &Identity{AuthEnabled: s.authEnabled, Authenticated: true, Username: user.Username, CredentialType: "session"}, nil
	}
	ok, err := s.apiTokens.ExistsActiveHash(ctx, hash)
	if err != nil {
		return nil, err
	}
	if ok {
		return &Identity{AuthEnabled: s.authEnabled, Authenticated: true, CredentialType: "api_token"}, nil
	}
	return &Identity{AuthEnabled: s.authEnabled}, nil
}

// Logout 吊销浏览器会话；API token 不受退出操作影响。
func (s *Service) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	return s.admins.RevokeSessionByHash(ctx, security.HashToken(token))
}

// Identity 是当前登录身份状态。
type Identity struct {
	// AuthEnabled 表示是否启用鉴权。
	AuthEnabled bool
	// Authenticated 表示当前凭证是否有效；免鉴权模式下恒为 true。
	Authenticated bool
	// CanBootstrap 表示是否可创建首个管理凭证。
	CanBootstrap bool
	// Username 是浏览器会话对应的管理员用户名；API token 为空。
	Username string
	// CredentialType 为 session / api_token / dev。
	CredentialType string
}

// Me 根据鉴权模式与传入 token 返回当前身份状态。
func (s *Service) Me(ctx context.Context, token string) (*Identity, error) {
	can, err := s.canBootstrap(ctx)
	if err != nil {
		return nil, err
	}
	if !s.authEnabled {
		// 开发免鉴权模式：直接视为已登录。
		return &Identity{AuthEnabled: false, Authenticated: true, CanBootstrap: can, CredentialType: "dev"}, nil
	}
	id, err := s.ValidateToken(ctx, token)
	if err != nil {
		return nil, err
	}
	id.CanBootstrap = can
	return id, nil
}

// TokenService 返回 API token 服务，供 Settings 继续管理运维 token。
func (s *Service) TokenService() *apptoken.Service {
	return s.tokens
}
