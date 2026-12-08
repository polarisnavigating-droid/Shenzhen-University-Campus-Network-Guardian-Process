//go:build windows

package platform

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

// fileLock 基于 Windows 字节范围锁的单实例锁。
type fileLock struct {
	f      *os.File
	ol     syscall.Overlapped
	locked bool
}

// AcquireLock 取得排他锁;已有实例持锁时返回 ErrAlreadyRunning。
// 仅用标准库 syscall(不引 golang.org/x/sys),保持零第三方依赖。
func AcquireLock(path string) (*fileLock, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("打开锁文件失败: %w", err)
	}
	ol := new(syscall.Overlapped)
	const (
		lockfileExclusiveLock   = 0x00000002
		lockfileFailImmediately = 0x00000001
	)
	// LockFileEx(hFile, dwFlags, dwReserved, nNumberOfBytesToLockLow, nNumberOfBytesToLockHigh, lpOverlapped)
	// Call 返回 (r1, r2, lastErr);r1 为 0 表示失败,lastErr 给出原因。
	r1, _, lastErr := syscall.NewLazyDLL("kernel32.dll").NewProc("LockFileEx").Call(
		uintptr(syscall.Handle(f.Fd())),
		uintptr(lockfileExclusiveLock|lockfileFailImmediately),
		0,
		1, 0,
		uintptr(unsafe.Pointer(ol)),
	)
	if r1 == 0 {
		f.Close() //nolint:errcheck // 失败路径
		// ERROR_LOCK_VIOLATION(33) 表示已有实例持锁
		if lastErr == syscall.Errno(33) {
			return nil, ErrAlreadyRunning
		}
		return nil, fmt.Errorf("锁定失败: %w", lastErr)
	}
	_ = f.Truncate(0)                                    //nolint:errcheck
	_, _ = f.WriteAt([]byte(fmt.Sprint(os.Getpid())), 0) //nolint:errcheck
	return &fileLock{f: f, ol: *ol, locked: true}, nil
}

// Release 释放锁。
func (l *fileLock) Release() {
	if l == nil || l.f == nil {
		return
	}
	if l.locked {
		_, _, _ = syscall.NewLazyDLL("kernel32.dll").NewProc("UnlockFileEx").Call(
			uintptr(syscall.Handle(l.f.Fd())),
			0, 1, 0,
			uintptr(unsafe.Pointer(&l.ol)),
		)
	}
	_ = l.f.Close() //nolint:errcheck
}
