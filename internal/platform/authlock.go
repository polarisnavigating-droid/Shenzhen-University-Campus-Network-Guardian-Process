package platform

import (
	"os"
	"path/filepath"
	"time"
)

// AuthLock 协调"会改变认证状态"的操作。
//
// 场景:守护进程正在自动认证,用户同时执行 login 或 logout ——
// 两者会互相干扰(守护刚登录完就被注销,或双方同时认证产生重复会话)。
//
// 只对**修改认证状态**的操作加锁(登录/注销/守护认证);
// 状态查询不需要 —— 查询没有副作用,排队等锁反而会让 status 变慢。
//
// 实现用文件锁而非进程内 mutex:手动命令和守护进程是两个进程,
// 进程内锁跨不过去。
type AuthLock struct {
	path string
}

// NewAuthLock 创建认证锁(锁文件路径在平台配置目录)。
func NewAuthLock() (*AuthLock, error) {
	dir, err := DataDir()
	if err != nil {
		return nil, err
	}
	return &AuthLock{path: filepath.Join(dir, "portal.auth.lock")}, nil
}

// Acquire 取得认证锁(阻塞等待,最多等 timeout)。
//
// 超时返回错误 —— 宁可告诉用户"忙",也不要让两个认证操作互相踩。
func (l *AuthLock) Acquire(timeout time.Duration) (func(), error) {
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(timeout)
	for {
		err := tryLock(f)
		if err == nil {
			return func() {
				_ = unlockFile(f) //nolint:errcheck // 释放失败无所谓
				_ = f.Close()     //nolint:errcheck
			}, nil
		}
		if time.Now().After(deadline) {
			f.Close() //nolint:errcheck // 超时路径
			return nil, errAuthLockTimeout
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// errAuthLockTimeout 表示等待认证锁超时。
var errAuthLockTimeout = os.ErrDeadlineExceeded
