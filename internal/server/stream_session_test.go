package server

import (
	"bufio"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestStreamSessionCommitPoint 固化提交点状态机的两条语义：
// 提交前出错 → HTTP 错误信封（协议由 kind 决定）；提交后出错 → 流内 error 事件。
func TestStreamSessionCommitPoint(t *testing.T) {
	errBoom := errors.New("boom")

	// 提交前（还没写任何字节）：OpenAI 信封 502。
	rec := httptest.NewRecorder()
	newStreamSession(rec, reqLog{}, streamOpenAI).finish(errBoom)
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), `"upstream_error"`) {
		t.Fatalf("OpenAI 提交前错误应回 502 信封，实际 %d: %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("提交前不应写成 SSE，Content-Type = %q", ct)
	}

	// 提交前：Anthropic 信封 502。
	rec = httptest.NewRecorder()
	newStreamSession(rec, reqLog{}, streamAnthropic).finish(errBoom)
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), `"type":"error"`) {
		t.Fatalf("Anthropic 提交前错误应回 502 信封，实际 %d: %s", rec.Code, rec.Body.String())
	}

	// 提交后：OpenAI 流内 error + [DONE]，HTTP 已是 200。
	rec = httptest.NewRecorder()
	ss := newStreamSession(rec, reqLog{}, streamOpenAI)
	ss.data([]byte(`{"choices":[]}`))
	ss.finish(errBoom)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `"upstream_error"`) || !strings.Contains(body, "data: [DONE]") {
		t.Fatalf("OpenAI 提交后错误应收尾为 error 帧 + [DONE]，实际 %d: %s", rec.Code, body)
	}

	// 提交后：Anthropic 流内 error 事件（不能有 message_stop）。
	rec = httptest.NewRecorder()
	ss = newStreamSession(rec, reqLog{}, streamAnthropic)
	ss.sendJSON("message_start", map[string]any{"type": "message_start"})
	ss.finish(errBoom)
	body = rec.Body.String()
	if !strings.Contains(body, "event: error") || strings.Contains(body, "message_stop") {
		t.Fatalf("Anthropic 提交后应只发 error 终止事件：%s", body)
	}

	// 提交后：Responses 流内 error 事件带 type 字段（两条 responses 路径统一）。
	rec = httptest.NewRecorder()
	ss = newStreamSession(rec, reqLog{}, streamResponses)
	ss.event("response.created", []byte(`{}`))
	ss.finish(errBoom)
	body = rec.Body.String()
	if !strings.Contains(body, "event: error") || !strings.Contains(body, `"type":"error"`) {
		t.Fatalf("Responses 提交后应发 event: error 且带 type：%s", body)
	}

	// 空成功流（未提交即成功）：仍建立 SSE 响应并补 [DONE]。
	rec = httptest.NewRecorder()
	newStreamSession(rec, reqLog{}, streamOpenAI).finish(nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "data: [DONE]") {
		t.Fatalf("空成功流应补 [DONE]，实际 %d: %s", rec.Code, rec.Body.String())
	}
}

// hijackTruncated 让假上游回 200 + 声明 Content-Length 后提前断连，
// 制造「首帧前」/「首帧后」两种 body 读取错误（io.ErrUnexpectedEOF）。
func hijackTruncated(t *testing.T, prefix string) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			t.Error("上游不支持 Hijack")
			return
		}
		conn, buf, err := hj.Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		_, _ = buf.WriteString("HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nContent-Length: 100\r\n\r\n" + prefix)
		_ = buf.Flush()
		// 立刻断连：声明的 100 字节没发完 → 客户端读 body 得到 unexpected EOF。
		if tc, ok := conn.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
	}
}

// TestStreamPreCommitErrorBecomesHTTPError 固化：上游 200 但首帧前就断流时，
// 网关应回 HTTP 错误而不是 200 + SSE error（提交点前仍可拿到状态码）。
func TestStreamPreCommitErrorBecomesHTTPError(t *testing.T) {
	u := newUpstream(t, hijackTruncated(t, ""))
	s, key := newTestServer(t, u)

	rec := do(t, s, http.MethodPost, "/v1/chat/completions", key,
		`{"model":"glm-5.3-flash","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("chat 首帧前断流应回 502（而不是 200 SSE），实际 %d: %s", rec.Code, rec.Body.String())
	}

	rec = do(t, s, http.MethodPost, "/v1/messages", key,
		`{"model":"claude-sonnet-4","max_tokens":32,"stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), `"type":"error"`) {
		t.Fatalf("messages 首帧前断流应回 502 Anthropic 信封，实际 %d: %s", rec.Code, rec.Body.String())
	}
}

// TestStreamPostCommitErrorKeepsSSE 固化：已经发出首帧后再断流，HTTP 状态已固定 200，
// 只能按协议发流内 error 事件收尾。
func TestStreamPostCommitErrorKeepsSSE(t *testing.T) {
	chunk := "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hi\"}}]}\n\n"
	u := newUpstream(t, hijackTruncated(t, chunk))
	s, key := newTestServer(t, u)

	rec := do(t, s, http.MethodPost, "/v1/chat/completions", key,
		`{"model":"glm-5.3-flash","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("已提交后应保持 200，实际 %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"content":"hi"`) || !strings.Contains(body, `"upstream_error"`) || !strings.Contains(body, "data: [DONE]") {
		t.Fatalf("应保留首帧并补 error 帧 + [DONE]：%s", body)
	}

	rec = do(t, s, http.MethodPost, "/v1/messages", key,
		`{"model":"claude-sonnet-4","max_tokens":32,"stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("messages 已提交后应保持 200，实际 %d: %s", rec.Code, rec.Body.String())
	}
	body = rec.Body.String()
	if !strings.Contains(body, "event: message_start") || !strings.Contains(body, "event: error") {
		t.Fatalf("messages 已提交后应保留 message_start 并补 error 事件：%s", body)
	}
}

// 确保 SSE 帧解析仍正确（bufio 依赖用到的地方）。
var _ = bufio.NewReader
var _ io.Reader = strings.NewReader("")
