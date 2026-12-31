package drcom

import "net/url"

// netParams 是 Dr.COM 登录所需的网络参数。
//
// 用户从浏览器地址栏复制的认证页 URL 里就带着这些:
// http://172.30.255.42/a79.htm?wlanuserip=172.24.140.83&wlanacip=172.30.255.41
//
// 服务器据此定位"哪台设备、哪个接入点",缺了就返回 503。
type netParams struct {
	UserIP string
	ACIP   string
	ACName string
	APMAC  string
	IPv6   string
}

// parseNetParams 从认证页 URL 解析网络参数。
// 解析不出来就留空 —— 调用方会退回本机 IP 探测。
func parseNetParams(rawURL string) netParams {
	var p netParams
	if rawURL == "" {
		return p
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return p
	}
	q := u.Query()
	p.UserIP = q.Get("wlanuserip")
	p.ACIP = q.Get("wlanacip")
	p.ACName = q.Get("wlanacname")
	p.APMAC = q.Get("wlanapmac")
	p.IPv6 = q.Get("wlanuseripv6")
	return p
}
