package platform

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 配置文件的查找顺序必须稳定:
// 可执行文件同目录 → 上级目录 → 平台配置目录 → 家目录 → 当前目录
func TestConfigCandidatesOrder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	cands := ConfigCandidates("x.json")
	if len(cands) < 4 {
		t.Fatalf("候选过少: %v", cands)
	}
	// 第一个应是可执行文件同目录
	exe, err := os.Executable()
	if err != nil {
		t.Skip("无法获取可执行文件路径")
	}
	exeDir := filepath.Dir(exe)
	if cands[0] != filepath.Join(exeDir, "x.json") {
		t.Errorf("候选[0] = %q, want %q", cands[0], filepath.Join(exeDir, "x.json"))
	}
	// 第二个应是上级目录
	if cands[1] != filepath.Join(filepath.Dir(exeDir), "x.json") {
		t.Errorf("候选[1] = %q, want %q", cands[1], filepath.Join(filepath.Dir(exeDir), "x.json"))
	}
	// 家目录必须在候选里
	found := false
	for _, c := range cands {
		if c == filepath.Join(home, "x.json") {
			found = true
		}
	}
	if !found {
		t.Errorf("家目录应在候选中: %v", cands)
	}
	// 候选不应重复
	seen := map[string]bool{}
	for _, c := range cands {
		if seen[c] {
			t.Errorf("候选重复: %q", c)
		}
		seen[c] = true
	}
}

// FindConfig 返回第一个存在的候选;都不存在时返回首选位置。
func TestFindConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	// 家目录放一个,应被找到
	name := "findme-1.json"
	homeFile := filepath.Join(home, name)
	if err := os.WriteFile(homeFile, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := FindConfig(name); got != homeFile {
		t.Errorf("FindConfig = %q, want %q", got, homeFile)
	}

	// 都不存在 → 返回首选(非空即可)
	missing := "definitely-missing-xyz.json"
	got := FindConfig(missing)
	if got == "" {
		t.Error("不存在时应返回首选位置")
	}
	if !strings.HasSuffix(got, missing) {
		t.Errorf("返回值应为目标文件: %q", got)
	}
}

// 账号文件与记忆文件使用同一套查找规则。
func TestAccountAndEnvUseSameRules(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	acctCands := ConfigCandidates(AccountFileName)
	envCands := ConfigCandidates(EnvFileName)
	if len(acctCands) != len(envCands) {
		t.Errorf("两类文件候选数不同: %d vs %d", len(acctCands), len(envCands))
	}
	for i := range acctCands {
		if filepath.Dir(acctCands[i]) != filepath.Dir(envCands[i]) {
			t.Errorf("第 %d 个候选目录不一致: %q vs %q", i, acctCands[i], envCands[i])
		}
	}
}
