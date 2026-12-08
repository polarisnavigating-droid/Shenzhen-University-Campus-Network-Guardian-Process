//go:build windows

package platform

// Windows 不支持 SO_BINDTODEVICE。
// 绑定源 IP 在 Windows 上足以让服务端看到正确的源地址,
// 且 Windows 的路由会自行选择合适网卡。
const unixBindToDevice = 0

// setBindToDevice 在 Windows 上不做任何事。
//
// Windows 没有 SO_BINDTODEVICE;绑定源 IP 已经能让服务端看到正确的源地址,
// 且 Windows 的路由会自行选择合适的网卡。
func setBindToDevice(fd int, iface string) error { return nil }
