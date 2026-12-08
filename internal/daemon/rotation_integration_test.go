package daemon

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// 集成验证:服务器持续不可达时,日志不应被相同错误刷爆,
// 且守护进程必须一直活着(不退出)。
func TestUnreachableServerDoesNotFloodLog(t *testing.T) {
	c := &fakeClient{
		onlineSeq: []bool{false},
		loginErr:  errors.New("dial tcp: connection refused"),
	}
	buf := &strings.Builder{}
	h := slog.New(slog.NewJSONHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))

	d := New(c, testAccount(), Options{
		Interval:     10 * time.Millisecond,
		MaxBackoff:   40 * time.Millisecond,
		DedupeWindow: time.Hour, // 整个测试期间不重复记录
		Logger:       h,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	_ = d.Run(ctx)

	// 400ms 内至少尝试了多次重连
	if c.loginCount() < 3 {
		t.Errorf("应持续重试,实际 %d 次", c.loginCount())
	}
	// 但日志里相同错误只应出现 1 次(去重窗口内)
	n := strings.Count(buf.String(), "认证失败")
	if n > 2 {
		t.Errorf("日志被重复错误刷屏:出现 %d 次\n%s", n, buf.String())
	}
	// 连续失败计数应被正确累计(退避依赖它)
	if d.failures < 3 {
		t.Errorf("failures 计数 = %d, want >=3", d.failures)
	}
}

// 守护进程在服务器不可达时必须存活(不能静默退出)。
func TestDaemonSurvivesUnreachableServer(t *testing.T) {
	c := &fakeClient{onlineSeq: []bool{false}, loginErr: errors.New("down")}
	d := New(c, testAccount(), Options{
		Interval:   10 * time.Millisecond,
		MaxBackoff: 30 * time.Millisecond,
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	err := d.Run(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Run 应因上下文取消返回,实际 %v", err)
	}
}
