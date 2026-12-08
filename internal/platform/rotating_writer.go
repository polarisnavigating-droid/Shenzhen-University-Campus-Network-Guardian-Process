package platform

import (
	"fmt"
	"io"
	"os"
	"sync"
)

// RotatingWriter 是一个带体积轮转的 io.Writer。
//
// 与"启动时检查一次"的区别:每次写入前检查当前文件大小,超限立即轮转。
// 守护进程连续运行数月时,启动时检查远远不够 —— 一次异常风暴就可能
// 在几小时内写满磁盘。
//
// 线程安全:内部有互斥锁保护文件切换与写入。
type RotatingWriter struct {
	mu       sync.Mutex
	path     string
	maxBytes int64
	keep     int
	size     int64
	file     *os.File
	closed   bool
}

// NewRotatingWriter 创建轮转写入器并打开目标文件。
// maxBytes <= 0 表示不轮转(纯追加)。
func NewRotatingWriter(path string, maxBytes int64, keep int) (*RotatingWriter, error) {
	if keep < 1 {
		keep = 1
	}
	w := &RotatingWriter{path: path, maxBytes: maxBytes, keep: keep}
	if err := w.open(); err != nil {
		return nil, err
	}
	return w, nil
}

// open 打开(或创建)日志文件,并记录当前大小。
func (w *RotatingWriter) open() error {
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("打开日志文件失败: %w", err)
	}
	w.file = f
	if fi, err := f.Stat(); err == nil {
		w.size = fi.Size()
	}
	return nil
}

// Write 实现 io.Writer。
//
// 轮转时机:写入前发现"当前文件 + 本次写入"会超限 → 先轮转再写。
// 这样当前文件里装的是"上次轮转以来的内容",.1 是上一段 —— 语义直观。
func (w *RotatingWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return 0, os.ErrClosed
	}
	if w.maxBytes > 0 && w.size > 0 && w.size+int64(len(p)) > w.maxBytes {
		if err := w.rotate(); err != nil {
			return 0, err
		}
	}
	n, err := w.file.Write(p)
	w.size += int64(n)
	return n, err
}

// rotate 执行一次轮转:当前文件 → .1,重新开一个空文件。
func (w *RotatingWriter) rotate() error {
	// 旧备份依次后移
	for i := w.keep - 1; i >= 1; i-- {
		from := fmt.Sprintf("%s.%d", w.path, i)
		to := fmt.Sprintf("%s.%d", w.path, i+1)
		if _, err := os.Stat(from); err != nil {
			continue
		}
		_ = os.Remove(to) //nolint:errcheck // 覆盖旧备份
		if err := os.Rename(from, to); err != nil {
			return fmt.Errorf("轮转 %s → %s 失败: %w", from, to, err)
		}
	}

	// Windows 上必须先关闭句柄才能重命名
	if err := w.file.Close(); err != nil {
		return fmt.Errorf("关闭日志文件失败: %w", err)
	}
	backup := w.path + ".1"
	_ = os.Remove(backup) //nolint:errcheck // 覆盖旧的 .1
	if err := os.Rename(w.path, backup); err != nil {
		// 轮转失败也不能丢日志:重新打开原文件继续写
		if reopenErr := w.open(); reopenErr != nil {
			return fmt.Errorf("轮转失败且无法重新打开日志: %w", err)
		}
		return fmt.Errorf("轮转 %s → %s 失败: %w", w.path, backup, err)
	}
	return w.open()
}

// Close 关闭文件句柄。
func (w *RotatingWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return nil
	}
	w.closed = true
	return w.file.Close()
}

// Size 返回当前文件已写入的字节数。
func (w *RotatingWriter) Size() int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.size
}

// Path 返回日志文件路径。
func (w *RotatingWriter) Path() string { return w.path }

// EnsureWriter 是 io.Writer 的断言,便于测试。
var _ io.Writer = (*RotatingWriter)(nil)
