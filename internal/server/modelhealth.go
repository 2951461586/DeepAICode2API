package server

import (
	"errors"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"deepaicode2api/internal/deepai"
)

// --- 上游能力事实（模型可用性） ---
//
// 上游 `/deepai_code/models` 是**承诺**，不是事实：2026-12-18 线上把
// `nemotron-3.5-lightning-free` 树为 default，却在约 2 小时内返回 24 次
// 400 model_not_found（"Model '…' is not available on this endpoint."），
// `subq-savant-1.4` 则确定性不可用。把这类拒绝当普通客户端 400 原样回传，
// 客户端只能盲重试，默认模型也会一直往不可用的模型上引。
//
// 2026-12-25 再次踩到（v0.3.20 上线后重启，canary 直接红）：原来是「5 分钟内 2 次失败」
// 才记不可用，而 canary 每 15 分钟才一轮、每次只算 1 次失败——计数窗口早就过期，
// 永远凑不够 2 次，默认模型不降级、healthz 一直 canary_ok=false。
// 现在按「明确拒绝即事实」：一次 `not available on this endpoint` 就进不可用窗口，
// TTL 45 分钟（≥ 3 个 canary 周期，不会在两次自检之间悄悄过期）；
// 任一次成功（含用户显式调用该模型）立刻清零恢复。

const (
	// modelUnavailTTL 是不可用结论的时效：必须明显大于 canary 的 15 分钟周期，
	// 否则事实会在下一轮自检前过期，默认模型又被指回坏模型。
	modelUnavailTTL = 45 * time.Minute
)

type modelAvailEntry struct {
	until   time.Time
	lastErr string
}

// modelAvail 是进程内的模型可用性事实表（零值可用）。
type modelAvail struct {
	mu    sync.Mutex
	items map[string]*modelAvailEntry
}

// noteFail 记录一次「上游明确称该模型不可用」。
// 该错误是确定性的（HTTP 400 + model_not_found），一次即事实，不留观察窗口。
func (m *modelAvail) noteFail(model string, now time.Time, msg string) {
	model = strings.TrimSpace(model)
	if model == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.items == nil {
		m.items = map[string]*modelAvailEntry{}
	}
	m.items[model] = &modelAvailEntry{until: now.Add(modelUnavailTTL), lastErr: msg}
}

// noteOK 在成功一次后清掉记录（包括不可用结论）——间歇性不可用会自己恢复。
func (m *modelAvail) noteOK(model string) {
	m.mu.Lock()
	delete(m.items, model)
	m.mu.Unlock()
}

// unavailable 报告模型当前是否在不可用窗口内。
func (m *modelAvail) unavailable(model string) bool {
	return m.unavailableAt(model, time.Now())
}

func (m *modelAvail) unavailableAt(model string, now time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.items[model]
	return e != nil && now.Before(e.until)
}

// snapshot 返回当前处于不可用窗口内的模型（按 ID 排序），供 /healthz 事实展示。
func (m *modelAvail) snapshot(now time.Time) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, 0, len(m.items))
	for id, e := range m.items {
		if now.Before(e.until) {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

// asModelUnavailable 报告错误是否是上游「模型在该端点不可用」的明确拒绝。
//
// 判据来自线上实测原文：HTTP 400 + code=model_not_found +
// "Model '…' is not available on this endpoint."（2026-12-18）。
func asModelUnavailable(err error) (string, bool) {
	var he *deepai.HTTPError
	if errors.As(err, &he) && he.Status == http.StatusBadRequest {
		msg := he.Error()
		if he.Code() == "model_not_found" || strings.Contains(msg, "is not available on this endpoint") {
			return msg, true
		}
	}
	return "", false
}

// noteModelOutcome 把一次推理请求的错误/成功折算成模型可用性事实。
func (s *Server) noteModelOutcome(model string, err error) {
	if strings.TrimSpace(model) == "" {
		return
	}
	if err == nil {
		s.modelAvail.noteOK(model)
		return
	}
	if msg, ok := asModelUnavailable(err); ok {
		s.modelAvail.noteFail(model, time.Now(), msg)
	}
}

// UnavailableModels 返回当前被上游明确判为不可用（窗口内）的模型 ID。
func (s *Server) UnavailableModels() []string {
	return s.modelAvail.snapshot(time.Now())
}
