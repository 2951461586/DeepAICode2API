package server

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"deepaicode2api/internal/deepai"
)

// TestProxyHealthTracksTransportFailures 固化出口台账的接线：
// 传输失败进入冷却、拿到响应清零、直连（无代理）不记账。
func TestProxyHealthTracksTransportFailures(t *testing.T) {
	s, _ := newTestServer(t, nil)
	viaProxy := &deepai.Account{ID: "a1", Proxy: "http://peer:1"}
	direct := &deepai.Account{ID: "a2"}

	if s.proxyCooling(viaProxy) || s.ProxyCoolingCount() != 0 {
		t.Fatal("初始不应有冷却出口")
	}
	s.noteProxyResult(viaProxy, false)
	if !s.proxyCooling(viaProxy) {
		t.Fatal("传输失败后出口应进入冷却")
	}
	if s.ProxyCoolingCount() != 1 {
		t.Fatalf("冷却出口数 = %d，期望 1", s.ProxyCoolingCount())
	}
	if !s.avoidCoolingProxy(viaProxy) {
		t.Fatal("冷却中的出口应被调度谓词排除")
	}

	s.noteProxyResult(viaProxy, true)
	if s.proxyCooling(viaProxy) || s.ProxyCoolingCount() != 0 {
		t.Fatal("一次成功应立刻解除冷却")
	}

	// 直连不记账：空 proxy 不是「一个出口」。
	s.noteProxyResult(direct, false)
	if s.ProxyCoolingCount() != 0 {
		t.Fatal("直连不应进入出口台账")
	}
	// nil 安全：账号为空 / 服务未初始化时都不 panic。
	s.noteProxyResult(nil, false)
	var nilServer *Server
	nilServer.noteProxyResult(viaProxy, false)
	if nilServer.ProxyCoolingCount() != 0 {
		t.Fatal("nil 服务应返回 0")
	}
}

// TestLooksLikeHTML 固化「HTML 错误页 = 出口侧拦截」的判据：
// 只看首个非空白字节，避免把上游 JSON 错误误判成出口问题。
func TestLooksLikeHTML(t *testing.T) {
	cases := map[string]bool{
		"<html><head><title>403 Forbidden</title>": true,
		"\n  <!DOCTYPE html>":                      true,
		`{"error":{"code":"rate_limit_exceeded"}}`: false,
		"":        false,
		"   \n\t": false,
	}
	for body, want := range cases {
		if got := looksLikeHTML([]byte(body)); got != want {
			t.Fatalf("looksLikeHTML(%q) = %v，期望 %v", body, got, want)
		}
	}
}

// TestWAF403CoolsExitWithoutBlankingAccount 固化 2026-11-22 的取舍：
// 上游用 HTML 403（WAF / 代理网关）拒绝时，如果账号绑了专属出口，
// 那是**出口级**故障 —— 只冷却出口，不把账号标 error（否则池容量白掉）。
func TestWAF403CoolsExitWithoutBlankingAccount(t *testing.T) {
	u := newUpstream(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("<html><head><title>403 Forbidden</title></head><body>nginx/1.24.0</body></html>"))
	})
	s, key := newTestServer(t, u)
	if !s.Store.UpdateAccount("acc-1", func(a *deepai.Account) { a.Proxy = "http://127.0.0.1:9" }) {
		t.Fatal("设置代理失败")
	}
	acct := s.Store.Account("acc-1")

	rec := do(t, s, http.MethodPost, "/v1/chat/completions", key,
		`{"model":"glm-5.3-flash","messages":[{"role":"user","content":"hi"}],"stream":false}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("状态码 = %d，期望 403（出口被拦，错误原样回传）", rec.Code)
	}
	if got := s.Store.Account("acc-1").Status; got != "ok" {
		t.Fatalf("账号状态 = %q，出口级故障不应把账号标 error", got)
	}
	if !s.proxyCooling(acct) {
		t.Fatal("被 WAF 拦的出口应进入冷却")
	}
	if s.ProxyCoolingCount() != 1 {
		t.Fatalf("冷却出口数 = %d，期望 1", s.ProxyCoolingCount())
	}
}

// TestClassifyProbeResponse 固化出口预检的判据：
// 只有「HTML 错误页」才算被拦；JSON 的 4xx/5xx 是上游业务层响应（426 车道 /
// 401 缺 Key / 429 限流），说明隧道和出口都是好的，不能误判成坏出口。
func TestClassifyProbeResponse(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		ok     bool
	}{
		{"426 车道不对（JSON）", http.StatusUpgradeRequired, `{"error":{"code":"lane_version_unsupported"}}`, true},
		{"401 缺 Key（JSON）", http.StatusUnauthorized, `{"error":{"code":"auth_required"}}`, true},
		{"200 正常", http.StatusOK, `{"enabled":true}`, true},
		{"403 HTML（WAF）", http.StatusForbidden, "<html><head><title>403 Forbidden</title></head></html>", false},
		{"502 HTML（代理网关）", http.StatusBadGateway, "<html>nginx</html>", false},
		{"403 但 JSON（业务拒绝）", http.StatusForbidden, `{"error":{"code":"check_in_refused"}}`, true},
	}
	for _, c := range cases {
		err := classifyProbeResponse(c.status, []byte(c.body))
		if c.ok && err != nil {
			t.Fatalf("%s：期望可用，实际 %v", c.name, err)
		}
		if !c.ok && err == nil {
			t.Fatalf("%s：期望判为被拦，实际放行", c.name)
		}
	}
}

// TestProvenExitBeatsCooldown 固化 2026-12-04 线上事故（2 小时零成功请求）：
// 冷却曾参与「走不走专属出口」的决策 → 冷却中退回全局出口（本机没配 = 直连）
// → 直连撞 DNS 污染超时 → 这次失败又记回同一条出口、把冷却续到上限 →
// 预检每轮都成功却永远用不上。现在冷却只影响调度排序，不写路径选择。
func TestProvenExitBeatsCooldown(t *testing.T) {
	s, _ := newTestServer(t, nil)
	acct := &deepai.Account{ID: "a1", Proxy: "http://peer:1"}
	key := proxyKey(acct)

	// 预检通过过一次（缓存 10 min 内有效），随后真实请求失败让它进冷却。
	s.proxyProbe.record(key, true, nil)
	s.noteProxyResult(acct, false)
	if !s.proxyCooling(acct) {
		t.Fatal("前置条件：出口应在冷却中")
	}
	if !s.useAccountExit(acct) {
		t.Fatal("预检已通过的出口，冷却中也必须继续用（否则退直连必挂）")
	}
	if c := s.clientFor(acct); c == nil || c.Proxy != acct.Proxy {
		t.Fatalf("clientFor 应返回专属出口客户端，实际 %+v", c)
	}

	// 预检成功要顺手清冷却：否则冷却只能靠真实请求解除，而冷却中不发真实请求。
	s.recordProbeResult(key, nil)
	if s.proxyCooling(acct) || s.ProxyCoolingCount() != 0 {
		t.Fatal("预检成功应清掉冷却台账")
	}

	// 预检失败不进冷却（未证明可用的出口本来就不该被使用），但缓存要记下来。
	s.recordProbeResult(key, errors.New("probe failed"))
	if s.proxyCooling(acct) {
		t.Fatal("预检失败只更新探测缓存，不该动冷却台账")
	}
	if s.useAccountExit(acct) {
		t.Fatal("预检失败的出口不应再被使用")
	}
}

// TestExitProberStaleWhileRevalidate 固化 2026-12-06 线上观测到的周期性直连抖动：
// proxyProbeTTL（10 分钟）到期刷新期间，曾验证通过的出口必须继续放行（stale-while-revalidate），
// 不能瞬间翻成 false 把健康流量甩回无全局代理的直连（撞 DNS 污染超时 15s）。
func TestExitProberStaleWhileRevalidate(t *testing.T) {
	var p exitProber
	const key = "https://exit-1:7119"

	// 1. 首次未探测：不放行，拉起后台预检；在途并发调用不重复起探测。
	if usable, start := p.check(key); usable || !start {
		t.Fatalf("首次未探测 = (%v, %v)，期望 (false, true)", usable, start)
	}
	if usable, start := p.check(key); usable || start {
		t.Fatalf("首次探测在途 = (%v, %v)，期望 (false, false)", usable, start)
	}

	// 2. 预检通过后模拟 TTL 过期：拉起后台续检，同时继续放行。
	p.record(key, true, nil)
	p.mu.Lock()
	p.entries[key] = probeEntry{ok: true, at: time.Now().Add(-proxyProbeTTL - time.Second)}
	p.mu.Unlock()

	if usable, start := p.check(key); !usable || !start {
		t.Fatalf("已通过出口 TTL 过期首次 = (%v, %v)，期望 (true, true)", usable, start)
	}
	if usable, start := p.check(key); !usable || start {
		t.Fatalf("已通过出口续检在途 = (%v, %v)，期望 (true, false)", usable, start)
	}

	// 3. 后台续检明确失败后，立即撤销放行。
	p.record(key, false, errors.New("probe failed"))
	if usable, start := p.check(key); usable || start {
		t.Fatalf("续检失败缓存期内 = (%v, %v)，期望 (false, false)", usable, start)
	}

	// 4. 失败条目过期后重探期间仍保持不放行。
	p.mu.Lock()
	p.entries[key] = probeEntry{ok: false, at: time.Now().Add(-proxyProbeTTL - time.Second)}
	p.mu.Unlock()
	if usable, start := p.check(key); usable || !start {
		t.Fatalf("失败条目过期重探 = (%v, %v)，期望 (false, true)", usable, start)
	}
}

// TestNotAvailableCoolsExitWithoutBlankingAccount 固化 401 not_available（出口被判 VPN）
// 的出口级处置：冷却该出口、不把无辜账号标 error，避免后续请求反复撞同一条漂移出口。
func TestNotAvailableCoolsExitWithoutBlankingAccount(t *testing.T) {
	u := newUpstream(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"DeepAI is not available with a VPN.","type":"not_available","code":"not_available"}}`))
	})
	s, key := newTestServer(t, u)
	if !s.Store.UpdateAccount("acc-1", func(a *deepai.Account) { a.Proxy = "http://127.0.0.1:9" }) {
		t.Fatal("设置代理失败")
	}
	acct := s.Store.Account("acc-1")

	rec := do(t, s, http.MethodPost, "/v1/chat/completions", key,
		`{"model":"glm-5.3-flash","messages":[{"role":"user","content":"hi"}],"stream":false}`)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("状态码 = %d，期望 401（原样回传上游错误）", rec.Code)
	}
	if got := s.Store.Account("acc-1").Status; got != "ok" {
		t.Fatalf("账号状态 = %q，出口 IP 判 VPN 不应把账号标 error", got)
	}
	if !s.proxyCooling(acct) {
		t.Fatal("not_available 的出口应进入冷却")
	}
	if s.ProxyCoolingCount() != 1 {
		t.Fatalf("冷却出口数 = %d，期望 1", s.ProxyCoolingCount())
	}
}

// TestProxyClientCachePrunesRetiredExits 固化出口客户端缓存回收：
// 账号改绑/清空代理或删除后，已不再被引用的代理客户端应从缓存移除，防止换池累积泄露连接池。
func TestProxyClientCachePrunesRetiredExits(t *testing.T) {
	s, _ := newTestServer(t, nil)
	const (
		exitA = "http://exit-a:7119"
		exitB = "http://exit-b:7143"
	)
	s.Store.UpsertAccount(&deepai.Account{ID: "acc-2", Name: "b", APIKey: "sk-b", Enabled: true, Status: "ok", Proxy: exitB})
	if !s.Store.UpdateAccount("acc-1", func(a *deepai.Account) { a.Proxy = exitA }) {
		t.Fatal("设置 acc-1 代理失败")
	}
	s.proxyProbe.record(exitA, true, nil)
	s.proxyProbe.record(exitB, true, nil)

	cA := s.clientFor(s.Store.Account("acc-1"))
	cB := s.clientFor(s.Store.Account("acc-2"))
	if cA == s.Up || cB == s.Up || len(s.proxyClients.snapshot()) != 2 {
		t.Fatalf("前置条件：应缓存 2 个独立代理客户端，实际 %d", len(s.proxyClients.snapshot()))
	}

	// 清掉 acc-1 代理后回收：仅 exitB 保留，exitA 被移除。
	s.Store.UpdateAccount("acc-1", func(a *deepai.Account) { a.Proxy = "" })
	s.pruneProxyClients()
	snap := s.proxyClients.snapshot()
	if len(snap) != 1 || snap[0].Proxy != exitB {
		t.Fatalf("回收后缓存 = %d 个（期望只剩 %s）", len(snap), exitB)
	}

	// 删除 acc-2 后回收：缓存归零。
	s.Store.RemoveAccount("acc-2")
	s.pruneProxyClients()
	if n := len(s.proxyClients.snapshot()); n != 0 {
		t.Fatalf("全部账号移除后缓存应为空，实际 %d", n)
	}
}
