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
