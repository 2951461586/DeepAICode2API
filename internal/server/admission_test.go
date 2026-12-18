package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"deepaicode2api/internal/deepai"
)

// 槽位全满时先短暂排队，而不是立刻 429（docs/performance.md §14：
// 14 号 / 28 并发时只有 48~70% 成功，根因之一就是秒拒）。
func TestAllBusyQueuesInsteadOfRejecting(t *testing.T) {
	u := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, okChatResponse)
	})
	s, key := newTestServer(t, u)
	s.admissionWait = 2 * time.Second

	// 占满唯一账号的全部在途槽位。
	if !s.Pool.Acquire("acc-1") || !s.Pool.Acquire("acc-1") {
		t.Fatal("预占槽位失败")
	}
	go func() {
		time.Sleep(150 * time.Millisecond)
		s.Pool.Release("acc-1")
	}()

	begin := time.Now()
	rec := do(t, s, http.MethodPost, "/v1/chat/completions", key, chatProbeBody)
	elapsed := time.Since(begin)
	if rec.Code != http.StatusOK {
		t.Fatalf("排到空槽后应成功，实际 %d: %s", rec.Code, rec.Body.String())
	}
	if elapsed < 100*time.Millisecond {
		t.Fatalf("应在排队，不能“恰好”立刻成功（耗时 %v）", elapsed)
	}
}

// 排队有上限：一直没空槽就回 429（可重试背压），不能把调用方挂死。
func TestAllBusyRejectsAfterAdmissionWait(t *testing.T) {
	u := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, okChatResponse)
	})
	s, key := newTestServer(t, u)
	s.admissionWait = 120 * time.Millisecond
	if !s.Pool.Acquire("acc-1") || !s.Pool.Acquire("acc-1") {
		t.Fatal("预占槽位失败")
	}

	begin := time.Now()
	rec := do(t, s, http.MethodPost, "/v1/chat/completions", key, chatProbeBody)
	elapsed := time.Since(begin)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("应回 429，实际 %d: %s", rec.Code, rec.Body.String())
	}
	if elapsed > 2*time.Second {
		t.Fatalf("排队必须有上限，实际 %v", elapsed)
	}
}

// TestStickyAccountSessionBusyRetriesSameAccount 固化「粘性号 409 时先等再同号重试」：
// 不能立刻换号把前缀缓存丢掉（线上切号后缓存命中 71% → 45%）。
func TestStickyAccountSessionBusyRetriesSameAccount(t *testing.T) {
	var calls atomic.Int32
	u := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"error":{"code":"session_busy"}}`)
			return
		}
		_, _ = io.WriteString(w, okChatResponse)
	})
	s, key := newTestServer(t, u)
	if !s.Store.UpsertAccount(&deepai.Account{ID: "acc-2", Name: "other", APIKey: "other-key", Enabled: true, Status: "ok"}) {
		t.Fatal("写入第二个账号失败")
	}
	s.Pool.BindSticky("sess-sticky", "acc-1")

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(chatProbeBody))
	req.RemoteAddr = "127.0.0.1:34567"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("X-Session-Affinity", "sess-sticky")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("应成功，实际 %d: %s", rec.Code, rec.Body.String())
	}
	if len(u.requests) != 2 {
		t.Fatalf("应同号重试两次，实际上游收到 %d 次请求", len(u.requests))
	}
	for i, r := range u.requests {
		if got := r.Header.Get("Api-Key"); got != "upstream-key" {
			t.Fatalf("第 %d 次应打粘性号 acc-1（upstream-key），实际 %q", i+1, got)
		}
	}
}
