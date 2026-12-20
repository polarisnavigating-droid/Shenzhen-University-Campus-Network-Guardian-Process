// Package drcom 实现 Dr.COM(城市热点)eportal 网页认证协议。
//
// 与 srun 协议的差别:
//   - 无加密、无 challenge:纯 GET + JSONP,参数明文
//   - 服务器按来源 IP 识别会话:状态查询/注销无需带账号参数
//   - 响应统一为 callback({...}) 的 JSONP 包装,result 字段表示成败
//
// 实测端点(深大宿舍区,172.30.255.42:801):
//
//	GET /eportal/portal/online_list?callback=cb   → 在线会话列表(按来源 IP 过滤)
//	GET /eportal/portal/login?...                 → 登录(先查 IP,已在线直接拒绝)
//	GET /eportal/portal/logout?callback=cb        → 按来源 IP 注销(user_index 无效)
package drcom

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"portal/internal/srun"
)

// DefaultPortalURL 是深大宿舍区 eportal 门户的实测地址。
// 记忆文件没有 drcomURL 时用这个。
const DefaultPortalURL = "http://172.30.255.42:801"

// Client 是 Dr.COM eportal 客户端。
// 实现与 srun.Client 相同的 daemon.PortalClient 能力集。
type Client struct {
	baseURL  string // 形如 http://172.30.255.42:801,无尾部斜杠
	http     *http.Client
	userInfo srun.UserInfo // 最近一次在线查询看到的会话信息

	localIP LocalIPFunc // 本机 IPv4 探测(登录请求必须带 wlan_user_ip)
	net     netParams   // 认证页 URL 里解析出的网络参数(AC IP 等)
}

// New 创建客户端。baseURL 例:http://172.30.255.42:801
func New(baseURL string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		http: &http.Client{
			Timeout: 30 * time.Second,
		},
		localIP: defaultLocalIP,
	}
}

// SetLocalIP 替换本机 IP 探测(测试用;传空函数则探测恒为空)。
func (c *Client) SetLocalIP(f LocalIPFunc) { c.localIP = f }

// SetNetParams 设置网络参数(由认证页 URL 解析而来)。
func (c *Client) SetNetParams(p netParams) { c.net = p }

// SetNetParamsFromURL 从认证页 URL 解析并设置网络参数。
//
// 认证页 URL 形如:
// http://172.30.255.42/a79.htm?wlanuserip=172.24.140.83&wlanacip=172.30.255.41
func (c *Client) SetNetParamsFromURL(rawURL string) { c.net = parseNetParams(rawURL) }

// api 是 JSONP 端点统一请求器:构造 URL、带浏览器头、解析 JSONP。
func (c *Client) api(ctx context.Context, path string, params url.Values) (map[string]any, error) {
	u := c.baseURL + path
	if len(params) > 0 {
		u += "?" + params.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	// eportal 不强制浏览器头,但带上无害,也避免个别部署的 UA 过滤
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36")
	req.Header.Set("Referer", c.baseURL+"/")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s 返回 HTTP %d", path, resp.StatusCode)
	}
	inner, err := parseJSONP(body)
	if err != nil {
		return nil, fmt.Errorf("解析 %s 响应失败: %w", path, err)
	}
	var obj map[string]any
	if err := json.Unmarshal(inner, &obj); err != nil {
		return nil, fmt.Errorf("解析 %s 响应失败: %w", path, err)
	}
	return obj, nil
}

// parseJSONP 从 JSONP 包装里剥出内层 JSON。
// 真实响应形如 cb({...});但 callback 名不固定,且末尾分号可有可无。
func parseJSONP(body []byte) ([]byte, error) {
	s := strings.TrimSpace(string(body))
	if s == "" {
		return nil, errors.New("空响应")
	}
	if s[0] == '{' || s[0] == '[' {
		return []byte(s), nil // 纯 JSON
	}
	open := strings.IndexByte(s, '(')
	close_ := strings.LastIndexByte(s, ')')
	if open < 0 || close_ <= open {
		return nil, fmt.Errorf("不是 JSONP 也不是 JSON: %.60q", s)
	}
	inner := strings.TrimSpace(s[open+1 : close_])
	if inner == "" {
		return nil, errors.New("JSONP 包装为空")
	}
	return []byte(inner), nil
}

// result 读取协议统一的结果字段。
func resultOf(obj map[string]any) (ok bool, msg string) {
	msg, _ = obj["msg"].(string)
	switch v := obj["result"].(type) {
	case float64: // encoding/json 数字
		ok = v == 1
	case string:
		ok = v == "1" || strings.EqualFold(v, "ok")
	case bool:
		ok = v
	}
	return ok, msg
}

// CheckOnline 查询本机是否在线。
//
// 返回值语义与 srun.Client 一致,daemon 依赖它区分:
//   - (true, nil)   确认在线
//   - (false, nil)  服务端确认离线 → 才触发重新认证
//   - (false, err)  查不到状态(网络不通等) → 绝不能触发认证
func (c *Client) CheckOnline(ctx context.Context) (bool, error) {
	obj, err := c.api(ctx, "/eportal/portal/online_list", url.Values{"callback": {"cb"}})
	if err != nil {
		return false, err
	}
	ok, _ := resultOf(obj)
	list, _ := obj["list"].([]any)
	if !ok || len(list) == 0 {
		c.userInfo = srun.UserInfo{}
		return false, nil
	}
	// 会话按来源 IP 过滤,取首条即可;字段供 UserInfo 展示
	entry, _ := list[0].(map[string]any)
	acct, _ := entry["user_account"].(string)
	ip, _ := entry["online_ip"].(string)
	var used int64
	switch v := entry["time_long"].(type) {
	case float64:
		used = int64(v)
	case string:
		// 真实服务器返回的是字符串秒数
		used, _ = strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	}
	c.userInfo = srun.UserInfo{
		Username: acct,
		OnlineIP: ip,
		UsedTime: used,
	}
	return true, nil
}

// Login 发起认证。
//
// ret_code=2 表示"IP 已经在线" —— 服务器先查 IP 后验密码,
// 说明本机其实在线,视为成功(下一轮 CheckOnline 会确认)。
// domain 参数为 srun 接口签名对齐而保留,Dr.COM 无域概念,忽略。
//
// wlan_user_ip / wlan_ac_ip 是必需参数:缺了 nginx 直接返回 503(不返回 JSONP),
// 所以取不到本机 IP 时宁可报错,也不能把注定失败的请求发出去。
func (c *Client) Login(ctx context.Context, username, password, domain string) error {
	ip := c.net.UserIP
	if ip == "" && c.localIP != nil {
		ip = c.localIP()
	}
	if ip == "" {
		return errors.New("无法探测本机 IP:Dr.COM 登录必须带 wlan_user_ip(缺它服务器返回 503)")
	}
	acIP := c.net.ACIP
	if acIP == "" {
		acIP = ip // 未知时退回本机 IP —— 服务器只校验参数存在
	}
	params := url.Values{
		"callback":       {"cb"},
		"login_method":   {"1"},
		"user_account":   {username},
		"user_password":  {password},
		"wlan_user_ip":   {ip},
		"wlan_user_ipv6": {c.net.IPv6},
		"wlan_ac_ip":     {acIP},
		"wlan_ac_name":   {c.net.ACName},
		"wlan_ap_mac":    {c.net.APMAC},
		"wlan_user_mac":  {"000000000000"},
		"jsVersion":      {"4.1"},
		"terminal_type":  {"1"},
		"lang":           {"zh-cn"},
	}
	obj, err := c.api(ctx, "/eportal/portal/login", params)
	if err != nil {
		return err
	}
	ok, msg := resultOf(obj)
	if ok {
		return nil
	}
	if rc, _ := obj["ret_code"].(float64); rc == 2 {
		return nil // 已经在线
	}
	// 归入统一错误分类:密码类消息会被判为永久错误
	return srun.NewAuthError("", msg)
}

// Logout 注销本机会话(服务器按来源 IP 注销,无需参数)。
func (c *Client) Logout(ctx context.Context) error {
	obj, err := c.api(ctx, "/eportal/portal/logout", url.Values{"callback": {"cb"}, "jsVersion": {"4.1"}})
	if err != nil {
		return err
	}
	ok, msg := resultOf(obj)
	if !ok {
		return errors.New(msg)
	}
	return nil
}

// Describe 返回目标描述,用于日志。
func (c *Client) Describe() string {
	return "Dr.COM(" + c.baseURL + ")"
}

// UserInfoOf 返回最近一次在线查询的用户信息。
func (c *Client) UserInfoOf() srun.UserInfo { return c.userInfo }

// 确保实现了 daemon 所需的能力集(daemon.PortalClient 的方法子集已隐式满足)。
var _ interface {
	CheckOnline(ctx context.Context) (bool, error)
	Login(ctx context.Context, username, password, domain string) error
	Describe() string
	UserInfoOf() srun.UserInfo
} = (*Client)(nil)
