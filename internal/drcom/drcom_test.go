package drcom

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"portal/internal/srun"
)

// newFake 起一个假 eportal 服务器,handler 可以检查请求参数并回 JSONP。
// 返回指向假服务器的 Client,以及最近一次收到的请求(供断言参数)。
type fakeServer struct {
	srv    *httptest.Server
	client *Client
	mu     LastQuery // 见下
}

// LastQuery 保存最近一次请求的方法与查询参数(简单起见不加锁:测试串行执行)。
type LastQuery struct {
	Method string
	Params url.Values
	Path   string
}

func newFake(t *testing.T, status int, body string) *fakeServer {
	t.Helper()
	f := &fakeServer{}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Method = r.Method
		f.mu.Params = r.URL.Query()
		f.mu.Path = r.URL.Path
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	})
	f.srv = httptest.NewServer(h)
	t.Cleanup(f.srv.Close)
	f.client = New(f.srv.URL)
	return f
}

// jsonpBody 把对象包成 JSONP 响应(与真服务器同构:callback(obj))。
func jsonpBody(t *testing.T, v map[string]any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return "cb(" + string(b) + ");"
}

// --- CheckOnline ---

func TestCheckOnlineOnline(t *testing.T) {
	body := jsonpBody(t, map[string]any{
		"result": 1,
		"msg":    "获取用户在线信息成功！",
		"list": []map[string]any{{
			"online_session": 5434,
			"online_ip":      "172.24.140.83",
			"user_account":   "20250001",
			"time_long":      "1014",
		}},
	})
	f := newFake(t, 200, body)

	online, err := f.client.CheckOnline(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !online {
		t.Error("有会话时应报告在线")
	}
	if u := f.client.UserInfoOf(); u.Username != "20250001" {
		t.Errorf("UserInfoOf().Username = %q, want 20250001", u.Username)
	}
	if u := f.client.UserInfoOf(); u.UsedTime != 1014 {
		t.Errorf("UsedTime = %d, want 1014(time_long 秒)", u.UsedTime)
	}
	if u := f.client.UserInfoOf(); u.OnlineIP != "172.24.140.83" {
		t.Errorf("OnlineIP = %q", u.OnlineIP)
	}
}

// time_long 是字符串形式的秒数,不能因数字型失配而丢弃。
func TestCheckOnlineTimeLongAsString(t *testing.T) {
	body := jsonpBody(t, map[string]any{
		"result": 1,
		"list": []map[string]any{
			{"user_account": "u1", "time_long": "3600", "online_ip": "1.2.3.4"},
		},
	})
	f := newFake(t, 200, body)
	if _, err := f.client.CheckOnline(context.Background()); err != nil {
		t.Fatal(err)
	}
	if u := f.client.UserInfoOf(); u.UsedTime != 3600 {
		t.Errorf("UsedTime = %d, want 3600", u.UsedTime)
	}
}

func TestCheckOnlineOffline(t *testing.T) {
	body := jsonpBody(t, map[string]any{"result": 0, "msg": "获取用户在线信息数据为空！"})
	f := newFake(t, 200, body)

	online, err := f.client.CheckOnline(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if online {
		t.Error("无会话时应报告离线")
	}
}

// 离线时 UserInfo 应被清空 —— 不能带着上一轮的旧用户名。
func TestCheckOnlineOfflineClearsUserInfo(t *testing.T) {
	online := jsonpBody(t, map[string]any{
		"result": 1,
		"list":   []map[string]any{{"user_account": "20250001"}},
	})
	f := newFake(t, 200, online)
	if _, err := f.client.CheckOnline(context.Background()); err != nil {
		t.Fatal(err)
	}

	offline := jsonpBody(t, map[string]any{"result": 0, "msg": "x"})
	f2 := newFake(t, 200, offline)
	c := f2.client
	c.userInfo = f.client.userInfo // 模拟先在线后离线的残留
	if _, err := c.CheckOnline(context.Background()); err != nil {
		t.Fatal(err)
	}
	if u := c.UserInfoOf(); u.Username != "" {
		t.Errorf("离线后 Username = %q, want 空", u.Username)
	}
}

// 服务器连不上必须是 error,而不是"离线" —— daemon 靠它区分查不到与确认掉线。
func TestCheckOnlineTransportError(t *testing.T) {
	f := newFake(t, 200, "{}")
	f.srv.Close() // 立即关掉,制造连接失败

	if _, err := f.client.CheckOnline(context.Background()); err == nil {
		t.Error("服务器不可达时应返回 error")
	}
}

// 非 200(如被劫持重定向)应报错,不能解析出离线。
func TestCheckOnlineHTTPStatus(t *testing.T) {
	f := newFake(t, 500, "cb({});")
	if _, err := f.client.CheckOnline(context.Background()); err == nil {
		t.Error("HTTP 500 应返回 error")
	}
}

// result=1 但 list 为空:视为离线(理论上不该出现,容错处理)。
func TestCheckOnlineEmptyList(t *testing.T) {
	body := jsonpBody(t, map[string]any{"result": 1, "msg": "ok", "list": []map[string]any{}})
	f := newFake(t, 200, body)
	online, err := f.client.CheckOnline(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if online {
		t.Error("list 为空时应报告离线")
	}
}

// --- Login ---

func TestLoginSuccess(t *testing.T) {
	f := newFake(t, 200, jsonpBody(t, map[string]any{"result": 1, "msg": "登录成功！"}))

	err := f.client.Login(context.Background(), "20250001", "pw&123", "")
	if err != nil {
		t.Fatal(err)
	}
	q := f.mu.Params
	if f.mu.Method != "GET" {
		t.Errorf("登录应为 GET,得到 %s", f.mu.Method)
	}
	if got := q.Get("user_account"); got != "20250001" {
		t.Errorf("user_account = %q", got)
	}
	if got := q.Get("user_password"); got != "pw&123" {
		t.Errorf("user_password 未按原文传(应为 pw&123): %q", got)
	}
	if got := q.Get("login_method"); got != "1" {
		t.Errorf("login_method = %q", got)
	}
	if got := q.Get("wlan_user_mac"); got != "000000000000" {
		t.Errorf("wlan_user_mac = %q", got)
	}
}

// ret_code=2 表示"IP 已经在线" —— 视为登录成功,daemon 下一轮 CheckOnline 会确认。
func TestLoginAlreadyOnline(t *testing.T) {
	f := newFake(t, 200, jsonpBody(t, map[string]any{
		"result":   0,
		"msg":      "IP: 172.24.140.83 已经在线！",
		"ret_code": 2,
	}))
	if err := f.client.Login(context.Background(), "u", "p", ""); err != nil {
		t.Errorf("已经在线不应视为失败: %v", err)
	}
}

// 密码错误必须返回 *srun.AuthError,且分类为永久错误(daemon 靠它进入"需人工处理")。
func TestLoginWrongPassword(t *testing.T) {
	f := newFake(t, 200, jsonpBody(t, map[string]any{
		"result": 0,
		"msg":    "用户名或密码错误",
	}))
	err := f.client.Login(context.Background(), "u", "bad", "")
	if err == nil {
		t.Fatal("密码错误应返回 error")
	}
	var ae *srun.AuthError
	if !errors.As(err, &ae) {
		t.Fatalf("应返回 *srun.AuthError,得到 %T: %v", err, err)
	}
	if !srun.IsPermanent(err) {
		t.Errorf("密码错误应分类为永久错误: %v", err)
	}
	if !strings.Contains(err.Error(), "用户名或密码错误") {
		t.Errorf("错误信息应包含服务端原文: %v", err)
	}
}

// 其他失败(非密码类)按临时错误处理,daemon 会重试。
func TestLoginTemporaryFailure(t *testing.T) {
	f := newFake(t, 200, jsonpBody(t, map[string]any{"result": 0, "msg": "系统繁忙"}))
	err := f.client.Login(context.Background(), "u", "p", "")
	if err == nil {
		t.Fatal("失败应返回 error")
	}
	if srun.IsPermanent(err) {
		t.Errorf("系统繁忙不应分类为永久错误: %v", err)
	}
}

// --- Logout ---

func TestLogoutSuccess(t *testing.T) {
	f := newFake(t, 200, jsonpBody(t, map[string]any{"result": 1, "msg": "Portal协议注销成功！"}))
	if err := f.client.Logout(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(f.mu.Path, "/logout") {
		t.Errorf("应请求 logout 端点,得到 %s", f.mu.Path)
	}
}

// --- JSONP 解析 ---

func TestParseJSONP(t *testing.T) {
	cases := []string{
		`cb({"result":1});`,
		`cb({"result":1})`,
		`  cb({"result":1})  ;`,
		`({"result":1})`,
		`{"result":1}`,
		`jQuery331({"result":1});`,
	}
	for _, in := range cases {
		got, err := parseJSONP([]byte(in))
		if err != nil {
			t.Errorf("parseJSONP(%q) 失败: %v", in, err)
			continue
		}
		var v struct {
			Result int `json:"result"`
		}
		if err := json.Unmarshal(got, &v); err != nil || v.Result != 1 {
			t.Errorf("parseJSONP(%q) = %q, 解析 result 失败: %v", in, got, err)
		}
	}
	// 无 JSON 内容
	if _, err := parseJSONP([]byte("not json at all")); err == nil {
		t.Error("无 JSON 内容应报错")
	}
}

// --- Describe ---

func TestDescribe(t *testing.T) {
	c := New("http://172.30.255.42:801/")
	if s := c.Describe(); !strings.Contains(s, "172.30.255.42") {
		t.Errorf("Describe 应含服务器地址: %q", s)
	}
}

// DefaultPortalURL 是深大宿舍区的实测地址;用户配置缺省时用它。
func TestDefaultPortalURL(t *testing.T) {
	if !strings.HasPrefix(DefaultPortalURL, "http://") {
		t.Errorf("默认地址应是完整 http URL: %q", DefaultPortalURL)
	}
}
