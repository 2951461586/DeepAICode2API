package server

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"deepaicode2api/internal/deepai"
)

// canary 是「上游还跑得通吗」的唯一自动证据：它必须真的走完整链路
// （选号 → 签到 → 出口 → 车道 → 协议），并且结论要出现在 /healthz 上，
// 否则线上又回到「等用户报错」。
func TestCanarySuccessRecordsHealthy(t *testing.T) {
	u := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "theos") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"index":0,"message":{"role":"assistant","content":"OK"}}]}`))
	})
	s, _ := newTestServer(t, u)

	if err := s.Canary(context.Background()); err != nil {
		t.Fatalf("自检应通过: %v", err)
	}

	// 自检的请求形状：非流式 + 最小输出 + 免费模型（不消耗 Theos）。
	up := u.last(t)
	if up.Payload["stream"] != false {
		t.Fatalf("自检必须显式 stream=false: %#v", up.Payload)
	}
	if got, _ := up.Payload["max_tokens"].(float64); got != 8 {
		t.Fatalf("自检 max_tokens = %v，期望 8", up.Payload["max_tokens"])
	}
	if up.Payload["model"] != "glm-5.3-flash" {
		t.Fatalf("自检应选免费默认模型，实际 %v", up.Payload["model"])
	}

	body := decodeJSON[map[string]any](t, do(t, s, http.MethodGet, "/health", "", "").Body.Bytes())
	if body["canary_ok"] != true {
		t.Fatalf("canary_ok = %v，期望 true", body["canary_ok"])
	}
	if body["canary_error"] != "" {
		t.Fatalf("成功时不应有 canary_error: %v", body["canary_error"])
	}
	if body["canary_model"] != "glm-5.3-flash" {
		t.Fatalf("canary_model = %v", body["canary_model"])
	}
	if _, ok := body["canary_age_sec"]; !ok {
		t.Fatal("/health 缺少 canary_age_sec")
	}
}

func TestCanaryFailureSurfacesOnHealth(t *testing.T) {
	u := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "theos") {
			_, _ = w.Write([]byte(`{}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"This request cannot be accepted.","code":"shape"}}`))
	})
	s, _ := newTestServer(t, u)

	if err := s.Canary(context.Background()); err == nil {
		t.Fatal("上游 400 时自检应报错")
	}
	body := decodeJSON[map[string]any](t, do(t, s, http.MethodGet, "/health", "", "").Body.Bytes())
	if body["canary_ok"] != false {
		t.Fatalf("canary_ok = %v，期望 false", body["canary_ok"])
	}
	if msg, _ := body["canary_error"].(string); msg == "" {
		t.Fatal("失败时应带 canary_error 供排障")
	}
}

// 出口没通过预检时请求会退直连（本机直连撞 DNS 污染必超时）。这种失败不是
// 上游结论：自检必须跳过而不是记成 canary_ok=false，否则天天报假失败。
func TestCanarySkipsWhenExitUnprobed(t *testing.T) {
	u := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {})
	s, _ := newTestServer(t, u)
	// 直连目标指向没人监听的端口：模拟「直连穿不出去」。
	s.Up.Origin = "http://127.0.0.1:1"
	s.Store.UpdateAccounts(func(a *deepai.Account) bool {
		a.Proxy = "http://127.0.0.1:9"
		return true
	})

	if err := s.Canary(context.Background()); err != nil {
		t.Fatalf("出口预检未通过时自检应跳过，不该报错: %v", err)
	}
	_, _, _, msg := s.canarySnapshot()
	if !strings.HasPrefix(msg, "skipped: 出口预检未通过") {
		t.Fatalf("canary_error = %q，期望 skipped: 出口预检未通过…", msg)
	}
}

// /healthz 必须能直接看出「上游 Key 是否明文落盘」：README 要求首次部署
// 就开启加密，而之前这个事实只藏在启动日志里。
func TestHealthReportsSealingState(t *testing.T) {
	s, _ := newTestServer(t, nil)
	body := decodeJSON[map[string]any](t, do(t, s, http.MethodGet, "/health", "", "").Body.Bytes())
	if body["encrypted"] != false {
		t.Fatalf("未配置主密钥时 encrypted 应为 false，实际 %v", body["encrypted"])
	}
	if body["master_key_set"] != false {
		t.Fatalf("未配置主密钥时 master_key_set 应为 false，实际 %v", body["master_key_set"])
	}
}

// 概览与 /healthz 共用 statusPayload：两边同一字段必须给出同一个值。
func TestOverviewSharesStatusPayload(t *testing.T) {
	s, key := newTestServer(t, nil)
	health := decodeJSON[map[string]any](t, do(t, s, http.MethodGet, "/health", "", "").Body.Bytes())
	over := decodeJSON[map[string]any](t, do(t, s, http.MethodGet, "/admin/api/overview", key, "").Body.Bytes())
	for _, k := range []string{"accounts", "ready", "lane", "lane_compiled", "lane_drift", "encrypted", "canary_ok"} {
		if health[k] != over[k] {
			t.Fatalf("%s 在两处不一致: /health=%v overview=%v", k, health[k], over[k])
		}
	}
	// /health 是数量、overview 是列表，字段名沿用既有约定。
	if _, ok := over["models"].([]any); !ok {
		t.Fatalf("overview.models 应为列表，实际 %T", over["models"])
	}
	if _, ok := health["models"].(float64); !ok {
		t.Fatalf("health.models 应为数量，实际 %T", health["models"])
	}
}
