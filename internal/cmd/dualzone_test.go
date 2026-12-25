package cmd

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"portal/internal/srun"
)

// TestValidateDormURL 宿舍区门户地址校验:是 base URL,不是带 ac_id 的页面 URL。
func TestValidateDormURL(t *testing.T) {
	cases := []struct {
		in    string
		valid bool
	}{
		{"http://172.30.255.42:801", true},
		{"https://portal.example.edu:801/", true},
		{"172.30.255.42:801", false},             // 缺协议
		{"http://172.30.255.42:801/login", true}, // 带路径也接受(base 用途宽松)
		{"ftp://x", false},
		{"", false},
		{"http://has space:801", false},
	}
	for _, c := range cases {
		msg := validateDormURL(c.in)
		if c.valid && msg != "" {
			t.Errorf("validateDormURL(%q) 应通过,得到: %s", c.in, msg)
		}
		if !c.valid && msg == "" {
			t.Errorf("validateDormURL(%q) 应拒绝", c.in)
		}
	}
}

// TestValidateDormPageURL 认证页 URL 校验:必须带 wlanuserip 与 wlanacip
// (Dr.COM 登录靠它们定位设备,缺了服务器返回 503)。
func TestValidateDormPageURL(t *testing.T) {
	ok := "http://172.30.255.42/a79.htm?wlanuserip=172.24.140.83&wlanacname=&wlanacip=172.30.255.41"
	if msg := validateDormPageURL(ok); msg != "" {
		t.Errorf("合法认证页 URL 应通过: %s", msg)
	}
	bad := []string{
		"http://172.30.255.42/a79.htm",                              // 缺 wlanuserip
		"http://172.30.255.42/a79.htm?wlanuserip=1.2.3.4",           // 缺 wlanacip
		"172.30.255.42/a79.htm?wlanuserip=1.2.3.4&wlanacip=1.1.1.1", // 缺协议
		"", // 空
	}
	for _, in := range bad {
		if msg := validateDormPageURL(in); msg == "" {
			t.Errorf("应拒绝 %q", in)
		}
	}
}

// stubSSID 临时替换 SSID 探测,让测试不依赖真机所处的真实 WiFi。
func stubSSID(t *testing.T, ssid string) {
	t.Helper()
	old := platformSSID
	platformSSID = func() string { return ssid }
	t.Cleanup(func() { platformSSID = old })
}

// TestDaemonRouterUsesSSID 守护进程装配 router 时必须传 SSID 探测函数。
//
// 回归点:曾经漏传,router 永远"未知网络",靠 lastProto 兜底 ——
// 碰巧对,不是识别对。守护进程在 systemd 下就该认得出所在区域。
func TestDaemonRouterUsesSSID(t *testing.T) {
	stubSSID(t, "SZU_CTC&CMCC")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	acct := filepath.Join(home, "portal-account.txt")
	if err := os.WriteFile(acct, []byte(`{"username":"u","password":"p"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	sw := newDaemonRouterWith(&Options{Timeout: time.Second}, "", "", nil, "")
	zone := sw.Describe()
	if !strings.Contains(zone, "宿舍") {
		t.Errorf("router 应识别出宿舍区,得到 %q", zone)
	}
	// 尚未认证过时 active 为空(显示"待定")是正常的 —— 关键是不能显示"未知网络"
	if strings.Contains(zone, "未知") {
		t.Errorf("不应显示未知网络,得到 %q", zone)
	}
}

// TestPortalZone 分流判断:探测值直接决定区域。
func TestPortalZone(t *testing.T) {
	stubSSID(t, "SZU_WIFI")
	if got := portalZone(); got != "teach" {
		t.Errorf("SZU_WIFI → %q, want teach", got)
	}
	stubSSID(t, "SZU_CTC&CMCC")
	if got := portalZone(); got != "dorm" {
		t.Errorf("SZU_CTC&CMCC → %q, want dorm", got)
	}
	stubSSID(t, "")
	if got := portalZone(); got != "" {
		t.Errorf("无 WiFi → %q, want 空(未知)", got)
	}
}

// TestLoginDormZoneNoAccount 宿舍区分流接线:走 drcom 路径且无账号时
// 报"账号文件不存在"(不发起任何网络请求 —— dormClient 在账号校验之后才创建)。
func TestLoginDormZoneNoAccount(t *testing.T) {
	stubSSID(t, "SZU_CTC&CMCC")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", home+"/.config")
	var buf bytes.Buffer
	code := Login(context.Background(), newEnv(&buf), &Options{Timeout: time.Second})
	if code != 1 {
		t.Errorf("退出码 = %d, want 1", code)
	}
	if !strings.Contains(buf.String(), "账号文件不存在") {
		t.Errorf("应提示账号文件不存在:\n%s", buf.String())
	}
}

// printDormInfo 输出宿舍区在线信息:只有 Dr.COM 给得出的基础字段。
func TestPrintDormInfo(t *testing.T) {
	var out bytes.Buffer
	printDormInfo(&out, srun.UserInfo{
		Username: "20250001",
		OnlineIP: "172.24.140.83",
		UsedTime: 3725, // 1h2m5s
	})
	s := out.String()
	if !strings.Contains(s, "20250001") {
		t.Errorf("应含用户名:\n%s", s)
	}
	if !strings.Contains(s, "172.24.140.83") {
		t.Errorf("应含 IP:\n%s", s)
	}
	// srun.FormatTime 的既有格式是 "1小时2分5秒"
	if !strings.Contains(s, "1小时2分5秒") {
		t.Errorf("应含可读时长(3725s):\n%s", s)
	}
}
