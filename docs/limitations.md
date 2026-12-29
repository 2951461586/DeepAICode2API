# 十、限制与说明

> 原 `README.md` 的一节，2026-12 拆分独立成文：**章节编号沿用旧章**，既有 `§二` / `§6.4` 一类引用照旧命中。
> 返回 [README](../README.md)

---

## 十、限制与说明

- `/v1/chat/completions` 与 `/v1/messages` 不存对话，也不补历史。`/v1/responses`
  合成路径会在进程内暂存已完成响应，支持 `previous_response_id` 重放；缓存有 TTL、条目数
  与 64 MiB 总量上限，进程重启后清空。找不到历史、`conversation` / `item_reference`
  仍回明确 400；上下文超限时按「上下文契约」处理；
- **目录标称 320k ≠ 实际可用 320k**：上游在请求体约 196 KB 处静默截断开头的 system /
  最初几轮（issue #7 实测；纯英文约 40k tokens，西里尔文约 69k tokens 仍可读入，
  说明判据是字节而非 token）。网关对三套协议统一执行字节闸门
  `DEEPAI2API_CONTEXT_BODY_BYTES`（默认 196,608 B），默认 `body_cap_mode=reject`：超限直接
  回 400 让客户端压缩（issue #16：静默砍头会让 Agent 反复重跑同一批工具，直到 ~1.6 MB 才
  被上游 400）。`/v1/models` 的 `context_window` 也改成可用值（40000），上游标称 320,000
  另放在 `catalog_context_window` —— 双向一致，客户端不会再照 320k 组历史；
- `X-DeepAI-Code-Theos` 发 `10`（0.3.60 起，0.3.61 仍是 10；0.3.58–0.3.59 是 9，0.3.52–0.3.57 是 8，0.3.41–0.3.50 是 7）。上游门槛可能放宽，也可能收窄成窗口：2026-11-19 实测 ≤7 全通过、
  2026-11-25 变为 7 / 8 窗口、2026-11-28 实测 7 已返 426 仅 8 通过、2026-12-04 放宽成 ≤8、**2026-12-06 随 0.3.58 发布先开 8 / 9 窗口后收紧为仅 9 通过（7 / 8 / 10 均 426），2026-12-10 0.3.59 发布后仍是仅 9，2026-12-16 实测 9 / 10 放行、11 返 426**；与上游当前车道的差异由
  `/theos` 的 `lane_version` 观测（`Server.UpstreamLane` / `LaneDrift`，控制台概览可见）；
- 心跳 `X-DeepAI-Code-Beacon` 的 `v=` 必须是当前客户端版本（现为 **0.3.61**，见 `deepai.AppVersion`）；`pi=` 在 0.3.30 起是可选的，但发了不会错；
- 车道探测结果由**当前构建**验证过（`Settings.LaneBuild == deepai.LaneVersion`）时无条件信任，即使它比编译值旧；否则按 `max(存储值, 编译值)` 取较新值。探测序列从编译期车道开始，**不能先试旧车道**；
- 请求体形状拒绝除匹配两版文案外，还兜底 `400 + code=invalid_request_error`；补形状重试仍失败时回传第二个错误；
- Anthropic `budget_tokens` 按量级映射到 `low/medium/high/xhigh/max`（4k/16k/32k/64k 分界），`output_config.effort` 原样透传；2026-11-15 实测上游接受六档；
- 推理请求按桌面端实测值发 `user-agent: node` + `accept: */*`，**不带** Chrome UA / `sec-ch-ua` / `Accept-Language`（推理侧只发桌面端请求头）；
- `X-DeepAI-Code-Machine` 缺失时计量模型返回 `machine_required`，因此无 SMBIOS 的环境必须设置 `DEEPAI_MACHINE_ID`；
- 0.3.19 曾把推理收窄到 **Google/Apple 登录**的账号（邮箱密码号 `403
  social_login_required`）；**2026-11-09 复测已解除**，邮箱号恢复可用。
  网关仍把该错误码当策略终态（标记 `blocked`、停止调度），策略再次收紧时
  无需改代码；看到 `blocked` 时先看 `last_err` 是否仍是该码，再决定是否重新授权；
- 上游免费额度按「机器指纹 + 账号」每天发放，额度耗尽后返回 403；
  机器指纹**每个账号一份**（见 [pool.md](pool.md) §6.4），共用时只有第一个账号能领到；
- `gpt-6.2-astra` 等 `openai-responses` 模型必须走 `/v1/responses`；用
  `/v1/chat/completions` 调用会被上游拒绝（网关会原样回传错误）；
- 语音转写上游只接受 `audio/webm` / `audio/mp4`，其他格式请先转码；
- **不实现托管主机控制面** `/deepai_code/connect/*`（设备注册 / 远程主机 / TLS 中继）：
  它要 Ed25519 + X25519 双密钥设备身份与受管主机生命周期，服务的是桌面端
  「把机器变成受管主机」功能，与推理无关（逆向细节见 `docs/recon.md` §2.1）；
- 模型目录与车道探测**必须带一个账号的 `Api-Key`**（2026-11-14 起，此前「免凭据」
  的结论已失效）：`GET /deepai_code/models` 不带 Key 一律 401 `auth_required`。
  目录 / 车道探测都不消耗 Theos，所以网关借号池里一个账号的凭据即可
  （`Server.probeAccount`：优先就绪且带机器指纹的号），没有账号时刷新目录会直接
  报「请先导入账号」而不是把 401 抛给控制台；代理预热把 401 也算成功
  （链路已通），见 `docs/recon.md` §2；
- `/v1/messages/count_tokens` 是字符数估算，不是上游真实 tokenizer；
- 状态文件默认明文保存上游 API Key（与桌面端一致）；配置
  `DEEPAI2API_MASTER_KEY` 后整文件加密，请务必保证主密钥不随备份泄露；
- 浏览器登录会换取上游 API Key 并写入状态文件；可开启整文件加密（见上）；
- 代理 URL 含账号密码，必须只放在 `.env` / 本地台账（已 gitignore），不要提交；
- **上游可达性**（issue #1）：网关不内置翻墙能力，`api.deepai.org` 必须能直连。
  中国大陆用户可以把**上游请求**放进自己的代理：`PROXY_POOL` 或账号专属出口
  （见 [pool.md](pool.md) §6.3）；浏览器登录仍需本地能打开 DeepAI 登录页，否则用 Docker 的粘贴回调
  完成（见 [deploy.md](deploy.md)）。网关只复用你已有的网络，不提供也不绕过网络管制；
- **`not_available` 判的是出口 IP，不是账号**（2026-12-04 实测修正 §105.5 / §106 的「账号级」结论）：
  同一个 Key、同一台机、同一组头，**机房出口**（Vultr / Peeryx / 3xK 等 ASN）一律 `401 not_available`，
  其中两条出口直接吃边缘 nginx `403`；换到**住宅 ISP 出口**后 `/theos` 回 **200**（余额 246 Theos、
  7 档 `packages`、`lane_version: 8`）与 `check_in` nonce，`/chat/completions` 流式 200，`/models` 也 200。
  16 条 URnetwork 出口里只有 1 条（RCN / Ashburn）过了，**判定是逐条出口的 IP 信誉，不是 ASN 级**。
  `/deepai_code/models` 在任何出口都 200，所以「目录能读」不能当作出口合格的证据；
  响应头依旧没有任何 hint，只能看 body 的 `error.code`。结论：**换 Key 没用，换住宅出口有用**
  （但要能**粘住**一个已验过的 IP：共享轮换出口的出口 IP 会被重分配，落到被标记的 IP 上就又是 401；
  完整读数与网关层实验见 `docs/recon.md` §4.3.5 / `docs/changes/entries-091-114.md` §108）；
- **`check_in_refused`（`DeepAI models are temporarily unavailable`）是账号级节流，不是出口判死**：
  同一把 Key 在几分钟内打上百次 `/theos` 后会全量返回它，换出口无用、等一段时间自愈。
  批量筛出口 / 判死的口径见 [pool.md](pool.md) §6.3；
- **单实例部署**：号池、限流桶、在途计数都在进程内存里，状态文件是单写者
  （`tmp + fsync + rename`）。不要把同一个 `DEEPAI2API_DATA_PATH` 挂给多个副本
  同时写，也不要期待多副本之间共享调度状态——横向扩展需要外置存储，当前不在范围内；
- **数据面限流默认关闭**：控制台「运行参数」可设 `rate_limit_rps`（每密钥每秒请求数）、
  `rate_limit_burst`（桶容量）、`key_concurrency`（每密钥并发上限），填 0 即不限。
  限流按密钥隔离，触发时回 `429` + `Retry-After` + `rate_limit_error`；
- **签到预算**（`checkin_block_ms`，默认 10000）：推理前同步签到最多等多久。
  2026-11-13 线上实测签到阻塞 292 次、均值 4.8s、53 次顶到 10s，是首包延迟的
  主要来源；下调到 2000 可显著改善延迟（代价：这次请求可能带着旧 nonce 发出，
  下一轮继续补，不会失败）；
- **签到预热**（v0.1.13 起，v0.1.25 调整）：后台每 30s 扫一遍号池，把「到期」的 `/theos`
  在请求路径之外消化掉（每轮最多 8 个号、2 并发、单次 20s 预算、连续失败 2m–20m 退避）。热路径仍然调
  `EnsureCheckIn`（nonce 回传语义不变），但因为刚回传过，绝大多数会直接返回；
  2026-11-22 线上体检发现 37 小时里 940 次请求被签到阻塞（最长吃满 10s 预算）；
- **出口代理冷却**（v0.1.13 起）：传输失败（代理 504 / EOF / 超时）按代理串记账，
  连续失败 30s→60s→120s…最多 10 分钟冷却；调度时优先换出口
  （`poolsvc.PickAvoiding`），只有池里再没有别的号时才用冷却中的出口，
  不会因此对外 429。冷却数见控制台概览的「出口冷却」；
- **出口串规范化与预检**（v0.1.15 起）：账号里的代理写 `host:port`（无 scheme）
  也能正确解析（缺省补 `http://`）；但**启用专属出口前会先探一次**
  （HTTP CONNECT → 上游 `:443`，6s，结论缓存 10 分钟），探测不过就沿用全局出口
  并留 WARN —— 避免把请求压到「看起来配了、实际穿不出去」的住宅代理上
  （2026-11-22 线上事故：缺 scheme → 解析出 `Host=""` → 16 个号的专属出口
  全部静默失效，流量挤在同一个全局出口上）；
- **预置桌面端形状**（`preset_desktop_shape`，默认关）：对已确认需要桌面端形状的
  调用方（按 API Key 记忆 10 分钟），在首次发送前补 system 消息，省掉一次注定
  失败的 400。关闭时仍走「透传 → 400 → 补形状重试」的学习路径；
- **上游目录是承诺，不是事实**（v0.3.12）：目录把某模型标为可用/默认，不等于上游端点真的
  接受它 —— 2026-12-18 线上 `nemotron-3.5-lightning-free` 作为默认模型仍返回 24 次
  `400 model_not_found`、`subq-savant-1.4` 确定性不可用。网关把这类拒绝记成 10 分钟时效的
  可用性事实（`modelhealth.go`）：5 分钟内连续 2 次进入不可用，成功一次即清除；
  `defaultModelID` / `canaryModel` 自动跳过不可用模型（退到目录里第一个可用的免费模型），
  `/healthz` 的 `models_unavailable` 展示当前事实；不持久化、重启重新观察；
  **12-19 ~ 12-23 仍在多份目录之间摇摆**：12-19 02:03Z 两次拉取曾在早先的「A 35 条 4 免费 / 默认 `nemotron-3.5-lightning-free`」与
  「B 35 条 13 免费 / 默认 `glm-5.3-flash`」；12-22 01:36Z 缓存与 06:40Z 显式 `POST /admin/api/models`
  两次都是 B，07:03Z v0.3.17 重启后的启动探测又回 A；**12-23 07:16Z–07:19Z 连续 3 次拉取是
  变体 C（39 条 / 17 免费 / 22 付费 / 默认 `glm-5.3-flash`：9 个 flash 档 0 Theos +
  `mistral-5-nano` / `hy4-flash` / `subq-savant-1.5` / `ling-3.0-flash` 4 个新免费模型），
  07:58Z v0.3.18 重启后的启动探测又回到变体 D（39 条 / 4 免费 / 35 付费 / 默认 nemotron，
  13 个 flash 档恢复 0.1–0.3 Theos，4 个新模型 0.1）——`docs/models.md` 按 D 记录**；
  `nemotron-3.5-lightning-free` 与 `beam-contributor` 仍偶发
  `not available on this endpoint`（12-21～22 窗口共 22 条 400，12-23 扫描时已不再发生）。上下架、改价、目录灰度为上游行为，网关只按当前目录 +
  可用性事实自适应，不做硬编码（`docs/models.md` 以最近一次稳定拉取为准）；
- **请求体上限与超限处置**（v0.3.9 起，`context_body_bytes` 代码默认 196608、
  `body_cap_mode` 默认 `reject`；**线上 2026-12-19 起设为 192512（188 KB）**）：上游在约 196 KB 处会对请求体「静默砍头」
  （issue #7：保留尾部、丢掉开头的 system / 最初几轮，`usage.prompt_tokens`
  钉在约 40k）。`reject` 直接回 `400 invalid_request_error`（`error.code=context_length_exceeded`）
  并说明字节数、上限与压缩历史提示，不再把已知会被截断的请求送上去（issue #16）；
  `/v1/messages` 的 400 文案以 Anthropic 原生 `prompt is too long: N bytes > M bytes maximum`
  开头（v0.3.22）：claude-cli 只认这句才触发自动压缩，之前给它 `context_length_exceeded`
  会把同一请求体原样重试 4 次；控制台可改回 `warn`
  （只把这类请求记进日志 `body_near_cap` + WARN，阈值 90%）。环境变量
  `DEEPAI2API_CONTEXT_BODY_BYTES` 仍可兜底（控制台设置优先）；
- **三类超时预算**（v0.1.28 起可在控制台调）：`nonstream_budget_sec`（非流式请求
  整体预算，默认 180s、区间 30~600）取代了旧的硬编码 90s——2026-11-25 线上 6h 内
  `/v1/chat/completions` 的 60 次 504 全部落在 `ms=90000` 上；`stream_idle_sec`
  （流式帧间空闲，默认 120s）与 `first_byte_sec`（等首字节，流式与非流式都用它，默认 300s）
  分别覆盖「流卡住」与「长思考/上游排队还没出首字节」两种长尾（后者 2026-12-18
  起也适用于流式，之前流式首字节被 120s 误杀）；
- **上游长流式的稳定性是模型级的**（2026-12-12 线上实测）：`gpt-6-luna` 的
  `/v1/responses` 24h 错误率 **14%（49/361）**，形态是请求跑到 30–130s 后
  `unexpected EOF` 或空闲超时，且高度集中在高峰时段（12-11 23:00–00:00 占 45 次）；
  同一时段该模型的 `/v1/chat/completions` 5xx 为 **0**，分散在 8 个账号、与出口无关。
  结论：这是上游侧对长流式的断流，**不是网关也不是号坏了**；把 `stream_idle_sec`
  拉长没用（多数在 77–99s 就 EOF，远早于 120s 空闲阈值）。客户端应把它当可重试错误，
  续接时带 `previous_response_id`；网关不会静默重放（流已开始，重放会产生重复输出）；
- **付费模型只选余额为正的号**（v0.1.28 起）：`theosPerRequest > 0` 的模型在选号时
  不再接受「额度已确认非正」的账号，也不再靠会话粘性钉到负余额号上。旧行为是
  「先选有额度的、都没有就全集兜底」，于是负余额号仍会被选中，每个请求白撞一次
  上游 `403 theos_exhausted`（2026-11-25 线上体检：3 个号为负）。负余额按 `refresh_at` 判定：
  grant 未到就一直排除，grant 已过（或时间戳缺失）则放行，避免因为一条坏时间戳把号钉死；
- **签到节奏**与桌面端一致（以回传完成时刻为基准，`seconds/2` 默认 300s）；
  之前用「最新 nonce ≠ 已回传 nonce」判断，会退化成 30s 一次（见 `docs/changes/entries-031-060.md` §60）；
- **管理口令有防爆破退避**：同一来源连续失败 5 次后进入指数退避（1s 起，上限 30s），
  退避期内即使口令正确也回 `429`；成功一次即清零。若把自己锁在外面，等退避到期
  或重启进程（退避表在内存里）即可；
- **日志是 JSONL**：启动与请求日志都输出一行一条 JSON（`slog`），`msg` 保留原文，
  访问日志带 `request_id` / `status` / `ms` / `bytes`；用 `jq -r .msg` 可还原成人读形式。

### 10.1 已知坑（改动前先看）

以下都是踩过的坑，`docs/recon.md` 有更完整的逆向记录：

| 现象 | 原因 | 不要“修”成什么样 |
| --- | --- | --- |
| 无效 Key 返回 200 且是 HTML | 上游 302 到登录页 | 不要 `CheckRedirect` 跟随；`ErrUseLastResponse` 是刻意的 |
| 换用别的 UA 后「模型变了」 | **2026-11-13 复测已无 UA 分流**（`node` / `curl` / Chrome 响应形状一致）；历史原因见 `docs/recon.md` §3.1 | 不要按旧结论给号池“修”UA；网关继续发 `user-agent: node` 只是与桌面端一致 |
| 响应里缺 `provider` | **已经不能当判据**：2026-11-13 起真实请求也不再发 `provider` / `service_tier` / `cost_details`，`id` 统一 `gen-<32 hex>`，`model` 回 `zai/<slug>` | 别再按 `provider` / `gen_` / cost 判替身（见 `docs/recon.md` §3.1；要验号用模型指纹） |
| 号池「指纹突然变差」 | 没完成签到：只拉 `/theos` 不回传 nonce 等于没签到，会落到替身分支 | 等一轮 `EnsureCheckIn` 续签即可；换机器指纹会重新变成冷状态 |
| `403 check_in_refused` | 当天「重启签到」次数用尽（`restarted its check-in too many times today`） | 不要重试、不要把账号标 error：推理仍可用，明天自动恢复；也别再跑签到体检 |
| `400 This request cannot be accepted.` | 请求体不是桌面端形状的新文案（2026-11-13 起；`node` UA + 本机真实机器指纹 + 缺 system 消息。网关与桌面端同机部署时这就是**常态**） | 别只认旧文案 `not one DeepAI Code sends`：`BodyRejected` 要两种都匹配，否则 `ChatBodyFallback` 不重试（见 `docs/recon.md` §5.2） |
| 上游模型目录默认模型为空 | 字段叫 `default` 不是 `default_model` | 不要加 `default_model` 兼容，会静默拿不到值 |
| 刷新模型目录 / 车道探测返回 401 `auth_required` | **2026-11-14 起 `/models` 要求 `Api-Key`**（此前免凭据）；号池为空时必然 401 | 不要当成「Key 失效」去清号；网关已改为借一个账号的凭据（见 `docs/recon.md` §2.2） |
| 池内账号 `granted=0` | 共用机器指纹，每日额度只发一次 | 不要去掉 `Account.MachineID` 回退逻辑 |
| 长响应被掐断 | 上游心跳 `: keep-alive` 被丢弃 | `streamChat` 要原样透传注释行 |
| 工具调用参数被截断 | 同一事件多行 `data:` 未按 `\n` 拼接 | 用 `deepai.ReadSSE`，不要逐行 `json.Unmarshal` |
| 台账里密码消失 | `Append` 走了 `redactRecord` | 这是设计；密码在 `*-credentials.jsonl` |
| `go test -race` 链接失败（`cannot find 'ld'`） | mingw runtime 只带 `ld.bfd.exe` | 不要求改 PATH；跑 `make race-shim` 补一个同名副本 |
| 非流式请求返回 502「不是合法 JSON」 | 上游**缺省 `stream` 时默认按 SSE 返回** | 必须显式下发 `stream:false`；别把 `stream` 当可选字段略过 |
| 新号入池后 `balance=0` 被长期跳过 | 入池瞬间上游尚未下发额度 | 不要把 0 当事实缓存；保留 45s/2m/6min 复探与 15 分钟陈旧判定 |
| 关掉控制台后配额只探了一半 | 后台任务误用 `r.Context()`，页面一关就取消 | 后台任务一律脱离请求 ctx，用独立超时 |
| 某条出口挂了导致整批 0 额度 | `No exit node` 是出口故障，不是账号坏 | 不要删号重建；用 `assign-proxy` 改绑 |

另：`/v1/chat/completions` 的 `reasoning_content` 是网关补的兼容字段，
上游原生只有 `reasoning`；已存在时不会被覆盖。

