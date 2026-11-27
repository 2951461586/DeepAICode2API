// Package deepai 实现 DeepAI Code 桌面端上游服务的逆向复刻。
//
// 上游是 OpenAI 兼容的 HTTPS 接口：
//
//	POST https://api.deepai.org/deepai_code/chat/completions
//	POST https://api.deepai.org/deepai_code/responses        （仅 openai-responses 模型）
//	GET  https://api.deepai.org/deepai_code/models
//	GET  https://api.deepai.org/deepai_code/theos
//	POST https://api.deepai.org/deepai_code/web_search
//	POST https://api.deepai.org/deepai_code/find_service
//	GET  https://api.deepai.org/get_usage_summary
//	POST https://api.deepai.org/speech_to_text
//
// 鉴权使用桌面端登录后写入的 API Key（`Api-Key` 头），并附带
// `X-DeepAI-Code-Theos` 车道版本、`X-DeepAI-Code-Instance` 进程实例、
// `X-DeepAI-Code-Machine` 机器指纹；`/theos` 还要带签到 nonce 与心跳。
//
// 不实现的两块上游能力（刻意为之，见 docs/recon.md）：
//   - 托管主机控制面 `/deepai_code/connect/*`（设备注册 / 远程主机 / TLS 中继）：
//     它靠 Ed25519 设备身份 + X25519 交换密钥做客户端认证，服务的是桌面端
//     “把这台机器变成受管主机”的功能，与推理复刻无关；
//   - 赞助位渲染（`/gravity-*`）：属于 UI 变现链路，网关没有渲染面。
//
// `/models` 与车道探测曾经**刻意不带任何凭据**（只看车道头 + 机器指纹）。
// **2026-11-14 起失效**：不带 `Api-Key` 的 `/models` 一律 401 auth_required，
// 带任意账号的 Key 才 200。所以这两条路径现在都要借一个账号的凭据
// （见 `Client.FetchModels` / `DetectLane` 与 docs/recon.md §2）。
// Package model 是上游协议的「数据契约」：领域类型 + 协议常量。
//
// 为什么单独成包：这些类型（Account / Model / Allowance / …）与常量（车道、
// 路径、错误码）原先住在 internal/deepai，而 deepai 同时是**传输层**
// （Client / HTTP / 代理 / 重试）。于是持久化层（store）、选号策略（pool）、
// 模型目录（registry）为了用一个 Account 结构体，必须依赖整个上游客户端。
// 拆开后依赖方向变成：
//
//	store / pool / registry / credimport / respstate → model（叶子）
//	deepai（Client）→ model
//	server / poolsvc → 两者都用
//
// 本包只依赖标准库，任何包都可以安全依赖它。
package model

import (
	"strings"
	"time"
)

// 上游协议常量。
const (
	// LaneVersion 是本网关对齐的 Theos 计费车道版本。
	//
	// 0.3.17 → 0.3.19 上游把车道从 2 提到 4；0.3.36（2026-11-13）提到 5；
	// 0.3.37（2026-11-14）提到 6；0.3.41（2026-11-18）又提到 7：桌面端发
	// `X-DeepAI-Code-Theos: 7`，`/theos` 也回 `lane_version: 7`。
	//
	// 车道门槛是**服务端行为，不是常数**，已观察到两种形态：
	//
	//   - 硬门槛（0.3.41 发布当天 2026-11-18 实测）：只有 7 通过，6 及以下 / 8
	//     及以上全部 426 lane_version_unsupported；
	//   - 放宽（2026-11-19 实测）：`/models`、`/theos` 的 2 / 4 / 5 / 6 / 7 全部 200，
	//     8 仍 426；`/chat/completions` 的 5 / 6 / 7 也 200。`/theos` 无论请求发几
	//     都回 `lane_version: 7`，即**服务端当前车道**，不是回显。
	//
	// 放宽形态带来的两个后果：
	//   1. 发旧车道不会失败，所以「请求能跑通」不再证明车道是对的；
	//   2. 车道探测（打 `/models`）再也分不出当前车道，也发现不了上游已抬到 8 ——
	//      只能靠 `/theos` 的 lane_version，见 Client.LaneHook 与
	//      internal/server 的 UpstreamLane / LaneDrift。
	//
	// 2026-11-20 复核 0.3.42、2026-11-21 复核 0.3.43、2026-11-22 复核 0.3.44 /
	// 0.3.45、2026-11-23 复核 0.3.47（跳过 0.3.46 安装包，0.3.45 → 0.3.47 一次性
	// 比对）、2026-11-24 复核 0.3.48 / 0.3.50：`DEEPAI_LANE_HEADERS` 仍是 `"7"`。
	//
	// **0.3.52（2026-11-25T00:50Z 发布）把车道抬到 8**：`DEEPAI_LANE_HEADERS`
	// 变成 `{"X-DeepAI-Code-Theos": "8", "X-DeepAI-Code-Instance": …}`，
	// 同一轮新增 `X-DeepAI-Code-Proof`（见 HeaderProof）。2026-11-25 实测门槛
	// 回到「窗口」形态：`/models` / `/theos` 的 6 与 9 被拒（`This version of
	// DeepAI Code is no longer supported.`），7 / 8 都 200，`/theos` 回
	// `lane_version: 8` —— 即服务端当前车道是 8，7 仍可用但已是旧车道。
	LaneVersion = "8"

	// AppVersion 是上游据以识别客户端版本的应用版本号（心跳 v= 字段）。
	//
	// 0.3.20 → 0.3.30 → 0.3.32 → 0.3.35 → 0.3.36 → 0.3.37 → 0.3.41 逐项白盒核对。
	// 0.3.37 → 0.3.41（2026-11-18 发布）的 `server.asar` 差异落在推理协议面上的
	// **只有车道 6 → 7**：端点集合（推理 / 目录 / 配额 / 签到 / 搜索）与 5 个
	// `X-DeepAI-Code-*` 头、实例号粒度、机器指纹、签到 / beacon 形态、聊天请求体
	// 字段全部未变（pi 运行时仍 1.3.0）。其余差异都在协议面之外：登录失败诊断与
	// 错误页、Sentry 用户上下文、历史备份 20 KB 截断与 `sessions/save_records`
	// 增量快照、pi stderr 诊断、长会话压缩预算、Git Bash 探测（`T3CODE_GIT_CYGPATH`）。
	// 只有心跳里的版本号需要跟上，否则 /theos 上自报的是旧客户端。
	//
	// 0.3.41 → 0.3.42（2026-11-19T07:44Z 发布）是**纯客户端版本号变更**：
	// `src/deepai/*.ts` 全部零改动（`api.ts` / `DeepAIAccount.ts` / `machineId.ts` /
	// `apiOrigin.ts` / `localTransport.ts` / `modelTransportPolicy.ts` /
	// `historySnapshot.ts` 等），`DEEPAI_LANE_HEADERS` 仍是 `Theos: "7"`，端点集合、
	// 聊天请求体、beacon 形态全未变；内置 pi 运行时仍是 `pi-ai 1.3.0` 且
	// `openai-completions.js` 字节级一致。312 个 diff hunk 全落在客户端内部
	// （agent 工具调用 / subagent、pi 进程退出码、日志目录、自更新能力、Git Bash
	// 命令解析），不进 wire protocol。见 `docs/changes.md` §69。
	//
	// 0.3.42 → 0.3.43（2026-11-20T18:52Z 发布）同样**不动 wire protocol**：车道仍
	// `"7"`，端点集合、5 个 `X-DeepAI-Code-*` 头、机器指纹、签到 / beacon 形态、
	// 聊天请求体全部未变，pi 运行时仍 `pi-ai 1.3.0` 且 `openai-completions.js`
	// 字节级一致。`src/deepai/*.ts` 真正动了的三处都在协议面之外：
	// `api.ts` 新增 ToS 声明注释（禁止把请求头复制进其它客户端）+ 错误码助手；
	// `DeepAIAccount.ts` 把模型目录缓存进 secret store、`/models` 前显式取机器号；
	// `localTransport.ts` / `modelTransportPolicy.ts` 给本地回环错误体加 `code`。
	// 其余 133 个变更模块是 orchestration / ACP provider / PR / source control /
	// 终端与 Sentry 上报，对应 release notes「修复连接 DeepAI 云工作区与远程服务器」。
	// 见 `docs/changes.md` §77。
	//
	// 0.3.43 → 0.3.44（2026-11-21T22:31Z 发布）依旧**只在协议面外动**：车道仍
	// `"7"`，`/deepai_code/*` 端点集合、14 个 `X-*` 头字面量、机器指纹算法（含
	// Linux 的 `parseLinuxMachineId`）、签到 / beacon 形态、聊天请求体全部逐字未变，
	// 内置 pi 运行时仍 `pi-ai 1.3.0` 且 `openai-completions.js` sha256 一致。
	// `binCli` 全量 diff 只有 13 hunk / +65 / −22，`//#region` 归属 1751 个模块里
	// 9 个变，落在 `src/deepai/*` 的 3 个：`machineId.ts` 给 `execFile` 加启动失败
	// 上报（算法不变）、`api.ts` 把错误码归到 Sentry 的 `error_codes` 标签、
	// `DeepAIAccount.ts` 把 `/models` 超时 5s → 30s（慢网提速）并给目录落盘失败
	// 加上报与回滚。见 `docs/changes.md` §78。
	//
	// 0.3.44 → 0.3.45（2026-11-22T04:13Z 发布）是「DeepAI Connect」功能轮：车道仍
	// `"7"`，14 个 `X-*` 头字面量、`/deepai_code/*` 端点集合、机器指纹、签到 /
	// beacon 形态、聊天请求体（`max_completion_tokens` / `store` 等）与
	// `previous_response_id`（0 处）全部逐字未变。`binCli` 全量 diff 107 hunk /
	// +769 / −152，`//#region` 归属 1756 个模块里 41 个变 + 4 个新增，全在协议面外：
	// 新增 `managedConnection` / `shared/managed/*` / `src/deepai/managedHostAccount.ts`
	// （把 Linux 服务器接进账号后由服务端 `host-account` 下发 `dch_` 短期令牌，
	// **只在内存里**封装成 `apiKey` + `host{accountId,expiresAt}`，不落盘）；登录链路
	// 加 PKCE（`code_challenge` / `code_verifier`）与 `/desktop_auth/exchange/` 的
	// 可选 `connect_token`（`dc_…`）；新增上游端点 `/connect/{sessions,account-client}/`
	// 与 `/sponsored/authorize`（后者用 `X-DeepAI-Code-*` 之外的常规 api key，服务
	// 赞助卡片，不进推理链路）。凭据文件 `deepai-account.bin` 只多了可选字段
	// `connect{token,expiresAt}` / `connectUnavailable`，`apiKey` 仍是必填明文 JSON。
	// 见 `docs/changes.md` §80。
	//
	// 0.3.45 → 0.3.47（0.3.47 `releaseDate` 2026-11-23T04:38Z）同样**只在协议面外动**：
	// 车道仍 `"7"`（`DEEPAI_LANE_HEADERS` 块 sha256 与 0.3.45 逐字节一致），14 个
	// `X-*` 头字面量、`/deepai_code/*` 端点集合、`/chat/completions` 请求体
	// （`max_completion_tokens` / `reasoning_effort` / `previous_response_id` 0 处）、
	// 签到 / beacon 形态（`v=${version$2};up=…;pi=…;focus=…`）、机器指纹
	// （`machineId.ts` 不在变更列表）全部未变；内置 pi 运行时仍 `pi-ai 1.3.0`，
	// `dist/api/openai-completions.js` sha256 `4b3875e5…` 与 0.3.45 一致（真正的
	// 请求体由它构造，字节级相同 = 请求体形状不可变）。
	// `binCli` 全量 diff 42 hunk / +213 / −213，`//#region` 归属 1755 → 1757 个模块，
	// 只有 15 个变 + 2 个新增（`packages/shared/src/startupFailure.ts`、
	// `src/managed/userActivity.ts`），`/deepai_code/*` 里只有 `api.ts` /
	// `DeepAIAccount.ts` 两个改动，且都在登录与上报侧：拒绝码白名单加
	// `theos_insufficient` / `pro_required` / `rate_limit_exceeded`（只进 Sentry 的
	// `error_codes` / `rejection` tag，**不上行**）、新增 `deepAIAccountRecovery()`
	// 把拒绝码映射成 `sign_in` / `social_sign_in` / `verify_email` / `unavailable`
	// 四种面向用户的恢复提示、`/theos` 被拒后置 `accountRecovery` 并据此**在客户端
	// 侧跳过**额度刷新与推理请求（`ensureCheckedIn` 直接失败，不再打上游）。其余为
	// 启动失败 / 存储错误的人话文案（`startupFailure.ts`、`persistence/Errors.ts`、
	// `UserFacingErrors.ts`）、托管云工作区契约（`cloud-status/-create/-start`、
	// `session_expires_at` 续期）与凭据写入串行化。见 `docs/changes.md` §84。
	//
	// 0.3.47 → 0.3.48（`releaseDate` 2026-11-23T07:36Z）**只在协议面外动**：车道仍
	// `"7"`（`DEEPAI_LANE_HEADERS` 块 sha256 与 0.3.47 逐字节一致），5 个
	// `X-DeepAI-Code-*` 头、`/deepai_code/*` 端点集合、签到 / beacon 形态
	// （`v=${version$2};up=…;pi=…;focus=…`）、机器指纹、`/chat/completions` 请求体
	// 全部未变；内置 pi 运行时仍 `pi-ai 1.3.0`，`dist/api/openai-completions.js`
	// sha256 `4b3875e5…` 与 0.3.47 一致（真正的请求体由它构造，字节级相同 =
	// 请求体形状不可变）。`binCli` 全量 diff **只有 4 hunk / +5 / −4**，`//#region`
	// 归属 1757 → 1757 个模块（零增删），其中 3 处是 Sentry debugId /
	// `sourceMappingURL` / chunk 名，唯一的语义改动是 `classifyStartupFailure()`
	// 新增 `directory_permission`（`ServerDirectoryError:` 与 `EACCES/EPERM:mkdir`
	// 同时命中时归类）。桌面端 `main.cjs` 补该分类的用户文案，并把本地环境 bearer
	// token 改成「被拒即失效重取」（新增 `refreshBearerToken`，IPC payload
	// `Void` → `UndefinedOr(String)`，preload 透传 `rejectedToken`）——对应
	// release notes 的「启动时误要 pairing token」与「权限阻止启动时更清楚的恢复
	// 指引」，都在本地鉴权 / IPC 侧。见 `docs/changes.md` §85。
	//
	// 0.3.48 → 0.3.50（`releaseDate` 2026-11-24T05:37Z）是 **agent 运行时迁移轮**：
	// 客户端把内置 agent 从 `@earendil-works/pi-*` 迁到 `@deepseek-ai/dsh-*`
	// （`dsh-llm-pi-ai` 里仍内置 pi-ai 1.3.0），`server.asar` 条目 15,514 → 26,602、
	// `//#region` 模块 1757 → 1770。协议面复核结论：车道仍 `"7"`
	// （`DEEPAI_LANE_HEADERS` 块逐字节一致）、5 个 `X-DeepAI-Code-*` 头、
	// `/deepai_code/*` 端点集合（只多一个本地回环 `/v1/chat/completions` 归一化）、
	// 签到 / beacon 形态、机器指纹（`machineId.ts` 区域 sha256 完全相同）、
	// `/chat/completions` 请求体字段全部未变。两处需要登记的细节：
	//   1. `pi-ai` 仍是 1.3.0，但 `openai-completions.js` 多了 5 行：把工具调用的
	//      `extra_content` 原样回填（仅当上游下发过；正常请求不出现），请求体形状不变；
	//   2. 客户端默认上游从 `https://api.deepai.org` 切到 `https://api2.deepai.org`
	//      （`T3CODE_DEEPAI_API2=false` 可退回）。实测两者行为一致（车道 7 均 401、
	//      8 均 426）；网关默认仍用 api.deepai.org，需要时用 `DEEPAI_API_ORIGIN` 切换。
	// 另外新增 `REASONING_REPLAY_MODELS`（10 个模型）打开 pi-ai 的
	// `requiresReasoningContentOnAssistantMessages`：assistant 历史缺 `reasoning_content`
	// 时补空串。这是客户端构造历史的行为，网关只透传，不改请求语义。
	// 模型目录 27 → 28（新增免费 `claude-haiku-5-5`，95k 上下文 / 64k 输出），
	// 其余条目逐字段未变，默认模型仍 `glm-5.3-flash`。见 `docs/changes.md` §87。
	//
	// 0.3.50 → 0.3.52（`releaseDate` 2026-11-25T00:50:10Z）是**车道 7 → 8 + 源码级
	// 自证轮**，首次真正动了推理请求头集合：
	//   1. `DEEPAI_LANE_HEADERS` 的 Theos 从 `"7"` 抬到 `"8"`（实例号粒度不变）；
	//   2. 新增 `X-DeepAI-Code-Proof`（`src/deepai/laneProof.ts`）：值来自随包原生
	//      helper `resource-monitor --attest`（Rust `native/resource-monitor/src/
	//      attest.rs`）用「本构建的密钥」算出的 24–64 位 hex。`/theos` 送签到证明
	//      `{n:nonce,a:sha256(apiKey),m:machine,i:instance,v:version}`，模型调用送
	//      请求标签 `{n:上次签到 nonce,b:sha256(body)}`；helper 缺失 / 5s 超时 / 输出
	//      不合规时**省略该头**，请求照发。网关不实现该头（见 HeaderProof 注释）；
	//   3. 协议面其余部分零变更：5 个头字面量不变（+Proof 共 6）、`/deepai_code/*`
	//      端点集合不变、beacon 形态逐字节不变、`machineId.ts` 区域 sha256 完全相同、
	//      请求体构造者 `openai-completions.js` 顶层副本 sha256 完全相同（`f0dd1d00…`）；
	//   4. 其余 diff（593 块 / +1594 / −1262 段）落在本地编排面：Orchestrator v2、
	//      ACP provider、DeepSeek harness 的 Node 版本探测、OpenCode runtime 校验、
	//      历史同步失败重试、DeepAIPeerCollaboration 的 capability_denied 语义。
	// 模型目录仍 28 条，逐字段未变。见 `docs/changes.md` §88。
	//
	// 0.3.50 → 0.3.53 也是**纯客户端轮**（release notes 只有「可靠性改进」一栏）：
	// `server.asar` 与 0.3.52 逐块比对，wire protocol 零变更——`DEEPAI_LANE_HEADERS`
	// 仍是 `{"X-DeepAI-Code-Theos": "8", "X-DeepAI-Code-Instance": …}`，6 个
	// `X-DeepAI-Code-*` 头字面量、`--attest`（Proof 输入）、`deepAIBeacon`（含 `focus=`）、
	// `laneProof`、`ensureCheckedIn`、`parseLinuxMachineId`、`REASONING_REPLAY_MODELS`、
	// `code_challenge` / `desktop_auth/exchange`（PKCE）全部**逐字符相同**；
	// `openai-completions.js` 顶层副本 sha256 仍是 `f0dd1d00…`，请求体字段集合未变
	// （嵌套 pi-ai 副本 +739 B 只改了工具调用参数的流式解析）。客户端内置模型 id 串
	// 116 个，增删均为 0。唯一新增的是非推理端点 `/deepai_code/connect/browser`
	// （DeepAI Connect 的浏览器流程）。所以这版只需把心跳 `v=` 与 Proof 输入里的 `v`
	// 跟到 0.3.53，见 `docs/changes.md` §99。
	AppVersion = "0.3.53"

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
	// 值由随包原生 helper `resource-monitor --attest` 用「本构建的密钥」算出
	// （24–64 位 hex），`/theos` 与模型调用各送一种请求给 helper：
	//   - 签到证明：`{n:签到 nonce | "", a: sha256(apiKey), m: 机器指纹, i: 实例号, v: 版本}`
	//   - 调用标签：`{n: 上次签到 nonce, b: sha256(请求体)}`
	// 客户端在 helper 缺失 / 5s 超时 / 输出不合规时直接省略该头。
	//
	// **网关不实现、也不发送它**（没有密钥，也不应该从客户端抠密钥）：
	// 2026-11-25 实测上游**不校验** —— 缺该头的 /models /theos /chat/completions
	// 全 200，随手编的 64 位 hex 同样 200。仅登记头名，便于将来被强制时快速定位。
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
// 与桌面端 0.3.50–0.3.53（src/deepai/api.ts: deepAISignInUrl）一致：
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
	// 徽章长期停在 1/16 而实际号池在正常干活（见 docs/changes.md §45）。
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
