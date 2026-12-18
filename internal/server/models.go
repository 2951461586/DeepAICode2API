package server

import (
	"fmt"
	"strings"
	"time"

	"deepaicode2api/internal/deepai"
	"deepaicode2api/internal/registry"
	"deepaicode2api/internal/respstate"
)

// catalog 返回当前模型目录；目录为空时回落到内置兜底模型，
// 便于首次启动（尚未拉到上游目录）时仍能应答。
func (s *Server) catalog() []deepai.Model {
	catalog := s.Store.Models()
	if len(catalog) == 0 {
		return []deepai.Model{deepai.DefaultModelEntry()}
	}
	return catalog
}

// probeAccount 返回一个可以用于「目录 / 车道探测」的账号。
//
// 上游 2026-11-14 起对 `/models` 也要求 Api-Key（不带一律 401 auth_required），
// 而这两个探测都不消耗 Theos、也与账号身份无关，所以借任意一个号的 Key 即可。
// 挑号顺序：就绪且带机器指纹的 → 任一启用且有 Key 的 → nil（没有凭据）。
func (s *Server) probeAccount() *deepai.Account {
	var fallback *deepai.Account
	now := time.Now()
	for _, a := range s.Store.Accounts() {
		if a == nil || !a.Enabled || strings.TrimSpace(a.APIKey) == "" {
			continue
		}
		if fallback == nil {
			fallback = a
		}
		if deepai.AccountReady(a, now) && a.MachineID != "" {
			return a
		}
	}
	return fallback
}

// resolveModel 用当前目录 + 别名解析请求模型（宽松：解析不到时回落，永不失败）。
func (s *Server) resolveModel(name string) deepai.Model {
	m, _ := s.resolveModelOK(name)
	return m
}

// resolveModelOK 解析模型名，并报告它是否“有依据”地命中目录。
//
// 顺序：精确 ID → 自定义别名 → 内置别名 → 模型名称 → （非严格模式）子串
// → 默认模型 / 目录首项。ok=false 只会在严格模式下出现。
//
// 严格模式（Settings.StrictModel）的存在意义：宽松回落会把拼写错误
// 静默换成一个完全不同的模型（例如 gpt-6-sol → glm-5.3-flash），
// 调用方会以为自己测的是 A，实际跑的是 B。
func (s *Server) resolveModelOK(name string) (deepai.Model, bool) {
	catalog := s.catalog()
	settings := s.Store.Settings()
	def := s.defaultModelID()
	if m, ok := registry.ResolveStrict(catalog, settings.ModelAliases, name, def); ok {
		return m, true
	}
	if settings.StrictModel {
		return deepai.Model{}, false
	}
	return registry.Resolve(catalog, settings.ModelAliases, name, def), true
}

// requireQuotaFor 报告该模型是否必须落在「余额为正」的账号上。
//
// 付费模型（theosPerRequest > 0）会消耗账号 Theos，选到负余额号只能换一个
// 403 theos_exhausted 再重试；免费模型没有这个限制，所以不拿额度卡它
// （2026-11-25 线上：3 个负余额号仍在被付费请求选中）。
func (s *Server) requireQuotaFor(modelID string) bool {
	m, ok := s.resolveModelOK(modelID)
	return ok && !m.Free()
}

// defaultModelID 返回回落目标：设置里的兜底模型优先，否则目录默认。
//
// 目录默认空串时会再退一步取目录首项：否则「默认模型」会显示为空，
// 而实际推理已经回落到目录首项（registry.Resolve 的第 37 行），两者不一致。
func (s *Server) defaultModelID() string {
	catalog := s.catalog()
	settings := s.Store.Settings()
	def := strings.TrimSpace(s.Store.DefaultModel())
	if def == "" && len(catalog) > 0 {
		def = catalog[0].ID
	}
	if settings.FallbackModel != "" {
		if m, ok := registry.Find(catalog, settings.FallbackModel); ok {
			def = m.ID
		} else {
			def = settings.FallbackModel
		}
	}
	if def == "" || !s.modelAvail.unavailable(def) {
		return def
	}
	// 默认模型被上游明确判不可用（2026-12-18 线上 24 次 model_not_found）：
	// 退到目录里第一个可用的免费模型 —— 事实驱动的自动降级，无需改配置。
	for _, m := range catalog {
		if m.ID != def && m.Free() && !s.modelAvail.unavailable(m.ID) {
			return m.ID
		}
	}
	return def
}

// unknownModelMessage 生成严格模式下的可执行错误信息。
//
// 只靠一句“模型不存在”会让调用方无从下手；带上近似候选（gpt-6-sol 附近
// 就是 gpt-6.1-sol）才能一眼看出是拼写还是渠道不支持。
func (s *Server) unknownModelMessage(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "(空)"
	}
	msg := fmt.Sprintf("模型 %q 不在上游目录中（严格模式已开启，不做静默回落）", name)
	if picks := registry.Suggest(s.catalog(), name, 6); len(picks) > 0 {
		msg += "；相近的模型：" + strings.Join(picks, "、")
	}
	msg += "。可用模型见 GET /v1/models；也可在控制台「模型别名」里把该名称映射到目录模型。"
	return msg
}

// adminModelViews 把目录条目转成控制台下发的视图。
//
// 比裸 deepai.Model 只多两件事：
//   - 补 free：与 Model.Free() **同源**。前端自己算一套口径，
//     一旦两边判断不一致，控制台就会说免费而实际计费（或反之）；
//   - 显式带出 theosPerSecond：它的 JSON tag 是 omitempty，为空时前端拿不到键。
func adminModelViews(models []deepai.Model) []map[string]any {
	out := make([]map[string]any, 0, len(models))
	for _, m := range models {
		out = append(out, map[string]any{
			"id":              m.ID,
			"name":            m.Name,
			"reasoning":       m.Reasoning,
			"input":           m.Input,
			"contextWindow":   m.ContextWindow,
			"maxTokens":       m.MaxTokens,
			"premier":         m.Premier,
			"api":             m.API,
			"theosPerRequest": m.TheosPerRequest,
			"theosPerSecond":  m.TheosPerSecond,
			"free":            m.Free(),
			// 有效上限（实测）：contextWindow 是上游标称值，与 /v1/models 的
			// effective_context_window / context_body_bytes 同源。
			"effectiveContextWindow": respstate.EffectiveContextWindow(m.ID, m.ContextWindow),
			"contextBodyBytes":       respstate.ContextBodyBytes(),
		})
	}
	return out
}
