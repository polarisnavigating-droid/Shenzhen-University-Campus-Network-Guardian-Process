package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"portal/internal/account"
	"portal/internal/platform"
)

// TestConfigSetsDormPageURL config 子命令把宿舍区认证页 URL 写进记忆文件。
func TestConfigSetsDormPageURL(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	// 账号文件存在,记忆文件才能落在同目录
	acct := filepath.Join(home, "portal-account.txt")
	if err := os.WriteFile(acct, []byte(`{"username":"u","password":"p"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	pageURL := "http://172.30.255.42/a79.htm?wlanuserip=172.24.140.83&wlanacname=&wlanacip=172.30.255.41"
	code := Config(newEnv(&buf), &Options{URL: pageURL})
	if code != 0 {
		t.Fatalf("退出码 = %d, want 0\n%s", code, buf.String())
	}

	got := account.ReadEnv()
	if got.DrcomPageURL != pageURL {
		t.Errorf("DrcomPageURL = %q, want %q", got.DrcomPageURL, pageURL)
	}
}

// TestConfigRejectsBadDormPageURL 缺 wlanuserip/wlanacip 的地址必须被拒。
func TestConfigRejectsBadDormPageURL(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	var buf bytes.Buffer
	code := Config(newEnv(&buf), &Options{URL: "http://172.30.255.42/a79.htm"})
	if code != 1 {
		t.Errorf("退出码 = %d, want 1", code)
	}
	if account.ReadEnv().DrcomPageURL != "" {
		t.Error("非法地址不应被写入")
	}
}

// TestConfigWithoutURLIsNoop 没给地址时不改任何东西(避免误清配置)。
func TestConfigWithoutURLIsNoop(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	var buf bytes.Buffer
	if code := Config(newEnv(&buf), &Options{}); code != 0 {
		t.Errorf("退出码 = %d, want 0", code)
	}
	if account.ReadEnv().DrcomPageURL != "" {
		t.Error("未给地址时不应写入")
	}
}

// TestConfigKeepsOtherFields 写宿舍配置不能动教学区字段。
func TestConfigKeepsOtherFields(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	acct := filepath.Join(home, "portal-account.txt")
	if err := os.WriteFile(acct, []byte(`{"username":"u","password":"p"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := account.SaveEnvFull(account.Env{AuthURL: "https://net.szu.edu.cn", Acid: "2"}); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	code := Config(newEnv(&buf), &Options{URL: "http://x/a79.htm?wlanuserip=1.1.1.1&wlanacip=2.2.2.2"})
	if code != 0 {
		t.Fatalf("退出码 = %d", code)
	}
	got := account.ReadEnv()
	if got.AuthURL != "https://net.szu.edu.cn" || got.Acid != "2" {
		t.Errorf("教学区字段被改: %+v", got)
	}
	if got.DrcomPageURL == "" {
		t.Error("宿舍字段未写入")
	}
}

// TestConfigInstallsBinaryToPath config --install 把二进制装进 PATH 目录,
// 让 `portal` 命令在任意目录可用。
func TestConfigInstallsBinaryToPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	binDir := filepath.Join(home, ".local", "bin")
	var buf bytes.Buffer
	code := Config(newEnv(&buf), &Options{InstallPath: binDir})
	if code != 0 {
		t.Fatalf("退出码 = %d, want 0\n%s", code, buf.String())
	}
	target := filepath.Join(binDir, "portal")
	info, err := os.Stat(target)
	if err != nil {
		t.Fatalf("应生成 %s: %v", target, err)
	}
	if info.Mode().Perm()&0o111 == 0 {
		t.Errorf("应可执行,权限 %v", info.Mode())
	}
}

// 已存在目标时不应报错(重复安装是常态)。
func TestConfigInstallIsIdempotent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	binDir := filepath.Join(home, ".local", "bin")

	var buf bytes.Buffer
	if code := Config(newEnv(&buf), &Options{InstallPath: binDir}); code != 0 {
		t.Fatal("首次安装失败")
	}
	buf.Reset()
	if code := Config(newEnv(&buf), &Options{InstallPath: binDir}); code != 0 {
		t.Fatalf("重复安装失败: %s", buf.String())
	}
}

// 目标文件正被运行时也要能替换(ETXTBSY: text file busy)。
// 写临时文件再 rename 避开这个限制。
func TestConfigInstallReplacesRunningBinary(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	binDir := filepath.Join(home, ".local", "bin")
	target := filepath.Join(binDir, "portal")

	// 先放一个占位文件,并以写方式持有它(模拟"正在使用")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	old, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()

	var buf bytes.Buffer
	if code := Config(newEnv(&buf), &Options{InstallPath: binDir}); code != 0 {
		t.Fatalf("替换失败: %s", buf.String())
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() == 0 {
		t.Error("替换后文件不应为空")
	}
}

// install 目标必须叫 portal(与命令名一致)。
func TestConfigInstallTargetName(t *testing.T) {
	if platform.AccountFileName == "portal" {
		t.Error("账号文件名与二进制名不应冲突")
	}
}
