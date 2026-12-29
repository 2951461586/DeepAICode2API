# 改造记录（2026-11）

一轮以「可交付、可回归」为目标的改造。在这里按时间顺序记下**根因 → 决策 → 验证**，
方便以后判断某项设计为什么长这样，以及哪些结论是实测出来的、哪些是推断。

完整的方案与验收标准见 `optimization-plan.md`（那是施工前写的计划，本文是施工后的事实）。

**本文是索引，条目正文按编号分卷**（2026-12 拆分，单文件曾 492 KB）：
[`001–030`](changes/entries-001-030.md) · [`031–060`](changes/entries-031-060.md) · [`061–090`](changes/entries-061-090.md) · [`091–114`](changes/entries-091-114.md) · [`115–144`](changes/entries-115-144.md) · [`145–`](changes/entries-145-174.md)（最新卷，写到 174 再开新卷）。

### 索引（倒序，最新在前）

**版本 → 条目**（发版时对着这里找本次改了什么）：

| 版本 | 条目 | 一句话 |
| --- | --- | --- |
| v0.3.22 | 145 | 12-29 线上扫描五项优化：Anthropic body_cap 400 文案改成 claude-cli 认得、的 `prompt is too long: …`（之前同 body 原样重试 4 次）；`checkin_block_ms` 2000 + `log_keep` 10000（线上 PATCH）；`pool-heal.py` 摘掉只绑停用号的闲置出口（池 > `POOL_TARGET` 时）；`docs/models.md` 同步到 41 条（2 免费 / 默认 beam-contributor）；`drift-check.sh` 加公开 `/healthz` 硬指标拨测（CI 每周） |
| v0.3.21 | 144 | 修 P2-7 根因：`not available on this endpoint` 一次即事实（删掉 5 分钟 / 2 次失败窗口）、不可用 TTL 10 分钟 → 45 分钟（> canary 15 分钟周期）；上线后 `fallback_model` 改回空（上游 nemotron 已恢复，`default_model` 回目录默认） |
| v0.3.20 | 144 | 二次扫描（38 条 / `glyph-cluster` 下线 / 计费仍摇）+ 线上停用负余额号 `zupxzenogljb` + `models-diff.py` 漂移分级（结构性 exit 1 / 计费只报告）与 `--sync` 重写 `models.md` + body cap 已拒请求不再打「接近阈值」WARN；上线后发现默认模型 `nemotron-3.5-lightning-free` 被上游全端点 400，先 `fallback_model=flint-v1.1` 临时恢复 canary（根因待修） |
| v0.3.19 | 143 | 修 pool-heal 判活盲区：出口预检成为网关一等事实（`GET/POST /admin/api/exits`、强制重探跳过 10 分钟 TTL、checkin 结果带 `exit`、healthz `exits_failed`），`pool-heal.py` 判死 / rotate / 新候选复验改按出口预检（旧网关自动回退账号口径；全池预检失败时先确认兜底路径） |
| v0.3.18 | 141 | 例行扫描（2026-12-23）：客户端 0.3.61 白盒复核（车道仍 10，推理协议面零变更，只跟 `AppVersion` 到 0.3.61；beacon 可选 `ad=`、`X-DeepAI-Code-Surface: cli`、`/deepai_code/device/` 属协议面外）；上游目录稳定到第三变体 C（39 条 17 免费 / 22 付费 / 默认 `glm-5.3-flash`，新增 4 个免费模型）；线上 audit 0 FAIL / 2 WARN、502 3.5%、400 以 176 条 body cap 为主 + 22 条 `model_not_found`；顺手修 `drift-check.sh`/`prefix-churn.mjs` 的默认网关地址（旧的 liziai 域名已下线）；tag `v0.3.18` 上线（digest `4c275844…`，目录此时回 D 变体 4 免费 / 默认 nemotron） |
| v0.3.17 | 140 | 例行扫描 + 上线：客户端 0.3.60 零漂移；上游目录两份变体交替（A 4 免费/默认 `nemotron-3.5-lightning-free` 为线上当前值；B 13 免费/默认 `glm-5.3-flash` 在 01:36Z/06:40Z 两次出现，07:03Z 重启又回 A），`claude-sonnet-5-5`/`claude-opus-5-5` 名称改 5.6；线上 audit 0 FAIL / 2 WARN、502 5%；tag `v0.3.17` 上线（`pool-heal.py` `short()` 日志脱敏生效：13 出口全活、标签仅 host）；文档同步 `models.md`/`limitations`/`api.md`/README |
| v0.3.16 | 139 | 扫描收口：`pool-heal.py` `ekey()` 剥 `user:pass@`（修 5 条认证 SOCKS5 出口绕过网关判活的盲区，selfcheck 加断言；07:37Z 首轮 13/13 全 `活`）+ `deploy-altare.sh` 控制面 `altr` 调用重试 3 次（含 already deploying）+ 文档同步 `pool-v2.txt`/13 出口 + 部署上线 `v0.3.16`（07:36Z，健康）；客户端 0.3.60 零漂移；目录部署后再扫 `subq-savant-1.4` 下线 / `flint-v1.1` 新增（仍 35 条 4 免费 31 付费）并同步 `models.md` |
| v0.3.15 | 138 | 容器内出口池自愈循环 + `PROXY_POOL_FILE` 热重载（Dockerfile 内置 python3/curl/pool-heal；入口首启播种池文件并 unset `PROXY_POOL`，后台循环每 30 分钟以 app 用户跑 pool-heal，日志 `[pool-heal]`）；线上切 `PROXY_POOL_FILE=/data/deepaicode2api.pool.txt` + `UR_API_KEY`，首轮 8 出口全活；旧 VM timer 残留与项目测试/临时/备份文件清理 |
| v0.3.14（部署） | 137 | 例行扫描：客户端仍 0.3.60 零漂移；目录 02:03Z 短暂出现「13 免费 / 默认 glm-5.3-flash」变体、02:10Z / 02:18Z 两次拉取又回到「4 免费 / 默认 nemotron」（上游目录摇摆，models.md 不动、写入 limitations）；v0.3.14 真正上线（tag 已指但未拉新镜像，`redeploy` 后 digest `0d147ae`）；body cap 线上 196608 → 192512（188 KB，治 192–194 KB 请求流式 2m 无数据 502）；`audit.py` 7 PASS |
| v0.3.14 | 136 | PR #17 移植：`theos_exhausted`（QuotaUntil）只拦付费模型 —— `EligibleForQuota` + `PlanOrder` fallback 档忽略 QuotaUntil + `HasEligibleFor` 同口径 + `markResult` 成功不清 QuotaUntil；用线上两个负余额账号（`pwvjkhiq1hwz` / `zupxzenogljb`）真实数据做集成验证：付费避开、免费仍 200 |
| v0.3.13 | 135 | 续深化：4 条流式写入器合并为**提交点状态机**（首字节前出错回 HTTP 错误信封、之后回协议内 error 事件；SSE 头惰性提交）+ 选号计划 `pool.PlanRoute` 并入 sticky / 同号重试 / 出口冷却（`poolsvc.Route` 唯一执行入口）+ `audit.py` 并发下对账重试收敛；线上 S1/S2 对账 Δ=43 全 PASS |
| v0.3.12 | 134 | 深入重构（减法）：单一结果事实流（`OutcomeFailed` + `recordOutcome` 唯一写入 + `gateway_outcomes_total`，修 `/metrics` 端点直方图漏 label 的重复样本 bug）+ 错误策略单源 `policyFor`（Anthropic 超时统一 504）+ 纯函数选号规划 `pool.PlanOrder`（preferred/quota/fallback 可解释）+ 模型可用性事实 `modelhealth`（`model_not_found` 10 分钟时效、默认模型自动降级、`/healthz.models_unavailable`）+ `scripts/audit.py` 证据管线；线上 S1/S2 对账 Δoutcomes=Δstats=Δlogs=48 全 PASS |
| v0.3.11 | 133 | 线上深度扫描七项优化：body-cap 400 标准错误码 `context_length_exceeded`（三套路由）+ 流式首字节预算拆到 `first_byte_sec`（治 251 条 2m 空闲误杀）+ `output_len` 计入工具调用 + 粘性号 409 先等再同号重试（保前缀缓存）+ `assign-proxy` 指定出口（8001→8004 挪号）+ 版本检查 403 回退/失败缓存 60s + `log_keep` 3000 / `request_timeout` 300；同轮上游目录 33→35（免费 11→4、`default` = `nemotron-3.5-lightning-free`）；线上压测 16/24/32 并发全 200 |
| v0.3.10 | 132 | 客户端 **0.3.60** 同步：白盒复核（0.3.59 → 0.3.60 双包 diff）唯一协议变更是车道 **9 → 10**（`Theos:"10"`）+ `AppVersion`；`LaneVersion` 10 / `AppVersion` 0.3.60 已跟，上游实测 9 / 10 放行、11 返 426；模型目录 33 条四列零漂移（`models-diff.py` 改读 `catalog_context_window`） |
| v0.3.9 | 131 | issue #16 排查与收口：线上 `/v1/messages` + `deepseek-v4.1-flash` 单会话 31 分钟涨到 104 → 1313 条消息 / 1.66 MB 才被上游 400（context window），期间 502 unexpected EOF / 408 time limit 被客户端原样重试 —— 根因是上游 ~196 KB 静默砍头（issue #7）叠加 `/v1/models` 仍声明 320k + `body_cap_mode=warn` 透传。改用统一可用上限 40000 下发（`context_window` 即可用值，上游标称另放 `catalog_context_window`）、`body_cap_mode` 默认 `reject`（400 文案带压缩提示） |
| 未发版（v0.3.7 之后） | 130 | 例行扫描：客户端仍 0.3.59（零漂移）；模型目录 32 → **33**（新增 `qwen-4-35b-a3b` / `deepseek-v4.1-flash-1214` / `gpt-6.3-astra`，下线 `qwen-3.8-flash` / `gpt-6.2-astra`）并刷新 docs/models.md；线上 v0.3.7 健康，观测到 `lane_upstream=10`（只观测不抬车道）；geonode 公开代理列表 500 条实测 0 条可达，不接入出口池 |
| v0.3.2–v0.3.7 | 129 | Altare 迁移验证：Go 机器上跑同一份二进制 + 同一份 mihomo 配置 + 线上加密状态，17 次请求全 200、出口 IP 与 liziai 逐条相同 → 上游只认出口信誉；据此把 mihomo 打进镜像（`/data/mihomo/config.yaml` 存在才启动）供 Altare Docker App 用；同日切为生产（liziai 清数据），发布收成 `scripts/deploy-altare.sh` |
| 未发版（v0.3.0 之后） | 128 | 全池被判 VPN 的数据面中断（17:58 起全量 401，`/healthz` 仍 ready=12）：实测只有 `cl` 住宅对端干净、且只有一个对端 IP；`pool-heal.py` 新建候选改为 `cl` 优先（原先按时间取模轮转，20 次撞不到几次）；canary 不再把「出口预检未落地→退直连」的 DNS 污染超时当上游结论；仓库补上线上手改的 `foreign()`（`glados-*` client 保护）。现场换池 + reassign 后真调 200、canary `recovered=true`。同日跑全量国别筛选（58 国）：干净 5 国（cl/tw/dz/mx/co）、not_available 38 国、8 国无隧道；`check_in_refused` 是账号级节流而非出口判死。据此增补到 3 条出口（4/4/4） |
| v0.3.0 | 127 | 例行扫描无漂移（客户端仍 0.3.59 / 车道 9 / 目录 32 条零差异、真调 200）；补**上游端到端自检 canary**（15 min 免费模型最小请求，`/healthz` 出 `canary_*`）、`/healthz` 与概览共用 `statusPayload()`、`encrypted` 改看磁盘真实状态；新增 `drift-check.sh` + `models-diff.py` + 每周 CI、`pool-heal.py --selfcheck`；文档去重（models.md 删累积复核段、split-plan 固化决策、lessons §7 黑盒测试规则） |
| 未发版（v0.2.9 之后，脚本侧） | 126 | 线上出口池更新：VPN 被拒的出口原先落进「非出口错误 → 不动」（文案里没有 `not_available` 错误码），5 个号实际已不可用；`find_dead()` 改按文案识别，且只在有别的活出口（或池子就 1 条）时才按死出口替换，全池被拒仍不动。现场 rotate 同 /24 无效 → 挪号 + 摘出口，修好后增补一条新出口，池 3 条 / 12 号 4-4-4，真调 200 |
| v0.2.9 | 125 | 客户端 **0.3.59** 例行同步：`latest.yml` 12-10 04:56Z 发布，白盒复核 `DEEPAI_LANE_HEADERS` 仍是 `Theos:"9"`，6 个头 / 端点 / 心跳 / 机器指纹 / Proof 输入 / 两个 `openai-completions` 副本全部逐字节相同 → 协议面零变更，只跟 `AppVersion`；模型目录仍 32 条逐字段零差异。客户端侧新增（不用跟）：可选目录字段 `compaction`、每模型思考档位表、`deepseek-v4.1-flash-fast` 回喂 reasoning、`/web_search` 托管扩展移除 |
| v0.2.7 / v0.2.8 | 124 | 模型目录 31 → **32**（11 免费 / 21 付费）：免费 `mimo-2.6-flash` 重新上线、`mimo-2.6-pro` 转付费 1 Theos、`muse-ember` 改名 `Muse Ember 1.1` 且标称上下文抬到 1,048,576（实测仍 320k）；客户端仍 0.3.58、车道 9 实测仍通，协议面零变更。同轮两个线上 bug：① `pool-heal.py` 只在判出死出口时才增补，线上池子因此从 3 条掉到 1 条；② 目录刷新 / 车道探测走直连（`s.Up` 而非 `s.clientFor`），撞 DNS 污染后线上目录永久停在旧值（v0.2.8） |
| 未发版（v0.2.6 之后） | 123 | 出口池定时自愈：`scripts/pool-heal.py` + systemd timer 每 30 分钟「网关路径判死 → rotate / 新建候选 / 挪号」，生产切 `PROXY_POOL_FILE` 热重载；附 0.3.58 本机升级与 recon 补块（`binCli` 12.85 MB、车道 9），重筛实测住宅级 `unique_exit` 零供给、curl 筛 ≠ 网关实拿 |
| v0.2.6 | 122 | 客户端 0.3.58 同步与车道升至 9：官方三端更新源 13:48 发布 0.3.58，白盒复核 `DEEPAI_LANE_HEADERS` 从 8 抬至 9，其余 6 个头 / Proof / 心跳 / 机器指纹 / 端点 / `openai-completions.js` 零变更；上游 15:45 已关闭车道 8（仅 9 返 200），模型目录仍 31 条零差异 |
| v0.2.5 | 121 | 代码审计 P2 四项收口：`openModel` 拆分出 `tryOpenAccount`、`ResponsesStreamWriter` 迁入 `internal/gateway` 与 Anthropic 对称并共用 `sw.sendJSON`、收窄前端 8 处冗余 `export`、校准 `proxyEgressKey` 注释 |
| v0.2.4 | 120 | 代码审计 P1 四项收口：`proxyClientCache` 换池/删号后回收并关空闲连接、`applyLane` 去重收敛到 `Runtime` 拉取真源、`checkInStore` 值嵌入消除零值并发竞态、`WarmCheckIns` 感知 `401 not_available`/WAF 提前冷却出口 |
| v0.2.3 | 119 | 修两项线上风险：① `deploy-vm.sh --prune-registry` 无标签截断改为「最新待删带 tag 版本」（避免删掉保留版子清单）+ 去 bashism，并清掉 GHCR `v0.2.0`；② 出口抖动三根因：预检 TTL 过期改为 stale-while-revalidate（补 `CloseIdleConnections`）、`401 not_available` 按出口级拒绝冷却不惩罚账号、`liziai` 代理池剔除漂移出口收敛到 3 条粘性出口（12/12 `ok`） |
| v0.2.2 | 118 | 客户端 0.3.57 例行同步：`binCli` 与 0.3.56 同尺寸、diff 只有 Sentry debugId / chunk 改名 → 协议面零变更，只跟 `AppVersion`；模型目录 28 → **31**（新增 `inkling-2-mini` / `minimax-m4` / `step-5`）；本机静默升级 + 清安装包 |
| 未发版（随 v0.2.1） | 117 | 部署与清理合并成 `scripts/deploy-vm.sh`（scp → sha256 → 备份 → install → 版本门禁 → 清理线上/本地/GHCR）：附一次真实事故 —— `--prune-registry` 的多行 keep 匹配失效把两个保留 tag 删光，已按 tag 重跑 image.yml 重建并加两道闸 |
| v0.2.1 | 116 | 出口冷却自锁：冷却又参与「走不走专属出口」的决策，退回全局出口（无全局出口 = 直连）后撞 DNS 污染失败，又把冷却续到上限，2 小时零成功请求；改为「预检通过就用」+ 预检成功清冷却，新增回归用例 |
| v0.2.0 | 115 | 文档与治理债（无数据面改动）：README 994 → 227 行（八节平移成 `docs/*.md`，英文版同步瘦身）、`docs/changes.md` 492 KB 分卷、覆盖率门禁 12 → 22 包全覆盖 + 漏设断言、`deepai` / `gateway` 补包文档、控制台主区居中 + 收起侧栏时隐藏项目 Logo、`mask()` 与 `MaskSecret()` 去重 |
| v0.1.45（部署） | 114 | 生产迁到 liziai 真 VM（root + systemd + CF 隧道 https://gw.liziai.cloud）：12 账号 ready / checkin 12/12 / chat 200；mihomo 住宅节点当班 0/28 可用，回退 UR 独立出口 |
| v0.1.37 | 113 | 容器入 tailnet（userspace tailscaled + `TS_AUTHKEY`，无 key 时行为不变），让号池能用 tailnet 内网里的 mihomo 住宅出口；CF 隧道实测被边缘拒绝 CONNECT（400） |
| v0.1.36（运营） | 112 | 独立 IP 出口（`unique_exit`）批量实测与代理池落地：https 子域名 URL 才可用（socks 端口是死的）、改池后要等预检完成再 checkin（否则全量 401 误判）、12 号共用 1 条出口 |
| v0.1.36 | 111 | 控制台资源改按版本化 URL 输出（`?v=<version>`，服务端重写 import）：CDN 把 `/js/*.js` 缓存一天，导致发版后前端仍是旧逻辑（v0.1.35 的登录修复因此没生效） |
| v0.1.35 | 110 | 浏览器登录收尾竞争：迟到的轮询结果不再覆盖终态（误报「轮询失败：Failed to fetch」）、网络抖动重试一次；新增登录发起 / 兑换失败 / 入池成功三行日志 |
| v0.1.34 | 105–109 | 客户端 0.3.56 同步（客户端发出的字节零变更，只跟 `AppVersion`）+ 模型目录改为 **10 免费 / 18 付费**（`glm-5.4` 新增、`mimo-2.6-flash` 下线、`ergo-1.0` 转付费）+ `not_available` 改判为**出口 IP 级**（住宅出口打通真号 `/theos`）+ SOCKS5 探活 + 浏览器登录三层收口 |
| v0.1.33 | 104 | issue #8：控制台密钥列表保持默认脱敏，新增 `POST /admin/api/keys` `action=reveal`（`Cache-Control: no-store`）与行内「显示 / 隐藏」/ 一键「复制」（剪贴板不可用时退回 `secretDialog`） |
| v0.1.32 | 102、103 | 客户端 0.3.54 同步复核（wire protocol 零变更，只跟 `AppVersion`）+ 协议细项对齐（Proof 最新 nonce / `/exchange/v2/` 重试 / `SignInURL` 钉死域名 / 常驻 JSONL helper）+ P0–P2 前端可访问性、大文件拆分、Server 瘦身与 12 包覆盖率门禁 + 11-30 免费模型分词器与校准行为指纹双维度实测 |
| v0.1.31（未发新版） | 101 | 免费模型指纹**重复性**实验：固定同一挑战跑 3 轮，12 个模型全部换冠军（margin 中位 0.18）→ 该工具在本渠道不可用于识别 |
| v0.1.31（未发新版） | 100 | 发布方式改为「GHCR 镜像 + 换镜像」：Actions 按 tag 构建 amd64/arm64 并推包，服务器只 `docker pull`；顺带记下数据目录属主导致的一次 5 分钟掉线 |
| v0.1.31 | 99 | 客户端 0.3.53 同步复核：纯可靠性轮，wire protocol **零变更**（车道仍 8、6 个头、Proof 输入、心跳、PKCE、机器指纹、请求体逐字符相同）；只跟 `AppVersion` |
| v0.1.30 | 98 | 补齐第 6 个协议头 `X-DeepAI-Code-Proof`：`DEEPAI_PROOF=off\|random\|helper` 三档（helper 走随包 `resource-monitor --attest`），`/healthz` 回显 `proof` |
| v0.1.29（未发新版） | 97 | 协议面复核：唯一缺头 `X-DeepAI-Code-Proof`（上游不校验）；固定挑战重测证明指纹漂移是采样噪声（同输入两次冠军不同，top1−top2 = 0.02） |
| v0.1.29（未发新版） | 96 | 全量 28 模型指纹一轮（fpd，`-e low` + 流式）：6 个 flash 模型同指 `gemini-4-carbon`；付费组 185 Theos |
| v0.1.29（未发新版） | 95 | 上线 `v0.1.29-1693b20`（二进制 bind mount 覆盖镜像入口）；记录上线前后的 429 风暴与下游断流，时间线证明与本次部署无关 |
| v0.1.29（未发新版） | 94 | 请求日志补 `affinity` / `prefix` 指纹 + 控制台「会话」列 + `scripts/prefix-churn.mjs`：把「客户端改前缀」与「换号 / TTL 过期」分开量化 |
| v0.1.29（未发新版） | 93 | 缓存命中率口径拆成「读 / 写 / 全新」三段（`cache_creation_input_tokens`）+ 5xx 改为同号重试保前缀缓存 + 客户端前缀契约进 README |
| v0.1.29（未发新版） | 92 | 线上 400 归因（两个调用族均撞上游上下文窗口）+ 请求日志补 UA/IP 排障字段 + `liziwww235` 429 降权 |
| v0.1.29（未发新版） | 91 | 线上入口迁移：`deepai2api.liziai.cloud`（410）→ `deepai-gw.liziai.cloud`；文档可执行示例换新域名，无代码变更 |
| v0.1.29 | 90 | 硬额度约束的补丁：负余额按 `refresh_at` 判定（快照陈旧不再放行） |
| v0.1.28 | 90 | 线上长尾整改：非流式预算 90 → 180 s（可调）、上游响应超时可调、issue #7 处置开关（warn/reject）、付费模型硬额度约束 |
| v0.1.27（未发新版） | 88、89 | 0.3.52 同步：车道 7 → 8 + 自证头 `X-DeepAI-Code-Proof`（只登记不发）；随后线上体检 + 指纹第二轮（4 模型）+ 「指纹不符 = 逆向不全」证伪 |
| v0.1.26 | 87 | 客户端 0.3.50 同步复核：agent 运行时 pi → dsh，wire protocol **仍零变更**（车道仍 7、请求头 / 指纹 / 请求体不变）+ 模型目录 27 → 28（新增免费 `claude-haiku-5-5`）+ 安装形态改 machine-wide + 指纹实测 |
| v0.1.25 | 86 | 后台签到预热：补 `err` 日志、预算 10s → 20s、连续失败 2m → 20m 退避（治「每 30s 超时一次」的死循环） |
| v0.1.24 | 85 | 客户端 0.3.48 同步复核：启动配对令牌修复 / 目录权限文案轮，wire protocol **仍零变更**（车道仍 7、`binCli` 只有 1 行语义改动）+ 本机升级与旧包清理 |
| v0.1.23 | 84 | 客户端 0.3.47 同步复核：登录指引 / 恢复提示 / 启动与存储文案轮，wire protocol **仍零变更**（车道仍 7、请求体构造文件 sha256 一致）+ 本机升级与旧装包清理 |
| 未发版 | 81、82 | 客户端 0.3.45 同步复核：DeepAI Connect 功能轮，wire protocol **仍零变更**（车道仍 7）+ 本机升级清理；浏览器登录跟进 PKCE（`DEEPAI2API_LOGIN_PKCE`，默认开） |
| v0.1.13 | 78、79 | 客户端 0.3.44 同步 + 线上体检整改：签到预热、出口代理冷却、healthcheck / 机密出库 / deploy.sh |
| 未发版 | 78 | 客户端 0.3.44 同步复核：wire protocol **仍零变更**（车道仍 7），只跟心跳 `v=` + 本机升级与旧装包清理 |
| 未发版 | 77 | 客户端 0.3.43 同步复核：wire protocol **仍零变更**（车道仍 7），只跟心跳 `v=` + 上游新增 ToS 声明注释登记 |
| v0.1.12 | 71–76 | `/responses` 历史暂存（服务端配对 / 预算 / 去重）、结构治理 PR-2~PR-4（`guard` / `observe` / `poolsvc`）、`/admin/api/state` 三层退役、客户端二次复核与 README 过期提示清理 |
| v0.1.11 | 70 | 模型目录复核（27 个零差异）+ 修内置兜底条目的过期 `contextWindow`（1,048,576 → 320,000） |
| v0.1.10 | 69 | 客户端 0.3.42 同步复核：wire protocol **零变更**（车道仍 7），只跟心跳 `v=` + issue #5 白盒再确认 |
| v0.1.9 | 68 | issue #5 上下文/失忆：`/responses` 续接字段不再静默忽略（显式 400）+ 历史规模可观测 + 多轮/工具历史回归用例 |
| v0.1.8 | 67 | 上游放宽车道门槛（≤7 全通）：车道漂移观测、Anthropic 出错即终止、缓存用量三处补齐、会话粘性落到账号 |
| v0.1.7 | 66 | 客户端 0.3.41 同步：车道 6 → 7（唯一协议面变更）+ `sessions/save_records` 登记 |
| v0.1.6 | 65 | 结构治理：抽出 `internal/httpx` / `internal/server/web`、重构 `api.js`、0.3.37 复核修补（响应顺序 / 流式出错）+ race 与覆盖率基线 |
| v0.1.6 | 64 | 客户端 0.3.37 同步：车道 5 → 6（唯一协议面变更）+ 探测序列改为从编译期车道开始 |
| v0.1.5 | 63 | 文档整理与仓库清理（验收基线重算、索引状态列、dist 与陈旧状态文件）+ 发版 |
| v0.1.5 | 62 | 上游服务端变更同步：`/models` 强制 Api-Key（目录/车道/预热三处改借账号凭据）+ 模型目录 21 → 27 |
| v0.1.5 | 61 | 巡检四连：探测失败退避、版本号 `vv`、代理/指纹弹窗结构化、缓存命中率下钻脚本 |
| v0.1.4 | 60 | 线上数据驱动的 P0/P1：首字节预算、签到节奏、扩展指标、形状预置、错误策略表 + 前端 P1-P3 |
| v0.1.3 | 59 | 客户端 0.3.36 同步：车道 4 → 5（唯一协议面变更）+ 协议面全量复扫 |
| v0.1.2 之后 | 55–58 | 密钥删除/启停的存在性语义与 404 自愈；缓存命中率改今日口径、499 客户端断开、docker 注入 VERSION；README 居中 + 项目 Logo + 控制台 favicon |
| v0.1.2 | 53、54 | 控制台日志页漏 import（`renderLogs`）+ 二次全扫 7 处遗留 |
| v0.1.1 | 51（发版）、52 | 全扫落地（竞态 / 日志完整性 / 落盘可观测 / 8 项优化）+ 项目级 pi-lens 配置 |
| v0.1.0 | 49、50（发版）；45–48 是发版前的控制台修复 | P0/P1/P2 一轮落地 + 概览 KPI / 账号脱敏 / 版本检查；控制台 4 处裸 `refresh()`、行内菜单、登录页、侧边栏 |

本文按时间顺序追加，最新条目在最末；下方索引严格倒序（最新在前）：


#### 条目 115–144 → [`docs/changes/entries-115-144.md`](changes/entries-115-144.md)

- 137 2026-12-19 例行扫描 + 上游目录摇摆（短暂 13 免费 / 默认 glm-5.3-flash，随后回到 4 免费 / nemotron）+ v0.3.14 上线 + body cap 188 KB
- 139 2026-12-21 扫描收口 + v0.3.16 上线（pool-heal 认证出口 ekey 盲区、控制面重试、目录 subq→flint-v1.1）
- 140 2026-12-22 例行扫描 + v0.3.17 上线：客户端 0.3.60 零漂移 + 目录 A/B 灰度摇摆（按 A 记录）+ pool-heal 日志脱敏生效
- 141 2026-12-23 例行扫描：客户端 0.3.61 白盒复核（车道 10 不变，只跟 `AppVersion`）+ 目录第三变体 C（39 条 / 17 免费 / 默认 glm-5.3-flash，+4 免费模型）+ 文档同步
- 142 2026-12-25 例行扫描（客户端 0.3.61 / 目录 D 变体零漂移）+ Oxylabs 4 条出口 407 过期 → 换池文件 `pool-v3`（去 Oxylabs、加 `socks5://198.65.8.40:6997`）、4 个号重分配出口
- 143 2026-12-25 修 pool-heal 判活盲区：出口预检成为一等事实（`/admin/api/exits` GET / 强制重探 + checkin 带 `exit` + healthz `exits_failed`）、自愈循环改按出口预检判死（纯函数 + selfcheck 覆盖）、旧网关自动回退
- 144 2026-12-25 二次扫描（38 条 / `glyph-cluster` 下线 / 计费仍在摇）+ 停用负余额号 `zupxzenogljb` + `models-diff.py` 漂移分级（结构性 exit 1 / 计费只报告）与 `--sync` 重写 `models.md` + body cap 已拒请求不再打「接近阈值」WARN（未上线）
- 138 2026-12-19 容器内出口池自愈循环 + `PROXY_POOL_FILE` 热重载（v0.3.15）+ 旧 VM/timer 与项目测试/临时/备份文件清理
- 132 2026-12-16 客户端 0.3.60 同步：车道 9 → 10（白盒复核双包 diff，`LaneVersion` 10 / `AppVersion` 0.3.60，目录 33 条零漂移）（v0.3.10）
- 130 2026-12-15 例行扫描（客户端 0.3.59 零漂移 / 目录 32→33 / lane_upstream 10 观测 / geonode 代理列表实测 0/500 不可用）
- 123 2026-12-08 出口池定时自愈（`scripts/pool-heal.py` + 30 分钟 timer，判死走网关路径）+ 0.3.58 本机升级与 recon 补块（无协议变更）
- 126 2026-12-10 线上出口池更新 + `find_dead()` 认 VPN 文案（脚本侧，v0.2.9 之后）
- 125 2026-12-10 客户端 0.3.59 同步（白盒复核协议面零变更，车道仍 9，模型目录仍 32 条零差异）（v0.2.9）
- 124 2026-12-09 模型目录 31 → 32 条（`mimo-2.6-flash` 回归 / `mimo-2.6-pro` 转付费 / `muse-ember` 改名 1.1）+ 出口池「只降不升」根因修复 + 目录刷新改走账号出口（v0.2.7 / v0.2.8）
- 122 2026-12-06 客户端 0.3.58 同步与车道 8 → 9（白盒复核其余协议面零变更，上游已关闭车道 8，模型目录仍 31 条）（v0.2.6）
- 121 2026-12-06 代码审计 P2 四项收口：拆 `openModel` / `ResponsesStreamWriter` 迁入 `gateway` / 收窄前端导出 / 校准 `proxyEgressKey` 注释（v0.2.5）
- 120 2026-12-06 代码审计 P1 四项收口：代理客户端回收 / `applyLane` 去推送 / `checkInStore` 值嵌入 / 后台预热冷却 `not_available`（v0.2.4）
- 119 2026-12-06 修 `deploy-vm.sh` GHCR 清理时间界 Bug + 出口 10 分钟续检空窗 / `not_available` 出口级冷却 + 代理池收敛（v0.2.3）
- 118 2026-12-05 客户端 0.3.57 例行同步 + 模型目录 31 条（v0.2.2）
- 117 2026-12-04 部署 + 清理一条命令（`scripts/deploy-vm.sh`）；附 GHCR 误删事故与修复（无版本号变更）
- 116 2026-12-04 出口冷却自锁（2 小时零成功）：判据改为「预检通过就用」，冷却归回调度排序；预检成功清冷却（v0.2.1）
- 115 2026-12-04 文档与治理债：README 拆分 / changes 分卷 / 覆盖率门禁补 10 包 / 包文档 / 控制台居中与收起时隐藏 Logo（v0.2.0）

#### 条目 091–114 → [`docs/changes/entries-091-114.md`](changes/entries-091-114.md)

- 104 2026-11-30 issue #8：网关密钥默认脱敏 + 按需显示 / 一键复制（v0.1.33）
- 103 2026-11-30 免费模型双维度实测（`lmfpd@latest` 分词器 + 3 样本校准行为指纹，挂 0.3.54 真 helper）：5/5 分词器真身一致、4/4 满样本行为指纹精准命中
- 102 2026-11-30 客户端 0.3.54 同步复核（wire protocol 零变更）+ 0.3.53/0.3.54 协议细项与 P0–P2 收口（v0.1.32）
- 101 2026-11-27 免费模型指纹重复性：12/12 都不稳定（不为识别背书）
- 100 2026-11-27 发布方式改为 GHCR 镜像（不再用 guest agent 传二进制）
- 99 2026-11-27 客户端 0.3.53 同步复核：纯可靠性轮，wire protocol 零变更（v0.1.31）
- 98 2026-11-27 补齐 `X-DeepAI-Code-Proof`（v0.1.30）
- 97 2026-11-27 协议面复核：指纹漂移不是缺头造成的
- 96 2026-11-27 全量 28 模型指纹一轮（fpd）
- 95 2026-11-27 上线 `v0.1.29-1693b20`（二进制热替换）+ 上线前后的 429 风暴
- 94 2026-11-27 前缀抖动可量化：`affinity` / `prefix` 指纹进日志
- 93 2026-11-27 缓存命中率口径拆账 + 5xx 同号重试
- 92 2026-11-27 线上 400 归因 + 请求日志补 UA/IP + `liziwww235` 降权
- 91 2026-11-27 线上入口迁移：`deepai2api.liziai.cloud` → `deepai-gw.liziai.cloud`（无代码变更）

#### 条目 061–090 → [`docs/changes/entries-061-090.md`](changes/entries-061-090.md)

- 90 2026-11-25 线上体检第二轮 + 四项整改（v0.1.28 / v0.1.29）
- 89 2026-11-25 线上体检 + 模型指纹第二轮（v0.1.27，无代码变更）
- 88 2026-11-25 客户端 0.3.52 同步复核：车道 7 → 8 + 新增自证头 `X-DeepAI-Code-Proof`（v0.1.27）
- 87 2026-11-25 客户端 0.3.50 同步复核：agent 运行时迁移（pi → dsh），协议面仍零变更；模型目录 27 → 28（v0.1.26）
- 86 2026-11-24 后台签到预热：补错误日志、预算 10s → 20s、连续失败退避（v0.1.25）
- 85 2026-11-24 客户端 0.3.48 同步复核：启动配对令牌 + 目录权限文案轮，协议面仍零变更（v0.1.24）
- 84 2026-11-23 客户端 0.3.47 同步复核：登录指引 / 恢复提示轮，协议面仍零变更（v0.1.23）
- 83 2026-11-22 远端 issue 核对：#7 请求体字节闸门 + #5 日志补充 + 英文 README（未发版）
- 82 2026-11-22 浏览器登录跟进 0.3.45 的 PKCE（未发版）
- 81 2026-11-22 客户端 0.3.45 同步复核：DeepAI Connect 功能轮，协议面仍零变更（未发版）
- 80 发布命名规范：tag / Release 标题一律 `vX.X.X`（2026-11-22）
- 79 线上体检整改：签到预热（940 次阻塞 → 请求路径外消化）、出口代理冷却与换出口优先、healthcheck / mem_limit / 机密出库 / deploy.sh（v0.1.13）
- 78 客户端 0.3.44 同步复核：协议面仍零变更（9 个 region 全在协议面外）、本机升级到 0.3.44.0 并清理 2.35 GB 旧包
- 77 客户端 0.3.43 同步复核：协议面零变更、只跟心跳 `v=`、ToS 声明注释登记
- 76 客户端二次复核（`latest.yml` 仍 0.3.42）+ README 移除过期提示、更新文档索引（v0.1.12）
- 75 `/admin/api/state` 三层退役：弃用指标 → `410 Gone` → 彻底删除（v0.1.12，**破坏性**）
- 74 结构治理 PR-4：抽出 `internal/poolsvc`（号池运行时，`Server` 字段 36 → 23）
- 73 结构治理 PR-3：抽出 `internal/observe`（指标 / 中间件）
- 72 结构治理 PR-2：抽出 `internal/guard`（限流 / 口令退避 / CORS）
- 71 `/v1/responses` 历史暂存复核：服务端配对、预算、去重与容量
- 70 模型目录复核（27 个零差异）+ 内置兜底条目 `contextWindow` 1,048,576 → 320,000（v0.1.11）
- 69 客户端 0.3.42 同步复核：wire protocol 零变更（车道仍 7），只跟心跳 `v=`（v0.1.10）
- 68 issue #5 上下文/失忆：`/responses` 续接字段显式 400、历史规模可观测、多轮与工具历史回归（v0.1.9）
- 67 上游放宽车道门槛（≤7 全通）+ 车道漂移观测、Anthropic 出错即终止、缓存用量补齐、会话粘性（v0.1.8）
- 66 客户端 0.3.41 同步：车道 6 → 7（唯一协议面变更）+ 桌面端升级（v0.1.7）
- 65 结构治理与 0.3.37 复核收尾：拆 `httpx` / `web` 包（14.6k → 7.0k 行）、`api.js` 重构、`response.output` 按 `output_index` 排序、流式出错不 flush 工具（v0.1.6）
- 64 客户端 0.3.37 同步：车道 5 → 6（唯一协议面变更）+ 车道探测顺序修复（v0.1.6）
- 63 文档整理（验收基线重算、索引加状态列）+ 仓库清理（dist 旧产物、根目录陈旧状态文件）+ v0.1.5 发版
- 62 上游服务端变更：`/models` 强制 `Api-Key`、模型目录 21 → 27（客户端仍 0.3.36，无需同步）（v0.1.5）
- 61 巡检四连：探测失败退避（323 次/小时 → 2m/10m/1h）、版本号 `vv`、代理弹窗结构化、缓存命中率下钻脚本（v0.1.5）

#### 条目 031–060 → [`docs/changes/entries-031-060.md`](changes/entries-031-060.md)

- 60 线上运行数据落地：非流式首字节预算、签到节奏修复、扩展指标、形状预置、错误策略表；前端对话框/实时日志/运行健康卡/i18n 拆分（v0.1.4）
- 59 客户端 0.3.36 同步：车道 4 → 5、`/models` 带 Key、UA 分流复测失效（v0.1.3）
- 58 控制台用上同一图标：/favicon.ico + apple-touch-icon（v0.1.2 之后）
- 57 项目 Logo（复用 DeepAI Code 桌面端图标）+ README 顶部居中（v0.1.2 之后）
- 56 缓存命中率口径（今日 vs 累计）、客户端断开记 499 不计失败、docker 版本注入（v0.1.2 之后）
- 55 密钥删除/启停的存在性语义：404 不再伪装成功 + 控制台 404 自愈（v0.1.2 之后）
- 54 二次全扫：英文空态漏翻、设置 0 被吞、概览连带失败、更新检查缓存污染、签到计数虚高
- 53 日志页报「日志加载失败：renderLogs is not defined」：补回漏掉的 import + 导入契约测试
- 52 项目的 pi-lens 配置：扫描范围、关闭未安装 runner/LSP、规则策略与两处真实修复
- 51 全量扫描落地：Keys() 竞态、请求日志完整性、回退路径空闲超时、落盘失败上报、8 项优化重构、遗留清理（v0.1.1）
- 50 概览 KPI 增「今日 token / 缓存命中率」、账号列表脱敏开关、版本号与更新检查、v0.1.0 发布
- 49 后端 P0/P1/P2 + 前端 P0/P1/P2 一轮落地：选号热路径、流式 idle 超时、优雅关闭、按密钥限流、口令防爆破、request id/JSONL/metrics、gzip、CSP/ETag
- 48 控制台 4 处裸 `refresh()`：注入式 reload + 静态契约 + 冒烟异步断言
- 47 侧边栏状态文字溢出修复 + 侧边栏收起/展开
- 46 修「操作」菜单无反应 + 管理口令改成独立登录页
- 45 号池健康度显示修复：status=error 不再永久污染徽章
- 44 补测两个模型指纹：qwen-3.8-max-prime / gpt-6-astra（替身分支 + 请求体形状）
- 43 体检三连：gateway 单测、前端拆分与死代码、工具链升级 + 连接预热
- 42 0.3.35 协议复查（针对号池）：车道门槛分端点、`/review_tool`、签到限流
- 41 客户端 0.3.35 复核：协议仍未变，只跟版本号 + 模型目录漂移
- 40 号池模型指纹实测：22 个模型逐个过检测器
- 39 模型目录：用真实快照刷新，并把「计费口径」收成一处
- 38 P2 收尾：拆开 app.js 的四个渲染模块 + 控制台 DOM 冒烟
- 37 P1-2 / P2：账号 action 表驱动 + 前端拆 ES module + main.go 拆分
- 36 解耦一轮：协议层独立成包 + god module 拆分（P0/P1/P3）
- 35 HAR 抓包清理：凭据只保留在加密状态文件里
- 34 文档偏差修正（三处）
- 33 `internal/deepai` 覆盖率 56% → 92.8%（补测 + 一个 email 未 trim 的修复）
- 32 控制台：登录链接可复制 + 主题按钮换 SVG 图标
- 31 浏览器登录支持「粘贴回调 URL」，Docker 部署不再卡在回调页

#### 条目 001–030 → [`docs/changes/entries-001-030.md`](changes/entries-001-030.md)

- 30 客户端 0.3.30 / 0.3.32 复核：协议未变，真/替身判据重写
- 29 移除私域邮箱注册模块（前端 + 后端 + CLI）
- 28 实测复核：策略已放开 + Google 登录回调边界 + oauth 入池补全
- 27 渠道模型指纹实测：12/12 真分支，判据要改
- 26 0.3.20 客户端源码复核：请求头保真度五连修
- 25 控制台：K/M 单位 + 补齐后端已就绪的模块
- 24 对齐 0.3.20 + 让「模型指纹」测得准
- 23 文档收敛：批次日志 → 经验沉淀
- 22 号池代理池：存量账号补绑
- 21 HAR 批量导入与验活
- 20 密钥改绑分组 + SSE 收尾修正
- 19 0.3.19 协议对齐：车道 4 / 签到 / SSO 门槛
- 18 第十一批：stress-50n 全链路 + R3 上线前后的数据面对比
- 17 R3：模块拆分与启动摘要（P2）
- 16 R3：额度自动复探与 checkin 分批（P1-1）
- 15 R3：状态文件真正加密 + 写放大回归（依据扫描报告 §6）
- 14 启动不再被模型目录拉取阻塞
- 13 控制台：抽屉菜单 / 表头排序 / 中英双语
- 12 Save 并发竞态（随控制台改版一并入库）
- 11 控制台改版（视觉对齐 minimax2api）
- 10 R2：状态文件拆分与控制台分页（依据 `optimization-plan-r2.md`）
- 9 架构重构（P0/P1/P2）
- 8 50 账号全链路压测结论
- 7 计划之外：验证阶段发现并修复的三个问题
- 6 工程卫生
- 5 推理侧指纹与注册侧一致
- 4 账号级机器指纹（Theos 恒为 0 的根因）
- 3 状态文件可加密 + 台账脱敏
- 2 测试从 0 到 3800 行
- 1 未签发密钥时不再对非回环放行

---

