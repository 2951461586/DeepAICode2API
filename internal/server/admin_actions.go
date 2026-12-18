package server

// 账号管理的 10 个 action 各自一个处理函数。
//
// 改造前是一个 255 行的 switch，共享一个 30 字段的「万能请求体」：
// `action=remove` 只需要 id，却和 `action=enroll` 共用同一个结构体，
// 必填项与可选性完全看不出来。
//
// 现在分两步解析：
//  1. 先只解出 `action`（adminActionEnvelope）；
//  2. 再按 action 解它自己的最小结构体。
//
// 好处是每个 action 的入参在签名上就写清楚了，新增 action 只加一个函数
// 和一行表项，不会让任何一个函数变长。
//
// 行为差异（唯一的）：某个 action 的请求体里带了**别的** action 才用的
// 非法字段时，以前会整体解码失败，现在忽略。这只会让接口更宽容。

import (
	"encoding/json"
	"net/http"
	"strings"

	"deepaicode2api/internal/credimport"
	"deepaicode2api/internal/deepai"
	"deepaicode2api/internal/httpx"
	"deepaicode2api/internal/machine"
	"deepaicode2api/internal/poolsvc"
	"deepaicode2api/internal/proxy"
)

// adminActionEnvelope 只承载 action 本身，用于第一次解析。
type adminActionEnvelope struct {
	Action string `json:"action"`
}

// adminActionFunc 处理一个 action：自己写完整响应（含错误）。
type adminActionFunc func(s *Server, w http.ResponseWriter, raw []byte)

// adminActions 是 action → 处理函数的表。
//
// 新增 action 时：加一个常量（admin_accounts.go）、加一个函数、加一行表项；
// 别忘了给它自己的最小请求结构体。
var adminActions = map[string]adminActionFunc{
	actionImport:        (*Server).adminImport,
	actionManual:        (*Server).adminManual,
	actionEnroll:        (*Server).adminEnroll,
	actionRemove:        (*Server).adminRemove,
	actionToggle:        (*Server).adminToggle,
	actionClearErrors:   (*Server).adminClearErrors,
	actionAssignMachine: (*Server).adminAssignMachine,
	actionAssignProxy:   (*Server).adminAssignProxy,
	actionMarkVerified:  (*Server).adminMarkVerified,
	actionSetGroup:      (*Server).adminSetGroup,
}

// decodeAction 把原始请求体解成某个 action 自己的结构体。
func decodeAction[T any](w http.ResponseWriter, raw []byte) (T, bool) {
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		var zero T
		httpx.WriteErr(w, http.StatusBadRequest, "请求体解析失败", "invalid_request_error")
		return zero, false
	}
	return v, true
}

// --- 各 action 的请求结构体（只含该 action 真正用到的字段）---

type adminImportReq struct {
	Dir string `json:"dir"`
}

type adminManualReq struct {
	APIKey string `json:"api_key"`
	Name   string `json:"name"`
	Group  string `json:"group"`
}

// adminEnrollReq 是入池请求：注册链路会带齐身份 + 指纹 + 预探测结果。
type adminEnrollReq struct {
	Email          string `json:"email"`
	Password       string `json:"password"`
	Username       string `json:"username"`
	APIKey         string `json:"api_key"`
	SessionID      string `json:"session_id"`
	CSRFToken      string `json:"csrftoken"`
	UserPK         int64  `json:"user_pk"`
	Plan           string `json:"plan"`
	EmailVerified  bool   `json:"email_verified"`
	Group          string `json:"group"`
	Proxy          string `json:"proxy"`
	Fingerprint    string `json:"fingerprint"`
	MachineID      string `json:"machine_id"`
	UserAgent      string `json:"user_agent"`
	AcceptLanguage string `json:"accept_language"`
	SecCHUA        string `json:"sec_chua"`
	Platform       string `json:"platform"`

	// SkipProbe 让调用方跳过入池时的 /theos 探测：注册链路刚验活过并随请求
	// 带上了 theos_balance / theos_granted，再探一次既慢（~2s）又会引入新失败点。
	SkipProbe    bool   `json:"skip_probe"`
	TheosBalance string `json:"theos_balance"`
	TheosGranted string `json:"theos_granted"`
}

// adminIDReq 是「按 id 操作单个账号」的公共形状。
type adminIDReq struct {
	ID string `json:"id"`
}

type adminAssignProxyReq struct {
	ID    string `json:"id"`
	Group string `json:"group"`
	// Reassign 为 true 时覆盖已有代理；Clear 为 true 时清空（回滚用）。
	Reassign bool `json:"reassign"`
	Clear    bool `json:"clear"`
	// Proxy 非空时直接指定目标出口（必须是 PROXY_POOL / PROXY_POOL_FILE 里已有的
	// 一条）——用于把某个号从慢出口挪到快出口；留空仍然走「用者最少」自动分配。
	Proxy string `json:"proxy"`
}

type adminMarkVerifiedReq struct {
	ID    string `json:"id"`
	Email string `json:"email"`
}

type adminSetGroupReq struct {
	ID        string `json:"id"`
	Group     string `json:"group"`
	FromGroup string `json:"from_group"`
}

// --- action 实现 ---

// adminImport 导入本机桌面端凭据。
func (s *Server) adminImport(w http.ResponseWriter, raw []byte) {
	body, ok := decodeAction[adminImportReq](w, raw)
	if !ok {
		return
	}
	results, err := credimport.ImportAllFromDesktop(body.Dir)
	if err != nil {
		httpx.WriteErr(w, http.StatusBadRequest, "导入失败: "+err.Error(), "invalid_request_error")
		return
	}
	imported := make([]map[string]any, 0, len(results))
	for _, res := range results {
		isNew := s.Store.UpsertAccount(res.Account)
		imported = append(imported, map[string]any{
			"id": res.Account.ID, "name": res.Account.Name,
			"username": res.Account.Username, "path": res.Path, "new": isNew,
		})
	}
	if !s.persistOrFail(w) {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "count": len(imported), "imported": imported})
}

// adminManual 用一把手工粘贴的 API Key 建账号。
func (s *Server) adminManual(w http.ResponseWriter, raw []byte) {
	body, ok := decodeAction[adminManualReq](w, raw)
	if !ok {
		return
	}
	acct, err := credimport.AccountFromAPIKey(body.APIKey, body.Name, "manual", false)
	if err != nil {
		httpx.WriteErr(w, http.StatusBadRequest, err.Error(), "invalid_request_error")
		return
	}
	if strings.TrimSpace(body.Group) != "" {
		acct.Group = strings.TrimSpace(body.Group)
	}
	isNew := s.Store.UpsertAccount(acct)
	if !s.persistOrFail(w) {
		return
	}
	s.Pool.ProbeAndSaveAsync(acct)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "new": isNew, "id": acct.ID})
}

// adminEnroll 把已验活的账号写入号池（唯一写入口）。
func (s *Server) adminEnroll(w http.ResponseWriter, raw []byte) {
	body, ok := decodeAction[adminEnrollReq](w, raw)
	if !ok {
		return
	}
	reg := deepai.Registration{
		Email: body.Email, Password: body.Password, Username: body.Username,
		APIKey: body.APIKey, SessionID: body.SessionID, CSRFToken: body.CSRFToken,
		UserPK: body.UserPK, Plan: body.Plan, EmailVerified: body.EmailVerified,
		Group: body.Group, Proxy: body.Proxy, Fingerprint: body.Fingerprint,
		MachineID: strings.TrimSpace(body.MachineID),
		UserAgent: strings.TrimSpace(body.UserAgent), AcceptLanguage: strings.TrimSpace(body.AcceptLanguage),
		SecCHUA: strings.TrimSpace(body.SecCHUA), Platform: strings.TrimSpace(body.Platform),
		Source: "register",
	}
	// 每个账号必须有独立机器指纹；否则上游的每日免费额度会与其他账号互斥。
	if reg.MachineID == "" {
		reg.MachineID = machine.NewUUID()
	}
	acct, err := credimport.AccountFromRegistration(reg)
	if err != nil {
		httpx.WriteErr(w, http.StatusBadRequest, err.Error(), "invalid_request_error")
		return
	}

	// 调用方已验活并带上结果时直接采信；否则自己探（控制台手工入池走这条）。
	var al *deepai.Allowance
	balance, granted := strings.TrimSpace(body.TheosBalance), strings.TrimSpace(body.TheosGranted)
	if body.SkipProbe && balance != "" {
		al = poolsvc.AllowanceFromEnroll(balance, granted, "")
	} else {
		probed, err := s.Pool.ProbeAccountQuota(acct)
		if err != nil {
			if deepai.IsSocialLoginRequired(err) {
				httpx.WriteErr(w, http.StatusBadRequest, "上游已限制为 Google/Apple 登录（social_login_required），该 Key 无法推理", "social_login_required")
				return
			}
			httpx.WriteErr(w, http.StatusBadRequest, "Key 验活失败: "+err.Error(), "invalid_request_error")
			return
		}
		al = probed
		if balance != "" {
			al.Balance = balance
		}
		if granted != "" {
			al.Granted = granted
		}
	}

	id, isNew, err := s.Pool.EnrollRegistration(reg, al)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, "入池失败: "+err.Error(), "server_error")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"ok": true, "id": id, "new": isNew,
		"email_verified": body.EmailVerified, "theos": al,
	})
}

func (s *Server) adminRemove(w http.ResponseWriter, raw []byte) {
	body, ok := decodeAction[adminIDReq](w, raw)
	if !ok {
		return
	}
	removed := s.Store.RemoveAccount(body.ID)
	if !s.persistOrFail(w) {
		return
	}
	if removed {
		s.pruneProxyClients()
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": removed})
}

func (s *Server) adminToggle(w http.ResponseWriter, raw []byte) {
	body, ok := decodeAction[adminIDReq](w, raw)
	if !ok {
		return
	}
	s.Store.UpdateAccount(body.ID, func(a *deepai.Account) { a.Enabled = !a.Enabled })
	if !s.persistOrFail(w) {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) adminClearErrors(w http.ResponseWriter, raw []byte) {
	body, ok := decodeAction[adminIDReq](w, raw)
	if !ok {
		return
	}
	s.Store.UpdateAccount(body.ID, func(a *deepai.Account) {
		a.Failures = 0
		a.Status = "unknown"
		a.LastErr = ""
	})
	if !s.persistOrFail(w) {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// adminAssignMachine 为存量账号补一个独立机器指纹。
//
// 只补空值，不覆盖已有指纹（覆盖会让该账号已被上游记住的额度归属失效）。
func (s *Server) adminAssignMachine(w http.ResponseWriter, raw []byte) {
	body, ok := decodeAction[adminIDReq](w, raw)
	if !ok {
		return
	}
	var targets []*deepai.Account
	assigned := s.Store.UpdateAccounts(func(a *deepai.Account) bool {
		if body.ID != "" && a.ID != body.ID {
			return false
		}
		if strings.TrimSpace(a.MachineID) != "" {
			return false
		}
		a.MachineID = machine.NewUUID()
		targets = append(targets, a.Clone())
		return true
	})
	if !s.persistOrFail(w) {
		return
	}
	// 重新探测配额，让调度能立即看到新指纹下的额度。
	// 走登记过的批量入口：进程关停时要等这次落盘跑完。
	s.Pool.ProbeBatchAsync(targets)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "assigned": assigned})
}

// adminClearProxy 是 assign-proxy 的 clear 分支：把匹配账号的代理置空（回滚用）。
func (s *Server) adminClearProxy(w http.ResponseWriter, match func(*deepai.Account) bool) {
	cleared := s.Store.UpdateAccounts(func(a *deepai.Account) bool {
		if !match(a) || strings.TrimSpace(a.Proxy) == "" {
			return false
		}
		a.Proxy = ""
		return true
	})
	if !s.persistOrFail(w) {
		return
	}
	if cleared > 0 {
		s.pruneProxyClients()
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "cleared": cleared})
}

// adminAssignProxy 把注册代理池（PROXY_POOL / PROXY_POOL_FILE）轮询分配给号池账号。
//
// 默认只补空值；reassign=true 覆盖，clear=true 清空（回滚）。
func (s *Server) adminAssignProxy(w http.ResponseWriter, raw []byte) {
	body, ok := decodeAction[adminAssignProxyReq](w, raw)
	if !ok {
		return
	}
	id := strings.TrimSpace(body.ID)
	group := strings.TrimSpace(body.Group)
	match := func(a *deepai.Account) bool {
		if id != "" {
			return a.ID == id
		}
		if group != "" {
			return strings.EqualFold(a.GroupName(), group)
		}
		return true
	}

	if body.Clear {
		s.adminClearProxy(w, match)
		return
	}

	pool, err := s.assignProxyPool()
	if err != nil {
		httpx.WriteErr(w, http.StatusBadRequest, "代理池配置错误: "+err.Error(), "invalid_request_error")
		return
	}
	if pool == nil || pool.Len() == 0 {
		httpx.WriteErr(w, http.StatusBadRequest, "未配置代理池（PROXY_POOL / DEEPAI_REGISTER_PROXY_POOL / PROXY_POOL_FILE）", "invalid_request_error")
		return
	}
	target := strings.TrimSpace(body.Proxy)
	if target != "" {
		if _, err := proxy.Parse(target); err != nil {
			httpx.WriteErr(w, http.StatusBadRequest, "proxy 格式错误: "+err.Error(), "invalid_request_error")
			return
		}
		inPool := false
		for i := 0; i < pool.Len(); i++ {
			p := pool.Next()
			if p != "" && proxyEgressKey(p) == proxyEgressKey(target) {
				target, inPool = p, true
				break
			}
		}
		if !inPool {
			httpx.WriteErr(w, http.StatusBadRequest, "proxy 不在代理池配置里", "invalid_request_error")
			return
		}
	}

	// 选出口：优先用「当前账号数最少」的条目，同样多时按游标轮转。
	//
	// 历史行为是每次调用都新建一个池，Next() 永远从第 0 条开始，于是
	// **每次「分配代理」都落到同一个出口**（2026-11-22 线上：新增 3 个账号全挤在
	// 同一条住宅代理上，等于共享同一个出口 IP 的每日额度）。游标必须跨调用保留，
	// 而且要避开已被占用的条目。
	usage := map[string]int{}
	s.Store.UpdateAccounts(func(a *deepai.Account) bool {
		if k := proxyEgressKey(a.Proxy); k != "" {
			usage[k]++
		}
		return false
	})
	leastUsed := func() string {
		best := ""
		bestN := 1 << 30
		for i := 0; i < pool.Len(); i++ {
			p := pool.Next()
			if p == "" {
				continue
			}
			if n := usage[proxyEgressKey(p)]; n < bestN {
				best, bestN = p, n
			}
		}
		return best
	}

	dist := map[string]int{}
	assigned := s.Store.UpdateAccounts(func(a *deepai.Account) bool {
		if !match(a) {
			return false
		}
		if !body.Reassign && strings.TrimSpace(a.Proxy) != "" {
			return false
		}
		p := target
		if p == "" {
			p = leastUsed()
		}
		if p == "" {
			return false
		}
		old := proxyEgressKey(a.Proxy)
		a.Proxy = p
		if old != "" {
			usage[old]--
		}
		usage[proxyEgressKey(p)]++
		dist[proxy.ProxyLabel(p)]++
		return true
	})
	if !s.persistOrFail(w) {
		return
	}
	if assigned > 0 {
		s.pruneProxyClients()
	}
	// distinct 让运维一眼看出「池子够不够」：17 个号 / 11 个出口必然有共享。
	distinct := 0
	for _, n := range usage {
		if n > 0 {
			distinct++
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"ok": true, "assigned": assigned, "pool_size": pool.Len(),
		"in_use": distinct, "proxies": dist,
	})
}

// proxyEgressKey 把代理串归一成「出口标识」（完整 host:port，含 URnetwork 子域名 token），
// 用于统计账号数。
//
// 存储层的代理串可能带或不带 scheme（`https://host:port` / `host:port`），
// 直接字符串比较会把同一个出口当成两个；u.Host 保留完整主机名，不会把同 edge:port 下
// 不同子域名 token 的独立隧道误合并。
func proxyEgressKey(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if u, err := proxy.Parse(raw); err == nil && u.Host != "" {
		return strings.ToLower(u.Host)
	}
	return strings.ToLower(raw)
}

// adminMarkVerified 由后台验证链路回填 email_verified（入池时可能还是 false）。
func (s *Server) adminMarkVerified(w http.ResponseWriter, raw []byte) {
	body, ok := decodeAction[adminMarkVerifiedReq](w, raw)
	if !ok {
		return
	}
	if err := s.Pool.MarkVerified(body.ID, body.Email); err != nil {
		httpx.WriteErr(w, http.StatusNotFound, err.Error(), "invalid_request_error")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// adminSetGroup 把账号迁到另一个分组（例如把压测批次并入日常号池）。
//
// id 为空时按 from_group 批量迁移，便于整批归位。
func (s *Server) adminSetGroup(w http.ResponseWriter, raw []byte) {
	body, ok := decodeAction[adminSetGroupReq](w, raw)
	if !ok {
		return
	}
	target := strings.TrimSpace(body.Group)
	if target == "" {
		httpx.WriteErr(w, http.StatusBadRequest, "group 不能为空", "invalid_request_error")
		return
	}
	moved := s.Store.UpdateAccounts(func(a *deepai.Account) bool {
		if body.ID != "" && a.ID != body.ID {
			return false
		}
		if body.FromGroup != "" && !strings.EqualFold(a.GroupName(), body.FromGroup) {
			return false
		}
		if a.GroupName() == target {
			return false
		}
		a.Group = target
		return true
	})
	if !s.persistOrFail(w) {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "moved": moved, "group": target})
}
