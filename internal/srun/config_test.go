package srun

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

const configPageFixture = `<!DOCTYPE html>
<html><head><meta charset="utf-8"></head>
<body>
<div id="app"></div>
<script id="acid">1</script>
<script id="ip">"10.244.2.31"</script>
<script id="nas">"nas-x"</script>
<script id="mac">"AA:BB:CC:DD:EE:FF"</script>
<script id="lang">zh-CN</script>
<script id="isIPv6">false</script>
<script id="domain">{"default":"@unicity"}</script>
<script id="portal">{"AuthIP":"10.244.2.1","AuthIP6":"","ServiceIP":"10.244.2.2","DoubleStackPC":false,"DoubleStackMobile":true,"MacAuth":false,"TrafficCarry":1024,"AccountFilter":"tolower"}</script>
<script id="project">srun</script>
<script id="color">#1976D2</script>
<script id="useLogo">true</script>
<script id="showInfoList">username,ip,usedFlow</script>
<div id="cliVersion">1.9.15</div>
</body></html>`

func TestParseConfigPage(t *testing.T) {
	c, err := ParseConfigPage([]byte(configPageFixture))
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if c.Acid != "1" {
		t.Errorf("Acid = %q, want 1", c.Acid)
	}
	if c.IP != "10.244.2.31" {
		t.Errorf("IP = %q", c.IP)
	}
	if c.MAC != "AA:BB:CC:DD:EE:FF" {
		t.Errorf("MAC = %q", c.MAC)
	}
	if c.CLIVer != "1.9.15" {
		t.Errorf("CLIVer = %q", c.CLIVer)
	}
	if c.Portal.AuthIP != "10.244.2.1" || c.Portal.AccountFilter != "tolower" || c.Portal.TrafficCarry != 1024 {
		t.Errorf("Portal 解析错误: %+v", c.Portal)
	}
	if c.Portal.DoubleStackMobile != true || c.Portal.DoubleStackPC != false {
		t.Errorf("双栈字段解析错误: %+v", c.Portal)
	}
}

func TestNormalizeAcid(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{`1`, "1"}, {`12`, "12"}, {`"12"`, "12"}, {`"007"`, "7"}, {` 5 `, "5"},
	}
	for _, c := range cases {
		got, err := normalizeAcid([]byte(c.in))
		if err != nil || got != c.want {
			t.Errorf("normalizeAcid(%s) = %q,%v; want %q", c.in, got, err, c.want)
		}
	}
	for _, bad := range []string{`"abc"`, `1.5`, `"1.5"`, ``} {
		if _, err := normalizeAcid([]byte(bad)); err == nil {
			t.Errorf("normalizeAcid(%q) 应报错", bad)
		}
	}
}

func TestParseConfigPageErrors(t *testing.T) {
	// 缺 cliVersion → 版本过低
	noVer := replaceOnce(configPageFixture, `<div id="cliVersion">1.9.15</div>`, "")
	if _, err := ParseConfigPage([]byte(noVer)); err == nil {
		t.Error("缺 cliVersion 应报错")
	}
	// 缺 acid 块
	noAcid := replaceOnce(configPageFixture, `<script id="acid">1</script>`, "")
	if _, err := ParseConfigPage([]byte(noAcid)); err == nil {
		t.Error("缺 acid 应报错")
	}
}

func replaceOnce(s, old, new string) string {
	for i := 0; i+len(old) <= len(s); i++ {
		if s[i:i+len(old)] == old {
			return s[:i] + new + s[i+len(old):]
		}
	}
	return s
}

func TestFetchConfig(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/srun_portal_pc" {
			http.NotFound(w, r)
			return
		}
		gotQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(configPageFixture))
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := FetchConfig(ctx, srv.Client(), srv.URL, "7")
	if err != nil {
		t.Fatalf("FetchConfig 失败: %v", err)
	}
	if c.Acid != "1" { // 以页面 id=acid 为准,与 URL 传入的 ac_id 无关
		t.Errorf("Acid = %q, want 1", c.Acid)
	}
	if gotQuery != "ac_id=7&theme=app" {
		t.Errorf("请求参数 = %q", gotQuery)
	}
}
