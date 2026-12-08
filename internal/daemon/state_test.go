package daemon

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"portal/internal/srun"
)

// 关键行为:状态查询失败(网络异常)不应被当作掉线,更不应触发重新认证。
// 原实现会把查询失败直接走 tryReconnect,网络抖动就会把会话踢掉。
func TestCheckFailureDoesNotTriggerReauth(t *testing.T) {
	c := &fakeClient{errSeq: []error{errors.New("dial tcp: timeout")}}
	d := newTestDaemon(t, c, Options{Interval: 10 * time.Millisecond})

	d.tick(context.Background())

	if c.loginCount() != 0 {
		t.Errorf("状态查询失败不应触发认证,实际登录 %d 次", c.loginCount())
	}
	if d.State() != StateBackoff {
		t.Errorf("状态 = %v, want 退避等待", d.State())
	}
	if d.IsOnline() {
		t.Error("查询失败不应改变在线状态")
	}
}

// 确认离线才触发认证。
func TestConfirmedOfflineTriggersAuth(t *testing.T) {
	c := &fakeClient{onlineSeq: []bool{false}}
	d := newTestDaemon(t, c, Options{Interval: 10 * time.Millisecond})

	d.tick(context.Background())

	if c.loginCount() != 1 {
		t.Errorf("确认离线应触发认证,实际 %d 次", c.loginCount())
	}
	if d.State() != StateOnline {
		t.Errorf("认证成功后状态 = %v, want 在线", d.State())
	}
}

// 永久性错误(账号欠费等)应进入 NEEDS_ATTENTION 而不是普通退避。
func TestPermanentErrorNeedsAttention(t *testing.T) {
	c := &fakeClient{
		onlineSeq: []bool{false},
		loginErr:  srun.NewAuthError("E2606", "您的账号已欠费，请续费后再使用"),
	}
	d := newTestDaemon(t, c, Options{Interval: 10 * time.Millisecond})

	d.tick(context.Background())

	if d.State() != StateNeedsAttention {
		t.Errorf("永久错误状态 = %v, want 需人工处理", d.State())
	}
}

// 临时性错误应进入退避,不是需人工处理。
func TestTemporaryErrorBacksOff(t *testing.T) {
	c := &fakeClient{
		onlineSeq: []bool{false},
		loginErr:  srun.NewAuthError("E2532", "两次认证间隔太短"),
	}
	d := newTestDaemon(t, c, Options{Interval: 10 * time.Millisecond})

	d.tick(context.Background())

	if d.State() != StateBackoff {
		t.Errorf("临时错误状态 = %v, want 退避等待", d.State())
	}
}

// 网络错误也归为临时(除非是 TLS 证书问题)。
func TestNetworkErrorIsTemporary(t *testing.T) {
	c := &fakeClient{
		onlineSeq: []bool{false},
		loginErr:  srun.NewNetworkError(errors.New("connection refused"), "请求失败"),
	}
	d := newTestDaemon(t, c, Options{Interval: 10 * time.Millisecond})

	d.tick(context.Background())

	if d.State() != StateBackoff {
		t.Errorf("网络错误状态 = %v, want 退避等待", d.State())
	}
}

// 退避应带随机抖动,避免多实例同步重连。
func TestBackoffHasJitter(t *testing.T) {
	// 固定随机源,便于验证抖动范围
	seq := []float64{0.0, 0.5, 1.0}
	i := 0
	c := &fakeClient{onlineSeq: []bool{false}}
	d := New(c, testAccount(), Options{
		Interval: 100 * time.Millisecond,
		Jitter:   0.2,
		Rand:     func() float64 { v := seq[i%len(seq)]; i++; return v },
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	d.failures = 1

	// rand=0 → 因子 0.8;rand=0.5 → 1.0;rand=1.0 → 1.2
	got := []time.Duration{d.applyJitter(100 * time.Millisecond), d.applyJitter(100 * time.Millisecond), d.applyJitter(100 * time.Millisecond)}
	want := []time.Duration{80 * time.Millisecond, 100 * time.Millisecond, 120 * time.Millisecond}
	for k := range want {
		if got[k] != want[k] {
			t.Errorf("抖动[%d] = %v, want %v", k, got[k], want[k])
		}
	}
}

// 不开抖动时应精确等于基础间隔。
func TestBackoffWithoutJitter(t *testing.T) {
	c := &fakeClient{}
	d := New(c, testAccount(), Options{
		Interval: 100 * time.Millisecond,
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	d.failures = 3
	if got := d.Backoff(); got != 400*time.Millisecond {
		t.Errorf("Backoff = %v, want 400ms", got)
	}
}

// 退避上限不得超过 MaxBackoff。
//
// 注意:抖动在截断**之内**,所以 MaxBackoff 是真实上限
// (若先截断再加抖动,实际最大等待会变成 1.2 倍)。
func TestBackoffRespectsMax(t *testing.T) {
	c := &fakeClient{}
	d := New(c, testAccount(), Options{
		Interval:   100 * time.Millisecond,
		MaxBackoff: 500 * time.Millisecond,
		Jitter:     0.2,
		Rand:       func() float64 { return 1.0 }, // 最大抖动
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	d.failures = 20
	if got := d.backoffBase(); got != 500*time.Millisecond {
		t.Errorf("backoffBase = %v, want 500ms(抖动后仍须封顶)", got)
	}
	// 各种随机值下都不能超过上限
	for _, r := range []float64{0, 0.25, 0.5, 0.75, 0.999} {
		d.opts.Rand = func() float64 { return r }
		d.failures = 20
		if got := d.Backoff(); got > 500*time.Millisecond {
			t.Errorf("rand=%v 时退避 = %v,超过上限 500ms", r, got)
		}
	}
}

// 永久错误使用低频重试间隔。
func TestPermanentErrorUsesLongerInterval(t *testing.T) {
	c := &fakeClient{onlineSeq: []bool{false}}
	d := New(c, testAccount(), Options{
		Interval:          10 * time.Millisecond,
		MaxBackoff:        50 * time.Millisecond,
		PermanentInterval: 300 * time.Millisecond,
		Logger:            slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	d.failures = 1
	d.state = StateNeedsAttention
	if got := d.nextInterval(); got < 300*time.Millisecond {
		t.Errorf("永久错误间隔 = %v, want >=300ms", got)
	}
}

// 认证成功后失败计数清零、间隔回到正常值。
func TestSuccessResetsFailures(t *testing.T) {
	c := &fakeClient{onlineSeq: []bool{false, true}}
	d := newTestDaemon(t, c, Options{Interval: 10 * time.Millisecond})
	d.tick(context.Background()) // 离线 → 认证成功
	if d.failures != 0 {
		t.Errorf("成功后退避计数应清零,实际 %d", d.failures)
	}
	if got := d.nextInterval(); got != 10*time.Millisecond {
		t.Errorf("成功后间隔 = %v, want 10ms", got)
	}
}
