// Package router 按 SSID 把请求路由到对应认证协议。
//
// 深大两个宿舍/教学区用不同的认证系统:
//
//	SZU_WIFI      → 教学区,srun 协议(net.szu.edu.cn)
//	SZU_CTC&CMCC  → 宿舍区,Dr.COM 协议(172.30.255.42:801)
//	其他/有线     → 未知:先试上次成功的协议,不行就两个都试,成功后记住
//
// Switch 实现与 daemon.PortalClient 相同的方法集(Go 结构化接口,
// 无需互相导入),daemon 与命令行共用。
package router

import (
	"context"
	"fmt"
	"sync"

	"portal/internal/srun"
)

// ProtoName 标识认证协议。
type ProtoName string

const (
	// ProtoSrun 是教学区协议(深澜)。
	ProtoSrun ProtoName = "srun"
	// ProtoDrcom 是宿舍区协议(Dr.COM eportal)。
	ProtoDrcom ProtoName = "drcom"
)

// Portal 是两个协议客户端的共同能力集(与 daemon.PortalClient 同构)。
type Portal interface {
	CheckOnline(ctx context.Context) (bool, error)
	Login(ctx context.Context, username, password, domain string) error
	Describe() string
	UserInfoOf() srun.UserInfo
}

// 默认 SSID 映射(与用户确认的校园划分一致;SSID 名含 & 无需转义)。
var (
	DefaultTeachSSID = "SZU_WIFI"
	DefaultDormSSID  = "SZU_CTC&CMCC"
)

// Config 是路由器的配置。SSID/Srun/DrcomNew 均可注入以便测试。
type Config struct {
	TeachSSID string // 教学区 SSID;空则用 DefaultTeachSSID
	DormSSID  string // 宿舍区 SSID;空则用 DefaultDormSSID

	// SSID 探测当前 WiFi 名;空字符串表示有线或未连 WiFi。
	// 测试注入用;生产环境由 platform.WiFiSSID 提供。
	SSID func() string

	// Srun 惰性构造 srun 客户端(内部含拉配置页等网络操作,可能失败重试)。
	Srun func(ctx context.Context) (Portal, error)
	// DrcomNew 构造 drcom 客户端(纯本地,不会失败)。
	DrcomNew func() Portal

	// LastProto 是上次成功认证的协议(未知网络时的首选)。
	LastProto ProtoName
	// SaveLast 在成功认证后持久化首选协议;nil 表示不保存。
	SaveLast func(ProtoName)
}

// errSrunFailed 是错误来源哨兵:两个协议都失败时,可用 errors.Is 识别 srun 部分。
var errSrunFailed = fmt.Errorf("srun")

// Switch 是多协议路由客户端。
type Switch struct {
	cfg Config

	mu        sync.Mutex
	active    ProtoName // 当前认定的协议;"" 表示尚未确定
	srun      Portal
	srunTried bool // 本进程内已尝试过构造(成功后缓存,失败不缓存可重试)
	drcom     Portal
}

// New 创建路由客户端。
func New(cfg Config) *Switch {
	if cfg.TeachSSID == "" {
		cfg.TeachSSID = DefaultTeachSSID
	}
	if cfg.SSID == nil {
		// 没给探测函数就永远认不出网络 —— 退回"未知",由调用方兜底。
		// 显式写成空函数而不是留 nil,便于诊断:Describe 会显示"未知网络"。
		cfg.SSID = func() string { return "" }
	}
	if cfg.DormSSID == "" {
		cfg.DormSSID = DefaultDormSSID
	}
	return &Switch{cfg: cfg, active: cfg.LastProto}
}

// zone 返回当前网络类别:"教学" / "宿舍" / ""(未知)。
func (s *Switch) zone() string {
	ssid := ""
	if s.cfg.SSID != nil {
		ssid = s.cfg.SSID()
	}
	switch ssid {
	case s.cfg.TeachSSID:
		return "教学"
	case s.cfg.DormSSID:
		return "宿舍"
	default:
		return ""
	}
}

// clientOf 返回指定协议的客户端(惰性构造并缓存;srun 失败不缓存)。
func (s *Switch) clientOf(ctx context.Context, p ProtoName) (Portal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clientOfLocked(ctx, p)
}

func (s *Switch) clientOfLocked(ctx context.Context, p ProtoName) (Portal, error) {
	switch p {
	case ProtoSrun:
		if s.srun != nil {
			return s.srun, nil
		}
		if s.cfg.Srun == nil {
			return nil, fmt.Errorf("srun 客户端不可用(未配置工厂)")
		}
		cli, err := s.cfg.Srun(ctx)
		if err != nil {
			return nil, err // 网络类失败不缓存,下轮重试
		}
		s.srun, s.srunTried = cli, true
		return cli, nil
	case ProtoDrcom:
		if s.drcom != nil {
			return s.drcom, nil
		}
		if s.cfg.DrcomNew == nil {
			return nil, fmt.Errorf("drcom 客户端不可用(未配置工厂)")
		}
		s.drcom = s.cfg.DrcomNew()
		return s.drcom, nil
	default:
		return nil, fmt.Errorf("未知协议 %q", p)
	}
}

// order 返回尝试顺序:active 优先,否则 srun 在前(教学区为主)。
func (s *Switch) order() [2]ProtoName {
	if s.active == ProtoDrcom {
		return [2]ProtoName{ProtoDrcom, ProtoSrun}
	}
	return [2]ProtoName{ProtoSrun, ProtoDrcom}
}

// remember 记录成功使用的协议(内存 + 持久化偏好)。
func (s *Switch) remember(p ProtoName) {
	s.mu.Lock()
	s.active = p
	s.mu.Unlock()
	if s.cfg.SaveLast != nil {
		s.cfg.SaveLast(p)
	}
}

// setActive 只改内存中的当前协议,不写持久化偏好
// (在线查询得到的结论不如"登录成功"有资格改写用户偏好)。
func (s *Switch) setActive(p ProtoName) {
	s.mu.Lock()
	s.active = p
	s.mu.Unlock()
}

// CheckOnline 查询是否在线。语义约定与单协议客户端一致:
//   - (true, nil)   确认在线
//   - (false, nil)  至少一个协议明确回答离线 → 可放心重连
//   - (false, err)  全部查询失败 → 只能退避,绝不能触发重连
func (s *Switch) CheckOnline(ctx context.Context) (bool, error) {
	if zone := s.zone(); zone != "" {
		p := ProtoSrun
		if zone == "宿舍" {
			p = ProtoDrcom
		}
		cli, err := s.clientOf(ctx, p)
		if err != nil {
			return false, err
		}
		online, qerr := cli.CheckOnline(ctx)
		if online && qerr == nil {
			s.setActive(p)
		}
		return online, qerr
	}

	// 未知网络:逐个问完 —— 有线插在宿舍时,srun 说离线而 drcom 在线是正常情况,
	// 所以"第一个说离线"不能直接下结论,必须把两个都问完。
	var lastErr error
	offlineBy := ProtoName("")
	for _, p := range s.order() {
		cli, err := s.clientOf(ctx, p)
		if err != nil {
			lastErr = err
			continue
		}
		online, qerr := cli.CheckOnline(ctx)
		if qerr != nil {
			lastErr = qerr
			continue
		}
		if online {
			s.remember(p)
			return true, nil
		}
		if offlineBy == "" {
			offlineBy = p
		}
	}
	if offlineBy != "" {
		// 明确离线:它成为 active,后续登录先试它(只记内存,不改持久化偏好)
		s.setActive(offlineBy)
		return false, nil
	}
	return false, lastErr
}

// Login 发起认证。
//   - 已知网络:只试对应协议(两区认证系统互不相干,失败不换协议)
//   - 未知网络:按 order 逐个试,首个成功者被记住
func (s *Switch) Login(ctx context.Context, username, password, domain string) error {
	if zone := s.zone(); zone != "" {
		p := ProtoSrun
		if zone == "宿舍" {
			p = ProtoDrcom
		}
		cli, err := s.clientOf(ctx, p)
		if err != nil {
			return err
		}
		return cli.Login(ctx, username, password, domain)
	}

	var srunErr, drcomErr error
	for _, p := range s.order() {
		cli, err := s.clientOf(ctx, p)
		if err != nil {
			if p == ProtoSrun {
				srunErr = err
			} else {
				drcomErr = err
			}
			continue
		}
		err = cli.Login(ctx, username, password, domain)
		if err == nil {
			s.remember(p)
			return nil
		}
		if p == ProtoSrun {
			srunErr = err
		} else {
			drcomErr = err
		}
	}
	if srunErr == nil {
		return fmt.Errorf("drcom 认证失败: %w", drcomErr)
	}
	if drcomErr == nil {
		return fmt.Errorf("%w: %v", errSrunFailed, srunErr)
	}
	return fmt.Errorf("%w: %v; drcom: %v", errSrunFailed, srunErr, drcomErr)
}

// Active 返回当前认定的协议("" 表示尚未确定)。诊断用。
func (s *Switch) Active() ProtoName {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active
}

// Describe 返回当前路由状态,用于日志。
func (s *Switch) Describe() string {
	zone := s.zone()
	name := map[string]string{"教学": "教学区(srun)", "宿舍": "宿舍区(Dr.COM)"}[zone]
	if zone == "" {
		name = "未知网络"
	}
	active := s.Active()
	if active == "" {
		return "路由[" + name + ",待定]"
	}
	return "路由[" + name + "→" + string(active) + "]"
}

// UserInfoOf 返回当前协议的最近用户信息。
func (s *Switch) UserInfoOf() srun.UserInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	var cli Portal
	switch s.active {
	case ProtoSrun:
		cli = s.srun
	case ProtoDrcom:
		cli = s.drcom
	}
	if cli == nil {
		return srun.UserInfo{}
	}
	return cli.UserInfoOf()
}

// Refreshable 是支持运行时刷新的客户端(srun 拉新配置;结构化接口,不引入依赖)。
type Refreshable interface {
	Refresh(ctx context.Context) error
}

// Refresh 委托给当前协议客户端;未确定协议时无事可做。
func (s *Switch) Refresh(ctx context.Context) error {
	s.mu.Lock()
	var cli Portal
	switch s.active {
	case ProtoSrun:
		cli = s.srun
	case ProtoDrcom:
		cli = s.drcom
	}
	s.mu.Unlock()
	if r, ok := cli.(Refreshable); ok {
		return r.Refresh(ctx)
	}
	return nil
}
