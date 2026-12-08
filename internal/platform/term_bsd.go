//go:build darwin || freebsd || netbsd || openbsd || dragonfly

package platform

import (
	"os"
	"syscall"
	"unsafe"
)

// disableEcho 关闭终端回显,返回恢复函数。
//
// 与 Linux 的区别只在 ioctl 请求号:BSD 系用 TIOCGETA/TIOCSETA,
// Linux 用 TCGETS/TCSETS。termios 结构体本身通用。
func disableEcho(f *os.File) (func(), error) {
	if f == nil {
		return nil, os.ErrInvalid
	}
	fd := int(f.Fd())
	var oldState syscall.Termios
	if err := ioctlTermios(fd, syscall.TIOCGETA, &oldState); err != nil {
		return nil, err
	}
	newState := oldState
	newState.Lflag &^= syscall.ECHO
	newState.Lflag |= syscall.ICANON | syscall.ISIG
	if err := ioctlTermios(fd, syscall.TIOCSETA, &newState); err != nil {
		return nil, err
	}
	return func() {
		_ = ioctlTermios(fd, syscall.TIOCSETA, &oldState)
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
