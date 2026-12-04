# 改造记录 · 条目 091–114

> [docs/changes.md](../changes.md) 的分卷之一（条目编号连续，跨卷引用按 `条目 N` 定位）。
> 全部 条目 1–114 的索引与「版本 → 条目」对照表在 [索引](../changes.md)。

---

## 91. 2026-11-27 线上入口迁移：`deepai2api.liziai.cloud` → `deepai-gw.liziai.cloud`（无代码变更）

**根因**：旧域名已停用（nginx 直接回 `410 Gone`），所有指向 `/v1` 的客户端配置、指纹脚本、
README 之外的文档示例都会 410 而不是 401/426 —— 这类失败不产生网关日志，排查时容易误判成「密钥错」。

**迁移后的入口**（2026-11-27 实测）：

| 路径 | 结果 |
| --- | --- |
| `/healthz` | 200，`version=v0.1.29`、`lane=8`、`lane_compiled=8`、`lane_drift=0`、`models=28`、`ready=17`、`status=ok` |
| `/` | 200（内嵌控制台；`/index.html`、`/console/`、`/admin/` 均 404，控制台只在根路径） |
| `/admin/api/version` | 需 `X-Admin-Password`；返回 `current=v0.1.29` / `latest=v0.1.29` / `update_available=false` |
| `/v1/models`、`/v1/chat/completions` | 无 key → 401 `缺少 API 密钥`（正常） |
| 旧域名 `/healthz` | **410 Gone**（nginx，非网关返回） |

**改动**：

1. `docs/model-fingerprint-2026-11-10.md` 的 `lmfpd` 复测命令换成新域名（可执行示例，必须能直接跑）；
2. 本文历史条目（§89 / §90 等）里的旧域名**保持原样**——那是当时的运行记录，改了就成了伪史；
3. 无代码变更：`DEEPAI_API_ORIGIN` / 客户端 base URL 都属于部署面，网关二进制与 `dist/` 产物不变。

**验证**：新域名 TLS 证书是 `*.liziai.cloud` 通配符（有效期至 2027-01-25），Cloudflare 边缘正常
返回 `X-Request-Id`；`/admin/api/keys` 只剩 `liziai-deepai`（303,212 次请求，最后使用 2026-11-27）。

---

## 92. 2026-11-27 线上 400 归因 + 请求日志补 UA/IP + `liziwww235` 降权

### 92.1 现象

迁移后第一轮体检（09:30–09:36 UTC+8）：`/admin/api/accounts` 全绿（17/17 ready，blocked 0，
quota_fresh 17，lane 8 = 编译 8 = 上游 8），但请求日志里 4xx 占 **10.8%**，且**全部是上游 400**。

| 调用族 | 窗口 | 400 / 总 | 特征 |
| --- | --- | --- | --- |
| `/v1/responses` | 46 min | **98 / 997（9.8%）** | `prompt_len` p50 **1.63M** 字符、`messages` 100+ 占 55/98、`body_bytes` 255 KB–2.14 MB |
| `/v1/messages` | 约 90 min 前 | 3 条 | `messages` **714–723**、`prompt_len` 2.83–2.86M、`body_bytes` 2.87 MB |
| `/v1/chat/completions` | 同窗口 | 0 / 2 | 正常（`messages` 1） |

上游回的文案统一是 `This conversation exceeds the context window. Compact it to continue.`，
进程内累计 `gateway_upstream_errors_total{code="context_length_exceeded",status="400"}` = **686**。

**判定：网关没丢历史、也没砍请求**（`messages` 与 `body_bytes` 都是客户端真实发出的规模），
是调用方把整段历史无压缩地重发，撞了模型窗口。两次是**同一段超长对话被反复重试**
（98 条 400 只有 54 个不同 `prompt_len`），代价是每次白等上游 2–44 s。

### 92.2 为什么当时说不清「是哪个客户端」

`store.LogEntry` 只有体积、消息数、账号、模型——能证明「发了多大」，证不了「谁发的」。
线上只有一把密钥（`liziai-deepai`），下游是一组共用它的客户端，网关侧无从区分。

**改动**：`LogEntry` 新增两个脱敏字段，9 处 `newReqLog` 调用统一挂 `.withClient(r)`：

| 字段 | 取值 | 说明 |
| --- | --- | --- |
| `ua` | `User-Agent` 前 120 字符 | SDK 常写死成一个值，是线索不是身份 |
| `ip` | `CF-Connecting-IP` → `X-Forwarded-For` 首段 → `RemoteAddr` | 线上是 CF → nginx → 网关，`RemoteAddr` 只会是回环/边缘地址 |

单测 `TestReqLogRecordsClientIdentity` 锁死三条回退路径、120 字符截断与 `nil` 请求。
**这份代码需要重新部署才生效**（`sh scripts/deploy.sh <tag>`），部署后同类问题可直接在
`/admin/api/logs` 里按 `ua` / `ip` 归因。

### 92.3 429：`liziwww235` 降权（可回滚）

429 在上游是**账号级**限流。46 分钟窗口内 5 条 429 的分布：`a0c967a1…`（= `liziwww235`）3 条、
`b1a1df81…` 1 条、`ccab41c2…` 1 条；`liziwww235` 的 `last_err` 也正是这条文案，且它是池里唯一
`last_verified=0` / `email` 为空 / `source=oauth` / `registered_at=0` 的账号（`failures=1`）。

住宅出口无法在网关侧新开（`PROXY_POOL` 是部署面输入），所以选**降权**而不是换出口：

```bash
# 已执行：迁到不透量给 default 分组密钥的独立分组（立即生效）
POST /admin/api/accounts {"action":"set-group","id":"a0c967a16714141b","group":"throttled"}
# 回滚（观察 30–60 min 不再出现 429 后建议执行）
POST /admin/api/accounts {"action":"set-group","id":"a0c967a16714141b","group":"default"}
```

结果：`{default: 16, throttled: 1}`；`/healthz` 仍是 `accounts=17, ready=17`（就绪数是分组无关的）。
**代价**：这把 207 Theos 暂时不参与调度——是一次可观测性实验，不是长期结论。

### 92.4 负余额三号：等 `refresh_at` 再复探

| 账号 | 余额 | `refresh_at`（UTC） | 处置 |
| --- | ---: | --- | --- |
| `zupxzenogljb` | −15.81422 | 2026-11-27T05:39:07Z | 到时复探，仍负则按账号级异常处置 |
| `pwvjkhiq1hwz` | −0.04773 | 2026-11-27T02:40:14Z | 同上 |
| `yvbeghihag6wvjd@lmoir.com` | −13.89402 | 2026-11-27T09:57:13Z | 同上 |

三个号的 `granted` 都是 `0.00000`（grant 未到）。`upstream.go` 在额度陈旧时会在请求路径上
自动复探（`quota_due=true` 时触发），所以 **不必手工干预**；到时直接看 `/admin/api/accounts`
的 `theos.balance` 即可。复探单号用 `POST /admin/api/checkin {"id":"<id>"}`（注意：该接口是
**真实签到**，会消耗 nonce，不是只读）。

### 92.5 未做的

- `body_cap_mode` 仍是 `warn`：`reject` 会在选号前直接回 400，省掉上游那 2–44 s，但同一窗口里
  也有 2.3 MB 的请求成功过（200），切之前需要先确认调用方来源（正好等 UA/IP 字段部署后的数据）。
- 签到预算（615 次里 63 次超时、p95 = 5 s）保持 §90.6 的待办口径，本轮未动。

---

## 93. 2026-11-27 缓存命中率口径拆账 + 5xx 同号重试

### 93.1 起因：60–70% 是不是统计错了

先做四项交叉校验，结论是**算术没错**：

| 校验 | 结果 |
| --- | --- |
| 分子分母同窗口 | 控制台主值 `day_cached_tokens / day_tokens_in`、tooltip `total_cached_tokens / total_tokens_in`，各自同窗口（`store.go` 里特意写了「累计值不能与当日值混算」的警告） |
| 用原始日志复算 | 最近 500 条中 456 条 200：`4,137,577 / 6,014,193` = **68.8%**，与接口今日 66.7%、累计 60.7% 同量级 |
| 数据完整性 | `cached > tokens_in` 的条目 0 条；200 但 `tokens_in=0` 的 0 条；`tokens_in/prompt_len` p50 = 0.30（≈3.3 字符/token） |
| 结构合理性 | 单请求命中率 p50 58% / p90 98%；按历史长度单调递增（msgs=1 → 20%，2–9 → 62%，10–49 → 70%，100+ → 80%）——统计错位不会长出这种结构 |

真实构成（同窗口）：

| 分组 | 请求 | prompt token | 命中率 |
| --- | ---: | ---: | ---: |
| `cached_tokens = 0` | 149（33%） | 1,244,732（20.7%） | 0% |
| `cached_tokens > 0` | 307 | 4,769,461 | **86.8%** |

即：**33% 的冷请求吃掉了 66% 的未命中 token**。冷请求按「距上一条同模型、同规模请求」
再分：< 60 s 占冷 token 57%（多为新会话首轮）、60–300 s 占 9.5%、**> 300 s 占 16.5%
（上游前缀缓存 TTL 过期）**、窗口内无前序占 16.9%。

同一段长会话内部是稳定的：`msgs` 130→143 那一串命中率 98.9 / 99.8 / 92.3 / 82.3 /
99.4 / 100%，只有两处断崖——`msgs=141, gap=376 s`（TTL 过期）与 `msgs=208, gap=3 s`
（3 秒就冷，只可能是换号或前缀被改）。**这正是本节两处改动的依据。**

### 93.2 改动 A：命中率拆成「读 / 写 / 全新」

| 层 | 改动 |
| --- | --- |
| `gateway.ParseUsage` | 新增 `CacheWriteTokens`，收 `cache_creation_input_tokens`（上游实发形态）与 `*_tokens_details.cache_creation_tokens` 两种写法；与 `CachedTokens` 严格分开 |
| `store.LogEntry` | 新增 `cache_write_tokens` |
| `store.Stats` | 新增 `total_cache_write_tokens` / `day_cache_write_tokens`，`Record` 累加、跨天清零 |
| `server.reqlog` | 落盘时带上该字段 |
| 控制台 KPI | 命中率 tooltip 改为「读 / 写 / 全新 / 入（累计命中 …）」 |

这样「新会话首轮把前缀写进缓存」与「本该命中却 miss」在界面上不再同形——前者是命中率的
结构性上限，后者才是要修的问题。

单测：`TestParseUsageCarriesCacheWriteTokens`（三种形态 + 读写不混）、
`TestRecordAccumulatesCacheWriteTokens`、`TestDayCacheWriteTokensResetOnNewDay`。

### 93.3 改动 B：5xx 改「同号重试一次」，保住前缀缓存

`openModel` 的重试循环此前「重试必须换号」。换成号等于整段上下文重新冷启动
（日志里换号那两次命中率直接 0%），而 502/503/504 多半只是边缘与上游之间抖一下。

- 新增 `sameAccountRetryable`：500/502/503/504 → 同号重试；429 / 403 / 400 / 426 不适用
  （账号级或请求级语义，同号重试只会白等）；
- 循环里加 `retrySame`：同号重试时 `avoid = nil`，允许该号在出口刚被冷却时改走全局出口
  （「换路不换号」）；每个号本轮最多一次；
- 传输层失败（连不上 / 断流）同样先同号重试一次。

单测：`TestSameAccountRetryable`（边界表）+ `TestOpenModelRetries5xxOnSameAccount`
（端到端断言两次上行请求的 `Api-Key` 相同——换号会直接让这条断言失败）。

### 93.4 改动 C：客户端前缀契约写进 README

前缀缓存按**字节前缀**匹配，网关无法替客户端稳定它。README §七 补了四条：
system/tools 字节级稳定、同一会话固定 `prompt_cache_key`/`X-Session-Affinity`、
空闲超过 TTL 后不要指望命中、重试留同号（对应 §93.3）。

### 93.5 未做

- `body_cap_mode` 仍是 `warn`（见 §92.5）；
- 日志里还没有 `affinity` / 前缀指纹：要量化「客户端是否真的固定了前缀」，需要
  再加两个短哈希字段（`affinity` + `prefix`），留到下一轮。

---

## 94. 2026-11-27 前缀抖动可量化：`affinity` / `prefix` 指纹进日志

### 94.1 要回答的问题

§93 把命中率拆成「读 / 写 / 全新」之后，还剩一个内部矛盾说不清：同样是 0 命中，

- **A. 客户端每轮重写 system / tools**（前缀变了，缓存必然 miss）——客户端侧要修；
- **B. 前缀稳定但换了账号 / 空闲超过上游 TTL**（缓存分区换了）——网关/网络侧。

日志里只有体积、消息数与（§92 加的）UA/IP，两种原因长得一模一样。

### 94.2 改动

| 层 | 内容 |
| --- | --- |
| `server/request.go` | 抽出 `prefixDigest(payload)`（模型 + system/developer 消息 + tools，**不含对话正文**）；`sessionAffinity` 与新增的 `prefixFingerprint` 共用这一份摘要，保证「派生的 `aa1-…`」与「日志里的 `pf-…`」指向同一段前缀 |
| `store.LogEntry` | 新增 `affinity`（会话粘性标识，落盘截 64 字符）与 `prefix`（`pf-` + 8 字节 hex） |
| `server/reqlog.go` | `withHistory(payload)` 顺手算前缀指纹；新增 `withAffinity(a)`；chat / responses / messages 三处落盘时挂上 |
| 控制台日志页 | 新增「会话」列：`aa1-3f2a… / pf-9c11…`，完整值与判读说明放 title |
| `scripts/prefix-churn.mjs` | 拉 `/admin/api/logs` 按 affinity 分组，输出 churn（1 − 最常见前缀占比）、每个会话的前缀数、稳定组 vs 抖动组的命中率 |

判读规则（脚本末尾也会打印）：

```
同一 affinity 下多个 prefix   → A：客户端在改 system / tools
同一 affinity 下只有一个 prefix → B：换号或上游 TTL 过期
```

### 94.3 单测

- `TestPrefixFingerprintTracksCacheablePrefix`：只增长用户轮次 → 指纹不变；tools / system 改一字节 → 指纹变；`affinity[4:] == prefix[3:]`（同一摘要）；裸请求两个都为空；
- `TestReqLogRecordsSessionFingerprints`：两条指纹进日志、affinity 落盘截断到 64 字符。

### 94.4 生效与用法

```bash
# 部署包含本改动的版本后：
ADMIN_PW=... node scripts/prefix-churn.mjs
GW=https://deepai-gw.liziai.cloud ADMIN_PW=... LIMIT=500 node scripts/prefix-churn.mjs
```

- 老日志没有这两个字段：脚本会直接提示「部署后再来」，不会给出误导性的 0%；
- 字段都是短哈希/截断串，不含正文；`affinity` 本身就是要发给上游的 `X-Session-Affinity`，不是新泄露面。

---

## 95. 2026-11-27 上线 `v0.1.29-1693b20`（二进制热替换）+ 上线前后的 429 风暴

### 95.1 部署方式

网关跑在 Altare workstation `dev`（不是 hermes 的 docker），镜像是私有 GHCR
`ghcr.io/2951461586/deepaicode2api:v0.1.29-altare`。本机没有 docker，也没有 GHCR 推送凭据，
所以这次不重建镜像，改为**只读 bind mount 覆盖镜像入口**：

| 步骤 | 内容 |
| --- | --- |
| 构建 | `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w -X main.version=v0.1.29-1693b20"` |
| 传输 | `altr ws cp`（走 guest agent，base64，3.5 MB gzip 约 3 分钟；直接传 8.4 MB 会超时） |
| 校验 | 两侧 `sha256` 一致（`cb0ac5ee…9293fa`），`-version` 输出 `v0.1.29-1693b20` |
| 落地 | `/opt/deepaicode2api/bin/deepaicode2api-1693b20`（755），`start.sh` 备份为 `start.sh.bak-20261127` |
| 起容器 | `start.sh` 在 `-x "$BIN"` 时追加 `-v "$BIN":/usr/local/bin/deepaicode2api:ro`，镜像与数据卷都不动 |

回滚：把 `BIN` 指回上一版（或让文件不可执行），`sh /opt/deepaicode2api/start.sh` —— 立即回到镜像自带二进制。

### 95.2 上线校验

| 项 | 结果 |
| --- | --- |
| `/healthz` | `version=v0.1.29-1693b20`、`lane=8`/`lane_compiled=8`/`lane_drift=0`、`accounts=17`、`ready=17`、`models=28`、`machine_ready=true` |
| `lane_upstream` | 重启后先是 `0`（探针未跑），首个请求后回到 `8` |
| 冒烟 | 临时 key 打 `/v1/chat/completions`：200 / TTFB 2.63 s / `tokens_in=294`、`cached_tokens=132`；key 用后即删 |
| 新字段 | 同一条日志里 `ua=pi-deploy-smoke/1.0`、`ip=104.194.8.36`（CF-Connecting-IP）、`affinity=aa1-bff7f721f2c1d534`、`prefix=pf-bff7f721f2c1d534`（同源摘要，符合预期） |
| 进程指标 | 重启后 `2xx=22`、`4xx=0`、`5xx=0` |

### 95.3 上线前的一段 429 风暴与下游断流（与本次部署无关）

时间线（UTC）：

| 时刻 | 事件 |
| --- | --- |
| 02:08–02:19 | 零散 429（每分钟 1–3 条） |
| 02:20–02:32 | **429 风暴**：153 条，峰值 02:30 的 27 条/分钟；跨 6+ 个账号（`zhuhaoyi181` 31、`xiaoming` 26、`liziyy235` 16…），模型集中在 `deepseek-v4.1-flash` 86 / `glm-5.3-flash` 33 |
| 02:38 | 网关最后一条真实请求（499，`minimax-m3.1-flash`，128 s 客户端取消） |
| 02:44 | **本次部署**（此后只有一条冒烟请求） |

也就是说**下游在部署前 6 分钟就已经没有流量**，部署不是断流的原因。旁证：

- sub2api 侧 40 分钟状态分布：`200×1193`、`401×885`（扫描器噪声）、`429×392`（其中绝大多数是
  `ingress_reject_reason=invalid_auth_rate_limited`，**sub2api 自己的无效密钥限流**，不是上游 429）、
  `503×173`（池空）、`502×107`、`500×80`；
- sub2api 的两个账号（3696 / 3697）在 DB 里 `status=active`、`schedulable=t`、
  `temp_unschedulable_until` 为空、`rate_limit_reset_at` 已过期，`last_used_at` 分别停在
  02:38:14 / 02:36:27 —— 不是被冷却掐掉的，是**没有请求可发**；
- 两个账号的 `base_url` 仍指向 `https://deepai-gw.liziai.cloud(/v1)`，`header_override_enabled=true`。

**对 429 风暴的推断**：上游的 429 文案是账号级「Requests are temporarily limited」，但同时命中
6+ 个账号，更像是**出口 IP 集中**触发上游全局限流——重启前的日志里确有多条
`出口代理探测失败（沿用全局出口）… 出口被上游拦截（HTTP 403，HTML 错误页）`，那些账号会退回
VM 的全局出口，等于把十几个账号的流量压到同一个 IP 上。重启后 `proxy_cooling=0`（17 个出口全部探测通过），
这一条件暂时不存在。

### 95.4 清理（2026-11-27）

迁移后 hermes 上留下的旧部署痕迹已删：

| 对象 | 大小 | 判定依据 |
| --- | --- | --- |
| `/etc/deepaicode2api.env` | 371 B | 旧本机部署的机密文件；`cron` / `systemd` / 容器 / 进程四处都查过，无引用；容器早已迁到 workstation，留着只是把口令摊在第二台机器上 |
| `/root/DeepAICode2API` | 33 MB | 11-25 的旧代码副本（`.git` 停在 `2ca9d89`），工作区干净、仓库在 GitHub 与 workstation 都有，唯一独有内容是里面的 `.env`（同样 shred） |

**保留**：`/root/deepaicode2api-altare-runbook.md`、`/root/altare-migration-runbook.md`（迁移手册，
排查时要回头看）；workstation 上的 `start.sh.bak-20261127`（419 B，是目前唯一的秒级回滚路径，
等新版本观察过一段时间再删）。

workstation `dev` 侧的清理**已执行**（2026-11-27 03:5x UTC，先 `altr ws restart dev` 把挂掉的
guest agent 恢复：VM 重启 ~30 s，容器 `--restart unless-stopped` 自动拉起，bind mount 仍在，
`/healthz` 复验 `v0.1.29-1693b20`）：

| 对象 | 结果 |
| --- | --- |
| 构建缓存 | `docker builder prune -a -f` → **621.2 MB** |
| 构建基础镜像 | `golang:1.24-alpine`（395 MB）+ `alpine:3.20`（12.2 MB）→ 删；运行中的 `v0.1.29-altare`（27.4 MB）与它的层不受影响 |
| 旧网关镜像 | **本来就没有**（`docker images` 只有运行中的一个），无需处理 |
| 旧二进制 | 只有 `deepaicode2api-1693b20` 一个，无残留 |
| 陈旧数据 | `data-logs.jsonl.1`（8.4 MB 轮转日志）+ `.deepaicode2api-data-sticky.json.tmp-*`（重启时的半成品）→ 删；数据目录 10.5 MB → **2.3 MB** |

合计回收约 **1.03 GB**。保留：运行中的镜像、当前二进制、`start.sh.bak-20261127`（回滚）、
`proxy_pool.txt`、四个数据文件。

**未完成**：`altr ws set dev --auto-stop off` 一直返回 `The workstation host didn't answer`
（`ws exec` 间歇可用、`ws set` 稳定失败，`--json` 也只给出同一句），所以 `Auto-stop: 2h idle`
仍是平台默认值。影响：连续 2 小时无请求会被自动关机。当前流量足够不会触发，等 agent 稳定后
重试或从 console 的浏览器桌面改。

命令备查（恢复后可直接跑）：

```bash
# 只保留在用的镜像
KEEP=ghcr.io/2951461586/deepaicode2api:v0.1.29-altare
docker images --format '{{.Repository}}:{{.Tag}}' | grep '^ghcr.io/2951461586/deepaicode2api:'   | grep -v "^$KEEP$" | xargs -r docker rmi
docker image prune -f
# 只保留当前二进制
ls -1 /opt/deepaicode2api/bin/deepaicode2api-* | grep -v '1693b20$' | xargs -r rm -f
rm -f /opt/deepaicode2api/bin/*.gz
# 数据备份先看再删（不要动 data.json / -sticky.json / -stats.json / -logs.jsonl）
ls -la /opt/deepaicode2api/data
```

### 95.5 待办

- 观察 02:50 UTC 之后流量是否自然恢复（用户侧退避通常 10–30 分钟）；
- 若 429 风暴复现，先看 `proxy_cooling` 与出口探测失败数：全局出口集中是已知放大器；
- sub2api 侧对 5xx/429 的退避与重试策略值得单独调（本轮 502×107 + 500×80 放大了用户感知）。

---

## 96. 2026-11-27 全量 28 模型指纹一轮（fpd）

用 `npx lmfpd@latest` 对线上 28 个模型各做一轮数字指纹，明细见
**`docs/model-fingerprint-2026-11-27.md`**（含完整表格、方法、局限）。

三条技术结论值得留档：

1. **必须流式 + `-e low`**：这些模型都是推理模型，上游把 completion 硬顶在
   **8192**（`completion=8192 / reasoning=8192 / content=""`、`finish=length`）；
   不降推理强度时 323 个整数的挑战必然被推理吃光预算，样本直接失败。
   非流式还会撞 Cloudflare 的 100 s 上限（实测 `HTTP 524`）。
2. **`gpt-6-astra` 只支持 `/responses`**：走 chat 会回
   `400 Model 'gpt-6-astra' is not available on this endpoint`。
3. **6 个 flash 族模型指向同一个候选 `gemini-4-carbon`**（置信度 0.47–0.86），
   只有 3 个家族对齐（qwen / mimo / claude-opus）。但参考库版本已换
   （`reference_sha256 7d775ce2…`），与 11-10 / 11-25 两轮**不可直接对比**——
   那两轮 `glm-5.3-flash` 指向 grok 家族，本轮指向 `gemini-4-carbon`。

花费：付费 16 个模型用 `--count 1`（每模型 1 次请求），合计 **185 Theos**；
若用 `--count 3` 是 555，因此付费组只有排名、没有置信度。

采集用临时 key，结束后已删（`/admin/api/keys` 只剩 `liziai-deepai`）；采集期间
线上无 5xx，`fallback_total=0`。

---

## 97. 2026-11-27 协议面复核：指纹漂移不是缺头造成的

被质疑的因果链是「网关缺请求头 / 缺协议模块 → 上游换路由 → 模型指纹漂移」。逐项核对后
**不成立**，证据分两层。

### 97.1 协议面逐项对照（桌面端 0.3.52 vs 网关）

| 元素 | 结果 |
| --- | --- |
| `Api-Key` / `Content-Type` / `X-DeepAI-Code-Theos` / `-Machine` / `-Instance` / `X-Session-Affinity` | 全在（`commonHeaders` + `OpenModel`） |
| `user-agent: node` / `accept: */*` / `accept-language: *` / `sec-fetch-mode: cors` | 全在（`desktopInferenceHeaders`） |
| `/theos` 的 `X-DeepAI-Code-Check-In` + `X-DeepAI-Code-Beacon: v=0.3.52;up=…;pi=…` | 全在；`focus` 省略（桌面端也只在焦点已知时发） |
| **`X-DeepAI-Code-Proof`（0.3.52 车道 8 新增）** | **缺**：值是随包原生 helper 用构建密钥算的，网关无法实现；2026-11-25 实测上游不校验 |
| 请求体 | 默认透传调用方字段（`preset_desktop_shape=false`），仅在 400「不是桌面端形状」后收敛并记忆；`gateway_fallback_total=0` 说明从未触发 |
| 协议模块 | chat 合成 / responses 直通 / messages 合成 / `previous_response_id` 重放 / `prompt_cache_key` 透传均在位 |

即：**唯一的真实缺口是 Proof 头**，而它不是当前漂移的原因（缺它照样 200，且真模型响应
带 reasoning / 计费字段）。

### 97.2 漂移的主因是采样噪声（固定挑战实测）

同一模型 `glm-5.3-flash`、**同一组挑战**、同一协议、连续两次：

| 轮次 | top-1 | top1−top2 |
| --- | --- | ---: |
| run 1 | `gpt-6-astra`（1.62） | **0.02** |
| run 2 | `grok-4.6`（1.76） | 0.11 |

输入完全相同，冠军不同。再看全量 28 个模型的 top1−top2：**19 个 < 0.25，最大 0.88**。
换协议（cc ↔ responses）的差异也落在这个尺度内（`glm`/`qwen` 两路径同候选，
`deepseek-v4.1-flash` 从 `gemini-4-carbon` 变 `gemini-3.5-flash-lite`）。

→ §96 里「6 个 flash 模型同指 `gemini-4-carbon`」**降级为不可判定**：单轮 3 样本
撑不起「上游同源」的结论。`docs/model-fingerprint-2026-11-27.md` 已补复核章节与
下轮做法（固定挑战 + `-n 5`，`top1−top2 < 0.3` 视为无法判定）。

### 97.3 待办

- Proof 头保持不实现，等上游开始强制（届时会出现 400/403 而非静默换路由）；
- 若要正面验证「替身分支」，需在**真实桌面客户端**上抓同挑战请求做对照，或在固定挑战下
  对 `preset_desktop_shape` 做 A/B（它会补 system 消息，必须固定挑战才可比）；
- 签名/头清单已逐项落在本节，下次上游改协议只需 diff 这张表。

---

## 98. 2026-11-27 补齐 `X-DeepAI-Code-Proof`（v0.1.30）

§97 的结论是「协议面唯一缺口是 Proof 头」。这一版把它补上，但**做成显式三档**，
而不是偷偷伪造：网关没有客户端那种「构建密钥」，能不能产出自证取决于运维有没有把
helper 放到这台机器上。

### 98.1 三档模式（`DEEPAI_PROOF`）

| 模式 | 行为 | 用途 |
| --- | --- | --- |
| `off`（默认） | 不发该头 | 与 v0.1.29 及更早一致；上游当前不校验，缺头照样 200 |
| `random` | 发 32 位随机 hex（合法区间 24–64） | **只对齐协议面**，不声称任何自证；用于观察「带这个头」是否改变上游路由 |
| `helper` | 调 `DEEPAI_PROOF_HELPER` 指向的 `resource-monitor --attest`，产出**真实**自证 | 运维已把桌面端 helper 放到机器上时 |

helper 模式必须同时给 `DEEPAI_PROOF_HELPER`（绝对路径），否则归一成 `off` 并告警；
未知模式同样归一成 `off` —— 宁可少发一个头，也不要发出一个看不懂的值。

### 98.2 输入形态（与 `laneProof.ts` 对齐）

| 请求 | 输入 JSON | 说明 |
| --- | --- | --- |
| `/theos` | `{"n": 即将回传的 nonce \| "", "a": sha256(apiKey), "m": 机器指纹, "i": 实例号, "v": 0.3.52}` | 签到证明 |
| 模型调用 | `{"n": 上次**成功回传**的 nonce, "b": sha256(请求体)}` | 请求标签；用 ackedNonce，不是「刚拿到的 nonce」 |

helper 的调用方式实测确认：`resource-monitor --attest`，**JSON 走 stdin**，stdout 回
24–64 位 hex（本地 0.3.52 的 helper 实测输出 24 位）。

### 98.3 失败语义（与桌面端一致）

helper 缺失 / 5s 超时 / 输出不是 hex / 长度越界 → **省略该头**，推理请求照常发出。
路径只接受绝对路径并 `filepath.Clean`；exec 的参数固定（只多一个 `--attest`），
stdin 喂 JSON，不存在注入面。静态扫描对该 exec 的告警按「已审阅」处置（配置来源是运维，
不是请求数据）。

### 98.4 可观测

- `/healthz` 新增 `proof` 字段（`off|random|helper`），部署后一眼看出线上跑哪一档；
- 启动日志追加 `（proof=…）`。

### 98.5 本轮线上取值与回滚

线上先设 `DEEPAI_PROOF=random`（协议面对齐），因为：
1. 上游 2026-11-25 实测不校验，发随机 hex 与不发都 200；
2. 带这个头才有机会观察到「上游是否拿它做路由」，是 §97 里那个未决问题的下一步实验；
3. 真正的 `helper` 需要把客户端二进制搬到服务器上，属于另一件事（且要在确认上游开始校验后
   才有必要）。

回滚：把 `/opt/deepaicode2api/app.env` 里的 `DEEPAI_PROOF` 改回 `off` 并重启容器。

**实际上线（2026-11-27 14:5x UTC+8）**：`v0.1.30` 以二进制 bind mount 方式上线
（`/opt/deepaicode2api/bin/deepaicode2api-v0.1.30`，sha256 `1043a435…a1d7` 与本地产物一致），
`app.env` 追加 `DEEPAI_PROOF=random`。校验：

| 项 | 结果 |
| --- | --- |
| `/healthz` | `version=v0.1.30`、**`proof=random`**、`lane 8` = 编译 8、`drift 0`、`ready 17/17`、`models 28` |
| `/admin/api/version` | `current=v0.1.30`、`latest=v0.1.30`、`update_available=false`（GitHub Release 已可见） |
| 冒烟 | 临时 key 打 `/v1/chat/completions`：200 / TTFB 3.7 s / `finish=stop` / 正文 `pong`；key 用后即删（旧 key 复验 401） |
| 日志字段 | `ua=deploy-smoke-v0.1.30`、`ip=104.194.8.36`、`affinity=aa1-…`、`prefix=pf-…`（同源摘要） |

> 部署过程本身有一个反复出现的运维噪声：workstation `dev` 的 **guest agent 一天内三次失联**
> （`The workstation host didn't answer`），而控制面（`ws list/get/restart`）一直正常。
> 每次都要 `altr ws restart dev` 抢那几十秒的可用窗口：二进制复制必须**在窗口内完成**（3.5 MB
> gzip 走 `ws cp` 约 4 分钟），最后用 `nohup sh start.sh &` 分离派发重启，避免 exec 被中途掐断。
> 这件事与网关无关（业务链路全程可用），但会成为后续每次上线的固定成本。

### 98.6 单测

`TestProofConfigFromEnvModes`（未知/缺路径归一）、`TestProofOffOmitsHeader`、
`TestProofRandomSendsHex`（合法 hex + 两次不同）、`TestProofHelperUsesOutput`
（采用 helper 输出、输入是 `{n,b}` 且 b=sha256(body)）、`TestProofHelperFailuresOmitHeader`
（缺文件 / 输出非 hex / 过短 / 相对路径 → 省略）、`TestProofOnCheckIn`（`/theos` 的
签到证明含 `n/a/m/i/v` 且 a=sha256(apiKey)）。helper 相关用例在 Windows 跳过
（脚本不可 exec），由 Linux CI 覆盖。

---

## 99. 2026-11-27 客户端 0.3.53 同步复核：纯可靠性轮，wire protocol 零变更（v0.1.31）

官方 `latest.yml` 从 0.3.52 升到 **0.3.53**（`DeepAI-Code-0.3.53-x64.exe`，587 MB），
release notes 只有「可靠性改进」四类：启动恢复、长会话滚动与缓存内存、Linux 崩溃 / 预览切换、
可分享的错误引用、WSL 支持。本机已静默升级（`/S`，213 s，`DisplayVersion 0.3.53`）。

复核方法：0.3.52 的 `app.asar` / `server.asar` 先备份，升完级后对两个 `server.asar`
做**逐块比对**（自写 asar 头解析，按 offset/size 取文件），并对比关键代码区域的字符串。

### 99.1 逐项结论：全部零变更

| 复核项 | 0.3.52 | 0.3.53 | 判定 |
| --- | --- | --- | --- |
| `DEEPAI_LANE_HEADERS` | `{"X-DeepAI-Code-Theos": "8", "X-DeepAI-Code-Instance": …}` | 同 | **车道仍 8** |
| `X-DeepAI-Code-*` 头字面量 | 6 个（Theos / Instance / Machine / Check-In / Beacon / Proof） | 同 6 个 | 未变 |
| `--attest`（Proof 输入构造） | `{n,a,m,i,v}` / `{n,b}` | 逐字符相同 | 未变 |
| `deepAIBeacon`（含 `focus=`） | — | 逐字符相同 | 未变 |
| `laneProof` / `ensureCheckedIn` | — | 逐字符相同 | 未变 |
| `parseLinuxMachineId` | systemd machine-id | 逐字符相同 | 未变（WSL 支持改的是探测路径，不是算法） |
| `REASONING_REPLAY_MODELS` | 10 个 | 逐字符相同 | 未变 |
| PKCE（`code_challenge` / `desktop_auth/exchange`） | — | 逐字符相同 | 未变 |
| `openai-completions.js` 顶层副本 | sha256 `f0dd1d00…`（65294 B） | 同 | 请求体构造未变 |
| 嵌套 pi-ai 副本 | 64433 B | 65172 B（20 个变更块） | 只改了**工具调用参数的流式解析**（`parseToolCallArguments` / `partialArgs` / `customInput`），不碰请求体字段 |
| 客户端内置模型 id 串 | 116 个 | 116 个 | 增删均为 0 |
| `/deepai_code/*` 端点 | 4 个 | 5 个 | 新增 `/deepai_code/connect/browser`（DeepAI Connect，**非推理**） |

### 99.2 改动

- `internal/model/types.go`：`AppVersion` 0.3.52 → **0.3.53**（心跳 `v=` 与 Proof 输入里的 `v`
  都取它），注释补本轮的比对结论；
- `internal/machine`、`internal/gateway/chatbody.go`：版本清单与复核注释补 0.3.53；
- `README` §一 / §五 / §十：应用版本、版本链、PKCE 与心跳说明跟版。

**不需要**改：`LaneVersion`（仍 8）、头常量、Proof 输入形态、签到节奏、机器指纹算法、
请求体白名单 —— 逐项实测未变。

### 99.3 客户端升级的运维细节

- 静默安装用 `DeepAI-Code-0.3.53-x64.exe /S`（NSIS），耗时 213 s，装到 per-user
  `%LOCALAPPDATA%\Programs\deepai-code-desktop`；
- 安装前先关掉正在运行的客户端（本次未在运行，无需处理）；
- 升级后 `app.asar` 46.7 MB / `server.asar` 270.5 MB；旧包已备份到临时目录用于比对，
  比对完即可删（**不要**留在业务目录）。

**上线（2026-11-27 15:4x UTC+8）**：`v0.1.31` 以二进制 bind mount 上线
（`/opt/deepaicode2api/bin/deepaicode2api-v0.1.31`，sha256 `da68b161…d0c8` 与本地产物一致），
`start.sh` 的 `BIN` 指向新文件，`DEEPAI_PROOF=random` 沿用。校验：

| 项 | 结果 |
| --- | --- |
| `/healthz` | `version=v0.1.31`、`proof=random`、`lane 8` = 编译 8、`ready 17/17`、`models 28` |
| `/admin/api/version` | `current=v0.1.31`、`latest=v0.1.31`、`update_available=false`（GitHub Release 已可见） |
| 冒烟 | 临时 key 打 `/v1/chat/completions`：200 / TTFB 3.35 s；随后 `/admin/api/overview` 的
签到指标 `attempts=10, blocked=0, timeouts=0` —— 说明上游**接受**心跳 `v=0.3.53`（beacon 只在 `/theos` 上发） |
| 收尾 | 临时 key 已删，旧 key 复验 401 |

---

## 100. 2026-11-27 发布方式改为 GHCR 镜像（不再用 guest agent 传二进制）

### 100.1 为什么换

`altr ws cp` 走 guest agent 的 base64 通道，3.5 MB 的 gzip 要 3–4 分钟，而 agent 一天会失联
三五次（§95.4、§98.5 都记过）：每次上线都得先 `altr ws restart dev` 抢几十秒窗口，再把包塞进去。
改成镜像后，**传输走服务器自己的网络**（`docker pull`），agent 只需要执行一行极短命令，
失联窗口不再是瓶颈。

### 100.2 流水线（`.github/workflows/image.yml`）

| 项 | 内容 |
| --- | --- |
| 触发 | push tag `v*`，或 `gh workflow run image.yml -f ref=vX.Y.Z` |
| 构建 | `docker/build-push-action`，`linux/amd64` + `linux/arm64`，`--build-arg VERSION=<tag>` |
| 推送 | `ghcr.io/<owner>/deepaicode2api-gw:<tag>` 与 `:latest`（GHA 缓存复用） |
| 权限 | `permissions: packages: write`，用 `GITHUB_TOKEN` 登录 GHCR |

两个踩过的坑：

1. **GHCR 要求包名全小写**，而 `github.repository` 是 `2951461586/DeepAICode2API` —— 先用
   `tr` 转小写，否则 `repository name must be lowercase`。
2. **仓库名下已有手工推的 `deepaicode2api` 包**（`v0.1.29-altare`），它没跟本仓库建立关联，
   Actions 的 `GITHUB_TOKEN` 拿到的是 `denied: permission_denied: read_package`。改用新包名
   `deepaicode2api-gw`（由 Actions 首次创建，owner 就是本仓库）后一次通过。

### 100.3 线上脚本（`scripts/deploy-workstation.sh`）

```sh
DEEPAI2API_IMAGE=ghcr.io/2951461586/deepaicode2api-gw:v0.1.31 sh /opt/deepaicode2api/start.sh
```

脚本做四件事：`docker pull` → 打印 `RepoDigests`（tag 会漂，digest 不会）→ 换容器 →
`curl /healthz`。回滚就是把 `DEEPAI2API_IMAGE` 指回上一版 tag（镜像都留在 GHCR）。
旧的 bind-mount 脚本保留为 `/opt/deepaicode2api/start.sh.bak-bindmount-20261127`。

### 100.4 ⚠️ 切换时踩到的坑：数据目录属主（掉线约 5 分钟）

镜像按 `Dockerfile` 的 `USER 10001:10001` 运行，而 `/opt/deepaicode2api/data` 里的状态文件
是 **root:root 0600**（之前用 bind mount 跑的那版容器实际是 root）。结果新容器进崩溃循环：

```
打开状态文件失败: open /data/deepaicode2api-data.json: permission denied
```

`docker ps` 显示 `Restarting (1)`，`/healthz` 502。修法一行：

```sh
chown -R 10001:10001 /opt/deepaicode2api/data
```

修完立刻恢复（`v0.1.31 / proof=random / ready 17`）。教训写在这里：**换发布形态时，先对齐
运行身份与数据属主**，不要假设「镜像和以前跑的是同一个用户」——旧绑定式部署实际以 root 运行，
镜像却是非 root。

### 100.5 切换后校验

| 项 | 结果 |
| --- | --- |
| 容器 | `ghcr.io/2951461586/deepaicode2api-gw:v0.1.31`，`Up`，`restart=unless-stopped`，`user=10001:10001` |
| 挂载 | **只有** `/opt/deepaicode2api/data -> /data`（二进制 bind mount 已移除） |
| `/healthz` | `v0.1.31`、`proof=random`、`lane 8`、`ready 17/17`、`models 28` |
| 冒烟 | 临时 key → `/v1/chat/completions` **200 / TTFB 2.61 s**，key 用后即删 |

### 100.6 往后的发布流程

1. `git tag vX.Y.Z && git push origin vX.Y.Z`（Actions 自动出镜像）；
2. 服务器上 `DEEPAI2API_IMAGE=ghcr.io/2951461586/deepaicode2api-gw:vX.Y.Z sh /opt/deepaicode2api/start.sh`；
3. 校验 `/healthz` 的 `version` 与 `proof`。

agent 现在只承担一条几 KB 的命令，失联时重试几次即可，不再需要「抢窗口传包」。

---

## 101. 2026-11-27 免费模型指纹重复性：12/12 都不稳定（不为识别背书）

§96/§97 留下一个未决问题：单次采样不可靠，但「固定挑战 + 多轮」到底能不能得出稳定结论？
这轮用 12 个免费模型做了控制变量实验，答案是不能。明细见
**`docs/model-fingerprint-2026-11-27-free.md`**。

### 101.1 方法上的关键改动

| 项 | 做法 |
| --- | --- |
| 挑战 | **固定同一道题**（`--challenges ch.json`，1 道 / 319 个整数），12 个模型复用 |
| 重复 | 每模型 `--count 1 -n 3` → 同一段提示词跑 3 次 |
| 其他 | `-e low`（不降推理强度会被 8192 completion 上限吃掉正文）、流式、`--timeout 240` |

### 101.2 结果

**12 个模型没有一个在 3 轮里给出同一个 top-1**（多数是 3 种不同候选）。
34 个可评分轮次里，`top1−top2` 均值 **0.22**、中位 **0.18**，只有 10/34 达到 0.3。

例：`glm-5.3-flash` 三轮分别判成 `glm-5.2` / `openpangu-2.0-pro` / `grok-4.6`；
`solar-mini-4` 判成 `qwen3.8-max-0902` / `gpt-6.1-terra` / `gpt-6-astra`，平均分差 0.04。

### 101.3 结论与口径

1. **该工具在本渠道不能用于模型识别**：同一模型、同一提示词、同一协议、几分钟内重复，
   冠军每次不同。任何「某档位其实是 X」的结论，必须同时满足：固定挑战、多轮一致、
   分差足够大；本轮一个都没满足。
2. **§96 的「6 个 flash 模型同指 `gemini-4-carbon`」正式降级为噪声** —— 那轮是随机挑战 + 单轮，
   本轮的重复实验否证了它的可重复性。
3. **不反过来指控渠道**：单次不可重复既可能来自上游采样，也可能来自多账号路由到不同后端；
   这个工具分辨不了，因此不做「渠道偷换模型」的断言。
4. 采样窗口内上游明显变慢（p50 ≈ 9 s、p95 ≈ 105 s），`--timeout 120` 会大量丢样本，
   必须给到 240。

---

## 102. 2026-11-30 客户端 0.3.54 同步复核 + 协议细项与 P0–P2 收口（v0.1.32）

### 102.1 0.3.53 → 0.3.54 逐模块协议面比对

本机已静默升级至 **DeepAI Code 0.3.54**（`releaseDate: 2026-11-29T06:45:12.215Z`，安装包
`DeepAI-Code-0.3.54-x64.exe` 587,614,488 B，SHA-512 核验一致），同步清理旧版 587 MB 更新缓存与临时安装包。

对 `0.3.53` 与 `0.3.54` 的 `resources/server.asar`（`apps/server/dist/binCli-Dtkwtgt3.mjs` → `binCli-D7Mg8Ebw.mjs`）做字节级与 `//#region` 模块级 diff：

| 维度 | 实测结论 |
| --- | --- |
| `binCli` 模块数 | `1,774 → 1,774`（0 增 0 删），仅 **7 个**模块变动 |
| 核心协议模块 | `src/deepai/api.ts`、`laneProof.ts`、`DeepAIAccount.ts`、`machineId.ts` **全部逐字节未变** |
| 请求头与车道 | 仍是同一组 6 个 `X-DeepAI-Code-*` 头，`DEEPAI_LANE_HEADERS` 仍为 `"8"` |
| 4 个变动的 `src/deepai/*` | `HarnessRouter.ts`（修 `default`/`deepai/default` 路由）、`DeepAIOptionalServices.ts`（广告资格扩展到关联订阅/API Key）、`DeepAIOpenCodeDriver.ts`（`runtimeReady` 守卫）、`localTransport.ts`（本地回环 32 MB 413 提示细化）——均不进上游推理协议 |
| 请求体构造器 | 顶层 `@earendil-works/pi-ai/dist/api/openai-completions.js` SHA-256 仍为 `f0dd1d00…`；嵌套 `dsh-llm-pi-ai` 内置 `pi-ai` 1.4.0 → 1.5.2（工具参数流式解析与 OpenRouter 成本辅助），不改变 DeepAI 上游字段 |
| 原生 helper | `t3-resource-monitor.exe` 重新编译（SHA-256 `74c66bad…` → `63d0084a…`），实测 `--attest` JSONL 协议零变更（签出 62 位 hex `/theos` 证明 + 24 位 hex 调用标签） |
| 2026-11-30 线上实测 | 车道门槛：`7` / `9` 均返 `426`，仅 **`8` 返 `200`**；目录仍 **28 模型**（12 免费 / 16 付费，默认 `glm-5.3-flash`）逐字段零漂移；`api.deepai.org` 与 `api2.deepai.org` 的 `/theos` 对 `v=0.3.53` / `0.3.54` 均 200（`lane_version=8`） |

结论：**wire protocol 零变更**，只需同步 `model.AppVersion = "0.3.54"`。

### 102.2 本版（v0.1.32）一并落地项

1. **协议细节对齐（`f44d1df`）**：
   - `proofCallValue` 改为读取最近一次 `/theos` 下发的 `checkIn.nonce`，空 nonce 时省略 `X-DeepAI-Code-Proof`（不再发空 `n` 或滞后一轮的 `ackedNonce`）；
   - `ExchangeCode` 在 PKCE 路径优先请求 `/deepai_code/desktop_auth/exchange/v2/`，首轮 404 自动回退 `/exchange/`，409 / 5xx 与瞬时传输错误退避重试最多 2 次；
   - `SignInURL` 按 `SignInOrigin` 把生产双域名（`api.deepai.org` / `api2.deepai.org`）钉死在 `api.deepai.org`。
2. **P0 / P1 前端、文档与 CI 收口（`602eb49`）**：
   - 控制台清除内联 `onclick`、补齐无障碍语义与一次性密钥复制弹窗，概览补出口冷却/自证/加密状态徽标；
   - `scripts/lint.sh` 扩展前端语法检查至全部 JS 子目录并接入反向依赖边界校验；`scripts/coverage-gate.sh` 覆盖核心包红线；`.env.example` / `docker-compose.yml` / 双语 README 同步收口。
3. **P2 架构拆分、补测与常驻 Proof helper（`21a82d5`）**：
   - 拆分 `internal/respstate/history.go`（→ `history/replay/truncate/budget.go`）与 `internal/deepai/client.go`（→ `client/lane/endpoints/oauth.go`）；
   - 瘦身 `internal/server.Server`（29 字段 7 把裸锁 → 19 字段 1 把裸锁，抽出 5 个零值可用子结构）；
   - 收敛 `internal/gateway` / `internal/poolsvc` / `cmd/probe` 对 `deepai` 别名依赖（`internal/gateway` 零 `internal/deepai` 依赖）；
   - 补齐 `internal/logx`（96.3%，纳入 12 包覆盖率红线）与根包单测，新增 `scripts/README.md`；
   - `DEEPAI_PROOF=helper` 升级为对齐桌面端 `laneProof.ts` 的常驻 JSONL 子进程池（`--attest` 串行一行一答、5s 超时杀进程省略头、异常自动重启、`Server.Close` 调 `CloseProofHelpers` 优雅回收），并在 Windows 实机对接 `0.3.53` 与 `0.3.54` 真 `t3-resource-monitor.exe` 验通 80+ 次线上请求单 PID 复用与停服 0 残留。

---

## 103. 2026-11-30 免费模型双维度实测（`lmfpd@latest` 分词器 + 3 样本校准行为指纹）

为复验 §101 的口径边界，本轮使用本地编译 `21a82d5` 网关（隔离临时状态导入桌面端账号，`DEEPAI_PROOF=helper` 挂载 `0.3.54` 真 `t3-resource-monitor.exe`，全程复用单 PID `8380`），对 5 个不同家族的免费模型（0 Theos 消耗）串行执行 `lmfpd@latest`（[lm.ikale.io](https://lm.ikale.io)）的**确定性分词器探测**（`tokenizer -a cc -p 1 --max-probes 16`）与**满样本行为指纹检测**（`--count 3 -p 1 -a cc -e low --timeout 240`，`shared-detector-v2`）：

| 请求模型 | 原始响应 `model` / `provider` | `lmfpd tokenizer`（零漂移） | `lmfpd detect`（`--count 3`） | 判定 |
| --- | --- | --- | --- | --- |
| `glm-5.3-flash` | `glm-5.3-flash` / `null` | `glm-5`（10/10 exact，`0.991`，`Zhipu AI` consistent `1.00`，overhead 34） | `glm-5.3-flash`（3/3，score `3.00`，**概率 85.8%**，top2 `glm-5.3-flashx` 14.0%） | **真身强一致** |
| `deepseek-v4.1-flash` | `deepseek-v4.1-flash` / `null` | `deepseek-v3`（10/10 exact，`0.991`，`DeepSeek` consistent `1.00`，overhead 52） | `deepseek-v4.1-flash-1017`（3/3，score `3.11`，**概率 96.6%**） | **真身强一致（精准命中 1017）** |
| `claude-haiku-5-5` | `claude-haiku-5-5` / `null` | Anthropic 闭源分词器（`0.999`，`Anthropic firstParty=true` consistent `0.999`，overhead 46） | `claude-haiku-5.5`（3/3，score `5.50`，**概率 99.999998%**） | **真身极强一致** |
| `gpt-6-luna` | `gpt-6-luna` / `null` | `o200k`（10/10 exact，`0.991`，`OpenAI firstParty=true` consistent `0.991`，overhead 30） | `gpt-6-luna`（3/3，score `4.04`，**概率 99.99%**） | **真身极强一致** |
| `qwen-3.8-flash` | `qwen-3.8-flash` / `null` | `qwen3.5`（10/10 exact，`0.991`，overhead 75） | `qwen3.8-max-0902` / `qwen3.8-omni-flash` / `qwen3.8-27b`（2/3 有效降级 partial ranker，top3 全落 `Qwen` 家族） | **家族一致** |

**口径更新**：
1. 相对 §101（`--count 1` 无校准单样本 + 线上 `proof=random`），升级到 **`--count 3` 校准检测 + 确定性 `tokenizer` 探测**（并配合真实 `0.3.54` helper 自证与已签到单号）后，5/5 模型分词器全部吻合声明厂商、4/4 满样本模型行为指纹以 85.8%–99.999998% 校准概率命中真身（本轮未做 `proof=helper` vs `off` 对照，不据此归因上游是否按 Proof 切换路由）。
2. 5 个真身模型原始响应均返回 `provider: null`、`id: gen-…`，说明上游已不再在这些路由下发 `provider` 字段，历史把 `provider` 缺失单独当替身判据的口径不再适用。

---

## 104. 2026-11-30 issue #8：网关密钥默认脱敏 + 按需显示 / 一键复制（v0.1.33）

**反馈（issue #8）**：个人自建网关在控制台新建 `sk-...` 后关掉弹窗就无法再次查看或复制，每次换客户端配 Key 只能删掉重签。

**方案**：保持默认脱敏的安全边界不退化，同时让个人日常复制一键可达：

1. **后端（`internal/server/admin.go`）**：
   - `GET /admin/api/overview` 与 `GET /admin/api/keys` 继续通过 `safeKeyList` 只返回脱敏掩码（不破坏防截图/防浏览器缓存泄露底线）；
   - `POST /admin/api/keys` 新增 `{"action":"reveal","key":"<掩码或完整key>"}`：沿用管理鉴权与同源 CSRF 校验，空值 `400`、不存在 `404`、命中时附带 `Cache-Control: no-store` 返回单把完整密钥。
2. **前端（`internal/server/web/js/render/keys.js` / `actions.js` / `style.css` / `dict-pages.js`）**：
   - 密钥列默认展示脱敏值，行内直接提供「显示 / 隐藏」与「复制」按钮；
   - 按需取回的完整密钥仅缓存在当前行闭包内，列表重绘自动恢复脱敏；非 HTTPS 环境下剪贴板 API 不可用时自动弹出只读 `secretDialog` 供手动 `Ctrl+C`。
3. **验证**：补齐后端 `TestAdminKeysReveal`（200 + `no-store` / 400 / 404 / 403 跨源拦截）与前端 `console-smoke.mjs` 第 28 条冒烟（含英文 `Show` / `Copy` 翻译校验）。

---

## 105. 2026-12-02 客户端 0.3.55 同步复核 + 浏览器登录「轮询失败：会话不存在」定位（v0.1.34）

### 105.1 本机客户端 0.3.54 → 0.3.55（`latest.yml` 判定为更新）

`https://downloads.deepai.org/deepai-code/releases/latest.yml`：`version: 0.3.55`、
`releaseDate: 2026-12-01T14:19:15Z`、release notes 只写「可选 beta 更新开关 + 安全改进」。
本机原装 **0.3.54**（`resources/app.asar` 的 `package.json`），确实落后一版，已升级：

| 项 | 0.3.54 | 0.3.55 |
| --- | --- | --- |
| 安装包 | `DeepAI-Code-0.3.54-x64.exe` 587,614,488 B | `DeepAI-Code-0.3.55-x64.exe` **595,944,544 B** |
| SHA-512 | — | `yWHiWsgso+hj3Bs+7fLyK2B9BfdMHfLnbA8qzsZlCErIz5C2oT6bLzwiPvs64S1xLN5OJ5pBLA9KAzuzGy6f5g==`（与 `latest.yml` 一致） |
| 签名 | — | Authenticode `Valid`，`CN="Deep AI, Inc"` |
| `app.asar` | 46,688,812 B | 46,775,553 B（sha256 `c8dddddd…07`） |
| `server.asar` | 271,121,283 B | 297,660,135 B（sha256 `93680ec6…5a`） |
| 安装 | — | `DeepAI-Code-0.3.55-x64.exe /S` 静默 203 s；装完 `app.asar` / `server.asar` 与安装包内 `app-64.7z` 解出的文件 **sha256 逐字节一致** |

**协议面复核**（`server.asar` → `apps/server/dist/binCli-C-jqyu56.mjs`，按 `//#region` 切模块比对）：

| 维度 | 实测 |
| --- | --- |
| 模块数 | `1,774 → 1,774`（0 增 0 删），**37 个**模块变动 |
| 核心协议模块 | `src/deepai/api.ts`、`laneProof.ts`、`machineId.ts`、`HarnessRouter.ts`、`localTransport.ts`、`packages/shared/src/signInExchange.ts` **逐字节未变** |
| 6 个变动的 `src/deepai/*` | `DeepAIAccount.ts`（新增 `isDesktopOwnSession` 判定）、`DeepAIOpenCodeDriver.ts`（`{env:}`/`{file:}` 命令展开）、`DeepAIOptionalServices.ts`（thread 级 sessionId）、`HostedOpenCodeDiscovery.ts`（命令文件惰性化）、`DeepAIApprovalReview.ts`（审批只认本账号实例）、`peerCollaboration.ts` / `DeepAIPeerCollaboration.ts`（跨项目 peer 可见性）——**均不进上游 HTTP 协议** |
| 请求头 / 车道 | 同一组 6 个 `X-DeepAI-Code-*` 头，`DEEPAI_LANE_HEADERS` 仍 `"8"` |
| 心跳 / Proof 输入 | `deepAIBeacon` 仍 `v=<版本>;up=..;pi=..[;focus=..]`；`deepAICheckInProofRequest` 仍是 `{n,a,m,i,v}`、`deepAICallProofRequest` 仍是 `{n,b}` |
| 请求体构造器 | `node_modules/@earendil-works/pi-ai/dist/api/openai-completions.js` sha256 仍 `f0dd1d00…` |
| 原生 helper | `t3-resource-monitor.exe` sha256 `63d0084a…` → **`2f554b24…`**；实机 `--attest` 仍是一行一答（签到证明 62 位 hex、调用标签 24 位 hex），字段形状零变更 |
| 版本串 | bundle 内 `var version = "0.3.55"` → 心跳 `v=` 与 Proof `v` 都随之变化 |

上游实测（本机直连）：

| 探针 | 0.3.54 | 0.3.55 |
| --- | --- | --- |
| `GET /deepai_code/theos`（假 Api-Key + 车道 8 + beacon） | `401 auth_required` | **`401 auth_required`**（不是 `426 lane_version_unsupported`，说明版本门槛接受 0.3.55） |
| `POST /deepai_code/desktop_auth/exchange/v2/` | `404` | `404`（**上游仍未开 v2**，代码里的 404→`/exchange/` 回退仍是必经路径） |
| `POST /deepai_code/desktop_auth/exchange/`（假 code） | — | `400 {"error": "invalid code"}` |

结论：**wire protocol 零变更**，只需同步 `model.AppVersion = "0.3.55"`（已改）+ README 版本口径（已改）。
本机清理：旧版更新缓存 `%LOCALAPPDATA%\deepai-code-desktop-updater\installer.exe`（595,944,544 B，
0.3.53 留下的那类残留）与临时下载/解包目录（安装包 596 MB + `app-64.7z` 595 MB + 解出的两个 asar 336 MB +
0.3.54 备份 304 MB）全部删除；`%LOCALAPPDATA%\Programs` 下只有一份 `deepai-code-desktop`（0.3.55），
没有版本目录残留。用户数据 `%APPDATA%\deepai-code-v2` 保持不动。

### 105.2 「轮询失败：登录会话不存在或已过期」是怎么来的

那句话是 `handleLoginPoll` 的 **404**，不是兑换失败。会话在 `Server.Login`（进程内存）里，
能走到 404 的只有三种情形，按现场概率排序：

1. **网关在 `login/start` 之后重启过**（容器换版 / `docker run` 换容器 / 崩溃重启 / healthcheck 杀进程）。
   会话表随进程清空，下一次轮询必然 404，而且**每一次尝试都会这样**——这最符合「怎么都登不上」。
   `§100.4` 已经踩过一次同款坑（数据目录属主导致崩溃循环）。
2. **粘贴回调 URL 之后**：`handleLoginCallback` 不论成败都收尾（`completeLogin` → `claim` → 从表里删除），
   但 `oauth.js` 的粘贴分支只在**成功**时 `stop()` 定时器。于是 2 s 后那次轮询打到已删除的会话，
   拿到 404，把刚显示的「兑换失败：…」盖成「轮询失败：登录会话不存在或已过期」——
   **真实原因（code 过期 / 已用过 / 上游 400）被无条件掩盖**。
3. 同一会话被两条入口同时收尾（本机回调 + 粘贴），后到的一方拿到 404，属正常互斥。

顺带确认的事实：`deepai-gw.liziai.cloud` 现在 **NXDOMAIN**（线上 workstation 实例已不在），
所以复现只可能发生在本地 exe / 新部署上；两岸客户端 0.3.54 与 0.3.55 的登录代码逐字节相同，
**本次登录失败与客户端升级无关**。

### 105.3 本版落地

1. `internal/server/web/js/oauth.js`：粘贴分支在任何终态（expired / 非 ok / 抛错）都 `stop()`，
   不再让后续轮询覆盖真实原因；登录链接的字符串拼接改成模板字面量（消掉 lint 提示）。
2. `internal/server/login.go`：新增 `loginSessionGoneMessage()`。会话不在内存时把**进程年龄**写进 404 文案
   （`deepai.UptimeSeconds()` < `loginTTL` 时写成「本进程只运行了 N 秒：**若**网关在这期间重启过（换版 / 崩溃重启），
   进行中的登录已随内存清空」），`/login/open`、`login/poll`、`login/callback` 三条入口统一使用。
   —— 口径是「事实（uptime）+ 条件解释」，不断言重启：首版曾写成「网关进程在 N 秒前重启过」，
   被 §105.4 的真实登录当场证伪（进程根本没重启，只是 uptime 294 s < 10 min 的 TTL），已改。
3. 验证：`gofmt -l` 干净、`go vet ./...`、`sh scripts/lint.sh --no-test`（前端语法 + `console-smoke.mjs` 通过）、
   `go test ./...` 全绿。

排障顺序（下次再遇到）：先看 `docker ps` 的 `STATUS`/启动时间与 `docker logs` 里是否反复出现 `startup ...` 行
（重启即 1）；本地跑 exe 时看控制台里 `/login/open` 新标签页是否停在 DeepAI 登录页；登录完成后浏览器落在
`http://127.0.0.1:<port>/auth-callback?code=…`——**容器 / 远程部署这一页必定打不开**，把地址栏整条 URL 粘回
控制台「粘贴回调 URL 完成登录」，10 分钟内有效，且同一个 code 只能兑换一次。

### 105.4 真实账号端到端验证（2026-12-02 13:36–13:41 UTC+8，隔离状态）

用本版 `bin/deepaicode2api`（`-admin-password … -data /tmp/gwverify/state.json -no-import`，
不碰真实号池）跑真号登录：

| 步骤 | 实测 |
| --- | --- |
| `POST /admin/api/login/start` | `200`，`session_id=5ed9c36e…18d3`、`loopback=true`、回环端口 **57359** |
| `GET /login/open?id=…` | `302` → `https://api.deepai.org/deepai_code/desktop_auth/?code_challenge=…&code_challenge_method=S256&port=57359&state=48e6…6687`（PKCE 正常下发） |
| 浏览器（Google/邮箱登录后） | 停在 `http://127.0.0.1:57359/auth-callback?code=3SNkuK8p…RaI&state=48e6…6687` —— **本机也打不开**（系统代理/VPN 劫持了 127.0.0.1），与 §105.2 第 2 条描述的场景一致，改走粘贴 |
| `POST /admin/api/login/callback`（由轮询侧抢先完成） | `{"id":"557d19143816e964","is_pro":false,"new":true,"status":"ok","username":"zhuhaoyi181"}` —— **真实账号登录成功**，`source=oauth`、补了独立机器指纹、`key=d7e668…0f85` |
| 重启进程后 | 账号仍在（状态文件持久化正常）；对未知 session 的轮询返回新的 404 文案（见 §105.3） |
| 入池探活 | `last_err="查询 Theos: DeepAI is not available with a VPN. Disconnect and try your request again."`，账号 `status=error`。**这是本机出口（VPN/fake-ip）被上游拒绝，不是登录链路问题** —— 配了代理池时 `completeLogin` 会先给号绑出口再探活 |

结论：浏览器登录 + 本机回调 + 粘贴回调 + PKCE 兑换 + 入池 + 持久化**全链路在真号上验通**；
唯一的环境限制是「回环回调页在本机也可能打不开（代理/VPN 劫持 127.0.0.1）」，此时粘贴回调 URL 就是等价路径。

### 105.5 代理池与配额刷新复盘（bringyour 5 条 · 结论：账号被上游打了 VPN 标记）

**代理池**（`PROXY_POOL_FILE`，热重载已验证：改文件 + `assign-proxy`，不用重启）：

| 批次 | 结果 |
| --- | --- |
| proxylane 20 条（用户第一批） | HTTP 侧 **407 Proxy Authentication Required**（`Proxy-Authenticate: Basic realm="proxy"`）；SOCKS5 侧 **`User was rejected by the SOCKS5 server (1 1)`** —— 凭据/会话全部失效 |
| bringyour 5 条（第二批） | 只有 `by-us-fmt-5-edge-0:7137` 能打到上游 API（无车道头时 `/theos` `/models` 回 **426**，`/` 回 200）；另外 4 条对 `/`、`/models`、`/theos` **一律 403**（WAF/出口被封）。这 5 条本身也不稳：同一 URL 会间歇 `TLS 握手失败: EOF`，被出口预检判成「沿用全局出口」 |

**配额刷新卡在哪**（`POST /admin/api/checkin {"id":…}`）：

```
绑到 edge-0:7137 → 预检通过（"出口代理可用，已启用专属出口"）→ /theos 带账号 Key →
401 {"type":"not_available","message":"DeepAI is not available with a VPN. Disconnect and try your request again."}
```

关键判别实验（同一个出口、同一组车道头/机器指纹，只换 Key）：

| Key | 响应 |
| --- | --- |
| 假 Key（`sk-bogus`） | `401 auth_required`（"Sign in to DeepAI to use DeepAI Code."） |
| 本次浏览器登录换来的 Key `d7e668…0f85` | `401 not_available`（VPN） |
| 桌面端既有 Key `206673b3…d1b9`（**同一个号 `zhuhaoyi181`**，从 `~/.deepai-code/userdata/secrets/deepai-account.bin` 导入） | `401 not_available`（VPN） |

三行合起来说明：**出口 IP 与 WAF 都没拦（假 Key 能拿到正常的 `auth_required`）；被拒的是账号本身**——
上游把这个号标成 VPN 来源，任何 Key、任何出口都一样。所以：

1. 换代理池解决不了这个号；`status=error` / `theos=null` 是上游的账号级判决。
2. 该号是本次验证时**在挂着 VPN 的浏览器里登录**建立的，标记几乎必然来自登录时的出口。
   要拿到可用号，必须在**非 VPN 的干净出口**（住宅 IP 最佳）重新走一遍浏览器登录，再 `assign-proxy` + `checkin`。
3. 顺带确认：`assign-proxy` 默认只补空值，改绑要带 `{"reassign":true}`（本次踩了一次，配额一直用旧死代理刷）。

**留档的运维口径**：`checkin` 的 `results[].err` 里出现 `proxy: CONNECT 被拒` 说明出口没用上（已降级直连）；
出现 `not_available` / VPN 字样说明是账号被上游限制，别再换代理浪费时间。

**补充（同一天第二批 bringyour）**：新增 4 条里 3 条可用（`edge-4:7125`、`edge-1:7119`、`edge-1:7173`，
`/` 200、无车道头 `/theos` 426），`edge-1:7143` 仍是 403；池子现在是 4 条可用出口
（`assign-proxy` 只补空值，已在用的号不会再分，改绑要 `reassign:true`）。用同一个账号 Key 在
**4 条完全不同的出口**上重试 `/theos`，全部 `401 not_available`（VPN），而同一出口换假 Key 仍是
`401 auth_required` —— 账号级判决与出口无关，代理数量再翻倍也不会变。
客户端侧也无开关：`server.asar` 里 `not_available` 只作为本地状态串出现（`credential_not_available`），
登录/兑换/请求头面在 0.3.54→0.3.55 逐字节未变，**没有可在客户端翻转的开关**。

## 106. 2026-12-02 `not_available` 测到底：端点范围 + 响应头零信号（不改代码）

承接 §105.5（账号被上游打 VPN 标记）。这一轮把「还能不能从协议面撬动」测完，
结论是**不能**，并把边界钉成可查的读数。全程只读请求，未改任何代码。

### 106.1 输入

| 输入 | 内容 |
| --- | --- |
| HAR `deepai.org.com.har` | 14:29 本地，39 条 / 30 秒 —— 网页登录面，**一条 401 都没有** |
| 复现 | curl 直打 `api.deepai.org`，出口即当前 VPN（`104.194.8.36`，fake-IP `198.18.2.108`） |
| 账号 | HAR 里的 `lizi451203@gmail.com`（`docs/recon.md` §4.1 表内、11-07 拿过 50 Theos 的号） |

HAR 侧两件事定住了此前只能推断的部分：

- `serverIPAddress` 全部落在 `198.18.0.0/15`（Clash/Surge fake-IP）→ **登录就是走代理完成的**，
  §105.5 对「标记来源」的推断从此是直接证据；
- `GET /daily-time-sync/user/` 回 `"locked_out_due_to_no_payment_info": true` ——
  这是 VPN 之外的第二道墙（网页侧额度），不要与 §4.3 的判定混为一谈。

### 106.2 闸门顺序与端点范围（细节见 `docs/recon.md` §4.3）

| 车道头 | Key | `/theos` |
| --- | --- | --- |
| 无 | 假 / 真 | 426 `lane_version_unsupported` |
| `8` | 假 | 401 `auth_required` |
| `8` | 真 | 401 `not_available` |

同一 Key、同一出口：`/models` **200**（28 个模型）、`/theos` 与 `/chat/completions` **401**；
免费模型 `glm-5.3-flash`（`theosPerRequest: "0"`）也一样被拦。

### 106.3 响应头：零信号

四组响应的**头名集合逐字相同**，13 个全是 Passenger 中间件静态带；
没有 `Retry-After`、没有 `Set-Cookie`、没有 `X-RateLimit-*`、没有 `X-DeepAI-*` 回显、
没有 geo/出口 hint。差异只有 `Status` 与 `Content-Length`。

所以既不能做「聪明的退避」，也无法从头部推断是哪个维度触发的；判断只能落在
body 的 `error.code` 上。

### 106.4 为什么不改代码

把这条读数翻成代码需求后，结论是现有实现已经是正确形状，再加分类属于无效改动：

- `model.HTTPError.Retryable()` 对 401 返回 true —— 热路径换另一个号重试，正是号池要的行为；
  改成不重试反而会被一个 VPN 号拖死整池；
- 探测失败走 `RecordProbeFailure` → `probeBackoff` 2min → 10min → **1h 封顶**，
  不会对确定无效的号做小时级以上的风暴；
- `status=error` 是「上一次请求的结果」，过了 `ErrorStaleAfter` 会自愈，不是不可逆的判死；
- `last_err` 原样带着上游文案（"…is not available with a VPN. Disconnect and try your
  request again."），本身已可执行。

真正缺的从来不是代码，而是**「这个号救不回来」要被写进文档** —— 本轮做的就是这件事。
（**2026-12-04 更正**：该结论只对机房出口成立；同一账号在住宅 ISP 出口上 `/theos` 200、推理正常，
`not_available` 判的是出口 IP。见 §108。）

### 106.5 远端仓库状态（同日核查）

| 编号 | 标题 | 状态 |
| --- | --- | --- |
| PR #10 | `ihsieh31`：`EnforceLimits` + 两个无状态端点的自动截断（258 行 / 5 个单测） | **OPEN**，未审 |
| issue #7 | ~40k 有效输入上限 vs 目录标称 320k | **OPEN**，PR #10 即其实现 |
| issue #5 | 对话失忆（`previous_response_id` / affinity 契约不清） | **OPEN**，4 条评论 |
| issue #1 | 大陆除梯子还有什么办法 | **OPEN，零回复** —— 与本轮结论撞在同一条约束上 |

### 106.6 落地的文档改动

- `docs/recon.md` 新增 §4.3（闸门顺序 / 端点范围 / 响应头 / 网页签名面留档），§3 车道行补 11-28 与 12-02 两次复测；
- `README.md` / `README.en.md` §十「上游可达性」补一句：VPN 出口会拿到**账号级** `not_available`，
  `/models` 仍 200，换 Key / 换代理 / 加头都无效；
- 原有 §105.5 结论保留不动，本节只补充读数与边界。

## 107. 2026-12-04 客户端 0.3.56 同步复核（客户端字节零变更）+ 模型目录 10 免费 / 18 付费（v0.1.34）

### 107.1 本机 0.3.55 → 0.3.56 与清理

`https://downloads.deepai.org/deepai-code/releases/latest.yml`：`version: 0.3.56`、
`releaseDate: 2026-12-02T05:44:20.441Z`，release notes 的重点是 **Buy Theos（个人菜单 / Usage 页买 Theos 包，
个人按钮显示套餐与剩余 Theos）**、聊天历史随账号走、目录刷新失败时仍保留模型列表、模型调用连不上 / 超时的恢复，
以及「内置 Claude 运行时升级以支持更新的模型」。

| 项 | 0.3.55 | 0.3.56 |
| --- | --- | --- |
| 安装包 | `DeepAI-Code-0.3.55-x64.exe` 595,944,544 B | `DeepAI-Code-0.3.56-x64.exe` **593,541,720 B**（arm64 571,929,240 B） |
| SHA-512 | — | `+I7c5N0wFEakDVTrC/EGP4Fhk9aWNKB3EkYS8FSiI3z+4tYutB4/E+s2nxZdQDKrYUSIlU1deZ7lyFz2rHiAVg==`（与 `latest.yml` 逐字节一致） |
| 签名 | — | Authenticode `Valid`，`CN="Deep AI, Inc"` |
| `app.asar` | 46,775,553 B / sha256 `c8dddddd…07` | 36,137,633 B / sha256 `da0e4936…93` |
| `server.asar` | 297,660,135 B / sha256 `93680ec6…5a` | 270,813,420 B / sha256 `d9fc9e95…b7` |
| 原生 helper | `2f554b24…` | `2c30b735…` |
| 安装 | — | `DeepAI-Code-0.3.56-x64.exe /S` 静默 **189 s**；`ProductVersion 0.3.56.0`，装完三个文件与安装包内 `app-64.7z` 解出的 sha256 逐字节一致 |

清理（都在本机，用户数据不动）：

- `%LOCALAPPDATA%\deepai-code-desktop-updater\installer.exe`（593,541,720 B，安装器留下的同版本副本）删除；
- 临时目录里本轮下载的两个安装包（593 MB + 596 MB）、两个 `app-64.7z`（593 MB + 595 MB）与解包出的
  `app.asar` / `server.asar` 全部删除；
- `%LOCALAPPDATA%\Programs` 下只有一份 `deepai-code-desktop`（0.3.56），没有版本目录残留；
  安装目录净减约 **16 MB**（`app.asar` −10.6 MB、`server.asar` −26.8 MB、内置 `claude.exe` +21.0 MB，
  `wsl-runtime.tar.gz` 两版都有），当前 **1,576,165,008 B**；
- 用户数据 `%APPDATA%\deepai-code-v2`（58 MB）与 `~/.deepai-code/userdata` 保持不动。

### 107.2 协议面复核：客户端发出的字节零变更

`server.asar` 代码被重新切块（`binCli` 从 15,041,020 B / 1,774 个 `//#region` 模块降到 12,162,751 B /
1,385 个，拆出 `ThreadFind` / `composerContextReferences` / `Schema` / `Stream` 等 chunk），所以「变了几块」
不再是可比的读数；本轮改用**字面量与符号级比对**：

| 维度 | 实测 |
| --- | --- |
| `/deepai_code/*` 与 `X-DeepAI-Code-*` 字面量 | **19 条逐条相同**（6 个头 + 13 个路径），无增无删 |
| `DEEPAI_LANE_HEADERS` | `{"X-DeepAI-Code-Theos": "8", "X-DeepAI-Code-Instance": randomBytes(16).hex}`，逐字节相同 |
| 心跳 `deepAIBeacon` / Proof 输入 `{n,a,m,i,v}` / `{n,b}` | 逐字节相同（只有打包器改名 `version$2` → `version$1`） |
| 机器指纹 `machineId.ts` | 逻辑逐字节未变（0.3.56 只是把 api 段并进了同一个 `//#region`） |
| `laneProof.ts` / `HarnessRouter.ts` / `signInExchange.ts` / `modelTransportPolicy.ts` / `modelRates.ts` | 逐字节未变 |
| 请求体构造器（内置 pi-ai 的 `openai-completions.js`） | 64,544 → 64,433 B：reasoning_details 回放重构（合并同类 detail、加密 detail 保持离散）；字段集合未变，`previous_response_id` / `item_reference` 仍 **0 / 0** |
| 原生 helper `--attest` | 一问一答、签到证明 62 位 hex / 调用标签 24 位 hex，形态未变 |

**本轮唯一的新上游面是「买 Theos」**（`src/deepai/DeepAIAccount.ts`）：

- `POST /deepai_code/theos/checkout?package=<cents>`（body `{}`）→ `{theos_checkout_link}`；
- 可选包目随 `/theos` 的 `allowance.packages[] = {cents, theos, bonus}` 下发（三个非负整数以外一律丢弃）；
- 只对桌面端自己的会话可见：非 `desktop-bootstrap` 会话的 `packages` 在返回前被抹掉，`connectClient` /
  `theosCheckout` 动作也被拒。

线上实测（本机直连，假 Key）：`GET /deepai_code/theos/checkout?package=100` → **405**、`POST` → **401**，
`/deepai_code/theos/bogus` → 404 —— 路由已在线上，且只吃 POST。网关**不实现**这个入口（买额度要花真钱），
只在 `docs/recon.md` 登记。

客户端侧还有 5 处行为变化，都不改变它发出的字节：

1. 登录兑换响应若带 `account_id`（十进制数字串）/ `legacy_account_ids`（64 位 hex 数组且必须含
   `sha256(api_key)`）就校验并落盘 —— 上游新增字段，网关忽略即可；
2. 模型调用遇到 401 + `text/plain` 时合成 `{error:{message,code:"not_available"}}`，让 VPN/地区拦截的
   一句话变成可读错误（与 §106 的 `not_available` 相邻，但不影响网关）；
3. 模型调用遇到「从未连上」（`ECONNREFUSED` / `ENOTFOUND` / `EAI_AGAIN` / `EHOSTUNREACH` / `ENETUNREACH`）
   会按 1/2/4 s 重试 3 次，并新增 `connect_timeout` 分类；
4. DeepAI 域名改走 `packages/shared/src/deepAIFetch.ts`：undici + **严格 TLS**（`NODE_TLS_REJECT_UNAUTHORIZED=0`
   不再生效；`NODE_USE_ENV_PROXY=0` 可关环境代理）；
5. 删掉了本地测试用的 `T3CODE_DEEPAI_LOCAL_TEST` / `T3CODE_DEEPAI_DEV_API_ORIGIN`，只剩 `T3CODE_DEEPAI_API2`
   （默认 `api2.deepai.org`，`=false` 退回 `api.deepai.org`）。

`app.asar` 侧：46.8 MB → 36.1 MB，条目 2,487 → 2,386 —— 移除了随包 `playwright-core`（102 个条目）；
`main.cjs` 4,736,771 → 4,765,537 B，`package.json` 版本 0.3.56（`t3codeCommitHash: 760068dcb423`）。

### 107.3 模型目录：28 条不变，但 12/16 → **10 免费 / 18 付费**

2026-12-04 用桌面端 Key 直打 `GET /deepai_code/models`（车道 8 + beacon `v=0.3.56`）**200**，与 0.3.55
写下的目录缓存逐字段比对：

| 变化 | 内容 |
| --- | --- |
| 新增 | `glm-5.4`（GLM 5.4，付费 **4** Theos/次，320,000 / 128,000，text+image） |
| 下线 | `mimo-2.6-flash`（原免费；`internal/respstate` 的 140k 实测表项保留，见下） |
| 改价 | `ergo-1.0`（Ergo 1.0）免费 → **付费 2** Theos/次，`premier` false → true |
| 其余 25 条 | 逐字段零差异；`default` 仍 `glm-5.3-flash` |

同时补上**上一轮（11-25）之后、本轮之前**就发生但表格没跟上的改名/改价，避免下轮再当成新变化：

- `gpt-6.1-sol` / `gpt-6.1-terra` / `gpt-6-astra` → **`gpt-6.2-sol` / `gpt-6.2-astra`**（astra 50 → **40** Theos；
  `gpt-6.1-terra` 直接下线），仍只有 `gpt-6.2-astra` 是 `api: openai-responses`；
- `gemini-4-argon`、`solar-mini-4` 已下线；新增 `gemini-4-neon`（12 Theos）。

代码侧只有一处需要表态：`internal/respstate/budget.go` 的实测表里 `mimo-2.6-flash: 140000` 现在是
「已下线模型的历史条目」。保留（上游重新上线时旧实测仍是保守值），只在注释里写明，避免下轮误判为
「表里有个不在目录的模型」。

线上 `GET /deepai_code/theos` 仍是账号级 `401 not_available`（VPN 出口，与 §105.5 / §106 一致），
形状是 `{"error":{"message":"DeepAI is not available with a VPN. …","type":"not_available","code":"not_available"}}`；
`/models` 同 Key 同出口仍 **200**，所以目录读数可信。

### 107.4 本版落地

1. `internal/model/types.go`：`AppVersion` 0.3.55 → **0.3.56**（心跳 `v=` 与 Proof `v` 随之更新），注释补 §107；
2. `internal/respstate/budget.go`：只改注释（`mimo-2.6-flash` 已下线、`ergo-1.0` 转付费）；
3. `README.md` / `README.en.md`：应用版本 0.3.56、模型表按 2026-12-04 实时目录重排（10 免费 / 18 付费），
   有效上下文上限的免费模型清单、纯文本模型清单、`gpt-6-astra` → `gpt-6.2-astra` 全部同步；
4. `docs/recon.md`：顶部新增 0.3.56 复核条目（asar 尺寸 / 模块数 / 19 条字面量 / 新端点 / 行为变化 / 目录增量）；
5. 验证：`gofmt -l` 干净、`go vet ./...`、`go test ./...` 全绿。

结论：**wire protocol 零变更**（客户端发出的请求头、车道、心跳、Proof、机器指纹、请求体逐字符相同），
网关只需跟 `AppVersion`；上游新增的买 Theos 入口不实现。真正需要跟进的是**模型目录的三处变化**。

## 108. 2026-12-04 真号 `/theos` 成功路径打通：`not_available` 判的是出口 IP，不是账号

### 108.1 起因

§105.5 / §106 把 `not_available` 定成「账号被上游打了 VPN 标记，换 Key / 换代理 / 加头都无效」。
用户要求再验一次成功路径，并提供了一个住宅代理服务（URnetwork / bringyour）的 **API Key**
（`urn_…`，走 `Authorization: Bearer`）。本轮目标只有两个：**不碰真实购买**、把 `/theos` 200 打通。

### 108.2 方法（可复现）

1. `POST https://api.bringyour.com/network/auth-client`，body `{"proxy_config": {}, "initial_device_state": {"country_code": "us"}}`，
   Bearer 用 `urn_…` Key → 返回 `proxy_config_result`，含
   `https://<auth_token>.<proxy_host>:<https_proxy_port>`（TLS 子域名即鉴权，无需 Proxy-Authorization）。
2. `GET /network/proxies` 列出已有出口（该账号 16 条），逐条用 `curl -x <proxy_url>` 打
   `https://api.bringyour.com/my-ip-info` 记录真实出口 IP / ASN，再打 `/deepai_code/theos`。
3. 台账只落在临时目录，**API Key 与代理 URL 一律不进仓库**（本轮新增的所有文档都没有它们的值）。

### 108.3 读数：16 条出口过 1 条，判定是逐条 IP 信誉

同一 Key、同一台机、同一组头（车道 8 + `X-DeepAI-Code-Machine` = 本机 SMBIOS UUID 的 sha256 +
`Instance` + `Beacon`）：

| 出口 ASN / 城市 | `/theos` |
| --- | --- |
| **RCN 78.105.172.111（Ashburn）** | **200** |
| RCN 78.105.172.198 / .182 | 401 `not_available` |
| Comcast 67.173.122.141 | 401 `not_available` |
| GoCodeIT 23.246.184.30 / .33 | 401 `not_available` |
| Vultr 140.82.53.131 / 199.247.15.59 | 401 `not_available` |
| Peeryx 66.6.59.250 / .251 | 401 `not_available` |
| 3xK 45.3.43.235 / 104.207.54.206 / 216.26.253.189 | 401 `not_available`；两条先吃边缘 `nginx 403`（HTML） |

同一个 RCN 段里 .111 过、.198/.182 不过 —— **ASN 级解释不成立，是单条 IP 的信誉**。
用户此前的 `bringyour` 出口全是机房/被封 IP，所以 §105.5 得出了「账号级」的错误结论。

### 108.4 成功形状（0.3.56 白盒解码的字段全部对上）

- `GET /deepai_code/theos` **200**：`balance 246.00000` / `granted 246.00000` /
  `refresh_at 2026-12-05T01:35:13+00:00` / `lane_version 8` / `check_in{nonce,seconds:600}`，
  以及 **`packages` 七档**：`99→50`、`499→340(+34)`、`999→700(+38)`、`1999→1450(+43)`、
  `4999→3750(+48)`、`9999→7800(+54)`、`19999→16000(+58)`（`bonus` 是档位加成值，不是百分比）——
  与 0.3.56 `DeepAIAccount.ts` 的 `allowancePackages()` 逐字段一致；
- 回传 `X-DeepAI-Code-Check-In: <上一轮 nonce>` → 200 + **新 nonce**（签到链正常）；
- `GET /deepai_code/models` 200 / 28 条；`POST /deepai_code/chat/completions`（`glm-5.3-flash`、stream）
  **200**，`model: zai/glm-5.3-flash`、`delta.content: "pong"`、`usage 250/28`；
- **车道窗口又变了**：4 / 5 / 6 / 7 / 8 全 200，9 / 10 426（`lane_version` 一律回 8）；
- 假 Key + 住宅出口 → 401 `auth_required`（IP 闸仍在鉴权之后）；
- `X-DeepAI-Code-Machine`：当日免费额度**还没发**时缺头回 `403 machine_required`（body 带 `check_in`），
  额度已发后缺头仍 200；值不绑定账号（随机 64 hex 等价），换随机 machine id 也不会再发一份额度。

### 108.5 结论与落地

1. **号没坏**：`not_available` 是出口 IP 判定，住宅/移动 ISP 出口可以完整跑通 `/theos` + 推理；
   机房 ASN 基本白买，且部分出口根本到不了应用层（边缘 403）。
2. 网关代码**不改**：`not_available` 分类、`machine_required` 识别、代理预检的形状都是对的；
   要改的是**代理池筛选口径**——按出口 IP 的信誉/ASN 类型挑，而不是按「能不能连上上游」挑。
3. 文档修正：`README.md` / `README.en.md` §十的「账号级、换代理无效」改为「出口 IP 级、换住宅出口有效」，
   车道窗口与 `machine_required` 触发条件同步；`docs/recon.md` §3 车道行 + §4.3.5 新增逐出口读数，
   §4.3.1–4.3.3 保留为「机房出口」读数并加口径说明。
4. 明确**不做**的事：不调用 `/theos/checkout` 真实购买（用户要求），不改钱包/套餐；
   代理 API Key 只在本机临时目录使用，不写进仓库、`.env` 或文档。

验证：所有读数来自 `curl` 直连（`-x` 代理）+ 本机 0.3.56 客户端凭据，未改动任何账号设置。

### 108.6 网关能不能直接吃到这条成功路径（本轮试了，结论分三层）

**第一层：真号成功路径成立。** 住宅出口 + 车道 8 + `X-DeepAI-Code-Machine` 头 →
`/theos` 200（余额 246 / `packages` 七档 / `lane_version 8` / `check_in`）、
`/chat/completions` 200 流式、`/models` 200。上面 108.4 的全部读数都是这个组合。

**第二层：URnetwork 的共享出口不给你粘住那个「好 IP」。** 观察到的行为是
**每条代理隧道（一次 CONNECT 序列）粘一个出口 IP**：同一个 Go `http.Transport` 连续 3 次
请求出口恒为同一个 IP；但这条隧道背后的 IP 会被供应商随时重分配——同一账号同一代理 URL，
先拿到 `78.105.172.111` / `.170`（`/theos` 200），几十分钟后再拿就是 `78.105.172.96`
（`/theos` 401 `not_available`）。curl 早期每次新建隧道，所以看起来「curl 行、网关不行」；
等出口落到 `.96` 之后，**curl 和网关一样 401**。

用 Go 复刻网关的请求路径（同一个 `http.Transport`、同一组头、同一个目标）在 `.96` 上跑的也是 401，
与网关返回逐字相同 —— **网关没有 bug，是这条隧道当时的出口 IP 被判了 VPN**。

**第三层：想稳定只有「钉住一个已验证的 IP」。** URnetwork 的 `proxy_config.unique_exit`
（UR Pro）就是干这个的；本轮尝试创建时，`unique_exit` + 4 种 `initial_device_state`
写法都被 `200 {"error":{"message":"Invalid location"}}` 挡回（供应商 API/套餐侧问题，不是 DeepAI），
遂停在这里，没有为了「钉 IP」去升级套餐或反复建代理烧配额。

**顺手发现的一个网关侧真缺口（本轮不改代码）**：`internal/proxy.Probe` 只实现 http/https
（CONNECT），**socks5 一律返回 `ErrUnsupportedScheme`**，调用方按「未知」处理 → 日志
`出口代理探测失败（沿用全局出口）`，账号上绑了 socks5 也**不会被使用**。而 URnetwork 的 socks5 口在
Go 里是通的（出口 `78.105.172.40`，`/theos` 200）。属于功能缺口（不是回归），要修就是给 `Probe`
补一个 SOCKS5 握手；做之前，**别把 socks5 配成专属出口**。
（**同日已修**：`Probe` 现在支持 socks5/socks5h，网关能正常预检并启用 socks5 出口 —— 见 §109.2。）

**落地建议（运维口径）**：要长期稳定，选能提供**粘性会话 IP**的住宅供应商（多数按
`session-…` 用户名后缀粘 IP），先用 `curl -x <proxy> https://api.ipify.org` 与一次
`/deepai_code/theos` 验证这个 IP 合格，再把它绑到账号；共享轮换出口只适合人工验证，
不适合挂网关。

## 109. 2026-12-04 SOCKS5 探活 + 登录面收口 + 独立粘性 IP 实测（v0.1.34）

### 109.1 独立粘性 IP：schema 与实测

URnetwork 的 `unique_exit` 是真粘性：同一代理 URL 连续 3 次请求，出口 IP **不变**
（实测 `23.246.184.30` ×3、`143.20.251.128` ×3），`rotate-exit` 也不会挪窝。但**创建时的
schema 与文档渲染不一致**：`initial_device_state` 要放在 `proxy_config` **里面**，放顶层会被
`200 {"error":{"message":"Invalid location"}}` 拒掉。

```json
{"proxy_config":{"unique_exit":true,"exit_class":"residential",
  "initial_device_state":{"country_code":"us"}},"description":"…"}
```

- `exit_class: "residential"` 被接受（不报 `upgrade_required`），但 US/SE/DE/FR/GB/CA/NL/AU/JP…
  16 个国家当天全部 `no_unique_supply` —— 住宅级 unique 出口是**动态供给**，不是配置问题；
- 不限制 exit_class 时能create 出粘性出口，但挑到的多是机房/灰池 IP：`23.246.184.30`（GoCodeIT）、
  `143.20.251.128` 对 `/theos` 都是 401 `not_available`；
- 结论：**粘性 IP 能拿到，但「粘住的正好是一个能过 DeepAI 的住宅 IP」当天拿不到**。
  要长期可用，得等 residential 供给，或换能给会话级粘性住宅 IP 的供应商。用完即删
  （`POST /network/remove-client`），没有留在账号上。

### 109.2 `internal/proxy`：Probe 支持 SOCKS5（+ 模块拆分）

`Probe` 之前只实现 http/https 的 CONNECT，socks5 直接 `ErrUnsupportedScheme`，调用方（出口预检）
把它当「未知」→ 回退全局出口，**账号上绑了 socks5 也不会被使用**。

本轮：

- 新增 `internal/proxy/socks.go`：RFC 1928 握手（no-auth / RFC 1929 用户名+空密码）+
  CONNECT（ATYP=DOMAIN，与推理请求一致），应答码翻成人话（`连接被拒绝` / `出口规则不允许` /
  `主机不可达` …）；
- `probe.go` 拆成 `dialProxy`（TCP / https 的 TLS）+ `probeHTTPConnect` + 一个按 scheme 分发的
  `Probe`，对外签名与错误语义不变；
- 单测覆盖：无认证成功、用户名+空密码成功（`socks5://token@host:port`）、认证被拒、CONNECT 被拒、
  目标缺端口、连不上代理；
- **网关实测**：`PROXY_POOL=socks5://<token>:@<host>:7123` 启动 → 日志从
  「出口代理探测失败（沿用全局出口）… unsupported scheme」变成「出口代理可用，已启用专属出口」，
  `checkin` 经该出口发出（2.9 s）。出口本身当天下班时仍被 DeepAI 判 `not_available`（§108.6），
  **但与探活能力无关**：这次验的是「socks5 出口终于会被真的用上」。

### 109.3 浏览器登录：三层收口

1. **本地会话（`internal/server`）**：`login.go` 拆出 `login_session.go`（会话 / 存储 / TTL 回收 /
   会话丢失文案），HTTP 处理器留在 `login.go`。修掉一个真丢结果的顺序错误：
   **轮询先看 TTL 再看结果** —— 兑换在 10 分钟内完成、轮询晚到几秒时会被判「过期」，
   而 code 已经作废，用户只能重登。现在先取结果，只有「没有结果且超时」才算过期。
2. **错误分类**：新增 `loginFailure()`（取代 `loginExchangeError()`），先认上游 `error.code`：
   - `not_available`（出口被判 VPN）→ 502「换住宅出口 / 关 VPN 后重新发起」；
   - `auth_required` / `invalid_api_key` → 400「登录已失效」；
   - `machine_required` → 502「需要在能读 SMBIOS 的宿主上登录」；
   - 其余 400/401/403 → 仍是「code 已用过 / 过期」，429 → 限流。
   本机回调那一页也改用同一套文案（之前只回一句英文 502，用户看不懂真正原因）。
   `model` 新增 `CodeNotAvailable`（带注释说明它是出口 IP 级判定）。
3. **上游兑换（`internal/deepai`）**：对齐 0.3.56 的响应身份字段 —— `account_id` 必须是十进制
   （首位非 0、≤20 位），`legacy_account_ids` 必须是 64 位小写 hex 数组且只在 `account_id` 存在时出现；
   形状非法直接拒登录（响应被篡改或契约变了）。**有意不校验**「legacy 列表是否包含
   `sha256(api_key)`」：那个哈希的盐是桌面端私有约定，猜错会把正常登录全拒掉，对网关也没有收益。

### 109.4 验证

- `gofmt -l` 干净、`go vet ./...`、`go test ./...` 全绿（新增 SOCKS5 5 例、登录 2 例、兑换身份 8 例）；
- 真号侧：socks5 出口经网关预检启用并发出 `/theos`（出口被判 VPN 属预期，见 §108.6）；
- 粘性 IP：`unique_exit` 出口 IP 三次一致，`rotate-exit` 不变；residential 供给当天为空。

## 110. 2026-12-04 浏览器登录：`轮询失败：Failed to fetch` 的根因与收尾竞争（v0.1.35）

### 110.1 症状

线上（v0.1.34）粘贴回调 URL 后控制台报 **`轮询失败：Failed to fetch`**，粘贴用的回调是
`http://127.0.0.1:46261/auth-callback?code=…&state=8403…`。检查时该会话已 404（code 一次性、已作废），
实例存活且 uptime 已超 10 分钟 —— **不是进程重启**。

### 110.2 根因：迟到的轮询把终态盖掉

`Failed to fetch` 是浏览器级 `TypeError`：请求**没有拿到响应**（连接被重置 / 系统代理掐断 /
页面在请求飞行途中被导航走）。网关的 4xx/5xx 都会带中文文案与状态码，不会出现这句。

而控制台的轮询是每 2 s 一次 `POST /admin/api/login/poll`，收尾路径有三条会**中止在途请求**：

1. 粘贴回调成功 → `stop()`；
2. 取消 / 会话过期 → `stop()`；
3. 任一请求 401 → `decodeResponse` 清口令并 `location.replace("/login")` —— **页面跳走，在途 fetch 直接中止**。

旧代码里 `poll()` 的 `.catch` **无条件** `stop()` + `setStatus("轮询失败：…")`，于是那条被中止的
请求把真实结果（甚至刚才的「登录成功」提示）盖成了 `Failed to fetch`。第 3 条最常见：会话里的
管理口令是旧的 → 401 → 跳登录页 → 在途轮询中止 → 看到的就是这句。

### 110.3 修复

- `oauth.js`：`poll()` 记住本次 `mySid`，**会话已在别处收尾时丢弃迟到结果与错误**；
  粘贴流程同样加保护。网络类错误（`status` 缺失的 TypeError/超时）先 1 s 重试一次，
  仍失败才报错停表 —— 一次连接抖动不该让 10 分钟有效的登录重头再来。
- 语义澄清：`state` 是会话的 CSRF 值，**不是** `session_id`；粘贴要用控制台里那次会话。

### 110.4 顺带补的日志（此前的真正空白）

登录链路在容器日志里**完全不可见**（`/admin/api/logs` 只记推理请求），所以线上出问题时只能靠猜。
现在三行、均不含凭据（不记 code、不记 Key、session 只取前 8 位）：

```
浏览器登录已发起      session=xxxxxxxx port=46261 loopback=true
登录兑换失败          session=xxxxxxxx via=paste|loopback status=401 code=not_available err=…
登录成功并已入池      session=xxxxxxxx account=f4c3e26c8cc7ab1b new=false username=…
```

排障顺序因此变成可判定的：日志里「已发起」之后没有下文 → 请求没到网关（网络/代理/跳转）；
有「兑换失败」→ 看 `status`/`code`（`not_available` 就是出口被判 VPN，见 §108）；有「已入池」→ 前端收尾问题。

### 110.5 验证

`gofmt -l` 干净、`go vet ./...`、`go test ./...` 全绿；`node scripts/console-smoke.mjs` 全过；
`sh scripts/lint.sh --no-test` 通过。

## 111. 2026-12-04 发版后前端仍是旧的：CDN 把 `/js/*.js` 缓存了一天（v0.1.36）

### 111.1 现场

v0.1.35 部署完成后 `/healthz` 已是 `v0.1.35`，但 `/js/oauth.js` 里 **没有**新逻辑
（`mySid` / `isNetworkError` 一个都搜不到）——也就是说 §110 的登录修复对用户不可见。

### 111.2 根因：缓存键只有路径

`*.go.altare.global` 走 Cloudflare（响应头 `CF-Ray` / `CF-Cache-Status`）。对比同一文件：

| 请求 | CF 行为 | 响应头 | 内容 |
| --- | --- | --- | --- |
| `GET /js/oauth.js` | **HIT**（Age 9s） | `Cache-Control: public, max-age=86400` | 旧（无 `mySid`） |
| `GET /js/oauth.js?v=35` | **BYPASS** | `Cache-Control: public, max-age=14400` | **新（5 处 `mySid`）** |

源站本来发的是 `Cache-Control: no-cache` + ETag（`web.ServeAsset`），但边缘把静态按扩展名
缓存并改写成了 `max-age=86400`。于是：HTML 是新的（`no-store`），它引用的模块却还是旧缓存 —— 
二进制升级了、前端没升级，表现就是「发版无效」。

### 111.3 修法：路径不变，缓存键随版本变化

`internal/server/web`：

- `ServeAssetVersion(w, r, name, ver)` 输出资源前做一次重写（`versioned`）：
  - JS：`from './x.js'` → `from './x.js?v=<ver>'`，`import('./x.js')` 同样处理（只认真正的
    import/export 语句，正文里的同形字符串不动）；
  - HTML：`<script src="/js/…">`、`<link href="/style.css">` 补 `?v=<ver>`；
- ETag 基于**重写后**的字节计算，同一版本内仍是 304 命中；
- 资源路径与导入关系不变，不需要构建步骤、也不需要重命名文件；
- `internal/server` 三处入口（`/`、`/login`、`/js/*`）改为传 `s.Version`。

这样每次发版所有模块 URL 都换新的缓存键，边缘必然回源，旧条目自然过期。

### 111.4 验证

- 单测 `internal/server/web/assets_test.go`：静态/多行/动态 import、HTML 引用、已带 `?v=` 不重复追加、
  `ver` 为空时原样输出；
- `gofmt -l` 干净、`go vet ./...`、`go test ./...`、`node scripts/console-smoke.mjs`、`scripts/lint.sh --no-test` 全过；
- 部署后按 `GET /` 与 `GET /js/oauth.js?v=<ver>` 复核（见 §111.2 的判据）。

## 112. 2026-12-04 独立 IP 出口（`unique_exit`）批量实测与落地口径（纯运营，无代码变更）

### 112.1 结论先行

URnetwork 的 `unique_exit` 是**真粘性**（同一 URL 出口 IP 恒定，`rotate-exit` 也不动），
能过 DeepAI 的那条一旦找到，整套号池就能跑起来：本轮 12 个账号全部 `checkin` 200，
`/v1/chat/completions` 200（`glm-5.3-flash` → `pong`）。

但供给是**动态且稀缺**的：一晚之内建了约 60 条尝试，最终只有 1 条可用（`sa`，
出口 `176.44.86.136`），其余要么 `no_unique_supply`、要么出口 IP 被判 VPN
（`us/de/fr/gb/nl/se/fi/cz/at/es/kr/sg/in/tr/ae/hu/ph/vn/my` 等）。

### 112.2 三个必须记住的口径

1. **用 https 子域名 URL，不要用 socks5 端口。**
   `https://<auth_token>.<proxy_host>:<https_proxy_port>`（TLS 即鉴权）可用；
   同一 client 的 `socks5://<token>:@<host>:<socks_port>` 在这批上直接 `000`
   （连接就失败），写进 `PROXY_POOL` 会让出口整体不可用。
2. **改完 `PROXY_POOL` 要等 20–40 s 再 `checkin`。**
   出口预检（`internal/proxy.Probe` + 一次真实 GET）没过时，`clientFor` 会**沿用全局出口**，
   现象是「所有账号一起 401 `not_available`」——本轮两次被它误导，误以为账号被标记。
   判据只有容器日志里的 `出口代理可用` / `出口代理探测失败`。
   顺带更正：`pwvjkhiq1hwz`、`bharatarelli203`、`laoda0226`、`8gzfvzkw2s` 等此前判为
   「账号级标记」的号，在干净出口上全部 200 —— **没有账号级标记这回事**，只有出口当时的质量。
3. **清理要按「host:port」比对，不是按 URL 字符串。**
   本轮一次清理脚本用 `url.split('@')` 取 host，对 https 形式（token 是**子域名**、没有 `@`）
   全部匹配失败，把 6 条已验证可用的出口一起删了，直接把池子清空——恢复靠重建（又一轮筛选）。
   正确做法：比对 `proxy_host:https_proxy_port`。

### 112.3 落地

- `PROXY_POOL`（线上环境变量）= 当前唯一可用的一条独立出口；12 个账号全部绑定它；
- 独立 IP 名额有限，**没通过的要立刻 `POST /network/remove-client`**，否则下次 `no_unique_supply`；
- 单条出口是单点：`sa` 一旦被判，全池立即 401，需要重跑「建 5~10 条 → 逐条 `/theos` 筛」的流程。

### 112.4 后续

供给会轮换，建议隔一段时间再跑一次批量建（每国一条、`/theos` 200 才留），
把可用出口扩到 3~5 条，再按账号分配，避免全部压在一个 IP 上。

## 113. 2026-12-04 容器接入 tailnet（userspace tailscaled）+ CF 隧道为何不可用（v0.1.37）

### 113.1 背景

号池的住宅出口放在另一台机器（liziai）的 mihomo 上，其中 `RESI-BRINGYOUR-1/2` 两个住宅节点
`/theos` 实测 200。但网关（Altare / 阿姆斯特丹）连不到那台机器：

| 路径 | 实测 |
| --- | --- |
| 公网 `106.12.35.30:17915` | 网关侧 `dial tcp … i/o timeout`；liziai 上抓包日志 **0 包**（云厂商入站就挡在机器外） |
| tailnet `100.102.148.11:17915` | 只有已入网的机器可达 |
| **Cloudflare Tunnel**（命名隧道 + 自有域名 + 认证 listener） | 明文 HTTP 能过（200），但 **CONNECT 被 CF 边缘拒绝**：`HTTP/1.1 400 Bad Request` + `Server: cloudflare` —— 不能当 HTTPS 代理用；顺带 `trycloudflare` 快速隧道直接 429 |

所以只剩一条路：**让容器自己进 tailnet**。

### 113.2 做法：userspace tailscaled + 入口脚本

- `Dockerfile`：`apk add tailscale`（Alpine 3.20 community 有 1.66.4，两架构都有），
  `ENTRYPOINT` 换成 `scripts/docker-entrypoint.sh`，`CMD ["deepaicode2api"]`；
- `scripts/docker-entrypoint.sh`：设了 `TS_AUTHKEY` 才启动
  `tailscaled --tun=userspace-networking --socks5-server=127.0.0.1:1055
  --state=/data/tailscale/tailscaled.state`，然后 `tailscale up --authkey … --accept-dns=false`，
  等拿到 `100.x` 再 `exec deepaicode2api`；**没设 `TS_AUTHKEY` 时行为与以前完全一致**；
- **必须给 `--operator`**：容器以非 root 运行，缺了它 `tailscale up` 会以
  `Use 'sudo tailscale ...' or --operator` 拒绝（v0.1.37 首版踩到，v0.1.38 修）；
- 用 userspace 模式的理由：容器里没有 `/dev/net/tun`，也拿不到 `NET_ADMIN`（镜像以 uid 10001 运行）；
  userspace 只走用户态 socket，普通用户可跑；
- 状态落在 `/data/tailscale/`（持久卷），重启复用，不会每次重新登录。

### 113.3 落地方式（运维）

```bash
altr docker env set deepaicode2api TS_AUTHKEY=tskey-auth-…      # secret，只写一次
altr docker set deepaicode2api --tag v0.1.37                    # 重部署
altr docker env set deepaicode2api \
  PROXY_POOL='http://gw:<pw>@100.102.148.11:17915,http://gw:<pw>@100.102.148.11:17916'
```

对端（liziai）用 mihomo `listeners` 给每个住宅节点单开一个带认证的 http 口：

```yaml
listeners:
- name: gw-resi-1
  port: 17915
  proxy: RESI-BRINGYOUR-1
  type: http
  users: [{username: gw, password: <pw>}]
```

实测（liziai 本机）：17915 → 107.180.146.x、17916 → 70.187.228.155，两个都 `/theos` 200。

### 113.4 口径

- 认证放在 mihomo listener 上（`users:`），不靠「端口不可达」当安全边界；
- 这些端口只在 tailnet 内监听，公网不暴露；
- 改 `PROXY_POOL` 后仍要等 20–40s 预检再 `checkin`（§112 的坑同样适用）。

## 114. 2026-12-04 生产迁移到 liziai（真 VM，root + systemd + CF 隧道）（v0.1.45 二进制，无代码变更）

### 114.1 为什么换主机

§113 的结论是容器里 tailscaled 起不来（平台锁 uid 10001，Linux 的 tailscaled 只允许 root 改 prefs）。
原计划迁到 Altare **Workstation**，但创建被计费拦下：

```
error: Workstations beyond what your plan includes is billed by usage,
       so it needs your billing details and a card first.
```

于是改用用户自己的 **liziai**（真 VM，root + systemd，mihomo 就装在它上面）。

### 114.2 落地

| 项 | 内容 |
| --- | --- |
| 服务 | `/etc/systemd/system/deepaicode2api.service`（`Restart=always`，`EnvironmentFile=/etc/deepaicode2api.env`） |
| 二进制 | `/usr/local/bin/deepaicode2api`（release v0.1.45 linux/amd64） |
| 数据 | `/var/lib/deepaicode2api/deepaicode2api-data.json`（从 Altare app 的 `data/deepaicode2api-data.json` 拷出，20,671 B / 12 账号） |
| 监听 | `127.0.0.1:10087`（不对外开端口） |
| 对外 | Cloudflare 命名隧道 `deepai-gw-vm` → `http://127.0.0.1:10087`，域名 **https://gw.liziai.cloud** |
| 出口 | `PROXY_POOL` = 1 条 UR 独立出口（详见 §112） |

验证：`/healthz` → 12 账号 / ready 12 / models 31；`checkin` 12/12 OK；
`POST /v1/chat/completions`（`glm-5.3-flash`）→ 200 `pong`。

### 114.3 mihomo 当班全灭

按计划先把 `PROXY_POOL` 指向本机 mihomo 的两个住宅口（`127.0.0.1:17915/17916`，带 `users` 认证）：
从 shell 直连能拿到住宅 IP（78.105.172.103 / 76.239.36.24），但用真实账号 Key 打 `/theos` **全部 401**；
再把 GLOBAL 逐个切到 28 个节点扫一遍，**0 个 200**。同一时刻 UR 那条独立出口仍是 200 —— 说明是
「住宅供给当班被上游判定」，不是配置问题。于是回退到 UR 出口，mihomo 的口子留着随时可切。

### 114.4 注意

- CF 隧道能转发**明文 HTTP**（所以网关放在隧道后面给客户端用没问题），但**不允许 CONNECT**，
  所以「把 HTTP 代理放进隧道」这条路仍然不通（§113.1）。
- 管理密码、网关密钥、mihomo/CF 凭据都在 `exports/`（gitignore）。
- 旧 Altare app 仍在跑同一份状态副本；迁移确认后建议停掉，避免两边重复 checkin。
