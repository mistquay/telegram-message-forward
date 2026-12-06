package auth

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

// ErrTooManyAttempts 表示登录或初始化尝试过于频繁，需要等待后重试。
type ErrTooManyAttempts struct {
	RetryAfter time.Duration
}

func (e ErrTooManyAttempts) Error() string {
	wait := max(e.RetryAfter.Round(time.Second), time.Second)
	return fmt.Sprintf("尝试次数过多，请在 %s 后重试", wait)
}

// 失败锁定策略：同一来源连续失败超过阈值后指数退避，单次锁定最长 maxLockout。
// 用户名维度阈值更宽松，避免他人轻易把管理员锁在门外，同时限制分布式猜测。
const (
	ipFailureThreshold       = 5
	usernameFailureThreshold = 10
	baseLockout              = 30 * time.Second
	maxLockout               = 15 * time.Minute
	entryIdleTTL             = time.Hour
	pruneThreshold           = 4096
	// maxConcurrentHashChecks 限制同时进行的 bcrypt 校验数，防止被用来耗尽 CPU。
	maxConcurrentHashChecks = 4
)

type attemptEntry struct {
	failures    int
	lockedUntil time.Time
	lastSeen    time.Time
}

// attemptGuard 是进程内的登录尝试防护（服务为单实例部署，无需共享存储）。
type attemptGuard struct {
	mu      sync.Mutex
	now     func() time.Time
	entries map[string]*attemptEntry
	hashSem chan struct{}
}

func newAttemptGuard() *attemptGuard {
	return &attemptGuard{
		now:     time.Now,
		entries: map[string]*attemptEntry{},
		hashSem: make(chan struct{}, maxConcurrentHashChecks),
	}
}

func ipKey(scope, ip string) string { return scope + "|ip|" + strings.TrimSpace(ip) }

func userKey(scope, username string) string {
	return scope + "|user|" + strings.ToLower(strings.TrimSpace(username))
}

// allow 检查来源或用户名是否处于失败锁定期；不记录失败。
func (g *attemptGuard) allow(keys ...string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	g.pruneLocked(now)
	var wait time.Duration
	for _, k := range keys {
		if e := g.entries[k]; e != nil && e.lockedUntil.After(now) {
			if d := e.lockedUntil.Sub(now); d > wait {
				wait = d
			}
		}
	}
	if wait > 0 {
		return ErrTooManyAttempts{RetryAfter: wait}
	}
	return nil
}

// fail 记录一次失败；thresholds 与 keys 一一对应。
func (g *attemptGuard) fail(keys []string, thresholds []int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	for i, k := range keys {
		e := g.entries[k]
		if e == nil {
			e = &attemptEntry{}
			g.entries[k] = e
		}
		e.failures++
		e.lastSeen = now
		if over := e.failures - thresholds[i]; over >= 0 {
			e.lockedUntil = now.Add(lockoutFor(over))
		}
	}
}

// succeed 清除来源与用户名的失败记录。
func (g *attemptGuard) succeed(keys ...string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, k := range keys {
		delete(g.entries, k)
	}
}

func lockoutFor(over int) time.Duration {
	d := baseLockout
	for i := 0; i < over && d < maxLockout; i++ {
		d *= 2
	}
	return min(d, maxLockout)
}

func (g *attemptGuard) pruneLocked(now time.Time) {
	if len(g.entries) < pruneThreshold {
		return
	}
	for k, e := range g.entries {
		if now.Sub(e.lastSeen) > entryIdleTTL && !e.lockedUntil.After(now) {
			delete(g.entries, k)
		}
	}
}

// withHashSlot 在并发槽位内执行 bcrypt 计算。
func (g *attemptGuard) withHashSlot(ctx context.Context, fn func()) error {
	select {
	case g.hashSem <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-g.hashSem }()
	fn()
	return nil
}
