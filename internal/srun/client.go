package srun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"time"

	"portal/internal/platform"
)

// userInfoResp 对应 /cgi-bin/rad_user_info 的响应(字段名与服务器一致)。
//
// 数值与字符串字段都用宽容类型:Srun 服务端在不同版本/部署下字段类型不稳定 ——
// 数字可能返回成 "1" 这样的字符串,而 ecode/error 在错误响应里可能返回成数字
// (实测遇到过 ecode 返回数字导致解析失败)。两种形式都必须能解析。
type userInfoResp struct {
	Error    flexString `json:"error"`
	Ecode    flexString `json:"ecode"`
	ErrorMsg flexString `json:"error_msg"`
	PloyMsg  flexString `json:"ploy_msg"`

	OnlineIP     string     `json:"online_ip"`
	UserMAC      string     `json:"user_mac"`
	RealName     string     `json:"real_name"`
	Username     string     `json:"user_name"`
	Domain       string     `json:"domain"`
	ProductsName string     `json:"products_name"`
	BillingName  string     `json:"billing_name"`
	Balance      flexNumber `json:"user_balance"`

	SumBytes          flexInt `json:"sum_bytes"`
	SumSeconds        flexInt `json:"sum_seconds"`
	RemainBytes       flexInt `json:"remain_bytes"`
	RemainSeconds     flexInt `json:"remain_seconds"`
	OnlineDeviceTotal flexInt `json:"online_device_total"`
}

// flexString 兼容 JSON 字符串与 JSON 数字,统一转成字符串。
// 底层是 string,因此可以直接与字符串字面量比较(res.Error == "ok")。
type flexString string

// UnmarshalJSON 实现 json.Unmarshaler:数字 123 → "123",字符串 "abc" → "abc"。
func (f *flexString) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "null" {
		*f = ""
		return nil
	}
	if len(s) > 0 && s[0] == '"' {
		var str string
		if err := json.Unmarshal(b, &str); err != nil {
			return err
		}
		*f = flexString(str)
		return nil
	}
	*f = flexString(s)
	return nil
}

// flexNumber 兼容 JSON 数字与 JSON 字符串,保留原始精度(余额可能是小数)。
type flexNumber string

// UnmarshalJSON 实现 json.Unmarshaler。
func (f *flexNumber) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "null" {
		*f = ""
		return nil
	}
	s = strings.Trim(s, `"`)
	*f = flexNumber(s)
	return nil
}

// String 返回原始值。
func (f flexNumber) String() string { return string(f) }

// flexInt 兼容 JSON 数字与 JSON 字符串两种形式,取整后使用。
type flexInt int64

// UnmarshalJSON 实现 json.Unmarshaler。
func (f *flexInt) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "null" || s == `""` {
		*f = 0
		return nil
	}
	// 去掉可能的字符串引号
	s = strings.Trim(s, `"`)
	if s == "" {
		*f = 0
		return nil
	}
	// 可能是浮点形式("1.0"),先试整数再试浮点
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		*f = flexInt(n)
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return fmt.Errorf("无法解析为整数: %s", s)
	}
	*f = flexInt(int64(v))
	return nil
}

// Int 返回整数值。
func (f flexInt) Int() int64 { return int64(f) }

// challengeResp 对应 /cgi-bin/get_challenge 的响应。
type challengeResp struct {
	Error     flexString `json:"error"`
	Ecode     flexString `json:"ecode"`
	ErrorMsg  flexString `json:"error_msg"`
	PloyMsg   flexString `json:"ploy_msg"`
	Challenge string     `json:"challenge"`
	Exptime   flexInt    `json:"exptime"`
}

// actionResp 对应 /cgi-bin/srun_portal(action=login)与 /cgi-bin/rad_user_dm 的响应。
type actionResp struct {
	Error    flexString `json:"error"`
	SucMsg   flexString `json:"suc_msg"`
	Ecode    flexString `json:"ecode"`
	ErrorMsg flexString `json:"error_msg"`
	PloyMsg  flexString `json:"ploy_msg"`
}

func (r *challengeResp) friendly() string {
	return FriendlyErr(string(r.PloyMsg), string(r.Ecode), string(r.ErrorMsg), string(r.Error))
}
func (r *actionResp) friendly() string {
	return FriendlyErr(string(r.PloyMsg), string(r.Ecode), string(r.ErrorMsg), string(r.Error))
}

// UserInfo 是面向展示的在线信息(字段语义与原版 CLI 的 userinfo 一致)。
type UserInfo struct {
	RealName           string
	Username           string
	Domain             string
	UsernameWithDomain string
	ProductName        string
	BillingName        string
	Balance            string // 原样字符串(服务器数字字面量)
	UsedFlow           int64
	UsedTime           int64
	RemainFlow         int64
	RemainTime         int64
	OnlineDeviceNum    int
	OnlineIP           string
	MAC                string
}

// Client 是 Srun 认证客户端。构造后即可调用 CheckOnline/Login/SignOut。
type Client struct {
	origin        *url.URL // 认证服务 origin(含端口)
	v4Host        string   // portal.AuthIP 或 origin.Host(双栈用)
	v6Host        string   // portal.AuthIP6 或 origin.Host(双栈用)
	acid          string
	userIP        string
	userIPOther   string // 另一栈地址;为空则双栈不可用
	cfgIP         string // 配置页给出的 IP(默认目标;SetTargetIP("") 时恢复)
	bindLocalIP   string // 出口绑定的源地址;为空则用系统默认路由
	doubleStackPC bool
	accountFilter string
	trafficCarry  int64 // 流量进位基数(1024 或 1000,来自 portal.TrafficCarry)
	clientType    int   // 与原 CLI 一致恒为 0
	hc            *http.Client
	log           *slog.Logger
	refreshCtx    RefreshContext // 刷新配置时用的目标地址

	// warm 记录门户会话是否已初始化(取过门户页、带过 cookie)。
	// 登录请求必须先 warm 过 —— 否则服务器会把登录请求挂起不响应。
	warm bool

	IsOnline bool
	UserInfo UserInfo
}

// NewClient 依据配置页数据构造客户端,并完成原版构造函数里的两件事:
// 以本机网卡刷新 v4/v6 地址(constructorChecker)、尽力发现另一栈地址。
func NewClient(authURL string, cfg *Config, hc *http.Client, log *slog.Logger) (*Client, error) {
	u, err := url.Parse(authURL)
	if err != nil {
		return nil, fmt.Errorf("认证地址无效: %w", err)
	}
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	// 门户会话靠 cookie 维持:没有 jar 就收不下 Set-Cookie,登录会被挂起。
	if hc.Jar == nil {
		jar, _ := cookiejar.New(nil)
		hc.Jar = jar
	}
	if log == nil {
		log = slog.Default()
	}
	c := &Client{
		origin:        u,
		v4Host:        orDefault(cfg.Portal.AuthIP, u.Host),
		v6Host:        orDefault(cfg.Portal.AuthIP6, u.Host),
		acid:          cfg.Acid,
		userIP:        cfg.IP,
		cfgIP:         cfg.IP,
		doubleStackPC: cfg.Portal.DoubleStackPC,
		accountFilter: cfg.Portal.AccountFilter,
		trafficCarry:  int64(cfg.Portal.TrafficCarry),
		clientType:    0,
		hc:            hc,
		log:           log,
	}
	// 另一栈地址只在双栈开启时才被使用;未开启时跳过探测,
	// 省一次启动网络往返(与原版"总是异步探测"行为等价:结果不影响单栈)。
	if c.doubleStackPC {
		c.discoverOtherStackIP()
	}
	c.refreshIPsFromNIC()
	return c, nil
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// Describe 返回用于日志的目标描述。
func (c *Client) Describe() string {
	return c.origin.String() + " (ac_id=" + c.acid + ")"
}

// UserInfoOf 返回最近一次查询到的用户信息(供守护层展示)。
func (c *Client) UserInfoOf() UserInfo { return c.UserInfo }

// TrafficCarry 返回流量进位基数(1024 或 1000);未配置时按 1024。
func (c *Client) TrafficCarry() int64 {
	if c.trafficCarry <= 0 {
		return 1024
	}
	return c.trafficCarry
}

// doubleStack 对应 enableDoubleStack(CLI 场景 isDesktop 恒真)。
func (c *Client) doubleStack() bool {
	return c.doubleStackPC && c.userIP != "" && c.userIPOther != "" && c.v4Host != "" && c.v6Host != ""
}

// endpoint 生成接口 URL;otherStack 时把主机换为另一栈认证地址。
// 与 runtime.js 的 authURL getter 语义一致:原实现仅替换主机名、保留原端口;
// 这里对"目标地址未带端口"的情况显式保留 origin 端口(原 JS 的 URL.hostname
// setter 行为等价),带端口的 AuthIP/AuthIP6 则按原样使用。
func (c *Client) endpoint(pathname string, otherStack bool) string {
	u := *c.origin
	u.Path = pathname
	u.RawPath = ""
	u.RawQuery = ""
	if otherStack {
		target := c.v4Host
		if hostnameOf(c.origin.Host) == hostnameOf(c.v4Host) {
			target = c.v6Host
		}
		u.Host = mergeHostPort(target, portOf(c.origin.Host))
	}
	return u.String()
}

func hostnameOf(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		return h
	}
	return host
}

func portOf(host string) string {
	if _, p, err := net.SplitHostPort(host); err == nil {
		return p
	}
	return ""
}

// mergeHostPort:目标自带端口则原样;否则补 origin 端口(若有)。
// 裸 IPv6 地址用方括号包裹。
func mergeHostPort(target, port string) string {
	if target == "" {
		return ""
	}
	// 已带端口(host:port 或 [v6]:port)→ 原样返回
	if _, _, err := net.SplitHostPort(target); err == nil {
		return target
	}
	// 已带方括号的 IPv6("[v6]")→ 去掉括号后统一处理,避免双重包裹
	trimmed := strings.TrimSuffix(strings.TrimPrefix(target, "["), "]")
	if port == "" {
		if strings.Contains(trimmed, ":") { // 裸 IPv6
			return "[" + trimmed + "]"
		}
		return target
	}
	return net.JoinHostPort(trimmed, port)
}

// WarmUp 初始化门户会话:先访问一次门户页,把服务器下发的 cookie 收进 jar。
//
// 没有这一步,登录请求会被服务器挂起 —— 实测 srun_portal 请求不返回任何响应,
// 直到客户端超时。这不是网络问题,是门户要求先建立会话(cookie)。
//
// 幂等:已 warm 过就直接返回。
func (c *Client) WarmUp(ctx context.Context) error {
	if c.warm {
		return nil
	}
	u := *c.origin
	u.Path = "/srun_portal_pc"
	u.RawPath = ""
	u.RawQuery = ""
	q := u.Query()
	q.Set("ac_id", c.acid)
	q.Set("theme", "app")
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return NewNetworkError(err, "构造门户页请求失败:"+err.Error())
	}
	c.setBrowserHeaders(req)
	resp, err := c.hc.Do(req)
	if err != nil {
		return NewNetworkError(err, "访问门户页失败:"+err.Error())
	}
	defer resp.Body.Close() //nolint:errcheck // 只读关闭
	// 读完 body 才能让连接复用;内容本身无用
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("访问门户页失败: HTTP %d", resp.StatusCode)
	}
	c.warm = true
	return nil
}

// browserUA 模拟浏览器 UA。门户对 UA 敏感:
// 用 Go 默认 UA 时登录请求会被服务器挂起(实测行为)。
const browserUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"

// setBrowserHeaders 补上浏览器请求头。
//
// 门户的反代会对 Referer / User-Agent 做校验:缺 Referer 的请求拿不到
// challenge(返回裸 "ok" 而不是 JSONP),UA 不像浏览器则登录请求被挂起。
func (c *Client) setBrowserHeaders(req *http.Request) {
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Accept", "*/*")
	ref := *c.origin
	ref.Path = "/srun_portal_pc"
	ref.RawPath = ""
	ref.RawQuery = ""
	q := ref.Query()
	q.Set("ac_id", c.acid)
	q.Set("theme", "app")
	ref.RawQuery = q.Encode()
	req.Header.Set("Referer", ref.String())
}

// jsonp 发起 GET(callback=jsonp)并剥壳解析 —— 与 cli/index.js 的 jsonp() 一致:
// 响应形如 jsonp({...}),取 body[7:len-1]。不 trim(与原实现同样严格)。
func (c *Client) jsonp(ctx context.Context, dst any, rawURL string, params map[string]string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return err
	}
	q := u.Query()
	for k, v := range params {
		q.Set(k, v)
	}
	q.Set("callback", "jsonp")
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return NewNetworkError(err, "构造请求失败:"+err.Error())
	}
	c.setBrowserHeaders(req)
	resp, err := c.hc.Do(req)
	if err != nil {
		return NewNetworkError(err, "请求失败:"+err.Error())
	}
	defer resp.Body.Close() //nolint:errcheck // 只读关闭
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d: %.120s", resp.StatusCode, body)
	}
	if err := parseJSONP(body, dst); err != nil {
		return err
	}
	return nil
}

// parseJSONP 剥掉 JSONP 外壳并解析。
//
// 响应形如 jsonp({...}),取 body[6:len-1]。
// 与原版一样严格:不 trim 前后的空白 —— 原实现是 substring 后直接 JSON.parse,
// 服务端多一个空格就会失败,保持一致以免行为漂移。
func parseJSONP(body []byte, dst any) error {
	const prefix = "jsonp("
	if len(body) < len(prefix)+2 || !strings.HasPrefix(string(body), prefix) || body[len(body)-1] != ')' {
		return fmt.Errorf("响应不是合法 JSONP: %.60q", body)
	}
	if err := json.Unmarshal(body[len(prefix):len(body)-1], dst); err != nil {
		return fmt.Errorf("JSON 解析失败: %w", err)
	}
	return nil
}

// ---------------------------------------------------------------------------
// 在线查询
// ---------------------------------------------------------------------------

// GetUserInfo 拉取并更新在线状态(c.IsOnline / c.UserInfo)。
//
// 恒用主 IP 查询 —— 与原版 checkSignSuccess/checkSignOutSuccess 的行为一致
// (原实现里的 ip 形参只作递归默认值,实际轮询恒用主 IP)。
func (c *Client) GetUserInfo(ctx context.Context) error {
	var res userInfoResp
	if err := c.jsonp(ctx, &res, c.endpoint("/cgi-bin/rad_user_info", false), map[string]string{"ip": c.userIP}); err != nil {
		return err
	}
	c.IsOnline = res.Error == "ok"
	c.UserInfo = UserInfo{
		RealName:           res.RealName,
		Username:           res.Username,
		Domain:             res.Domain,
		UsernameWithDomain: joinDomain(res.Username, res.Domain),
		ProductName:        res.ProductsName,
		BillingName:        res.BillingName,
		Balance:            orDefault(res.Balance.String(), "0"),
		UsedFlow:           res.SumBytes.Int(),
		UsedTime:           res.SumSeconds.Int(),
		RemainFlow:         res.RemainBytes.Int(),
		RemainTime:         res.RemainSeconds.Int(),
		OnlineDeviceNum:    int(res.OnlineDeviceTotal.Int()),
		OnlineIP:           res.OnlineIP,
		MAC:                res.UserMAC,
	}
	return nil
}

// SetTargetIP 把客户端的认证目标切换到指定 IP,并绑定该 IP 作为出口。
//
// 多网卡场景(有线 + WiFi 同时接入校园网)下,一个账号在每张网卡上
// 各有一个独立会话,服务端按 IP 区分。守护进程要为每张网卡各守一个会话,
// 就得能指定"用哪个 IP 认证、并且请求从哪个 IP 出去"。
//
// 绑定出口是必须的:服务端只认请求的源 IP —— 用 WiFi 的地址去认证
// 有线 IP,服务端会认为源地址与目标不符。
//
// IP 为空时恢复默认(配置页给出的 IP + 系统默认路由)。
func (c *Client) SetTargetIP(ip string) error {
	if ip == "" {
		c.userIP = c.cfgIP
		c.bindLocalIP = ""
		return c.rebindTransport()
	}
	if ip == c.userIP && c.bindLocalIP == ip {
		return nil
	}
	c.userIP = ip
	c.bindLocalIP = ip
	return c.rebindTransport()
}

// rebindTransport 按当前 bindLocalIP 重装 http.Transport 的出口绑定。
//
// 绑定地址变了必须换掉 Transport:Transport 内部持有已建立的连接池,
// 老连接的源地址是绑之前的。
//
// 只绑源 IP 不够:路由表里到门户的路径可能仍走另一张网卡(默认路由),
// 那样会出现"源 IP 是 WiFi 的、实际从有线出去"的不匹配 —— 内核会拒绝
// 或直接超时。必须同时指定出口网卡(SO_BINDTODEVICE),让路由按那张网卡走。
func (c *Client) rebindTransport() error {
	if c.bindLocalIP == "" {
		return nil
	}
	addr := c.bindLocalIP
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		LocalAddr: &net.TCPAddr{IP: net.ParseIP(addr)},
	}
	if iface := platform.InterfaceForIP(addr); iface != "" {
		dialer.Control = platform.BindToDevice(iface)
	}
	tr, ok := c.hc.Transport.(*http.Transport)
	if !ok {
		// 自定义 transport:不能改出口,交给调用方处理
		return fmt.Errorf("HTTP Transport 不是 *http.Transport,无法绑定源地址 %s", addr)
	}
	newTr := tr.Clone()
	newTr.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		return dialer.DialContext(ctx, network, address)
	}
	c.hc.Transport = newTr
	return nil
}

func joinDomain(user, domain string) string {
	if domain != "" {
		return user + "@" + domain
	}
	return user
}

// CheckOnline 查询是否在线,并更新 IsOnline/UserInfo。
func (c *Client) CheckOnline(ctx context.Context) (bool, error) {
	if err := c.GetUserInfo(ctx); err != nil {
		return false, err
	}
	return c.IsOnline, nil
}

// discoverOtherStackIP 对应 getUserOtherStackIP:经另一栈地址查询 online_ip,
// '::' 或缺失表示另一栈不可用。尽力而为,失败不影响单栈认证。
func (c *Client) discoverOtherStackIP() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var res userInfoResp
	if err := c.jsonp(ctx, &res, c.endpoint("/cgi-bin/rad_user_info", true), nil); err != nil {
		c.log.Debug("获取另一栈地址失败(双栈认证将不可用)", "err", err.Error())
		return
	}
	if res.OnlineIP == "::" {
		return
	}
	if res.OnlineIP != "" {
		c.userIPOther = res.OnlineIP
	}
}

// refreshIPsFromNIC 对应 constructorChecker:遍历本机网卡,找到持有认证 IP 的
// 那张,以网卡实际地址刷新 v4/v6。未匹配则保持配置页给出的地址。
//
// 显式指定了目标 IP 时只校正另一栈地址 —— 主 IP 是守护进程按网卡分工
// 指定的,不能被配置页的默认 IP 覆盖。
func (c *Client) refreshIPsFromNIC() {
	ifaces, err := net.Interfaces()
	if err != nil {
		return
	}
	for _, iface := range ifaces {
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		matched := false
		for _, a := range addrs {
			if ip := addrIP(a); ip != nil {
				if ip.String() == c.userIP || ip.String() == c.userIPOther {
					matched = true
					break
				}
			}
		}
		if !matched {
			continue
		}
		for _, a := range addrs {
			ip := addrIP(a)
			if ip == nil {
				continue
			}
			if v4 := ip.To4(); v4 != nil {
				if c.bindLocalIP == "" {
					c.userIP = v4.String()
				}
			} else if ip.To16() != nil {
				c.userIPOther = ip.String()
			}
		}
	}
}

func addrIP(a net.Addr) net.IP {
	switch v := a.(type) {
	case *net.IPNet:
		return v.IP
	case *net.IPAddr:
		return v.IP
	}
	return nil
}

// ---------------------------------------------------------------------------
// 登录(authByPassword → coreAuth)
// ---------------------------------------------------------------------------

// Login 用账号密码认证。domain 需以 @ 开头(CLI 场景为空)。
// 对应原版:AccountFilter 变换 → 双栈并发(先成功者胜) → 整体 3 秒超时。
func (c *Client) Login(ctx context.Context, username, password, domain string) error {
	switch c.accountFilter {
	case "tolower":
		username = strings.ToLower(username)
	case "toupper":
		username = strings.ToUpper(username)
	}
	if domain != "" && !strings.HasPrefix(domain, "@") {
		return errors.New("Domain 必须以 @ 开头")
	}
	userWithDomain := username + domain

	// 先建立门户会话:缺 cookie 的登录请求会被服务器挂起不响应。
	if err := c.WarmUp(ctx); err != nil {
		return err
	}

	auth := func(otherStack bool) func() error {
		ip := c.userIP
		if otherStack {
			ip = c.userIPOther
		}
		return func() error { return c.authOnce(ctx, userWithDomain, password, ip, otherStack) }
	}
	if c.doubleStack() {
		return firstSuccess(ctx, auth(false), auth(true))
	}
	return firstSuccess(ctx, auth(false))
}

// authOnce 对应 coreAuth:取挑战 → 组装参数 → 登录 → 确认在线。
// ip_already_online_error 分支:先注销再重登(至多重试一次,防死循环)。
func (c *Client) authOnce(ctx context.Context, username, password, ip string, otherStack bool) error {
	dstack := "0"
	if c.doubleStack() && otherStack {
		dstack = "1"
	}
	for attempt := 0; ; attempt++ {
		token, err := c.getChallenge(ctx, username, ip, otherStack)
		if err != nil {
			return err
		}
		hmacPw := HMACMD5Hex(password, token)
		info, err := EncodeUserInfo(username, password, ip, c.acid, token)
		if err != nil {
			return err
		}
		chk := Chksum(token, username, hmacPw, c.acid, ip, info, 200, c.clientType)
		res, err := c.loginRequest(ctx, username, hmacPw, ip, info, chk, dstack, otherStack)
		if err != nil {
			return err
		}
		if res.Error == "ok" && res.SucMsg == "ip_already_online_error" {
			if attempt >= 1 {
				return errors.New("登录失败: 服务器持续返回 ip_already_online_error")
			}
			// 原版:先 DM 注销,再重新完整认证
			if err := c.coreSignOutDM(ctx, username, ip, otherStack); err != nil {
				return err
			}
			continue
		}
		if res.Error != "ok" {
			return NewAuthError(string(res.Ecode), res.friendly())
		}
		return c.waitSignSuccess(ctx)
	}
}

func (c *Client) getChallenge(ctx context.Context, username, ip string, otherStack bool) (string, error) {
	var res challengeResp
	if err := c.jsonp(ctx, &res, c.endpoint("/cgi-bin/get_challenge", otherStack), map[string]string{
		"username": username,
		"ip":       ip,
	}); err != nil {
		return "", NewNetworkError(err, "获取挑战失败:"+err.Error())
	}
	if res.Error != "ok" {
		return "", NewAuthError(string(res.Ecode), res.friendly())
	}
	return res.Challenge, nil
}

func (c *Client) loginRequest(ctx context.Context, username, hmacPw, ip, info, chk, dstack string, otherStack bool) (*actionResp, error) {
	res := &actionResp{}
	err := c.jsonp(ctx, res, c.endpoint("/cgi-bin/srun_portal", otherStack), map[string]string{
		"action":       "login",
		"username":     username,
		"password":     "{MD5}" + hmacPw,
		"os":           osTypeValue(),
		"name":         platformValue(),
		"double_stack": dstack,
		"chksum":       chk,
		"info":         info,
		"ac_id":        c.acid,
		"ip":           ip,
		"n":            "200",
		"type":         strconv.Itoa(c.clientType),
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

// waitSignSuccess 对应 checkSignSuccess:最多 3 次(间隔 1s)确认在线。
// 原版内部调用的是无参 checkOnline()(恒用主 IP 轮询),此处照抄该行为。
func (c *Client) waitSignSuccess(ctx context.Context) error {
	for i := 0; i < 3; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Second):
			}
		}
		if err := c.GetUserInfo(ctx); err != nil {
			return err
		}
		if c.IsOnline {
			return nil
		}
	}
	return errors.New("登录失败: 未能确认在线")
}

// ---------------------------------------------------------------------------
// 注销(signOutDM → coreSignOutDM)
// ---------------------------------------------------------------------------

// SignOut DM 注销。需先 CheckOnline 填充 UserInfo(与原版从 userinfo.username 取值一致)。
func (c *Client) SignOut(ctx context.Context) error {
	username := c.UserInfo.Username
	if username == "" {
		return errors.New("没有可注销的在线账号(先执行在线检查)")
	}
	if c.doubleStack() {
		return firstSuccess(ctx,
			func() error { return c.coreSignOutDM(ctx, username, c.userIP, false) },
			func() error { return c.coreSignOutDM(ctx, username, c.userIPOther, true) })
	}
	return c.coreSignOutDM(ctx, username, c.userIP, false)
}

// coreSignOutDM 对应 coreSignOutDM:
//
//	GET /cgi-bin/rad_user_dm?ip=&username=&time=&unbind=1&sign=SHA1(time+user+ip+1+time)
//
// 注意 sign 公式中 time 出现两次,与原实现一致(照抄,勿"修复")。
// 注:原版在 ip_already_online 分支里会再做一次冗余的注销确认,此处省略(幂等检查,无行为差异)。
func (c *Client) coreSignOutDM(ctx context.Context, username, ip string, otherStack bool) error {
	tm := strconv.FormatInt(time.Now().Unix(), 10)
	sign := SHA1Hex(tm + username + ip + "1" + tm)
	var res actionResp
	if err := c.jsonp(ctx, &res, c.endpoint("/cgi-bin/rad_user_dm", otherStack), map[string]string{
		"ip":       ip,
		"username": username,
		"time":     tm,
		"unbind":   "1",
		"sign":     sign,
	}); err != nil {
		return err
	}
	if res.Error != "ok" {
		return NewAuthError(string(res.Ecode), res.friendly())
	}
	return c.waitSignOut(ctx)
}

// waitSignOut 对应 checkSignOutSuccess:最多 3 次(间隔 1s)确认已离线。
// 与 waitSignSuccess 同理,原版恒用主 IP 轮询。
func (c *Client) waitSignOut(ctx context.Context) error {
	for i := 0; i < 3; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Second):
			}
		}
		if err := c.GetUserInfo(ctx); err != nil {
			return err
		}
		if !c.IsOnline {
			return nil
		}
	}
	return errors.New("注销失败: 未能确认离线")
}

// ---------------------------------------------------------------------------
// 辅助
// ---------------------------------------------------------------------------

// loginTimeout 是单次登录(取挑战 → 提交 → 确认在线)的整体时限。
//
// 原版 JS 用 promiseAny([...], 3000) 限 3 秒,那是对浏览器 JS 的假设;
// 深大服务器的登录请求实测要 25~60 秒才回应(未带 cookie 时更是直接挂起
// 直到客户端超时),3 秒必然失败 —— 表现就是守护进程永远重连不上。
const loginTimeout = 90 * time.Second

// LoginTimeout 是单次登录的整体时限,供 CLI 层设置 HTTP 超时时参考。
const LoginTimeout = loginTimeout

// firstSuccess 并发执行(单栈时仅一个),先成功者生效;整体受 loginTimeout 限制。
//
// 首个成功后会取消其余操作:双栈并发时落败的那一路不该继续跑完认证,
// 否则两个 goroutine 都认证成功会造成重复会话。
func firstSuccess(ctx context.Context, ops ...func() error) error {
	ctx, cancel := context.WithTimeout(ctx, loginTimeout)
	defer cancel()
	type outcome struct{ err error }
	ch := make(chan outcome, len(ops))
	for _, op := range ops {
		go func(op func() error) {
			// ctx 被取消时尽快返回,不阻塞发送
			if err := op(); err != nil {
				ch <- outcome{err}
				return
			}
			select {
			case ch <- outcome{nil}:
			case <-ctx.Done():
			}
		}(op)
	}
	var errs []error
	for range ops {
		select {
		case o := <-ch:
			if o.err == nil {
				// 取消其余操作:双栈并发时,落败的那一路不该继续跑完认证 ——
				// 两个 goroutine 都认证成功会造成重复会话。
				cancel()
				return nil
			}
			errs = append(errs, o.err)
		case <-ctx.Done():
			return fmt.Errorf("认证超时(%s)", loginTimeout)
		}
	}
	return errors.Join(errs...)
}

// osTypeValue 对应 JS os.type()(登录参数 os 的取值)。
func osTypeValue() string {
	switch runtime.GOOS {
	case "windows":
		return "Windows_NT"
	case "darwin":
		return "Darwin"
	case "linux":
		return "Linux"
	default:
		return runtime.GOOS
	}
}

// platformValue 对应 JS os.platform()(登录参数 name 的取值)。
func platformValue() string {
	if runtime.GOOS == "windows" {
		return "win32"
	}
	return runtime.GOOS
}
