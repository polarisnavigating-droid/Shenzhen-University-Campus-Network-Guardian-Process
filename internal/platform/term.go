package platform

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
)

// Terminal 提供命令行交互的原语。
//
// 设计原则:
//   - 无 TTY 时不进入交互(避免脚本/CI 卡住),调用方应先检查 IsInteractive
//   - 密码输入不回显
//   - 零第三方依赖:密码回显用 syscall termios(Unix)/ SetConsoleMode(Windows)
type Terminal struct {
	in     *bufio.Reader
	out    io.Writer
	ttyIn  *os.File
	ttyOut *os.File
}

// NewTerminal 创建终端交互器。
// in/out 用于读写;密码回显需要真实终端,若 in 不是终端则退化为普通读取。
func NewTerminal(in io.Reader, out io.Writer) *Terminal {
	t := &Terminal{in: bufio.NewReader(in), out: out}
	if f, ok := in.(*os.File); ok {
		t.ttyIn = f
	}
	if f, ok := out.(*os.File); ok {
		t.ttyOut = f
	}
	return t
}

// NewStdioTerminal 创建使用标准输入输出的终端交互器。
func NewStdioTerminal() *Terminal {
	return NewTerminal(os.Stdin, os.Stdout)
}

// IsInteractive 判断当前是否处于交互式终端。
func IsInteractive() bool {
	return IsTerminal(os.Stdin) && IsTerminal(os.Stdout)
}

// Printf 输出到终端。
func (t *Terminal) Printf(format string, args ...any) {
	fmt.Fprintf(t.out, format, args...)
}

// Println 输出��行。
func (t *Terminal) Println(a ...any) {
	fmt.Fprintln(t.out, a...)
}

// Line 读取一行并去除首尾空白。
// 空输入返回 ""(调用方决定是否重试)。
func (t *Terminal) Line(prompt string) (string, error) {
	t.Printf("%s", prompt)
	s, err := t.in.ReadString('\n')
	if err != nil {
		if errors.Is(err, io.EOF) && strings.TrimSpace(s) == "" {
			return "", io.EOF
		}
		if errors.Is(err, io.EOF) {
			return strings.TrimSpace(s), nil
		}
		return "", err
	}
	return strings.TrimSpace(s), nil
}

// Password 读取密码,输入不回显。
//
// Unix: 关闭 termios 的 ECHO 标志
// Windows: 关闭控制台回显(见 term_windows.go)
func (t *Terminal) Password(prompt string) (string, error) {
	t.Printf("%s", prompt)
	restore, err := disableEcho(t.ttyIn)
	if err != nil {
		// 没有可用终端(重定向等)→ 明文读取,总比卡住好
		s, rerr := t.in.ReadString('\n')
		t.Printf("\n")
		if rerr != nil && !errors.Is(rerr, io.EOF) {
			return "", rerr
		}
		return strings.TrimRight(s, "\r\n"), nil
	}
	defer restore()
	s, err := t.in.ReadString('\n')
	t.Printf("\n")
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimRight(s, "\r\n"), nil
}

// Confirm 询问 yes/no。
// defYes 为回车时的默认答案。
func (t *Terminal) Confirm(prompt string, defYes bool) (bool, error) {
	suffix := " [y/N] "
	if defYes {
		suffix = " [Y/n] "
	}
	for {
		s, err := t.Line(prompt + suffix)
		if err != nil {
			return false, err
		}
		switch strings.ToLower(s) {
		case "":
			return defYes, nil
		case "y", "yes", "是":
			return true, nil
		case "n", "no", "否":
			return false, nil
		default:
			t.Printf("  请输入 y 或 n\n")
		}
	}
}

// Logger 返回把日志写到终端的 slog 实例。
// 向导内部用它在认证失败时记录诊断信息。
func (t *Terminal) Logger() *slog.Logger {
	return slog.New(slog.NewTextHandler(t.out, &slog.HandlerOptions{Level: slog.LevelWarn}))
}
