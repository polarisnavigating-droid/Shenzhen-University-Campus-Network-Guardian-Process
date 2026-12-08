package platform

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 动态轮转:写入时超限应立即切分,而不是等下次启动。
func TestRotatingWriterRotatesOnWrite(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "app.log")
	w, err := NewRotatingWriter(p, 100, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	// 写入超过阈值
	for i := 0; i < 10; i++ {
		if _, err := w.Write([]byte(strings.Repeat("X", 30))); err != nil {
			t.Fatal(err)
		}
	}
	// 应已产生备份
	if _, err := os.Stat(p + ".1"); err != nil {
		t.Errorf("应产生 .1 备份: %v", err)
	}
	// 当前文件不应超过阈值太多(单次写入量)
	if fi, err := os.Stat(p); err == nil && fi.Size() > 100 {
		t.Errorf("当前文件 %d 字节,超过阈值", fi.Size())
	}
}

func TestRotatingWriterNoRotateWhenDisabled(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "app.log")
	w, err := NewRotatingWriter(p, 0, 2) // 关闭轮转
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	for i := 0; i < 20; i++ {
		if _, err := w.Write([]byte(strings.Repeat("Y", 50))); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(p + ".1"); !os.IsNotExist(err) {
		t.Error("关闭轮转时不应产生备份")
	}
	if fi, err := os.Stat(p); err == nil && fi.Size() != 1000 {
		t.Errorf("文件大小 = %d, want 1000", fi.Size())
	}
}

// 轮转后内容不丢失:所有写入过的内容都能在某个文件里找到。
func TestRotatingWriterPreservesContent(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "app.log")
	w, err := NewRotatingWriter(p, 50, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	if _, err := w.Write([]byte("FIRST")); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(strings.Repeat("Z", 60))); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("SECOND")); err != nil {
		t.Fatal(err)
	}

	// 汇总所有文件的内容
	var all strings.Builder
	for _, f := range []string{p, p + ".1", p + ".2"} {
		if b, err := os.ReadFile(f); err == nil {
			all.Write(b)
		}
	}
	content := all.String()
	if !strings.Contains(content, "FIRST") {
		t.Error("首次写入的内容丢失了")
	}
	if !strings.Contains(content, "SECOND") {
		t.Error("最新写入的内容丢失了")
	}
	// 当前文件应含最新内容
	cur, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cur), "SECOND") {
		t.Errorf("当前文件应含最新内容,实际 %q", cur)
	}
}

// 保留份数:超过 keep 的备份应被清理。
func TestRotatingWriterKeepsNGenerations(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "app.log")
	w, err := NewRotatingWriter(p, 20, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	for i := 0; i < 20; i++ {
		if _, err := w.Write([]byte(strings.Repeat("Q", 30))); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(p + ".3"); !os.IsNotExist(err) {
		t.Error("超过 keep=2 的 .3 应被清理")
	}
}

// 关闭后写入应报错,而不是静默丢数据。
func TestRotatingWriterWriteAfterClose(t *testing.T) {
	dir := t.TempDir()
	w, err := NewRotatingWriter(filepath.Join(dir, "app.log"), 1000, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("x")); err == nil {
		t.Error("关闭后写入应报错")
	}
	// 重复关闭不应报错
	if err := w.Close(); err != nil {
		t.Errorf("重复关闭应无错: %v", err)
	}
}

// 并发写入不应崩溃或损坏文件(配合 -race 使用)。
func TestRotatingWriterConcurrent(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "app.log")
	w, err := NewRotatingWriter(p, 200, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	done := make(chan struct{})
	for i := 0; i < 4; i++ {
		go func() {
			defer func() { done <- struct{}{} }()
			for j := 0; j < 50; j++ {
				if _, err := w.Write([]byte("concurrent-write-payload")); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	for i := 0; i < 4; i++ {
		<-done
	}
	if _, err := os.Stat(p); err != nil {
		t.Errorf("并发写入后文件应存在: %v", err)
	}
}
