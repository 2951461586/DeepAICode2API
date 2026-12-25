package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"deepaicode2api/internal/deepai"
	"deepaicode2api/internal/logx"
	"deepaicode2api/internal/proxy"
)

// 出口代理的健康观测与可用性探测。
//
// 线上形态（2026-11-22，16 个账号各绑一个住宅代理）：失败几乎全部发生在
// 代理侧——`Gateway Timeout`(504)、`unexpected EOF`、`context deadline
// exceeded`——而账号本身是好的。这类故障的正确处置是「换出口」，不是「弃号」，
// 所以这里只记代理的连续失败，不做账号级惩罚。

// noteProxyResult 记录一次出口结果：ok=true 表示这次确实拿到了上游响应
// （哪怕是 4xx/5xx —— 那已经证明 DNS/TCP/TLS/CONNECT 全通）。
func (s *Server) noteProxyResult(acct *deepai.Account, ok bool) {
	if s == nil || s.proxyHealth == nil || acct == nil {
		return
	}
	s.proxyHealth.Report(proxyKey(acct), ok)
}

// useAccountExit 回答「这次请求能不能走账号绑定的专属出口」。
//
// 判据只有一条：**预检通过就用**。冷却台账（proxyHealth）只决定调度顺序
// （PickAvoiding 把冷却中的出口排到候选末尾），**不改写路径选择**。
//
// 2026-12-04 线上事故：冷却参与路径选择后形成自锁——出口冷却 → 退回全局
// 出口（本机没配，等于直连）→ 直连撞 DNS 污染超时 → 失败又记回同一条出口，
// 把冷却续到上限 10 min → 预检每轮都成功但永远用不上，整整 2 小时零成功请求。
func (s *Server) useAccountExit(acct *deepai.Account) bool {
	if proxyKey(acct) == "" {
		return false
	}
	return s.proxyUsable(acct)
}

// proxyCooling 报告账号绑定的出口是否正处于冷却窗口。
func (s *Server) proxyCooling(acct *deepai.Account) bool {
	if s == nil || s.proxyHealth == nil || acct == nil {
		return false
	}
	return s.proxyHealth.Cooling(proxyKey(acct))
}

// avoidCoolingProxy 是传给 PickAvoiding 的谓词：出口冷却中的账号排到候选末尾。
func (s *Server) avoidCoolingProxy(a *deepai.Account) bool { return s.proxyCooling(a) }

// ProxyCoolingCount 返回当前处于冷却的出口数（概览 / 诊断用）。
func (s *Server) ProxyCoolingCount() int {
	if s == nil || s.proxyHealth == nil {
		return 0
	}
	return s.proxyHealth.CoolingCount()
}

// proxyKey 是出口的台账键：原始代理串（不同凭据不能混合统计）。
func proxyKey(acct *deepai.Account) string {
	if acct == nil {
		return ""
	}
	return strings.TrimSpace(acct.Proxy)
}

// 出口可用性探测。
//
// 为什么需要它：代理串缺 scheme 时旧实现会静默退回全局代理（见
// deepai.NewClientWithFingerprint 的注释）。修好解析之后，一批「从来没被真正
// 用过」的住宅代理会突然生效——线上不能拿它们赌博，所以先用一次隧道探测
// 探测确认能穿透到上游，**探测通过才启用专属出口**；未知 / 失败一律沿用
// 全局出口（与修复前一致），不会因为一条坏代理把请求打挂。

const (
	// proxyProbeTTL 是探测结论的缓存时长：代理好坏是分钟级事实。
	proxyProbeTTL = 10 * time.Minute
	// proxyProbeTimeout 是单次出口预检预算（隧道探测 + 一次真实 GET 共用）。
	//
	// 6s 太短：住宅代理冷启动实测 6–8s（bundle-5 首次全部超时、回探 1.1–4.4s；
	// bundle-7 两条能用的 6.1s / 7.7s），会被误判成不可用。预检完全在后台，
	// 宽松一点只多花一次等待，不影响任何请求。
	proxyProbeTimeout = 14 * time.Second
)

type probeEntry struct {
	ok  bool
	at  time.Time
	err string // 失败原因（成功时为空）：预检失败是「出口坏了」的唯一事实来源
}

// exitState 是一条出口预检结论的对外快照。
//
// Proxy 是归一化的 host:port（proxy.EgressKey），绝不含凭据：这是与
// pool-heal 等外部消费方对账用的键。AgeSec 让调用方自己判断这份结论是否
// 已经过时（要不要强制重探）。
type exitState struct {
	Proxy  string `json:"proxy"`
	OK     bool   `json:"ok"`
	Err    string `json:"err,omitempty"`
	AgeSec int64  `json:"age_sec"`
}

// exitProber 缓存出口可用性预检结论并做在途去重（零值可用）。
type exitProber struct {
	mu       sync.Mutex
	entries  map[string]probeEntry
	inflight map[string]bool
}

// check 返回是否已知可用，以及是否需要由调用方拉起一次后台预检。
//
// 对已经通过预检的出口采用 stale-while-revalidate：TTL 到期拉起后台续检期间
// 继续返回 usable=true，直到续检明确失败才撤销放行；避免每 10 分钟刷新窗口
// 把健康流量甩回全局直连（在无全局代理的受限网络里会立刻撞 DNS 污染超时）。
func (p *exitProber) check(key string) (usable, startProbe bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	e, seen := p.entries[key]
	fresh := seen && time.Since(e.at) < proxyProbeTTL
	if !fresh && !p.inflight[key] {
		if p.inflight == nil {
			p.inflight = map[string]bool{}
		}
		p.inflight[key] = true
		return seen && e.ok, true
	}
	return seen && e.ok, false
}

func (p *exitProber) record(key string, ok bool, err error) {
	p.mu.Lock()
	if p.entries == nil {
		p.entries = map[string]probeEntry{}
	}
	e := probeEntry{ok: ok, at: time.Now()}
	if err != nil {
		e.err = truncateRunes(err.Error(), 200)
	}
	p.entries[key] = e
	delete(p.inflight, key)
	p.mu.Unlock()
}

// state 返回一条出口的最新预检结论（未探过时 ok=false）。
func (p *exitProber) state(key string) (exitState, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	e, seen := p.entries[key]
	if !seen {
		return exitState{}, false
	}
	return e.view(key), true
}

// view 把缓存条目转成对外快照（Proxy 用归一化的 EgressKey，绝不带凭据）。
func (e probeEntry) view(key string) exitState {
	age := int64(time.Since(e.at).Seconds())
	if age < 0 {
		age = 0
	}
	return exitState{Proxy: proxy.EgressKey(key), OK: e.ok, Err: e.err, AgeSec: age}
}

// snapshot 是全部已探测出口的快照，按 Proxy 升序（输出稳定，便于对账与测试）。
func (p *exitProber) snapshot() []exitState {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]exitState, 0, len(p.entries))
	for k, e := range p.entries {
		out = append(out, e.view(k))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Proxy != out[j].Proxy {
			return out[i].Proxy < out[j].Proxy
		}
		return out[i].OK && !out[j].OK
	})
	return out
}

// keys 返回已探测过的出口原始串（副本）。
func (p *exitProber) keys() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]string, 0, len(p.entries))
	for k := range p.entries {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// failureCount 返回预检失败的出口数。
func (p *exitProber) failureCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, e := range p.entries {
		if !e.ok {
			n++
		}
	}
	return n
}

// proxyUsable 报告账号的专属出口当前是否可用（带缓存与后台探测）。
func (s *Server) proxyUsable(acct *deepai.Account) bool {
	key := proxyKey(acct)
	if key == "" {
		return false
	}
	usable, start := s.proxyProbe.check(key)
	if start {
		go s.probeProxy(key)
	}
	// 未探测完 / 从未成功：沿用全局出口，避免把请求压到未验证的代理上。
	return usable
}

// probeProxy 在后台跑一次出口预检并落缓存。
//
// 两步都不省：
//  1. 隧道探测到上游 host:443（HTTP CONNECT / SOCKS5 CONNECT）—— 证明 TCP/TLS/代理隧道通；
//  2. 经出口真发一次 `GET /deepai_code/theos`（不带 Api-Key）—— 证明这个出口 IP
//     没有被上游 WAF 拦。2026-11-22 踩过：6 条新出口 CONNECT 全通，其中 3 条
//     一请求就 `403 <html>nginx/1.24.0`，只有发真请求才能分辨。
func (s *Server) probeProxy(key string) {
	ctx, cancel := context.WithTimeout(context.Background(), proxyProbeTimeout)
	defer cancel()
	_ = s.probeExitNow(ctx, key)
}

// probeExitNow 跑一次预检、落缓存并记日志（后台续检与强制重探共用这一份）。
func (s *Server) probeExitNow(ctx context.Context, key string) error {
	err := s.runProbe(ctx, key)
	s.recordProbeResult(key, err)

	if err != nil {
		logx.Warn("出口代理探测失败（沿用全局出口）", "proxy", proxy.ProxyLabel(key), "target", s.upstreamTarget(), "err", err.Error())
		return err
	}
	logx.Info("出口代理可用，已启用专属出口", "proxy", proxy.ProxyLabel(key))
	return nil
}

// runProbe 是预检的实际动作（测试可注入 probeExitFn）。
func (s *Server) runProbe(ctx context.Context, key string) error {
	if s.probeExitFn != nil {
		return s.probeExitFn(ctx, key)
	}
	return s.probeExit(ctx, key)
}

// recordProbeResult 落一次预检结论。
//
// 成功时必须顺手清冷却台账：冷却只能被「真实请求成功」解除，而冷却中恰好
// 不发真实请求，不在这里清就是自我锁死（2026-12-04 线上事故）。
func (s *Server) recordProbeResult(key string, err error) {
	s.proxyProbe.record(key, err == nil, err)
	if err != nil || s.proxyHealth == nil {
		return
	}
	s.proxyHealth.Report(key, true)
}

// forceProbeExit 立刻同步预检一条出口（跳过 10 分钟缓存）。
//
// 与后台续检的唯一区别：不等 TTL、不看缓存。用途是「运维 / 自愈刚改完出口，
// 马上要知道新结论」（换凭据、rotate-exit、换新候选）—— 等缓存到期会把这期间的
// 所有判断带偏（2026-12-25 之前 pool-heal 就分不清“探不了”与“没探”）。
func (s *Server) forceProbeExit(ctx context.Context, key string) error {
	return s.probeExitNow(ctx, key)
}

// ProxyExitsFailed 返回预检明确失败的出口数（状态页 / 概览用）。
//
// >0 就说明有账号正在「沿用全局出口」跑——流量还能走，但它的专属出口已经坏
// 了（凭据过期 / 隧道不通 / 被上游 WAF 拦），等自愈循环替换。
func (s *Server) ProxyExitsFailed() int {
	if s == nil {
		return 0
	}
	return s.proxyProbe.failureCount()
}

// exitStates 是全部已探测出口的对外快照（按 Proxy 排序，凭据不外泄）。
func (s *Server) exitStates() []exitState {
	if s == nil {
		return []exitState{}
	}
	out := s.proxyProbe.snapshot()
	if out == nil {
		out = []exitState{}
	}
	return out
}

// probeExit 是出口预检的两步组合：隧道探测（CONNECT / SOCKS5）+ 一次真实 GET。
func (s *Server) probeExit(ctx context.Context, raw string) error {
	if err := proxy.Probe(ctx, raw, s.upstreamTarget()); err != nil {
		return err
	}
	u, err := proxy.Parse(raw)
	if err != nil {
		return err
	}
	tr := &http.Transport{
		Proxy:               http.ProxyURL(u),
		TLSHandshakeTimeout: 8 * time.Second,
		ForceAttemptHTTP2:   true,
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: proxyProbeTimeout}

	origin := deepai.DefaultOrigin
	if s.Up != nil && strings.TrimSpace(s.Up.Origin) != "" {
		origin = s.Up.Origin
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(origin, "/")+"/deepai_code/theos", nil)
	if err != nil {
		return err
	}
	// 与桌面端/网关同形：不带 Api-Key（不消耗额度），只为了看出口能不能被上游接受。
	req.Header.Set("accept", "*/*")
	req.Header.Set("user-agent", "node")

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return classifyProbeResponse(resp.StatusCode, body)
}

// classifyProbeResponse 把一次出口预检的结果分成「可用 / 被拦」。
//
// 判据只有一条：**HTML 错误页 = 出口被拦/WAF**；JSON 的 4xx/5xx 都是上游业务层的
// 正常响应（426 车道不对、401 缺 Key、429 限流…），说明隧道与出口都是好的。
func classifyProbeResponse(status int, body []byte) error {
	if status == 0 {
		return errors.New("出口预检无响应")
	}
	if looksLikeHTML(body) && status >= 400 {
		return fmt.Errorf("出口被上游拦截（HTTP %d，HTML 错误页）", status)
	}
	return nil
}

// upstreamTarget 是探测用的 CONNECT 目标（上游 host:port）。
func (s *Server) upstreamTarget() string {
	origin := deepai.DefaultOrigin
	if s != nil && s.Up != nil && strings.TrimSpace(s.Up.Origin) != "" {
		origin = s.Up.Origin
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return "api.deepai.org:443"
	}
	if u.Port() != "" {
		return u.Host
	}
	if u.Scheme == "http" {
		return net.JoinHostPort(u.Hostname(), "80")
	}
	return net.JoinHostPort(u.Hostname(), "443")
}

// looksLikeHTML 判断响应体是不是 HTML 错误页（WAF / 代理网关拦的，
// 而不是上游的 JSON 错误）。只看首个非空白字节，避免整段扫描。
func looksLikeHTML(body []byte) bool {
	for _, b := range body {
		switch b {
		case ' ', '\t', '\r', '\n':
			continue
		case '<':
			return true
		default:
			return false
		}
	}
	return false
}
