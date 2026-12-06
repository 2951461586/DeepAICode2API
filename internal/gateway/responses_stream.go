package gateway

import (
	"sort"
	"strings"
	"time"

	"deepaicode2api/internal/jsonx"
)

// --- Responses 流事件生成器 ---

// ResponsesStreamWriter 把 OpenAI Chat Completions 增量流翻译为 OpenAI Responses
// SSE 事件序列。与 AnthropicBlockWriter 对称：通过 send 回调输出事件，不依赖 HTTP 层。
type ResponsesStreamWriter struct {
	send          func(event string, v any)
	model         string
	respID        string
	createdAt     int64
	outputIndex   int
	textItemID    string
	textBuf       strings.Builder
	textOpen      bool
	reasoningOpen bool
	reasoningID   string
	reasoningBuf  strings.Builder
	toolItems     map[int]*responsesToolState
	// output 按 output_index 记录最终条目：关闭顺序（文本 → 推理 → 工具）与
	// output_index 不一定同序（上游可能先发工具再发文本），发出前必须按
	// index 排序，否则 response.output 的顺序与流里报的 output_index 矛盾。
	output []responsesOutputItem
}

// responsesOutputItem 是最终 response.output 的一项（带排序键）。
type responsesOutputItem struct {
	index int
	item  map[string]any
}

type responsesToolState struct {
	itemID   string
	callID   string
	name     string
	args     strings.Builder
	index    int
	finished bool
}

// NewResponsesStreamWriter 构造一个 Responses 流事件生成器。
func NewResponsesStreamWriter(model string, send func(event string, v any)) *ResponsesStreamWriter {
	return &ResponsesStreamWriter{
		send:      send,
		model:     model,
		respID:    newID("resp"),
		createdAt: time.Now().Unix(),
		toolItems: map[int]*responsesToolState{},
		output:    []responsesOutputItem{},
	}
}

func (g *ResponsesStreamWriter) emit(event string, v map[string]any) {
	v["type"] = event
	g.send(event, v)
}

func (g *ResponsesStreamWriter) response(status string, usage Usage) map[string]any {
	resp := map[string]any{
		"id": g.respID, "object": "response", "created_at": g.createdAt,
		"status": status, "model": g.model,
		"output":              g.sortedOutput(),
		"output_text":         g.textBuf.String(),
		"parallel_tool_calls": true,
		"tool_choice":         "auto",
		"tools":               []any{},
	}
	if usage.TotalTokens > 0 {
		resp["usage"] = map[string]any{
			"input_tokens":          usage.PromptTokens,
			"output_tokens":         usage.CompletionTokens,
			"total_tokens":          usage.TotalTokens,
			"input_tokens_details":  map[string]any{"cached_tokens": usage.CachedTokens},
			"output_tokens_details": map[string]any{"reasoning_tokens": usage.ReasoningTokens},
		}
	}
	return resp
}

// sortedOutput 按 output_index 返回最终输出条目（不改动内部切片）。
func (g *ResponsesStreamWriter) sortedOutput() []any {
	items := make([]responsesOutputItem, len(g.output))
	copy(items, g.output)
	sort.SliceStable(items, func(i, j int) bool { return items[i].index < items[j].index })
	out := make([]any, len(items))
	for i, it := range items {
		out[i] = it.item
	}
	return out
}

// Created 发出初始 response.created 事件。
func (g *ResponsesStreamWriter) Created() {
	g.emit("response.created", map[string]any{
		"response": g.response("in_progress", Usage{}),
	})
}

// Reasoning 追加一段思考摘要增量。
func (g *ResponsesStreamWriter) Reasoning(delta string) {
	if !g.reasoningOpen {
		g.closeText()
		g.reasoningOpen = true
		g.reasoningID = newID("rs")
		g.emit("response.output_item.added", map[string]any{
			"output_index": g.outputIndex,
			"item": map[string]any{
				"id": g.reasoningID, "type": "reasoning", "status": "in_progress",
				"summary": []any{},
			},
		})
		g.emit("response.reasoning_summary_part.added", map[string]any{
			"item_id": g.reasoningID, "output_index": g.outputIndex, "summary_index": 0,
			"part": map[string]any{"type": "summary_text", "text": ""},
		})
	}
	g.reasoningBuf.WriteString(delta)
	g.emit("response.reasoning_summary_text.delta", map[string]any{
		"item_id": g.reasoningID, "output_index": g.outputIndex, "summary_index": 0,
		"delta": delta,
	})
}

// TextDelta 追加一段正文增量。
func (g *ResponsesStreamWriter) TextDelta(delta string) {
	if !g.textOpen {
		g.closeReasoning()
		g.textOpen = true
		g.textItemID = newID("msg")
		g.emit("response.output_item.added", map[string]any{
			"output_index": g.outputIndex,
			"item": map[string]any{
				"id": g.textItemID, "type": "message", "status": "in_progress",
				"role": "assistant", "content": []any{},
			},
		})
		g.emit("response.content_part.added", map[string]any{
			"item_id": g.textItemID, "output_index": g.outputIndex, "content_index": 0,
			"part": map[string]any{"type": "output_text", "text": "", "annotations": []any{}},
		})
	}
	g.textBuf.WriteString(delta)
	g.emit("response.output_text.delta", map[string]any{
		"item_id": g.textItemID, "output_index": g.outputIndex, "content_index": 0,
		"delta": delta,
	})
}

// ToolCall 追加一段函数调用增量（支持按 idx 并行交错分片）。
func (g *ResponsesStreamWriter) ToolCall(idx int, id, name, args string) {
	g.closeText()
	state, ok := g.toolItems[idx]
	if !ok {
		state = &responsesToolState{
			itemID: newID("fc"),
			callID: jsonx.FirstString(id, newID("call")),
			name:   name,
			index:  g.outputIndex,
		}
		g.toolItems[idx] = state
		g.outputIndex++
		g.emit("response.output_item.added", map[string]any{
			"output_index": state.index,
			"item": map[string]any{
				"id": state.itemID, "type": "function_call", "status": "in_progress",
				"call_id": state.callID, "name": state.name, "arguments": "",
			},
		})
	}
	if name != "" && state.name == "" {
		state.name = name
	}
	if args != "" {
		state.args.WriteString(args)
		g.emit("response.function_call_arguments.delta", map[string]any{
			"item_id": state.itemID, "output_index": state.index, "delta": args,
		})
	}
}

func (g *ResponsesStreamWriter) closeReasoning() {
	if !g.reasoningOpen {
		return
	}
	g.reasoningOpen = false
	text := g.reasoningBuf.String()
	item := map[string]any{
		"id": g.reasoningID, "type": "reasoning", "status": "completed",
		"summary": []any{map[string]any{"type": "summary_text", "text": text}},
	}
	g.output = append(g.output, responsesOutputItem{index: g.outputIndex, item: item})
	g.emit("response.reasoning_summary_text.done", map[string]any{
		"item_id": g.reasoningID, "output_index": g.outputIndex, "summary_index": 0, "text": text,
	})
	g.emit("response.output_item.done", map[string]any{
		"output_index": g.outputIndex, "item": item,
	})
	g.outputIndex++
}

func (g *ResponsesStreamWriter) closeText() {
	if !g.textOpen {
		g.closeReasoning()
		return
	}
	g.textOpen = false
	text := g.textBuf.String()
	item := map[string]any{
		"id": g.textItemID, "type": "message", "status": "completed",
		"role":    "assistant",
		"content": []any{map[string]any{"type": "output_text", "text": text, "annotations": []any{}}},
	}
	g.output = append(g.output, responsesOutputItem{index: g.outputIndex, item: item})
	g.emit("response.output_text.done", map[string]any{
		"item_id": g.textItemID, "output_index": g.outputIndex, "content_index": 0, "text": text,
	})
	g.emit("response.content_part.done", map[string]any{
		"item_id": g.textItemID, "output_index": g.outputIndex, "content_index": 0,
		"part": map[string]any{"type": "output_text", "text": text, "annotations": []any{}},
	})
	g.emit("response.output_item.done", map[string]any{
		"output_index": g.outputIndex, "item": item,
	})
	g.outputIndex++
}

func (g *ResponsesStreamWriter) closeTools() {
	// map 迭代顺序是随机的；最终 response.output 必须按 output_index 排列，
	// 否则并行工具调用的输出顺序会随机变化。
	idxs := make([]int, 0, len(g.toolItems))
	for idx := range g.toolItems {
		idxs = append(idxs, idx)
	}
	sort.Ints(idxs)
	for _, idx := range idxs {
		state := g.toolItems[idx]
		if state.finished {
			continue
		}
		state.finished = true
		args := state.args.String()
		item := map[string]any{
			"id": state.itemID, "type": "function_call", "status": "completed",
			"call_id": state.callID, "name": state.name, "arguments": args,
		}
		g.output = append(g.output, responsesOutputItem{index: state.index, item: item})
		g.emit("response.function_call_arguments.done", map[string]any{
			"item_id": state.itemID, "output_index": state.index, "arguments": args,
		})
		g.emit("response.output_item.done", map[string]any{
			"output_index": state.index, "item": item,
		})
	}
}

// Fail 在流中途出错时发出 error 事件。
func (g *ResponsesStreamWriter) Fail(err error) {
	g.emit("error", map[string]any{"message": err.Error()})
}

// Complete 关闭所有未结束输出项、发出 response.completed，并返回最终 response 对象供历史暂存使用。
func (g *ResponsesStreamWriter) Complete(usage Usage) map[string]any {
	g.closeText()
	g.closeReasoning()
	g.closeTools()
	resp := g.response("completed", usage)
	g.emit("response.completed", map[string]any{
		"response": resp,
	})
	return resp
}
