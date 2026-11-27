package server

import (
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"time"
)

// 请求体形状的「学习记忆」。
//
// 2026-11-13 线上：同一台机器 + node UA + 缺 system 的请求会被上游 400
// （This request cannot be accepted.）。网关目前的策略是「先透传 → 400 →
// 补形状重试」，每个这类请求都要多打一次上游（线上 82 分钟 99 次）。
//
// 记忆按 API Key 的哈希（不是明文）保存 10 分钟：一旦某个调用方被确认需要
// 桌面端形状，后续缺 system 的请求在**第一次发送前**就补上 system，省掉
// 那次注定失败的往返；调用方自己带 system 时不做任何改写。
//
// 只在 Settings.PresetDesktopShape 打开时生效（默认关闭）：
// 这是采样语义变更（多一条 system），要显式选择。
const (
	presetShapeTTL = 10 * time.Minute
	// presetShapeMax 限制记忆条目数，避免被随机 key 打爆内存。
	presetShapeMax = 1024
)

func shapeCacheKey(apiKey string) string {
	if apiKey == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(apiKey))
	return hex.EncodeToString(sum[:6])
}

// shapeMemory 记住哪些调用方近期触发过桌面端请求体形状拒绝（零值可用）。
type shapeMemory struct {
	mu   sync.Mutex
	need map[string]time.Time
}

func (m *shapeMemory) needed(apiKey string) bool {
	k := shapeCacheKey(apiKey)
	if k == "" {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	until, ok := m.need[k]
	if !ok {
		return false
	}
	if time.Now().After(until) {
		delete(m.need, k)
		return false
	}
	return true
}

func (m *shapeMemory) mark(apiKey string) {
	k := shapeCacheKey(apiKey)
	if k == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.need == nil {
		m.need = map[string]time.Time{}
	}
	if len(m.need) >= presetShapeMax {
		// 简单清理：先删过期项；仍然超限就整体重建（宁可忘掉旧记忆）。
		now := time.Now()
		for key, until := range m.need {
			if now.After(until) {
				delete(m.need, key)
			}
		}
		if len(m.need) >= presetShapeMax {
			m.need = map[string]time.Time{}
		}
	}
	m.need[k] = time.Now().Add(presetShapeTTL)
}

// shapeNeeded 报告该调用方最近是否被上游按形状拒绝过。
func (s *Server) shapeNeeded(apiKey string) bool { return s.shape.needed(apiKey) }

// markShapeNeeded 记住「该调用方需要桌面端形状」。
func (s *Server) markShapeNeeded(apiKey string) { s.shape.mark(apiKey) }
