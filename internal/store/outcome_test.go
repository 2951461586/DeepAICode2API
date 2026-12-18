package store

import "testing"

// TestOutcomeFailed 锁死「失败」的唯一口径：499 不算失败，其余 4xx/5xx 或带 Err 都算。
func TestOutcomeFailed(t *testing.T) {
	cases := []struct {
		name string
		e    LogEntry
		want bool
	}{
		{"200 无错误", LogEntry{Status: 200}, false},
		{"200 但带错误（透传坏 JSON）", LogEntry{Status: 200, Err: "上游响应不是合法 JSON"}, true},
		{"400", LogEntry{Status: 400}, true},
		{"502", LogEntry{Status: 502}, true},
		{"499 客户端断开", LogEntry{Status: StatusClientGone}, false},
	}
	for _, c := range cases {
		if got := OutcomeFailed(c.e); got != c.want {
			t.Errorf("%s: OutcomeFailed = %v，期望 %v", c.name, got, c.want)
		}
	}
}
