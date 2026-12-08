package platform

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// InstallOptions 是安装自启服务所需的参数。
type InstallOptions struct {
	ExecPath string   // 可执行文件绝对路径
	Args     []string // 启动参数(通常是 daemon [URL])
	URL      string   // 认证地址(写入 unit 的 Environment)
	NoEnable bool     // 只生成配置文件,不执行 enable/start(供预览或受限环境使用)
}

// Install 安装并启用开机自启服务。
//
//	Linux:   写 ~/.config/systemd/user/portal.service + systemctl --user enable --now
//	Windows: 优先尝试注册为 Windows 服务(sc.exe,需管理员);
//	         无权限时降级为注册表 Run 键(免管理员,登录后自启)。
//
// NoEnable 为真时只写配置文件,不启动服务。
func Install(opt InstallOptions) error {
	if IsWindows() {
		return installWindows(opt)
	}
	return installSystemd(opt)
}

// Uninstall 卸载自启服务(尽力清理,逐项不报错地尝试)。
func Uninstall() error {
	if IsWindows() {
		return uninstallWindows()
	}
	return uninstallSystemd()
}

// Status 返回服务自启状态描述(用于 status 子命令的附加信息)。
func Status() string {
	if IsWindows() {
		return windowsServiceStatus()
	}
	return systemdStatus()
}

// ---------------------------------------------------------------------------
// Linux: systemd --user
// ---------------------------------------------------------------------------

const systemdUnitName = ServiceName + ".service"

func systemdUnitPath() (string, error) {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".config")
	}
	dir := filepath.Join(base, "systemd", "user")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return filepath.Join(dir, systemdUnitName), nil
}

// SystemdUnitContent 生成 systemd user unit 的文本内容(纯函数,可独立测试)。
func SystemdUnitContent(opt InstallOptions) string {
	var b strings.Builder
	b.WriteString("[Unit]\n")
	b.WriteString("Description=" + ServiceDisplayName + "\n")
	b.WriteString("After=network-online.target\n")
	b.WriteString("Wants=network-online.target\n\n")
	b.WriteString("[Service]\n")
	b.WriteString("Type=simple\n")
	if opt.URL != "" {
		b.WriteString("Environment=\"PORTAL_URL=" + opt.URL + "\"\n")
	}
	execLine := opt.ExecPath
	for _, a := range opt.Args {
		execLine += " " + a
	}
	b.WriteString("ExecStart=" + execLine + "\n")
	b.WriteString("Restart=always\n")
	b.WriteString("RestartSec=10\n")
	b.WriteString("KillSignal=SIGTERM\n")
	b.WriteString("TimeoutStopSec=15\n\n")
	b.WriteString("[Install]\n")
	b.WriteString("WantedBy=default.target\n")
	return b.String()
}

func installSystemd(opt InstallOptions) error {
	path, err := systemdUnitPath()
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(SystemdUnitContent(opt)), 0o644); err != nil {
		return fmt.Errorf("写入 systemd unit 失败: %w", err)
	}
	if opt.NoEnable {
		return nil
	}
	if _, err := exec.LookPath("systemctl"); err != nil {
		return fmt.Errorf("已写入 %s,但系统未安装 systemd,无法自动启用(请手动: systemctl --user enable %s)", path, systemdUnitName)
	}
	if out, err := exec.Command("systemctl", "--user", "daemon-reload").CombinedOutput(); err != nil {
		return fmt.Errorf("systemctl daemon-reload 失败: %v: %s", err, strings.TrimSpace(string(out)))
	}
	if out, err := exec.Command("systemctl", "--user", "enable", "--now", systemdUnitName).CombinedOutput(); err != nil {
		return fmt.Errorf("启用服务失败: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func uninstallSystemd() error {
	if _, err := exec.LookPath("systemctl"); err == nil {
		_ = exec.Command("systemctl", "--user", "disable", "--now", systemdUnitName).Run() //nolint:errcheck
	}
	path, err := systemdUnitPath()
	if err == nil {
		_ = os.Remove(path) //nolint:errcheck
	}
	return nil
}

func systemdStatus() string {
	if _, err := exec.LookPath("systemctl"); err != nil {
		return "未检测到 systemd"
	}
	out, err := exec.Command("systemctl", "--user", "is-enabled", systemdUnitName).CombinedOutput()
	if err != nil {
		return "未启用"
	}
	state := strings.TrimSpace(string(out))
	out2, err2 := exec.Command("systemctl", "--user", "is-active", systemdUnitName).CombinedOutput()
	if err2 != nil {
		return state
	}
	return state + " / " + strings.TrimSpace(string(out2))
}

// ---------------------------------------------------------------------------
// Windows
//
// 只实现「登录自启」(注册表 Run 键),不实现原生 Windows 服务。
//
// 原因:原生服务需要实现 SCM 生命周期接口(StartServiceCtrlDispatcher +
// SERVICE_TABLE_ENTRY + 控制事件处理),否则服务管理器启动它后无法正常
// 停止,会留下僵留进程。用 sc.exe create 注册控制台程序是"半吊子服务",
// 比老老实实用登录自启更糟。
//
// 若将来需要原生服务:新增 internal/platform/winservice.go,用
// golang.org/x/sys/windows 或直接 syscall 调 advapi32 的 RegisterServiceCtrlHandler。
// ---------------------------------------------------------------------------

func installWindows(opt InstallOptions) error {
	// 路径含空格时必须加引号,否则命令行解析会把它拆开
	binPath := QuotedPath(opt.ExecPath)
	for _, a := range opt.Args {
		binPath += " " + a
	}
	return regAddRun(binPath)
}

// regAddRun 写入注册表 Run 键,实现登录后自启(免管理员)。
func regAddRun(binPath string) error {
	const key = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`
	out, err := exec.Command("reg.exe", "add", key, "/v", ServiceName, "/t", "REG_SZ", "/d", binPath, "/f").CombinedOutput()
	if err != nil {
		return fmt.Errorf("写入注册表 Run 键失败: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func uninstallWindows() error {
	const key = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`
	out, err := exec.Command("reg.exe", "delete", key, "/v", ServiceName, "/f").CombinedOutput()
	if err != nil {
		// 键不存在也算成功(本来就没装)
		if strings.Contains(strings.ToLower(string(out)), "cannot find") {
			return nil
		}
		return fmt.Errorf("删除注册表 Run 键失败: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// windowsServiceStatus 查询注册表 Run 键状态。
func windowsServiceStatus() string {
	const key = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`
	out, err := exec.Command("reg.exe", "query", key, "/v", ServiceName).CombinedOutput()
	if err != nil {
		return "未注册(登录自启未配置)"
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, ServiceName) {
			return "已注册(登录后自启)"
		}
	}
	return "已注册(登录后自启)"
}
