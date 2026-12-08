package platform

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRotateLogNoFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x.log")
	if err := RotateLog(p, 1024, 3); err != nil {
		t.Errorf("文件不存在时不应报错: %v", err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Error("不应创建文件")
	}
}

func TestRotateLogUnderLimit(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x.log")
	if err := os.WriteFile(p, []byte("small"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RotateLog(p, 1024, 3); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if string(b) != "small" {
		t.Errorf("未超限不应轮转,内容 = %q", b)
	}
	if _, err := os.Stat(p + ".1"); !os.IsNotExist(err) {
		t.Error("不应产生 .1 备份")
	}
}

func TestRotateLogOverLimit(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x.log")
	big := strings.Repeat("A", 2048)
	if err := os.WriteFile(p, []byte(big), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RotateLog(p, 1024, 3); err != nil {
		t.Fatal(err)
	}
	// 当前文件应为空
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("当前文件应被重建: %v", err)
	}
	if len(b) != 0 {
		t.Errorf("当前文件应为空,实际 %d 字节", len(b))
	}
	// .1 应保存原内容
	b1, err := os.ReadFile(p + ".1")
	if err != nil {
		t.Fatalf("应生成 .1: %v", err)
	}
	if len(b1) != 2048 {
		t.Errorf(".1 内容长度 = %d, want 2048", len(b1))
	}
}

func TestRotateLogKeepsNGenerations(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x.log")
	// 连续轮转 5 次,keep=2 → 只应保留 .1 .2
	for i := 0; i < 5; i++ {
		if err := os.WriteFile(p, []byte(strings.Repeat("A", 2048)), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := RotateLog(p, 1024, 2); err != nil {
			t.Fatal(err)
		}
	}
	for _, suffix := range []string{".1", ".2"} {
		if _, err := os.Stat(p + suffix); err != nil {
			t.Errorf("应保留 %s: %v", suffix, err)
		}
	}
	if _, err := os.Stat(p + ".3"); !os.IsNotExist(err) {
		t.Error("超过 keep 的 .3 应被删除")
	}
}

func TestRotateLogDisabled(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x.log")
	if err := os.WriteFile(p, []byte(strings.Repeat("A", 9999)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RotateLog(p, 0, 3); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p + ".1"); !os.IsNotExist(err) {
		t.Error("maxBytes<=0 时不应轮转")
	}
}

func TestCleanOrphanLogs(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x.log")
	for _, name := range []string{"x.log", "x.log.1", "x.log.2", "x.log.9", "x.log.abc", "other.log"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	CleanOrphanLogs(p, 2)
	if _, err := os.Stat(p + ".2"); err != nil {
		t.Errorf(".2 应保留: %v", err)
	}
	if _, err := os.Stat(p + ".9"); !os.IsNotExist(err) {
		t.Error(".9 应被清理")
	}
	if _, err := os.Stat(p + ".abc"); err != nil {
		t.Error(".abc 非数字后缀,不应清理")
	}
	if _, err := os.Stat(filepath.Join(dir, "other.log")); err != nil {
		t.Error("无关文件不应被清理")
	}
}

func TestTotalLogSize(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x.log")
	if err := os.WriteFile(p, []byte("12345"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p+".1", []byte("123"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := TotalLogSize(p, 3); got != 8 {
		t.Errorf("TotalLogSize = %d, want 8", got)
	}
}
