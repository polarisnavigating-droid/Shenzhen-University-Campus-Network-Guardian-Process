package srun

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 刷新后应采用新配置页给出的参数。
func TestRefreshUpdatesConfig(t *testing.T) {
	// 配置页 IP 可变
	ip := "10.0.0.1"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/srun_portal_pc") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><body>
<script id="acid">"1"</script>
<script id="ip">"` + ip + `"</script>
<script id="mac">"AA:BB:CC:DD:EE:FF"</script>
<script id="isIPv6">false</script>
<script id="portal">{"AuthIP":"","AuthIP6":"","DoubleStackPC":false,"DoubleStackMobile":false,"MacAuth":false,"TrafficCarry":1000,"AccountFilter":""}</script>
<div id="cliVersion">3.0.0</div>
</body></html>`))
	}))
	defer srv.Close()

	hc := &http.Client{Timeout: 5 * time.Second}
	ctx := context.Background()

	cfg, err := FetchConfig(ctx, hc, srv.URL, "1")
	if err != nil {
		t.Fatal(err)
	}
	cli, err := NewClient(srv.URL, cfg, hc, nil)
	if err != nil {
		t.Fatal(err)
	}
	cli.SetRefreshContext(RefreshContext{AuthURL: srv.URL, Acid: "1"})

	// 配置页的 IP 变了(模拟网络切换后重新分配)
	ip = "10.0.0.99"
	if err := cli.Refresh(ctx); err != nil {
		t.Fatalf("刷新失败: %v", err)
	}
	if got := cli.CurrentIP(); got != "10.0.0.99" {
		t.Errorf("IP = %q, want 10.0.0.99", got)
	}
	// TrafficCarry 也应更新(1000 而非 1024)
	if got := cli.TrafficCarry(); got != 1000 {
		t.Errorf("TrafficCarry = %d, want 1000", got)
	}
}

// 未设置刷新目标时应报错,而不是静默失败。
func TestRefreshWithoutContext(t *testing.T) {
	cli := &Client{}
	if err := cli.Refresh(context.Background()); err == nil {
		t.Error("未设置刷新目标应报错")
	}
}

// 刷新失败(服务器不可达)时应返回错误,客户端保持原状。
func TestRefreshFailureKeepsClientUsable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	hc := &http.Client{Timeout: 2 * time.Second}
	cfg := &Config{Acid: "1", IP: "10.0.0.1"}
	cli, err := NewClient(srv.URL, cfg, hc, nil)
	if err != nil {
		t.Fatal(err)
	}
	cli.SetRefreshContext(RefreshContext{AuthURL: srv.URL, Acid: "1"})

	if err := cli.Refresh(context.Background()); err == nil {
		t.Error("刷新失败应返回错误")
	}
	// 客户端仍可用(保留原 IP)
	if got := cli.CurrentIP(); got != "10.0.0.1" {
		t.Errorf("刷新失败后 IP 应保持不变,实际 %q", got)
	}
}
