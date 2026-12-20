// portal —— 深圳大学校园网认证命令行工具 / 守护进程。
//
// 原版是 vercel/pkg 打包的 Node 单文件(内嵌 portal-core v1.9.15),
// 本程序是其协议级 Go 重写:跨平台、常驻 <10MB、可静默运行、可开机自启。
//
// 用法: portal <命令> [参数] [认证页URL]
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"portal/internal/cmd"
	"portal/internal/platform"
)

// Version 是本程序版本(构建时可通过 -ldflags 覆盖)。
var Version = "1.1.0"

// 构建信息,由 Makefile 通过 -ldflags -X 注入。
var (
	commit    = "unknown"
	buildTime = "unknown"
	goVersion = "unknown"
)

const usage = `portal —— 深大校园网认证工具

用法:
  portal <命令> [选项] [认证页URL]

命令:
  setup           交互式初始化(首次使用推荐)
  login [URL]     认证一次(已在线则直接显示信息)
  status [URL]    查询在线状态(在线退出码 0,离线 1)
  logout [URL]    注销下线
  daemon [URL]    常驻保活:掉线自动重连(Ctrl-C 退出)
  check           离线校验账号文件(不联网)
  config [URL]    写入宿舍区认证页地址(不联网)
  install         安装开机自启服务
  uninstall       卸载开机自启服务
  service         查看服务状态
  version         版本号
  help            本帮助

选项:
  --account <路径>   账号文件路径(默认:平台配置目录 / 可执行文件同目录 / 家目录 依次查找)
  --interval <秒>    保活模式轮询间隔(默认 20)
  --timeout <秒>     单次 HTTP 超时(默认 10)
  --log-rotate <MB>  日志单文件上限(默认 5,负数关闭轮转)
  --log-keep <份数>  保留的历史日志份数(默认 3)
  --portable         便携模式:配置与日志都在可执行文件同目录
  --install-path <目录>  config 时把程序复制到该目录(如 ~/.local/bin,使其在 PATH 里可用)
  --verbose          详细日志

示例:
  portal login 'https://srun.example.edu.cn/srun_portal_pc?ac_id=1'
  portal daemon
  portal install
`

func main() {
	// 尽早收紧 GC —— 必须在运行时分配内存前设置,否则效果打折扣。
	// 守护进程每 30 秒做几次小请求,默认 GC 参数会让 RSS 停在 13MB。
	platform.SetupMemoryLimit()
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	// 子命令必须在最前;其余作为 flag
	cmdName := "help"
	var rest []string
	if len(args) > 0 && !isFlag(args[0]) {
		cmdName = args[0]
		rest = args[1:]
	} else {
		rest = args
	}

	fs := flag.NewFlagSet("portal", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	var (
		accountPath = fs.String("account", "", "账号文件路径")
		interval    = fs.Int("interval", 20, "保活模式轮询间隔(秒)")
		timeout     = fs.Int("timeout", 10, "单次 HTTP 超时(秒)")
		verbose     = fs.Bool("verbose", false, "详细日志")
		noEnable    = fs.Bool("no-enable", false, "install 时只生成配置,不启用服务")
		logRotate   = fs.Int("log-rotate", 5, "日志单文件上限(MB),负数关闭轮转")
		logKeep     = fs.Int("log-keep", 3, "保留的历史日志份数")
		portable    = fs.Bool("portable", false, "便携模式:配置与日志都在可执行文件同目录")
		installPath = fs.String("install-path", "", "config --install:把程序装到指定目录(如 ~/.local/bin)")
	)
	fs.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	// Go 的 flag 包在遇到第一个非 flag 参数后停止解析,
	// 因此把 flag 与位置参数分离:flag 全部前置,URL 单独取。
	flags, positional := splitFlags(rest)
	if err := fs.Parse(flags); err != nil {
		return 2
	}

	opt := &cmd.Options{
		AccountPath: *accountPath,
		Interval:    time.Duration(*interval) * time.Second,
		Timeout:     time.Duration(*timeout) * time.Second,
		Verbose:     *verbose,
		NoEnable:    *noEnable,
		LogRotateMB: *logRotate,
		LogKeep:     *logKeep,
		Portable:    *portable,
		InstallPath: *installPath,
	}
	// 便携模式是全局开关 —— 路径解析遍布各处,逐层传参会让调用点复杂化
	platform.Portable = opt.Portable
	if opt.Interval <= 0 {
		opt.Interval = 30 * time.Second
	}
	if opt.Timeout <= 0 {
		opt.Timeout = 10 * time.Second
	}
	// 位置参数:认证页 URL
	if len(positional) > 0 {
		opt.URL = positional[0]
	}

	env := cmd.NewEnv()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch cmdName {
	case "login":
		return cmd.Login(ctx, env, opt)
	case "status":
		return cmd.Status(ctx, env, opt)
	case "logout":
		return cmd.Logout(ctx, env, opt)
	case "daemon":
		return cmd.Daemon(ctx, env, opt)
	case "setup":
		return cmd.Setup(ctx, env, opt)
	case "check":
		return cmd.Check(env, opt)
	case "config":
		return cmd.Config(env, opt)
	case "install":
		return cmd.Install(ctx, env, opt)
	case "uninstall":
		return cmd.Uninstall(env, opt)
	case "service":
		return cmd.ServiceStatus(env, opt)
	case "version", "--version", "-v":
		fmt.Printf("portal v%s\n", Version)
		fmt.Printf("commit:  %s\n", commit)
		fmt.Printf("built:   %s\n", buildTime)
		fmt.Printf("go:      %s\n", goVersion)
		return 0
	case "help", "--help", "-h":
		fmt.Print(usage)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "未知命令: %s\n\n", cmdName)
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
}

// isFlag 判断参数是否以 - 开头(用于识别子命令)。
func isFlag(s string) bool {
	return len(s) > 0 && s[0] == '-'
}

// splitFlags 把 flag(含取值)与位置参数分开,使 `login URL --account X` 这类
// 混排写法也能被正确解析。flag 的取值形式为 --name value 或 --name=value。
func splitFlags(args []string) (flags, positional []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !isFlag(a) {
			positional = append(positional, a)
			continue
		}
		flags = append(flags, a)
		// 无 "=" 且下一个参数不是 flag → 下一个是本 flag 的取值
		if !strings.Contains(a, "=") && i+1 < len(args) && !isFlag(args[i+1]) {
			i++
			flags = append(flags, args[i])
		}
	}
	return flags, positional
}
