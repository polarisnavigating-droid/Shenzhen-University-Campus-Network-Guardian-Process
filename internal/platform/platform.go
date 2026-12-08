// Package platform 收敛所有平台差异:路径约定、登录参数取值、单实例锁、
// 服务安装与信号处理。上层代码不出现任何 runtime.GOOS 分支。
package platform

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// IsWindows 报告当前是否 Windows。
func IsWindows() bool { return runtime.GOOS == "windows" }

// DataDir 返回平台约定的用户配置目录:
//
//	Windows: %APPDATA%\srun
//	Unix:    $XDG_CONFIG_HOME/srun 或 ~/.config/srun
//
// 目录不存在时会被创建。
func DataDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	var base string
	if IsWindows() {
		base = os.Getenv("APPDATA")
		if base == "" {
			base = filepath.Join(home, "AppData", "Roaming")
		}
	} else {
		base = os.Getenv("XDG_CONFIG_HOME")
		if base == "" {
			base = filepath.Join(home, ".config")
		}
	}
	dir := filepath.Join(base, "srun")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

// AccountPath 返回账号文件路径。
// 候选顺序见 configCandidates:可执行文件同目录 → 上级目录 → 平台配置目录 → 家目录 → 当前目录。
// 返回第一个存在的;都不存在时返回优先级最高的那个(用于报错提示)。
func AccountPath() string {
	return FindConfig(AccountFileName)
}

// AccountFileName 是账号文件名(与原版 portal 保持一致)。
const AccountFileName = "portal-account.txt"

// EnvFileName 是认证地址记忆文件名(与原版 portal 保持一致)。
const EnvFileName = ".srun_portal.json"

// EnvPath 返回认证地址记忆文件路径,查找规则与账号文件一致。
func EnvPath() string {
	return FindConfig(EnvFileName)
}

// LockPath 返回单实例锁文件路径(运行时数据,便携模式下在可执行文件同目录)。
func LockPath() (string, error) {
	return RuntimeDataPath("portal.lock")
}

// LogPath 返回默认日志文件路径(运行时数据,便携模式下在可执行文件同目录)。
func LogPath() (string, error) {
	return RuntimeDataPath("portal.log")
}

// OSType 返回登录参数 os 的取值,与 JS 的 os.type() 语义对齐。
func OSType() string {
	switch runtime.GOOS {
	case "windows":
		return "Windows_NT"
	case "darwin":
		return "Darwin"
	case "linux":
		return "Linux"
	default:
		return runtime.GOOS
	}
}

// OSPlatform 返回登录参数 name 的取值,与 JS 的 os.platform() 语义对齐。
func OSPlatform() string {
	if runtime.GOOS == "windows" {
		return "win32"
	}
	return runtime.GOOS
}

// ServiceName 是系统服务的注册名。
const ServiceName = "portal"

// ServiceDisplayName 是服务在服务管理器里的显示名。
const ServiceDisplayName = "Shenzhen University Campus Network Auth Daemon"

// ExecPath 返回当前可执行文件路径(用于生成服务启动命令)。
func ExecPath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if abs, err := filepath.Abs(exe); err == nil {
		return abs, nil
	}
	return exe, nil
}

// DaemonArgs 组装服务启动参数:daemon 子命令 + 原有全局参数。
// 服务管理器需要一个不依赖 cwd 的完整命令行,因此显式传绝对路径与 URL。
func DaemonArgs(authURL string) []string {
	args := []string{"daemon"}
	if authURL != "" {
		args = append(args, authURL)
	}
	return args
}

// ErrAlreadyRunning 表示已有实例在运行。
var ErrAlreadyRunning = errors.New("已有守护实例在运行(请先停止它)")

// QuotedPath 给路径加引号,供 Windows sc.exe 与 shell 使用。
func QuotedPath(p string) string {
	if IsWindows() {
		return `"` + strings.ReplaceAll(p, `"`, `\"`) + `"`
	}
	return "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
}

// ValidateURL 校验认证页 URL:必须是 http/https 且带 ac_id。
func ValidateURL(raw string) (origin string, acid string, err error) {
	u, err := parseURL(raw)
	if err != nil {
		return "", "", fmt.Errorf("认证地址无效: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", "", fmt.Errorf("认证地址协议无效: %s(仅支持 http/https)", u.Scheme)
	}
	if u.Host == "" {
		return "", "", errors.New("认证地址缺少主机名")
	}
	acid = u.Query().Get("ac_id")
	if acid == "" {
		return "", "", errors.New("认证地址必须带 ac_id 参数(例如 https://host/srun_portal_pc?ac_id=1)")
	}
	if !strings.HasPrefix(u.Path, "/srun_portal") {
		return "", "", errors.New("认证地址路径无效(应以 /srun_portal 开头)")
	}
	return u.Scheme + "://" + u.Host, acid, nil
}
