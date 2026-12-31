// Package daemon 实现常驻保活:周期检查在线状态,掉线即自动重新认证。
package daemon

import (
	"context"
	"log/slog"
	"time"

	"portal/internal/account"
	"portal/internal/srun"
)

// State 是守护进程的运行状态。
//
// 关键区分:StatusUnknown(查不到状态)≠ StatusOffline(确认离线)。
// 网络抖动时服务器查不到,不代表会话已失效 —— 此时不该触发重新认证。
type State int

const (
	// StateChecking 正在查询认证状态。
	StateChecking State = iota
	// StateOnline 已认证在线。
	StateOnline
	// StateOffline 确认未认证(服务端明确返回非在线)。
	StateOffline
	// StateAuthenticating 正在执行认证。
	StateAuthenticating
	// StateBackoff 临时失败,等待下次重试。
	StateBackoff
	// StateNeedsAttention 出现无法自动恢复的错误(如账号欠费),需人工处理。
	StateNeedsAttention
)

// String 返回状态名。
func (s State) String() string {
	switch s {
	case StateChecking:
		return "检查中"
	case StateOnline:
		return "在线"
	case StateOffline:
		return "离线"
	case StateAuthenticating:
		return "认证中"
	case StateBackoff:
		return "退避等待"
	case StateNeedsAttention:
		return "需人工处理"
	default:
		return "未知"
	}
}

// Options 是守护循环的配置。
type Options struct {
	Interval   time.Duration // 轮询间隔
	Timeout    time.Duration // 单次 HTTP 超时
	Logger     *slog.Logger  // 日志器(nil 则用默认)
	MaxBackoff time.Duration // 连续失败后的最大退避间隔(0 表示不退避)

	// DedupeWindow 是重复错误日志的抑制窗口(0 表示默认 5 分钟)。
	DedupeWindow time.Duration

	// Jitter 是退避抖动的比例(0 表示不抖动)。0.2 = ±20%。
	Jitter float64
	// Rand 随机源(nil 用全局 rand)。测试可注入确定性随机源。
	Rand func() float64
	// PermanentInterval 是永久性错误的低频重试间隔(0 表示用 MaxBackoff)。
	PermanentInterval time.Duration

	// RefreshBeforeRetry 是连续认证失败多少次后刷新配置(0 表示关闭)。
	//
	// 刷新的意义:网络切换后客户端手里的 IP 已失效,继续用旧 IP 认证
	// 必然失败。刷新会重新拉配置页并用本机网卡地址校正。
	RefreshBeforeRetry int
}

// DefaultInterval 是默认轮询间隔。
const DefaultInterval = 20 * time.Second

// DefaultDedupeWindow 是默认的错误去重窗口。
const DefaultDedupeWindow = 5 * time.Minute

// DefaultRefreshBeforeRetry 是默认的配置刷新阈值。
//
// 连续 3 次认证失败即刷新:足够容忍偶发失败,又不会在网络真的断开时
// 反复拉配置页(每次刷新都是一次 HTTP 请求)。
const DefaultRefreshBeforeRetry = 3

// PortalClient 是守护循环依赖的最小客户端能力集合(便于测试替身注入)。
type PortalClient interface {
	CheckOnline(ctx context.Context) (bool, error)
	Login(ctx context.Context, username, password, domain string) error
	Describe() string
	UserInfoOf() srun.UserInfo
}

// Refresher 是可选能力:客户端支持刷新运行时配置。
//
// 用接口断言而非硬依赖,是为了保持测试替身的简单 ——
// 不想实现刷新的替身只需不实现这个方法。
type Refresher interface {
	Refresh(ctx context.Context) error
}

// CredentialLoader 是可选能力:按需重新读取账号文件。
//
// 用户可能在守护运行期间改了密码。认证失败时重新读一次,
// 能避免"用失效凭据无限重试"。
type CredentialLoader interface {
	ReloadCredentials() (*account.Account, error)
}

// AuthLocker 是可选能力:协调"会改变认证状态"的操作。
//
// 手动执行 login/logout 与守护自动认证同时发生时会互相干扰,
// 用同一把锁把它们串行化。
type AuthLocker interface {
	// Lock 取得认证锁;返回的释放函数必须被调用。
	// 返回错误表示拿不到锁(此时应跳过认证,而不是强行执行)。
	Lock() (release func(), err error)
}

// Daemon 是保活循环。
type Daemon struct {
	client   PortalClient
	acct     *account.Account
	opts     Options
	log      *slog.Logger
	dedupe   *dedupeLogger
	failures int
	state    State
	online   bool

	// authFailures 专记认证失败次数(与 failures 分开):
	// 查询失败不该触发配置刷新,只有认证一直失败才说明参数可能失效了。
	authFailures int
	// credLoader 按需重读账号文件(可选)
	credLoader CredentialLoader
	// authLocker 与手动 login/logout 互斥(可选)
	authLocker AuthLocker
}

// New 构造守护实例。
func New(cli PortalClient, acct *account.Account, opts Options) *Daemon {
	if opts.Interval <= 0 {
		opts.Interval = DefaultInterval
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.MaxBackoff <= 0 {
		opts.MaxBackoff = 5 * opts.Interval
	}
	if opts.DedupeWindow == 0 {
		opts.DedupeWindow = DefaultDedupeWindow
	}
	if opts.PermanentInterval == 0 {
		opts.PermanentInterval = opts.MaxBackoff
	}
	if opts.RefreshBeforeRetry == 0 {
		opts.RefreshBeforeRetry = DefaultRefreshBeforeRetry
	}
	if opts.Rand == nil {
		opts.Rand = defaultRand
	}
	return &Daemon{
		client: cli,
		acct:   acct,
		opts:   opts,
		log:    opts.Logger,
		dedupe: newDedupeLogger(opts.Logger, opts.DedupeWindow),
		state:  StateChecking,
	}
}

// SetCredentialLoader 设置凭据重载器(守护运行期间按需重读账号文件)。
func (d *Daemon) SetCredentialLoader(l CredentialLoader) { d.credLoader = l }

// SetAuthLocker 设置认证锁(与手动 login/logout 互斥)。
func (d *Daemon) SetAuthLocker(l AuthLocker) { d.authLocker = l }

// State 返回当前状态。
func (d *Daemon) State() State { return d.state }

// setState 切换状态并在发生变化时记日志。
//
// 日志策略:正常路径不输出,只有问题或状态实质变化才记。
// "检查中"是瞬时状态 —— 每轮轮询都经过它(在线→检查中→在线),
// 记下来就是每天上万行噪声。涉及瞬时状态的变迁一律不记。
func (d *Daemon) setState(s State) {
	if d.state == s {
		return
	}
	old := d.state
	d.state = s
	if isTransientState(old) || isTransientState(s) {
		return
	}
	d.log.Info("状态变化", "从", old.String(), "到", s.String())
}

// isTransientState 判断状态是否为瞬时态(轮询过程会经过,不构成事件)。
func isTransientState(s State) bool {
	return s == StateChecking
}

// Run 运行守护循环直到 ctx 被取消。
//
// 行为:
//   - 启动即检查一次
//   - 之后每 Interval 检查一次;确认掉线才重新认证
//   - 网络异常只退避重试,不触发认证(避免网络抖动把会话踢掉)
//   - 永久性错误(欠费/账号禁用)进入 NEEDS_ATTENTION,低频重试
//   - 任何情况下都不主动退出
func (d *Daemon) Run(ctx context.Context) error {
	d.log.Info("守护进程启动",
		"目标", d.client.Describe(),
		"间隔", d.opts.Interval.String(),
		"账号", d.acct.Username)

	d.tick(ctx)

	timer := time.NewTimer(0)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			// 中断先提示再退出 —— 用户主动停的是"被中断",不是故障,
			// 但要让人知道它确实停了、为什么停
			d.log.Info("收到中断信号,正在退出", "最终状态", d.state.String())
			return ctx.Err()
		case <-timer.C:
			d.tick(ctx)
			timer.Reset(d.nextInterval())
		}
	}
}

// tick 执行一轮:查询状态 → 确认掉线才重连。
func (d *Daemon) tick(ctx context.Context) {
	d.setState(StateChecking)
	online, err := d.client.CheckOnline(ctx)
	switch {
	case err != nil:
		// 查不到状态 ≠ 已掉线。网络抖动时不应触发重新认证。
		d.failures++
		d.dedupe.Warn("状态查询失败(不视为掉线)", err, "连续失败", d.failures)
		d.setState(StateBackoff)
		return

	case online:
		// 已在线是正常路径,不记日志(要排障时看启动那条的目标信息即可)
		d.online = true
		d.failures = 0
		d.setState(StateOnline)
		return

	default:
		// 服务端明确返回非在线 → 确认掉线
		// 掉线是真问题,记一条;之后"尝试认证/认证成功"属正常流程,不记
		if d.online {
			d.log.Warn("检测到掉线,准备重连")
		}
		d.online = false
		d.setState(StateAuthenticating)
		d.tryReconnect(ctx)
	}
}

// tryReconnect 尝试重新认证,并按错误类别决定后续策略。
//
// 认证连续失败时做两件事(都是"按需",不是每轮都做):
//  1. 刷新运行时配置 —— 网络切换后客户端手里的 IP 已失效
//  2. 重读账号文件     —— 用户可能在运行期间改了密码
func (d *Daemon) tryReconnect(ctx context.Context) {
	// 与手动 login/logout 互斥:拿不到锁就跳过这轮,下轮再来。
	// 强行并发认证会产生重复会话。
	if d.authLocker != nil {
		release, err := d.authLocker.Lock()
		if err != nil {
			d.dedupe.Warn("认证锁被占用,本轮跳过认证", err)
			d.setState(StateBackoff)
			return
		}
		defer release()
	}

	err := d.client.Login(ctx, d.acct.Username, d.acct.Password, "")
	if err == nil {
		d.failures = 0
		d.authFailures = 0
		d.online = true
		d.setState(StateOnline)
		// 重新认证成功是正常路径 —— 不记日志(掉线那条已说明发生了什么)
		return
	}

	d.failures++
	d.authFailures++

	// 连续认证失败 → 刷新配置 + 重读凭据
	if d.opts.RefreshBeforeRetry > 0 && d.authFailures >= d.opts.RefreshBeforeRetry {
		d.refreshRuntime(ctx)
		d.reloadCredentials()
	}

	if srun.IsPermanent(err) {
		// 永久错误:重试无用(短期),降频重试并明确提示人工处理
		d.setState(StateNeedsAttention)
		d.dedupe.Error("认证失败(需人工处理)", err,
			"错误类别", srun.KindPermanent.String(),
			"提示", "账号欠费/被禁用/凭据错误,程序会低频重试")
		return
	}
	d.setState(StateBackoff)
	d.dedupe.Error("认证失败,将在下个周期重试", err, "连续失败", d.failures)
}

// refreshRuntime 刷新客户端的运行时配置(IP、认证参数)。
//
// 客户端不支持刷新时静默跳过 —— 那是可选能力,不是必须。
func (d *Daemon) refreshRuntime(ctx context.Context) {
	r, ok := d.client.(Refresher)
	if !ok {
		return
	}
	if err := r.Refresh(ctx); err != nil {
		d.log.Warn("刷新配置失败", "错误", err.Error())
		return
	}
	d.authFailures = 0 // 刷新过就重置计数,给新的配置一次机会
}

// reloadCredentials 重读账号文件。
//
// 用户可能在守护运行期间改了密码 —— 不重读就会一直用旧凭据重试。
func (d *Daemon) reloadCredentials() {
	if d.credLoader == nil {
		return
	}
	acct, err := d.credLoader.ReloadCredentials()
	if err != nil {
		d.log.Warn("重读账号文件失败", "错误", err.Error())
		return
	}
	d.acct = acct
}

// nextInterval 计算下一轮间隔:失败时按指数退避 + 抖动。
func (d *Daemon) nextInterval() time.Duration {
	base := d.opts.Interval
	if d.failures > 0 {
		base = d.backoffBase()
	}
	if d.state == StateNeedsAttention && d.opts.PermanentInterval > base {
		base = d.opts.PermanentInterval
	}
	return d.applyJitter(base)
}

// backoffBase 返回指数退避的基础间隔(不含抖动):1× → 2× → 4×,上限 MaxBackoff。
// backoffBase 返回指数退避的**最终间隔**(已含抖动,且不超过 MaxBackoff)。
//
// 顺序很重要:先算指数值 → 加抖动 → 再截断到 MaxBackoff。
// 若先截断再加抖动,实际最大等待会变成 MaxBackoff × 1.2,
// 文档里说的"上限"就不是真的上限。
func (d *Daemon) backoffBase() time.Duration {
	shift := d.failures - 1
	if shift > 10 { // 防止位移溢出
		shift = 10
	}
	d2 := d.opts.Interval * time.Duration(1<<uint(shift))
	d2 = d.applyJitter(d2)
	if d2 > d.opts.MaxBackoff {
		return d.opts.MaxBackoff
	}
	return d2
}

// applyJitter 给间隔加随机抖动(±Jitter),避免多实例同时重连打爆服务器。
func (d *Daemon) applyJitter(dur time.Duration) time.Duration {
	if d.opts.Jitter <= 0 {
		return dur
	}
	// rand ∈ [0,1) → 因子 ∈ [1-Jitter, 1+Jitter)
	factor := 1 + (d.opts.Rand()*2-1)*d.opts.Jitter
	if factor < 0.1 {
		factor = 0.1
	}
	return time.Duration(float64(dur) * factor)
}

// Backoff 返回当前退避间隔(含抖动)。连续失败越多,间隔越长。
// 不超过 MaxBackoff。
func (d *Daemon) Backoff() time.Duration {
	if d.failures <= 0 {
		return 0
	}
	return d.backoffBase()
}

// IsOnline 返回当前已知的在线状态。
func (d *Daemon) IsOnline() bool { return d.online }
