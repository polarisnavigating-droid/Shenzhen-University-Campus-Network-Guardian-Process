package srun

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// PortalConfig 对应配置页 id="portal" 块中与认证相关的字段。
type PortalConfig struct {
	AuthIP            string `json:"AuthIP"`    // v4 认证地址(双栈时用)
	AuthIP6           string `json:"AuthIP6"`   // v6 认证地址(双栈时用)
	ServiceIP         string `json:"ServiceIP"` // 展示用,认证流程不使用
	DoubleStackPC     bool   `json:"DoubleStackPC"`
	DoubleStackMobile bool   `json:"DoubleStackMobile"` // CLI/守护按 PC 处理,仅保留字段
	MacAuth           bool   `json:"MacAuth"`
	TrafficCarry      int    `json:"TrafficCarry"` // 流量进位(1000|1024),仅展示用
	AccountFilter     string `json:"AccountFilter"`
}

// Config 是 /srun_portal_pc 配置页中守护所需的最小字段集。
// nas/lang/domain 与 UI 定制字段(project/color/useLogo/showInfoList)不参与认证,不解析。
type Config struct {
	Acid   string // 规范化后的 ac_id(与 JS Number(...)+String() 语义一致)
	IP     string // Portal 侧识别到的本机 IP
	MAC    string // 本机 MAC(登录参数未使用,保留展示)
	IsIPv6 bool
	Portal PortalConfig
	CLIVer string // id="cliVersion";缺失视为服务端不支持 CLI
}

// scriptRe 提取 <script id="X">...</script> 的原始内容(script 元素内为纯文本 JSON,
// 无 HTML 实体转义 —— 与 cheerio .html() 在 script 上的行为一致)。
var scriptRe = regexp.MustCompile(`(?is)<script[^>]*\bid="([a-zA-Z0-9_]+)"[^>]*>(.*?)</script>`)

// cliVersionRe 允许 id="cliVersion" 出现在任意元素(实测页面中为 <div>)。
var cliVersionRe = regexp.MustCompile(`(?is)<[^>]+\bid="cliVersion"[^>]*>([^<]*)<`)

// FetchConfig 抓取并解析认证配置页:
//
//	GET {origin}/srun_portal_pc?ac_id={acid}&theme=app
//
// 与 cli/index.js getAuthConfig 一致;缺少 cliVersion 即报"版本过低"。
func FetchConfig(ctx context.Context, hc *http.Client, authURL, acid string) (*Config, error) {
	u, err := url.Parse(authURL)
	if err != nil {
		return nil, fmt.Errorf("认证地址无效: %w", err)
	}
	u.Path = "/srun_portal_pc"
	u.RawQuery = ""
	q := u.Query()
	q.Set("ac_id", acid)
	q.Set("theme", "app")
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("获取配置页失败: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck // 只读关闭
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("获取配置页失败: HTTP %d", resp.StatusCode)
	}
	if err != nil {
		return nil, err
	}
	return ParseConfigPage(body)
}

// ParseConfigPage 解析配置页 HTML。
func ParseConfigPage(body []byte) (*Config, error) {
	blocks := map[string]string{}
	for _, m := range scriptRe.FindAllStringSubmatch(string(body), -1) {
		blocks[m[1]] = m[2]
	}
	if _, ok := blocks["cliVersion"]; !ok {
		if m := cliVersionRe.FindStringSubmatch(string(body)); m != nil {
			blocks["cliVersion"] = m[1]
		}
	}
	if blocks["cliVersion"] == "" {
		return nil, fmt.Errorf("Portal CLI 版本过低或服务端不支持 CLI(配置页缺少 cliVersion)")
	}

	c := &Config{CLIVer: blocks["cliVersion"]}
	decode := func(id string, dst any) error {
		raw, ok := blocks[id]
		if !ok {
			return fmt.Errorf("配置页缺少 id=%s 数据块", id)
		}
		if err := json.Unmarshal([]byte(raw), dst); err != nil {
			return fmt.Errorf("配置页 id=%s 解析失败: %w", id, err)
		}
		return nil
	}
	if _, ok := blocks["acid"]; !ok {
		return nil, fmt.Errorf("配置页缺少 id=acid 数据块")
	}
	acid, err := normalizeAcid([]byte(blocks["acid"]))
	if err != nil {
		return nil, err
	}
	c.Acid = acid
	if err := decode("ip", &c.IP); err != nil {
		return nil, err
	}
	if err := decode("mac", &c.MAC); err != nil {
		return nil, err
	}
	if err := decode("isIPv6", &c.IsIPv6); err != nil {
		return nil, err
	}
	if err := decode("portal", &c.Portal); err != nil {
		return nil, err
	}
	return c, nil
}

// normalizeAcid 与原实现 Number(config.acid) 再字符串化等价:
// 数字或数字字符串统一为无小数点的十进制整数形式("007" → "7")。
//
// 页面上的 acid 可能是裸数字(1)也可能是带引号的字符串("2"),两种都要接受。
func normalizeAcid(raw []byte) (string, error) {
	s := strings.TrimSpace(string(raw))
	if unquoted, err := strconv.Unquote(s); err == nil {
		s = unquoted
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return "", fmt.Errorf("ac_id 无效: %s", strings.TrimSpace(string(raw)))
	}
	if f != float64(int64(f)) {
		return "", fmt.Errorf("ac_id 非整数: %s", s)
	}
	return strconv.FormatInt(int64(f), 10), nil
}
