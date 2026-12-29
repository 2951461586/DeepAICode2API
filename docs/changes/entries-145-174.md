# 改造记录 · 条目 145–174

> [docs/changes.md](../changes.md) 的分卷之一（条目编号连续，跨卷引用按 `条目 N` 定位）。
> 全部条目的索引与「版本 → 条目」对照表在 [索引](../changes.md)。

---

## 145. 2026-12-29 线上扫描五项优化：Anthropic 超限文案、签到预算/日志保留、闲置出口、目录同步、健康拨测（v0.3.22）

**背景**：一次对线上（`v0.3.21`，live healthz + `evidence/audit-2026-12-29`）的例行扫描，
按影响排出五项可落地的优化。

**1）body_cap 400 的 Anthropic 文案（代码）**

- **实测**：最近 2000 条日志里 400 共 192 条（9.6%），**全部**是 body_cap（`body_bytes ≥ 192512`，
  中位 204,616 B、最大 7.4 MB）；来源集中在单一客户端：claude-cli 79、MiniMaxCode 25、
  hermes-proxy 21；其中 8 组是**同一请求体原样重试**（claude-cli 同 body 最多 4 次）。
  网关侧 `reject + context_length_exceeded + 提示` 本身是对的（回 `warn` 会静默砍头，issue #16）。
- **根因**：claude-cli（本机 2.1.280 白盒）用 `prompt is too long`（或 `capability_rejected: prompt_too_long`）
  判定上下文超限并触发自动压缩（`GT` / `QTn` / `tCn`，`d9e` 还用
  `/prompt is too long[^0-9]*(\d+)\s*tokens?\s*>\s*(\d+)/i` 解数字）；
  旧文案只有 `exceeds the context window` + `context_length_exceeded`，claude-cli 认不出 → 盲重试。
- **改动**：`internal/server/bodycap.go` 新增 `bodyCapError.anthropicText()`
  （`prompt is too long: <bytes> bytes > <limit> bytes maximum. …`，后面拼原双语说明）；
  `failurePolicy` 新增 `anthropicMessage`（只在 bodyCap 分支赋值）+ `anthropicMsg()`；
  `writeAnthropicUpstreamErr` 改用它。OpenAI 信封（`code=context_length_exceeded`）不变。
- **测试**：`bodycap_test.go` 的 `TestAnthropicRejectsOversizedBodyWithCode` 增加
  `prompt is too long:` 断言。

**2）线上运行参数（免发版，admin PATCH）**

- `checkin_block_ms` 0 → **2000**（文档 11-13 实测签到阻塞是首包延迟主因；24h 里 8 次
  「签到阻塞了推理请求」、最长 3.7s）。
- `log_keep` 3000 → **10000**（每日访问日志约 6600 条，`audit.py` 的 `limit=2000` 窗口只够
  ~7h，增量对账因此报 `reconcile.window_coverage` WARN）。
- 已用 `POST /admin/api/settings` 落地并复核返回。

**3）出口池：摘掉只绑停用号的闲置出口（代码）**

- **实测**：10 条出口全活、7 天零替换；但 `…edge-7…:7143` 只绑在已停用号 `zupxzenogljb`
  （负余额 -15.81）上，`/admin/api/exits` 里 `age_sec=1448`（24 min 未被重探）且 24h 内
  6 次 CONNECT 503/timeout，却仍被每 30 分钟白探一次、还占 UR client 名额。
- **改动**（`scripts/pool-heal.py`）：新增纯函数 `idle_exits(pool, accs)`（只绑停用号才算，
  无主出口是备用候选、不动）与 `drop_exit(url)`（池文件 + UR client 一并清，原来「无主死出口」
  的内联块复用它）；`main()` 在 `prune_orphans` 之后、`find_dead` 之前摘闲置出口，
  **仅在 `len(pool) > POOL_TARGET` 时**才摘（`POOL_TARGET=8` 仍是目标下限）。
- **测试**：`pool-heal.py --selfcheck` 增加 `idle_exits` 四个断言（停用号算闲置 / 启用号不摘 /
  无主不摘 / 混合池只摘闲置那条）。

**4）模型目录同步**

- 线上 `/v1/models` 飘到 42 条（16 免费 / 默认 `glm-5.3-flash`；新增
  `deepai-cyber-hug` / `-janitor` / `-nerd` / `-snack`），`docs/models.md` 还是 12-25 的 38 条。
- 用 `models-diff.py <快照> docs/models.md --sync` 重写表格。同步完 15 分钟后上游又摆了一次：
  `nemotron-3.5-lightning-free` 下线、13 个 flash 档回到 0.1–0.3、**41 条 / 2 免费 / 默认
  `beam-contributor`**（部署重启后的启动探测也是这份）—— 文档改按 06:14Z 的 41 条记录，
  06:01Z 的「16 免费」窗口写进 `models.md` 头部摇摆序列；同步后零差异。

**5）线上健康拨测（CI）**

- `scripts/drift-check.sh` 新增第 3 节：公开 `/healthz` 硬指标（`status=ok` /
  `canary_ok=true` / `ready>0` / `lane_drift=0`），任一不过退出码 1；
  `.github/workflows/drift.yml` 改走同一份脚本（每周一 02:00 UTC）。
- 动机：v0.3.20 重启后 `canary_ok=false` 没人看见；canary 是唯一一条端到端自检。

**发布与部署（2026-12-29，tag `v0.3.22`）**

- 提交 `9f7a627` → tag `v0.3.22` 推送，image.yml 成功（digest
  `sha256:3d88a438c055…7f828d`）；`sh scripts/deploy-altare.sh v0.3.22` 上线。
- 复核：`/healthz` `version=v0.3.22` / `status=ok` / `canary_ok=true`（age 6s）；`audit.py` **7 项 0 FAIL / 1 WARN**
  （`dup_body_400`）；`checkin_block_ms=2000` / `log_keep=10000` 重启后仍在。
- 出口池：重启后首轮 `pool-heal` 06:10Z 摘掉了闲置出口（`摘掉闲置出口（只绑停用号）`），
  同轮另一条意外 EOF 的出口 rotate 后复活；`/admin/api/exits` 现 **9 条全 ok / failed=0**。
- 真调验证：`/v1/messages` 发 200 KB 请求体 → 400，`message` 以
  `prompt is too long: 200101 bytes > 192512 bytes maximum.` 开头，`code=context_length_exceeded` 不变。

**跳过（记录在案，不改）**：502/504 的 1.95%（39 条全是 `stream=true`、中位 122s 的上游
2 分钟断流，limitations 已记录、拉长 `stream_idle_sec` 没用）；`ready 9/13` 与
`theos_exhausted 403 × 8`（零余额号免费额度耗尽，调度行为正确）。
