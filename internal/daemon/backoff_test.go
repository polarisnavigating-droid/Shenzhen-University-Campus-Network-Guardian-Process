package daemon

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"
)

// 连续失败时,重试间隔必须指数增长(不能固定间隔疯狂重连)。
func TestRunAppliesBackoffOnRepeatedFailures(t *testing.T) {
	c := &fakeClient{
		onlineSeq: []bool{false},
		loginErr:  errors.New("server unreachable"),
	}
	d := New(c, testAccount(), Options{
		Interval:   20 * time.Millisecond,
		MaxBackoff: 200 * time.Millisecond,
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
	})

	ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
	defer cancel()
	_ = d.Run(ctx)

	// 20ms 起步,指数增长到 200ms 上限;700ms 内大约能跑 4-6 轮,
	// 远少于固定 20ms 间隔时的 35 轮。
	n := c.loginCount()
	if n > 10 {
		t.Errorf("退避未生效:700ms 内登录 %d 次(固定间隔会超过 30 次)", n)
	}
	if n < 2 {
		t.Errorf("应至少重试几次,实际 %d 次", n)
	}
}

// 恢复正常后,退避计数应清零(下次立即按正常间隔走)。
func TestFailuresResetAfterSuccess(t *testing.T) {
	c := &fakeClient{onlineSeq: []bool{false, true}, loginErr: errors.New("boom")}
	d := newTestDaemon(t, c, Options{Interval: 10 * time.Millisecond})

	d.tick(context.Background()) // 离线且登录失败 → failures=1
	if d.failures != 1 {
		t.Fatalf("failures = %d, want 1", d.failures)
	}
	if d.Backoff() != 10*time.Millisecond {
		t.Errorf("Backoff = %v, want 10ms", d.Backoff())
	}

	c.loginErr = nil
	d.tick(context.Background()) // 恢复正常在线 → failures=0
	if d.failures != 0 {
		t.Errorf("成功后 failures 应清零,实际 %d", d.failures)
	}
	if d.Backoff() != 0 {
		t.Errorf("成功后 Backoff 应为 0,实际 %v", d.Backoff())
	}
}
