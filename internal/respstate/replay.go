package respstate

import (
	"reflect"

	"deepaicode2api/internal/jsonx"
)

// replayOutcome 是重放结果的语义分类。
type replayOutcome int

const (
	OK       replayOutcome = iota // 已重放（可能已自动裁剪）
	NotFound                      // id 找不到 / 过期 → 400 unsupported_parameter
	TooLong                       // 超过 contextWindow 且未开 truncation:auto → 400
)

// chain 沿 parent 链收集 prevID 及所有祖先（由新到旧）。
//
// 返回 false 表示链不完整：prevID 不存在、或路径上有条目已被 TTL/容量淘汰。
// 这种情况宁可回明确 400，也不送半截历史上去——后者就是「静默失忆」。
func (h *Store) chain(prevID string) ([]*historyEntry, bool) {
	if h == nil || prevID == "" {
		return nil, false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.purgeExpiredLocked()

	limit := h.max + 1 // 任一存活链都不可能比容量上限更长
	chain := make([]*historyEntry, 0, 8)
	seen := make(map[string]struct{}, 8)
	for id := prevID; id != ""; {
		if len(chain) >= limit {
			return nil, false
		}
		if _, dup := seen[id]; dup {
			return nil, false // 环：坏数据时明确失败，不死循环
		}
		seen[id] = struct{}{}
		e := h.entries[id]
		if e == nil {
			return nil, false
		}
		chain = append(chain, e)
		// 检查点自带「本轮之前」的完整序列：再往上的祖先不需要，也不再因它们
		// 被淘汰而判定链断（这正是检查点的价值）。
		if e.snapshot != nil {
			return chain, true
		}
		id = e.parent
	}
	return chain, true
}

// materializeChain 把链还原成「本轮之前」的完整 item 序列与兜底 instructions。
//
// 快照（snapshot）会覆盖之前累积的前缀，所以只要遇到快照就重置基底；
// 条目发布后不再被改写，item 切片可以直接共用（只读）。
func materializeChain(chain []*historyEntry) ([]any, string) {
	var base []any
	for i := len(chain) - 1; i >= 0; i-- { // 由旧到新
		e := chain[i]
		if e.snapshot != nil {
			base = append([]any(nil), e.snapshot...)
		}
		base = append(base, e.input...)
		base = append(base, e.output...)
	}
	var instructions string
	for _, e := range chain { // 由新到旧：取最近的非空 instructions
		if e.instructions != "" {
			instructions = e.instructions
			break
		}
	}
	return base, instructions
}

// historyOverlap 返回「in 的前缀与 base 的后缀重叠」的项目数。
//
// 用于识别客户端重送历史：
//   - k == len(base)：完整重送（连开头一起送）；
//   - 0 < k < len(base)：部分重送（只带尾段）；
//   - k == 0：新回合，基底全部保留。
//
// 重叠必须贴住 base 的末尾；由前往后扫，第一个命中即最大重叠。
// 成本按两道上限处理：首项比对最多走一遍 base，整段验证最多 16 次，
// 避免病态数据把热路径拖成 O(n×m)。
func historyOverlap(in, base []any) int {
	if len(in) == 0 || len(base) == 0 {
		return 0
	}
	const maxChecks = 16 // 整段验证次数上限
	checks := 0
	for j := 0; j < len(base); j++ {
		k := len(base) - j
		if k > len(in) {
			continue // 这一段比 in 还长：不可能全落在 in 的前缀里
		}
		if !reflect.DeepEqual(in[0], base[j]) {
			continue
		}
		if checks++; checks > maxChecks {
			break
		}
		match := true
		for i := 1; i < k; i++ {
			if !reflect.DeepEqual(in[i], base[j+i]) {
				match = false
				break
			}
		}
		if match {
			return k
		}
	}
	return 0
}

// Replay 把 previous_response_id 指向的历史重组进当前请求。
//
// 成功时：payload.input 被换成完整历史、previous_response_id 被移除、
// 必要时补回最初的 instructions；返回 OK。
// 找不到 / 已过期 / 链上缺一环 → NotFound（调用方回 400 unsupported_parameter）。
//
// 若有效窗口 > 0 且重放后的链超过上限：
//   - payload["truncation"] == "auto"：裁掉最旧的中段轮次（保留开头系统/首条消息
//     与最近可容纳范围），照常送上游，回 OK。
//   - 否则：不改动 payload，回 TooLong 与明确消息（调用方回 400），
//     绝不静默砍历史——那正是「失忆」的根源。
func (h *Store) Replay(payload map[string]any, prevID, modelID string, contextWindow int) (replayOutcome, string) {
	chain, ok := h.chain(prevID)
	if !ok {
		return NotFound, ""
	}
	base, inherited := materializeChain(chain)
	in := InputItems(payload)

	// 用最大后缀重叠去重：k=0 等同不重叠（新回合），k=len(base) 等同完整重送。
	k := historyOverlap(in, base)
	merged := make([]any, 0, len(base)+len(in)-k+4)
	merged = append(merged, base[:len(base)-k]...)
	merged = append(merged, in...)

	// 有效窗口按 issue #7 的 40k 上限（见 EffectiveContextWindow）。
	limit := EffectiveContextWindow(modelID, contextWindow)
	byteLimit := ContextBodyBytes()
	instructions := jsonx.StrOf(payload["instructions"])
	if instructions == "" {
		instructions = inherited
	}
	// 固定开销＝instructions + tools 定义：两者每轮都随请求送上去，都占上下文。
	fixedTokens := ItemApproxTokens(instructions)
	fixedBytes := ItemApproxBytes(instructions)
	if tools, ok := payload["tools"]; ok {
		fixedTokens += ItemApproxTokens(tools)
		fixedBytes += ItemApproxBytes(tools)
	}
	// 输出预算：客户端要求的 max_output_tokens 也要在窗口内。
	reserve := 0
	if n := jsonx.IntOf(payload["max_output_tokens"]); n > 0 {
		reserve = n
	}
	if limit > 0 || byteLimit > 0 {
		costs := make([]int, len(merged))
		byteCosts := make([]int, len(merged))
		total, totalBytes := fixedTokens, fixedBytes
		for i, it := range merged {
			costs[i] = ItemApproxTokens(it)
			byteCosts[i] = ItemApproxBytes(it)
			total += costs[i]
			totalBytes += byteCosts[i]
		}
		overTokens := limit > 0 && total+reserve > limit
		overBytes := byteLimit > 0 && totalBytes > byteLimit
		if overTokens || overBytes {
			if jsonx.StrOf(payload["truncation"]) != "auto" {
				return TooLong, tooLongMessage(limit, byteLimit, contextWindow, total, totalBytes, reserve)
			}
			marker := historyTruncMarker()
			if overTokens {
				merged = truncateHistoryByCosts(merged, costs, limit-fixedTokens-reserve, ItemApproxTokens(marker))
			}
			if byteLimit > 0 {
				// token 裁剪可能已经把请求体压到字节上限下，重新量一次再决定。
				byteCosts = make([]int, len(merged))
				totalBytes = fixedBytes
				for i, it := range merged {
					byteCosts[i] = ItemApproxBytes(it)
					totalBytes += byteCosts[i]
				}
				if totalBytes > byteLimit {
					merged = truncateHistoryByCosts(merged, byteCosts, byteLimit-fixedBytes, ItemApproxBytes(marker))
				}
			}
			// 重算裁剪后的实际规模（含插入的说明消息）。
			// 整数累加（不是字符串拼接）：ast-grep 的 string-concat-in-loop
			// 按 `+=` 匹配，这里会误报；见 .pi-lens.json 的 ignorePaths。
			remaining, remainingBytes := fixedTokens, fixedBytes
			for _, it := range merged {
				remaining += ItemApproxTokens(it)
				remainingBytes += ItemApproxBytes(it)
			}
			if (limit > 0 && remaining+reserve > limit) || (byteLimit > 0 && remainingBytes > byteLimit) {
				return TooLong, "truncation:auto 無法將對話壓至安全範圍：" +
					tooLongMessage(limit, byteLimit, contextWindow, remaining, remainingBytes, reserve)
			}
		}
	}

	payload["input"] = merged
	if jsonx.StrOf(payload["instructions"]) == "" && inherited != "" {
		payload["instructions"] = inherited
	}
	delete(payload, "previous_response_id")
	return OK, ""
}

// reserveNote 把「为 max_output_tokens 预留」的说明拼进错误消息（未预留时为空串）。
func reserveNote(reserve int) string {
	if reserve <= 0 {
		return ""
	}
	return "（已為 max_output_tokens 預留 " + itoaApprox(reserve) + " tokens）"
}
