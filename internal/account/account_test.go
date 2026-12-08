package account

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}

	// 正常
	a, err := Load(write("ok.txt", `{"username":"  20250001 ","password":"pw"}`))
	if err != nil {
		t.Fatalf("正常文件: %v", err)
	}
	if a.Username != "20250001" || a.Password != "pw" {
		t.Errorf("字段: %+v", a)
	}
	// 各种坏文件
	for name, content := range map[string]string{
		"missing":    `{}`,
		"empty_user": `{"username":"","password":"p"}`,
		"empty_pass": `{"username":"u","password":""}`,
		"bad_json":   `{username:xx}`,
		"space_user": `{"username":"   ","password":"p"}`,
	} {
		if _, err := Load(write(name, content)); err == nil {
			t.Errorf("[%s] 应报错", name)
		}
	}
	// 不存在
	if _, err := Load(filepath.Join(dir, "nope.txt")); err == nil {
		t.Error("文件不存在应报错")
	}
	// 空路径
	if _, err := Load(""); err == nil {
		t.Error("空路径应报错")
	}
}

func TestEnvRoundTrip(t *testing.T) {
	// 隔离:记忆文件查找会命中家目录,必须用临时 HOME 避免污染真实文件
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	p := EnvPath()
	if err := SaveEnv("http://10.0.0.1:8081", "1"); err != nil {
		t.Fatalf("SaveEnv: %v", err)
	}
	env := ReadEnv()
	if env.AuthURL != "http://10.0.0.1:8081" || env.Acid != "1" {
		t.Errorf("回环: %+v", env)
	}
	// 损坏文件按空处理
	if err := os.WriteFile(p, []byte("not-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if env := ReadEnv(); env.AuthURL != "" {
		t.Errorf("损坏文件应得到空值: %+v", env)
	}
}

// 记忆文件必须写到账号文件同目录 —— 否则"写的"和"读的"不是同一个文件。
func TestSaveEnvWritesNextToAccountFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	// 模拟"配置目录里放账号文件"的部署形态
	dataDir := filepath.Join(home, ".config", "srun")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	acct := filepath.Join(dataDir, "portal-account.txt")
	if err := os.WriteFile(acct, []byte(`{"username":"u","password":"p"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := SaveEnv("http://1.2.3.4", "9"); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dataDir, ".srun_portal.json")
	if _, err := os.Stat(want); err != nil {
		t.Errorf("记忆文件应写到账号文件同目录 %s: %v", want, err)
	}
	// 且能被读回
	if env := ReadEnv(); env.AuthURL != "http://1.2.3.4" || env.Acid != "9" {
		t.Errorf("回环失败: %+v", env)
	}
}
