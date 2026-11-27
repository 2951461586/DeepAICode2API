package logx

import (
	"bytes"
	"encoding/json"
	"log"
	"strings"
	"testing"
)

func TestSetupAndStructuredHelpers(t *testing.T) {
	// 保存并恢复全局 logger 与标准库 log，避免干扰后续同进程测试。
	prevOutput := log.Writer()
	prevFlags := log.Flags()
	mu.RLock()
	prevLogger := logger
	mu.RUnlock()
	t.Cleanup(func() {
		mu.Lock()
		logger = prevLogger
		mu.Unlock()
		log.SetOutput(prevOutput)
		log.SetFlags(prevFlags)
	})

	var buf bytes.Buffer
	Setup(&buf)

	Info("hello info", "k", "v")
	Warn("hello warn", "n", 7)
	Error("hello err", "ok", false)
	log.Printf("legacy line %d", 42)

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("期望 4 行 JSONL，实际 %d 行：\n%s", len(lines), buf.String())
	}

	want := []struct {
		level string
		msg   string
		key   string
	}{
		{"INFO", "hello info", "k"},
		{"WARN", "hello warn", "n"},
		{"ERROR", "hello err", "ok"},
		{"INFO", "legacy line 42", ""},
	}
	for i, w := range want {
		var rec map[string]any
		if err := json.Unmarshal([]byte(lines[i]), &rec); err != nil {
			t.Fatalf("第 %d 行不是合法 JSON (%q): %v", i, lines[i], err)
		}
		if rec["level"] != w.level {
			t.Errorf("第 %d 行 level = %v，期望 %s", i, rec["level"], w.level)
		}
		if rec["msg"] != w.msg {
			t.Errorf("第 %d 行 msg = %v，期望 %q", i, rec["msg"], w.msg)
		}
		if w.key != "" {
			if _, ok := rec[w.key]; !ok {
				t.Errorf("第 %d 行缺少字段 %q: %v", i, w.key, rec)
			}
		}
	}
}

func TestLineWriterMultiLineAndFallback(t *testing.T) {
	// 多行写入会拆分成多条独立 JSONL，并跳过纯空行。
	var buf bytes.Buffer
	prevOutput := log.Writer()
	prevFlags := log.Flags()
	mu.RLock()
	prevLogger := logger
	mu.RUnlock()
	t.Cleanup(func() {
		mu.Lock()
		logger = prevLogger
		mu.Unlock()
		log.SetOutput(prevOutput)
		log.SetFlags(prevFlags)
	})

	Setup(&buf)
	lw := &lineWriter{logger: get(), fallback: &buf}
	n, err := lw.Write([]byte("\r\n"))
	if err != nil || n != 2 {
		t.Fatalf("空行 Write = (%d, %v)", n, err)
	}
	if buf.Len() != 0 {
		t.Fatalf("纯空行不应产出日志，实际 %q", buf.String())
	}

	raw := []byte("first\n\nsecond\r\n")
	n, err = lw.Write(raw)
	if err != nil || n != len(raw) {
		t.Fatalf("多行 Write = (%d, %v)", n, err)
	}
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("多行写入期望 2 条 JSONL，实际 %d 条：\n%s", len(lines), buf.String())
	}

	// logger 为 nil 时退回 fallback 原始写入。
	var fb bytes.Buffer
	lwNil := &lineWriter{logger: nil, fallback: &fb}
	if _, err := lwNil.Write([]byte("raw")); err != nil {
		t.Fatalf("fallback Write: %v", err)
	}
	if fb.String() != "raw" {
		t.Fatalf("fallback 输出 = %q，期望 raw", fb.String())
	}
}

func TestGetFallbackBeforeSetup(t *testing.T) {
	mu.Lock()
	prev := logger
	logger = nil
	mu.Unlock()
	t.Cleanup(func() {
		mu.Lock()
		logger = prev
		mu.Unlock()
	})
	if get() == nil {
		t.Fatal("未初始化时 get() 应回落到 slog.Default() 而非 nil")
	}
}
