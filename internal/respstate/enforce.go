package respstate

// EnforceOutcome 是 EnforceLimits 的結果分類（與 replayOutcome 對齊）。
type EnforceOutcome int

const (
	EnforceOK      EnforceOutcome = iota // 已通過（可能已自動裁減）
	EnforceTooLong                       // 超限且未允許自動裁減
)

// EnforceLimits 對一段「已經攤平」的 item 序列套用 token 與位元組雙閘：
//
//   - 若 total ≤ limit 且 totalBytes ≤ byteLimit：原樣回傳（不做任何裁減）
//   - 若超限且 allowAuto=false：回傳 EnforceTooLong 與錯誤說明，items 不變
//   - 若超限且 allowAuto=true：呼叫 truncateHistoryByCosts 做中段裁切，
//     回傳裁後的 items；裁後仍超限（極端情況）回 EnforceTooLong。
//
// items 是「Responses item 風格」的 []any：chat.messages、responses.input 經
// 正規化後、或 anthropic 轉 chat 後的 messages，都適用——裁切只看每個 item 的
// 序列化體積，不需要上游語意。
//
// instructions / tools / reserve 是「每輪固定開銷 + 輸出預算」，占用 window。
// 呼叫方若無該項傳 0。
func EnforceLimits(items []any, modelID string, catalogWindow int,
	instructions string, tools any, reserve int, allowAuto bool) ([]any, EnforceOutcome, string) {

	limit := EffectiveContextWindow(modelID, catalogWindow)
	byteLimit := ContextBodyBytes()

	fixedTokens := ItemApproxTokens(instructions)
	fixedBytes := ItemApproxBytes(instructions)
	if tools != nil {
		fixedTokens += ItemApproxTokens(tools)
		fixedBytes += ItemApproxBytes(tools)
	}

	if limit <= 0 && byteLimit <= 0 {
		return items, EnforceOK, ""
	}

	costs := make([]int, len(items))
	byteCosts := make([]int, len(items))
	total, totalBytes := fixedTokens, fixedBytes
	for i, it := range items {
		costs[i] = ItemApproxTokens(it)
		byteCosts[i] = ItemApproxBytes(it)
		total += costs[i]
		totalBytes += byteCosts[i]
	}
	overTokens := limit > 0 && total+reserve > limit
	overBytes := byteLimit > 0 && totalBytes > byteLimit
	if !overTokens && !overBytes {
		return items, EnforceOK, ""
	}

	if !allowAuto {
		return items, EnforceTooLong,
			tooLongMessage(limit, byteLimit, catalogWindow, total, totalBytes, reserve)
	}

	marker := historyTruncMarker()
	out := items
	if overTokens {
		out = truncateHistoryByCosts(out, costs, limit-fixedTokens-reserve, ItemApproxTokens(marker))
	}
	if byteLimit > 0 {
		byteCosts = make([]int, len(out))
		totalBytes = fixedBytes
		for i, it := range out {
			byteCosts[i] = ItemApproxBytes(it)
			totalBytes += byteCosts[i]
		}
		if totalBytes > byteLimit {
			out = truncateHistoryByCosts(out, byteCosts, byteLimit-fixedBytes, ItemApproxBytes(marker))
		}
	}
	remaining, remainingBytes := fixedTokens, fixedBytes
	for _, it := range out {
		remaining += ItemApproxTokens(it)
		remainingBytes += ItemApproxBytes(it)
	}
	if (limit > 0 && remaining+reserve > limit) || (byteLimit > 0 && remainingBytes > byteLimit) {
		return out, EnforceTooLong, "truncation:auto 無法將對話壓至安全範圍：" +
			tooLongMessage(limit, byteLimit, catalogWindow, remaining, remainingBytes, reserve)
	}
	return out, EnforceOK, ""
}
