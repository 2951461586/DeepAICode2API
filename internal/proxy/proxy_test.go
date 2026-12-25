package proxy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseProxyList(t *testing.T) {
	raw := "http://a:1\n#c\nhttp://b:2, http://a:1; http://c:3\n"
	got := ParseProxyList(raw)
	want := []string{"http://a:1", "http://b:2", "http://c:3"}
	if len(got) != len(want) {
		t.Fatalf("ParseProxyList 长度 = %d, want %d (%v)", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestNewProxyPoolRejectsBadScheme(t *testing.T) {
	if _, err := NewProxyPool("ftp://a:1"); err == nil {
		t.Fatal("不支持的协议应报错")
	}
	if _, err := NewProxyPool("http://a:1"); err != nil {
		t.Fatalf("合法代理被拒: %v", err)
	}
	if p, err := NewProxyPool(""); err != nil || p != nil {
		t.Fatalf("空配置应返回 (nil, nil)，实际 (%v, %v)", p, err)
	}
}

func TestProxyPoolNextRoundRobin(t *testing.T) {
	p, err := NewProxyPool("http://a:1,http://b:2")
	if err != nil {
		t.Fatal(err)
	}
	first := p.Next()
	second := p.Next()
	third := p.Next()
	if first == second {
		t.Fatalf("轮询应换出口，实际两次都是 %q", first)
	}
	if third != first {
		t.Fatalf("两出口应回到第一个，实际 %q vs %q", third, first)
	}
	var nilPool *ProxyPool
	if got := nilPool.Next(); got != "" {
		t.Fatalf("nil 池应返回空串，实际 %q", got)
	}
	if nilPool.Len() != 0 {
		t.Fatal("nil 池长度应为 0")
	}
}

func TestProxyLabelHidesCredentials(t *testing.T) {
	if got := ProxyLabel("http://user:pass@eu.example:10001"); got != "eu.example:10001" {
		t.Fatalf("ProxyLabel = %q", got)
	}
	if got := ProxyLabel(""); got != "-" {
		t.Fatalf("空代理标签 = %q", got)
	}
	if got := ProxyLabel("not a url"); got != "invalid" {
		t.Fatalf("非法代理标签 = %q", got)
	}
}

func TestReadProxyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "proxies.txt")
	if err := os.WriteFile(path, []byte("http://a:1\nhttp://b:2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	raw, err := ReadProxyFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(ParseProxyList(raw)); got != 2 {
		t.Fatalf("文件代理数 = %d, want 2", got)
	}
}

// TestParseProxyListCommentsWithSpaces 固化 2026-11-22 线上踩到的坑：
// 注释行里有空格 / 逗号 / 中文括号时，不能被拆成残片当成代理串。
func TestParseProxyListCommentsWithSpaces(t *testing.T) {
	raw := `#added-20261122-1218 bringyour bundle 5（6 条，追加后无需重启）
https://a.example.com:7161
#blocked-20261119-1900 deepai-403-exitip https://dead.example.com:7131
https://b.example.com:7155
	# 缩进的注释也要跳过
https://a.example.com:7161
`
	got := ParseProxyList(raw)
	want := []string{"https://a.example.com:7161", "https://b.example.com:7155"}
	if len(got) != len(want) {
		t.Fatalf("解析出 %d 条（%v），期望 %d 条", len(got), got, len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("第 %d 条 = %q，期望 %q", i, got[i], want[i])
		}
	}
	if _, err := NewProxyPool(raw); err != nil {
		t.Fatalf("带空格注释的池不应报错: %v", err)
	}
}

// TestParseProxyListInlineSeparators 固化「同一行用逗号 / 分号 / 空格分隔多个代理」
// 仍然可用（这是 ParseProxyList 最初支持的形式，别被注释修复改坏）。
func TestParseProxyListInlineSeparators(t *testing.T) {
	got := ParseProxyList("http://a:1,http://b:2;http://c:3 http://d:4")
	if len(got) != 4 {
		t.Fatalf("解析出 %d 条（%v），期望 4 条", len(got), got)
	}
}

// TestEgressKeyNormalizesAcrossForms 固化跨系统对账键：账号里的完整 URL（带凭据 /
// 不同 scheme / 大小写）与池文件里的 host:port 必须归一成同一个键，否则网关探到的
// 坏出口与 pool-heal 要替换的条目对不上号（2026-12-25 Oxylabs 过期）。
func TestEgressKeyNormalizesAcrossForms(t *testing.T) {
	cases := map[string]string{
		"socks5://user:pass@204.143.92.30:5599": "204.143.92.30:5599",
		"204.143.92.30:5599":                    "204.143.92.30:5599",
		"HTTPS://u:p@Host-A:7119/":              "host-a:7119",
		"http://isp.oxylabs.io:8001":            "isp.oxylabs.io:8001",
		"isp.oxylabs.io:8001":                   "isp.oxylabs.io:8001",
		"  http://u:p@1.2.3.4:1  ":              "1.2.3.4:1",
		"":                                      "",
	}
	for in, want := range cases {
		if got := EgressKey(in); got != want {
			t.Fatalf("EgressKey(%q) = %q，期望 %q", in, got, want)
		}
	}
	// 键里绝不能带凭据。
	if k := EgressKey("socks5://khyFt1KlUOYJ:pBVo5gCi43wc@198.65.8.40:6997"); strings.Contains(k, "pBVo5gCi43wc") {
		t.Fatalf("EgressKey 泄露了凭据: %q", k)
	}
}

// TestProxyPoolEntriesIsCopy 保证 Entries 不能反向改动池内条目。
func TestProxyPoolEntriesIsCopy(t *testing.T) {
	p, err := NewProxyPool("http://a:1,http://b:2")
	if err != nil {
		t.Fatalf("NewProxyPool: %v", err)
	}
	ents := p.Entries()
	if len(ents) != 2 {
		t.Fatalf("Entries = %v，期望 2 条", ents)
	}
	ents[0] = "tampered"
	if got := p.Entries()[0]; got != "http://a:1" {
		t.Fatalf("Entries 不是副本：池内条目被改成了 %q", got)
	}
	var nilPool *ProxyPool
	if nilPool.Entries() != nil {
		t.Fatal("nil 池的 Entries 应为 nil")
	}
}
