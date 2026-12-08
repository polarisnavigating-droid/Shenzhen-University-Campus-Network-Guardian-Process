package srun

import (
	"context"
	"fmt"
)

// RefreshFrom 重新获取配置页并更新客户端的运行时参数。
//
// 为什么需要:客户端构造时拿到的 IP、Portal 配置来自配置页,这些值会失效 ——
//
//   - 网络切换(校园网 ↔ 宿舍 WiFi ↔ 移动热点)后 IP 变了
//   - DHCP 续租后地址变了
//   - 系统休眠恢复后网卡重新协商了地址
//   - 服务端改了 AuthIP / TrafficCarry 等配置
//
// 原来的实现只在 NewClient 里刷新一次网卡地址,换网络后客户端仍用旧 IP,
// 认证必然失败(服务端看到的是另一个 IP)。
//
// 调用时机:认证出现异常(连续失败)时,而不是每轮都刷新 ——
// 每轮刷新会多一次 HTTP 请求,且配置页通常带 UI 定制信息,不一定稳定。
func (c *Client) RefreshFrom(ctx context.Context, authURL, acid string) error {
	cfg, err := FetchConfig(ctx, c.hc, authURL, acid)
	if err != nil {
		return fmt.Errorf("刷新配置失败: %w", err)
	}
	c.applyConfig(cfg)
	return nil
}

// RefreshContext 记住刷新所需的目标地址,使 Client 满足 daemon.Refresher 接口
// (daemon 层不关心 URL 从哪来)。
type RefreshContext struct {
	// AuthURL 是认证服务 origin。
	AuthURL string
	// Acid 是认证策略 ID。
	Acid string
}

// SetRefreshContext 记录刷新用的目标地址。
func (c *Client) SetRefreshContext(rc RefreshContext) { c.refreshCtx = rc }

// Refresh 实现 daemon.Refresher —— 用记录的目标地址刷新配置。
func (c *Client) Refresh(ctx context.Context) error {
	if c.refreshCtx.AuthURL == "" {
		return fmt.Errorf("未设置刷新目标地址")
	}
	return c.RefreshFrom(ctx, c.refreshCtx.AuthURL, c.refreshCtx.Acid)
}

// applyConfig 把新配置套用到现有客户端上。
//
// 不重建客户端的原因:HTTP 连接池可以复用,重建会丢失 keep-alive 连接。
func (c *Client) applyConfig(cfg *Config) {
	c.acid = cfg.Acid
	c.cfgIP = cfg.IP
	// 守护进程显式指定了目标 IP 时保持不动 —— 那是按网卡分工的产物,
	// 不能被配置页给的"默认路由 IP"覆盖掉。
	if c.bindLocalIP == "" {
		c.userIP = cfg.IP
	}
	c.doubleStackPC = cfg.Portal.DoubleStackPC
	c.accountFilter = cfg.Portal.AccountFilter
	c.trafficCarry = int64(cfg.Portal.TrafficCarry)
	if cfg.Portal.AuthIP != "" {
		c.v4Host = cfg.Portal.AuthIP
	}
	if cfg.Portal.AuthIP6 != "" {
		c.v6Host = cfg.Portal.AuthIP6
	}
	// 用本机网卡地址校正 —— 网络切换后配置页给的 IP 可能已经过时
	c.refreshIPsFromNIC()
	if c.doubleStackPC {
		c.discoverOtherStackIP()
	}
}

// CurrentIP 返回客户端当前使用的 IP(便于诊断与日志)。
func (c *Client) CurrentIP() string { return c.userIP }
