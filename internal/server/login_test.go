package server

import (
	"encoding/json"
	"io"
	"net/http"
	neturl "net/url"
	"strings"
	"testing"
	"time"

	"deepaicode2api/internal/deepai"
)

// 浏览器登录（含 Google 登录）回调只换来 API Key，不带机器指纹。
// 入池时必须补一个独立 UUID：上游按机器发每日免费额度，沿用本机指纹会让
// 多个号共用同一份额度（只有第一个能领到）。
func TestLoginPollAssignsMachineID(t *testing.T) {
	u := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/theos") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"enabled":true,"balance":"200","granted":"200","lane_version":4}`)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	})
	s, _ := newTestServer(t, u)

	sess := &loginSession{ID: "sid", State: "st", Created: time.Now()}
	sess.setResult(&loginResult{Creds: &deepai.Credentials{APIKey: "oauth-key", Username: "google-user"}})
	s.Login.put(sess)

	rec := do(t, s, http.MethodPost, "/admin/api/login/poll", "", `{"session_id":"sid"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("login/poll 应 200，实际 %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Fatalf("login/poll 应返回 status=ok: %s", rec.Body.String())
	}

	var acct *deepai.Account
	for _, a := range s.Store.Accounts() {
		if a.APIKey == "oauth-key" {
			acct = a
			break
		}
	}
	if acct == nil {
		t.Fatal("浏览器登录的账号没有入池")
	}
	if acct.Source != "oauth" {
		t.Errorf("来源应为 oauth，实际 %q", acct.Source)
	}
	if strings.TrimSpace(acct.MachineID) == "" {
		t.Fatal("浏览器登录入池未分配独立机器指纹")
	}
	// 入池会起一个后台探活：等它落盘完再返回，否则 TempDir 清理会与写入撞上。
	s.Pool.Wait()
}

// 浏览器登录入池时若配置了代理池（PROXY_POOL / PROXY_POOL_FILE），要按轮询
// 分配出口：同一直连 IP 的每日免费额度是共享的。这里在同一 Server 上连续两次
// 入池，验证游标在进程内持续前进（而不是每次都从第一个代理重新开始）。
func TestLoginPollAssignsProxyFromPool(t *testing.T) {
	t.Setenv("PROXY_POOL", "http://127.0.0.1:1,http://127.0.0.1:2")

	u := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/theos") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"enabled":true,"balance":"200","granted":"200","lane_version":4}`)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	})
	s, _ := newTestServer(t, u)

	poll := func(id, key string) *deepai.Account {
		t.Helper()
		sess := &loginSession{ID: id, State: "st-" + id, Created: time.Now()}
		sess.setResult(&loginResult{Creds: &deepai.Credentials{APIKey: key, Username: "user-" + id}})
		s.Login.put(sess)
		rec := do(t, s, http.MethodPost, "/admin/api/login/poll", "", `{"session_id":"`+id+`"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("login/poll(%s) 应 200，实际 %d: %s", id, rec.Code, rec.Body.String())
		}
		for _, a := range s.Store.Accounts() {
			if a.APIKey == key {
				return a
			}
		}
		t.Fatalf("账号 %s 未入池", key)
		return nil
	}

	a1 := poll("sid-1", "oauth-key-1")
	a2 := poll("sid-2", "oauth-key-2")
	if a1.Proxy == "" || a2.Proxy == "" {
		t.Fatalf("oauth 入池应自动分配代理，实际 %q / %q", a1.Proxy, a2.Proxy)
	}
	if a1.Proxy == a2.Proxy {
		t.Fatalf("代理池应轮询到不同出口，实际都是 %q", a1.Proxy)
	}
	s.Pool.Wait()
}

// 假上游：兑换 code，其余路径按需响应。
func loginUpstream(t *testing.T, apiKey, username string) *upstream {
	t.Helper()
	return newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/desktop_auth/exchange/"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"api_key":"`+apiKey+`","username":"`+username+`","is_pro":false}`)
		case strings.HasSuffix(r.URL.Path, "/theos"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"enabled":true,"balance":"200","granted":"200","lane_version":4}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
}

// 启动一次登录会话并返回 (session_id, state)。
func startLogin(t *testing.T, s *Server) (string, string) {
	t.Helper()
	rec := do(t, s, http.MethodPost, "/admin/api/login/start", "", `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("login/start 应 200，实际 %d: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		SessionID string `json:"session_id"`
		Port      int    `json:"port"`
		Loopback  bool   `json:"loopback"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("解析 login/start 响应: %v", err)
	}
	if out.SessionID == "" || out.Port <= 0 {
		t.Fatalf("login/start 响应缺少 session_id/port: %s", rec.Body.String())
	}
	if !out.Loopback {
		t.Fatalf("测试环境应能绑定本机回环，实际 loopback=false: %s", rec.Body.String())
	}
	sess := s.Login.get(out.SessionID)
	if sess == nil {
		t.Fatal("login/start 没有登记会话")
	}
	return out.SessionID, sess.State
}

// Docker / 远程部署时浏览器回调打不开，用户把地址栏 URL 粘回控制台，
// 由网关用 code 兑换并完成入池 —— 等价于本机回调那条路。
func TestLoginCallbackPasteCompletesLogin(t *testing.T) {
	u := loginUpstream(t, "pasted-key", "pasted-user")
	s, _ := newTestServer(t, u)

	sid, state := startLogin(t, s)
	cb := "http://127.0.0.1:34105/auth-callback?code=bmQ6lztT61GCm9ED_bcN&state=" + state
	rec := do(t, s, http.MethodPost, "/admin/api/login/callback", "",
		`{"session_id":"`+sid+`","callback":"`+cb+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("login/callback 应 200，实际 %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Fatalf("应返回 status=ok: %s", rec.Body.String())
	}

	var acct *deepai.Account
	for _, a := range s.Store.Accounts() {
		if a.APIKey == "pasted-key" {
			acct = a
			break
		}
	}
	if acct == nil {
		t.Fatal("粘贴回调的账号没有入池")
	}
	if acct.Source != "oauth" {
		t.Errorf("来源应为 oauth，实际 %q", acct.Source)
	}
	if strings.TrimSpace(acct.MachineID) == "" {
		t.Error("粘贴回调入池未分配独立机器指纹")
	}
	if s.Login.get(sid) != nil {
		t.Error("登录完成后会话应被删除")
	}
	// 入池的探活 goroutine 会 Save() 落盘：等它收尾，否则 TempDir 清理会报
	// “directory not empty”（CI 上的 -race 更容易命中）。
	s.Pool.Wait()

	// code 是一次性的：同一个 code 再粘一次不能重复入池。
	again := do(t, s, http.MethodPost, "/admin/api/login/callback", "",
		`{"session_id":"`+sid+`","callback":"`+cb+`"}`)
	if again.Code == http.StatusOK {
		t.Fatalf("同一会话二次粘贴不应成功: %s", again.Body.String())
	}
}

// 只接受「本次登录」的回调：state 不匹配必须拒绝（防止贴错标签页）。
func TestLoginCallbackRejectsForeignState(t *testing.T) {
	u := loginUpstream(t, "k", "u")
	s, _ := newTestServer(t, u)

	sid, _ := startLogin(t, s)
	cb := "http://127.0.0.1:34105/auth-callback?code=abc&state=deadbeef"
	rec := do(t, s, http.MethodPost, "/admin/api/login/callback", "",
		`{"session_id":"`+sid+`","callback":"`+cb+`"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("state 不匹配应 400，实际 %d: %s", rec.Code, rec.Body.String())
	}
	if len(s.Store.Accounts()) != 1 {
		t.Errorf("被拒的回调不应入池，账号数 = %d", len(s.Store.Accounts()))
	}
}

// 只粘 code 拿不到 state，无法确认它属于本次登录：直接拒绝并给出提示。
func TestLoginCallbackRejectsBareCode(t *testing.T) {
	u := loginUpstream(t, "k", "u")
	s, _ := newTestServer(t, u)

	sid, _ := startLogin(t, s)
	rec := do(t, s, http.MethodPost, "/admin/api/login/callback", "",
		`{"session_id":"`+sid+`","callback":"bmQ6lztT61GCm9ED_bcN-AhOdT2GzgAdHC2iJvT-Bxc"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("只粘 code 应 400，实际 %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "state") {
		t.Errorf("错误信息应提示缺少 state: %s", rec.Body.String())
	}
}

// 兑换失败（code 过期 / 已用过）要给可读提示，并结束会话。
func TestLoginCallbackExchangeFailure(t *testing.T) {
	u := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/desktop_auth/exchange/") {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"code":"invalid_code","message":"expired"}}`)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	})
	s, _ := newTestServer(t, u)

	sid, state := startLogin(t, s)
	cb := "http://127.0.0.1:34105/auth-callback?code=abc&state=" + state
	rec := do(t, s, http.MethodPost, "/admin/api/login/callback", "",
		`{"session_id":"`+sid+`","callback":"`+cb+`"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("兑换失败应 400，实际 %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "只能兑换一次") {
		t.Errorf("应提示 code 只能用一次: %s", rec.Body.String())
	}
	if s.Login.get(sid) != nil {
		t.Error("兑换失败后会话应被清理")
	}
}

// TestLoginSessionsPrunesExpiredOnGet 覆盖会话回收：放弃的登录不能永久占着端口。
//
// put 只在「发起新登录」时清理；用户放弃一次登录后再也不发起，会话与其回环
// 监听就会一直留着。登录页的每次轮询 / 打开都会走 get，这里顺手回收。
func TestLoginSessionsPrunesExpiredOnGet(t *testing.T) {
	ls := newLoginSessions()
	old := &loginSession{ID: "old", Created: time.Now()}
	fresh := &loginSession{ID: "fresh", Created: time.Now()}
	ls.put(old)
	ls.put(fresh)

	// put 之后再把 old 变旧，模拟「放了一段时间没人管」。
	ls.mu.Lock()
	old.Created = time.Now().Add(-2 * loginTTL)
	ls.mu.Unlock()

	// 请求的会话即使过期也原样返回：调用方要靠它区分 expired 与 404。
	if got := ls.get("old"); got == nil {
		t.Fatal("被请求的过期会话仍应返回（由调用方判定 expired）")
	}
	ls.mu.Lock()
	_, keptOld := ls.m["old"]
	ls.mu.Unlock()
	if !keptOld {
		t.Fatal("被请求的会话不应在 get 里被删掉")
	}

	// 换一个 id 请求：old 这次是「兄弟会话」，应被回收；fresh 不受影响。
	if got := ls.get("fresh"); got == nil {
		t.Fatal("未过期会话不应被回收")
	}
	ls.mu.Lock()
	_, stillOld := ls.m["old"]
	_, keptFresh := ls.m["fresh"]
	ls.mu.Unlock()
	if stillOld {
		t.Fatal("过期兄弟会话应被 get 回收")
	}
	if !keptFresh {
		t.Fatal("fresh 不应被回收")
	}
}

// 桌面端 0.3.45 起登录走 PKCE：authorize URL 必须带 S256 challenge，
// 兑换时必须回传与之配对的 code_verifier。
func TestLoginPKCECarriedThrough(t *testing.T) {
	u := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/desktop_auth/exchange/"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"api_key":"pkce-key","username":"pkce-user","is_pro":false}`)
		case strings.HasSuffix(r.URL.Path, "/theos"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"enabled":true,"balance":"200","granted":"200","lane_version":7}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	s, _ := newTestServer(t, u)

	sid, state := startLogin(t, s)
	sess := s.Login.get(sid)
	if sess == nil {
		t.Fatal("login/start 没有登记会话")
	}
	if sess.Verifier == "" || sess.Challenge == "" {
		t.Fatalf("会话应带 PKCE 对，实际 verifier=%q challenge=%q", sess.Verifier, sess.Challenge)
	}
	if got := deepai.PKCEChallenge(sess.Verifier); got != sess.Challenge {
		t.Fatalf("challenge 与 verifier 不配对：%q vs %q", got, sess.Challenge)
	}

	// /login/open 的跳转目标（Location）里必须带 challenge 与 S256。
	rec := do(t, s, http.MethodGet, "/login/open?id="+sid, "", "")
	if rec.Code != http.StatusFound {
		t.Fatalf("login/open 应 302，实际 %d: %s", rec.Code, rec.Body.String())
	}
	loc, err := neturl.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("解析 Location: %v", err)
	}
	if got := loc.Query().Get(deepai.PKCEParamChallenge); got != sess.Challenge {
		t.Fatalf("授权 URL 的 %s = %q，期望 %q", deepai.PKCEParamChallenge, got, sess.Challenge)
	}
	if got := loc.Query().Get(deepai.PKCEMethodParam); got != deepai.PKCEMethodS256 {
		t.Fatalf("授权 URL 的 %s = %q，期望 S256", deepai.PKCEMethodParam, got)
	}

	cb := "http://127.0.0.1:34105/auth-callback?code=pkce-code&state=" + state
	if rec := do(t, s, http.MethodPost, "/admin/api/login/callback", "",
		`{"session_id":"`+sid+`","callback":"`+cb+`"}`); rec.Code != http.StatusOK {
		t.Fatalf("login/callback 应 200，实际 %d: %s", rec.Code, rec.Body.String())
	}
	if gotVerifier := exchangeVerifier(t, u); gotVerifier != sess.Verifier {
		t.Fatalf("兑换请求里的 %s = %q，期望会话 verifier %q",
			deepai.PKCEParamVerifier, gotVerifier, sess.Verifier)
	}
	s.Pool.Wait()
}

// exchangeVerifier 从假上游记下的请求里取出兑换请求携带的 code_verifier。
func exchangeVerifier(t *testing.T, u *upstream) string {
	t.Helper()
	u.mu.Lock()
	defer u.mu.Unlock()
	for i := len(u.requests) - 1; i >= 0; i-- {
		req := u.requests[i]
		if !strings.HasSuffix(req.Path, "/desktop_auth/exchange/") {
			continue
		}
		got, _ := req.Payload[deepai.PKCEParamVerifier].(string)
		return got
	}
	t.Fatal("上游未收到兑换请求")
	return ""
}

// DEEPAI2API_LOGIN_PKCE=0 时不发 PKCE（上游把 PKCE 语义改到不兼容时的退路）。
func TestLoginPKCEDisabledByEnv(t *testing.T) {
	t.Setenv(LoginPKCEEnv, "0")
	u := loginUpstream(t, "legacy-key", "legacy-user")
	s, _ := newTestServer(t, u)

	sid, state := startLogin(t, s)
	sess := s.Login.get(sid)
	if sess == nil {
		t.Fatal("login/start 没有登记会话")
	}
	if sess.Verifier != "" || sess.Challenge != "" {
		t.Fatalf("关闭 PKCE 后不应生成 verifier/challenge，实际 %q / %q", sess.Verifier, sess.Challenge)
	}

	rec := do(t, s, http.MethodGet, "/login/open?id="+sid, "", "")
	if rec.Code != http.StatusFound {
		t.Fatalf("login/open 应 302，实际 %d", rec.Code)
	}
	loc, err := neturl.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("解析 Location: %v", err)
	}
	if loc.Query().Has(deepai.PKCEParamChallenge) {
		t.Fatalf("关闭 PKCE 后不应带 challenge: %s", loc.RawQuery)
	}

	cb := "http://127.0.0.1:34105/auth-callback?code=legacy-code&state=" + state
	if rec := do(t, s, http.MethodPost, "/admin/api/login/callback", "",
		`{"session_id":"`+sid+`","callback":"`+cb+`"}`); rec.Code != http.StatusOK {
		t.Fatalf("login/callback 应 200，实际 %d: %s", rec.Code, rec.Body.String())
	}
	s.Pool.Wait()
}

// 当上游源设为备用生产域名 api2.deepai.org 时，/login/open 必须把浏览器登录页
// 钉死在 api.deepai.org，且 isSafeLoginURL 允许该合法跳转并继续拒绝其它域名。
func TestLoginOpenPinsAPI2ToDefaultOrigin(t *testing.T) {
	u := loginUpstream(t, "k", "u")
	s, _ := newTestServer(t, u)
	s.Up.Origin = deepai.AlternateOrigin

	sid, _ := startLogin(t, s)
	rec := do(t, s, http.MethodGet, "/login/open?id="+sid, "", "")
	if rec.Code != http.StatusFound {
		t.Fatalf("api2 上游的 /login/open 应 302，实际 %d: %s", rec.Code, rec.Body.String())
	}
	loc, err := neturl.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("解析 Location: %v", err)
	}
	if loc.Scheme != "https" || !strings.EqualFold(loc.Host, "api.deepai.org") {
		t.Fatalf("api2 下的登录跳转应钉死在 https://api.deepai.org，实际 %s", loc.String())
	}

	if !isSafeLoginURL("https://api.deepai.org/deepai_code/desktop_auth/?state=x", deepai.AlternateOrigin) {
		t.Fatal("api2 源应允许钉死后的 api.deepai.org 登录地址")
	}
	if isSafeLoginURL("https://api2.deepai.org/deepai_code/desktop_auth/?state=x", deepai.AlternateOrigin) {
		t.Fatal("api2 源不应允许未钉死的 api2.deepai.org 登录地址")
	}
	if isSafeLoginURL("https://evil.example/deepai_code/desktop_auth/?state=x", deepai.AlternateOrigin) {
		t.Fatal("第三方域名必须被 isSafeLoginURL 拒绝")
	}
}

// PKCE 开启时，上游提供 /desktop_auth/exchange/v2/ 应直接命中 v2 路径完成兑换。
func TestLoginPKCEUsesExchangeV2(t *testing.T) {
	var gotV2 bool
	u := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/desktop_auth/exchange/v2/"):
			gotV2 = true
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"api_key":"pkce-v2-key","username":"pkce-v2-user","is_pro":false}`)
		case strings.HasSuffix(r.URL.Path, "/theos"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"enabled":true,"balance":"200","granted":"200","lane_version":8}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	s, _ := newTestServer(t, u)

	sid, state := startLogin(t, s)
	sess := s.Login.get(sid)
	cb := "http://127.0.0.1:34105/auth-callback?code=pkce-v2-code&state=" + state
	rec := do(t, s, http.MethodPost, "/admin/api/login/callback", "",
		`{"session_id":"`+sid+`","callback":"`+cb+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("login/callback 应 200，实际 %d: %s", rec.Code, rec.Body.String())
	}
	if !gotV2 {
		t.Fatal("PKCE 兑换应命中 /desktop_auth/exchange/v2/")
	}
	u.mu.Lock()
	var found bool
	for _, req := range u.requests {
		if strings.HasSuffix(req.Path, "/desktop_auth/exchange/v2/") {
			if v, _ := req.Payload[deepai.PKCEParamVerifier].(string); v == sess.Verifier {
				found = true
			}
		}
	}
	u.mu.Unlock()
	if !found {
		t.Fatal("v2 兑换请求未携带配对的 code_verifier")
	}
	s.Pool.Wait()
}

// 兑换已在 TTL 内完成、但轮询晚到时，必须返回结果而不是「过期」：
// code 已经作废，报过期等于让用户白丢一次成功登录。
func TestLoginPollPrefersResultOverTTL(t *testing.T) {
	u := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/theos") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"enabled":true,"balance":"200","granted":"200","lane_version":8}`)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	})
	s, _ := newTestServer(t, u)

	sess := &loginSession{ID: "late", State: "st", Created: time.Now().Add(-2 * loginTTL)}
	sess.setResult(&loginResult{Creds: &deepai.Credentials{APIKey: "late-key", Username: "late-user"}})
	s.Login.put(sess)

	rec := do(t, s, http.MethodPost, "/admin/api/login/poll", "", `{"session_id":"late"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("login/poll 应 200，实际 %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Fatalf("已有兑换结果时不应报 expired: %s", rec.Body.String())
	}
	s.Pool.Wait()
}

// 出口被判 VPN（not_available）时，提示必须指向「换出口」，而不是「code 已用过」：
// 这两件事都是 401 量级，混成一句话会让用户反复重发登录。
func TestLoginCallbackReportsNotAvailable(t *testing.T) {
	u := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/desktop_auth/exchange/") {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":{"code":"not_available","type":"not_available","message":"DeepAI is not available with a VPN."}}`)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	})
	s, _ := newTestServer(t, u)

	sid, state := startLogin(t, s)
	cb := "http://127.0.0.1:34105/auth-callback?code=abc&state=" + state
	rec := do(t, s, http.MethodPost, "/admin/api/login/callback", "",
		`{"session_id":"`+sid+`","callback":"`+cb+`"}`)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("not_available 应 502，实际 %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "出口") {
		t.Fatalf("提示应指向换出口: %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "只能兑换一次") {
		t.Fatalf("不应把出口问题说成 code 过期: %s", rec.Body.String())
	}
	if s.Login.get(sid) != nil {
		t.Error("兑换失败后会话应被清理")
	}
}
