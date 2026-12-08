//go:build linux

package platform

import (
	"os"
	"syscall"
	"unsafe"
)

// disableEcho 关闭终端回显,返回恢复函数。
//
// 用法:直接操作 termios,不引外部命令(如 stty)——
// 外部命令在精简系统里可能不存在,且需要 shell 环境。
func disableEcho(f *os.File) (func(), error) {
	if f == nil {
		return nil, os.ErrInvalid
	}
	fd := int(f.Fd())
	var oldState syscall.Termios
	if err := ioctlTermios(fd, syscall.TCGETS, &oldState); err != nil {
		return nil, err
	}
	newState := oldState
	newState.Lflag &^= syscall.ECHO
	newState.Lflag |= syscall.ICANON | syscall.ISIG
	if err := ioctlTermios(fd, syscall.TCSETS, &newState); err != nil {
		return nil, err
	}
	return func() {
		_ = ioctlTermios(fd, syscall.TCSETS, &oldState)
	}, nil
}

// ioctlTermios 是 syscall.Syscall(SYS_IOCTL, ...) 的薄包装。
func ioctlTermios(fd int, req uintptr, t *syscall.Termios) error {
	_, _, errno := syscall.Syscall6(
		syscall.SYS_IOCTL,
		uintptr(fd),
		req,
		uintptr(unsafe.Pointer(t)),
		0, 0, 0,
	)
	if errno != 0 {
		return errno
	}
	return nil
}
