package store

import (
	"time"
)

// --- 设置 / 统计 / 日志 ---

// Settings 返回设置快照（已归一化）。
//
// 归一化放在读取处而不是写入处：手改过状态文件、旧版本落下缺字段的文件，
// 都会从这里得到一致的可运行值，消费端不必再各自兜底（见 settings.go）。
func (s *Store) Settings() Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cp := s.st.Settings
	cp.ModelAliases = map[string]string{}
	for k, v := range s.st.Settings.ModelAliases {
		cp.ModelAliases[k] = v
	}
	return cp.Normalize()
}

// UpdateSettings 局部更新设置。
func (s *Store) UpdateSettings(fn func(*Settings)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(&s.st.Settings)
}

// statsDayLayout 是「当日用量」的日期键格式（本地时区）。
const statsDayLayout = "2006-01-02"

// StatusClientGone 是「客户端已断开」的日志状态码（沿用 nginx 的 499 约定）。
//
// 值与 HTTP 规范无关（499 不是标准码）：它只出现在**我们自己的请求日志**里，
// 表示「上游没出错，是调用方先走了」——客户端断开、关标签页、SDK 超时取消。
// 之所以要单独区分：这类请求既不是成功也不是我们/上游的失败，算进失败率会把
// 成功率画成一条假的下降线，而且会让「上游到底稳不稳」变得看不出来。
const StatusClientGone = 499

// rollStatsDay 在跨天时把当日计数清零并更新日期键。
//
// 放在 Record 的写锁内：它需要同时改 Day 与三个计数器，分开做会出现
// 「日期已翻页但计数还是昨天」的中间态。调用方必须持有 s.mu 写锁。
func rollStatsDay(st *Stats, now time.Time) {
	today := now.Format(statsDayLayout)
	if st.Day == today {
		return
	}
	st.Day = today
	st.DayTokensIn = 0
	st.DayTokensOut = 0
	st.DayCachedTokens = 0
	st.DayCacheWriteTokens = 0
}

// Stats 返回统计快照。
//
// 读路径也做一次跨天判定（只改副本）：重启后当天还没发过请求时，
// 不能把昨天的当日用量当成今天的展示出去。
func (s *Store) Stats() Stats {
	s.mu.RLock()
	st := s.st.Stats
	s.mu.RUnlock()
	if st.Day != time.Now().Format(statsDayLayout) {
		st.Day = time.Now().Format(statsDayLayout)
		st.DayTokensIn = 0
		st.DayTokensOut = 0
		st.DayCachedTokens = 0
		st.DayCacheWriteTokens = 0
	}
	return st
}

// Logs 返回最近的日志。
func (s *Store) Logs(limit int) []LogEntry {
	s.mu.RLock()
	logs := s.logs
	s.mu.RUnlock()
	if logs == nil {
		return nil
	}
	return logs.tail(limit)
}

// OutcomeFailed 是「一次请求是否算失败」的唯一口径。
//
// 499（客户端先断开）不计失败；其余 status>=400 或带 Err 的都算。
// Store.Record、/metrics 的 outcome 计数与对账测试都走这一处，
// 新调用点不得再自己写一遍 (status>=400 || err!="")。
func OutcomeFailed(e LogEntry) bool {
	return (e.Status >= 400 || e.Err != "") && e.Status != StatusClientGone
}

// Record 记录一次请求结果并更新统计。
func (s *Store) Record(e LogEntry, outChars int) {
	s.mu.Lock()
	s.st.Stats.TotalRequests++
	// 499 是「客户端先走了」：既不计成功也不计失败，只留在日志里供排查。
	// 否则一个关标签页的动作就会把线上失败率抬高（实测里 502 有 3/4 是这种）。
	if OutcomeFailed(e) {
		s.st.Stats.FailedRequests++
	}
	s.st.Stats.TotalCharsOut += int64(outChars)
	s.st.Stats.TotalTokensIn += int64(e.TokensIn)
	s.st.Stats.TotalTokensOut += int64(e.TokensOut)
	s.st.Stats.TotalCachedTokens += int64(e.CachedTokens)
	s.st.Stats.TotalCacheWriteTokens += int64(e.CacheWriteTokens)
	// 当日用量：跨天时先清零（不用定时任务，读路径上判定即可）。
	rollStatsDay(&s.st.Stats, time.Now())
	s.st.Stats.DayTokensIn += int64(e.TokensIn)
	s.st.Stats.DayTokensOut += int64(e.TokensOut)
	s.st.Stats.DayCachedTokens += int64(e.CachedTokens)
	s.st.Stats.DayCacheWriteTokens += int64(e.CacheWriteTokens)
	s.st.Stats.TotalCost += e.Cost
	s.statsDirty = true
	keep := s.st.Settings.LogKeep
	logs := s.logs
	s.mu.Unlock()

	// 日志写入（含文件 IO）放在锁外：它不应该阻塞号池调度。
	if logs != nil {
		_ = logs.append(e, keep)
	}
}

// QueryLogs 按条件查询日志。
//
// 走文件扫描（最多读尾部 4MB），所以能回溯超过内存环形缓冲的历史；
// 文件不可读时退回内存环形缓冲。limit<=0 时默认 200。
func (s *Store) QueryLogs(f QueryFilter) []LogEntry {
	if f.Limit <= 0 {
		f.Limit = 200
	}
	s.mu.RLock()
	logs := s.logs
	s.mu.RUnlock()
	if logs == nil {
		return nil
	}
	out, err := logs.scan(f)
	if err != nil {
		return logs.query(f)
	}
	return out
}

// ClearLogs 清空日志（内存环形缓冲与文件）。
func (s *Store) ClearLogs() {
	s.mu.RLock()
	logs := s.logs
	s.mu.RUnlock()
	if logs != nil {
		_ = logs.clear()
	}
}

// ClearStats 重置统计。
func (s *Store) ClearStats() {
	s.mu.Lock()
	started := s.st.Stats.StartedAt
	if started == 0 {
		started = time.Now().Unix()
	}
	// 保留 StartedAt（进程起点），单独记 ResetAt：日志不清空，
	// 控制台需要能解释「统计数小于日志条数」。
	day := time.Now().Format(statsDayLayout)
	s.st.Stats = Stats{StartedAt: started, ResetAt: time.Now().Unix(), Day: day}
	s.statsDirty = true
	s.mu.Unlock()
}
