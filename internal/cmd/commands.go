package cmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"portal/internal/account"
	"portal/internal/daemon"
	"portal/internal/platform"
	"portal/internal/srun"
)

// Login 认证一次。
func Login(ctx context.Context, env *Env, opt *Options) int {
	cli, log, closeLog, authURL, acid, err := setup(ctx, env, opt)
	if err != nil {
		return fail(env, err)
	}
	defer closeLog()

	// 认证地址记入记忆文件,之后可省略 URL
	if err := account.SaveEnv(authURL, acid); err != nil {
		log.Warn("保存认证地址失败", "错误", err.Error())
	}

	online, err := cli.CheckOnline(ctx)
	if err != nil {
		return fail(env, fmt.Errorf("查询在线状态失败: %w", err))
	}
	if online {
		notice(env, "已在线,无需重复认证。")
		printUserInfo(env.Stdout, cli.UserInfo, cli.TrafficCarry())
		return 0
	}

	acct, err := loadAccount(opt)
	if err != nil {
		return fail(env, err)
	}
	// 与守护进程的自动认证互斥,避免同时登录产生重复会话
	release, err := acquireAuthLock(opt.Timeout)
	if err != nil {
		return fail(env, fmt.Errorf("等待认证锁失败(可能有其他认证操作正在进行): %w", err))
	}
	defer release()

	if err := cli.Login(ctx, acct.Username, acct.Password, ""); err != nil {
		return fail(env, fmt.Errorf("认证失败: %w", err))
	}
	notice(env, "认证成功。")
	printUserInfo(env.Stdout, cli.UserInfo, cli.TrafficCarry())
	return 0
}

// acquireAuthLock 取得认证操作锁(失败不阻塞,直接返回错误)。
//
// 只保护"会改变认证状态"的操作;状态查询不加锁。
func acquireAuthLock(timeout time.Duration) (func(), error) {
	l, err := platform.NewAuthLock()
	if err != nil {
		// 拿不到锁不该阻断认证 —— 退化为无锁,顶多偶尔冲突
		return func() {}, nil
	}
	return l.Acquire(timeout)
}

// daemonAuthLocker 供守护进程使用的认证锁适配器。
type daemonAuthLocker struct {
	lock    *platform.AuthLock
	timeout time.Duration
}

// Lock 取得认证锁,超时则返回错误(守护层会跳过本轮认证)。
func (a *daemonAuthLocker) Lock() (func(), error) {
	return a.lock.Acquire(a.timeout)
}

// Status 查询在线状态。退出码:在线 0,离线 1。
func Status(ctx context.Context, env *Env, opt *Options) int {
	cli, _, closeLog, _, _, err := setup(ctx, env, opt)
	if err != nil {
		return fail(env, err)
	}
	defer closeLog()

	online, err := cli.CheckOnline(ctx)
	if err != nil {
		return fail(env, fmt.Errorf("查询在线状态失败: %w", err))
	}
	if !online {
		notice(env, "当前离线。")
		return 1
	}
	printUserInfo(env.Stdout, cli.UserInfo, cli.TrafficCarry())
	return 0
}

// Logout 注销下线。
func Logout(ctx context.Context, env *Env, opt *Options) int {
	cli, _, closeLog, _, _, err := setup(ctx, env, opt)
	if err != nil {
		return fail(env, err)
	}
	defer closeLog()

	// 注销需要先知道当前在线的账号
	if _, err := cli.CheckOnline(ctx); err != nil {
		return fail(env, fmt.Errorf("查询在线状态失败: %w", err))
	}
	if !cli.IsOnline {
		notice(env, "当前不在线,无需注销。")
		return 0
	}
	// 与守护进程的自动认证互斥
	release, err := acquireAuthLock(opt.Timeout)
	if err != nil {
		return fail(env, fmt.Errorf("等待认证锁失败(可能有其他认证操作正在进行): %w", err))
	}
	defer release()

	if err := cli.SignOut(ctx); err != nil {
		return fail(env, fmt.Errorf("注销失败: %w", err))
	}
	notice(env, "已注销。")
	// 守护进程会自动重新认证 —— 提醒用户,免得以为注销没生效
	if daemonRunning() {
		notice(env, "提示:检测到守护进程在运行,它会很快重新认证。需要保持离线请先停止守护进程。")
	}
	return 0
}

// daemonRunning 检测是否有守护进程在运行(尝试取得单实例锁)。
//
// 取得锁说明没有守护进程;拿不到说明有 —— 但本进程也可能短暂持有,
// 所以这个判断是"启发式"的,只用于提示文案。
func daemonRunning() bool {
	lockPath, err := platform.LockPath()
	if err != nil {
		return false
	}
	lock, err := platform.AcquireLock(lockPath)
	if err != nil {
		return true // 拿不到 = 别人持有 = 守护进程在跑
	}
	lock.Release()
	return false
}

// Daemon 常驻保活:周期性检查在线状态,确认掉线就自动重新认证。
//
// 与 install 的分工:install 负责"开机自启"的服务配置,
// daemon 只是运行形态 —— 装好服务后由 systemd 拉起,或在终端里手动跑。
func Daemon(ctx context.Context, env *Env, opt *Options) int {
	// 保活模式专用:降低 GOMAXPROCS 省线程栈(19 线程 → 6,约 0.9MB)
	platform.SetupDaemonProcs()
	// 内存指标观测(默认关闭,通过 PORTAL_METRICS 开启)
	platform.SetupMetrics()

	authURL, acid, err := resolveTarget(trimSpace(opt.URL))
	if err != nil {
		return fail(env, err)
	}
	// 守护模式强制静默:日志一律写文件
	log, closeLog := opt.logger(env, "")
	defer closeLog()

	// 清理历史遗留的超额日志备份(轮转本身由动态写入器在写入时完成)
	if logPath, err := platform.LogPath(); err == nil {
		policy := platform.LogRotatePolicyFrom(opt.LogRotateMB, opt.LogKeep)
		platform.CleanOrphanLogs(logPath, policy.Keep)
	}

	// 内存指标观测(默认关闭)
	stopMetrics, _ := platform.StartMetrics(log)
	defer stopMetrics()

	// 单实例保护
	lockPath, err := platform.LockPath()
	if err != nil {
		return fail(env, err)
	}
	lock, err := platform.AcquireLock(lockPath)
	if err != nil {
		return fail(env, err) // 已有实例在运行时错误信息已说明原因
	}
	defer lock.Release()

	acct, err := loadAccount(opt)
	if err != nil {
		return fail(env, err) // 本地配置错误:直接退出,不重试
	}

	// 收到 SIGTERM/Ctrl-C 时优雅退出
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	platform.NotifyInterrupt(cancel)

	// 多网卡模式:每张网卡的校园网 IP 各守一个会话。
	// 单网卡模式只盯默认路由那一个 IP,另一张网卡掉线时它无感知。
	if opt.MultiNIC {
		return runMultiNICDaemon(ctx, env, opt, authURL, acid, log, acct)
	}

	// 客户端初始化纳入守护循环:开机时网络可能还没就绪,
	// 这时拉不到配置页 —— 退避重试直到网络可用,而不是直接退出。
	boot := daemon.NewBootstrapper(
		func(ctx context.Context) (daemon.PortalClient, error) {
			cli, err := newClient(ctx, opt, authURL, acid, log)
			if err != nil {
				return nil, err
			}
			cli.SetRefreshContext(srun.RefreshContext{AuthURL: authURL, Acid: acid})
			return cli, nil
		},
		log,
		opt.Interval,
		opt.Timeout,
	)
	cli, err := boot.Ensure(ctx)
	if err != nil {
		// 只有 ctx 取消才会到这里(网络不通会一直重试)
		return fail(env, err)
	}
	_ = account.SaveEnv(authURL, acid)

	d := daemon.New(cli, acct, daemon.Options{
		Interval: opt.Interval,
		Timeout:  opt.Timeout,
		Logger:   log,
	})
	// 认证连续失败时按需重读账号文件(用户可能改了密码)
	d.SetCredentialLoader(&accountLoader{opt: opt})
	// 与手动 login/logout 互斥,避免同时认证产生重复会话
	if lock, err := platform.NewAuthLock(); err == nil {
		d.SetAuthLocker(&daemonAuthLocker{lock: lock, timeout: opt.Timeout})
	}
	if err := d.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		log.Error("守护进程异常退出", "错误", err.Error())
		return 1
	}
	return 0
}

// Check 离线校验账号文件(不联网),并显示最终选中的各路径。
// runMultiNICDaemon 以多网卡模式运行守护进程。
//
// 与单网卡模式的区别:单网卡只盯配置页给出的那个 IP(即默认路由网卡),
// 另一张网卡掉线时它照样报"在线",掉线永远得不到修复。
// 多网卡模式为每张网卡的校园网 IP 各跑一条守护循环。
func runMultiNICDaemon(
	ctx context.Context,
	env *Env,
	opt *Options,
	authURL, acid string,
	log *slog.Logger,
	acct *account.Account,
) int {
	ips, err := daemon.DiscoverCampusIPs()
	if err != nil {
		return fail(env, err)
	}
	if len(ips) == 0 {
		return fail(env, errors.New("未发现可用的校园网 IPv4 地址(网卡未连接或未获取到地址)"))
	}
	log.Info("检测到校园网地址", "IP", daemon.DescribeIPs(ips))

	guard := daemon.NewMultiNICGuard(
		func(ctx context.Context, ip string) (daemon.PortalClient, error) {
			cli, err := newClient(ctx, opt, authURL, acid, log)
			if err != nil {
				return nil, err
			}
			cli.SetRefreshContext(srun.RefreshContext{AuthURL: authURL, Acid: acid})
			return cli, nil
		},
		acct,
		daemon.Options{
			Interval: opt.Interval,
			Timeout:  opt.Timeout,
			Logger:   log,
		},
		log,
	)

	if err := guard.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		log.Error("多网卡守护异常退出", "错误", err.Error())
		return 1
	}
	return 0
}

func Check(env *Env, opt *Options) int {
	acct, err := loadAccount(opt)
	if err != nil {
		return fail(env, err)
	}
	path := opt.AccountPath
	if path == "" {
		path = platform.AccountPath()
	}
	fmt.Fprintf(env.Stdout, "账号文件: %s (用户: %s)\n", path, acct.Username)

	// 记忆文件与运行数据的位置 —— 排查"配置读到了但没写回去"这类问题时有用
	envPath := platform.EnvPath()
	if b, err := os.ReadFile(envPath); err == nil {
		fmt.Fprintf(env.Stdout, "记忆文件: %s (%s)\n", envPath, strings.TrimSpace(string(b)))
	} else {
		fmt.Fprintf(env.Stdout, "记忆文件: %s (不存在)\n", envPath)
	}
	if logPath, err := platform.LogPath(); err == nil {
		fmt.Fprintf(env.Stdout, "日志文件: %s\n", logPath)
	}
	if opt.Portable {
		fmt.Fprintln(env.Stdout, "模式: 便携(配置与运行数据均在可执行文件同目录)")
	} else {
		fmt.Fprintln(env.Stdout, "模式: 标准")
	}
	return 0
}

// Install 安装开机自启服务。
func Install(ctx context.Context, env *Env, opt *Options) int {
	// 服务启动时需要完整的认证页 URL(含 ac_id),因此这里保留原始 URL 而非仅 origin。
	rawURL := trimSpace(opt.URL)
	if rawURL == "" {
		// 未给 URL:用记忆文件里的地址(origin + ac_id 重组)
		envData := account.ReadEnv()
		if envData.AuthURL != "" && envData.Acid != "" {
			rawURL = envData.AuthURL + "/srun_portal_pc?ac_id=" + envData.Acid
		}
	}
	exe, err := platform.ExecPath()
	if err != nil {
		return fail(env, err)
	}
	args := platform.DaemonArgs(rawURL)
	if opt.MultiNIC {
		// 多网卡守卫必须写进服务参数:自启服务要覆盖全部网卡,
		// 只在命令行临时加一次没有意义。
		args = append(args, "--multi-nic")
	}
	if err := platform.Install(platform.InstallOptions{
		ExecPath: exe,
		Args:     args,
		URL:      rawURL,
		NoEnable: opt.NoEnable,
	}); err != nil {
		return fail(env, err)
	}
	if opt.NoEnable {
		notice(env, "已生成服务配置文件(未启用)。")
		return 0
	}
	notice(env, "已安装开机自启服务。")
	notice(env, "服务状态: %s", platform.Status())
	return 0
}

// Uninstall 卸载开机自启服务。
func Uninstall(env *Env, opt *Options) int {
	if err := platform.Uninstall(); err != nil {
		return fail(env, err)
	}
	notice(env, "已卸载开机自启服务。")
	return 0
}

// ServiceStatus 显示服务自启状态。
func ServiceStatus(env *Env, opt *Options) int {
	fmt.Fprintf(env.Stdout, "服务: %s\n状态: %s\n", platform.ServiceName, platform.Status())
	return 0
}
