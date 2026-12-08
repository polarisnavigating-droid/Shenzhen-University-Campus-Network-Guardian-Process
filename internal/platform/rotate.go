package platform

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// RotateLog 对日志文件做一次体积轮转:超过 maxBytes 时把当前文件改名为
// path+".1"(覆盖旧的 .1),当前文件重新开始。
//
// 与常见的 logrotate 区别:不压缩、不保留多代备份 —— 守护程序的日志只需要
// "最近的若干 MB",历史价值有限,压缩会引入额外依赖(flate 标准库虽可用,
// 但对 5MB 文本收益不大)。keep 保留 .1 ~ .keep 共 keep 份。
//
// maxBytes <= 0 表示不轮转。
func RotateLog(path string, maxBytes int64, keep int) error {
	if maxBytes <= 0 {
		return nil
	}
	if keep < 1 {
		keep = 1
	}
	fi, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // 文件还没建,无需轮转
		}
		return fmt.Errorf("统计日志文件失败: %w", err)
	}
	if fi.Size() < maxBytes {
		return nil
	}

	// 旧备份依次后移: .keep-1 → .keep, …, .1 → .2
	for i := keep - 1; i >= 1; i-- {
		from := fmt.Sprintf("%s.%d", path, i)
		to := fmt.Sprintf("%s.%d", path, i+1)
		if _, err := os.Stat(from); err != nil {
			continue
		}
		_ = os.Remove(to) //nolint:errcheck // 目标存在则覆盖
		if err := os.Rename(from, to); err != nil {
			return fmt.Errorf("轮转 %s → %s 失败: %w", from, to, err)
		}
	}

	// .1 → .2 已完成,再把当前文件变成 .1
	backup := path + ".1"
	_ = os.Remove(backup) //nolint:errcheck // 覆盖旧的 .1
	if err := os.Rename(path, backup); err != nil {
		return fmt.Errorf("轮转 %s → %s 失败: %w", path, backup, err)
	}
	// 重新创建空的当前文件(保持权限)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("重建日志文件失败: %w", err)
	}
	return f.Close() //nolint:errcheck // 只创建
}

// LogRotatePolicy 是日志轮转策略。
type LogRotatePolicy struct {
	MaxBytes int64 // 单文件上限,<=0 表示不轮转
	Keep     int   // 保留的历史份数
}

// DefaultLogRotatePolicy 是默认策略:单文件 5MB,保留 3 份历史(共约 20MB 上限)。
func DefaultLogRotatePolicy() LogRotatePolicy {
	return LogRotatePolicy{MaxBytes: 5 << 20, Keep: 3}
}

// LogRotatePolicyFrom 按命令行参数定制轮转策略。
// maxMB <= 0 用默认值;maxMB < 0 表示关闭轮转(返回的 MaxBytes 为 0)。
// keep <= 0 用默认值。
func LogRotatePolicyFrom(maxMB, keep int) LogRotatePolicy {
	p := DefaultLogRotatePolicy()
	switch {
	case maxMB < 0:
		p.MaxBytes = 0 // 关闭
	case maxMB > 0:
		p.MaxBytes = int64(maxMB) << 20
	}
	if keep > 0 {
		p.Keep = keep
	}
	return p
}

// LogFiles 返回日志文件及其历史备份的路径列表(当前文件在前)。
func LogFiles(path string, keep int) []string {
	files := []string{path}
	for i := 1; i <= keep; i++ {
		files = append(files, fmt.Sprintf("%s.%d", path, i))
	}
	return files
}

// TotalLogSize 返回日志文件及备份的总字节数。
func TotalLogSize(path string, keep int) int64 {
	var total int64
	for _, f := range LogFiles(path, keep) {
		if fi, err := os.Stat(f); err == nil {
			total += fi.Size()
		}
	}
	return total
}

// CleanOrphanLogs 清理不符合命名约定的残留文件(例如手工测试产生的 .log.5)。
// 只处理 "<basename>.<数字>" 形式且数字超过 keep 的文件。
func CleanOrphanLogs(path string, keep int) {
	base := filepath.Base(path)
	dir := filepath.Dir(path)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	prefix := base + "."
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		suffix := strings.TrimPrefix(name, prefix)
		n, err := strconv.Atoi(suffix)
		if err != nil {
			continue // 不是数字后缀,不动
		}
		if n > keep {
			_ = os.Remove(filepath.Join(dir, name)) //nolint:errcheck // 清理失败无所谓
		}
	}
}
