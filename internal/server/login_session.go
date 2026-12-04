package server

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"deepaicode2api/internal/deepai"
)

// loginTTL 是一次浏览器登录会话的最长存活时间。
//
// 超过它之后，本机回环监听与会话都作废：上游下发的 code 有同样的量级，
// 继续留着只会占端口与内存。
const loginTTL = 10 * time.Minute

type loginResult struct {
	Creds *deepai.Credentials
	Err   string
}

type loginSession struct {
	ID      string
	State   string
	Port    int
	Created time.Time
	srv     *http.Server
	// Verifier / Challenge 是本会话的 PKCE 对（关闭 PKCE 时两者为空）。
	//
	// Challenge 只发给上游（authorize URL），Verifier 只在兑换时回传：
	// 两者必须同时存在或同时为空，不能只发其中一个。
	Verifier  string
	Challenge string

	mu         sync.Mutex
	result     *loginResult
	exchanging bool // 已有一路在用 code 换 Key（本机回调与「粘贴回调 URL」互斥）
	consumed   bool // 已入池并收尾；poll 与粘贴只允许一方完成收尾
}

// setResult 记录兑换结果；已有结果时不覆盖（先到先得）。
func (s *loginSession) setResult(r *loginResult) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.result != nil {
		return false
	}
	s.result = r
	return true
}

// snapshotResult 返回当前结果（nil 表示仍在等待）。
func (s *loginSession) snapshotResult() *loginResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.result
}

// beginExchange 抢占「用 code 换 Key」的唯一名额。
//
// 本机回调与粘贴回调 URL 是两条并行入口，而同一个 code 只能兑换一次
// （上游对第二次报 400/401）。这里把兑换串行化，谁先拿到谁兑换。
func (s *loginSession) beginExchange() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.consumed || s.exchanging || s.result != nil {
		return false
	}
	s.exchanging = true
	return true
}

// claim 收尾：返回本次结果并把会话标记为已消费（重复调用返回 nil）。
func (s *loginSession) claim() *loginResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.consumed {
		return nil
	}
	s.consumed = true
	return s.result
}

type loginSessions struct {
	mu sync.Mutex
	m  map[string]*loginSession
}

func newLoginSessions() *loginSessions { return &loginSessions{m: map[string]*loginSession{}} }

func (ls *loginSessions) put(s *loginSession) {
	ls.mu.Lock()
	defer ls.mu.Unlock()
	for k, v := range ls.m {
		if time.Since(v.Created) > loginTTL {
			delete(ls.m, k)
			go shutdownLoginServer(v.srv)
		}
	}
	ls.m[s.ID] = s
}

func (ls *loginSessions) get(id string) *loginSession {
	ls.mu.Lock()
	defer ls.mu.Unlock()
	// 顺手回收陈旧的兄弟会话（连同它们的回环监听）。
	//
	// 只在 put 时清理不够：「发起登录 → 用户放弃 → 再也不发起」这条路径会让
	// 会话与监听一直留着（每个占一个端口）。登录页每次轮询 / 打开都会走到这里，
	// 相当于低频 janitor，不需要额外的后台 goroutine。
	//
	// 请求的那个会话即使已过期也原样返回：调用方需要区分「过期」（429/200+expired）
	// 与「不存在」（404），不能在这里被吞成 nil。
	for k, v := range ls.m {
		if k == id {
			continue
		}
		if time.Since(v.Created) > loginTTL {
			delete(ls.m, k)
			go shutdownLoginServer(v.srv)
		}
	}
	return ls.m[id]
}

func (ls *loginSessions) remove(id string) *loginSession {
	ls.mu.Lock()
	defer ls.mu.Unlock()
	s := ls.m[id]
	delete(ls.m, id)
	return s
}

func shutdownLoginServer(srv *http.Server) {
	if srv == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}

// loginSessionGoneMessage 解释「会话不在内存里」时用户该做什么。
//
// 登录会话只存在进程内存（Server.Login）。网关重启——容器换版、崩溃重启、
// healthcheck 杀进程——会把所有进行中的登录一次性清空，此时入口只能拿到 404。
// 但进程年龄小不等于重启过（刚启动几分钟的网关本来就这样），所以只把 uptime
// 作为事实写出、把「重启」作为条件解释，不做断言。
func loginSessionGoneMessage() string {
	if up := deepai.UptimeSeconds(); up < int(loginTTL.Seconds()) {
		return fmt.Sprintf("登录会话不存在或已结束（同一个 code 只能兑换一次）。本进程只运行了 %d 秒：若网关在这期间重启过（换版 / 崩溃重启），进行中的登录已随内存清空，请重新发起登录", up)
	}
	return "登录会话不存在或已结束（同一个 code 只能兑换一次），请重新发起登录"
}
