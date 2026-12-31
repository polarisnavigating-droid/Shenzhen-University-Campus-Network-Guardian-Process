// Package cmd 实现各子命令。CLI 层只做参数解析与编排,不含协议细节。
package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"os"
	"strings"
	"time"

	"portal/internal/account"
	"portal/internal/platform"
	"portal/internal/srun"
)

// Options 是全局参数。
type Options struct {
	AccountPath string
	Interval    time.Duration
	Timeout     time.Duration
	Verbose     bool
	NoEnable    bool   // install 时只生成配置,不启用服务
	URL         string // 命令行给的认证页 URL(可空)

	// LogRotateMB 是日志单文件上限(MB);0 表示用默认 5MB,负数表示关闭轮转。
	LogRotateMB int
	// LogKeep 是保留的历史日志份数;0 表示用默认 3。
	LogKeep int
	// Portable 启用便携模式:配置与运行数据都在可执行文件同目录。
	Portable bool
	// InstallPath 是 config --install 的目标目录(装一份二进制到 PATH 里)。
	// 空则不安装。
	InstallPath string
}

// Env 承载命令执行所需的外部依赖,便于测试注入。
type Env struct {
	Stdout io.Writer
	Stderr io.Writer
}

// NewEnv 返回默认执行环境。
func NewEnv() *Env {
	return &Env{Stdout: os.Stdout, Stderr: os.Stderr}
}

// logger 构造日志器。静默模式(无 TTY)下只写文件,不向 stderr 输出。
//
// 级别:默认 Info(守护事件都是 Info 级别),--verbose 时降到 Debug。
// 文件模式使用动态轮转写入器 —— 写入时检查大小,超限立即切分,
// 守护进程连续运行数月也不会把日志撑爆。
//
// 返回的 close 函数用于关闭日志文件。
func (o *Options) logger(env *Env, logFile string) (*slog.Logger, func()) {
	level := slog.LevelInfo
	if o.Verbose {
		level = slog.LevelDebug
	}
	// 有终端 → 输出到 stderr(人可看);无终端 → 写文件(静默)
	if platform.IsTerminal(env.Stderr) {
		return slog.New(slog.NewTextHandler(env.Stderr, &slog.HandlerOptions{Level: level})), func() {}
	}
	if logFile == "" {
		p, err := platform.LogPath()
		if err != nil {
			return slog.New(slog.NewTextHandler(env.Stderr, &slog.HandlerOptions{Level: level})), func() {}
		}
		logFile = p
	}
	policy := platform.LogRotatePolicyFrom(o.LogRotateMB, o.LogKeep)
	w, err := platform.NewRotatingWriter(logFile, policy.MaxBytes, policy.Keep)
	if err != nil {
		// 日志文件打不开 → 退回 stderr(此时不能静默,否则故障无迹可寻)
		return slog.New(slog.NewTextHandler(env.Stderr, &slog.HandlerOptions{Level: level})), func() {}
	}
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level})), func() { _ = w.Close() }
}

// resolveTarget 决定实际使用的认证地址与 ac_id:
// 命令行 URL > 记忆文件。
func resolveTarget(url string) (authURL, acid string, err error) {
	if url != "" {
		origin, a, err := platform.ValidateURL(url)
		if err != nil {
			return "", "", err
		}
		return origin, a, nil
	}
	env := account.ReadEnv()
	if env.AuthURL != "" && env.Acid != "" {
		return env.AuthURL, env.Acid, nil
	}
	return "", "", errors.New("未提供认证地址:请在命令后附上认证页 URL(如 login 'https://<服务器>/srun_portal_pc?ac_id=1')," +
		"\n  首次使用建议直接运行 portal setup 交互式完成全部配置")
}

// setup 完成所有需要联网的命令的公共前置步骤:
// 解析认证地址 → 建立日志器 → 拉配置并构造客户端。
// 返回的 closeLog 用于关闭日志文件,调用方 defer closeLog()。
//
// 任一步失败都返回非 nil error,由调用方转成退出码。
func setup(ctx context.Context, env *Env, opt *Options) (cli *srun.Client, log *slog.Logger, closeLog func(), authURL, acid string, err error) {
	authURL, acid, err = resolveTarget(trimSpace(opt.URL))
	if err != nil {
		return nil, nil, nil, "", "", err
	}
	log, closeLog = opt.logger(env, "")
	cli, err = newClient(ctx, opt, authURL, acid, log)
	if err != nil {
		closeLog()
		return nil, nil, nil, "", "", err
	}
	return cli, log, closeLog, authURL, acid, nil
}

// setupWithAccount 在 setup 之前先确认账号文件存在。
//
// 顺序很重要:新用户什么都没有时,应该先告诉他"去跑 setup",
// 而不是先报"未提供认证地址" —— 后者会让人以为是 URL 的问题。
func setupWithAccount(ctx context.Context, env *Env, opt *Options) (cli *srun.Client, log *slog.Logger, closeLog func(), authURL, acid string, err error) {
	if _, err := loadAccount(opt); err != nil {
		return nil, nil, nil, "", "", err
	}
	return setup(ctx, env, opt)
}

// newClient 拉取配置并构造客户端。
//
// 连接池按"低频 I/O"配置:守护程序每 30 秒才做一次小请求,
// 不需要大池子。每个空闲连接约占 8-32KB(TCP 缓冲 + TLS 状态)。
//
// 双栈认证会并发两个请求,MaxConnsPerHost 留 2 够用。
func newClient(ctx context.Context, opt *Options, authURL, acid string, log *slog.Logger) (*srun.Client, error) {
	jar, _ := cookiejar.New(nil)
	hc := &http.Client{
		Timeout: opt.Timeout,
		// 门户会话靠 cookie 维持,jar 不能少。
		Jar: jar,
		Transport: &http.Transport{
			MaxIdleConns:        2,
			MaxIdleConnsPerHost: 1,
			MaxConnsPerHost:     2, // 双栈并发需要
			IdleConnTimeout:     60 * time.Second,
			DisableCompression:  true,
		},
	}
	// 登录请求本身要 25~60 秒才有回应,单次 HTTP 超时必须大于它,
	// 否则请求会在 http.Client 这一层被掐掉,登录永远失败。
	if hc.Timeout < srun.LoginTimeout {
		hc.Timeout = srun.LoginTimeout
	}
	cfg, err := srun.FetchConfig(ctx, hc, authURL, acid)
	if err != nil {
		return nil, err
	}
	return srun.NewClient(authURL, cfg, hc, log)
}

// loadAccount 读取账号文件。
func loadAccount(opt *Options) (*account.Account, error) {
	path := opt.AccountPath
	if path == "" {
		path = platform.AccountPath()
	}
	return account.Load(path)
}

// accountLoader 按需重读账号文件。
//
// 用户可能在守护进程运行期间改了密码 —— 不重读就会一直用失效凭据重试。
type accountLoader struct {
	opt *Options
}

// ReloadCredentials 重新读取账号文件。
func (l *accountLoader) ReloadCredentials() (*account.Account, error) {
	return loadAccount(l.opt)
}

// printUserInfo 输出账户信息(仅在有终端时)。
// carry 是流量进位基数(1024 或 1000,来自服务端配置)。
func printUserInfo(w io.Writer, u srun.UserInfo, carry int64) {
	if carry <= 0 {
		carry = 1024
	}
	rows := [][2]string{
		{"用户名", u.UsernameWithDomain},
		{"IP", u.OnlineIP},
		{"已用流量", srun.FormatFlow(u.UsedFlow, carry, 1024)},
		{"已用时长", srun.FormatTime(u.UsedTime)},
		{"余额", "¥ " + u.Balance},
		{"套餐", u.ProductName},
	}
	width := 0
	for _, r := range rows {
		if len([]rune(r[0])) > width {
			width = len([]rune(r[0]))
		}
	}
	fmt.Fprintln(w, "-------------------------")
	fmt.Fprintln(w, "        已认证")
	fmt.Fprintln(w, "-------------------------")
	for _, r := range rows {
		fmt.Fprintf(w, "%-*s : %s\n", width, r[0], r[1])
	}
	fmt.Fprintln(w, "-------------------------")
}

// notice 在有终端时打印一行提示。
func notice(env *Env, format string, args ...any) {
	if platform.IsTerminal(env.Stdout) {
		fmt.Fprintf(env.Stdout, format+"\n", args...)
	}
}

// fail 输出错误并返回退出码。
//
// 一次性命令(login/status/logout/check)即使无 TTY 也必须把错误讲清楚 ——
// 只有守护模式才完全静默(daemon 用 logger 写文件)。
func fail(env *Env, err error) int {
	fmt.Fprintf(env.Stderr, "错误: %v\n", err)
	return 1
}

// trimSpace 去掉首尾空白与引号(命令行粘贴 URL 时常带引号)。
func trimSpace(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, `"'`)
	return s
}
