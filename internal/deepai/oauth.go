package deepai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// SignInURL 返回桌面端同款浏览器登录地址。
//
// 与桌面端 0.3.50–0.3.53（deepAISignInUrl）一致：
//   - 生产双域名（api.deepai.org / api2.deepai.org）统一钉死在 api.deepai.org；
//     非生产覆盖（本地测试 / 自建代理）原样沿用 c.Origin；
//   - challenge 非空时带上 PKCE 两参：
//     `code_challenge=<S256(verifier)>&code_challenge_method=S256`。
func (c *Client) SignInURL(state string, port int, challenge string) string {
	u := SignInOrigin(c.Origin) + ModelBasePath + PathSignIn
	q := url.Values{}
	q.Set("state", state)
	q.Set("port", fmt.Sprintf("%d", port))
	if challenge != "" {
		q.Set(PKCEParamChallenge, challenge)
		q.Set(PKCEMethodParam, PKCEMethodS256)
	}
	return u + "?" + q.Encode()
}

// exchangeRetryBase / exchangeMaxRetries 对齐桌面端 0.3.53 requestSignInExchange：
// PKCE v2 兑换可幂等重试最多 2 次（共 3 次尝试），退避 min(2s, 500ms*(attempt+1))。
// 定义为包级变量便于单测缩短等待时间。
var (
	exchangeRetryBase    = 500 * time.Millisecond
	exchangeMaxRetryWait = 2 * time.Second
)

const exchangeMaxRetries = 2

func exchangeRetryableStatus(status int) bool {
	switch status {
	case http.StatusConflict,
		http.StatusInternalServerError,
		http.StatusBadGateway,
		http.StatusServiceUnavailable,
		http.StatusGatewayTimeout:
		return true
	}
	return false
}

func waitExchangeBackoff(ctx context.Context, attempt int) error {
	wait := exchangeRetryBase * time.Duration(attempt+1)
	if wait > exchangeMaxRetryWait {
		wait = exchangeMaxRetryWait
	}
	if wait <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// ExchangeCode 用桌面端登录回调里的 code 换取 API Key。
//
// 对齐桌面端 0.3.53（requestSignInExchange）：
//   - verifier 非空（PKCE）时优先打 `/desktop_auth/exchange/v2/`：
//     首轮 404 立即回退到 `/desktop_auth/exchange/`；
//     409 / 500 / 502 / 503 / 504 或瞬时传输错误重试最多 2 次（共 3 次尝试）；
//   - verifier 为空时直打旧路径 `/desktop_auth/exchange/`，不做 409/5xx 重试
//     （旧接口的 code 一次性消耗，盲目重试会覆盖真实结果）。
func (c *Client) ExchangeCode(ctx context.Context, code, verifier string) (*Credentials, error) {
	payload := map[string]string{"code": code}
	if verifier != "" {
		payload[PKCEParamVerifier] = verifier
	}
	body, _ := json.Marshal(payload)

	recoverable := verifier != ""
	var (
		status   int
		respBody []byte
	)
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		path := PathExchange
		if recoverable {
			path = PathExchangeV2
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.ModelURL(path), bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")

		resp, err := c.do(req)
		if err != nil {
			if recoverable && attempt < exchangeMaxRetries && IsTransient(err) && ctx.Err() == nil {
				if werr := waitExchangeBackoff(ctx, attempt); werr != nil {
					return nil, werr
				}
				continue
			}
			return nil, err
		}

		// 首轮打 v2/ 返回 404：上游尚未开 v2 或测试桩只挂旧路径，立刻无退避回退旧路径。
		if recoverable && attempt == 0 && resp.StatusCode == http.StatusNotFound {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			recoverable = false
			continue
		}
		// v2 幂等路径遇到 409 / 5xx：最多重试 2 次。
		if recoverable && attempt < exchangeMaxRetries && exchangeRetryableStatus(resp.StatusCode) {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			if werr := waitExchangeBackoff(ctx, attempt); werr != nil {
				return nil, werr
			}
			continue
		}

		status = resp.StatusCode
		respBody, err = io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
		if err != nil {
			if recoverable && attempt < exchangeMaxRetries && IsTransient(err) && ctx.Err() == nil {
				if werr := waitExchangeBackoff(ctx, attempt); werr != nil {
					return nil, werr
				}
				continue
			}
			return nil, err
		}
		break
	}

	if status/100 != 2 {
		return nil, &HTTPError{Op: "登录换取密钥", Status: status, Body: respBody}
	}
	var out struct {
		APIKey   string `json:"api_key"`
		Username string `json:"username"`
		IsPro    bool   `json:"is_pro"`
	}
	if err := json.Unmarshal(respBody, &out); err != nil {
		return nil, fmt.Errorf("登录响应解析失败: %w", err)
	}
	if out.APIKey == "" || strings.ContainsAny(out.APIKey, "\r\n") {
		return nil, errors.New("登录响应缺少有效 API Key")
	}
	return &Credentials{APIKey: out.APIKey, Username: out.Username, IsPro: out.IsPro}, nil
}
