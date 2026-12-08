//go:build windows

package platform

import (
	"os"
	"syscall"
	"unsafe"
)

// enableEchoInput 是 Windows 控制台模式标志:开启时键盘输入会回显。
const enableEchoInput = 0x0004

// disableEcho 关闭控制台回显,返回恢复函数。
//
// Windows 没有 termios,对应的是控制台模式标志 ENABLE_ECHO_INPUT。
func disableEcho(f *os.File) (func(), error) {
	if f == nil {
		return nil, os.ErrInvalid
	}
	handle := syscall.Handle(f.Fd())
	var mode uint32
	if err := getConsoleMode(handle, &mode); err != nil {
		return nil, err
	}
	// 清掉 ENABLE_ECHO_INPUT,保留行输入与信号处理
	newMode := mode &^ uint32(enableEchoInput)
	if err := setConsoleMode(handle, newMode); err != nil {
		return nil, err
	}
	return func() {
		_ = setConsoleMode(handle, mode)
	}, nil
}

// getConsoleMode 读控制台模式。
func getConsoleMode(h syscall.Handle, mode *uint32) error {
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GetConsoleMode")
	r, _, err := proc.Call(
		uintptr(h),
		uintptr(unsafe.Pointer(mode)),
	)
	if r == 0 {
		if err != nil {
			return err
		}
		return syscall.EINVAL
	}
	return nil
}

// setConsoleMode 设置控制台模式。
func setConsoleMode(h syscall.Handle, mode uint32) error {
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("SetConsoleMode")
	r, _, err := proc.Call(
		uintptr(h),
		uintptr(mode),
	)
	if r == 0 {
		if err != nil {
			return err
		}
		return syscall.EINVAL
	}
	return nil
}
