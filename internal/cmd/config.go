// config 子命令:改配置,不联网。
//
// 两件事:
//  1. 写宿舍区认证页 URL(带 wlanuserip/wlanacip,Dr.COM 登录必需)
//  2. --install 把二进制复制到 PATH 目录,让 `portal` 命令在任意目录可用
//
// 单独做成子命令而不是塞进 setup:这两个动作都是"一次性、脚本友好"的,
// 不该要求用户走一遍交互向导。
package cmd

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"portal/internal/account"
	"portal/internal/drcom"
	"portal/internal/platform"
)

// Config 执行配置子命令。退出码:0 成功,1 失败。
func Config(env *Env, opt *Options) int {
	if opt.InstallPath != "" {
		if err := installBinary(opt.InstallPath); err != nil {
			return fail(env, err)
		}
		notice(env, "已安装到 %s", filepath.Join(opt.InstallPath, "portal"))
	}

	url := trimSpace(opt.URL)
	if url == "" {
		// 只做安装、没给地址 —— 不是错误
		if opt.InstallPath == "" {
			notice(env, "未指定配置项。用法:")
			notice(env, "  portal config <宿舍区认证页URL>   写入宿舍区配置")
			notice(env, "  portal config --install             把程序装进 PATH")
		}
		return 0
	}

	if msg := validateDormPageURL(url); msg != "" {
		return fail(env, fmt.Errorf("宿舍区认证页地址无效: %s", msg))
	}

	// 读-改-写:不能整文件覆盖,否则教学区配置会被抹掉
	envData := account.ReadEnv()
	envData.DrcomPageURL = url
	if envData.DrcomURL == "" {
		envData.DrcomURL = drcomDefaultURL()
	}
	if err := account.SaveEnvFull(envData); err != nil {
		return fail(env, fmt.Errorf("保存配置失败: %w", err))
	}
	notice(env, "已保存宿舍区认证页地址。")
	return 0
}

// drcomDefaultURL 返回宿舍区门户默认地址。
func drcomDefaultURL() string {
	return drcom.DefaultPortalURL
}

// installBinary 把当前可执行文件复制到 dir 目录,名为 portal。
//
// 用复制而非软链:软链在原二进制被移动/删除后会指向失效路径,
// 而用户装完通常就把它当成一个独立程序用。
//
// 先写临时文件再 rename:目标文件正被运行时直接覆盖会 ETXTBSY
// (text file busy)—— 那正是"正在用这个 portal 命令"的常见情形。
func installBinary(dir string) error {
	if dir == "" {
		return fmt.Errorf("未指定安装目录")
	}
	exe, err := platform.ExecPath()
	if err != nil {
		return fmt.Errorf("无法确定当前程序路径: %w", err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建目录失败: %w", err)
	}
	src, err := os.Open(exe)
	if err != nil {
		return fmt.Errorf("读取当前程序失败: %w", err)
	}
	defer src.Close()

	target := filepath.Join(dir, "portal")
	tmp, err := os.CreateTemp(dir, ".portal-install-*")
	if err != nil {
		return fmt.Errorf("创建临时文件失败: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // rename 成功后这里是无害的空操作

	if _, err := io.Copy(tmp, src); err != nil {
		tmp.Close()
		return fmt.Errorf("复制程序失败: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("写入临时文件失败: %w", err)
	}
	if err := os.Chmod(tmpName, 0o755); err != nil {
		return fmt.Errorf("设置权限失败: %w", err)
	}
	// rename 是原子操作:要么旧文件还在,要么新文件已就位,不会出现半截文件
	if err := os.Rename(tmpName, target); err != nil {
		return fmt.Errorf("替换 %s 失败: %w", target, err)
	}
	return nil
}
