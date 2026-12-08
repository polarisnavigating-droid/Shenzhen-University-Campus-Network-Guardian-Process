package account

import (
	"os"
	"path/filepath"
	"testing"
)

// 读与写必须落在同一个文件。
//
// 否则会出现"写到 A 处、读到 B 处"——
// 表现为每次启动都像没记住地址,用户得每次都传 URL。
func TestEnvReadWriteSamePath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	// 账号文件放在候选路径内(家目录是候选之一)
	acct := filepath.Join(home, "portal-account.txt")
	if err := os.WriteFile(acct, []byte(`{"username":"u","password":"p"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// 写一次,再读回来 —— 必须能读到
	if err := SaveEnv("http://10.0.0.1:8081", "5"); err != nil {
		t.Fatal(err)
	}
	env := ReadEnv()
	if env.AuthURL != "http://10.0.0.1:8081" || env.Acid != "5" {
		t.Errorf("回环失败: %+v", env)
	}

	// 记忆文件应落在账号文件同目录
	want := filepath.Join(home, ".srun_portal.json")
	if _, err := os.Stat(want); err != nil {
		t.Errorf("记忆文件应在账号文件同目录 %s: %v", want, err)
	}
}

// 账号文件不存在时,读写仍须一致(退回到平台候选路径)。
func TestEnvReadWriteConsistentWithoutAccountFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	// 不创建账号文件
	if err := SaveEnv("http://1.2.3.4", "7"); err != nil {
		t.Fatal(err)
	}
	env := ReadEnv()
	if env.AuthURL != "http://1.2.3.4" || env.Acid != "7" {
		t.Errorf("回环失败: %+v", env)
	}
}

// 账号文件在配置目录、且该目录已有记忆文件时,读写须一致(就地更新)。
//
// 行为说明:"账号文件所在目录"是唯一权威位置 ——
// 账号文件在配置目录 → 记忆文件就用配置目录那份(哪怕它内容是旧的)。
// 这比"另找一份新的"更可预测:读写永远指向同一个文件。
func TestEnvUpdatesInPlaceWhenAccountInConfigDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	// 配置目录里同时放账号文件和记忆文件
	configDir := filepath.Join(home, ".config", "srun")
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		t.Fatal(err)
	}
	acct := filepath.Join(configDir, "portal-account.txt")
	if err := os.WriteFile(acct, []byte(`{"username":"u","password":"p"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	envFile := filepath.Join(configDir, ".srun_portal.json")
	if err := os.WriteFile(envFile, []byte(`{"authURL":"http://old","acid":"0"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := SaveEnv("http://new", "1"); err != nil {
		t.Fatal(err)
	}
	// 读回来必须是新值
	env := ReadEnv()
	if env.AuthURL != "http://new" || env.Acid != "1" {
		t.Errorf("读到 %+v,应为 http://new/1", env)
	}
	// 就是在同一个文件上更新(不是另写一份)
	b, _ := os.ReadFile(envFile)
	if !containsStr(string(b), "http://new") {
		t.Errorf("应就地更新 %s,实际 %s", envFile, b)
	}
}

func containsStr(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
