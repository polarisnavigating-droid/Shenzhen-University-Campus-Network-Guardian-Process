package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"portal/internal/account"
	"portal/internal/platform"
)

// TestValidateAuthURL 覆盖地址格式校验的各分支。
func TestValidateAuthURL(t *testing.T) {
	cases := []struct {
		url     string
		wantErr bool
	}{
		{"https://net.szu.edu.cn/srun_portal_pc?ac_id=2", false},
		{"http://10.0.0.1:8081/srun_portal_pc?ac_id=1", false},
		{"https://x.edu/srun_portal_mobile?ac_id=1", false}, // 其他 srun_portal 变体也接受
		{"net.szu.edu.cn/srun_portal_pc?ac_id=2", true},     // 缺协议
		{"https://x.edu/login?ac_id=1", true},               // 缺 /srun_portal 路径
		{"https://x.edu/srun_portal_pc", true},              // 缺 ac_id
		{"", true},
	}
	for _, c := range cases {
		got := validateAuthURL(c.url)
		if (got != "") != c.wantErr {
			t.Errorf("validateAuthURL(%q) = %q, wantErr=%v", c.url, got, c.wantErr)
		}
	}
}

// TestSetupRequiresTTY 非交互环境应报错而非卡住。
func TestSetupRequiresTTY(t *testing.T) {
	if platform.IsInteractive() {
		t.Skip("当前是交互式终端,跳过")
	}
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, ".config"))

	var buf bytes.Buffer
	env := &Env{Stdout: &buf, Stderr: &buf}
	opt := &Options{AccountPath: filepath.Join(dir, "acct.txt")}

	if code := Setup(t.Context(), env, opt); code != 1 {
		t.Errorf("退出码 = %d, want 1", code)
	}
	if !strings.Contains(buf.String(), "交互式终端") {
		t.Errorf("输出应说明需要交互终端:\n%s", buf.String())
	}
}

// TestAccountSaveRoundTrip 账号写入后能被读回,权限为 0600。
func TestAccountSaveRoundTrip(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "portal-account.txt")

	acct := &account.Account{Username: "  2025150128  ", Password: "s3cret"}
	if err := account.Save(p, acct); err != nil {
		t.Fatal(err)
	}
	got, err := account.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if got.Username != "2025150128" {
		t.Errorf("用户名 = %q(应去掉首尾空白)", got.Username)
	}
	if got.Password != "s3cret" {
		t.Errorf("密码读回不一致")
	}

	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if perm := fi.Mode().Perm(); perm != 0o600 {
		t.Errorf("权限 = %o, want 600", perm)
	}
}

// TestAccountSaveRejectsIncomplete 空用户名或空密码应报错。
func TestAccountSaveRejectsIncomplete(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "acct.txt")
	if err := account.Save(p, &account.Account{Username: "", Password: "x"}); err == nil {
		t.Error("空用户名应报错")
	}
	if err := account.Save(p, &account.Account{Username: "u", Password: ""}); err == nil {
		t.Error("空密码应报错")
	}
	if err := account.Save("", &account.Account{Username: "u", Password: "p"}); err == nil {
		t.Error("空路径应报错")
	}
}

// TestAccountSaveIsAtomic 写入不应留下临时文件残留。
func TestAccountSaveIsAtomic(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "acct.txt")
	for i := 0; i < 3; i++ {
		if err := account.Save(p, &account.Account{Username: "u", Password: "p"}); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("目录应只有目标文件,实际: %v", names)
	}
}

// TestTerminalLine 读行与去空白。
func TestTerminalLine(t *testing.T) {
	term := platform.NewTerminal(strings.NewReader("  hello  \nworld\n"), &bytes.Buffer{})
	s, err := term.Line("> ")
	if err != nil {
		t.Fatal(err)
	}
	if s != "hello" {
		t.Errorf("读到 %q, want hello", s)
	}
	s2, err := term.Line("> ")
	if err != nil {
		t.Fatal(err)
	}
	if s2 != "world" {
		t.Errorf("读到 %q, want world", s2)
	}
}

// TestTerminalConfirm 回车取默认值,y/n 正常解析。
func TestTerminalConfirm(t *testing.T) {
	cases := []struct {
		input string
		def   bool
		want  bool
	}{
		{"\n", true, true},
		{"\n", false, false},
		{"y\n", false, true},
		{"Y\n", false, true},
		{"n\n", true, false},
		{"N\n", true, false},
		{"yes\n", false, true},
		{"no\n", true, false},
	}
	for _, c := range cases {
		term := platform.NewTerminal(strings.NewReader(c.input), &bytes.Buffer{})
		got, err := term.Confirm("?", c.def)
		if err != nil {
			t.Fatal(err)
		}
		if got != c.want {
			t.Errorf("输入 %q 默认 %v → %v, want %v", strings.TrimSpace(c.input), c.def, got, c.want)
		}
	}
}

// TestTerminalConfirmInvalid 非法输入应重新询问。
func TestTerminalConfirmInvalid(t *testing.T) {
	term := platform.NewTerminal(strings.NewReader("x\ny\n"), &bytes.Buffer{})
	got, err := term.Confirm("?", false)
	if err != nil {
		t.Fatal(err)
	}
	if !got {
		t.Error("应重试并接受 y")
	}
}
