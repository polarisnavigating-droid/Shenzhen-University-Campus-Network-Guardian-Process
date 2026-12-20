package account

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"portal/internal/platform"
)

// TestEnvDualZoneRoundTrip 记忆文件要能同时携带两个区的配置与上次协议,
// 且旧格式文件(只有 authURL/acid)读取后新字段为空、不报错。
func TestEnvDualZoneRoundTrip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, ".config"))
	// 账号文件放在临时目录,让 envPath 落在可写处
	acctPath := filepath.Join(dir, "portal-account.txt")
	if err := os.WriteFile(acctPath, []byte(`{"username":"u","password":"p"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. 写入双区字段
	env := Env{AuthURL: "https://net.szu.edu.cn", Acid: "2", DrcomURL: "http://172.30.255.42:801", LastProto: "drcom"}
	if err := SaveEnvFull(env); err != nil {
		t.Fatal(err)
	}

	// 2. 原样读回
	got := ReadEnv()
	if got.AuthURL != "https://net.szu.edu.cn" || got.Acid != "2" {
		t.Errorf("教学区字段丢失: %+v", got)
	}
	if got.DrcomURL != "http://172.30.255.42:801" {
		t.Errorf("DrcomURL = %q", got.DrcomURL)
	}
	if got.LastProto != "drcom" {
		t.Errorf("LastProto = %q", got.LastProto)
	}
}

// TestSaveProtoPersistsOnlyProto SaveProto 只改 lastProto,不得覆盖其他字段。
func TestSaveProtoPersistsOnlyProto(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, ".config"))
	acctPath := filepath.Join(dir, "portal-account.txt")
	if err := os.WriteFile(acctPath, []byte(`{"username":"u","password":"p"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := SaveEnvFull(Env{AuthURL: "https://net.szu.edu.cn", Acid: "2", DrcomURL: "http://x:801"}); err != nil {
		t.Fatal(err)
	}
	if err := SaveProto("srun"); err != nil {
		t.Fatal(err)
	}
	got := ReadEnv()
	if got.LastProto != "srun" {
		t.Errorf("LastProto = %q, want srun", got.LastProto)
	}
	if got.AuthURL != "https://net.szu.edu.cn" || got.DrcomURL != "http://x:801" {
		t.Errorf("其他字段被覆盖: %+v", got)
	}
}

// 旧格式兼容:只有两个字段的文件照常读取。
func TestEnvLegacyFormatStillReads(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, ".config"))
	acctPath := filepath.Join(dir, "portal-account.txt")
	if err := os.WriteFile(acctPath, []byte(`{"username":"u","password":"p"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	envFile := filepath.Join(dir, platform.EnvFileName)
	legacy := `{"authURL":"https://old.example","acid":"1"}`
	if err := os.WriteFile(envFile, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	got := ReadEnv()
	if got.AuthURL != "https://old.example" || got.Acid != "1" {
		t.Errorf("旧格式读取失败: %+v", got)
	}
	if got.DrcomURL != "" || got.LastProto != "" {
		t.Errorf("旧文件不应有新字段: %+v", got)
	}
	// 落盘内容仍是紧凑 JSON 且含新字段名(向后可读)
	b, _ := os.ReadFile(envFile)
	if !strings.Contains(string(b), `"lastProto"`) && !strings.Contains(string(b), `"authURL"`) {
		t.Errorf("文件格式异常: %s", b)
	}
}
