package daemon

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func newTestDedupe(t *testing.T, window time.Duration) (*dedupeLogger, *bytes.Buffer) {
	t.Helper()
	buf := &bytes.Buffer{}
	h := slog.New(slog.NewJSONHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	d := newDedupeLogger(h, window)
	return d, buf
}

func TestDedupeSuppressesRepeatedErrors(t *testing.T) {
	d, buf := newTestDedupe(t, time.Minute)
	err := errors.New("connection refused")

	for i := 0; i < 10; i++ {
		d.Error("认证失败", err, "连续失败", i)
	}
	// 窗口内的重复错误只应记录 1 次
	if n := strings.Count(buf.String(), "认证失败"); n != 1 {
		t.Errorf("重复错误应只记一次,实际 %d 次:\n%s", n, buf.String())
	}
}

func TestDedupeAllowsDifferentErrors(t *testing.T) {
	d, buf := newTestDedupe(t, time.Minute)
	d.Error("认证失败", errors.New("错误A"))
	d.Error("认证失败", errors.New("错误B"))
	d.Error("状态检查失败", errors.New("错误A"))
	if n := strings.Count(buf.String(), "\"msg\""); n != 3 {
		t.Errorf("不同错误应分别记录,实际 %d 条:\n%s", n, buf.String())
	}
}

func TestDedupeEmitsAfterWindow(t *testing.T) {
	d, buf := newTestDedupe(t, 100*time.Millisecond)
	err := errors.New("boom")

	d.Error("认证失败", err)
	// 推进时钟,超出窗口
	d.now = func() time.Time { return time.Now().Add(200 * time.Millisecond) }
	d.Error("认证失败", err)

	if n := strings.Count(buf.String(), "认证失败"); n != 2 {
		t.Errorf("超出窗口后应再次记录,实际 %d 条:\n%s", n, buf.String())
	}
	if !strings.Contains(buf.String(), "累计次数") {
		t.Errorf("应带累计次数:\n%s", buf.String())
	}
}

func TestDedupeZeroWindowNoSuppression(t *testing.T) {
	d, buf := newTestDedupe(t, 0)
	err := errors.New("boom")
	for i := 0; i < 3; i++ {
		d.Error("认证失败", err)
	}
	if n := strings.Count(buf.String(), "认证失败"); n != 3 {
		t.Errorf("窗口为 0 时不应抑制,实际 %d 条", n)
	}
}

func TestDedupeFlushOnDifferentError(t *testing.T) {
	d, buf := newTestDedupe(t, time.Minute)
	d.Error("认证失败", errors.New("A"))
	d.Error("认证失败", errors.New("A"))
	// 换成别的错误 → 触发 flush,汇总前一条
	d.Error("状态检查失败", errors.New("B"))
	if !strings.Contains(buf.String(), "重复出现") {
		t.Errorf("切换错误时应输出汇总:\n%s", buf.String())
	}
}
