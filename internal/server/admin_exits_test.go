package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"deepaicode2api/internal/deepai"
)

// exitView 对应 /admin/api/exits 下发的单条出口快照。
type exitView struct {
	Proxy  string `json:"proxy"`
	OK     bool   `json:"ok"`
	Err    string `json:"err"`
	AgeSec int64  `json:"age_sec"`
}

// exitsOf 解出 exits 响应（GET 与 POST 同形）。
func exitsOf(t *testing.T, raw []byte) ([]exitView, int) {
	t.Helper()
	var out struct {
		Exits  []exitView `json:"exits"`
		Failed int        `json:"failed"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("不是一个合法的 exits 响应: %v\n%s", err, raw)
	}
	return out.Exits, out.Failed
}

// TestAdminExitsReportsFailedExit 固化 2026-12-25 Oxylabs 过期事故的判活盲区：
// 出口预检失败（CONNECT 407）必须作为一等事实可查询，且带上原因；
// 凭据（user:pass@）绝不能进响应。
func TestAdminExitsReportsFailedExit(t *testing.T) {
	s, _ := newTestServer(t, nil)
	const proxyURL = "socks5://khyFt1KlUOYJ:pBVo5gCi43wc@198.65.8.40:6997"
	if !s.Store.UpdateAccount("acc-1", func(a *deepai.Account) { a.Proxy = proxyURL }) {
		t.Fatal("设置代理失败")
	}
	s.probeExitFn = func(context.Context, string) error {
		return errors.New("proxy: CONNECT 被拒（HTTP/1.1 407 Unauthorized）")
	}

	rec := postAdmin(t, s, "/admin/api/exits", `{"action":"probe"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /admin/api/exits = %d：%s", rec.Code, rec.Body.String())
	}
	exits, failed := exitsOf(t, rec.Body.Bytes())
	if len(exits) != 1 || failed != 1 {
		t.Fatalf("exits=%+v failed=%d，期望 1 条失败出口", exits, failed)
	}
	e := exits[0]
	if e.Proxy != "198.65.8.40:6997" {
		t.Fatalf("出口键 = %q，期望归一化的 host:port", e.Proxy)
	}
	if e.OK || !strings.Contains(e.Err, "407") {
		t.Fatalf("结论应为失败且带原因，实际 %+v", e)
	}
	if strings.Contains(rec.Body.String(), "pBVo5gCi43wc") {
		t.Fatalf("响应泄露了出口凭据: %s", rec.Body.String())
	}

	// GET 读同一份事实（不再重探）。
	var probes atomic.Int64
	s.probeExitFn = func(context.Context, string) error { probes.Add(1); return nil }
	rec = do(t, s, http.MethodGet, "/admin/api/exits", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /admin/api/exits = %d", rec.Code)
	}
	exits, failed = exitsOf(t, rec.Body.Bytes())
	if len(exits) != 1 || exits[0].OK || failed != 1 {
		t.Fatalf("GET 应返回同一份结论，实际 %+v failed=%d", exits, failed)
	}
	if probes.Load() != 0 {
		t.Fatalf("GET 不应触发重探，实际 %d 次", probes.Load())
	}

	// 状态页要能看见：exits_failed > 0 就是「有账号在沿用全局出口」。
	h := do(t, s, http.MethodGet, "/healthz", "", "")
	health := decodeJSON[map[string]any](t, h.Body.Bytes())
	if health["exits_failed"] != float64(1) {
		t.Fatalf("/healthz exits_failed = %v，期望 1", health["exits_failed"])
	}
}

// TestAdminExitsProbeBypassesTTL 固化「强制重探」：缓存里刚记了通过（10 分钟内），
// 运维改完出口 / 换凭据后必须立刻拿到新结论，不能被 TTL 挡住。
func TestAdminExitsProbeBypassesTTL(t *testing.T) {
	s, _ := newTestServer(t, nil)
	const proxyURL = "http://exit-a:7119"
	if !s.Store.UpdateAccount("acc-1", func(a *deepai.Account) { a.Proxy = proxyURL }) {
		t.Fatal("设置代理失败")
	}
	s.proxyProbe.record(proxyURL, true, nil) // 缓存里是通过

	s.probeExitFn = func(context.Context, string) error {
		return errors.New("proxy: CONNECT 被拒（HTTP/1.1 407 Unauthorized）")
	}
	rec := postAdmin(t, s, "/admin/api/exits", `{"action":"probe","proxy":"exit-a:7119"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST probe = %d：%s", rec.Code, rec.Body.String())
	}
	exits, failed := exitsOf(t, rec.Body.Bytes())
	if len(exits) != 1 || exits[0].OK || failed != 1 {
		t.Fatalf("强制重探应绕过 TTL 落新结论，实际 %+v", exits)
	}

	// 再修好 → 再强制重探 → 立刻回到可用。
	s.probeExitFn = func(context.Context, string) error { return nil }
	rec = postAdmin(t, s, "/admin/api/exits", `{"action":"probe","proxy":"EXIT-A:7119"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST probe（修好后）= %d：%s", rec.Code, rec.Body.String())
	}
	exits, failed = exitsOf(t, rec.Body.Bytes())
	if len(exits) != 1 || !exits[0].OK || failed != 0 {
		t.Fatalf("修好的出口应立刻转活，实际 %+v failed=%d", exits, failed)
	}
	if !s.useAccountExit(s.Store.Account("acc-1")) {
		t.Fatal("重探通过后，账号应恢复走专属出口")
	}
}

// TestAdminExitsRejectsUnknownProxy 守住信任边界：只允许探「已知出口」
// （账号在用 / 已探测 / 代理池里），否则管理口令就成了内网探测器。
func TestAdminExitsRejectsUnknownProxy(t *testing.T) {
	s, _ := newTestServer(t, nil)
	var probes atomic.Int64
	s.probeExitFn = func(context.Context, string) error { probes.Add(1); return nil }

	rec := postAdmin(t, s, "/admin/api/exits", `{"action":"probe","proxy":"169.254.169.254:80"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("未知出口 = %d，期望 400：%s", rec.Code, rec.Body.String())
	}
	if probes.Load() != 0 {
		t.Fatalf("未知出口不该被探，实际探了 %d 次", probes.Load())
	}
	if !strings.Contains(rec.Body.String(), "未知出口") {
		t.Fatalf("错误文案应说明拒绝原因: %s", rec.Body.String())
	}
}

// TestAdminExitsProbeAllKnownCoversPoolAndAccounts：不传 proxy 时探全部已知出口——
// 池文件里还没分给账号的出口也要算（否则新建候选 / 无主死出口永远探不到）。
func TestAdminExitsProbeAllKnownCoversPoolAndAccounts(t *testing.T) {
	t.Setenv("PROXY_POOL", "http://pool-a:8001,http://pool-b:8002")
	t.Setenv("PROXY_POOL_FILE", "")
	s, _ := newTestServer(t, nil)
	if !s.Store.UpdateAccount("acc-1", func(a *deepai.Account) { a.Proxy = "socks5://u:p@acct-exit:5599" }) {
		t.Fatal("设置代理失败")
	}
	var probes atomic.Int64
	s.probeExitFn = func(context.Context, string) error { probes.Add(1); return nil }

	rec := postAdmin(t, s, "/admin/api/exits", `{"action":"probe"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST probe all = %d：%s", rec.Code, rec.Body.String())
	}
	exits, failed := exitsOf(t, rec.Body.Bytes())
	if failed != 0 || len(exits) != 3 || probes.Load() != 3 {
		t.Fatalf("应探到 3 条已知出口（账号 1 + 池 2），实际 exits=%+v probes=%d", exits, probes.Load())
	}
	got := map[string]bool{}
	for _, e := range exits {
		got[e.Proxy] = e.OK
	}
	for _, want := range []string{"acct-exit:5599", "pool-a:8001", "pool-b:8002"} {
		if !got[want] {
			t.Fatalf("缺出口 %s：%+v", want, exits)
		}
	}
	if strings.Contains(rec.Body.String(), "u:p@") {
		t.Fatalf("响应泄露了凭据: %s", rec.Body.String())
	}
}

// TestAdminExitsMethodAndAction：GET / POST 以外的方法与未知 action 必须明确报错。
func TestAdminExitsMethodAndAction(t *testing.T) {
	s, _ := newTestServer(t, nil)
	if rec := do(t, s, http.MethodPut, "/admin/api/exits", "", "{}"); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("PUT = %d，期望 405", rec.Code)
	}
	if rec := postAdmin(t, s, "/admin/api/exits", `{"action":"nuke"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("未知 action = %d，期望 400", rec.Code)
	}
	if rec := postAdmin(t, s, "/admin/api/exits", `{`); rec.Code != http.StatusBadRequest {
		t.Fatalf("坏 JSON = %d，期望 400", rec.Code)
	}
	if rec := do(t, s, http.MethodGet, "/admin/api/exits", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("空库 GET = %d，期望 200（空列表而不是报错）", rec.Code)
	}
}

// TestCheckinResultCarriesExitState：checkin 成功 ≠ 走了专属出口。响应必须带上
// 网关自己的预检结论，让调用方一眼看出「账号 200 是因为兜底到了全局出口」。
func TestCheckinResultCarriesExitState(t *testing.T) {
	u := newUpstream(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"enabled":true,"balance":"1.00"}`)
	})
	s, _ := newTestServer(t, u)
	const proxyURL = "http://exit-dead:8001"
	if !s.Store.UpdateAccount("acc-1", func(a *deepai.Account) { a.Proxy = proxyURL }) {
		t.Fatal("设置代理失败")
	}
	s.proxyProbe.record(proxyURL, false, errors.New("proxy: CONNECT 被拒（HTTP/1.1 407 Unauthorized）"))

	rec := postAdmin(t, s, "/admin/api/checkin", `{"id":"acc-1"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("checkin = %d：%s", rec.Code, rec.Body.String())
	}
	out := decodeJSON[map[string]any](t, rec.Body.Bytes())
	results, _ := out["results"].([]any)
	if len(results) != 1 {
		t.Fatalf("results 条数 = %d，期望 1", len(results))
	}
	item, _ := results[0].(map[string]any)
	if item["ok"] != true {
		t.Fatalf("前置条件：账号经全局兜底应能探通，实际 %+v", item)
	}
	exit, _ := item["exit"].(map[string]any)
	if exit == nil {
		t.Fatalf("checkin 结果缺 exit 字段: %+v", item)
	}
	if exit["ok"] != false || !strings.Contains(exit["err"].(string), "407") {
		t.Fatalf("exit 字段应带出预检失败与原因，实际 %+v", exit)
	}
	if exit["proxy"] != "exit-dead:8001" {
		t.Fatalf("exit.proxy = %v，期望归一化 host:port", exit["proxy"])
	}
}
