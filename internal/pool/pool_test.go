package pool

import (
	"testing"
	"time"

	"deepaicode2api/internal/model"
)

func acct(id, group string) *model.Account {
	return &model.Account{ID: id, Name: id, APIKey: "sk-" + id, Group: group, Enabled: true}
}

// 三个健康账号应被均分。
func TestPickRoundRobins(t *testing.T) {
	s := New()
	accounts := []*model.Account{acct("a", ""), acct("b", ""), acct("c", "")}

	seen := map[string]int{}
	for i := 0; i < 30; i++ {
		got := s.Pick(accounts, "")
		if got == nil {
			t.Fatal("应有可用账号")
		}
		seen[got.ID]++
	}
	for _, id := range []string{"a", "b", "c"} {
		if seen[id] != 10 {
			t.Fatalf("账号 %s 被选中 %d 次，期望 10；分布=%v", id, seen[id], seen)
		}
	}
}

func TestPickSkipsDisabledAndFailed(t *testing.T) {
	s := New()
	good, bad, off := acct("good", ""), acct("bad", ""), acct("off", "")
	bad.Failures = 3
	bad.Status = "error"
	off.Enabled = false
	accounts := []*model.Account{good, bad, off}

	for i := 0; i < 10; i++ {
		got := s.Pick(accounts, "")
		if got == nil || got.ID != "good" {
			t.Fatalf("应只选到健康账号，实际 %v", got)
		}
	}
}

// 全组都失败时不能返回 nil：宁可把请求打出去，也不要硬阻塞。
func TestPickFallsBackWhenAllFailed(t *testing.T) {
	s := New()
	a, b := acct("a", ""), acct("b", "")
	a.Failures = 5
	b.Failures = 2
	if got := s.Pick([]*model.Account{a, b}, ""); got == nil {
		t.Fatal("全部失败时应回退到失败最少的账号")
	}
}

func TestPickRespectsGroup(t *testing.T) {
	s := New()
	accounts := []*model.Account{acct("g1", "g1"), acct("g2", "g2")}

	for i := 0; i < 5; i++ {
		if got := s.Pick(accounts, "g1"); got == nil || got.GroupName() != "g1" {
			t.Fatalf("分组隔离失效: %v", got)
		}
	}
	if got := s.Pick(accounts, "nope"); got != nil {
		t.Fatalf("不存在的分组应返回 nil，实际 %v", got)
	}
	// 空分组 = 全部分组。
	if got := s.Pick(accounts, ""); got == nil {
		t.Fatal("空分组应覆盖全部账号")
	}
}

// 有额度的账号优先：避免每次都先被上游拒一次再换号。
func TestPickPrefersQuota(t *testing.T) {
	s := New()
	now := time.Now().Unix()
	empty, full := acct("empty", ""), acct("full", "")
	empty.Theos = &model.Allowance{Enabled: true, Balance: "0.00000", CheckedAt: now}
	full.Theos = &model.Allowance{Enabled: true, Balance: "2.50000", CheckedAt: now}

	for i := 0; i < 10; i++ {
		if got := s.Pick([]*model.Account{empty, full}, ""); got == nil || got.ID != "full" {
			t.Fatalf("应优先选择有额度的账号，实际 %v", got)
		}
	}
}

// 0 额度只在「刚探过」时才算耗尽。
func TestHasQuota(t *testing.T) {
	now := time.Now().Unix()
	cases := []struct {
		name string
		a    *model.Account
		want bool
	}{
		{"nil", nil, true},
		{"无 Theos", &model.Account{}, true},
		{"未启用配额", &model.Account{Theos: &model.Allowance{Enabled: false, Balance: "0"}}, true},
		{"余额为空", &model.Account{Theos: &model.Allowance{Enabled: true}}, true},
		{"无法解析", &model.Account{Theos: &model.Allowance{Enabled: true, Balance: "n/a"}}, true},
		{"有余额", &model.Account{Theos: &model.Allowance{Enabled: true, Balance: "1.5"}}, true},
		{"刚探到 0", &model.Account{Theos: &model.Allowance{Enabled: true, Balance: "0", CheckedAt: now}}, false},
		{"陈旧的 0", &model.Account{Theos: &model.Allowance{
			Enabled: true, Balance: "0",
			CheckedAt: now - int64(QuotaStaleAfter/time.Second) - 60,
		}}, true},
		{"0 但无时间戳", &model.Account{Theos: &model.Allowance{Enabled: true, Balance: "0"}}, true},
	}
	for _, c := range cases {
		if got := HasQuota(c.a); got != c.want {
			t.Fatalf("%s: HasQuota = %v，期望 %v", c.name, got, c.want)
		}
	}
}

// PickFilteredFor(requireQuota) 是硬约束：付费模型绝不能落到负余额账号上。
//
// 旧行为（PickFiltered）是「先选有额度的、都没有就全集兜底」，所以负余额号
// 仍会被选中，每个请求白撞一次 403 theos_exhausted（2026-11-25 线上体检）。
func TestPickFilteredForRequiresQuota(t *testing.T) {
	s := New()
	now := time.Now().Unix()
	neg, pos := acct("neg", ""), acct("pos", "")
	// 负余额必须带「grant 还没到」的 refresh_at 才算确定没额度（见 HasQuota）。
	neg.Theos = &model.Allowance{
		Enabled: true, Balance: "-13.89000", CheckedAt: now,
		RefreshAt: time.Now().Add(6 * time.Hour).UTC().Format(time.RFC3339),
	}
	pos.Theos = &model.Allowance{Enabled: true, Balance: "2.50000", CheckedAt: now}

	// 免费模型（requireQuota=false）：保持旧语义，池里还有号就绝不硬阻塞。
	if got := s.PickFilteredFor([]*model.Account{neg}, "", nil, false); got == nil {
		t.Fatal("免费模型不应因为负余额而无号可用")
	}
	// 付费模型（requireQuota=true）：只有负余额号时返回 nil，由调用方报「无可用账号」。
	if got := s.PickFilteredFor([]*model.Account{neg}, "", nil, true); got != nil {
		t.Fatalf("付费模型不应选到负余额账号，实际 %v", got.ID)
	}
	// 两类都在时选有钱的那个。
	for i := 0; i < 10; i++ {
		if got := s.PickFilteredFor([]*model.Account{neg, pos}, "", nil, true); got == nil || got.ID != "pos" {
			t.Fatalf("付费模型应选到有余额的账号，实际 %v", got)
		}
	}
}

// HasEligibleFor 与 PickFilteredFor 必须同口径，否则「说有号、选不到」。
func TestHasEligibleForRequiresQuota(t *testing.T) {
	s := New()
	now := time.Now().Unix()
	neg := acct("neg", "")
	neg.Theos = &model.Allowance{Enabled: true, Balance: "0", CheckedAt: now}

	if !s.HasEligibleFor([]*model.Account{neg}, "", false) {
		t.Fatal("免费模型口径下应认为有可调度账号")
	}
	if s.HasEligibleFor([]*model.Account{neg}, "", true) {
		t.Fatal("付费模型口径下不应认为有可调度账号")
	}
}

func TestPickEmpty(t *testing.T) {
	if got := New().Pick(nil, ""); got != nil {
		t.Fatalf("空号池应返回 nil，实际 %v", got)
	}
}

// 被上游策略拦截（social_login_required）的账号不应再被调度。
func TestPickSkipsBlocked(t *testing.T) {
	s := New()
	blocked, good := acct("blocked", ""), acct("good", "")
	blocked.Status = model.StatusBlocked
	accounts := []*model.Account{blocked, good}

	for i := 0; i < 10; i++ {
		if got := s.Pick(accounts, ""); got == nil || got.ID != "good" {
			t.Fatalf("应跳过被拦截账号，实际 %v", got)
		}
	}
	if got := s.Pick([]*model.Account{blocked}, ""); got != nil {
		t.Fatalf("只剩被拦截账号时应返回 nil，实际 %v", got)
	}
}

// TestPickSkipsQuotaExhausted 固化「当日额度用完」的调度跳过：
// QuotaUntil 之前不可选（否则每个请求都白撞 403），到点自动恢复。
func TestPickSkipsQuotaExhausted(t *testing.T) {
	now := time.Now().Unix()
	accts := []*model.Account{
		{ID: "a", Enabled: true, Status: "ok", QuotaUntil: now + 3600},
		{ID: "b", Enabled: true, Status: "ok"},
	}
	s := New()
	for i := 0; i < 3; i++ {
		got := s.Pick(accts, "")
		if got == nil || got.ID != "b" {
			t.Fatalf("应只选中未耗尽额度的账号，实际 %+v", got)
		}
	}

	// 过期后恢复可选。
	accts[0].QuotaUntil = now - 1
	seen := map[string]bool{}
	for i := 0; i < 8; i++ {
		if got := s.Pick(accts, ""); got != nil {
			seen[got.ID] = true
		}
	}
	if !seen["a"] || !seen["b"] {
		t.Fatalf("额度恢复后两个账号都应参与轮询，实际 %v", seen)
	}
}

// TestHasQuotaNegativeBalance 固化「负余额 ≠ 陈旧的 0」。
//
// 0 可能是「刚入池、当日额度还没下发」，所以陈旧就要放行；负数是已经超额消耗，
// 只能等上游 grant（refresh_at）。2026-11-25 线上 17 个号里 quota_fresh 只有 2 个，
// 若负数也按陈旧放行，付费硬约束（requireQuota）就只会拦掉刚探过的那几个。
func TestHasQuotaNegativeBalance(t *testing.T) {
	now := time.Now()
	future := now.Add(6 * time.Hour).UTC().Format(time.RFC3339)
	past := now.Add(-6 * time.Hour).UTC().Format(time.RFC3339)
	staleChecked := now.Add(-2 * time.Hour).Unix()

	cases := []struct {
		name string
		a    *model.Account
		want bool
	}{
		{"负余额+refresh 未到（快照很旧）", &model.Account{Theos: &model.Allowance{
			Enabled: true, Balance: "-13.89402", RefreshAt: future, CheckedAt: staleChecked,
		}}, false},
		{"负余额+refresh 已过（grant 应已下发）", &model.Account{Theos: &model.Allowance{
			Enabled: true, Balance: "-13.89402", RefreshAt: past, CheckedAt: staleChecked,
		}}, true},
		{"负余额+无 refresh", &model.Account{Theos: &model.Allowance{
			Enabled: true, Balance: "-0.04773", CheckedAt: staleChecked,
		}}, true},
		{"负余额+refresh 格式不对", &model.Account{Theos: &model.Allowance{
			Enabled: true, Balance: "-0.04773", RefreshAt: "2026-11-26 09:56", CheckedAt: staleChecked,
		}}, true},
		{"旧的 0（陈旧放行）", &model.Account{Theos: &model.Allowance{
			Enabled: true, Balance: "0", RefreshAt: future, CheckedAt: staleChecked,
		}}, true},
	}
	for _, c := range cases {
		if got := HasQuota(c.a); got != c.want {
			t.Fatalf("%s: HasQuota = %v，期望 %v", c.name, got, c.want)
		}
	}
}

// TestPlanOrderExplainsReasons 固化纯函数规划器的顺序与理由（可解释、可回放）。
func TestPlanOrderExplainsReasons(t *testing.T) {
	now := time.Now().Unix()
	preferred, highFail, lowFail, zero, blocked, skipped := acct("preferred", ""),
		acct("highfail", ""), acct("lowfail", ""), acct("zero", ""), acct("blocked", ""), acct("skipped", "")
	preferred.Failures = 2
	highFail.Failures = 3
	lowFail.Failures = 1
	for _, a := range []*model.Account{preferred, highFail, lowFail} {
		a.Theos = &model.Allowance{Enabled: true, Balance: "5", CheckedAt: now}
	}
	zero.Theos = &model.Allowance{Enabled: true, Balance: "0", CheckedAt: now}
	blocked.Status = model.StatusBlocked
	accounts := []*model.Account{highFail, preferred, lowFail, zero, blocked, skipped}
	skip := func(a *model.Account) bool { return a.ID == "skipped" }

	// 免费模型（requireQuota=false）：preferred → 有额度档按失败数排序 → 零额度档兜底。
	plan := PlanOrder(accounts, "", "preferred", skip, false, 0)
	got := make([]string, 0, len(plan))
	for _, c := range plan {
		got = append(got, string(c.Reason)+":"+c.Account.ID)
	}
	want := []string{"preferred:preferred", "quota:lowfail", "quota:highfail", "fallback:zero"}
	if len(got) != len(want) {
		t.Fatalf("计划 = %v，期望 %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("计划第 %d 项 = %q，期望 %q（完整 %v）", i, got[i], want[i], got)
		}
	}

	// 付费模型（requireQuota=true）：没有 fallback 档，零余额账号不进计划。
	plan = PlanOrder(accounts, "", "", skip, true, 1)
	for _, c := range plan {
		if c.Reason == PlanReasonFallback || c.Account.ID == "zero" {
			t.Fatalf("付费模型不应包含零余额兜底: %v", c.Account.ID)
		}
	}
	if len(plan) != 3 {
		t.Fatalf("付费计划应有 3 个有额度账号，实际 %d", len(plan))
	}
}

// TestPlanRouteOrderAndFallback 固化「同号重试 > 粘性 > 常规轮询（避冷却）」的
// 单一计划顺序，以及冷却全部命中时的兜底。
func TestPlanRouteOrderAndFallback(t *testing.T) {
	now := time.Now().Unix()
	a, b, c := acct("a", ""), acct("b", ""), acct("c", "")
	for _, x := range []*model.Account{a, b, c} {
		x.Theos = &model.Allowance{Enabled: true, Balance: "5", CheckedAt: now}
	}
	accounts := []*model.Account{a, b, c}

	plan := PlanRoute(accounts, RoutePlan{Sticky: "a", RetrySame: "b", Cursor: 0})
	if len(plan) != 3 || plan[0].Reason != PlanReasonRetrySame || plan[0].Account.ID != "b" ||
		plan[1].Reason != PlanReasonSticky || plan[1].Account.ID != "a" {
		t.Fatalf("计划顺序错: %+v", plan)
	}

	// 冷却排除粘性号：无同号重试时日计划跳过粘性号。
	cool := func(x *model.Account) bool { return x.ID == "a" }
	plan = PlanRoute(accounts, RoutePlan{Sticky: "a", AvoidCooling: cool})
	for _, cand := range plan {
		if cand.Account.ID == "a" && cand.Reason == PlanReasonSticky {
			t.Fatalf("冷却中的粘性号不应进 sticky 档: %+v", plan)
		}
	}
	if len(plan) == 0 || plan[0].Account.ID == "a" {
		t.Fatalf("应优先选未被冷却的账号: %+v", plan)
	}

	// 全部冷却：放开冷却兜底，仍给出候选（宁可走慢出口也不对外 429）。
	allCool := func(*model.Account) bool { return true }
	plan = PlanRoute(accounts, RoutePlan{Sticky: "a", AvoidCooling: allCool})
	if len(plan) == 0 {
		t.Fatal("全部冷却时应回退常规调度而不是空计划")
	}

	// 同号重试忽略出口冷却（单次抖动后先保前缀缓存）。
	plan = PlanRoute(accounts, RoutePlan{RetrySame: "a", AvoidCooling: allCool})
	if len(plan) == 0 || plan[0].Reason != PlanReasonRetrySame || plan[0].Account.ID != "a" {
		t.Fatalf("同号重试应忽略冷却: %+v", plan)
	}
}

// TestQuotaExhaustedStillPickableForFreeModels 固化 PR #17：theos_exhausted
// （QuotaUntil）只影响计量模型；免费模型仍可选到该账号，付费模型必须避开，
// 且 HasEligibleFor 与选号同口径。
func TestQuotaExhaustedStillPickableForFreeModels(t *testing.T) {
	s := New()
	a := acct("q", "")
	a.QuotaUntil = time.Now().Add(time.Hour).Unix()
	accounts := []*model.Account{a}

	// 免费模型（requireQuota=false）：首轮跳过耗尽号，兜底档仍能选中它。
	if got := s.PickFilteredFor(accounts, "", nil, false); got == nil || got.ID != "q" {
		t.Fatalf("免费模型应能兜底选到 theos_exhausted 账号，实际 %v", got)
	}
	// 付费模型（requireQuota=true）：不得选中。
	if got := s.PickFilteredFor(accounts, "", nil, true); got != nil {
		t.Fatalf("付费模型不应选中 theos_exhausted 账号，实际 %v", got.ID)
	}
	if !s.HasEligibleFor(accounts, "", false) {
		t.Fatal("免费模型应认为 theos_exhausted 账号可用（兜底档）")
	}
	if s.HasEligibleFor(accounts, "", true) {
		t.Fatal("付费模型不应认为 theos_exhausted 账号可用")
	}

	// 计划函数同口径：免费 PlanOrder/PlanRoute 有 fallback 档；付费没有候选。
	freePlan := PlanOrder(accounts, "", "", nil, false, 0)
	if len(freePlan) != 1 || freePlan[0].Account.ID != "q" || freePlan[0].Reason != PlanReasonFallback {
		t.Fatalf("免费 PlanOrder 应以 fallback 档包含耗尽号: %+v", freePlan)
	}
	if paidPlan := PlanOrder(accounts, "", "", nil, true, 0); len(paidPlan) != 0 {
		t.Fatalf("付费 PlanOrder 不应有候选: %+v", paidPlan)
	}
	if freeRoute := PlanRoute(accounts, RoutePlan{}); len(freeRoute) != 1 {
		t.Fatalf("免费 PlanRoute 应有候选: %+v", freeRoute)
	}
	if paidRoute := PlanRoute(accounts, RoutePlan{RequireQuota: true}); len(paidRoute) != 0 {
		t.Fatalf("付费 PlanRoute 不应有候选: %+v", paidRoute)
	}
}
