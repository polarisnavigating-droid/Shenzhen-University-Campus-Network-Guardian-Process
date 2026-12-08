package platform

import (
	"io"
	"os"
	"os/signal"
	"syscall"
)

// NotifyInterrupt 监听中断信号(Ctrl-C / SIGTERM),触发时调用 fn 并退出。
// 服务管理器停止服务时发的是 SIGTERM,必须一并处理,否则会被强杀(SIGKILL)导致状态不干净。
func NotifyInterrupt(fn func()) {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	go func() {
		sig := <-ch
		_ = sig
		fn()
	}()
}

// IsTerminal 报告给定输出流是否连接着终端。
// 无终端(由 systemd / Windows 服务启动)时应静默,不打印横幅。
// 非 *os.File 的流(测试注入的 buffer)一律视为非终端。
func IsTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}
