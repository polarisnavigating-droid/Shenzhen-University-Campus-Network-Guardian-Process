package daemon

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"
)

// 启动时网络未就绪 → 退避重试 → 网络恢复后自动继续。
//
// 这是开机自启场景的常见故障:systemd 启动守护时网卡还没连上,
// 拉不到配置页。原实现直接退出,服务就起不来了。
func TestBootstrapperRetriesUntilNetworkReady(t *testing.T) {
	attempts := 0
	boot := NewBootstrapper(
		func(ctx context.Context) (PortalClient, error) {
			attempts++
			if attempts < 3 {
				return nil, errors.New("dial tcp: network is unreachable")
			}
			return &fakeClient{}, nil
		},
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		10*time.Millisecond,
		time.Second,
	)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	cli, err := boot.Ensure(ctx)
	if err != nil {
		t.Fatalf("网络恢复后应成功: %v", err)
	}
	if cli == nil {
		t.Fatal("应返回客户端")
	}
	if boot.Attempts() != 3 {
		t.Errorf("尝试次数 = %d, want 3", boot.Attempts())
	}
}

// ctx 取消时应返回错误(而不是无限重试)。
func TestBootstrapperRespectsContextCancel(t *testing.T) {
	boot := NewBootstrapper(
		func(ctx context.Context) (PortalClient, error) {
			return nil, errors.New("永远失败")
		},
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		10*time.Millisecond,
		time.Second,
	)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	if _, err := boot.Ensure(ctx); err == nil {
		t.Error("ctx 取消后应返回错误")
	}
}

// 首次就成功时不应有重试日志噪音。
func TestBootstrapperSuccessFirstTry(t *testing.T) {
	boot := NewBootstrapper(
		func(ctx context.Context) (PortalClient, error) {
			return &fakeClient{}, nil
		},
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		10*time.Millisecond,
		time.Second,
	)
	cli, err := boot.Ensure(context.Background())
	if err != nil || cli == nil {
		t.Fatalf("应一次成功: %v", err)
	}
	if boot.Attempts() != 1 {
		t.Errorf("尝试次数 = %d, want 1", boot.Attempts())
	}
}
