package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	"deepaicode2api/internal/deepai"
	"deepaicode2api/internal/gateway"
	"deepaicode2api/internal/httpx"
	"deepaicode2api/internal/logx"
	"deepaicode2api/internal/poolsvc"
	"deepaicode2api/internal/proxy"
	"deepaicode2api/internal/store"
)

type openModelReq struct {
	path     string
	body     []byte
	affinity string
	apiKey   string
	stream   bool
	rt       store.Runtime
}

type attemptOutcome struct {
	resp      *http.Response
	err       error
	retrySame string
	stop      bool
}

// openModel 在账号池上打开一次上游推理请求。
//
// 语义：
//   - 2xx：立即返回响应，调用方负责关闭 Body；
//   - 400/404/422 等请求错误：不重试，直接返回 *deepai.HTTPError；
//   - 401/403/429/5xx：记录账号失败并换号重试；
//   - 409 session_busy：池里有空号就立刻换号，整池都满才按 Retry-After 等一次；
//   - 槽位不够：短暂排队（admissionWait），超时才回 429。
//
// requireQuota 为 true（付费模型）时，选号不接受「额度已确认非正」的账号，
// 也不会靠会话粘性把付费请求钉到负余额账号上。
func (s *Server) openModel(ctx context.Context, path string, body []byte, affinity, group, apiKey string, stream, requireQuota bool) (*http.Response, *deepai.Account, error) {
	// 只需要号池规模：AccountCounts 不解包快照，避免为了一次 len() 深拷贝全池。
	acctTotal, _ := s.Store.AccountCounts()
	if acctTotal == 0 {
		return nil, nil, errors.New("没有可用账号，请先在控制台导入桌面端凭据或添加 API Key")
	}
	settings := s.settingsOf(ctx)
	// issue #7：请求体超限时的处置（warn 透传 / reject 400）在选号之前判定，
	// 不占用账号槽位，也不把已知会被上游静默截断的请求发上去。
	if err := bodyCapReached(settings, body); err != nil {
		return nil, nil, err
	}
	rt := settings.RuntimeView()
	// 预置桌面端形状：只对「已被上游按形状拒绝过」的调用方生效（shape.go），
	// 且只补 system、不裁剪字段，因此不会改调用方显式给的采样参数。
	if path == deepai.PathChat && settings.PresetDesktopShape && apiKey != "" && s.shapeNeeded(apiKey) {
		if alt, inserted := gateway.EnsureSystemMessage(body, ""); inserted {
			body = alt
		}
	}
	maxTries := rt.MaxRetries // 已归一化（>=1），无需兜底
	if maxTries > acctTotal+2 {
		maxTries = acctTotal + 2
	}

	req := openModelReq{
		path: path, body: body, affinity: affinity, apiKey: apiKey, stream: stream, rt: rt,
	}
	var (
		lastErr error
		used    *deepai.Account
	)
	// 会话粘性：同一会话优先回上次用过的号（前缀缓存 / 上游会话上下文都在那）。
	// 首次尝试用粘性号；之后的重试默认换号，只有「瞬时故障」才同号再来一次。
	prefer := s.Pool.StickyAccount(affinity)
	// retrySame 非空表示下一轮优先重试这个号（见 sameAccountRetryable）。
	retrySame := ""
	sameRetried := make(map[string]bool, 1)
	deadline := time.Now().Add(s.admissionWait)
	for i := 0; i < maxTries; i++ {
		avoid := s.avoidCoolingProxy
		if retrySame != "" {
			prefer = retrySame
			// 同号重试时不再排除「出口冷却」：单次传输抖动后允许先在同号再试一次保前缀缓存。
			avoid = nil
		}
		acct, ok, candidates := s.Pool.PickAvoidingFor(group, prefer, avoid, requireQuota)
		prefer = ""
		retrySame = ""
		if !candidates {
			// 池里没有可调度账号（全被拦 / 分组为空）：交给 noAccountError 说明原因。
			break
		}
		if !ok {
			// 全忙：短暂排队而不是立刻 429；等槽位不消耗重试预算。
			lastErr = errAllAccountsBusy()
			if !time.Now().Before(deadline) {
				break
			}
			waitStart := time.Now()
			select {
			case <-time.After(admissionPoll):
			case <-ctx.Done():
				return nil, used, ctx.Err()
			}
			s.metrics.ObserveAdmissionWait(time.Since(waitStart))
			i--
			continue
		}
		used = acct
		out := s.tryOpenAccount(ctx, acct, req, sameRetried)
		if out.resp != nil {
			return out.resp, acct, nil
		}
		lastErr = out.err
		if out.stop {
			return nil, acct, out.err
		}
		retrySame = out.retrySame
	}
	if lastErr == nil {
		lastErr = s.noAccountError()
	}
	return nil, used, lastErr
}

// tryOpenAccount 在已占槽的单个账号上执行一次上游请求：按需签到、发请求、处理出口级拒绝/
// 形状回退与错误分类。返回 resp 非空时由调用方持有槽位并在关闭 Body 时归还；其余路径均已释放槽位。
func (s *Server) tryOpenAccount(ctx context.Context, acct *deepai.Account, req openModelReq, sameRetried map[string]bool) attemptOutcome {
	// 额度快照过旧时顺手异步刷新：只刷新「已经探过、但结果过期」的账号，
	// 不在热点路径上给从未探测的号新增上游请求（那些交给入池复探 / 后台守护）。
	if acct.Theos != nil && poolsvc.NeedsRefresh(acct, time.Now(), quotaStaleAfter) {
		s.Pool.ProbeAsync(acct)
	}

	client := s.clientFor(acct)
	// 与桌面端一致：推理前先补签到（仅在挑战过期 / 未回传时才会真的发请求）。
	//
	// 这是**同步**调用：最坏占掉 checkInAttemptTimeout（10s）的推理延迟。
	// 不能改异步：nonce 回传是上游判定「真实客户端」的依据，先发聊天再补
	// 签到会让那次请求落到替身分支（见 docs/recon.md §5.1）。失败不影响本次
	// 推理，但「慢」是用户能感知的，所以超过阈值留一条日志。
	if req.path == deepai.PathChat || req.path == deepai.PathResponses {
		outcome := client.EnsureCheckIn(ctx, acct)
		s.metrics.ObserveCheckIn(outcome.Attempted, outcome.Waited, checkInSlowWarn, outcome.TimedOut)
		if outcome.Attempted && outcome.Waited >= checkInSlowWarn {
			logx.Warn("签到阻塞了推理请求", "account", acctLabel(acct), "ms", outcome.Waited.Milliseconds(), "timed_out", outcome.TimedOut)
		}
	}
	resp, err := client.OpenModel(ctx, acct, req.path, req.body, req.affinity)
	if err != nil {
		s.Pool.Release(acct.ID)
		s.metrics.ObserveUpstreamError(req.path, "transport", 0)
		// 拿不到响应：出口最可能是元凶（线上 2026-11-22 全是代理侧 504/EOF）。
		// 记一次出口失败，后续调度会优先换出口；拿到响应就清零。
		s.noteProxyResult(acct, false)
		s.Pool.MarkFailure(acct.ID, err)
		if ctx.Err() != nil {
			return attemptOutcome{err: err, stop: true}
		}
		// 传输层失败（连不上 / 断流）不等于号坏了：同号再试一次保前缀缓存（每个号本轮最多一次）。
		if !sameRetried[acct.ID] {
			sameRetried[acct.ID] = true
			return attemptOutcome{err: err, retrySame: acct.ID}
		}
		return attemptOutcome{err: err}
	}

	if resp.StatusCode/100 == 2 {
		s.noteProxyResult(acct, true)
		s.Pool.MarkResult(acct.ID, true, "")
		s.Pool.BindSticky(req.affinity, acct.ID)
		resp.Body = s.holdResponseBody(resp.Body, acct.ID, req.rt)
		return attemptOutcome{resp: resp}
	}

	payload, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	_ = resp.Body.Close()
	if readErr != nil {
		s.Pool.Release(acct.ID)
		s.Pool.MarkFailure(acct.ID, readErr)
		return attemptOutcome{err: readErr}
	}
	httpErr := &deepai.HTTPError{Op: "上游推理", Status: resp.StatusCode, Body: payload}
	// 出口级拒绝：
	//   1. HTML 错误页（WAF / 代理网关 403/502）；
	//   2. 401 not_available（上游判当前出口 IP 为 VPN / 地区不可用）。
	// 这两类都是**出口问题**而非账号坏了：记出口冷却（供 PickAvoiding 排到末尾）、
	// 摘掉会话粘性、不把无辜账号标 error，直接换其他出口的账号重试。
	exitBlocked := looksLikeHTML(payload) || httpErr.NotAvailable()
	s.noteProxyResult(acct, !exitBlocked)

	if proxyKey(acct) != "" && exitBlocked {
		s.Pool.Release(acct.ID)
		s.Pool.DropSticky(req.affinity, acct.ID)
		s.metrics.ObserveUpstreamError(req.path, httpErr.Code(), httpErr.Status)
		logx.Warn("出口被上游拒绝（WAF/VPN），已冷却该出口",
			"account", acctLabel(acct), "proxy", proxy.ProxyLabel(acct.Proxy), "code", httpErr.Code(), "status", httpErr.Status)
		return attemptOutcome{err: httpErr}
	}

	// 上游 0.3.19 对请求体做了形状校验（400 + "This request is not one
	// DeepAI Code sends."）。用桌面端字段白名单 + 补 system 消息同号重试一次。
	if httpErr.BodyRejected() && req.path == deepai.PathChat {
		s.markShapeNeeded(req.apiKey)
		if alt, ok := gateway.ChatBodyFallback(req.body, ""); ok {
			s.metrics.AddFallback()
			log.Printf("[upstream] 请求体被拒，按桌面端形状重试：account=%s", acctLabel(acct))
			if retry, err2 := client.OpenModel(ctx, acct, req.path, alt, req.affinity); err2 == nil {
				if retry.StatusCode/100 == 2 {
					s.Pool.MarkResult(acct.ID, true, "")
					s.Pool.BindSticky(req.affinity, acct.ID)
					retry.Body = s.holdResponseBody(retry.Body, acct.ID, req.rt)
					return attemptOutcome{resp: retry}
				}
				payload2, _ := io.ReadAll(io.LimitReader(retry.Body, 4<<20))
				_ = retry.Body.Close()
				if len(payload2) > 0 {
					httpErr = &deepai.HTTPError{Op: httpErr.Op, Status: retry.StatusCode, Body: payload2}
				}
			} else {
				log.Printf("[upstream] 形状回退重试失败：account=%s err=%v", acctLabel(acct), err2)
			}
		}
	}
	s.Pool.Release(acct.ID)
	s.metrics.ObserveUpstreamError(req.path, httpErr.Code(), httpErr.Status)

	action := classifyUpstreamError(httpErr)
	// 上游 5xx（502 unexpected EOF / 503 / 504）多半是边缘与上游之间的一次
	// 抖动，账号本身还能用：先在同一个号上重试一次保前缀缓存，再谈换号。
	if action == actRetryOther && sameAccountRetryable(httpErr) && !sameRetried[acct.ID] {
		sameRetried[acct.ID] = true
		s.Pool.MarkFailure(acct.ID, httpErr)
		if ctx.Err() != nil {
			return attemptOutcome{err: httpErr, stop: true}
		}
		return attemptOutcome{err: httpErr, retrySame: acct.ID}
	}

	switch action {
	// 邮箱未验证：账号登录态无效，换号也救不了它；标记后继续试下一个号。
	case actBlockAndRetry:
		s.Pool.DropSticky(req.affinity, acct.ID)
		s.Pool.Block(acct.ID, blockedReason(httpErr))
		return attemptOutcome{err: httpErr}
	// 账号级策略拦截：记 blocked 后直接回传（下一次请求调度会跳过它）。
	case actBlockAndReturn:
		s.Pool.DropSticky(req.affinity, acct.ID)
		s.Pool.Block(acct.ID, blockedReason(httpErr))
		return attemptOutcome{err: httpErr, stop: true}
	// 缺机器指纹 / 请求本身的问题 / 形状回退仍被拒：直接回传。
	case actReturn, actShapeFallback:
		return attemptOutcome{err: httpErr, stop: true}
	// 车道不对：先借账号凭据打 /models 探一次，命中新车道就换道重试。
	case actProbeLane:
		before := s.CurrentLane()
		if lane, lerr := s.RefreshLane(ctx); lerr == nil && lane != "" && lane != before {
			return attemptOutcome{err: httpErr}
		}
		return attemptOutcome{err: httpErr, stop: true}
	// 当日额度用完：标记到 refresh_at，换号；同一账号不再白撞 403。
	case actQuotaExhausted:
		until := httpErr.QuotaResetAt(quotaExhaustedFallback, time.Now())
		s.Pool.DropSticky(req.affinity, acct.ID)
		s.Pool.MarkQuotaExhausted(acct.ID, until)
		logx.Warn("账号当日额度用完", "account", acctLabel(acct), "until", until.Format(time.RFC3339))
		return attemptOutcome{err: httpErr}
	// 容量拒绝：池里还有空槽就立刻换号；整池都满了才按 Retry-After 等一次。
	case actWaitCapacity:
		// 会话粘性优先：如果这个号就是本会话绑定的号，先等一小会儿再同号重试一次，
		// 避免一次换号就把前缀缓存丢掉（2026-12-18 线上：切换账号后缓存命中
		// 从 71% 掉到 45%，140/1656 次轮次发生切号）。只等一次，超时或仍忙就按旧逻辑换号。
		if acct.ID == s.Pool.StickyAccount(req.affinity) && !sameRetried[acct.ID] {
			sameRetried[acct.ID] = true
			wait := deepai.RetryAfter(resp, 2*time.Second)
			if wait > stickyBusyWait {
				wait = stickyBusyWait
			}
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return attemptOutcome{err: ctx.Err(), stop: true}
			}
			return attemptOutcome{err: httpErr, retrySame: acct.ID}
		}
		if s.Pool.HasFree() {
			return attemptOutcome{err: httpErr}
		}
		wait := deepai.RetryAfter(resp, 2*time.Second)
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return attemptOutcome{err: ctx.Err(), stop: true}
		}
		return attemptOutcome{err: httpErr}
	}

	s.Pool.MarkFailure(acct.ID, httpErr)
	return attemptOutcome{err: httpErr, stop: ctx.Err() != nil}
}

// checkInSlowWarn 是「签到阻塞推理」的告警阈值。
//
// 正常签到是 1~2 个 RTT（百毫秒级）；超过这个值说明上游变慢或正在走重试，
// 用户能感知到首包延迟，需要留痕。
const checkInSlowWarn = 2 * time.Second

// holdResponseBody 把上游响应体包成两层：外层空闲超时，内层归还账号槽位。
//
// 两条「返回 2xx」的路径（正常响应与请求体形状回退重试）必须完全一致：
// 漏掉任何一层，上游发完首帧后挂住时就会把连接与账号槽位一起挂到客户端断开。
// 历史上回退路径就漏了外层，这是回归测试要锁住的点。
//
// 首字节预算流式与非流式统一用 first_byte_sec：上游排队 / 长思考下 SSE 首帧
// 也可能超过两分钟（2026-12-18 线上 251 条 502 全是 120s 无数据，
// deepseek-v4.1-flash 成功请求的 p99 就贴着 118.5s）；拿到首字节后仍切回
// stream_idle_sec 的帧间空闲预算，发完首帧挂住照样判死。
func (s *Server) holdResponseBody(body io.ReadCloser, acctID string, rt store.Runtime) io.ReadCloser {
	return newIdleTimeoutBody(
		s.Pool.WrapBody(body, acctID),
		rt.StreamIdle,
		rt.FirstByte,
	)
}

// callJSON 发起一次非流式上游请求并解析 JSON。
//
// 第三个返回值是实际序列化后发往上游的 body 字节数：调用方要把它记进
// 请求日志（issue #5 / #7 的排障需要，尤其区分长历史与上游静默截断）。
func (s *Server) callJSON(ctx context.Context, path string, payload map[string]any, affinity, group, apiKey string, requireQuota bool) (map[string]any, *deepai.Account, int, error) {
	ctx, cancel := context.WithTimeout(ctx, s.nonStreamBudgetOf(ctx))
	defer cancel()

	body, err := json.Marshal(payload)
	if err != nil {
		return nil, nil, 0, fmt.Errorf("请求序列化失败: %w", err)
	}
	outBytes := len(body)
	resp, acct, err := s.openModel(ctx, path, body, affinity, group, apiKey, false, requireQuota)
	if err != nil {
		return nil, acct, outBytes, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, acct, outBytes, fmt.Errorf("读取上游响应失败: %w", err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, acct, outBytes, fmt.Errorf("上游响应解析失败: %w", err)
	}
	return out, acct, outBytes, nil
}

// writeUpstreamErr 把上游错误原样（或包装后）返回给客户端。
func writeUpstreamErr(w http.ResponseWriter, err error) {
	var bce *bodyCapError
	if errors.As(err, &bce) {
		// issue #7 的 reject 模式：这是调用方的请求形状问题，不是上游故障，
		// 回 400 invalid_request_error（而不是 502 upstream_error）。
		httpx.WriteErrCode(w, http.StatusBadRequest, bce.Error(), "invalid_request_error", contextLengthExceededCode)
		return
	}
	var he *deepai.HTTPError
	if errors.As(err, &he) {
		if json.Valid(he.Body) && len(he.Body) > 0 {
			// 走统一的原始 JSON 写出：Content-Type 与状态码只在 writeRawJSON 一处维护，
			// 避免每个错误分支各拼一遍响应头。写的是 JSON，不是 HTML。
			httpx.WriteRawJSON(w, he.Status, he.Body)
			return
		}
		httpx.WriteErr(w, he.Status, he.Error(), "upstream_error")
		return
	}
	if errors.Is(err, context.Canceled) {
		return
	}
	if errors.Is(err, context.DeadlineExceeded) {
		httpx.WriteErr(w, http.StatusGatewayTimeout, "上游请求超时", "upstream_error")
		return
	}
	httpx.WriteErr(w, http.StatusBadGateway, err.Error(), "upstream_error")
}

// writeAnthropicUpstreamErr 按 Anthropic 错误结构回传上游错误。
func writeAnthropicUpstreamErr(w http.ResponseWriter, err error) {
	var bce *bodyCapError
	if errors.As(err, &bce) {
		writeAnthropicErrCode(w, http.StatusBadRequest, "invalid_request_error", bce.Error(), contextLengthExceededCode)
		return
	}
	var he *deepai.HTTPError
	if errors.As(err, &he) {
		typ := "api_error"
		switch he.Status {
		case http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity:
			typ = "invalid_request_error"
		case http.StatusUnauthorized, http.StatusForbidden:
			typ = "authentication_error"
		case http.StatusTooManyRequests:
			typ = "rate_limit_error"
		}
		writeAnthropicErr(w, he.Status, typ, he.Error())
		return
	}
	if errors.Is(err, context.Canceled) {
		return
	}
	writeAnthropicErr(w, http.StatusBadGateway, "api_error", err.Error())
}

// admissionWait / admissionPoll 是「池里暂时没有空槽」时的排队上限与轮询间隔。
//
// 以前槽位不够就立刻 429（见 docs/performance.md §14：14 号 / 28 并发时
// 成功率只有 48~70%）。短暂排队能把突发流量摊平，又不至于把调用方挂死。
const (
	admissionWait = 2 * time.Second
	admissionPoll = 50 * time.Millisecond
)

// stickyBusyWait 是「粘性账号 409 session_busy」时愿意为保住前缀缓存多等多久的上限。
const stickyBusyWait = 2 * time.Second
