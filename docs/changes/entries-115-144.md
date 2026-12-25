# 改造记录 · 条目 115–144

> [docs/changes.md](../changes.md) 的分卷之一（条目编号连续，跨卷引用按 `条目 N` 定位）。
> 全部条目的索引与「版本 → 条目」对照表在 [索引](../changes.md)。

---

## 115. 2026-12-04 文档与治理债：README 拆分、覆盖率补包、changes 分卷、控制台布局（v0.2.0）

**背景**：一次针对「架构 / 分层 / 文档规范」的深度扫描。结论是架构与分层不用再动
（`internal/server` 仍有 2,595 行控制面，但再拆一次要动 9,364 行同包白盒测试，收益边际化），
真正的债在文档与治理门禁上。

**改动**：

1. **README 拆分**（994 → 227 行，英文 1,084 → 228 行）。正文只留「概览 + 快速开始 +
   接口摘要 + 架构与目录 + 文档地图 + License」，其余整节平移成独立文档：
   `docs/protocol.md`（原 §一）、`docs/models.md`（§二）、`docs/api.md`（§三）、
   `docs/config.md`（§五）、`docs/pool.md`（§六）、`docs/console.md`（§七）、
   `docs/deploy.md`（§九 + §九·五）、`docs/limitations.md`（§十）。
   平移时**章节编号保持原样**，跨文件引用改写成 `docs/pool.md` §6.4 这类形式，
   所以仓库里既有的 `§6.4` / `§10.1` 一类引用仍然命中。英文版只保留总览与快速开始
   （深度文档仅中文），双份手写翻译的同步成本从 1,000 行降到 200 行。
2. **`docs/changes.md` 分卷**（7,682 行 / 492 KB → 190 行索引 + 5 个分卷）。
   索引保留「版本 → 条目」对照表与倒序清单，正文按编号落到
   `docs/changes/entries-XXX-YYY.md`；跨仓的 `docs/changes.md §N` 引用由脚本批量改指到具体卷。
3. **覆盖率门禁补包**：此前只盖 12 个包，`model` / `observe` / `sse` / `machine` /
   `credimport` 等 10 个包没有下限（重构静默掉覆盖率时 `go test ./...` 依旧全绿）。
   现在 `internal/...` 下 22 个包全部有阈值，并新增「漏设即失败」断言：任何跑出覆盖率
   却没登记的包都会让 CI 红。
4. **包文档补齐**：22 个 internal 包中只有 `deepai` / `gateway` 缺 package 注释（其余 20 个
   早已有），补上后 `go doc` 全部有话说；顺手把 `deepai/pkce.go` 里误写成
   `// Package-level note` 的文件级注释改名，避免被误认成包文档。
5. **控制台布局**：`.content` 补 `margin:0 auto`（此前只有 `max-width:1360px`，宽屏下内容
   贴左边距）；侧边栏收起时 `.brand-mark`（项目 Logo）与品牌文字一起隐藏，顶部只留折叠箭头，
   移动端抽屉里再复原。
6. **去重**：`internal/server/admin.go` 的 `mask()` 与 `deepai.MaskSecret()` 是逐字相同的两份
   实现（8 处调用），改成一行委托。

**验证**：`go test ./...` 全绿（695 个顶层用例 / 22.4k 行测试）；`scripts/lint.sh --no-test`
（gofmt / vet / 反向依赖门禁 / 全部前端 ES module 语法 + 冒烟）通过；
`scripts/coverage-gate.sh` 22/22 通过；README 与 docs 相对链接由一次性脚本校验无断链。

## 116. 2026-12-04 出口冷却自锁：2 小时零成功请求的根因与修复（v0.2.1）

**现象**（v0.2.0 部署后 4 小时）：`/healthz` 一切正常（12/12 ready、lane 8），但数据面自
17:18 起没有一次成功推理；日志里 85×200 / 92×499 / 9×502，最后 2 小时只有 499
（每 ~5 分钟 3 并发、延迟稳定 29.6–30.2 s、`output_len=0`）。

**三层证据**：

1. **签到全程超时**：`/admin/api/overview` → `attempts 82 / blocked 82 / timeouts 79 /
   p50=p95=30s`；请求日志 16 条 `签到阻塞了推理请求 ms=10000 timed_out=true`。
   每个推理请求先白等 10 s 签到预算，再卡上游，客户端 30 s 放弃 → 499。
2. **上游 dial 落在污染 IP 上**：12 个账号 `last_err` 全是
   `dial tcp 23.234.30.5x / 31.13.94.x / 66.220.146.x / 108.160.165.x / 185.60.216.x:443:
   connect: connection timed out`；本机 `getent hosts api.deepai.org` 也返回这些地址
   （每次不同），`1.1.1.1` 给的又是另一个 —— 受限网络里的 DNS 污染。
3. **出口本身是好的**：拿账号绑定的**同一个出口** + 账号 Key 直发一次
   `chat/completions` → **HTTP 200 / 7.1 s（SSE）**；mihomo 的 3 条 socks5h 出口也能
   打到上游（426 = 车道不对，链路通）。

**根因：冷却参与了「走不走专属出口」的决策，形成自锁**。

```go
// 修复前 request.go:265
if !s.proxyUsable(acct) || s.proxyCooling(acct) { return s.Up }  // → 全局出口 = 直连
// 直连失败后 upstream.go 仍把失败记到同一个出口 key 上 → 冷却续到上限 10 min
```

出口抖动一次 → 进冷却 → 退直连 → 直连必撞污染 IP 超时 → 失败又把冷却续期 →
出口永远用不上。而出口预检（每 10 分钟一次、全部成功，日志 11 条「出口代理可用」）
只写探测缓存，**不清冷却台账**，所以自愈不了。

**修复（3 处，v0.2.1）**：

- `useAccountExit` 只按「预检是否通过」决定走不走专属出口；**冷却台账退回它原本的用途**
  ——只影响 `PickAvoiding` 的调度排序，不改写路径选择；
- `recordProbeResult`：预检成功顺手 `proxyHealth.Report(key, true)` 清冷却
  （冷却中不发真实请求，不在这里清就永远清不掉）；
- `clientFor` 改调 `useAccountExit`，注释写明事故与取舍。

**验证**：新增 `TestProvenExitBeatsCooldown` 锁住三条断言（预检通过后冷却中仍走专属出口 /
预检成功清冷却 / 预检失败只更新缓存不进冷却）；`TestWAF403CoolsExitWithoutBlankingAccount`
等既有出口用例行为不变；`go test ./...` + `-race` + 覆盖率门禁（22 包）全绿。

**线上恢复**：`systemctl restart` 清空进程内冷却/探测台账 → 20 s 内预检通过 →
现场 chat 200（`finish=stop`，内容正常返回）→ 部署 v0.2.1 后固定修复。

**教训**：「降级到另一条链路」必须同时满足「另一条链路真的可能更好」。在 DNS 被污染的
网络里，直连不是降级，是必挂；把 A 链路的失败记到 B 链路的账上，会让降级变成永久。

## 117. 2026-12-04 部署与清理合并成一条命令（`scripts/deploy-vm.sh`）+ 一次真实的清理事故（v0.2.1 之后，无版本号变更）

**背景**：liziai 是「root + systemd + 单二进制」，既不走 docker compose 也不走工作站换镜像。
两次人工上线（v0.2.0 / v0.2.1）都是手敲 `scp → sha256 → install → restart`，两次都漏了
同一件事：旧回滚副本与本地 `dist/` 残留没人清；GHCR 的 tag 也要另开一段手工命令。
「清理」依赖记性，就等于没有。

**改动**：

1. **`scripts/deploy-vm.sh`**：把六件事绑成一条命令 —— scp → sha256 双侧核对 →
   备份旧版（`<bin>.rollback-<版本>`）→ install → restart → `/healthz` **版本号**
   门禁（失败打印日志并自动回滚）→ 清理（线上回滚副本只留 `KEEP_ROLLBACK`=1 份、
   本地 `dist/` 只留本次产物与最近两份 notes、GHCR 只留当前 + 上一版）。
   支持 `-n` 干跑、`--build` 先构建、`--prune-registry` 单独清镜像。
2. **健康门禁看版本而不是状态码**：旧进程还在、或二进制没换成功时 `/healthz` 也回 200，
   只看 200 等于没门禁。
3. **`scripts/release.sh`** 结尾补 notes 清理（只留最近两份），与 dist 二进制清理对齐。
4. **`docs/deploy.md`** 新增「方式三：VM（systemd）部署 + 清理」，把保留策略写成脚本调用。

**一次真实事故（同轮，已修复）**：`--prune-registry` 第一版里 `keep` 是**多行**的 id 列表，
却用 `case " $keep " in *" $id "*)` 做匹配 —— 行边界是换行不是空格，于是两个「保留版本」
也被判成待删，GHCR 上的 `v0.2.0` / `v0.2.1` / `latest` 三个 tag 被删光（只剩 4 个无标签
平台清单）。修复：`keep` 压成单行；加两道闸 —— 带 tag 版本少于 3 个直接跳过、
`keep` 为空一律不删。恢复：按 tag 重跑 `image.yml`（`gh workflow run image.yml -f ref=vX.Y.Z`）
重建镜像，先 v0.2.0 再 v0.2.1，让 `latest` 落回当前版。教训：**删除类逻辑的第一版必须先干跑**，
且「保留集合」的空值必须当作硬错误而不是「没有要保留的」。

## 118. 2026-12-05 客户端 0.3.57 例行同步：协议面零变更，只跟 `AppVersion` + 模型目录 31 条（v0.2.2）

**触发**：例行扫描。官方更新源 `latest.yml` 从 **0.3.56** 变为 **0.3.57**
（`releaseDate` 2026-12-04T21:51:55Z；x64 604,299,520 B / sha512 `iiKOoRVk…`、
arm64 582,719,568 B / sha512 `E5uKEwmK…`），本机桌面端仍是 0.3.56。

**核实（白盒）**：下载包 sha512 与 `latest.yml` 逐字节一致；`app.asar` 的 `package.json`
版本 0.3.57（`t3codeCommitHash: d102cc93bf4d`）。解 NSIS 的 `$PLUGINSDIR/app-64.7z` 后，
`server.asar` → `apps/server/dist/binCli-WqHUqYio.mjs`（**12,162,751 B，与 0.3.56 的
`binCli-Dsgaa8Vz.mjs` 同尺寸**）：全文件 diff 只有 5 处 —— Sentry `debugId`、
三个 import chunk 改名、`sourceMappingURL`。也就是说 `src/deepai/*`（车道头、签到、
`laneProof`、`machineId`、`openai-completions` 请求体构造）**逐字节未变**。

| 复核项 | 0.3.56 | 0.3.57 |
| --- | --- | --- |
| `app.asar` | 36,137,633 B / 2,386 条目 | 36,138,139 B / 2,386 条目（只改 `dist-electron/main.cjs` +255 B、`snapShot-*.cjs`） |
| `server.asar` | 270,813,420 B / 26,712 条目 | 299,240,637 B / 29,150 条目（新增 `@anthropic-ai/claude-agent-sdk-win32-x64` 等编排运行时，不进推理链路） |
| `X-DeepAI-Code-*` / `/deepai_code/*` 字面量 | 6 个头 | 逐条相同 |
| `DEEPAI_LANE_HEADERS` | 车道 8 | 车道 8，逐字节相同 |
| 原生 helper `t3-resource-monitor.exe` | sha256 `2c30b735…` | `6c3ec81a…`（`--attest` 一问一答形态未变，调用参数在 `binCli` 里未改） |

**线上实测（住宅出口 + 真号）**：`/deepai_code/models` 200、`/deepai_code/theos` 200
（`lane_version: 8`，`check_in.nonce` 照常下发，字段集合仍 `balance / check_in / enabled /
granted / lane_version / packages / purchased / refresh_at`）；车道 **9 仍 426**
（`lane_version_unsupported`）。→ 协议面零变更，只把 `deepai.AppVersion` 跟到 0.3.57。

**模型目录漂移**（`/models` 2026-12-05 实测，**31 条 / 11 免费 / 20 付费**，上一轮记的是 28）：
新增免费 `inkling-2-mini`（320k / 131k，text+image）、付费 `minimax-m4`（3 Theos）与
`step-5`（3 Theos / 64k 输出）；其余 28 条逐字段不变，`default` 仍 `glm-5.3-flash`。

**改动**：`internal/model/types.go`（`AppVersion` 0.3.56 → 0.3.57 + 注释）；
`docs/protocol.md`（版本链 + PKCE 范围）、`docs/recon.md`（新增 0.3.57 复核块）、
`docs/models.md`（31 条 + 3 行）、`docs/limitations.md` / `docs/config.md` / `docs/deploy.md`
（版本字面量）、`README.md` / `README.en.md`（模型数 + 客户端声明版本链）。

**本机升级 + 清理**：官方安装包 `/S` 静默安装 0.3.56 → **0.3.57**，装完
`app.asar` / `server.asar` / `t3-resource-monitor.exe` 与安装包解出的文件 **sha256 逐字节一致**
（`app.asar` `e74e102d…`、`server.asar` `ca6a22e1…`、helper `6c3ec81a…`）。随后删除安装包、
NSIS 解包目录与 asar 解包副本；`deepai-code-desktop-updater` 缓存与 `Downloads` 里均无旧安装包
（上一轮已清），旧版本没有独立目录（Electron 原地覆盖）。

**验证**：`go test ./...` + `scripts/lint.sh`（`gofmt` / `go vet` / 覆盖率红线）。
**教训**：同尺寸的 `binCli` 不能当成「没变」——必须做内容 diff；反过来，`server.asar` 涨
28 MB 也不等于协议变了，先看增长落在哪个依赖上，再决定要不要读协议代码。

## 119. 2026-12-06 出口抖动根治（预检续检空窗 + `not_available` 出口级冷却 + 代理池收敛）与 `deploy-vm.sh` GHCR 截断修复（v0.2.3）

**触发**：2026-12-06 例行巡检发现两项隐藏风险：
1. `scripts/deploy-vm.sh --prune-registry -n` 干跑显示 `cut` 取的是最老保留版（`v0.2.1` index `13:32:15Z`），
   因 Buildx 先推 4 个平台子清单再推 index（早 1–3 秒），`< "$cut"` 会把 `v0.2.1` 自己的 4 个平台子清单一起删掉；
   同时 `prune_registry` 内 3 处 `${var//a/b}` 属于 bashism，在 Debian/Ubuntu 的 `dash` `/bin/sh` 下会直接报错。
2. 线上 `liziai` 日志每 10 分钟成批出现 `签到预热未完成 … dial tcp 128.x/202.x/108.x:443: connection timed out`
   （直连撞 DNS 污染），且部分账号 `last_err` 反复记录 `401 not_available`（UR 共享出口 IP 漂移）。

**根因与修复**：

1. **`scripts/deploy-vm.sh`**：`cut` 改取「最新待删带 tag 版本」的 `updated_at`（`head -n $((count - 2)) | tail -n 1`），
   无标签清单用 `<= "$cut"` 清理并增加非空保护；`${keep// /}` 与 `${names//|/,}` 改为 POSIX `tr`。
   实操清理 `v0.2.0` 后，GHCR 保留 10 个版本，通过 OCI Registry API 逐一确认 `v0.2.2` / `v0.2.1` / `latest`
   各自 4/4 子清单均 200，`v0.2.0` 已 404。
2. **`internal/server/proxyhealth.go`**：`exitProber.check()` 原先在 10 分钟 `proxyProbeTTL` 过期时直接返回
   `usable=false` 并起异步探测（5–14s），导致健康出口每 10 分钟瞬断 5–14s、把流量甩回无全局代理的直连撞 DNS 污染。
   改为 **stale-while-revalidate**：曾验证通过的出口在后台续检期间继续放行，仅当续检明确失败后才撤销；
   并给 `probeExit` 的临时 `&http.Transport{}` 补上 `defer tr.CloseIdleConnections()`，消除每 10 分钟遗留的空闲连接池。
3. **`internal/model/errors.go` + `internal/server/upstream.go`**：新增 `HTTPError.NotAvailable()`
   并在 `AuthFailed()` 中排除 `CodeNotAvailable`（出口 IP 判 VPN 不是账号 Key 失效）；`openModel` 将
   `looksLikeHTML(payload) || httpErr.NotAvailable()` 统一作为出口级拒绝处理——冷却对应出口、摘掉会话粘性、
   不惩罚无辜账号，直接换其他出口重试；顺手清理 `request.go` / `upstream.go` 中遗留的旧注释与损坏 UTF-8 字节。
4. **`liziai` 代理池收敛**：实测原 5 条中 `edge-3:7125` 已漂移为 `401 not_available`、`edge-1:7167` 为非粘性轮换、
   `edge-1:7173` 在复验中翻成 `401 not_available`；通过 URnetwork API 补筛并收敛为 3 条实测粘性 200 出口
   （`edge-1:7119` SA unique、`edge-4:7143` TR residential、`edge-3:7137` CL `152.231.78.133`），
   12 号均分 4 号/出口，`checkin 12/12`、`ready 12 / degraded 0 / quota_fresh 12`。

**验证**：新增 `TestExitProberStaleWhileRevalidate`、`TestNotAvailableCoolsExitWithoutBlankingAccount` 及
`TestHTTPErrorAuthFailed` 的 `not_available` 用例；`scripts/lint.sh` + `scripts/coverage-gate.sh`（22/22）+
`go test -race ./...` 全绿。

## 120. 2026-12-06 代码审计 P1 四项收口（v0.2.4）

**背景**：2026-12-06 对全仓架构、分层、耦合与并发卫生扫描后，收掉 4 项最小高收益 P1 改动（不动架构边界与白盒测试布局）。

**改动**：

1. **出口客户端缓存回收**（`internal/server/request.go`、`lifecycle.go`、`admin_actions.go`）：`proxyClientCache` 新增 `prune(active)`，在 `adminAssignProxy` / `adminClearProxy` / `adminRemove` 落盘后剔除不再被任何账号引用的代理客户端并调用 `CloseIdleConnections()`；`clientFor` 与 `pruneProxyClients` 统一用 `proxyKey` / `strings.TrimSpace` 归一，消除换池后的连接池滞留。
2. **收敛 `applyLane` 为单一拉取真源**（`internal/server/lane.go`、`request.go`）：移除 `applyLane` 里多余的 `s.Up.SetLane` 与 `proxyClientCache.setLane` 推送路径，直连与各出口代理客户端均由 `Runtime`（`s.runtimeConfig`）统一拉取当前车道。
3. **`checkInStore` 值嵌入消除零值竞态**（`internal/deepai/client.go`、`checkin.go`）：`Client.checkIns` 由指针改为值嵌入并在 `state()` 加锁懒初始化 map，去掉无锁的 `if c.checkIns == nil` 分支，零值 `&deepai.Client{}` 并发调用同样 `-race` 无竞态。
4. **后台签到预热感知出口拒绝**（`internal/server/warmcheckin.go`）：`WarmCheckIns` 收到 `401 not_available` 或 WAF HTML 错误页时提前冷却该出口（不标账号 error）；当本次确实经专属出口发出并成功时解除冷却。

**验证**：新增 `TestProxyClientCachePrunesRetiredExits`、`TestWarmCheckInsCoolsNotAvailableExit`，扩展 `TestRuntimeConfigIsPulled`（真实独立代理客户端拉取 `applyLane`）与 `TestStateForLazilyInitializes`（8 协程零值并发 `-race`）；`scripts/lint.sh`、`scripts/coverage-gate.sh`（22/22）与 `go test -race ./internal/deepai ./internal/server` 全绿。

## 121. 2026-12-06 代码审计 P2 四项收口（v0.2.5）

**背景**：紧接 P1 收口，落地代码审计中 4 项可读性与对称性整理（零外部行为变化）。

**改动**：

1. **拆分 `openModel` 单次尝试**（`internal/server/upstream.go`）：256 行外循环拆成 `openModel`（预检 + 选号 / 排队 / 重试编排）与 `tryOpenAccount`（单账号执行：签到 / 发请求 / 出口级拒绝 / 形状回退 / 错误分类）。
2. **Responses 流式翻译器迁入 `internal/gateway`**（`internal/gateway/responses_stream.go` + `responses_stream_test.go`，删除 `internal/server/responses_stream.go`）：与 `AnthropicBlockWriter` 对称，改为接收 `send func(event string, v any)` 回调并复用 `gateway.newID`（零新依赖），同时在 `sseWriter` 补 `sendJSON` 供 `anthropic.go` 与 `responses.go` 共用，顺手删掉只写不读的 `finishReason` 字段。
3. **收窄前端控制台导出面**（`internal/server/web/js/{overview,table,theme,actions}.js`、`render/{accounts,keys}.js`）：移除 8 处仅文件内调用的冗余 `export`（`renderRuntime` / `rowMenu` / `maskEmail` / `maskWord` / `updateAcctPager` / `keyMenu` / `cmpVal` / `applyTheme`），并给测试专用导出 `finishCheckin` 补明注释。
4. **修正 `proxyEgressKey` 注释口径**（`internal/server/admin_actions.go`）：写明 `u.Host` 保留完整主机名（含 URnetwork 子域名 token）与端口，不会把同 edge:port 下的不同隧道误合并。

**验证**：`scripts/lint.sh`（含前端 ESM 语法 / `console-smoke.mjs`）、22 包 `scripts/coverage-gate.sh` 与 `go test -race ./internal/gateway ./internal/server` 全绿。

## 122. 2026-12-06 客户端 0.3.58 同步与车道 8 → 9（v0.2.6）

**触发**：2026-12-06 上午 10:26 观测到上游 `/theos` 的 `lane_version` 抬至 `9` 并开放 8 / 9 过渡窗口；13:48 官方三端更新源（`latest.yml` / `latest-mac.yml` / `latest-linux.yml`）发布 **0.3.58**（`releaseDate: 2026-12-06T05:48:49.860Z`，Linux `.deb` 172,258,120 B，sha512 `u5hIUD2Je/…` 逐字节一致）；15:45 实测上游已关闭车道 8（`/deepai_code/models` 与 `/deepai_code/theos` 车道 7 / 8 / 10 均返 `426 lane_version_unsupported`，仅车道 9 返 `200`，车道 9 `/chat/completions` `glm-5.3-flash` 200）。

**白盒核对（0.3.57 `server.asar` vs 0.3.58 `app.asar`）**：

- `apps/server/dist/binCli-*.mjs`：`DEEPAI_LANE_HEADERS["X-DeepAI-Code-Theos"]` 从 `"8"` 抬至 **`"9"`**；
- 请求头集合（12 项，含 6 个核心头 + `X-Session-Affinity` + Connect 头）、端点集合、`X-DeepAI-Code-Proof` 实现与调用点、`X-DeepAI-Code-Beacon`、`machineId` 区域、`node_modules/@earendil-works/pi-ai/dist/api/openai-completions.js`（`f0dd1d008d6c926d`，65,294 B）全部逐字符相同；
- 嵌套 `@deepseek-ai/dsh-llm-pi-ai` 的 `openai-completions.js` 仅内联了 `openai-completions-reasoning.js` 辅助函数，无请求体字段变化；
- 模型目录仍为 **31 条**（11 免费 / 20 付费，默认 `glm-5.3-flash`），逐 ID 与 0.3.57 零差异。

**改动**：

1. `internal/model/types.go`：`LaneVersion = "8"` → **`"9"`**，`AppVersion = "0.3.57"` → **`"0.3.58"`**；
2. 同步测试锚点（`internal/deepai/client_test.go`、`internal/server/{lane,protocol_fixes}_test.go`、`internal/observe/metrics_test.go`）与文档（`README.md` / `README.en.md` / `docs/{protocol,config,deploy,limitations,changes}.md`）。

**验证**：全量 `go test ./...`、`scripts/lint.sh`、`scripts/coverage-gate.sh` 全绿；`v0.2.6` 打包部署到 `liziai`，`/healthz` `lane=9 / lane_compiled=9 / lane_upstream=9 / lane_drift=0`、`ready=12`、公网 chat `200`。

## 123. 2026-12-08 出口池定时自愈 + 0.3.58 本机升级与 recon 补块（无协议变更，v0.2.6 之后）

**触发**：例行扫描（`latest.yml` 仍 0.3.58，协议面无需同步）后按要求做两件事：① 本机桌面端补到
0.3.58 并把 recon 缺的复核块补上；② 线上出口质量退化（6 小时里 208 次签到 182 次 blocked、91 次
`not_available` 出口冷却）→ 重筛出口，并把重筛做成定时任务。

**0.3.58 本机升级与 recon**：`latest.yml` x64 sha512 与下载包逐字节一致（`tb1AjFi9…`，593,769,576 B），
Authenticode `Valid`（`CN="Deep AI, Inc"`）；`/S` 静默安装 171 s，装完 `app.asar` / `server.asar` /
`t3-resource-monitor.exe`（sha256 `2396752c…` / `fe2225a8…` / `af2940d4…`）与安装包内 `app-64.7z`
解出的文件逐字节一致；`package.json` 0.3.58（`t3codeCommitHash: f6113cd46649`）。补进 `docs/recon.md`
的复核块是本轮新验的硬数据：`binCli` 12,162,751 → **12,853,033 B**（`binCli-DOPKxloe.mjs`，与 0.3.57
的「同尺寸轮」不同）、装好的 `binCli` 里 `DEEPAI_LANE_HEADERS = { "X-DeepAI-Code-Theos": "9", … }`、
6 个 `X-DeepAI-Code-*` 头齐全、顶层 `openai-completions.js` 指纹仍 `f0dd1d008d6c926d`。安装包与解包目录
（2.6 GB）与 updater 缓存 `installer.exe`（567 MB）已清。

**出口重筛（URnetwork）**：`unique_exit` + `exit_class=residential` 在 48 个国家全部 `no_unique_supply`
（住宅级粘性 IP 依旧没有供给）；既有 58 个 client 按车道 9 全量复筛只剩 3 条 200，159 次 `rotate-exit`
**0 命中**；新建共享隧道约 60 条命中率 ~1/8。关键教训：**curl 筛出来的出口 ≠ 网关实拿的出口**
（共享隧道每次新连接可能落不同 IP），所以判定必须走网关自身路径 —— 用
`POST /admin/api/checkin {"id":…}` 逐号验。首轮 4 条出口按网关路径只有 7/12，剔掉两条翻车的重分配后
**12/12**；最终池子 3 条 × 4 号。生产同时把 `PROXY_POOL` 换成 **`PROXY_POOL_FILE=/etc/deepaicode2api.pool.txt`**
（mtime 热重载，改池不再需要重启）。

**出口池自愈（新脚本 `scripts/pool-heal.py` + systemd timer）**：每 30 分钟一轮 —
① 用网关路径判死（每条出口取 2 个号探，两个都失败且错误属出口类才算死；失败是「直连撞 DNS 污染」
的 `dial tcp 31.13/108.160/173.252…` 时先等 20 s 复探，实测救回过 1 次误杀）；
② 清理：无主死出口从池里摘掉并删 UR client，池外孤儿 client 每轮开头清（UR 计划上限按 active proxy 算，
垃圾会挡住增补）；
③ 增补：`rotate-exit` → 新建候选（最多 20 次，curl 预筛 + 分配真号走网关复验）→ 都不成把号挪到最闲出口；
④ 池子少于 `POOL_TARGET`（默认 3）时增补一条并用真号验，失败回滚。
只原子写池文件，不重启、不打断在途请求；单实例锁 25 分钟陈旧自愈。验证过三条分支：健康（3–5 s 结束）、
无主死出口（插假 URL 一轮清掉并恢复原池）、池外 client 清理（删掉 1:1 实验遗留 2 条）。

**落地**：`deepaicode2api-poolheal.timer`（`OnCalendar=*:05/30`）+ `.service`（oneshot，15 min 超时），
`/root/pool_heal.py` 是 `scripts/pool-heal.py` 的部署拷贝。切换后 `/healthz` `ready=12 / quota_fresh=12 /
lane=9 / lane_drift=0`，9 分钟窗口 20×200 且 **0 次** `not_available` 冷却。

**遗留**：共享住宅隧道的出口 IP 会漂（实测 ro/hk 两条 30–60 分钟就翻），timer 只能「发现即换」，
拿不到粘性 IP；探测未通过时退直连撞 DNS 污染这条是网关代码面的既有行为，本轮未改。

---

## 124. 2026-12-09 模型目录 31 → 32 条 + 出口池「只降不升」根因（v0.2.7）

**触发**：例行扫描客户端与上游协议面，并复查出口池。

**协议面（零变更）**：官方 `latest.yml` 仍是 `0.3.58`（`version` / `releaseDate` / x64+arm64 两个 sha512
与 12-06 逐字节相同，没有新包），因此 `AppVersion` / `LaneVersion` 不动。线上生产 `/healthz` 回
`lane=9 / lane_compiled=9 / lane_upstream=9 / lane_drift=0`、`ready=12 / degraded=0`，说明「仅车道 9 通过」
的门槛至今没松也没紧。客户端侧 6 个头、端点集合、`X-DeepAI-Code-Proof`、心跳、机器指纹、请求体构造器
全部维持 0.3.58 的复核结论。

**模型目录 31 → 32（11 免费 / 21 付费，`default` 仍 `glm-5.3-flash`）**：车道 9 + 真号实测，
只有三处字段变动 ——
① 免费 `mimo-2.6-flash` **重新上线**（320k / 131k / text+image，12-04 曾下线）；
② `mimo-2.6-pro` 由免费改为 **1 Theos**；
③ `muse-ember` 改名 **`Muse Ember 1.1`**，`contextWindow` 320,000 → **1,048,576**。
第 ③ 项是**标称值**变化：11-20 的实测表里它 320k 完整，网关按实测值处理（`internal/respstate` 走通用
cap 320k），目录值原样透传给客户端 —— 否则客户端会按 1M 组请求，实测仍会被上游截断。
`mimo-2.6-flash` 的 140k 表项在它下线期间一直保留，重新上线即自动生效（`internal/respstate/budget.go`
注释同步）。代码面因此**只有注释与文档变动**，没有逻辑改动。

**出口池「只降不升」根因（`scripts/pool-heal.py`）**：线上池子从 §123 落地的 3 条退化到 **1 条**，
12 个号全挤在同一条共享住宅隧道上；timer 每轮日志都是「池 1 账号 12 出口 1 → 活 … → 无需替换」。
原因是 `main()` 里 `topup()` 被放在 `if not dead: return 0` 之后 —— **只有本轮判出死出口时才会增补**，
健康轮直接 return，于是池子一旦因为判死 / 清孤儿掉到 `POOL_TARGET` 以下就再也补不回来。
修法是把增补移出分支（判死逻辑不变，只是不再提前 return），健康轮也跑一次 `topup`。

**验证**：`go test ./...`、`scripts/lint.sh`、`scripts/coverage-gate.sh` 全绿；`python3 -m py_compile
scripts/pool-heal.py` 通过，线上手动跑一轮把池子补回 `POOL_TARGET`，`/healthz` 保持 `ready=12 /
lane_drift=0`，且新增出口用真号走网关验过才落池。

**同轮追加：目录刷新 / 车道探测走的是直连（v0.2.8）**：上线 v0.2.7 后点「刷新模型目录」报
`dial tcp 108.160.169.185:443: connect: connection timed out` —— `Server.RefreshModels` 与
`Server.RefreshLane` 用的是全局客户端 `s.Up`（**不带账号出口**），其余所有上游调用早已改成
`s.clientFor(acct)`。直连在 12-04 之后必撞 DNS 污染，所以线上目录一直停在 31 条（那份目录是直连
还能通时拉的），车道值则是靠 `/theos` 响应的 `LaneHook` 兜着才对上 9。两处调用点改为
`s.clientFor(acct)`，复用出口缓存与冷却逻辑（出口不可用时仍回退 `s.Up`，行为不变）。

**出口池增补实测（2026-12-09，v0.2.8 之后，脚本侧）**：修完 `topup` 后线上立刻开始尝试补到
`POOL_TARGET=3`，但**新建出口整批被上游拒**——按国家试 `us/gb/de/jp/sg/ca/fr/nl/au/br/pl` 共 11 条、
又单试 8 条美国（含与在用的 `by-us-fmt-5-edge-4` 同边缘），**19/19 全返 `not_available`**
（`DeepAI is not available with a VPN`），而池里那条老出口照常 200。即：UR 共享隧道的**新 client IP
当前整体被上游判 VPN**，与出口国家 / 边缘无关；粘性住宅级（`unique_exit`）仍是零供给（§123 结论未变）。
池子因此只能停在 1 条（12 号共用），`/healthz` `ready=12 / degraded=0` 不受影响。

同轮另修两处「会让好出口被误判」的脚本问题：

- **增补冷却**：增补失败后写 `/root/.pool_topup_fail`，3 小时内不再重试 —— 否则每轮 30 分钟都要
  新建 / 删除 20 条 UR client（约 3.5 分钟），既浪费也会撞 UR 的建 client 频率限制；
- **新出口要等网关预检**：`probe_account` 一次就下结论会误杀 —— 网关对专属出口有后台预检
  （`proxyUsable`），预检落缓存前请求退**直连**，直连撞 DNS 污染 → `dial tcp … timeout`。
  改为 `probe_settled()`（4 次 × 12 s）。改完复测，失败原因就从「超时」变成诚实的
  `not_available`，证明判定链路本身是对的。

**遗留**：池子仍是 1 条出口，且这条的 IP 也会漂 —— 一旦漂到被判 VPN 的段上，12 个号会同时不可用。
要恢复冗余只能换出口供给源（UR 之外），这属于采购决策，本轮不做。

**再补一处副作用**：增补失败的那次探测会把被借用的号打成 `degraded`（`/healthz` 从 `ready=12`
掉到 11，靠后台预热才慢慢洗回来）。回滚后对同一个号再签一次（`probe_account(donor)`）即可立即恢复，
已加进 `topup()` 的失败分支。

**出口供给再验（2026-12-09 16:00–16:35，用户给了 4 条候选 + 按国家扫 + rotate-exit）**：

- 用户给的 4 条（`by-us-fmt-5-edge-0/7`）**`/theos` 与 `/chat/completions` 都返 `not_available`**；
  出口 IP `104.207.63.195 / 151.123.177.246 / 151.123.177.112 / 151.123.178.106` 全部属
  **AS200373 3xK Tech GmbH（托管机房）**，而池里那条能用的 `152.231.78.133` 是
  **AS27651 ENTEL CHILE S.A.（住宅 ISP）** —— 上游的「VPN」判定基本等于「机房 ASN」。
- 对这 4 条各 `rotate-exit` 3 次（12 个新 IP，`3xK` / `209.50.189.x` / `104.207.62.x`）**全 BLOCK**。
- 按国家新建 12 条：`cl` **OK**（且每次都落到同一个 `152.231.78.133`）；`mx`（TOTAL PLAY）/ `vn`（Viettel）/
  `ph`（PLDT）虽是住宅 ISP 也 BLOCK；`br` / `cr` 是机房；`ar` / `th` / `id` / `in` / `ke` 直接拿到
  `AS38365 百度` 的 IP。→ **当前唯一干净的出口就是这条 CL 住宅对端，新建多少条都指向同一个 IP，
  加池子不产生冗余**。
- 顺带清掉探测留下的 13 个池外 UR client（UR 的 active proxy 数会挡增补），池文件仍 1 条；
  12 个号手动签到一轮后 `/healthz` `ready=12 / quota_fresh=12 / degraded=0 / lane=9 / models=32`。

**出口供给再验之二（2026-12-09 17:24–18:00，手动跳过冷却 + 定向扫 + 去重修正）**：

- **「只有 CL 干净」这句话要收回一半**：手动跑一轮 `topup` 补进一条 `tw` 隧道，出口 IP
  `111.247.41.17` 属 **AS3462 Data Communication Business Group（HiNet 住宅）**，网关 `probe_settled`
  通过、真号签到 200 —— 说明判定看的还是**出口 IP 的 ASN**，不是国家；`tw` 这条隧道只是恰好落在
  HiNet 段上。定向复扫 8 国（`tw`→ArcNode / `vn`→VIET DIGITAL / `ph`→OCTOPUS / `mx`→Lumina /
  `ro`→DIGI / `hk`→HGC / `br`→3xK / `co`→Lumina）**全 BLOCK**，即新建 client 落在住宅段的概率
  仍接近抽奖，能把池子撑起来靠运气。
- **同 IP 被当成新出口（脚本 bug）**：17:36 定时器轮又补一条 `cl`，出口 IP 与池内第一条**完全相同**
  （`152.231.78.133`），但它被写进池文件当成第 3 条 —— `/healthz` 只数账号、看不出来，实际冗余仍是 1 条。
- **隧道挂死也判「增补成功」（脚本 bug）**：去重后 17:47 又补一条 `cl`（`:7155`），`probe_settled`
  那一瞬过了，随后整条隧道 `curl` 连 `example.com` 都 000、网关返回 `not_available` —— 假阳性。
- **修法（`scripts/pool-heal.py`）**：`create_exit()` 新增 `avoid` 参数，候选除了过 `curl_ok` 预筛，
  还要 ① 能用 `https://api.ipify.org` 取到**自己的出口 IP**（取不到直接判废，正是上面那条挂死隧道的形态），
  ② 该 IP 不与池内已在用的 IP 重复（`topup` / `try_replace` 都传入，`try_replace` 排除自己那条）。
  改完再跑一轮：20 次新建全被判废，日志诚实给出「增补失败（新建耗尽）」，池子停在 2 条 —— 不再假增补。
- **池子布局**：`cl`（`152.231.78.133`，AS27651 ENTEL CHILE）+ `tw`（`111.247.41.17`，AS3462 HiNet），
  12 个号按 6/6 摊开（`assign-proxy {"reassign":true}` 走 `ProxyPool.Next()` 轮询），UR 侧只留这 2 条
  client（无孤儿，没有挡增补的垃圾）。清掉重复 IP 那条与挂死的 `:7155` 后，`checkin 12/12 ok`、
  `/healthz` `ready=12 / degraded=0 / quota_fresh=12 / lane=9 / models=32`。
- **遗留**：`tw` 这条的 IP 同样会漂，漂到被判 VPN 的段就退回单出口 —— 判死 / rotate 由 timer 兜，
  但真冗余仍取决于供给（UR 之外的住宅供给是采购决策）。

## 125. 2026-12-10 客户端 0.3.59 同步：协议面零变更，只跟 `AppVersion`（v0.2.9）

**触发**：例行扫描客户端版本与上游协议面。

**客户端**：官方 `latest.yml` 从 `0.3.58` 跳到 **`0.3.59`**（`releaseDate` 2026-12-10T04:56:18.833Z；
x64 `sha512` = `CohFURP…`（834,212,144 B）、arm64 = `qthW7DP…`（804,877,624 B）；本轮 `latest.yml`
**没有 Linux `.deb` 条目**，0.3.58 时还有）。下载包 sha512 与 `latest.yml` 逐字节一致。

**白盒复核（安装包 `app-64.7z` 解出 0.3.59，与本机 0.3.58 对比）**：

| 复核项 | 0.3.58 | 0.3.59 |
| --- | --- | --- |
| `app.asar` | 36,141,118 B / 2,386 条目 | **36,220,909 B / 2,386 条目**（`package.json` 0.3.59，`t3codeCommitHash: 7ed769e697eb`） |
| `server.asar` | 271,724,832 B / 26,699 条目 | **267,815,077 B / 25,790 条目** |
| `binCli` | `binCli-DOPKxloe.mjs` 12,853,033 B | **`binCli-BcJSXLZT.mjs` 13,206,603 B** |
| `DEEPAI_LANE_HEADERS` | `Theos:"9"` | **逐字符相同**（`Instance` 仍是每进程 `randomBytes(16).hex`） |
| 6 个 `X-DeepAI-Code-*` 头 / 端点集合 / `deepAIBeacon` / 机器指纹 | — | **逐字符相同** |
| Proof 输入（签到 `{n,a,m,i,v}` / 调用标签 `{n,b}`） | — | **逐字符相同**；helper 只加了超时与退避（首次 20 s、之后 5 s，失败暂停 5 s 翻倍至 60 s，快速失败换一个再问一次） |
| 顶层 `@earendil-works/pi-ai` 请求体构造器 | 65,294 B / `f0dd1d00…` | **逐字节相同** |
| `dsh-llm-pi-ai` 内联副本 / `pi-coding-agent` 的 `openai-completions` chunk | 64,433 B / 36,843 B | **逐字节相同** |

**客户端侧新增（都在协议面外，网关不用跟）**：模型目录多认一个**可选** `compaction` 字段
（`isValidCompactionPolicy` 校验后原样透传给 pi-ai，缺省时走默认）；每模型思考档位表
`THINKING_LEVELS`；`REASONING_REPLAY_MODELS` 增加 `deepseek-v4.1-flash-fast`（该模型要回喂
`reasoning_content`）；`binCli` 里 `DeepAIWebSearch.ts`（`/web_search` 托管扩展）整段移除；
机器指纹读不到时上报 `deepai.machine_id_missing`；历史偏好落盘前做 sha256 去重；`resources/`
新增 `opencode/` 目录（插件市场运行时）。与发行说明里的「插件 / 技能 / MCP 市场、自定义端点
按模型带上下文与思考档位」一致。

**上游与线上**：本机出口被上游判 VPN（`/theos` 与 `/chat/completions` 返 `401 not_available`），
`/deepai_code/models`（车道 9 + 真号 `Api-Key`）**200，32 条 / 11 免费 / 21 付费**，`default` 仍
`glm-5.3-flash`，逐字段与 12-09 相同，**上游尚未下发 `compaction`**。生产（liziai，v0.2.8）
`/healthz` 回 `lane=9 / lane_compiled=9 / lane_upstream=9 / lane_drift=0`、`ready=12`、
`degraded=0`、`models=32` —— 「仅 9 通过」的门槛在 0.3.59 发布后没有动。

**改动**：`internal/model/types.go` 只把 `AppVersion` `"0.3.58"` → **`"0.3.59"`**（`LaneVersion`
不动），`docs/*` 同步版本号与复核结论。**验证**：`go test ./...` 全绿；`/v1/models` 与线上
目录逐字段一致。

## 126. 2026-12-10 线上出口池更新：VPN 被拒的出口不再「可疑不动」（脚本侧，v0.2.9 之后）

**现象**：线上池子 3 条出口、12 个号，定时器每轮都打 `可疑（非出口错误，不动） qgt0urvc
查询 Theos: DeepAI is not available with a VPN`，但池文件与账号分配一动不动 —— 那 5 个号
实际已经不可用（`/healthz` 只数账号状态，`ready=12` 看不出来）。

**根因**：`find_dead()` 按 `EXIT_ERRORS`（含 `not_available` 错误**码**）判死，而上游这句
拒绝只在 message 里写 `DeepAI is not available with a VPN`（带空格，没有错误码），于是
落进「非出口错误 → 不动」分支。VPN 判定本来就是**出口级**的（同一条出口上两个号都回这句、
别的出口上的号 200），所以它该按死出口处理。

**修法**（`scripts/pool-heal.py`）：`find_dead()` 先按文案把 VPN 被拒的出口挑出来，扫完
整池后再定 —— **至少一条别的出口活着**（或池子里就这一条，不换就彻底没服务）才判死并替换；
全池同时被判 VPN 时不动（那多半是账号级封禁，rotate 与换出口都是白花时间）。顺带把
`alive` 计数补进「复探通过」分支，避免全池判定被一条假死出口带偏。

**现场处置（2026-12-10 20:20–20:30，liziai）**：

1. 探活：`bpl1mc9k` 6 号 OK、`e3b8ua34` 1 号 OK、`qgt0urvc` 5 号全 `not_available`；
2. 对 `qgt0urvc` `rotate-exit` 3 次，出口 IP 只在 `155.117.224.86 / .128` 之间翻（同 /24，
   全被上游判 VPN），新建候选 20 次也全是 `not_available` → 按第三招把 5 个号挪到现有出口、
   摘掉该出口并删 UR client（池 2 条，6/6）；
3. 换上修好的脚本跑一轮：两条出口 `活`、`无需替换`，**增补成功** `hed0h7b4`（新出口一次过
   `probe_settled`）→ 池回到 3 条；
4. `assign-proxy reassign` 全量重分，12 个号 4/4/4；三条出口各探两个号全 OK，
   `glm-5.3-flash` 真调 200（3.6 s），`/healthz` `ready=12 / degraded=0 / lane=9 / models=32`。

**验证**：脚本逻辑用 6 条断言自检（单出口被判 VPN 要换 / 全池被判 VPN 不动 / 有活出口时判死 /
非出口错误不动 / 混合错误仍不动 / 全活无死出口）；线上副本已同步（`/root/pool_heal.py`），
timer 下一轮 20:35 起按新规则跑。

## 127. 2026-12-12 例行扫描无漂移 + 上游自检 canary 与漂移检查自动化（v0.3.0）

**触发**：例行扫描客户端版本 / 协议面 / 模型目录，并要求按「架构 / 文档 / 耦合」三个面
给出升级方案。先量后改：这一轮**没有**任何协议或模型改动。

**扫描结论（实测）**：

- 客户端 `latest.yml` 仍是 **0.3.59**（`releaseDate` 2026-12-10T04:56Z，本轮无新包），
  `AppVersion` 一致 → 无需同步；
- 线上 `/healthz`：`lane=9 / lane_compiled=9 / lane_upstream=9 / lane_drift=0`，
  `ready=12 / degraded=0 / blocked=0 / models=32`，v0.2.9（= 仓库 HEAD）；
- 线上 `/v1/models` **32 条（11 免费 / 21 付费）**，与 `docs/models.md` 表格四列
  （ctx / maxTokens / Theos）逐条零差异；`compaction` 上游仍未下发；
- 真调：OpenAI 非流式 200 / 7.37s（32 max_tokens 里 34 个 reasoning token，属模型行为）、
  Anthropic SSE 200 / TTFT 1.70s。

**改动**：

1. **上游端到端自检（`internal/server/canary.go`）**：每 15 分钟借号池发一次免费模型的
   最小请求（`max_tokens:8`、非流式），走真实链路（选号 → 签到 → 出口 → 车道 → 协议）；
   结论进 `/healthz` 的 `canary_ok` / `canary_age_sec` / `canary_model` / `canary_error`。
   池忙（429）跳过而不刷新结论，避免高峰期假失败；日志只在首轮、失败与恢复时留痕。
   为什么值得做：车道收紧（426）、形状变更（400）、全池被判 VPN、协议改动这四类事件，
   此前只能等用户报错或人工例行扫描（126 条 changes 里十几次都是这个动作）。
2. **`statusPayload()` 收口**：`/healthz` 与 `/admin/api/overview` 以前各拼一份 map，
   加字段要改两处；现在共用一份，两边字段名与值必然一致（回归用例钉住）。
3. **加密状态可见**：`/health` 增 `encrypted`（磁盘上已密文）与 `master_key_set`（已配主密钥）；
   overview 的 `encrypted` 从 `MasterKeySet()` 改为 `Encrypted()` —— 旧口径在「配了主密钥但
   还没 Save」时谎报已加密。
4. **漂移检查自动化**：`scripts/drift-check.sh`（`latest.yml` vs `AppVersion`；`/v1/models`
   vs `docs/models.md`）+ `scripts/models-diff.py`，`.github/workflows/drift.yml` 每周跑一次，
   发布前手动跑；`scripts/pool-heal.py` 增 `--selfcheck`（纯逻辑断言：VPN 判据 / 全池不动 /
   同出口 IP 归一），`scripts/lint.sh` 增 `py_compile` 与自检。
5. **文档去重与纠偏**：`docs/models.md` 删掉累积的 4 段「本轮复核」（历史留在 changes），
   修两处指向不存在的「有效上下文上限」锚点；`server-split-plan.md` 把「停止 PR-5」写成
   **决策 + 后续边界规则**；`README` 测试数 695/22.4k → 705/22.8k、英文版 684/20.7k/12 包
   → 705/22.8k/22 包；`performance.md` / `optimization-plan-r2.md` 加「历史文档，注册链路已移除」
   横幅；`lessons.md` 增 §7（结构边界与「新测试黑盒优先」规则）。
6. **仓库卫生**：`scripts/__pycache__/*.pyc` 出库并加入 `.gitignore`。

**验证**：`go test ./...` 全绿（705 个顶层用例）、`gofmt` / `go vet` 干净、覆盖率门禁
22 包全过（`internal/server` 79.6%）、`pool-heal.py --selfcheck` 通过、
`drift-check.sh` 对线上实测输出「客户端版本一致 0.3.59 / 目录一致 32 条」。

**部署（2026-12-12）**：v0.3.0 发布（5 平台二进制 + checksums + release notes，GHCR 同名镜像）
并部署到 liziai —— sha256 双侧一致、健康门禁通过、回滚点 `deepaicode2api.rollback-v0.2.9`，
GHCR 只留 v0.2.9 / v0.3.0。部署后首轮 canary `canary_ok=true`（`glm-5.3-flash`，44s），
`lane_upstream` 在首次 `/theos` 后自动回填为 9 —— 也验证了「重启后车道靠观测恢复」这条路径。

**未做**：生产状态文件加密 —— 已核实 `/etc/deepaicode2api.env` 里没有 `MASTER_KEY`、
`/healthz` 的 `encrypted=false`，即 12 个上游 Key 仍明文落盘（0600）。开启要「停服务 →
备份 → `-seal -yes`」，主密钥丢失即号池不可恢复，属于需要单独确认的运维动作。
付费模型真调（扣 Theos）同样未做。

## 128. 2026-12-13 全池被判 VPN 的数据面中断：出口池 cl 优先 + canary 不再把直连失败当上游结论（v0.3.0 之后）

**现象**（2026-12-13 17:58 起）：`/v1/chat/completions` 全量 `401 not_available`
（`DeepAI is not available with a VPN`），最后一次成功 200 是 17:53；`/healthz`
仍是 `ready=12 / degraded=0 / lane_upstream=9`，只有 `canary_ok=false` 报出了真相。
另一条被忽略的信号：canary 从 v0.3.0 上线起**三天 0 次通过**，而同期真实请求一直 200
（12-12 单日 409 次 200）。

**三层根因**：

1. **出口侧**：`/etc/deepaicode2api.pool.txt` 只剩 2 条 `deepai-heal-ar` / `-il`（AR / IL），
   12 个号全绑在它们上，两条都被上游按出口 IP 判 VPN。pool-heal 18:05 / 18:35 两轮
   按 126 条的口径正确判断「全池都被判 VPN → 本轮不动」，18:39 增补又失败。
2. **增补策略**：`create_exit()` 的国别是 `COUNTRIES[(time()+i*7) % 58]` 轮转，20 次采样
   撞不到几次 `cl`。手工实测同一时刻新建：`cl` 的 `/theos` 直接回余额（干净），
   `us` / `gb` 立刻 `not_available` —— 供给没耗尽（账号 pro，建 client 正常），
   是选国别的命中率问题。另实测 `cl` 只有一个住宅对端 IP（新建 10 条全是
   `152.231.78.133`，`rotate-exit` 三次也不变），所以池子最多只能有 1 条干净出口。
3. **自检口径**：出口预检未落地时请求会退直连，本机直连撞 DNS 污染必然 `dial tcp … timeout`；
   canary 把这种失败记成「上游自检失败」，于是天天报假失败，真正该报警时反而没人信。

**改动**：

1. `scripts/pool-heal.py`：`create_exit()` 的国别从 `COUNTRIES[i % len(COUNTRIES)]` 取，
   `cl` 在首位 → 每次先试 cl（一行，注释写明实测依据）。
2. `internal/server/canary.go`：失败分支里若「选中的号绑了出口但预检未通过」，
   记 `noteCanarySkip`（`skipped: 出口预检未通过，本次走直连，不计结论`）而不刷新结论；
   回归用例 `TestCanarySkipsWhenExitUnprobed` 用「直连指向无人监听端口 + 绑一个未预检出口」钉住。
3. **仓库补齐线上手改**：`/root/pool_heal.py` 有一处只存在于生产的 `FOREIGN_PREFIXES` /
   `foreign()` 保护（`glados-*` client 属于别的任务，任何清理路径都不许删）。仓库版本
   没有它，下次照文档「把仓库脚本拷到线上」就会删掉别人的 client —— 已按生产实现补进
   `scripts/pool-heal.py`（三条清理路径全部加 `not foreign(...)`）。

**止血（线上，未重启服务）**：建 1 条 `cl` client → `/theos` 预筛 → 原子写池文件
（mtime 热重载）→ `assign-proxy reassign` 把 12 个号分到这一条 → 网关 checkin 验号
`2/3 ok`（第一个号是预检未落地的直连回退，随后恢复）→ 公网真调 3 次 200（2.0–3.4s）。
19:20 canary `recovered=true`，`/healthz` 回到 `ready=12 / degraded=0 / canary_ok=true`。
顺手把线上脚本换成仓库版（sha256 双侧一致、`--selfcheck` 通过、旧版留
`/root/pool_heal.py.bak-20261213`）。

**UR 出口筛选（同日 20:00，58 国别各建 1 条，真实 `/theos` 判活）**：结果不是「只有 cl 干净」——
干净 5 国（`cl` / `tw` / `dz` / `mx` / `co`，5 个不同出口 IP），`not_available` 38 国，
**8 国根本没有隧道**（`br` / `pk` / `ke` / `ma` / `tn` / `pl` / `no` / `fr`，取不到出口 IP），
其余 7 条 `check_in_refused`。两条口径修正：

- `cl` 是「一个对端 IP、`rotate-exit` 换不动」；`tw` / `dz` / `mx` / `co` 的对端**每次新建就换 IP**
  （实测 `tw` 6 次拿到 6 个不同 IP，`co` 4 个）。所以多出口是能拿到的，只是要按 IP 去重。
- **`check_in_refused`（`DeepAI models are temporarily unavailable`）是账号级节流，不是出口判死**：
  同一把 Key 在几分钟内打了 ~95 次 `/theos` 后开始全量返回它，而同期网关用别的号照常 200。
  因此增补验证不能再用 `pool-heal.curl_ok`（它用同一把 `/root/.sk`），要走网关 `admin checkin`。

按这个结果把池子增补到 3 条（`tw` 202.50.61.88、`dz` 105.97.155.195，`cl` 152.231.78.133），
12 个号 4/4/4，三个出口逐个过网关 checkin，公网真调 3 次 200。
筛选明细落 `/root/ur-screen.json`（本机副本 `exports/ur-screen-20261213.json`）。

**未做**：两个负余额号（`f4c3e26c8cc7ab1b` −15.81、`c142913a50f12af3` −0.048）未处理：免费模型不受影响，
付费模型本来就会被 `requireQuota` 挡掉。筛选 / 增补用的一次性脚本已清理（明细只留
`/root/ur-screen.json` 与仓库 `exports/ur-screen-20261213.json`，均已 gitignore）：要复用得先把
「按出口 IP 去重 + 网关验号」固化进 `pool-heal.py` 的增补路径（现在它仍按国别轮转 + `curl_ok` 预筛，
撞上节流时会整轮白跑）。

## 129. 2026-12-14 迁移验证：Altare 上跑通网关，出口与号池原样不动（v0.3.2）

**背景**：liziai 是唯一的生产 VM，想确认「换成 Altare 的机器能不能直接跑」，而不是先猜。

**做法**：Altare Go 机器（Debian 13 / nl-ams）+ 同容器外跑的 mihomo（teleapi 三条 listener）
+ 线上加密状态文件（同一把 `DEEPAI2API_MASTER_KEY`，指纹 `a826ce52`）→ 隔离变量：
唯一变化的是入口主机，出口 IP 实测与 liziai 逐条相同（`133.169.3.135` / `173.213.99.167` /
`9.142.248.154`）。

**结果**：`/healthz` v0.3.1 / ready 12 / degraded 0 / lane 9 / lane_upstream 9 / models 32 /
canary_ok true（首轮自检通过）；chat + responses 共 6 次、muse-ember 流式 5 次（最长 47s）
**11 次全 200**，无 401 / 502。结论：上游只认出口信誉，不认 Altare 入口主机。

**落到镜像**（v0.3.2，两人两处改动）：`Dockerfile` 加入 mihomo（`MIHOMO_VERSION` 钉版本，
只做 gzip 下载不校验 sha256，是已知 shortcut）；`scripts/docker-entrypoint.sh` 在
`/data/mihomo/config.yaml` 存在时用循环拉起 mihomo（崩了 5 秒自愈），没有配置时整段跳过，
旧镜像行为不变。这样 Altare Docker App 的数据目录 `/data` 同时装状态文件、出口配置与池文件，
换 tag 只替换数据目录以外的文件。

**未做 / 已知限制**：Go 机器 12h 上限、无 systemd，只能试跑（文件靠 `altr go save` 成镜像跨命周期，
没有持久卷）；Workstation 是真 VM（持久盘 + systemd）但伦敦档期不定；Sandboxes 在本账号返 403 未开通；
Docker App 容器仍是 uid 10001，tailscaled 起不来，所以出口只能走同容器 mihomo 或公网 URL。

**补：真正上 Altare Docker App（v0.3.2 → v0.3.7）**。账号原先 `altr docker create` 报 403，
是团队没做 App 验证；验证通过后走通，三个坑都在部署中实测到并修掉：
① 平台的 files API 与容器 `/data` 是两块存储 → 状态与 mihomo 配置改走环境变量播种
（`DEEPAI2API_SEED_STATE_B64` / `MIHOMO_CONFIG_B64`，gzip+base64 共 29 KB，落 `.seed-*-done` 只种一次）；
② mihomo 绑定 listener 需要几秒，网关抢跑会把首轮预检判失败、退直连被上游判 VPN，把 11/12 个号标 error
→ 入口脚本等 `/proc/net/tcp` 里池端口真的 LISTEN 再起网关；③ 池子加了 `17961`（teleapi 美国）那条被判 VPN，
摘掉只留 `17960` / `17962` 后 `checkin 12/12`、`ready 12 / degraded 0`，chat 与流式 responses 全 200。
删掉播种变量重启后仍是 12 号 ready —— 证明 `/data` 跨重启持久。

**生产切换（2026-12-14 晚）**：Altare Docker App 设为生产，liziai 侧清数据并停用。
发布收成一条命令 `sh scripts/deploy-altare.sh vX.Y.Z`（换 tag → 等 live → `/healthz` 版本门禁，
回滚就是上一个 tag 再跑一遍，`/data` 不动）；`scripts/deploy-vm.sh` 标为已停用，
交接文件（gitignore）与 `docs/deploy.md` 九·三 同步改写。

## 130. 2026-12-15 例行扫描：目录 32 → 33 条、上游车道观测到 10、线上 v0.3.7 健康；geonode 公开免费代理列表实测不可用

**客户端协议面**：官方 `latest.yml` 仍是 **0.3.59**（`releaseDate` 2026-12-10T04:56:18.833Z，
两个包 sha512 与条目 125 一致），与 `internal/model/types.go` 的 `AppVersion` 一致 → 零漂移、无需同步。

**模型目录**（线上 `/v1/models`，33 条 / 11 免费 / 22 付费，`default` 仍 `glm-5.3-flash`）：
- 新增：`qwen-4-35b-a3b`（免费，max_tokens **262,144**）、`deepseek-v4.1-flash-1214`（付费 0.1 Theos）、
  `gpt-6.3-astra`（付费 40 Theos，`api: openai-responses`，仅 `/v1/responses`）；
- 下线：`qwen-3.8-flash`、`gpt-6.2-astra`；
- 已按当前导出刷新 `docs/models.md`（`scripts/models-diff.py` 零漂移）、README / README.en 的启动日志样例、
  `docs/deploy.md` 的 `/healthz` 期望值。`docs/recon.md` 是带日期的历史快照，未回改；
- **首个小数 Theos/次 出现**（`deepseek-v4.1-flash-1214` = `0.1`）：网关只透传字符串、免费判定不受影响，
  但 `scripts/models-diff.py` 的表格正则与 `as_int` 只吃整数（会把它当缺行、写进去后又 ValueError），
  已改成 `as_num` + 允许小数。

**线上部署**：Altare Docker App `deepaicode2api` 仍 `live`（v0.3.7，digest `3d0fa4df…`），
`/healthz`：`ready=12 degraded=0 blocked=0 encrypted=true canary_ok=true models=33`，
唯一新信号是 `lane_upstream=10` / `lane=9` / `lane_drift=1` —— 上游 `/theos` 已回报车道 10
（客户端 0.3.59 仍发 9、上游仍放行，canary 与真实请求都正常），按既有口径只观测不自动抬车道，
等带车道 10 的客户端发布后白盒复核再跟。

**geonode 公开代理列表（500 条）评估：不接入线上出口池**：
- 结构上就不是「住宅池」：`elite` 311 条里大量是 Oracle / OVH / Contabo / Hetzner / Vultr 等托管 ASN
  （78 条明确托管商），上游对这类出口的历史表现就是 `401 not_available`（判 VPN）；另有 185 条 `transparent`、79 条 `socks4`（网关不支持 socks4）；
- 实测 500 条全量（8s 超时、60 并发）打 `https://api.deepai.org/deepai_code/models`：**0 条拿到真实上游响应**
  （全部连接超时 / 隧道拒绝 / 407 / 上游直接断开），`upTime` / `responseTime` 字段不可信；
- 结论：`PROXY_POOL` / `PROXY_POOL_FILE` 支持 `http(s)://` 与 `socks5://`，格式上传得进，但这个列表
  没有可用性也没有「住宅」属性，免费公共代理还被上游风控与中间人干扰，进池只会把 12 个号一起拖成
  `not_available`。仍维持 mihomo 里那 3 条实测住宅出口（`17960` / `17962` 等，条目 128/129）。

## 131. 2026-12-15 issue #16：Agent 无限 Shell 循环 —— 上下文声明 320k + warn 透传静默砍头（v0.3.9）

**现象（线上日志）**：issue #16 报 Agent 反复执行同一批 Shell 命令、不收敛、烧额度。翻线上
近 500 条请求日志（14:21–19:01）：同一客户端 IP 的 `/v1/messages` + `deepseek-v4.1-flash`
会话 31 分钟内 `messages` 从 9 涨到 104、请求体 417 KB → 648 KB，最后到 **1313 条 / 1.66 MB**
被上游 400 `This conversation exceeds the context window. Compact it to continue.`；
期间 30 次 502 `unexpected EOF`（33–122s）、1 次 408 `This call reached its time limit.`，
客户端拿**同一请求体**重试 4–6 次。500 条里 279 条请求体 > 196 KB（`body_near_cap`）。
网关的 Anthropic ↔ OpenAI 工具调用转换经核对无丢块，不是网关转换 bug；也跨 6 个账号、
与出口代理无关（符合报者「直连也一样」）。

**根因**：① `/v1/models` 的 `context_window` 仍下发上游标称 320,000，客户端据此不压缩历史；
② 上游在 ~196 KB 起静默丢掉开头 system / 最初几轮（issue #7），模型失去任务与工具使用约束
→ 退回反复探索；③ `body_cap_mode=warn` 把这些请求原样放行，只在日志告警；
④ 长流式跑到 30–120s 上游断流（EOF / time limit），客户端重试放大成同一工具反复执行。

**改动（v0.3.9）**：
- `internal/respstate/budget.go`：删掉 2026-11-20 那张「9 个模型 320k / mimo 140k /
  glyph 256k」表（只探尾部、测不出砍头），统一按 `min(标称值, 40000)` 计算可用上限；
  环境变量覆盖（全局 / 按模型）保留，供临时调整。
- `/v1/models` 的 `deepai.context_window` 改为可用值（40000），上游标称另放
  `catalog_context_window`，`effective_context_window` 保留为同值别名。
- `body_cap_mode` 默认 `warn` → `reject`（`DefaultSettings` / `Normalize` 空值），
  超限请求在选号前直接 400 `invalid_request_error`，文案含字节数、上限、
  `issue #7 / #16` 与英文 `compact the conversation history and retry` 提示。
- 文档（api / limitations / config）同步；测试改口径（默认 reject、声明 40000、裁剪点）。

**验证**：`go test ./...` 全绿、`go vet` / gofmt 干净；上线后 `/v1/models` 检查
`context_window=40000`、`catalog_context_window=320000`；线上设置显式写
`body_cap_mode=reject`（旧状态文件里存着 `warn`，改默认不会自动覆盖）。

**已知取舍**：生产今天仍有 `deepseek-v4.1-flash` 成功吸收 154k tokens / 4.9 MB 的个例，
但那是同一死循环会话堆积出来的（输出仅几十 token）；按 issue #7 的 196 KB 悬崖与
`/v1/responses` 既有字节闸门统一取 40k 最安全，需要更大窗口可用环境变量按模型放开。
EOF / time limit 是上游侧长流式稳定性问题，本次只能靠 gate 阻断死循环、减少无谓重试。

## 132. 2026-12-16 客户端 0.3.60 同步：车道 9 → 10（v0.3.10）

**背景**：`latest.yml` 已从 0.3.59 走到 **0.3.60**（`releaseDate` 2026-12-15T03:36:36.861Z，x64 843,110,552 B / arm64 813,817,608 B，
sha512 `Z+7NQAFb…` / `FR2mh+hU…`，只列两个 `.exe`）。线上 `/healthz` 自 12-15 起 `lane_upstream=10` / `lane=9` / `lane_drift=1`，
按条目 130 的口径「等带车道 10 的客户端发布 + 白盒复核再跟」，本轮把 0.3.59 与 0.3.60 两个安装包都下载解出做逐项 diff
（x64 安装包 sha512 与 `latest.yml` 逐字节一致；0.3.59 解出的 asar / binCli / helper 与 12-10 记录逐项吻合）。

| 复核项 | 0.3.59 | 0.3.60 |
| --- | --- | --- |
| `app.asar` | 36,220,909 B / 2,386 文件 | 36,256,604 B / 2,386 文件（`package.json` 0.3.60 / `t3codeCommitHash: 025c4d21e446`；`main.cjs` +6,125 B、`snapShot-*` 改名） |
| `server.asar` | 267,815,077 B / 25,790 文件 | 294,124,224 B / 28,147 文件（+2,357） |
| `binCli` | `binCli-BcJSXLZT.mjs` 13,206,603 B | `binCli-8M1oDADW.mjs` 13,218,251 B（1,506 个 `//#region` 同名对应，35 个区域变更，`src/deepai/*` 只 4 个） |
| `DEEPAI_LANE_HEADERS` | `Theos:"9"` | **`Theos:"10"`**（`Instance` 仍是每进程 `randomBytes(16).hex`） |
| 6 个 `X-DeepAI-Code-*` 头 / 端点 / 心跳 / 机器指纹 | — | **逐字符相同**（`machineId.ts` 区域只改车道字面量 + 目录 `harness` 透传） |
| Proof 输入（`{n,a,m,i,v}` / `{n,b}`）与常驻 JSONL helper | helper `af2940d4…` | **逐字符相同**；helper sha256 `8f3a2491…`，实测 `--attest` 仍回一行 62 位 hex |
| 顶层 `@earendil-works/pi-ai` `openai-completions.js` | 65,294 B / `f0dd1d00…` | **逐字节相同** |
| `pi-coding-agent` 的 `openai-completions` chunk | 36,843 B / `3aae8673…` | **逐字节相同** |
| `dsh-llm-pi-ai` 内联副本 | 64,433 B / `df81627c…` | **64,544 B / `345425e2…`**：上游 pi-ai 升级 + 拆出 `openai-completions-reasoning.js` / `openrouter-finish-reason.js`；新增 `reasoning_opaque`、OpenRouter `native_finish_reason`、`promptCacheKeyMode`、`supportsDeveloperRole` 只对 OpenAI 官方、两个 compat 开关；DeepAI provider 是 `openai-completions` + `supportsDeveloperRole:false`，请求体字段集合未变 |

**客户端侧新增（协议面外，网关不用跟）**：模型目录多认一个可选 `harness:"deepseek"`（仅当无 `api` 时保留），
DeepSeek 托管 harness 因此可动态吃目录里带 `harness` 的模型（不再只有固定的 `deepseek-v4.1-flash` / `-fast`）；
压缩策略 `thresholdRatio` / `headroomTokens` 改按模型上下文窗口算；`launchKey` / `compactThread` 随会话下发。
其余 31 个变更区域都是 UI / 编排 / auth / project。`DeepAIWebSearch.ts` 在 0.3.59 与 0.3.60 里都存在且两版无差异（与条目 125「整段移除」的记录对不上，本轮按解包事实记）。

**结论与落地（v0.3.10，2026-12-16）**：`internal/model/types.go` 的 `LaneVersion` 9 → 10、`AppVersion` 0.3.59 → 0.3.60；
`scripts/models-diff.py` 改按 `catalog_context_window` 比对（v0.3.9 起 `context_window` 是网关裁剪后的 40000）；
上游实测 9 / 10 放行、11 返 426；线上导出 33 条四列零漂移（无模型增减），`docs/models.md` 刷新导出日期。
测试跟口径（`client_test.go` 车道断言 10、`lane_test.go` 下一档改 11、`protocol_fixes_test.go` 漂移改 11）。

## 133. 2026-12-18 线上深度扫描后的七项优化 + 上游目录大改（v0.3.11）

**扫描口径**：线上 `/admin/api/logs` 尾部 5881 条（2026-12-18 01:17–07:55 UTC，6h38m）+
`/metrics` + `/healthz` + `/admin/api/{accounts,stats,settings}`。

**发现的三个失血点**：
- 400 body-cap 拒绝 392 条（6.7%）：全部 >196608 字节（最小 196643、p50 363,697、最大 3.85 MB），
  其中 **93 条（24%）** 是同一请求体的重复重试 —— 因为错误信封的 `error.code` 是数字 400，
  OpenAI 兼容客户端不认，只能盲重试；`Codex Desktop` 101 次请求 1% 成功、
  `deepseek-harness rc.3` 43%、`opencode cli` 79%。
- 5xx 377 条（6.4%）：其中 **251 条 `上游响应空闲超时（2m0s 无数据）`**、121 条 `unexpected EOF`、
  4 条 600s `context deadline`、3 条上游 h2 `INTERNAL_ERROR`；**deepseek-v4.1-flash 占 357/379（94%）**。
  单客户端 `muse-jarvisai-client/1.0` 262 次请求仅 7% 成功（241 次 502，全是 `/v1/responses` + 单条短消息）。
  该模型成功请求 p99 = **118.5s**，紧贴 120s 阈值 —— 流式首字节误用了 `stream_idle_sec`。
- 缓存/出口：切号后前缀缓存命中 71% → 45%（140/1656 次轮次切号，29% 的 affinity 跨过账号）；
  出口 `8001` 5xx 4.0% vs `8004` 1.8%（主要来自 `lilimingming2233` 5.2%）。

**改动（v0.3.11）**：
1. **标准错误码**（`internal/httpx/response.go` `WriteErrCode`、`bodycap.go`、`upstream.go`、
   `anthropic.go` `writeAnthropicErrCode`）：三套协议的 body-cap 400 都带
   `error.code = "context_length_exceeded"`，让客户端触发自带压缩而不是盲重试；
   HTTP 400 与文案不变。
2. **流式首字节预算与帧间空闲拆开**（`upstream.go holdResponseBody`）：首字节统一用
   `first_byte_sec`（默认 300s，原只对非流式生效），拿到首字节后仍按 `stream_idle_sec`（120s）
   判帧间空闲；`idle.go` 注释同步。
4. **output_len 计入工具调用**（`request.go chatToolCallsLen`、`responses.go` `function_call`
   / `function_call_arguments.delta`、`anthropic.go` 流式 `ToolCall`、`gateway.AnthropicTextLen`
   `tool_use`）：此前 29% 的 200 记录 `output_len=0`（其中 1454/1470 条 `tokens_out>0`）。
5. **粘性号 409 先等再同号重试**（`upstream.go` `actWaitCapacity` + `stickyBusyWait=2s`）：
   绑定号返回 `session_busy` 时等 ≤2s 同号重试一次（每号每轮一次），失败再换号，
   避免一次换号丢掉整个前缀缓存。
6. **`assign-proxy` 支持指定目标出口**（`admin_actions.go`：`"proxy":"http://…"`，必须在池内）：
   线上把 `lilimingming2233`（`f784dc3dae39ba98`）从 8001 挪到 8004，池分布 2/3/3/4。
7. **运维项**：`/admin/api/version` 遇 api.github.com 403/429 退回 github.com
   `releases/latest` 302 取 tag（`updateMirrorURL`），失败结果只缓存 60s（原 6h）；
   `body_near_cap` WARN 限频 30s（`nearCapAllowed`，字段仍逐条记）；线上设置
   `log_keep` 500→3000、`request_timeout_sec` 600→300（6.6h 内成功请求最长 195.6s，
   4 条 504 全部落在 600s）。
8. **文档同步**：`docs/models.md` 按 12-18 线上导出刷新；README 示例改用免费默认模型。

**同轮上游目录大改（重启后刷新自动发现，12-18）**：
- 33 → **35 条**：新增 `beam-contributor`、`nemotron-3.5-lightning-free`（新 `default`，
  免费，纯文本，max_tokens 65000）、`subq-savant-1.4`；下线 `deepseek-v4.1-flash-1214`。
- **免费从 11 个缩到 4 个**（`beam-contributor` / `glyph-cluster` / `nemotron-3.5-lightning-free`
  / `subq-savant-1.4`）；`deepseek-v4.1-flash` / `glm-5.3-flash` / `muse-ember` / `qwen-4-35b-a3b`
  → 0.1 Theos，`gpt-6-luna` / `inkling-2-mini` / `mimo-2.6-flash` / `minimax-m3.1-flash` → 0.2，
  `claude-haiku-5-5` / `deepai-cyber` → 0.3；`muse-ember` 标称上下文 1,048,576 → 320,000。
- 网关不用改代码：`requireQuota` 按 `theosPerRequest > 0` 自动把原免费模型当付费选号
  （负余额的 2 个号自动被排除）。代码内 `DefaultModel` 兜底与 13 个内置别名仍指
  `glm-5.3-flash`（现为 0.1 Theos），已在 `docs/models.md` 注明。

**上线与验证**：commit `407a9bc` → tag `v0.3.11` → image.yml → `altr docker set`
→ `/healthz` `version=v0.3.11 / ready=12 / degraded=0 / canary_ok=true / models=35 /
default_model=nemotron-3.5-lightning-free / lane 10 / drift 0`；三套路由 curl 实测 400 均带
`context_length_exceeded`；`/admin/api/version` 恢复返回（回退路径生效）；`go test ./...` 全绿。

**压测**（线上 `scripts/ab-load.mjs`，`MODEL=glm-5.3-flash` 非流式 `max_tokens=16`；
注意该模型此刻已转 0.1 Theos）：

| CONC | TOTAL | 200 | 429/5xx | p50 | p95 | p99 | 墙钟 |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 8 | 16 | 16 | 0 | 2.73s | 4.16s | 4.16s | 6.7s |
| 12 | 24 | 24 | 0 | 2.85s | 3.07s | 3.08s | 6.0s |
| 16 | 32 | 32 | 0 | 3.35s | 6.36s | 6.53s | 10.6s |

压测后 `/healthz` 仍 `status=ok / ready=12 / degraded=0 / canary_ok=true`。


## 134. 2026-12-18 深入重构：单一结果事实流 / 统一错误策略 / 纯函数选号规划 / 模型可用性事实（v0.3.12）

**出发点**：前两轮线上扫描暴露的不是「缺功能」，而是概念与事实漂移 —— 统计/日志/指标各写一套、
错误分类散在四处、目录把不可用模型树为默认、扫描结论只在对话里。本轮按「更深入不更大」做减法式
重构，四个不变量 + 一条可复跑的证据管线，**零新增端点 / 依赖 / 配置项**。

**① 单一结果事实流（可机检对账）**
- `store.OutcomeFailed(e)` 成为「失败」的唯一口径（499 不计失败）；`Store.Record` 使用它。
- `observe.Metrics` 新增 outcome 计数并导出 `gateway_outcomes_total{class="ok|failed|client_gone"}`；
  `server.recordOutcome` 成为唯一写入点（同一处更新 metrics 与 Store.Stats/日志）。
- 修掉审计脚本抓出的 `/metrics` 真 bug：按端点直方图的 `_sum/_count` 漏了 label，与全局
  无标签 series 重名不同值（Prometheus 抓取会报重复样本）——`appendHistogram` 补 label。
- 测试：`TestOutcomeFailed`、`TestOutcomeCountersReconcileWithStatsAndLogs`、
  `TestPrometheusEndpointHistogramLabels`。

**② 错误策略单源**
- `upstream_policy.go` 新增 `failurePolicy` / `policyFor(err)`：`StatusOf`（日志状态）、
  OpenAI 信封、Anthropic 信封、`classifyUpstreamError` + `sameAccountRetryable`（重试动作）、
  raw JSON 透传、body-cap 标准错误码全部派生自同一份分类；Anthropic 侧 `context deadline`
  由 502 统一为 504（与 OpenAI / 日志状态一致）。测试 `TestPolicyForIsSingleSource`。
- 未做：4 条流式写入器合并成一个「提交点状态机」。现状的边界（`openModel` 拿到
  resp 之前才重试、之后只能按协议收尾）保持不变，本轮不重写流式管线（避免变大）。

**③ 纯函数选号规划**
- `pool.PlanOrder(accounts, group, prefer, skip, requireQuota, cursor)`：稳定、可解释
  （reason=preferred / quota / fallback）、可回放的候选序列；`Scheduler.PickFilteredFor`
  改由它驱动（与历史「失败最少 + 轮询」「额度档优先、免费兜底」逐条等价）。测试 `TestPlanOrderExplainsReasons`。

**④ 上游能力事实（目录 ≠ 事实）**
- `modelhealth.go`：上游 `400 model_not_found`（含 "not available on this endpoint" 文案）
  记为带时效事实：5 分钟内连续 2 次 → 10 分钟不可用，成功一次即清除。
- `defaultModelID` / `canaryModel` 自动跳过不可用模型（退到目录第一个可用免费模型），
  `/healthz` 新增 `models_unavailable`，`default_model` 改走 `defaultModelID()`（与路由/控制台同源）。
- 由两次真实事件驱动：`nemotron-3.5-lightning-free`（default）24/90 次 `model_not_found`、
  `subq-savant-1.4` 确定性不可用。测试 `TestModelAvailTwoFailsThenUnavailable`、`TestModelNotFoundDegradesDefault`。

**⑤ 证据管线**
- 新增 `scripts/audit.py`：抓原始素材（healthz / overview / settings / accounts / models /
  logs / metrics / v1models）到 `evidence/`（gitignored），输出 `summary.json` 并机检：
  metrics 自洽、healthz 一致性、outcome 与 stats/日志的跨快照增量对账（`--prev`）。

**验证（本机 + 线上）**
- `go test ./...`、`go vet ./...`、`scripts/lint.sh --no-test`、`scripts/coverage-gate.sh` 全绿。
- 基线快照（v0.3.11）：`metrics.classes==dur_count` **FAIL**（正是上面那个 label bug，可复现）、
  缺 outcome 计数；logs 顶部错误 body_cap 93 / model_not_found 27 / idle_2m 23。
- 部署 v0.3.12（tag `v0.3.12`，镜像 digest `sha256:6ffee4b7…`）后：`/healthz`
  `version=v0.3.12 / status=ok / ready=12 / canary_ok=true / models_unavailable=[]`；
  三处 `/metrics` 输出改为带 label 的 `_count{endpoint=…}`。
- 线上对账（S1 → 压测 → S2 `--prev`）：`reconcile.total PASS（Δoutcomes=48 = Δstats=48 = Δlogs=48）`、
  `reconcile.failed PASS（0=0=0）`、`metrics.classes==dur_count PASS（80=80）`，
  `checks: 10 FAIL=0 WARN=2`（WARN 均为存量：model_not_found 27、body_cap 重复 25）。
- 压测（`scripts/ab-load.mjs`，glm-5.3-flash 非流式）：CONC=8/TOTAL=16 → 16/16 200（p95 8.6s）；
  CONC=12/TOTAL=24 → 24/24 200（p95 5.6s）。
- 同轮上游目录 35 → **34**：`subq-savant-1.4`（上线即 400 `model_not_found`）被上游下线，
  `docs/models.md` 已刷新（免费 4 → 3）。

**附注（部署过程）**：Altare 团队 app 接口在 18 日傍晚一度全量 403（`whoami`/`teams`/`dns` 正常，
`apps`/`docker`/`servers` 403），`altr login` 刷新 token 后仍 403，稍后自行恢复；`deploy-altare.sh`
在 403 期间曾超时，恢复后手工 `altr docker set --tag v0.3.12` + `/healthz` 版本门禁通过。


## 135. 2026-12-18 续深化：流式提交点状态机 + 选号计划并入 sticky/同号重试/出口冷却（v0.3.13）

**① 4 条流式写入器合并为提交点状态机**（`internal/server/stream_session.go`）
- 规则收成一条：**向客户端写出第一字节 = 提交点**。
  - 提交前出错（上游 200 但首帧前 EOF/空闲超时、序列化失败等）→ 按协议回标准 HTTP 错误信封
    （`policyFor` 决定状态码/type），客户端仍能按状态码重试；
  - 提交后出错 → HTTP 状态已固定 200，按协议发流内 error 事件
    （OpenAI：error 帧 + `[DONE]`；Anthropic：终止 `event: error`，不再补 `message_delta/stop`；
    Responses 两条路径统一 `event: error` 且载荷带 `type:"error"`）；
  - 正常结束 → 补终止帧（OpenAI `[DONE]`）+ 记一次 `rl.done`。
- `streamChat` / `streamAnthropic` / `passthroughResponses` 流式分支 / `streamResponsesAsChat`
  全部改用 `streamSession`；SSE 响应头改为**惰性提交**（第一次真正写数据时才 `newSSEWriter`），
  Anthropic 的 `message_start` 与 Responses 的 `response.created` 也延后到首个上游 chunk
  （或干净结束）才发 —— 首帧前的故障不再伪装成 200 的流内错误。
- 测试：`TestStreamSessionCommitPoint`（三种协议 × 提交前/后 + 空成功流）、
  `TestStreamPreCommitErrorBecomesHTTPError`（假上游 200 后首帧前断连 → 502 信封）、
  `TestStreamPostCommitErrorKeepsSSE`（首帧后断连 → 200 SSE + error 帧）。

**② 选号计划并入 sticky / 同号重试 / 出口冷却**（`internal/pool/pool.go`、`store`、`poolsvc`、`server/upstream.go`）
- `pool.PlanRoute(accounts, RoutePlan{Group, Sticky, RetrySame, AvoidCooling, RequireQuota, Cursor})`
  是唯一的路由计划（纯函数）：`retry_same`（优先、忽略冷却）→ `sticky`（被冷却排除则不在此档）
  → 常规轮询（`PlanOrder`：quota → fallback 档，失败数升序 + 游标轮询；先排除冷却出口，
  若会清空候选则放开冷却兜底）。
- `store.RouteCandidates` 在锁内读取游标生成计划、`AdvanceCursor` 仅在常规轮询命中后推进；
  `poolsvc.Route` 按计划顺序 `Acquire` 槽位并返回理由；`Pick`/`PickAvoidingFor` 委托给 `Route`，
  `openModel` 直接消费 `pool.RoutePlan{Sticky: s.Pool.StickyAccount(affinity), RetrySame, AvoidCooling, RequireQuota}`，
  不再在 handler/upstream 里各自判断粘性与冷却。
- 测试：`TestPlanRouteOrderAndFallback`、`TestRouteExplainsReasonAndRespectsBusy`；既有
  `PickAvoiding*` 回归用例全部原样通过（行为等价）。

**③ 审计脚本对账在并发流量下的收敛**
- `scripts/audit.py` 的 `--prev` 增量对账改为「重抓 metrics/stats/logs 三元组直到三处增量一致
  （最多 8 次、间隔 0.5s）」——线上有并发请求时单次抓取会错开 1 条（实测 v0.3.13 S2 第一次
  Δoutcomes=41 vs Δstats=40）。

**验证**
- 本地：`go test ./...`、`go vet ./...`、`scripts/lint.sh --no-test`、`scripts/coverage-gate.sh`、
  `ruff check scripts/audit.py` 全绿。
- 部署 v0.3.13（tag `v0.3.13`，镜像 digest `sha256:59c344ba…`）：`/healthz`
  `version=v0.3.13 / status=ok / ready=12 / canary_ok=true / models=35 / models_unavailable=[]`。
- 压测（`scripts/ab-load.mjs`，glm-5.3-flash）：CONC=8/TOTAL=16 → 16/16 200（p95 4.6s）；
  CONC=12/TOTAL=24 → 24/24 200（p95 4.7s）。
- 线上对账（S1 → 压测 → S2 `--prev`）：`checks: 10 FAIL=0 WARN=2`，
  `reconcile.total PASS（Δoutcomes=43 = Δstats=43 = Δlogs=43）`、`reconcile.failed PASS（0=0=0）`、
  `metrics.classes==dur_count PASS（70=70）`；WARN 仍是存量 model_not_found 27 / body_cap 重复 25。
- 上游目录同轮 34 → 35（`subq-savant-1.4` 重新上架），`docs/models.md` 已刷新（4 免费 / 31 付费）。

## 136. 2026-12-18 PR #17 移植：theos_exhausted 不再拦免费模型（v0.3.14）

**来源**：PR #17 `fix(pool): 免费模型不再被 theos_exhausted 账号拦截`（作者 dimorbit）。
原 PR 基于 v0.3.9，与 v0.3.12/v0.3.13 的规划器重构（`PlanOrder`/`PlanRoute`/`poolsvc.Route`）
冲突（`internal/pool/pool.go`），本轮按新结构移植并保留其两个修正点。

**问题**：上游 `theos_exhausted`（403，网关记成 `QuotaUntil`）只影响计量模型；免费模型
（`theosPerRequest=0`）不受影响。但旧 `Eligible` 无条件排除 `QuotaUntil` 未到期的账号，
一旦全部账号被标记，免费模型会在本地直接 502「全部账号均不可用」而不打上游。

**改动**
- `pool.Scheduler.EligibleForQuota(a, group, requireQuota)`：付费（`requireQuota=true`）保留
  `QuotaUntil` 避让；免费（`false`）忽略 `QuotaUntil`。`Eligible` 保持严格口径
  （粘性/PreferredAccount 等）。
- `pool.PlanOrder`：首轮仍严格（先用「未耗尽 + 有余额」账号）；免费模型的 fallback 档
  改按 `EligibleForQuota(a, group, false)` 取候选，忽略 `QuotaUntil`；付费模型无 fallback 档。
- `HasEligibleFor` 改用同一谓词（与选号同口径，「全忙」与「没号」不再打架）。
- `poolsvc.markResult` 成功时**不再清 `QuotaUntil`**：免费模型在耗尽号上成功不应抹掉付费
  模型的避让标记（否则下一个付费请求再撞 403）；标记随 `refresh_at` 过期 / `ClearQuotaExhausted` 清。
- 粘性/同号重试沿用严格口径（耗尽号不做首选，但免费模型仍可在旋转兜底档命中）。

**验证（用线上池两个负额度账号的真实数据）**
- 线上号池：`pwvjkhiq1hwz`（`c142913a50f12af3`，balance `-0.04773`）与
  `zupxzenogljb`（`f4c3e26c8cc7ab1b`，balance `-15.81422`），`refresh_at` 均在未来
  （`HasQuota=false`），`status=ok`。
- 新增服务端集成测试 `TestQuotaExhaustedAccountsUsingLivePoolData`：以这两个账号的真实
  记录（ID/名称/负余额/refresh_at）+ `QuotaUntil` 未到期构造号池，接假上游：
  - 付费模型（`paid-chat`）请求 → 非 200（本地 502「全部账号均不可用」），上游调用 **0 次**（避让生效）；
  - 免费模型（`free-chat`）请求 → **200**，上游调用 1 次（兜底档命中，PR #17 修复生效）。
- 规划器单测 `TestQuotaExhaustedStillPickableForFreeModels`（`PickFilteredFor` / `PlanOrder` /
  `PlanRoute` / `HasEligibleFor` 四个入口同口径）与 `TestMarkAccountSuccessKeepsQuotaUntil`。
- 线上观察：最近 1500 条请求日志（12:13–14:32 UTC）这两个负余额账号被选中 0 次 ——
  付费模型按 `HasQuota` 避开它们（当前线上流量几乎全是转付费的模型），符合预期；两号
  `status=ok`，未被标 error。
- 回归：`go test ./...`、`go vet ./...`、`scripts/lint.sh --no-test`、`scripts/coverage-gate.sh` 全绿。

## 137. 2026-12-19 例行扫描 + 上游目录摇摆 + v0.3.14 上线 + body cap 188 KB

**客户端**：`downloads.deepai.org/deepai-code/releases/latest.yml` 仍是 **0.3.60**
（`releaseDate` 2026-12-15T03:36:36Z，x64 `843,110,552 B` / `sha512 Z+7NQAFb…`、arm64
`813,817,608 B` / `FR2mh+hU…`，与条目 132 逐字节一致）→ 零变更；代码 `AppVersion 0.3.60` /
`LaneVersion 10` 已对齐，无需同步。

**线上扫描（12-18 22:38Z → 12-19 02:03Z 最近 2000 条日志 + 24h）**
- `/healthz`：`ready 12 / degraded 0 / blocked 0 / lane 10=10 / models 35 / encrypted /
  canary_ok=true`；`scripts/audit.py` 7 PASS / 1 WARN（`model_not_found` 2 条）。
- 24h access 19559 条：200×15319、**400×899**、404×4、502×2、408×1、401×1。
- 窗口内 200×1950 / 400×46 / 502×3 / 499×1：400 里 44 条 `body_cap`（197–210 KB > 196608）、
  2 条上游 `model_not_found`（`nemotron-3.5-lightning-free`，23:40:20Z 两个账号各一次）；
  3 条 502 + 1 条 499 全是 `glyph-cluster` 在 192–194 KB 上的流式请求（2 条「上游响应
  空闲超时（2m0s 无数据）」、1 条 `unexpected EOF`、1 条客户端取消）。
- 号池：12 账号全 `ok`；2 个负余额（`pwvjkhiq1hwz` −0.05、`zupxzenogljb` −15.81），其余 10 个
  31–50 Theos；4 条出口 8001–8004，`isp.oxylabs.io:8002` 被 WAF/VPN 冷却 1 次已恢复；
  签到阻塞推理 6 次/24h（`laoda0226` 一次 10s 超时、`migueladorno236` 2.0–2.6s ×4，p95=1s）。
- 404×4：某 OpenAI 兼容 UI 探测 `/v1/me`、`/v1/dashboard/billing/subscription`、
  `/v1/dashboard/billing/usage`、`/me`（未加 stub，按需再说）。
- canary：`nemotron-3.5-lightning-free` 24h 内 7 次 `not available on this endpoint`
  （10:11 / 10:26 / 11:41 / 11:56 / 13:12 / 14:17 / 21:34Z，每对后自行 `recovered`）；
  因不可用事实窗口 5m/2 次而 canary 15m 一次，canary 自身永远凑不够 2 次、不会触发降级
  （只有真实请求会）—— 属设计预期，但 `/healthz.canary_ok` 会跟着上游摆动。

**上游目录摇摆（新观察）**
- 02:03:43Z 一次后台目录刷新拿到的是「9 个 flash 模型（`glm-5.3-flash` / `gpt-6-luna` /
  `claude-haiku-5-5` / `deepseek-v4.1-flash` / `qwen-4-35b-a3b` / `minimax-m3.1-flash` /
  `muse-ember` / `mimo-2.6-flash` / `inkling-2-mini`）改回免费、免费 4 → **13** / 付费 22、
  默认 `glm-5.3-flash`、顺序改为免费块在前、`deepseek-v4.1-flash-fast` 改名
  `DeepSeek V4.1 Flash 1214 Ultrafast`」，实测 `glm-5.3-flash` 请求 200（临时 key 打完即删）。
- 但 02:10:12Z（v0.3.13 重启）与 02:18:36Z（v0.3.14 重启）两次拉取又都是「4 免费 / 31 付费、
  默认 `nemotron-3.5-lightning-free`」。同一网关、同一 `probeAccount` 路径 → 是上游侧
  目录灰度/摇摆，不是网关解析问题。
- 结论：**`docs/models.md` 不改**（仍以稳定的 4 免费 / 31 付费、默认 nemotron 为准），
  摇摆现象写进 `docs/limitations.md`；网关不做硬编码，目录一变 `theosPerRequest > 0`
  自动决定 `requireQuota`（付费避让 / 免费仍可调度）。

**v0.3.14 上线（修正一次「tag 已改但镜像未拉」）**
- `altr docker info` 显示 tag 已是 `v0.3.14`、但 digest 仍是 v0.3.13 的 `59c344ba…`，
  `latestDigest = 0d147ae…`、`updateAvailable=true`，`/healthz.version = v0.3.13`；
  根因：`deploy-altare.sh v0.3.14` 先前只 `altr docker set --tag v0.3.14`，平台侧 tag
  已相同就不再拉新镜像，版本门禁超时（5 分钟）。
- 处置：`altr docker redeploy deepaicode2api` → 6 轮轮询后 `/healthz.version = v0.3.14`，
  digest `0d147ae23ce7…`、`updateAvailable=false`、`deployedAt 2026-12-19T02:18:32Z`。
- 教训（已改脚本）：`scripts/deploy-altare.sh` 在 `altr docker set --tag` 之后加了一步 ——
  `altr docker info --json` 的 `updateAvailable=true` 时显式 `altr docker redeploy`；
  改完重跑一次 `deploy-altare.sh v0.3.14` 全流程 40s 完成、`/healthz.version=v0.3.14`、
  重启后 `context_body_bytes` 仍为 192512（设置落盘在 /data）。

**body cap 调到 188 KB**
- `POST /admin/api/settings {"context_body_bytes":192512}`（188 × 1024）→ 回读 `192512`，
  `body_cap_mode` 仍为 `reject`。代码默认仍为 `196608`（`store.DefaultContextBodyBytes`），
  只在线调整；`docs/limitations.md` 写明两者。
- 依据：24h `body_cap` 400 共 899 条（4.6%），窗口内 197–210 KB 占 2.3%；同时 3 条 192–194 KB 的
  `glyph-cluster` 没被拒、流式 2 分钟无数据后 502 —— 下调 4 KB 把「贴着上限拖死」变成
  「立刻 400 让客户端压缩」（400 文案已带压缩提示）。

**文档**
- `docs/limitations.md`：模型可用性/目录摇摆说明 + body cap 线上值 192512。
- `docs/changes.md`：索引表加 v0.3.14（部署）137 + 条目列表。

## 138. 2026-12-19 容器内出口池自愈循环 + PROXY_POOL_FILE 热重载（v0.3.15）+ 旧 VM 清理

**背景**：上一轮把 4 条 UR 新出口加入池（4 Oxylabs + 4 UR），但旧 VM 的 systemd timer 随
Altare 迁移已停用，容器内没有定时自愈；出口池变更仍靠改平台 `PROXY_POOL` 环境变量（重启网关）。
本轮把自愈循环搬进容器，并把池文件做成 mtime 热重载。

**改动**：
1. `Dockerfile`：最终镜像补 `python3` + `curl`，内置 `/usr/local/bin/pool-heal.py`。
2. `scripts/docker-entrypoint.sh`：
   - 设置 `PROXY_POOL_FILE` 时，若池文件不存在/为空则把 `PROXY_POOL` 按逗号/分号/换行播种进去
     （chown 10001:10001，0600），随后在启动网关前 `unset PROXY_POOL DEEPAI_REGISTER_PROXY_POOL`，
     让网关的 `LoadProxyPool` 真正读文件；mihomo 端口等待同时读取 env 与池文件。
   - 新增后台循环（不需要 systemd）：首轮延迟 `POOL_HEAL_INITIAL_DELAY`（默认 120s，线上暂设 60s），
     之后每 `POOL_HEAL_INTERVAL`（默认 1800s）以 `app` 用户执行 `pool-heal.py`，日志加 `[pool-heal]`
     前缀输出到 stdout（`altr logs` 可见）；仅在 `PROXY_POOL_FILE` 与 `UR_API_KEY` 均配置时启用。
3. `scripts/pool-heal.py`：路径/接口改为环境变量可覆盖（`PROXY_POOL_FILE`、`POOL_HEAL_POOLFILE`、
   `POOL_HEAL_LOCK`、`POOL_HEAL_TOPUP_MARK`、`POOL_HEAL_GW`、`UR_API_KEY`、`POOL_HEAL_LANE` 默认 10）；
   管理口令优先读进程环境；无 `/root/.sk` 时跳过 `curl_ok` 预筛，最终判活仍走网关 `admin checkin`。
4. 新增 `internal/server/assignpool_test.go`：验证改 `PROXY_POOL_FILE` 后 `assign-proxy` 热重载出新出口。
5. 线上配置：`PROXY_POOL_FILE=/data/deepaicode2api.pool.txt`、`UR_API_KEY`、`POOL_TARGET=8`、
   `POOL_HEAL_INITIAL_DELAY=60`；`PROXY_POOL` 保留作为池文件丢失时的首次播种来源。
6. 清理：旧 VM `liziai`（100.102.148.11）上 `deepaicode2api-poolheal.timer/service` 已不存在；
   残留的 `/root/pool_heal.py*`、`/root/__pycache__/pool_heal*.pyc`、`/root/.urkey`、`/root/.sk`、
   `/root/.skm`、`/root/.pool_topup_fail`、`/root/ur-screen.json` 已删除。项目本地清理 `.env`、
   `.ruff_cache/`、`scripts/__pycache__/`、`dist/`、`evidence/` 及 `exports/` 下过期的
   `ur-co-prod.json` / `ur-screen-*.json`（保留部署交接与凭据文件）。

**验证**：
- `go test ./...`、`scripts/lint.sh` 全绿；`pool-heal.py --selfcheck` 通过。
- tag `v0.3.15` → image.yml 多架构镜像构建成功；`deploy-altare.sh v0.3.15` 上线，
  `/healthz.version=v0.3.15`、`ready=13`、`degraded=0`、`blocked=0`、`lane=10`、`canary_ok=true`。
- 入口日志：`[pool] seeded /data/deepaicode2api.pool.txt from PROXY_POOL`、
  `[pool-heal] started (file=/data/deepaicode2api.pool.txt interval=1800s)`；
  `assign-proxy` 空 id 探测 `pool_size=8, in_use=8`。
- 首轮自愈（约 60s 后）：`池 8 账号 13 出口 8` → 8 条出口全部 `活` → `无需替换`。


## 139. 2026-12-21 扫描收口：pool-heal 认证出口 ekey 盲区 + 部署脚本控制面重试 + 文档/目录同步（v0.3.16）

**扫描发现**：
1. 线上 5 条带认证 SOCKS5 出口（`socks5://user:pass@204.143.92.30/36/38/39/40:5599`）绕过 `pool-heal.py` 网关判活：
   账号侧 `proxy` 存 `host:port`（无 scheme/无认证），`ekey()` 只剥 scheme 保留 `user:pass@` →
   `by_exit` 查不到账号；随后 `curl_ok()` 在容器内无 `/root/.sk` 时直接返回 True，这几条出口既不探也不报「活」，
   死掉会被当无主出口静默跳过（12-21 日志每轮只打 8 条「活」）。
2. `scripts/deploy-altare.sh` 的 `altr` 调用无重试：12-21 实测控制面偶发 `console.altare.gg EOF`，
   一次抖动会让 `docker set` 假失败，或跳过 2b 的 `redeploy` 判定后白等 5 分钟版本门禁。
3. 文档漂移：线上 `PROXY_POOL_FILE=/data/deepaicode2api.pool-v2.txt` 且池文件 13 条出口（4 Oxylabs + 4 UR + 5 SOCKS5），
   `docs/deploy.md` / `docs/config.md` / `docs/pool.md` / `exports/deploy-handover.txt` 仍写 `pool.txt` / 8 条；
   `docs/models.md` 的 `deepseek-v4.1-flash-fast` 名称仍写 `DeepSeek V4.1 Flash 1017 Fast`（线上为 `DeepSeek V4.1 Flash 1214 Ultrafast`）。

**改动**：
- `scripts/pool-heal.py`：`ekey()` 去掉 `userinfo@`（`rsplit("@", 1)[-1]`），`selfcheck()` 增加带认证 socks5 与账号 `host:port` 归一断言；docstring 池路径改线上实际值。
- `scripts/deploy-altare.sh`：新增 `altr_retry()`（3 次 / 间隔 2s），用于 `docker set`、2b 的 `docker info --json`、`docker redeploy`。
- 文档：`docs/deploy.md` / `docs/config.md` / `docs/pool.md` 同步 `pool-v2.txt`、13 条出口与 `POOL_TARGET` 为下限；`docs/models.md` 修正 `-fast` 名称；`exports/deploy-handover.txt` 刷新 12-21 状态与观测。

**复核（12-21）**：
- 客户端协议面：`latest.yml` 仍 `0.3.60`（releaseDate 2026-12-15T03:36:36.861Z），与 `internal/model/types.go` 的 `AppVersion=0.3.60` / `LaneVersion=10` 一致；线上 `/healthz` `lane=10 / lane_compiled=10 / lane_upstream=10 / lane_drift=0`、`proof=off`；本机安装的桌面端是 0.3.58（0.3.59 → 0.3.60 白盒复核结论见 `docs/recon.md`，无需重做）。
- 模型列表与计价：线上 `/v1/models` 35 条（4 免费 / 31 付费），`default=nemotron-3.5-lightning-free`；`models-diff.py` 四列零漂移，仅 `-fast` 名称一处已改；价格档 0.1 / 0.2 / 0.3 / 1 / 2 / 3 / 4 / 6 / 8 / 10 / 12 / 15 / 20 / 40 Theos/次，无 `theos_per_second`；`premier` 仅 31 个付费模型为 true；上下文 33 条 320k + `glyph-cluster` 256k + `claude-haiku-5-5` 95k；纯文本 7 条、接受图片 28 条；`gpt-6.3-astra` 是唯一 `api=openai-responses`。
- 线上状态：13 账号 / `ready=9`（4 个号当日额度用尽：2 负余额 + 2 零余额，`refresh_at` 05:34Z–08:37Z）/ `degraded=0` / `blocked=0`；`canary_ok=true`；`audit.py` 8 项 0 FAIL / 2 WARN；近 12h 2000 条日志里 502 约 145 条（7%，集中在流式 `deepseek-v4.1-flash`：unexpected EOF 与上游 2m 无首字节各半，属上游侧），400 多为 192512 B body cap。
- `scripts/lint.sh --no-test` 通过（含 pool-heal selfcheck）；`sh -n scripts/deploy-altare.sh` 通过；`drift-check.sh` 通过（客户端 0.3.60、目录 35 条一致）。

**部署（2026-12-21 07:36Z）**：
- tag `v0.3.16` → image.yml 构建成功（4m34s，amd64+arm64）；期间 Altare 控制面抖动（`console.altare.gg EOF`、新容器两小时未起，07:32 手动 `altr docker redeploy` 恢复 v0.3.15 后再切 `v0.3.16`），最终 `version=v0.3.16`、digest `9d10cbdf…`、`deployedAt 07:36:06Z`。
- 线上 `/healthz`：`accounts=13`、`ready=11`、`degraded=0`、`blocked=0`、`models=35`、`lane=10 / drift=0`、`canary_ok=true`、`encrypted=true`；`audit.py` 8 项 0 FAIL / 2 WARN；`drift-check.sh` 通过。
- `[pool-heal]` 07:37Z 首轮：`池 13 账号 13 出口 13` → 原有 8 条 + 5 条带认证 SOCKS5 全部 `活` → `无需替换`（ekey 修复生效实证）。
- 部署后复扫目录：上游下线免费 `subq-savant-1.4`、新增免费 `flint-v1.1`（ctx 262,144 / max 196,608 / 纯文本），仍 35 条（4 免费 / 31 付费）；已同步 `docs/models.md`，`models-diff.py` 零漂移。
- 残留小项：`pool-heal.py` 日志短标签新增 `short()`（只取 host，不再把 `user:pass@` 尾部写进日志）；该函数在 v0.3.16 标签之后提交，随下一版镜像生效（v0.3.16 的 5 条 SOCKS5 日志标签仍含凭据尾部 4 字符）。

## 140. 2026-12-22 例行扫描 + v0.3.17 上线（目录灰度摇摆复核 / pool-heal 日志脱敏生效）+ 文档同步

**扫描结果（线上 v0.3.16 / HEAD 297aa26）**：

1. **客户端与协议面零漂移**：`latest.yml` 仍 `0.3.60`（releaseDate `2026-12-15T03:36:36.861Z`），
   与 `internal/model/types.go` 的 `AppVersion=0.3.60` / `LaneVersion=10` 一致；`/healthz`
   `lane=10 / lane_compiled=10 / lane_upstream=10 / lane_drift=0`、`proof=off`、`encrypted=true`。
   无新客户端版本 → 无需重做白盒复核。
2. **上游目录灰度摇摆（两份变体交替）**：35 条模型，出现两份目录：
   - **A（4 免费 / 31 付费，`default=nemotron-3.5-lightning-free`）**：12-18 起线上常态；
   - **B（13 免费 / 22 付费，`default=glm-5.3-flash`）**：9 个 flash 档模型
     （`glm-5.3-flash` / `deepseek-v4.1-flash` / `qwen-4-35b-a3b` / `minimax-m3.1-flash` /
     `muse-ember` / `gpt-6-luna` / `claude-haiku-5-5` / `mimo-2.6-flash` / `inkling-2-mini`）
     重新标 0 Theos。12-22 实测序列：**01:36Z** 网关缓存已是 B；**06:40Z** 显式
     `POST /admin/api/models` 刷新仍是 B；**07:03Z** v0.3.17 重启后的启动探目录又回到 A。
   → 与 12-19 的摇摆同源，尚未落定；`docs/models.md` 按 07:03Z 线上当前值（A）记录，并在说明与
   `docs/limitations.md` 注明 B 变体。两份目录除计价 / 默认外逐字段一致，仅名称两处变化：
   `claude-sonnet-5-5` → `Claude Sonnet 5.6`、`claude-opus-5-5` → `Claude Opus 5.6`；
   字段并集不变、无 `theosPerSecond`、`gpt-6.3-astra` 仍是唯一 `api=openai-responses`。
   **网关代码无需改**：`theosPerRequest > 0` 自动决定计费选号（`requireQuota`），`default` 跟目录。
3. **线上运行**：13 账号 / `ready=9`（4 个号额度用尽：2 负余额 `-0.048` / `-15.81` + 2 零余额，
   `quota_fresh=13`、`quota_due=0`）/ `degraded=0` / `blocked=0` / `canary_ok=true`；
   `audit.py` 8 项 **0 FAIL / 2 WARN**（`logs.model_not_found` 2 条：`beam-contributor` 与
   `nemotron-3.5-lightning-free` 各 1 条 `not available on this endpoint`；`dup_body_400` 4 条）；
   近 ~19.5h 2000 条日志：200 1711 / 400 133 / 502 100（5%，低于上轮 7%；集中在流式
   `claude-haiku-5-5` 63 与 `gpt-6-luna` 21：unexpected EOF 58 + 上游 2m 无首字节 42）/ 504 13 / 499 43，
   400 仍以 192512 B body cap 为主（131）。`[pool-heal]` 每轮 `池 13 账号 13 出口 13` → 全部 `活` → `无需替换`。
4. **待发版小项（已随本轮上线带走）**：`pool-heal.py` 的 `short()` 日志脱敏已在 HEAD
   （`297aa26`）但不在 v0.3.16 镜像里，线上 `[pool-heal]` 标签仍含 SOCKS5 凭据尾 4 字符
   （如 `rSbW@204`）→ 打 v0.3.17 上线后生效。
5. 扫描过程中 Altare 控制面再次出现 `console.altare.gg EOF`（`altr docker env ls`），重试后恢复；
   GitHub API 在等 image 构建时也偶发一次 EOF。

**改动**：文档同步（`docs/models.md`、`docs/limitations.md`、`docs/changes.md`、
`exports/deploy-handover.txt` 观测段）；无代码改动（`pool-heal.py` 的 `short()` 与
`deploy-altare.sh` 重试已在 v0.3.16 之后提交，本轮只是随 tag 进镜像）。

**验证（v0.3.16 期）**：`models-diff.py` 对 B 目录四列零漂移（后改回 A 再复跑零漂移）；
`sh scripts/drift-check.sh` 通过；`scripts/audit.py` 8 PASS / 0 FAIL / 2 WARN；`lint.sh --no-test` 通过。

**发布与部署（2026-12-22）**：
- 提交 `77ea89d`（文档扫描）+ `0e5b2f2`（v0.3.17 版本号）→ tag `v0.3.17` 推送，image.yml 成功
  （digest `sha256:9326e9713b818d6c521f7ac0cdfbd5c6e0a9fd1a3182ccaad73e535ef2d3565e`）。
- `sh scripts/deploy-altare.sh v0.3.17`：`docker set` 已切 tag，脚本判定运行镜像落后触发
  `redeploy` 时平台回 `already deploying`（`altr_retry` 按约定当成功，由版本门禁兜底）；
  门禁通过：`altr docker info` status=live、digest 与 GHCR 一致、`/healthz.version=v0.3.17`。
- 重启后观测：`/healthz` `accounts=13 / ready=6（当日额度用尽号 + 重启后首轮付费探测）/ degraded=0 /
  blocked=0 / models=35 / default=nemotron-3.5-lightning-free / canary_ok=true / encrypted=true /
  quota_fresh=13 / quota_due=0`；`audit.py` 8 项 0 FAIL / 2 WARN（`model_not_found` 2、`dup_body_400` 4）。
- `[pool-heal]` 07:04Z 首轮：`池 13 账号 13 出口 13` → 13 条全 `活` → `无需替换`，标签已脱敏为
  纯 host（`ylabs.io` / `your.com` / `43.92.30`…），不再带 `user:pass@` 尾 4 字符（`short()` 生效实证）。
- 目录复查：启动日志 07:03:22Z `模型目录已更新：35 个模型，默认 nemotron-3.5-lightning-free`
  → 上游目录回到 A 变体（见上文第 2 点），文档已按 A 记录并注明 B 变体。
- 跟进提交（docs only，tag 之后）：把 `docs/models.md` / `README*.md` / `docs/api.md` 的默认模型与计价
  回正为 A 变体，并在 `docs/limitations.md` / 本条目记录 12-22 的 A/B 摇摆序列。

## 141. 2026-12-23 例行扫描：客户端 **0.3.61** 白盒复核（车道仍 10，只跟 `AppVersion`）+ 上游目录第三变体 C（39 条 / 17 免费 / 默认 glm-5.3-flash）+ 文档同步

**扫描结果（线上 v0.3.17 / HEAD 0f28e36，2026-12-23 07:16Z–07:25Z）**：

1. **客户端版本漂移并已白盒复核：`latest.yml` 0.3.61**（`releaseDate` 2026-12-22T05:17:38.189Z，
   x64 968,658,224 B / sha512 `19nM+YHY…`，arm64 811,593,512 B / `Qw4s13iC…`）。
   - **车道未变**：线上 `/healthz` `lane=10 / lane_compiled=10 / lane_upstream=10 / lane_drift=0`、
     `canary_ok=true`（`glm-5.3-flash`）；白盒解出 0.3.61 的 `DEEPAI_LANE_HEADERS` 仍是
     `Theos:"10"` + `Instance: randomBytes(16).hex`，逐字符与 0.3.60 相同。
   - **白盒 0.3.60 → 0.3.61**（x64 安装包下载 sha512 与 `latest.yml` 一致；解出 `app.asar` 22,824,926 B /
     2,345 文件、`server.asar` 262,984,078 B / 25,250 文件、`binCli-axFbL0sd.mjs` 12,057,317 B /
     1,232 个 `//#region`，对照 0.3.60 的 36,256,604 B / 294,124,224 B / `binCli-8M1oDADW.mjs`
     13,218,251 B / 1,506 区域；`t3codeCommitHash` `025c4d21e446` → `bb6cc44563b1`）：
     推理侧协议面**零变更** —— 6 个头（Theos / Instance / Machine / Check-In / Beacon / Proof）、
     端点集合、`laneProof.ts`（`--attest` helper 协议）、Proof 输入 `{n,a,m,i,v}` / `{n,b}`、
     机器指纹算法（固件 UUID / `/etc/machine-id` → sha256 hex）、
     `@earendil-works/pi-coding-agent` 的 `openai-completions` chunk（36,843 B / `3aae8673…`）
     全部相同；新增的只有协议面外的可选内容：beacon 尾部可选 `ad=<赞助位检查结果>`、
     `/gravity-display-proxy` 上的 `X-DeepAI-Code-Surface: cli`（终端 ad 模式，推理不发）、
     新端点 `/deepai_code/device/`（CLI 设备登录）与 5 个新 `src/deepai/*` 模块
     （`deviceSignIn` / `environmentCredential` / `headless` / `openCodeDeadline` / `wireDiagnostics`）。
     完整记录见 `docs/recon.md` 顶部 0.3.61 段。
   - **结论**：只跟 `AppVersion` → **`0.3.61`**（`internal/model/types.go`），`LaneVersion` 保持 10；
     `scripts/drift-check.sh` 恢复零漂移（CI 周一 drift 任务不再红）。
2. **上游目录第三变体 C（稳定 > 一次扫描窗口）**：`/v1/models` 39 条（**17 免费 / 22 付费**），
   `default=glm-5.3-flash`；07:16Z–07:19Z 连续三次拉取一致，`/healthz` `models=39`
   `default_model=glm-5.3-flash`、`models_unavailable=[]`。相对 docs 记录的 A 变体：
   - 9 个 flash 档（`glm-5.3-flash` / `deepseek-v4.1-flash` / `qwen-4-35b-a3b` /
     `minimax-m3.1-flash` / `muse-ember` / `gpt-6-luna` / `claude-haiku-5-5` /
     `mimo-2.6-flash` / `inkling-2-mini`）由 0.1–0.3 Theos 改回 **0**；
   - 新增 4 个免费模型：`mistral-5-nano`（Mistral 5 Nano，320k / 262,144）、
     `hy4-flash`（Tencent HY4 Flash，320k / 64,000）、`subq-savant-1.5`（SubQ Savant 1.5，320k /
     131,072，接替 12-21 下线的 1.4）、`ling-3.0-flash`（Ling 3.0 Flash，256k / 32,000，**纯文本**）；
   - 其余字段（名称、ctx、max、api、premier、input、reasoning）逐字段一致；`gpt-6.3-astra` 仍是
     唯一 `api=openai-responses`；无 `theosPerSecond`；付费档价格 0.3 / 1 / 2 / 3 / 4 / 6 / 8 / 10 / 12 / 15 / 20 / 40 不变。
   **网关代码无需改**：`theosPerRequest > 0` 决定计费选号，`default` 跟目录。
3. **线上运行**：13 账号 / `ready=11` / `degraded=0` / `blocked=0` / `encrypted=true` / `proof=off` /
   `quota_fresh=3–4` / `quota_due=0` / `proxy_cooling=0`；`audit.py` 8 项 **0 FAIL / 2 WARN**。
   近 ~18.7 h 2000 条请求日志：**200 1724 / 400 198 / 502 69 / 499 9**
   - 400：**176 条 body cap**（192512 B，客户端 claude-cli / deepseek-harness / copilot-agent-runtime
     的长会话，仍是最大的一类拒绝，占全部请求 8.8%）+ **22 条 `model_not_found`**
     （`beam-contributor` 19 条 + `nemotron-3.5-lightning-free` 3 条，集中在 12-22 13:42Z–16:47Z，
     当时目录把这些模型列为可用而上游端点不认；12-23 扫描窗口已不再出现，`models_unavailable` 现为空）；
   - 502：**3.5%**（上轮 5% / 7%），仍全是上游侧长流式行为：`unexpected EOF` 45 +
     上游 2m 无首字节 23 + 1 条传输错误；集中在 `deepseek-v4.1-flash` 21 / `gpt-6-luna` 19 /
     `claude-haiku-5-5` 12 / `qwen-4-35b-a3b` 10（都是 13 万–16 万 token 的长会话流式）；
   - 499 9 条（客户端主动取消），与上轮 43 条相比大降；`cost>0` 的请求 0 条（目录全免费阶段）。
4. **仓库健康**：`go test ./...` 全绿（22 包）；`scripts/lint.sh --no-test` 通过（含 pool-heal selfcheck、
   前端冒烟）；无新增 `shortcut:` 债。CI 最近 8 次（ci / image / drift）全 success。
   **待优化项（本轮未动）**：body cap 400 已连续两轮是第一大拒绝（8.8%，`context_body_bytes=192512`
   是上游 ~196 KB 静默砍头的保险值，降不动也提不了，只能靠客户端压缩历史 / 减少 tools）；
   502 3.5% 仍是上游长流式侧，网关无动作可做；两项都已在 `docs/limitations.md` 记录在案。

**改动**：`internal/model/types.go` `AppVersion` 0.3.60 → **0.3.61**（`LaneVersion` 不变；注释改写为 0.3.61 复核结论）；
文档 —— `docs/models.md` 按 C 变体重排 39 条（4 个新模型入表、9 个 flash 档改免费、
`glm-5.3-flash` 标为当前默认、纯文本列表补 `ling-3.0-flash`、计费段改为多变体说明）；
`docs/recon.md` 顶部补 0.3.61 白盒段；`docs/limitations.md` 摇摆段补 12-23 的 C 变体与
`model_not_found` 22 条；`docs/api.md` / `README*.md` 的默认模型与示例改 `glm-5.3-flash`；
`docs/changes.md` 索引 + 本条目；`exports/deploy-handover.txt` 观测段刷新。

**验证**：`models-diff.py` 对 C 变体四列零漂移（39 条 17 免费 / 22 付费）；
`audit.py` 8 项 0 FAIL / 2 WARN；`go test ./...` 全绿；`scripts/lint.sh --no-test` 通过；
`sh scripts/drift-check.sh` 客户端版本一致（0.3.61；未设 `GATEWAY_KEY` 跳过目录项）。

**发布与部署（2026-12-23，tag `v0.3.18`）**：
- 提交 `ca8e6fb` 推 main + tag `v0.3.18` → image.yml 成功（digest
  `sha256:4c275844cb09…48e1f5`）；`sh scripts/deploy-altare.sh v0.3.18`：`docker set` 已切 tag，
  `redeploy` 回 `already deploying`（`altr_retry` 当成功）但版本门禁随即通过，确认
  `altr docker info` status=live、digest 与 GHCR 一致、`/healthz.version=v0.3.18`。
- 重启后观测（07:58Z）：`/healthz` `accounts=13 / ready=9 / degraded=0 / blocked=0 / models=39 /
  default=nemotron-3.5-lightning-free / canary_ok=true（nemotron-3.5-lightning-free）/
  lane=10 / lane_upstream=10 / lane_drift=0 / encrypted=true / quota_fresh=13 / quota_due=0`。
- **目录在部署窗口内又摆了一次（已写进 docs）**：07:16Z–07:19Z 是变体 C（39 条 / 17 免费 /
  默认 `glm-5.3-flash`，当时按 C 提交了文档）；07:58Z v0.3.18 启动探测回到变体 D
  （39 条 / **4 免费 / 35 付费** / 默认 `nemotron-3.5-lightning-free`，9 个 flash 档恢复 0.1–0.3 Theos，
  4 个新模型 0.1）。`docs/models.md` 已改按 D 记录（新模型保留在表内），`docs/limitations.md`
  补 C→D 序列；`models-diff.py` 对 D 四列零漂移。
- 顺手修脚本默认地址：`scripts/drift-check.sh` 的 `GATEWAY_URL` 默认值还是已下线的
  `https://gw.liziai.cloud`（带 `GATEWAY_KEY` 跑必 SSL 失败，CI 因不设 key 才没暴露），
  `scripts/prefix-churn.mjs` 的 `GW` 默认值同病（`deepai-gw.liziai.cloud`）→ 都改指现网
  `https://deepaicode2api.go.altare.global`（`audit.py` 默认值已是现网）。
- 跟进提交：`docs: 目录 C→D 复核 + v0.3.18 上线记录`。`scripts/audit.py` 部署后复核 8 项
  0 FAIL / 2 WARN（logs 窗口 200 1735 / 400 189 / 502 65 / 499 10 / 403 1）；
  `scripts/drift-check.sh`（带 `GATEWAY_KEY`，默认地址已改）客户端 0.3.61 与目录 D 均零漂移。

## 142. 2026-12-25 例行扫描（零漂移）+ Oxylabs 出口过期换池 `pool-v3`

**扫描结果（线上 v0.3.18 / HEAD b4c60d4，2026-12-25 00:16Z–00:45Z）**：

1. **客户端 / 协议面零漂移**：`latest.yml` 仍 `0.3.61`（sha512 `19nM+YHY…`）＝ `AppVersion`；
   `lane=10 / lane_compiled=10 / lane_upstream=10 / lane_drift=0`、`canary_ok=true`。
2. **目录零漂移**：线上 39 条 / 4 免费 / 35 付费 / 默认 `nemotron-3.5-lightning-free`（D 变体），
   `drift-check.sh` 带 `GATEWAY_KEY` 双项一致。`go test ./...` 全绿、`lint.sh --no-test` 通过。
3. **线上运行 / 代理池事件**：`audit.py` 8 项 0 FAIL / 2 WARN（`model_not_found` 10、`dup_body_400` 7）。
   00:25Z 起 4 条 Oxylabs 出口（`isp.oxylabs.io:8001–8004`）CONNECT 返回 **HTTP 407**（套餐已过期，
   本机直连同样 407 `Basic realm="Oxylabs"`）：网关按设计「沿用全局出口」，该 4 个号（`laoda0226` /
   `lilimingming2233` / `lizi451203` / `migueladorno236`）的 `GET /deepai_code/theos` 随即 401、余额读 0。
   `pool-heal` 仍报 13 条全 `活` —— liveness 走网关 admin checkin，出口预检失败后兜底全局出口成功，
   出口被判活（**盲区**：407 这类出口认证失败在自愈循环里不可见）。
4. **请求侧**：近 7.7h 724 条 200 466 / 502 220 / 400 26 / 499 6 / 504 4 / 408 2；502 中 222 条是
   `deepseek-v4.1-flash` 流式（unexpected EOF 138 + 上游 2m 无首字节 81），集中在 12-24 23:00Z–12-25 00:30Z、
   单客户端 `AsyncOpenAI/Python 2.37.0` 的万级 body、分散 11 个账号 → 上游长流式行为；
   400 里 15 条 body cap + `nemotron-3.5-lightning-free` `not available on this endpoint` 10 条
   （`/responses` 4 条全挂、`/messages` 6 条，其余 13 条成功 → `/v1/responses` 不认该默认模型）。

**处置（配置层面，无代码改动）**：

- 新池 = 5 UR + 5 条带认证 SOCKS5（**去掉 4 条过期 Oxylabs，新增 `socks5://…@198.65.8.40:6997`**）。
  池文件内没有 API 可写（`files put` 到不了 `/data`、容器无 exec），按入口脚本的播种路径换文件：
  `altr docker env set deepaicode2api PROXY_POOL=<10 条> PROXY_POOL_FILE=/data/deepaicode2api.pool-v3.txt`
  → 重启播种（`[pool] seeded /data/deepaicode2api.pool-v3.txt`），旧的 `pool-v2.txt` 留在 `/data` 无人引用。
- 4 个失效出口上的号用 `assign-proxy` 显式重分配（`reassign:true` + `proxy`，避免 least-used 连点同一条）：
  `laoda0226` → 新 SOCKS5 `198.65.8.40:6997`、`lilimingming2233` → `204.143.92.36:5599`、
  `lizi451203` → `204.143.92.39:5599`、`migueladorno236` → `06h8phs25…:7143`。
- 复核：`/healthz` 13 账号 / 10 出口 / `ready=11` / degraded=0 / blocked=0 / quota_fresh=13 /
  canary_ok=true / lane_drift=0；`[pool-heal]` 00:41 首轮 `池 10 账号 13 出口 10` 全 `活`、`无需替换`；
  4 个号余额复探回到上游真实值（45/45/33；`migueladorno236` 上游 checkin 自身报 0）。

**遗留**：① `pool-heal` 对「代理层 407 但网关兜底全局出口成功」的出口判活盲区未修（本轮未动代码）；
② 13 号对 10 出口，3 条出口各带 2 个号（冗余比之前薄）；③ `/v1/responses` 上的 nemotron 400 未处理。

## 143. 2026-12-25 修 pool-heal 判活盲区：网关出口预检成为一等事实（`/admin/api/exits`）+ 自愈循环改判口径（v0.3.19）

**背景**：条目 142 里 4 条 Oxylabs 出口 CONNECT 407（套餐过期），网关按设计「沿用全局出口」，
账号 checkin 全部成功 → `pool-heal.py` 每轮报 13 条全「活 / 无需替换」，死出口留在池里、
4 个号一直走兜底。根因不是某一分支写错，而是**「出口死活」这件事在网关进程外不可见**：
预检结论只活在进程内缓存里（且只有 true/false，没有原因），外部能看到的只有账号 checkin，
而 checkin 走的是兜底路径。同一个盲区还连带三处：rotate 后只看 checkin 会假报「rotate 后复活」；
新候选 / 增补的 `probe_settled` 同样只判账号；容器里无 `/root/.sk` 时 `curl_ok` 直接返回
True，无主出口永远判活。

**改动（网关）**：
- `internal/proxy`：`EgressKey(raw)` 出口归一化键（去 scheme / 凭据、`host:port` 小写，
  与 `pool-heal.py` 的 `ekey` 同一个键）；`ProxyPool.Entries()`（副本）—— 没有它，网关只知道
  账号在用的出口，探不到池里还没分配的候选。
- `internal/server/proxyhealth.go`：`probeEntry` 记住失败原因 `err`；`record` 带 error；
  `state/snapshot/keys/failureCount` 输出快照（`exitState{proxy,ok,err,age_sec}`）；
  `probeProxy` 拆成 `probeExitNow`（同步可复用）+ `runProbe`（测试注入 `probeExitFn`）；
  `forceProbeExit`（强制重探，跳过 10 分钟 TTL）；`ProxyExitsFailed()`。
- 新端点 `/admin/api/exits`（`internal/server/admin_exits.go`）：`GET` 拿快照；
  `POST {"action":"probe"[,"proxy":"host:port"]}` 立刻重探单条 / 全部已知出口（并发上限 4，
  `WithoutCancel` 保证调用方断连也探完）。**只允许已知出口**（已探测 / 账号在用 / 代理池配置），
  拒绝任意 URL（管理口令不该变成内网探测器）；`proxy` 一律归一化 host:port，凭据不进响应。
- `/healthz` 与 `/admin/api/overview` 新增 `exits_failed`（`statusPayload` 单一来源）；
  `/admin/api/checkin` 每条结果带 `exit` 字段（账号成功但出口预检失败时一眼可见）。

**改动（`scripts/pool-heal.py`）**：
- `exit_snapshot(force_label, force)` / `probe_exits` 语义收进一个函数：读 `/admin/api/exits`，
  **端点缺失（旧版 / 回滚）返回 None，自动退回账号 checkin 口径**，行为与旧版一致。
- 判定逻辑拆成纯函数 `exit_is_dead` / `account_verdict` / `judge_exit`（`--selfcheck` 覆盖：
  407 + 账号成功 → 死；预检通过 + 账号失败 → 按旧口径细分；无预检结论 → 旧行为）。
  优先级：**出口预检失败 > 账号 checkin 结果**。
- `find_dead`：缺失结论时强制重探（无主出口也能判，替代容器里恒真的 `curl_ok`）；
  「全池出口预检失败」时先确认全局兜底路径还通（有账号 checkin 成功）才动池子，
  否则视为整体网络 / 上游故障本轮不动（防止把能用的池子清空）。
- `probe_settled(aid, label, ...)`：**出口预检 + 账号 checkin 两边都要通**才算复活，
  每次都强制重探（跳过 TTL）；rotate / 新候选 / 增补三处统一走它；新候选 / 增补的
  `assign-proxy` 改为带 `proxy=<新出口>`（不再依赖 least-used 恰好选中新候选）。

**测试**：`internal/server/admin_exits_test.go`（失败出口可查询且带原因/凭据不外泄、
强制重探绕过 TTL、未知出口 400、探全部已知出口覆盖池 + 账号、方法/action/坏 JSON、
checkin 结果带 `exit`）；`internal/proxy/proxy_test.go`（EgressKey 跨形态归一、Entries 副本）；
`pool-heal.py --selfcheck` 新增 10 条判据断言；`go test -race` 两个包全绿，
`lint.sh --no-test` 通过；覆盖率：`handleAdminExits` 100% / `exitKeys` 95.5% / `probeExitKeys` 91.7%。
本机对线上 v0.3.18（尚无新端点）跑了一轮 pool-heal（临时池文件）：日志
`网关未提供 /admin/api/exits（旧版），按账号 checkin 判活` → 13 条全活 → `无需替换`，池文件未改。

**发布与部署（2026-12-25，tag `v0.3.19`）**：
- 提交 `b68ef4a` → tag `v0.3.19` 推送，CI 与 image.yml 均成功（digest
  `sha256:c8edf49a48e0…52c3792d`）；`sh scripts/deploy-altare.sh v0.3.19` 上线。
- 上线复核：`/healthz` `version=v0.3.19`、`exits_failed=0`、13 账号 / ready=11 /
  degraded=0 / canary_ok=true / lane_drift=0；`GET /admin/api/exits` 10 条出口全 `ok`
  （凭据未进响应）；`POST {"action":"probe","proxy":"198.65.8.40:6997"}` 1.5s 返回新快照
  （日志 `出口代理可用`），未知出口 `169.254.169.254:80` 回 400；容器内 `[pool-heal]`
  01:12 首轮走新路径 `池 10 账号 13 出口 10` 全活 `无需替换`；本机再跑一轮 pool-heal
  （临时池文件）池文件零改动；`audit.py` 8 项 0 FAIL / 2 WARN（同前）。

## 144. 2026-12-25 二次扫描（38 条 / glyph-cluster 下线）+ 停用负余额号 + models-diff 漂移分级 / `--sync` + body cap WARN 只报未拒请求

**扫描（线上 v0.3.19 / HEAD f15616c，08:35Z–08:45Z）**：

- 客户端 `latest.yml` 仍 **0.3.61**（与 `AppVersion` 一致，零漂移）；`lane=10 / lane_compiled=10 /
  lane_upstream=10 / lane_drift=0`、`canary_ok=true`。
- **目录 39 → 38，`glyph-cluster` 下线**；同日仍在摇摆：08:36Z 拉取是 38 条 16 免费 / 默认
  `glm-5.3-flash`，08:40Z 回到 38 条 3 免费 / 35 付费 / 默认 `nemotron-3.5-lightning-free`
  （13 个 flash 档 0 ↔ 0.1/0.2）。`docs/models.md` 按 08:44Z 快照用 `--sync` 重写（只删了 `glyph-cluster` 一行）。
- 线上 `audit.py` 10 项 **0 FAIL / 2 WARN**（`model_not_found` 8、`dup_body_400` 159），
  跨快照对账三项相等。近 13.5h 2000 条日志：200 1050 / **502 595** / 400 330 / 499 18 / 504 4 / 408 3；
  502 里 **573 是 `deepseek-v4.1-flash`**，全部来自单客户端 `111.91.28.65`（AsyncOpenAI/Python 2.37.0），
  2m 空闲超时 405 + unexpected EOF 189，分散 12 个账号、p50 延迟 121s → 上游长流式行为，非网关/号池；
  400 里 body cap 322（>192512 B，okhttp 151 + AsyncOpenAI 85，qwen-4-35b-a3b 158 / claude-haiku-5-5 89）、
  `nemotron-3.5-lightning-free not available` 8（messages 4 / responses 4，默认模型端点问题，未动）。
- 号池：13 账号 / 10 出口，`exits_failed=0`、10 条出口预检全 ok、`[pool-heal]` 08:16Z 全活无需替换；
  `ready=9` / `quota_fresh=10` / degraded=0 / blocked=0。4 个号异常：`zupxzenogljb` 余额 **-15.81**（quota_age 1440s）、
  `liziwww235` / `ming49798` 余额 0 且 quota 20min 未刷新、`bharatarelli203` 当日额度用完（14:33Z 恢复）。
  `healthz.quota_due=0` 与 accounts 里 3 条 `quota_due=true` 同名不同义（6h `GuardStaleAfter` vs 15min `QuotaStaleAfter`），已记录未改。

**处置**：`zupxzenogljb` 用 `POST /admin/api/accounts {"action":"toggle","id":"f4c3e26c8cc7ab1b"}`
停用（enabled=false，账号仍在池里但不再被调度；它原先占用的出口 `…edge-7…:7143` 空闲）。

**改动**：

- `scripts/models-diff.py`：漂移分两级——**结构性**（增 / 删 / ctx / max）退出码 1、**计费**
  （只动 Theos/次）只报告退出码 0（`--strict-billing` 才失败），本轮 14 处漂移里 13 处是后者；
  新增 `--sync <快照> [docs/models.md]` 按快照重写表格（按 (Theos, ID) 排序，保留名称 / 说明，
  新增行标注「自动同步（日期，待补说明）」，写完提示改文档头部条数 / 默认模型）；
  新增 `--selfcheck`（分级 / 结构性判据 / sync 排序与保留说明 / sync 后零漂移）并接进 `scripts/lint.sh`。
- `scripts/drift-check.sh`：退出码注释同步（计费摆动不算失败）；
  `scripts/README.md` 补 `models-diff.py` 一行。
- `internal/server/reqlog.go`：body cap 已拒（400）的请求不再标 `BodyNearCap` 也不打
  「上游请求体接近静默截断阈值」WARN —— 扫描里 322 条 400 全在打这条「接近」告警（其实已拒）；
  `reqlog_test.go` 新增「已被 body cap 拒绝」子用例（400 + 不标 `BodyNearCap`）。
- `docs/models.md`：头部改成 12-25 08:44Z 观测（38 条 3 免费 / 默认 nemotron、glyph-cluster 下线、
  当日摇摆序列）、写明 `models-diff.py` 两级判据与 `--sync`、删掉 `glyph-cluster` 的 256k 说明。

**测试**：`models-diff.py --selfcheck` OK；`go test ./...` 全绿；`sh scripts/lint.sh --no-test` 通过
（pool-heal + models-diff 两个 selfcheck、前端冒烟）。`models-diff.py` 对 08:44Z 快照与同步后的文档零差异。

**发布与部署（2026-12-25，tag `v0.3.20`）**：

- 提交 `15b5bc4` → tag `v0.3.20` 推送，image.yml 成功（digest `sha256:eef60c1f1d92…0cf6f`）；
  `sh scripts/deploy-altare.sh v0.3.20` 上线（`/healthz.version=v0.3.20`、`lane_drift=0`、`exits_failed=0`）。
- **上线后新发现：默认模型 `nemotron-3.5-lightning-free` 被上游全端点拒绝**
  （`Model 'nemotron-3.5-lightning-free' is not available on this endpoint.`，chat / messages / responses
  实测均 400）—— 重启后进程内 `modelAvail` 事实表为空，canary 选了默认模型直接失败，`canary_ok=false`、
  `audit.py` 1 FAIL。而事实表的阈值是「5 分钟内 2 次失败才进入 10 分钟不可用窗口」，
  canary 机15 分钟一次、永远凑不到 2 次 → 不会自己降级（这是扫描里 P2-7 的同一根因，本轮未改代码）。
- **临时处置（配置）**：`POST /admin/api/settings {"fallback_model":"flint-v1.1"}` —— 实测
  `flint-v1.1` / `beam-contributor` 在当前目录免费且 chat / responses / messages 三端点都 200，
  `flint-v1.1` 是 2026-12-21 起长期免费、上下文 262k。设置后 `default_model=flint-v1.1`，
  09:28:46Z 下一轮 canary 通过（`canary_ok=true` / `canary_model=flint-v1.1`），`audit.py` 8 项 **0 FAIL / 2 WARN**。
  **待办**：上游修好 nemotron 后把 `fallback_model` 改回空（否则目录默认模型永远被钉在 `flint-v1.1`）；
  更具要的是修「单次 `not available on this endpoint` 不降级」的根因（阈值 `modelUnavailMinFails=2` +
  TTL 10 分钟 < canary 15 分钟周期）。
- 重启复核：/data 保留 —— `zupxzenogljb` 仍 `enabled=false`；10 条出口预检全 ok；
  `[pool-heal]` 09:14Z 轮死 1 条出口（`your.com` 一个）→ rotate 后复活；账号 ready=9 / degraded=0 / blocked=0；
  重启后 `quota_fresh` 在一段时间内为 0（额度快照需重新探测，未影响 ready）。

**续（同日，tag `v0.3.21`）：修 P2-7 根因 + `fallback_model` 改回空**

- **根因**（v0.3.20 重启后 canary 红）：`modelhealth.go` 的 `modelAvail` 要求「5 分钟窗口内
  2 次失败」才把模型记进 10 分钟不可用窗口；canary 每 15 分钟才一轮、每次只贡献 1 次失败，
  计数窗口早已过期 → 永远凑不够 2 次 → 默认模型不降级、`canary_ok` 永远 false。
  且 TTL 10 分钟 < canary 15 分钟周期，就算记上了也会在下一轮自检前悄悄过期。
- **改动**（`internal/server/modelhealth.go`）：`not available on this endpoint` 这类确定性拒绝
  **一次即事实**（删掉 5 分钟 / 2 次失败观察窗口与 `firstFail` / `fails` 字段）；
  不可用 TTL 10 分钟 → **45 分钟**（≥ 3 个 canary 周期）；任一次成功（含用户显式调用）仍立刻清零恢复。
  `defaultModelID` / `canaryModel` 跳过不可用模型的事实驱动降级不变。
- **测试**（`modelhealth_test.go`）：`TestModelAvailTwoFailsThenUnavailable` →
  `TestModelAvailOneFailMarksUnavailable`（一次失败即不可用、TTL 内保持 / 过期恢复、
  TTL > 15 分钟 canary 周期、`noteOK` 立刻清）；`TestModelNotFoundDegradesDefault` 改为单次 400 即断言默认降到 m2。
- **发布与处置**：`go test ./...` 全绿、`lint.sh --no-test` 通过 → tag `v0.3.21` 上线
  （`/healthz.version=v0.3.21`）；上游此时已恢复 `nemotron-3.5-lightning-free`（实测 chat 200）→
  `POST /admin/api/settings {"fallback_model":""}` 改回空，`default_model` 回到目录默认
  `nemotron-3.5-lightning-free`，canary 通过（`canary_ok=true` / `canary_model=nemotron-3.5-lightning-free`）。
