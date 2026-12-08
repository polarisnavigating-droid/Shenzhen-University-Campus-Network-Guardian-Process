package platform

import (
	"fmt"
	"os"
	"path/filepath"
)

// WriteFileAtomic 原子写入文件:先写临时文件,再原子替换目标。
//
// 为什么需要:直接 os.WriteFile 会先清空目标文件再写入,
// 中途崩溃/断电会留下半截文件 —— 账号文件损坏后用户就登不上了。
//
// 实现:同目录下建临时文件 → 写入 → fsync → rename(同目录内 rename 是原子操作)。
// Windows 上 os.Rename 不能覆盖已存在文件,需先删除目标(有极小窗口)。
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp*")
	if err != nil {
		return fmt.Errorf("创建临时文件失败: %w", err)
	}
	tmpName := tmp.Name()
	// 任何失败路径都要清理临时文件
	defer func() {
		if _, err := os.Stat(tmpName); err == nil {
			_ = os.Remove(tmpName) //nolint:errcheck // 清理失败无所谓
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		tmp.Close() //nolint:errcheck // 错误路径
		return fmt.Errorf("写入临时文件失败: %w", err)
	}
	// 确保数据落盘后再替换,避免掉电后文件内容为空
	if err := tmp.Sync(); err != nil {
		tmp.Close() //nolint:errcheck
		return fmt.Errorf("同步临时文件失败: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("关闭临时文件失败: %w", err)
	}
	if err := os.Chmod(tmpName, perm); err != nil {
		return fmt.Errorf("设置文件权限失败: %w", err)
	}

	// Windows:rename 不能覆盖已存在文件
	if _, err := os.Stat(path); err == nil {
		if err := os.Remove(path); err != nil {
			return fmt.Errorf("替换目标文件失败: %w", err)
		}
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("替换目标文件失败: %w", err)
	}
	return nil
}
