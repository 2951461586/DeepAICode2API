package respstate

import "deepaicode2api/internal/jsonx"

// truncateHistoryWithCosts 是 truncateHistoryByCosts 的 token 便捷封装。
//
// budget 是「可分配给对话 item 的 token 预算」，调用方已扣除 instructions /
// tools；说明消息自身的 token 由本函数再扣。costs 由调用方一次算好，避免同一批
// item 被反复 JSON 序列化。
func truncateHistoryWithCosts(items []any, costs []int, budget int) []any {
	return truncateHistoryByCosts(items, costs, budget, ItemApproxTokens(historyTruncMarker()))
}

// truncateHistoryByCosts 裁掉最旧的中段轮次：保留开头（系统消息 + 第一条
// 用户消息，通常是重要背景）与最近可容纳的尾段；中间插入一条说明消息。
//
// costs 的单位由调用方决定（token 或字节）；markerCost 是同一单位的说明消息成本。
// 用同一份裁剪逻辑服务两道闸门（token 估算 + 请求体字节），避免两份实现走样。
func truncateHistoryByCosts(items []any, costs []int, budget, markerCost int) []any {
	if budget <= 0 || len(items) <= 2 {
		return items
	}
	if len(costs) != len(items) { // 防御：调用方长度不符时自行估算
		costs = make([]int, len(items))
		for i, it := range items {
			costs[i] = ItemApproxTokens(it)
		}
	}
	marker := historyTruncMarker()
	// 说明消息也占预算：不先扣掉，裁剪结果会刚好超出预算，让 replay 误判压不下去。
	avail := budget - markerCost
	if avail < 1 {
		avail = 1
	}
	// head = 开头连续的 system 消息，再加上第一条非 system 消息。
	headEnd := 0
	for headEnd < len(items) {
		m, ok := items[headEnd].(map[string]any)
		if !ok || jsonx.StrOf(m["role"]) != "system" {
			break
		}
		headEnd++
	}
	if headEnd < len(items) {
		headEnd++
	}
	used := 0
	for _, c := range costs[:headEnd] {
		used += c
	}

	// tail = 由最新往回，尽可能容纳。
	tailStart := len(items)
	for tailStart > headEnd {
		c := costs[tailStart-1]
		if used+c > avail {
			break
		}
		used += c
		tailStart--
	}
	if tailStart >= len(items) {
		tailStart = len(items) - 1 // 至少保留最新一条
	}
	if tailStart < headEnd {
		tailStart = headEnd
	}

	out := make([]any, 0, headEnd+(len(items)-tailStart)+1)
	out = append(out, items[:headEnd]...)
	out = append(out, marker)
	out = append(out, items[tailStart:]...)
	return dropOrphanToolOutputs(out)
}

// historyTruncMarker 是插入裁剪处的说明消息。
//
// 必须用 user role：上游会拒绝「system 出现在非首条」的请求体。
func historyTruncMarker() map[string]any {
	return map[string]any{
		"type": "message", "role": "user",
		"content": "（中間的對話歷史因超過上下文長度已由網關自動省略）",
	}
}

// dropOrphanToolOutputs 丢掉「工具调用已被裁掉」的 function_call_output。
//
// Responses 的 function_call / function_call_output 以 call_id 成对；裁剪按
// item 边界切，可能把两者分到不同侧。上游要求 tool 消息紧跟在带 tool_calls 的
// assistant 之后，孤立的 tool 消息会 400。判断按位置而非全局集合：中间插入的
// user 说明消息同样会打断 assistant 的 tool_calls 链。
func dropOrphanToolOutputs(items []any) []any {
	if len(items) == 0 {
		return items
	}
	// active = 上一条 assistant 消息（含被合并的连续 function_call）带的 call_id。
	active := make(map[string]struct{}, 4)
	reset := func() { active = make(map[string]struct{}, 4) }
	out := items[:0]
	for _, it := range items {
		m, ok := it.(map[string]any)
		if !ok {
			reset() // 纯字符串 item 会变成 user 消息
			out = append(out, it)
			continue
		}
		switch jsonx.StrOf(m["type"]) {
		case "function_call":
			if id := toolCallID(m); id != "" {
				active[id] = struct{}{}
			}
		case "function_call_output":
			if _, ok := active[toolCallID(m)]; !ok {
				continue // 配对的 function_call 已被裁掉：丢掉，否则上游 400
			}
		case "message", "":
			if jsonx.StrOf(m["role"]) != "system" {
				reset()
			}
		}
		out = append(out, it)
	}
	return out
}

// toolCallID 取 function_call / function_call_output 的配对 id；
// 与 gateway 的 FirstString(call_id, id) 保持同一套回退规则。
func toolCallID(m map[string]any) string {
	if id := jsonx.StrOf(m["call_id"]); id != "" {
		return id
	}
	return jsonx.StrOf(m["id"])
}
