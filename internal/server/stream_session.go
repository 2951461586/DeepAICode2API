package server

import (
	"net/http"

	"deepaicode2api/internal/gateway"
)

// streamKind 区分流式协议，只影响「提交之后出错」时按什么格式发流内 error 事件。
type streamKind int

const (
	streamOpenAI streamKind = iota
	streamAnthropic
	streamResponses
)

// streamSession 是四条流式路径（chat / messages / responses 透传 / responses 合成）
// 共用的**提交点状态机**。
//
// 为什么要有它：此前四个 handler 各自管理「什么时候写 SSE 头、出错补什么帧、
// 什么时候记 rl.done」，于是：
//   - 同为「上游首帧前就失败」，有的回 200 + SSE error 事件、有的回 HTTP 502；
//   - 流内错误事件三种格式（chat 补 error+[DONE]、responses 两种载荷还不一样）；
//   - 记录口径散在四处的 rl.done(outLen, usage, err)。
//
// 规则收成一条：**向客户端写出第一字节就是提交点**。
//   - 提交之前出错：说明响应头还没发出去，按协议回标准 HTTP 错误信封
//     （writeUpstreamErr / writeAnthropicUpstreamErr，状态码来自 policyFor），
//     客户端仍能按状态码重试；
//   - 提交之后出错：HTTP 状态已固定 200，只能按协议在流内发 error 事件收尾；
//   - 正常结束：补协议终止帧（OpenAI 的 [DONE]），再记一次 rl.done。
//
// SSE 响应头在**第一次真正写数据时**才提交（lazy），所以「上游 200 但首帧前
// 就 EOF/空闲超时」这类已观测故障（2026-12-18 线上 25 条 idle 502）现在能拿到
// 正确的 HTTP 错误码，而不是伪装成 200 的流内错误。
type streamSession struct {
	w         http.ResponseWriter
	rl        reqLog
	kind      streamKind
	sw        *sseWriter
	committed bool
	doneSent  bool
	usage     gateway.Usage
	outLen    int
}

func newStreamSession(w http.ResponseWriter, rl reqLog, kind streamKind) *streamSession {
	return &streamSession{w: w, rl: rl, kind: kind}
}

// addUsage 合并上游 usage（只保留有信息量的那一帧）。
func (ss *streamSession) addUsage(u gateway.Usage) {
	if u.TotalTokens > 0 || u.Cost > 0 {
		ss.usage = u
	}
}

// addOut 累加输出字符数（chatTextLen / 事件增量等口径由调用方传入）。
func (ss *streamSession) addOut(n int) { ss.outLen += n }

// ensureCommitted 在第一次真正写客户端数据时提交 SSE 响应头并置提交位。
func (ss *streamSession) ensureCommitted() *sseWriter {
	if ss.sw == nil {
		ss.sw = newSSEWriter(ss.w)
		ss.committed = true
	}
	return ss.sw
}

// writeRaw 写原始字节（透传帧的 event:/注释行等）并刷新。
func (ss *streamSession) writeRaw(p []byte) {
	sw := ss.ensureCommitted()
	_, _ = ss.w.Write(p)
	sw.flush()
}

func (ss *streamSession) data(raw []byte)               { ss.ensureCommitted().data(raw) }
func (ss *streamSession) event(name string, raw []byte) { ss.ensureCommitted().event(name, raw) }
func (ss *streamSession) sendJSON(event string, v any)  { ss.ensureCommitted().sendJSON(event, v) }

// comment 透传上游心跳注释（`: keep-alive` 之类）。
func (ss *streamSession) comment(line string) { ss.writeRaw([]byte(line + "\n\n")) }

// done 发 OpenAI 的 [DONE] 终止帧（幂等：重复调用只写一次）。
func (ss *streamSession) done() {
	if ss.doneSent {
		return
	}
	ss.ensureCommitted().done()
	ss.doneSent = true
}

// finish 是四条流式路径唯一的收尾入口（emit + 记一次 rl.done）。
//
// err == nil：正常结束。空流也会建立 SSE 响应头（OpenAI 还会补 [DONE]），
// 与旧行为一致。
func (ss *streamSession) finish(err error) {
	if err != nil && !ss.committed {
		// 还没给客户端写过任何字节：回标准 HTTP 错误信封。
		if ss.kind == streamAnthropic {
			writeAnthropicUpstreamErr(ss.w, err)
		} else {
			writeUpstreamErr(ss.w, err)
		}
		ss.rl.done(ss.outLen, ss.usage, err)
		return
	}
	if err == nil {
		ss.ensureCommitted()
	}
	if ss.committed {
		if err != nil {
			switch ss.kind {
			case streamOpenAI:
				if p := jsonEvent(map[string]any{
					"error": map[string]any{"message": err.Error(), "type": "upstream_error"},
				}); p != nil {
					ss.sw.data(p)
				}
			case streamAnthropic:
				// Anthropic 的 error 是终止事件：后面不能再跟 message_delta / message_stop。
				ss.sw.sendJSON("error", map[string]any{
					"type":  "error",
					"error": map[string]any{"type": "api_error", "message": err.Error()},
				})
			case streamResponses:
				if p := jsonEvent(map[string]any{"type": "error", "message": err.Error()}); p != nil {
					ss.sw.event("error", p)
				}
			}
		}
		// OpenAI 的流以 [DONE] 收尾（出错时也补，与历史行为一致；done 幂等）。
		if ss.kind == streamOpenAI {
			ss.done()
		}
	}
	ss.rl.done(ss.outLen, ss.usage, err)
}
