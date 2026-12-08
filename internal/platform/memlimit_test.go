package platform

import (
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
)

// 子进程入口:打印当前的内存设置,供父进程验证。
const memProbeEnv = "PORTAL_MEM_PROBE"

func TestMain(m *testing.M) {
	if os.Getenv(memProbeEnv) == "1" {
		SetupMemoryLimit()
		os.Stdout.WriteString(itoa(debug.SetMemoryLimit(-1)))
		os.Stdout.WriteString(",")
		os.Stdout.WriteString(itoa(int64(debug.SetGCPercent(-1))))
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		return "-" + string(b)
	}
	return string(b)
}

// runProbe 在子进程中运行 SetupMemoryLimit,返回(堆上限, GOGC)。
func runProbe(t *testing.T, env ...string) (int64, int) {
	t.Helper()
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), memProbeEnv+"=1")
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("子进程失败: %v", err)
	}
	parts := strings.Split(strings.TrimSpace(string(out)), ",")
	if len(parts) != 2 {
		t.Fatalf("子进程输出异常: %q", out)
	}
	var limit int64
	var gc int
	for _, c := range parts[0] {
		if c < '0' || c > '9' {
			t.Fatalf("无法解析堆上限: %q", parts[0])
		}
		limit = limit*10 + int64(c-'0')
	}
	for _, c := range parts[1] {
		gc = gc*10 + int(c-'0')
	}
	return limit, gc
}

// 默认:未设任何环境变量时,应用内置默认值。
func TestSetupMemoryLimitDefaults(t *testing.T) {
	limit, gc := runProbe(t)
	if limit != defaultMemLimit {
		t.Errorf("堆上限 = %d, want %d", limit, defaultMemLimit)
	}
	if gc != defaultGCPercent {
		t.Errorf("GOGC = %d, want %d", gc, defaultGCPercent)
	}
}

// 标准库环境变量优先:用户显式设的值不被程序覆盖。
// (Go 运行时启动时读 GOMEMLIMIT/GOGC,程序必须让它们生效)
func TestSetupMemoryLimitRespectsStandardEnv(t *testing.T) {
	limit, gc := runProbe(t, "GOMEMLIMIT=16MiB", "GOGC=200")
	if limit != 16<<20 {
		t.Errorf("用户设置的 GOMEMLIMIT 应保留,实际 %d", limit)
	}
	if gc != 200 {
		t.Errorf("用户设置的 GOGC 应保留,实际 %d", gc)
	}
}

// 程序专用变量可覆盖默认值。
func TestSetupMemoryLimitProgramVars(t *testing.T) {
	limit, gc := runProbe(t, "PORTAL_GOMEMLIMIT_MB=8", "PORTAL_GOGC=80")
	if limit != 8<<20 {
		t.Errorf("堆上限 = %d, want %d", limit, 8<<20)
	}
	if gc != 80 {
		t.Errorf("GOGC = %d, want 80", gc)
	}
}

// 非法值应回落到默认值,而不是设成 0(0 会让 GC 停摆)。
func TestSetupMemoryLimitIgnoresInvalid(t *testing.T) {
	limit, gc := runProbe(t, "PORTAL_GOMEMLIMIT_MB=abc", "PORTAL_GOGC=-5")
	if limit != defaultMemLimit {
		t.Errorf("非法值应回落到默认,实际 %d", limit)
	}
	if gc != defaultGCPercent {
		t.Errorf("非法值应回落到默认,实际 %d", gc)
	}
}

// SetupDaemonProcs 应把 GOMAXPROCS 降到 1。
//
// 实测收益:OS 线程 19 → 6-8,匿名内存降 28%,RSS 降 12%。
func TestSetupDaemonProcs(t *testing.T) {
	orig := runtime.GOMAXPROCS(0)
	defer runtime.GOMAXPROCS(orig)

	// 用户未设 GOMAXPROCS → 程序降到 1
	t.Setenv("GOMAXPROCS", "")
	SetupDaemonProcs()
	if got := runtime.GOMAXPROCS(0); got != daemonMaxProcs {
		t.Errorf("GOMAXPROCS = %d, want %d", got, daemonMaxProcs)
	}
}

// 用户显式设置的 GOMAXPROCS 不应被覆盖。
func TestSetupDaemonProcsRespectsEnv(t *testing.T) {
	orig := runtime.GOMAXPROCS(0)
	defer runtime.GOMAXPROCS(orig)

	t.Setenv("GOMAXPROCS", "4")
	runtime.GOMAXPROCS(4)
	SetupDaemonProcs()
	if got := runtime.GOMAXPROCS(0); got != 4 {
		t.Errorf("用户设置的 GOMAXPROCS 应保留,实际 %d", got)
	}
}
