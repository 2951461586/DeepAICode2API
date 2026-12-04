// Package deepai 是上游 DeepAI Code 的客户端：推理、模型目录、配额、签到与浏览器登录。
//
// 它只关心 wire protocol（路径 / 请求头 / Proof / 错误语义）与凭据本身，
// 不知道号池、选号与持久化的存在——那些在 pool / poolsvc / store。
package deepai

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"deepaicode2api/internal/configenv"
	"deepaicode2api/internal/machine"
	"deepaicode2api/internal/proxy"
)

// 文件划分（internal/deepai）：
//   - client.go     Client 构造、代理传输、公共请求头、运行时配置与 do()
//   - lane.go       车道候选序列与 /models 探测（DetectLane）
//   - endpoints.go  上游业务端点（FetchModels / OpenModel / Theos / Usage / Search / Transcribe）
//   - oauth.go      浏览器登录地址（SignInURL）与 PKCE /exchange/v2/ 兑换重试
//   - checkin.go    /theos 签到状态机与心跳头
//   - proof.go      X-DeepAI-Code-Proof 自证头（off / random / helper）
//   - pkce.go       RFC 7636 PKCE verifier / S256 challenge

// maxJSONBytes 限制上游 JSON 响应体大小（模型目录 / 配额 / 搜索）。
const maxJSONBytes = 8 << 20

// RetryAfter 解析 Retry-After 头（秒），默认 fallback（夹到 [1, 30]）。
func RetryAfter(resp *http.Response, fallback time.Duration) time.Duration {
	raw := strings.TrimSpace(resp.Header.Get("Retry-After"))
	if raw == "" {
		return fallback
	}
	var secs int
	if _, err := fmt.Sscanf(raw, "%d", &secs); err != nil {
		return fallback
	}
	if secs < 1 {
		secs = 1
	}
	if secs > 30 {
		secs = 30
	}
	return time.Duration(secs) * time.Second
}

// transientMarkers 是已知的「出口/网络抖动」错误特征。
var transientMarkers = []string{
	"no exit node",
	"unexpected eof",
	"tls handshake timeout",
	"connection reset",
	"connection refused",
	"broken pipe",
	"i/o timeout",
	"timeout awaiting response",
	"temporary failure in name resolution",
}

// IsTransient 报告错误是否属于「再试一次可能成功」的瞬时故障。
func IsTransient(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) {
		return false
	}
	var he *HTTPError
	if errors.As(err, &he) {
		switch he.Status {
		case http.StatusRequestTimeout, http.StatusTooEarly, http.StatusTooManyRequests:
			return true
		}
		return he.Status >= 500
	}
	if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, marker := range transientMarkers {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}

// Client 是 DeepAI 上游客户端。
//
// 一个 Client 可以服务多个账号（按代理分桶复用），签到状态按 API Key 隔离。
type Client struct {
	Origin    string
	HTTP      *http.Client
	Machine   string
	UserAgent string
	Proxy     string

	// ProxyInvalid 非 nil 表示 Proxy 串解析失败，transport 不会挂专属出口。
	ProxyInvalid error

	// Runtime 非 nil 时，车道与签到预算按请求现取（拉取式真源）；
	// nil 时回落到实例字段（SetLane / CheckInBudget）。
	Runtime RuntimeSource

	// lane 是当前使用的 Theos 车道版本（atomic）；零值表示编译期 LaneVersion。
	lane atomic.Value

	// Instance 是进程级实例号（16 字节随机 hex），随所有 JSON 请求发出。
	Instance string

	// BrowserFingerprint 决定是否把账号的浏览器指纹头带到上游请求。
	// 推理形态固定 false（与桌面端 Node fetch 一致）。
	BrowserFingerprint bool

	// CheckInBudget 是推理前同步签到的等待预算（0 = 默认 10s）。
	CheckInBudget time.Duration

	// LaneHook 在 /theos 成功解析出 lane_version 时被调用（可为 nil），
	// 用于观测「上游车道 > 网关编译期车道」的漂移。
	LaneHook func(int)

	// Proof 决定是否 / 如何发送 X-DeepAI-Code-Proof（off / random / helper）。
	Proof ProofConfig

	// checkIns 缓存每个 API Key 的签到挑战与心跳时间。
	checkIns *checkInStore
}

// NewClient 构造上游客户端（默认读取环境代理）。
func NewClient() *Client { return inferClient(NewClientWithFingerprint("", "")) }

// NewClientWithProxy 构造走指定代理的上游客户端。
func NewClientWithProxy(proxyRaw string) *Client {
	return inferClient(NewClientWithFingerprint(proxyRaw, ""))
}

func inferClient(c *Client) *Client {
	c.BrowserFingerprint = false
	return c
}

// NewClientWithFingerprint 构造带代理与 User-Agent 的上游客户端。
func NewClientWithFingerprint(proxyRaw, userAgent string) *Client {
	origin := strings.TrimRight(configenv.Or("DEEPAI_API_ORIGIN", DefaultOrigin), "/")
	if u, err := url.Parse(origin); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		origin = DefaultOrigin
	}
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   32,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ExpectContinueTimeout: 2 * time.Second,
		ForceAttemptHTTP2:     true,
	}
	proxyRaw = strings.TrimSpace(proxyRaw)
	proxyURL, proxyErr := proxy.Parse(proxyRaw)
	if proxyRaw == "" {
		proxyErr = nil
	}
	if proxyErr == nil && proxyURL != nil {
		transport.Proxy = http.ProxyURL(proxyURL)
	}
	return &Client{
		Origin:             origin,
		Machine:            machine.ID(),
		UserAgent:          strings.TrimSpace(userAgent),
		Proxy:              proxyRaw,
		ProxyInvalid:       proxyErr,
		Instance:           newInstanceID(),
		Proof:              ProofConfigFromEnv(),
		BrowserFingerprint: true,
		checkIns:           newCheckInStore(),
		HTTP: &http.Client{
			Transport: transport,
			// 上游会 302 跳到登录页，跟随只会掩盖鉴权失败。
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// ModelURL 返回 /deepai_code 下的完整地址。
func (c *Client) ModelURL(path string) string { return c.Origin + ModelBasePath + path }

// RootURL 返回根路径完整地址。
func (c *Client) RootURL(path string) string { return c.Origin + path }

// desktopInferenceHeaders 复刻桌面端 Node fetch（undici）的默认请求头。
var desktopInferenceHeaders = map[string]string{
	"User-Agent":      "node",
	"Accept":          "*/*",
	"Accept-Language": "*",
	"Sec-Fetch-Mode":  "cors",
}

// machineFingerprint 返回该账号该用的机器指纹（优先账号级）。
func (c *Client) machineFingerprint(acct *Account) string {
	fp := c.Machine
	if acct != nil && acct.MachineID != "" {
		if derived := machine.Fingerprint(acct.MachineID); derived != "" {
			fp = derived
		}
	}
	return fp
}

// commonHeaders 写入所有上游 JSON 请求的公共头。
func (c *Client) commonHeaders(req *http.Request, acct *Account) {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(HeaderLane, c.laneVersion())
	if c.Instance != "" {
		req.Header.Set(HeaderInstance, c.Instance)
	}
	if machineFP := c.machineFingerprint(acct); machineFP != "" {
		req.Header.Set(HeaderMachine, machineFP)
	}

	if !c.BrowserFingerprint {
		for k, v := range desktopInferenceHeaders {
			req.Header.Set(k, v)
		}
	} else {
		req.Header.Set("Accept", "application/json")
		ua := c.UserAgent
		if acct != nil && acct.UserAgent != "" {
			ua = acct.UserAgent
		}
		if ua != "" {
			req.Header.Set("User-Agent", ua)
		}
		if acct != nil {
			if acct.AcceptLanguage != "" {
				req.Header.Set("Accept-Language", acct.AcceptLanguage)
			}
			if acct.SecCHUA != "" {
				req.Header.Set("sec-ch-ua", acct.SecCHUA)
				req.Header.Set("sec-ch-ua-mobile", "?0")
			}
			if acct.Platform != "" {
				req.Header.Set("sec-ch-ua-platform", acct.Platform)
			}
		}
	}
	if acct != nil && acct.APIKey != "" {
		req.Header.Set(HeaderKeyName, acct.APIKey)
	}
}

// RuntimeConfig 是运行期可调的两项上游参数。
type RuntimeConfig struct {
	Lane          string
	CheckInBudget time.Duration
}

// RuntimeSource 返回当前的运行期配置（每次请求调用一次，必须便宜）。
type RuntimeSource func() RuntimeConfig

// SetLane 设置当前车道（空串 = 用编译期默认值）。
func (c *Client) SetLane(lane string) {
	c.lane.Store(strings.TrimSpace(lane))
}

// laneVersion 返回本次请求要发的车道版本（Runtime → SetLane → 编译期 LaneVersion）。
func (c *Client) laneVersion() string {
	if c.Runtime != nil {
		if v := strings.TrimSpace(c.Runtime().Lane); v != "" {
			return v
		}
	}
	if v, ok := c.lane.Load().(string); ok && v != "" {
		return v
	}
	return LaneVersion
}

// Lane 返回当前生效的车道版本。
func (c *Client) Lane() string { return c.laneVersion() }

// do 发送请求并返回原样响应（调用方负责关闭 Body）；3xx 一律归一成 401。
func (c *Client) do(req *http.Request) (*http.Response, error) {
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 == 3 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		return nil, &HTTPError{
			Op:     "上游鉴权",
			Status: http.StatusUnauthorized,
			Body: fmt.Appendf(nil,
				`{"error":{"type":%q,"code":%q,"message":"上游把请求重定向到登录页（API Key 无效或已失效，status=%d）"}}`,
				CodeAuthRequired, CodeAuthRequired, resp.StatusCode),
		}
	}
	return resp, nil
}
