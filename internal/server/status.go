package server

import (
	"net/http"

	"deepaicode2api/internal/store"
)

// 为什么在 server 而不是 internal/httpx：这个映射要知道「领域错误」（上游
// HTTPError / 客户端断开），属于装配层的知识。放在 httpx 会让一个自称
// 「纯叶子」的 HTTP 工具包反向依赖 deepai 与 store（持久化层）。

// StatusOf 把一次请求的错误映射成日志里的状态码。
//
// 分类本身在 failurePolicy/policyFor（与客户端信封、重试动作同源），
// 这里只做一层日志口径转换：
//   - 4xx/5xx（含 body-cap 的 400、上游真实状态）直接采信；
//   - 客户端断开记 499（不计失败，见 store.OutcomeFailed），不写响应；
//   - 上游 3xx / 其他一律记 502（与旧口径一致：不能让日志里的「成功」掩盖异常）。
func StatusOf(err error) int {
	if err == nil {
		return http.StatusOK
	}
	p := policyFor(err)
	if p.clientGone {
		return store.StatusClientGone
	}
	if p.status >= 400 && p.status < 600 {
		return p.status
	}
	return http.StatusBadGateway
}
