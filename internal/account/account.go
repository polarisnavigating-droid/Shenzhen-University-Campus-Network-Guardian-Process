// Package account 管理账号文件与认证地址记忆文件,格式与原版 portal 完全兼容:
//
//	portal-account.txt   —— {"username":"...","password":"..."}
//	.srun_portal.json    —— {authURL, acid}
//
// 两者的查找规则一致(见 internal/platform):可执行文件同目录 → 上级目录 →
// 平台配置目录 → 家目录 → 当前目录,因此二进制与配置放在一起即可随包分发。
package account

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"portal/internal/platform"
)

// Account 是 portal-account.txt 的内容。
type Account struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// Save 写入账号文件(原子写,权限 0600)。
//
// 用原子写:中途崩溃不会留下半截文件 —— 账号文件损坏后用户就登不上了。
// 权限 0600:文件含明文密码,只有属主可读。
func Save(path string, a *Account) error {
	if path == "" {
		return errors.New("未指定账号文件路径")
	}
	if strings.TrimSpace(a.Username) == "" || a.Password == "" {
		return errors.New("账号信息不完整")
	}
	b, err := json.Marshal(Account{Username: strings.TrimSpace(a.Username), Password: a.Password})
	if err != nil {
		return fmt.Errorf("序列化账号信息失败: %w", err)
	}
	return platform.WriteFileAtomic(path, b, 0o600)
}

// DefaultPath 返回账号文件的默认写入位置。
//
// 读的时候按候选顺序找(见 platform.AccountPath),写的时候用这个:
// 优先平台配置目录(稳定、不随二进制移动),没有则退回可执行文件同目录。
func DefaultPath() string {
	if dir, err := platform.DataDir(); err == nil {
		return filepath.Join(dir, platform.AccountFileName)
	}
	if exe, err := os.Executable(); err == nil {
		return filepath.Join(filepath.Dir(exe), platform.AccountFileName)
	}
	return platform.AccountFileName
}

// Load 读取并校验账号文件,校验规则与原版 readSavedAccount 一致:
// username 去空白后非空、password 非空。
func Load(path string) (*Account, error) {
	if path == "" {
		return nil, errors.New("未指定账号文件路径")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("账号文件不存在: %s\n"+
				"  运行 portal setup 可交互式创建(推荐),"+
				"或手动创建内容为 {\"username\":\"你的校园卡号\",\"password\":\"你的密码\"} 的文件", path)
		}
		return nil, fmt.Errorf("账号文件读取失败: %w", err)
	}
	var a Account
	if err := json.Unmarshal(b, &a); err != nil {
		return nil, fmt.Errorf("%s 无法读取或 JSON 格式错误", filepath.Base(path))
	}
	a.Username = strings.TrimSpace(a.Username)
	if a.Username == "" || a.Password == "" {
		return nil, fmt.Errorf("%s 缺少有效的 username 或 password", filepath.Base(path))
	}
	return &a, nil
}

// Env 是 ~/.srun_portal.json 的内容(字段名与原版一致)。
//
// 双区扩展(2026-12):authURL/acid 是教学区(srun),DrcomURL 是宿舍区(Dr.COM),
// LastProto 记录上次成功认证的协议,供未知网络(有线等)优先尝试。
// DrcomPageURL 是宿舍区认证页 URL —— 它带着 wlanuserip/wlanacip 等网络参数,
// Dr.COM 登录必须带这些参数(缺了服务器返回 503)。
type Env struct {
	AuthURL      string `json:"authURL"`
	Acid         string `json:"acid"`
	DrcomURL     string `json:"drcomURL,omitempty"`
	DrcomPageURL string `json:"drcomPageURL,omitempty"`
	LastProto    string `json:"lastProto,omitempty"` // "srun" | "drcom"
}

// envPath 决定记忆文件的路径 —— 读与写共用同一套规则。
//
// 规则:
//  1. 账号文件所在目录的同名文件(账号文件存在时,那是用户实际在用的位置)
//  2. 平台候选路径(exe 同目录 → 上级目录 → 配置目录 → 家目录 → cwd)
//
// **读与写必须用同一个函数** —— 否则会出现"写到 A 处、读到 B 处",
// 表现为每次启动都像没记住地址。
func envPath() string {
	if acct := platform.AccountPath(); acct != "" {
		if _, err := os.Stat(acct); err == nil {
			return filepath.Join(filepath.Dir(acct), platform.EnvFileName)
		}
	}
	return platform.EnvPath()
}

// EnvPath 返回记忆文件路径(读与写一致)。
func EnvPath() string { return envPath() }

// ReadEnv 读取记忆文件;文件不存在或损坏时返回零值(与原版"文件不存在则当空"一致,
// 损坏也按空处理:反正是缓存,重新传一次 URL 即可重建)。
func ReadEnv() Env {
	var env Env
	b, err := os.ReadFile(envPath())
	if err != nil {
		return env
	}
	_ = json.Unmarshal(b, &env) //nolint:errcheck // 记忆文件容错:坏文件按空处理
	return env
}

// SaveEnv 写入记忆文件(权限 0600,内容含认证地址但不含密码)。
//
// 写入位置与读取位置一致(见 envPath)。
// 用原子写入:中途崩溃不会留下半截 JSON(会导致下次读不到地址)。
func SaveEnv(authURL, acid string) error {
	b, _ := json.Marshal(Env{AuthURL: authURL, Acid: acid}) //nolint:errcheck // 结构体序列化不会失败
	return platform.WriteFileAtomic(envPath(), b, 0o600)
}

// SaveEnvFull 原样写入整个记忆文件(保留所有字段)。
func SaveEnvFull(env Env) error {
	b, _ := json.Marshal(env) //nolint:errcheck // 结构体序列化不会失败
	return platform.WriteFileAtomic(envPath(), b, 0o600)
}

// SaveProto 只更新 lastProto 字段(读-改-写,保留其余字段)。
// 双区守护在未知网络成功认证后调用,供下次优先尝试。
func SaveProto(proto string) error {
	env := ReadEnv()
	env.LastProto = proto
	return SaveEnvFull(env)
}
