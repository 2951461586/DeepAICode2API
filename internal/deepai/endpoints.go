package deepai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"time"
)

// FetchModels 拉取上游模型目录（2026-11-14 起必须带 Api-Key）。
//
// acct 非 nil 时带该账号的 Key；acct 为 nil 时仍发匿名请求（仅用于无账号连通性探测）。
func (c *Client) FetchModels(ctx context.Context, acct *Account) ([]Model, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.ModelURL(PathModels), nil)
	if err != nil {
		return nil, "", err
	}
	c.commonHeaders(req, acct)

	resp, err := c.do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxJSONBytes))
	if err != nil {
		return nil, "", err
	}
	if resp.StatusCode/100 != 2 {
		return nil, "", &HTTPError{Op: "模型目录", Status: resp.StatusCode, Body: body}
	}

	var payload struct {
		Models  []Model `json:"models"`
		Default string  `json:"default"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, "", fmt.Errorf("模型目录解析失败: %w", err)
	}
	models := make([]Model, 0, len(payload.Models))
	seen := map[string]bool{}
	for _, m := range payload.Models {
		if m.ID == "" || seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		if m.Input == nil {
			m.Input = []string{"text"}
		}
		models = append(models, m)
	}
	if len(models) == 0 {
		return nil, "", errors.New("上游模型目录为空")
	}
	def := payload.Default
	if def == "" {
		def = models[0].ID
	}
	return models, def, nil
}

// OpenModel 发起一次推理请求，返回未经读取的响应。
//
// path 取 PathChat 或 PathResponses；affinity 作为 X-Session-Affinity 透传。
func (c *Client) OpenModel(ctx context.Context, acct *Account, path string, body []byte, affinity string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.ModelURL(path), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	c.commonHeaders(req, acct)
	// 桌面端在转发推理前会记一次 lastRelayAt，心跳里的 pi 字段由此得来。
	c.markRelay(acct)
	if affinity != "" {
		req.Header.Set(HeaderAffinity, affinity)
	}
	// 0.3.52 车道 8：模型调用带「请求标签」自证（helper 不可用 / 模式 off / 无有效 nonce 时省略）。
	if proof := c.proofCallValue(acct, body); proof != "" {
		req.Header.Set(HeaderProof, proof)
	}
	return c.do(req)
}

// Theos 查询账号的免费额度 / 余额（同时承担签到通道职责）。
func (c *Client) Theos(ctx context.Context, acct *Account) (*Allowance, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.ModelURL(PathTheos), nil)
	if err != nil {
		return nil, err
	}
	c.commonHeaders(req, acct)
	c.applyCheckInHeaders(req, acct)
	sentNonce := req.Header.Get(HeaderCheckIn)
	// 0.3.52 车道 8：/theos 带「签到证明」自证（输入里带即将回传的 nonce）。
	if proof := c.proofCheckInValue(acct, sentNonce); proof != "" {
		req.Header.Set(HeaderProof, proof)
	}

	resp, err := c.do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	// 请求带上了 nonce 就说明这一次是回传：签到完成（403 拒绝也算）。
	c.markAcked(acct, sentNonce)
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxJSONBytes))
	if err != nil {
		return nil, err
	}
	// 无论成功还是拒绝，都先吃掉签到挑战：上游在 403 里也会下发。
	c.captureCheckIn(acct, body)
	if resp.StatusCode/100 != 2 {
		httpErr := &HTTPError{Op: "查询 Theos", Status: resp.StatusCode, Body: body}
		if httpErr.CheckInRefused() {
			c.lockCheckIn(acct, CheckInRefusedLock)
		}
		return nil, httpErr
	}
	var out Allowance
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("Theos 响应解析失败: %w", err)
	}
	out.CheckedAt = time.Now().Unix()
	if out.LaneVersion > 0 && c.LaneHook != nil {
		c.LaneHook(out.LaneVersion)
	}
	return &out, nil
}

// UsageSummary 查询账号订阅 / 用量（保持 Node fetch 的 node UA，不覆盖成 DesktopUserAgent）。
func (c *Client) UsageSummary(ctx context.Context, acct *Account) (*UsageSummary, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.RootURL(PathUsageSummary), nil)
	if err != nil {
		return nil, err
	}
	c.commonHeaders(req, acct)

	resp, err := c.do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxJSONBytes))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		return nil, &HTTPError{Op: "查询用量", Status: resp.StatusCode, Body: body}
	}
	var out UsageSummary
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("用量响应解析失败: %w", err)
	}
	return &out, nil
}

// WebSearch 调用上游联网搜索能力。
func (c *Client) WebSearch(ctx context.Context, acct *Account, payload []byte) ([]byte, error) {
	return c.postJSON(ctx, acct, PathWebSearch, payload, "联网搜索")
}

// FindService 调用上游服务推荐能力。
func (c *Client) FindService(ctx context.Context, acct *Account, payload []byte) ([]byte, error) {
	return c.postJSON(ctx, acct, PathFindService, payload, "服务搜索")
}

func (c *Client) postJSON(ctx context.Context, acct *Account, path string, payload []byte, op string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.ModelURL(path), bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	c.commonHeaders(req, acct)

	resp, err := c.do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxJSONBytes))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		return nil, &HTTPError{Op: op, Status: resp.StatusCode, Body: body}
	}
	return body, nil
}

// Transcribe 把音频转发到上游语音转文字接口。
func (c *Client) Transcribe(ctx context.Context, acct *Account, filename, contentType string, data []byte) (string, error) {
	if len(data) == 0 {
		return "", errors.New("音频内容为空")
	}
	if len(data) > 8<<20 {
		return "", errors.New("音频超过 8 MB")
	}
	if filename == "" {
		filename = "rec.webm"
	}
	if contentType == "" {
		contentType = "audio/webm"
	}

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="voiceRecording"; filename="%s"`, escapeQuotes(filename)))
	h.Set("Content-Type", contentType)
	part, err := mw.CreatePart(h)
	if err != nil {
		return "", err
	}
	if _, err := part.Write(data); err != nil {
		return "", err
	}
	if err := mw.Close(); err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.RootURL(PathSpeechToText), &buf)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if acct != nil {
		req.Header.Set("api-key", acct.APIKey)
	}

	resp, err := c.do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode/100 != 2 {
		return "", &HTTPError{Op: "语音转写", Status: resp.StatusCode, Body: body}
	}
	var out struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", fmt.Errorf("转写响应解析失败: %w", err)
	}
	if strings.TrimSpace(out.Text) == "" {
		return "", errors.New("上游未返回转写文本")
	}
	return strings.TrimSpace(out.Text), nil
}

func escapeQuotes(s string) string {
	return strings.NewReplacer("\\", "\\\\", `"`, "\\\"").Replace(s)
}
