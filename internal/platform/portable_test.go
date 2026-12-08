package platform

import (
	"os"
	"path/filepath"
	"testing"
)

// 便携模式:只看可执行文件同目录,不回退到其他位置。
func TestPortableModeRestrictsCandidates(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	// 先在别处放一个同名文件,确认非便携模式能找到它
	acct := filepath.Join(home, "portal-account.txt")
	if err := os.WriteFile(acct, []byte(`{"username":"u","password":"p"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	Portable = false
	if got := AccountPath(); got != acct {
		t.Fatalf("非便携模式应找到家目录的文件,got %q", got)
	}

	// 便携模式:即使家目录有文件,也只认可执行文件同目录
	Portable = true
	defer func() { Portable = false }()
	got := AccountPath()
	if got == acct {
		t.Error("便携模式不应回退到家目录")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Skip("无法获取可执行文件路径")
	}
	want := filepath.Join(filepath.Dir(exe), "portal-account.txt")
	if got != want {
		t.Errorf("便携模式路径 = %q, want %q", got, want)
	}
}

// 便携模式下运行数据也在可执行文件同目录。
func TestPortableRuntimeDataPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	Portable = true
	defer func() { Portable = false }()

	exe, err := os.Executable()
	if err != nil {
		t.Skip("无法获取可执行文件路径")
	}
	exeDir := filepath.Dir(exe)

	logPath, err := LogPath()
	if err != nil {
		t.Fatal(err)
	}
	if logPath != filepath.Join(exeDir, "portal.log") {
		t.Errorf("便携模式日志路径 = %q, want %q", logPath, filepath.Join(exeDir, "portal.log"))
	}
	lockPath, err := LockPath()
	if err != nil {
		t.Fatal(err)
	}
	if lockPath != filepath.Join(exeDir, "portal.lock") {
		t.Errorf("便携模式锁路径 = %q", lockPath)
	}
}

// 非便携模式:运行数据在平台配置目录。
func TestStandardRuntimeDataPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	Portable = false
	logPath, err := LogPath()
	if err != nil {
		t.Fatal(err)
	}
	if logPath != filepath.Join(home, ".config", "srun", "portal.log") {
		t.Errorf("标准模式日志路径 = %q", logPath)
	}
}
