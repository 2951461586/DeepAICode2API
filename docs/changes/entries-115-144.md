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
2. **`docs/changes.md` 分卷**（7,682 行 / 492 KB → 185 行索引 + 4 个分卷 + 新卷）。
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
