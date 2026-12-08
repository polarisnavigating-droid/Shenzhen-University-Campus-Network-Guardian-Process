//go:build !windows

package platform

import (
	"fmt"
	"os"
	"syscall"
)

// fileLock 基于 flock 的单实例锁(Unix)。
type fileLock struct {
	f *os.File
}

// AcquireLock 取得排他锁;已有实例持锁时返回 ErrAlreadyRunning。
func AcquireLock(path string) (*fileLock, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("打开锁文件失败: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close() //nolint:errcheck // 失败路径
		return nil, ErrAlreadyRunning
	}
	// 记录 pid,便于排查
	_ = f.Truncate(0)                                    //nolint:errcheck // 锁文件写入失败不影响锁语义
	_, _ = f.WriteAt([]byte(fmt.Sprint(os.Getpid())), 0) //nolint:errcheck
	return &fileLock{f: f}, nil
}

// Release 释放锁。
func (l *fileLock) Release() {
	if l == nil || l.f == nil {
		return
	}
	_ = syscall.Flock(int(l.f.Fd()), syscall.LOCK_UN) //nolint:errcheck // 释放失败无所谓
	_ = l.f.Close()                                   //nolint:errcheck
}
