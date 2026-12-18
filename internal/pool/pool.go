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
	// PlanReasonPreferred：调用方指定的首选账号（会话粘性 / 同号重试）。
	PlanReasonPreferred PlanReason = "preferred"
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
	ok := func(a *model.Account) bool {
		return a != nil && zero.Eligible(a, group) && (skip == nil || !skip(a))
	}
	seen := make(map[*model.Account]bool, n)
	out := make([]Candidate, 0, n)
	if prefer != "" {
		for _, a := range accounts {
			if ok(a) && a.ID == prefer && (!requireQuota || HasQuota(a)) {
				out = append(out, Candidate{Account: a, Reason: PlanReasonPreferred})
				seen[a] = true
				break
			}
		}
	}
	addPass := func(needQuota bool, reason PlanReason) {
		start := len(out)
		for i := 0; i < n; i++ {
			a := accounts[(cursor+i)%n]
			if seen[a] || !ok(a) {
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
	addPass(true, PlanReasonQuota)
	if !requireQuota {
		addPass(false, PlanReasonFallback)
	}
	return out
}

// Eligible 报告账号在指定分组下是否可被调度（启用 / 未拦截 / 额度未用尽 / 分组匹配）。
//
// 这是选号策略的“单账号版本”：调度本身、会话粘性（先试绑定的那个号）、
// 以及「池里还有没有号」的判断必须用同一套判定，否则会出现“说有号、选不到”
// 或“绑到一个已被拦截的号”这类不一致。
func (s *Scheduler) Eligible(a *model.Account, group string) bool {
	if a == nil || !a.Enabled {
		return false
	}
	// 上游策略拦截（social_login_required）是账号级终态：
	// 继续轮询只会把每个请求都撞一次 403。
	if a.Status == model.StatusBlocked {
		return false
	}
	// 当日额度用完（theos_exhausted）：到点前不参与调度，避免每个请求
	// 都白撞一次 403。过了 QuotaUntil 自动恢复，无需人工处理。
	if a.QuotaUntil > 0 && time.Now().Unix() < a.QuotaUntil {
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
	now := time.Now().Unix()
	for _, a := range accounts {
		if a == nil || !a.Enabled || a.Status == model.StatusBlocked {
			continue
		}
		if a.QuotaUntil > 0 && now < a.QuotaUntil {
			continue
		}
		if group != "" && !strings.EqualFold(a.GroupName(), group) {
			continue
		}
		if requireQuota && !HasQuota(a) {
			continue
		}
		return true
	}
	return false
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
