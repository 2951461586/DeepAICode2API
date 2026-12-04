# 改造记录 · 条目 061–090

> [docs/changes.md](../changes.md) 的分卷之一（条目编号连续，跨卷引用按 `条目 N` 定位）。
> 全部 条目 1–114 的索引与「版本 → 条目」对照表在 [索引](../changes.md)。

---

## 61. 线上巡检四连：探测退避、版本号 `vv`、代理弹窗、缓存命中率下钻（v0.1.5）

**触发**：2026-11-14 例行巡检。客户端 `latest.yml` 仍是 **0.3.36**（与
`types.go` 的 `AppVersion` / `LaneVersion=5` 一致，无需同步）；线上容器
`local-20261113-v014-efa5d24` 跑 10h 零重启、16/16 号 ready、0 blocked。
但日志与前端暴露了四个问题。

### 61.1 探测失败没有退避：同一个号 1 小时被重探 323 次

**现象**：`docker logs --since 1h | grep -c 额度复探失败` = 323（≈每 11 秒一次），
全部指向同一个号，错误是 `DeepAI models are temporarily unavailable`。

**根因**：`probeAsync`（推理热路径的按需复探）失败时**只写日志**，没有调用
`SetAccountAllowance`，于是 `ProbeFailures` / `ProbeAfter` 永远是 0 与
「已过期」——`quotaNeedsRefresh` 一直返回 true，每个选中该号的请求都会再探一次。
`probeSem` 只限制并发（4），不限制频率；这既刷日志，也让探针本身变成上游风控特征。
对照：后台守护与手动 checkin 走的 `probeBatch` 有退避（`probeBackoff` 2m → 10m → 1h），
唯独热路径漏了。

**决策**：新增 `Store.RecordProbeFailure(id)` —— 只推进 `ProbeFailures` /
`ProbeAfter`，**不动** `Status` / `Failures` / `LastErr`。理由与既有约定一致：
一次出口抖动不该让调度器判号坏了，也不该盖掉控制台上更具体的原因
（`social_login_required` 之类）。`probeAsync` 与 `probeBatch(strict=false)` 的
失败分支都接上它，并落盘（退避窗口内最多 2 分钟一次写）。

**验证**：`internal/store` 新增 2 条（退避 2m → 10m → 1h、成功清零、不动调度字段、
未知账号无副作用）；`internal/server` 新增 1 条 —— 让上游回 400，走一次
`probeAsync`，断言 `ProbeAfter` 前进且 `quotaNeedsRefresh` 立即变 false。

### 61.2 控制台显示 `vv0.1.4+efa5d24`

**根因**：两处叠加。构建参数 `VERSION=$(git describe --tags)` 自带 `v` 前缀，
`/health` 与 `/admin/api/version` 照实返回 `v0.1.4+efa5d24`；而
`js/version.js` 的 `renderVersion` 无条件 `"v" + v`。

**决策**：前缀归展示层，服务端只回它真实知道的构建版本。`renderVersion`
改成「已经有 v/V 就不再补」，`dev` 兜底不变。

**验证**：冒烟新增 5 组用例（`v0.1.4+...` / `0.1.4` / `V1.0.0` / 空 / undefined）。

### 61.3 代理与机器指纹弹窗：从「一句话」改成「改前 → 改后」

**问题**：三个弹窗（补绑 / 重绑 / 清除代理、分配机器指纹）都是一句拼接文案，
长代理 host 会把句子扭成一团；「清除代理」用的是 primary 按钮，看起来跟安全操作一样；
英文界面下这三句还没有词条（静默显示中文）。

**决策**：`dialog.js` 支持 `rows`（label + 等宽 value），账号治理弹窗统一改成
「账号 / 当前出口 / 新出口」三行 + 一句后果说明；清除代理与删除用 `danger` 按钮
+ 语义化 `okText`（重新分配 / 分配 / 清除代理）。新增 12 条中英词条，并删掉 3 条
因改写而失效的旧词条（死词条棘轮会盯着）。

**验证**：冒烟新增 1 条结构化断言（字段数、label/value、mono 类、primary/danger 按钮与文案）。

### 61.4 缓存命中率：先分清「没报」与「没命中」

**口径**（`store.Record` + `overview.js`）：`今日命中率 = day_cached_tokens /
day_tokens_in`，分子分母都来自上游 `usage`（`prompt_tokens_details.cached_tokens` /
`input_tokens_details.cached_tokens` / `cache_read_input_tokens` 三形态）。

**观察**：控制台显示的 78.1% 无法自己解释「为什么走低」——同一个数背后可能是三件事：
上游没报缓存字段、前缀不再复用、或某条链路把 usage 丢了。另外「今日」按**网关
本地日期**滚动（容器未设 `TZ`，即 UTC），北京时间 08:00 才翻页：早上看到的
是一个只有几十分钟样本的数，天然会低且抖。

**决策**：新增 `scripts/cache-hit.mjs`，读 `/admin/api/logs` 把命中率按
模型 / 端点 / 密钥 / 小时拆开，并单独给出「有用量但 cached=0」的占比
（区分上面三种情况）；`--selftest` 带 9 条纯函数断言，不依赖网络。

```text
node scripts/cache-hit.mjs --selftest                  # 纯函数自检
DEEPAI2API_ADMIN_PASSWORD=… node scripts/cache-hit.mjs --hours 24
```

### 61.5 顺手修掉一条定时炸弹用例

`deepai.TestQuotaExhaustedDetectionAndReset` 把 `refresh_at` 写死成
`2026-11-14T00:05:52Z`，而 `QuotaResetAt` 对**已过期**的 refresh_at 会回落到
`now+6h`：日期一过，CI 必然变红（本次巡检就撞上了）。改成相对 `now+2h` 生成，
并补一条「refresh_at 已过期 → 回落到 6h」的断言，把踩过坑的语义固化成用例。

### 61.6 验证

```text
gofmt -l ./internal           无输出
go vet ./...                  无输出
go test ./... -count=1        11 个包全绿
node scripts/console-smoke.mjs 23 条全过
```

---

## 62. 2026-11-14 复核：客户端未变，但上游改了两处服务端行为（v0.1.5）

**触发**：例行扫描。官方更新源 `latest.yml` 仍是 **0.3.36**（`releaseDate`
2026-11-13T05:42Z，sha512 `cnqeCSWvK3…` 与 11-13 完全一致），本机注册表
`DisplayVersion=0.3.36` —— **客户端没有更新，无需拆包比对**。
但按「客户端没变也要复测协议面」的惯例打了一遍上游，发现两处变化都在**服务端**：

| 项 | 11-13 的结论 | 11-14 实测 |
| --- | --- | --- |
| `GET /deepai_code/models` | 带不带 `Api-Key` 返回同一份目录（21 个） | **不带 Key 一律 401 `auth_required`**；带任意账号 Key → 200，**27 个**模型 |
| 车道 | 5（4/6 回 426） | 仍是 5（`/theos` 200 且 `lane_version: 5`；4/6 仍 426） |
| 目录内容 | 21 个（10 免费 / 11 付费） | 27 个（11 免费 / 16 付费），新增 6 个、无下线 |

新增模型：`muse-ember`（免费）、`kimi-k3.1-pro`（3）、`gpt-6.1-terra`（5）、
`gemini-4-hydrogen`（8）、`gemini-4-carbon`（10）、`claude-sonnet-5-5`（10）；
`default` 仍是 `glm-5.3-flash`。

### 62.1 影响面：三条「无凭据探活」路径全部失效

| 路径 | 原来的依据 | 失败表现 |
| --- | --- | --- |
| `RefreshModels`（控制台「刷新模型目录」） | `/models` 免凭据 | 401，目录永远停在旧快照（线上 `/health` 的 `models=21` 就是这个快照） |
| `DetectLane` / `RefreshLane` | `/models` 免凭据，探活零成本 | 每个候选车道都 401，返回「所有候选车道都被上游拒绝」，车道无法自动跟进 |
| `WarmUpstream`（启动预热） | `/models` 免凭据、不烧 Theos | 全部失败，连接预热计数归零（首请求又要付整条握手成本） |

### 62.2 决策：借一个账号的凭据，而不是把 Key 撒进探活路径

- `deepai.Client.FetchModels(ctx, acct)` / `DetectLane(ctx, acct)` 新增账号参数：
  **acct 非 nil 时带 `Api-Key`，nil 时仍发匿名**（只用于区分「链路通」与「能拉目录」）；
- `Server.probeAccount()`：优先「就绪 + 带机器指纹」的号，其次任一启用且有 Key 的号。
  目录与车道探测都不消耗 Theos，借谁的 Key 都一样；带机器指纹是让请求形状更接近桌面端；
- `RefreshModels`：号池为空时提前返回「上游 /models 需要 Api-Key：请先导入或添加一个
  账号再刷新目录」，不把上游 401 包装成「Key 失效」；
- `RefreshLane`：没有账号时直接跳过探测（编译期 `LaneVersion=5` + 426 兜底仍在）；
- `WarmUpstream`：每个出口取该出口上的**真实账号**预热；**401 也算预热成功**
  （DNS/TCP/TLS/代理 CONNECT 都已打通），只有 5xx / 超时才不计。

### 62.3 验证

```text
curl -s https://api.deepai.org/deepai_code/models                     → 401 auth_required
curl -s https://api.deepai.org/deepai_code/models -H "Api-Key: …"      → 200，27 个模型
curl -s https://api.deepai.org/deepai_code/theos  -H "X-…-Theos: 5" -H "Api-Key: …"
                                                                       → 200，lane_version: 5
curl -s … -H "X-…-Theos: 4" / 6                                       → 426 lane_version_unsupported
```

新增测试 4 条：`TestModelsAndLaneProbeCarryAccountKeyOnly`（凭据契约反转：
带账号必须发 `Api-Key`、不带账号不发、签到/beacon 头始终不发）、
`TestWarmUpstreamCountsUnauthorizedAsReachable`、`TestWarmUpstreamSendsAccountKey`、
`TestRefreshModelsNeedsAccount`、`TestRefreshModelsSendsAccountKey`、
`TestProbeAccountPrefersReadyWithMachine`；既有调用点（`cmd/probe`、测试）同步改签名。

文档：`docs/recon.md` 头部 banner + §2 端点表 + 新增 §2.2（目录/车道探测的鉴权与
401 语义）；`README` 模型表按 11-14 快照重生成（27 行）+ 修正「免凭据」那条结论。

### 62.4 遗留

线上容器仍是 11-13 的镜像（目录快照 21 个）。重新部署后在控制台点一次
「刷新模型目录」，`/health` 的 `models` 才会变成 27；在此之前 `muse-ember` 等
6 个新模型在网关侧不可见（请求会被宽松解析回落，不会 404）。

---

## 63. 文档整理、仓库清理与 v0.1.5 发版

### 63.1 文档

| 动作 | 落点 |
| --- | --- |
| 验收基线按当前代码重算 | README 徽章与验收表：测试 **594 → 602**（458 顶层 + 144 子用例）、测试行数 14.4k、前端冒烟 **21 → 23** 条 |
| 修掉悬空引用 | README 模型表里「详见 §反向结论」并不存在该章节，改为指向 §10.1「已知坑」 |
| 版本示例跟上当前版本 | 发版流程示例 `v0.1.3` → `v0.1.5` |
| 已知坑补一条 | `/models` 401 `auth_required`（2026-11-14 起要求 `Api-Key`）：不要当成「Key 失效」去清号 |
| 文档索引加「状态」列 | 区分 `维护中` / `历史`：`optimization-plan*.md` 标为历史，`model-fingerprint-2026-11-10.md` 标为历史快照（目录已从 22 → 27，判据仍适用） |
| 快照文档加 banner | `docs/model-fingerprint-2026-11-10.md` 顶部注明目录已变，避免被当成当前目录引用 |

### 63.2 仓库清理

| 清理项 | 原因 |
| --- | --- |
| `dist/` 里 v0.1.4 的 5 个二进制 + `checksums.txt` | 构建产物（gitignore）；`gh release upload` 传的是 `dist/*`，残留会被一起上传（v0.1.3 踩过） |
| 仓库根目录 `deepaicode2api-data.json` / `-stats.json` | 运行期状态（含上游 Key，AES-GCM 加密）且是**陈旧快照**：README 与 §40.1 都说过「不能当模型目录依据」，直接删掉比留着提醒更可靠 |
| 巡检期临时文件（`.tmpk`、`.m2.json`、`.theos*.json`、`/tmp/m*.json`） | 含本机 API Key 或上游响应正文，用完即删并已复扫确认无残留 |

`.env` 仍保留在本地（gitignore，绝不入库）。

### 63.3 发版

```text
git tag v0.1.5 && git push origin v0.1.5
sh scripts/release.sh v0.1.5 --publish     # 5 个平台二进制 + checksums.txt → GitHub Release
```

版本内容：§61（探测退避 / 版本号 `vv` / 弹窗结构化 / 命中率下钻）+ §62
（`/models` 强制 `Api-Key`、模型目录 21 → 27）+ 本轮文档与清理。

发版后建议：控制台点一次「刷新模型目录」，`/health` 的 `models` 应从 21 变 27；
再跑一次 `node scripts/cache-hit.mjs --hours 24` 复核命中率口径。

---

## 64. 2026-11-15 复核：客户端 0.3.37（车道 5 → 6，v0.1.6）

**触发**：例行扫描。官方更新源 `latest.yml` 从 **0.3.36** 变为 **0.3.37**
（`releaseDate` 2026-11-14T08:08Z；本机装的还是 0.3.36）。这次客户端**真的更新了**，
所以按惯例拆包做 wire protocol 比对。

### 64.1 结论：协议面只有车道一处变更

下载 `DeepAI-Code-0.3.37-x64.exe` → 7z 解 NSIS 的 `$PLUGINSDIR/app-64.7z` →
`resources/server.asar` → `apps/server/dist/binCli-BIPvs5sY.mjs`（14.8 MB），与
0.3.36 的 `binCli-Dlwr1V0p.mjs` 做全量 diff：**27 个 hunk / 296 行**，其中

| 区域 | 0.3.37 的差异 | 是否协议面 |
| --- | --- | --- |
| `DEEPAI_LANE_HEADERS` | `X-DeepAI-Code-Theos: "5"` → **`"6"`** | **是（唯一一处）** |
| `deepAIBeacon` | 未改；`v=` 仍取打包的 `version$2`（0.3.37） | 否（只是版本号跟着走） |
| `/models` | 新增 `catalogAccountId`：切换账号时目录退回内置快照 | 否 |
| 模型条目 | `thinkingLevelMap` 给 `deepai-cyber` / `muse-ember` 加 `max` / `xhigh` | 否（桌面端下拉） |
| 其它 | 长会话压缩、工具失败去重、Codex 审批、SQLite 索引、trace 默认级别 | 否 |

端点集合、5 个 `X-DeepAI-Code-*` 头、实例号粒度（每进程 `randomBytes(16).hex`）、
机器指纹、签到 / beacon 形态、聊天请求体字段、`/models` 解码全部未变
（pi 运行时仍 1.3.0）。

**2026-11-15 实测**（单账号、单次/格）：

| 端点 | lane 4 | lane 5 | lane 6 | lane 7 |
| --- | --- | --- | --- | --- |
| `GET /deepai_code/models` | 未测 | 200 | **200** | 426 |
| `GET /deepai_code/theos` | 426 | 200 | **200**（`lane_version: 6`） | 未测 |
| `POST /deepai_code/chat/completions` | 未测 | 200 | **200** | 未测 |

**两份目录不一样**：车道 6 把 27 个模型的 `contextWindow` 全部收敛到 **320,000**
（车道 5 仍是各模型的真实上限 1M / 991k / 512k…），`maxTokens` 不变。
`/models` 对旧车道很宽容（5 也 200），所以它**不能**用来判断“当前车道”，
只能判断“某个车道能不能用”。

### 64.2 代码同步

- `deepai.LaneVersion` `5` → `6`，`deepai.AppVersion` `0.3.36` → `0.3.37`；
- **探测顺序重构**：原来的 `var LaneCandidates = {"5","6",…}` 是静态列表，第一项永远
  是旧车道。上游这次同时接受 5 / 6 之后，`DetectLane` 会第一次就命中 5 并
  `SetLane("5")`，而 `CurrentLane()` 又按 `newerLane` 报 6 —— 状态自相矛盾，
  实际请求仍带旧车道、目录也停在旧版本。改成 `laneCandidates()`：
  **编译期车道优先 → 向上猜 `laneGuessAhead` 个 → 再回落到 2**；
- 测试：`TestDetectLanePicksAcceptedLane` 改用 `LaneVersion`；新增
  `TestDetectLaneStartsAtCompiledLane`（所有车道都接受时，只能探测一次且必须是
  编译期车道）；`internal/server/lane_test.go` 的“新车道”场景从 6 改成 7，
  “旧状态文件”场景从 4 改成真实的 5 → 6 升级。

### 64.3 文档

`docs/recon.md` 头部加 0.3.37 banner + §3 头表 / 车道矩阵 / 白盒复核；
`README` 的客户端版本、车道、协议头、模型表上下文列（320k）与心跳版本同步。

### 64.4 客户端升级与清理

用官方安装包静默升级本机桌面端：`0.3.36 → 0.3.37`（sha512 与 `latest.yml` 一致），
安装后 `DeepAI Code.exe` 文件版本为 0.3.37、`resources/app.asar` 时间为
2026-11-14T08:07Z。清理了 0.3.36 / 0.3.37 的安装包与解包目录、`deepai-code-desktop-updater`
缓存里的 `installer.exe`、旧的 0.3.35 / 0.3.36 临时解包，以及含 Cookie 的旧
HAR 临时文件，共约 2.6 GB；`~/.deepai-code` 里的登录凭据和设置保留。

### 64.5 可选项落地

| 项 | 实现 |
| --- | --- |
| `BodyRejected` 文案兜底 | 400 + `code=invalid_request_error` 也按形状拒绝处理（`ChatBodyFallback` 同号重试一次）；其它 400（上下文超限 / 参数错误）不误判 |
| Anthropic `budget_tokens` 新档位 | 4k 以下 low、16k 以下 medium、32k 以下 high、64k 以下 xhigh、再高 max；`output_config.effort` 仍原样透传。2026-11-15 实测上游对 `deepai-cyber` / `muse-ember` / `glm-5.3-flash` 接受六档 |
| `newerLane` 反向场景 | 新增持久化 `Settings.LaneBuild`：写入 `Lane` 时记录当时的编译期车道。`LaneBuild == LaneVersion` 说明探测结果由本次构建验证过，即使比编译值旧也信任；否则仍按 `max(存储值, 编译值)`，避免升级后跑旧车道 |

### 64.6 深度扫描：指纹 / 请求接口 / 工具调用

| 模块 | 发现 | 处理 |
| --- | --- | --- |
| 机器指纹（Linux） | 网关先读 `/sys/class/dmi/id/product_uuid`，固件占位值会返回不稳定指纹；0.3.37 桌面端只读 `/etc/machine-id` → `/var/lib/dbus/machine-id`（32 位小写 hex、非全 0） | 删除 product_uuid 分支，新增 `parseLinuxMachineID` + 用例 |
| Anthropic 工具结果顺序 | `tool_result` 前的文本会先变成 user 消息，插在 assistant(tool_calls) 与 role=tool 之间，违反 OpenAI 顺序 | tool_result 全部先行，文本/图片随后 |
| Anthropic 流式并行工具 | OpenAI 的 `tool_calls[].index` 分片可能交错；原实现把后到分片写进当前打开块 | 按 index 缓冲参数，`Finish()` 时按序一次性发 `input_json_delta` |
| Responses 并行 function_call | 每个 item 单独成 assistant，`function_call_output` 不再紧跟对应 `tool_calls` | 连续 `function_call` 合并进同一条 assistant 的 `tool_calls` |
| Responses 流式输出顺序 | 工具项存 map，`closeTools` 直接遍历导致最终 `response.output` 顺序随机 | 按 `output_index` 排序后发出 |

请求接口与请求头逐项复扫：端点集合、`Api-Key` / 车道 / 实例号 / 机器指纹 /
签到 / beacon 头、普通 Node fetch 头、`/speech_to_text` 的 multipart 形态均与
0.3.37 一致；0.3.37 未新增推理侧请求头或端点。

### 64.7 验证

```text
gofmt -l ./internal ./cmd   无输出
go vet ./...                无输出
go test ./... -count=1      11 个含测试的包全绿
go test -race ./internal/deepai ./internal/server   全绿
测试总数 602 → 614（顶层 458 → 466，子用例 144 → 148）
```

新增用例：`TestBodyRejectedFallsBackToInvalidRequestCode`、
`TestChatBodyRejectedRetriesOnInvalidRequestCode`、`TestDetectLaneStartsAtCompiledLane`、
`TestNewTrustsLowerLaneVerifiedByThisBuild`、`TestNewPrefersCompiledOverProbeFromOlderBuild`、
`TestAnthropicBlockWriterInterleavedToolCalls`、`TestResponsesToChatParallelToolCalls`、
`TestParseLinuxMachineID`，以及 Anthropic effort 两档与 tool_result 顺序子用例。

### 64.8 遗留

- 车道 6 的 320k 是**客户端压缩预算**还是新的服务端上限，暂按上游原样透传；
  若上游恢复各模型真实上限，目录刷新会自动跟上，不需要改代码；
- `budget_tokens → xhigh/max` 的阈值是量级近似（Anthropic 没有标准换算）；
  若上游开始区分档位效果，再按实测调整分界；
- 本机已升级到 0.3.37，但暂无真实进程抓包；下次可直接对比运行中的 `/theos`
  beacon 与包内代码。

---

## 65. 结构治理与 0.3.37 复核收尾（2026-11-15）

**触发**：三项并行任务——拆 `internal/server`、重构 `api.js`、复核未提交的
0.3.37 改动，并补一次 `-race` + 覆盖率基线。

### 65.1 `internal/server` 拆分（第一阶段）

`internal/server` 原来 83 个文件 / 14.6k 行，把路由、协议、管理台、中间件、
静态资源混在同一层。第一阶段只搬**零耦合的叶子**（不碰 `*Server`、不反向依赖）：

| 新包 | 内容 | 行数 | 说明 |
| --- | --- | --- | --- |
| `internal/httpx` | `WriteJSON` / `WriteErr` / `WriteRawJSON` / `DecodeOptionalJSON` / `DecodeJSONRequest` / `ReadBodyWithLimit` / `ContextWithTimeout` / `StatusOf` / `ETagMatches` / `WithGzip`（含 `AcceptGzip`） | 310 | 160 处 `httpx.*` 调用点（编译期校验，纯机械替换）；`etagMatches` 原本在 `admin_api.go` 与资源服务里各一份，现在合并为一份 |
| `internal/server/web` | `embed.FS`（HTML/CSS/JS/图标）+ ETag 指纹 + Content-Type + CSP + 304 协商 | 170 | 资源路径白名单仍留在 `server`（属路由契约）；`web.Read` 兼容旧的 `web/` 前缀 |

结果：`internal/server` 非测试代码 **14.6k → 7.0k 行（83 → 38 个文件）**。
剩下的 38 个文件按域聚成四块，后续按此顺序搬（每步都保持 `*Server` 门面不动）：

1. `metrics`（`metrics.go` + `observability.go` 的计数/直方图核心）——渲染体
   仍读 `Store`，需要先抽出一个只读快照接口；
2. `relay`（`chat.go` / `responses.go` / `anthropic.go` / `stream.go` / `sse.go`）——
   `sseWriter` 与 `Usage` 要先下沉到 `gateway`；
3. `sched`（`probe.go` / `admission.go` / `upstream_policy.go` / `lane.go` /
   `warmup.go`）——依赖 `Server` 的探测信号量与 `quotaWG`；
4. `admin`（`admin*.go`）——依赖 `Store` 最多，留到最后。

### 65.2 `api.js` 重构

原实现把「发请求 → 解析 → 错误归一」写了两遍（首发 / 重试），复杂度 47 集中在
`api()` 一个函数里。拆成 `decodeResponse` / `fetchJSON` / `makeError` /
`isTransient` 后，`api()` 只剩去重、超时与重试编排。顺带修掉重试路径的两个
不一致：401 不再漏掉「清口令 + 回登录页」，英文错误分类在重试路径也生效。
`node --check` 与 `scripts/console-smoke.mjs`（Go 侧 `TestConsoleSmoke`）全过。

### 65.3 0.3.37 改动复核

逐文件看过未提交的 22 个文件（+777/−163），确认以下改动成立：车道 6 与
`laneCandidates` 的「先向上猜、再向下兜底」、`Settings.LaneBuild` 的
「本构建验证过的探测值优先」、Linux 机器指纹只认 systemd machine-id、
`budget_tokens → xhigh/max` 两档、Anthropic `tool_result` 前置、流式
`tool_calls[].index` 缓冲、Responses 并行 `function_call` 合并。

复核中修掉两处：

| 位置 | 问题 | 处理 |
| --- | --- | --- |
| `responses_stream.go` | 只按工具 index 排了 `toolItems`，但 `response.output` 的追加顺序是固定的「文本 → 推理 → 工具」。上游若先发工具、后发正文，最终 `output` 会把文本排在工具前面，与流里报的 `output_index` 矛盾 | `output` 改为 `{index, item}`，`response()` 用 `sortedOutput()` 按 index 排序；新增 `TestResponsesOutputSortedByOutputIndex` |
| `anthropic.go` | 流式出错时也调用 `Finish()`，把只到一半的 `input_json_delta` 当完整工具块发出，客户端解析必败 | 出错路径改为只 `Close()` 当前块；新增 `TestAnthropicBlockWriterCloseKeepsToolsBuffered` |

留作已知项（未改）：

- `HTTPError.BodyRejected()` 现在对任何 `400 + invalid_request_error` 都返回真，
  chat 路径会补形状重试一次。若上游把「上下文超限 / 参数错误」也用这个 code，
  每个真 400 会多打一次上游（`ChatBodyFallback` 只在确实改动了请求体时才重试）。
  目前与实测文案一致，暂按「宁可多一次、不吞新文案」保留；
- Linux 不再回退 `product_uuid`，Alpine / scratch 这类没有 `/etc/machine-id` 的
  容器会拿不到指纹（上游 `machine_required`）。这类部署必须配 `DEEPAI_MACHINE_ID`，
  `docker-compose.yml` 已有该变量。

### 65.4 验证基线

```text
gofmt -l ./internal ./cmd ./main.go ./tasks.go ./env.go   无输出
go vet ./...                                              无输出
go test ./... -count=1                                    10 个含测试的包全绿
go test -race ./... -count=1                              全绿（22.6s）
go test -coverpkg=./internal/... ./...                    84.1%（基线 84.0%）
测试总数 614 → 616（顶层 466 → 468，子用例 148 不变）
```

覆盖率热点（未被覆盖的主要是错误分支）：`deepai/client.go`、`store/store_accounts.go`、
`server/login.go`、`server/metrics.go`、`server/probe.go`。

---

## 66. 2026-11-18 复核：客户端 0.3.41（车道 6 → 7，v0.1.6+）

**触发**：例行扫描。官方更新源 `latest.yml` 从 **0.3.37** 变为 **0.3.41**
（`releaseDate` 2026-11-18T04:27Z；本机当时仍停在 0.3.37）。这次客户端真的更新了，
按惯例拆包做 wire protocol 比对。

### 66.1 结论：推理协议面只有车道一处变更

下载 `DeepAI-Code-0.3.41-x64.exe`（sha512 与 `latest.yml` 一致）→ 7z 解 NSIS 的
`$PLUGINSDIR/app-64.7z` → `resources/server.asar` → `apps/server/dist/binCli-DAkBc9bP.mjs`
（14.8 MB），与 0.3.37 的 `binCli-BIPvs5sY.mjs` 做全量 diff。原始 diff 有 709 个 hunk，
但绝大多数是 pnpm patch hash 与打包分块导致的标识符改号（`format$1 → format$2`）；
归一化后约 45 处真实差异，其中：

| 区域 | 0.3.41 的差异 | 是否协议面 |
| --- | --- | --- |
| `DEEPAI_LANE_HEADERS` | `X-DeepAI-Code-Theos: "6"` → **`"7"`** | **是（唯一一处）** |
| `deepAIBeacon` | 未改；`v=` 仍取打包的 `version$2`（0.3.41） | 否（只是版本号跟着走） |
| `src/deepai/signInDiagnostic.ts` | 新增登录失败分类（dns / tls / proxy / timeout …）与失败 HTML 页 | 否（登录链路） |
| `sessions/save_records` | 新增历史增量快照端点；备份工具输入/输出各截断到 20 KB | 否（云端历史，不进推理） |
| pi 运行时 | 仍 1.3.0；新增 `deepai-diagnostics.mjs`（stderr 崩溃上报）与 Git Bash 探测 | 否 |
| 其它 | Sentry 用户上下文、长会话压缩预算、provider 错误边界、HTTP 观测 | 否 |

端点集合（推理 / 目录 / 配额 / 签到 / 搜索）、5 个 `X-DeepAI-Code-*` 头、
实例号粒度（每进程 `randomBytes(16).hex`）、机器指纹、签到 / beacon 形态、
聊天请求体字段与 `/models` 解码全部未变。

### 66.2 实测：0.3.41 只接受车道 7

单账号、每格一次请求（2026-11-18）：

| 端点 | lane 5 | lane 6 | **lane 7** | lane 8 | lane 9 / 10 |
| --- | --- | --- | --- | --- | --- |
| `GET /deepai_code/models` | 426 | 426 | **200** | 426 | 426 |
| `GET /deepai_code/theos` | 426 | 426 | **200**（`lane_version: 7`） | 426 | 未测 |
| `POST /deepai_code/chat/completions` | 未测 | 426 | **200** | 未测 | 未测 |

与 0.3.37 时代不同，这次旧车道**不再被宽容**：车道 6 的目录 / 配额 / 推理全部 426
`lane_version_unsupported`。也就是说车道 7 是硬门槛，不是“建议值”。

模型目录仍是 **27 个（11 免费 / 16 付费）**，`default` 仍是 `glm-5.3-flash`；
ID、名称、`theosPerRequest`、`maxTokens` 与 11-14 快照完全一致，唯一变化是
`glyph-cluster` 的 `contextWindow` 从 320,000 变成 **256,000**（其余仍 320,000）。

### 66.3 代码同步

- `deepai.LaneVersion` `6` → `7`，`deepai.AppVersion` `0.3.37` → `0.3.41`；
- `types.go` 登记 0.3.41 新增的 `PathSessionsSaveRecords`（`/sessions/save_records`），
  仅用于端点清单，网关仍不实现云端会话同步；
- 测试里的车道锚点：`TestClientSendsRequiredHeaders` 断言 `7`；
  `internal/server/lane_test.go` 把“探测到更新车道”的场景改成 7 → 8，
  “旧状态文件”场景改成真实的 6 → 7 升级；
- 其余模块（请求头、机器指纹、签到、模型解析、协议翻译）无需改代码：
  车道探测从 6 改成 7 即可，候选序列仍是“编译期车道优先 → 向上猜 → 向下兜底”。

### 66.4 验证

```text
gofmt -l ./internal ./cmd ./main.go ./tasks.go ./env.go   无输出
go vet ./...                        无输出
go test ./... -count=1              10 个含测试的包全绿
go test -race ./internal/deepai ./internal/server  全绿
go test ./... -list '^Test' | grep -c  468 个顶层用例（总数仍 616）
```

### 66.5 客户端升级与清理

用官方安装包静默升级本机桌面端：`0.3.37 → 0.3.41`（sha512 与 `latest.yml` 一致）。
安装后 `DeepAI Code.exe` 文件版本 0.3.41、`resources/app.asar` 时间
2026-11-18T12:27Z、`t3codeCommitHash` `937fcf1858f1`；`~/.deepai-code` 里的登录凭据
与设置保留。

清理了旧安装包、解包目录、`deepai-code-desktop-updater` 缓存里的 `installer.exe`，
以及 `/f/tmp` 下残留的 0.3.41 下载/解包产物和旧网关二进制，共约 1.5 GB。

### 66.6 遗留

- 车道 7 的目录 `glyph-cluster` 为何单独回到 256k 未知，网关按上游原样透传，
  上游再变时目录刷新会自动跟上；
- 本机仍无真实进程抓包；下次可直接对比运行中的 `/theos` beacon 与包内代码。

---

## 67. 2026-11-19 巡检：上游放宽车道门槛 + 协议修补（v0.1.8）

**触发**：例行扫描。官方更新源 `latest.yml` 仍是 **0.3.41**（`releaseDate`
2026-11-18T04:27Z，sha512 与 §66 记录一致），本机桌面端也停在 0.3.41 ——
**客户端没有更新**。但用单账号复跑车道矩阵时发现**上游服务端行为变了**。

### 67.1 结论：车道门槛从「只接受 7」放宽为「≤7 全接受」

单账号、每格一次请求（2026-11-19）：

| 端点 | lane 2 | 4 | 5 | 6 | **7** | 8 |
| --- | --- | --- | --- | --- | --- | --- |
| `GET /deepai_code/models` | 200 | 200 | 200 | 200 | **200** | 426 |
| `GET /deepai_code/theos` | 200 | 200 | 200 | 200 | **200** | 426 |
| `POST .../chat/completions` | 未测 | 未测 | 200 | 200 | **200** | 未测 |

与 §66.2（0.3.41 发布当天只有 lane 7 通过）相比，硬门槛只维持了一天。其余观察：

- `/theos` **无论请求发几都回 `lane_version: 7`** —— 这是服务端当前车道，
  不是对请求车道的回显；
- `/models` 仍强制 `Api-Key`（不带 → 401 `auth_required`），未变；
- **车道 5 / 6 / 7 的目录逐字段一致**（27 个模型零差异，`glyph-cluster` 256k、
  其余 320k）：0.3.37 时代的分车道上下文差异已消失；
- 前缀缓存确实生效：同一段 2,687 token 前缀第二次调用 `cached_tokens=2560`；
  且 `prompt_cache_key` 会**分区**缓存（换 key 立即 miss）。

**对网关的影响**：编译期车道 7 仍被接受，不需要改协议面。但两件事必须记下来：

1. 「旧车道一律 426」的安全网没有了 —— 发旧车道也能跑通，所以**请求成功不再
   证明车道是对的**；
2. 车道探测（打 `/models`）从此只能回答「这一档能用」，再也分不出当前车道，
   也发现不了上游已经抬到 8。

### 67.2 缓存用量：三处丢弃点

上游的 `prompt_tokens_details.cached_tokens` 一直都有（**流式末帧也带**，不需要
`stream_options.include_usage`；2026-11-19 实测确认），`ParseUsage` 也解析了，
但三个出口把它丢了：

| 位置 | 问题 | 处理 |
| --- | --- | --- |
| `gateway/responses_translate.go` | `input_tokens_details.cached_tokens` 写死 0 | 改为 `usage.CachedTokens` |
| `server/responses_stream.go` | 同上（流式 `response.completed`） | 同上 |
| `gateway/anthropic_translate.go` | `usage` 只有 input/output，没有缓存字段 | 新增 `AnthropicUsage`：`input_tokens` 只算未命中部分，命中量进 `cache_read_input_tokens`，并补 `cache_creation_input_tokens: 0` |

Anthropic 的语义是 `input_tokens` 为「未命中缓存」的输入、命中量单列，所以这里
对上游的 `prompt_tokens` 做减法，保证 `input + cache_read` 仍等于上下文长度。

### 67.3 Anthropic 流式出错即终止

`streamAnthropic` 出错时先发 `error`，之后**仍然补发 `message_delta` +
`message_stop`**（`stop_reason` 被写成 `end_turn`）。Anthropic 的事件模型里
`error` 是终止事件：多发的 `message_delta` 会把一次中途失败的流派告成正常结束，
客户端可能把只到一半的工具调用当成功。现在出错分支发完 `error` 直接收尾。

### 67.4 车道漂移观测（不再依赖探测）

- `deepai.Client.LaneHook`：`/theos` 成功解析出 `lane_version` 时回调
  （直连与代理桶的 Client 都挂上）；
- `Server.noteUpstreamLane` 记下上游车道，只在数值变化时留痕；
  `UpstreamLane()` / `LaneDrift()` 对外暴露；
- `/health` 增 `lane` / `lane_compiled` / `lane_upstream` / `lane_drift`；
  `/admin/api/overview` 同名字段；`/metrics` 增 `gateway_lane{source=compiled}`
  与 `gateway_upstream_lane`；控制台「运行健康」多一张「上游车道」小卡，
  漂移 > 0 时标黄提示升级；
- **不自动换车道**：lane 8 的请求体形状没有白盒复核过，自动跳等于拿协议面赌。

### 67.5 会话粘性真正落到账号

`affinity`（`X-Session-Affinity` / `prompt_cache_key`）此前只作为请求头透传给上游，
选号仍然只看分组。几百个号的池子里，同一会话的连续请求会落到不同账号上，而前缀
缓存是按前缀分区的（见 §67.1 末条）—— 换号就等于每次都冷启动。

| 层 | 改动 |
| --- | --- |
| `internal/pool` | 新增导出的 `Scheduler.Eligible`（启用 / 未拦截 / 额度未用尽 / 分组匹配），`PickFiltered` 复用它 |
| `internal/store` | 新增 `PreferredAccount(id, group)`：一次读锁 + 单账号拷贝，不可调度时返回 nil |
| `internal/server/sticky.go` | affinity → 账号绑定表（TTL 10 分钟、上限 2048，超限先回收过期再整表清空） |
| `internal/server/accounts.go` | `pickFreeAccount(group, prefer)` 先试绑定号，忙/不可用静默回退 |
| `internal/server/upstream.go` | 只在**首次尝试**用绑定；2xx 后 `bindSticky`；拦截 / 额度用尽时 `dropSticky` |
| `internal/server/request.go` | 新增 `anthropicAffinity`：Claude Code 不发会话头，用「模型 + system + tools」的稳定哈希派生（不含 messages 正文，否则每轮都变） |

粘性永远不是硬约束：绑定号并发已满、被拦、额度用尽、或超过 TTL 都会回退常规轮询。

### 67.6 验证（首轮）

```text
gofmt -l ./internal ./cmd ./main.go ./tasks.go ./env.go   无输出
go vet ./...                                              无输出
go test ./... -count=1                                    11 个含测试的包全绿
go test -race ./internal/server ./internal/store ./internal/pool ./internal/gateway  全绿
node --input-type=module --check（全部 JS） + console-smoke.mjs  通过
顶层用例 468 → 479（+11）
```

新增用例：`TestAnthropicStreamErrorOmitsTerminalEvents`、
`TestResponsesStreamCachedTokens`、`TestAnthropicUsageCarriesCacheTokens`、
`TestChatToAnthropicMessageCachedUsage`、`TestChatToResponsesObjectCachedTokens`、
`TestStickyPickPrefersBoundAccount`、`TestStickyDropsOnBlockAndExpiry`、
`TestStickyTableBounded`、`TestUpstreamLaneDrift`、`TestAnthropicAffinityDerivation`、
`TestPreferredAccountHonorsEligibility`；`TestMetricsEndpointExposition` /
`TestOverviewIncludesRuntimeHealth` 补了车道字段断言。

### 67.7 遗留项收尾（同日）

| 遗留 | 处理 |
| --- | --- |
| lane 8 未白盒 | **已复核到现有证据的尽头**：本机 0.3.41 `server.asar` 里只有一个车道字面量 `"X-DeepAI-Code-Theos": "7"`（无 lane 8 代码路径）；实测 lane 8 在 `/models`、`/theos`、`/chat/completions` 全部 426，伪造 `X-DeepAI-Code-Beacon: v=0.3.42` 或换 `User-Agent` 都不改变。→ lane 8 目前既不存在于客户端也不被上游接受，「漂移只告警、不自动换道」是当前唯一正确策略 |
| affinity 只给 Anthropic 派生 | 推广成 `sessionAffinity`：OpenAI `messages` 与 Responses `instructions` / `input` 两种形状共用同一实现；chat / responses / messages 三条入口全部接上。调用方自己给的头或 `prompt_cache_key` 仍然优先 |
| 绑定表不持久化 | 落盘到旁路文件 `<base>-sticky.json`（与主状态文件同一把主密钥封存）：进程内改动只标脏，后台 30s 与退出前各 flush 一次（无改动跳过），启动时载入并剔除过期项；`-seal` 一并封存。不塞进主文件是为了不把「内容未变则跳过」打穿（`docs/optimization-plan-r2.md` §0.4） |
| `dist/` 残留 v0.1.7 产物 | 已清空（发版脚本打包前还会再清一次） |

### 67.8 验证（收尾）

```text
gofmt -l ./internal ./cmd ./main.go ./tasks.go ./env.go   无输出
go vet ./...                                              无输出
go test ./... -count=1                                    11 个含测试的包全绿
go test -race ./internal/server ./internal/store ./internal/pool ./internal/gateway  全绿
node --input-type=module --check（全部 JS） + console-smoke.mjs  通过
顶层用例 468 → 482（+14）
```

新增用例（共 14）：`TestAnthropicStreamErrorOmitsTerminalEvents`、
`TestResponsesStreamCachedTokens`、`TestAnthropicUsageCarriesCacheTokens`、
`TestChatToAnthropicMessageCachedUsage`、`TestChatToResponsesObjectCachedTokens`、
`TestStickyPickPrefersBoundAccount`、`TestStickyDropsOnBlockAndExpiry`、
`TestStickyTableBounded`、`TestStickyPersistsAcrossRestart`、
`TestStickySkipsExpiredOnLoad`、`TestStickySidecarRoundTrip`、
`TestPreferredAccountHonorsEligibility`、`TestUpstreamLaneDrift`、
`TestSessionAffinityDerivation`；`TestMetricsEndpointExposition` /
`TestOverviewIncludesRuntimeHealth` 补了车道字段断言。

---

## 68. 2026-11-19 issue #5：上下文 / 失忆（v0.1.9）

**触发**：线上 issue #5（`Context/amnesia: conversation history not preserved`）。
按“先证伪、再改代码”的顺序查了四层：客户端源码 → 网关翻译层 → 网关路由 → 上游行为。

### 68.1 结论：网关是（也应该继续是）无状态代理

| 层 | 证据 | 结论 |
| --- | --- | --- |
| 桌面端（0.3.41） | `binCli-DAkBc9bP.mjs` 全文 0 处 `previous_response_id`；4 处 `/chat/completions` 调用都是完整 `messages` 数组 | 官方客户端从不链式续接 |
| 网关 chat / messages | 多轮历史逐条透传，只有「补形状兜底」会裁剪白名单字段（`messages` 始终保留） | 不丢历史（新增 3 个回归用例锁定） |
| 网关 responses（合成） | `previous_response_id` / `conversation` / `item_reference` **被静默忽略** | **真 bug**：客户端以为续接成功，模型只看得到本轮 |
| 网关 responses（透传） | `gpt-6-astra` 原样转发 | 能否续接由上游决定，未验证（见下） |
| 上游 `/responses` | 2026-11-19 多次请求均 429 `rate_limit_exceeded`（单发 / 8s 重试） | 链式续接**无实测证据**，不能写进文档当能力 |

### 68.2 修复：不再静默丢上下文

- `gateway.StatefulParam(payload)` 识别三种真正携带状态的形态（空串 / null
  视为未设置，不误伤习惯性填空的客户端）：`previous_response_id`、`conversation`、
  `input[].type == "item_reference"`；
- `ResponsesToChatPayload` 遇到它们直接返回 `*StatefulParamError`；
- `/v1/responses` 合成路径映射成 **400 `unsupported_parameter`**，错误文案点名字段
  并给出两条出路（把完整历史放进 `input` 重发 / 改用透传模型）；
- 透传路径保持原样转发，但留一条 `WARN` 日志，便于事后判断“是不是上游没续接”；
- 指标：`gateway_stateful_requests_total{param=…}` +
  `gateway_stateful_rejected_total{reason="stateless_translation"}`。

顺带把 `responsesInputMessages` 从 `ResponsesToChatPayload` 里抽出来（复杂度
28 → 23），并补上默认分支的注释：`web_search_call` / `code_interpreter_call` 这类
**输出侧**条目本来就不是对话历史，跳过它们不影响用户可见上下文。

### 68.3 可观测性：区分「没发历史」与「丢了历史」

请求日志新增两个**不含正文**的字段：

| 字段 | 含义 | 怎么用 |
| --- | --- | --- |
| `messages` | 本次回喂给上游的消息条数 | 条数为 1 通常说明调用方只发了本轮（典型是想用 `previous_response_id` 续接） |
| `system` | 是否带 system / developer 提示 | 与「上游要求桌面端形状」的 400 对照看 |

控制台日志页新增「消息」列（`12 · sys` 形式，悬停显示完整说明）。JSONL /
`/admin/api/logs` 里同名字段，便于脚本统计。

### 68.4 验证

```text
gofmt / go vet / go test ./... -count=1 / -race（server,store,pool,gateway）
+ node --check（全部 JS）+ console-smoke   全绿
顶层用例 483 → 492（+9）
```

新增用例：`TestStatefulParam`（8 个子用例，覆盖空值变体）、
`TestResponsesToChatRejectsStateful`、`TestResponsesInputMessagesPreservesHistory`、
`TestResponsesStatefulRejectedOnTranslatedModel`、
`TestResponsesStatefulForwardedOnResponsesModel`、`TestChatMultiTurnHistoryPreserved`、
`TestAnthropicMultiTurnToolsPreserved`、`TestShapeFallbackKeepsHistory`、
`TestHistoryStats`；`TestConsoleBackendParity` 改为断言 `countCell` 契约。

### 68.5 对 issue 的回应要点

1. `/responses` 的 `previous_response_id` 确实没实现 —— 现在显式 400，不再假装续接；
2. 客户端需要发完整历史（这与官方客户端行为一致），`/v1/messages`、`/chat/completions`
   的多轮 + 工具历史逐条透传，已补回归用例；
3. `gpt-6-astra` 的透传路径是否支持链式续接，需要上游恢复可用后实测再定
   （当前 429）；文档已注明“未验证”，不把它当能力承诺。

### 68.6 遗留

- 上游 `/responses` 的 `previous_response_id` / `conversation` 行为待实测
  （需要 `gpt-6-astra` 不再 429）；若确认支持，再把「透传 + 会话粘性同号」写进文档；
- 若将来要支持「合成路径的链式续接」，只能由网关自己存响应 → 回放历史（需要
  持久化 + TTL + 同号路由），本次不做：无状态契约已经能覆盖官方客户端；
- 未知 `input` 条目类型仍按「输出侧条目」跳过（`web_search_call` 等），
  若上游将来用条目承载上下文，需要重新评估。

---

## 69. 2026-11-20 客户端 0.3.42 同步复核：协议面零变更（v0.1.10）

**触发**：例行扫描。官方更新源 `latest.yml` 从 **0.3.41** 跳到 **0.3.42**
（`releaseDate` 2026-11-19T07:44:40Z，比 v0.1.9 的发版时间晚 3 分钟，
也就是说 **v0.1.9 从未对 0.3.42 验证过**）。本机安装的仍是 0.3.41，按惯例下载解包做白盒比对。

### 69.1 结论：这一版只有版本号，协议面完全没动

下载 `DeepAI-Code-0.3.42-x64.exe`（489,954,768 B）→ sha512 与 `latest.yml` 逐字节一致
（`C9vGjoOQ…`）→ 7z 解 NSIS 的 `$PLUGINSDIR/app-64.7z` → `resources/server.asar`
→ `apps/server/dist/binCli-zM20e9Xy.mjs`（14.85 MB），与 0.3.41 的
`binCli-DAkBc9bP.mjs` 全量 diff：**312 个 hunk / 733 增 / 483 删**。

按 `//#region` 把 hunk 归到源模块后，**`src/deepai/*.ts` 协议模块 0 hunk**：

| 复核项 | 0.3.41 | 0.3.42 | 判据 |
| --- | --- | --- | --- |
| `DEEPAI_LANE_HEADERS` | `Theos: "7"` + `Instance: randomBytes(16).hex` | **逐字未动** | 字节级 diff |
| `/deepai_code/*` 端点集合 | 推理 / `/models` / `/theos` / 搜索 / `sessions/list`+`save_records` | **完全一致** | 端点字符串集合 diff |
| 聊天请求体 | `model/messages/stream/store/max_completion_tokens/temperature/tools/…` | **未变**（`src/deepai/api.ts` 0 hunk） | 源码级 |
| 5 个 `X-DeepAI-Code-*` 头 / 机器指纹 | — | **未变**（`machineId.ts` 0 hunk） | 源码级 |
| beacon | `v=${version$2};up=…;pi=…` | 同一函数，`version$2` 现在打包成 **0.3.42** | 源码级 |
| 内置 pi 运行时 | `@earendil-works/pi-ai 1.3.0` | **1.3.0**，`openai-completions.js` 字节级一致 | shasum |
| `previous_response_id` / `item_reference` | 0 / 0 | **0 / 0** | 全文 grep |

312 个 hunk 全在协议面之外，和 release notes 对得上：

| 区域 | hunk 数 | 内容 | 是否协议面 |
| --- | ---: | --- | --- |
| `orchestration-v2/Orchestrator.ts` | 260 | Full access 工具调用不中断、subagent 跨模型委派（「用户点名付费模型才允许」）、`editedByAgent` / `creationSource` 来源标记 | 否 |
| `provider-pi`（`rpc.ts` / `adapter.ts` / `mcpExtensionSource.ts`） | 13 | pi 进程退出码 143 / `0x40010004` 不再报 crash、审批摘要文案、MCP 扩展生成 | 否 |
| `shared/`、`config.ts`、`processRunner.ts`、`vcs/`、`sourceControl/` | ~10 | 日志 / 状态目录 `chmod 0700`、`PROJECT_FOLDER_COMMANDS`（git/gh/glab…）改按绝对路径 spawn | 否 |
| `cloud/*`、`productCapabilities.ts`、`binCli.ts` | 5 | `hostSelfUpdate` / `cliReleaseDownload` 能力开关、`boot-service` 判定、产物名 | 否 |
| `src/http.ts` | 2 | 本地 server 的 Origin 白名单、`wsTicket` / `token` 查询参数不追踪 | 否（本地回环，不是上游） |
| `deepai/DeepAIPiConnection.ts` | 1 | 写 pi 的 `models.json` 时 `apiKey` 改成占位符 `"$T3_DEEPAI_TOKEN"`（由 pi 进程从环境变量取） | 否（客户端内部） |
| `deepai/DeepAIApprovalReview.ts` | 1 | 审批上下文只收真人来源的用户消息 | 否 |
| `RunExecutionService.ts` | 1 | 新增 `EXPECTED_DEEPAI_REFUSAL` 正则，把 `theos_exhausted` / `rate_limit_exceeded` / `lane_version_unsupported` 等**预期上游拒绝**从 Sentry 上报里剔除 | 佐证（见下） |

最后一条值得记：0.3.42 把 `lane_version_unsupported` 明确列为「预期内的上游拒绝」，
说明**旧车道 426 仍是上游的标准拒绝方式**，与 §67 的车道漂移观测口径一致。

### 69.2 决策：只跟心跳版本号，协议逻辑不动

- `deepai.AppVersion` 0.3.41 → **0.3.42**（`/theos` 心跳 `v=` 自报；桌面端同源取自打包版本）；
- `deepai.LaneVersion` 保持 **7**（0.3.42 仍是 `Theos: "7"`，没有抬到 8；
  `check_in` 响应里 `lane_version < 7` 才走 legacy 分支，逻辑也未变）；
- 端点 / 请求头 / 请求体 / 指纹 / 签到形态一律不动 —— 没有证据支持改动，
  改了反而会与桌面端分叉。

### 69.3 issue #5 的连带结论

`docs/recon.md` §2.3 的判据在 0.3.42 上重跑了一遍：仍然是 **0 处 `previous_response_id`**，
`/chat/completions` 的 4 个调用点没动，pi 运行时的 `openai-completions.js` 字节级一致。
→ 「客户端每轮发完整历史、网关是无状态代理」这个契约在 0.3.42 上没有变化，
v0.1.9 的修法（合成路径 400 `unsupported_parameter` + `messages`/`system` 观测）继续有效。
上游 `/responses` 的链式续接**仍无实测**（`gpt-6-astra` 依旧 429），维持「未验证」措辞。

### 69.4 验证

```text
gofmt / go vet / go build ./... / go test ./... -count=1
+ node --check（全部 JS）+ console-smoke
```

改动面只有常量 + 注释 + 文档（无逻辑改动），用例数不变（492）。

### 69.5 遗留

- 0.3.42 起客户端进入「功能迭代」节奏（Full access / subagent），协议面可能继续不动，
  但**每次发版仍要复核 `DEEPAI_LANE_HEADERS` 与端点集合**这两处，其余可只看 hunk 归属；
- 车道 8 仍是黑盒：`/theos` 的 `lane_version` 是目前唯一能发现上游抬车道的信号；
- 上游 `/responses` 链式续接待 `gpt-6-astra` 恢复后实测（同 §68.6）。

---

## 70. 2026-11-20 模型目录复核 + 兜底条目修正（v0.1.11）

**触发**：客户端升到 0.3.42 后顺手核对「文档里的模型表还准不准」。用桌面端凭据直打
`GET https://api.deepai.org/deepai_code/models`（`Api-Key` + `Theos: 7` + `Instance`），
拿到 27 个条目，与 README 的模型表做**逐字段**比对。

### 70.1 结论：文档准确，只有一处代码里的过期值

| 检查项 | 结果 |
| --- | --- |
| 模型数量 / 免费·付费比 | 27 / 11·16 —— 与 README 一致 |
| ID / 名称 / `contextWindow` / `maxTokens` / `theosPerRequest` | 27 条**逐字段零差异**（`default` 仍 `glm-5.3-flash`） |
| 纯文本模型清单 | `deepai-cyber` / `glm-5.3` / `glyph-cluster` / `solar-mini-4` / `minimax-m3` —— 与 README 一致 |
| `api: openai-responses` | 仅 `gpt-6-astra` —— 一致 |
| `theosPerSecond`（按秒计费） | 仍未下发 —— 一致 |
| 字段并集 | 仍是 `id,name,reasoning,input,contextWindow,maxTokens,premier,theosPerRequest,api`，无新增字段 |
| 内置别名数量 | 13 个，全部指向默认免费模型 —— 与 README 一致 |
| **内置兜底条目 `deepai.DefaultModelEntry()`** | ❌ `contextWindow: 1,048,576`，线上是 **320,000** |

只有最后一行是错的。兜底条目用在「首次启动还没拉到目录」与「目录刷新失败」两种情形：
`/v1/models` 此时只回这一条，客户端会按它算上下文预算 —— 写 1M 就是让客户端组一个
远超上游上限（320k）的请求，最后被上游拒。§39 当时只修了 README 的表，漏了代码。

### 70.2 改动

- `internal/deepai/types.go`：`DefaultModelEntry()` 的 `ContextWindow` 1,048,576 → **320,000**，
  补 `TheosPerRequest: "0"`（线上免费），注释写清字段来源日期与「值必须与上游一致」的理由；
- `internal/deepai/types_test.go`：`TestDefaultModelEntry` 从「大于 0」改为**锁死线上值**
  （ctx 320,000 / maxTokens 131,072 / theos `"0"`），下次上游变动会在测试里炸出来；
- `README.md`：模型表补「2026-11-20 复核逐字段零差异」、启动日志示例的「18 个模型」改 27、
  新增一条「内置兜底条目与线上对齐」的说明；
- `docs/recon.md` §2：补 2026-11-20 目录复核段（27 条逐字段一致、字段并集未变）；
- `docs/model-fingerprint-2026-11-10.md`：注明目录自 11-14 起未变，遗漏的 6 个模型范围没变。

### 70.3 验证

```text
gofmt / go vet / go build ./... / go test ./... -count=1
+ node --check（全部 JS）
```

`TestDefaultModelEntry` 改为值断言后仍绿；顶层用例 492 → 492（改断言，不加用例）。

### 70.4 遗留

- `gpt-oss-120b` 仍由客户端主动过滤、网关不展示（上游目录里本来也没有）；
- `crouton-alpha` 已下线，只保留在 §40 / `docs/lessons.md` 的历史记录里；
- 6 个 11-14 新增的模型仍无指纹实测（要花 Theos，非必要不做）。

---

## 71. 2026-11-20 `/v1/responses` 歷史暫存复核：配對、預算、去重與容量

一輪針對「伺服端歷史暫存」（§68 引入、`response_history.go`）的复核。
七處問題全部有可重現的失敗形態，逐條記下根因 → 決策 → 驗證。

### 71.1 根因與決策

| # | 根因 | 失敗形態 | 決策 |
| --- | --- | --- | --- |
| 1 | 裁剪按 item 邊界切，`function_call` 與 `function_call_output` 被分到兩側 | gateway 把 output 翻成 `role:tool`，上游要求它緊跟帶 `tool_calls` 的 assistant → **歷史一被裁，之後每輪 400** | 新增 `dropOrphanToolOutputs`：位置掃描（訊息項即重置 active 集合），不是全局 id 集合——插入的說明訊息同樣打斷鏈路 |
| 2 | 說明訊息自身 token 未計入預算 | 裁剪結果剛好超限 → `replay` 誤判「壓不下去」，把本來能續接的請求回 400 | `avail = budget - itemApproxTokens(marker)`，先扣再選尾段 |
| 3 | `tools` 定義未計入上下文 | 幾十個 function schema 低估幾千 token，剛好超限的請求穿過檢查、由上游靜默截斷 | `fixedTokens = instructions + tools`，錯誤訊息改稱「請求（歷史 + 工具定義）」 |
| 4 | `max_output_tokens` 沒有預留輸出預算 | 歷史貼著上限時上游只能截斷歷史（失憶）或超額 | `total + reserve > limit` 即 400，訊息註明「已為 max_output_tokens 預留 N tokens」；`truncation:auto` 的預算同步扣除 |
| 5 | 客戶端同時送 `previous_response_id` 與完整 `input` 時，基底被拼兩次 | token 直接翻倍，更快撞上限 | `hasHistoryPrefix` 逐項深比較：`input` 以重組出的歷史為前綴就不再補基底（保守：只認「完整重送」，部分重送仍會重複） |
| 6 | `effectiveContextWindow` 每輪重放都 `json.Unmarshal` 一次環境變數 | 純 CPU 浪費在熱路徑上 | 以「原始字串」為 key 的單槽緩存：改環境變數（含 `t.Setenv`）自動失效，不需要重啟 |
| 7 | 每輪都存整條歷史（O(輪數²)），容量用 `json.Marshal` 量體積 | 長對話記憶體平方增長；每次寫入多一次全量序列化 | 只存增量 + `parent` 鏈；每 8 輪存一份檢查點。容量改為結構走訪估算（`jsonBytesOf`，不分配、不序列化） |

第 7 條的取捨寫清楚：

- **記憶體**：鏈長 n 時舊版約 n²/2 份 item，現在約 n 份增量 + n²/(2×8) 份檢查點 ≈ 16 倍改善；
- **韌性**：檢查點就是為了「父條目被淘汰」——`chain` 遇到帶快照的條目即停，不再因更早的祖先被淘汰而判定斷鏈；
- **明確失敗**：鏈上真的缺一環（TTL/淘汰且無檢查點）時回 400 `unsupported_parameter`，**不送半截歷史**——後者正是「靜默失憶」。

### 71.2 順帶修掉的熱路徑問題

- `get()` 的深拷貝移到鎖外：一條 300k token 的歷史 JSON 往返要幾十毫秒，放在全局鎖裡會讓所有 `/v1/responses` 排隊（條目發布後不再改寫，鎖外讀安全）；
- `replay` 只算一遍 `itemCosts` 傳給 `truncateHistoryWithCosts`，不再對同一批 item 重複序列化。

### 71.3 驗證

```text
gofmt -l . ; go vet ./... ; go build ./...
go test -count=1 ./...                       # 12 个包全绿
go test -race -count=1 ./internal/server ./internal/deepai ./internal/store
```

新增 9 个顶层用例，其中 6 个在旧实现上会红：

- `TestTruncateHistoryDropsOrphanToolOutputs`（孤兒 output 被丟 / 成對調用不被誤刪）
- `TestTruncateHistoryMarkerFitsBudget`
- `TestResponsesReplayCountsTools`（tools 挤破窗口 → 400）
- `TestResponsesFullInputWithPrevIDNotDuplicated`（暗號只出現一次）
- `TestResponsesReplayReservesMaxOutputTokens`（400 訊息含 `max_output_tokens`，對照組 200）
- `TestResponsesHistoryChainCompact`（5 輪 × 2k filler：佔用 < 16k，全量存會 ~30k）
- `TestResponsesHistoryCheckpointSurvivesEviction`（摘掉最舊三條仍可續接）
- `TestResponsesHistoryBrokenChainIsExplicit`（鏈斷 → 400 且不上游）
- `TestContextWindowOverridesCached`（同一份環境變數命中緩存，改值即失效）

### 71.4 遗留

- `max_output_tokens` 只在重放路径检查（合成路径目前没有统一的窗口检查点）。
- `remember` 仍对 output 做一次深拷贝（回應物件可能被后续改写），这一份保留。

### 71.5 结构搬迁（PR-1）：`internal/respstate`

按 `docs/server-split-plan.md` 的 PR-1 把整块歷史暫存搬出 `internal/server`：

| 项 | 内容 |
| --- | --- |
| 搬出 | `internal/server/response_history.go`（474 行）→ `internal/respstate/history.go`（774 行，含新逻辑） |
| 导出面 | `Store` / `Turn` / `Outcome`（`OK` `NotFound` `TooLong`）/ `New` / `NewFromEnv` / `Remember` / `Replay` / `Len` / `InputItems` / `EffectiveContextWindow` / `ItemApproxTokens` |
| 依赖方向 | `respstate → gateway`（仅取值工具），**不依赖 `internal/server`**，可脱离 HTTP 单测 |
| 测试拆分 | 单元用例（裁剪 / 估算 / 窗口 / 容量 / 链与检查点）搬进 `internal/respstate/history_test.go`（15 个）；HTTP 端到端留在 `internal/server`（11 个） |
| 内核变化 | `Server.history *respstate.Store`；`responses.go` 只改 6 处调用；`accounts.go` 无改动 |

搬迁时顺手删掉两个因重构而**再无生产调用**的符号：`Store.get`（`Replay` 改走 `chain` 后无人使用）
与 `truncateHistory` 薄包装（合并进 `truncateHistoryWithCosts`），避免留下“只有测试在用”的死代码。

数字：`internal/server` 非测试代码 8,008 → **7,557** 行（文件 40 → 39）；
`internal/respstate` 774 + 525 行测试。

### 71.6 部分重送的去重（后缀重叠）

上一轮只处理“完整重送”：客户只带**歷史尾段** + `previous_response_id` 时仍会重复。
现在改为按**最大后缀重叠**去重（`historyOverlap`）：

- 重疊必須貼住 base 末尾（`k = len(base)-j` 且 `k <= len(in)`），因此不会把「新回合里重复的同一句话」误判为重送：
  base 末项是上一轮助手输出、in 首项是 user 讯息，`k=1` 误配窗口极窄；
- 由前往后扫，第一个命中即最大重疊（完整重送 `k=len(base)` 与前缀判定等价）；
- 成本两道限：首项比对最多走一遍 base，整段验证最多 16 次；
- 合并式统一为 `base[:len(base)-k] + in`（`k=0` 时恰好是完整基底）。

用例：`TestHistoryOverlap`（完整/部分/新回合/重复文字不误判）、
`TestHistoryReplayDedupesResentHistory`（三种输入都得到 5 项，而不是 7 项）、
`TestResponsesPartialInputWithPrevIDNotDuplicated`（HTTP 级：暗号保留且 “turn 2” 只出现一次）。

---

## 72. 2026-11-20 结构治理 PR-2：抽出 `internal/guard`（限流 / 口令退避 / CORS）

按 `docs/server-split-plan.md` 的 PR-2 落地。与 §71 不同，这一条不是修 bug，
是**把准入层从 `internal/server` 里切出去**——它是包内少数「只依赖 Store 设置 +
标准库」的接缝，也是唯一能被单独压测/单测的安全层。

### 72.1 边界与导出面

| 新包文件 | 行 | 导出 | 来源 |
| --- | --- | --- | --- |
| `guard/limiter.go` | 193 | `Limiter` / `NewLimiter` / `Allow` / `Gate` / `RateConfig` / `KeyID` / `WriteRateLimited` | `server/ratelimit.go` |
| `guard/adminauth.go` | 142 | `AdminGuard` / `NewAdminGuard` / `Blocked` / `Failure` / `Success` / `BackoffPolicy` / `DefaultBackoffPolicy` / `ClientIP` / `FreeAttempts` | `server/authguard.go` |
| `guard/cors.go` | 91 | `Origin` / `InAllowList` / `WriteHeaders` / `IsLoopbackAddr` | `server/cors.go` |

判定逻辑全部变成**纯函数/纯内存态**：设置由调用方传入（`RateConfig`、`configured`
字符串、`BackoffPolicy`），包内不读 `store.Store`，也不碰路由表。

### 72.2 保留的胶水（server 侧 104 行）

| 文件 | 行 | 职责 |
| --- | --- | --- |
| `server/ratelimit.go` | 21 | `rateLimitGate(key)`：把设置翻译成 `guard.RateConfig` 后调 `Limiter.Gate` |
| `server/authguard.go` | 57 | `adminGuardPolicy`（注入 `adminGuardBase`）/ `checkAdminThrottle`（429 + `Retry-After`）/ 两个 `noteAdminAuth*`（失败日志） |
| `server/cors.go` | 26 | `withCORS` 中间件：取设置 → `guard.Origin` → `guard.WriteHeaders` |

顺带消掉一处重复实现：`adminSameOrigin` 里手写的「逗号分隔允许列表 + 丢通配符」循环
与 `corsOrigin` 里的完全同构，现在统一走 `guard.InAllowList`。
`observability.go` 的访问日志把 `clientIP` 换成 `guard.ClientIP`。

**行为零变更**：CORS 响应头顺序与取值、429 文案与 `Retry-After`（≥1s）、退避曲线
（5 次免费 → base×2ⁿ 封顶 30s）、`adminGuardBase` 测试注入点全部保持原样。

### 72.3 测试迁移

- 搬进 `internal/guard`：`TestTokenBucketRefill`、`TestTokenBucketSweepsIdleEntries`
  （改造为公开 API：`NewLimiter` / `Allow`），另新增 11 个单测 —— 令牌桶补充、
  `Gate` 并发闸门、429 头与响应体、退避曲线与封顶、按 IP 隔离、`BackoffPolicy`
  归一化、`ClientIP`、CORS 默认/列表/通配符/响应头、回环判定；
- **原地不动**：`TestRateLimitPerKey`、`TestKeyConcurrencyLimit`、`TestRateLimitSettingsRoundTrip`、
  `TestAdminPasswordThrottle*`、`TestCORSDefaultsToLoopback` —— 它们是 HTTP 级行为门槛，
  拆包不该顺带改断言。

### 72.4 验证与数字

```text
gofmt -l . ; go vet ./... ; go build ./...
go test -count=1 ./...                    # 12 个包全绿（新增 internal/guard）
go test -race -count=1 ./internal/guard ./internal/server
```

| 指标 | 变化 |
| --- | --- |
| `internal/server` 非测试 | 7,557 → **7,226** 行（-331） |
| `internal/server` 文件 | 39（删 3 个，新增 3 个胶水） |
| `internal/guard` | 426 行 + 311 行测试（13 个用例） |
| 反向依赖 | 无（`go list -deps ./internal/guard` 不含 `internal/server`） |

### 72.5 遗留

- `internal/httpx` 直接依赖 `internal/store`（为读设置？），所以 `guard` 的**传递**依赖里
  仍然会出现 `store`/`pool`；直接依赖只有 `deepai` + `httpx`。这层隐式依赖值得单独收一次。
- 下一步按计划是 **PR-3 `internal/observe`**（`metrics.go` + `observability.go`，688 行），
  前置动作是先把 `withObservability` / `handleMetrics` / `poolSnapshot` 改成窄接口。

---

## 73. 2026-11-20 结构治理 PR-3：抽出 `internal/observe`（指标 / 中间件）

按 `docs/server-split-plan.md` 的 PR-3 落地。原计划的前置动作是「把
`withObservability` / `handleMetrics` / `poolSnapshot` 改成窄接口」，实际落地时
发现**比接口更窄的做法**就够：

- `Middleware(m *Metrics, next http.Handler)` —— 中间件只依赖 `*Metrics`，连 Server 都不需要；
- `handleMetrics` 需要的号池/日志/车道数字用**值结构** `PromExtra` 传进去，
  比定义 `LaneSource` / `PoolSnapshotSource` 两个接口更窄（不用 mock、不暴露方法集）；
- `poolSnapshot()` 仍留在 server（要 `store` + 额度策略），返回 `observe.PoolSnapshot`。

### 73.1 边界与文件

| 新包文件 | 行 | 内容 |
| --- | --- | --- |
| `observe/metrics.go` | 379 | `Metrics`（计数器 + 定桶直方图）、`Snapshot` / `MetricsSnapshot`、`HistogramView`、`QuantileMs` / `LatencySummary`、`EndpointLabel` |
| `observe/exposition.go` | 155 | `WritePrometheus`（Prometheus 文本格式）、`PromExtra`、`PoolSnapshot`、直方图序列化 |
| `observe/middleware.go` | 146 | request id、访问日志、`Middleware`、`IsStaticAsset` |

server 只剩 **80 行**装配：`poolSnapshot()`（返回 `observe.PoolSnapshot`）与
`handleMetrics`（方法校验 + 组装 `PromExtra` + 写响应头）。

**直接依赖只有标准库 + `internal/guard`（取来源 IP）+ `internal/logx`**：
`observe` 不认识 store / 号池 / 协议层，`go list -deps` 确认无反向依赖。

### 73.2 顺带清掉的死代码

`metrics.upstreamLane` 是「只在 `noteUpstreamLane` 里写、从未被读」的镜像：
`/metrics` 的 `gateway_upstream_lane` 一直取的是 `Server.UpstreamLane()`（权威值）。
搬迁时删掉这个字段与 `SetUpstreamLane`，`/metrics` 改由 `PromExtra.UpstreamLane`
取值——口径不变，少一份会漂移的重复状态。

### 73.3 测试迁移

- 搬进 `internal/observe`：`TestHistQuantile`、`TestMetricsRecordsExtras`、
  `TestStaticAssetsSkipAccessLog`（改名为 `TestIsStaticAsset`）；
- 新增：`TestMetricsStatefulAndCheckIn`（状态字段与签到口径）、
  `TestWritePrometheusContract`（指标名 / 标签 / `+Inf` 桶 / 取值，逐条锁定）、
  `TestEndpointLabel`；
- server 侧：`s.metrics.statefulReject.Load()` 这类**内部字段访问**改成
  `s.metrics.Snapshot().Stateful["rejected"]`；签到计数改用 `ObserveCheckIn` 驱动；
  测试里用的 `itoa64` 换成 `strconv.Itoa`。

### 73.4 验证与数字

```text
gofmt -l . ; go vet ./... ; go build ./...
go test -count=1 ./...                       # 13 个包全绿（新增 internal/observe）
go test -race -count=1 ./internal/observe ./internal/server
```

| 指标 | 变化 |
| --- | --- |
| `internal/server` 非测试 | 7,226 → **6,607** 行（-619） |
| `internal/server` 文件 | 39 → **38**（`metrics.go` 整文件删除，`observability.go` 变装配层） |
| `internal/observe` | 680 行 + 178 行测试（6 个用例） |

### 73.5 遗留

- `handleMetrics` 仍直接读 `s.Store.Stats()` / `s.Store.Keys()`：这三个数字很小，
  留在装配层比再抽一层值类型更划算。
- 下一步是 **PR-4 `internal/poolsvc`**（`probe.go` / `enroll.go` / `sticky.go` /
  `proxypool.go` / `accounts.go` / `warmup.go`，约 1,012 行），它要搬并发原语，
  以 `-race` 为硬门槛。

---

## 74. 2026-11-20 结构治理 PR-4：抽出 `internal/poolsvc`（号池运行时）

按 `docs/server-split-plan.md` 的 PR-4 落地，这是四步里唯一搬运**并发原语**的一步。

### 74.1 边界：谁搬走、谁留下

| 搬进 `internal/poolsvc` | 行 | 留在 `internal/server` |
| --- | --- | --- |
| `slots.go` 在途槽位（in-flight / Pick / 响应体归还） | 133 | `pool_errors.go`：`errAllAccountsBusy` / `blockedReason` / `noAccountError` —— 这是**响应文案**，不是调度 |
| `probe.go` 配额探测（去重 / 批量 / 按需 / 后台守护） | 396 | `quotaStaleAfter` 常量（调度与探测共用的阈值口径） |
| `enroll.go` 入池 / 邮箱验证 / 0 额度复探 | 158 | `holdResponseBody`（HTTP 空闲超时） |
| `sticky.go` 会话粘性（affinity → 账号） | 154 | `clientFor`（按代理缓存的客户端工厂，**注入**给 poolsvc） |
| `proxypool.go` 入池代理池 | 38 | `lifecycle.Close`（编排：停后台 → flush 绑定 → 关空闲连接） |
| `warmup.go` 启动预热 | 76 | — |
| `poolsvc.go` Service / Config / Close / Wait | 168 | — |

`Service` 的注入面只有三项：

```go
type Config struct {
    Store     *store.Store
    ClientFor func(*deepai.Account) *deepai.Client // 含代理缓存
    Save      func() error                         // 落盘（server 决定日志策略）
}
```

原计划里 `Pick` 之类的「能力函数」最终没做成回调——它们本来就是 poolsvc 自己的
状态操作，做了反而是把内部逻辑倒着注入回去。

### 74.2 状态迁移

`Server` 从 36 个扁平字段降到 **23 个**：`inflightMu/inflight`、`probeMu/probing/probeSem`、
`quotaWG`、`stopCh/stopOnce`、`stickyMu/sticky/stickyDirty`、`quotaReprobeDelays`、
`enrollPoolOnce/enrollPool` 全部搬进 `Service`，`Server` 只保留 `Pool *poolsvc.Service`。

顺带把 `sleepOrStop` / `stopped()` 一起搬走（它们只服务入池复探的退避睡眠），
`Server.Close` 变成三步编排：`Pool.Close(ctx)` → `Pool.FlushSticky()` → `closeIdleConnections()`。

### 74.3 对外可见的注入点

| 符号 | 用途 |
| --- | --- |
| `QuotaGuardInterval` / `QuotaGuardBatch` | 后台守护节奏（`tasks.go` 直接用） |
| `GuardStaleAfter` / `MaxCheckinBatch` | 过旧阈值 / 单批探测上限 |
| `MaxInFlightPerAccount` / `StickyMax` / `StickyTTL` | 容量与 TTL（控制台与测试引用） |
| `NeedsRefresh` / `SortByDue` / `PositiveQuota` / `AllowanceFromEnroll` | 纯函数，`/health`、overview 与入池共用同一口径 |
| `Probing()` / `InFlight()` / `Bindings()` / `Wait()` | 观测与测试收尾（替代直接摸 `probeMu` / `quotaWG`） |
| `SetQuotaReprobeDelays` | 测试注入毫秒级退避；排查时可临时关掉入池后复探 |

### 74.4 测试迁移

- 机械替换：`s.pickFreeAccount/acquireAccount/releaseAccount/stickyAccount/bindSticky/
  dropSticky/FlushSticky/probeBatch/probeAsync/claimProbe/Wait…` → `s.Pool.*`；
- **内部字段访问**改成公开观测口：`len(s.probing)` → `s.Pool.Probing()`、
  `s.inflightMu/inflight` → `s.Pool.InFlight()`、`s.StickyBindings()` → `s.Pool.Bindings()`；
- 白盒用例搬进 `internal/poolsvc/poolsvc_test.go`：`TestCloseWaitsForProbes`（用
  `quotaWG` 登记一笔假工作）、`TestCloseInterruptsBackoff`（1 小时退避被打断）、
  `TestStickyExpired`（过期绑定顺手清除）；
- 「载入时剔除过期绑定」仍留在 server（它通过旁路文件构造数据），改用
  `poolsvc.StickyTTL` 生成过期时间戳。

### 74.5 验证与数字

```text
gofmt -l . ; go vet ./... ; go build ./...
go test -count=1 ./...                     # 14 个包全绿（新增 internal/poolsvc）
go test -race -count=1 ./internal/poolsvc ./internal/server
```

| 指标 | 变化 |
| --- | --- |
| `internal/server` 非测试 | 6,607 → **5,610** 行（-997） |
| `internal/server` 文件 | 38 → **33**（6 个整文件搬走，新增 1 个错误文案文件） |
| `Server` 字段 | 36 → **23** |
| `internal/poolsvc` | 1,123 行 + 68 行白盒测试 |
| 反向依赖 | 无（`go list -deps ./internal/poolsvc` 不含 `internal/server`） |

### 74.6 遗留

- `admissionWait`（全忙排队上限）仍在 server：它和 HTTP 超时预算绑在一起，属准入策略。
- `clientFor` 的代理缓存仍在 server：poolsvc 只需要一个「按出口取客户端」的函数值。
- PR-5（`relay` / `adminapi`）按计划**暂缓**：拆完的收益主要是包边界好看，
  代价是给 handler 造一个 30+ 字段的 Config。

## 75. 2026-11-20 `/admin/api/state` 三层退役收尾（v0.1.12）

### 75.1 事实基线

`GET /admin/api/state` 曾在一次响应里拍平下发全部账号（603 号约 430KB），
控制台早已改用 `/admin/api/overview`（元信息）+ `/admin/api/accounts`（分页），
前端对它 **0 引用**。响应头自 v0.1.4 起就带 `Deprecation` / `Sunset` /
`Link(successor-version)`，Sunset 日期定为 **2026-05-20**。

本次复核时点 2026-11-20：Sunset 已过去 6 个月，具备走完 RFC 8594 剩余两步的条件。

### 75.2 三个阶段

| 阶段 | 动作 | 目的 |
| --- | --- | --- |
| P1 | 10 处「借端点」的测试改走替代端点；新增 `gateway_deprecated_endpoint_total{path="/admin/api/state"}`；README 补「已弃用的端点」迁移小节 | 让 P3 变成纯删除，并给「还有没有人在用」一个可查询的信号 |
| P2 | 处理器改为 `410 Gone` + 保留 `Sunset`/`Link` 头 + `type=endpoint_removed` 错误信封 | 明确失败而不是静默继续；404 会被误认为拼错路径 |
| P3 | 删除路由 / 处理器 / `stateSunset` / 410 契约用例 / 弃用计数指标；README 改为「已下线」 | 彻底移除 |

### 75.3 为什么 P2 用 410 而不是继续返回数据

继续返回数据会让调用方一直不知道需要迁移，而该端点的成本随号池规模线性增长
（429KB / 603 号，且是同步深拷贝全池）。410 同时说明了「曾经存在」与
「迁移去哪」，比 404 更可行动。

### 75.4 遗留

- `docs/optimization-plan-r2.md` §P0-2 仍按「旧端点保留兼容」描述，属历史记录，
  保留原文（该文记录的是当时的决策）。
- `internal/server/admin_api.go` 的包注释仍提到拆分的动机是「state 一次下发
  全部账号」，属历史说明，保留。

## 76. 2026-11-20 客户端二次复核 + README 过期提示清理（v0.1.12）

### 76.1 复核结论：客户端没有更新

| 复核项 | 值 | 与同日上一轮（0.3.42 复核） |
| --- | --- | --- |
| `latest.yml` `version` | **0.3.42** | 一致 |
| `latest.yml` `releaseDate` | 2026-11-19T07:44:40.553Z | 一致 |
| x64 `sha512` / `size` | `C9vGjoOQ…` / 489,954,768 B | 一致 |
| arm64 `sha512` / `size` | `hry2CPlP…` / 469,900,760 B | 一致（本轮补记 arm64） |
| 本机 `ProductVersion` | 0.3.42.0 | 一致 |

更新源地址来自本机客户端 `resources/app-update.yml`（`provider: generic` →
`https://downloads.deepai.org/deepai-code/releases`）。判据只有 `latest.yml`：
下载页与更新源会不同步（2026-11-10 那次下载页还指着 0.3.30，更新源已是 0.3.32）。

→ `deepai.LaneVersion` 保持 `"7"`、`deepai.AppVersion` 保持 `"0.3.42"`，**代码零改动**。
需要留意的仍是车道：门槛是服务端行为，`/models` 探测已经分辨不出当前车道
（2026-11-19 起 ≤7 全通过），只能看 `/theos` 回的 `lane_version`。

### 76.2 为什么删掉 README 简介下方那段 ℹ️

原文提示 `0.3.19` 曾把推理收窄到 Google/Apple 登录的账号。它记的是**已经被推翻的
临时告警**（2026-11-09 复测解除），却摆在项目简介正下方 —— 读者第一眼看到的是
一个过期异常，而不是网关能做什么。删除不丢信息，事实与处置仍有两处落点：

- `docs/recon.md` §4.1 —— 原始观察、复现命令与解除复测；
- README §1.1「账号策略」行与 §七「已知限制」—— 保留 `403 social_login_required`
  作为运行时行为（网关仍把它当 `blocked` 终态，策略再收紧无需改代码）。

### 76.3 顺带修掉的陈旧索引

README §十一「文档索引」里 `docs/recon.md` 的维护状态写着「最近复核 2026-11-14」，
实际已复核到 2026-11-20（0.3.42 两轮），本轮同步更新；同日把索引表与实际条目
对齐（补 71–76 行与 bullet 列表里的 69–76）。

---

## 77. 2026-11-21 客户端 0.3.43 同步复核：协议面零变更（未发版）

**触发**：例行扫描。官方 `latest.yml` 从 **0.3.42** 跳到 **0.3.43**
（`releaseDate` 2026-11-20T18:52:38Z）—— 比 §76 那次「客户端没有更新」的复核
晚约 19 小时，所以 §76 的结论当时是对的，只是窗口没覆盖到这次发布。

### 77.1 版本核实

| 复核项 | 0.3.42 | 0.3.43 |
| --- | --- | --- |
| `latest.yml` `version` | 0.3.42 | **0.3.43** |
| `releaseDate` | 2026-11-19T07:44Z | **2026-11-20T18:52:38Z** |
| x64 `sha512` / `size` | `C9vGjoOQ…` / 489,954,768 B | `BTu5a5c3…` / **490,140,336 B** |
| arm64 `sha512` / `size` | `hry2CPlP…` / 469,900,760 B | `Ss/jMa5S…` / 470,082,840 B |
| `app.asar` `package.json` | 0.3.42 | **0.3.43**（`t3codeCommitHash: 1dfeffe45dee`） |
| 本机 `ProductVersion` | 0.3.42.0 | 复核时 0.3.42.0（作白盒基线）；复核后已升级到 **0.3.43.0** |

下载 `DeepAI-Code-0.3.43-x64.exe`（490,140,336 B）→ sha512 与 `latest.yml` 逐字节一致
→ 7z 解 NSIS 的 `$PLUGINSDIR/app-64.7z` → `resources/{app,server}.asar`。

### 77.2 结论：协议面仍然零变更，只跟心跳版本号

`server.asar` → `apps/server/dist/binCli-Cr9pebKe.mjs`（14,868,756 B，0.3.42 是
`binCli-zM20e9Xy.mjs` 14,847,501 B），全量 diff **410 hunk / +6430 / −5896**；
按 `//#region` 归属到 1752 个源模块 → **141 个变、1601 个字节级不变**。

| 复核项 | 0.3.42 | 0.3.43 | 判据 |
| --- | --- | --- | --- |
| `DEEPAI_LANE_HEADERS` | `Theos: "7"` + `Instance: randomBytes(16).hex` | **逐字未动** | 字节级 |
| `/deepai_code/*` 端点集合 | 推理 / `/models` / `/theos` / 搜索 / `sessions/*` | **完全一致** | 字面量集合 diff |
| `X-*` 请求头全集 | 47 个 | **集合零差异** | 字面量集合 diff |
| 聊天请求体 | `model/messages/stream/store/max_completion_tokens/…` | **未变** | `api.ts` 仅新增注释 + 错误码助手 |
| beacon `v=` | `v=${version$2};up=…;pi=…;focus=…` | **同一逻辑**，`version$2` 现在报 0.3.43 | 源码级 |
| `previous_response_id` / `item_reference` | 0 / 0 | **0 / 0** | 全库 grep |
| 机器指纹 `machineId.ts` | — | **字节级相同** | region hash |
| 内置 pi 运行时 | `pi-ai 1.3.0` | **1.3.0**，`dist/api/openai-completions.js` sha256 一致 | 解包 `node_modules` |
| `src/provider/model-manifest.json` | — | **字节级相同**（18,849 B） | region hash |

`src/deepai/*` 51 个模块里只有 8 个动：

- **纯压缩器重命名**（无语义）：`DeepAIApprovalReview.ts`（`layer$137→$136`）、
  `DeepAIOptionalProvenance.ts`、`DeepAIPiConnection.ts`、`DeepAIPeerCollaboration.ts`；
- `api.ts`：新增 **ToS 声明注释** + `deepAIFailureCode()`（错误码归因，只进 Sentry
  tag，不上行）；
- `DeepAIAccount.ts`：模型目录缓存进 secret store（`deepai-model-catalog`，按
  `accountId` 校验后再用）、`refreshModels` 前显式 `await deepAIMachineId()`、
  目录刷新与 `/theos` 失败首次上报 Sentry（各只报一次）；
- `localTransport.ts` / `modelTransportPolicy.ts`：本地回环错误体新增 `code`
  （`credentials_unreadable` / `request_unreadable` / `watchdog_idle` /
  `watchdog_total` / `check_in_unavailable`）。

其余 133 个变更模块在协议面之外：orchestration（`ProviderSessionManager`、
`ProviderEventIngestor`、`RunExecutionService`）、ACP / opencode / cursor / pi
provider、PR 与 source control、终端、`auth/http.ts` 的 500 上报，以及
`src/cloud/*` —— 对应 release notes「Fixed connecting to DeepAI cloud workspaces
and remote servers」。

→ 代码只需要把 `deepai.AppVersion` 跟到 **0.3.43**（心跳自报），`LaneVersion`
保持 `"7"`，协议逻辑、请求体、header 集合都不动。

### 77.3 顺带登记：上游开始把 ToS 写进代码

0.3.43 的 `src/deepai/api.ts` 在 `DEEPAI_LANE_HEADERS` 正上方加了注释，援引
DeepAI ToS 第 4 条，明写「这些头与签到是 DeepAI Code 应用自识别用，不允许复制进
其它客户端」。这是**文本声明、不改任何行为**，但要留档：

- 它解释的正是本项目的存在前提（复用本机已登录客户端的链路，面向自己的账号）；
- README §十二 License 已引用该声明，提醒再分发 / 代运营前先确认许可；
- 若后续版本把这类声明升级成行为（例如动态头、更强的指纹或服务端校验），
  应视为协议面变更重做复核，而不是当作文案变化略过。

### 77.4 本轮改动

- `internal/model/types.go`：`AppVersion` 0.3.42 → **0.3.43**，车道注释补 0.3.43 复核；
- 注释版本号同步：`internal/deepai/client_test.go`、`internal/machine/machine.go`、
  `internal/machine/machine_test.go`、`internal/gateway/chatbody.go`；
- `README.md`：应用版本 / 车道复核日期 / 心跳 `v=` / 文档索引；
- `docs/recon.md`：顶部新增 2026-11-21 复核条目，§1 / §2 / §3 / §5.1 / §5.3 的
  【源码级】标签升到 0.3.43，§3 登记 ToS 声明；

### 77.5 本机升级与清理

复核完成后用同一个官方安装包静默升级本机客户端（`DeepAI-Code-0.3.43-x64.exe /S`）：
退出码 0，`DeepAI Code.exe` 的 `ProductVersion` 变为 **0.3.43.0**、`FileVersion` 0.3.43，
`resources/{app,server}.asar` 与安装包内解包产物 sha256 逐字节一致（`server.asar`
`58c3e13a…` / `app.asar` `6271c2eb…`），`server.asar` 内仍是 `binCli-Cr9pebKe.mjs`，
卸载注册项从 `DeepAI Code 0.3.42` 变为 `0.3.43`（单条，无重复项）。

安装目录文件全部被替换（无 0.3.42 时间戳残留，总 1.4 GB），随后清理：
安装包与解包产物（2.3 GB）、空的 updater 缓存目录、上一轮留在 `/f/tmp/asar` 的旧版
`binCli.mjs`（15 MB），以及本轮测试产生的 `console-smoke-*` / `TestAssignMachine*` /
`go-build*` 临时目录。用户数据 `~/.deepai-code`（65 MB）与 Electron 缓存保持不动。

---

## 78. 2026-11-22 客户端 0.3.44 同步复核：协议面零变更（未发版）

**触发**：例行扫描。官方 `latest.yml` 从 **0.3.43** 跳到 **0.3.44**
（`releaseDate` 2026-11-21T22:31:45.367Z），比 §77 那次 0.3.43 复核晚约 28 小时。

### 78.1 版本核实

| 复核项 | 0.3.43 | 0.3.44 |
| --- | --- | --- |
| `latest.yml` `version` | 0.3.43 | **0.3.44** |
| `releaseDate` | 2026-11-20T18:52Z | **2026-11-21T22:31:45Z** |
| x64 `sha512` / `size` | `BTu5a5c3…` / 490,140,336 B | `haSxCvh0…` / **490,345,232 B** |
| arm64 `sha512` / `size` | `Ss/jMa5S…` / 470,082,840 B | `ZGe5HxI2…` / **470,274,560 B** |
| `app.asar` `package.json` | 0.3.43 | **0.3.44**（`t3codeCommitHash: e8800767e0c4`） |
| 本机 `ProductVersion` | 0.3.43.0 | 复核时 0.3.43.0；复核后已升级到 **0.3.44.0** |

下载 `DeepAI-Code-0.3.44-x64.exe`（490,345,232 B）→ sha512 与 `latest.yml` 逐字节一致
→ 7z 解 NSIS 的 `$PLUGINSDIR/app-64.7z` → `resources/{app,server}.asar`。

release notes 报的是「Windows / Linux 启动可靠性、慢网下的模型目录刷新、拖拽代码
选择外出崩溃、重复布局更新导致卡顿」四项，全部在客户端内部。

### 78.2 结论：协议面仍然零变更，只跟心跳版本号

`server.asar` → `apps/server/dist/binCli-B9W8M09_.mjs`（14,870,582 B，0.3.43 是
`binCli-Cr9pebKe.mjs` 14,868,756 B），全量 diff 只有 **13 hunk / +65 / −22**；
按 `//#region` 归属到 1751 个源模块 → **9 个变、1742 个字节级不变**。

| 复核项 | 0.3.43 | 0.3.44 | 判据 |
| --- | --- | --- | --- |
| `DEEPAI_LANE_HEADERS` | `Theos: "7"` + `Instance: randomBytes(16).hex` | **逐字未动** | 字节级 |
| `/deepai_code/*` 端点集合 | 推理 / `/models` / `/theos` / 搜索 / `sessions/*` | **完全一致** | 字面量集合 diff |
| `X-*` 头字面量 | 14 个（含 5 个 `X-DeepAI-Code-*`） | **集合零差异** | 字面量集合 diff |
| 聊天请求体 | `model/messages/stream/store/max_completion_tokens/…` | **未变** | `api.ts` 只动错误码归因 |
| beacon `v=` | `v=${version$2};up=…;pi=…;focus=…` | **同一逻辑**，`version$2` 现在报 0.3.44 | 源码级 |
| `previous_response_id` / `item_reference` | 0 / 0 | **0 / 0** | 全库 grep |
| 机器指纹 | — | **算法未变**（`machineId.ts` 只加了启动失败上报） | region hash |
| 内置 pi 运行时 | `pi-ai 1.3.0` | **1.3.0**，`dist/api/openai-completions.js` sha256 一致（`709e0a92…`） | 解包 `node_modules` |

### 78.3 9 个变更区域逐个过

`src/deepai/*` 里 3 个，全在协议面外：

- `machineId.ts`：`run()` 把 `execFile` 包进 `try/catch`，同步抛错时首次上报 Sentry
  （`operation: deepai.machine_id`，`source` / `code` 标签都按正则白名单截断）并
  `resolve("")`；`detect()` 的分支与 Linux `parseLinuxMachineId` 校验**一字未改**；
- `api.ts`：`reportError` 增加 `diagnosticErrorCodes(failure)` 归到 `error_codes` 标签
  （只进 Sentry tag，不上行）；`createRequire` 由具名导入改成 `NodeModule.createRequire`；
- `DeepAIAccount.ts`：`/models` 超时 **5 s → 30 s**（对应「slow connections」）；
  目录写 secret store 失败时上报 `deepai.models_save`（`code` / `syscall` 白名单标签）
  并把 `savedCatalogText` 回滚，避免下次误判「已存过」而跳过重写。

其余 6 个：environment id 落盘在 `EISDIR/ENOTSUP/EOPNOTSUPP` 时回落
`writeFileString(flag:"wx")`（上报 `environment.id_no_hard_link`）；`failureClasses()`
加环检测（`seen` 集合，上限 24 层）；pi `managed-refresh` 错误标签补 `code` / `syscall`；
`catchTag("PiRpcTimeoutError")` → `catchTags({PiRpcTimeoutError})`（修长任务下
`get_state` 超时未被捕获）；Sentry debugId 更新；依赖 chunk 重命名带来的导入顺序变化。

→ 代码只需要把 `deepai.AppVersion` 跟到 **0.3.44**，`LaneVersion` 保持 `"7"`，
协议逻辑、请求头、请求体与指纹都不动。

### 78.4 本轮改动

- `internal/model/types.go`：`AppVersion` 0.3.43 → **0.3.44**，车道注释补 0.3.44 复核；
- 注释版本号同步：`internal/deepai/client_test.go`、`internal/machine/machine.go`、
  `internal/machine/machine_test.go`、`internal/gateway/chatbody.go`；
- `README.md`：应用版本 / 版本链 / 车道复核日期 / 心跳 `v=`；
- `docs/recon.md`：顶部新增 2026-11-22 复核条目，§1 / §2 / §2.3 / §3 / §5.1 / §5.3 的
  【源码级】标签升到 0.3.44，车道路由表与 `v=0.3.44` 心跳示例同步。

### 78.5 本机升级与清理

用同一个官方安装包静默升级（`DeepAI-Code-0.3.44-x64.exe /S`）：退出码 0，
`DeepAI Code.exe` 的 `ProductVersion` 变为 **0.3.44.0**、`FileVersion` 0.3.44，
`resources/{app,server}.asar` 与安装包内解包产物 sha256 逐字节一致（`app.asar`
`596988b0…` / `server.asar` `b32eb1c2…`），`server.asar` 内为 `binCli-B9W8M09_.mjs`，
卸载注册项从 `DeepAI Code 0.3.43` 变为 `0.3.44`（单条，无重复项）。

安装目录总 1.29 GB，除 `resources/git/etc/{hosts,networks,protocols,services}`
四个 git 自带文件外没有早于本次构建的残留时间戳。随后清理：安装包（490 MB）、
NSIS 解包目录（468 MB）、asar 解包与两版 `binCli`（1.4 GB + 30 MB，含 diff 中间文件）、
`deepai-code-desktop-updater` 缓存里的 `installer.exe`（468 MB，是 0.3.43 的旧包），
合计约 **2.35 GB**；用户数据 `~/.deepai-code` 与 Electron 缓存保持不动。

---

## 79. 2026-11-22 线上体检整改：签到预热、出口冷却、部署形态（v0.1.13）

**触发**：SSH 上机只读体检（`instance-pu8iopa3`，容器 Up 37h）。三条证据都指向同一类问题——
**延迟与失败主要发生在「签到 + 出口代理」这条前置链路上，而不是协议或号池本身**：

| 观测项 | 实测 | 解读 |
| --- | --- | --- |
| `checkin` | attempts 2407 / **blocked 940（39%）** / timeouts 306 / p50 2s / p95 30s | 每个推理请求前同步打 `/theos`，慢时吃满 10s 预算 |
| `upstream_errors` | `transport` **1012**、429 ×127、403 ×92、ctx 超限 ×67 | 账号 last_err 全是 `Gateway Timeout` / `unexpected EOF`，属代理侧 |
| 代理连通性 | 16 个账号代理 TCP **16/16 全通** | 不是死代理，是吞吐/超时；需要「换出口」而不是「弃号」 |
| 累计 | 195 329 请求 / **12 586 失败（6.4%）**，`/v1/responses` p95 120s、p99 300s | — |

### 79.1 签到预热：把「到期」在请求路径外消化

- `internal/deepai/checkin.go`：抽出 `checkInDueAt()` 判据（refused 锁 / 半衰期
  `seconds/2` / 最小间隔 30s 三条规则不变），`EnsureCheckIn` 与新增的
  `Client.CheckInDue()` 共用同一判据 —— 预热**不改变签到节奏**，只是提前做；
- `internal/server/warmcheckin.go`：`Server.WarmCheckIns(ctx, limit, workers)`
  扫启用中的账号，对到期者补一次 `/theos`（默认每轮 4 个号 / 2 并发），失败静默、
  不写账号错误标记；
- `tasks.go`：`checkInWarm` 每 45s 触发一次（半衰期内通常只命中 1~2 个号）。
  热路径仍然调 `EnsureCheckIn`（nonce 回传是上游判定真实客户端的依据，不能挪到推理之后），
  但因为刚刚回传过，绝大多数会直接返回。

### 79.2 出口代理冷却：先换出口，再换号

- `internal/proxy/health.go`（新）：按**原始代理串**记账，连续失败 30s→60s→120s…
  最多 10 分钟冷却，一次成功立刻清零（`Health.Report/Cooling/Fails/CoolingCount`）；
- `internal/poolsvc/slots.go`：`Pick()` 重构出 `pickWith()`，新增
  `PickAvoiding(group, prefer, avoid)` —— 先在没有冷却出口的候选里选，**挖空整个池时
  退回常规调度**（宁可走一个已知慢的出口，也不要对外 429）；
- `internal/server/proxyhealth.go`（新）+ `upstream.go` 接线：传输失败 → 记失败；
  拿到任何上游响应（哪怕 4xx/5xx）→ 清零；`PickAvoiding` 用
  `avoidCoolingProxy` 谓词，粘性号在出口冷却时也会让位；
- `/admin/api/overview` 新增 `proxy_cooling`（当前冷却中的出口数）。

### 79.3 部署形态：机密出库、healthcheck、不可变 tag

- `docker-compose.yml`：
  - `env_file: ${DEEPAI2API_ENV_FILE:-/etc/deepaicode2api.env}`（`required: false`）——
    机密（账号 / 口令 / 代理 / 机器指纹）移出代码目录，权限 0600；
  - 新增 `healthcheck`（镜像内 `wget /healthz`，30s/5s/3 次，`start_period 20s`）：
    之前没有 healthcheck，进程假死时 `unless-stopped` 永远不会重启；
  - 新增 `mem_limit: 512m`（实测常驻 211MB，留两倍余量）与 `logging` 上限 10m×3；
  - `image: ${DEEPAI2API_IMAGE:-deepaicode2api:local}` + `ports: ${DEEPAI2API_ADDR:-10087}:10087`，
    部署脚本注入不可变 tag，回滚就是换回旧 tag；
- `scripts/deploy.sh`（新）：build → 打 `local-<日期>-<版本>-<sha>` tag → `up -d --no-build`
  → 轮询 healthcheck → 打印 `/healthz` 摘要；失败时打印最近 40 行日志并给出回滚命令；
- `.gitignore`：忽略本机 `docker-compose.override.yml`（线上用它挂 `sub2-shared`
  网络与 10088 端口，不入库）。

### 79.4 顺带：客户端 0.3.44 + 控制台 404 复查

- `AppVersion` 0.3.43 → **0.3.44**（§78），线上镜像此前仍是 0.3.42 的心跳；
- 控制台 404（`/admin/api/state|export|config|backup|import`）复查：仓库前端
  `internal/server/web/js/*.js` 里**已无**这些调用，线上那批是容器启动瞬间旧标签页
  打的（时间戳 2026-11-20 13:56–15:39），不需要改代码。

### 79.5 本轮改动清单

- 代码：`internal/deepai/checkin.go`、`internal/server/warmcheckin.go`(新)、
  `internal/server/proxyhealth.go`(新)、`internal/server/server.go`、
  `internal/server/upstream.go`、`internal/server/admin_api.go`、
  `internal/poolsvc/slots.go`、`internal/proxy/health.go`(新)、`tasks.go`、`main.go`；
- 测试：`internal/proxy/health_test.go`、`internal/poolsvc/slots_avoid_test.go`、
  `internal/server/warmcheckin_test.go`、`internal/server/proxyhealth_test.go`
  （覆盖：冷却退避与上限、成功清零、按代理串隔离、nil 安全、粘性让位、
  全 cool 时回退常规调度、预热幂等与停用账号跳过）；
- 部署：`docker-compose.yml`、`scripts/deploy.sh`、`.gitignore`、`README.md`

验证：`gofmt` 干净、`go vet ./...` 通过、`go test ./...` 全绿（含新增用例）。

### 79.6 上线与调优（v0.1.13 → v0.1.14）

**上线**（2026-11-22 11:34 CST，`sh scripts/deploy.sh v0.1.13`）：

| 项 | 结果 |
| --- | --- |
| 镜像 | `deepaicode2api:local-20261122-v0.1.13-3b1a5b4`（上一版 `local-20261120-v0112-d4c9b2f` 保留，可一键回滚） |
| 健康检查 | `Up (healthy)`，`mem=536870912`（512MB 上限生效），`restarts=0` |
| `/healthz` | `version=v0.1.13`、`accounts=16 ready=16`、`lane=7 lane_upstream=7`、`models=27` |
| 二进制 AppVersion | **0.3.44**（心跳不再是 0.3.42） |
| 新字段 | `/admin/api/overview` 出现 `proxy_cooling: 0` |
| 机密出库 | `.env` 371B → `/etc/deepaicode2api.env`（0600）；仓库目录只剩 compose 插值参数，`api-key.txt` / `.bootstrap-api-key` 移到 `/root/private/`（0700） |
| 本机覆盖 | `docker-compose.override.yml`（不入库）保留 `sub2-shared` 网络 |

**首次上线后的实测把预热预算调错了**：预热沿用了热路径的 2500ms，
而住宅代理 `/theos` 的 p95 约 5s —— 预热几乎全部 `timed_out`，
却已经占掉了 30s 的最小间隔，等于把「到期」白白消耗掉。于是 v0.1.14 把预算分层：

| 路径 | 预算 | 理由 |
| --- | --- | --- |
| 热路径（推理前 `EnsureCheckIn`） | 2500ms（设置项 `checkin_block_ms`） | 用户可感知；超时先带旧 nonce 放行 |
| 后台预热（`WarmCheckIns`） | **10s**（`warmCheckInBudget`） | 不在任何请求路径上，给足时间才真能把 nonce 回传成功 |

实现上是新增 `Client.EnsureCheckInWithin(ctx, acct, budget)`：`EnsureCheckIn` 变成
「用客户端预算调用它」，预热用显式 10s；预热批上限 4 → 8、周期 45s → 30s
（16 个号全部到期时最多 4 轮消化完）。

**顺带修好的系统问题**：

- **时钟未同步（差 1.8s）**：`systemd-timesyncd` 是 masked 状态，chrony 虽 running
  但源用的是开机时的旧配置（`Reach 0`、`LastRx 55d`，参考时间停在 09-27），
  且配置里的四台 `*.baidubce.com` **已无法解析**。改为可解析的国内源
  （`ntp.aliyun.com` / `ntp1.aliyun.com` / `time1.cloud.tencent.com`）后：
  `System clock synchronized: yes`，offset ~1.5ms，三源可达；
- **磁盘**：`docker builder prune -f` 回收 **1.226 GB**（构建缓存 2.25GB→1.02GB），
  根分区 27G/40G(70%) → **26G/40G(68%)**。没有执行 `docker image prune -a`：
  实测 `docker system df` 的「可回收 5.35GB」把运行中容器的共享层也算进去了，
  真正无主镜像只有 378MB（`golang:1.26-alpine` 构建基座 355MB + 上一版回滚镜像
  19MB + `alpine:3.20` 4MB），全删会让 CN 网络下的下次构建无法拉取基座；
  改为 `/etc/cron.d/docker-gc`（每周清 168h 以上的构建缓存 + 悬空镜像）；
- **补丁欠账**：353 个待升级包，82 天未重启 —— 已列为单独窗口执行（见 §79.7）。

### 79.7 发现并修复：按账号分出口静默失效（v0.1.15）

体检时顺手验证「16 个账号各绑一个住宅代理」是否真的生效，结果**没有**：

```
账号里存的出口： 06gvj…fireside.bringyour.com:7161   ← 没有 scheme
url.Parse 的结果：Scheme="06gvj…bringyour.com" Opaque="7161" Host=""
旧代码的判据：    if u.Host != "" { transport.Proxy = http.ProxyURL(u) }   ← 不成立
→ 专属出口从未被设置，全部静默退回环境变量里的全局代理（mihomo socks5）
```

- **后果**：16 个号共用同一个出口 IP，「按账号分出口 / 按出口共享每日额度」
  的设计完全没生效；`/theos` 走的是共享的美国出口（p50 2s、p95 5s+）；
- **根因**：`host:port` 里的主机名（含点号、数字）在 `url.Parse` 眼里是合法
  scheme，解析成功但 `Host` 为空，代码只判断了 `u.Host != ""`，没判断「有没有真的
  解析出 scheme」；
- **修复**：
  - `internal/proxy/probe.go`（新）：`Parse()` 缺 scheme 时补 `http://`，
    非 http/https/socks5 或缺少 host:port 一律显式报错；
  - `deepai.NewClientWithFingerprint` 改用 `proxy.Parse`，解析失败记到
    `Client.ProxyInvalid`，不再静默降级；
  - **启用前先验证**：修好解析后，一批从未真正用过的住宅代理会突然生效，线上
    不能直接赌。`Server.proxyUsable()` 先用 `proxy.Probe()`（HTTP CONNECT 到
    `api.deepai.org:443`，6s 预算，结论缓存 10 分钟）确认能穿透，**通过才启用
    专属出口**；未知 / 失败沿用全局出口（与修复前行为一致）。探测失败会留一条
    `出口代理探测失败（沿用全局出口）` 的 WARN，带脱敏后的出口标签。

**部署脚本加了一道版本一致性闸门**（2026-11-22 踩到）：服务器上
`git fetch --tags` 因 GitHub TLS 中断失败（服务器没有给 git 配代理），
而 `deploy.sh v0.1.15` 照常构建，于是打出 `local-20261122-v0.1.15-95125db`
这种「标签写着 v0.1.15、代码其实是 v0.1.14」的错标镜像。现在：

- `deploy.sh` 传入 tag 时必须 `refs/tags/<tag>` 存在且 `git rev-parse <tag>^{commit}`
  等于 `HEAD`，否则直接退出（错标镜像比部署失败更危险）；
- 服务器仓库写入 `http.proxy/https.proxy = http://127.0.0.1:17920`（mihomo mixed），
  之后 `git fetch --tags` 才能稳定拉取（直连 GitHub 会 TLS 中断）。

### 79.8 上线结果（v0.1.15，2026-11-22 11:52 CST）

| 项 | 结果 |
| --- | --- |
| 镜像 | `deepaicode2api:local-20261122-v0.1.15-170efcd`（v0.1.14 与错标镜像已清理） |
| 容器 | `Up (healthy)`，healthcheck 30s，`mem_limit 512MB`，`restarts=0` |
| `/healthz` | `version=v0.1.15`、`accounts=16`、`lane=7 / upstream 7`、`models=27` |
| 专属出口探测 | **9 个出口探测通过并启用**，2 个失败（`i/o timeout` → 沿用全局出口），
其余为缓存中/未到期；日志两类各带脱敏出口标签，可 grep `出口代理` |
| 流量 | 部署后 5 分钟：访问 19 条、状态全 200；累计 `failed_requests` 未上升 |
| 签到 | `checkin.attempts 2 / blocked 2`（流量低谷，样本不足；预热循环 30s 一轮、单次 10s 预算） |

**服务器侧另外修好的三件事**：

1. **git 无法直连 GitHub**：`git fetch` 报 `GnuTLS recv error (-110)`，
   现在仓库级配置 `http.proxy/https.proxy = http://127.0.0.1:17920`（mihomo mixed，
   socks 17912 对该路径是 403，见 `/root/scripts/backup-to-r2.sh` 的踩坑记录）；
2. **错标镜像**：一次 `git fetch` 失败 + 旧脚本没有一致性检查，打出
   `local-20261122-v0.1.15-95125db`（标签 v0.1.15 / 代码 v0.1.14）。已删除，
   并在 `deploy.sh` 加闸门（tag 必须存在且等于 HEAD）；
3. **时钟/磁盘**见 §79.6。

### 79.9 待排期：系统补丁与重启窗口

体检时 `apt` 待升级 **353 个包**，内核 `5.15.0-151`，主机已连续运行 **82 天**。
没有 `reboot-required` 标记，但重启会带走全部 11 个容器，因此单独安排窗口：

```bash
# 窗口前：确认数据与状态可回滚
docker compose -f /root/DeepAICode2API/docker-compose.yml ps
sudo /root/scripts/backup-to-r2.sh          # 已有每日 3:00 的 cron，可手动再跑一次

# 窗口内：只升安全补丁 + 全量升级二选一
sudo apt-get update
sudo apt-get -y --only-upgrade install $(apt-get -s -o Debug::NoLocking=1 upgrade | awk '/^Inst .*security/ {print $2}')   # 安全补丁
sudo apt-get -y dist-upgrade
sudo reboot      # 所有容器配置了 restart: unless-stopped，会随 docker 自动拉起

# 窗口后
docker ps --format '{{.Names}}\t{{.Status}}'
curl -s localhost:10088/healthz
```

不改系统默认策略（`unattended-upgrades` 未启用），避免自动重启打断请求。

### 79.10 出口被 WAF 拦时自动降级（v0.1.16）

v0.1.15 上线后立刻出现一个可解释的副作用：`laoda0226@gmail.com` 的专属出口
**探测通过、但推理被上游 WAF 拦**（`403 <html>…nginx/1.24.0 (Ubuntu)`），账号被标
`error`，池容量 16 → 15。根因是把「HTML 错误页」当成了出口可用（有响应 = 出口通），
而它恰恰是**出口被拦**的证据。

修复两处，形成闭环：

- `upstream.go`：响应体看起来是 HTML（首个非空白字节是 `<`）时记 **出口失败**，
  不再记成功 —— 让这条出口进入冷却（`proxy.Health`，30s 起指数退避）；
- `clientFor`：出口**冷却中**就退回全局出口（`!proxyUsable || proxyCooling`）。
  这是「自动降级」而不是「弃号」：账号继续服务，只是不再从这条出口出去；

- 新增 `looksLikeHTML()` 与用例：`<html>`/缩进的 `<!DOCTYPE>` 判真，
  上游 JSON 错误、空体、纯空白判假（避免把 `rate_limit_exceeded` 误判成出口问题）。

效果：被 WAF 拦的出口在冷却期内自动走全局出口，冷却到期后再试一次专属出口；
不再出现「账号永久 error、容量白掉」。

### 79.11 「分配代理」总落到同一个出口（v0.1.17）

**触发**：线上新增一个 OAuth 账号（`liziwww235`，email 为空）需要分配出口，
发现 17 个账号里 **3 个挤在同一条住宅代理上**，而池里另外 6 条出口各只有 1 个号。

根因是 `adminAssignProxy` 每次调用都 `poolsvc.LoadProxyPool()` **新建一个池**：
`ProxyPool.Next()` 的游标从 0 开始，于是每次「分配」都返回 `pool[0]` ——
新入池的账号（enroll 之外的路径）全部堆在第一条出口上，等于共享同一个出口 IP
的每日免费额度。老用例没抓到，是因为它一次调用里给多个账号分配（同一个池实例，
游标会前进）。

修法（`internal/server/admin_actions.go`）：

- 复用进程内缓存的池（`Service.EnrollProxyPool`），游标跨调用保留；
- 选出口改为「当前账号数最少」优先，同样多时按游标轮转
  （`proxyEgressKey` 把 `https://host:port` 与 `host:port` 归一成同一个出口再统计）；
- 响应新增 `in_use`（当前被占用的出口数），一眼看出池子够不够：
  17 个号 / 11 条出口必然有共享，要 1:1 就得补代理。

用例 `TestAssignProxySpreadsAcrossCalls` 复现并锁死这个 bug（两次独立调用必须
分到不同出口，`in_use` 随之为 2）。

### 79.12 追加代理后无需重启（v0.1.18）

v0.1.17 为了保住「分配游标」把代理池缓存在进程里，副作用是：运维往
`PROXY_POOL_FILE` 追加新出口后，控制台的 `assign-proxy` 仍只认启动时那份快照，
必须重启网关才看得到新代理。

v0.1.18 改成「环境变量值 + 文件 mtime」做指纹（`internal/server/assignpool.go`）：

- 指纹未变 → 复用缓存的池，游标继续前进（不会重现 v0.1.17 的「总分配同一条」）；
- 指纹变了（追加 / 删改代理文件，或改了 `PROXY_POOL`）→ 重建池，游标归零
  —— 「刚加完一批出口、准备重新铺开」正是这个语义。

顺带补上了「池子够不够」的可观测口径：`assign-proxy` 响应里的 `in_use`
（当前被占用的出口数）与 `pool_size` 一比就知道还差几条。

### 79.13 补 6 条出口做到 1:1，并修掉「注释带空格就解析失败」（v0.1.19）

**分配结果**（2026-11-22 12:20 CST，池 11 → 17 条）：

| 项 | 之前 | 之后 |
| --- | --- | --- |
| 出口数 | 11 | **17** |
| 账号数 | 17 | 17 |
| 出口占用 | 6 条 ×2 + 5 条 ×1 | **17 条 ×1（1:1）** |
| `assign-proxy` 响应 `in_use` | 11 | **17** |
| 账号状态 | 17 ok | 17 ok |

6 个新出口（`06h031…`）首次 `CONNECT` 冷启 3 条超时（10s）、回探 1.1–4.4s 全通；
网关探针（6s 预算）**6/6 全部启用**。搬迁的 6 个账号是原先共享出口里的后加入者，
每条共享出口保留最早的那个号。

**顺带修掉一个配置解析的坑**：`ParseProxyList` 先把空格 / 逗号 / 分号统统当分隔符、
再按 `#` 过滤，于是运维写的注释
`#added-20261122-1218 bringyour bundle 5（6 条，追加后无需重启）`
被切成残片，残片不以 `#` 开头就被当成代理串，`assign-proxy` 直接 400
`代理格式非法：invalid`。

v0.1.19 改为**先按行判注释**（行首 `#` 整行跳过），行内再用 `, ; 空白` 分隔多个代理：
注释里可以随便写空格、逗号、中文括号；同一行多代理的旧写法仍然有效。
用例 `TestParseProxyListCommentsWithSpaces` / `TestParseProxyListInlineSeparators` 锁死两种形态。

顺带修掉一个**测试自身的缺陷**：`TestHealthCooldownBacksOff` 用 `map` 遍历期望值，
Go 的 map 顺序随机导致偶发失败（`连续失败 = 1，期望 2`），改成有序切片。

### 79.14 出口被 WAF 拦不再惩罚账号（v0.1.20）

补的 6 条新出口里，**3 条 CONNECT 探测通过、但推理被上游 WAF 以 HTML 403 拒绝**
（`06h031b6` / `06h031cs` / `06h031e1`）：探测只能证明 TCP/TLS/CONNECT 通，
无法证明这个出口 IP 没有被上游拉黑。旧逻辑把这种 403 当账号错误 →
`MarkFailure` → 账号被标 `error`、不再调度，池容量白掉 2 个号。

v0.1.20 的判据：**HTML 错误页 + 账号绑了专属出口 = 出口级故障** ——
只冷却出口（`noteProxyResult(false)`）、丢掉粘性、换下一个候选，
**不 MarkFailure / 不 Block**。该账号下一轮因为出口冷却自动改走全局出口
（`clientFor` 检查 `proxyCooling`），成功后状态自然恢复。
用例 `TestWAF403CoolsExitWithoutBlankingAccount` 锁死这条：403 照原样回传给调用方，
但账号仍是 `ok`、出口进入冷却。

**线上处置**：把 3 条被拦的新出口在池文件里注释掉（`#blocked-20261122-…`），
把这 3 个账号重新分配回可用出口（14 条可用 / 17 个号，其中 3 个出口回到 2 个号）。

**最终状态（2026-11-22 12:55 CST，v0.1.20）**

| 项 | 值 |
| --- | --- |
| 号池 | 17 个账号**全部 `ok`**，`ready=17`、`degraded=0`、`blocked=0` |
| 出口 | 池 17 条 → **14 条可用**（3 条被 WAF 拦，已注释 `#blocked-20261122-1240`） |
| 占用 | 11 条 ×1 + 3 条 ×2（17 个号 / 14 条出口，必然有 3 条共享） |
| 冷却 | `proxy_cooling=1`（被 WAF 拦的出口自动冷却，账号不背锅） |
| 流量 | 近 5 分钟 60 条请求**全部 200**；`failed_requests` 停在 12595 未增长 |

处置记录：

- 新账号 `liziwww235`（OAuth，无 email）→ 分配到新出口 `06h031c1…`（探测 2.6s 通过）；
- 另 3 个号（`yvbeghihag6wvjd` / `pwvjkhiq1hwz` / `zupxzenogljb`）原本被搬到被 WAF 拦的
  新出口，已搬回可用出口并 `clear-errors`；`status=unknown` 按设计视为可调度，
  下一次 `/theos` 成功后自动回到 `ok`（实测 5 分钟内全部恢复）；
- 备份：`data/proxy_pool.txt.bak-20261122-2`（追加 6 条之前）。

要把这 3 条共享也变成 1:1，需要**再补 3 条能过推理的出口**（不只是 CONNECT 通，
要能真正打通 `/theos`，否则会被 WAF 403 打回）。

### 79.15 出口预检升级：CONNECT 之外再发一次真实请求（v0.1.21）

上一轮补的 6 条出口里有 3 条「CONNECT 通、推理 403 HTML」，说明**只看隧道是不够的**：
出口 IP 有没有被上游 WAF 拉黑，只有真发一个请求才知道。

v0.1.21 把 `probeExit()` 改成两步（都在后台、都在冷却之外，不影响请求路径）：

1. `proxy.Probe()`：CONNECT 到 `api.deepai.org:443` —— 隧道通不通；
2. 经该出口真发一次 `GET /deepai_code/theos`（**不带 `Api-Key`**，不消耗额度）——
   看上游是否接受这个出口。

判据（`classifyProbeResponse`）：**HTML 错误页 = 被拦**；JSON 的 4xx/5xx
（426 车道不对、401 缺 Key、429 限流）都算「出口是好的」。用例覆盖 6 种组合。

效果：被 WAF 拉黑的出口在预检阶段就被判死 → 该账号直接用全局出口，
不会再出现「先吃一次 403、再冷却、再回退」的浪费。

**第二轮补出口（bundle-6，2026-11-22 13:10 CST）**：3 条**全部不可用** —— 这正是
v0.1.21 出口预检要解决的问题，两种失败形态都被抓到：

| 出口 | 失败形态 | 判定 |
| --- | --- | --- |
| `06h037dbd6…:7143` | CONNECT 通，`GET /theos` 6s 超时 | `context deadline exceeded` |
| `06h037e6tb…:7155` | CONNECT 无响应 | `i/o timeout` |
| `06h037f3gm…:7143` | CONNECT 无响应 | `i/o timeout` |

用 `curl -x` 复测同样不通（`http://` 0.3–0.7s 被拒；`https://` 挂满 25s 无 CONNECT 应答），
与 bundle-5（6 条里 3 条可用）相比这一批更像是过期/欠费。

处置：3 条注释为 `#blocked-20261122-1310 preflight-failed-exitip …`，
这 3 个账号（`yvbeghihag6wvjd` / `pwvjkhiq1hwz` / `zupxzenogljb`）搬回可用出口。

**最终状态（13:15 CST，v0.1.21）**：

| 项 | 值 |
| --- | --- |
| 号池 | 17 个账号全部 `ok`，`ready=17`、`degraded=0` |
| 出口 | 池文件 32 行里 **14 条可用**（18 条注释：历史 blocked + 本轮 6 条不可用） |
| 占用 | 11 条 ×1 + 3 条 ×2（17 号 / 14 出口） |
| 流量 | 近 5 分钟 32 条请求全 200；`failed_requests` 停在 12595 |
| 备注 | 关键收益是「**不可用出口在预检阶段就被挡掉**」，没有再出现 403 打到账号 |

要做到 1:1 还差 **3 条能过预检的出口**（判定：CONNECT 通 **且** 经它 `GET /theos`
返回 JSON 而不是 HTML/超时）。

**第三轮补出口（bundle-7，2026-11-22 13:30 CST）**：预检预算 6s 太短，先修预算再看结果。

用与网关同形的独立校验器（`CONNECT → 隧道 TLS → GET /deepai_code/theos`，
在 `golang:1.26-alpine` 容器里跑，避免被测机自身的网络干扰）实测：

| 出口 | 结果 |
| --- | --- |
| `06h03a2l…:7125` | 第二次 6.1s → `426 Upgrade Required`（JSON，可用） |
| `06h03a8d…:7131` | 第二次 7.7s → `426 Upgrade Required`（JSON，可用） |
| `06h03a97…:7155` | 两次均 `CONNECT` 无应答（>12s） |

三条都能通过 TCP/TLS 到代理，但 **CONNECT 握手 6–8s**（住宅代理冷启动）。
原 `proxyProbeTimeout = 6s` 会把这两条可用出口误判成「不可用」——
对照组（已知可用的 bundle-5 出口）本次也出现过 13s 超时，说明这批出口的
CONNECT 抖动本身就大。

v0.1.22：预检预算 6s → **14s**（预检完全在后台，只多花一次等待，不影响请求）。

**结果：bundle-7 三条全部可用，首次做到 17 号 / 17 出口 1:1**

| 项 | 值 |
| --- | --- |
| 版本 | `v0.1.22`（`local-20261122-v0.1.22-e997e54`），`Up (healthy)` |
| 号池 | 17 个账号**全部 `ok`**，`ready=17`、`degraded=0`、`blocked=0` |
| 出口 | 池文件 17 条可用（14 + bundle-7 的 3 条），**占用 1:1（17 × 1）** |
| 预检 | bundle-7 三条全部「出口代理可用，已启用专属出口」（14s 预算下） |
| 流量 | 近 5 分钟 73 条请求**全部 200**，`WAF 拦截 0`，`failed_requests` 停在 12595 |
| 冷却 | `proxy_cooling=0` |

三条新出口的实测（预检器 + 网关预检一致）：`06h03a2l…` 6.1s、`06h03a8d…` 7.7s
均返回 `426 Upgrade Required`（JSON）；`06h03a97…` 在独立校验器上两次 CONNECT 超时，
但网关预检（14s 预算、CONNECT 偶发更快）判定可用 —— 说明这批出口的 CONNECT
抖动很大，**预算放宽到 14s 是必要的**，否则会把可用出口误杀。

至此「一个账号一个住宅出口」的目标达成；后续若再加号，直接：
1. 追加代理到 `data/proxy_pool.txt`（注释行可带空格，会自动重载）；
2. `assign-proxy`（不带 `reassign`，只补空值）或对新号单独 `reassign`；
3. 看日志里 `出口代理可用` / `探测失败` 两类行确认预检结果。

---

## 80. 发布命名规范：tag / Release 标题一律 `vX.X.X`（2026-11-22）

**问题**：v0.1.16–v0.1.22 这几轮是我手工 `gh release create --title "v0.1.17 — 修复……"`
发布的，列表里标题长短不一、带中文后缀，既不好扫、也没法机器解析（虽然有
`tag_name` 兜底，但标题与 tag 不一致本身就是噪音）。

**规则（已固化进脚本与文档）**：

- tag 与 Release **标题都必须是 `vX.X.X`**（三段数字，如 `v0.1.23`）；
- **不接任何描述后缀**：不写 `— 修复xxx`、不加日期、不加中文；
- 描述只写在两处：`dist/release-notes-<ver>.md`（Release body）与 `docs/changes.md`。

**实现**：

- `scripts/release.sh`：
  - 版本号格式校验（`^v[0-9]+\.[0-9]+\.[0-9]+$`），不合规直接退出，**不构建**；
  - 发布时 `--title "$VER"` 恒为版本号本身；
  - Release 已存在时（重新上传资产）顺手 `gh release edit --title "$VER"` 把标题纠回版本号；
  - 优先用 `dist/release-notes-<ver>.md` 作为 body，缺失才退回一句指向 `docs/changes.md`；
- 存量 7 个带后缀的 Release（v0.1.16–v0.1.22）已 `gh release edit` 改成纯版本号；
- 控制台的更新比对读的是 `tag_name`，与标题无关，改名不影响「有新版本」提示。

**现状核对**：23 个 Release 的 `tagName` 与 `name` 全部匹配 `^v[0-9]+\.[0-9]+\.[0-9]+$`。

---

## 81. 2026-11-22 客户端 0.3.45 同步复核：DeepAI Connect 功能轮，协议面仍零变更（未发版）

**触发**：例行扫描。官方 `latest.yml` 从 **0.3.44** 跳到 **0.3.45**
（`releaseDate` 2026-11-22T04:13:59.470Z，距 §78 那次 0.3.44 复核只隔约 5.7 小时，
是 11 月里节奏最快的一轮）。release notes 报的是 **DeepAI Connect**：一条命令把
Linux 服务器链到账号、断开后 agent 继续在服务器上跑，同时支持服务器上的
Claude Code / Codex 安装与 DeepAI 模型并用。

### 81.1 版本核实

| 复核项 | 0.3.44 | 0.3.45 |
| --- | --- | --- |
| `latest.yml` `version` | 0.3.44 | **0.3.45** |
| `releaseDate` | 2026-11-21T22:31Z | **2026-11-22T04:13:59Z** |
| x64 `sha512` / `size` | `haSxCvh0…` / 490,345,232 B | `ASQA2PXh…` / **490,374,704 B** |
| arm64 `sha512` / `size` | `ZGe5HxI2…` / 470,274,560 B | `f9ZAhJxu…` / **470,267,728 B** |
| `app.asar` `package.json` | 0.3.44 | **0.3.45**（`t3codeCommitHash: 30429cde7441`） |
| 本机 `ProductVersion` | 0.3.44.0 | 复核时 0.3.44.0；复核后已升级到 **0.3.45.0** |

下载 `DeepAI-Code-0.3.45-x64.exe`（490,374,704 B）→ sha512 与 `latest.yml` 逐字节一致
→ 7z 解 NSIS 的 `$PLUGINSDIR/app-64.7z` → `resources/{app,server}.asar`。

### 81.2 结论：推理协议面仍然零变更，只跟心跳版本号

`server.asar` → `apps/server/dist/binCli-C6U4jU1g.mjs`（14,896,813 B，0.3.44 是
`binCli-B9W8M09_.mjs` 14,870,582 B），全量 diff **107 hunk / +769 / −152**；
按 `//#region` 归属 **1756 个源模块（0.3.44 为 1751）→ 41 个变、4 个新增**，
其余 1711 个字节级不变。

| 复核项 | 0.3.44 | 0.3.45 | 判据 |
| --- | --- | --- | --- |
| `DEEPAI_LANE_HEADERS` | `Theos: "7"` + `Instance: randomBytes(16).hex` | **逐字未动** | 字节级 |
| `X-*` 头字面量 | 14 个（含 5 个 `X-DeepAI-Code-*`） | **集合零差异** | 字面量集合 diff |
| 推理路径 `/deepai_code/*` 端点 | 推理 / `/models` / `/theos` / 搜索 / `sessions/*` | **完全一致** | 字面量集合 diff |
| 聊天请求体 | `max_completion_tokens` / `"store"` / `reasoning_effort` | **字面量计数 2 / 1 / 9，`max_completion_tokens` 前后 1.5 KB 逐字一致** | 片段比对 |
| `previous_response_id` / `item_reference` | 0 / 0 | **0 / 0** | 全库 grep |
| beacon `v=` | `v=${version$2};up=…;pi=…;focus=…` | **同一逻辑**，`version$2`（`package-Cc0oX7hP.mjs` 的 `version`）报 0.3.45 | 源码级 |
| 机器指纹 | `machineId.ts` | **不在变更列表**（算法与 Linux `parseLinuxMachineId` 校验未动） | region hash |
| 内置 pi 运行时 | `pi-ai 1.3.0` | **1.3.0**，`dist/api/openai-completions.js` sha256 一致（`4b3875e5…`） | 解包 `node_modules` |
| 凭据文件 | `{apiKey,username,isPro}` | **只增可选字段** `connect{token,expiresAt}` / `connectUnavailable` | Schema diff |

### 81.3 这一轮真正改的：DeepAI Connect（协议面外）

4 个新增模块：`packages/contracts/src/managedConnection.ts`、
`packages/shared/src/managed/{setup,leasedSession}.ts`、`src/deepai/managedHostAccount.ts`。
41 个变更模块里 `src/deepai/*` 只占 5 个，全在推理链路之外：

- `api.ts`：登录加 **PKCE**（`deepAISignInUrl` 带 `code_challenge` +
  `code_challenge_method=S256`，`exchangeDeepAICode` 带 `code_verifier`）；
  `/desktop_auth/exchange/` 响应新增可选 `connect_token`（`^dc_[A-Za-z0-9_-]{43}$`）
  与 `connect_unavailable: "session_limit"`；拒答码白名单加 `email_unverified` /
  `machine_bound` / `network_bound` / `theos_exhausted`（`deepAIAccountRejectionCode()`，
  **只进 Sentry tag，不上行**）；`credentialAccountId()` 让 host 账号用
  `host-account:<id>` 而非 apiKey 哈希作账号标识。
- `DeepAIAccount.ts`：凭据 Schema 加可选 `connect` / `connectUnavailable`；`/connect/*`
  改走 `Authorization: Bearer dc_…`（不是 `Api-Key`），401 / 403 `device_revoked` 触发
  「重新登录」；host 账号时 `/get_usage_summary` 直接跳过；`/theos` 上报加
  `rejection` 标签。
- `localTransport.ts`：PKCE verifier/challenge 生成（`randomBytes(32).toString("base64url")`
  → sha256 → base64url）。
- `DeepAIOptionalServices.ts`：赞助卡片新增 `authorizeBrowserCard()` → 上游
  `/sponsored/authorize`，且所有入口加 `config.mode !== "desktop"` 门禁（离开桌面壳不跑）。
- `DeepAIPiConnection.ts`：`models.json` 写入前做内容幂等比对、`rename` 对
  `EPERM/EBUSY/EACCES` 重试 4 次并串行化；`settings.json` 解析失败从 `catchTag` 改
  `catchTags`（修 `PiRpcTimeoutError` 未捕获）。

`managedHostAccount.ts` 是新增的「托管主机账号」：向本机 `managed/state.sqlite` 的
control 通道要 `host-account`，拿到 `dch_` 前缀短期令牌（`expires_in ≤ 900`）后
**只在内存里**封装成 `{apiKey: dch_…, host:{accountId,expiresAt}}`，**不写凭据文件**。

→ 结论：`deepai.AppVersion` 跟到 **0.3.45**，`LaneVersion` 保持 `"7"`，协议逻辑、
请求头、请求体与指纹都不改。网关侧无需改动即可吃 0.3.45 桌面端写出的凭据：
`credimport` 用 `encoding/json` 解码，多出的可选字段自动忽略，`apiKey` 仍必填。

### 81.4 本轮改动

- `internal/model/types.go`：`AppVersion` 0.3.44 → **0.3.45**，车道注释补 0.3.45 复核；
- 注释版本号同步：`internal/deepai/client_test.go`、`internal/machine/machine.go`、
  `internal/machine/machine_test.go`、`internal/gateway/chatbody.go`；
- `README.md`：应用版本 / 版本链 / 车道复核日期 / 心跳 `v=` / ToS 注释标注；
- `docs/recon.md`：顶部新增 2026-11-22 二次复核条目（0.3.45），§1 / §2 / §2.3 / §3 /
  §5.1 / §5.3 的【源码级】标签升到 0.3.45，车道路由表与 `v=0.3.45` 心跳示例同步。

### 81.5 本机升级与清理

用同一个官方安装包静默升级（`DeepAI-Code-0.3.45-x64.exe /S`）：退出码 0，
`DeepAI Code.exe` 的 `ProductVersion` 变为 **0.3.45.0**、`FileVersion` 0.3.45，
`resources/{app,server}.asar` 与安装包内解包产物 sha256 逐字节一致（`app.asar`
`12bd0b26…` / `server.asar` `d1944e04…`），`server.asar` 内为 `binCli-C6U4jU1g.mjs`，
卸载注册项从 `DeepAI Code 0.3.44` 变为 `0.3.45`（单条，无重复项）。

安装目录 1.4 GB，除 `resources/git/etc/{hosts,networks,protocols,services}`
四个 git 自带文件外没有早于本次构建（2026-11-22 12:13）的残留时间戳。
随后清理：安装包（490 MB）、NSIS 解包目录 `$PLUGINSDIR/app-64.7z` 与解开的应用树
（0.46 + 1.29 GB）、0.3.44 的 `app.asar` / `server.asar` 副本与两版 `binCli`（0.24 + 0.03 GB）、
`deepai-code-desktop-updater` 缓存里的 `installer.exe`（490 MB，就是本轮 0.3.45 包），
合计约 **2.9 GB**；用户数据 `~/.deepai-code` 与 Electron 缓存保持不动。

---

## 82. 2026-11-22 浏览器登录跟进 0.3.45 的 PKCE（未发版）

**触发**：§81 复核时发现 0.3.45 的登录链路从「state + port」改成了 PKCE
（`deepAISignInUrl` 加 `code_challenge` + `code_challenge_method=S256`，
`exchangeDeepAICode` 带 `code_verifier`）。本项目浏览器登录（`internal/server/login.go`
+ `deepai.SignInURL` / `ExchangeCode`）此前只发 `state`+`port`，属于**未跟进**。

**先做的实测（2026-11-22，无凭据、可复现）**：

| 请求 | 结果 |
| --- | --- |
| `GET /deepai_code/desktop_auth/?state=<64hex>&port=…`（无 challenge） | 200，正文与带 challenge 的响应 **md5 完全一致**（`be530d22…`） |
| 同 URL + `code_challenge=<43 字符 base64url>&code_challenge_method=S256` | 200，逐字节相同 |
| 同 URL + `code_challenge=xx` | **400 `Invalid sign-in proof.`** → 上游按格式校验 challenge |
| 同 URL + `state=probe123`（过短） | 400 `Invalid desktop sign-in request.`（state 长度也在校验） |
| `POST exchange/`：`{code}` / `{code,code_verifier}` / 仅 `{code_verifier}` / 带 challenge | 四种都只回 `{"error":"invalid code"}`，**没有 verifier 缺失类错误** |

结论：非 PKCE 会话**当前仍可用**，但已是「能跑通≠姿势对」（与车道门槛同性质）。
本项目选择跟随桌面端（默认开），同时留一个环境变量退路。

**实现**：

- `internal/deepai/pkce.go`（新增）：`PKCEParamChallenge` / `PKCEParamVerifier` /
  `PKCEMethodParam` / `PKCEMethodS256` 常量、`PKCEChallenge()`（`base64url(sha256(verifier))`）、
  `NewPKCE()`（32 字节随机 → 43 字符 base64url 的 verifier + challenge）、
  `ValidPKCEVerifier()`（43 字符 base64url 格式校验）；
- `internal/deepai/client.go`：`SignInURL(state, port, challenge)` 在 challenge 非空时带
  S256 两参；`ExchangeCode(ctx, code, verifier)` 在 verifier 非空时把 `code_verifier`
  放进 body（同时把响应体变量改名 `respBody`，避免与请求体混淆）；
- `internal/server/login.go`：`loginSession` 增 `Verifier` / `Challenge`，`login/start`
  时生成（取不到随机数就都不发，绝不发配对不上的参数），`/login/open` 跳转带 challenge，
  本机回调与粘贴回调都回传 verifier；开关 `DEEPAI2API_LOGIN_PKCE`（`configenv.Bool`，默认 `true`）。

**回归**（新增 4 条用例，全绿）：

- `TestSignInURL`（扩展）：challenge 为空时不得带 PKCE 参数；
- `TestSignInURLWithPKCE` / `TestValidPKCEVerifier`：两参成对出现、长度 43、
  challenge = S256(verifier)、格式校验边界（过短 / 非 base64url / 43 字符合法）；
- `TestExchangeCodeWithPKCE`：兑换 body 带 `code_verifier` 且与先前 challenge 配对；
- `TestLoginPKCECarriedThrough`：会话生成 PKCE 对 → `/login/open` 的 Location 带
  `code_challenge`+`S256` → 兑换请求带同一个 verifier；
- `TestLoginPKCEDisabledByEnv`：`DEEPAI2API_LOGIN_PKCE=0` 时既不生成 verifier/challenge 也不带 challenge 参数。

**未做**：`machine_bound` / `network_bound` / `device_revoked` 三个新拒答码不动分类——
客户端自己也只把它们送进 Sentry tag（全库仅 1 处字面量），语义未验证；按普通 403
走换号即可，等上游真实出现时再定。

**上线**（2026-11-22 20:40 CST，`sh scripts/deploy.sh`，镜像
`deepaicode2api:local-20261122-v0.1.22-4-gdaa4e0b-daa4e0b`）：

- 服务器 `/root/DeepAICode2API` 从 `e997e54` fast-forward 到 `daa4e0b`（含上一轮 `7c06e1d`）；
- 健康检查通过，`/healthz` 200：`accounts=17 ready=17 lane=7 lane_drift=0 models=27
  version=v0.1.22-4-gdaa4e0b`；
- **线上实测 PKCE 生效**：`POST /admin/api/login/start` → `GET /login/open` 的 Location 为
  `…/desktop_auth/?code_challenge=<43 字符>&code_challenge_method=S256&port=…&state=<64 hex>`；
- 上一版镜像 `local-20261122-v0.1.22-e997e54` 仍在（回滚：
  `DEEPAI2API_IMAGE=deepaicode2api:local-20261122-v0.1.22-e997e54 docker compose up -d --no-build`）。

**镜像清理**（2026-11-22 20:43 CST，按「只留当前版」执行）：

- 删掉 11 个旧 `local-*` 镜像（`local-20261120-v0112-d4c9b2f` 起，到
  `local-20261122-v0.1.22-e997e54`），`docker builder prune -f` 回收 153.6 MB 构建缓存；
  镜像总占用 6.141 GB → 5.892 GB、构建缓存 2.457 GB → 2.303 GB；容器仍 `healthy`、`/healthz` 200；
- **代价**：旧镜像已不存在，回滚只能重新构建（`git checkout <旧 sha> && sh scripts/deploy.sh`）。
  下次发版若还想留回滚位，删镜像时至少留上一版标签；
- `data/` 按决定不动（`proxy_pool.txt.bak-20261122-{2,3,4}` 共 19 KB、`logs.jsonl.1` 8.1 MB）；
- 其它项目（workbuddy2api / magpie / sub2api / grok2api 等）的镜像与缓存未动
  （`docker system df` 剩下的 5.5 GB reclaimable 不是本项目的）。

---

## 83. 2026-11-22 远端 issue 核对：#7 请求体字节闸门 + #5 日志补充 + 英文 README（未发版）

**触发**：远端 3 个 open issue 逐条核对：

| Issue | 状态 | 本轮处理 |
| --- | --- | --- |
| #7 目录标称 320k、实测有效 ~40k（196 KB 请求体） | 复现路径成立，代码闸门缺位 | 新增字节闸门 + 有效值字段 + 日志告警 |
| #5 上下文/失忆 | 合成路径重放已修（v0.1.9 起）；补充建议「日志加出站字节数」未做 | 请求日志新增 `body_bytes` / `body_near_cap` |
| #1 中国大陆访问 | 纯网络可达性问题，非代码缺陷 | README/英文版新增「上游可达性」说明（可用 PROXY_POOL 承载上游请求），不新增翻墙能力 |

### 83.1 #7 的根因：token 闸门拦不住纯英文长请求

`internal/respstate/history.go` 原有一道按 token 的 `EffectiveContextWindow`
（9 个免费模型 320k）。这个估算按 1.6 B/token 计（随机 ASCII 实测值），而正常
英文约 4.2 B/token：196 KB 请求体只估到 ~122k tokens，远低于 320k，于是
**上游在 196 KB 处静默砍头时网关完全不知道**。issue #7 与
lavabyte/deepai-gateway 的交叉实测都把悬崖落在**请求体字节**上，不是 token 数。

**实现**：

- `respstate.ItemApproxBytes`：按序列化后的字节数计量（与 `ItemApproxTokens` 互补）；
- `respstate.ContextBodyBytes()`：默认 `196608`（≈192 KiB），
  `DEEPAI2API_CONTEXT_BODY_BYTES` 可覆写，`0`/负数关闭；
- `Replay` 的两道闸门共用一套裁剪逻辑（`truncateHistoryByCosts` 接收单位无关的
  `costs` + `markerCost`），token 裁剪后再按字节复量一次，避免二次裁剪过度；
- 超限错误信息同时给出 token 估算、请求体字节、`contextWindow` 标称值与
  `issue #7` 的实测依据；`truncation:"auto"` 仍先裁最旧中段并留省略标记。

### 83.2 `/v1/models` 不篡改标称值，另下发有效值

按「保持上游目录原样」的既有原则，`context_window` 仍是 320,000；新增：

- `deepai.effective_context_window`：按模型实测/覆写的 token 上限
  （与 `EffectiveContextWindow` 同源）；
- `deepai.context_body_bytes`：字节闸门的当前值。

控制台 `/admin/api/models` 同步下发 `effectiveContextWindow` / `contextBodyBytes`。

### 83.3 #5 补充：请求日志记录出站字节

`store.LogEntry` 新增 `body_bytes`（实际发往上游的请求体字节）与
`body_near_cap`（≥ 上限 90% 时为 true，仅提示不阻断），并打一条 WARN。
`/v1/chat/completions`、`/v1/messages`、`/v1/responses`（透传与合成）全部覆盖；
`callJSON` 因此多返回一个 body 长度（两个调用点同步更新）。

排障口径：`messages` 正常增长但模型仍失忆 → 先看 `body_bytes` 是否接近/超过
196 KB；是则属上游截断（#7），不是网关丢历史。

### 83.4 回归

- `TestReplayBodyBytesCeiling`（3 子用例）：默认拒绝并说明字节上限；
  `truncation:auto` 可裁掉超长中段且保留开头暗号；`DEEPAI2API_CONTEXT_BODY_BYTES=0`
  可退回旧行为；
- `TestPublicModelsExposeDeepAIMeta`（扩展）：标称值与有效值并存；
- `TestReqLogRecordsOutboundBytes`（2 子用例）：字节数落盘、90% 阈值标记。
- `go test ./...` 全绿；`go vet ./...` 干净。

### 83.5 英文 README

新增 `README.en.md`：与 `README.md` 同结构的完整翻译，顶部互链；
中文版文档索引同步登记，后续两版需一起改。

### 83.6 上线（2026-11-23 00:29 CST，`sh scripts/deploy.sh`）

- 服务器 `/root/DeepAICode2API` 原为 detached `c77fe8d`（`v0.1.22`），先切回 `main`
  再 ff 到 `bfe30d9`；工作区无本地改动；
- 构建并启动镜像
  `deepaicode2api:local-20261123-v0.1.22-7-gbfe30d9-bfe30d9`；健康检查通过；
- `/healthz` 200：`accounts=17 ready=17 lane=7 lane_drift=0 models=27
  version=v0.1.22-7-gbfe30d9`；
- **线上实测新字段已生效**：`GET /admin/api/models` 每条带
  `contextBodyBytes:196608` 与 `effectiveContextWindow`（`glm-5.3-flash` 为 320000）；
- 上一版镜像 `local-20261122-v0.1.22-4-gdaa4e0b-daa4e0b` 保留，回滚：
  `DEEPAI2API_IMAGE=deepaicode2api:local-20261122-v0.1.22-4-gdaa4e0b-daa4e0b docker compose up -d --no-build`；
- 宿主发布地址为 `127.0.0.1:10088`（`DEEPAI2API_ADDR`，nginx 终止 TLS），
  容器内健康检查用 `127.0.0.1:10087`，排障时别混。

---

## 84. 2026-11-23 客户端 0.3.47 同步复核：登录指引 / 恢复提示轮，协议面仍零变更（v0.1.23）

**触发**：例行扫描。官方 `latest.yml` 从 **0.3.45** 跳到 **0.3.47**
（`releaseDate` 2026-11-23T04:38:15.028Z）。`latest.yml` 只列 0.3.47 的位置，但它并非跳过号：
`DeepAI-Code-0.3.46-x64.exe`（490,365,616 B）在同一个 releases 目录下仍可下载。本轮
**没有单独下 0.3.46**，而是按 **0.3.45 → 0.3.47** 一次性比对——bundle 是累积的，
0.3.47 的产物包含了 0.3.46 的全部变更，所以结论对两个版本同时成立。release notes 报的是「更清楚的登录指引 + 临时账号中断的
自动恢复」「启动被另一实例或存储问题挡住时的可读提示」——两项都在协议面外。

### 84.1 版本核实

| 复核项 | 0.3.45 | 0.3.47 |
| --- | --- | --- |
| `latest.yml` `version` | 0.3.45 | **0.3.47** |
| `releaseDate` | 2026-11-22T04:13Z | **2026-11-23T04:38:15Z** |
| x64 `sha512` / `size` | `ASQA2PXh…` / 490,374,704 B | `P2KH/6vu…` / **490,430,232 B** |
| arm64 `sha512` / `size` | `f9ZAhJxu…` / 470,267,728 B | `i9KC2Zf4…` / **470,326,912 B** |
| `app.asar` `package.json` | 0.3.45（`t3codeCommitHash: 30429cde7441`） | **0.3.47**（`875c2277c21c`） |
| `app.asar` / `server.asar` sha256 | — | **`8156f7da…` / `01d06130…`**（安装后与本机文件逐字节一致） |
| 本机 `ProductVersion` | 0.3.45.0 | 复核时 0.3.45.0；复核后已升级到 **0.3.47.0** |

下载 `DeepAI-Code-0.3.47-x64.exe`（490,430,232 B）→ sha512 与 `latest.yml` 逐字节一致
→ 7z 解 NSIS 的 `$PLUGINSDIR/app-64.7z` → `resources/{app,server}.asar`。

### 84.2 结论：推理协议面仍然零变更，只跟心跳版本号

`server.asar` → `apps/server/dist/binCli-BfO7YMNb.mjs`（14,906,175 B，0.3.45 是
`binCli-C6U4jU1g.mjs` 14,896,813 B），全量 diff **42 hunk / +213 / −213**；
按 `//#region` 归属 **1755 → 1757 个源模块**，只有 **15 个变 + 2 个新增**，其余字节级不变。

| 复核项 | 0.3.45 | 0.3.47 | 判据 |
| --- | --- | --- | --- |
| `DEEPAI_LANE_HEADERS` 整个对象 | `Theos: "7"` + `Instance: randomBytes(16).hex` | **内容 sha256 相同** | 片段比对 |
| `X-*` 头字面量 | 14 个（含 5 个 `X-DeepAI-Code-*`） | **集合零差异** | 字面量集合 diff |
| `/deepai_code/*` 端点 | 推理 / `/models` / `/theos` / 搜索 / `sessions/*` / `connect/*` | **完全一致**（连 `/deepai_code_instructions` 等非推理串都在） | 字面量集合 md5 相同 |
| 聊天请求体 | 由 `pi-ai` 的 `dist/api/openai-completions.js` 构造 | **该文件 sha256 `4b3875e5…` 与 0.3.45 完全一致**；`pi-ai` / `pi-coding-agent` 仍 **1.3.0** | 解包 `node_modules` |
| `max_completion_tokens` / `reasoning_effort` | 2 / 9 处 | **2 / 9 处**，相关片段逐字一致 | 字面量计数 |
| `previous_response_id` / `item_reference` | 0 / 0 | **0 / 0** | 全库 grep |
| beacon `v=` | `v=${version$2};up=…;pi=…;focus=…` | **同一逻辑**，`version$2` 报 0.3.47 | 源码级 |
| 机器指纹 | `machineId.ts` | **不在 15 个变更模块里**（算法与 Linux `parseLinuxMachineId` 未动） | region hash |
| 凭据文件 schema | `{apiKey,username,isPro,connect?,connectUnavailable?}` | **未动**（`contracts/deepai.ts` 只改状态结构与 `retryAccount` 入参） | Schema diff |

→ 结论：`deepai.AppVersion` 跟到 **0.3.47**，`LaneVersion` 保持 `"7"`，协议逻辑、
请求头、请求体与指纹都不改。网关侧无需改动即可吃 0.3.47 桌面端写出的凭据。

### 84.3 这一轮真正改的：错误人话化 + 账号恢复提示（协议面外）

15 个变更模块 + 2 个新增（`packages/shared/src/startupFailure.ts`、`src/managed/userActivity.ts`）：

- `src/deepai/api.ts`：拒答码白名单加 `theos_insufficient` / `pro_required` /
  `rate_limit_exceeded`（**只进 Sentry 的 `error_codes` / `rejection` tag，不上行**）；
  新增 `deepAIAccountRecovery()`（拒答码 → `sign_in` / `social_sign_in` /
  `verify_email` / `unavailable` 四种面向用户的提示，注释明写「不暴露执法决定」）与
  `deepAIAccountDiagnosticTags()`（统一 tag 结构）。**车道头、`deepAIBeacon`、
  `checkInHeaders()`、`/theos` 分支 0 hunk。**
- `src/deepai/DeepAIAccount.ts`：`/theos` 被拒时置 `allowanceStale` + `accountRecovery`
  + `accountRefusal`，`ensureCheckedIn` 据此**在客户端侧直接失败**、不再打上游、
  也不再刷新额度；`/theos` 失败补一次性 `reportError`；新增 `credentialLock`
  把 `saveCredentials` / `logout` / `connect` 续期串行化；`connect` 会话按
  `session_expires_at` 续期（只在内存与凭据文件里改 `expiresAt`）。
- 启动 / 存储错误人话文案：`startupFailure.ts`（新增）、`persistence/Errors.ts`
  （SQLite 13/`ENOSPC`/`EDQUOT` → 磁盘满、8/`EROFS` → 只读，且**不回显 SQL / 路径**）、
  `orchestration-v2/UserFacingErrors.ts`、`observability/StartupErrorReporting.ts`。
- 托管云工作区契约：`contracts/managedConnection.ts` 增 `cloud-status` / `cloud-create` /
  `cloud-start` 三个 action、`workspace{id,desired,observed,revision,host_id,error}`、
  `session_expires_at`、`errorCode` / `statusCode` / `retryAfterMs`。
- 其余：`provider-pi` 的 `server_adapter.ts`（`now$62…$64` 变量重编号 + 传输错误文案）、
  `auth/RpcAuthorization.ts`、`binCli.ts`、`config.ts`（`ServerDirectoryError`）、
  `managed/hostAdapter.ts`、`shared/managed/{control,host}.ts`。

**对网关的可观测含义**：0.3.47 客户端在 `/theos` 被拒后会**跳过推理请求**，
所以同一账号在桌面端会「安静地不发请求」。网关不跟这条：本项目的策略仍是
「拒绝码是账号终态 → 标记后跳过」（`SocialLoginRequired` / `MachineRequired`），
语义等价，只是记录方式不同。

### 84.4 本轮改动

- `internal/model/types.go`：`AppVersion` 0.3.45 → **0.3.47**，车道注释补 0.3.47 复核，
  AppVersion 注释补 0.3.45 → 0.3.47 的差异清单；
- 注释版本号同步：`internal/deepai/client_test.go`、`internal/machine/machine.go`、
  `internal/machine/machine_test.go`、`internal/gateway/chatbody.go`；
- `README.md` / `README.en.md`：应用版本、版本链、车道复核日期、心跳 `v=`、PKCE 对齐版本、
  ToS 注释标注一并升到 0.3.47；
- `docs/recon.md`：顶部新增 2026-11-23 复核条目（0.3.47，含对照表），§1 / §2 /
  §2.3 / §3 / §5.1 / §5.3 的【源码级】标签与车道路由表、`v=0.3.47` 心跳示例同步。

### 84.5 本机升级与清理

用同一个官方安装包静默升级（`DeepAI-Code-0.3.47-x64.exe /S`）：退出码 0，
`DeepAI Code.exe` 的 `ProductVersion` 变为 **0.3.47.0**、`FileVersion` 0.3.47，
`resources/{app,server}.asar` 与安装包内解包产物 sha256 逐字节一致
（`app.asar` `8156f7da…` / `server.asar` `01d06130…`），`server.asar` 内为
`binCli-BfO7YMNb.mjs`，卸载注册项从 `DeepAI Code 0.3.45` 变为 **`DeepAI Code 0.3.47`（单条，
无重复项）**。安装目录 1.4 GB、9682 个文件，除 `resources/git/etc/{hosts,networks,protocols,services}`
四个 git 自带文件外没有早于本次构建（2026-11-23 12:37）的残留时间戳——即 0.3.45 已被
完全覆盖，没有旧版残留目录。

随后清理：安装包（468 MB）、NSIS 解包目录 `$PLUGINSDIR/app-64.7z` 与解开的应用树
（约 1.8 GB）、白盒比对用的两版 `binCli` / `pi` 运行时副本、
`deepai-code-desktop-updater` 缓存里的 `installer.exe`（468 MB，就是本轮 0.3.47 包），
合计约 **2.8 GB**；用户数据 `~/.deepai-code` 与 `AppData/Roaming/deepai-code-v2` 保持不动。

### 84.6 发版与上线（2026-11-23 16:05 CST）

**发版**：`gh release` 走 `sh scripts/release.sh v0.1.23 --publish`，交叉编译 5 个平台
（linux/amd64、linux/arm64、windows/amd64、darwin/amd64、darwin/arm64）+ `checksums.txt`，
`https://github.com/2951461586/DeepAICode2API/releases/tag/v0.1.23`，标题、tag、资产三处一致
（`name` / `tagName` 均为 `v0.1.23`）。

**上线**：服务器 `/root/DeepAICode2API` 从 `30f74ad` fast-forward 到 `e66c28c`
（`git describe` = `v0.1.23`），工作区无本地改动；`sh scripts/deploy.sh v0.1.23` 构建并启动
镜像 `deepaicode2api:local-20261123-v0.1.23-e66c28c`，健康检查一次通过。

- `/healthz`（宿主 `127.0.0.1:10088`，nginx 终止 TLS）：`accounts=17 ready=17 lane=7
  lane_compiled=7 lane_drift=0 models=27 version=v0.1.23`，`machine_ready=true`；
- **心跳版本已跟到**：容器内二进制含 `0.3.47` 字面量（`deepai.AppVersion` 编译进去），
  下次 `/theos` 签到上报的 `v=` 即为 0.3.47；
- 上一版镜像 `local-20261123-v0.1.22-7-gbfe30d9-bfe30d9` 保留（27.4 MB），回滚：
  `DEEPAI2API_IMAGE=deepaicode2api:local-20261123-v0.1.22-7-gbfe30d9-bfe30d9 docker compose up -d --no-build`；
- 容器内健康检查仍用 `127.0.0.1:10087`，宿主走 `10088`，排障别混；
- 服务器磁盘 `/` 27G/40G（72%），`local-*` 镜像共 3 个（各 27.4 MB），未做额外清理。

---

## 85. 2026-11-24 客户端 0.3.48 同步复核：启动配对令牌 + 目录权限文案轮，协议面仍零变更（v0.1.24）

**触发**：例行扫描。官方 `latest.yml` 从 **0.3.47** 跳到 **0.3.48**
（`releaseDate` 2026-11-23T07:36:17.026Z，距 0.3.47 的 04:38Z 不到 3 小时）。release notes 只有两条：
「修启动时被误要求 pairing token」「电脑权限阻止启动时的恢复指引更清楚」——都在协议面外，
但按惯例仍做全量白盒比对，而不是只看 release notes。

### 85.1 版本核实

| 复核项 | 0.3.47 | 0.3.48 |
| --- | --- | --- |
| `latest.yml` `version` / `releaseDate` | 0.3.47 / 2026-11-23T04:38:15.028Z | **0.3.48 / 2026-11-23T07:36:17.026Z** |
| x64 包 | 490,430,232 B | 490,364,120 B（sha512 `tjgx1vgu…`，与 `latest.yml` 逐字节一致） |
| arm64 包 | 470,326,912 B | 470,313,240 B（sha512 `WoR4oB1c…`） |
| `app.asar` | 51,026,363 B | 51,026,910 B（+547） |
| `server.asar` | 202,965,682 B | 202,966,040 B（+358） |
| `app.asar` `package.json` | 0.3.47（`t3codeCommitHash: 875c2277c21c`） | **0.3.48（`aad4d707c8c2`）** |
| `server.asar` `package.json` | 0.3.47 | 0.3.48（依赖清单逐项一致，只有 `version` 变） |
| 本机 `ProductVersion` | 0.3.47.0 | 复核后静默升级到 **0.3.48.0**（`FileVersion` 0.3.48） |

本轮机器上没有装 asar 工具链，用一个临时 Node 脚本直接按 asar 头结构读文件
（先读 8 字节头拿 pickle 长度，再解出里面的 JSON 头，按 `offset` 定位数据），
只抽需要的几个文件，不落盘 200 MB 全量解包。

### 85.2 协议面复核（逐项）

| 复核项 | 0.3.47 | 0.3.48 | 判据 |
| --- | --- | --- | --- |
| `DEEPAI_LANE_HEADERS` 整块 | `{Theos:"7", Instance:randomBytes(16).hex}` | 逐字节一致（块 sha256 相同） | 源码级 |
| `X-DeepAI-Code-*` 头字面量 | 5 个（Theos / Instance / Machine / Check-In / Beacon） | 集合零差异 | 源码级 |
| `/deepai_code/*`、`/get_usage_summary`、`/speech_to_text` 端点 | — | 字面量与出现次数全部一致 | 源码级 |
| 心跳 `deepAIBeacon()` | `v=${version$2};up=…;pi=…;focus=…` | **逐字节一致**，只有 `version$2` 报 0.3.48 | 源码级 |
| 机器指纹 | `machineId.ts` 逻辑 | 未进变更行（`binCli` 只有 1 行语义改动） | diff 级 |
| 聊天请求体 | 由 `pi-ai` 的 `openai-completions.js` 构造 | pi 仍 1.3.0，该文件 sha256 `4b3875e5…` **完全相同** | 字节级 |
| `binCli` 全量 diff | — | **4 hunk / +5 / −4** | 字节级 |
| `//#region` 源模块数 | 1757 | **1757**（零增删） | 源码级 |

`binCli` 的 4 个 hunk 里 3 个是构建噪声（Sentry debugId、`import "./package-*.mjs"` 的 chunk 名、
`sourceMappingURL`），唯一语义改动见 85.3。

### 85.3 唯一的语义变更：`directory_permission`

`server.asar` → `apps/server/dist/binCli-sW_tgWwL.mjs`（14,906,342 B，0.3.47 为
`binCli-BfO7YMNb.mjs` 14,906,175 B），`classifyStartupFailure()` 开头新增一行：

```js
if (classes.some((item) => item.startsWith("ServerDirectoryError:")) &&
    classes.some((item) => /:(?:EACCES|EPERM):mkdir$/.test(item))) return "directory_permission";
```

桌面端同步（`app.asar` 2320 个条目里只有 4 个变）：

| 文件 | 0.3.47 | 0.3.48 | 改动 |
| --- | --- | --- | --- |
| `apps/desktop/dist-electron/main.cjs` | 5,726,524 B | 5,727,043 B | 6 hunk / +16 / −9 |
| `apps/desktop/dist-electron/preload.cjs` | 32,111 B | 32,139 B | 1 行 |
| `apps/desktop/dist-electron/snapShot-Ds58oKsV.cjs` | 同尺寸 | 同尺寸 | 仅 Sentry debugId |
| `package.json` | 0.3.47 | 0.3.48 | 版本号 |

`main.cjs` 的两处实质改动：

1. `startupFailureMessages` 新增 `directory_permission` 的用户文案（对应 release notes 第 2 条）；
2. 本地环境 bearer token 支持「被拒即失效重取」——原来的单次 memo `getBearerToken` 改成
   `readBearerToken(rejectedToken)`：缓存命中且 `cached.value !== rejectedToken` 才复用，否则清缓存重取；
   新增 `refreshBearerToken`，IPC payload 从 `Void` 改成 `UndefinedOr(String)`，`preload.cjs` 透传
   `rejectedToken`（对应 release notes 第 1 条）。两处都在桌面端本地鉴权 / IPC 侧，不进推理链路。

### 85.4 其余差异全是构建噪声

- `server.asar` 15,514 个条目：同路径内容变化 8 个——`binCli`（换新文件名）、`bin.mjs` /
  `claude-history-worker.mjs`（只换 `import` 的 chunk 名与 debugId）、`client/index.html` 与
  `client/.vite/manifest.json`（只换 chunk 哈希）、`node_modules/.modules.yaml` 与
  `.pnpm-workspace-state-v1.json`（构建元数据）、`package.json`（版本号）。
- 另有 **1937 个 chunk 改名**：每个 chunk 都内嵌本次构建随机的 Sentry debugId，所以一次发版
  会让几乎所有 chunk 的内容哈希连锁变名。按「同名去哈希」一一配对（1937 对，无一落单）后，
  差异只剩 debugId / `sourceMappingURL` / 互相引用的哈希。
- 归一化后仍有数十个文件不同，逐个看下来都是压缩器变量名置换（同一 chunk 里 `st` ↔ `ot`、
  `D` ↔ `O` 之类），指令与字面量集合不变。
- 结论：`deepai.AppVersion` 跟到 **0.3.48**，`LaneVersion` 保持 `"7"`，协议逻辑 / 请求头 /
  请求体 / 指纹全不改，网关无需改动即可吃 0.3.48 桌面端写出的凭据。

### 85.5 代码与文档落地

- `internal/model/types.go`：`AppVersion` 0.3.47 → **0.3.48**；`LaneVersion` 注释补 2026-11-24 复核；
  AppVersion 注释补 0.3.47 → 0.3.48 的差异清单（4 hunk、1757 模块、唯一语义改动）；
- `internal/machine/machine.go` / `machine_test.go`、`internal/deepai/client_test.go`、
  `internal/gateway/chatbody.go`：复核版本列表补 0.3.48；
- `docs/recon.md`：顶部新增 2026-11-24 复核条目（0.3.48，含对照表），`【源码级 0.3.47】`
  标签、`v=0.3.47` 心跳示例、机器指纹与 PKCE 的复核日期同步到 0.3.48；
- `README.md` / `README.en.md`：应用版本、车道复核日期、`DEEPAI2API_LOGIN_PKCE` 对齐版本、
  心跳 `v=` 现值全部跟到 0.3.48（顺手清掉 §一 里重复的一行 `sessions/save_records`）。

### 85.6 本机升级与清理（2026-11-24 08:30 CST）

用同一个官方安装包静默升级（`DeepAI-Code-0.3.48-x64.exe /S`）：退出码 0，耗时 185 s；
`DeepAI Code.exe` 的 `ProductVersion` 变为 **0.3.48.0**（`FileVersion` 0.3.48），
卸载注册项单条 `DeepAI Code 0.3.48`（无重复项），安装目录
`%LOCALAPPDATA%\Programs\deepai-code-desktop` 9682 个文件 / 1,386,573,614 B；
`app.asar` / `server.asar` 尺寸与包内一致（51,026,910 / 202,966,040）；除 `resources/git`
自带的 hosts / networks / protocols / services 外，没有早于本次构建（2026-11-23 15:35:54）
的残留时间戳——即 0.3.47 已被完全覆盖。

随后清理：updater 缓存里的 `installer.exe`（490,364,120 B，就是本轮 0.3.48 包）、
白盒比对用的临时解包目录（安装包 + NSIS `app-64.7z` + 解开的应用树 + 抽取的 `binCli` /
`pi-ai` 副本，约 2.3 GB），合计约 **2.7 GB**；用户数据 `~/.deepai-code` 与
`AppData/Roaming/deepai-code-v2` 保持不动。

### 85.7 发版与上线（2026-11-24 08:48 CST）

**发版**：`sh scripts/release.sh v0.1.24 --publish`，交叉编译 5 个平台（linux/amd64、linux/arm64、
windows/amd64、darwin/amd64、darwin/arm64）+ `checksums.txt`，
`https://github.com/2951461586/DeepAICode2API/releases/tag/v0.1.24`，标题 / tag / 资产三处一致
（`name` / `tagName` 均为 `v0.1.24`）。**踩坑**：先打了本地 tag 没推就给 `--publish`，
`gh release create` 会直接报「tag exists locally but has not been pushed」；
本轮的顺序是 `git push origin main` → `git push origin v0.1.24` → 再跑发布脚本。

**上线**：服务器 `/root/DeepAICode2API` 从 `e66c28c` fast-forward 到 `589266d`
（`git describe` = `v0.1.24`），工作区无本地改动；`sh scripts/deploy.sh v0.1.24` 构建并启动
镜像 `deepaicode2api:local-20261124-v0.1.24-589266d`，健康检查一次通过。

- `/healthz`（宿主 `127.0.0.1:10088`，nginx 终止 TLS）：`accounts=17 ready=17 lane=7
  lane_compiled=7 lane_drift=0 models=27 version=v0.1.24`，`machine_ready=true`；
  刚重启时 `lane_upstream=0`（`/theos` 探测尚未完成），几分钟后回到 7；
- **心跳版本已跟到**：容器内 `/usr/local/bin/deepaicode2api` 的 `strings | grep -o '0\.3\.[0-9]*'`
  只输出 `0.3.48`（无 0.3.47），即下次 `/theos` 签到的 `v=` 就是 0.3.48；
- 上一版镜像 `local-20261123-v0.1.23-e66c28c` 保留（27.4 MB），回滚：
  `DEEPAI2API_IMAGE=deepaicode2api:local-20261123-v0.1.23-e66c28c docker compose up -d --no-build`；
- 容器内健康检查仍用 `127.0.0.1:10087`，宿主走 `10088`，排障别混；
- 服务器磁盘 `/` 25G/40G（65%），`local-*` 镜像 2 个（各 27.4 MB），未做额外清理。

---

## 86. 2026-11-24 后台签到预热：补错误日志、预算 10s → 20s、连续失败退避（v0.1.25）

**触发**：v0.1.24 上线后的运行巡检。`签到预热未完成（不影响推理）` 每 30s 一条，
18 分钟里 16 次，且**每次都恰好 `ms≈10002 / timed_out=true`**。

**定位过程（结论：既不是账号限流，也不是出口坏）**：

- 账号侧：无 403/429、没有 `Requests are temporarily limited`；`balance=178`、
  `lane_version=7`；`POST /admin/api/checkin` 手动探测 **1.06s 成功**，`failures` 归零，
  `quota_due` 变 false。进程内 `checkin.blocked=1` 那个限流命中是**另一个号**
  （`lizi45***`，`last_err` 是推理限流），与预热无关。
- 出口侧：`proxy_cooling=0`；同一条出口 + 同一个号手动 `/theos` 1.06s；
  启动期那 6 条 `出口代理探测失败` 全在别的出口（`fireside:71xx`）。
- 症状会**漂移**：18 分钟里 `ming49798 ×10`、`migueladorno236 ×5`、`zhuhaoyi181 ×1`，
  每轮换「下一个到期账号」继续超时 —— 与「某个号被封 / 被限流」不符。
- 时长恒等于预算 → 是 ctx deadline，不是上游拒绝（拒绝会秒回 403/429 并上
  `CheckInRefusedLock` 静默锁，之后就不再重试）。
- 同客户端对比：热路径指标 `checkin attempts=7 / p50=500ms / p95=1s / timeouts=1`，
  而预热 **16/16 全超时**。

**根因**：预热挑的都是「到期但闲置」的号，连接是**冷的**；住宅代理冷启动实测 6–8s
（`internal/server/proxyhealth.go` 里 `proxyProbeTimeout` 的注释本来就记着这个数），
加 TLS 与上游 RTT，10s 预算正好卡在临界值 → 每轮必超时；失败后只有
`attemptAt` 的 30s 最小间隔，于是变成「每 30s 白打一次 `/theos` + 刷一条日志」的
死循环。热路径与手动探测走的是热连接，所以从来没暴露。

### 86.1 改动（`internal/server/warmcheckin.go`、`tasks.go`）

1. **补错误日志**：`签到预热未完成` 原来只有 `ms` / `timed_out`，分不清「我方预算」
   还是「CONNECT 被重置 / 上游 5xx」。现在带 `err` 与 `fails`。
2. **预算 10s → 20s**：`warmCheckInBudget = 20s`；轮级 ctx 60s → 120s
   （8 个号 / 2 并发 × 20s = 80s 最坏情况装得下）。
3. **连续失败退避**：新增 `warmCooldown`（按账号 ID，零值可用，4096 条上限并顺带
   清理过期项），连续失败 1/2/3/4/5+ 次 → 2m / 4m / 8m / 16m / 20m 不再预热，
   成功一次立即清零。**只影响预热**：热路径 `EnsureCheckIn` 的语义与预算不变。

### 86.2 测试

- `TestWarmCooldownBackoffCurve`：退避曲线 2/4/8/16/20/20 分钟、窗口内外放行判据、
  成功清零；
- `TestWarmCooldownZeroValue`：零值可用；
- `TestWarmCheckInsHonoursCooldown`：退避中的账号这一轮上游请求数必须为 0
  （这条直接锁住「不再每 30s 白打一次」）；
- 既有 `TestWarmCheckInsConsumesDueOnce` / `TestWarmCheckInsSkipsDisabled` 保持通过；
- `gofmt` / `go build` / `go vet` / `go test ./...` 全绿。

### 86.3 巡检时顺带发现（未在本轮处理）

- **请求体闸门 WARN 34 次 / 18 分钟**（v0.1.24 新增的字节闸门）：
  `bytes=490,787` 与 `1,146,714`，而 `limit=196,608`（192 KiB）—— 这些请求**已经超过
  上游静默截断阈值**（issue #7），模型 `deepseek-v4.1-flash`，端点 `messages` / `responses`。
  这是「上下文已在被截断（失忆）」的真实信号，值得单独查是哪个 key / 会话在发超长上下文。
- 进程内 `upstream_errors`：`/chat/completions code=transport ×5`（重启后 18 分钟），
  与账号的 `last_err: Gateway Timeout` 同源，属出口/上游瞬断。

### 86.4 发版、上线与效果观察（2026-11-24 09:40 CST）

**发版**：`v0.1.25`（`71c325b`），5 平台交叉编译 + `checksums.txt`，
`https://github.com/2951461586/DeepAICode2API/releases/tag/v0.1.25`，标题 / tag / 资产一致。

**上线**：服务器 `/root/DeepAICode2API` 从 `589266d` fast-forward 到 `71c325b`，
`sh scripts/deploy.sh v0.1.25` 构建并启动镜像
`deepaicode2api:local-20261124-v0.1.25-71c325b`，健康检查一次通过：
`version=v0.1.25`、`accounts=17 ready=17 lane=7 lane_upstream=7`。

**效果（上线后 5 分钟）**：5 轮预热共消化 **8 + 8 + 7 + 7 + 1 = 31 个到期账号**，
`签到预热未完成` **0 次**（改前是每 30s 一条、16/16 全超时）；账号侧
`quota_due` 全为 false，`/healthz` 的 `quota_fresh` 4（半衰期内的号本来就只 1~4 个）。

→ 反证了 86 节的判断：冷连接确实卡在 10s 预算边缘，20s 之下全部一次成功；
退避这一轮没被触发（没有失败可退），属于兜底而不是主路径。

**回滚**：`DEEPAI2API_IMAGE=deepaicode2api:local-20261124-v0.1.24-589266d docker compose up -d --no-build`

---

## 87. 2026-11-25 客户端 0.3.50 同步复核：agent 运行时迁移（pi → dsh），协议面仍零变更；模型目录 27 → 28（v0.1.26）

**触发**：例行扫描。官方 `latest.yml` 从 **0.3.48** 跳到 **0.3.50**
（`releaseDate` 2026-11-24T05:37:49.435Z）。release notes 说明本轮「恢复 skills / 斜杠命令 /
goal mode / 压缩 / 用量统计 / 托管模型设置」，看起来是功能轮；白盒比对后发现底层是
**agent 运行时整体迁移**（`@earendil-works/pi-*` → `@deepseek-ai/dsh-*`），所以逐项复核了协议面。

### 87.1 版本核实

| 复核项 | 0.3.48 | 0.3.50 |
| --- | --- | --- |
| `latest.yml` `version` / `releaseDate` | 0.3.48 / 2026-11-23T07:36:17Z | **0.3.50 / 2026-11-24T05:37:49Z** |
| x64 包 | 490,364,120 B | 509,379,384 B（sha512 `gFLL4LJN…`，与 `latest.yml` 逐字节一致） |
| arm64 包 | 470,313,240 B | 488,534,408 B（sha512 `dUy0eEHY…`） |
| `app.asar` | 51,026,910 B / 2320 条目 | 46,667,328 B / **2485 条目**（新增 vendored undici 8.11.2 等） |
| `server.asar` | 202,966,040 B / 15,514 条目 | 279,410,481 B / **26,602 条目** |
| `app.asar` `package.json` | 0.3.48（`t3codeCommitHash: aad4d707c8c2`） | **0.3.50（`331d230b9e9e`）** |
| `binCli` | 14,906,342 B / 1757 个 `//#region` 模块 | 15,004,074 B / **1770 个** |
| 本机 `ProductVersion` | 0.3.48.0 | 复核后静默升级到 **0.3.50.0** |

### 87.2 协议面复核（逐项）

| 复核项 | 0.3.48 | 0.3.50 | 判据 |
| --- | --- | --- | --- |
| `DEEPAI_LANE_HEADERS` 整块 | `{Theos:"7", Instance:randomBytes(16).hex}` | **逐字节一致**（车道仍 7，未抬到 8） | 源码级 |
| `X-DeepAI-Code-*` 头字面量 | 5 个（Theos / Instance / Machine / Check-In / Beacon） | **集合零差异** | 源码级 |
| `/deepai_code/*`、`/get_usage_summary`、`/speech_to_text` 端点 | — | **字面量集合零差异**；只多一个本地回环归一化 `/v1/chat/completions` | 源码级 |
| 心跳 `deepAIBeacon()` | `v=${version$2};up=…;pi=…;focus=…` | **逐字节一致**，只有 `version$2` 报 0.3.50 | 源码级 |
| 机器指纹 | `machineId.ts` 逻辑 | **区域 sha256 完全相同**（`d8750df9…`） | 源码级 |
| 聊天请求体 | 由 `pi-ai` 的 `openai-completions.js` 构造 | pi 仍 **1.3.0**；该文件 `4b3875e5…` → `f0dd1d00…`，差异**只有 5 行 `extra_content` 回填**（仅当上游下发过工具调用 `extra_content` 时才出现） | 字节级 |
| `previous_response_id` / `item_reference` | 0 / 0 | **0 / 0** | 源码级 |
| `/theos` 请求形态 | `checkInHeaders()` + 3 个头 | **未变**（只把时间源从 wall clock 换成 monotonic + wall 双计） | 源码级 |

`binCli` 全量 diff **1012 hunk / +4335 / −2098**，151 个 `//#region` 有改动；但落在
`DEEPAI_LANE_HEADERS`、`machineId.ts`、`deepAIBeacon`、`mountDeepAIApi` 的普通头与
`/theos` 分支上的 hunk 是 **0**。改动集中在 `src/orchestration-v2/*`、`src/deepai/*`
（新增 harness 路由）、`packages/contracts/src/*` 与 `packages/provider-*`。

### 87.3 本轮真正的变化：运行时迁移 + 两个要登记的细节

1. **运行时迁移**：`server.asar` 新增 `@deepseek-ai/dsh-*`（0.2.3-alpha.2）整套运行时与
   `@deepseek-ai/dsh-llm-pi-ai`（内含 pin 住的 pi-ai 1.3.0），移除旧的顶层
   `@earendil-works/pi-ai` 依赖；新增 `src/deepai/DeepSeekHarness.ts` /
   `DeepSeekHarnessDriver.ts` / `HarnessRouter.ts` / `hostedHarness*.ts` /
   `HostedOpenCodeDiscovery.ts` / `DeepAIOpenCodeDriver.ts`。
   `HarnessRouter` 把 `minimax-m3` 固定到 OpenCode harness、把 `DEEPSEEK_HOSTED_MODELS`
   固定到 DeepSeek（dsh）harness；`localTransport` 用 scoped capability 限制每个 harness
   只能访问 `/chat/completions` 与其模型集合。全在本地编排面。
2. **默认上游换成 `https://api2.deepai.org`**（`T3CODE_DEEPAI_API2=false` 退回）。
   实测两个 origin 行为一致：车道 7 均 401 `auth_required`、8 均 426；
   `/theos` 对同一账号的「temporarily unavailable」在两边也一致。网关默认仍用
   `api.deepai.org`，需要时用 `DEEPAI_API_ORIGIN` 切换，本轮不改默认值。
3. **`REASONING_REPLAY_MODELS`（10 个）打开 pi-ai 的
   `requiresReasoningContentOnAssistantMessages`**：assistant 历史缺 `reasoning_content`
   时补空串。这是客户端构造历史的行为，网关只透传，不改请求语义。

### 87.4 模型目录 27 → 28

线上 `/v1/models`（重启后刷新）为 **28 条：12 免费 / 16 付费**。与 11-18 快照逐字段比对，
只多一个免费模型：

| ID | 名称 | 上下文 | 最大输出 | Theos/次 | input |
| --- | --- | ---: | ---: | ---: | --- |
| `claude-haiku-5-5` | Claude Haiku 5.5 | 95,000 | 64,000 | **0** | text+image |

其余 27 条 `id` / `name` / `contextWindow` / `maxTokens` / `theosPerRequest` / `input` / `api`
全部未变，`default` 仍 `glm-5.3-flash`，无下线。README 两张模型表已补该行并改成 28。

### 87.5 代码与文档落地

- `internal/model/types.go`：`AppVersion` 0.3.48 → **0.3.50**；`LaneVersion` 保持 `"7"`，
  注释补 2026-11-24 双版本复核；AppVersion 注释补 0.3.48 → 0.3.50 的差异清单；
- 版本链同步：`internal/machine/machine.go` / `machine_test.go`、`deepai/client_test.go`、
  `gateway/chatbody.go`（请求体构造者文件从「字节级一致」改为「只多 `extra_content` 回填」）；
- `README.md` / `README.en.md`：应用版本、车道复核日期、`DEEPAI2API_LOGIN_PKCE`、
  心跳 `v=`、模型表（28 个）与启动样例（`28 models`）；
- `docs/recon.md`：顶部新增 0.3.50 复核条目与对照表，`【源码级】` 标签同步；
- `scripts/release.sh`：原来 `gh release upload "$VER" dist/*` 会把 dist 里**历史版本的
  release notes**（已 gitignore、长期累积）一起挂到每个 Release 上。改成只上传
  「本版二进制 + checksums + 本版 notes」，并顺手删掉 v0.1.26 上 13 份旧 notes 资产。

### 87.6 本机升级与清理（2026-11-24 22:36 CST）

用官方 NSIS 安装包静默升级（`DeepAI-Code-0.3.50-x64.exe /S`）：退出码 0，
`DeepAI Code.exe` 的 `ProductVersion` 变为 **0.3.50.0**（`FileVersion` 0.3.50）。

**安装形态变了**：0.3.50 改成 **machine-wide** 安装 —— `C:\Program Files\DeepAI Code`
（9,696 个文件 / 1,494,555,341 B），卸载项 `"DeepAI Code 0.3.50" /allusers`，注册表只有一条；
旧的 per-user 安装 `%LOCALAPPDATA%\Programs\deepai-code-desktop` 已被安装器删除，
没有残留目录。

清理：updater 缓存里的 `installer.exe`（509,379,384 B，就是本轮安装包）+
白盒比对用的临时解包目录（两个安装包、两个 NSIS `app-64.7z`、两套应用树与抽取的
`binCli` / `openai-completions.js`，共 **2.5 GB**）。用户数据 `~/.deepai-code` 与
`AppData\Roaming\deepai-code-v2` 保持不动。

### 87.7 发版与上线（2026-11-24 22:45 CST）

**发版**：`v0.1.26`（`635af25`），5 平台交叉编译 + `checksums.txt`，
`https://github.com/2951461586/DeepAICode2API/releases/tag/v0.1.26`，标题 / tag / 资产一致
（资产只有本版 6 个文件 + 本版 notes，已无历史 notes 噪声）。

**上线**：服务器 `/root/DeepAICode2API` 从 `71c325b` fast-forward 到 `635af25`，
`sh scripts/deploy.sh v0.1.26` 构建并启动镜像
`deepaicode2api:local-20261124-v0.1.26-635af25`，健康检查一次通过：

- `/healthz`：`accounts=17 ready=17 lane=7 lane_compiled=7 lane_drift=0 models=28
  version=v0.1.26`、`machine_ready=true`；容器内 `strings` 只输出 `0.3.50`（无 0.3.48 残留）；
- **`lane_upstream` 仍为 0**：不是本次部署的问题 —— 手工触发两批 `/admin/api/checkin`
  （共 3 个号）全部返回 `查询 Theos: DeepAI models are temporarily unavailable. Try again later.`，
  同一账号在 `api.deepai.org` 与 `api2.deepai.org` 上结果一致；同时 `/v1/models` 刷新与
  `/v1/chat/completions` 推理都正常（启动后已拉到 28 个模型、指纹测试的聊天请求 200）。
  账号缓存的 `theos.lane_version` 仍是 7，`/theos` 恢复后 `lane_upstream` 会自动回到 7；
- 镜像只保留 2 个：当前 `local-20261124-v0.1.26-635af25` 与回滚用的
  `local-20261124-v0.1.25-71c325b`（各 27.4 MB），无更早的旧镜像。
- 回滚：`DEEPAI2API_IMAGE=deepaicode2api:local-20261124-v0.1.25-71c325b docker compose up -d --no-build`

### 87.8 模型指纹实测（0.3.50 上线后）

方法沿用 `docs/model-fingerprint-2026-11-10.md`：`npx lmfpd@latest`，`-a chatcompletion`、
`-p 1`（顺序采样）、`--count 3`；`gpt-6-astra` 需 `-a responses`（本轮未测，50 Theos/次）。
为不污染线上密钥表，临时建了一把 `fingerprint-check-20261124` 密钥，测完即删。

| 模型 | 有效样本 | 概率状态 | 判定为 | 家族 | 结论 |
| --- | ---: | --- | --- | --- | --- |
| `claude-haiku-5-5`（新） | **3/3** | reference_calibrated，p=0.296 | claude-fable-5.2 | **claude** | ✅ 家族对齐（参考库里没有 haiku，只能到家族级） |
| `qwen-3.8-flash`（对照） | **3/3** | reference_calibrated，p=0.598 | gpt-6-astra | gpt | ❌ 与目录名不符（与 11-10 的 qwen3.8-flash 0.912 也不同） |
| `glm-5.3-flash`（对照） | 2/3 | unavailable | grok-4.6 / openpangu-2.0-flash（两次跑） | grok / openpangu | ⚠️ 无法判定：一次样本首字节超 180s |
| `deepseek-v4.1-flash`（对照） | 2/3 | unavailable | gemini-4-carbon | gemini | ⚠️ 无法判定：一次样本空输出 |

判读注意：

- 检测器参考库本轮是 **76 个模型的 `shared-detector-v2`**（`reference_sha256 89f2a3ea…`），
  与 11-10 那次不是同一个库，**跨轮绝对值不可直接比较**；能比较的是「同一轮里 3/3 样本
  给出的家族是否与目录名一致」；
- 空样本不是网关 bug：日志里对应请求多为 `499 context canceled`（lmfpd 的首字节超时）或
  一次 `502 stream error: stream ID 31; INTERNAL_ERROR; received from peer`（上游 31 分钟后
  断流）；非流式（`-ns`）在 90s 预算下全部超时（线上非流式 p95 本身就是 300s），说明
  长提示下上游首字节/吞吐偶发不稳，属于上游侧抖动；
- 结论：**新模型 `claude-haiku-5-5` 的家族指纹对齐**；但**整个目录“指纹对齐”不能宣称成立** ——
  对照里 `qwen-3.8-flash` 3/3 被判成 GPT 家族，`glm-5.3-flash` / `deepseek-v4.1-flash`
  样本不足。这与 11-10 的历史结论一致：部分目录名并不对应真实路由，检测器只能作为参考，
  要固定参数、多轮重复再下结论。

---

## 88. 2026-11-25 客户端 0.3.52 同步复核：车道 7 → 8 + 新增自证头 `X-DeepAI-Code-Proof`（v0.1.27）

**触发**：例行扫描。官方 `latest.yml` 从 **0.3.50** 跳到 **0.3.52**
（`releaseDate` 2026-11-25T00:50:10.886Z）。release notes 是修 bug 轮（中文等非拉丁语长会话
压缩后不再失败、部分模型起不来、大图片、Linux 图片提示、输出过多的命令卡顿、切权限模式时
agent 重启、Windows 上模型列表 / secrets 被别的程序占用、安装没完成的 agent 起不来、本地库
损坏导致反复重启、Podman WSL 发行版、无关联程序的链接），但白盒比对发现**协议面本轮真的变了**：
车道抬到 8，并且第一次新增了一个请求头。

### 88.1 版本核实

| 复核项 | 0.3.50 | 0.3.52 |
| --- | --- | --- |
| `latest.yml` `version` / `releaseDate` | 0.3.50 / 2026-11-24T05:37:49Z | **0.3.52 / 2026-11-25T00:50:10Z** |
| x64 包 | 509,379,384 B | **586,881,344 B**（sha512 `j5LBDdKU…`，与 `latest.yml` 逐字节一致） |
| arm64 包 | 488,534,408 B | **565,693,024 B**（sha512 `cx/6sQF2A…`） |
| `app.asar` | 46,667,328 B | **46,674,489 B**（`package.json` 0.3.52，`t3codeCommitHash: 20b44c095c22`） |
| `server.asar` | 279,410,481 B / 26,602 条目 | **269,365,520 B / 26,699 条目** |
| `binCli` | `binCli-COh41gMK.mjs` 15,004,074 B | **`binCli-B89xRT2q.mjs` 15,039,943 B** |

包体变大 77 MB 主要是渲染层（下载页给的仍是 x64 NSIS 单包）：白盒只碰
`resources/{app,server}.asar` 与其中的 `binCli`。

### 88.2 协议面复核（逐项）

比对对象：本机已装的 0.3.50（`C:\Program Files\DeepAI Code
esources\server.asar`）与新包解出的 0.3.52。

| 复核项 | 0.3.50 | 0.3.52 | 判据 |
| --- | --- | --- | --- |
| `DEEPAI_LANE_HEADERS` 整块 | `{Theos:"7", Instance:randomBytes(16).hex}` | **`Theos:"8"`**（实例号粒度不变） | 源码级 |
| `X-DeepAI-Code-*` 头字面量 | 14 个 `X-*` 字面量、5 个 Code 头 | **+`X-DeepAI-Code-Proof`（第 6 个）** | 源码级 |
| `/deepai_code/*`、`/get_usage_summary`、`/speech_to_text`、`/sessions/*` 端点 | — | **字面量集合零差异** | 源码级 |
| 心跳 `deepAIBeacon()` | `v=${version$2};up=…;pi=…;focus=…` | **逐字节一致**，`version$2` 报 0.3.52 | 源码级 |
| 机器指纹 | `machineId.ts` 区域 3571 B | **区域 sha256 完全相同**（`d8750df9…`） | 源码级 |
| 聊天请求体 | 顶层 `pi-ai` `openai-completions.js` | **sha256 `f0dd1d00…` 与 0.3.50 完全相同**（字节级）；`dsh-llm-pi-ai` 内嵌副本变（新增 `openrouter-cost` / `streaming-json`），但 `max_tokens` / `max_completion_tokens` / `reasoning_effort` / `prompt_cache_key` / `reasoning_content` 字段集合不变 | 字节级 |
| `previous_response_id` / `item_reference` | 0 / 0 | **0 / 0** | 源码级 |
| 凭据文件 `deepai-account.bin` | `{apiKey,username,isPro,…}` | **Schema 未动** | 源码级 |

`binCli` 按 `;` 切段做 `SequenceMatcher`：**593 个变更块 / +1594 / −1262 段**。
落在 `src/deepai/*` 的只有 5 个模块：`api.ts`（车道 + 证明请求构造）、`DeepAIAccount.ts`
（`checkInHeaders(apiKey)` 异步化、`callProof`）、`localTransport.ts`（模型调用带头）、
新增 `laneProof.ts` 与 `resourceTelemetry/ResourceMonitorBinary.ts`；其余集中在
`src/orchestration-v2/Orchestrator.ts`（146 块）、`packages/provider-acp`（63 块）、
`provider-pi`（17 块）、katex（33 块）等编排/渲染面。

### 88.3 本轮唯一的新协议元素：`X-DeepAI-Code-Proof`

`src/deepai/laneProof.ts`：值来自随包原生 helper `resource-monitor --attest`
（Rust `native/resource-monitor/src/attest.rs`）用「本构建的密钥」算出的 24–64 位 hex，
一问一答（JSON 行，串行，5s 超时）。

- `/theos`：`{n:签到 nonce | "", a: sha256(apiKey), m: 机器指纹, i: 实例号, v: 版本}`；
- 模型调用（`localTransport` 与 `accountRequest` 的 `/chat/completions`）：
  `{n: 上次签到 nonce, b: sha256(请求体)}`，没有签到 nonce 时不发；
- helper 缺失 / 超时 / 输出不合规 → **省略该头**，请求照发（不影响可用性）；
- 源码注释明确写了 ToS §4：**不允许把 helper 复制进其它客户端**。

**网关的处理：只登记头名（`model.HeaderProof`），不实现、不发送。** 依据是 88.4 的实测 ——
上游当前不校验它；而实现它必须从客户端抠出密钥，正是注释明确禁止的行为。

### 88.4 线上实测（2026-11-25，真实账号，单请求）

| 端点 | lane 6 | lane 7 | lane 8 | lane 9 |
| --- | --- | --- | --- | --- |
| `GET /deepai_code/models` | 拒绝 | 200（28 个） | **200（28 个）** | 拒绝 |
| `GET /deepai_code/theos` | 拒绝 | 200（回 `lane_version: 8`） | **200（回 `lane_version: 8`）** | 拒绝 |
| `POST /deepai_code/chat/completions` | 未测 | 未测 | **200** | 未测 |

- 拒绝文案是 `This version of DeepAI Code is no longer supported. Please update the app.`
  （不是 426 错误码），即**门槛又换了形态：窗口 7 / 8**；
- **Proof 头不被校验**：`/theos` 与 `/chat/completions` 在「不发 / 64 位乱填 / 24 位乱填」
  三种情况下全部 200，`/theos` 照常下发 `check_in` nonce；
- 模型目录 **28 条（12 免费 / 16 付费）逐字段未变**，且**车道 7 与车道 8 拿到的目录完全相同**；
- 线上网关（v0.1.26，车道 7）的 `/healthz` 在复核期间已经报出 `lane_upstream: 8, lane_drift: 1`
  —— 与上面的矩阵一致：旧车道还能用，但已经不是当前车道。

### 88.5 代码与文档落地

- `internal/model/types.go`：`AppVersion` 0.3.50 → **0.3.52**、`LaneVersion` `"7"` → **`"8"`**；
  `LaneVersion` 注释补 2026-11-25 的窗口形态实测；`AppVersion` 注释补 0.3.50 → 0.3.52 的差异清单；
  新增 `HeaderProof`（只登记，附「不实现」的理由与实测结论）；
- 测试锚点：`deepai/client_test.go`（车道 8）、`observe/metrics_test.go`（`gateway_lane 8`）、
  `server/lane_test.go`（探测场景 7→9 上移一档，保留「旧状态文件 6 → 编译值 8」用例）；
- 版本链注释同步：`gateway/chatbody.go`、`machine/machine.go`、`machine/machine_test.go`；
- `README.md` / `README.en.md`：应用版本、车道（含 0.3.52 抬到 8）、车道门槛三次形态、
  `X-DeepAI-Code-Proof` 行、模型目录 11-25 复核结论、PKCE 默认值、心跳 `v=`、ToS 声明版本链；
- `docs/recon.md`：顶部新增 0.3.52 复核块（含 Proof 的请求构造与「上游不校验」实测）、
  §3 头表加 Proof、车道门槛矩阵新增 2026-11-25 行并改写「探测的局限」、`【源码级】` 标签跟进。

### 88.6 本机桌面端升级 0.3.50 → 0.3.52（2026-11-25 15:37 CST，提权安装）

0.3.50 起安装器是 machine-wide，需要提权；本轮由用户确认 UAC 后静默安装：

```powershell
Start-Process -FilePath 'DeepAI-Code-0.3.52-x64.exe' -ArgumentList '/S' -Verb RunAs -Wait
# ExitCode=0
```

**安装形态又变回 per-user**：0.3.52 装到 `%LOCALAPPDATA%\Programs\deepai-code-desktop`，
卸载项是 HKCU 的「DeepAI Code 0.3.52」，**0.3.50 的 `C:\Program Files\DeepAI Code`（machine-wide）
被安装器删掉，HKLM 无残留**。核对结果：

| 项 | 值 |
| --- | --- |
| `DeepAI Code.exe` | `ProductVersion 0.3.52.0` / `FileVersion 0.3.52` |
| `resources/app.asar` | 46,674,489 B（与本轮解包比对的 0.3.52 包一致） |
| `resources/server.asar` | 269,365,520 B（同上） |
| `wsl-runtime.tar.gz` | 195,479,586 B（0.3.50 为 115,961,053 B，安装包增大主要来自这里） |
| 凭据文件 `~/.deepai-code/userdata/secrets/deepai-account.bin` | **未改写**（仍是 2026-11-07 的 88 B，Schema 未变） |

装完用 `go run ./cmd/probe` 直接读桌面端凭据验证：`模型目录: 28 个，默认 glm-5.3-flash`
（首次调用遇到一次上游 `EOF`，重试即成功，属于上游抖动）。安装包与临时解包目录随即清理。

### 88.7 发版与上线（2026-11-25 15:10 CST）

**发版**：`v0.1.27`（`1b24cca`），5 平台交叉编译 + `checksums.txt`，
`https://github.com/2951461586/DeepAICode2API/releases/tag/v0.1.27`（只挂本版资产 + 本版 notes）。

**上线**：服务器 `/root/DeepAICode2API` 从 `635af25` fast-forward 到 `1b24cca`，
`sh scripts/deploy.sh v0.1.27` 构建并启动镜像
`deepaicode2api:local-20261125-v0.1.27-1b24cca`，健康检查一次通过：

- `/healthz`：`accounts=17 ready=17 lane=8 lane_compiled=8 lane_drift=0 lane_upstream=8 models=28
  version=v0.1.27`、`machine_ready=true`；容器内二进制里 `0.3.52` 1 处、`0.3.50` / `0.3.48` 0 处；
- 启动日志：`模型目录已更新：28 个模型，默认 glm-5.3-flash`、
  `[lane] 上游车道: 8（网关当前发 8，编译期 8）`（无 drift 告警）；
- **端到端实测**：临时建一把 `sync-check-20261125` 密钥 → `GET /v1/models` 28 条、
  `POST /v1/chat/completions`（`glm-5.3-flash`）**200** 且返回正文与 `reasoning_details`，
  `/admin/api/overview` 显示 `lane_upstream: 8`；测完立刻删除该密钥（列表回到只剩
  `liziai-deepai`）；
- 镜像：按用户要求**只保留当前版** `local-20261125-v0.1.27-1b24cca`（27.4 MB），
  v0.1.26 / v0.1.25 两个备份镜像都已删除（`docker images` 里只剩这一条）。
- 回滚方式相应变成「按 tag 重建」：`cd /root/DeepAICode2API && git checkout v0.1.26 &&   GIT_TAG=v0.1.26 sh scripts/deploy.sh v0.1.26`（脚本会校验 tag 与 HEAD 一致）。

> 注意：v0.1.26 那条「`lane_upstream` 为 0 / `/theos` temporarily unavailable」的遗留问题
> 本轮已自然恢复 —— 本次 `/theos` 正常回 `lane_version: 8`，签到与额度刷新都通。

---

## 89. 2026-11-25 线上体检 + 模型指纹第二轮（v0.1.27，无代码变更）

**触发**：例行「扫线上 + 测指纹」。线上就是 v0.1.27（`1b24cca`），本轮**不动代码、不发版**，
只做只读体检、一次聚焦 4 模型的指纹实测，并把「指纹对不上是不是因为客户端逆向不全」
这条反复出现的疑问用可观测证据证伪/证实。

本轮所有临时密钥用完即删：`fp-check-20261125b`、`proto-check-20261125` 已删；
另有一把**并行会话**留下的 `fp-probe-20261125`（85 次请求，测完无人清理）也已删除。
收尾时 `/admin/api/keys` 只剩 `liziai-deepai`。

### 89.1 线上运行情况（`deepai2api.liziai.cloud` → nginx → 127.0.0.1:10088）

> 注意端口：容器 10087 映射到**宿主 10088**，宿主上 `curl 127.0.0.1:10087` 是空响应，
> `/healthz`、`/admin/api/*`、`/metrics` 都要打 10088（宿主侧没有容器内的 wget 兜底）。

| 项 | 实测（容器启动于 07:11 UTC，约 3 h） |
| --- | --- |
| 版本 / 镜像 | `v0.1.27` / `deepaicode2api:local-20261125-v0.1.27-1b24cca`，`healthy`，`restarts=0` |
| 车道 | `lane=8 lane_compiled=8 lane_upstream=8 lane_drift=0` |
| 模型 | 28 个，默认 `glm-5.3-flash`，`/v1/models` 200 |
| 号池 | accounts=17、ready=17、degraded=0、blocked=0、`machine_ready=true`、`quota_fresh=4` |
| 请求量 | 2xx=3153、3xx=4、4xx=99、5xx=59（本次启动以来） |
| 上游拒绝 | `transport` 261、`session_busy`(409) 35+3、`context_length_exceeded`(400) 24、`theos_exhausted`(403) 1 |
| 延迟 | 整体 p50 30 s / p95 300 s；chat p50 30 s / p95 120 s；responses、messages p95 300 s |
| 签到 | 229 次尝试、**161 次慢阻塞**（≥`checkin_block_ms`=2.5 s）、**155 次超预算**（5 s），p50=p95=5 s |
| 请求体接近截断阈值 | **690 条**告警（issue #7，阈值 196,608 B，实测有 1 MB 级 body） |
| 资源 | 内存 2.1/3.9 GB、磁盘 68% |

三条待跟进（都不是本次回归）：

1. **3 个号 Theos 余额为负**：`yvbeghihag6wvjd` −13.89、`zupxzenogljb` −15.81、`pwvjkhiq1hwz` −0.05；
   付费模型对它们会 403 `theos_exhausted`。`quota_fresh` 只有 4/17 说明额度刷新偏慢。
2. **签到仍在热路径白等**：229 次里 155 次耗满 5 s 预算、161 次越过 2.5 s 告警线。
   功能上没坏（17 个号 `theos.lane_version` 全是 8、余额在刷新），但每次都推迟首字节。
3. **`body_near_cap` 690 条**：`deepseek-v4.1-flash` 有 1,027,760 B 的请求体，
   远超 196,608 B 的静默截断阈值，仍在 200 —— 属于「透传成功但可能已被上游截断」的灰区。

### 89.2 指纹实测（lmfpd，参考库 `shared-detector-v2` / 76 模型 / `89f2a3ea…`）

参数：`-a chatcompletion`、**默认 SSE（不用 `-ns`）**、`-p 1`、`--count 3`、`--timeout 180`
（`claude-haiku-5-5` 重试用 300）。选 4 个模型是为了与 §87.8（11-24）同口径可比：
1 个最新免费模型 + 3 个对照。

| 模型 | 有效样本 | 概率状态 | 判定为 | 家族 | 与目录名 |
| --- | ---: | --- | --- | --- | --- |
| `qwen-3.8-flash` | **3/3** | reference_calibrated，p=0.361 | qwen3.8-omni-flash | **qwen** | ✅ 家族对齐 |
| `glm-5.3-flash` | **3/3** | reference_calibrated，p=0.503 | grok-4.6 | grok | ❌ 与 §87.8 的 0.503 / grok-4.6 **逐位复现** |
| `deepseek-v4.1-flash` | **3/3** | reference_calibrated，p=0.205 | mimo-v2.5-pro | mimo | ❌ 真身 `deepseek-v4.1-flash-1017` 只排第 3（p=0.112） |
| `claude-haiku-5-5` | 1/3（重试 2/3） | unavailable | deepseek-v4.1-flash（1 样本）/ openpangu-2.0-flash（2 样本） | deepseek / openpangu | ⚠️ **待复测** |

网关侧对应观测（同一批请求，含复测）：**19 次上游请求：15×200、4×499**。4 次 499 里
3 次是 `claude-haiku-5-5`（两次运行，`latency_ms` 179,931 / 179,938，正好是 lmfpd 的 180 s
首字节超时），1 次是 `deepseek-v4.1-flash` 复测的第三条（流了 37 KB 后撞 168 s）；
当时并行还有另一个会话在用 `-ns` 非流式打同一条线上，把队列压满了。四个模型全是免费档，
**Theos 消耗为 0**。

复测 `deepseek-v4.1-flash`（同参数、19 分钟后）：**3/3 有效、openpangu-2.0-pro、p=0.920**。
同一模型、同一请求形状、同一参考库，20 分钟内给出两个完全不同且都「高置信」的答案 ——
这条数据是 §89.3 的关键证据。

### 89.3 「指纹不符 = 客户端逆向不全」不成立（协议面对齐的证据）

先把可测的协议面逐项对齐。同一模型（`glm-5.3-flash`）、同一提示、非流式，
「经网关」与「桌面端形状直连上游」（`go run ./cmd/probe`，用的是 `deepai.NewClient()`，
即 `BrowserFingerprint=false` 的推理形态）对比：

| 项 | 经网关 v0.1.27 | 直连上游（桌面端形状） |
| --- | --- | --- |
| HTTP | 200 | 200 |
| `id` | `gen-e59bff1e…`（32 hex） | `gen-8fcb98b8…`（32 hex） |
| `model` 回显 | `glm-5.3-flash`（网关按目录归一） | `zai/glm-5.3-flash` |
| `system_fingerprint` | `fp_wip25d53el` | `fp_65j0eshvcd` |
| `provider` / `service_tier` | 无 | 无 |
| `reasoning_details[0].format` | `unknown` | `unknown` |
| `usage` 字段集合 | 同上游（含 `*_tokens_details`） | 同上游 |

再叠加四类长期观测：

1. **请求体形状一次通过**：本次启动以来 `gateway_fallback_total{reason="body_shape"} = 0`，
   即上游从未以「请求体不是 DeepAI Code 发的」拒绝我们的首个 body（11-10 那次是 75 次）。
2. **车道 / 模型目录 / 签到逐项对齐**：`lane_upstream=8`、17/17 账号 `theos.lane_version=8`、
   目录 28 条与桌面端逐字段一致；`/theos` 正常下发 `check_in` nonce。
3. **`X-DeepAI-Code-Proof` 未发不影响对齐**：§88.4 已实测「不发 / 64 位乱填 / 24 位乱填」
   三种情况 `/theos` 与 `/chat/completions` 全部 200；桌面端 helper 缺失时自己也会省略该头。
4. **响应形状与 §3.1 的 2026-11-13 结论一致**：`gen-<32 hex>`、无 `provider` / `service_tier`、
   `system_fingerprint` 存在、`reasoning_details.format = unknown`。这是**当前真实分支**的形状，
   不是替身特征。

结论与判据：

- 如果问题出在「逆向不全」，症状会是**全体模型一起被判到同一家族**（同一个替身后端）。
  实测是**逐模型发散**：`qwen` 对得上、`glm` 落到 grok、`deepseek` 落到 mimo 又在 19 分钟后
  落到 openpangu。形状差异解释不了这种发散。
- `deepseek-v4.1-flash` 三次（11-10 deepseek / 11-24 gemini / 11-25 mimo → openpangu）
  **一次一个答案**，说明在当前参考库下该模型**没有可重复的指纹**，检测器给的排序是噪声；
  它自己每次也都带 `evidence.insufficient=true`。
- 因此本轮判读维持 §87.8 的口径：**只有「同一轮里 3/3 有效样本给出的家族是否与目录名一致」
  可以比较**；跨轮、跨参考库的绝对值得不出身份结论。**不能**用「指纹不符」反推客户端逆向不全。
- 反过来讲，逆向面确实还有两处已知留白（`X-DeepAI-Code-Proof` 不实现、交还 ToS §4 的
  `resource-monitor --attest` 不复制），二者都有实测证明「不参与模型路由」，不作为对齐证据。

### 89.4 顺带修掉的操作坑

| 坑 | 结论 |
| --- | --- |
| `DELETE /admin/api/keys?key=<名字>` | 回 404「密钥不存在」——删除只认**明文 key 或 key_id**，不认 name |
| 宿主 `curl 127.0.0.1:10087/healthz` 空响应 | 容器端口映射在 **10088**；10087 只在容器网络内 |
| 指纹实测用 `-ns`（非流式） | 线上非流式 p95=300 s，必然撞网关/客户端超时；**SSE + `-p 1`** 才稳 |

### 89.5 待办

- `claude-haiku-5-5` 需要一轮**低负载**下的 3/3 有效样本复测（本轮两次都因首字节超时丢样本，
  11-24 那次 3/3 判成 claude 家族，不能因此否定，也不能据此确认）。
- 3 个负余额账号要么补 Theos、要么移出付费档调度。
- 690 条 `body_near_cap` 告警值得单独立项：要么在网关侧提前拒绝（显式 400），
  要么把阈值/告警改成按模型区分。

---

## 90. 2026-11-25 线上体检第二轮 + 四项整改（v0.1.28 / v0.1.29）

**触发**：例行「扫项目 + 扫线上」。本轮**动了代码**：体检数据指向三条根因，逐条整改后
发了 v0.1.28，上线后对账又发现硬额度约束几乎不生效，补 v0.1.29 再上线。

本轮临时密钥用完即删：`scan-check-20261125`、`scan-check2-20261125`（v0.1.27 体检）、
`smoke-20261125-v0129`（v0.1.29 冒烟），收尾时 `/admin/api/keys` 只剩 `liziai-deepai`。

### 90.1 项目侧扫描（本地 HEAD `a1deba5`，未提交文档 4 个）

| 项 | 实测 |
| --- | --- |
| 代码规模 | 208 个 Go 文件 / 38,735 行；`internal/server` 84 文件 15.2k、`store` 4.2k、`poolsvc` 3.3k、`deepai` 3.3k；前端 ES module 2,436 行 / 253 KB |
| 依赖 | `go.mod` 零第三方依赖（纯标准库） |
| 构建与静态检查 | `go build ./...`、`go vet ./...`、`gofmt -l` 全干净 |
| 测试 | `go test ./...` 全绿；覆盖率 69–100%（`server` 78.7%、`gateway` 94.0%、`deepai` 92.4%、`machine` 69.0% 最低） |
| CI | 最近 5 次 `ci` 全 success（含 `-race`、每包覆盖率门禁、前端 `node --check` 冒烟） |
| 仓库卫生 | 无 TODO/FIXME；`.env` 未被跟踪；根目录 `deepaicode2api.exe` / `dist/` 已被 gitignore |
| 未关闭 issue | #7（请求体 ~40k 有效上限）、#5（`/responses` 上下文）、#1（大陆访问） |

### 90.2 线上运行（容器启动 6.6 h，`deepai2api.liziai.cloud` → nginx → 127.0.0.1:10088）

| 项 | 实测（2026-11-25 12:50 UTC） |
| --- | --- |
| 版本 / 镜像 | `v0.1.27` / `local-20261125-v0.1.27-1b24cca`，`healthy`、`restarts=0`、144 MB / 512 MB、CPU 0.00% |
| 车道 / 目录 | `lane=8 lane_compiled=8 lane_upstream=8 lane_drift=0`、28 个模型、默认 `glm-5.3-flash` |
| 请求（本次启动以来） | 2xx=5,274、3xx=63、4xx=243、**5xx=63** |
| 5xx 构成 | `/v1/chat/completions` 504 **59 次全部 `ms=90000`**；`/v1/responses` 504 3 次（`ms=600009`）；`/v1/responses` 408 74 次 |
| 生命周期累计 | 266,780 次请求、失败 14,609（5.5%）；入 7.32 B、出 197.4 M、缓存命中 4.42 B（≈60%）、成本 $358.44 |
| 延迟 | 整体 p50 30 s / p95 300 s；chat p50 30 s / p95 120 s；responses p95 300 s / p99 600 s |
| 上游拒绝 | `transport` 475、`call_timeout` 75、`session_busy` 38、`context_length_exceeded` 26、`upstream_error` 4、`theos_exhausted` 1 |
| 告警（6 h） | `body_near_cap` **1,073**、出口代理探测失败 **363**（≈1/分钟）、签到阻塞推理 202；ERROR 0 条 |
| 号池 | 17/17 `ok`、`lane_version` 全 8、`quota_fresh` **2/17**、`quota_due` 1、3 个号 Theos 为负 |
| 主机 | Ubuntu 22.04、11 个容器；load 8.33 但 CPU idle 92–95%；内存 2.7/3.9 GB + swap 1.06 GB；磁盘 26/40 G（68%）；无 OOM |
| TLS | `*.liziai.cloud` 有效期至 2027-01-25，acme.sh cron 0/6/12/18:49 在跑 |

端到端：并发高时一条探测 **150 s 零字节**（`admission_wait_seconds_count=0`，说明不是排队，
卡在上游/出口）；20 分钟后同参数复测 **TTFB 2.19 s / 总 2.52 s / 200**。

### 90.3 三条根因 → v0.1.28

| 现象 | 根因 | 改动 | 默认值 |
| --- | --- | --- | --- |
| chat 504 × 59 全部 `ms=90000` | 非流式预算硬编码 90 s，与实测非流式 p95（120 s 级）不匹配 | `nonstream_budget_sec` 进设置；`stream_idle_sec` / `first_byte_sec` 一并可调 | 180 / 120 / 300 |
| `body_near_cap` 1,073 条/6 h，1 MB 级请求体仍 200 | 196 KB 静默截断阈值只有告警、没有处置开关，也改不了（只有环境变量） | `context_body_bytes` 进设置 + `body_cap_mode`（`warn`/`reject`）；`reject` 在**选号前**回 400，`bodyCapError` 让三处错误映射统一记 400 | 196608 / `warn` |
| 3 个负余额号仍在被付费请求选中 | 选号是「先选有额度的、都没有就全集兜底」，且 `needQuota` 的硬过滤从没被打开 | `PickFilteredFor(requireQuota)` / `PickAccountFor` / `PickAvoidingFor`，粘性命中也要过 `HasQuota`；`requireQuotaFor(modelID)` 按 `theosPerRequest` 判付费 | 免费模型行为不变 |

顺带修掉一处真实回归：`server.TestHoldResponseBodyBudgets` 抓到「流式首字节误用 300 s」，
改成流式走 `stream_idle_sec`、非流式才走 `first_byte_sec`。

### 90.4 负余额三个号：Theos 充不了，只能等 grant（v0.1.29 的由来）

**Theos 无法在网关侧充值**——它只由上游每日 grant 下发（`refresh_at`）或账号侧购买。
本轮能做的两件事都做了：额度复探 + 让付费调度在 grant 到账前排除它们。

| 账号 | Theos | `refresh_at`（下次 grant） | 复探结果 |
| --- | --- | --- | --- |
| `yvbeghihag6wvjd@lmoir.com` | −13.89402 | 2026-11-26T09:56:50Z | `/theos` 正常，仍为负（grant 未到） |
| `zupxzenogljb` | −15.81422 | 2026-11-26T05:38:34Z | `DeepAI models are temporarily unavailable`（重试 2 次） |
| `pwvjkhiq1hwz` | −0.04773 | 2026-11-26T02:38:37Z | 同上 |

对账发现 v0.1.28 的硬约束**几乎不生效**：`pool.HasQuota` 原本只有「余额解析为 0 且快照
≤15 分钟」一条判定，负余额落进「其余一律放行」；而线上 `quota_fresh` 只有 2/17，
绝大多数快照都是陈旧的。v0.1.29 把两类已知没额度拆开判：

- `= 0`：仍按快照新鲜度（入池瞬间上游常回 `balance=0`，当日额度随后才下发）；
- `< 0`：按 `refresh_at` —— 未到就排除，已到 / 缺失 / 解析失败则放行
  （宁可白撞一次 403，也不要因为一条坏时间戳把号永久钉在付费调度之外）。

### 90.5 上线与验证

| 项 | 结果 |
| --- | --- |
| v0.1.28 | `local-20261125-v0.1.28-dd75d1f`，`/healthz` `version=v0.1.28`、healthy |
| v0.1.29 | `local-20261125-v0.1.29-2ca9d89`，`/healthz` `version=v0.1.29`、healthy、`quota_fresh=3` |
| 设置回显 | `/admin/api/settings`：`context_body_bytes=196608`、`body_cap_mode=warn`、`nonstream_budget_sec=180`、`stream_idle_sec=120`、`first_byte_sec=300`（旧状态文件无需迁移，`Normalize` 补默认） |
| 端到端 | 免费模型 SSE：**200 / TTFB 8.15 s / 2.4 KB**（当时池里还有并发流量）；密钥已删 |
| 回滚 | `DEEPAI2API_IMAGE=deepaicode2api:local-20261125-v0.1.27-1b24cca docker compose up -d --no-build` |

**`request_timeout_sec` 保持 600**：它是流式请求的外壳上限（responses p99 正好 600 s），
实测长尾来自「非流式预算」与「帧间空闲」两处，已由新设置覆盖；再往下调会把
300–600 s 的长流式回复从 200 变成 504，收益为负。

### 90.6 待办

- `zupxzenogljb` / `pwvjkhiq1hwz` 的 `/theos` 报 `temporarily unavailable`，等 `refresh_at`
  后复探；若仍失败再按账号级异常处置（`failures` 目前 0/1，未标记 blocked）；
- `body_cap_mode=reject` 目前只在单测里验证过，线上仍是 `warn`：要切需要先在低峰
  观察 sub2api 侧 1 MB 级请求的来源，避免一刀切；
- `claude-haiku-5-5` 仍需一轮**低负载**下的 3/3 有效样本指纹复测；
- 签到仍在推理前同步执行（设计取舍，`internal/server/upstream.go` 有注释说明不能改异步），
  6 h 内 195/296 次耗满 5 s 预算，每次都在推迟首字节；
- 出口代理探测失败 363/6 h（住宅出口可用性问题），继续按出口冷却自动换；
- 日志 `body_near_cap` 占比过高，下轮可考虑按模型分档而不是单一 196 KB。

---
