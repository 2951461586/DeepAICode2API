// Package model 是上游协议的数据契约：领域类型（Account / Model / Allowance 等）与协议常量。
//
// 本包只依赖 Go 标准库，作为全仓零内部依赖的叶子包供 store / pool / registry /
// credimport / respstate / gateway / deepai / poolsvc / server 共用。
// 完整逐版本逆向记录见 docs/recon.md 与 docs/changes.md。
package model

import (
	"strings"
	"time"
)

// 上游协议常量。
const (
	// LaneVersion 是本网关对齐的 Theos 计费车道版本（0.3.58 起为 9，0.3.52–0.3.57 为 8，0.3.41–0.3.50 为 7）。
	// 服务端门槛会动态调整（2026-12-06 复测 7 / 8 均已返 426，仅 9 通过；0.3.59 发布后仍是仅 9），
	// 与服务端当前车道的偏差通过 /theos 的 lane_version 观测（见 Client.LaneHook）。
	LaneVersion = "9"

	// AppVersion 是上游据以识别客户端版本的应用版本号（心跳 v= 与 Proof 签到证明 v 字段）。
	// 0.3.59 与 0.3.58 的 wire protocol 逐项白盒复核零变更（车道仍 9）
	//（见 docs/changes/entries-061-090.md §88 / §99 / §102 / §105 / §107，0.3.57–0.3.59 见 entries-115-144.md §118 / §122 / §125）。
	AppVersion = "0.3.59"

	// DesktopUserAgent 是桌面端访问赞助位渲染代理（/gravity-display-proxy）时
	// 使用的 User-Agent。
	//
	// 注意：它**只**用在这一个路径上；/get_usage_summary 等其它根路径请求仍发
	// Node fetch 的 `node`（见 deepai.Client.UsageSummary）。
	DesktopUserAgent = "DeepAI-Code"

	// 请求头名称。
	HeaderKeyName  = "Api-Key"             // 上游统一使用 Api-Key（大小写不敏感）
	HeaderLane     = "X-DeepAI-Code-Theos" // 车道版本
	HeaderMachine  = "X-DeepAI-Code-Machine"
	HeaderAffinity = "X-Session-Affinity"
	// HeaderInstance 是进程级随机实例号（16 字节随机数的 hex），桌面端每个
	// 进程生成一次，随所有 JSON 请求发出。
	HeaderInstance = "X-DeepAI-Code-Instance"
	// HeaderCheckIn 是 /theos 响应下发的签到 nonce，仅 /theos 请求回传。
	HeaderCheckIn = "X-DeepAI-Code-Check-In"
	// HeaderBeacon 是 /theos 请求上的客户端心跳。
	//
	// 形态 `v=<版本>;up=<秒>;pi=<0|1>;focus=<0|1>`，其中 focus 只在
	// 焦点状态已知时出现（见 deepaiBeacon）：网关没有窗口焦点，因此省略。
	HeaderBeacon = "X-DeepAI-Code-Beacon"
	// HeaderProof 是 0.3.52（车道 8）新增的自证头。
	//
	// 值由随包原生 helper `t3-resource-monitor --attest` 用「本构建的密钥」算出
	// （24–64 位 hex），`/theos` 与模型调用各送一种请求给 helper：
	//   - 签到证明：`{n: 即将回传的 nonce | "", a: sha256(apiKey), m: 机器指纹, i: 实例号, v: 版本}`
	//   - 调用标签：`{n: 最近一次 /theos 下发的 checkIn.nonce, b: sha256(请求体)}`（尚未拿到 nonce 时省略）
	// 客户端在 helper 缺失 / 5s 超时 / 输出不合规时直接省略该头。
	//
	// 网关通过 DEEPAI_PROOF（off/random/helper）显式控制发送策略（见 internal/deepai/proof.go）；
	// 2026-11-28 实测上游仍不校验（缺头 / 随机值 / 真 helper 均 200）。
	HeaderProof = "X-DeepAI-Code-Proof"

	// 上游错误码。
	CodeSessionBusy     = "session_busy"
	CodeLaneUnsupported = "lane_version_unsupported"
	CodeSocialLogin     = "social_login_required"
	CodeMachineRequired = "machine_required"
	CodeEmailUnverified = "email_unverified"
	CodeAuthRequired    = "auth_required"
	CodeInvalidAPIKey   = "invalid_api_key"
	CodeInvalidReq      = "invalid_request_error"
	// CodeNotAvailable 是「当前出口被上游判为 VPN / 地区不可用」：
	//
	// 2026-12-04 实测确认它判的是**出口 IP**（同一账号换住宅出口就通），
	// `/theos`、`/chat/completions`、`/desktop_auth/exchange/` 都会回它。
	// 它不能当成「登录已过期」——那会让用户反复重发登录而不是换出口。
	CodeNotAvailable = "not_available"
	// CodeCheckInRefused 是签到被限流：账号本身没坏，推理仍可用，
	// 但当天不能再签到 —— 会一直落在替身模型分支直到明天。
	CodeCheckInRefused = "check_in_refused"
	// CodeTheosExhausted 是「账号当日额度用完」：付费模型扣完 / 余额为负时
	// 上游回 403，body 带 refresh_at（下一次发放时间）。
	//
	// 2026-11-13 实测（v0.1.3 时代）：balance=-7.58 时打 minimax-m3 得到
	// {"error":{"code":"theos_exhausted","refresh_at":"…"}}。
	//
	// 它是账号级、当天自愈的终态：换号有意义，同一个号重试没有意义。
	CodeTheosExhausted = "theos_exhausted"
	// CodeNotDeepAICodeMsg 是上游拒绝“请求体不是桌面端形状”时的旧文案。
	CodeNotDeepAICodeMsg = "not one deepai code sends"
	// CodeNotAcceptedMsg 是同一个门槛的新文案（2026-11-13 实测）：
	// 400 {"error":{"message":"This request cannot be accepted.",
	// "type":"invalid_request_error","code":"invalid_request_error"}}。
	// 触发条件：UA=node + 已知客户端机器指纹 + 缺 system 消息（补上 system 即 200，
	// 不需要 tools）；换未知机器指纹或换 UA 都不触发。两版文案都要当 BodyRejected。
	CodeNotAcceptedMsg = "this request cannot be accepted"

	// StatusBlocked 是账号级“上游策略拦截”状态（目前来源：social_login_required）。
	//
	// 与普通错误不同：它不是网络/额度问题，换号重试也救不回来，
	// 调度器应直接跳过，直到一次成功的 /theos 把它重新置回 ok。
	StatusBlocked = "blocked"

	// StatusError 是“上一次调用失败”的状态。它能自愈：下一次成功，或
	// 超过 ErrorStaleAfter 没再失败，就不再算异常（见 AccountReady）。
	StatusError = "error"

	// ErrorStaleAfter 是“错误还能代表现状”的窗口。
	//
	// 选 10 分钟的依据：上游 EOF / 429 “Too many requests today” 这类失败是
	// 按次、成片出现的，而台号监控 / 真实流量通常 5 分钟内就会再打一次；
	// 超过 10 分钟没再失败，就说明那是历史噪声，不该继续压在徽章上。
	ErrorStaleAfter = 10 * time.Minute

	// 路径前缀。
	ModelBasePath = "/deepai_code"

	// 模型目录路径（相对 ModelBasePath）。
	PathModels       = "/models"
	PathChat         = "/chat/completions"
	PathResponses    = "/responses"
	PathTheos        = "/theos"
	PathWebSearch    = "/web_search"
	PathFindService  = "/find_service"
	PathSessionsList = "/sessions/list"
	PathSessionsGet  = "/sessions/get"
	PathSessionsDel  = "/sessions/delete"
	PathSessionsSave = "/sessions/save" // 0.3.20 新增：云端会话 / 偏好上传
	// PathSessionsSaveRecords 是 0.3.41 新增的历史增量快照端点（元数据 + 追加记录，
	// 超出 20,000 条 / 32 MiB / 64 KiB 元数据时回落到 /sessions/save）。
	// 网关不实现云端会话同步，只在这里登记端点集合。
	PathSessionsSaveRecords = "/sessions/save_records"
	PathSessionTurn         = "/session_turn"
	PathSignIn              = "/desktop_auth/"
	PathExchange            = "/desktop_auth/exchange/"
	PathExchangeV2          = "/desktop_auth/exchange/v2/"

	// 根路径（不在 /deepai_code 之下）。
	PathUsageSummary      = "/get_usage_summary"
	PathSpeechToText      = "/speech_to_text"
	PathAttachments       = "/chat_attachments/upload"
	PathAttachmentsGet    = "/chat_attachments/get"
	PathGravityDisplay    = "/gravity-display-proxy"
	PathGravityImpression = "/gravity-imp"

	// DefaultOrigin 是生产环境主上游地址（也是浏览器登录页钉死的域名）。
	DefaultOrigin = "https://api.deepai.org"
	// AlternateOrigin 是桌面端 0.3.50+ 默认使用的备用生产上游地址。
	AlternateOrigin = "https://api2.deepai.org"

	// DefaultModel 是目录不可用时的兜底模型。
	DefaultModel = "glm-5.3-flash"
)

// SignInOrigin 返回浏览器登录页应使用的上游源。
//
// 与桌面端 0.3.50–0.3.59（src/deepai/api.ts: deepAISignInUrl）一致：
// 生产双域名（api.deepai.org / api2.deepai.org）统一钉死在 api.deepai.org，
// 避免 OAuth 登录页跳转到 api2；非生产覆盖（自建代理 / 本地测试桩）原样保留。
func SignInOrigin(apiOrigin string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(apiOrigin), "/")
	if strings.EqualFold(trimmed, DefaultOrigin) || strings.EqualFold(trimmed, AlternateOrigin) {
		return DefaultOrigin
	}
	return trimmed
}

// Model 是上游模型目录中的一个条目。
type Model struct {
	ID              string            `json:"id"`
	Name            string            `json:"name"`
	Reasoning       bool              `json:"reasoning"`
	Input           []string          `json:"input"`
	ContextWindow   int               `json:"contextWindow"`
	MaxTokens       int               `json:"maxTokens"`
	Premier         bool              `json:"premier,omitempty"`
	API             string            `json:"api,omitempty"` // 空 = chat/completions；openai-responses = /responses
	TheosPerRequest string            `json:"theosPerRequest,omitempty"`
	TheosPerSecond  map[string]string `json:"theosPerSecond,omitempty"`
}

// IsResponses 报告该模型是否走 OpenAI Responses 端点。
func (m Model) IsResponses() bool { return m.API == "openai-responses" }

// Free 报告该模型是否免费（每次请求 0 Theos）。
func (m Model) Free() bool {
	if m.TheosPerRequest != "" {
		return m.TheosPerRequest == "0" || m.TheosPerRequest == "0.0" || m.TheosPerRequest == "0.00"
	}
	return !m.Premier
}

// SupportsImage 报告模型是否接受图片输入。
func (m Model) SupportsImage() bool {
	for _, in := range m.Input {
		if in == "image" {
			return true
		}
	}
	return false
}

// Credentials 是桌面端保存的 DeepAI 账号凭据。
type Credentials struct {
	APIKey   string `json:"apiKey"`
	Username string `json:"username"`
	IsPro    bool   `json:"isPro"`
}

// CheckIn 是 /theos 响应里的签到挑战（成功与拒绝都会下发）。
//
// 桌面端把它缓存起来，下一次 /theos 带 X-DeepAI-Code-Check-In: <nonce>，
// 并按 seconds 的半个周期重新签到。
type CheckIn struct {
	Nonce   string `json:"nonce"`
	Seconds int    `json:"seconds"`
}

// Valid 报告签到挑战是否可回传（nonce 为 32 位小写 hex，seconds 为正）。
func (c *CheckIn) Valid() bool {
	if c == nil || c.Seconds <= 0 || len(c.Nonce) != 32 {
		return false
	}
	for _, r := range c.Nonce {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// Allowance 是 /theos 返回的配额信息。
type Allowance struct {
	Enabled     bool     `json:"enabled"`
	Balance     string   `json:"balance,omitempty"`
	Granted     string   `json:"granted,omitempty"`
	RefreshAt   string   `json:"refresh_at,omitempty"`
	LaneVersion int      `json:"lane_version,omitempty"`
	CheckIn     *CheckIn `json:"check_in,omitempty"`
	CheckedAt   int64    `json:"checked_at,omitempty"`
}

// Clone 返回配额信息的副本（nil 安全）。
func (a *Allowance) Clone() *Allowance {
	if a == nil {
		return nil
	}
	cp := *a
	if a.CheckIn != nil {
		ci := *a.CheckIn
		cp.CheckIn = &ci
	}
	return &cp
}

// UsageSummary 是 /get_usage_summary 的返回（字段按需保留）。
type UsageSummary struct {
	IsPro             bool    `json:"is_pro"`
	Plan              string  `json:"plan"`
	IsAuthenticated   bool    `json:"is_authenticated"`
	CreditsRemaining  float64 `json:"credits_remaining"`
	TotalOverageCost  float64 `json:"total_overage_cost"`
	HasOverages       bool    `json:"has_overages"`
	PeriodDescription string  `json:"period_description"`
}

// Account 是一个 DeepAI 上游账号（= 一个 API Key）。
type Account struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Source   string `json:"source"` // desktop / manual / oauth / register
	APIKey   string `json:"api_key"`
	Username string `json:"username"`
	IsPro    bool   `json:"is_pro"`

	// 网页账号信息（注册链路写入；用于补跑与审计）。
	Email         string `json:"email,omitempty"`
	Password      string `json:"password,omitempty"`
	WebSessionID  string `json:"session_id,omitempty"`
	CSRFToken     string `json:"csrf_token,omitempty"`
	UserPK        int64  `json:"user_pk,omitempty"`
	Plan          string `json:"plan,omitempty"`
	EmailVerified bool   `json:"email_verified"`
	RegisteredAt  int64  `json:"registered_at,omitempty"`
	LastVerified  int64  `json:"last_verified,omitempty"`

	// Group 是号池分组（空串等价于 default）。
	Group string `json:"group,omitempty"`

	// Proxy 是该账号推理时使用的上游代理（完整 URL，仅本地保存）。
	Proxy       string `json:"proxy,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`

	// 浏览器指纹快照（注册时写入）。推理侧带上同一套头，否则“用 Chrome 注册、
	// 用空 UA 推理”本身就是一个可被识别的异常信号。
	UserAgent      string `json:"user_agent,omitempty"`
	AcceptLanguage string `json:"accept_language,omitempty"`
	SecCHUA        string `json:"sec_ch_ua,omitempty"`
	Platform       string `json:"platform,omitempty"`

	// MachineID 是该账号专用的机器指纹原始值（UUID）。
	//
	// 上游按 X-DeepAI-Code-Machine 每天发放一次免费额度；多个账号共用
	// 一个指纹时只有第一个能拿到额度。注册时每号生成一个。
	// 空串表示回退到进程级 MachineID()（历史账号 + 桌面端导入）。
	MachineID string `json:"machine_id,omitempty"`

	Enabled  bool   `json:"enabled"`
	Status   string `json:"status"` // ok / error / blocked / unknown
	Note     string `json:"note"`
	LastUsed int64  `json:"last_used"`
	LastErr  string `json:"last_err"`
	Failures int    `json:"failures"`

	// LastErrAt 是最后一次被标为 error 的时间（Unix 秒，0 = 早期字段缺失）。
	//
	// 存在的理由：status=error 是**上一次请求**的结果，不是账号的永久属性。
	// 没有时间戳时，一次概率性 EOF / 429 会让账号永远显示“不健康”，
	// 徽章长期停在 1/16 而实际号池在正常干活（见 docs/changes/entries-031-060.md §45）。
	// 有了它，「错误是否够新」才能当作健康度判据。
	LastErrAt int64 `json:"last_err_at,omitempty"`

	// ProbeAfter 是额度探测的下次允许时间（Unix 秒，0 = 无冷却）。
	//
	// 探测失败后按次退避：没有这个字段时，后台额度守护每 5 分钟会把同一批
	// 失败号全部重探一遍（docs/performance.md §14 之外的另一条写放大），
	// 而失败往往是成片的（出口故障 / 上游抖动）。
	ProbeAfter int64 `json:"probe_after,omitempty"`
	// ProbeFailures 是连续探测失败次数（探测成功即清零）。
	ProbeFailures int `json:"probe_failures,omitempty"`

	// Theos 是最近一次 /theos 探测结果（只做展示，不做调度）。
	Theos *Allowance `json:"theos,omitempty"`

	// QuotaUntil 是「当日额度用完」的恢复时间（Unix 秒，0 = 无此状态）。
	//
	// 来源：推理返回 403 theos_exhausted（付费模型 / 余额为负）。它与
	// Blocked 不同：不需要人工处理，过了这个时间自动回到可用；在此之前
	// 调度会跳过它，避免每个请求都白撞一次 403。
	QuotaUntil int64 `json:"quota_until,omitempty"`
}

// Clone 返回账号的深拷贝（含 Theos 指针）。
//
// 号池持有的是唯一可变实例；对外一律交付 Clone，避免调用方在锁外
// 改字段与调度 / 后台探测裸竞争。
func (a *Account) Clone() *Account {
	if a == nil {
		return nil
	}
	cp := *a
	if a.Theos != nil {
		theos := *a.Theos
		cp.Theos = &theos
	}
	return &cp
}

// MergeFrom 把已有账号 ex 的运行态与缺失身份字段并入 a。
//
// 用于「同一个账号被重新导入 / 重新注册」的场景，策略有二：
//   - 运行期状态（Failures / Status / LastErr / LastUsed / Theos）以 ex 为准：
//     一次导入不应该抹掉故障计数与配额缓存；
//   - 身份字段以 a 的非空值为准，空值才回落到 ex：重新导入不应清空
//     机器指纹、代理、指纹快照这类“已赚到”的信息（清掉会断掉
//     上游的额度归属，或让注册/推理特征不一致）。
func (a *Account) MergeFrom(ex *Account) {
	if a == nil || ex == nil {
		return
	}
	a.ID = ex.ID
	a.Failures = ex.Failures
	a.LastUsed = ex.LastUsed
	a.Status = ex.Status
	a.LastErr = ex.LastErr
	a.Theos = ex.Theos
	a.ProbeAfter = ex.ProbeAfter
	a.ProbeFailures = ex.ProbeFailures

	fill := []struct {
		dst *string
		src string
	}{
		{&a.Name, ex.Name},
		{&a.Email, ex.Email},
		{&a.Password, ex.Password},
		{&a.Group, ex.Group},
		{&a.Proxy, ex.Proxy},
		{&a.Fingerprint, ex.Fingerprint},
		{&a.MachineID, ex.MachineID},
		{&a.UserAgent, ex.UserAgent},
		{&a.AcceptLanguage, ex.AcceptLanguage},
		{&a.SecCHUA, ex.SecCHUA},
		{&a.Platform, ex.Platform},
	}
	for _, f := range fill {
		if *f.dst == "" {
			*f.dst = f.src
		}
	}
	if a.RegisteredAt == 0 {
		a.RegisteredAt = ex.RegisteredAt
	}
}

// GroupName 返回规范化后的分组名。
func (a *Account) GroupName() string {
	if a == nil {
		return "default"
	}
	g := strings.TrimSpace(a.Group)
	if g == "" {
		return "default"
	}
	return g
}

// Registration 是网页注册链路产出的账号信息。
type Registration struct {
	Email          string
	Password       string
	Username       string
	APIKey         string
	SessionID      string
	CSRFToken      string
	UserPK         int64
	Plan           string
	EmailVerified  bool
	Group          string
	Proxy          string
	Fingerprint    string
	MachineID      string
	UserAgent      string
	AcceptLanguage string
	SecCHUA        string
	Platform       string
	Source         string
}

// KeyID 返回 API Key 的稳定短标识（用于去重与日志，不泄露明文）。
func (a *Account) KeyID() string { return KeyFingerprint(a.APIKey) }

// SessionID 返回用于展示/排障的会话标识。
func (a *Account) SessionID() string { return ShortHash(a.APIKey) }

// DefaultModelEntry 是目录不可用时的内置兜底条目。
//
// 字段取 2026-11-20 线上 `/models` 里 glm-5.3-flash 的实测值：
// `contextWindow 320,000` / `maxTokens 131,072` / `theosPerRequest "0"` /
// `input [text,image]` / `reasoning true`。兜底只用在「首次启动尚未拉到目录」
// 与「目录刷新失败」两种情形，值必须与上游一致 —— 早前写死 `1,048,576`
// 会让客户端按 1M 上下文组请求，实际被上游拒（车道 7 起全目录收敛到 320,000）。
func DefaultModelEntry() Model {
	return Model{
		ID:              DefaultModel,
		Name:            "GLM 5.3 Flash",
		Reasoning:       true,
		Input:           []string{"text", "image"},
		ContextWindow:   320000,
		MaxTokens:       131072,
		TheosPerRequest: "0",
	}
}
