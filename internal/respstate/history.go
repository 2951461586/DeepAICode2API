// Package respstate 实现 /v1/responses 的服务端对话历史暂存与重放。
//
// 背景：客户端携带 previous_response_id 续接时，网关的 chat/completions 合成路径
// 本身无状态。本包在进程内记录每轮增量 input 与 output（按 response id 索引并维护
// parent 链），收到 previous_response_id 时沿链重组完整 input 再送上游；每
// historyCheckpointEvery 轮存一份完整检查点，避免 O(轮数²) 内存膨胀并防止父条目
// 被淘汰导致整链失效。
//
// 文件划分：
//   - history.go   Store 存储、检查点、TTL/容量淘汰与基础序列化工具
//   - replay.go    parent 链还原、历史重叠去重与 Replay 主流程
//   - truncate.go  中段裁剪与孤儿 function_call_output 清理
//   - budget.go    按模型有效上下文上限、请求体字节闸门与 token/字节估算
//
// 本包不依赖 internal/server，可脱离 HTTP 层单独测试。
package respstate

import (
	"encoding/json"
	"sync"
	"time"

	"deepaicode2api/internal/configenv"
)

// historyCheckpointEvery 是检查点间隔（轮）。
//
// 太小则快照占用接近全量存；太大则链遍历变长且父条目被淘汰易断链。
// 8 让「最坏遍历 8 步」与「额外内存 ≈ 1/8 全量」同时成立。
const historyCheckpointEvery = 8

// historyEntry 是一轮已完成的 Responses 交互。
//
// input / output 只存本轮增量，之前的历史由 parent 链还原；
// snapshot 是检查点（本轮之前的完整 item 序列，可能为 nil）。
type historyEntry struct {
	id           string
	parent       string // 上一轮的 response id；空表示链的起点
	input        []any  // 本轮新增的 input（Responses item 格式）
	instructions string
	output       []any // 本轮助手输出 item
	createdAt    time.Time
	depth        int   // 链深（根为 0），决定是否造检查点
	snapshot     []any // 检查点：本轮之前的完整 item 序列（可能为 nil）
	bytes        int64 // 条目体积估算，供容量水位用
}

// Turn 是单轮请求送出前的输入快照，响应完成后连同输出写入暂存。
//
// Input 必须是本轮新增项目：调用方在重放改写 payload 之前就要取出，
// 否则存进去的是重放后的整条历史。
type Turn struct {
	Input        []any
	Instructions string
	Parent       string // 请求里的 previous_response_id（续接时）
}

// Remember 把这轮的增量输入与输出写入暂存。
func (h *Store) Remember(turn *Turn, respID string, output []any) {
	if h == nil || turn == nil || respID == "" {
		return
	}
	h.put(respID, &historyEntry{
		parent:       turn.Parent,
		input:        turn.Input,
		instructions: turn.Instructions,
		output:       cloneAnySlice(output),
	})
}

// Store 是并发安全的对话历史暂存。
type Store struct {
	mu        sync.RWMutex
	entries   map[string]*historyEntry
	order     []string // 插入顺序，供容量淘汰
	ttl       time.Duration
	max       int
	maxBytes  int64
	usedBytes int64
	now       func() time.Time // 测试可注入

	// checkpointEvery 是检查点间隔（0 = 不造检查点，仅测试用）。
	checkpointEvery int
}

// NewFromEnv 从环境变量构造暂存。
//
// DEEPAI2API_HISTORY_TTL_HOURS   历史存活小时数（默认 24，0/负数用默认）。
// DEEPAI2API_HISTORY_MAX_ENTRIES 最多保留轮次（默认 500，0/负数用默认）。
func NewFromEnv() *Store {
	ttlH := configenv.PositiveInt("DEEPAI2API_HISTORY_TTL_HOURS", 24)
	max := configenv.PositiveInt("DEEPAI2API_HISTORY_MAX_ENTRIES", 500)
	return New(time.Duration(ttlH)*time.Hour, max)
}

func New(ttl time.Duration, max int) *Store {
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	if max <= 0 {
		max = 500
	}
	return &Store{
		entries:         map[string]*historyEntry{},
		ttl:             ttl,
		max:             max,
		maxBytes:        64 << 20,
		now:             time.Now,
		checkpointEvery: historyCheckpointEvery,
	}
}

// put 存入一轮交互；同 id 重复存入为覆盖。
func (h *Store) put(id string, e *historyEntry) {
	if h == nil || id == "" || e == nil {
		return
	}
	e.id = id
	if e.createdAt.IsZero() {
		e.createdAt = h.now()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.purgeExpiredLocked()

	// 链深与检查点都要看父条目，只能在锁内算。
	if parent := h.entries[e.parent]; parent != nil {
		e.depth = parent.depth + 1
		if e.snapshot == nil && h.checkpointEvery > 0 && e.depth%h.checkpointEvery == 0 {
			e.snapshot = h.itemsBefore(e)
		}
	}
	e.bytes = historyEntryBytes(e)
	if e.bytes > h.maxBytes {
		return // 单条过大：不写入（不挤掉已有条目）
	}
	if old := h.entries[id]; old != nil {
		h.usedBytes -= old.bytes
	} else {
		h.order = append(h.order, id)
	}
	h.entries[id] = e
	h.usedBytes += e.bytes
	for len(h.order) > h.max || h.usedBytes > h.maxBytes {
		oldest := h.order[0]
		h.order = h.order[1:]
		if old := h.entries[oldest]; old != nil {
			h.usedBytes -= old.bytes
			delete(h.entries, oldest)
		}
	}
}

func (h *Store) purgeExpiredLocked() {
	now := h.now()
	kept := h.order[:0]
	for _, id := range h.order {
		e := h.entries[id]
		if e == nil || now.Sub(e.createdAt) > h.ttl {
			if e != nil {
				h.usedBytes -= e.bytes
			}
			delete(h.entries, id)
			continue
		}
		kept = append(kept, id)
	}
	h.order = kept
}

// itemsBefore 返回 e 之前的完整 item 序列（供造检查点用，调用方须持有 h.mu）。
func (h *Store) itemsBefore(e *historyEntry) []any {
	var newer []*historyEntry // 由新到旧，不含 e
	cur := h.entries[e.parent]
	for i := 0; cur != nil && i <= h.max; i++ { // 有界：链不可能比容量更长
		if cur.snapshot != nil {
			out := append([]any(nil), cur.snapshot...)
			out = appendEntryItems(out, cur)
			return appendReversedEntryItems(out, newer)
		}
		newer = append(newer, cur)
		cur = h.entries[cur.parent]
	}
	return appendReversedEntryItems(make([]any, 0, 16), newer)
}

func appendEntryItems(out []any, e *historyEntry) []any {
	out = append(out, e.input...)
	return append(out, e.output...)
}

func appendReversedEntryItems(out []any, entries []*historyEntry) []any {
	for j := len(entries) - 1; j >= 0; j-- {
		out = appendEntryItems(out, entries[j])
	}
	return out
}

// historyEntryBytes 估算条目序列化后的字节数（容量水位用，不做全量 Marshal）。
func historyEntryBytes(e *historyEntry) int64 {
	if e == nil {
		return 0
	}
	return 64 + int64(len(e.id)+len(e.parent)+len(e.instructions)) +
		jsonBytesOf(e.input) + jsonBytesOf(e.output) + jsonBytesOf(e.snapshot)
}

func jsonBytesOf(v any) int64 {
	switch t := v.(type) {
	case nil:
		return 4 // null
	case string:
		return int64(len(t)) + 2
	case bool:
		return 5
	case float64, int, int64:
		return 8
	case []any:
		n := int64(2)
		for _, it := range t {
			n += jsonBytesOf(it) + 1
		}
		return n
	case map[string]any:
		n := int64(2)
		for k, val := range t {
			n += int64(len(k)) + 3 + jsonBytesOf(val) + 1
		}
		return n
	default:
		return 16
	}
}

// Len 供测试与监控使用。
func (h *Store) Len() int {
	if h == nil {
		return 0
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.entries)
}

// InputItems 把 payload.input 归一化成 Responses item 切片（深拷贝）。
func InputItems(payload map[string]any) []any {
	switch v := payload["input"].(type) {
	case []any:
		return cloneAnySlice(v)
	case string:
		return []any{map[string]any{"type": "message", "role": "user", "content": v}}
	}
	return nil
}

// cloneAnySlice 用 JSON 往返做深拷贝；input/output item 都是纯 JSON 值。
func cloneAnySlice(in []any) []any {
	if in == nil {
		return nil
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return append([]any(nil), in...)
	}
	var out []any
	if err := json.Unmarshal(raw, &out); err != nil {
		return append([]any(nil), in...)
	}
	return out
}
