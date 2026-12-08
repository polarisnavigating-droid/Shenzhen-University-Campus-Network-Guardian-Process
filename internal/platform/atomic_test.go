package platform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteFileAtomic(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "cfg.json")
	if err := WriteFileAtomic(p, []byte(`{"a":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{"a":1}` {
		t.Errorf("内容 = %q", b)
	}
	// 权限应为 0600
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if perm := fi.Mode().Perm(); perm != 0o600 {
		t.Errorf("权限 = %o, want 600", perm)
	}
	// 不应残留临时文件
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("目录应只有目标文件,实际 %d 个", len(entries))
	}
}

// 覆盖已有文件也应正确。
func TestWriteFileAtomicOverwrite(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "cfg.json")
	if err := os.WriteFile(p, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomic(p, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if string(b) != "new" {
		t.Errorf("内容 = %q, want new", b)
	}
}

// 目标目录不存在时应报错,而不是静默失败。
func TestWriteFileAtomicMissingDir(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "nonexistent", "cfg.json")
	if err := WriteFileAtomic(p, []byte("x"), 0o600); err == nil {
		t.Error("目录不存在应报错")
	}
}
