//go:build windows

package platform

import (
	"os"
	"syscall"
	"unsafe"
)

// tryLock 尝试取得非阻塞排他锁(Windows 字节范围锁)。
func tryLock(f *os.File) error {
	ol := new(syscall.Overlapped)
	const (
		lockfileExclusiveLock   = 0x00000002
		lockfileFailImmediately = 0x00000001
	)
	r1, _, lastErr := syscall.NewLazyDLL("kernel32.dll").NewProc("LockFileEx").Call(
		uintptr(syscall.Handle(f.Fd())),
		uintptr(lockfileExclusiveLock|lockfileFailImmediately),
		0, 1, 0,
		uintptr(unsafe.Pointer(ol)),
	)
	if r1 == 0 {
		return lastErr
	}
	return nil
}

// unlockFile 释放锁。
func unlockFile(f *os.File) error {
	ol := new(syscall.Overlapped)
	_, _, err := syscall.NewLazyDLL("kernel32.dll").NewProc("UnlockFileEx").Call(
		uintptr(syscall.Handle(f.Fd())),
		0, 1, 0,
		uintptr(unsafe.Pointer(ol)),
	)
	return err
}
