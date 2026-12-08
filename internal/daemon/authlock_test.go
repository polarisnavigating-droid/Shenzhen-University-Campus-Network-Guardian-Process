package daemon

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"portal/internal/account"
)

// lockedClient 是"认证锁被占用"的客户端替身。
type lockedClient struct {
	fakeClient
	lockErr error
}

func (c *lockedClient) Lock() (func(), error) {
	if c.lockErr != nil {
		return nil, c.lockErr
	}
	return func() {}, nil
}

// 认证锁被占用时应跳过认证(不强行并发)。
func TestAuthLockBusySkipsAuthentication(t *testing.T) {
	c := &lockedClient{lockErr: errors.New("锁被占用")}
	d := New(c, &account.Account{Username: "u", Password: "p"}, Options{
		Interval: 10 * time.Millisecond,
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	d.SetAuthLocker(c)

	d.tick(context.Background())

	if c.loginCount() != 0 {
		t.Errorf("锁被占用时不应认证,实际登录 %d 次", c.loginCount())
	}
	if d.State() != StateBackoff {
		t.Errorf("状态 = %v, want 退避等待", d.State())
	}
}

// 认证锁可用时应正常认证并释放锁。
func TestAuthLockAcquiredAndReleased(t *testing.T) {
	c := &lockedClient{}
	released := false
	d := New(c, &account.Account{Username: "u", Password: "p"}, Options{
		Interval: 10 * time.Millisecond,
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	d.SetAuthLocker(&countingLocker{onRelease: func() { released = true }})

	d.tick(context.Background())

	if c.loginCount() != 1 {
		t.Errorf("应认证一次,实际 %d 次", c.loginCount())
	}
	if !released {
		t.Error("锁应在认证后释放")
	}
}

// countingLocker 记录释放次数。
type countingLocker struct {
	onRelease func()
}

func (l *countingLocker) Lock() (func(), error) {
	return func() {
		if l.onRelease != nil {
			l.onRelease()
		}
	}, nil
}
