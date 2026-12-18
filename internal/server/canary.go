package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"deepaicode2api/internal/deepai"
	"deepaicode2api/internal/logx"
)

// --- 上游端到端自检（canary） ---
//
// 为什么需要：车道门槛收紧（426）、请求体形状变更（400）、上游协议改动、
// 全池被按出口判 VPN —— 这四类事件在此之前只能靠「用户请求失败」或人工
// 例行扫描发现（changes 里十几次同步记录都是这个动作）。号池健康度口径
// （poolSnapshot）只看账号状态与本进程见过的错误，答不了「现在还跑得通吗」。
//
// 做法：每 15 分钟借号池发一次**免费模型**的最小请求（不消耗 Theos），
// 走与真实请求完全相同的路径（选号 → 签到 → 出口 → 车道 → 协议），
// 结果进 /healthz 的 canary_* 字段。没有可用账号或全池忙时跳过，不刷新结论。

const (
	// CanaryInterval 是自检周期。15 分钟足够在「上游变更」与「噪声」之间取平衡，
	// 每次只有一个免费请求。
	CanaryInterval = 15 * time.Minute
	// canaryBudget 是单次自检的整体预算（含签到与出口冷启动）。
	canaryBudget = 45 * time.Second
	// CanaryFirstDelay 让首轮避开启动时的目录拉取与连接预热。
	CanaryFirstDelay = 45 * time.Second
	// canaryPrompt 取最小输出，避免自检本身烧 token。
	canaryPrompt = "Reply with the single word: OK"
)

type canaryState struct {
	mu    sync.RWMutex
	at    time.Time
	ok    bool
	model string
	err   string
}

// canaryModel 选一个免费模型做自检：默认模型免费就用它（与用户实际体验一致），
// 否则目录里第一个免费模型。目录为空时用内置兜底条目（也是免费的）。
func (s *Server) canaryModel() string {
	catalog := s.catalog()
	def := s.defaultModelID()
	for _, m := range catalog {
		if m.ID == def && m.Free() && !s.modelAvail.unavailable(m.ID) {
			return m.ID
		}
	}
	for _, m := range catalog {
		if m.Free() && !s.modelAvail.unavailable(m.ID) {
			return m.ID
		}
	}
	return ""
}

// Canary 发一次真实的免费模型请求并记录结论。
//
// 返回 nil 表示链路通；错误同时写进 /healthz（canary_error），日志里只留
// 状态迁移（成功不需要噪声）。
func (s *Server) Canary(ctx context.Context) error {
	model := s.canaryModel()
	if model == "" {
		s.noteCanarySkip("目录里没有免费模型")
		return errors.New("目录里没有免费模型，跳过自检")
	}
	body, err := json.Marshal(map[string]any{
		"model":      model,
		"messages":   []any{map[string]any{"role": "user", "content": canaryPrompt}},
		"max_tokens": 8,
		"stream":     false,
	})
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, canaryBudget)
	defer cancel()
	resp, acct, err := s.openModel(ctx, deepai.PathChat, body, "", "", "", false, false)
	if err != nil {
		// 上游明确说模型不可用：记成能力事实，下一轮 canaryModel 会跳过它，
		// 默认模型也会随之降级（见 modelhealth.go）。
		if msg, isModel := asModelUnavailable(err); isModel {
			s.modelAvail.noteFail(model, time.Now(), msg)
			s.noteCanary(model, err)
			return err
		}
		// 全池并发满 / 池里没有可调度号：是容量或配置问题，不是上游变更，
		// 不刷新结论（否则高峰期每小时都会报一次假失败）。
		var he *deepai.HTTPError
		if errors.As(err, &he) && he.Status == 429 {
			s.noteCanarySkip("号池忙: " + he.Error())
			return nil
		}
		// 出口没通过预检时这次请求走的是直连（本机直连撞 DNS 污染必超时）。
		// 直连的失败不是上游结论，记进去只会让自检天天报假失败 ——
		// 2026-12-13 实测：canary 三天 0 次通过，同期真实请求一直 200。
		if acct != nil && proxyKey(acct) != "" && !s.proxyUsable(acct) {
			s.noteCanarySkip("出口预检未通过，本次走直连，不计结论")
			return nil
		}
		s.noteCanary(model, err)
		return err
	}
	defer resp.Body.Close()

	raw, rerr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if rerr != nil {
		s.noteCanary(model, rerr)
		return rerr
	}
	var out struct {
		Choices []json.RawMessage `json:"choices"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		s.noteCanary(model, fmt.Errorf("上游响应不是合法 JSON"))
		return fmt.Errorf("上游响应不是合法 JSON")
	}
	if len(out.Choices) == 0 {
		s.noteCanary(model, errors.New("上游响应没有 choices"))
		return errors.New("上游响应没有 choices")
	}
	s.modelAvail.noteOK(model)
	s.noteCanary(model, nil)
	return nil
}

func (s *Server) noteCanary(model string, err error) {
	s.canary.mu.Lock()
	// 只在首轮与结论翻转时留日志：每 15 分钟一条成功记录会把日志淹掉。
	first := s.canary.at.IsZero()
	switched := !first && s.canary.ok != (err == nil)
	s.canary.at = time.Now()
	s.canary.model = model
	s.canary.ok = err == nil
	if err != nil {
		s.canary.err = err.Error()
	} else {
		s.canary.err = ""
	}
	s.canary.mu.Unlock()

	if err != nil {
		logx.Warn("上游自检失败", "model", model, "err", err)
	} else if first || switched {
		logx.Info("上游自检通过", "model", model, "recovered", switched)
	}
}

// noteCanarySkip 只更新时间戳与原因，保留上一次的 ok 结论。
func (s *Server) noteCanarySkip(reason string) {
	s.canary.mu.Lock()
	defer s.canary.mu.Unlock()
	s.canary.model = ""
	s.canary.err = "skipped: " + reason
}

// canarySnapshot 返回自检结论：ok / 距今秒数（0 = 还没跑过）/ 模型 / 错误。
func (s *Server) canarySnapshot() (ok bool, ageSec int64, model, errMsg string) {
	s.canary.mu.RLock()
	defer s.canary.mu.RUnlock()
	ok = s.canary.ok
	model = s.canary.model
	errMsg = s.canary.err
	if !s.canary.at.IsZero() {
		if d := int64(time.Since(s.canary.at).Seconds()); d > 0 {
			ageSec = d
		}
	}
	return ok, ageSec, model, errMsg
}
