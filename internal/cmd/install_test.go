package cmd

import (
	"strings"
	"testing"

	"portal/internal/platform"
)

// TestSystemdUnitHasNoHardcodedURL 双区模式下守护进程要按 SSID 自选协议,
// ExecStart 不该写死某个区的认证页 URL —— 写死了就等于把守护绑死在那一区。
func TestSystemdUnitHasNoHardcodedURL(t *testing.T) {
	content := platform.SystemdUnitContent(platform.InstallOptions{
		ExecPath: "/usr/local/bin/portal",
		Args:     platform.DaemonArgs(""), // 不带 URL
	})
	if strings.Contains(content, "srun_portal_pc") {
		t.Errorf("ExecStart 不该写死 srun 认证页 URL:\n%s", content)
	}
	if !strings.Contains(content, "ExecStart=/usr/local/bin/portal daemon") {
		t.Errorf("ExecStart 应为 `portal daemon`:\n%s", content)
	}
}

// Env 里的 PORTAL_URL 也只是教学区的 —— 写进 unit 会覆盖双区判定。
func TestSystemdUnitOmitsEnvURLWhenEmpty(t *testing.T) {
	content := platform.SystemdUnitContent(platform.InstallOptions{
		ExecPath: "/usr/local/bin/portal",
		Args:     platform.DaemonArgs(""),
		URL:      "",
	})
	if strings.Contains(content, "PORTAL_URL") {
		t.Errorf("不该写死 PORTAL_URL 环境变量:\n%s", content)
	}
}

// 显式给了 URL 时仍要写进去(单区/便携/自定义场景需要)。
func TestSystemdUnitKeepsExplicitURL(t *testing.T) {
	content := platform.SystemdUnitContent(platform.InstallOptions{
		ExecPath: "/usr/local/bin/portal",
		Args:     platform.DaemonArgs("https://x.edu/srun_portal_pc?ac_id=1"),
		URL:      "https://x.edu/srun_portal_pc?ac_id=1",
	})
	if !strings.Contains(content, "PORTAL_URL=https://x.edu/srun_portal_pc?ac_id=1") {
		t.Errorf("显式 URL 应保留:\n%s", content)
	}
}
