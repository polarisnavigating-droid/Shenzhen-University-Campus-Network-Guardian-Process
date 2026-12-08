package platform

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSystemdUnitContent(t *testing.T) {
	content := SystemdUnitContent(InstallOptions{
		ExecPath: "/usr/local/bin/portal",
		Args:     []string{"daemon", "https://x.edu/srun_portal_pc?ac_id=1"},
		URL:      "https://x.edu/srun_portal_pc?ac_id=1",
	})
	checks := []string{
		"[Unit]",
		"Description=" + ServiceDisplayName,
		"After=network-online.target",
		"[Service]",
		"Type=simple",
		`Environment="PORTAL_URL=https://x.edu/srun_portal_pc?ac_id=1"`,
		"ExecStart=/usr/local/bin/portal daemon https://x.edu/srun_portal_pc?ac_id=1",
		"Restart=always",
		"RestartSec=10",
		"KillSignal=SIGTERM",
		"[Install]",
		"WantedBy=default.target",
	}
	for _, c := range checks {
		if !strings.Contains(content, c) {
			t.Errorf("unit 缺少 %q:\n%s", c, content)
		}
	}
}

func TestSystemdUnitContentNoURL(t *testing.T) {
	content := SystemdUnitContent(InstallOptions{ExecPath: "/opt/portal", Args: []string{"daemon"}})
	if strings.Contains(content, "PORTAL_URL") {
		t.Errorf("无 URL 时不应写 Environment:\n%s", content)
	}
	if !strings.Contains(content, "ExecStart=/opt/portal daemon") {
		t.Errorf("ExecStart 不正确:\n%s", content)
	}
}

func TestSystemdUnitPath(t *testing.T) {
	// 只验证路径生成逻辑,不调用 systemctl
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	p, err := systemdUnitPath()
	if err != nil {
		t.Fatalf("systemdUnitPath: %v", err)
	}
	want := filepath.Join(home, ".config", "systemd", "user", "portal.service")
	if p != want {
		t.Errorf("path = %q, want %q", p, want)
	}
	if _, err := os.Stat(filepath.Dir(p)); err != nil {
		t.Errorf("目录未创建: %v", err)
	}
}

func TestQuotedPathForService(t *testing.T) {
	// Windows 服务路径含空格必须加引号(否则 sc.exe 解析错误)
	if IsWindows() {
		got := QuotedPath(`C:\Program Files\portal.exe`)
		if !strings.HasPrefix(got, `"`) || !strings.HasSuffix(got, `"`) {
			t.Errorf("QuotedPath = %q", got)
		}
	}
}
