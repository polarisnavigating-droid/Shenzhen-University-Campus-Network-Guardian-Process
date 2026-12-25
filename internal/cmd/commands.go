package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"portal/internal/account"
	"portal/internal/daemon"
	"portal/internal/platform"
	"portal/internal/router"
	"portal/internal/srun"
)

// Login 认证一次。
func Login(ctx context.Context, env *Env, opt *Options) int {
	// 宿舍区(Dr.COM)走独立路径:协议、展示字段都不同
	if portalZone() == "dorm" {
		return dormLogin(ctx, env, opt)
	}
	cli, log, closeLog, authURL, acid, err := setupWithAccount(ctx, env, opt)
	if err != nil {
		return fail(env, err)
	}
	defer closeLog()

	// 认证地址记入记忆文件,之后可省略 URL
	// (读-改-写:保留 drcomURL/lastProto 等双区字段,不能整文件覆盖)
	envData := account.ReadEnv()
	envData.AuthURL, envData.Acid = authURL, acid
	if err := account.SaveEnvFull(envData); err != nil {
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
	if portalZone() == "dorm" {
		return dormStatus(ctx, env, opt)
	}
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
	if portalZone() == "dorm" {
		return dormLogout(ctx, env, opt)
	}
	cli, _, closeLog, _, _, err := setupWithAccount(ctx, env, opt)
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

	// 认证地址:命令行 > 记忆文件。宿舍区单用时可能没有教学区地址 ——
	// 那不该拦住守护进程(router 会按 SSID 选协议,教学区地址只在需要时用)。
	authURL, acid, err := resolveTarget(trimSpace(opt.URL))
	if err != nil {
		envData := account.ReadEnv()
		if envData.AuthURL == "" && envData.DrcomURL != "" {
			authURL, acid = "", "" // 只有宿舍区配置,继续
		} else {
			return fail(env, err)
		}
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

	// 双区路由:按 SSID 在 srun(教学)/Dr.COM(宿舍)之间切换。
	// srun 客户端惰性构造(拉配置页需要网络,失败可重试),drcom 构造零开销。
	envData := account.ReadEnv()
	sw := router.New(router.Config{
		Srun: func(ctx context.Context) (router.Portal, error) {
			// 没有教学区地址时不能构造 srun 客户端 —— 说清楚原因,
			// 免得用户看到"拉配置失败"这种没法理解的报错
			if authURL == "" || acid == "" {
				return nil, errors.New("未配置教学区认证地址(运行 portal setup 补配)")
			}
			cli, err := newClient(ctx, opt, authURL, acid, log)
			if err != nil {
				return nil, err
			}
			cli.SetRefreshContext(srun.RefreshContext{AuthURL: authURL, Acid: acid})
			return cli, nil
		},
		DrcomNew:  func() router.Portal { return dormClient() },
		LastProto: router.ProtoName(envData.LastProto),
		SaveLast:  func(p router.ProtoName) { _ = account.SaveProto(string(p)) }, //nolint:errcheck // 持久化失败不影响守护
	})
	// 客户端初始化纳入守护循环:开机时网络可能还没就绪,
	// 这时拉不到配置页 —— 退避重试直到网络可用,而不是直接退出。
	// router 构造本身零网络开销,重试发生在 tick 的首次查询里。
	boot := daemon.NewBootstrapper(
		func(ctx context.Context) (daemon.PortalClient, error) { return sw, nil },
		log,
		opt.Interval,
		opt.Timeout,
	)
	cli, err := boot.Ensure(ctx)
	if err != nil {
		// 只有 ctx 取消才会到这里(网络不通会一直重试)
		return fail(env, err)
	}
	// 记忆文件读-改-写:保留 drcomURL/lastProto,只更新教学区字段
	envData.AuthURL, envData.Acid = authURL, acid
	_ = account.SaveEnvFull(envData) //nolint:errcheck // 记忆文件写失败不影响守护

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
	// 服务启动参数只写 `daemon`,不写死某个区的认证页 URL。
	//
	// 双区模式下守护进程按当前 WiFi 自选协议(SZU_WIFI → srun,
	// SZU_CTC&CMCC → Dr.COM),两个区的地址都在记忆文件里。
	// 把教学区 URL 写进 ExecStart 等于把常驻进程绑死在那一区 ——
	// 人在宿舍时它仍去查教学区门户。
	//
	// 用户显式给了 URL 才写进去(自定义门户/单区部署场景)。
	rawURL := trimSpace(opt.URL)
	exe, err := platform.ExecPath()
	if err != nil {
		return fail(env, err)
	}
	args := platform.DaemonArgs(rawURL)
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
