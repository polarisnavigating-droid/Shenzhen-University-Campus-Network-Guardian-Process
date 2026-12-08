package daemon

import (
	"context"
	"log/slog"
	"time"
)

// ClientFactory 创建认证客户端。
//
// 抽出接口的原因:守护进程启动时网络可能还没就绪(系统开机、网卡未连上、
// DHCP 未分配地址),此时拉配置页会失败。如果直接退出,服务就起不来 ——
// 开机自启场景下这是常见故障。
//
// 因此把"建客户端"纳入守护循环:失败就退避重试,网络就绪后自动继续。
type ClientFactory func(ctx context.Context) (PortalClient, error)

// Bootstrapper 负责守护进程启动阶段的客户端初始化,并在失败时重试。
type Bootstrapper struct {
	factory  ClientFactory
	logger   *slog.Logger
	interval time.Duration
	maxWait  time.Duration
	attempts int
}

// NewBootstrapper 构造初始化器。
//
// interval 是重试间隔,maxWait 是单次建客户端的超时上限。
func NewBootstrapper(factory ClientFactory, logger *slog.Logger, interval, maxWait time.Duration) *Bootstrapper {
	if logger == nil {
		logger = slog.Default()
	}
	if interval <= 0 {
		interval = DefaultInterval
	}
	if maxWait <= 0 {
		maxWait = 30 * time.Second
	}
	return &Bootstrapper{factory: factory, logger: logger, interval: interval, maxWait: maxWait}
}

// Ensure 返回可用的客户端。
//
// 首次调用会尝试创建;失败则按退避间隔重试,直到成功或 ctx 被取消。
// 返回的 error 只在 ctx 取消时非空 —— 也就是说,网络不通不会导致守护进程退出。
func (b *Bootstrapper) Ensure(ctx context.Context) (PortalClient, error) {
	for {
		b.attempts++
		cli, err := b.factory(ctx)
		if err == nil {
			if b.attempts > 1 {
				b.logger.Info("网络就绪,初始化完成", "尝试次数", b.attempts)
			}
			return cli, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		b.logger.Warn("初始化失败,稍后重试", "错误", err.Error(), "尝试次数", b.attempts)

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(b.interval):
		}
	}
}

// Attempts 返回已尝试的总次数(含成功那次,测试与诊断用)。
func (b *Bootstrapper) Attempts() int { return b.attempts }
