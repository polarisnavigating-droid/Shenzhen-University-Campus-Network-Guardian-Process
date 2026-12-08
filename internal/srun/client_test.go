package srun

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakePortal 模拟 Srun 服务端。登录参数用黄金向量核验 —— 服务端是"裁判",
// 不是用被测代码自证(避免循环验证)。
type fakePortal struct {
	t         *testing.T
	vec       *vectorsFile
	loginCase int          // 使用黄金向量中的哪个 login case
	loginMode atomic.Value // "ok" | "ip_already" | "E2533"
	online    atomic.Bool
	logins    atomic.Int32
	dmCalls   atomic.Int32
}

func (f *fakePortal) jsonp(w http.ResponseWriter, payload any) {
	b, err := json.Marshal(payload)
	if err != nil {
		f.t.Fatalf("marshal: %v", err)
	}
	w.Header().Set("Content-Type", "text/javascript")
	fmt.Fprintf(w, "jsonp(%s)", b)
}

func (f *fakePortal) configHTML() string {
	c := f.vec.LoginCases[f.loginCase]
	return `<!DOCTYPE html><html><body>
<script id="acid">` + c.Acid + `</script>
<script id="ip">"` + c.IP + `"</script>
<script id="mac">"AA:BB:CC:DD:EE:FF"</script>
<script id="isIPv6">false</script>
<script id="portal">{"AuthIP":"","AuthIP6":"","ServiceIP":"","DoubleStackPC":false,"DoubleStackMobile":false,"MacAuth":false,"TrafficCarry":1024,"AccountFilter":""}</script>
<div id="cliVersion">1.9.15</div>
</body></html>`
}

func (f *fakePortal) userInfoPayload() map[string]any {
	c := f.vec.LoginCases[f.loginCase]
	return map[string]any{
		"error": "ok", "online_ip": c.IP, "user_mac": "AA:BB:CC:DD:EE:FF",
		"real_name": "测试用户", "user_name": c.Username, "domain": "",
		"products_name": "校园网套餐", "billing_name": "免费", "user_balance": 12.5,
		"sum_bytes": 104857600, "sum_seconds": 3661, "remain_bytes": 1, "remain_seconds": 2,
		"online_device_total": 1,
	}
}

func (f *fakePortal) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if strings.HasPrefix(r.URL.Path, "/cgi-bin/") && q.Get("callback") != "jsonp" {
		f.t.Errorf("cgi-bin 请求必须带 callback=jsonp: %s", r.URL)
	}
	switch r.URL.Path {
	case "/srun_portal_pc":
		if q.Get("ac_id") == "" || q.Get("theme") != "app" {
			f.t.Errorf("配置页参数错误: %s", r.URL)
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, f.configHTML())

	case "/cgi-bin/get_challenge":
		c := f.vec.LoginCases[f.loginCase]
		if q.Get("username") != c.Username || q.Get("ip") != c.IP {
			f.t.Errorf("get_challenge 参数错误: username=%q ip=%q", q.Get("username"), q.Get("ip"))
		}
		f.jsonp(w, map[string]any{"error": "ok", "challenge": c.Token, "exptime": 600})

	case "/cgi-bin/srun_portal":
		c := f.vec.LoginCases[f.loginCase]
		if q.Get("action") != "login" {
			f.t.Errorf("srun_portal action = %q", q.Get("action"))
		}
		// 黄金向量核验(裁判不使用被测代码)
		if q.Get("username") != c.Username {
			f.t.Errorf("username = %q, want %q", q.Get("username"), c.Username)
		}
		if q.Get("password") != "{MD5}"+c.HmacMD5 {
			f.t.Errorf("password = %q, want {MD5}%s", q.Get("password"), c.HmacMD5)
		}
		if q.Get("info") != c.Info {
			f.t.Errorf("info 不符:\n got %q\nwant %q", q.Get("info"), c.Info)
		}
		if q.Get("chksum") != c.Chksum {
			f.t.Errorf("chksum = %q, want %q", q.Get("chksum"), c.Chksum)
		}
		if q.Get("ip") != c.IP || q.Get("ac_id") != c.Acid || q.Get("n") != "200" ||
			q.Get("type") != "0" || q.Get("double_stack") != "0" {
			f.t.Errorf("登录参数 ip/ac_id/n/type/double_stack 错误: %s", r.URL)
		}
		if q.Get("os") == "" || q.Get("name") == "" {
			f.t.Errorf("os/name 为空")
		}
		f.logins.Add(1)
		switch f.loginMode.Load() {
		case "E2533":
			f.jsonp(w, map[string]any{"error": "E2533", "ecode": "E2533"})
		case "ip_already":
			f.loginMode.Store("ok")
			f.jsonp(w, map[string]any{"error": "ok", "suc_msg": "ip_already_online_error"})
		default:
			f.online.Store(true)
			f.jsonp(w, map[string]any{"error": "ok"})
		}

	case "/cgi-bin/rad_user_info":
		if q.Get("ip") == "" {
			// 构造期的另一栈探测:返回 '::' 表示另一栈不可用
			f.jsonp(w, map[string]any{"error": "not_online", "online_ip": "::"})
			return
		}
		if f.online.Load() {
			f.jsonp(w, f.userInfoPayload())
		} else {
			f.jsonp(w, map[string]any{"error": "not_online", "online_ip": "::"})
		}

	case "/cgi-bin/rad_user_dm":
		c := f.vec.LoginCases[f.loginCase]
		tm, user, ip := q.Get("time"), q.Get("username"), q.Get("ip")
		if want := SHA1Hex(tm + user + ip + "1" + tm); q.Get("sign") != want {
			f.t.Errorf("rad_user_dm sign = %q, want %q", q.Get("sign"), want)
		}
		if q.Get("unbind") != "1" || user != c.Username || ip != c.IP {
			f.t.Errorf("rad_user_dm 参数错误: %s", r.URL)
		}
		f.dmCalls.Add(1)
		f.online.Store(false)
		f.jsonp(w, map[string]any{"error": "ok"})

	default:
		http.NotFound(w, r)
	}
}

func newTestClient(t *testing.T, mode string) (*Client, *fakePortal, *httptest.Server) {
	t.Helper()
	v := loadVectors(t)
	fp := &fakePortal{t: t, vec: v, loginCase: 0}
	fp.loginMode.Store(mode)
	srv := httptest.NewServer(fp)
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cfg, err := FetchConfig(ctx, srv.Client(), srv.URL, "1")
	if err != nil {
		t.Fatalf("FetchConfig: %v", err)
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	cli, err := NewClient(srv.URL, cfg, srv.Client(), log)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	return cli, fp, srv
}

func TestLoginFullFlow(t *testing.T) {
	cli, fp, _ := newTestClient(t, "ok")
	ctx := context.Background()

	online, err := cli.CheckOnline(ctx)
	if err != nil {
		t.Fatalf("CheckOnline: %v", err)
	}
	if online {
		t.Fatal("初始应离线")
	}
	if err := cli.Login(ctx, fp.vec.LoginCases[0].Username, fp.vec.LoginCases[0].Password, ""); err != nil {
		t.Fatalf("Login: %v", err)
	}
	if !cli.IsOnline {
		t.Fatal("登录后应在线")
	}
	if got := cli.UserInfo.UsernameWithDomain; got != fp.vec.LoginCases[0].Username {
		t.Errorf("UsernameWithDomain = %q", got)
	}
	if fp.logins.Load() != 1 || fp.dmCalls.Load() != 0 {
		t.Errorf("登录/注销调用次数: logins=%d dm=%d", fp.logins.Load(), fp.dmCalls.Load())
	}
	if cli.UserInfo.UsedFlow != 104857600 || cli.UserInfo.Balance != "12.5" {
		t.Errorf("用户信息解析错误: %+v", cli.UserInfo)
	}
}

func TestLoginErrorTranslation(t *testing.T) {
	cli, fp, _ := newTestClient(t, "E2533")
	ctx := context.Background()
	err := cli.Login(ctx, fp.vec.LoginCases[0].Username, fp.vec.LoginCases[0].Password, "")
	if err == nil {
		t.Fatal("应报错")
	}
	if !strings.Contains(err.Error(), "密码错误次数超过限制") {
		t.Errorf("错误文案: %v", err)
	}
}

func TestLoginIpAlreadyOnline(t *testing.T) {
	cli, fp, _ := newTestClient(t, "ip_already")
	ctx := context.Background()
	if err := cli.Login(ctx, fp.vec.LoginCases[0].Username, fp.vec.LoginCases[0].Password, ""); err != nil {
		t.Fatalf("Login: %v", err)
	}
	if !cli.IsOnline {
		t.Fatal("ip_already 分支后应在线")
	}
	if fp.logins.Load() != 2 || fp.dmCalls.Load() != 1 {
		t.Errorf("ip_already 分支调用次数: logins=%d dm=%d", fp.logins.Load(), fp.dmCalls.Load())
	}
}

func TestSignOut(t *testing.T) {
	cli, fp, _ := newTestClient(t, "ok")
	ctx := context.Background()
	if err := cli.Login(ctx, fp.vec.LoginCases[0].Username, fp.vec.LoginCases[0].Password, ""); err != nil {
		t.Fatalf("Login: %v", err)
	}
	if err := cli.SignOut(ctx); err != nil {
		t.Fatalf("SignOut: %v", err)
	}
	if cli.IsOnline {
		t.Fatal("注销后应离线")
	}
	if fp.dmCalls.Load() != 1 {
		t.Errorf("dm 调用次数 = %d", fp.dmCalls.Load())
	}
}

func TestEndpointSwap(t *testing.T) {
	// 白盒构造,避免 NewClient 的另一栈探测发起真实网络请求
	mk := func(origin string) *Client {
		u, err := url.Parse(origin)
		if err != nil {
			t.Fatal(err)
		}
		return &Client{
			origin:        u,
			v4Host:        "10.1.1.1",
			v6Host:        "2001:db8::1",
			doubleStackPC: true,
		}
	}
	cli := mk("http://portal.example:8081")
	if got := cli.endpoint("/cgi-bin/x", false); got != "http://portal.example:8081/cgi-bin/x" {
		t.Errorf("主栈 URL = %q", got)
	}
	if got := cli.endpoint("/cgi-bin/x", true); got != "http://10.1.1.1:8081/cgi-bin/x" {
		t.Errorf("另一栈(v4) URL = %q", got)
	}
	// origin 主机 == AuthIP → otherStack 切到 v6(保留端口,裸 v6 加括号)
	cli2 := mk("http://10.1.1.1:8081")
	if got := cli2.endpoint("/cgi-bin/x", true); got != "http://[2001:db8::1]:8081/cgi-bin/x" {
		t.Errorf("另一栈(v6) URL = %q", got)
	}
}

func TestMergeHostPort(t *testing.T) {
	cases := []struct{ target, port, want string }{
		{"10.1.1.1", "8081", "10.1.1.1:8081"},
		{"10.1.1.1", "", "10.1.1.1"},
		{"10.1.1.1:80", "8081", "10.1.1.1:80"},
		{"2001:db8::1", "8081", "[2001:db8::1]:8081"},
		{"[2001:db8::1]:80", "8081", "[2001:db8::1]:80"},
		{"[2001:db8::1]", "8081", "[2001:db8::1]:8081"},
	}
	for _, c := range cases {
		if got := mergeHostPort(c.target, c.port); got != c.want {
			t.Errorf("mergeHostPort(%q,%q) = %q, want %q", c.target, c.port, got, c.want)
		}
	}
}

// cookieGatePortal 模拟深大门户的关键行为:登录请求必须带会话 cookie,
// 否则服务器把请求挂起不响应(实测表现为客户端超时)。
type cookieGatePortal struct {
	fakePortal
	hangWithoutCookie bool
}

func (f *cookieGatePortal) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if f.hangWithoutCookie && r.URL.Path == "/cgi-bin/srun_portal" {
		if _, err := r.Cookie("lang"); err != nil {
			// 不带 cookie:挂起,直到客户端放弃。
			<-r.Context().Done()
			return
		}
	}
	if r.URL.Path == "/srun_portal_pc" {
		w.Header().Set("Set-Cookie", "lang=zh-CN; Path=/")
	}
	f.fakePortal.ServeHTTP(w, r)
}

// TestLoginWarmUpEstablishesSession 验证登录前会先访问门户页建立会话。
//
// 这是真实故障的回归测试:缺这一步时门户会挂起登录请求,
// 守护进程表现为"检测到掉线 → 认证超时 → 永远重连不上"。
func TestLoginWarmUpEstablishesSession(t *testing.T) {
	v := loadVectors(t)
	fp := &cookieGatePortal{fakePortal: fakePortal{t: t, vec: v, loginCase: 0}}
	fp.loginMode.Store("ok")
	srv := httptest.NewServer(fp)
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cfg, err := FetchConfig(ctx, srv.Client(), srv.URL, "1")
	if err != nil {
		t.Fatalf("FetchConfig: %v", err)
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	cli, err := NewClient(srv.URL, cfg, srv.Client(), log)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	if err := cli.Login(ctx, v.LoginCases[0].Username, v.LoginCases[0].Password, ""); err != nil {
		t.Fatalf("Login 失败(门户要求先建立会话): %v", err)
	}
	if fp.logins.Load() == 0 {
		t.Error("登录请求未发出")
	}
}

// TestLoginTimeoutIsNotThreeSeconds 锁定登录时限不再退回 3 秒。
//
// 3 秒是原版 JS promiseAny 的假设,深大服务器实测要 25~60 秒才回应,
// 3 秒必然失败 —— 守护进程因此永远重连不上。
func TestLoginTimeoutIsNotThreeSeconds(t *testing.T) {
	if loginTimeout <= 10*time.Second {
		t.Errorf("登录时限 = %s,应远大于门户实际响应时间(25~60s)", loginTimeout)
	}
	if LoginTimeout != loginTimeout {
		t.Errorf("导出常量 LoginTimeout(%s)与实际时限(%s)不一致", LoginTimeout, loginTimeout)
	}
}
