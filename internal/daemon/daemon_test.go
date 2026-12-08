package daemon

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"portal/internal/account"
	"portal/internal/srun"
)

// fakeClient 是可编排的客户端替身:按脚本返回在线/离线/错误,并记录登录调用。
type fakeClient struct {
	mu sync.Mutex
	// onlineSeq 按次返回在线状态;用完保持最后一个值
	onlineSeq []bool
	errSeq    []error
	idx       int
	logins    int
	loginErr  error
	info      srun.UserInfo
}

func (f *fakeClient) CheckOnline(context.Context) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := f.idx
	f.idx++
	var err error
	if i < len(f.errSeq) {
		err = f.errSeq[i]
	}
	if err != nil {
		return false, err
	}
	if i < len(f.onlineSeq) {
		return f.onlineSeq[i], nil
	}
	return false, nil
}

func (f *fakeClient) Login(context.Context, string, string, string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.logins++
	return f.loginErr
}

func (f *fakeClient) Describe() string          { return "fake://portal" }
func (f *fakeClient) UserInfoOf() srun.UserInfo { return f.info }

func (f *fakeClient) loginCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.logins
}

func newTestDaemon(t *testing.T, c PortalClient, opts Options) *Daemon {
	t.Helper()
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return New(c, testAccount(), opts)
}

// testAccount 返回测试用账号。
func testAccount() *account.Account {
	return &account.Account{Username: "u", Password: "p"}
}

func TestDaemonReconnectsAfterDrop(t *testing.T) {
	// 第 1 次在线,第 2 次离线 → 应触发一次重连
	c := &fakeClient{onlineSeq: []bool{true, false}, info: srun.UserInfo{UsernameWithDomain: "u@srun"}}
	d := newTestDaemon(t, c, Options{Interval: 10 * time.Millisecond})

	d.tick(context.Background()) // 在线
	if !d.IsOnline() {
		t.Fatal("第一次 tick 后应在线")
	}
	d.tick(context.Background()) // 掉线
	if c.loginCount() != 1 {
		t.Errorf("掉线后应重连一次,实际 %d", c.loginCount())
	}
	if !d.IsOnline() {
		t.Error("重连成功后应在线")
	}
}

func TestDaemonLogsInWhenOfflineAtStart(t *testing.T) {
	c := &fakeClient{onlineSeq: []bool{false}}
	d := newTestDaemon(t, c, Options{Interval: 10 * time.Millisecond})
	d.tick(context.Background())
	if c.loginCount() != 1 {
		t.Errorf("启动时离线应登录一次,实际 %d", c.loginCount())
	}
}

func TestDaemonDoesNotReconnectWhileOnline(t *testing.T) {
	c := &fakeClient{onlineSeq: []bool{true, true, true}}
	d := newTestDaemon(t, c, Options{Interval: 10 * time.Millisecond})
	for i := 0; i < 3; i++ {
		d.tick(context.Background())
	}
	if c.loginCount() != 0 {
		t.Errorf("持续在线时不应重连,实际登录 %d 次", c.loginCount())
	}
}

func TestDaemonCheckFailureDoesNotReconnect(t *testing.T) {
	// 检查失败(网络异常)→ 只退避,不触发重连。
	// 旧行为是把查询失败当作"可能掉线"直接重连,网络抖动会把会话踢掉。
	c := &fakeClient{errSeq: []error{errors.New("network down")}}
	d := newTestDaemon(t, c, Options{Interval: 10 * time.Millisecond})
	d.tick(context.Background())
	if c.loginCount() != 0 {
		t.Errorf("检查失败不应触发重连,实际 %d", c.loginCount())
	}
	if d.State() != StateBackoff {
		t.Errorf("状态 = %v, want 退避等待", d.State())
	}
}

func TestDaemonLoginFailureKeepsRunning(t *testing.T) {
	c := &fakeClient{onlineSeq: []bool{false}, loginErr: errors.New("E2533 密码错误")}
	d := newTestDaemon(t, c, Options{Interval: 10 * time.Millisecond})
	d.tick(context.Background())
	if c.loginCount() != 1 {
		t.Errorf("应尝试登录一次,实际 %d", c.loginCount())
	}
	if d.IsOnline() {
		t.Error("登录失败后不应标记在线")
	}
	if d.failures == 0 {
		t.Error("登录失败应累计失败计数")
	}
}

func TestDaemonBackoffGrows(t *testing.T) {
	c := &fakeClient{onlineSeq: []bool{false}, loginErr: errors.New("x")}
	d := newTestDaemon(t, c, Options{Interval: time.Second, MaxBackoff: 8 * time.Second})
	if d.Backoff() != 0 {
		t.Errorf("无失败时退避应为 0,实际 %v", d.Backoff())
	}
	d.failures = 1
	if d.Backoff() != time.Second {
		t.Errorf("1 次失败退避 = %v, want 1s", d.Backoff())
	}
	d.failures = 2
	if d.Backoff() != 2*time.Second {
		t.Errorf("2 次失败退避 = %v, want 2s", d.Backoff())
	}
	d.failures = 3
	if d.Backoff() != 4*time.Second {
		t.Errorf("3 次失败退避 = %v, want 4s", d.Backoff())
	}
	d.failures = 10 // 超过上限
	if d.Backoff() != 8*time.Second {
		t.Errorf("退避应封顶 8s,实际 %v", d.Backoff())
	}
}

func TestDaemonRunStopsOnContextCancel(t *testing.T) {
	c := &fakeClient{onlineSeq: []bool{true}}
	d := newTestDaemon(t, c, Options{Interval: 10 * time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("退出错误 = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run 未在取消后退出")
	}
}
