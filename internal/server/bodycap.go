package server

import (
	"fmt"

	"deepaicode2api/internal/respstate"
	"deepaicode2api/internal/store"
)

// bodyCapError 表示请求体撞上网关侧安全上限，且控制台把处置设成了 reject。
//
// 单独成一个错误类型（而不是普通 error）的原因：它必须在三处被识别成 400，
// 而不是被当成上游故障：
//   - writeUpstreamErr / writeAnthropicUpstreamErr（回给客户端的文案）
//   - StatusOf（请求日志里的状态码）
//
// 否则控制台会把这些请求记成 502，与真正的代理故障混在一起。
type bodyCapError struct {
	Bytes int
	Limit int
}

// contextLengthExceededCode 是 OpenAI 兼容客户端用来识别「上下文超限」并触发
// 自动压缩的标准错误码；网关此前回的是数字 400，客户端认不出只能盲重试
// （2026-12-18 线上：392 条 400 里 24% 是同一请求体的重复重试）。
const contextLengthExceededCode = "context_length_exceeded"

func (e *bodyCapError) Error() string {
	return fmt.Sprintf("请求体 %d 字节超过网关上下文安全上限 %d 字节：上游在约 196 KB 起会静默丢掉开头的 system 与历史"+
		"（issue #7），表现为 Agent 反复重跑同一批工具调用（issue #16）。请压缩历史 / 减少 tools 后重试。"+
		"This conversation exceeds the context window — compact the conversation history and retry.", e.Bytes, e.Limit)
}

// bodyCapReached 判断本次出站请求体是否超限且需要拒绝。
//
// 模式语义（settings.BodyCapMode）：
//   - reject（默认）：超过上限直接 400，不把一个已知会被上游截断的请求送上去；
//   - warn：不拦，只在达到 90% 时由 reqlog 打 body_near_cap 标记 + 告警。
//
// limit <= 0 表示关闭这道闸门（ContextBodyBytes 支持显式关闭）。
// anthropicText 是给 Anthropic 协议客户端的文案。
//
// 必须以 Anthropic 原生的 "prompt is too long: N > M maximum" 措辞开头：claude-cli
// 只认 `prompt is too long`（或 `capability_rejected: prompt_too_long`）来触发自动
// 压缩，给它 context_length_exceeded 它会原样重试同一请求体（2026-12-29 线上：
// 79 条 claude-cli 400、8 组重复请求体，同 body 最多重试 4 次）。
func (e *bodyCapError) anthropicText() string {
	return fmt.Sprintf("prompt is too long: %d bytes > %d bytes maximum. %s", e.Bytes, e.Limit, e.Error())
}

func bodyCapReached(settings store.Settings, body []byte) error {
	if settings.BodyCapMode != store.BodyCapReject {
		return nil
	}
	limit := respstate.ContextBodyBytes()
	if limit <= 0 || len(body) <= limit {
		return nil
	}
	return &bodyCapError{Bytes: len(body), Limit: limit}
}
