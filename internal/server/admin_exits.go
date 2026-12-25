package server

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"sync"

	"deepaicode2api/internal/httpx"
	"deepaicode2api/internal/proxy"
)

// --- 出口健康（/admin/api/exits） ---
//
// 为什么需要这个端点：出口预检（proxyhealth.go）的结论以前只活在网关进程内的
// 缓存里（且只有 true/false，没有原因）。而预检失败的专属出口按设计会「沿用
// 全局出口」，于是外部的自愈循环（scripts/pool-heal.py）看到的永远是「账号
// checkin 成功」→ 把坏出口判成活出口。2026-12-25 线上 Oxylabs 过期（CONNECT
// 407）就是一例：4 条出口已死、pool-heal 每轮报 13 条全「活 / 无需替换」，
// 那 4 个号静静地沿全局出口跑着。
//
// 出口的真相只有网关自己知道（它才做 CONNECT + 一次真实 GET），所以这里把它
// 变成可查询、可强制刷新的一等事实：GET 拿快照，POST 立刻重探（不等 10 分钟
// TTL）。消费方拿到的 Proxy 是归一化的 host:port（proxy.EgressKey），与池文件
// / pool-heal 的 ekey 是同一个键，且绝不含凭据。
//
// 只允许探「已知出口」：账号在用的、已探测过的、代理池配置里的。**不接受任意
// URL**——管理口令不该变成内网探测器（同 assign-proxy 的信任边界）。

// exitProbeWorkers 是批量强制重探的并发上限：探针本身就是上游流量，别打成风暴。
const exitProbeWorkers = 4

// handleAdminExits 查询 / 强制刷新出口预检事实。
//
// GET  /admin/api/exits
//
//	→ {"exits":[{proxy,ok,err,age_sec}...],"failed":N}
//
// POST /admin/api/exits {"action":"probe","proxy":"host:port"}  立即重探这条出口
// POST /admin/api/exits {"action":"probe"}                      立即重探全部已知出口
//
//	→ 同上（探完后的新快照）
func (s *Server) handleAdminExits(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSONCached(w, r, http.StatusOK, s.exitPayload())
		return
	case http.MethodPost:
	default:
		httpx.WriteErr(w, http.StatusMethodNotAllowed, "仅支持 GET / POST", "invalid_request_error")
		return
	}

	var body struct {
		Action string `json:"action"`
		Proxy  string `json:"proxy"`
	}
	if !httpx.DecodeOptionalJSON(w, r, &body) {
		return
	}
	if strings.TrimSpace(body.Action) != "probe" {
		httpx.WriteErr(w, http.StatusBadRequest, "未知操作: "+body.Action, "invalid_request_error")
		return
	}

	keys := s.exitKeys(body.Proxy)
	if len(keys) == 0 {
		msg := "未知出口（只允许账号在用 / 已探测 / 代理池里的出口）"
		if strings.TrimSpace(body.Proxy) != "" {
			msg = "未知出口: " + body.Proxy
		}
		httpx.WriteErr(w, http.StatusBadRequest, msg, "invalid_request_error")
		return
	}

	// 探完再回：调用方（pool-heal / 运维）拿到的必须是新结论，不是 10 分钟前的缓存。
	// 用 WithoutCancel：调用方断连也要把探针跑完，结论落缓存供后续请求使用。
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 2*proxyProbeTimeout)
	defer cancel()
	s.probeExitKeys(ctx, keys)

	out := s.exitPayload()
	out["probed"] = len(keys)
	httpx.WriteJSON(w, http.StatusOK, out)
}

// exitPayload 是 GET / POST 共用的响应体。
func (s *Server) exitPayload() map[string]any {
	return map[string]any{
		"exits":  s.exitStates(),
		"failed": s.ProxyExitsFailed(),
	}
}

// exitKeys 把调用方给的出口标签解析成已知出口的原始代理串。
//
// label 为空 = 全部已知出口；否则按 host:port（proxy.EgressKey）匹配，大小写 /
// 是否带 scheme 与凭据都不影响。返回空表示这条出口不在任何已知来源里。
func (s *Server) exitKeys(label string) []string {
	want := proxy.EgressKey(label)
	seen := map[string]bool{}
	var out []string
	add := func(raw string) {
		raw = strings.TrimSpace(raw)
		if raw == "" || seen[raw] {
			return
		}
		if want != "" && proxy.EgressKey(raw) != want {
			return
		}
		seen[raw] = true
		out = append(out, raw)
	}
	for _, k := range s.proxyProbe.keys() {
		add(k)
	}
	if s.Store != nil {
		for _, a := range s.Store.Accounts() {
			if a != nil {
				add(a.Proxy)
			}
		}
	}
	if pool, err := s.assignProxyPool(); err == nil && pool != nil {
		for _, e := range pool.Entries() {
			add(e)
		}
	}
	sort.Strings(out)
	return out
}

// probeExitKeys 并发强制重探一批出口（并发上限 exitProbeWorkers）。
func (s *Server) probeExitKeys(ctx context.Context, keys []string) {
	sem := make(chan struct{}, exitProbeWorkers)
	var wg sync.WaitGroup
	for _, k := range keys {
		wg.Add(1)
		go func(key string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			_ = s.forceProbeExit(ctx, key)
		}(k)
	}
	wg.Wait()
}
