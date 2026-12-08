package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"portal/internal/platform"
)

// TestSetupUIAskURLRetry 无效地址应重试,有效地址应被接受。
//
// 用 Terminal 的输入流模拟用户输入,不触碰真实认证服务器。
func TestSetupUIAskURLRetry(t *testing.T) {
	// 第一次输入无效(缺 ac_id),第二次有效
	in := strings.NewReader("https://x.edu/srun_portal_pc\nhttps://net.szu.edu.cn/srun_portal_pc?ac_id=2\n")
	var out bytes.Buffer
	term := platform.NewTerminal(in, &out)
	ui := &setupUI{term: term}

	url, err := ui.askURL()
	if err != nil {
		t.Fatal(err)
	}
	if url != "https://net.szu.edu.cn/srun_portal_pc?ac_id=2" {
		t.Errorf("得到 %q", url)
	}
	// 应有重试提示与确认回显
	s := out.String()
	if !strings.Contains(s, "ac_id") {
		t.Errorf("缺少提示信息:\n%s", s)
	}
	if !strings.Contains(s, "将使用") {
		t.Errorf("缺少回显确认:\n%s", s)
	}
}

// TestSetupUIAskURLEmpty 空输入应重试。
func TestSetupUIAskURLEmpty(t *testing.T) {
	in := strings.NewReader("\n\nhttps://x.edu/srun_portal_pc?ac_id=1\n")
	var out bytes.Buffer
	ui := &setupUI{term: platform.NewTerminal(in, &out)}

	url, err := ui.askURL()
	if err != nil {
		t.Fatal(err)
	}
	if url != "https://x.edu/srun_portal_pc?ac_id=1" {
		t.Errorf("得到 %q", url)
	}
}

// TestSetupUIAskUsernameEmpty 空学号应重试。
func TestSetupUIAskUsernameEmpty(t *testing.T) {
	in := strings.NewReader("\n  \n2025150128\n")
	var out bytes.Buffer
	ui := &setupUI{term: platform.NewTerminal(in, &out)}

	user, err := ui.askUsername()
	if err != nil {
		t.Fatal(err)
	}
	if user != "2025150128" {
		t.Errorf("得到 %q", user)
	}
}

// TestSetupUIAskPasswordMismatch 两次不一致应重问,一致则返回。
func TestSetupUIAskPasswordMismatch(t *testing.T) {
	// 第一轮:两次不同 → 重问;第二轮:两次相同 → 返回
	in := strings.NewReader("aaa\nbbb\nccc\nccc\n")
	var out bytes.Buffer
	ui := &setupUI{term: platform.NewTerminal(in, &out)}

	pw, err := ui.askPassword()
	if err != nil {
		t.Fatal(err)
	}
	if pw != "ccc" {
		t.Errorf("得到 %q, want ccc", pw)
	}
	if !strings.Contains(out.String(), "两次输入不一致") {
		t.Errorf("应提示两次输入不一致:\n%s", out.String())
	}
}

// TestSetupUIAskPasswordEmpty 空密码应重试。
func TestSetupUIAskPasswordEmpty(t *testing.T) {
	in := strings.NewReader("\nrealpass\nrealpass\n")
	var out bytes.Buffer
	ui := &setupUI{term: platform.NewTerminal(in, &out)}

	pw, err := ui.askPassword()
	if err != nil {
		t.Fatal(err)
	}
	if pw != "realpass" {
		t.Errorf("得到 %q", pw)
	}
}

// TestSetupUIExistingConfigMissing 无配置时应返回 false。
func TestSetupUIExistingConfigMissing(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, ".config"))

	var out bytes.Buffer
	ui := &setupUI{term: platform.NewTerminal(strings.NewReader(""), &out)}
	opt := &Options{AccountPath: filepath.Join(dir, "nonexistent.txt")}

	if _, _, ok := ui.existingConfig(opt); ok {
		t.Error("无账号文件时不应检测到已有配置")
	}
}

// TestSetupUIExistingConfigFound 有账号与地址时应检测到。
func TestSetupUIExistingConfigFound(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, ".config"))

	acctPath := filepath.Join(dir, "acct.txt")
	if err := os.WriteFile(acctPath, []byte(`{"username":"2025150128","password":"x"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// 记忆文件写到账号文件同目录(与 account.envPath 规则一致)
	envFile := filepath.Join(dir, ".srun_portal.json")
	if err := os.WriteFile(envFile, []byte(`{"authURL":"https://net.szu.edu.cn","acid":"2"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	ui := &setupUI{term: platform.NewTerminal(strings.NewReader(""), &out)}
	opt := &Options{AccountPath: acctPath}

	acct, url, ok := ui.existingConfig(opt)
	if !ok {
		t.Fatal("应检测到已有配置")
	}
	if acct.Username != "2025150128" {
		t.Errorf("学号 = %q", acct.Username)
	}
	if url != "https://net.szu.edu.cn" {
		t.Errorf("地址 = %q", url)
	}
}
