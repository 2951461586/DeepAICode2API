# 改造记录 · 条目 031–060

> [docs/changes.md](../changes.md) 的分卷之一（条目编号连续，跨卷引用按 `条目 N` 定位）。
> 全部 条目 1–114 的索引与「版本 → 条目」对照表在 [索引](../changes.md)。

---

## 31. 浏览器登录支持「粘贴回调 URL」，Docker 部署不再卡在回调页

**根因**：浏览器登录走的是 RFC 8252 本机回调 —— 网关在**自己进程内**监听
`127.0.0.1:<随机端口>`，把这个端口写进上游的
`/deepai_code/desktop_auth/?state=…&port=…`，等浏览器回调
`http://127.0.0.1:<port>/auth-callback?code=…&state=…`。

Docker 部署下这条链路必然断：

1. 监听发生在**容器内**的 loopback，宿主机浏览器打不开；
2. 端口是**每次登录随机分配**的，`-p` 发布静态端口也映射不到容器的
   `127.0.0.1`（Docker 的 DNAT 目标是容器 eth0，不是它自己的回环）；
3. 于是浏览器停在“无法访问此页面”，而控制台那头只能一直 `pending`。

`code` 与 `state` 在地址栏里是完好的，兑换接口
（`POST /deepai_code/desktop_auth/exchange/`）也只认 `code`、不需要端口 ——
也就是说这条路本来就能走「授权 → 贴回调 URL」，只是之前没实现。

**改动**：

- `internal/server/login.go`
  - 新增 `POST /admin/api/login/callback`：接受完整回调 URL（或裸 query 串），
    校验 `state` 与本次会话一致后兑换 `code` 并入池；
  - 登录会话加 `exchanging` / `consumed` 两个状态：本机回调与粘贴是两条并行
    入口，**同一个 code 只能兑换一次**（并发时后者 409），入池也只做一次；
  - `poll` 里的入池逻辑抽成 `completeLogin`，两条入口共用（机器指纹、代理池
    分配、探活、关监听、删会话的语义完全一致）；
  - 本机监听绑不上回环时不再 500 直接失败，改为回退一个高位端口（回调必然
    打不开，正好走粘贴），响应新增 `loopback` 字段；
  - 兑换失败按上游状态码给可读提示（400/401/403 → “已用过或已过期”，
    429 → “登录尝试过多”）。
- `internal/server/server.go`：注册新路由。
- `internal/server/web/index.html`：登录面板加“粘贴回调 URL”输入框 + 按钮 +
  英文词条；发起新登录时清空输入框。
- `README.md`：管理接口表补三条登录接口；Docker 章节补“容器里必须走粘贴回调”
  的说明与 `--network host` 的例外。

**验证**：

```text
go build ./... / go vet ./...   OK
go test ./internal/server/ -run Login -v
  TestLoginPollAssignsMachineID            PASS
  TestLoginPollAssignsProxyFromPool        PASS
  TestLoginCallbackPasteCompletesLogin     PASS   # 贴 URL → 入池 → 二次粘贴被拒
  TestLoginCallbackRejectsForeignState     PASS   # state 不匹配 400
  TestLoginCallbackRejectsBareCode         PASS   # 只粘 code 400（拿不到 state）
  TestLoginCallbackExchangeFailure         PASS   # code 过期 → 400 + 可读提示
```

**影响**：非容器部署（本机直跑）体验不变，回调自动收；Docker / 远程部署从
“无解”变成“复制地址栏 → 粘贴一次”。注意 `code` 一次性：粘贴成功后同一段 URL
再粘会被拒（会话已结束，返回 404），需要重新发起登录。

---

## 32. 控制台：登录链接可复制 + 主题按钮换 SVG 图标

**动因**：Docker / 远程部署时，登录页往往要在**另一台机器**的浏览器里打开
（常驻服务器的网关没有桌面环境），而之前登录链接只存在于一个 `<form
action="/login/open">` 里 —— 想复制只能右键「复制链接地址」，且拿到的还是相对路径。

**改动**（`internal/server/web/index.html`）：

- 浏览器登录面板新增只读输入框 + 「复制登录链接」按钮：
  - 发起登录后写入 **绝对地址** `location.origin + /login/open?id=…`，
    换浏览器 / 换机器只要能访问网关就能完成授权；
  - 复制优先走 `navigator.clipboard`，非安全上下文（http + 非 localhost）
    退回「隐藏 textarea + execCommand」；两者都失败就选中文本提示 Ctrl+C；
  - 链接含一次性 `state`，会话 10 分钟过期，面板上写明。
- 主题按钮从 emoji 文案改成内联 SVG（太阳 / 月亮两个图标切显隐，`aria-hidden`），
  文案仍走 i18n 的「深色 / 浅色」；`applyTheme` 清掉 `__zh` 缓存后再翻译，
  否则切回英文会复现上一次的标签。
- 清掉一条重复的 i18n 键（「清空」出现两次）。

**验证**：

```text
go build / go vet / go test ./internal/server   OK
console_test.go: TestConsoleThemeAndLoginLink  PASS
  - 断言 themeIconSun / themeIconMoon / themeLabel / oauthLink / oauthCopy 存在
  - 断言 emoji 文案已被移除、applyTheme 只切「浅色 / 深色」
  - 断言登录链接按 location.origin 拼绝对地址
内联 <script> 过 node --check；i18n 对象无重复键；新增文案均有英文
```

---

## 33. `internal/deepai` 覆盖率 56% → 92.8%

**根因**：协议层（`deepai`）是上游一改就最先炸的模块，却是全仓库覆盖最低的一个。
`go tool cover -func` 显示 40+ 个函数 0 覆盖，集中在构造器（`NewClient*`）、
扩展端点（`WebSearch` / `Transcribe` / `ExchangeCode`）、凭据导入
（`ImportAllFromDesktop`）与机器指纹解析（`parseUUID` / `parseMachineGuid` / `run`）。
这些恰恰是「上游改协议 / 换机器 / 换部署方式」时最先出问题的地方。

**改动**：新增 7 个测试文件（约 1200 行），沿用既有 `httptest` 假上游，不引第三方断言库。

| 文件 | 覆盖对象 |
| --- | --- |
| `types_test.go` | `Model` 三个谓词、`Allowance`/`Account` 深拷贝、`MergeFrom` 的两条策略、`GroupName`、`KeyID`/`SessionID` |
| `helpers_test.go` | 随机串 / 指纹 / 脱敏、`MaskProxy` 的「绝不泄露凭据」断言、`EnvInt`/`EnvOr`、桌面端目录探测的四种形态、`dedupe` |
| `client_endpoints_test.go` | `NewClient*` 三种形态、`DEEPAI_API_ORIGIN` 校验、代理接线、`SignInURL`、`WebSearch`/`FindService` 逐字节透传、`Transcribe` 的 multipart 与 8 MB 上限、`ExchangeCode`、`EmailUnverified`/`IsSocialLoginRequired` |
| `machine_extra_test.go` | `parseUUID`（含三种固件占位）、`parseMachineGuid`、`formatUUID`、`run` 的三条路径、`MachineFingerprint` 归一化 |
| `import_test.go` | 目录 / 文件两种导入入口、重复 Key 去重、损坏凭据报错、`AccountFromAPIKey` 边界（512 字节恰好合法）、`AccountFromRegistration`、`EnvAccount` |
| `checkin_extra_test.go` | 签到状态按 Key 隔离、静默锁、`EnsureCheckIn` 的节流与解锁、心跳 `pi` 字段、`CheckIn` 的防御性拷贝 |
| `client_misc_test.go` | SSE 写入的三段错误、`BodyRejected` 必须同时满足 400 + 文案、连接失败路径、`hasSystemMessage` 脏数据、`detectMachineRaw`（仅非 Windows，见下） |

**顺带修掉的 bug**：`AccountFromRegistration` 对 `Email` 做了 `TrimSpace`，
却把**原始** `r.Email` 写进了 `Name` / `Username` —— 注册链路带空白时会污染
账号名与用户名。这是新测试第一次运行就抓到的（`Name: "  bob@example.com  "`）。
改为一处 `email := strings.TrimSpace(r.Email)` 统一使用。

**验证**：

```text
go test ./internal/deepai     coverage: 56.1% → 92.8%
go test ./...                 10 个包全绿（server 2.6s）
gofmt / go vet                PASS
用例数                        260 → 315
剩余未覆盖分支：rand.Read 失败、json.Marshal 失败、Windows 的
detectMachineRaw（会拉起 powershell，12s 超时）—— 均不可注入
```

`detectMachineRaw` 的 Linux/macOS 分支用 `runtime.GOOS` 门控，
在 CI（ubuntu）上会真实执行并覆盖，在 Windows 开发机上跳过。

---

## 34. 文档偏差修正（三处）

一次全仓扫描（`project_report` + `cover -func`）暴露了三处「文档与代码不一致」，
不影响运行，但会误导下一次改动：

| 位置 | 偏差 | 处理 |
| --- | --- | --- |
| `README.md` §八 架构树 | 漏了 `internal/pool` / `parallel` / `retry` 三个包（§9.3 拆分后就没补） | 补上三行，注明各自职责 |
| `docs/optimization-plan-r2.md` §2 与 §P3 | 前端写的是「876 行单文件」，实际已 1687 行，且越过了本文档自设的 1500 行拆分阈值 | §2 标注为「本轮改版前基线」；§P3 追加现状与拆分建议 |
| `docs/changes.md` | 1386 行按时间正序追加，最新结论在末尾，倒查成本高 | 顶部加「索引（倒序，最新在前）」，并补 §33/§34 |

README 的「可回归」一行同步更新为当前事实（315 用例 / 8.8k 行测试）。

---

## 35. HAR 抓包清理：凭据只保留在加密状态文件里

**动因**：仓库目录下积了 **99 MB 明文凭据** —— `accounts/` 15 个 HAR（84 MB）
加根目录 3 个逆向抓包（15 MB）。HAR 里既有上游 API Key，也有当时有效的
Cookie / 会话。`.gitignore` 挡住了入库，但**留在磁盘上就是明文**，
和「状态文件必须加密」的既定策略自相矛盾。

**不能直接删的原因**：先做了核对，不是所有 Key 都已入库。
用指纹（`sha256` 前 16 位）比对后：

| 来源 | Key 数 | 状态文件里是否已有 |
| --- | --- | --- |
| `accounts/*.har` 13 个 | 13 | 已入池（`status=ok`） |
| `accounts/deepai.org.pwvjkhiq1hwz.com.har` | 1 | **缺失**（`cb6ed3f5a44f1113`） |
| `accounts/deepai.org.zupxzenogljb.com.har` | 1 | **缺失**（`86afdbcf43310024`） |
| 根目录 `deepai.org-1.har` / `-2.har` | 1（两文件同 Key） | **缺失**（`5fdd083dfe798e06`） |
| 根目录 `deepai.org.har` | 1 | **缺失**（`f492f607eb3b45ec`） |

**决策**：先迁移，再删除。

1. 4 个孤儿 Key 以 `Source=har-import`、`Enabled=false`、`Status=unknown`
   写进状态文件，`Note` 记录来源 HAR 文件名；
   **停用**是关键：未验活的号不参与调度，不会污染号池、也不会在后台
   探测里打出无谓的上游请求；
2. 状态文件本身就是 AES-256-GCM 信封，删掉 HAR 后凭据只以密文存在；
3. 删除 18 个 HAR 文件，目录从 ~131 MB 降到 32 MB。

**验收**：

```text
状态文件账号 14 → 18（可调度仍为 14，新增 4 个 enabled=false）
清理前审计：15 个 HAR / 18 个 Key，4 个未入库      ← 直接删会丢 4 把 Key
清理后审计：0 个 HAR，未入库 Key 0
go test ./...  10 个包全绿（状态文件改动未影响 store）
console / 号池：14 个在线账号 status=ok 保持不变
```

**经验**：清理前的「看起来都导过了」必须用**指纹比对**证明，不能靠印象。
第一次审计脚本的匹配式漏掉了 HAR 里的 JSON 转义形态（`api_key\":\"…`），
对 15 个文件全部返回「0 个 Key、全部已入库」——一个会直接导致丢号的假绿灯。
如果审计结果的 Key 数为 0，先怀疑正则，再相信结论。

> 4 个停用账号可在控制台里验活后启用；确认无用则直接删除。
> `deepaicode2api-data.json.pre-harcleanup.bak` 是清理前的加密快照，确认无误后可删。

---

## 36. 解耦一轮：协议层独立成包 + god module 拆分（P0/P1/P3）

依据是一次全仓扫描（`project_report` + 逐函数覆盖 + 重复代码检测）。
结论：**依赖分层没问题**（0 环、0 越层），问题在文件粒度与包粒度。

### 36.1 P0：新增 `internal/gateway`（协议转换层）

`anthropic_translate.go` / `responses_translate.go` / `anthropic_stream.go` 有
**零个 `*Server` 依赖**——它们只是 map ⇄ struct 的映射。既然不依赖 HTTP、
store 或号池，就应该住在自己的包里：

- 迁入 `internal/gateway/`：字段映射、流式内容块管理器、`Usage` + 用量解析；
- `internal/server/gateway_alias.go` 用**类型别名 + 函数变量**保留包内短名，
  既有 handler 与 1,000+ 行测试**一行都没改**（迁移是纯搬家，不是行为改动）；
- `responses_stream.go` 留在 server：它直接写 `*sseWriter`，属于 HTTP 层。

效果：协议层可以脱离网关单独 evolve（上游一改协议，改动面收在一个包里），
`go test -coverpkg=./internal/gateway/ ./internal/server/` = **78.4%**。

### 36.2 P1：`common.go` 797 行 → 6 个职责文件

| 新文件 | 内容 |
| --- | --- |
| `models.go` | 目录解析、别名回落、未知模型提示 |
| `accounts.go` | 账号槽位、单号并发上限、准入排队、失败原因分类 |
| `upstream.go` | `openModel`（选号 / 占槽 / 失败换号 / 错误分类） |
| `reqlog.go` | 单请求埋点与统计 |
| `sse.go` | `sseWriter`、`jsonEvent`、`[DONE]` |
| `request.go` | body 上限、affinity、prompt 长度估算、分组 / 账号选择 |

`common.go` 只剩准入常量，改名 `admission.go`（14 行）。

### 36.3 P0/P1：三个 0% 覆盖的在用端点 + 两处显示不一致

`/admin/api/{keys,stats,models}` 是控制台主路径，此前**零测试**（`console_test`
只校验端点名存在）。新增 `admin_surface_test.go` 后顺带抓到两个真实问题：

1. `GET /admin/api/models` 走 `Store.Models()`，而 `/v1/models` 走带兜底的
   `s.catalog()` —— 新装且上游不可达时，**控制台模型页空白，API 却有兜底模型**；
2. `defaultModelID()` 在「目录有兜底项但 `DefaultModel` 为空」时返回空串，
   而推理实际已回落到目录首项（`registry.Resolve` 第 37 行）——**显示与行为不一致**。

两处都改为以 `s.catalog()` / `s.defaultModelID()` 为准。

### 36.4 P1：i18n 缺口从「静默」变「CI 报红」

控制台用**中文原文当 i18n 键**：漏加词条时翻成英文会静默保留中文。
实测 226 条词条 vs 232 处候选文案，**缺 25 条**（用户看到的是中英混排）。

- 补齐 17 条真漏翻（`严格模型模式` / `请求日志` / `检测中…` / `登录失败：` 等）；
- 新增 `console_i18n_test.go`：抽出 JS 字面量 + 标记文本 + placeholder/title 里的
  中文，与字典求差集，只允许 8 条**结构性片段**缺席（拼接片段 / 语言选择器
  自指的 `Language / 语言` / JS 求值后才带换行的那条），每条都在名单里写明理由；
  同时断言名单只变短、字典无重复键（重复键会静默覆盖）。

### 36.5 P3：删除不可达的 `Close` 链

`Store.Close()` 从未被调用，它唯一的动作是调 `logStore.Close()`（空操作）。
两者一并删除；`grep` 确认无调用者。

### 验证

```text
go build ./... / go vet ./...                        PASS
go test -count=1 ./...                               11 个包全绿
internal/server 覆盖率                                70.4% → 71.5%
internal/store  覆盖率                                78.7% → 79.1%
internal/gateway                                      新增包，经 server 测试 78.4%
gofmt                                                clean
```

### 未做（下一轮）

- **P1-2** `handleAdminAccounts`（255 行 / 10 action / 30 字段万能请求体）→ 表驱动
  + 每 action 独立结构体。要逐个分支搬运并保留行为，建议单独一次 review。
- **P2** 前端 1,706 行单文件 → 原生 ES module 拆分（`web/js/*.js`，`go:embed` 改一行，
  零构建工具链）；`main.go` 装配拆分。

---

## 37. P1-2 / P2：账号 action 表驱动 + 前端拆 ES module + main.go 拆分

### 37.1 P1-2：`handleAdminAccounts` 255 行 → 27 行

**根因**：一个 255 行的 switch 挂 10 个 action，共享一个 30 字段的「万能请求体」。
`action=remove` 只用 `id`，却和 `action=enroll`（20 个字段）共用同一个结构体，
必填项与可选性完全看不出来。

**改法**：两步解析。

1. 先只解出 `action`（`adminActionEnvelope`）；
2. 再由表 `adminActions` 分发给该 action 的处理函数，每个函数解**自己的**最小结构体
   （`adminImportReq` / `adminEnrollReq` / `adminIDReq` / …）。

| 文件 | 内容 | 行数 |
| --- | --- | --- |
| `admin_accounts.go` | `handleAdminAccounts`（27 行分发）+ `handleAdminCheckin` | 163 |
| `admin_actions.go` | 10 个 action + 各自的请求结构体 | 399 |

新增 `admin_actions_test.go` 补上改造前**零覆盖**的 5 个 action
（`import` / `manual` / `remove` / `toggle` / `clear-errors`），
外加「未知 action 文案带名字」「非法输入 400」「PUT 405」三条边界。

**唯一的行为差异**：某个 action 的请求体里带了**别的** action 才用的非法字段时，
以前整体解码失败，现在忽略——只会更宽容，不会更严格。

### 37.2 P2：控制台 1,706 行单文件 → 标记 + 样式 + 3 个 ES module

**根因**：CSS、标记、JS 全在一个 HTML 里；i18n 字典、格式化函数、渲染逻辑互相穿插，
改任何一处都要在 1,700 行里找位置。参考项目（minimax2api）用的是 React + Vite，
但本项目「单二进制 + 无构建步骤」是**有意决策**（`optimization-plan-r2.md` §P3），
所以走**原生 ES module**：零工具链、零构建，`go:embed` 仍然一行。

```text
web/index.html   288 行   标记 + <link> + <script type="module">
web/style.css    254 行   设计令牌与布局（原 <style> 原文搬出）
web/js/app.js    891 行   渲染 / 事件 / 轮询 / 主题
web/js/i18n.js   244 行   字典 + tr/t/translateDom/applyLang（零依赖）
web/js/format.js  45 行   时间 / 数字 / 成本 / 量级压缩（零依赖）
```

配套改动：

- `web.go`：`embed.FS` 嵌入整个 `web/`，`/style.css` 与 `/js/<name>` 走**白名单**分发
  （只允许两个入口，不再讨论路径穿越）；所有资源 `Cache-Control: no-store`，
  避免升级后仍用旧 JS。
- `console_test.go`：新增 `consoleSource()` / `consoleMarkup()` / `consoleStyle()` /
  `consoleJS()`。**这是本次最容易埋雷的地方**——契约测试原本靠 `strings.Contains`
  扫单文件，拆文件后如果不改成扫全部脚本，测试会全绿而检查早已落空。
- `console_i18n_test.go`：字典定位改为**字符串感知的花括号配对**
  （原先按「行首缩进 `};`」定位，字典一旦换文件缩进就变，会直接 panic）。

**拆分过程抓到的真问题**：`lang` 变成 i18n 模块私有后，`app.js` 里还有一处
`lang = …` 直接赋值 —— 点击语言按钮会抛 `ReferenceError`。用静态引用检查
（导出符号 vs 导入清单 + 私有符号残留扫描）发现并改为 `setLang(getLang() ? …)`。

### 37.3 P2：`main.go` 424 行 → 装配 + 任务 + 环境

| 文件 | 内容 | 行数 |
| --- | --- | --- |
| `main.go` | `version` + `main()`：参数 → 存储 → 路由 → 信号 | 220 |
| `tasks.go` | `background` / `quotaGuard` / `autoImport` / `runImport` / `runSeal` | 159 |
| `env.go` | `defaultDataPath` / `envOr` / `envInt` / `envBool` / `isLoopbackListen` | 71 |

### 验证

```text
go build ./... / go vet ./...             PASS
go test -count=1 ./...                    11 个包全绿
node --check web/js/*.js                  3 个模块全部通过
控制台契约测试（8 个） + i18n 棘轮测试      全绿
internal/server 覆盖率                     71.5%（新增 action 测试后再未下降）
gofmt                                      clean
```

**说明**：本轮只拆了零依赖模块（i18n / format）。`app.js` 里剩余的
`renderAccounts` / `renderLogs` / `renderKeys` / `renderSettings` / 事件接线
仍在一个文件里——它们是共享 `state` / `acctPage` 的紧耦合函数，需要先抽
`store.js` 再拆，属于下一轮；现在拆会在没有浏览器端运行时测试的情况下
引入静默回归风险。

---

## 38. P2 收尾：拆开 app.js 的四个渲染模块 + 控制台 DOM 冒烟

上一轮（§37）只拆了零依赖模块，理由是「渲染函数共享 state，且没有前端运行时
测试，拆了会静默断」。这一轮先补上那个前提，再拆。

### 38.1 先建安全网：`scripts/console-smoke.mjs`

用**极简 DOM 桩**在 Node 里真正执行 `web/js/*.js`：

- `import app.js` → 触发全部顶层接线（事件绑定、`applyLang`、`refresh` 调用链）；
- 再给四个渲染函数喂固定数据，确认「不抛异常 + 真的往表里写了行」；
- 配一个纯函数断言（`fmtCompact(1500) === "1.5K"`）防止顺手改坏格式化。

`internal/server/console_smoke_test.go` 在 `go test` 里调用它，**没装 node 就
`t.Skip`**：CI（ubuntu-latest 自带 Node）会真跑，本地按需装。

**为什么非它不可**：`go test` 只能断言字符串存在；`node --check` 按 CJS 解析
单个文件，会放过 ESM 的顶层 `return`。本轮它就抓到三个 Go 测试和 `node --check`
都放过的真问题：

| 问题 | 后果 | 谁能发现 |
| --- | --- | --- |
| 重复 import 同一个符号 | 模块直接 SyntaxError，整个控制台白屏 | 冒烟 |
| 抽屉段删掉 IIFE 外壳后留下顶层 `return` | 同上 | 冒烟（`node --check` 放过） |
| `state.js` 根本没被生成 | `ERR_MODULE_NOT_FOUND` | 冒烟 |

另外两处是静态引用检查（自写脚本：导出符号 vs 导入清单 + 私有符号残留）发现的：

- `app.js` 里残留 `lang = …`（`lang` 已是 i18n 模块私有）→ 点语言按钮 ReferenceError；
- `updateAcctPager` 里 `acctPage` 未改成 `ui.acctPage` → 翻页时 ReferenceError。

### 38.2 拆分结果

新增 6 个模块，`app.js` 从 891 → 509 行（只剩事件接线 / 轮询 / 主题 / 启动）：

```text
js/state.js          12 行   共享可变状态（acctPage / acctPageSize）
js/dom.js            66 行   $ / mk / cell / row / pill / emptyRow / 行内菜单
js/table.js          40 行   表头排序状态与纯函数
js/api.js            38 行   管理接口调用（鉴权 / 错误归一 / GET 去重）
js/ui.js             16 行   toast
js/actions.js        55 行   accountOp / keyOp / checkin（刷新通过 setReload 注入）
js/render/accounts.js 127 行 renderAccounts / updateAcctPager / rowMenu
js/render/keys.js     62 行  renderKeys / keyMenu
js/render/logs.js     49 行  renderLogs
js/render/settings.js 14 行  renderSettings
```

**依赖方向**：`i18n / format / state / dom / table`(叶子) ← `api / ui / actions` ←
`render/*` ← `app`。`actions` 需要在操作后刷新，而刷新属于 app 的职责，
用 `setReload(refresh)` 注入，避免 `actions ⇄ app` 循环导入。

配套修正：

- `go:embed` 加 `web/js/render/*.js`；`consoleJS()` 递归两个目录
  （只扫顶层会让契约测试对 render/* 部分「看起来通过」）；
- 资源路由白名单加 `js/render/<name>.js` 一档，仍然拒绝子目录与 `..`；
- `web_test.go` 补 render/* 的 200 断言与 `/js/render/../../app.js` 的拒绝断言。

### 验证

```text
node scripts/console-smoke.mjs        7 项全过
go test ./internal/server/            含 TestConsoleSmoke / 资源路由 / i18n 棘轮
go test -count=1 ./...                11 个包全绿
go build / go vet / gofmt             PASS
```

前端总行数 1,706（单文件）→ 288 标记 + 254 样式 + 1,277 脚本（10 个模块）。

### 遗留

`app.js` 仍有 509 行（事件接线 + 轮询 + 主题 + OAuth 流程）。再拆需要把
「事件绑定」独立成 `events.js`，但那里都是 DOM 副作用、几乎没有可断言的行为，
收益低于风险，暂不处理。

> **后续（§51，2026-11-12）**：这条已落地。「事件接线」拆到 `js/events.js`（207 行）、
> 主题/侧边栏/抽屉到 `js/theme.js`（84 行）、分页到 `js/pager.js`（39 行），
> `app.js` 降到 231 行（只剩取数 + URL 状态 + 装配）。风险靠既有的
> `node scripts/console-smoke.mjs`（import 即执行全部顶层接线）兜住。

---

## 39. 模型目录：用真实快照刷新，并把「计费口径」收成一处

### 39.1 数据来源：状态文件里的缓存目录

README §二 的表格此前是手写快照，写着 **22 个**模型（11 免费 / 11 付费）。
用临时工具从加密状态文件（`store.Open` → `Store.Models()`）导出真实目录后：

| 项 | README 旧值 | 实际缓存 |
| --- | --- | --- |
| 模型数 | 22 | **18** |
| 免费 / 付费 | 11 / 11 | **9 / 9** |
| 纯文本模型 | 含 `minimax-m3` | `deepai-cyber` / `glm-5.3` / `glyph-cluster` / `solar-mini-4` |
| 默认模型 | `glm-5.3-flash` | 一致 |

差异明细（已写进 README 的说明列表）：旧表里的 `qwen-3.8-flash`、
`minimax-m3.1-flash`、`minimax-m3`、`qwen-3.8-max-prime`、`claude-fable-5-2`
在缓存里都不存在，其中 `claude-fable-5-2` 现为 **`claude-fable-5-1`**（25 Theos）。

README 表格改为按「默认模型 → 免费 → 付费升序」排列，并注明数据是从网关缓存导出的，
不是手抄。别名段也补全为实际的 13 个内置别名（`registry.builtinAliases`）。

### 39.2 后端：`free` 与 `theos_per_second` 不再各算一份

| 端点 | 改动 |
| --- | --- |
| `GET /v1/models` | `deepai` 元信息补 `theos_per_second`（字段一直存在，但没透出） |
| `GET /admin/api/models` | 改为 `adminModelViews()`：补 `free`（与 `Model.Free()` **同源**），并显式带上 `theosPerSecond` |

`free` 由后端下发的意义：前端此前自己算 `!premier && (无价 || 价=0)`，
与 `Model.Free()`（`theosPerRequest` 为 `"0"/"0.0"/"0.00"` 才算免费）**不是同一个口径**。
两套算法在「premier=true 但 theos=0」这类模型上会分叉——控制台说免费、实际计费。

### 39.3 前端：新增「每秒计费」列

- `web/index.html`：`#modelTable` 加 `<th data-sort="theos2">每秒计费</th>`，空态 colspan 8 → 9；
- `web/js/format.js`：新增纯函数 `perSecondText(m)`——空返回 `—`，单档位只显示数值，
  多档位显示 `k: v · k: v`；
- `web/js/app.js`：`renderOverview` 加排序键 `theos2` 与新列；「计费」列改为
  优先读后端 `m.free`，旧响应（没有该字段）才回退本地判断；
- `web/js/i18n.js`：补 `每秒计费 → Per second` 词条（i18n 棘轮测试会检查差集）。

### 39.4 验证

```text
go test ./internal/server/            新增 3 个模型端点测试 + 既有模型刷新测试
  · TestPublicModelsExposeDeepAIMeta         deepai 元信息 10 个字段齐全、free 与 Model.Free() 同源
  · TestAdminModelsExposeFreeAndPerSecond    控制台字段 free / theosPerSecond 必须存在
  · TestAdminModelsFallbackWhenCatalogEmpty  空目录时两端都回落到同一个兜底模型
node scripts/console-smoke.mjs        新增 perSecondText 断言（空 / 单档 / 多档）
go test -count=1 ./...                11 个包全绿
```

> 数据是**网关缓存的快照**，不是实时上游：上游再改目录时，先 `POST /admin/api/models`
> 刷新，再按 §39.1 的方式重新导出即可，不需要改代码。

---

## 40. 号池模型指纹实测：22 个模型逐个过检测器

用 [LM Fingerpoint Detector](https://lm.ikale.io) 的 CLI（`lmfpd`）逐个测号池里
22 个模型实际被路由到哪个模型。完整结果与复现命令见
`docs/model-fingerprint-2026-11-10.md`，这里只记下结论与方法上的两个坑。

### 40.1 先纠正上一轮的目录结论（§39）

§39 的模型表用的是**仓库根目录那份 `deepaicode2api-data.json`**（18 个模型）。
但网关实际读的是 `%APPDATA%\deepaicode2api\deepaicode2api-data.json`，
启动时自动从上游刷新得到 **22 个（11 免费 / 11 付费）**——与更早的 README 一致。

结论：**仓库里那份状态文件是陈旧副本**，不能当目录依据。README §二 已按
线上 `/v1/models` 重新生成（22 行），并加了一句「以线上为准，别拿旧状态文件当目录」。

### 40.2 方法坑：`-p 1` 是硬要求

默认 `-p 3`（并发 3 采样）时，每条样本里的 3 次请求有 2 次返回**空文本**：
`used_outputs=1`、`probability_status=unavailable`，整份结果作废。
改成 `-p 1` 后同样 3 条样本全部有效。第一轮付费批量因此白花了约 100 Theos。

另：`gpt-6-astra` 只能 `-a responses`，其余 `-a chatcompletion`。

### 40.3 结果摘要（22 个）

| 分类 | 数量 | 模型 |
| --- | ---: | --- |
| ✅ 指纹对得上 | 8 | glm-5.3-flash（变体 x）、deepseek-v4.1-flash、qwen-3.8-flash、glm-5.3、kimi-k3、muse-spark-1.3、claude-opus-5-5、muse-wonder |
| ❌ 指纹不符 | 6 | minimax-m3.1-flash→grok-4.5、solar-mini-4→qwen3.8-omni-flash、gpt-6-luna→qwen3.8-omni-flash、minimax-m3→qwen3.8-max-0902、gpt-6.1-sol→mimo-v2.5-pro、gemini-4-argon→qwen3.8-omni-flash |
| ⚠️ 样本不足 | 2 | glyph-cluster（1/3）、claude-fable-5-2（2/3，但名字对得上） |
| 🚫 无有效输出 | 6 | mimo-2.6-flash / mimo-2.6-pro / qwen-3.8-max-prime（超时）；crouton-alpha / deepai-cyber / gpt-6-astra（3/3 空响应） |

> 检测器每次都返回 `evidence.insufficient=true`：结果是「参考库内封闭集合排序」，
> 是参考不是身份证明。别把 0.3 的候选当成定论。

### 40.4 旁证：空响应来自上游的请求体校验

实测期间网关日志出现 **75 次** `[upstream] 请求体被拒，按桌面端形状重试`
（`ChatBodyFallback` 路径）。空响应大概率是这条重试后上游仍回 200-无内容。
会话统计：`total_requests=122`、`failed_requests=50`、`total_cost=0.2764`。

### 40.5 未做

`qwen-3.8-max-prime`（15×3）与 `gpt-6-astra`（50×3）没能拿到有效输出；
两者要再测需额外约 195 Theos，且更可能重复同一失败模式（超时 / 空响应），
建议先查上游请求体校验再重测。

---

## 41. 客户端 0.3.35 复核：协议仍未变，只跟版本号 + 一处模型目录漂移

**触发**：2026-11-11 例行扫描发现官方更新源 `latest.yml` 已发 **0.3.35**
（2026-11-11T03:34Z，releaseNotes 只有一条：修 Linux 上免费每日 Theos 不发放），
而仓库/本机都还停在 0.3.32。本机 Electron 自动更新已在后台下 0.3.35，但停在
77 MB（`updater/pending/temp-*.exe` 不再增长），于是改用官方安装包静默安装。

**客户端更新**（0.3.32 → 0.3.35）：

- `latest.yml` 的 sha512 与下载包逐字节一致，`7z` 解 NSIS → `app-64.7z` →
  `resources/{app,server}.asar`；安装后 `app.asar` 的 `package.json` version = **0.3.35**。
- 安装前关掉桌面端（3 个进程），装完重新拉起；删掉 updater 里过期的半包。

**白盒比对 0.3.32 vs 0.3.35**（`server.asar:/apps/server/dist/binCli-*.mjs`，
14.3 MB 单行 bundle，按 `;` 切段做 `SequenceMatcher` → 26 个变更块，其中 18 个落在
deepai / 赞助位相关代码）：

| 面 | 结论 |
| --- | --- |
| `DEEPAI_LANE_HEADERS` | 一字未变：`{"X-DeepAI-Code-Theos":"4","X-DeepAI-Code-Instance":randomBytes(16).hex}` |
| `X-DeepAI-Code-Machine` | 头名与 `sha256(小写原始 UUID)` 未变；**新增 Linux 分支**（`/etc/machine-id`、`/var/lib/dbus/machine-id`，32 hex 且非全 0） |
| `-Check-In` / `-Beacon` | 字面量与 `v=…;up=…;pi=…` 拼装逻辑未变（`pi` 仍可选） |
| 端点集合 | `/models` `/theos` `/chat/completions` `/responses` `/web_search` `/find_service` `/get_usage_summary` `/gravity-display-proxy` 全部照旧 |
| 新增 `fetchDeepAI` | 仅 Linux：`NODE_USE_ENV_PROXY!==0` 且设了代理变量时，对 `api.deepai.org` / `deepai.org` 用 undici `EnvHttpProxyAgent`；Windows 走默认 `fetch` |
| pi 运行时 | 仍是 1.3.0；新增 `omitRejectedImages`（后端回 “received multimodal data but multimodal processing is not enabled” 后，后续轮把历史图片降级为文本）、纯文本端点把单段 text 数组压平成字符串；`fitCompactedReads` 与 thread identity（`DEEPAI_THREAD_ENV`）都在 |
| 其它 | `find_service` 工具描述改写；赞助卡片新增 `render.mode=iframe` + `sponsoredFrameUrl`（`server.trygravity.{com,ai}`）、`supportsFrames` |

→ **网关的请求头 / 指纹 / 签到 / 端点不需要任何协议改动**，本次只跟版本号。

**线上实测（2026-11-11，真实账号）**：

```text
/models        22 个，默认 glm-5.3-flash
/theos         200 lane_version=4，balance=50，refresh_at=2026-11-12T00:04Z
chat(system)   200 provider=Reka，id=gen-…，cost_details.upstream_inference_completions_cost>0   ← 真分支
chat(user-only) 400 "This request is not one DeepAI Code sends."                                  ← 已知行为，走 ChatBodyFallback
```

**模型目录漂移（唯一一处）**：`deepai-cyber` 上游已从 `65,536 / 8,192` 抬到
**`1,048,576 / 131,072`**（README 旧快照过期）；其余 21 个模型 ctx / maxTokens /
theosPerRequest 与 README 完全一致。

**改动**：

- `internal/deepai/types.go`：`AppVersion` `0.3.32` → **`0.3.35`**（只影响心跳 `v=`）+ 注释跟新。
- `internal/deepai/chatbody.go`：请求体形状的复核版本注释更新。
- `README.md`：§一 客户端版本、§十 两条（车道复核版本、`v=` 现值）、模型表 `deepai-cyber` 行。
- `docs/recon.md`：头部 banner（0.3.35 复核结论 + 0.3.35 的三处变更）、§1/§2/§3/§5.1 标题版本、
  §3 头字面量复核段、§5.1 `pi` 可选段落。
- `docs/changes.md`：本节 + 索引。

**验证**：

```text
go build ./...   OK
go vet ./...     OK
go test ./...    OK
```

**影响**：号池、调度、翻译层零改动。真/替身判据（§3.1）本次**未变**；仍需留意上游
新增的 `render.mode=iframe` 赞助卡片字段 —— 网关不消费赞助位，可忽略。

---

## 42. 0.3.35 协议复查（针对号池）：车道门槛分端点、/review_tool、签到限流

**触发**：客户端升到 0.3.35 后按「协议 / 请求头 / 模型列表」重扫一遍，重点看号池
（14 个启用号，各带专用机器指纹 + 出口代理）会不会被上游改动打坏。

**白盒（0.3.35 `server.asar` → `binCli-*.mjs`）**：请求头字面量、`sha256(小写 UUID)`
指纹、签到 nonce / beacon 形态、`X-Session-Affinity` 校验、409 `session_busy` +
`Retry-After`(1–30s) 重试、目录字段校验规则全部**与 0.3.32 一致**；
唯一新增端点是 `/review_tool`（auto 模式动作审查，15s 超时、失败降级为人工确认）。

**线上实测（2026-11-11，真实账号 + 号池 14 号）**：

- 目录：22 个、默认 `glm-5.3-flash`，字段集与 `deepai.Model` 完全一致（无 `theosPerSecond`），
  11 免费 + 11 付费，`gpt-6-astra` 是唯一 `openai-responses`。
- **车道门槛分端点**（新结论，旧文档「三个端点一视同仁」已过期）：

  | 端点 | 1 | 2 | 3 | 4 | 5 | 6+ | 0 |
  | --- | --- | --- | --- | --- | --- | --- | --- |
  | `/models` | 200 | 200 | 200 | 200 | 426 | 426 | 426 |
  | `/theos` | 200 | 200 | 200 | 200 | 未测 | 426 | 未测 |
  | `/chat/completions`（node UA 真分支） | 未测 | 426 | 426 | 200 | 未测 | 未测 | 未测 |

  → 元数据端点放宽到 1–4，推理仍只认 4。网关恒发 4 不变，号池无需按端点区分。
- 号池体检：13/14 号 `/theos` 200（`lane_version=4`、`balance≈50`、`granted=50`、
  `check_in` 正常下发）；1 号 `unexpected EOF`（代理/网络层，非协议）。
- **签到限流**：短时间连打约 6 次 `/theos` → `403 check_in_refused`
  「restarted its check-in too many times today」；随后 chat **仍走真分支**
  （`provider=InferenceNet`、`up_cost>0`）→ 拒绝签到 ≠ 号坏，恢复看 `refresh_at`。
- 状态文件里的模型缓存仍是 18 个（`deepai-cyber` 还是 `65,536/8,192`）；
  网关启动时 + 每 6h 刷新（`tasks.go`），下次启动即对齐 22 个。

**改动（纯文档，代码零改动）**：

- `docs/recon.md` §2 端点表补 `/review_tool`；§3 头表与「车道门槛」要点改为实测矩阵；
  §5.1 新增「签到被拒 ≠ 号坏了」小节（含探测限速建议）。
- `README.md` 三处 426 表述改为「推理才硬门槛，元数据 1–4」（§一 协议头表、§八 部署提示、§十 限制）。
- `docs/changes.md`：本节 + 索引。

**验证**：仅文档改动，`sh scripts/lint.sh` 仍全绿（gofmt / vet / test 未触碰代码）。

---

## 43. 体检三连：gateway 单测、前端拆分与死代码、工具链升级 + 连接预热

**触发**：2026-11-11 全仓扫描（deadcode / 覆盖率 / env 与文档漂移 / i18n 词条
使用率），按优先级 P1 → P2 → P3 落地。含一次实测修正：`govulncheck` 在 go1.25
上报了一条**可达**的 stdlib 漏洞，因此工具链直接落到 1.26.11。

### 43.1 P1：`internal/gateway` 补单测 + 文档/配置纠偏

- 新包 `gateway_test.go`：该包此前没有测试文件（靠 `internal/server` 间接覆盖）。
  补齐整型/浮点/长度的宽松转换、Responses 工具选择与输出、Anthropic 图片与文档
  data URL 的全部边角分支，并断言「非法输入返回零值、不 panic」。
  覆盖：`ConvertResponsesToolChoice` / `AnthropicDocumentDataURL` 0% → 100%，
  `ResponsesToolOutput` 28.6% → 100%，`IntOf`/`FloatOf`/`LenOfString` → 100%。
- README 数字与实测对齐：badge `260 → 333 用例`；正文「315 用例 / 8.8k 行 / 9 包」
  → 「333 用例（含 44 子用例）/ 9.8k 行 / 10 包」。
- `.env.example` 补齐 10 个真实可配项（HOST/PORT/DATA_PATH/DATA_DIR/ENV_FILE、
  API_ORIGIN/API_KEY/API_KEY_NAME、T3CODE_HOME/DEEPAI_CODE_HOME），并标注
  `DEEPAI_REGISTER_PROXY_POOL` 是兼容别名；本机 `.env` 清掉 7 个孤儿键
  （`TEMPMAIL_*` / `DEEPAI_REGISTER_*` / `DEEPAI2API_GATEWAY`，代码与文档零引用）。

### 43.2 P2：前端拆三块 + 死代码/死词条

- `app.js` 514 → 283 行，只留装配与取数；新增 `overview.js`（KPI/模型表/health）、
  `oauth.js`（登录面板 + 粘贴回调）、`settings-form.js`（设置保存）。
  两块子面板用 `init*({refresh})` 回调注入，避免与 `app.js` 循环导入。
- `console-smoke.mjs` 补 4 条断言（`renderOverview` 空/带数据、`loadHealth`、
  `init*` 可重复装配）——拆模块最怕「文件都在但没人调用」。
- i18n 字典 134 → **118 条**：删掉 16 条死词条（注册/邮箱链路、机器指纹库、
  代理池输入框、性能模板等下线功能残留）。新增**反向棘轮**
  `TestConsoleI18nNoDeadEntries`：词条必须在源码里真的被用到。判定时会先剥掉
  JS/HTML 注释 —— 第一版没剥，`阶段`（只出现在一句注释里）被误判成「还在用」。
- 死代码（`deadcode` 实测，全仓库零引用）：删 `Store.NextAccount`、`Usage.Add`、
  `ProxyPool.All`。`Store.Logs` / `SaveCounters` / `logStore.tail` 与
  `Client.CheckIn` / `Lane` / `EnvInt` / `waitQuotaReprobe` 属测试用访问器，保留
  （`deadcode` 默认忽略 `_test.go`，所以它们会一直出现在报告里）。

### 43.3 P3：工具链 1.24 → 1.26.11 + 连接预热

- `go.mod` `go 1.24` → **`go 1.26.11`**（patch 级：CI 的 setup-go 按 go-version-file
  装的就是这个补丁版）；`Dockerfile` builder 换 `golang:1.26-alpine`；README badge 同步。
- CI 的 `govulncheck` pin 从 v1.1.4（1.24 时代）→ **v1.9.0**，注释改成讲清「为什么
  是 1.26.11 而不是 1.26」。
- **为什么必须升到 1.26.11**：go1.25 实测命中 `GO-2026-6859`
  「HTTP/1 server crash due to MaxBytesReader header race in net/http」，
  且 trace 落到 `main.go`（`ListenAndServe`/`Shutdown`）与 `internal/server`，
  属**可达**漏洞；`Fixed in: net/http@go1.26.11`。升级后重跑输出
  `No vulnerabilities found.`。
- 连接预热 `Server.WarmUpstream`（`internal/server/warmup.go`）：按号池里实际用到的
  出口各打一次 `/models`（免鉴权、不烧 Theos），把 DNS/TCP/TLS（含代理 CONNECT）
  提前做完；4 并发、单出口 10s、总预算 60s，在 `tasks.go` 的 background goroutine
  里跑，失败静默。目标是把首个推理请求的整段握手从关键路径上拿掉
  （r2 压测冷启动 p90 4129ms → 热连接约 2000ms）。
  单测覆盖「同一出口只预热一次」「空号池不发请求」「上游 500 静默返回 0」。

**验证**：

```text
go build ./...                       OK（go1.26.11）
go vet ./...                         OK
go test ./...                        10 个包全绿
gofmt -l .                           无输出
node scripts/console-smoke.mjs       12 条断言全过
govulncheck@v1.9.0                   No vulnerabilities found.
sh scripts/lint.sh                   exit 0
```

---

## 44. 补测两个模型指纹：`qwen-3.8-max-prime` / `gpt-6-astra`

**触发**：§40.5 留的尾巴（两个模型拿不到有效输出，估需 195 Theos）。本次用号池账号
直接打上游、同账号跑免费模型做对照，不用外部检测器。

**结果**（详见 `docs/model-fingerprint-2026-11-10.md` 文末）：

| 模型 | 样本 | `id` | 回显 | `provider` | cost | 输出 |
| --- | ---: | --- | --- | --- | --- | --- |
| `qwen-3.8-max-prime` | 4 | `gen_<ULID>` | `alibaba/qwen3.8-max-prime` | 缺失 | 0 | ✅ |
| `gpt-6-astra` | 4 | `gen_<ULID>` | `openai/gpt-6-astra` | 缺失 | 0 | ✅ |
| `glm-5.3-flash`（同账号对照） | 2 | `gen-<epoch>-<rand>` | `z-ai/glm-5.3-flash` | `InferenceNet`/`Friendli` | 7e-6 / 3.2e-5 | ✅ |

1. 两个模型**都能正常出结果**，§40.5 记的"超时 / 3/3 空响应"是**检测器侧**问题
   （并发 3 采样 + 不支持 responses 端点），不是上游不可用。
2. 按 §3.1 判据两者都落在**替身分支**；同账号下 `glm-5.3-flash` 是干净的真分支，
   所以差异是模型级路由，不是账号/代理异常。
3. **替身现在会回显真实 vendor slug**（`alibaba/…` / `openai/…`），不再是
   `reflection/beam` —— §3.1 里"不回显 slug"这条**辅助**判据对这两个模型失效。
4. **目录价 ≠ 实扣**：`qwen` 价签 15、`astra` 价签 50，实测每个样本只扣
   **0.03–0.07 Theos**（对照组的 `upstream_inference_cost` 也只有 1e-5 美元级）。
   拿 `theosPerRequest` 估算号池成本会高估两个数量级。
5. 新发现 `/responses` 的**请求体形状**要求：`system` 放在 `input[0]`（不是顶层
   `instructions`）、user content 是 `[{type:"input_text",text}]` 数组、带
   `store:false` 与 `prompt_cache_key`；缺了直接 400
   `This request is not one DeepAI Code sends.`。

**改动**：只改文档（`docs/model-fingerprint-2026-11-10.md` 补测小节 + 原表两行标注、
本节与索引）。代码零改动 —— 网关的 responses 透传由调用方给 body，不构造它。

**成本**：本批共约 0.5 Theos（远低于按价签估的 195）。

---

## 45. 号池健康度显示修复：`status=error` 不再永久污染徽章

**现象**：控制台顶部胶囊显示 **1/16 就绪**，但离线直读状态文件、自己打上游的探测
结果是 **15/16 出过 200**；升级前后都是这个数，不是升级打坏的。

**根因**（三处叠加）：

1. `ready = enabled && status != "error"`（`store.AccountCounts`、`server.handleHealth`），
   而 `status` 是**持久化字段**，只有「网关自己跑通一次推理」或「一次成功 /theos」
   才会写回 `ok`；失败则写 `error` 且永不清除。
2. 失败来源是**网关自身流量**：外部订阅监控每 300s 打一次，上游概率性 EOF /
   `Too many requests today` 就把那个号标成 `error`。离线探测脚本直读状态文件、
   自打上游、**不回写 store**，所以实测正常而徽章纹丝不动。
3. 同一行判断还把 `blocked`（上游策略拦截，不会自愈）算成**就绪**，方向反了。

补充事实：`error` **不影响调度**（`pool.Scheduler.Pick` 只跳过 `blocked`），
只影响展示与排序 —— 号池一直在用。

**修复**（展示口径与记账口径一起改）：

| 改动 | 位置 |
| --- | --- |
| `Account.LastErrAt`（Unix 秒）：`error` 带时间戳，健康度按新鲜度判定 | `internal/deepai/types.go` |
| `Transient(err)`：EOF / reset / 超时 / 429 频控 / 5xx / 409 `session_busy` / `check_in_refused` 判为瞬时；401、`social_login_required`，以及**今日额度到顶**（`Too many requests today`，即使以 429 返回）不判瞬时 | `internal/deepai/health.go` |
| `AccountReady(a, now)` / `AccountDegraded(a, now)`：停用不算；`blocked` 不算；`error` 只在 `ErrorStaleAfter`（10 分钟）内不算就绪 | 同上 |
| `MarkAccountFailure(id, err)`：瞬时失败只累加 `failures` / `last_err`，**不动 status**；所有失败调用点改用它（7 处） | `internal/store/store_accounts.go`、`internal/server/{extensions,upstream}.go` |
| `SetAccountAllowance` 同样按瞬时判定决定是否标 `error`（探测失败常是成片出口抖动） | `internal/store/store_accounts.go` |
| `RecoverStaleErrors(now)`：后台 30s 巡检把「超过 10 分钟没再失败」的 `error` 改回 `ok`（保留 `last_err` 作历史），日志 `[decay] N 个账号…` | `internal/store`、`tasks.go` |
| `/health` 新增 `degraded`（错误仍新鲜）与 `blocked` 计数；胶囊在 `degraded>0` 时显示「账号 N/M 就绪 · K 个近期失败 · 模型 X」 | `internal/server/server.go`、`web/js/overview.js` + i18n |
| 顺手修正 `LockAccountProbe` 测试里「标 error 会把好号踢出调度」的错误注释（调度器只跳过 blocked） | `internal/store/store_accounts_test.go` |

老状态文件没有 `last_err_at`（= 0），按「历史噪声」处理 → 升级后第一次巡检就把
历史 `error` 号自愈成 `ok`，随后由真实流量按需重新标记。

**为什么是 10 分钟**：上游这类失败按次、成片出现，监控与真实流量通常 5 分钟内就会
再打一次；超过 10 分钟没再失败，说明是历史噪声。`degraded` 仍会把「刚刚 429 过」的号
如实标出来，不会把两种状态混成「1/16」。

**验证**：

```text
go test ./internal/deepai    TestTransient(16 例) / TestAccountReady(8 例) / TestAccountDegraded
go test ./internal/store     MarkAccountFailure 瞬时 vs 账号级 / RecoverStaleErrors / AccountCounts / SetAccountAllowance
go test ./internal/server    TestHealthReadySemantics（accounts=5 ready=2 degraded=1 blocked=1）
go test ./...                10 个包全绿
node scripts/console-smoke.mjs 12 条断言全过
sh scripts/lint.sh           exit 0
```

**影响**：调度、号池轮询、容量退避零改动；只改「失败怎么写进状态」与「健康度怎么算」。
现场那 2 个当天额度打满的号（`zhuhaoyi181` / `ming49798`）会显示为 `degraded`
且不计入 `ready`，明日额度重置后随一次成功 `/theos` 自动恢复。

---

## 46. 修「操作」菜单点了没反应 + 管理口令改成独立登录页

### 46.1 行内操作菜单点了没反应（`menuEl` 未声明）

**现象**：账号池每行的「⋯ / 操作」按钮点了毫无反应，账号治理（补绑代理、
分配机器指纹、改分组、删除…）全都没法用。

**根因**：`dom.js` 里 `closeMenu()` / `openMenu()` 都在读写 `menuEl`，但**没有声明**它。
拆模块前这个变量在单文件 `<script>` 的 IIFE 闭包里，搬到 `dom.js` 时漏了。
ES module 是严格模式，`openMenu()` 第一行 `closeMenu()` 就抛 `ReferenceError`，
于是菜单根本来不及挂到 `body` 上——表现就是「点了没反应」，控制台却看不到任何
可见错误（异常只在 console 里）。

**修复**：`dom.js` 补 `let menuEl = null;`（带注释说明为什么必须是模块级声明）。

**回归防线**：`scripts/console-smoke.mjs` 新增「行内菜单 open / close」断言
（挂载到 body、`closeMenu` 能清掉、重复关闭幂等）。这类「文件都在、语法都对、
点一下就炸」的断裂正是冒烟脚本存在的理由。

### 46.2 管理口令改成独立登录页

**动机**：顶栏常驻一个口令输入框 —— 口令在屏幕上一直可见，长驻的控制台页等于
把门虚掩着；截图/录屏/旁人一眼就能看到有没有设口令、输到第几位。

**改动**：

| 位置 | 内容 |
| --- | --- |
| `web/login.html`（新） | 独立登录页：品牌头 + 口令表单 + 错误行 + 说明；复用 `style.css`（新增 `.login-*` 段），文案放 `data-msg-*` 供脚本读取（登录页不进 i18n 字典棘轮） |
| `web/js/login.js`（新） | 提交 → `POST /admin/api/auth` 校验 → 写 `sessionStorage` → `location.replace("/")`；已登录过则先验一次，失败自动清掉；主题跟随控制台 |
| `web/index.html` | 顶栏移除口令输入框与「记住」按钮，换成「退出」（清口令 → `/login`） |
| `web/js/api.js` | 口令统一读写 `sessionStorage`（`pw` / `setPw` / `clearPw`）；**401 自动清口令并跳 `/login`** |
| `web/js/app.js` | 启动加登录门：`/health` 的 `admin_required` 为真且本页无口令 → 跳 `/login`；未设口令则本机直通 |
| `web/js/settings-form.js` | 改了管理口令后同步更新 sessionStorage 里那份（否则下一次请求立刻 401） |
| `server.go` | 新增 `GET /login` 路由与 `POST /admin/api/auth`；`/health` 增加 `admin_required` |
| `auth.go` | 新增 `handleAdminAuth`：走 `withAdminAuth`，口令错已在中间件拦成 401，成功只回 `{ok:true}`（不回显任何设置项） |
| `web.go` | embed 加 `web/login.html`；抽出 `consoleScriptNames()` 让契约测试能**按页面**校验 id 引用 |

**顺带修掉的**：`TestConsoleScriptIDsExist` 原本把全部脚本合起来对照 `index.html`
校验 id —— 加了登录页之后 `login.js` 的 `#loginPw` 必然"不存在"。改成按脚本所属页面
分组校验（`login.js` → `login.html`，其余 → `index.html`），拆页面时才不会误报。

**验证**：

```text
go test ./internal/server
  TestLoginPageServed / TestLoginScriptServed       登录页与脚本可访问、内容正确
  TestAdminAuthEndpoint                              未设口令 200 / 缺口令 401 / 错口令 401 / 对口令 200，回包只有 {ok:true}
  TestHealthExposesAdminRequired                     /health 的 admin_required 随设置变化
  TestConsoleScriptIDsExist（按页面分组）            11 个脚本、40+ 个 id 引用全部有定义
go test ./...                                       10 个包全绿
node scripts/console-smoke.mjs                      13 条断言（含新增的菜单开合）
sh scripts/lint.sh                                  exit 0
```

---

## 47. 侧边栏底部状态文字溢出修复 + 侧边栏支持收起/展开

### 47.1 溢出：「账号 N/M 就绪 · K 个近期失败 · 模型 X」顶出侧边栏

**现象**：号池出现近期失败（`degraded > 0`）时，侧边栏底部那颗状态胶囊的文案变长，
直接顶出 208px 的侧边栏，压在正文上。

**根因**：全局 `.badge` 是 `display:inline-flex` + `white-space:nowrap` + 固定 `height:20px`
（按钮/表格里的短标签需要这个形状），而底部那颗胶囊的文案是**动态**的：

```text
账号 14/16 就绪            38 字符 → 放得下
账号 14/16 就绪 · 2 个近期失败 · 模型 22    ⇒ 170px+，208px 栏内必然溢出
```

**修复**（只针对侧边栏内的胶囊，不动全局 `.badge`）：

- `.side-foot{min-width:0}`：flex 子项默认 `min-width:auto`，不置 0 时文本不会收缩换行；
- `.side-foot .badge{white-space:normal;height:auto;align-items:flex-start;border-radius:var(--r-sm);overflow-wrap:anywhere}`；
- `.side-foot .badge .dot{margin-top:5px}`：换行后圆点仍与首行对齐；
- `.side-meta{overflow-wrap:anywhere}`：64 位机器指纹是超长单 token，原来只 `word-break`。

### 47.2 侧边栏收起 / 展开

- 品牌行右侧新增 `#sideToggle`（箭头按钮，`aria-expanded` 同步）。
- 收起态只做一件事：`body.side-collapsed{--sidebar:var(--sidebar-min)}` —— 因为
  `.sidebar{width:var(--sidebar)}` 与 `.main{margin-left:var(--sidebar)}` 都读同一个变量，
  JS 不需要量尺寸、也不需要在两处同步宽度；两处各自 `transition` 220ms。
- 收起后：品牌文字、导航文字、`side-meta` 隐藏，导航只剩居中图标（按钮带 `title`，
  悬停仍能认路）；底部状态胶囊变成一颗 **26px 状态灯**，颜色仍是 ok/warn/err，
  完整文案进 `title`（`loadHealth` 里设置），信息不丢。
- 选择记在 `localStorage["deepaicode2api_sidebar"]`，刷新/重开保持。
- **移动端不参与**：`<=900px` 时侧边栏是抽屉，宽度固定 `--sidebar-full`、开关按钮隐藏，
  收起态的规则在媒体查询里被覆盖（否则手机上会缩成 64px 的窄条）。
- 导航文案从裸文本改成 `<span class="nav-text">`，收起时才能整体隐藏（`display:none`
  不能作用于匿名文本节点）。

**验证**：

```text
node scripts/console-smoke.mjs      14 条断言（新增「侧边栏收起 / 展开」：接线/切态/回切）
go test ./internal/server           契约测试全绿（按页面校验 id、i18n 正反向棘轮）
go test ./...                       10 个包全绿
sh scripts/lint.sh                  exit 0
真实实例抽查："/" 返回 5 个 .nav-text 与 #sideToggle；style.css 含 --sidebar-min 与
            body.side-collapsed 规则。
```

## 48. 控制台拆分遗留的裸 `refresh()`（4 处收尾全报「失败：refresh is not a function」）

**现象**：账号启停/删除、密钥启停/删除、「查询上游配额」、「改绑分组」成功后，
toast 显示 `失败：refresh is not a function`；数据其实已经改成，只是列表不刷新。

**根因**：`app.js` 拆分时把刷新函数留在装配层，下层模块靠 `setReload(fn)` 注入，
但 4 处收尾仍写着裸 `refresh()`：

| 位置 | 场景 |
| --- | --- |
| `js/actions.js` `accountOp` | 账号启停 / 删除 / 手工加号 |
| `js/actions.js` `keyOp` | 密钥启停 / 删除 |
| `js/actions.js` `finishCheckin` | 配额查询成功后的重拉 |
| `js/render/keys.js` keyMenu「改绑分组」 | 同款 |

模块作用域里没有这个绑定，等到「操作成功后的收尾」才抛 `TypeError`；更糟的是它被
同一个 `.catch` 接住，错误被包装成接口失败——看起来像后端挂了。

**修复**：

- 4 处一律改成注入的 `reload()`，默认值从空箭头函数改成**可调用的空实现**
  （`function(){ return Promise.resolve(); }`），注入前调用也不会炸；
- `setReload` 忽略非函数入参，避免装配顺序变化把 `reload` 设成 `undefined`；
- 「改绑分组」原本在 `render/keys.js` 里自己发请求，抽成 `actions.keySetGroup(key, group)`：
  render 层只绘制、变更类操作统一走 actions（才能共用同一条 reload 收尾）。

**回归防线**（这两条以前都不存在，所以拆分时漏改也没人发现）：

- `internal/server/console_reload_test.go`：静态契约——`actions.js` 与 `render/*.js`
  不允许出现裸 `refresh(`，并断言注入点仍在（`setReload` 导出 + 默认空实现）。
  扫描前先剥注释（复用 `console_i18n_test.go` 的 `stripJSComments`，并让它保留块注释
  里的换行，行号才报得准）；
- `scripts/console-smoke.mjs`：新增 `checkAsync` 与「变更操作收尾走注入的 reload」——
  真跑 4 条操作链路，断言注入的 reload 被调 4 次、toast 里没有 `失败：` 前缀。
  对拆分前的代码复跑会直接报 `refresh is not defined`（已实测）。

**验证**：

```text
node scripts/console-smoke.mjs      15 条断言全 PASS（新增的那条对旧代码 FAIL）
go test ./internal/server -run TestConsole      契约全绿
go test ./... -count=1                          10 个包全绿
gofmt -l . && go vet ./...                      无输出
```

## 49. 一轮按优先级落地的后端 / 前端加固（P0 → P1 → P2）

扫描后发现的问题按「正确性 → 治理 → 工程卫生」排序，逐项实现并补回归测试。
这里的每条都写了**根因**，因为其中三条是「看起来没问题、但复杂度随号池规模爆炸」
的类型——它们不会在 5 个号的测试里暴露。

### 49.1 后端 P0-1：选号热路径是 O(n²) 深拷贝 + 每轮写锁

**根因**：`pickFreeAccount` 写成

```go
for i, n := 0, len(s.Store.Accounts()); i < n; i++ {  // 每轮都全池 Clone
    a := s.Store.NextAccountGroup(group)              // 写锁 + Pick 全扫 + 再 Clone
```

`Accounts()` 对每个账号做深拷贝，`NextAccountGroup` 取的是写锁。653 个号、池子偏忙时
一次选号可能产生 **n×n ≈ 42 万次深拷贝**，并且所有并发请求在 store 写锁上串行化。
`openModel` 还为了 `len()` 多拷了一次全池。

**改法**：

- `Scheduler.rotate` 改成 `atomic.Int64`，选号可以用**读锁**并发进行；
- 新增 `Scheduler.PickFiltered` / `HasEligible`（纯谓词过滤，供「并发槽位已满」排除）；
- 新增 `Store.PickAccount(group, skip)`：一次读锁 + 一次扫描，**只克隆被选中的账号**，
  并同时返回「池里是否有可调度账号」，用于区分「全忙」与「没号」；
- `pickFreeAccount` 用纯谓词 `accountBusy` 排除忙号，`acquireAccount` 只兜住
  「检查与占用之间被抢走」的窄竞态；
- `hasFreeAccount` 改用 `Store.AnySchedulable`（零拷贝）。

**验证**：`internal/server/pick_test.go` 用 `testing.AllocsPerRun` 守住「500 个号时
单次选号分配数 ≤ 40」——旧实现至少 500 次分配，这条会直接失败。

```text
BenchmarkPick500-12          111.5 ns/op  0 B/op  0 allocs/op
BenchmarkPickFiltered500-12   84.5 ns/op  0 B/op  0 allocs/op
BenchmarkPickAccount600-12   282.5 ns/op  528 B/op  2 allocs/op
```

### 49.2 后端 P0-2：流式响应没有 idle 超时

**根因**：账号槽位随 `resp.Body.Close()` 归还，而流式可能持续数分钟；上游发完首帧
后挂住时，旧实现只依赖 `r.Context()`——客户端不断开就一直等，槽位与连接被无限占用。
`http.Server` 也只有 `ReadHeaderTimeout`。

**改法**：`idleTimeoutBody`（`internal/server/idle.go`）在 120s 无新数据时关闭底层
Body（这正是 transport 打断在途读取的方式：并发 Close + Read 是它支持的模式）。
包在 `releaseBody` 外面，**在 `openModel` 一处统一挂载**，所有流式/非流式调用点
自动受益、不会漏。另给 `http.Server` 补 `ReadTimeout` / `IdleTimeout`。

### 49.3 后端 P0-3：优雅关闭不等后台任务

**根因**：`main` 关掉监听后直接 `Save()`，而配额复探 / 入池探活 / 按需复探都是
「先写内存再 Save」的 goroutine（挂在 `quotaWG`），生产路径上从未 `Wait`。
退避睡眠最长 12 分钟，硬等会拖住退出。

**改法**：

- `Server.Close(ctx)`：关闭 `stopCh` → 等 `quotaWG`（以 ctx 为上限）→ 关闭各出口空闲连接；
- 后台退避改用 `sleepOrStop`，可被关停信号打断；
- `probeAsync` / 以及此前裸 `go s.probeAccounts(...)` 的管理动作统一登记到 `quotaWG`；
- `main` 的顺序改为 `Shutdown → srv.Close → Save`（反过来会让最后那次 Save 被后台
  的旧快照覆盖）。

### 49.4 后端 P1：按密钥限流、口令防爆破、可观测性

| 项 | 根因 | 落地 |
| --- | --- | --- |
| 数据面限流 | `withAuth` 只校验密钥有效性，一个失控脚本能打满号池 | 令牌桶（RPS + burst）+ 并发闸门，**按密钥指纹隔离**；`429 + Retry-After + rate_limit_error`；默认 0 = 不限，升级不改变既有行为 |
| 管理口令爆破 | 失败没有代价，`/login` 是公开页面 | 同源 IP 连续失败 5 次后指数退避（1s→30s），退避期内正确口令也回 429；成功即清零 |
| request id | CORS 早已 expose `X-Request-Id`，但从未生成 | 中间件生成 16 位 hex、回显合法传入值、写入上下文与响应头 |
| 访问日志 | 53 处中文自由文本，只有启动那一行是 JSON | `internal/logx` 把标准库 log 接管成 JSONL（既有调用一行不改），访问日志带 `request_id/status/ms/bytes/remote` |
| 指标 | 只有 `/health` 快照 | `/metrics`（Prometheus 文本）：状态码分类计数、耗时 sum+count、在途请求、号池分布、goroutine/堆；挂 `withAdminAuth` |

`poolSnapshot()` 把 `/health` 与 `/metrics` 的口径收成一处，避免两个端点给出互相矛盾的数。

### 49.5 后端 P2：gzip、基准测试、部署约束

- **gzip**：只压 JSON / text / JS / SVG，**跳过 SSE**（逐帧 flush 语义不能破坏），
  且 1xx/204/304 不套 `Content-Encoding`（304 撞 ETag 时最容易踩）；
- **bench**：`internal/pool` 与 `internal/store` 各加 3 个基准（`make bench`），
  把选号、分页、全忙判定的复杂度变成可观测的数字；
- **文档**：README §十 增补「单实例部署」「限流参数」「口令退避」「日志是 JSONL」四条约束。

### 49.6 前端 P0：CSP 与资源 ETag

**根因**：控制台承载管理口令，但此前没有任何 `Content-Security-Policy`；同时
`serveConsoleAsset` 一律 `Cache-Control: no-store`，首屏 17 个 ES module 每次全量重下。

**改法**：

- 严格 CSP（`default-src 'self'` … `frame-ancestors 'none'`），并**移除全部 30 处内联
  `style` 属性**（统一改用具名工具类）；主题启动脚本做成 `/js/theme-boot.js`
  （head 中的同步外部脚本，既赶在首帧前生效，又不违反 `script-src 'self'`）；
- 资源按内容哈希发 `ETag` + `no-cache`，命中 `If-None-Match` 回 304；HTML 仍 `no-store`
  （保证升级后立刻换壳）。

**验证**：`TestConsoleAssetsServed` 断言每个资源带 CSP/ETag/正确的 Cache-Control，
新增 `TestConsoleAssetConditionalGET` 覆盖 304 与「ETag 变了就重发」。

### 49.7 前端 P1 / P2

| 项 | 改法 |
| --- | --- |
| 英文界面冒中文错误 | 后端 message 只有中文，而把 80 多条塞进前端字典会触发「死词条」棘轮 → 改用稳定的 `error.type` 分类给英文文案 + HTTP 状态码，原文进 `err.detail`（控制台可见） |
| 筛选 / 页码不落地 | 写进 hash（`#accounts?group=…&page=2`），刷新与分享都能回到同一视图 |
| 输入不防抖 | 250ms debounce（Enter 立即生效），避免每敲一个字打一次分页接口 |
| 后台标签页仍在轮询 | `visibilityState` 感知：后台不轮询，切回来立刻补一次 |
| 请求无超时 | `AbortController`：GET 15s / 其它 90s；超时文案可翻译 |
| GET 去重键过粗 | 去重键改为 `method + path`（含查询串），不同筛选不再共用 promise |
| 主题闪烁（FOUC） | `theme-boot.js` 在首次绘制前写 `data-theme`；图标显隐改用 `.hidden` 类 |
| 可访问性 | 表头补 `scope="col"` / `aria-sort`，toast 改 `role="status" aria-live="polite"`，导航补 `aria-label` |
| JS 无质量门禁 | `scripts/lint.sh` 与 CI 增加 `node --input-type=module --check` 全量语法校验 + 控制台冒烟 |

### 49.8 验证

```text
go build ./... && go vet ./...                 通过
sh scripts/lint.sh                             gofmt / vet / 前端语法 / 冒烟 / 全测通过
go test ./... -count=1                         11 个包全绿（新增 4 个测试文件）
make bench                                     选号 111ns/0 alloc；选号+分页基线已固化
```

### 49.9 有意为之的边界

- **确认框仍用原生 `confirm`/`prompt`**：换成自绘弹窗属于交互重写，与本轮的
  「正确性/治理」目标不同批；原生对话框可键盘操作，不阻塞可用性；
- **不做状态文件再拆分**：`saveTimestampGranularity=300` 已把写放大从「每 30s」
  降到「每 5 分钟（且只有内容变化时）」，继续拆 accounts 会引入迁移风险而收益很小；
- **不支持多副本共享同一 data 路径**：调度/限流/在途计数都在进程内存里，已在
  README 写明；横向扩展需要外置存储，不在当前范围。

## 50. 概览 KPI 重排、账号脱敏、版本与发布（v0.1.0）

本轮是**产品面向**的改动，重点是「运营需要看的数」而非内部指标。三个 KPI 里有两个
（今日 token、缓存命中率）此前**根本没有数据源**，所以先在采集侧补字段，再改展示。

### 50.1 概览 KPI：今日 token 与缓存命中率

| 位置 | 原来 | 现在 |
| --- | --- | --- |
| 第 4 张卡 | `Token 入 / 出` | `总 Token 入 / 出` |
| 第 7 张卡 | `密钥`（数量） | `今日 Token 入 / 出` |
| 第 8 张卡 | `统计自`（时间戳） | `缓存命中率` |

**采集侧改动**（不然前端只能显示 0）：

- `gateway.Usage` 增加 `CachedTokens`，`cachedTokensOf` 兼容三种上游形态：
  `prompt_tokens_details.cached_tokens`（OpenAI）、
  `input_tokens_details.cached_tokens`（Responses）、
  `cache_read_input_tokens`（Anthropic）；
- `store.LogEntry` 增加 `cached_tokens`，`Record` 累加 `TotalCachedTokens`；
- `Stats` 增加 `Day / DayTokensIn / DayTokensOut`：**按本地日期**统计，
  跨天由 `rollStatsDay` 在写入路径清零（不需要定时任务）；读路径 `Stats()`
  也做一次判定，避免重启后把昨天的当日量当成今天。

**展示约定**：命中率 = `total_cached_tokens / total_tokens_in`；没有样本时显示
`—` 而不是 `0.0%`（后者会被误读成「缓存从不命中」）。

### 50.2 账号列表脱敏开关

后端本来就只下发脱敏后的 Key / 代理 / 机器指纹，但**邮箱与用户名**是明文——
远程协助、录屏、截图时仍会暴露。

- 账号列表工具条增加「脱敏显示」复选（偏好存 `localStorage`）；
- 脱敏在**渲染层**做：邮箱 `u***@domain`、其它标识 `j***n`；
- 搜索与筛选仍按**完整值**匹配，打码只影响显示——否则「脱敏后搜不到自己刚导入的号」
  会变成新的支持问题。

### 50.3 版本号与更新检查

- 版本经 `-ldflags -X main.version=` 注入；`Server.Version` + `/health.version`
  让控制台（含登录页可读的公开端点）随时拿到；
- 顶栏显示 `v0.1.0`，是一个静态 `<a href>` 指向 releases 页；
- `GET /admin/api/version`：服务端代查 GitHub 最新 release，**缓存 6 小时**，
  只比 `主.次.修订`；`dev` 构建不比对（否则永远提示有新版本）；
  查询失败返回 `200 + error`，前端只把标题改成「无法检查更新」，不弹错误。

为什么要服务端代查：前端 CSP 是 `connect-src 'self'`，本来就不允许直连
`api.github.com`；而且未认证的 GitHub API 有速率限制，不该让每台机器各自去打。

**安全细节**：跳转目标写死在标记里的静态 `<a href>`，不转发 GitHub 返回的
`html_url`——那属于外部输入，动态拼进导航就是一个 open redirect 面
（首版实现被静态规则拦下，顺势改成了更安全的形态）。

### 50.4 工程整理

- 新增 `scripts/release.sh`：交叉编译 linux/amd64、linux/arm64、windows/amd64、
  darwin/amd64、darwin/arm64 + `checksums.txt`，`--publish` 时调 `gh release create/upload`；
- 清理工作区临时产物：`.ruff_cache/`、`tmpfp.exe`、根目录旧 `deepaicode2api.exe`、
  `bin/` 下的旧二进制（含已移除的 `register`）；**保留**运行期状态
  （`deepaicode2api-data*.json` / logs / stats）、`exports/` 台账与 `.bak` 备份；
- README 增补：概览/账号/顶栏的新行为、`/admin/api/version`、§九·五「版本与发布」。

### 50.5 验证

```text
go build ./... && go vet ./... && gofmt -l .        无输出
go test -race -count=1 ./...                        11 个包全绿
node scripts/console-smoke.mjs                      全部通过
sh scripts/lint.sh                                  Go + 前端语法 + 冒烟全通过
```

新增测试：`TestParseSemver` / `TestVersionNewer` / `TestAdminVersionEndpoint`
（含「第二次命中缓存、不打上游」的断言）/ `TestAdminVersionDevBuild` /
`TestAdminVersionUpstreamFailure` / `TestHealthIncludesVersion`。

## 51. 全量扫描落地：竞态、日志完整性、落盘可观测、前端收口（2026-11-12）

本轮是**扫描驱动**的修正，不是新功能。触发点：对 24.7k 行 Go + 2.5k 行前端做一次
无假设复查（`go vet` / `gofmt` / `-race` / 覆盖率 / 前端冒烟 / 客户端版本），
把「测试全绿但行为仍有洞」的地方挑出来。每条都补了能独立复现的回归测试。

### 51.1 P0：`Store.Keys()` 返回活指针 → 真实数据竞争

`Keys()` 只复制了切片，元素仍是号池里的 `*APIKey`；而 `ValidKey` 在**每个**数据面
请求上都会持写锁累加 `LastUsed / Requests`，控制台的 `safeKeyList` 却在锁外读同一
结构体。用临时用例并发跑 `ValidKey` × `Keys()` 时 `-race` 稳定报
`WARNING: DATA RACE`（写 `store_keys.go:104`，读 `admin.go:230`）。

改法：`Keys()` 逐份拷贝（对齐 `Accounts()` 早已有的 Clone 语义），`AddKey` 的返回值
同样改成副本。回归测试 `TestKeysSnapshotIsRaceFree` 在旧实现下必失败（已实测），
`TestAddKeyReturnsCopy` 锁住「改返回值不得污染号池」。

### 51.2 P1：请求日志的完整性

| 问题 | 影响 | 改法 |
| --- | --- | --- |
| `passthroughResponses` 在「上游回的不是 JSON」分支直接 `return`，没调 `rl.done` | 上游偶发返回 HTML / SSE 时，请求从日志与统计里**彻底消失** | 补记一条 `status=200 + err=上游响应不是合法 JSON（已原样透传）`；`Record` 会把非空 `Err` 计入失败数 |
| `reqLog.done` 可被多条分支各调一次 | 重复计数（吞吐、错误率翻倍） | 增加 `reqLogState{recorded atomic.Bool}`，`done` 幂等；值类型 `reqLog` 靠指针共享标记 |
| `statusOf` 把所有错误记成 502 | 上游 400 / 426 / 429 全部记成 502，`min_status` 筛选与归因失真 | 优先 `errors.As(*deepai.HTTPError)` 取真实状态码 |
| `streamResponsesAsChat` / `streamAnthropic` 的序列化失败分支同样漏记 | 极小概率但同类型 | 一并补 `doneStatus`（状态码由调用方给出） |

回归：`TestReqLogDoneIsIdempotent` / `TestStatusOfUsesUpstreamStatusCode` /
`TestPassthroughNonJSONIsLogged`。

### 51.3 P1：形状回退路径漏了空闲超时

`openModel` 有两条返回 2xx 的路径。主路径包了
`newIdleTimeoutBody(releaseBody(...))`；「请求体被拒 → 按桌面端形状重试」那条只包了
`releaseBody`。上游发完首帧挂住时，账号槽位与连接会挂到客户端断开为止 —— 正是
`idle.go` 注释里描述的那个坑，只漏了一条分支。

改法：抽出 `holdResponseBody`，两条路径共用。回归：
`TestShapeFallbackRetryKeepsIdleTimeoutGuard`（断言回退路径的 Body 是
`*idleTimeoutBody`，且关闭后槽位归零）。

### 51.4 P1：落盘失败静默 + 畸形请求体被当成空请求

- 17 处 `_ = s.Store.Save()`：磁盘满 / Windows 文件被占用时接口仍回 `{"ok":true}`。
  改为两个入口：`persist()`（尽力而为，失败只记 warn：后台探测、登录入池、扩展用量）
  与 `persistOrFail(w)`（用户动作，失败回 500）。管理面 14 处走后者，`_ =` 归零。
- 3 处 `_ = json.NewDecoder(...).Decode(&body)`：畸形 JSON 会被当成空请求继续执行
  （`POST /admin/api/keys` 会建出一把空名字的密钥并回 200）。改为
  `decodeOptionalJSON`：**空体仍合法**（「刷新全部配额」不带参数就是空体），
  畸形 JSON 回 400。

回归：`TestAdminMutationReportsSaveFailure`（把状态文件换成同名目录，让 rename 必然
失败）/ `TestAdminKeysRejectsMalformedJSON`（400 + 不建密钥 + 空体仍 200）。

### 51.5 优化与重构

| 项 | 改法 |
| --- | --- |
| 限流桶表只增不减 | `keyRateLimiter` 增加 `sweepLocked`：超过 512 桶时回收闲置 30 分钟的桶（有在途请求的跳过）。`TestTokenBucketSweepsIdleEntries` |
| 版本查询无合并 | 缓存冷时并发请求合并：`versionInFlight` 通道，只让一个 goroutine 打 GitHub，其余等结果。`TestVersionStatusSingleFlight`（8 并发只命中 1 次） |
| 放弃的登录会话占着监听 | `loginSessions.get` 顺手回收过期兄弟会话（连同回环监听），被请求的那个仍原样返回以保留「expired vs 404」语义。`TestLoginSessionsPrunesExpiredOnGet` |
| 签到阻塞推理不可见 | 不改同步语义（nonce 回传是上游判「真实客户端」的依据，异步会让当次请求落到替身分支），只在阻塞 ≥2s 时记 warn。`checkInSlowWarn` |
| 转换层单包覆盖率 13.3% | 新增 `internal/gateway/convert_test.go`（含块写入器状态机）：**13.3% → 94.3%**。`make cover` 改用 `-coverpkg` 统计跨包调用 |
| 三个推理入口重复「读体 → 解析 → 报错」 | 抽出 `decodeJSONRequest[T]`，协议差异（OpenAI / Anthropic 错误信封）由 fail 回调注入。`TestDecodeJSONRequestEnvelopes` 覆盖 4 个端点 |
| `app.js` 509 行 | 拆 `events.js`（207）/ `theme.js`（84）/ `pager.js`（39），`app.js` 降到 231 行（只剩取数 + URL 状态 + 装配）；依赖回调注入，不 import app.js |
| 死 CSS | 删掉无引用的 `.flex-1` / `.mt-6` |

### 51.6 卫生与文档

- 删除 `bin/cdp_check.mjs`（`scripts/console-e2e.mjs` 的旧副本，缺 try/catch 与 KPI 断言）
  与 `bin/loadtest.py`（已被 `scripts/ab-load.mjs` 取代）；修 `console-e2e.mjs` 里过期的用法注释；
- **本机遗留产物清理（2026-11-12，经确认后执行）**：删除 `exports/`（明文密码台账
  + 脱敏台账）、`deepaicode2api-data.json.pre-harcleanup.bak`（加密旧备份）、
  `deepaicode2api-data-logs.jsonl`（407KB 历史请求日志）、`dist/`（39MB v0.1.0 旧构建）。
  §50.4 里「保留运行期状态 / `exports/` 台账 / `.bak` 备份」的表述作废；
  运行期状态主文件与 stats 保留，`make clean` 现在一并清理 `dist/` 与 `coverage.out`；
- 文档漂移对齐：README 用例数 383 → **542（412 顶层 + 130 子用例）**、测试行数
  11.6k → **12.8k**、「CI 覆盖 11 个包」→ **10 个含测试的包**、`index.html` 288 → 301 行、
  §8 模块清单补 `events.js` / `theme.js` / `pager.js`；§39 的「app.js 509 行」遗留标记为已落地。

### 51.7 验证

```text
go build ./... && go vet ./... && gofmt -l .        无输出
go test -count=1 ./...                              10 个包全绿（542 用例）
go test -race -count=1 ./...                        10 个包全绿
node scripts/console-smoke.mjs                      全部通过
make cover（-coverpkg=./internal/...）               83.2%（原 82.2%）
go test -cover ./internal/gateway/                  gateway 13.3% → 94.3%
```

新增 31 个测试函数（合计 542 个用例 / 130 个子用例）。其中「回归」性质的 4 组
在修复前必失败：`TestKeysSnapshotIsRaceFree` / `TestAddKeyReturnsCopy`（已用旧实现
实测确认 `-race` 报错）、`TestPassthroughNonJSONIsLogged`（旧实现不写日志）、
`TestAdminMutationReportsSaveFailure` 与 `TestAdminKeysRejectsMalformedJSON`
（旧实现回 200）。

## 52. 项目的 pi-lens 配置：从默认值到按本仓裁剪（2026-11-12）

此前本仓**没有**任何 pi-lens 配置（`effective_config` 显示 `documents: []`、
provenance 全 0），机器上也没有 `~/.pi-lens/config.json` —— 等于全程跑默认值。
默认值对「零工具链 + 中文长文 + 路由装配风格」的仓并不合适，表现为每会话几十条
`tool-not-found` 与几条稳定的误报。

### 52.1 证据先行

`~/.pi-lens/extension.log` 里与本仓相关的 spawn 失败统计（近两天）：

| 次数 | 工具 | 说明 |
| ---: | --- | --- |
| 16 | `typos` | 未安装；中文文档还会大量误报 |
| 10 + 6 + 4 | `vscode-html/css-language-server` | 未安装 |
| 6 + 5 | `bash-language-server` | 未安装 |
| 5 + 5 | `yamllint` / `yaml-language-server` | 未安装 |
| 5 + 5 | `pyright` / `basedpyright-langserver` | 未安装 |
| 2 + 1 | `docker-langserver` / `jscpd` | 未安装 |

同时把 `lens_diagnostics mode=full` 跑了一遍前端与 5 个热点 Go 文件，得到
4 条真实可改 + 5 条结构性误报（见下）。

### 52.2 改了什么

新增仓库根 `.pi-lens.json`（项目级，可提交、不参与编译）：

| 段 | 内容 | 理由 |
| --- | --- | --- |
| `ignore` | `dist/`、`bin/`、`exports/`、`coverage.out`、`*.out`、`.env*`、`deepaicode2api-data*.json*`、`*.jsonl`、`*.bak` | 运行期状态含上游 Key，本就不该进任何索引 |
| `lsp.disabledServers` | `bash` / `css` / `docker` / `html` / `python` / `typos` / `yaml` | 对应 server 均未安装；关掉后相关文件显示 *unconfirmed* 而不是每会话刷失败 |
| `dispatch.disabledRunners` | `vale` / `markdownlint` / `yamllint` | 中文长文与两份 YAML 不在本仓质量门禁内 |
| `rules.high-complexity` | 阈值 15 → 25；`internal/server/upstream.go` 单独豁免 | `openModel` 是已知调度状态机（cc 39），拆分需单独设计 |
| `rules.high-fan-out` | 20 → 30 | 默认值对路由/装配风格偏严 |
| `rules.nil-map-assignment` | disable | 规则不追踪 `&m` 写入：`var m map[…]` + `json.Unmarshal(raw, &m)` 合法 |
| `rules.waitgroup-done-scope` | disable | 规则把 `ctx.Done()` 也当成 `WaitGroup.Done()`（误报 3 处） |
| `rules.no-console-except-error-js` | `ignorePaths: js/api.js` | 该处 `console.warn` 是刻意保留的英文界面排障输出 |
| `rules.no-array-reverse-mutation-js` | `ignorePaths: render/logs.js` | 写法是 `list.slice().reverse()`，规则看不穿 `.slice()` |

顺带**改代码**而不是豁免的两处（真实问题）：

- `format.js`：`isFinite(v)` → `Number.isFinite(v)`（v 已是 Number，全局版会先做类型转换）；
- `overview.js`：`!!m.free` → `Boolean(m.free)`（等价且不触发 `no-extra-boolean-cast-js`）；
- `upstream.go`：上游错误体的三行手写响应头 → 复用 `writeRawJSON`，顺带消掉
  Semgrep 的 XSS 误报（网关写的是 JSON / SSE，不是 HTML，`html/template` 不适用）。

### 52.3 验证

```text
effective_config path=internal/server/upstream.go
  documents=[project .pi-lens.json] · provenanceCounts.project=29 · recordCounts={}
  7 个 server 显示 disabled-by-config（含 key 与 tier）

lens_diagnostics path=internal/server/web/js scope=paths mode=full source=lsp
  0 findings（2 条按规则策略隐藏，均已在 docs/pi-lens.md 记录原因）

lens_diagnostics path=internal/server/upstream.go … 5 个热点文件
  0 findings（4 条按规则策略隐藏）
```

`recordCounts` 第一版有 2 条 `PILENS_CFG_0005`：`typos` 与 `jscpd` 不是合法的
`dispatch.disabledRunners` id（`typos` 属于 LSP 辅助 server，已由
`lsp.disabledServers` 关闭）。修正后为空 —— 这类告警是配置是否真的被接受的
第一判据。

配置说明与「以后怎么打开」写在 `docs/pi-lens.md`。

## 53. 日志页报「日志加载失败：renderLogs is not defined」（v0.1.1 拆 app.js 漏了一条 import）

**现象**：打开控制台「请求日志」页（或点「刷新」/ 换筛选 / 点「重新加载」），
toast 显示 `日志加载失败：renderLogs is not defined`，日志表永远是空的。
而浏览器 devtools 里 `/admin/api/logs` 是 200，响应体里日志正常。

**根因**：`app.js` 拆分时 `refreshLogs()` 留在装配层（取数 + 渲染都在这一处），
但文件顶部的 import 块只有 `renderAccounts` / `renderKeys` / `renderSettings`，
漏了 `./render/logs.js`。ES module 的未绑定标识符**不在加载时**报错，只在执行到
`renderLogs(state.logs)` 这一行时抛 `ReferenceError`；它又被同一个 `.catch`
接住，于是被改写成了「日志加载失败」——提示指向接口，实际接口没问题。

所以「取数正常、渲染炸掉」被压成一句话，排查成本全落在读代码上。同类事故
在本仓已经发生过一次（提交 `ca0ed43`：4 处收尾还在调裸 `refresh()`）。

**修复**：

| 位置 | 改动 |
| --- | --- |
| `js/app.js` | 补 `import { renderLogs } from './render/logs.js'` |
| `js/app.js` `refreshLogs` | 取数与渲染**分开收尾**：接口失败才报「日志加载失败：」，渲染失败报「日志渲染失败：」并单独 try/catch；接口失败时不再拿空数组覆盖旧表格 |
| `js/i18n.js` | 补英文词条「日志渲染失败：」→ `Log render failed: `（否则英文界面漏翻） |

**回归防线**（这两条以前都没有，所以漏改没人发现）：

- `console_imports_test.go`（新增）：静态契约——某文件调用了别的模块导出的
  函数就**必须** import 它；import 的路径要能解析到内嵌资源、导出名要真的存在。
  对旧代码复跑直接 FAIL：`web/js/app.js:172 调用了 renderLogs()，但本文件没有 import 它`。
- `scripts/console-smoke.mjs`：加载 `app.js` 前先把 `#tab-logs` 标成当前页，
  让 `start()` 真的跑一遍 `refreshLogs()`，再断言 toast 不含「日志加载失败 /
  日志渲染失败」且日志表写进了行。旧代码复跑：`FAIL ... renderLogs is not defined`。
  （此前冒烟只 import `app.js` 不点任何页签，这条链路一次都没走过。）

**验证**：

```text
node scripts/console-smoke.mjs      16 条全放行（新增 1 条）
go test ./...                       13 个包全绿（新增 2 条契约）
sh scripts/lint.sh                  exit 0（gofmt / vet / JS 语法 / 冒烟 / 测试）
```

## 54. 二次全扫（v0.1.1 之后）：7 处遗留，5 类根因

**扫描方式**：`go test -race -cover`、`go vet`、`scripts/lint.sh`、逐文件通读前端（1920 行
ES module）、后端按「未覆盖函数 / 静默错误 / 未受约束的资源增长」定向抽查。以下是
**读代码能证明 + 复跑能证伪**的遗留项，按影响排序。

### 54.1 前端：英文界面空态整段是中文（真实用户可见）

| 位置 | 现象 |
| --- | --- |
| `dom.js` `emptyRow` | 「暂无日志 / 暂无密钥 / 暂无账号 / 无」在 EN 界面原样显示中文 |

根因：`emptyRow` 直接用 `mk(td, text)` 写文本，而空态分支渲染完就 `return`，
**不经过** `translateDom`（日志页连 `translateDom` 都没调过；账号/密钥/模型靠
`refresh()` 末尾那次全局 `translateDom(document.body)` 兜住，日志页没有这一步）。
而空态恰恰是新装用户的默认视图。

修复：`emptyRow` 内部过 `t()`——空态是唯一不经过 `translateDom` 的单元格，源头修一处
四个表全好。冒烟新增「英文界面空态不落中文」：切 `en` 后逐个空渲染四张表，断言无 CJK。

### 54.2 前端：设置里的显式 `0` 被吞成空框

`render/settings.js` 的注释写着「0 是合法值（关闭），不能用 `|| ""` 吞掉」，代码却
还在用 `s.rate_limit_rps || ""`：把限流关掉（存成 0）后重开控制台，输入框是空的，
看着像「没设置」。改为 `num()`（只把 `undefined/null` 显示成空串）并覆盖三个限流字段。

### 54.3 前端：账号接口失败会把整个概览拖成空白

`refresh()` 原来是 `Promise.all([overview, loadAccounts])`：账号页一失败，`renderOverview`
/ `renderKeys` / `renderSettings` 全都不执行，KPI 与模型表停在上一轮（首次就是全空），
提示只有一句「加载失败」。改为两个接口各自收尾，互不影响。

同时 `loadAccounts()` 现在**自己接住错误**并分离取数与渲染（同 `refreshLogs` 的处理）：
分页器 / 导航 / 筛选都是直接调它而不接 promise，以前任何失败都会变成浏览器控制台里的
unhandled rejection；渲染抛错也会被包成「接口失败」。新增 i18n 词条「账号渲染失败：」。

### 54.4 后端：更新检查的错误会被缓存 6 小时（关个标签页就能污染）

`versionStatus` 的单飞 leader 直接用调用方 `ctx` 去查 GitHub：控制台刚打开就关掉/刷新
页面 → 请求取消 → 查询 abort → **失败结果写进缓存 6 小时**，之后所有人打开控制台都显示
「无法检查更新」，而 GitHub 其实可达。改用 `context.WithoutCancel(ctx)`，预算仍由
`fetchLatestRelease` 的 8s 超时兜底。回归：`TestVersionStatusSurvivesCallerCancel`
（旧代码复跑：`Error:Get ...: context canceled` 且 `Cached:true`）。

### 54.5 后端：签到「已有探测在跑」既算探过、又算收敛

`handleAdminCheckin` 里 `probed: len(batch)` 把跳过的也算成本次探过，而跳过的条目又写进
`settled`，于是 `remaining` 认为它已完成。结果：控制台报「配额刷新完成：N 个账号」，
其中一部分根本没测；`remaining` 归零后也不再重试。现在 `probed` 只计真正发起探测的、
新增 `skipped` 字段，且跳过**不进** `settled`（与函数里原有的注释一致）。
回归：`TestCheckinSkipsInFlightProbes`。

### 54.6 顺手收紧的两处

- `handleAdminLogs`：以前只拦 `DELETE`，`POST/PUT/PATCH` 会落进查询分支把日志回包，
  调用方看到 200 容易误判「写成功」。现在只接受 `GET / DELETE`，其余 405
  （回归：`TestLogsEndpointRejectsUnsupportedMethod`）。
- 清理：`gzipWriter.req`（写了没人读）、`app.js` 的 `state.data`（早已不用的字段）、
  `render/logs.js` 的 `l.latency_ms + "ms"`（缺字段会显示 `undefinedms`）。

### 54.7 明确记下、本轮不改的三处

| 位置 | 为什么不改 |
| --- | --- |
| `store.Record` 丢掉 `logs.append` 的写盘错误 | 要做得对需要「限频告警 + 指标」，否则坏盘上每请求刷一行日志；等于给日志加一条观测通道，单独一轮 |
| `settingsPatch.apply` 忽略 `request_timeout_sec / max_retries / log_keep` 的 0 | 这三个字段后端把 0 当非法值，改成允许 0 得先定义「0 = 不超时 / 不保留」的语义，属于协议变更 |
| 日志轮转时清空内存环形缓冲 | `QueryLogs` 走文件扫描（最多回读 4MB），环形缓冲只是扫描失败时的兜底，实际不可见 |

### 54.8 验证

```text
sh scripts/lint.sh                 exit 0（gofmt / vet / JS 语法 / 冒烟 / 测试）
node scripts/console-smoke.mjs     18 条全放行（新增 2 条）
go test -race -cover ./...         13 包全绿；internal/server 77.6%
反向验证                           5 条新断言对旧代码复跑全部 FAIL：
                                  空态中文 / 设置 0 被吞 / 缓存污染 / 签到计数 / logs 405
```

冒烟桩同步修了一处**测试自身的失真**：`El.textContent = ""` 以前只改属性、不清子节点，
渲染函数清表格的写法在桩里等于没清，断言会看到已经不在页面上的旧行。现在赋值为
setter，语义与真实 DOM 一致。

## 55. 密钥删除 / 启停的「存在性」语义（v0.1.2 之后，未发版）

**现象**：控制台点「删除密钥」提示操作成功，列表却少了一行又好像没变；两个标签页
同时开着时更明显——其中一个已经删过，另一个点删除还是「成功」。

**根因**：`handleAdminKeys` 的 DELETE 分支把 Store 的返回值丢了：

```go
_ = s.Store.DeleteKey(s.resolveKeyRef(ref))   // 返回 bool，没人看
_ = s.Store.ToggleKey(s.resolveKeyRef(ref))
```

`DeleteKey` / `ToggleKey` 找不到目标时返回 `false`，但接口照样回 `200 {"ok":true}`
并**落了一次盘**。`resolveKeyRef` 也帮不上忙：它找不到时会把入参原样返回，所以
「解析结果非空」不代表目标存在。

**修复**（三处，都是「语义说清楚」而非重构）：

| 位置 | 改动 |
| --- | --- |
| `handleAdminKeys` DELETE | 两个参数都不带 → `400`；目标不存在 → `404 {"type":"not_found_error"}`；**先校验两个 ref 再变更**，避免「删成功、切失败」留下半途状态却回 404 |
| 成功响应 | 从 `{"ok":true}` 变为 `{"ok":true,"deleted":bool,"toggled":bool}`，调用方能看出这次到底做了什么 |
| `actions.js` `keyOp` | 收到 404 也触发一次 `reload()`：目标已经不在了，列表该与真实状态对齐，而不是留一行怎么点都 404 的幽灵行 |

失败路径不再落盘（测试用 `SaveCounters()` 断言），所以「狂点已删除的密钥」不会
变成写放大。

**回归防线**：

- `TestAdminKeysDeleteReportsMissing`：缺参数 400 / 不存在 404（且响应体里不含
  `"ok":true`）/ 号池与写盘计数都不动 / 真实目标的成功路径与 `deleted`·`toggled`
  回报。对旧代码复跑：`缺参数时 = 200，期望 400：{"ok":true}`。
- 冒烟新增「密钥操作遇到 404 仍然重拉」：把 fetch 桩临时换成 404，断言 `reload`
  被调用且仍报错。旧 `keyOp` 复跑：`404 后 reload 0 次（期望 1）`。

**验证**：`sh scripts/lint.sh` exit 0；冒烟 19 条全放行；`go test -race ./...` 全绿。

## 56. 线上部署暴露的三件事：缓存命中率口径、客户端断开被算成失败、docker 版本号

**触发**：v0.1.2 发布后对线上实例（`deepai2api.liziai.cloud`）做了一次体检，
三处「数字说不通 / 部署说不清」的地方都在本轮修掉。

### 56.1 缓存命中率的两个口径被混在一张卡片里

**现象**：控制台 KPI 显示缓存命中率 **15.1%**；而用当天的数字手算却是
`228.2M / 242.4M ≈ 94%`。

**根因**：卡片算的是 `total_cached_tokens / total_tokens_in`（**累计 / 累计**），
却和「今日 Token 入 / 出」并排展示，读起来像今日指标；而且它永远不随当天变化。
两个累计值本身没错（228,175,986 / 1,510,839,185 = 15.10%），错的是「拿累计分子
配当日分母」这种混用——那会得出一个既不是累计也不是当日的数。

**修复**：

| 位置 | 改动 |
| --- | --- |
| `store.Stats` | 新增 `DayCachedTokens`（`day_cached_tokens`），与 `DayTokensIn` 同生命周期：`Record` 累加、`rollStatsDay` 与 `Stats()` 的读路径跨天清零 |
| `overview.js` | KPI 改为「缓存命中率（今日）」，主值用当日；累计命中率与 `命中 / 入` 的绝对量放 tooltip |
| `overview.js` | 顺手把 `renderOverview` 拆成 `renderKpis` + `renderModels`（cc 32 → 两个都在门槛 25 之内），排序取值与行渲染各自成函数 |

### 56.2 客户端断开被记成 502 并计入失败率

**现象**：线上最近 400 条日志里有 4 条 502，其中 3 条是
`Post "…/chat/completions": context canceled`——那是调用方（浏览器 / SDK）
自己走了，上游没出错。

**根因**：`statusOf` 把除 `HTTPError` 之外的一律记成 502，而 `writeUpstreamErr`
对 `context.Canceled` 是**什么都不写**（连接已经没了）、对 `DeadlineExceeded` 写
**504**。日志状态码与实际响应因此不一致；`Store.Record` 又把「状态 ≥ 400」一律
计入 `failed_requests`，失败率被这类请求抬高。另外 `MarkAccountFailure` 还会给
账号 `failures++`（虽然被判 transient、状态不降级），让「这个号是不是坏了」的判断
掺进与上游无关的噪声。

**修复**：

| 位置 | 改动 |
| --- | --- |
| `store` | 新增 `StatusClientGone = 499`（nginx 约定），注释说明它只出现在我们自己的日志里 |
| `statusOf` | `context.Canceled` → 499；`context.DeadlineExceeded` → 504，与 `writeUpstreamErr` 的实际响应一致 |
| `Store.Record` | 499 既不计成功也不计失败（只保留日志行） |
| `Store.MarkAccountFailure` | `context.Canceled` 直接返回：我们主动放弃的请求不该算账号的错 |
| `render/logs.js` | 499 的徽章用 `warn` 色，与真正的 4xx/5xx 区分 |

### 56.3 Docker 版本号恒为 `docker`，控制台永远不提示升级

**现象**：线上 `/health` 与顶栏都显示 `docker`；`/admin/api/version` 返回
`latest=v0.1.2` 但 `update_available=false`。

**根因**：`Dockerfile` 里写死 `-X main.version=docker`，而 `parseSemver("docker")`
解析失败 → `versionNewer` 恒为 false。也就是说 docker 部署的用户永远收不到升级提示，
而发布页上明明有新版。

**修复**：`Dockerfile` 加 `ARG VERSION=docker`（默认值保持 `docker`，明确表示
「不是按 tag 构建的」）；`docker-compose.yml` 透传 `VERSION` 构建参数；
`make docker` 自动带上 `git describe` 的版本。部署方式：

```bash
VERSION=$(git describe --tags) docker compose up -d --build
```

### 56.4 回归防线

- `TestStatsDayCachedTokens`：当日 cached 累加、跨天清零、累计值不受跨天影响。
- `TestRecordClientGoneIsNotFailure`：499 不进 `FailedRequests`，但日志行保留。
- `TestStatusOfUsesUpstreamStatusCode` 补 3 个用例：`context.Canceled` → 499、
  包装后的取消仍是 499、`context.DeadlineExceeded` → 504（旧代码复跑：
  `statusOf = 502，期望 499`）。
- 冒烟新增「缓存命中率用今日口径，累计进 tooltip」（今日 75.0% + tooltip 含 10.0%）
  与「日志 499 用 warn 色」。

### 56.5 升级当天的过渡态（说清楚，免得当成新 bug）

老版本从来没按天累计 cached，所以升级那一刻 `day_cached_tokens = 0`，而
`day_tokens_in` 是从状态文件里带过来的（线上当天的 242.4M）。也就是说
**升级当天**那格可能显示 `0.0%`（或远低于真实值），第二天起才是完整的当日口径。
分母有值、分子没历史，这种「半个口径」没法补算——真正的修复是前面那句
「累计值退到 tooltip」：悬停就能看到累计命中率与绝对量。

### 56.6 验证

```text
sh scripts/lint.sh                  exit 0（gofmt / vet / JS 语法 / 冒烟 / 测试）
node scripts/console-smoke.mjs      21 条全放行（新增 2 条）
go test -race ./...                全绿；internal/server 覆盖率维持 77%+
```

线上实测对照（修复前）：`total_cached_tokens=228,175,986`、
`total_tokens_in=1,510,839,185` → 累计 15.10%（旧卡片显示的就是这个数）；
`day_tokens_in=242,357,695` → 当日命中率由新的 `day_cached_tokens` 给出。

## 57. 项目 Logo 与 README 顶部居中（v0.1.2 之后，未发版）

**需求**：用本机 DeepAI Code 桌面端的图标当项目 Logo，README 顶部（项目名 / 简介 /
徽章）居中展示。

### 57.1 图标从哪来

桌面端安装目录里**没有独立的 `.ico`/`.png` 文件**（只有 Electron 打包产物），
图标有两个来源：

| 来源 | 位置 | 可用尺寸 |
| --- | --- | --- |
| asar 内资源 | `resources/app.asar` → `apps/desktop/prod-resources/icon.png` | **1024×1024** PNG（93KB） |
| exe 内嵌图标组 | `DeepAI Code.exe` 的 `RT_GROUP_ICON`（16/24/32/48/64/128/256，PNG 压缩帧） | 最大 256 |

取 1024 那张（同一套图，分辨率更高），按下面的方式落到仓库：

- `docs/assets/logo.png`：缩到 **512×512**（LANCZOS + optimize），31KB —— README 里按
  128px 显示，2x 屏也清晰，不必下发 93KB 的原图；
- `docs/assets/logo.ico`：从同一张图生成 **16/24/32/48/64/128/256** 多尺寸 ICO（26KB），
  将来做 Windows 快捷方式或 favicon 直接用；
- `.gitattributes` 补 `*.ico binary`（原本只有 `*.png binary`，避免二进制被当文本 diff）。

### 57.2 README 布局

```html
<div align="center">

<img src="docs/assets/logo.png" alt="DeepAICode2API" width="128" height="128">

# DeepAICode2API
（简介两段）
（8 个徽章）

</div>
```

放在居中 `div` 里面而不是用 `<p align="center">`：这样标题 / 简介 / 徽章共享同一个
居中容器，后续增删徽章不用重复写对齐标记。徽章保持 markdown 写法（`[![alt](img)](link)`），
GFM 会把相邻行并成一段，按宽度自然换行。

### 57.3 版权说明（必须写清）

图标是 DeepAI Code 桌面端的**品牌资产**，不是本项目的原创物。因此：

- README 的 License 段落显式声明「Logo 例外：版权归其所有者，不在 MIT 授权范围内」；
- 文件清单里注明 `docs/assets/` 的用途与尺寸；
- 只把它当「这是哪个上游客户端的网关」的标识，不暗示官方背书。

### 57.4 验证

```text
python -c "from PIL import Image; print(Image.open('docs/assets/logo.png').size)"
  → (512, 512) RGBA；ICO 7 个尺寸帧

GitHub 渲染接口（POST /markdown, mode=gfm）：
  <div align="center"> 保留、<img> 在 div 内、8 个徽章仍在、License 段落为普通引用块
```

## 58. 控制台用上同一个 Logo：/favicon.ico + apple-touch-icon（v0.1.2 之后，未发版）

**需求**：§57 已经把 DeepAI Code 桌面端的图标放进 `docs/assets/` 当项目 Logo，
控制台也应该用它（标签页 / 书签 / iOS 主屏），而不是继续让浏览器去猜默认路径、
每开一次页面打一发 404。

### 58.1 做了什么

| 位置 | 改动 |
| --- | --- |
| `internal/server/web/favicon.ico` | `docs/assets/logo.ico` 的副本（26KB，16/24/32/48/64/128/256）——`go:embed` 只能读包内文件，所以必须有一份 |
| `internal/server/web/apple-touch-icon.png` | 同源图缩到 180×180（8KB）；iOS 主屏图标只认 PNG，ICO 会被忽略 |
| `web.go` | `go:embed` 加两条；`consoleAssetType` 补 `.ico → image/x-icon`、`.png → image/png` |
| `web.go` `handleConsoleAsset` | 白名单加 `favicon.ico` / `apple-touch-icon.png`（仍是「允许的名字」列表，不拼路径） |
| `server.go` | 注册 `/favicon.ico`、`/apple-touch-icon.png` 两条路由 |
| `index.html` / `login.html` | `<link rel="icon" href="/favicon.ico" sizes="any">` + PNG 版 + `apple-touch-icon` |
| `observability.go` | 两个图标加进 `isStaticAsset`：与 `/style.css`、`/js/*` 同等待遇，不写访问日志 |

复用现有 `serveConsoleAsset`，所以图标自动获得与其它静态资源一致的响应头：
`ETag` + `Cache-Control: no-cache`（可 304）、`X-Content-Type-Options: nosniff`、
`Referrer-Policy: no-referrer`、同一条 CSP（`img-src 'self' data:` 已覆盖）。

### 58.2 为什么 ICO 和 PNG 都要

- **favicon.ico**：浏览器直接请求 `/favicon.ico` 这个固定路径；多尺寸 ICO 让
  16px 的标签页与 256px 的书签/任务栏都清晰；
- **apple-touch-icon.png**：iOS Safari 不认 ICO 作主屏图标，必须 PNG（180×180 是
  iOS 推荐尺寸）。

### 58.3 回归防线（`console_favicon_test.go`）

| 断言 | 守住什么 |
| --- | --- |
| `TestConsoleFaviconServed` | 200 + 正确 Content-Type + **ISO 魔数**（`00 00 01 00` / PNG 签名）+ ETag + 304 + nosniff——防止「路径通了但内容是空文件」 |
| `TestConsolePagesReferenceFavicon` | 两个页面都真的写了 `<link rel="icon">`（只 embed 不引用 = 浏览器继续猜默认路径） |
| `TestConsoleFaviconMatchesDocsAsset` | `web/favicon.ico` 与 `docs/assets/logo.ico` **按字节比对**：换 Logo 时忘了同步，会出现「README 是新图、标签页还是旧图」 |
| `TestStaticAssetsSkipAccessLog` | 图标不进访问日志（否则每条控制台访问多两行噪声、`/metrics` 的 2xx 也会虚高） |

### 58.4 验证

本地起了一份临时实例（`-port 10099 -no-import`）实测：

```text
/favicon.ico        -> 200 image/x-icon 26735B   魔数 00 00 01 00
/apple-touch-icon.png -> 200 image/png 8204B
/                   -> 200 text/html，<head> 里三条 <link rel="…icon…">
带 If-None-Match     -> 304（ETag "ebe78f92c0121ac8…"）
响应头              -> nosniff + no-referrer + 同一条 CSP
```

测试：`go test ./...` 全绿（556 用例 = 424 顶层 + 132 子用例）、冒烟 21 条不变。

## 59. 客户端更新到 0.3.36：车道 4 → 5，其余协议面未变（v0.1.3）

**触发**：2026-11-13 例行扫描发现官方更新源 `latest.yml` 已发 **0.3.36**
（2026-11-13T05:42Z，releaseNotes 主要是「断线/中断回复后的聊天恢复、登录可靠性、
更新检查卡住、终端标签页与分屏浏览器修复」），本机还停在 0.3.35。

**客户端更新**（0.3.35 → 0.3.36）：

- `latest.yml` 的 sha512 与下载包逐字节一致（`cnqeCSWvK3…`，483 MB）；
  官方 CDN 单连接只有 ~40–60 KB/s，改用 16 路 Range 分段并发下载再按序拼接，
  校验通过后 `DeepAI-Code-0.3.36-x64.exe /S` 静默安装，注册表 `DisplayVersion=0.3.36`。
- 下载脚本与安装包放在临时目录（`/f/tmp/dl`），不入库。

**白盒比对 0.3.35 vs 0.3.36**（`server.asar:/apps/server/dist/binCli-*.mjs`，
14.3 MB → 14.8 MB；按 `//#region` 切段后逐段 `SequenceMatcher`）：

| 面 | 结论 |
| --- | --- |
| `DEEPAI_LANE_HEADERS` | **唯一变更**：`X-DeepAI-Code-Theos` `"4"` → **`"5"`**；`X-DeepAI-Code-Instance` 仍是 `randomBytes(16).hex`（每进程一次） |
| `-Machine` / `-Check-In` / `-Beacon` | 头名与拼装逻辑未变；`sha256(小写原始 UUID)` 指纹未变 |
| 端点集合 | 推理与元数据全部照旧；**新增托管主机控制面** `/deepai_code/connect/{enroll,poll,devices,rooms,grant}/`（`X-DeepAI-Protocol: 1` + `X-DeepAI-Device/-Time/-Nonce/-Signature` 设备签名头），与推理无关，网关不实现 |
| `/models` | 请求改为带 `account.apiKey`；`decodeDeepAIModels` 校验规则一字未变（仍过滤 `gpt-oss-120b`、仍把 `deepseek-v4.1-flash` 名字改写为 `… 1017`） |
| 聊天请求体 | 字段集合未变：`store` / `max_completion_tokens` / `tools` / `tool_choice` / `parallel_tool_calls` / `reasoning_effort` / `prompt_cache_key` 出现次数两版一致 |
| 签到 | nonce 回传与 `seconds/2` 续签逻辑未变；新增「聊天前 `ensureCheckedIn`」（`apiForOwner` 对 `/chat/completions` 加闸门）——网关的 `EnsureCheckIn` 早有同义逻辑 |
| pi 运行时 | 仍 **1.3.0**；MCP toolkit 列表仍 25 个；`deepai_code__*` 工具 id 未变 |
| 登录 | `desktop_auth/exchange` 加重试与证书错误文案（`UNABLE_TO_VERIFY_LEAF_SIGNATURE` 等），不在协议面 |

**线上实测（2026-11-13，真实账号，直连）**：

```text
/models lane 1..5  -> 200；lane 6/7 -> 426
/theos  lane 4/5   -> 200，lane_version=5，check_in:{nonce,seconds:600}
chat    lane 4/5   -> 200（同一请求体，UA=node/curl/Chrome 三种都一样）
```

响应形状已再次换形（同一账号、同一请求体，只换 UA，3 次）：

| 字段 | 2026-11-13 实测（三种 UA 相同） |
| --- | --- |
| `id` | `gen-<32 hex>`（如 `gen-639e7bf2dd35…`） |
| `model` | 回显请求 slug：`zai/glm-5.3-flash`（注意前缀从 `z-ai/` 变成 `zai/`） |
| `provider` / `service_tier` / `native_finish_reason` / `cost_details` / `market_cost` | **全部不出现** |
| `system_fingerprint` | 恒给 `fp_…` |
| `reasoning_details[0].format` | 文本回复 `stealth-v1`；强制工具调用 `unknown` |
| SSE | 形状未变：`delta.reasoning_details`（`gwst1.…` 加密串）+ 末帧 usage + `[DONE]` |
| 工具调用 | 仍标准 OpenAI：`tool_calls[].function.arguments` + `finish_reason=tool_calls` |

→ **「UA 分流」与整套「provider/gen_ 前缀判替身」判据作废**（`docs/recon.md` §3.1
已按当天实测重写，旧表保留为历史）。另新增一个错误码：余额为负时打付费模型回
`403 theos_exhausted`（body 带 `refresh_at`），已记入 §4 错误表。

**代码改动**：

| 文件 | 改动 |
| --- | --- |
| `internal/deepai/types.go` | `LaneVersion` `"4"` → `"5"`；`AppVersion` `0.3.35` → `0.3.36`；新增新 400 文案常量 `CodeNotAcceptedMsg`；注释按 0.3.36 复扫重写 |
| `internal/deepai/client.go` | `LaneCandidates` 改为 `5` 优先、`4` 兜底（上游抬车道时仍可自动跟随）；`BodyRejected` 同时匹配新旧两种文案 |
| `internal/server/lane.go` | 新增 `newerLane`：持久化的旧车道值不再压住编译期新车道；`CurrentLane` 走它 |
| `internal/server/server.go` | 启动时用 `newerLane(settings.Lane)` 初始化客户端车道 |
| `internal/deepai/client_test.go`、`internal/server/lane_test.go` | 车道断言 4 → 5；探测用「下一档车道 6」做夹具；新增 3 个测试（旧值升级、保留更新值、非数字兜底） |

**顺带发现的第二个兼容点：请求体形状的 400 文案变了**。同一账号、`lane=5`、
同一请求体（无 system）做 4×2 矩阵后确认：

| UA | 机器指纹 | 缺 system | 带 system |
| --- | --- | --- | --- |
| `node` | 本机真实指纹（桌面端用过的） | **400 `This request cannot be accepted.`** | 200 |
| `node` | 随机新指纹 | 200 | 200 |
| `curl/8.x` | 本机真实指纹 | 200 | 200 |

旧实现只认 `This request is not one DeepAI Code sends.`，遇到新文案不会触发
`ChatBodyFallback`（补 system + 收敛字段），400 会直接透传给调用方。
`BodyRejected` 已改成两种文案都匹配，并补了 `client_misc_test.go` 与
`server/chat_test.go` 两条回归（后者跑完整兜底重试链路）。

**这条不是边角问题**：网关默认部署在桌面端同一台机器上，`X-DeepAI-Code-Machine`
就是这台机器的真实指纹，正好落在新文案的强校验分支。本地起临时实例
（`-port 10097`）实测：不带 system 的普通客户端请求第一次就是
`400 This request cannot be accepted.`，日志打出
`[upstream] 请求体被拒，按桌面端形状重试`，补 system 后 200；流式 + 强制工具调用
同样 200（`tool_calls` 分片正常）。旧实现会把这个 400 原样回给调用方 ——
也就是说，若不改这一处，升级上游后大部分 OpenAI SDK 调用会直接失败。

**两处刻意的边界（已定稿并写进文档 / 测试）**：

| 面 | 决定 | 落点 |
| --- | --- | --- |
| `/deepai_code/connect/*`（0.3.36 托管主机控制面） | **不实现**：Ed25519 + X25519 设备身份 + 受管主机生命周期 + TLS 中继，服务的是桌面端「远程主机」功能，与推理无关 | `docs/recon.md` §2.1（完整协议：proof message 拼装、enroll 响应校验、ControlError 语义）；`internal/deepai/types.go` 包注释 |
| `GET /deepai_code/models` | **保持免凭据**：目录不随账号变化（带/不带 `Api-Key` 实测同一份 21 个模型），且它是代理预热与车道探测的探活路径 | `deepai.Client.FetchModels` 注释 + 新契约测试 `TestModelsAndLaneProbeCarryNoCredentials`（/models 与车道探测不得带 `Api-Key` / `-Check-In` / `-Beacon`） |

**验证**：`gofmt` / `go vet ./...` 无输出；`sh scripts/lint.sh` 全绿（含前端语法与 21 条冒烟）；
`go test ./...` 全绿（新增 3 个 lane 用例 + 2 个 400 文案回归 + 1 个免凭据契约用例，共 562 个用例 = 430 顶层 + 132 子用例）；
本地临时实例实测：启动即自动探测到 `车道版本: 5`、目录 `21 个模型`，
最小 body 与流式工具调用都经「补 system 重试」后 200。

**发版（v0.1.3）**：`git tag v0.1.3` + `sh scripts/release.sh v0.1.3 --publish`。
上传时发现 `release.sh` 传的是 `dist/*`，而 `dist/` 里还残留 v0.1.2 的五个二进制，
于是 v0.1.3 的 Release 一度带着上一版资产。已删掉旧资产、按 v0.1.3 重新生成
`checksums.txt`，并改脚本：构建前先清掉 `dist/deepaicode2api_*`（只清本项目产物，
不动 `dist/` 里其它文件），避免下次重演。

## 60. 线上运行数据落地：首字节预算、签到节奏、扩展指标、形状预置、错误策略表（v0.1.4）

**触发**：v0.1.3（0.3.36 车道 5）上线后跑了 82 分钟，容器日志给出四组可用数据：

```text
/health        16/16 账号就绪，0 blocked / 0 degraded，21 个模型
1500 请求      1492×200（99.5%），2×502（/v1/responses，125.7s / 131.1s）
签到           292 次「签到阻塞了推理请求」，均值 4.8s，53 次顶到 10s 超时
形状兜底       99 次「请求体被拒，按桌面端形状重试」
```

每一条都对应一个确定的设计问题；本轮把它们连同前端体验一起落地。

### 60.1 P0-1 非流式长响应被 120s 空闲超时误杀

**根因**：`holdResponseBody` 对所有响应体都套 `idleTimeoutBody`，计时器在 wrap 时
立即启动。流式请求用它防「发完首帧挂住」是对的；非流式请求在首字节到达前本来
就可能想很久（`request_timeout` 默认 600s），于是 120s 一到就被主动关闭，读成
`errUpstreamIdle` → 502。线上两次 502 的 125.7s / 131.1s 正好是 120s + 尾部开销。

**改法**：

| 文件 | 改动 |
| --- | --- |
| `internal/server/idle.go` | `newIdleTimeoutBody(rc, idle, first)`：首字节预算与帧间预算分开，拿到首字节后切回 idle；新增 `upstreamFirstByteTimeout = 300s` |
| `internal/server/upstream.go` | `openModel(..., stream bool)` + `holdResponseBody(body, acct, stream)`：流式 120s / 非流式首字节 300s |
| 各 handler | 按真实 `stream` 标志传参（chat / responses / anthropic / callJSON） |
| `idle_test.go` | 4 条：慢首字节放行、帧间静默判死、首字节超预算判死、流式/非流式预算不同 |

### 60.2 P0-2 签到节奏退化成 30s 一次

**根因**：`EnsureCheckIn` 用「最新 nonce != 已回传 nonce」判断是否要补签。上游每次
`/theos` 都下发**新** nonce，于是每次回传完成后条件又成立，桌面端的 `seconds/2`
（默认 300s）节奏被完全绕过，实际由 `checkInMinInterval`（30s）兜底 —— 线上
平均 17 秒一次「签到阻塞」正是这个节奏。

**改法**：

- `checkInState` 增加 `ackedAt`（回传完成时刻），`markAcked` 记录它；
  `EnsureCheckIn` 改为「`ackedAt` 距今 < seconds/2 就跳过」；
- `EnsureCheckIn` 返回 `CheckInOutcome{Attempted, Waited, TimedOut, Err}`，
  调用方据此记指标 / 告警（不再用 `time.Since` 裹一层）；
- 新增 `Client.CheckInBudget` + `SetCheckInBudget`，设置项 `checkin_block_ms`
  （默认 10000 = 行为不变；建议线上先观察，再按需下调到 2000）；
- `applyRuntimeSettings` 在启动与设置保存后同步 `s.Up` 与所有代理客户端；
- 测试：半衰期节奏（模拟时间）、预算超时、负数归零、既有签到测试全部保留。

### 60.3 P0-3 扩展指标：能回答「哪里慢 / 为什么慢」

`/metrics` 原来只有全局状态码计数与耗时 sum/count；上面两个 P0 都是靠翻 WARN
日志才发现的。新增（`internal/server/metrics.go`，零依赖定桶直方图）：

| 指标 | 类型 | 用途 |
| --- | --- | --- |
| `gateway_request_duration_seconds{endpoint}` | histogram | 按 chat / responses / messages / other 看延迟 |
| `gateway_checkin_seconds` + `gateway_checkin_total{result}` | histogram / counter | 签到耗时、慢阻塞、超预算次数 |
| `gateway_admission_wait_seconds` | histogram | 账号全忙排队等待 |
| `gateway_upstream_errors_total{path,code,status}` | counter | 上游错误码分布（Top 8 进概览） |
| `gateway_fallback_total{reason="body_shape"}` | counter | 形状兜底次数 |

`/admin/api/overview` 同时下发 `latency`（p50/p95/p99 + 按端点）、`checkin`、
`upstream_errors`、`fallback_total`，控制台概览页新增「运行健康」卡。

> 注意：`/admin/*` 只记状态码与总耗时，不进分端点直方图 —— 否则 overview 的响应体
> 会因「上一次 overview 的耗时」而每次变化，ETag 永远命中不了（`TestOverviewETag`
> 就是这么暴露的）。

### 60.4 P1-4 形状预置：省掉注定失败的 400

线上 99 次兜底重试 = 99 次多余上游调用。新增：

- `deepai.EnsureSystemMessage`：**只**在缺 system / developer 时补默认提示词，
  不裁剪其它字段（与 `ChatBodyFallback` 的全量收敛区分）；
- `internal/server/shape.go`：按 API Key 的 sha256 前缀记忆「需要桌面端形状」
  10 分钟（上限 1024 条，过期清理）；
- `openModel` 在首次发送前按需预置（仅 `preset_desktop_shape` 开启时），
  被 400 拒绝时写入记忆；命中后第二次请求只打一次上游；
- 设置项 `preset_desktop_shape`（默认关：这是采样语义变更，要显式选择）；
- 测试：TTL/上限、预置后少一次调用、开关默认关闭。

### 60.5 P1-5 错误策略表 + 当日额度用完

- 新增 `internal/server/upstream_policy.go`：`classifyUpstreamError` 把
  `(status, code)` 映射成 `actRetryOther / actReturn / actBlockAndRetry /
  actBlockAndReturn / actProbeLane / actWaitCapacity / actQuotaExhausted /
  actShapeFallback`，`openModel` 只负责执行动作；表驱动测试覆盖 11 种输入。
- `deepai` 新增 `theos_exhausted` 识别与 `QuotaResetAt`（解析 `refresh_at`，
  失败回落 6h）；
- `Account.QuotaUntil` + `AccountReady` + `pool` 调度过滤：额度用完的账号在恢复
  时间前不参与轮询（否则每个请求都白撞 403），到点自动恢复；推理成功或探测到
  余额恢复时清零。

### 60.6 前端 P1-P3

| 项 | 落点 |
| --- | --- |
| 原生对话框替代 `confirm/prompt` | 新增 `js/dialog.js`（`<dialog>` + 焦点管理 + ESC + 危险色），accounts / events 共 10 处调用改为 Promise 风格；新增样式与词条 |
| 日志「实时」开关 | 日志页新增按钮（`aria-pressed`），5s 轮询但只在**标签页可见且停在日志页**时取数 |
| GET 一次重试 | `api.js`：网络错误 / 5xx 退避 300ms 重试一次（POST 不重试，避免重复写） |
| 运行健康卡 | 概览页新增「运行健康」：延迟 P50/P95、签到 P95、形状兜底、上游错误 Top |
| 键盘与无障碍 | 行内菜单 ↑↓/Home/End/Esc、`role=menu/menuitem`、`aria-expanded`；toast 原本已带 `aria-live` |
| i18n 拆分 | 字典拆到 `js/i18n/{dict-shell,dict-pages}.js`，运行时在 `core.js`，`i18n.js` 保留薄转出；覆盖率/重复键/死词条三条棘轮改为扫描多字典块 |
| 设置页 | 新增「签到预算」「预置桌面端形状」两项及回填 |

### 60.7 验证

```text
gofmt / go vet           无输出
sh scripts/lint.sh       前端语法 + 21 条冒烟 + 全部 Go 测试通过
go test ./...            ok（594 用例 = 450 顶层 + 144 子用例）
```

新增测试：idle 4 条、签到节奏/预算 3 条、指标 4 条、形状预置 3 条、策略表 2 条、
`theos_exhausted` 2 条、pool 额度过滤 1 条、`EnsureSystemMessage` 1 条，另同步
修了 ETag 与 i18n 字典解析的契约测试。

### 60.8 上线建议

1. 先只升代码（`checkin_block_ms=0`、`preset_desktop_shape=false`）：应看到
   签到阻塞次数下降约 10×、非流式 502 归零；
2. 观察 24h 的 `gateway_checkin_*` 与 `gateway_request_duration_seconds`，
   再把签到预算调到 2000ms；
3. 打开「预置桌面端形状」前先看 `gateway_fallback_total` 的增长曲线，
   确认调用方确实缺 system（否则预置不会触发，只是多一层判断）。

---
