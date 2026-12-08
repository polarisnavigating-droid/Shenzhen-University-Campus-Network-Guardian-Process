package platform

import (
	"os"
	"path/filepath"
)

// Portable 标记为 true 时启用便携模式:
// 配置与运行数据都放在可执行文件同目录,整个目录可以随身拷贝。
//
// 置为全局开关而非到处传参 —— 路径解析遍布各处,传参会让每个调用点都变复杂。
var Portable bool

// configCandidates 返回配置文件的候选路径(按优先级)。
//
// 非便携模式:
//
//  1. 可执行文件同目录      —— 打包分发时的标准位置
//  2. 可执行文件的上级目录  —— 源码树布局(bin/ 与配置同级)
//  3. 平台配置目录          —— Windows:%APPDATA%\srun;Unix:~/.config/srun
//  4. 用户家目录            —— 兼容旧位置
//  5. 当前工作目录          —— 兜底
//
// 便携模式:只看可执行文件同目录(找不到就报错,不静默回退到别处)。
func configCandidates(fileName string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		out = append(out, p)
	}

	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		add(filepath.Join(exeDir, fileName))
		if Portable {
			return out // 便携模式:只认可执行文件同目录
		}
		add(filepath.Join(filepath.Dir(exeDir), fileName)) // 上级目录:源码树布局
	}
	if Portable {
		return out
	}
	if dir, err := DataDir(); err == nil {
		add(filepath.Join(dir, fileName))
	}
	if home, err := os.UserHomeDir(); err == nil {
		add(filepath.Join(home, fileName))
	}
	add(fileName) // 当前工作目录
	return out
}

// FindConfig 在候选路径中查找配置文件,返回第一个存在的路径。
// 若都不存在,返回首个候选(调用方据此给出"文件不存在"的提示)。
func FindConfig(fileName string) string {
	candidates := configCandidates(fileName)
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return candidates[0]
}

// ConfigCandidates 返回全部候选路径(供错误提示与文档使用)。
func ConfigCandidates(fileName string) []string {
	return configCandidates(fileName)
}

// PortableDir 返回便携模式的可执行文件同目录。
func PortableDir() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.Dir(exe), nil
}

// RuntimeDataPath 返回运行数据(日志、锁文件)的路径。
//
// 非便携模式:平台配置目录(DataDir)
// 便携模式:可执行文件同目录 —— 与配置放在一起,整个目录可拷贝。
func RuntimeDataPath(fileName string) (string, error) {
	if Portable {
		dir, err := PortableDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(dir, fileName), nil
	}
	dir, err := DataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, fileName), nil
}
