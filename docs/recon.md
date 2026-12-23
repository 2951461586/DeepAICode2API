# 逆向结论速查

内容来自对 DeepAI Code 桌面端（Electron + 本地 t3code server）的黑盒观察，
以及 `deepai.org.har` 抓包。**本文件是 HAR 的替代品**：HAR 体积大且含本人
凭据，不入库；结论以文本形式沉淀在这里，便于检索与 diff。

> 抓包时间：应用版本 **0.3.20**（车道 4，2026-11-07 发布）。
>
> **2026-12-23 复核到 0.3.61：车道仍 10，推理请求的 6 个头 / 端点 / Proof 输入 / 心跳前半段 / 机器指纹算法 / `openai-completions` chunk 全部相同；只多了赞助位专用的可选字段（beacon 尾部 `ad=`、`/gravity-display-proxy` 上的 `X-DeepAI-Code-Surface: cli`）和新的 `/deepai_code/device/`（CLI 设备登录）→ 只跟 `AppVersion` 到 0.3.61。**
>
> 0.3.61 实测（`latest.yml` `releaseDate` 2026-12-22T05:17:38.189Z，x64 968,658,224 B / sha512 `19nM+YHY…`，arm64 811,593,512 B / `Qw4s13iC…`；
> 下载 x64 sha512 与 `latest.yml` 逐字节一致，解出 `app-64.7z` 968,103,377 B）：
> - `app.asar` **22,824,926 B / 2,345 文件**（0.3.60：36,256,604 B / 2,386），`package.json` buildVersion **0.3.61** / `t3codeCommitHash: bb6cc44563b1`（0.3.60：`025c4d21e446`）；`main.cjs` 4,859,778 B（0.3.60：4,826,759）。
> - `server.asar` **262,984,078 B / 25,250 文件**（0.3.60：294,124,224 B / 28,147）；`binCli-axFbL0sd.mjs` **12,057,317 B / 1,232 个 `//#region`**（0.3.60：`binCli-8M1oDADW.mjs` 13,218,251 B / 1,506）；模块拆分变了（binCli 外移出 `Collection-*` 等 chunk，`machineId.ts` 21,904 → 4,415 B，`compactionPolicy.ts` 4,996 → 24,038 B，新增 `deviceSignIn.ts` / `environmentCredential.ts` / `headless.ts` / `openCodeDeadline.ts` / `wireDiagnostics.ts`）。
> - `src/deepai/` 逐区域 diff（57 → 62 个区域）：`DEEPAI_LANE_HEADERS` = `{"X-DeepAI-Code-Theos":"10","X-DeepAI-Code-Instance":randomBytes(16).hex}` **逐字符相同**；http 头集合仍是 Theos/Instance/Machine/Check-In/Beacon/Proof 六个 + 新的 Surface（只用于 `/gravity-display-proxy` 的终端 ad 请求，推理不带）；端点集合相同（`/theos` / `/chat/completions` / `/responses` / `/models` / `/session_turn` / `chat_attachments/*` / `/get_usage_summary` / `/privacy-preferences/get` / `/gravity-display-proxy`）+ 新的 `/deepai_code/device/`；上游主机仍是 `api.deepai.org`（+ `api2.deepai.org` 登录相关）。
> - `machineId.ts` 算法相同（固件 UUID / `/etc/machine-id` → `sha256` hex → `X-DeepAI-Code-Machine`）；`laneProof.ts` 区域（`--attest` helper 协议与 proof 输入）**逐字节相同**；`deepAICallProofRequest`/`deepAICheckInProofRequest` 仍为 `{n,a,m,i,v}` / `{n,b}`；`deepAIBeacon` 仅多了可选的尾部 `ad=<赞助位检查结果>`（`sponsoredCheck`，`ok` 或其他状态；网关照旧省略）。
> - `@earendil-works/pi-coding-agent` 的 `openai-completions` chunk 仍为 36,843 B / sha256 `3aae8673…` **逐字节相同**；`pi-ai/dist/api/openai-completions.js` 与 `dsh-llm-pi-ai` 的布局变了（拆文件），但 DeepAI provider 仍是 `api:"openai-completions"` + `supportsDeveloperRole:false`，请求体字段集合未变。
> - 其余变更都在协议面外（UI / 历史同步 / 上下文压缩策略 compactionPolicy 大改 / web search 429 友好文案 / watchdog 观测字段）。
>
> **2026-12-16 复核到 0.3.60：唯一协议变更是车道 9 → 10（`DEEPAI_LANE_HEADERS Theos:"10"`）与 `AppVersion`，6 个头 / 端点 / Proof 输入 / 心跳 / 机器指纹 / 顶层 `openai-completions.js` 全部逐字符相同。**
> 官方 `latest.yml`：`releaseDate` 2026-12-15T03:36:36.861Z，x64 843,110,552 B（sha512 `Z+7NQAFb…`）/ arm64 813,817,608 B（`FR2mh+hU…`），只列两个 `.exe`；下载 x64 安装包 sha512 与 `latest.yml` 逐字节一致。
> 白盒是对 **0.3.59 → 0.3.60** 做的（0.3.59 安装包同轮下载解出：`app.asar` 36,220,909 B / 2,386 文件、`server.asar` 267,815,077 B / 25,790 文件、`binCli-BcJSXLZT.mjs` 13,206,603 B、helper `af2940d4…`，与 12-10 记录逐项吻合）。
> 0.3.60 解出：`app.asar` **36,256,604 B** / 2,386 文件（`package.json` 0.3.60 / `t3codeCommitHash: 025c4d21e446`；`main.cjs` 4,820,634 → 4,826,759 B、`snapShot-*` 改名）、`server.asar` **294,124,224 B** / 28,147 文件（+2,357）、`binCli-8M1oDADW.mjs` **13,218,251 B**（+11,648 B，1,506 个 `//#region` 与 0.3.59 完全对应，35 个区域变更，其中 `src/deepai/*` 4 个）。
>
> | 复核项 | 0.3.59 | 0.3.60 |
> | --- | --- | --- |
> | `DEEPAI_LANE_HEADERS` | `Theos:"9"` | **`Theos:"10"`**（`Instance` 仍是每进程 `randomBytes(16).hex`） |
> | 6 个 `X-DeepAI-Code-*` 头 / 端点集合 / 心跳 `deepAIBeacon` / 机器指纹 | — | **逐字符相同**（`machineId.ts` 区域只改车道字面量与目录 `harness` 透传） |
> | Proof 输入（签到 `{n,a,m,i,v}` / 调用标签 `{n,b}`）与常驻 JSONL helper | `af2940d4…` | **逐字符相同**；helper sha256 `8f3a2491…`，实测 `--attest` 仍回一行 62 位 hex |
> | 顶层 `@earendil-works/pi-ai` 请求体构造器 | 65,294 B / `f0dd1d00…` | **逐字节相同**（sha256 `f0dd1d00…`） |
> | `pi-coding-agent` 的 `openai-completions` chunk | 36,843 B / `3aae8673…` | **逐字节相同**（sha256 `3aae8673…`） |
> | `dsh-llm-pi-ai` 内联副本 | 64,433 B / `df81627c…` | **64,544 B / `345425e2…`**（见下） |
>
> `dsh-llm-pi-ai` 内联副本的变化是上游 pi-ai 库升级 + 拆文件：reasoning 辅助函数移到新文件 `api/openai-completions-reasoning.js` 与 `utils/openrouter-finish-reason.js`；新增 `reasoning_opaque`（Copilot）、OpenRouter `native_finish_reason`、`promptCacheKeyMode`、`supportsDeveloperRole` 只对 OpenAI 官方、`requiresNonNullAssistantContent` / `requiresToolsWithToolHistory` 两个 compat 开关。DeepAI 的 provider 配置是 `api: "openai-completions"` + `supportsDeveloperRole: false`，请求体字段集合未变。
>
> 客户端侧新增（都在协议面外，网关不用跟）：目录解码多认一个**可选** `harness: "deepseek"`（仅当无 `api` 时保留），DeepSeek 托管 harness 因此可动态吃目录里带 `harness` 的模型（不再只有固定两个）；`DeepSeekHarness` 压缩策略 `thresholdRatio` / `headroomTokens` 改按模型上下文窗口计算、`launchKey` / `compactThread` 随会话下发；其余 31 个变更区域都是 UI / 编排 / auth / project，不碰上游协议。`DeepAIWebSearch.ts` 在 0.3.59 与 0.3.60 里都在，两版之间无差异。
>
> 线上实测（2026-12-16）：Altare v0.3.9 `/healthz` 正常（`ready=12 degraded=0 blocked=0 models=33 canary_ok=true`），
> `lane=9 / lane_compiled=9 / lane_upstream=10 / lane_drift=1` —— 上游已回报车道 10，网关仍发 9 且
> `/v1/responses`、`/v1/chat/completions` 持续 200（0.3.60 发布后约 22 h 的过渡窗口仍未收紧）。
> 按既有口径「带车道 10 的客户端发布 + 白盒复核后再跟」：已随 **v0.3.10** 发（`LaneVersion` 10、`AppVersion` 0.3.60）。
> 未复核项：本轮没有真号 `Api-Key`，上游模型目录未重新逐字段比对（同日 `models-diff.py` 对线上导出 33 条零漂移）。
>
> **2026-12-10 复核：客户端更新到 0.3.59（官方 `latest.yml` `releaseDate` 2026-12-10T04:56:18.833Z，x64 834,212,144 B / arm64 804,877,624 B，下载包 sha512 与 `latest.yml` 逐字节一致），车道仍是 9、协议面零变更，模型目录仍 32 条（逐字段与 12-09 零差异）。**
> 白盒复核（本机 0.3.58 → 安装包 `app-64.7z` 解出 0.3.59）：`app.asar` 36,141,118 → **36,220,909 B**（均 2,386 条目，`package.json` 0.3.59 / `t3codeCommitHash: 7ed769e697eb`）、
> `server.asar` 271,724,832 → **267,815,077 B**（26,699 → 25,790 条目）、`binCli` `binCli-DOPKxloe.mjs` 12,853,033 → **`binCli-BcJSXLZT.mjs` 13,206,603 B**。
>
> | 复核项 | 0.3.58 | 0.3.59 |
> | --- | --- | --- |
> | `DEEPAI_LANE_HEADERS` | `Theos:"9"` | **逐字符相同**（`Theos:"9"`，`Instance` 仍是每进程 `randomBytes(16).hex`） |
> | 6 个 `X-DeepAI-Code-*` 头 / 端点集合 / 心跳 `deepAIBeacon` / 机器指纹 | — | **逐字符相同** |
> | Proof 输入（签到 `{n,a,m,i,v}` / 调用标签 `{n,b}`）与常驻 JSONL helper | — | **逐字符相同**；helper 只加了超时与退避（首次 20 s、之后 5 s，失败暂停 5 s 翻倍至 60 s，快速失败会换一个再问一次） |
> | 顶层 `@earendil-works/pi-ai` 请求体构造器 | 65,294 B / `f0dd1d00…` | **逐字节相同**（sha256 `f0dd1d00…`） |
> | `dsh-llm-pi-ai` 内联副本 / `pi-coding-agent` 的 `openai-completions` chunk | 64,433 B / 36,843 B | **逐字节相同**（`3aae8673…`） |
>
> 客户端侧新增（都在协议面外，网关不用跟）：模型目录多认一个**可选** `compaction` 字段（`isValidCompactionPolicy` 校验后原样透传给 pi-ai）；
> 每模型思考档位表 `THINKING_LEVELS`；`REASONING_REPLAY_MODELS` 增加 `deepseek-v4.1-flash-fast`（该模型要回喂 `reasoning_content`）；
> `binCli` 里 `DeepAIWebSearch.ts`（`/web_search` 托管扩展）整段移除；机器指纹读不到时上报 `deepai.machine_id_missing`；历史偏好落盘前做 sha256 去重；`resources/` 新增 `opencode/` 目录（插件市场运行时）。
> 官方 `latest.yml` 本轮只列 x64 / arm64 两个 `.exe`，**没有 Linux `.deb` 条目**（0.3.58 时还有）。
>
> 线上实测（2026-12-10）：本机出口被上游判 VPN（`/theos` 与 `/chat/completions` 返 `401 not_available`），
> 但 `/deepai_code/models`（车道 9 + 真号 `Api-Key`）**200，32 条 / 11 免费 / 21 付费**，`default` 仍 `glm-5.3-flash`，
> 逐字段与 12-09 相同，**上游尚未下发 `compaction`**。生产（liziai，v0.2.8）`/healthz` 回
> `lane=9 / lane_compiled=9 / lane_upstream=9 / lane_drift=0`、`ready=12`、`degraded=0`、`models=32`。
>
> **2026-12-09 复核：客户端仍是 0.3.58（官方 `latest.yml` 的 `version` / `releaseDate` / 两个 sha512 与 12-06 逐字节相同，无新包），车道 9 仍被接受，协议面零变更；只有模型目录变了（31 → 32 条）。**
> 线上生产（liziai，v0.2.6）`/healthz` 回 `lane=9 / lane_compiled=9 / lane_upstream=9 / lane_drift=0`、
> `ready=12`、`degraded=0` —— 即「仅 9 通过」的门槛至今未动。
>
> 本轮 `/deepai_code/models`（车道 9 + 真号 `Api-Key`）实测 **32 条 / 11 免费 / 21 付费**，`default` 仍 `glm-5.3-flash`：
> ① 免费 `mimo-2.6-flash` **重新上线**（320k / 131k / text+image，12-04 下线过）；
> ② `mimo-2.6-pro` 由免费改为 **1 Theos**；
> ③ `muse-ember` 改名 **`Muse Ember 1.1`**，`contextWindow` 320,000 → **1,048,576**（实测仍只吃 320k，
> `internal/respstate` 的实测表按 320k 处理它，目录标称值原样透传）；
> 其余 29 条逐字段未变。
>
> 未改动项（均逐项核对）：`DEEPAI_LANE_HEADERS`、6 个 `X-DeepAI-Code-*` 头、端点集合、
> `X-DeepAI-Code-Proof`、心跳、机器指纹、顶层 `openai-completions.js`。本轮网关**只跟模型目录**，
> 无需改代码即可吃 0.3.58 写出的凭据。
>
> **2026-12-06 复核到 0.3.58（`releaseDate` 2026-12-06T05:48:49.860Z；mac 05:39:48Z / linux 05:43:52Z）：唯一协议变更是车道 8 → 9 与 `AppVersion`，其余 6 个核心头、端点集合、`X-DeepAI-Code-Proof`、心跳、机器指纹、顶层 `openai-completions.js` 全部逐字符相同。**
> 官方 `latest.yml`：x64 `sha512` = `tb1AjFi9…`（593,769,576 B）、arm64 `sha512` = `mCXslzSE…`（572,212,600 B），
> Linux `.deb` `u5hIUD2Je/…`（172,258,120 B）；下载包 sha512 与 `latest.yml` 逐字节一致，Authenticode `Valid`（`CN="Deep AI, Inc"`）。
> `app.asar` 的 `package.json` 为 0.3.58（`t3codeCommitHash: f6113cd46649`）。
> 本机 0.3.57 → **0.3.58** 静默安装 171 s，装完 `app.asar` / `server.asar` / `t3-resource-monitor.exe`
> （sha256 `2396752c…` / `fe2225a8…` / `af2940d4…`）与安装包内 `app-64.7z` 解出的文件 **sha256 逐字节一致**。
>
> | 复核项 | 0.3.57 | 0.3.58 |
> | --- | --- | --- |
> | `app.asar` | 36,138,139 B / 2,386 条目 | **36,141,118 B / 2,386 条目** |
> | `server.asar` | 299,240,637 B / 29,150 条目 | **271,724,832 B / 26,699 条目** |
> | `binCli` | `binCli-WqHUqYio.mjs` 12,162,751 B | **`binCli-DOPKxloe.mjs` 12,853,033 B**（+690 KB，增长不落在 `src/deepai/*`：该段除车道字面量外零差异） |
> | `DEEPAI_LANE_HEADERS` | `Theos:"8"` | **`Theos:"9"`**（`Instance` 仍是每进程 `randomBytes(16).hex`，6 个头字面量逐条相同） |
> | 请求体构造器（顶层 `@earendil-works/pi-ai`） | `f0dd1d008d6c926d` / 65,294 B | **指纹与体积完全相同**；嵌套 `dsh-llm-pi-ai` 副本 64,433 B（只内联 reasoning 辅助函数，字段集合不变） |
> | 原生 helper `t3-resource-monitor.exe` | sha256 `6c3ec81a…` | **`af2940d4…`**（`--attest` 一问一答形态未变） |
>
> 线上实测（2026-12-06）：上午 `/theos` 的 `lane_version` 抬到 `9`、开放 8 / 9 过渡窗口；
> **15:45（0.3.58 发布后）收紧为仅 9 通过** —— 车道 7 / 8 / 10 的 `/deepai_code/models` 与 `/deepai_code/theos`
> 均返 `426 lane_version_unsupported`，车道 9 的 `/chat/completions` 200。模型目录仍 **31 条**
> （11 免费 / 20 付费，默认 `glm-5.3-flash`），逐 ID 与 0.3.57 零差异。
> 2026-12-08 复验：本机装好的 0.3.58 `binCli` 内 `DEEPAI_LANE_HEADERS = { "X-DeepAI-Code-Theos": "9", … }`、
> 6 个 `X-DeepAI-Code-*` 头字面量齐全、顶层构造器指纹仍是 `f0dd1d008d6c926d`；生产 `/healthz`
> `lane=9 / lane_compiled=9 / lane_upstream=9 / lane_drift=0`、`ready=12`、`models=31`。
>
> **2026-12-05 复核到 0.3.57（`releaseDate` 2026-12-04T21:51:55Z）：客户端发出的请求逐字节不变（`binCli` 只有 chunk 名 / Sentry debugId / sourceMappingURL 三处变了）；上游 `/theos` 与 `/models` 的响应形状也未变，只有模型目录新增 3 条。**
> 官方 `latest.yml`：x64 `sha512` = `iiKOoRVk…`（604,299,520 B）、arm64 `sha512` = `E5uKEwmK…`（582,719,568 B），
> 下载包 sha512 与 `latest.yml` 逐字节一致。`app.asar` 的 `package.json` 为 0.3.57（`t3codeCommitHash: d102cc93bf4d`）。
> 本机 0.3.56 → **0.3.57** 静默安装，装完 `app.asar` / `server.asar` / `t3-resource-monitor.exe` 与安装包内
> `app-64.7z` 解出的文件 **sha256 逐字节一致**。
>
> | 复核项 | 0.3.56 | 0.3.57 |
> | --- | --- | --- |
> | `app.asar` | 36,137,633 B / 2,386 条目 | **36,138,139 B / 2,386 条目**（只改 `dist-electron/main.cjs` +255 B 与 `snapShot-*.cjs`） |
> | `server.asar` | 270,813,420 B / 26,712 条目 | **299,240,637 B / 29,150 条目**（新增 `@anthropic-ai/claude-agent-sdk-win32-x64` 等编排运行时） |
> | `binCli` | `binCli-Dsgaa8Vz.mjs` 12,162,751 B | **`binCli-WqHUqYio.mjs` 同尺寸**：全文件 diff 仅 5 处（Sentry debugId / 三个 chunk 引用改名 / sourceMappingURL） |
> | `/deepai_code/*` 与 `X-DeepAI-Code-*` 字面量 | 6 个头 | **逐条相同** |
> | `DEEPAI_LANE_HEADERS` / 心跳 / Proof 输入 / 机器指纹 / 请求体构造器 | 车道 8 | **逐字节相同**（`binCli` 内 deepai 段零差异） |
> | 原生 helper `t3-resource-monitor.exe` | sha256 `2c30b735…` | **`6c3ec81a…`**（`--attest` 一问一答形态未变） |
>
> 线上实测（2026-12-05，住宅出口 + 真号）：`/deepai_code/models` 200，`/deepai_code/theos` 200
> （`lane_version: 8`、`check_in.nonce` 照常下发，字段集合仍是 `balance / check_in / enabled / granted /
> lane_version / packages / purchased / refresh_at`）；车道 **9 仍 426**（`lane_version_unsupported`），车道 8 通过。
> 即：0.3.57 是纯客户端可靠性轮（`/clear` `/reset` `/new`、工作区标签、RTL、连接共享恢复），
> 协议面零变更，网关只跟 `AppVersion`。
>
> 模型目录（2026-12-05 `/models` 实测，**31 条 / 11 免费 / 20 付费**，较 0.3.56 轮新增 3 条）：
> 免费 `inkling-2-mini`（320k / 131k，text+image）、付费 `minimax-m4`（3 Theos）、`step-5`（3 Theos / 64k 输出），
> 其余 28 条逐字段未变，`default` 仍 `glm-5.3-flash`。
>
> **2026-12-04 复核到 0.3.56（`releaseDate` 2026-12-02T05:44:20Z）：客户端发出的请求逐字符不变；上游侧新增「买 Theos」入口与 `/theos` 的 `packages` 字段。**
> 官方 `latest.yml`：x64 `sha512` = `+I7c5N0w…`（593,541,720 B）、arm64 `sha512` = `rEfRfo+7…`（571,929,240 B），
> 下载包 sha512 与 `latest.yml` 逐字节一致；Authenticode `Valid`（`CN="Deep AI, Inc"`）。`app.asar` 的 `package.json` 为 0.3.56
> （`t3codeCommitHash: 760068dcb423`）。本机 0.3.55 → **0.3.56** 静默安装 189 s，装完 `app.asar` / `server.asar` /
> `t3-resource-monitor.exe` 与安装包内 `app-64.7z` 解出的文件 **sha256 逐字节一致**。
>
> | 复核项 | 0.3.55 | 0.3.56 |
> | --- | --- | --- |
> | `app.asar` | 46,775,553 B / 2,487 条目 | **36,137,633 B / 2,386 条目**（移除随包 `playwright-core` 102 个条目） |
> | `server.asar` | 297,660,135 B / 29,062 条目 | **270,813,420 B / 26,712 条目** |
> | `binCli` | `binCli-C-jqyu56.mjs` 15,041,020 B / 1,774 模块 | **`binCli-Dsgaa8Vz.mjs` 12,162,751 B / 1,385 模块**（拆出 `ThreadFind` / `composerContextReferences` / `Schema` / `Stream` 等 chunk） |
> | `/deepai_code/*` 与 `X-DeepAI-Code-*` 字面量 | 19 条 | **逐条相同**（6 个头 + 13 个路径） |
> | `DEEPAI_LANE_HEADERS` / 心跳 / Proof 输入 / 机器指纹 | 车道 8、6 个头 | **逐字节相同**（`machineId.ts` 只被合并进 api 段，逻辑未改；`laneProof.ts` / `HarnessRouter.ts` / `signInExchange.ts` 未变） |
> | 原生 helper `t3-resource-monitor.exe` | sha256 `2f554b24…` | **`2c30b735…`**（`--attest` 一问一答形态未变） |
> | 请求体构造器（内置 pi-ai 副本 `openai-completions.js`） | 64,544 B | **64,433 B**（reasoning_details 回放重构；字段集合未变，`previous_response_id` / `item_reference` 仍 0 / 0） |
>
> **本轮唯一的新上游面是「买 Theos」**（`src/deepai/DeepAIAccount.ts`）：
> `POST /deepai_code/theos/checkout?package=<cents>`（body `{}`）→ `{theos_checkout_link}`；
> 包目随 `/theos` 的 `allowance.packages[] = {cents, theos, bonus}` 下发，且只对**桌面端自己的会话**可见
> （`withoutTheosPacks` 把非 `desktop-bootstrap` 会话的 `packages` 抹掉）。实测：`GET` 该路径回 **405**、
> `POST` 假 Key 回 **401** —— 路由已在线上，但 GET 不是合法方法。
>
> 协议相关的客户端侧行为变化（**都不改变该客户端发出的字节**）：① 登录兑换响应若带 `account_id`（十进制数字串）/
> `legacy_account_ids`（64 位 hex 数组，且必须含 `sha256(api_key)`）就校验并落盘，属于**上游新增字段**，网关忽略即可；
> ② 模型调用对 401 + `text/plain` 的响应合成 `{error:{message,code:"not_available"}}`（VPN/地区拦截的可读化）；
> ③ 模型调用遇到从未连上（`ECONNREFUSED` / `ENOTFOUND` / `EAI_AGAIN` / `EHOSTUNREACH` / `ENETUNREACH`）会 1/2/4 s 重试 3 次，
> 新增 `connect_timeout` 分类；④ DeepAI 域名改走 `packages/shared/src/deepAIFetch.ts` 的 undici + 严格 TLS
> （`NODE_TLS_REJECT_UNAUTHORIZED=0` 不再生效，`NODE_USE_ENV_PROXY=0` 可关环境代理）；
> ⑤ 本地测试用的 `T3CODE_DEEPAI_LOCAL_TEST` / `T3CODE_DEEPAI_DEV_API_ORIGIN` 已删除（只剩 `T3CODE_DEEPAI_API2`）。
>
> 模型目录（2026-12-04 `/models` 实测，仍 28 条但 **10 免费 / 18 付费**）：新增付费 `glm-5.4`（4 Theos / 320k / 128k），
> 下线免费 `mimo-2.6-flash`，`ergo-1.0` 由免费改为付费 2 Theos；`default` 仍 `glm-5.3-flash`。
> 同轮补齐上一轮漏跟的改名改价：`gpt-6.1-sol`/`gpt-6.1-terra`/`gpt-6-astra` → `gpt-6.2-sol`/`gpt-6.2-astra`（astra 50 → 40），
> `gemini-4-argon` / `solar-mini-4` 已下线，`gemini-4-neon`（12）在列。
>
> **2026-11-25 复核到 0.3.52（2026-11-25T00:50Z 发布）：车道 7 → 8 + 新增源码级自证头 `X-DeepAI-Code-Proof`；其余协议面零变更。**
> 官方 `latest.yml` 从 0.3.50 跳到 **0.3.52**；x64 `sha512` = `j5LBDdKU…`（586,881,344 B）、arm64 `sha512` = `cx/6sQF2A…`
> （565,693,024 B），下载包 sha512 与 `latest.yml` 逐字节一致。`app.asar` 的 `package.json` 为 0.3.52
> （`t3codeCommitHash: 20b44c095c22`）。
>
> `server.asar` → `apps/server/dist/binCli-B89xRT2q.mjs`（15,039,943 B，0.3.50 为
> `binCli-COh41gMK.mjs` 15,004,074 B），按 `;` 切段做 `SequenceMatcher`：**593 个变更块 / +1594 / −1262 段**；
> `server.asar` 条目 **26,602 → 26,699**、`app.asar` 46,667,328 → **46,674,489 B**。
> 落在 `src/deepai/*` 的变更只有 `api.ts`（车道 + 证明请求构造）、`DeepAIAccount.ts`（`checkInHeaders(apiKey)` / `callProof`）、
> `localTransport.ts`（模型调用带头）、新增 `laneProof.ts` 与 `resourceTelemetry/ResourceMonitorBinary.ts`，
> 其余全在编排面（`src/orchestration-v2/*` 146 块、`provider-acp` 63 块、`provider-pi` 17 块、katex 33 块…）。
>
> | 复核项 | 0.3.50 | 0.3.52 |
> | --- | --- | --- |
> | `DEEPAI_LANE_HEADERS` 整个对象 | `Theos:"7"` + `Instance:randomBytes(16).hex` | **`Theos:"8"`**（车道 7 → 8，实例号粒度不变） |
> | `X-DeepAI-Code-*` 头 | 5 个（Theos / Instance / Machine / Check-In / Beacon） | **6 个**（+ `X-DeepAI-Code-Proof`） |
> | `/deepai_code/*` 端点 | 推理 / `models` / `theos` / 搜索 / `sessions/*` / `connect/*` | **字面量集合零差异** |
> | 聊天请求体 | 由 `pi-ai` 的 `openai-completions.js` 构造 | 顶层副本 **`f0dd1d00…` 与 0.3.50 完全相同**（字节级）；`dsh-llm-pi-ai` 内嵌副本升级（多 `openrouter-cost` / `streaming-json` 工具流），但 `max_tokens` / `max_completion_tokens` / `reasoning_effort` / `prompt_cache_key` / `reasoning_content` 等字段集合不变 |
> | `previous_response_id` / `item_reference` | 0 / 0 | **0 / 0** |
> | beacon `v=` | `v=${version$2};up=…;pi=…;focus=…` | **逐字节一致**，`version$2` 现报 0.3.52 |
> | 机器指纹 | `machineId.ts` 逻辑 | **区域 sha256 完全相同**（`d8750df9…`，3571 B） |
> | 凭据文件 `deepai-account.bin` | `{apiKey,username,isPro,…}` | **Schema 未动** |
>
> **本轮唯一的新协议元素：`X-DeepAI-Code-Proof`（`src/deepai/laneProof.ts`）**：值来自随包原生 helper
> `resource-monitor --attest`（Rust `native/resource-monitor/src/attest.rs`）用「本构建的密钥」算出的
> 24–64 位 hex，一次一问一答（JSON 行）。`/theos` 送签到证明
> `{n:nonce|"", a:sha256(apiKey), m:machine, i:instance, v:version}`；模型调用送请求标签
> `{n:上次签到 nonce, b:sha256(body)}`（无签到 nonce 时不送）。helper 缺失 / 5s 超时 / 输出不合规 → **省略该头**，
> 请求照发。客户端注释同时声明：ToS §4 不允许把该 helper 复制进其它客户端。
>
> **2026-11-25 线上实测（真实账号，单请求）**：`/models` / `/theos` 车道 **6 被拒**（`This version of DeepAI Code
> is no longer supported.`）、**7 / 8 均 200**、**9 被拒**；`/theos` 无论发 7 还是 8 都回 `lane_version: 8`。
> **上游目前不校验 Proof**：`/theos` 与 `/chat/completions` 在「不发 / 64 hex 乱填 / 24 hex」三种情况下全部 200
> （`/theos` 照常下发 `check_in` nonce）。模型目录仍 **28 条（12 免费 / 16 付费）**，且**车道 7 与车道 8 拿到的目录逐字段零差异**。
>
> → 结论：`deepai.AppVersion` 跟到 **0.3.52**、`deepai.LaneVersion` 跟到 **8**；Proof 头只登记、不实现（无密钥且不该有），
> 其余协议逻辑（指纹 / 签到 / beacon / 请求体）无需改动即可吃 0.3.52 写出的凭据。
>
> **2026-11-24 复核到 0.3.50（2026-11-24T05:37Z 发布）：wire protocol 仍零变更，只跟心跳版本号；本轮是 agent 运行时迁移轮（pi → dsh）。**
> 官方 `latest.yml` 从 0.3.48 跳到 **0.3.50**；x64 `sha512` = `gFLL4LJN…`（509,379,384 B）、arm64 `sha512` = `dUy0eEHY…`
> （488,534,408 B），下载包 sha512 与 `latest.yml` 逐字节一致。`app.asar` 的 `package.json` 为 0.3.50
> （`t3codeCommitHash: 331d230b9e9e`）。
>
> `server.asar` → `apps/server/dist/binCli-COh41gMK.mjs`（15,004,074 B，0.3.48 为
> `binCli-sW_tgWwL.mjs` 14,906,342 B），全量 diff **1012 hunk / +4335 / −2098**；
> 按 `//#region` 归属 **1757 → 1770 个源模块**（+15 / −2，131 个变更），`server.asar` 条目
> **15,514 → 26,602**（+13,182 / −2,094）：新增 `@deepseek-ai/dsh-*`（0.2.3-alpha.2）整套运行时、
> `@deepseek-ai/dsh-llm-pi-ai`（内含 pin 住的 pi-ai 1.3.0）、OpenTelemetry 与 undici 8.11.2 等。
>
> | 复核项 | 0.3.48 | 0.3.50 |
> | --- | --- | --- |
> | `DEEPAI_LANE_HEADERS` 整个对象 | `Theos:"7"` + `Instance:randomBytes(16).hex` | **逐字节一致**（车道未抬到 8） |
> | `X-DeepAI-Code-*` 头 | 5 个（Theos / Instance / Machine / Check-In / Beacon） | **集合零差异** |
> | `/deepai_code/*` 端点 | 推理 / `models` / `theos` / 搜索 / `sessions/*` / `connect/*` | **字面量集合零差异**（只多一个本地回环归一化 `/v1/chat/completions`） |
> | 聊天请求体 | 由 `pi-ai` 的 `openai-completions.js` 构造 | **字段未变**；该文件 `4b3875e5…` → `f0dd1d00…`，差异只有 5 行 `extra_content` 回填（仅当上游下发过工具调用 `extra_content`，正常请求不出现） |
> | `previous_response_id` / `item_reference` | 0 / 0 | **0 / 0** |
> | beacon `v=` | `v=${version$2};up=…;pi=…;focus=…` | **逐字节一致**，`version$2` 现报 0.3.50 |
> | 机器指纹 | `machineId.ts` 逻辑 | **区域 sha256 完全相同**（`d8750df9…`） |
> | 凭据文件 `deepai-account.bin` | `{apiKey,username,isPro,…}` | **Schema 未动**（`contracts/deepai.ts` 的改动是 harness / 用量契约） |
>
> 协议面外本轮有三处值得登记：
> 1. **默认上游换成 `https://api2.deepai.org`**（`T3CODE_DEEPAI_API2=false` 退回 `api.deepai.org`）。
>    实测两个 origin 行为一致：车道 7 都 401 `auth_required`、8 都 426，目录字段相同；
>    网关默认仍用 `api.deepai.org`，需要时用 `DEEPAI_API_ORIGIN` 切；
> 2. **`REASONING_REPLAY_MODELS`（10 个模型）打开 pi-ai 的 `requiresReasoningContentOnAssistantMessages`**：
>    assistant 历史缺 `reasoning_content` 时补空串，是客户端构造历史的行为，网关只透传；
> 3. 新增托管 harness 路由：`HarnessRouter` 把 `minimax-m3` 固定到 OpenCode harness，
>    一部分模型固定到 DeepSeek（dsh）harness；`localTransport` 用 scoped capability 限制
>    各 harness 只能访问 `/chat/completions` 与其模型集合。全在本地编排面。
>
> `app.asar` 2320 → 2485 个条目：新增 vendored 的 undici 8.11.2（166 个）、
> `snapShot-*.cjs` 改名，`main.cjs` / `errorReporting.cjs` / `package.json` / `pnpm-workspace.yaml` 内容变。
> 桌面端依赖新增 `undici: 8.11.2`（`api.ts` 里 0.3.48 的 Linux 代理 dispatcher 分支被移除，
> 改由 bundled undici 统一处理）。
>
> **模型目录 27 → 28**：新增免费 `claude-haiku-5-5`（95,000 上下文 / 64,000 输出 / `theosPerRequest "0"` /
> text+image），其余 27 个逐字段未变，`default` 仍 `glm-5.3-flash`；免费 11 → 12、付费仍 16。
>
> → 结论：`deepai.AppVersion` 跟到 **0.3.50**，车道仍发 `7`，协议逻辑、请求头、请求体与指纹
> 全部不改；网关无需改动即可吃 0.3.50 写出的凭据。
>
> **2026-11-24 复核到 0.3.48（2026-11-23T07:36Z 发布）：wire protocol 仍零变更，只跟心跳版本号。**
> 官方 `latest.yml` 从 0.3.47 跳到 **0.3.48**（`releaseDate` 2026-11-23T07:36:17.026Z，距 0.3.47 的
> 04:38Z 不到 3 小时）；x64 `sha512` = `tjgx1vgu…`（490,364,120 B）、arm64 `sha512` = `WoR4oB1c…`
> （470,313,240 B），下载包 sha512 与 `latest.yml` 逐字节一致。`app.asar` 的 `package.json` 为 0.3.48
> （`t3codeCommitHash: aad4d707c8c2`）；本机从 0.3.47.0 静默升级到 **0.3.48.0**。
>
> `server.asar` → `apps/server/dist/binCli-sW_tgWwL.mjs`（14,906,342 B，0.3.47 为
> `binCli-BfO7YMNb.mjs` 14,906,175 B），全量 diff **只有 4 hunk / +5 / −4**；
> 按 `//#region` 归属 **1757 个源模块（与 0.3.47 相同，零增删）**，其中 3 个 hunk 是 Sentry
> debugId / chunk 名 / `sourceMappingURL`，**唯一的语义改动只有 1 行**（`directory_permission`）。
>
> | 复核项 | 0.3.47 | 0.3.48 |
> | --- | --- | --- |
> | `DEEPAI_LANE_HEADERS` 整个对象 | `Theos:"7"` + `Instance:randomBytes(16).hex` | **逐字节一致**（块 sha256 相同） |
> | `X-DeepAI-Code-*` 头 | 5 个（Theos / Instance / Machine / Check-In / Beacon） | **集合零差异** |
> | `/deepai_code/*` 端点（推理 / `models` / `theos` / 搜索 / `sessions/*` / `connect/*`） | — | **完全一致** |
> | 聊天请求体 | 由 `pi-ai` 的 `openai-completions.js` 构造 | **sha256 `4b3875e5…` 完全一致**（`pi-ai` / `pi-coding-agent` 仍 1.3.0） |
> | `previous_response_id` / `item_reference` | 0 / 0 | **0 / 0** |
> | beacon `v=` | `v=${version$2};up=…;pi=…;focus=…` | **同一逻辑**，`version$2` 现报 0.3.48 |
> | 机器指纹 | `machineId.ts` 逻辑 | **未变**（binCli 只有 1 行语义改动） |
> | `server.asar` 依赖清单 | — | **逐项一致**（只有 `version` 从 0.3.47 变 0.3.48） |
>
> 这一轮 release notes 只有两条：「修启动时被误要求 pairing token」「电脑权限阻止启动时的恢复指引更清楚」。
> 白盒对上了：`classifyStartupFailure()` 开头新增 `ServerDirectoryError:` + `EACCES/EPERM:mkdir`
> 同时命中 → `directory_permission`；桌面端 `main.cjs` 补这条分类的用户文案，并把本地环境
> bearer token 改成「被拒即失效重取」（`readBearerToken(rejectedToken)` + 新增
> `refreshBearerToken`，IPC payload `Void` → `UndefinedOr(String)`，`preload.cjs` 透传
> `rejectedToken`）。两处都在本地鉴权 / IPC 侧。
>
> `app.asar` 2320 个条目里只有 4 个变：`main.cjs`（5,726,524 → 5,727,043 B，6 hunk）、
> `preload.cjs`（32,111 → 32,139 B，1 行）、`snapShot-*.cjs`（同尺寸，仅 Sentry debugId）、
> `package.json`（版本号）。`server.asar` 15,514 个条目里同路径内容变 8 个、另有 1937 个 chunk
> 改名——每个 chunk 都内嵌本次构建随机的 Sentry debugId，一次发版就会让几乎所有 chunk 的内容哈希
> 连锁改名；按「同名去哈希」配对后，差异只剩 debugId / `sourceMappingURL` / 互相引用的哈希与
> 压缩器变量名置换。
>
> → 结论：`deepai.AppVersion` 跟到 **0.3.48**，车道仍发 `7`，协议逻辑、请求头、请求体与指纹
> 全部不改；网关无需改动即可吃 0.3.48 写出的凭据。
>
> **2026-11-23 复核到 0.3.47（2026-11-23T04:38Z 发布）：wire protocol 仍零变更，只跟心跳版本号。**
> 官方 `latest.yml` 从 0.3.45 直接到 **0.3.47**（0.3.46 的包仍在 releases 目录下可取，
> 490,365,616 B，只是不再被 `latest.yml` 指向；本轮未单独下载它，比对按
> 0.3.45 → 0.3.47 一次性做——bundle 累积，结论对 0.3.46 同样成立）；x64 `sha512` = `P2KH/6vu…`
> （490,430,232 B）、arm64 `sha512` = `i9KC2Zf4…`（470,326,912 B），下载包 sha512 与
> `latest.yml` 逐字节一致。`app.asar` 的 `package.json` 为 0.3.47
> （`t3codeCommitHash: 875c2277c21c`）；本机从 0.3.45.0 静默升级到 **0.3.47.0**。
>
> `server.asar` → `apps/server/dist/binCli-BfO7YMNb.mjs`（14,906,175 B，0.3.45 为
> `binCli-C6U4jU1g.mjs` 14,896,813 B），全量 diff **42 hunk / +213 / −213**；
> 按 `//#region` 归属 **1755 → 1757 个源模块**，只有 15 个变 + 2 个新增，其余字节级不变。
>
> | 复核项 | 0.3.45 | 0.3.47 |
> | --- | --- | --- |
> | `DEEPAI_LANE_HEADERS` 整个对象 | `Theos:"7"` + `Instance:randomBytes(16).hex` | **逐字节一致**（块内容 sha256 相同） |
> | `X-*` 头字面量集合（14 个） | — | **集合零差异** |
> | `/deepai_code/*` 端点 | 推理 / `/models` / `/theos` / 搜索 / `sessions/*` / `connect/*` | **完全一致** |
> | 聊天请求体 | 由 `pi-ai` 的 `openai-completions.js` 构造 | **该文件 sha256 `4b3875e5…` 完全一致**（`pi-ai` / `pi-coding-agent` 仍 1.3.0） |
> | `previous_response_id` / `item_reference` | 0 / 0 | **0 / 0** |
> | beacon `v=` | `v=${version$2};up=…;pi=…;focus=…` | **同一逻辑**，`version$2` 现报 0.3.47 |
> | 机器指纹 `machineId.ts` | — | **未变**（不在 15 个变更模块里） |
> | 凭据文件 `deepai-account.bin` | `{apiKey,username,isPro,connect?,connectUnavailable?}` | **Schema 未动**（`contracts/deepai.ts` 只改了状态结构） |
>
> 这一轮 release notes 是「更清楚的登录指引 + 临时账号中断的自动恢复」「启动被另一实例或
> 存储问题挡住时的可读提示」。15 个变更模块 + 2 个新增
> （`packages/shared/src/startupFailure.ts`、`src/managed/userActivity.ts`）里，
> `src/deepai/*` 只占 2 个、且都在登录与上报侧：`api.ts` 的拒答码白名单加
> `theos_insufficient` / `pro_required` / `rate_limit_exceeded`（只进 Sentry tag，**不上行**）、
> 新增 `deepAIAccountRecovery()` 把拒答码映射成 `sign_in` / `social_sign_in` /
> `verify_email` / `unavailable` 四种用户提示；`DeepAIAccount.ts` 在 `/theos` 被拒时置
> `accountRecovery` 并据此在**客户端侧**跳过额度刷新与推理请求（`ensureCheckedIn` 直接失败）、
> 给 `/theos` 失败补一次性上报、用 `credentialLock` 串行化凭据读写、
> `connect` 会话按 `session_expires_at` 续期。其余是启动失败 / 存储错误的人话文案
> （`startupFailure.ts`、`persistence/Errors.ts`、`UserFacingErrors.ts`、
> `StartupErrorReporting.ts`）、托管云工作区契约（`cloud-status` / `cloud-create` /
> `cloud-start`）、`server_adapter` 的 `now` 变量重编号。
>
> → 结论：`deepai.AppVersion` 跟到 **0.3.47**，车道仍发 `7`，协议逻辑、请求头、
> 请求体与指纹全部不改；网关无需改动即可吃 0.3.47 写出的凭据。
>
> **2026-11-22 二次复核到 0.3.45（2026-11-22T04:13Z 发布，DeepAI Connect 功能轮）：wire protocol 仍零变更，只跟心跳版本号。**
> 官方 `latest.yml` 从 0.3.44 跳到 **0.3.45**（`releaseDate` 2026-11-22T04:13:59.470Z，
> 距上一轮 0.3.44 只隔约 5.7 小时）；x64 `sha512` = `ASQA2PXh…`（490,374,704 B）、
> arm64 `sha512` = `f9ZAhJxu…`（470,267,728 B），下载包 sha512 与 `latest.yml` 逐字节一致。
> `app.asar` 的 `package.json` 为 0.3.45（`t3codeCommitHash: 30429cde7441`）；
> 复核前本机是 0.3.44.0，复核后用官方 NSIS 安装包静默升级到 **0.3.45.0**。
>
> `server.asar` → `apps/server/dist/binCli-C6U4jU1g.mjs`（14,896,813 B，0.3.44 为
> `binCli-B9W8M09_.mjs` 14,870,582 B），全量 diff **107 hunk / +769 / −152**；
> 按 `//#region` 归属 **1756 个源模块（0.3.44 为 1751）→ 41 个变、4 个新增、其余字节级不变**。
>
> | 复核项 | 0.3.44 | 0.3.45 |
> | --- | --- | --- |
> | `DEEPAI_LANE_HEADERS["X-DeepAI-Code-Theos"]` | `"7"` | **`"7"`（未抬到 8）** |
> | `X-*` 头字面量集合（binCli 内 14 个） | — | **集合零差异** |
> | 推理路径 `/deepai_code/*` 端点 | 推理 / `/models` / `/theos` / 搜索 / `sessions/*` | **完全一致**（新增的 `/connect/*`、`/sponsored/authorize` 在协议面外） |
> | 聊天请求体（`max_completion_tokens` / `store` / `reasoning_effort` 字面量计数） | — | **整组计数不变**（2 / 1 / 9） |
> | `previous_response_id` / `item_reference` | 0 / 0 | **0 / 0** |
> | beacon `v=` | `v=${version$2};up=…;pi=…;focus=…` | **同一逻辑**，`version$2`（`package-Cc0oX7hP.mjs` 的 `version`）现在报 0.3.45 |
> | 机器指纹 `machineId.ts` | — | **未变**（不在 41 个变更模块里） |
> | 凭据文件 `deepai-account.bin` | `{apiKey,username,isPro}` | **只增可选字段** `connect{token,expiresAt}` / `connectUnavailable`，`apiKey` 仍必填、仍明文 JSON |
>
> 这一轮是 **DeepAI Connect**（release notes：把 Linux 服务器链到账号，一条命令接入，
> 断开后 agent 继续在服务器上跑）。4 个新增模块
> `contracts/managedConnection.ts`、`shared/managed/{setup,leasedSession}.ts`、
> `src/deepai/managedHostAccount.ts`；41 个变更模块里 `src/deepai/*` 只占 5 个：
> `api.ts`（登录加 PKCE `code_challenge`/`code_verifier`、exchange 响应可选
> `connect_token`（`dc_…`）、拒答码白名单多出 `email_unverified` / `machine_bound` /
> `network_bound` / `theos_exhausted`，只进 Sentry tag）、`DeepAIAccount.ts`（`host`
> 账号走 `credentialAccountId` = `host-account:<id>`；`/connect/*` 改用
> `Authorization: Bearer` 而非 `Api-Key`，401/403 `device_revoked` 触发重新登录；
> host 账号时 `/get_usage_summary` 跳过）、`localTransport.ts`（PKCE 生成）、
> `DeepAIOptionalServices.ts`（赞助卡片 `/sponsored/authorize`，仅 `mode==="desktop"`）、
> `DeepAIPiConnection.ts`（`models.json` 写入前做幂等比对 + `EPERM/EBUSY/EACCES` 重试、
> `settings.json` 损坏时备份 + `catchTags` 修未捕获超时）。`managedHostAccount.ts` 的
> `dch_` 短期令牌（≤900 s）**只在内存里**封装成 `apiKey`+`host{accountId,expiresAt}`，不落盘。
>
> → 结论：`deepai.AppVersion` 跟到 **0.3.45**，车道仍发 `7`，协议逻辑、请求头、
> 请求体与指纹全部不改；网关的凭据导入用 `encoding/json` 解码，多出的可选字段自动忽略。
>
> **2026-11-22 复核到 0.3.44（2026-11-21T22:31Z 发布）：wire protocol 仍零变更，只跟心跳版本号。**
> 官方 `latest.yml` 从 0.3.43 跳到 **0.3.44**（`releaseDate` 2026-11-21T22:31:45.367Z，
> 比上一轮 0.3.43 复核晚约 28 小时）；x64 `sha512` = `haSxCvh0…`（490,345,232 B）、
> arm64 `sha512` = `ZGe5HxI2…`（470,274,560 B），下载包 sha512 与 `latest.yml` 逐字节一致。
> `app.asar` 的 `package.json` 为 0.3.44（`t3codeCommitHash: e8800767e0c4`）；
> 复核前本机是 0.3.43.0，复核后用官方 NSIS 安装包静默升级到 **0.3.44.0**。
>
> `server.asar` → `apps/server/dist/binCli-B9W8M09_.mjs`（14,870,582 B，0.3.43 为
> `binCli-Cr9pebKe.mjs` 14,868,756 B），全量 diff 只有 **13 hunk / +65 / −22**；
> 按 `//#region` 归属到 **1751 个源模块 → 9 个变、1742 个字节级不变**。
>
> | 复核项 | 0.3.43 | 0.3.44 |
> | --- | --- | --- |
> | `DEEPAI_LANE_HEADERS["X-DeepAI-Code-Theos"]` | `"7"` | **`"7"`（未抬到 8）** |
> | `/deepai_code/*` 端点集合 | 推理 / 目录 / 配额 / 签到 / 搜索 / `sessions/*` | **完全一致** |
> | `X-*` 头字面量集合（binCli 内 14 个） | — | **集合零差异** |
> | 聊天请求体 / beacon 形态 | — | **未变**（`v=${version$2}`，`version$2` 现在报 0.3.44） |
> | `previous_response_id` / `item_reference` | 0 / 0 | **0 / 0** |
> | 机器指纹 `machineId.ts`（含 Linux `parseLinuxMachineId`） | — | **算法与校验逐字未变**（只给 `execFile` 加了启动失败上报） |
> | 内置 pi 运行时 | `pi-ai 1.3.0` | **1.3.0，`dist/api/openai-completions.js` sha256 一致（`709e0a92…`）** |
>
> `src/deepai/*` 里只有 3 个模块动，全在协议面外：
> `machineId.ts` 给 `run()` 包了 `try/catch`，`execFile` 抛同步错时首次上报
> Sentry（`operation: deepai.machine_id`，带 `source` / `code` 标签）并回落空串，
> `detect()` 分支与指纹算法未动；`api.ts` 把错误码归到 Sentry 的 `error_codes`
> 标签（`diagnosticErrorCodes()`，只进 Sentry，不上行），并把 `createRequire` 改成
> `NodeModule.createRequire`；`DeepAIAccount.ts` 把 `/models` 的 5 s 超时提到 **30 s**
> （对应 release notes「on slow connections」），并给目录写 secret store 失败加上报
> （`deepai.models_save`，`code` / `syscall` 标签）与 `savedCatalogText` 回滚。
> 另 6 个变更区域在协议面之外：environment id 落盘在 `EISDIR/ENOTSUP` 时回落
> `writeFileString(flag: "wx")`、`failureClasses()` 加环检测（`seen` 集合 ≤24）、
> pi `managed-refresh` 错误标签加 `code`/`syscall`、`catchTag` → `catchTags` 修
> `PiRpcTimeoutError` 未捕获、Sentry debugId 与依赖 chunk 重命名。
> 【源码级 2026-11-22】
>
> → 结论：`deepai.AppVersion` 跟到 **0.3.44**，车道仍发 `7`，协议逻辑、请求头、
> 请求体与指纹全部不改。
>
> **2026-11-21 复核到 0.3.43（2026-11-20T18:52Z 发布）：wire protocol 仍零变更，只跟心跳版本号。**
> 官方 `latest.yml` 从 0.3.42 跳到 **0.3.43**（`releaseDate` 2026-11-20T18:52:38.351Z，
> 比 11-20 上一轮复核晚约 19 小时，所以那次「没更新」的结论当时是对的）；
> x64 `sha512` = `BTu5a5c3…`（490,140,336 B）、arm64 `sha512` = `Ss/jMa5S…`（470,082,840 B），
> 下载包 sha512 与 `latest.yml` 逐字节一致。复核时本机仍是 0.3.42.0，白盒以此为基础；
> 复核完成后已用官方 NSIS 安装包静默升级到 **0.3.43.0**（`/S`，安装目录文件全量替换，
> 无 0.3.42 残留），随后清理了安装包、解包产物与旧版解包证据。
>
> `server.asar` → `apps/server/dist/binCli-Cr9pebKe.mjs`（14,868,756 B，0.3.42 为
> `binCli-zM20e9Xy.mjs` 14,847,501 B），全量 diff **410 hunk / +6430 / −5896**；
> 按 `//#region` 归属到 1752 个源模块 → **141 个变、1601 个字节级不变**。
>
> | 复核项 | 0.3.42 | 0.3.43 |
> | --- | --- | --- |
> | `DEEPAI_LANE_HEADERS["X-DeepAI-Code-Theos"]` | `"7"` | **`"7"`（未抬到 8）** |
> | `/deepai_code/*` 端点集合 | 推理 / 目录 / 配额 / 签到 / 搜索 / `sessions/*` | **完全一致** |
> | `X-*` 请求头全集 | 47 个 | **集合零差异** |
> | 聊天请求体 / beacon 形态 | 未变 | **未变**（`v=${version$2}`，`version$2` 现在报 0.3.43） |
> | `previous_response_id` / `item_reference` | 0 / 0 | **0 / 0** |
> | 机器指纹 `machineId.ts` | — | **字节级相同** |
> | 内置 pi 运行时 | `pi-ai 1.3.0` | **1.3.0，`dist/api/openai-completions.js` sha256 一致** |
>
> `src/deepai/*` 51 个模块里只有 8 个动：4 个是压缩器重命名（`layer$137→$136` 之类），
> 有内容的 3 个加 1 个纯注释：`api.ts` 新增 ToS 声明注释（援引 ToS 第 4 条，明写
> 不允许把车道头与签到复制进其它客户端）+ `deepAIFailureCode()`；`DeepAIAccount.ts`
> 把模型目录缓存进 secret store（`deepai-model-catalog`，按 accountId 校验）、
> `/models` 前显式 `await deepAIMachineId()`、目录与 `/theos` 失败首次上报 Sentry；
> `localTransport.ts` / `modelTransportPolicy.ts` 给本地回环错误体加 `code`
> （`watchdog_idle` / `watchdog_total`）。其余 133 个变更模块是 orchestration / ACP
> provider / PR / source control / 终端 / Sentry 上报，对应 release notes
> 「Fixed connecting to DeepAI cloud workspaces and remote servers」。
> 【源码级 2026-11-21】
>
> → 结论：`deepai.AppVersion` 跟到 **0.3.43**，车道仍发 `7`，协议逻辑与请求体不改。
>
> **2026-11-20 二次复核：客户端没有更新（`latest.yml` 仍是 0.3.42）。**
> 更新源 `https://downloads.deepai.org/deepai-code/releases/latest.yml`（取自本机
> `resources/app-update.yml`，`provider: generic`）的 `version` = **0.3.42**、
> `releaseDate` = 2026-11-19T07:44:40.553Z、x64 `sha512` = `C9vGjoOQ…`（489,954,768 B）、
> arm64 `sha512` = `hry2CPlP…`（469,900,760 B），与同日上一轮复核逐字节一致；
> 本机 `DeepAI Code.exe` 的 `ProductVersion` 仍是 **0.3.42.0**。
> → 车道通知 `7` / 心跳 `v=0.3.42` / `AppVersion` 全部维持原值，**无需改动**。
> 【实测 2026-11-20】
>
> **2026-11-20 复核到 0.3.42（2026-11-19T07:44Z 发布）：wire protocol 零变更，只有心跳版本号要跟。**
> 官方 `latest.yml` 从 0.3.41 跳到 **0.3.42**；下载包 sha512 与 `latest.yml` 逐字节一致
> （`C9vGjoOQ…`，489,954,768 B），`app.asar` 的 `package.json` 与 exe 的 `ProductVersion`
> 都是 0.3.42。解包 `server.asar` → `apps/server/dist/binCli-zM20e9Xy.mjs`（14.85 MB）
> 与 0.3.41 的 `binCli-DAkBc9bP.mjs` 全量 diff：**312 个 hunk / 733 增 / 483 删**，
> 按 `//#region` 归类后**没有一处落在 `src/deepai/*.ts` 协议模块上**
> （`api.ts` / `DeepAIAccount.ts` / `machineId.ts` / `apiOrigin.ts` / `localTransport.ts` /
> `modelTransportPolicy.ts` / `modelRates.ts` / `historySnapshot.ts` / `DeepAIFindService.ts`
> / `DeepAIWebSearch.ts` 均 **0 hunk**）。
>
> | 复核项 | 0.3.41 | 0.3.42 |
> | --- | --- | --- |
> | `DEEPAI_LANE_HEADERS["X-DeepAI-Code-Theos"]` | `"7"` | **`"7"`（未抬到 8）** |
> | `/deepai_code/*` 端点集合 | 推理 / 目录 / 配额 / 签到 / 搜索 / `sessions/*` | **完全一致** |
> | `previous_response_id` / `item_reference` | 0 / 0 | **0 / 0**（客户端仍从不链式续接） |
> | 内置 pi 运行时 | `@earendil-works/pi-ai 1.3.0` | **1.3.0，`openai-completions.js` 字节级一致** |
> | beacon `v=` | 取打包的 `version$2` | 同一逻辑，现在报 **0.3.42** |
>
> 312 个 hunk 全在协议面之外（与 release notes 对得上）：`Orchestrator.ts` 260 个
> （Full access 工具调用不再中断、subagent 可跨模型委派、`editedByAgent` 来源标记）、
> `provider-pi`（pi 进程退出码 143 / `0x40010004` 不再报 crash、审批摘要文案）、
> 日志目录 `chmod`、pi `models.json` 的 `apiKey` 改写成 `"$T3_DEEPAI_TOKEN"` 占位符
> （客户端内部，不发往上游）、自更新 / CLI 下载能力开关、Git Bash 命令按绝对路径解析、
> 本地 HTTP 的 Origin 白名单与免追踪路径。另新增 `EXPECTED_DEEPAI_REFUSAL` 正则
> （`theos_exhausted` / `rate_limit_exceeded` / `lane_version_unsupported` 等）
> 把这些**预期的上游拒绝**从 Sentry 上报里去掉 —— 佐证 `lane_version_unsupported`
> 仍是上游对旧车道的标准拒绝码。【源码级 2026-11-20】
>
> → 结论：网关只要把 `deepai.AppVersion` 跟到 **0.3.42**（心跳自报），车道仍发 `7`，
> 协议逻辑和请求体都不用改。
>
> **2026-11-19 复核：客户端没更新（`latest.yml` 仍是 0.3.41），但上游把车道门槛放宽了。**
> 同一账号实测（单次/格）：`/models` 与 `/theos` 的车道 **2 / 4 / 5 / 6 / 7 全部 200**，
> 8 仍 426；`/chat/completions` 的 5 / 6 / 7 都是 200。`/theos` 无论请求发几都回
> `lane_version: 7`（服务端当前车道，不是回显）；`/models` 不带 `Api-Key` 仍 401；
> 车道 5 / 6 / 7 拿到的目录**完全一致**（27 个模型零差异，`glyph-cluster` 256k、
> 其余 320k）。→ 网关跟发 `7` 仍正确，但「旧车道一律 426」的结论已过期，
> 且探测再也发现不了「上游抬到 8」（靠 `/theos` 的 lane_version 观测）。【实测 2026-11-19】
>
> **2026-11-18 复核到 0.3.41（车道 7，2026-11-18T04:27Z 发布）。**
> 官方 `latest.yml` 从 0.3.37 跳到 0.3.41（本机当时仍是 0.3.37，复核后已升级到 0.3.41）。解包
> 0.3.41 的 `server.asar` 与 0.3.37 全量比对：**落在推理协议面上的只有车道
> 6 → 7**（`DEEPAI_LANE_HEADERS["X-DeepAI-Code-Theos"] = "7"`）。端点集合、5 个
> `X-DeepAI-Code-*` 头、实例号粒度、机器指纹、签到 / beacon 形态、聊天请求体字段、
> `/models` 解码全部未变（pi 运行时仍 1.3.0）。其余差异都在协议面之外：
> 登录失败诊断 / 错误页（新增 `src/deepai/signInDiagnostic.ts`）、Sentry 用户上下文、
> 历史备份 20 KB 截断与新增 `sessions/save_records` 增量快照、pi stderr 诊断
> （`deepai-diagnostics.mjs`）、长会话压缩预算、Git Bash 探测（`T3CODE_GIT_CYGPATH`）。
> 【源码级 + 实测】
>
> 车道门槛（2026-11-18 实测）：`/models` 车道 7 → 200、6 / 8 → 426；
> `/theos` 车道 7 → 200（`lane_version: 7`）、6 / 8 → 426；
> `/chat/completions` 车道 7 → 200、6 → 426。**这一次旧车道也被彻底关掉**
> （0.3.37 时代 `/models` 对 5 / 6 都宽容，现在 6 及以下一律 426），所以网关
> 必须发 `7` 才能工作；探测仍从 7 开始向上猜、再下降到 2。
>
> **2026-11-15 复核到 0.3.37（车道 6，2026-11-14T08:08Z 发布）。**
> 当时解包 0.3.37 的 `server.asar` 做全量 diff：37.5 万行里只有 27 个 hunk，
> **落在推理协议面上的只有车道 5 → 6**
> （`DEEPAI_LANE_HEADERS["X-DeepAI-Code-Theos"] = "6"`）。其余差异是长会话压缩、
> 工具失败去重 / 提示、Codex 审批、SQLite 索引，以及 `thinkingLevelMap` 给
> `deepai-cyber` / `muse-ember` 加了 `max` / `xhigh`（只影响桌面端下拉，不是 wire protocol）。
> 车道 6 的目录把 27 个模型的 `contextWindow` 统一收敛到 320,000（车道 5 是
> 各模型的真实上限 1M / 991k / …）；2026-11-18 的车道 7 目录里 `glyph-cluster`
> 单独回到 256,000，其余仍是 320,000。【源码级 + 实测】
>
> **2026-11-14 复核：客户端仍是 0.3.36（`latest.yml` 未动，sha512 与 11-13 一致），
> 但上游服务端变了两处，两处都不在客户端代码里。**
> 1. **`/models` 开始强制鉴权**：不带 `Api-Key` 一律 401
>    `{"code":"auth_required","message":"Sign in to DeepAI to use DeepAI Code."}`；
>    带任意账号的 Key（车道 5 + 机器指纹头）即 200。【实测 2026-11-14】
>    这作废了 11-13 的「带不带 Key 返回同一份目录」结论 —— 网关原先的免凭据
>    目录刷新 / 车道探测从此必然 401。
> 2. **模型目录从 21 涨到 27**（11 免费 / 16 付费，无下线）：新增 `muse-ember`（免费）、
>    `kimi-k3.1-pro`、`gpt-6.1-terra`、`gemini-4-hydrogen`、`gemini-4-carbon`、
>    `claude-sonnet-5-5`；`default` 仍是 `glm-5.3-flash`。【实测 2026-11-14】
>
> 车道未变：`/theos` 车道 5 → 200（`lane_version: 5`），车道 4 / 6 → 426
> `lane_version_unsupported`，与 0.3.36 一致。
>
> **2026-11-13 复核到 0.3.36**（本机已装 0.3.36，官方更新源 `latest.yml` 同日 05:42Z 发布）。
> 0.3.20 → 0.3.30 → 0.3.32 → 0.3.35 → 0.3.36 五轮白盒比对：**唯一一处协议面变更是车道
> 4 → 5**（`DEEPAI_LANE_HEADERS["X-DeepAI-Code-Theos"] = "5"`，`/theos` 也回
> `lane_version: 5`）。请求头集合、实例号粒度（每进程一次）、
> `sha256(小写原始 UUID)` 机器指纹、签到 / beacon 形态、端点集合、聊天请求体字段、
> 模型目录解码全部未变（pi 运行时仍 1.3.0，MCP 工具集仍 25 个）。
> 0.3.36 的其它差异都不在推理协议面上：`/models` 改成带 `Api-Key`（目录不随账号
> 变化，实测带不带 Key 返回同一份 21 个模型）、聊天前强制 `ensureCheckedIn`、
> 登录换 token 加了重试 / 证书错误文案、新增托管主机控制面
> `/deepai_code/connect/*`（设备注册 / 远程主机，见 §2 末尾）。
>
> **2026-11-13 重测 §3.1 的分流判据：UA 分流不再成立。** 同一账号、同一请求体，
> `node` / `curl` / Chrome 156 三种 UA 的响应形状完全一致（`model` 都回显
> `zai/<slug>`、`id` 都是 `gen-<32 hex>`、都没有 `provider` / `service_tier` /
> `native_finish_reason` / `cost_details` / `market_cost`）。旧的
> 「`provider` 缺失 = 替身」「`gen_` 前缀 = 替身」判据**全部失效**，详见 §3.1。
>
> **2026-11-11 复核到 0.3.35**（官方更新源 `latest.yml` 同日 03:34Z 发布）。
> 0.3.20 → 0.3.30 → 0.3.32 → 0.3.35 四轮白盒比对结论：**wire protocol 一字未变** ——
> 端点集合、5 个 `X-DeepAI-Code-*` 头（车道仍 `4`）、实例号粒度、
> `sha256(小写原始 UUID)` 机器指纹、签到 / beacon 形态全部一致。
> 0.3.35 的 `src/deepai/*` 变更只有三处，且都不在 Windows 协议面上：
> Linux 用 `/etc/machine-id` 取机器指纹（对应 releaseNotes 「修 Linux 免费每日
> Theos 不发放」）、Linux 走 `fetchDeepAI` 的 undici 代理传输、
> pi 侧的图片 / 文本数组处理（pi 运行时两版同为 1.3.0）。
> 只有 beacon 里的 `v=` 需要跟着版本走。0.3.17（车道 2）已不再被上游接受：
> 所有 `/deepai_code` 端点返回 `426 lane_version_unsupported`。
> 上游随时可能变，字段以代码为准。
>
> ⚠ 下载页与更新源会不同步：判断“最新客户端”看 `latest.yml`，不要看下载页
> （2026-11-10 那次下载页 302 还指着 0.3.30，而更新源已是 0.3.32）。
>
> 2026-11-09 用 0.3.20 的 `server.asar` 做了白盒复核（请求头 / 机器指纹 /
> 签到 / 响应判据），并重测了 UA 分流：**推理响应已改成 OpenRouter 形状**，
> 「`provider` 出现 = 替身」的旧判据失效 —— 见 §3.1。
>
> **2026-11-10 再次重测：形状又变了，替身分支不再发 `provider` 字段。**
> §3.1 已按当天实测整体重写；旧判据（`provider == "DeepAI"`、
> `service_tier == "default"`、`reasoning_details[0].format == "openrouter-stealth-v1"`）
> **全部失效**，拿它们看号会得出相反结论。


## 0. 证据分级

本文每条结论都带标记，**先看标记再看内容**：

| 标记 | 含义 | 怎么复核 |
| --- | --- | --- |
| **【源码级】** | 白盒确认：读的是 0.3.41 / 0.3.42 / 0.3.43 / 0.3.44 / 0.3.45 / 0.3.47 / 0.3.48 / 0.3.50 / 0.3.52 客户端 `app.asar` / `server.asar`（`src/deepai/*.ts`，打包进 `dist/binCli-*.mjs`） | 解包 asar 后对着代码看，可 100% 复现 |
| **【实测】** | 线上真打过，附日期与样本量 | 按文中命令复跑；样本量小的结论会写明 |
| **【推断】** | 由前两类推广而来，**尚未验证** | 照着改代码前先补一次实测 |

没有标记的段落是背景说明（端点清单、字段名），以代码为准。
判据类结论（“看到 X 就说明 Y”）尤其要注意标记 —— 上游改响应形状时，
旧的【实测】会过期（§3.1 就是例子）。

---

## 1. 进程与数据目录【源码级 0.3.52】

| 项 | 值 |
| --- | --- |
| 应用形态 | Electron 壳（`app.asar`）+ 独立 server（`server.asar`，约 200 MB） |
| 数据目录 | `T3CODE_HOME` 或 `~/.deepai-code`；状态目录 `<base>/userdata` |
| 凭据文件 | `<stateDir>/secrets/deepai-account.bin` |
| 凭据内容 | `{"apiKey":"…","username":"…","isPro":false}`，**明文 JSON**，权限 0600 |
| API Key 形态 | UUID（`8-4-4-4-12`） |

自动探测顺序见 `internal/deepai/helpers.go` 的 `DesktopSecretDirs`。

## 2. 上游端点【源码级 0.3.52】

基础地址 `https://api.deepai.org`（可用 `DEEPAI_API_ORIGIN` 覆盖）。

| 方法 | 路径 | 用途 |
| --- | --- | --- |
| POST | `/deepai_code/chat/completions` | 推理（OpenAI chat 兼容） |
| POST | `/deepai_code/responses` | 推理（仅 `api=openai-responses` 的模型） |
| GET | `/deepai_code/models` | 模型目录。**2026-11-14 起必须带 `Api-Key`**：不带一律 401 `auth_required`；带任意账号的 Key 即 200（目录不随账号变化）。同时是车道探测路径（§2.2） |
| GET | `/deepai_code/theos` | 配额 / 余额 + **签到挑战** |
| POST | `/deepai_code/web_search` | 联网搜索 |
| POST | `/deepai_code/find_service` | 服务发现 |
| GET | `/deepai_code/sessions/list` | 会话列表 |
| GET | `/deepai_code/sessions/get?uuid=…` | 会话详情 |
| POST | `/deepai_code/sessions/delete` | 删除会话 |
| POST | `/deepai_code/sessions/save` | 会话 / 偏好上传（0.3.20 新增，云端同步） |
| POST | `/deepai_code/sessions/save_records` | 历史增量快照（0.3.41 新增；元数据 + 追加记录，超出 20,000 条 / 32 MiB / 64 KiB 元数据时回落到 `sessions/save`） |
| POST | `/deepai_code/session_turn` | 会话轮次上报（202/204 视为成功） |
| POST | `/deepai_code/review_tool` | 桌面端 auto 模式的动作审查（0.3.35 新增；15s 超时、失败降级为人工确认。网关不实现也不影响推理） |
| GET | `/deepai_code/desktop_auth/?state=…&port=…[&code_challenge=…&code_challenge_method=S256]` | 浏览器登录起点（0.3.45 起带 PKCE，两参可选） |
| POST | `/deepai_code/desktop_auth/exchange/` | 用 code 换 Key；`{"code":…}`（旧）或 `{"code":…,"code_verifier":…}`（0.3.45） |
| GET | `/get_usage_summary` | 订阅与用量（根路径，不在 `/deepai_code` 下） |
| POST | `/speech_to_text` | 语音转写（表单字段 `voiceRecording`） |
| POST | `/chat_attachments/upload` | 附件上传（需车道头） |
| GET | `/chat_attachments/get?uuid=…` | 附件元信息 / 下载地址 |
| GET | `/gravity-display-proxy` | 赞助位渲染代理（根路径，`User-Agent: DeepAI-Code`） |
| GET | `/gravity-imp` | 赞助曝光上报（根路径） |

### 2.1 托管主机控制面（0.3.36 新增，网关不实现）

0.3.36 在 `src/managed/*` 与 `packages/shared/src/managed/*` 里带了一整套
「把一台机器注册成受管主机」的能力，入口是 `/deepai_code/connect/*`。
**它与推理无关，网关刻意不实现**；列在这里是为了下次复扫时不用重新拆包。

| 方法 | 路径 | 用途 |
| --- | --- | --- |
| POST | `/deepai_code/connect/enroll/` | 设备注册（body 带 `label`、`kind` 与公钥 `signing_key` / `exchange_key`） |
| POST | `/deepai_code/connect/poll/` | 轮询注册结果（`enrollment_id` + `device_secret`） |
| GET | `/deepai_code/connect/devices/` | 已注册设备列表 |
| GET | `/deepai_code/connect/rooms/` | 可接入的房间（上行叫 `incoming`） |
| GET | `/deepai_code/connect/grant/` | 授权状态（上行叫 `grantStatus`） |
| — | `https://deepai.org/deepai_code/connect/approve/` | 人工确认页（`user_code` + `verification_uri`） |

协议要点（源码级）：

- 公共头只有 `Content-Type: application/json` 与 `X-DeepAI-Protocol: 1`，
  `redirect: error`，超时 30s，响应体上限 256 KiB；
- 设备身份是**两对非对称密钥**：Ed25519（签名）+ X25519（交换），
  私钥 PEM 存本地（文件权限 0600，可选平台安全存储加密），公钥以 base64 发给上游；
- `enroll` 不带签名；拿到 `device_secret` 后的每个请求都带一份 device proof：

  ```text
  message = "deepai-code-control-v1" \n deviceId \n generation \n METHOD \n target \n timestamp \n nonce \n sha256(body)hex
  ```

  以 Ed25519 签名（base64）放进 `X-DeepAI-Signature`，同时带
  `X-DeepAI-Device`（deviceId）、`X-DeepAI-Time`（秒）、`X-DeepAI-Nonce`
  （24 字节 base64url）；`target` 是含 query 的以 `/` 开头的路径；
- `enroll` 响应校验很死：`verification_uri` 必须恰好是
  `https://deepai.org/deepai_code/connect/approve/`、`expires_in` ∈ [1,600]、`interval` 恒 5；
- 错误一律归一成 `ControlError{status, code, retryable, retryAfterMs}`：
  408/429/5xx 可重试，401 → “设备授权过期或被撤销”，`Retry-After` 夹到 300s。

**不实现的原因**：

1. 它服务的是桌面端「远程主机 / 团队共享设备」功能，最终能力是 TLS 中继隧道
   （`managed/{gateway,certificate,tls,host}.ts`），不经过推理端点；
2. 要可用就得在网关里长期保管一对设备私钥并模拟桌面端的受管主机生命周期，
   多一份高价值凭据与攻击面，却对 OpenAI / Anthropic 兼容层零收益；
3. 号池、车道、签到、推理链路都不依赖它 —— 上游没有因为它改变任何既有端点。

将来真要复刻时，需要的不是改推理客户端，而是独立模块：设备身份存储 +
签名器 + enroll/poll 状态机（本节的 message 拼装规则可直接照抄）。

### 2.2 目录与车道探测：两件事共用同一条被鉴权的路径【实测 2026-11-14】

网关有两处「不消耗 Theos 的探活」：拉模型目录（`FetchModels`）与探测车道
（`DetectLane` → `RefreshLane`），两者都打 `GET /deepai_code/models`。
这条路径**曾经免凭据**（只看车道头 + 机器指纹），2026-11-14 起要求 `Api-Key`：

| 请求 | 结果 |
| --- | --- |
| `GET /models`，仅车道头 + 机器指纹 | 401 `{"code":"auth_required","message":"Sign in to DeepAI to use DeepAI Code."}` |
| `GET /models` + 任意账号 `Api-Key` | 200，28 个模型（2026-11-24 起；此前 27 个），`default: glm-5.3-flash` |

因此：

- 目录刷新与车道探测都借用号池里一个账号的凭据（`Server.probeAccount`：
  优先「就绪 + 带机器指纹」的号，其次任一启用且有 Key 的号）；号池为空时
  刷新目录直接给出可行动的错误，而不是把 401 抛成「Key 失效」；
- 代理预热（`WarmUpstream`）把 **401 当作成功**：DNS/TCP/TLS 与代理 CONNECT
  都已经通了，预热的目的一样达到，只有 5xx / 超时才不算；
- 车道探测失败不再影响正确性：编译期 `LaneVersion=8` 仍是默认值，
  真遇到 426 也会触发一次探测（此时号池里必然有账号）；
- 探测的局限：门槛可能放宽成一大段（2026-11-19：≤7 全通过）也可能收窄成窗口
  （2026-11-25：7 / 8 通过、6 与 9 被拒），`/models` 分不出当前车道，也看不出
  上游是否已抬到 9。上游车道只能从 `/theos` 的
  `lane_version` 观测（`Client.LaneHook` → `Server.UpstreamLane` / `LaneDrift`）。

车道门槛（**2026-11-25 复测：窗口 7 / 8**）：`/theos` 的 7 与 8 → 200（都回
`lane_version: 8`），6 与 9 → 拒绝（`This version of DeepAI Code is no longer supported.`）；
`/models` 同样 7 / 8 → 200、6 / 9 → 拒绝；
`/chat/completions` 实测 5 / 6 / 7 → 200。0.3.41 发布当天（2026-11-18）「只有 7 通过」
的硬门槛只维持了一天。目录本身仍是 27 个（11 免费 / 16 付费），`default` 仍是
`glm-5.3-flash`；**车道 5 / 6 / 7 的目录逐字段一致**（`glyph-cluster` 256,000，
其余 320,000）—— 0.3.37 时代的分车道上下文差异已消失。

**2026-11-20 复核（0.3.42 当天）：目录零变化。** 27 个条目的 `id` / `name` /
`contextWindow` / `maxTokens` / `theosPerRequest` / `input` / `api` 与 11-18 快照
逐字段一致（11 免费 / 16 付费，`default` 仍 `glm-5.3-flash`，`gpt-6-astra` 仍是
唯一的 `api: openai-responses`，纯文本仍是 `deepai-cyber` / `glm-5.3` / `glyph-cluster` /
`solar-mini-4` / `minimax-m3`）；`theosPerSecond` **仍未下发**。字段并集仍是
`id,name,reasoning,input,contextWindow,maxTokens,premier,theosPerRequest,api`，
没有新增字段。

### 2.3 上下文续接：桌面端从不使用 `previous_response_id`【源码级 0.3.52，2026-11-25 复核】

issue #5（“模型失忆”）要回答的第一个问题是「上游/客户端到底支持不支持链式续接」。
把 0.3.41 的 `apps/server/dist/binCli-DAkBc9bP.mjs`（14.8 MB，即 t3code server
真实代码）解出来扫全文：

| 搜的字符串 | 命中 | 含义 |
| --- | ---: | --- |
| `previous_response_id` | **0** | 桌面端从不链式续接 |
| `conversation`（上下文字段） | 0（其余 170 次都是 UI 里的“对话”文案 / 类型声明） | — |
| `/chat/completions` 调用点 | 4 | 均为「完整 `messages` 数组」形态（含 `context.messages.slice(-6)` 这类显式截断） |

（`server.asar` 里能 grep 到的 `previous_response_id` 全部来自内置的 **OpenAI SDK
类型声明**，属于 `api.openai.com` 那条传输，不是 DeepAI 推理链路。）

**2026-11-20 用 0.3.42 复核：结论不变。** `binCli-zM20e9Xy.mjs`（14.85 MB）与
0.3.41 一样是 **0 处 `previous_response_id` / 0 处 `item_reference`**，4 处
`/chat/completions` 调用点未改动（`src/deepai/api.ts` 与 pi 运行时
`openai-completions.js` 均字节级一致）。**2026-11-22 用 0.3.44 再复核：仍 0 / 0**
（`binCli-Cr9pebKe.mjs`，14.87 MB；同两个文件字节级一致）。
→ 客户端新版本没有引入链式续接，
issue #5 的「每轮发完整历史」契约仍成立。

结论：

1. **契约是“每轮发完整历史”**：桌面端自己就是这么干的；网关因此也是无状态代理，
   不会也不应该替调用方保存对话；
2. **上游 `/responses` 的链式续接能力未验证**：唯一走 `/responses` 的模型是
   `gpt-6-astra`，2026-11-19 多次实测都回 429 `rate_limit_exceeded`（单次尝试与
   8s 后重试都一样），所以 `previous_response_id` 在上游究竟是支持、忽略还是报错，
   目前**没有实测证据**；
3. 因此网关的处理是：透传路径原样转发（由上游决定），合成路径（chat 模型）
   直接 400 `unsupported_parameter` —— 静默忽略等于把对话截成一问一答。

## 3. 请求头【源码级 0.3.52】

| 头 | 值 | 作用 |
| --- | --- | --- |
| `Api-Key` | 账号 API Key | **鉴权走这个头，不是 `Authorization`** |
| `X-DeepAI-Code-Theos` | `8` | 计费车道版本（0.3.41–0.3.50 为 `7`，**0.3.52 抬到 `8`**）；门槛是服务端行为，2026-11-19 起 ≤7 全通过、8+ 426，**2026-11-25 变成窗口：7 / 8 通过、6 与 9 被拒**，2026-11-28 / 11-30 复测 **仅 8 通过**，2026-12-02 再测一致（`8` → 401 通过车道闸、无车道头 → 426），**2026-12-04 住宅出口复测又放宽成 ≤8：4 / 5 / 6 / 7 / 8 全 200、9 起 426**，见下方「车道版本门槛」 |
| `X-DeepAI-Code-Proof` | 24–64 位 hex（`resource-monitor --attest` 产出） | **0.3.52 新增**：`/theos` 送签到证明（`{n:nonce,a:sha256(apiKey),m:machine,i:instance,v:version}`），模型调用送请求标签（`{n:上次签到 nonce,b:sha256(body)}`）；helper 不可用时省略。网关 2026-11-27 起按 `DEEPAI_PROOF=off|random|helper` 三档可选实现（默认 off）；2026-11-25 实测上游不校验 |
| `X-DeepAI-Code-Instance` | 16 字节随机数的 hex（每进程一次） | 进程实例标识，随所有 JSON 请求发出 |
| `X-DeepAI-Code-Machine` | `sha256(小写原始机器 UUID)` | 按天发免费额度；**当日额度尚未下发**时缺头 → `403 machine_required`（body 带 `check_in`），额度已发后缺头仍 200【2026-12-04】 |
| `X-Session-Affinity` | 任意会话 id | 会话粘性（body 的 `prompt_cache_key` 同效） |
| `X-DeepAI-Code-Check-In` | 上一次 `/theos` 下发的 32 位 hex nonce | **仅 `/theos`**：签到回传 |
| `X-DeepAI-Code-Beacon` | `v=<版本>;up=<秒>;pi=<0\|1>`（焦点已知时才有 `;focus=<0\|1>`） | **仅 `/theos`**：客户端心跳 |

普通 HTTP 头（很容易忽略，但它是“像不像桌面端”的一部分）：

| 头 | 桌面端（Node fetch）实测值 |
| --- | --- |
| `User-Agent` | `node`（**不是**浏览器 UA） |
| `Accept` / `Accept-Language` | `*/*` / `*` |
| `sec-fetch-mode` | `cors` |
| `sec-ch-ua*` | **不发** |
| `Content-Type` | `application/json`（**无 body 的 GET 也带**；上传/转写走 multipart） |

> 2026-11-09 用 0.3.20 的 `server.asar`（`src/deepai/api.ts`）逐项复核：
> `requestDeepAIJson` 的 header 字面量无条件带 `Content-Type: application/json`，
> 即使 `/models`、`/theos`、`/get_usage_summary` 是 GET；`User-Agent: DeepAI-Code`
> **只**出现在 `/gravity-display-proxy` 一个路径上，`/get_usage_summary` 仍是
> undici 默认的 `node`。心跳 `focus` 由窗口焦点事件决定，未知时整段省略
> （`deepAIBeacon`），所以网关发 `v=…;up=…;pi=…` 即可。
>
> 浏览器 UA + `sec-ch-ua` 只在**网页注册**链路需要（和网页端保持一致）；
> 带到推理请求上等于在 `Api-Key` 接口自报“我不是客户端”。
> 网关的 `deepai.Client.BrowserFingerprint` 就是这条开关：注册 true、推理 false。
>
> 2026-11-11 用 0.3.35 的 `app.asar` / `server.asar` 复核：`DEEPAI_LANE_HEADERS` 仍是
> `{"X-DeepAI-Code-Theos":"4","X-DeepAI-Code-Instance":randomBytes(16).hex}`，
> 另外 3 个头（`-Machine` / `-Check-In` / `-Beacon`）字面量未动；
> `User-Agent: DeepAI-Code` 仍**只**出现在 `/gravity-display-proxy`；
> `/speech_to_text` 仍只发 `api-key`（不带车道 / 机器头）。
>
> **2026-11-13 用 0.3.36 复核：`DEEPAI_LANE_HEADERS` 只改了一个字面量 ——
> `X-DeepAI-Code-Theos: "5"`**（`DEEPAI_LANE_VERSION` 就是从它 `Number()` 出来的）；
> 实例号仍是 `randomBytes(16).hex`（每进程一次），其余 3 个字面量未动，
> 普通头（`Content-Type` / `User-Agent: node` / `Accept` / `sec-fetch-mode`）也未动。
> `/models` 的请求体代码从 `requestDeepAIJson("/models", null, …)` 改成
> 带 `account.apiKey`（2026-11-13 实测：带不带 Key 目录完全一致）。
>
> **2026-11-14 用 0.3.37 复核：`DEEPAI_LANE_HEADERS` 又只改了一个字面量 ——
> `X-DeepAI-Code-Theos: "6"`**；其余 4 个头、实例号（`randomBytes(16).hex`，
> 每进程一次）、普通头、`/theos` 的 check-in / beacon 分支全部未动。
> `deepAIBeacon` 的 `v=` 仍取 `version$2`（0.3.37）；0.3.37 新增的
> `catalogAccountId` 只是账号切换时把目录退回内置快照，不改变请求形状。
>
> **2026-11-18 用 0.3.41 复核：`DEEPAI_LANE_HEADERS` 再次只改了一个字面量 ——
> `X-DeepAI-Code-Theos: "7"`**；其余 4 个头、实例号（`randomBytes(16).hex`，
> 每进程一次）、普通头、`/theos` 的 check-in / beacon 分支全部未动。
> `deepAIBeacon` 的 `v=` 仍取打包的 `version$2`（0.3.41，位于
> `apps/server/dist/package-*.mjs`）；0.3.41 新增的 `sessions/save_records`
> 只用于历史备份，不进入推理链路。
>
> **2026-11-20 用 0.3.42 复核：这一节一行未动。** `DEEPAI_LANE_HEADERS`
> （仍是 `Theos: "7"` / `Instance: randomBytes(16).hex`）、`deepAIBeacon`、
> `mountDeepAIApi` 的普通头与 `/theos` 分支均 **0 hunk**；只有 `v=`
> 背后的 `version$2` 跟着打包版本变成 0.3.42。
>
> **2026-11-24 用 0.3.48 复核：同上（车道块 sha256 不变）。** `DEEPAI_LANE_HEADERS`（`Theos: "7"` + `Instance`）、
> `deepAIBeacon`、`mountDeepAIApi` 的普通头与 `/theos` 分支 **0 hunk**；这一轮 `api.ts` /
> `DeepAIAccount.ts` 的改动同样只在登录指引、恢复提示与 Sentry 归因侧（新增的拒答码
> `theos_insufficient` / `pro_required` / `rate_limit_exceeded` 只进 tag，不上行）。
>
> **2026-11-25 用 0.3.52 复核：本轮首次真正改了头集合** —— `DEEPAI_LANE_HEADERS` 的
> Theos 从 `"7"` 抬到 `"8"`，并新增第 6 个头 `X-DeepAI-Code-Proof`（`src/deepai/laneProof.ts`
> + `resourceTelemetry/ResourceMonitorBinary.ts`）。其余 5 个字面量、实例号粒度、
> `deepAIBeacon`、`checkInHeaders()` 的 check-in / beacon 分支、`machineId.ts` 区域 sha256
> 全部未动；`/theos` 的请求头构造从同步变成异步（要等 helper 的 proof，5s 超时后省略）。
>
> **2026-11-24 用 0.3.50 复核：车道块与 5 个头字面量仍逐字节一致**，`machineId.ts` 区域
> sha256 相同；`api.ts` 的改动是默认 origin 切到 api2、登录 exchange 抽到 `shared/signInExchange`、
> 以及给 10 个模型打开 reasoning 回填，均不改进推面的请求头形态。
>
> **2026-11-22 用 0.3.45 复核：同上，且这一轮 `api.ts` 的改动全在登录 / 上报侧**
> （PKCE、`connect_token`、拒答码白名单），车道头、beacon、`checkInHeaders()` 与
> `/theos` 分支 **0 hunk**；新增的 `/connect/*` 走 `Authorization: Bearer dc_…`，
> 是账号/远程主机管理面，与推理鉴权（`Api-Key`）互不影响。
>
> **2026-11-22 用 0.3.44 复核：同上（0.3.43 当时的复核同样如此）。** `DEEPAI_LANE_HEADERS` 仍逐字未动，
> `deepAIBeacon` 仍 `v=${version$2};up=…;pi=…;focus=…`；`src/deepai/api.ts` 唯一的
> 新增是两段注释 + `deepAIFailureCode()`（错误码归因，不上行）。
>
> ⚠ **0.3.43 新增 ToS 声明注释（0.3.44 / 0.3.45 / 0.3.47 / 0.3.48 / 0.3.50 / 0.3.52 仍在，且 0.3.52 给 `laneProof.ts` 补了同款声明）**（`src/deepai/api.ts`，就在
> `DEEPAI_LANE_HEADERS` 上方）：援引 DeepAI ToS 第 4 条，明写这些头与签到是
> 「DeepAI Code 应用自识别用」，不允许复制进其它客户端。这是**文本声明，不改行为**，
> 但 README 的合规说明已引用它。

要点：

- 车道版本门槛（**2026-11-19 实测矩阵**在最上面一行；旧行保留作对比）：

  | 端点 | lane 1 | 2 | 3 | 4 | 5 | 6 | 7 | **8** | 9 |
  | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
  | `/models`（2026-11-25） | 未测 | 未测 | 未测 | 未测 | 未测 | **拒** | 200 | **200** | **拒** |
  | `/theos`（2026-11-25） | 未测 | 未测 | 未测 | 未测 | 未测 | **拒** | 200（回 `lane_version: 8`） | **200**（回 `lane_version: 8`） | **拒** |
  | `/chat/completions`（2026-11-25） | 未测 | 未测 | 未测 | 未测 | 未测 | 未测 | 未测 | **200** | 未测 |
  | `/models`（2026-11-19） | 未测 | 200 | 未测 | 200 | 200 | 200 | **200** | 426 | 未测 |
  | `/theos`（2026-11-19） | 未测 | 200 | 未测 | 200 | 200 | 200 | **200**（都回 `lane_version: 7`） | 426 |
  | `/chat/completions`（2026-11-19） | 未测 | 未测 | 未测 | 未测 | 200 | 200 | **200** | 未测 |
  | `/models`（0.3.41 当日） | 未测 | 未测 | 未测 | 未测 | 426 | 426 | **200** | 426 |
  | `/theos`（0.3.41 当日） | 未测 | 未测 | 未测 | 未测 | 426 | 426 | **200**（`lane_version: 7`） | 426 |
  | `/chat/completions`（0.3.41 当日） | 未测 | 未测 | 未测 | 未测 | 未测 | 426 | **200** | 未测 |
  | `/models`（0.3.37 当日） | 未测 | 未测 | 未测 | 未测 | 200 | **200** | 426 | — |
  | `/theos`（0.3.37 当日） | 未测 | 未测 | 未测 | 426 | 200 | **200** | 未测 | — |
  | `/chat/completions`（0.3.37 当日） | 未测 | 未测 | 未测 | 未测 | 200 | **200** | 未测 | — |
  | `/models`（0.3.36 当日） | 200 | 200 | 200 | 200 | 200 | 426 | 426 | — |
  | `/theos`（0.3.36 当日） | 未测 | 未测 | 未测 | 200 | **200** | 未测 | 未测 | — |
  | `/chat/completions`（0.3.36 当日） | 未测 | 未测 | 未测 | 200 | **200** | 未测 | 未测 | — |
  | `/models`（2026-11-11 快照） | 200 | 200 | 200 | 200 | 426 | 426 | — | — |
  | `/theos`（2026-11-11 快照） | 200 | 200 | 200 | 200 | 未测 | 426 | — | — |
  | `/chat/completions`（2026-11-11 快照） | 未测 | **426** | **426** | 200 | 未测 | 未测 | — | — |

  → 0.3.41 当天把门槛收紧成**只有 lane 7**（元数据、配额、推理三条路径的 6 与 8
  都是 426 `lane_version_unsupported`），**2026-11-19 放宽成 ≤7 全通过**，
  **2026-11-25（0.3.52 发布当天）又变成窗口形态：7 与 8 通过，6 与 9 被拒**
  （拒绝文案是 `This version of DeepAI Code is no longer supported.`，不是 426 错误码）。
  于是「发旧车道会 426」从来不是可依赖的安全网：旧车道能跑通只说明门槛宽松，
  不说明车道对得上。**网关跟发 `8`**（`deepai.LaneVersion`）；探测序列仍从 8
  开始向上猜、再下降到 2，以免上游先抬车道再发客户端。
  探测的局限：能通过的窗口可能包含多档（2026-11-25 是 7 与 8），`/models`
  既分不出当前车道，也看不出上游已抬到 9 —— 唯一信号是 `/theos` 的
  `lane_version`（`deepai.Client.LaneHook` → `Server.UpstreamLane` / `LaneDrift`）。
- `X-DeepAI-Code-Instance` 只在进程启动时生成一次；网关按「进程 / 出口代理」
  各生成一份即可（`clientFor` 按代理缓存 Client），**不要每请求换值**
  （桌面端也不是每请求换）。
- 机器指纹是**额度分配键**：多个账号共用一个指纹时，只有第一个能拿到当日额度。
  本项目因此给每个账号分配独立 UUID（见 README §6.9）。
- 原始 UUID 来源：Windows `Win32_ComputerSystemProduct.UUID`（失败回退 `MachineGuid`）、
  macOS `IOPlatformUUID`、Linux `/sys/class/dmi/id/product_uuid` 或 `/etc/machine-id`。
- 固件占位 UUID（全 0 / 全 f / `03000200-…`）必须过滤，否则指纹不稳定。

### 3.1 响应形状与「替身分支」判据【最新实测 2026-11-13：UA 分流已消失，旧判据全失效】

**2026-11-13 重测（0.3.36 时代，单账号 3 次）**：同一账号、同一机器指纹、
同一请求体（`glm-5.3-flash`，已签到，非流式），只换 `User-Agent`：

| `user-agent` | 状态 | `model` | `id` | `provider` | `service_tier` | `system_fingerprint` | `native_finish_reason` | `cost_details` / `market_cost` | `reasoning_details[0].format` |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `node` | 200 | `zai/glm-5.3-flash` | `gen-639e7bf2…`（32 hex） | 无 | 无 | `fp_3qkh4qwihw` | 无 | 无 | `stealth-v1` |
| `curl/8.9.1` | 200 | `zai/glm-5.3-flash` | `gen-f3b1884e…` | 无 | 无 | `fp_28knbcfnc3` | 无 | 无 | `stealth-v1` |
| Chrome 156 | 200 | `zai/glm-5.3-flash` | `gen-aa723a81…` | 无 | 无 | `fp_fu6cxxk30b` | 无 | 无 | `stealth-v1` |

结论（三条样本 + 一次 `tool_choice` 强制工具调用）：

1. **UA 已不再分流**：三种 UA 的响应形状、模型回显、延迟同一量级，不再有
   “带 Chrome UA 会被换模型”的现象。网关仍发 `user-agent: node`（无害且更贴近
   桌面端），但不要再把“UA 不对”当成号池故障原因。
2. **`provider` / `service_tier` / `native_finish_reason` / `cost_details` /
   `market_cost` 现在全部不出现**；`id` 统一是 `gen-<32 hex>`、`model` 统一回显
   `zai/<请求的 id>`（注意 slug 前缀从 `z-ai/` 变成了 `zai/`）。
   → 「`provider` 缺失 = 替身」「`gen_` 前缀 = 替身」「cost=0 = 替身」
   这三条旧判据**全部失效**（当前真实请求也长这样）。
3. `reasoning_details` 的形状：普通文本回复是 `{type:"reasoning.encrypted",
   data:"gwst1.…", format:"stealth-v1"}`；强制工具调用时是
   `{type:"reasoning.text", text:"…", format:"unknown"}`。工具调用本身仍是
   标准 OpenAI 形状（`tool_calls` + `finish_reason: tool_calls`）。
4. 所以**现在没有任何可靠的“响应形状”判据能区分真模型与替身**。判断一个号
   是否对齐，只能看准入条件：签到是否完成、是否被 426/403 拒绝，以及模型是否
   明显答非所问（见 `docs/model-fingerprint-2026-11-10.md` 的指纹方法）。

> 下面 2026-11-10 的记录保留作历史：它解释了为什么旧判据长那样，
> 也说明了每次上游改路由实现，判据就得整段重测。

**2026-11-10 重测（0.3.32 时代的线上行为，单账号 3 次）**：分流仍按 UA，
但替身分支**不再发 `provider`**，`model` 也不再回显请求的 slug。
同一账号、同一机器指纹、同一请求体（`glm-5.3-flash`，已签到）只换 UA：

| `user-agent` | 状态 | 耗时 | 响应指纹 | 分支 |
| --- | --- | --- | --- | --- |
| `node` | 200 | 5.5s | `id: gen-<epoch>-<rand>`、`model: z-ai/glm-5.3-flash`、`provider: Wafer` | **真模型** |
| `Go-http-client/1.1` | 200 | 6.6s | `id: gen_<ULID>`、`model: reflection/beam`、无 `provider` | 替身 |
| `Mozilla/…Chrome/156…` | 200 | 8.5s | 同 `Go-http-client` | 替身 |

两条分支的完整响应形状（同一次会话抓的，可直接对着 diff）：

| 字段 | 真分支（`node`） | 替身分支 |
| --- | --- | --- |
| `id` | `gen-1794289503-lKqhAJp…`（连字符 + epoch） | `gen_01M71ZSSD8EMJ6H…`（下划线 + ULID） |
| `model` | 回显请求的 slug：`z-ai/glm-5.3-flash` | **`reflection/beam`**（换了 slug，不看请求） |
| `provider` | `Wafer` / `InferenceNet` / `Reka` / … | **字段缺失** |
| `service_tier` | `null`（字段在） | **字段缺失** |
| `system_fingerprint` | `null` | **`fp_i144zcu3ag`** |
| `native_finish_reason` | 有（`stop` / `max_output_tokens`） | **没有** |
| `reasoning_details[0].format` | `reasoning.text` 等真实格式 | **`unknown`** |
| `usage.cost_details.upstream_inference_cost` | >0（实测 `3.29e-05`） | `null`（prompt / completion 成本都 `0`） |
| `usage.market_cost` | 字段缺失 | **`0`** |
| 顶层 `generationId` | 字段缺失 | **有**（与 `id` 同值） |

真 / 替身的判据（按可靠度排序，**2026-11-10 历史版，已于 11-13 失效**）：

1. **`provider` 字段缺失 → 替身**；有值（`Wafer` / `InferenceNet` / `Reka` /
   `BaseTen` / `CoreWeave` / `Makora` / `Modal` / `Morph` / `Inceptron` /
   `OpenInference` …）→ 真模型。**不再有 `provider == "DeepAI"` 这种值**。
2. **`model` 不回显请求 slug → 替身**（真分支回 `z-ai/<请求的 id>`，替身回
   `reflection/beam`）。这条最容易肉眼判断，也最抗上游微调。
3. `usage.cost_details.upstream_inference_cost`：>0 = 真，`null`/`0` = 替身
   （stealth 路由不计费）。
4. `id` 前缀：`gen-` = 真，`gen_` = 替身；`usage.market_cost` 出现 = 替身。
5. `reasoning_details[0].format`：`"openrouter-stealth-v1"` 是**旧**标记，
   现在是 `"unknown"` —— 只能当弱证据（真分支某些后端也会给 `unknown`）。
6. `system_fingerprint` **完全不能当判据**：真分支只有 vLLM 系后端才给，
   替身现在反而恒给 `fp_…`；`service_tier` 同样不再可用（替身直接省略）。

其它要点（**2026-11-10 历史记录，不再适用于 11-13 之后的线上行为**）：

- 判定开关当时是 **UA**，与 `Accept` / `Accept-Language` / `sec-fetch-mode` 无关
  （当时实测 `node` + `application/json` 仍在真分支）；
- 替身分支明显更慢（单样本 5.5s vs 6.6s / 8.5s），但样本量太小，只当参考；
- 替身分支当时更容易被 `finish_reason=length` 截断（reasoning 吃 token 却不计 content）；
- 当时推论是“推理必须发 `user-agent: node`”；**2026-11-13 复测三种 UA 已无差异**，
  网关继续发 `node` 只是保持与桌面端一致，不再是“必须”。

**网关链路实测（2026-11-09，旧判据）**：本地起网关（14 个账号、
每号独立机器指纹），用 `glm-5.3-flash` 非流式打 12 次：`200 × 12`，
`provider` 在 `Wafer` / `InferenceNet` / `Reka` / `BaseTen` / `CoreWeave` /
`Makora` / `Modal` / `Morph` 之间轮换，单次 1.5–4.7s；日志里 14 个账号各命中一次
（轮询公平）。现在只剩“轮询公平”这半条结论仍然可用。

## 4. 错误语义【实测 2026-11-07 ~ 11-08】

| 状态 | body | 含义 | 网关处理 |
| --- | --- | --- | --- |
| 409 | `{"error":{"code":"session_busy"}}` + `Retry-After` | 容量拒绝 | 按 `Retry-After` 等待后**换号重试** |
| 401 | — | 鉴权失败 | 记失败、换号 |
| 401 + `not_available` | `DeepAI is not available with a VPN. Disconnect and try your request again.` | **账号被上游判定为 VPN 来源**（2026-12-02 实测：同出口读 `/models` 仍 200，`/theos` 与推理 401，**免费模型同样被拦**，见 §4.3） | 账号级、不会自愈：换出口 / 换 Key / 加头均无效，只能在干净出口重新登录换号；响应头无 `Retry-After`，别指望退避 |
| 403 + `email_unverified` | — | 邮箱未验证 | 视为鉴权失败 |
| 403 + `social_login_required` | — | 账号只能用 Google/Apple 登录（0.3.19 阶段性策略，**11-09 已解除**，见 §4.1） | **策略终态**：标记 blocked、换号不再打它 |
| 403 + `check_in_refused` | `DeepAI Code has restarted its check-in too many times today. Try again tomorrow.` | **签到当日次数用尽** | 不改账号状态（推理仍可用，但落在替身分支）；今天不要再重启签到 |
| 403 + `network_bound` | `Today's free Theos for your network have all been claimed. More become available at <RFC3339>` | **网络级**免费额度已领完 | 按 message 里的时间等 `refresh_at`；换号通常无效（同出口 IP） |
| 403 + `theos_exhausted` | `You've used today's Theos. They refresh at <RFC3339>.`（body 带 `refresh_at`） | **账号级**额度用完（付费模型扣完 / 余额为负，2026-11-13 实测 `balance=-7.58` 时打 `minimax-m3`） | 当天该号无法再跑计量模型；换号或等 `refresh_at`，免费模型不受影响 |
| 400 + `machine_required` | — | 计量模型缺机器指纹 | 不重试，提示配置 `DEEPAI_MACHINE_ID` |
| 426 + `lane_version_unsupported` | — | 车道版本不对 | 不重试，提示升级网关 |
| 400 + `invalid_request_error` | message = `This request is not one DeepAI Code sends.`（旧）或 `This request cannot be accepted.`（2026-11-13 新） | 请求体不是桌面端形状 | 同号按桌面端字段白名单 + 补 system 重试一次（两种文案同一处理，见 §5.2） |
| 400 / 404 / 422 | — | 请求本身的问题 | 不重试 |

`Retry-After` 会被夹到 30s 上限（`deepai.RetryAfter`）。

> `social_login_required` 是 0.3.19 新引入的账号策略：上游明确要求账号用
> Google/Apple 登录。实测邮箱密码注册的账号在 `/theos` 与推理端点都会命中，
> 且被拦截的账号连 `/theos` 都会 403（403 body 里仍带 `check_in`）。
>
> `network_bound` 是 0.3.19 实测到的**网络级额度限额**：每日免费 Theos 不是
> “一机一份、彼此独立”，而是同一出口 IP 共享一个当日池子。池子领完后，
> 未拿到额度的账号仍可通过 `/theos`（`balance=granted=0`），但调计量模型会
> 403 `network_bound`；免费模型（`theosPerRequest=0`）不受影响。
> message 里的时间就是下一次发放时间，可直接作为 `Retry-After` 语义使用。
> 实测同一批 14 个账号（同一直连 IP）只有 5 个拿到 200 Theos，其余 8 个等到
> `2026-11-07T17:14Z` 刷新。把号池按账号绑定到注册代理池（12 个出口）后，
> 拿到 200 Theos 的账号升到 10 个 —— 出口多样化能绕开单 IP 的网络级限额。

## 4.1 `social_login_required` 已解除【实测 2026-11-09】

0.3.19 的「邮箱密码号一律 403」是**阶段性策略**，11-09 复测已放开：同一批号在
`/theos` 与推理端点都恢复（直接打上游，每号临时机器指纹）：

| 账号（邮箱/密码注册） | 来源 | `/theos` | chat |
| --- | --- | --- | --- |
| `pwvjkhiq1hwz@lmoir.com` | 11-09 HAR | 200，200 Theos | 200 `"42"` |
| `zupxzenogljb@lmoir.com` | 11-09 HAR | 200，200 Theos | 200 `"42"` |
| `bharatarelli203@gmail.com` | 11-07 HAR | 200，50 Theos | 200 `"ok"` |
| `lizi451203@gmail.com` | 11-07 HAR | 200，50 Theos | — |
| `zhuhaoyi181@gmail.com` | 11-07 桌面端 | 200，200 Theos | — |
| `yvbeghihag6wvjd@lmoir.com` | 11-07 HAR | 200，50 Theos | — |
| `8gzfvzkw2s@privaterelay.appleid.com` | 11-07 HAR | 200，200 Theos | — |

口径：

- 错误码 `social_login_required` **仍然有效**，网关的 `blocked` 终态处理不变
  （上游若再次收紧，不用改代码）；
- **不能**再把「邮箱注册号 = 不可用」写成入池前判据。注册链路里的
  `LoginType.SocialOnly()` 预检是另一件事：它拦的是「该邮箱确实没有密码会话」
  （只能用社交账号登录），与上游对邮箱号的推理限制无关；
- 结论：邮箱注册链路重新可用，Google 登录不再是唯一出路。

## 4.2 Google/Apple 登录：回调边界【实测 2026-11-09】

DeepAI 有两条社交登录实现，**都必须在浏览器里完成**——服务端无法代办：

1. **allauth 跳转**：`GET /accounts/google/login/?process=login`
   - 302 到 `accounts.google.com/o/oauth2/v2/auth`；
   - `client_id=465558899080-…apps.googleusercontent.com`（公开）；
   - `redirect_uri=https://deepai.org/accounts/google/login/callback/`
     （在 Google 侧注册死，code 只会送到 deepai.org）；
   - `state` 绑定 deepai.org 的 `sessionid` cookie（302 响应同时下发）；
   - `code → token` 要 **DeepAI 的 client_secret**，我们拿不到。
2. **GIS 前端按钮**：桌面登录页加载 `accounts.google.com/gsi/client`，
   JS 里带同一个 `google_client_id`；
   - 浏览器直接拿 `id_token`，`aud` 必须是 DeepAI 的 client_id；
   - Google 只在授权 origin（deepai.org）上签发，伪造不了也代签不了。

能实现且已实现的只有：浏览器完成登录后，DeepAI 回跳本机
`http://127.0.0.1:<port>/auth-callback?code=…&state=…`，再由网关
`POST /deepai_code/desktop_auth/exchange/` 换 API Key（`internal/server/login.go`，
控制台「浏览器登录」）。Google 号也可以先在桌面端登录，再 `action=import`
导入凭据。

**0.3.45 起登录加了 PKCE（2026-11-22 实测，2026-11-24 复核 0.3.48 仍在）**：桌面端 authorize URL 带
`code_challenge=<base64url(sha256(verifier))>` + `code_challenge_method=S256`，
exchange body 带 `code_verifier`（两者都是 43 字符 base64url，verifier 为 32 字节随机数）。
上游当前是「可选但在校验」：

| 请求 | 结果 |
| --- | --- |
| `?state=<64hex>&port=…`（无 challenge） | 200，响应体与带 challenge 的完全相同（md5 一致） |
| `?state=…&code_challenge=<43字符>S256` | 200，逐字节相同 |
| `?state=…&code_challenge=xx` | **400 `Invalid sign-in proof.`**（按格式校验） |
| `?state=probe123&…`（state 过短） | 400 `Invalid desktop sign-in request.` |
| `POST exchange/`：`{code}` / `{code,code_verifier}` / 仅 `{code_verifier}` | 三种都只回 `{"error":"invalid code"}`，**没有 verifier 缺失类错误** |

所以非 PKCE 会话仍可用，但已进入「能跑通≠姿势对」（同车道门槛）的状态。
本项目默认跟随桌面端发 PKCE（`internal/deepai/pkce.go` + `SignInURL`/`ExchangeCode`），
`DEEPAI2API_LOGIN_PKCE=0` 可退回旧形态。

## 4.3 `not_available`（VPN 判定）：闸门顺序、出口相关性【实测 2026-12-02，2026-12-04 修正】

同一个账号（`lizi451203@gmail.com`）、同一条出口（VPN，出口 IP `104.194.8.36`，
DNS 解析落在 fake-IP 段 `198.18.2.108`）、同一组车道头，逐项只改一个变量：

| 车道头 | Key | 状态 | `error.code` | 说明 |
| --- | --- | --- | --- | --- |
| 无 | 假 | 426 | `lane_version_unsupported` | **车道闸在鉴权之前** |
| 无 | 真 | 426 | `lane_version_unsupported` | 同上 |
| `8` | 假 | 401 | `auth_required` | **鉴权闸在 VPN 判定之前** |
| `8` | 真 | 401 | `not_available` | 判定看**出口 IP**（见 4.3.5；本表是机房出口的读数） |

因此「加头能不能绕」这个问题没有讨论空间：VPN 判定发生在**第二关**，车道、机器指纹、
签到、Proof 全都在它之后才轮到；但它判的不是账号，是这条出口——换住宅出口就通（4.3.5）。

### 4.3.1 判定按「端点类」，模型目录放行【2026-12-02，机房出口】

| 端点 | 结果（同一 Key、同一出口） |
| --- | --- |
| `GET /deepai_code/models` | **200**，28 个模型 |
| `GET /deepai_code/theos` | 401 `not_available` |
| `POST /deepai_code/chat/completions` | 401 `not_available` |

三点推论：

1. 不是整号 ban，也不是 WAF 拉黑出口 —— 同一个 IP 读目录畅通无阻。
2. 免费模型也走这条闸：`glm-5.3-flash`（`theosPerRequest: "0"`）同样 401，
   带不带 `z-ai/` 前缀都一样。所以「拿不到额度」的真实含义是
   **整个 code 面被锁、只剩模型目录可用**，而不是「扣不到免费 Theos」。
3. 判定按请求现算，不落成服务端可观测状态：3 次连打结果与响应头完全一致。

### 4.3.2 响应头不携带任何信号

426 / `auth_required` / `not_available` / 200 `/models` 四组响应的**头名集合逐字相同**，
13 个全是 Passenger 中间件静态带，只有 `Status` 与 `Content-Length` 随 body 变
（113 / 150 / 172 / 5232）：

```text
HTTP/1.1 401 Unauthorized
Date: …                         Content-Type: application/json
Content-Length: 150             Connection: keep-alive
Status: 401 Unauthorized
Cache-Control: max-age=0, no-cache, no-store, must-revalidate, private
Vary: origin                    Referrer-Policy: same-origin
X-Frame-Options: ALLOWALL       X-Content-Type-Options: nosniff
Expires: …                      X-Powered-By: Phusion Passenger(R)
Server: nginx + Phusion Passenger(R)
```

没有 `Retry-After`、没有 `Set-Cookie`、没有 `X-RateLimit-*`、没有任何 `X-DeepAI-*` 回显，
也没有 geo / 出口相关 hint。**唯一的信息载体是 body 里的 `error.code`** ——
要区分「这条出口被判 VPN」与「出口没配好 / 被边缘拦」，只能认这个码；也无法靠响应头做退避。

### 4.3.3 网页端签名面（仅留档，网关不跟进）

`api.deepai.org` 的 CORS 预检把网页客户端的签名协议整个暴露出来：

```text
access-control-allow-headers: accept, authorization, content-type, user-agent, x-csrftoken,
  x-requested-with, client-library, api-key, x-deepai-protocol, x-deepai-request-id,
  x-deepai-device, x-deepai-time, x-deepai-nonce, x-deepai-signature, x-wb-known-uuids,
  x-deepai-language
```

这是**独立于桌面端车道（8 + Proof）的第二套面**：`x-deepai-protocol/time/nonce/signature/device`
配合 `deepai_device_id` cookie。但签名只能证明「请求来自合法网页客户端」，
**改不了包从哪个 IP 出去**，对 §4.3 的判定没有意义。

### 4.3.4 口径

本节 4.3.1–4.3.3 是 **2026-12-02 在机房/VPN 出口**上的读数，仍然有效（端点类放行、响应头零信号）；
但「判定挂在账号上、换代理无效」已被 4.3.5 的住宅出口实测推翻：**判的是出口 IP，号没坏**。
4.3.5 同时给出真号 `/theos` 200 的完整形状（`packages` 七档、`lane_version: 8`、`check_in`），
以及车道窗口的新读数（≤8 全通）。

### 4.3.5 判定是出口 IP 级，不是账号级【2026-12-04 实测，修正 §105.5 / §106】

用 URnetwork（bringyour）的住宅代理池做变量实验：`POST /network/auth-client` 拿
`proxy_config_result`，把 `https://<auth_token>.<proxy_host>:<https_proxy_port>` 当 HTTPS 代理打
`api.deepai.org`。**同一 Key、同一台机、同一组头**（车道 8 + `X-DeepAI-Code-Machine` +
`X-DeepAI-Code-Instance` + Beacon），只换出口：

| 出口（ASN / 城市） | `/theos` |
| --- | --- |
| **RCN 78.105.172.111（Ashburn）** | **200** |
| RCN 78.105.172.198 / 78.105.172.182 | 401 `not_available` |
| Comcast 67.173.122.141（Waukegan） | 401 `not_available` |
| GoCodeIT 23.246.184.30 / .33（New York） | 401 `not_available` |
| Vultr 140.82.53.131 / 199.247.15.59（FR） | 401 `not_available` |
| Peeryx 66.6.59.250 / .251（FR） | 401 `not_available` |
| 3xK 45.3.43.235 / 104.207.54.206 / 216.26.253.189 | 401 `not_available`；其中两条先被边缘 `nginx` 回 **403 `403 Forbidden` 的 HTML**，没到应用层 |

16 条出口过 1 条，且**同 ASN 的两条结果相反**（.111 过、.198/.182 不过）——判定是
**逐条出口的 IP 信誉**，不是 ASN 级、更不是账号级。

成功读数（RCN .111，同一 Key）：

- `GET /deepai_code/theos` **200**：
  `{"enabled":true,"balance":"246.00000","purchased":"0.00000","packages":[{"cents":99,"theos":50,"bonus":0},{"cents":499,"theos":340,"bonus":34},{"cents":999,"theos":700,"bonus":38},{"cents":1999,"theos":1450,"bonus":43},{"cents":4999,"theos":3750,"bonus":48},{"cents":9999,"theos":7800,"bonus":54},{"cents":19999,"theos":16000,"bonus":58}],"granted":"246.00000","refresh_at":"2026-12-05T01:35:13+00:00","lane_version":8,"check_in":{"nonce":"<32 hex>","seconds":600}}`
  —— 0.3.56 客户端解码的 `packages` 七档与实测逐条吻合（`bonus` 是档位加成值，不是百分比）；
- 回传 `X-DeepAI-Code-Check-In: <上一轮 nonce>` → 200 且**下发新 nonce**（旋转，`seconds 600`）；
- `GET /deepai_code/models` 200 / 28 条；`POST /deepai_code/chat/completions`（`glm-5.3-flash`、
  `stream: true`）**200**，`model: zai/glm-5.3-flash`、`delta.content = "pong"`、
  `usage.prompt_tokens 250 / completion_tokens 28`；
- 车道：**4 / 5 / 6 / 7 / 8 全 200，9 / 10 426**（响应里的 `lane_version` 一律 8）——
  11-28 的「7 已返 426、仅 8 通过」已过期；
- 假 Key + 住宅出口 → 401 `auth_required`，确认 IP 闸仍排在鉴权之后；
- **出口是「每条隧道粘一个 IP」，且供应商会重分配**：同一个 `http.Transport` 连续 3 次请求出口恒为
  `78.105.172.96`，`/theos` 三次都 401；而同一代理 URL 在几十分钟前给的是 `78.105.172.111` /
  `78.105.172.170`（200）。等落到 `.96` 之后 **curl 与 Go 的结果一致**（都 401）——
  「curl 行、网关不行」只是隧道落点不同，不是客户端差异；
- `X-DeepAI-Code-Machine`：**首轮**（当日免费额度还没发下来）缺头 → **403 `machine_required`**，
  body 照样带 `check_in`；额度已发（`refresh_at` 有值）之后缺头仍 200。值本身不绑定账号：
  任意 64 位 hex 与「本机 SMBIOS UUID 的 sha256」结果相同（都 200）；换一个新的随机 machine id
  也不会再发一份当日额度（`granted` 仍是 246）。

口径修正：

- §105.5 / §106 的「账号被上游打了 VPN 标记，换 Key / 换代理 / 加头都无效」**只对机房出口成立**；
  同一账号在住宅出口上额度、签到、推理全部正常 → **号没坏，换出口有用**；
- 「免费模型也被拦」同样是机房出口现象，不是免费模型本身被禁；
- 网关代码不需要改（`not_available` 分类、`machine_required` 识别都已正确）；当初唯一的功能缺口是
  `internal/proxy.Probe` 只支持 http/https（socks5 出口被当成「探测失败」而回退全局出口）——
  **2026-12-04 同日已修**：「Probe」现在做 RFC 1928 + RFC 1929 握手，socks5 出口能正常预检并启用
  （见 `docs/changes/entries-091-114.md` §109.2）；
  要改的是**代理池筛选口径**：住宅/移动 ISP 出口才可能过，机房 ASN 基本白买。

## 5. 已知坑【实测 2026-11-07 ~ 11-08】

- **不要跟随上游 302**：无效 Key 会跳登录页，跟随会把鉴权失败伪装成 200。
  `deepai.Client` 的 `CheckRedirect` 返回 `ErrUseLastResponse`，是刻意的。
- 上游把思维链放在 `reasoning`；OpenAI 生态常用 `reasoning_content`，
  网关会补一份（已存在则不覆盖）。
- `models` 响应里的默认模型字段是 `default`（不是 `default_model`）。
- `/theos` 返回的 `balance` / `granted` 是**字符串**，不是数字。
- `/theos` 还会返回 `lane_version`（数字）与 `check_in:{nonce,seconds}`；
  客户端用「目录里是否存在 `theosPerRequest`」判断目录是否属于当前车道。
- `models` 目录现在每一项都带 `theosPerRequest`（字符串形式的 Theos 单价），
  `theosPerSecond` 档位限定为 `none/low/medium/high`；不存在 `gpt-oss-120b`
  （客户端会主动过滤它）。
- SSE 里同一事件可能有多行 `data:`，按规范用 `\n` 拼接后再解析。

## 5.1 签到（check-in）【源码级 0.3.48 + 实测】

- `/theos` 是签到通道：成功（200）与拒绝（403）都会带
  `check_in:{nonce,seconds=600}`。
- 桌面端缓存 nonce，下一次 `/theos` 带上 `X-DeepAI-Code-Check-In: <nonce>`
  与心跳 `X-DeepAI-Code-Beacon: v=<版本>;up=<秒>;pi=<0\|1>`（`focus` 可选，
  只在窗口焦点状态已知时才出现）。
- 0.3.30 起 `pi` 也变成**可选**：`piActive === null`（本进程还没转发过
  推理）时整段省略，所以 `v=0.3.48;up=12` 这种两段式心跳是合法的。
  网关恒发 `pi=<0|1>` 与桌面端“已转发过”的状态等价，上游不挑格式。
- 重新签到的时机是 `seconds/2`（默认 300s）；推理前会先确保签到（失败不阻塞）。
- 推理请求本身**不带** check-in / beacon，只带车道、实例、机器指纹与 `Api-Key`。

### 签到是「真实模型分支」的准入条件【实测 2026-11-08，2026-11-10 单样本复验】

> ⚠ 下表是 **2026-11-08** 那批测量的原始记录，其中“对齐”是按**当时**的响应
> 特征（`system_fingerprint` 有 / `provider` 无）判的。判据已经在 §3.1 重写两次，
> 那两个特征今天都不成立了；表里的**样本量与结论方向**仍然有效，字段描述只当历史看。
> 若要重新体检，请按 §3.1 今天的判据（`provider` 缺失 / `model` 回显 slug / `id` 前缀）重跑。

配合 §3.1（UA 分流）一起看：2026-11-08 那轮体检的结论是：**`node` UA 与完成签到**
两条都满足才拿到真模型（下表）。但 2026-11-11 的单样本显示，签到被拒时仍可能是
真分支（见下一小节）；因此把它当“主路径”，不当充要条件。

### 签到被拒 ≠ 号坏了【实测 2026-11-11，单样本】

短时间内反复打 `/theos`（2026-11-11 探测时连打约 6 次）会触发当日签到限流：

```text
GET /deepai_code/theos lane=4 → 403
{"error":{"message":"DeepAI Code has restarted its check-in too many times today. Try again tomorrow.",
          "type":"check_in_refused","code":"check_in_refused"}}
```

- 恢复时机是 `refresh_at`（本机实测次日 `00:04Z` 重置），不需要换号/重登。
- **拒绝签到之后推理仍走真分支**：同一账号 `provider=InferenceNet`、
  `usage.cost_details.upstream_inference_completions_cost>0`、`id: gen-<epoch>-<rand>`。
  即：`check_in_refused` 只封“当天再签到”，不等于账号失效、也不必然掉替身
  （上面 08 版那张表测的是“完全不签到”，与这条不矛盾，但不能互相替代）。
- 因此号池侧只需要 `CheckInRefusedLock` 静默到明天（已实现），
  **体检/探测脚本必须限速**（建议 ≥5 分钟一次），否则一次全量体检就会把
  一批号的当日签到额度打没。

| 观测 | 结果（14 个号池账号，免费模型 `glm-5.3-flash`） |
| --- | --- |
| 只拉 `/theos`（不回传 nonce） | **0/14 对齐**，14 个全落替身后端 |
| 拉 nonce + 回传（完整签到） | **14/14 对齐** |
| 完整签到但 14 个号**共用同一个新机器指纹** | 10–12/14 对齐（其余落替身分支） |
| 经网关（每号自己的机器指纹 + 推理前签到） | **30 次请求 / 14 个账号，30/30 对齐** |

- 判定按 **(账号, 机器指纹)** 记忆：换机器指纹等于冷启动，必须重新签到；
- 替身分支更慢（3–9s vs 对齐后 1–2s）；**注意 2026-11-10 起替身会把
  `model` 写成 `reflection/beam`（不回显 `z-ai/glm-5.3-flash` 了）**，
  这条比速度更好用（见 §3.1）；
- 网关的 `EnsureCheckIn`：拿到 nonce 但**还没回传**时立刻补一次 `/theos`
  （`ackedNonce` 记住已回传的那个）；之后才退回 `seconds/2` 的续签节奏。
- 冷启动仍有**一次性**窗口：某账号还没有任何挑战时，第一次推理只来得及拉 nonce，
  这一次会落在替身分支，从第二次起对齐（实测 12 次请求里只有第 1 次是替身）。
- **签到是有限资源**：`403 check_in_refused` 表示当天「重启签到」次数用尽，
  要等到明天。所以不要用脚本反复跑「拉 nonce + 回传」；网关的节奏
  （启动探测一次 + 每 `seconds/2` 续签）是安全的。被限流的账号仍能推理，
  只是继续落在替身分支。

## 5.2 请求体形状【实测 2026-11-07，2026-11-13 复核文案】

上游会以 `400 invalid_request_error` 拒绝「不是 DeepAI Code 会发的」请求体：

- 桌面端每个 chat 请求都带 **system 消息**与 **tools**；
- 裸请求（无 system）只有在**本进程已签到**（`/theos` 回传过
  `X-DeepAI-Code-Check-In`）时才被接受；否则回 400。**2026-11-13 实测同一个门槛
  现在有两种文案**：

  ```json
  {"error":{"message":"This request is not one DeepAI Code sends.","code":"invalid_request_error"}}
  {"error":{"message":"This request cannot be accepted.","type":"invalid_request_error","code":"invalid_request_error"}}
  ```

  新文案的触发条件更窄（同一账号、`lane=5`、同一 body 下的矩阵）：

  | UA | 机器指纹 | body 缺 system | body 带 system |
  | --- | --- | --- | --- |
  | `node` | 本机真实指纹（HAR / 桌面端用过的那个） | **400 cannot be accepted** | 200 |
  | `node` | 随机新指纹 | 200 | 200 |
  | `curl/8.x` | 本机真实指纹 | 200 | 200 |

  → 旧文案是“不签到就拒裸请求”，新文案看起来是“已绑定的客户端机器 + node UA 时，
  强制桌面端形状”。**网关默认部署和桌面端同机，机器指纹就是本机真实指纹，
  所以这条新文案是常态路径**：裸请求（无 system）第一次 400，补 system 后 200
  （2026-11-13 本地临时实例实测）。不管是哪条，网关都应该把它当“请求体形状拒绝”
  处理：`deepai.HTTPError.BodyRejected` **同时匹配两种文案**（旧实现只认第一种，
  会把 400 直接透传给调用方）。补一条 system 也能过校验，
  但那是改采样条件——指纹类检测要的是“发得起 + 条件不变”，所以要先签到；
- 每个 reasoning 模型都会带 `reasoning_effort`：`deepAIPiModels` 给它设了
  `thinkingLevelMap:{off:"none"}`，所以「关思考」时发的是 `"none"`，选了档位就发档位值；
  翻译层（Anthropic 的 `thinking`/`output_config.effort`、Responses 的 `reasoning.effort`）
  必须把它映射到 `reasoning_effort`，丢掉就是静默降级成上游默认值；
- 白名单外字段（`user` / `n` / `presence_penalty` 等）在严格节点上可能被拒；
- 网关的兜底策略：仍先原样透传；只有命中该 400 时，才按
  `model/messages/tools/tool_choice/max_tokens/temperature/stream_options/seed/…` 白名单
  重排一次，并补齐 system 消息（`deepai.ChatBodyFallback`，已有 system 时原样保留）。
  2026-11-15 起再加一层：文案换成谁都认不出的新句子时，只要
  `400 + code=invalid_request_error` 也按形状拒绝处理（补形状后仍失败就回传第二个错误）；
- **`reasoning_effort` 的六档都收**：2026-11-15 用 `deepai-cyber` / `muse-ember` /
  `glm-5.3-flash` 逐个试 `low/high/xhigh/max`，全部 200。0.3.37 的
  `thinkingLevelMap` 只给前两个模型暴露 `max` / `xhigh`（桌面端下拉），不是服务端限制。

## 5.3 指纹与工具调用：网关侧的硬约束【实测 + 源码级 0.3.48】

- **Linux 机器指纹只认 systemd machine-id**：0.3.41 / 0.3.42 / 0.3.43 / 0.3.44 / 0.3.45 / 0.3.47 / 0.3.48 的 `detect()` 在 Linux 上只读
  `/etc/machine-id` → `/var/lib/dbus/machine-id`，要求 **32 位小写 hex 且非全 0**；
  `/sys/class/dmi/id/product_uuid` 已不在客户端逻辑里（无 root 读不到，固件占位值还会
  产生不稳定指纹）。网关早前先读 product_uuid，占位值会让指纹与桌面端分叉，已对齐。
- **`tool_result` 必须先于同条 user 消息里的文本发出**：OpenAI 要求 `role=tool`
  紧跟带 `tool_calls` 的 assistant；Anthropic 客户端常把 `tool_result` 与后续说明
  放在同一条 user 消息里。按原顺序先发文本，上游会拒或把工具结果当新用户轮次。
- **并行工具调用的参数分片可能交错**：OpenAI 流式 `tool_calls[].index` 区分调用，
  分片不保证按 index 顺序到达；Anthropic 的 `content_block` 一旦 close 就不能追加。
  网关按 index 缓冲参数，在结束（或切换块）时按顺序一次性发 `input_json_delta`。
- **Responses 的并行 `function_call` 必须合并**：连续多个 `function_call` item
  若各自变成一条 assistant 消息，`function_call_output` 就不再紧跟对应的
  `tool_calls`；网关合并成一条 assistant 的多个 `tool_calls`。
- **Responses 流式最终 `response.output` 必须按 `output_index` 排序**：工具项存在
  map 里，直接遍历会让并行工具的输出顺序随机。

## 6. 复现方法

```bash
# 读取桌面端凭据并探测（不启动网关）
go run ./cmd/probe -usage

# 用目录里的默认模型跑一次对话
go run ./cmd/probe -prompt "reply OK" -stream

# 直接查配额
go run ./cmd/probe -usage
```
