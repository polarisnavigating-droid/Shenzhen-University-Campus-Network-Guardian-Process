//go:build !windows

package platform

import "syscall"

// unixBindToDevice 是 SO_BINDTODEVICE 的套接字选项常量。
//
// syscall 包在部分平台没有导出它,这里按 Linux 的值定义。
// 非 Linux 的 Unix 平台该值可能不同 —— 绑定失败会被忽略(退回到只绑源 IP),
// 不影响功能,只是少了"强制走指定网卡"这一层保障。
const unixBindToDevice = 0x19

// setBindToDevice 在 Unix 上把 socket 绑到指定网卡。
//
// SO_BINDTODEVICE 的参数是网卡名(以 NUL 结尾的字符串),不是 ifindex ——
// 传 ifindex 会得到 ENODEV("no such device")。
func setBindToDevice(fd int, iface string) error {
	return syscall.SetsockoptString(fd, syscall.SOL_SOCKET, unixBindToDevice, iface)
}
