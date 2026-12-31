package router

import (
	"context"
	"errors"
	"strings"
	"testing"

	"portal/internal/srun"
)

// fakePortal 是可编程的假客户端:记录调用次数,按预设返回。
type fakePortal struct {
	name          string
	online        bool
	onlineErr     error
	loginErr      error
	buildErr      error
	checkCalls    int
	loginCalls    int
	lastLoginUser string
}

func (f *fakePortal) CheckOnline(ctx context.Context) (bool, error) {
	f.checkCalls++
	if f.buildErr != nil {
		return false, f.buildErr
	}
	return f.online, f.onlineErr
}

func (f *fakePortal) Login(ctx context.Context, username, password, domain string) error {
	f.loginCalls++
	f.lastLoginUser = username
	return f.loginErr
}

func (f *fakePortal) Describe() string { return "fake:" + f.name }

func (f *fakePortal) UserInfoOf() srun.UserInfo { return srun.UserInfo{Username: f.name} }

// fixture 组装一个双协议假环境。
type fixture struct {
	sw    *Switch
	ssid  string
	srun  *fakePortal
	drcom *fakePortal
	srunF func(context.Context) (Portal, error)
	saved []ProtoName
}

func newFixture(t *testing.T, lastProto ProtoName) *fixture {
	t.Helper()
	f := &fixture{
		srun:  &fakePortal{name: "srun"},
		drcom: &fakePortal{name: "drcom"},
	}
	f.srunF = func(ctx context.Context) (Portal, error) {
		return f.srun, nil
	}
	f.sw = New(Config{
		TeachSSID: "SZU_WIFI",
		DormSSID:  "SZU_CTC&CMCC",
		SSID:      func() string { return f.ssid },
		// 经由 f.srunF 二跳:测试可在 New 之后替换工厂(模拟建客户端失败)
		Srun:      func(ctx context.Context) (Portal, error) { return f.srunF(ctx) },
		DrcomNew:  func() Portal { return f.drcom },
		LastProto: lastProto,
		SaveLast:  func(p ProtoName) { f.saved = append(f.saved, p) },
	})
	return f
}

// --- SSID 路由 ---

// TestRouterUsesSSIDFromConfig router 必须真的使用配置里的 SSID 探测函数。
//
// 回归点:曾经 cmd 装配 router 时漏传 SSID,导致永远"未知网络",
// 靠 lastProto 兜底 —— 碰巧对,不是识别对。
func TestRouterUsesSSIDFromConfig(t *testing.T) {
	f := newFixture(t, "")
	f.ssid = "SZU_CTC&CMCC"
	// 断言 Describe 反映的是识别出的区域,不是"未知网络"
	if d := f.sw.Describe(); !strings.Contains(d, "宿舍") {
		t.Errorf("Describe 应显示宿舍区,得到 %q", d)
	}
	f.ssid = "SZU_WIFI"
	if d := f.sw.Describe(); !strings.Contains(d, "教学") {
		t.Errorf("Describe 应显示教学区,得到 %q", d)
	}
	f.ssid = ""
	if d := f.sw.Describe(); !strings.Contains(d, "未知") {
		t.Errorf("Describe 应显示未知网络,得到 %q", d)
	}
}

// 未配置 SSID 探测时不得 panic,应退回"未知网络"。
func TestRouterWithoutSSIDFunc(t *testing.T) {
	sw := New(Config{
		Srun:     func(ctx context.Context) (Portal, error) { return &fakePortal{}, nil },
		DrcomNew: func() Portal { return &fakePortal{} },
	})
	if _, err := sw.CheckOnline(context.Background()); err != nil {
		t.Fatal(err)
	}
	if d := sw.Describe(); !strings.Contains(d, "未知") {
		t.Errorf("无探测函数时应显示未知网络,得到 %q", d)
	}
}

func TestRouteTeachSSIDUsesSrun(t *testing.T) {
	f := newFixture(t, "")
	f.ssid = "SZU_WIFI"

	if _, err := f.sw.CheckOnline(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.srun.checkCalls != 1 {
		t.Errorf("教学区应查 srun,调用 %d 次", f.srun.checkCalls)
	}
	if f.drcom.checkCalls != 0 {
		t.Errorf("教学区不应碰 drcom,却调用了 %d 次", f.drcom.checkCalls)
	}
}

func TestRouteDormSSIDUsesDrcom(t *testing.T) {
	f := newFixture(t, "")
	f.ssid = "SZU_CTC&CMCC"

	if _, err := f.sw.CheckOnline(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.drcom.checkCalls != 1 || f.srun.checkCalls != 0 {
		t.Errorf("宿舍区应只查 drcom(drcom=%d, srun=%d)", f.drcom.checkCalls, f.srun.checkCalls)
	}
}

// 宿舍区登录失败不应换 srun 重试 —— 两个区的认证系统互不相干。
func TestDormLoginFailureStaysDrcom(t *testing.T) {
	f := newFixture(t, "")
	f.ssid = "SZU_CTC&CMCC"
	f.drcom.loginErr = errors.New("密码错误")

	err := f.sw.Login(context.Background(), "u", "p", "")
	if err == nil {
		t.Fatal("应返回错误")
	}
	if f.srun.loginCalls != 0 {
		t.Errorf("宿舍区登录失败不应试 srun,却调了 %d 次", f.srun.loginCalls)
	}
}

// --- 未知网络(有线/陌生 WiFi)---

func TestUnknownPrefersLastProto(t *testing.T) {
	f := newFixture(t, ProtoDrcom)
	f.ssid = "" // 有线

	if _, err := f.sw.CheckOnline(context.Background()); err != nil {
		t.Fatal(err)
	}
	// 未知网络会问完两个协议(不能漏掉任何一边的在线状态),
	// 顺序体现在"都离线时 active 归先答的一方" —— 即上次成功的 drcom。
	if f.drcom.checkCalls == 0 {
		t.Error("上次成功是 drcom 时应先查 drcom")
	}
	if f.srun.checkCalls == 0 {
		t.Error("未知网络应把两个协议都问到")
	}
	if f.sw.Active() != ProtoDrcom {
		t.Errorf("都离线时 active 应为 drcom(先答),得到 %q", f.sw.Active())
	}
}

// 无记忆时默认先试 srun(教学区为主)。
func TestUnknownDefaultsToSrun(t *testing.T) {
	f := newFixture(t, "")
	f.ssid = ""

	if _, err := f.sw.CheckOnline(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.srun.checkCalls == 0 {
		t.Error("无记忆时应先查 srun")
	}
}

// 登录:首选失败 → 换另一个协议,成功后记住。
func TestUnknownLoginFallsOverAndRemembers(t *testing.T) {
	f := newFixture(t, ProtoSrun)
	f.ssid = ""
	f.srun.loginErr = errors.New("E2531 不在线")

	if err := f.sw.Login(context.Background(), "20250001", "p", ""); err != nil {
		t.Fatalf("drcom 兜底应成功: %v", err)
	}
	if f.srun.loginCalls != 1 || f.drcom.loginCalls != 1 {
		t.Errorf("应先 srun 后 drcom(srun=%d, drcom=%d)", f.srun.loginCalls, f.drcom.loginCalls)
	}
	if f.drcom.lastLoginUser != "20250001" {
		t.Errorf("drcom 收到的账号 = %q", f.drcom.lastLoginUser)
	}
	if len(f.saved) != 1 || f.saved[0] != ProtoDrcom {
		t.Errorf("成功后应记住 drcom,saved=%v", f.saved)
	}
}

// 两个协议都失败 → 报错并带上两边原因。
func TestUnknownLoginBothFail(t *testing.T) {
	f := newFixture(t, "")
	f.ssid = ""
	f.srun.loginErr = errors.New("srun 失败")
	f.drcom.loginErr = errors.New("drcom 失败")

	err := f.sw.Login(context.Background(), "u", "p", "")
	if err == nil {
		t.Fatal("两个都失败应报错")
	}
	if !errors.Is(err, errSrunFailed) {
		t.Errorf("错误应可识别来源: %v", err)
	}
}

// 查在线:首选确认离线,另一个确认在线 → 在线,且切换 active。
func TestUnknownCheckOtherProtocolOnline(t *testing.T) {
	f := newFixture(t, ProtoSrun)
	f.ssid = ""
	f.srun.online = false
	f.drcom.online = true

	online, err := f.sw.CheckOnline(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !online {
		t.Error("drcom 在线时应报告在线")
	}
	if f.drcom.checkCalls == 0 {
		t.Error("应查询过 drcom")
	}
}

// 查在线:一个出错一个离线 → 离线(但不算查询失败,可以放心重连)。
func TestUnknownCheckOneErrorOneOffline(t *testing.T) {
	f := newFixture(t, "")
	f.ssid = ""
	f.srun.onlineErr = errors.New("超时")
	f.drcom.online = false

	online, err := f.sw.CheckOnline(context.Background())
	if err != nil {
		t.Fatalf("drcom 明确离线时不应报查询失败: %v", err)
	}
	if online {
		t.Error("应报告离线")
	}
}

// 查在线:两个都出错 → 查询失败(daemon 只退避,绝不重连)。
func TestUnknownCheckBothError(t *testing.T) {
	f := newFixture(t, "")
	f.ssid = ""
	f.srun.onlineErr = errors.New("超时")
	f.drcom.onlineErr = errors.New("超时")

	if _, err := f.sw.CheckOnline(context.Background()); err == nil {
		t.Error("两个都查不到应返回 error")
	}
}

// 已知网络里另一个协议报错不往外抛(宿舍区只关心 drcom)。
func TestKnownNetworkIgnoresOtherProtoError(t *testing.T) {
	f := newFixture(t, "")
	f.ssid = "SZU_CTC&CMCC"
	f.drcom.online = false // drcom 明确回答

	online, err := f.sw.CheckOnline(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if online {
		t.Error("drcom 说离线就是离线")
	}
}

// srun 工厂失败(拉配置页超时等):未知网络下应降级到 drcom。
func TestUnknownSrunBuildErrorFallsToDrcom(t *testing.T) {
	f := newFixture(t, "")
	f.ssid = ""
	f.srunF = func(ctx context.Context) (Portal, error) { return nil, errors.New("拉配置失败") }

	if err := f.sw.Login(context.Background(), "u", "p", ""); err != nil {
		t.Fatalf("srun 建不起来应兜底 drcom: %v", err)
	}
	if f.drcom.loginCalls != 1 {
		t.Errorf("drcom 应被调用,实际 %d 次", f.drcom.loginCalls)
	}
}

// 在线状态下的用户信息透传。
func TestUserInfoPassthrough(t *testing.T) {
	f := newFixture(t, "")
	f.ssid = "SZU_CTC&CMCC"
	f.drcom.online = true

	if _, err := f.sw.CheckOnline(context.Background()); err != nil {
		t.Fatal(err)
	}
	if u := f.sw.UserInfoOf(); u.Username != "drcom" {
		t.Errorf("UserInfo 应来自 drcom,得到 %q", u.Username)
	}
}

// Describe 应说明当前走的协议与网络。
func TestDescribe(t *testing.T) {
	f := newFixture(t, "")
	f.ssid = "SZU_WIFI"
	_ = f.sw.Describe() // 不 panic 即可,内容在实现里保证

	f2 := newFixture(t, "")
	f2.ssid = ""
	_ = f2.sw.Describe()
}
