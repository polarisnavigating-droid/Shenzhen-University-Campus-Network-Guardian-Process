package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"portal/internal/account"
	"portal/internal/drcom"
	"portal/internal/platform"
	"portal/internal/router"
	"portal/internal/srun"
)

// setupUI 是向导的界面元素(便于测试与定制输出)。
type setupUI struct {
	term *platform.Terminal
}

// Setup 是 `portal setup` 的实现:交互式完成首次配置。
//
// 流程:认证地址 → 校园卡号 → 密码 → 确认 → 保存 → 认证 → 询问是否装自启。
// 非交互环境(无 TTY)直接报错退出,避免脚本/CI 卡住。
func Setup(ctx context.Context, env *Env, opt *Options) int {
	if !platform.IsInteractive() {
		return fail(env, errors.New("setup 需要交互式终端;也可以直接用 --account 指定账号文件,或用 --url 传入认证地址"))
	}

	ui := &setupUI{term: platform.NewTerminal(os.Stdin, os.Stdout)}
	return ui.run(ctx, env, opt)
}

// run 是向导的主流程。
func (u *setupUI) run(ctx context.Context, env *Env, opt *Options) int {
	t := u.term

	t.Println()
	t.Printf("%s深大校园网认证工具 —— 初始化设置%s\n", bold, rst)
	t.Printf("%s设置完成后即可自动认证与保活。%s\n\n", dim, rst)

	// 已有配置 → 询问要做什么
	if acct, url, ok := u.existingConfig(opt); ok {
		t.Printf("%s检测到已有配置:%s\n", bold, rst)
		t.Printf("  认证地址  %s\n", url)
		t.Printf("  校园卡号 %s\n", acct.Username)
		t.Printf("  账号文件 %s\n\n", platform.AccountPath())
		choice, err := t.Line("  [1] 重新配置  [2] 只重新认证  [3] 取消\n  > ")
		if err != nil {
			return fail(env, err)
		}
		switch strings.TrimSpace(choice) {
		case "1":
			// 继续走完整流程
		case "2":
			return u.reauthOnly(ctx, env, opt)
		default:
			t.Printf("%s已取消。%s\n", yel, rst)
			return 0
		}
	}

	// 1. 认证服务器地址(必填,不给默认值 —— 教学区/宿舍区地址不同)
	url, err := u.askURL()
	if err != nil {
		return fail(env, err)
	}

	// 2. 校园卡号
	username, err := u.askUsername()
	if err != nil {
		return fail(env, err)
	}

	// 3. 密码(不回显)
	password, err := u.askPassword()
	if err != nil {
		return fail(env, err)
	}

	// 3.5 宿舍区配置(可选,直接回车用默认)
	dormURL, dormPageURL, err := u.askDorm()
	if err != nil {
		return fail(env, err)
	}

	// 4. 确认
	t.Printf("\n%s请确认以下信息:%s\n", dim, rst)
	t.Printf("  认证地址  %s\n", url)
	t.Printf("  宿舍地址  %s\n", dormURL)
	t.Printf("  宿舍认证页 %s\n", dormPageURL)
	t.Printf("  校园卡号 %s\n", username)
	t.Printf("  密码    %d 个字符\n\n", len(password))
	ok, err := t.Confirm("确认无误?", true)
	if err != nil {
		return fail(env, err)
	}
	if !ok {
		t.Printf("%s已取消。%s\n", yel, rst)
		return 0
	}
	t.Println()

	// 5. 保存账号
	acctPath := opt.AccountPath
	if acctPath == "" {
		acctPath = account.DefaultPath()
	}
	acct := &account.Account{Username: username, Password: password}
	if err := account.Save(acctPath, acct); err != nil {
		return fail(env, fmt.Errorf("保存账号失败: %w", err))
	}
	t.Printf("%s✔%s 账号已保存到 %s%s%s %s(权限 600)%s\n", grn, rst, bold, acctPath, rst, dim, rst)

	// 5.5 双区配置写入记忆文件(读-改-写,不覆盖既有字段);
	// 上次协议按当前所处网络预置,未知网络时守护进程优先试它
	envData := account.ReadEnv()
	envData.DrcomURL = dormURL
	if dormPageURL != "" {
		envData.DrcomPageURL = dormPageURL
	}
	if portalZone() == "dorm" {
		envData.LastProto = "drcom"
	} else {
		envData.LastProto = "srun"
	}
	if err := account.SaveEnvFull(envData); err != nil {
		t.Printf("%s  (宿舍区配置保存失败: %v)%s\n", yel, err, rst)
	}

	// 6. 认证(失败可重试)
	if !u.authenticate(ctx, env, opt, acct, url) {
		return 1
	}

	// 7. 是否装自启
	u.offerService(env, opt)

	t.Println()
	t.Printf("%s完成!%s 常用命令:\n", bold, rst)
	t.Printf("  查看状态   %sportal status%s\n", bold, rst)
	t.Printf("  手动认证   %sportal login%s\n", bold, rst)
	t.Printf("  常驻守护   %sportal daemon%s\n", bold, rst)
	if logPath, err := platform.LogPath(); err == nil {
		t.Printf("  查看日志   %stail -f %s%s\n", bold, logPath, rst)
	}
	t.Println()
	return 0
}

// existingConfig 检测是否已有可用配置。
func (u *setupUI) existingConfig(opt *Options) (*account.Account, string, bool) {
	acct, err := loadAccount(opt)
	if err != nil {
		return nil, "", false
	}
	envData := account.ReadEnv()
	if envData.AuthURL == "" {
		return nil, "", false
	}
	return acct, envData.AuthURL, true
}

// reauthOnly 只重新认证(不改配置)。
func (u *setupUI) reauthOnly(ctx context.Context, env *Env, opt *Options) int {
	acct, err := loadAccount(opt)
	if err != nil {
		return fail(env, err)
	}
	envData := account.ReadEnv()
	url := envData.AuthURL
	if url != "" && envData.Acid != "" {
		url = fmt.Sprintf("%s/srun_portal_pc?ac_id=%s", envData.AuthURL, envData.Acid)
	}
	if !u.authenticate(ctx, env, opt, acct, url) {
		return 1
	}
	u.offerService(env, opt)
	return 0
}

// askDorm 询问宿舍区两项配置:门户 base 地址与认证页 URL。
//
// 认证页 URL 必须带 wlanuserip/wlanacip(Dr.COM 登录靠它们定位设备,
// 缺了服务器返回 503)。用户从浏览器地址栏整条复制即可。
func (u *setupUI) askDorm() (portalURL, pageURL string, err error) {
	t := u.term

	t.Printf("%s宿舍区认证地址%s %s(宿舍 WiFi %s 使用;直接回车用默认)%s\n",
		cyn, rst, dim, router.DefaultDormSSID, rst)
	t.Printf("  %s默认: %s%s\n", dim, drcom.DefaultPortalURL, rst)
	s, err := t.Line(fmt.Sprintf("  %s>%s ", bold, rst))
	if err != nil {
		return "", "", err
	}
	if s == "" {
		portalURL = drcom.DefaultPortalURL
	} else if msg := validateDormURL(s); msg != "" {
		t.Printf("%s  ✗ %s%s\n", yel, msg, rst)
		return "", "", fmt.Errorf("%s", msg)
	} else {
		portalURL = s
	}

	t.Printf("%s宿舍区认证页地址%s %s(浏览器地址栏整条复制,含 wlanuserip/wlanacip;直接回车稍后配置)%s\n",
		cyn, rst, dim, rst)
	p, err := t.Line(fmt.Sprintf("  %s>%s ", bold, rst))
	if err != nil {
		return "", "", err
	}
	if p == "" {
		return portalURL, "", nil
	}
	if msg := validateDormPageURL(p); msg != "" {
		t.Printf("%s  ✗ %s%s\n", yel, msg, rst)
		return "", "", fmt.Errorf("%s", msg)
	}
	return portalURL, p, nil
}

// askURL 询问认证服务器地址,带格式校验与重试。
func (u *setupUI) askURL() (string, error) {
	t := u.term
	t.Printf("%s认证服务器地址%s %s(从浏览器地址栏复制,需含 ac_id 参数)%s\n", cyn, rst, dim, rst)
	t.Println()
	for {
		s, err := t.Line(fmt.Sprintf("  %s>%s ", bold, rst))
		if err != nil {
			return "", err
		}
		if s == "" {
			t.Printf("%s  地址不能为空%s\n", yel, rst)
			continue
		}
		if msg := validateAuthURL(s); msg != "" {
			t.Printf("%s  ✗ %s%s\n", yel, msg, rst)
			continue
		}
		t.Printf("%s  将使用: %s%s\n\n", dim, s, rst)
		return s, nil
	}
}

// askUsername 询问校园卡号。
func (u *setupUI) askUsername() (string, error) {
	t := u.term
	for {
		s, err := t.Line(fmt.Sprintf("%s校园卡号%s ", cyn, rst))
		if err != nil {
			return "", err
		}
		if s == "" {
			t.Printf("%s  校园卡号不能为空%s\n", yel, rst)
			continue
		}
		t.Println()
		return s, nil
	}
}

// askPassword 询问密码(不回显),并要求二次输入确认。
func (u *setupUI) askPassword() (string, error) {
	t := u.term
	t.Printf("%s密码%s %s(输入时不显示)%s\n", cyn, rst, dim, rst)
	for {
		pw, err := t.Password(fmt.Sprintf("  %s>%s ", bold, rst))
		if err != nil {
			return "", err
		}
		if pw == "" {
			t.Printf("%s  密码不能为空%s\n", yel, rst)
			continue
		}
		again, err := t.Password(fmt.Sprintf("%s确认密码%s ", dim, rst))
		if err != nil {
			return "", err
		}
		if pw != again {
			t.Printf("%s  两次输入不一致,请重新输入%s\n", yel, rst)
			continue
		}
		t.Println()
		return pw, nil
	}
}

// authenticate 保存记忆文件并尝试认证,失败时给出诊断并询问是否重填凭据。
//
// 重试时**重新询问**地址/校园卡号/密码 —— 用户可能只是密码敲错了,
// 直接用同样的凭据再试没有意义。
func (u *setupUI) authenticate(ctx context.Context, env *Env, opt *Options, acct *account.Account, url string) bool {
	t := u.term
	for {
		t.Printf("%s✔%s 正在认证...\n", grn, rst)
		t.Println()

		if u.tryAuth(ctx, env, opt, acct, url) {
			return true
		}

		// 问是否重填凭据
		retry, err := t.Confirm("重新输入?", true)
		if err != nil {
			return false
		}
		if !retry {
			return false
		}
		t.Println()

		// 重新询问三项
		newURL, err := u.askURL()
		if err != nil {
			return false
		}
		newUser, err := u.askUsername()
		if err != nil {
			return false
		}
		newPass, err := u.askPassword()
		if err != nil {
			return false
		}
		acct.Username = newUser
		acct.Password = newPass
		url = newURL
	}
}

// tryAuth 执行一次认证,输出结果与诊断。成功返回 true。
func (u *setupUI) tryAuth(ctx context.Context, env *Env, opt *Options, acct *account.Account, url string) bool {
	t := u.term

	origin, acid, err := platform.ValidateURL(url)
	if err != nil {
		t.Printf("%s✗%s 认证地址无效: %v\n\n", red, rst, err)
		return false
	}

	// 记住地址,后续命令可省略
	// (读-改-写:保留 drcomURL/lastProto 等双区字段)
	envData := account.ReadEnv()
	envData.AuthURL, envData.Acid = origin, acid
	if err := account.SaveEnvFull(envData); err != nil {
		t.Printf("%s✗%s 保存认证地址失败: %v\n\n", red, rst, err)
		return false
	}

	cli, err := u.newClient(ctx, env, opt, origin, acid)
	if err != nil {
		t.Printf("%s✗%s %v\n\n", red, rst, err)
		u.printNetworkHints(url)
		return false
	}

	loginErr := cli.Login(ctx, acct.Username, acct.Password, "")
	switch {
	case loginErr == nil:
		info := cli.UserInfo
		t.Printf("%s✔%s %s认证成功!%s\n", grn, rst, bold, rst)
		t.Printf("  用户    %s\n", info.UsernameWithDomain)
		if info.OnlineIP != "" {
			t.Printf("  IP      %s\n", info.OnlineIP)
		}
		if info.ProductName != "" {
			t.Printf("  套餐    %s\n", info.ProductName)
		}
		t.Println()
		return true
	case srun.IsPermanent(loginErr):
		t.Printf("%s✗%s 认证失败: %v\n\n", red, rst, loginErr)
		u.printPermanentHints(loginErr)
	default:
		t.Printf("%s✗%s 认证失败: %v\n\n", red, rst, loginErr)
		u.printNetworkHints(url)
	}
	return false
}

// printNetworkHints 给出网络类问题的排查提示。
func (u *setupUI) printNetworkHints(url string) {
	u.term.Printf("%s  可能原因:%s\n", dim, rst)
	u.term.Printf("    · 认证地址不对(当前: %s)\n", url)
	u.term.Printf("    · 不在校园网内\n")
	u.term.Printf("    · 校园网正在维护\n\n")
}

// printPermanentHints 给出账号类问题的排查提示。
func (u *setupUI) printPermanentHints(err error) {
	u.term.Printf("%s  可能原因:%s\n", dim, rst)
	u.term.Printf("    · 校园卡号或密码有误\n")
	u.term.Printf("    · 账号被停用或欠费\n")
	u.term.Printf("    · 需要先在网页端激活账号\n\n")
}

// offerService 询问是否安装开机自启。
func (u *setupUI) offerService(env *Env, opt *Options) {
	t := u.term
	ok, err := t.Confirm(fmt.Sprintf("%s是否安装开机自启服务?%s %s(Linux 用 systemd,Windows 用登录自启)%s", cyn, rst, dim, rst), true)
	if err != nil || !ok {
		t.Printf("%s  已跳过。之后可运行 %sportal install%s 补装。%s\n", dim, bold, rst, rst)
		return
	}
	if code := Install(context.Background(), env, opt); code != 0 {
		t.Printf("%s  安装未成功,可稍后手动运行 %sportal install%s。%s\n", yel, bold, rst, rst)
	}
}

// newClient 构造客户端(供向导内部使用)。
func (u *setupUI) newClient(ctx context.Context, env *Env, opt *Options, authURL, acid string) (*srun.Client, error) {
	return newClient(ctx, opt, authURL, acid, u.term.Logger())
}

// validateAuthURL 校验认证地址格式,返回错误说明(空串表示通过)。
func validateAuthURL(raw string) string {
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		return "地址需以 http:// 或 https:// 开头"
	}
	if !strings.Contains(raw, "/srun_portal") {
		return "地址需包含 /srun_portal 路径"
	}
	if !strings.Contains(raw, "ac_id=") {
		return "地址需包含 ac_id 参数"
	}
	return ""
}
