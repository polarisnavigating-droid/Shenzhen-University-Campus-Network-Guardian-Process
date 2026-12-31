package daemon

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"portal/internal/account"
)

// errTest 是测试用的哨兵错误。
var errTest = errors.New("测试错误")

// 日志策略(参照"正常不输出,有问题或被中断才输出"的设计原则):
//
// 保留 —— 启动提醒、掉线、状态查询失败、认证失败、需人工处理、
//
//	认证锁占用、刷新失败、账号重读失败、中断
//
// 去掉 —— 轮询状态变化(在线↔检查中)、已在线、当前离线尝试认证、
//
//	重新认证成功、已刷新认证配置、检测到账号密码已更新
//
// 这些测试锁住该策略,防止后来者把噪声加回来。

// captureLogs 把 daemon 的日志收进内存,便于断言。
func captureLogs(t *testing.T) (*syncBuffer, *Daemon) {
	t.Helper()
	buf := &syncBuffer{}
	logger := slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	acct := &account.Account{Username: "20250001", Password: "pw"}
	d := New(&fakeClient{}, acct, Options{Logger: logger, Interval: time.Second})
	return buf, d
}

// syncBuffer 是并发安全的日志缓冲区。
//
// 守护循环在后台 goroutine 里写日志,测试在主 goroutine 读 ——
// bytes.Buffer 不是并发安全的,直接用会被 race detector 抓到。
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// TestQuietPollingLogs 正常轮询(在线)不产生日志。
func TestQuietPollingLogs(t *testing.T) {
	buf, d := captureLogs(t)
	d.client = &fakeClient{onlineSeq: []bool{true}}
	d.tick(context.Background())
	if s := buf.String(); s != "" {
		t.Errorf("正常轮询不应有日志输出:\n%s", s)
	}
}

// TestQuietOnlineLogs 认证成功(已在线)不产生日志。
func TestQuietOnlineLogs(t *testing.T) {
	buf, d := captureLogs(t)
	d.client = &fakeClient{onlineSeq: []bool{true}}
	d.tick(context.Background())
	if s := buf.String(); s != "" {
		t.Errorf("已在线不应有日志输出:\n%s", s)
	}
}

// TestDropLogsKeepOfflineDetection 掉线要留日志 —— 这是真问题。
func TestDropLogsKeepOfflineDetection(t *testing.T) {
	buf, d := captureLogs(t)
	d.client = &fakeClient{onlineSeq: []bool{false}}
	d.online = true // 之前是在线的,现在掉线
	d.tick(context.Background())
	if s := buf.String(); !strings.Contains(s, "掉线") {
		t.Errorf("掉线应记录日志:\n%s", s)
	}
}

// TestDropLogsKeepQueryFailure 状态查询失败要留日志。
func TestDropLogsKeepQueryFailure(t *testing.T) {
	buf, d := captureLogs(t)
	d.client = &fakeClient{errSeq: []error{errTest}}
	d.tick(context.Background())
	if s := buf.String(); !strings.Contains(s, "状态查询失败") {
		t.Errorf("查询失败应记录日志:\n%s", s)
	}
}

// TestDropLogsKeepAuthFailure 认证失败要留日志。
func TestDropLogsKeepAuthFailure(t *testing.T) {
	buf, d := captureLogs(t)
	d.client = &fakeClient{onlineSeq: []bool{false}, loginErr: errTest}
	d.tick(context.Background())
	if s := buf.String(); !strings.Contains(s, "认证失败") {
		t.Errorf("认证失败应记录日志:\n%s", s)
	}
}

// TestInterruptLogsBeforeExit 收到中断信号时要先输出一条提示再退出。
func TestInterruptLogsBeforeExit(t *testing.T) {
	buf, d := captureLogs(t)
	ctx, cancel := context.WithCancel(context.Background())

	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()

	// 等第一次 tick 跑完再中断
	time.Sleep(50 * time.Millisecond)
	cancel()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("中断后应退出")
	}

	s := buf.String()
	if !strings.Contains(s, "中断") && !strings.Contains(s, "退出") {
		t.Errorf("中断应有提示输出:\n%s", s)
	}
}

// TestStartupLogsTarget 启动要记一条,含目标与间隔 —— 排障必需。
func TestStartupLogsTarget(t *testing.T) {
	buf, d := captureLogs(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go func() { _ = d.Run(ctx) }()
	time.Sleep(50 * time.Millisecond)

	s := buf.String()
	if !strings.Contains(s, "守护进程启动") {
		t.Errorf("启动应记录一条日志:\n%s", s)
	}
	if !strings.Contains(s, "间隔") {
		t.Errorf("启动日志应含间隔:\n%s", s)
	}
}
