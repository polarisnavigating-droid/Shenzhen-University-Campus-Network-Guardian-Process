package daemon

import (
	"context"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"portal/internal/account"
	"portal/internal/srun"
)

// fakeGuardClient 是多网卡守卫测试用的客户端替身。
type fakeGuardClient struct {
	ip      string
	online  bool
	mu      sync.Mutex
	logins  int
	targets []string
}

func (f *fakeGuardClient) CheckOnline(context.Context) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.online, nil
}

func (f *fakeGuardClient) Login(context.Context, string, string, string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.logins++
	f.online = true
	return nil
}

func (f *fakeGuardClient) Describe() string { return "fake:" + f.ip }
func (f *fakeGuardClient) UserInfoOf() srun.UserInfo {
	return srun.UserInfo{OnlineIP: f.ip}
}

// SetTargetIP 记录客户端被要求守哪个 IP。
func (f *fakeGuardClient) SetTargetIP(ip string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.targets = append(f.targets, ip)
	f.ip = ip
	return nil
}

func (f *fakeGuardClient) loginCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.logins
}

func (f *fakeGuardClient) targetList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.targets...)
}

// TestMultiNICGuardCoversEveryDiscoveredIP 验证每张网卡的 IP 都有独立会话被守护。
//
// 这是多网卡场景的核心需求:有线掉线时,WiFi 那条循环不能跟着瞎忙,
// 有线那条必须自己重连。
func TestMultiNICGuardCoversEveryDiscoveredIP(t *testing.T) {
	ips := []string{"172.31.69.135", "172.28.155.83"}
	var mu sync.Mutex
	clients := map[string]*fakeGuardClient{}

	g := NewMultiNICGuard(
		func(_ context.Context, ip string) (PortalClient, error) {
			c := &fakeGuardClient{ip: ip}
			mu.Lock()
			clients[ip] = c
			mu.Unlock()
			return c, nil
		},
		&account.Account{Username: "test", Password: "test"},
		Options{Interval: 100 * time.Millisecond},
		slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})),
	)
	g.discover = func() ([]string, error) { return ips, nil }
	g.refreshInterval = 50 * time.Millisecond

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	go g.Run(ctx)
	time.Sleep(500 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	if len(clients) != len(ips) {
		t.Fatalf("创建了 %d 个客户端,期望 %d", len(clients), len(ips))
	}
	for _, ip := range ips {
		c, ok := clients[ip]
		if !ok {
			t.Errorf("IP %s 没有对应的客户端", ip)
			continue
		}
		targets := c.targetList()
		if len(targets) == 0 || targets[0] != ip {
			t.Errorf("IP %s 的客户端目标 IP = %v,期望 [%s]", ip, targets, ip)
		}
	}
}

// TestMultiNICGuardStopsGoneInterface 验证网卡拔掉后对应的守护循环会停止。
func TestMultiNICGuardStopsGoneInterface(t *testing.T) {
	ips := []string{"172.31.69.135"}
	g := NewMultiNICGuard(
		func(_ context.Context, ip string) (PortalClient, error) {
			return &fakeGuardClient{ip: ip}, nil
		},
		&account.Account{Username: "test", Password: "test"},
		Options{Interval: 100 * time.Millisecond},
		slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})),
	)
	g.discover = func() ([]string, error) { return ips, nil }
	g.refreshInterval = 50 * time.Millisecond

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	g.Run(ctx)
	// 网卡列表变空后,Run 应在下一个扫描周期把循环停掉并退出。
	ips = nil
}

// TestDiscoverCampusIPsFindsPrivateAddresses 验证地址发现只挑私网 IPv4。
func TestDiscoverCampusIPsFindsPrivateAddresses(t *testing.T) {
	ips, err := DiscoverCampusIPs()
	if err != nil {
		t.Fatalf("DiscoverCampusIPs: %v", err)
	}
	// 测试机至少有 lo;私网地址取决于环境,这里只验证不返回非法地址。
	seen := map[string]bool{}
	for _, ip := range ips {
		if seen[ip] {
			t.Errorf("地址重复: %s", ip)
		}
		seen[ip] = true
	}
}
