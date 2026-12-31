package cmd

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newEnv(buf *bytes.Buffer) *Env {
	return &Env{Stdout: buf, Stderr: buf}
}

func TestTrimSpace(t *testing.T) {
	cases := map[string]string{
		"  https://x.edu/a  ": "https://x.edu/a",
		`"https://x.edu/a"`:   "https://x.edu/a",
		`'https://x.edu/a'`:   "https://x.edu/a",
		"https://x.edu/a":     "https://x.edu/a",
	}
	for in, want := range cases {
		if got := trimSpace(in); got != want {
			t.Errorf("trimSpace(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestResolveTargetFromEnv(t *testing.T) {
	// 记忆文件不存在时:无 URL 应报错
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	// 隔离记忆文件路径(account.EnvPath 用 os.UserHomeDir)
	if _, _, err := resolveTarget(""); err == nil {
		t.Error("无 URL 且无记忆文件时应报错")
	}
	// 带 URL 应解析出 origin 与 acid
	origin, acid, err := resolveTarget("https://x.edu/srun_portal_pc?ac_id=7")
	if err != nil {
		t.Fatalf("resolveTarget: %v", err)
	}
	if origin != "https://x.edu" || acid != "7" {
		t.Errorf("got %q,%q", origin, acid)
	}
	// 非法 URL 应报错
	if _, _, err := resolveTarget("not-a-url"); err == nil {
		t.Error("非法 URL 应报错")
	}
}

func TestCheckCommand(t *testing.T) {
	dir := t.TempDir()
	acctPath := filepath.Join(dir, "portal-account.txt")
	if err := os.WriteFile(acctPath, []byte(`{"username":"20250001","password":"pw"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// 隔离 HOME —— check 会显示记忆文件与日志路径,不加隔离会读到用户真实文件
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, ".config"))

	var buf bytes.Buffer
	env := newEnv(&buf)
	opt := &Options{AccountPath: acctPath}

	if code := Check(env, opt); code != 0 {
		t.Errorf("Check 退出码 = %d, want 0", code)
	}
	out := buf.String()
	if !strings.Contains(out, "账号文件检查") && !strings.Contains(out, "账号文件:") {
		t.Errorf("输出 = %q", out)
	}
	// 应显示三条路径信息,便于排查
	for _, want := range []string{"账号文件:", "记忆文件:", "日志文件:", "模式:"} {
		if !strings.Contains(out, want) {
			t.Errorf("输出缺少 %q:\n%s", want, out)
		}
	}
	// 缺文件应返回 1
	opt2 := &Options{AccountPath: filepath.Join(dir, "nope.txt")}
	buf.Reset()
	if code := Check(env, opt2); code != 1 {
		t.Errorf("缺文件时退出码 = %d, want 1", code)
	}
}

func TestCheckBadAccountFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "portal-account.txt")
	if err := os.WriteFile(p, []byte(`{"username":"","password":""}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if code := Check(newEnv(&buf), &Options{AccountPath: p}); code != 1 {
		t.Errorf("退出码 = %d, want 1", code)
	}
}

func TestLoginWithoutURLFails(t *testing.T) {
	// SSID 探测必须打桩:测试机可能真连着宿舍 WiFi,
	// 不打桩会走到 Dr.COM 路径发真实网络请求
	stubSSID(t, "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	var buf bytes.Buffer
	code := Login(context.Background(), newEnv(&buf), &Options{Timeout: time.Second})
	if code != 1 {
		t.Errorf("退出码 = %d, want 1", code)
	}
}
