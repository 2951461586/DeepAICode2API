package server

import (
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"deepaicode2api/internal/observe"
	"deepaicode2api/internal/respstate"
	"deepaicode2api/internal/store"
)

// TestOutcomeCountersReconcileWithStatsAndLogs 是不变量 1 的机器证明：
// 同一次写入点产生的 /metrics outcome 计数、Store.Stats、请求日志三处必须逐项相等。
func TestOutcomeCountersReconcileWithStatsAndLogs(t *testing.T) {
	var mode atomic.Int32 // 0=ok 1=bad400 2=500
	u := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch mode.Load() {
		case 1:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"code":"bad_param","message":"bad param"}}`)
		case 2:
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"error":{"code":"upstream_broken","message":"boom"}}`)
		default:
			_, _ = io.WriteString(w, okChatResponse)
		}
	})
	s, key := newTestServer(t, u)
	cap := store.MinContextBodyBytes
	s.Store.UpdateSettings(func(st *store.Settings) {
		st.ContextBodyBytes = cap
		st.BodyCapMode = store.BodyCapReject
	})
	respstate.SetBodyLimit(cap)
	t.Cleanup(func() { respstate.SetBodyLimit(0) })

	// 1) 200 ×2
	for i := 0; i < 2; i++ {
		if rec := do(t, s, http.MethodPost, "/v1/chat/completions", key, chatProbeBody); rec.Code != http.StatusOK {
			t.Fatalf("请求 %d 应 200，实际 %d: %s", i, rec.Code, rec.Body.String())
		}
	}
	// 2) 上游 400（原样回传）
	mode.Store(1)
	if rec := do(t, s, http.MethodPost, "/v1/chat/completions", key, chatProbeBody); rec.Code != http.StatusBadRequest {
		t.Fatalf("上游 400 应原样回传，实际 %d: %s", rec.Code, rec.Body.String())
	}
	// 3) 网关自己的 body-cap 400（不会打上游）
	big := `{"model":"glm-5.3-flash","messages":[{"role":"user","content":"` + strings.Repeat("x", cap+64) + `"}]}`
	if rec := do(t, s, http.MethodPost, "/v1/chat/completions", key, big); rec.Code != http.StatusBadRequest {
		t.Fatalf("超限请求应 400，实际 %d: %s", rec.Code, rec.Body.String())
	}
	// 4) 上游 500（重试后仍失败，原样回传）
	mode.Store(2)
	if rec := do(t, s, http.MethodPost, "/v1/chat/completions", key, chatProbeBody); rec.Code != http.StatusInternalServerError {
		t.Fatalf("上游 500 应回传 500，实际 %d: %s", rec.Code, rec.Body.String())
	}

	const wantTotal, wantFailed, wantOK = 5, 3, 2

	stats := s.Store.Stats()
	if stats.TotalRequests != wantTotal || stats.FailedRequests != wantFailed {
		t.Fatalf("stats = total %d / failed %d，期望 %d / %d", stats.TotalRequests, stats.FailedRequests, wantTotal, wantFailed)
	}
	out := s.metrics.Outcomes()
	if out.Total != wantTotal || out.Failed != wantFailed || out.ClientGone != 0 {
		t.Fatalf("metrics outcome = %+v，期望 total=%d failed=%d gone=0", out, wantTotal, wantFailed)
	}
	logs := s.Store.Logs(50)
	if len(logs) != wantTotal {
		t.Fatalf("日志条数 = %d，期望 %d", len(logs), wantTotal)
	}
	failed := 0
	for _, e := range logs {
		if store.OutcomeFailed(e) {
			failed++
		}
	}
	if failed != wantFailed || int64(failed) != stats.FailedRequests || int64(failed) != out.Failed {
		t.Fatalf("三处失败数不一致：日志 %d / stats %d / metrics %d", failed, stats.FailedRequests, out.Failed)
	}

	// Prometheus 导出必须反映同一组数（看板/告警按它取值）。
	var sb strings.Builder
	s.metrics.WritePrometheus(&sb, observe.PromExtra{})
	prom := sb.String()
	for _, want := range []string{
		`gateway_outcomes_total{class="ok"} 2`,
		`gateway_outcomes_total{class="failed"} 3`,
		`gateway_outcomes_total{class="client_gone"} 0`,
	} {
		if !strings.Contains(prom, want) {
			t.Errorf("/metrics 缺少 %q", want)
		}
	}
}
