// 双区分流:按当前 WiFi 判断教学区/宿舍区,给命令层提供对应协议的客户端。
//
// 分流规则与 router 包一致(SSID 常量也以 router 为准):
//
//	SZU_WIFI     → 教学区,走原有 srun 路径
//	SZU_CTC&CMCC → 宿舍区,走 Dr.COM 路径
//	其他         → 未知,命令里按原有 srun 路径处理(守护进程则由 router 兜底)
package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"strings"

	"portal/internal/account"
	"portal/internal/drcom"
	"portal/internal/platform"
	"portal/internal/router"
	"portal/internal/srun"
)

// portalZone 返回当前区域:"teach" / "dorm" / ""(未知)。
func portalZone() string {
	ssid := platformSSID()
	switch ssid {
	case router.DefaultTeachSSID:
		return "teach"
	case router.DefaultDormSSID:
		return "dorm"
	default:
		return ""
	}
}

// platformSSID 是 SSID 探测的可替换入口(测试注入点)。
var platformSSID = platform.WiFiSSID

// dormClient 按记忆文件构造宿舍区客户端;未配置时用实测默认地址。
//
// 认证页 URL(带 wlanuserip/wlanacip)也要用上 —— Dr.COM 登录必须带这些
// 网络参数,缺了服务器返回 503。
func dormClient() *drcom.Client {
	env := account.ReadEnv()
	u := env.DrcomURL
	if u == "" {
		u = drcom.DefaultPortalURL
	}
	cli := drcom.New(u)
	if env.DrcomPageURL != "" {
		cli.SetNetParamsFromURL(env.DrcomPageURL)
	}
	return cli
}

// validateDormURL 校验宿舍区门户 base URL(如 http://172.30.255.42:801)。
// 与教学区页面 URL 不同:这里只要求协议 + 主机,不要求 ac_id 参数。
// 通过返回 "",否则返回提示文案。
func validateDormURL(s string) string {
	if strings.TrimSpace(s) == "" {
		return "地址不能为空"
	}
	if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
		return "地址需以 http:// 或 https:// 开头"
	}
	if strings.ContainsAny(s, " \t\r\n") {
		return "地址中不能包含空格"
	}
	if _, err := url.ParseRequestURI(s); err != nil {
		return "地址格式不正确"
	}
	return ""
}

// validateDormPageURL 校验宿舍区认证页 URL。
//
// 与门户 base URL 不同:认证页 URL 必须带 wlanuserip(本机 IP)与 wlanacip(接入点),
// Dr.COM 登录靠这两个参数定位设备 —— 缺了服务器返回 503,登录必然失败。
// 用户从浏览器地址栏直接复制即可(含全部参数)。
func validateDormPageURL(s string) string {
	if strings.TrimSpace(s) == "" {
		return "地址不能为空"
	}
	if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
		return "地址需以 http:// 或 https:// 开头"
	}
	u, err := url.Parse(s)
	if err != nil {
		return "地址格式不正确"
	}
	q := u.Query()
	if q.Get("wlanuserip") == "" {
		return "地址缺少 wlanuserip 参数(请完整复制浏览器地址栏里的整条地址)"
	}
	if q.Get("wlanacip") == "" {
		return "地址缺少 wlanacip 参数(请完整复制浏览器地址栏里的整条地址)"
	}
	return ""
}

// newDaemonRouterWith 装配守护进程用的双区路由器。
//
// SSID 探测函数必须传 —— 漏了 router 就永远认不出网络,
// 只能靠 lastProto 兜底(碰巧对,不是识别对)。
func newDaemonRouterWith(opt *Options, authURL, acid string, log *slog.Logger, lastProto string) *router.Switch {
	return router.New(router.Config{
		SSID: platformSSID,
		Srun: func(ctx context.Context) (router.Portal, error) {
			// 没有教学区地址时不能构造 srun 客户端 —— 说清楚原因,
			// 免得用户看到"拉配置失败"这种没法理解的报错
			if authURL == "" || acid == "" {
				return nil, errors.New("未配置教学区认证地址(运行 portal setup 补配)")
			}
			cli, err := newClient(ctx, opt, authURL, acid, log)
			if err != nil {
				return nil, err
			}
			cli.SetRefreshContext(srun.RefreshContext{AuthURL: authURL, Acid: acid})
			return cli, nil
		},
		DrcomNew:  func() router.Portal { return dormClient() },
		LastProto: router.ProtoName(lastProto),
		SaveLast:  func(p router.ProtoName) { _ = account.SaveProto(string(p)) }, //nolint:errcheck // 持久化失败不影响守护
	})
}

// printDormInfo 输出宿舍区在线信息。
// Dr.COM 只有基础字段,不能套用教学区的套餐/余额展示 —— 缺什么就不印什么。
func printDormInfo(w io.Writer, u srun.UserInfo) {
	rows := [][2]string{
		{"用户名", u.Username},
		{"IP", u.OnlineIP},
		{"已用时长", srun.FormatTime(u.UsedTime)},
	}
	for _, r := range rows {
		if r[1] == "" {
			continue
		}
		_, _ = w.Write([]byte("  " + r[0] + ": " + r[1] + "\n")) //nolint:errcheck // 输出失败无需处理
	}
}

// dormStatus 宿舍区状态查询。退出码语义与教学区一致:在线 0,离线 1。
func dormStatus(ctx context.Context, env *Env, opt *Options) int {
	_, closeLog := opt.logger(env, "")
	defer closeLog()

	cli := dormClient()
	online, err := cli.CheckOnline(ctx)
	if err != nil {
		return fail(env, fmt.Errorf("查询在线状态失败: %w", err))
	}
	if !online {
		notice(env, "当前离线。")
		return 1
	}
	printDormInfo(env.Stdout, cli.UserInfoOf())
	return 0
}

// dormLogout 宿舍区注销(Dr.COM 按来源 IP 注销,无需参数)。
func dormLogout(ctx context.Context, env *Env, opt *Options) int {
	_, closeLog := opt.logger(env, "")
	defer closeLog()

	cli := dormClient()
	online, err := cli.CheckOnline(ctx)
	if err != nil {
		return fail(env, fmt.Errorf("查询在线状态失败: %w", err))
	}
	if !online {
		notice(env, "当前不在线,无需注销。")
		return 0
	}
	// 与守护进程的自动认证互斥
	release, err := acquireAuthLock(opt.Timeout)
	if err != nil {
		return fail(env, fmt.Errorf("等待认证锁失败(可能有其他认证操作正在进行): %w", err))
	}
	defer release()

	if err := cli.Logout(ctx); err != nil {
		return fail(env, fmt.Errorf("注销失败: %w", err))
	}
	notice(env, "已注销。")
	if daemonRunning() {
		notice(env, "提示:检测到守护进程在运行,它会很快重新认证。需要保持离线请先停止守护进程。")
	}
	return 0
}

// dormLogin 宿舍区手动认证(Dr.COM)。与教学区 Login 的差别只有协议与信息展示。
func dormLogin(ctx context.Context, env *Env, opt *Options) int {
	if _, err := loadAccount(opt); err != nil {
		return fail(env, err)
	}
	_, closeLog := opt.logger(env, "")
	defer closeLog()

	cli := dormClient()
	online, err := cli.CheckOnline(ctx)
	if err != nil {
		return fail(env, fmt.Errorf("查询在线状态失败: %w", err))
	}
	if online {
		notice(env, "已在线,无需重复认证。")
		printDormInfo(env.Stdout, cli.UserInfoOf())
		return 0
	}

	acct, err := loadAccount(opt)
	if err != nil {
		return fail(env, err)
	}
	release, err := acquireAuthLock(opt.Timeout)
	if err != nil {
		return fail(env, fmt.Errorf("等待认证锁失败(可能有其他认证操作正在进行): %w", err))
	}
	defer release()

	if err := cli.Login(ctx, acct.Username, acct.Password, ""); err != nil {
		return fail(env, fmt.Errorf("认证失败: %w", err))
	}
	_ = account.SaveProto("drcom") //nolint:errcheck // 持久化偏好失败不影响本次认证
	notice(env, "认证成功。")
	printDormInfo(env.Stdout, cli.UserInfoOf())
	return 0
}
