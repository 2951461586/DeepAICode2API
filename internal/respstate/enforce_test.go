package respstate

import (
	"strings"
	"testing"
)

// 測試用的固定上限：把 catalogContextCap 等同數直接當 limit 用。
func TestEnforceLimits_UnderBudget(t *testing.T) {
	t.Setenv("DEEPAI2API_CONTEXT_BODY_BYTES", "0") // 關位元組閘
	t.Setenv("DEEPAI2API_EFFECTIVE_CONTEXT_WINDOW", "10000")
	items := []any{
		map[string]any{"role": "user", "content": "hello"},
	}
	out, oc, msg := EnforceLimits(items, "any", 320000, "", nil, 0, true)
	if oc != EnforceOK || msg != "" {
		t.Fatalf("expected OK, got outcome=%v msg=%q", oc, msg)
	}
	if len(out) != 1 {
		t.Fatalf("expected items unchanged, got %d", len(out))
	}
}

func TestEnforceLimits_OverBudget_Strict(t *testing.T) {
	t.Setenv("DEEPAI2API_CONTEXT_BODY_BYTES", "0")
	t.Setenv("DEEPAI2API_EFFECTIVE_CONTEXT_WINDOW", "10")
	// 每個非 ASCII 字 ≈ 1 token；一條很長的中文 user 訊息就能超限。
	big := strings.Repeat("中", 500)
	items := []any{
		map[string]any{"role": "user", "content": big},
	}
	out, oc, msg := EnforceLimits(items, "any", 320000, "", nil, 0, false)
	if oc != EnforceTooLong {
		t.Fatalf("expected TooLong, got %v (msg=%q)", oc, msg)
	}
	if len(out) != len(items) {
		t.Fatalf("strict mode should not mutate items")
	}
	if !strings.Contains(msg, "contextWindow") {
		t.Fatalf("expected context window message, got %q", msg)
	}
}

func TestEnforceLimits_OverBudget_AutoTruncates(t *testing.T) {
	t.Setenv("DEEPAI2API_CONTEXT_BODY_BYTES", "0")
	t.Setenv("DEEPAI2API_EFFECTIVE_CONTEXT_WINDOW", "200")
	// 5 條大訊息：頭兩條保留，中間被砍，尾巴保留。
	mk := func(c string) map[string]any {
		return map[string]any{"role": "user", "content": c}
	}
	items := []any{
		mk("first"),
		mk(strings.Repeat("a", 400)),
		mk(strings.Repeat("b", 400)),
		mk(strings.Repeat("c", 400)),
		mk("last"),
	}
	out, oc, msg := EnforceLimits(items, "any", 320000, "", nil, 0, true)
	if oc != EnforceOK {
		t.Fatalf("expected OK after truncation, got %v (msg=%q)", oc, msg)
	}
	// 開頭第一條 + marker + 最新可容納尾段
	if len(out) >= len(items) {
		t.Fatalf("expected truncation to shrink items: in=%d out=%d", len(items), len(out))
	}
	// 第一條應保留
	first, _ := out[0].(map[string]any)
	if first["content"] != "first" {
		t.Fatalf("expected first item preserved, got %v", first["content"])
	}
	// 中間應有 marker（content 含「已由網關自動省略」）
	foundMarker := false
	for _, it := range out {
		m, _ := it.(map[string]any)
		if s, _ := m["content"].(string); strings.Contains(s, "省略") {
			foundMarker = true
			break
		}
	}
	if !foundMarker {
		t.Fatalf("expected truncation marker inserted, out=%v", out)
	}
}

func TestEnforceLimits_BodyByteCap(t *testing.T) {
	// 位元組閘：token 閘關掉時也要生效。
	t.Setenv("DEEPAI2API_EFFECTIVE_CONTEXT_WINDOW", "0")
	t.Setenv("DEEPAI2API_CONTEXT_BODY_BYTES", "500")
	big := strings.Repeat("x", 2000)
	items := []any{
		map[string]any{"role": "user", "content": "keep"},
		map[string]any{"role": "user", "content": big},
		map[string]any{"role": "user", "content": "tail"},
	}
	out, oc, msg := EnforceLimits(items, "any", 320000, "", nil, 0, true)
	if oc != EnforceOK {
		t.Fatalf("expected OK, got %v msg=%q", oc, msg)
	}
	// 總位元組應降到 ≤ 500
	total := 0
	for _, it := range out {
		total += ItemApproxBytes(it)
	}
	if total > 500 {
		t.Fatalf("expected totalBytes ≤ 500, got %d (out=%v)", total, out)
	}
	// big 應被裁掉（2000 字元塞不進 500 bytes）
	for _, it := range out {
		m, _ := it.(map[string]any)
		if s, _ := m["content"].(string); strings.Contains(s, "xxxxxx") {
			t.Fatalf("expected big item dropped, out=%v", out)
		}
	}
}

func TestEnforceLimits_ReserveForOutput(t *testing.T) {
	// reserve > 0 時窗口預扣；剛好壓線的輸入也會觸發裁切。
	t.Setenv("DEEPAI2API_CONTEXT_BODY_BYTES", "0")
	t.Setenv("DEEPAI2API_EFFECTIVE_CONTEXT_WINDOW", "50")
	items := []any{
		map[string]any{"role": "user", "content": strings.Repeat("中", 40)},
	}
	// 40 token + reserve 20 > 50：超限，要裁。但這是最後一條 user，
	// truncate 會保留最新一條 → 仍超限 → TooLong。
	_, oc, _ := EnforceLimits(items, "any", 320000, "", nil, 20, true)
	if oc != EnforceTooLong {
		t.Fatalf("expected TooLong when reserve pushes over and only one item, got %v", oc)
	}
}
