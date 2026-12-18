package server

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"deepaicode2api/internal/deepai"
)

func TestModelAvailTwoFailsThenUnavailable(t *testing.T) {
	var m modelAvail
	now := time.Now()
	m.noteFail("m1", now, "Model 'm1' is not available on this endpoint.")
	if m.unavailableAt("m1", now) {
		t.Fatal("单次失败不应标记不可用（避免把偶发抖动当事实）")
	}
	if !m.unavailableAt("m1", now.Add(time.Minute)) {
		// 第二次失败进入窗口
		m.noteFail("m1", now.Add(time.Minute), "again")
		if !m.unavailableAt("m1", now.Add(time.Minute)) {
			t.Fatal("窗口内第二次失败应标记为不可用")
		}
	}
	if !m.unavailableAt("m1", now.Add(time.Minute+modelUnavailTTL-time.Second)) {
		t.Fatal("TTL 内应保持不可用")
	}
	if m.unavailableAt("m1", now.Add(time.Minute+modelUnavailTTL+time.Second)) {
		t.Fatal("TTL 过期后应自动恢复")
	}
	m.noteOK("m1")
	if m.unavailableAt("m1", time.Now()) {
		t.Fatal("成功一次应立刻清除不可用")
	}
}

// TestModelNotFoundDegradesDefault 固化「上游目录是承诺、可用性是事实」：
// 默认模型连续 model_not_found 后，defaultModelID/healthz 自动退到可用的免费模型。
func TestModelNotFoundDegradesDefault(t *testing.T) {
	u := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"code":"model_not_found","message":"Model 'm1' is not available on this endpoint."}}`)
	})
	s, key := newTestServer(t, u)
	s.Store.SetModels([]deepai.Model{
		{ID: "m1", Name: "M1", Input: []string{"text"}, TheosPerRequest: "0"},
		{ID: "m2", Name: "M2", Input: []string{"text"}, TheosPerRequest: "0"},
	}, "m1")

	body := `{"model":"m1","messages":[{"role":"user","content":"hi"}]}`
	for i := 0; i < 2; i++ {
		if rec := do(t, s, http.MethodPost, "/v1/chat/completions", key, body); rec.Code != http.StatusBadRequest {
			t.Fatalf("第 %d 次应回传上游 400，实际 %d: %s", i, rec.Code, rec.Body.String())
		}
	}

	if got := s.defaultModelID(); got != "m2" {
		t.Fatalf("默认模型不可用后应降到 m2，实际 %q", got)
	}
	var hz struct {
		Default     string   `json:"default_model"`
		Unavailable []string `json:"models_unavailable"`
	}
	if err := json.Unmarshal(do(t, s, http.MethodGet, "/healthz", "", "").Body.Bytes(), &hz); err != nil {
		t.Fatalf("healthz 解析失败: %v", err)
	}
	if hz.Default != "m2" {
		t.Fatalf("healthz.default_model = %q，期望 m2", hz.Default)
	}
	if len(hz.Unavailable) != 1 || hz.Unavailable[0] != "m1" {
		t.Fatalf("healthz.models_unavailable = %v，期望 [m1]", hz.Unavailable)
	}
}
