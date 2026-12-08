package platform

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestOSTypeAndPlatform(t *testing.T) {
	// 与 JS os.type() / os.platform() 语义对齐
	switch runtime.GOOS {
	case "windows":
		if OSType() != "Windows_NT" {
			t.Errorf("OSType = %q, want Windows_NT", OSType())
		}
		if OSPlatform() != "win32" {
			t.Errorf("OSPlatform = %q, want win32", OSPlatform())
		}
	case "linux":
		if OSType() != "Linux" {
			t.Errorf("OSType = %q, want Linux", OSType())
		}
		if OSPlatform() != "linux" {
			t.Errorf("OSPlatform = %q, want linux", OSPlatform())
		}
	case "darwin":
		if OSType() != "Darwin" {
			t.Errorf("OSType = %q, want Darwin", OSType())
		}
	}
}

func TestValidateURL(t *testing.T) {
	cases := []struct {
		raw        string
		wantOrigin string
		wantAcid   string
		wantErr    bool
	}{
		{"https://srun.example.edu.cn/srun_portal_pc?ac_id=1", "https://srun.example.edu.cn", "1", false},
		{"http://10.0.0.1:8081/srun_portal_pc?ac_id=12", "http://10.0.0.1:8081", "12", false},
		{"https://x.edu/srun_portal_pc", "", "", true},       // 缺 ac_id
		{"https://x.edu/login?ac_id=1", "", "", true},        // 路径不对
		{"ftp://x.edu/srun_portal_pc?ac_id=1", "", "", true}, // 协议不对
		{"不是URL", "", "", true},
	}
	for _, c := range cases {
		origin, acid, err := ValidateURL(c.raw)
		if c.wantErr {
			if err == nil {
				t.Errorf("ValidateURL(%q) 应报错", c.raw)
			}
			continue
		}
		if err != nil {
			t.Errorf("ValidateURL(%q) = %v", c.raw, err)
			continue
		}
		if origin != c.wantOrigin || acid != c.wantAcid {
			t.Errorf("ValidateURL(%q) = %q,%q; want %q,%q", c.raw, origin, acid, c.wantOrigin, c.wantAcid)
		}
	}
}

func TestDataDirAndAccountPath(t *testing.T) {
	dir, err := DataDir()
	if err != nil {
		t.Fatalf("DataDir: %v", err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("DataDir 未创建: %v", err)
	}
	p := AccountPath()
	if p == "" {
		t.Error("AccountPath 为空")
	}
	if !strings.HasSuffix(p, "portal-account.txt") {
		t.Errorf("AccountPath = %q, 应以 portal-account.txt 结尾", p)
	}
}

// 家目录必须是账号文件候选之一(用户常把文件放在 ~/)。
func TestAccountPathFindsHomeFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	// 家目录放一个账号文件
	acct := filepath.Join(home, "portal-account.txt")
	if err := os.WriteFile(acct, []byte(`{"username":"u","password":"p"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := AccountPath(); got != acct {
		t.Errorf("AccountPath = %q, want %q", got, acct)
	}
}

// 平台配置目录优先级高于家目录。
func TestAccountPathPrefersDataDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dataDir := filepath.Join(home, ".config", "srun")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	dataAcct := filepath.Join(dataDir, "portal-account.txt")
	if err := os.WriteFile(dataAcct, []byte(`{"username":"u","password":"p"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	homeAcct := filepath.Join(home, "portal-account.txt")
	if err := os.WriteFile(homeAcct, []byte(`{"username":"u","password":"p"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := AccountPath(); got != dataAcct {
		t.Errorf("AccountPath = %q, want %q(配置目录优先)", got, dataAcct)
	}
}

func TestLockIsExclusive(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.lock")
	l1, err := AcquireLock(path)
	if err != nil {
		t.Fatalf("首次加锁失败: %v", err)
	}
	defer l1.Release()

	// 同一进程再次加锁:flock 语义下同一 fd 可重入,但新 fd 会失败
	l2, err := AcquireLock(path)
	if err == nil {
		l2.Release()
		// 某些平台同进程重复加锁会成功;此时直接跳过断言
		t.Skip("当前平台允许同进程重复加锁,跳过排他性断言")
	}
	if err != ErrAlreadyRunning {
		t.Errorf("重复加锁错误 = %v, want ErrAlreadyRunning", err)
	}
}

func TestLockReleaseAllowsReacquire(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.lock")
	l1, err := AcquireLock(path)
	if err != nil {
		t.Fatalf("加锁失败: %v", err)
	}
	l1.Release()
	l2, err := AcquireLock(path)
	if err != nil {
		t.Fatalf("释放后应能重新加锁: %v", err)
	}
	l2.Release()
}

func TestQuotedPath(t *testing.T) {
	if IsWindows() {
		if got := QuotedPath(`C:\a b\x.exe`); got != `"C:\a b\x.exe"` {
			t.Errorf("QuotedPath = %q", got)
		}
	} else {
		if got := QuotedPath("/a b/x"); got != `'/a b/x'` {
			t.Errorf("QuotedPath = %q", got)
		}
	}
}

func TestDaemonArgs(t *testing.T) {
	got := DaemonArgs("https://x.edu/srun_portal_pc?ac_id=1")
	if len(got) != 2 || got[0] != "daemon" {
		t.Errorf("DaemonArgs = %v", got)
	}
	if got := DaemonArgs(""); len(got) != 1 || got[0] != "daemon" {
		t.Errorf("DaemonArgs(空) = %v", got)
	}
}

func TestIsTerminal(t *testing.T) {
	// 测试环境下 stdout 通常不是终端
	if IsTerminal(os.Stdout) != isTerminalStdout() {
		t.Error("IsTerminal 结果不稳定")
	}
}

func isTerminalStdout() bool {
	fi, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}
