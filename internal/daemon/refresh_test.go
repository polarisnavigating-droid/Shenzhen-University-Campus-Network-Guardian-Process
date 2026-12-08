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

// refresherClient 是支持刷新与凭据重载的客户端替身。
type refresherClient struct {
	fakeClient
	refreshCalls int
	refreshErr   error
}

func (c *refresherClient) Refresh(ctx context.Context) error {
	c.refreshCalls++
	return c.refreshErr
}

// credLoader 是凭据重载器替身。
type credLoader struct {
	calls int
	acct  *account.Account
	err   error
}

func (l *credLoader) ReloadCredentials() (*account.Account, error) {
	l.calls++
	if l.err != nil {
		return nil, l.err
	}
	return l.acct, nil
}

// 认证连续失败到阈值后应刷新配置。
//
// 场景:网络切换后客户端手里的 IP 失效,不刷新就永远认证不上。
func TestAuthFailureTriggersRefresh(t *testing.T) {
	c := &refresherClient{}
	c.loginErr = errors.New("认证失败")
	d := New(c, &account.Account{Username: "u", Password: "p"}, Options{
		Interval:           10 * time.Millisecond,
		RefreshBeforeRetry: 3,
		Logger:             slog.New(slog.NewTextHandler(io.Discard, nil)),
	})

	// 前两次失败:不刷新
	d.tick(context.Background())
	d.tick(context.Background())
	if c.refreshCalls != 0 {
		t.Errorf("未达阈值不应刷新,实际刷新 %d 次", c.refreshCalls)
	}
	// 第三次:触发刷新
	d.tick(context.Background())
	if c.refreshCalls != 1 {
		t.Errorf("达到阈值应刷新一次,实际 %d 次", c.refreshCalls)
	}
}

// 刷新后应重置认证失败计数,给新配置一次机会。
func TestRefreshResetsAuthFailureCount(t *testing.T) {
	c := &refresherClient{}
	c.loginErr = errors.New("认证失败")
	d := New(c, &account.Account{Username: "u", Password: "p"}, Options{
		Interval:           10 * time.Millisecond,
		RefreshBeforeRetry: 2,
		Logger:             slog.New(slog.NewTextHandler(io.Discard, nil)),
	})

	d.tick(context.Background())
	d.tick(context.Background()) // 触发刷新
	if d.authFailures != 0 {
		t.Errorf("刷新后 authFailures 应清零,实际 %d", d.authFailures)
	}
}

// 查询失败(网络异常)不应触发配置刷新 —— 那不是配置问题。
func TestCheckFailureDoesNotTriggerRefresh(t *testing.T) {
	c := &refresherClient{}
	c.errSeq = []error{errors.New("network down"), errors.New("network down"), errors.New("network down")}
	d := New(c, &account.Account{Username: "u", Password: "p"}, Options{
		Interval:           10 * time.Millisecond,
		RefreshBeforeRetry: 2,
		Logger:             slog.New(slog.NewTextHandler(io.Discard, nil)),
	})

	for i := 0; i < 3; i++ {
		d.tick(context.Background())
	}
	if c.refreshCalls != 0 {
		t.Errorf("查询失败不应刷新配置,实际 %d 次", c.refreshCalls)
	}
}

// 认证失败时应重读账号文件(用户可能改了密码)。
func TestAuthFailureReloadsCredentials(t *testing.T) {
	c := &refresherClient{}
	c.loginErr = errors.New("密码错误")
	d := New(c, &account.Account{Username: "u", Password: "old"}, Options{
		Interval:           10 * time.Millisecond,
		RefreshBeforeRetry: 2,
		Logger:             slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	loader := &credLoader{acct: &account.Account{Username: "u", Password: "new"}}
	d.SetCredentialLoader(loader)

	d.tick(context.Background())
	d.tick(context.Background()) // 达阈值 → 重载

	if loader.calls == 0 {
		t.Error("认证失败应重读账号文件")
	}
	if d.acct.Password != "new" {
		t.Errorf("密码未更新: %q", d.acct.Password)
	}
}

// 认证成功后应清零所有失败计数。
func TestSuccessResetsAllCounters(t *testing.T) {
	c := &refresherClient{}
	d := New(c, &account.Account{Username: "u", Password: "p"}, Options{
		Interval:           10 * time.Millisecond,
		RefreshBeforeRetry: 2,
		Logger:             slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	d.failures = 5
	d.authFailures = 5

	d.tick(context.Background()) // 在线

	if d.failures != 0 || d.authFailures != 0 {
		t.Errorf("成功后计数应清零: failures=%d authFailures=%d", d.failures, d.authFailures)
	}
}

// 不支持刷新的客户端不应 panic(可选能力)。
func TestRefreshOptional(t *testing.T) {
	c := &fakeClient{} // 没有 Refresh 方法
	c.loginErr = errors.New("失败")
	d := New(c, &account.Account{Username: "u", Password: "p"}, Options{
		Interval:           10 * time.Millisecond,
		RefreshBeforeRetry: 1,
		Logger:             slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	d.tick(context.Background()) // 不应 panic
	if d.authFailures != 1 {
		t.Errorf("authFailures = %d, want 1", d.authFailures)
	}
}
