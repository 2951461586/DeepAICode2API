// Package pool 实现号池的选号策略（分组过滤 + 失败度加权轮询 + 额度感知）。
//
// 这些是业务策略而不是持久化细节，原先住在 store 包里导致：
//   - 单测必须构造完整 Store 才能验证调度；
//   - 调整「0 额度何时算陈旧」这类规则要动持久化层。
//
// 抽出来后 Scheduler 不持有账号列表，调用方在持锁状态下把快照传进来。
package pool

import (
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"deepaicode2api/internal/model"
)

// QuotaStaleAfter 是「0 额度」被判为陈旧、需要重探的时限。
//
// 新注册的账号在入池那一刻常常还是 0，几分钟后才会下发当日额度
// （见 README §6.10 实测）。把陈旧的 0 当作「未知」，避免账号被永久
// 排除在调度之外。
const QuotaStaleAfter = 15 * time.Minute

// Scheduler 保存轮询游标，实现号池选号。
//
// 游标用 atomic 而不是普通 int：选号是每个请求一次的热路径，改成原子量后
// 调用方（store）可以用读锁并发选号，不必为了推进游标去抢写锁。
type Scheduler struct {
	rotate atomic.Int64
}

// New 构造一个调度器。
func New() *Scheduler { return &Scheduler{} }

// Pick 在 accounts 里按分组与健康度选一个账号；无可用账号时返回 nil。
//
// group 为空表示全部分组。调度分两轮：
//  1. 只考虑「额度未知或额度 > 0」的账号——上游按机器发每日免费额度，
//     池里常有 balance=0 的账号，先打过去只会被上游拒一次再换号；
//  2. 再在全集里选，保证有账号时绝不硬阻塞。
//
// 每轮内部优先选失败次数最少的账号，同失败度时按轮询游标推进。
func (s *Scheduler) Pick(accounts []*model.Account, group string) *model.Account {
	return s.PickFiltered(accounts, group, nil)
}

// PickFiltered 在 Pick 的基础上叠加一个额外过滤谓词。
//
// skip 用于「并发槽位已满」这类与账号健康度无关的临时排除，必须是**纯函数**：
// 第一轮扫描不到时会再扫第二轮，同一账号可能被问两次。
func (s *Scheduler) PickFiltered(accounts []*model.Account, group string, skip func(*model.Account) bool) *model.Account {
	return s.PickFilteredFor(accounts, group, skip, false)
}

// PickFilteredFor 在 PickFiltered 上增加一个硬约束：requireQuota。
//
// requireQuota 为 true 时**不跑底轮**：付费模型（theosPerRequest > 0）绝不能
// 落到余额 ≤ 0 的账号上。旧行为只有“先选有额度的、都没有就全集兜底”，
// 于是负余额账号仍会被选中，每个请求白撞一次上游 403 theos_exhausted，
// 然后靠 403 返回的 QuotaUntil 在分钟内避开（2026-11-25 线上体检）。
func (s *Scheduler) PickFilteredFor(accounts []*model.Account, group string, skip func(*model.Account) bool, requireQuota bool) *model.Account {
	order := PlanOrder(accounts, strings.TrimSpace(group), "", skip, requireQuota, int(s.rotate.Load()))
	if len(order) == 0 {
		return nil
	}
	chosen := order[0].Account
	// 游标推进到选中账号的下一个位置（与历史行为一致：选到谁，下次从它的下一位开始）。
	for i, a := range accounts {
		if a == chosen {
			s.rotate.Store(int64((i + 1) % len(accounts)))
			break
		}
	}
	return chosen
}

// PlanReason 说明某个账号为什么被排进候选计划（可解释、可回放）。
type PlanReason string

const (
	// PlanReasonPreferred：调用方指定的首选账号（PlanOrder 的通用首选）。
	PlanReasonPreferred PlanReason = "preferred"
	// PlanReasonRetrySame：同号重试（优先于粘性，允许使用冷却中的出口）。
	PlanReasonRetrySame PlanReason = "retry_same"
	// PlanReasonSticky：会话粘性绑定的账号。
	PlanReasonSticky PlanReason = "sticky"
	// PlanReasonQuota：常规档——余额未确认非正（付费模型只接受这一档）。
	PlanReasonQuota PlanReason = "quota"
	// PlanReasonFallback：兜底档——余额为 0/负，只有免费模型（requireQuota=false）才会排到。
	PlanReasonFallback PlanReason = "fallback"
)

// Candidate 是选号计划里的一项：候选账号 + 进入该位置的理由。
type Candidate struct {
	Account *model.Account
	Reason  PlanReason
}

// PlanOrder 是**纯函数**选号计划：给定同一份账号快照与输入，输出稳定、可解释、
// 可离线回放（不读写游标、不碰在途槽位）。规则与历史 PickFilteredFor 逐条等价：
//
//  1. skip 与 eligible（启用 / 未 blocked / 额度未到期 / 分组匹配）先过滤；
//  2. prefer 命中且可调度、额度允许 → 排在第一个（Reason=preferred）；
//  3. 再排 HasQuota 为真的账号（Reason=quota）：按 Failures 升序，
//     同失败数按「从 cursor 起的轮询顺序」保持稳定；
//  4. requireQuota=false 时，把剩余（零/负余额）账号接在后面（Reason=fallback），
//     同样按上述规则排序；requireQuota=true 时没有兜底档（付费硬约束）。
//
// 在途槽位（Busy）由调用方通过 skip 传入：规划与占用分离，才能单测与回放。
//
// 额度门槛（PR #17）：theos_exhausted（QuotaUntil）只影响计量模型。首轮仍先用
// 「未耗尽 + 有余额」的账号；免费模型（requireQuota=false）的兜底档忽略
// QuotaUntil —— 否则全部账号被 theos_exhausted 标记后，免费模型会在本地被
// 502「全部账号均不可用」白拦，根本不打上游。付费模型没有兜底档，约束不变。
func PlanOrder(accounts []*model.Account, group, prefer string, skip func(*model.Account) bool, requireQuota bool, cursor int) []Candidate {
	n := len(accounts)
	if n == 0 {
		return nil
	}
	cursor %= n
	if cursor < 0 {
		cursor = 0
	}
	var zero Scheduler // Eligible 不使用接收者状态
	ok := func(a *model.Account, strictQuota bool) bool {
		return a != nil && zero.EligibleForQuota(a, group, strictQuota) && (skip == nil || !skip(a))
	}
	seen := make(map[*model.Account]bool, n)
	out := make([]Candidate, 0, n)
	if prefer != "" {
		for _, a := range accounts {
			if ok(a, requireQuota) && a.ID == prefer && (!requireQuota || HasQuota(a)) {
				out = append(out, Candidate{Account: a, Reason: PlanReasonPreferred})
				seen[a] = true
				break
			}
		}
	}
	addPass := func(needQuota bool, reason PlanReason, strictQuota bool) {
		start := len(out)
		for i := 0; i < n; i++ {
			a := accounts[(cursor+i)%n]
			if seen[a] || !ok(a, strictQuota) {
				continue
			}
			if needQuota && !HasQuota(a) {
				continue
			}
			out = append(out, Candidate{Account: a, Reason: reason})
			seen[a] = true
		}
		sub := out[start:]
		sort.SliceStable(sub, func(i, j int) bool { return sub[i].Account.Failures < sub[j].Account.Failures })
	}
	addPass(true, PlanReasonQuota, true)
	if !requireQuota {
		// 免费模型兜底：忽略 QuotaUntil（theos_exhausted 不拦免费模型）。
		addPass(false, PlanReasonFallback, false)
	}
	return out
}

// Eligible 报告账号在指定分组下是否可被调度（启用 / 未拦截 / 额度未用尽 / 分组匹配）。
//
// 这是选号策略的“单账号版本”：调度本身、会话粘性（先试绑定的那个号）、
// 以及「池里还有没有号」的判断必须用同一套判定，否则会出现“说有号、选不到”
// 或“绑到一个已被拦截的号”这类不一致。默认按付费模型的严格口径（QuotaUntil 生效）。
func (s *Scheduler) Eligible(a *model.Account, group string) bool {
	return s.EligibleForQuota(a, group, true)
}

// EligibleForQuota 是 Eligible 的额度感知版本（PR #17）。
//
// requireQuota=true（付费模型）时，当日额度用完（QuotaUntil）的账号到点前不参与调度，
// 避免每个请求都白撞一次 403；requireQuota=false（免费模型）时忽略 QuotaUntil ——
// 上游的 theos_exhausted 只影响计量模型，按账号级排除会白拦住还能用的号。
func (s *Scheduler) EligibleForQuota(a *model.Account, group string, requireQuota bool) bool {
	if a == nil || !a.Enabled {
		return false
	}
	// 上游策略拦截（social_login_required）是账号级终态：
	// 继续轮询只会把每个请求都撞一次 403。
	if a.Status == model.StatusBlocked {
		return false
	}
	// 当日额度用完（theos_exhausted）：付费模型到点前不参与调度，避免每个请求
	// 都白撞一次 403；过了 QuotaUntil 自动恢复，无需人工处理。
	if requireQuota && a.QuotaUntil > 0 && time.Now().Unix() < a.QuotaUntil {
		return false
	}
	group = strings.TrimSpace(group)
	if group != "" && !strings.EqualFold(a.GroupName(), group) {
		return false
	}
	return true
}

// HasEligible 报告池里是否存在可调度账号（分组 / 启用 / 未拦截），
// 忽略 PickFiltered 的 skip。调用方用它区分「全忙」与「池里没号」。
func (s *Scheduler) HasEligible(accounts []*model.Account, group string) bool {
	return s.HasEligibleFor(accounts, group, false)
}

// HasEligibleFor 是 HasEligible 的严格版：requireQuota 为 true 时只统计
// 「额度未知或 > 0」的账号，与 PickFilteredFor 的硬约束保持同一口径。
func (s *Scheduler) HasEligibleFor(accounts []*model.Account, group string, requireQuota bool) bool {
	group = strings.TrimSpace(group)
	for _, a := range accounts {
		// 与选号计划同口径：免费模型忽略 QuotaUntil（theos_exhausted 不拦免费模型）。
		if !s.EligibleForQuota(a, group, requireQuota) {
			continue
		}
		if requireQuota && !HasQuota(a) {
			continue
		}
		return true
	}
	return false
}

// Cursor 返回当前轮询游标（只读，供计划函数读取）。
func (s *Scheduler) Cursor() int {
	n := int(s.rotate.Load())
	if n < 0 {
		return 0
	}
	return n
}

// SetCursor 设置轮询游标：选号计划落地后由调用方推进到选中账号的下一位。
func (s *Scheduler) SetCursor(v int) {
	if v < 0 {
		v = 0
	}
	s.rotate.Store(int64(v))
}

// RoutePlan 是一次路由计划的全部输入（纯数据 + 出口冷却谓词）。
//
// 这是「把 sticky、同号重试、出口冷却并成一个计划」的唯一入口：
// 账号池快照由调用方给出（store 持锁读），本函数不碰锁、不碰游标、不碰槽位。
type RoutePlan struct {
	Group     string
	Sticky    string // 会话粘性绑定的账号 ID
	RetrySame string // 同号重试目标（优先于 Sticky，且忽略出口冷却）
	// AvoidCooling 报告账号所在出口是否冷却中：先排除它们，若会清空候选
	// 则放开冷却作为最后兜底（宁可走慢出口，也不对外 429）。
	AvoidCooling func(*model.Account) bool
	RequireQuota bool
	Cursor       int
}

// RouteCandidate 是路由计划的一项：账号 + 理由（可解释、可回放）。
type RouteCandidate struct {
	Account *model.Account
	Reason  PlanReason
}

// PlanRoute 是纯函数路由计划：返回按优先级排好的候选账号（带理由）。
//
// 顺序与历史行为一致：
//  1. retry_same：同号重试（忽略出口冷却，单次抖动后先保前缀缓存）；
//  2. sticky：会话粘性账号（被出口冷却排除时不在此档）；
//  3. 常规轮询（PlanOrder：额度档 → 兜底档，失败数升序 + 游标轮询），
//     先排除冷却出口；若这一档会把候选清空，再放开冷却重算一轮。
func PlanRoute(accounts []*model.Account, in RoutePlan) []RouteCandidate {
	build := func(ignoreCooling bool) []RouteCandidate {
		var zero Scheduler
		seen := make(map[*model.Account]bool, len(accounts))
		out := make([]RouteCandidate, 0, len(accounts))
		avoid := in.AvoidCooling
		if ignoreCooling || in.RetrySame != "" {
			avoid = nil
		}
		pickOne := func(id string, reason PlanReason, coolingExempt bool) {
			if id == "" {
				return
			}
			for _, a := range accounts {
				if a == nil || a.ID != id || seen[a] {
					continue
				}
				// 粘性/同号重试沿用严格口径（与 PreferredAccount 一致）：被标记
				// theos_exhausted 的号不做首选，但免费模型仍可能在旋转兜底档命中它。
				if !zero.Eligible(a, in.Group) {
					continue
				}
				if in.RequireQuota && !HasQuota(a) {
					continue
				}
				if !coolingExempt && avoid != nil && avoid(a) {
					continue
				}
				out = append(out, RouteCandidate{Account: a, Reason: reason})
				seen[a] = true
				return
			}
		}
		pickOne(in.RetrySame, PlanReasonRetrySame, true)
		pickOne(in.Sticky, PlanReasonSticky, false)
		skip := func(a *model.Account) bool {
			if seen[a] {
				return true
			}
			return avoid != nil && avoid(a)
		}
		for _, c := range PlanOrder(accounts, in.Group, "", skip, in.RequireQuota, in.Cursor) {
			out = append(out, RouteCandidate{Account: c.Account, Reason: c.Reason})
			seen[c.Account] = true
		}
		return out
	}
	out := build(false)
	if len(out) == 0 && in.AvoidCooling != nil && in.RetrySame == "" {
		out = build(true)
	}
	return out
}

// HasQuota 报告账号是否可能还有可用额度。
//
// 保守为准：只有「探测过、启用、且余额能解析为 0」的账号才算耗尽，
// 其余（未探测 / 解析不了 / 已付费）都当作可能可用。
func HasQuota(a *model.Account) bool {
	if a == nil || a.Theos == nil || !a.Theos.Enabled {
		return true
	}
	bal := strings.TrimSpace(a.Theos.Balance)
	if bal == "" {
		return true
	}
	v, err := strconv.ParseFloat(bal, 64)
	if err != nil {
		return true
	}
	if v > 0 {
		return true
	}
	// 负余额：已经超额消耗，不会自己回正，只能等上游 grant。快照再旧也不放行，
	// 除非 refresh_at 已经过去（grant 应该已下发，只是快照没跟上）。
	// 2026-11-25 线上 17 个号里 quota_fresh 只有 2 个：若负数也按「陈旧即放行」
	// 处理，付费硬约束会形同虚设。
	if v < 0 {
		return grantDue(a.Theos.RefreshAt)
	}
	// 0 额度只在「刚探过」时才算数。
	if a.Theos.CheckedAt <= 0 {
		return true
	}
	return time.Since(time.Unix(a.Theos.CheckedAt, 0)) > QuotaStaleAfter
}

// grantDue 报告 refresh_at 是否已经过去（空值 / 解析失败一律按已过去处理）。
//
// 语义：「上游应该已经发了新额度，只是快照没跟上」⇒ 不应按没额度硬拦。
// 失败时放行是为了不把号池钉死：宁可白撞一次 403，也不要因为一条格式不对的
// 时间戳就把账号永久排除在付费调度之外。
func grantDue(refreshAt string) bool {
	s := strings.TrimSpace(refreshAt)
	if s == "" {
		return true
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return true
	}
	return !time.Now().Before(t)
}
