package server

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"deepaicode2api/internal/deepai"
	"deepaicode2api/internal/store"
)

// TestQuotaExhaustedAccountsUsingLivePoolData 用线上池两个负额度账号的真实数据
// （pwvjkhiq1hwz / zupxzenogljb）验证 PR #17：
//   - 两者负余额 + QuotaUntil（theos_exhausted）未到期时，付费模型必须避开（不打上游）；
//   - 免费模型不受影响，仍能落到它们上并成功（此前会在本地 502「全部账号均不可用」）。
func TestQuotaExhaustedAccountsUsingLivePoolData(t *testing.T) {
	var calls int
	u := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/chat/completions") {
			calls++
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(okChatResponse))
	})

	st, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	refresh := time.Now().Add(6 * time.Hour).UTC().Format(time.RFC3339)
	quotaUntil := time.Now().Add(time.Hour).Unix()
	live := []struct {
		id, name, key, balance string
	}{
		{"c142913a50f12af3", "pwvjkhiq1hwz", "live-key-1", "-0.04773"},
		{"f4c3e26c8cc7ab1b", "zupxzenogljb", "live-key-2", "-15.81422"},
	}
	for _, a := range live {
		st.UpsertAccount(&deepai.Account{
			ID: a.id, Name: a.name, APIKey: a.key, Enabled: true, Status: "ok",
			QuotaUntil: quotaUntil,
			Theos: &deepai.Allowance{
				Enabled: true, Balance: a.balance, RefreshAt: refresh,
				CheckedAt: time.Now().Unix(), // 避免触发后台异步配额复探干扰计数
			},
		})
	}
	if err := st.Save(); err != nil {
		t.Fatalf("保存状态: %v", err)
	}
	key := st.AddKey("test", "").Key
	s := New(st)
	s.Up.Origin = u.srv.URL
	s.Store.SetModels(fixtureModels(), "free-chat") // free-chat 免费 / paid-chat 付费

	// 1) 付费模型：两个负余额 + QuotaUntil 账号都应被避开，压根不打上游。
	rec := do(t, s, http.MethodPost, "/v1/chat/completions", key,
		`{"model":"paid-chat","messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code == http.StatusOK {
		t.Fatalf("付费模型不应选中负余额/theos_exhausted 账号，实际 200: %s", rec.Body.String())
	}
	if calls != 0 {
		t.Fatalf("付费模型不应打上游，实际调用 %d 次", calls)
	}

	// 2) 免费模型：兜底档应仍能选中这两个账号并成功（PR #17 的核心）。
	rec = do(t, s, http.MethodPost, "/v1/chat/completions", key,
		`{"model":"free-chat","messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("免费模型应能落到 theos_exhausted 账号并成功，实际 %d: %s", rec.Code, rec.Body.String())
	}
	if calls != 1 {
		t.Fatalf("免费模型应打上游 1 次，实际 %d", calls)
	}
}
