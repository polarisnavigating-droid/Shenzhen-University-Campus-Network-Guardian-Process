package daemon

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"sort"
	"strings"
	"sync"
	"time"

	"portal/internal/account"
)

// MultiNICGuard 守护"多网卡各自一个会话"的场景。
//
// 背景:深大校园网按 IP 区分会话 —— 同一账号在有线网卡(172.31.x)和
// WiFi(172.28.x)上各有独立会话,互为备份。单 IP 守护进程只能盯住其中
// 一个:有线掉线时它照样在报"在线",于是掉线永远得不到修复。
//
// 做法:发现本机所有"校园网可路由"的 IPv4 地址,为每个地址跑一条独立的
// 守护循环。各循环互不干扰 —— 一个掉线只影响自己那一条。
//
// 关键细节:每条循环必须把自己的源 IP 绑在请求上。服务端只认请求的源 IP,
// 用 A 网卡的地址去查 B 网卡的会话,服务端会返回 not_online。
type MultiNICGuard struct {
	// factory 按目标 IP 创建客户端。
	factory func(ctx context.Context, ip string) (PortalClient, error)
	// acct 是账号凭据:每条守护循环用它认证。
	acct *account.Account
	// opts 是每条守护循环的公共参数。
	opts Options
	// log 是日志器。
	log *slog.Logger
	// discover 返回当前要守护的 IP 列表(测试可注入)。
	discover func() ([]string, error)
	// refreshInterval 是重新扫描网卡的间隔。
	refreshInterval time.Duration
}

// NewMultiNICGuard 构造多网卡守卫。
func NewMultiNICGuard(
	factory func(ctx context.Context, ip string) (PortalClient, error),
	acct *account.Account,
	opts Options,
	log *slog.Logger,
) *MultiNICGuard {
	if log == nil {
		log = slog.Default()
	}
	if opts.Interval <= 0 {
		opts.Interval = DefaultInterval
	}
	if opts.Logger == nil {
		opts.Logger = log
	}
	return &MultiNICGuard{
		factory:         factory,
		acct:            acct,
		opts:            opts,
		log:             log,
		discover:        DiscoverCampusIPs,
		refreshInterval: 2 * time.Minute,
	}
}

// Run 持续运行,直到 ctx 被取消。
//
// 启动时扫一次网卡,之后每隔 refreshInterval 重新扫描:
// 网卡是热插拔的(USB 网卡、笔记本合盖/开盖、切换 WiFi),
// 固定在启动时的网卡集合上会漏掉后来接上的。
//
// 每条 IP 一条 goroutine。新发现的 IP 会被加进来,消失的 IP 对应的
// goroutine 会被停掉。
func (g *MultiNICGuard) Run(ctx context.Context) error {
	g.log.Info("多网卡守卫启动")

	running := map[string]context.CancelFunc{}
	var mu sync.Mutex
	var wg sync.WaitGroup

	defer func() {
		mu.Lock()
		for _, cancel := range running {
			cancel()
		}
		mu.Unlock()
		wg.Wait()
		g.log.Info("多网卡守卫退出")
	}()

	scan := func() {
		ips, err := g.discover()
		if err != nil {
			g.log.Warn("扫描网卡失败,稍后重试", "错误", err.Error())
			return
		}
		mu.Lock()
		defer mu.Unlock()

		want := map[string]bool{}
		for _, ip := range ips {
			want[ip] = true
		}

		// 停掉消失的网卡
		for ip, cancel := range running {
			if !want[ip] {
				cancel()
				delete(running, ip)
				g.log.Info("网卡已离线,停止守护", "IP", ip)
			}
		}

		// 启动新出现的网卡
		for _, ip := range ips {
			if _, ok := running[ip]; ok {
				continue
			}
			subCtx, cancel := context.WithCancel(ctx)
			running[ip] = cancel
			wg.Add(1)
			go func(ip string) {
				defer wg.Done()
				g.runOne(subCtx, ip)
			}(ip)
		}
	}

	scan()
	ticker := time.NewTicker(g.refreshInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			scan()
		}
	}
}

// runOne 守护单个 IP 的会话。
func (g *MultiNICGuard) runOne(ctx context.Context, ip string) {
	// 每条循环独立建客户端:客户端内部绑定了源 IP,不能共用。
	boot := NewBootstrapper(func(ctx context.Context) (PortalClient, error) {
		return g.factory(ctx, ip)
	}, g.log, g.opts.Interval, 30*time.Second)

	cli, err := boot.Ensure(ctx)
	if err != nil {
		return // ctx 取消
	}

	// 把目标 IP 交给客户端(客户端负责绑定出口)。
	if t, ok := cli.(TargetIPSetter); ok {
		if err := t.SetTargetIP(ip); err != nil {
			g.log.Error("设置目标 IP 失败", "IP", ip, "错误", err.Error())
			return
		}
	}

	opts := g.opts
	opts.Logger = g.log.With("IP", ip)
	d := New(cli, g.acct, opts)
	d.Run(ctx)
}

// TargetIPSetter 是能切换认证目标 IP 的客户端能力(可选)。
//
// 用接口断言而非硬依赖:单网卡场景的客户端实现可以不管这个方法。
type TargetIPSetter interface {
	SetTargetIP(ip string) error
}

// DiscoverCampusIPs 发现本机所有可作为校园网认证目标的 IPv4 地址。
//
// 判定标准:该地址属于 RFC1918 私网,且不是回环/链路本地。
//
// 为什么不只看默认路由的那一个:多网卡场景下每张网卡的地址都是独立会话,
// 都要守。
func DiscoverCampusIPs() ([]string, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("枚举网卡失败: %w", err)
	}
	var out []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			v4 := ipNet.IP.To4()
			if v4 == nil {
				continue
			}
			if !v4.IsPrivate() {
				continue
			}
			out = append(out, v4.String())
		}
	}
	sort.Strings(out)
	return dedupeStrings(out), nil
}

func dedupeStrings(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range in {
		if seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// DescribeIPs 把 IP 列表拼成一行日志用文本。
func DescribeIPs(ips []string) string { return strings.Join(ips, ", ") }
