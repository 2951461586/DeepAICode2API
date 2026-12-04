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
	"regexp"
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
		// 0.3.56 起兑换响应可以带回账号身份（桌面端会校验并落盘）。
		// 用指针区分「字段缺失」与「值为空」。
		AccountID        *string   `json:"account_id"`
		LegacyAccountIDs *[]string `json:"legacy_account_ids"`
	}
	if err := json.Unmarshal(respBody, &out); err != nil {
		return nil, fmt.Errorf("登录响应解析失败: %w", err)
	}
	if out.APIKey == "" || strings.ContainsAny(out.APIKey, "\r\n") {
		return nil, errors.New("登录响应缺少有效 API Key")
	}
	if err := validateSignInIdentity(out.AccountID, out.LegacyAccountIDs); err != nil {
		return nil, err
	}
	return &Credentials{APIKey: out.APIKey, Username: out.Username, IsPro: out.IsPro}, nil
}

// 桌面端 0.3.56 对兑换响应里的账号身份做形状校验：
//
//	account_id          十进制数字串，首位非 0，最多 20 位；
//	legacy_account_ids  64 位小写 hex 的数组，且只有在 account_id 同时存在时才允许出现。
//
// 网关不参与桌面端的「历史账号迁移」，所以只做形状校验：形状不对说明响应被篡改或
// 上游改了契约，宁可拒登录，也不把一个可疑的 Key 写进号池。
// 有意**不**校验 legacy_account_ids 是否包含 sha256(api_key)：那个哈希的盐由桌面端
// 私有约定（deepAIAccountId）决定，猜错会把正常登录全部拒掉；对网关没有实际收益。
var (
	stableAccountIDPattern = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)
	legacyAccountIDPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

func validateSignInIdentity(accountID *string, legacy *[]string) error {
	if accountID != nil && !stableAccountIDPattern.MatchString(*accountID) {
		return errors.New("登录响应里的 account_id 格式非法")
	}
	if legacy == nil {
		return nil
	}
	if accountID == nil {
		return errors.New("登录响应带回 legacy_account_ids 却缺少 account_id")
	}
	if len(*legacy) == 0 {
		return errors.New("登录响应里的 legacy_account_ids 为空")
	}
	for _, id := range *legacy {
		if !legacyAccountIDPattern.MatchString(id) {
			return errors.New("登录响应里的 legacy_account_ids 含非法项")
		}
	}
	return nil
}
