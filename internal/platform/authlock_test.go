package platform

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// 认证锁应互斥:第二个获取者应失败或超时。
func TestAuthLockIsExclusive(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	l, err := NewAuthLock()
	if err != nil {
		t.Fatal(err)
	}
	release, err := l.Acquire(100 * time.Millisecond)
	if err != nil {
		t.Fatalf("首次加锁失败: %v", err)
	}

	// 第二个锁(不同实例,同一文件)应拿不到
	l2, err := NewAuthLock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l2.Acquire(100 * time.Millisecond); err == nil {
		t.Error("第二个持有者不应取得锁")
	}

	release()

	// 释放后应能再取
	if _, err := l2.Acquire(time.Second); err != nil {
		t.Errorf("释放后应能取得锁: %v", err)
	}
}

// 释放后必须能再次获取(锁没有泄漏)。
func TestAuthLockReleaseAllowsReacquire(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	l, _ := NewAuthLock()
	for i := 0; i < 3; i++ {
		release, err := l.Acquire(time.Second)
		if err != nil {
			t.Fatalf("第 %d 次加锁失败: %v", i+1, err)
		}
		release()
	}
}

// 认证锁文件应位于平台配置目录(不污染项目目录)。
func TestAuthLockLocation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	l, err := NewAuthLock()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(home, ".config", "srun", "portal.auth.lock")
	if l.path != want {
		t.Errorf("锁路径 = %q, want %q", l.path, want)
	}
	_ = os.Remove(want)
}
