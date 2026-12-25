# 三、接口清单

> 原 `README.md` 的一节，2026-12 拆分独立成文：**章节编号沿用旧章**，既有 `§二` / `§6.4` 一类引用照旧命中。
> 返回 [README](../README.md)

---

## 三、接口清单

### OpenAI 兼容

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/v1/models` | 模型目录（含 `deepai` 元信息） |
| POST | `/v1/chat/completions` | 流式 / 非流式；支持 tools、图片、`prompt_cache_key` |
| POST | `/v1/responses` | `openai-responses` 模型透传；其余模型自动翻译（**无状态**：续接字段见下） |
| POST | `/v1/audio/transcriptions` | 转发上游语音转写（webm / mp4） |
| POST | `/v1/audio/translations` | 同上（别名） |

### Anthropic 兼容

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/v1/messages` | 流式 / 非流式，支持 `tool_use`、`thinking`、图片 |
| POST | `/v1/messages/count_tokens` | 本地估算（上游不提供） |

#### 流式错误语义（提交点）

所有流式接口（`/v1/chat/completions`、`/v1/messages`、`/v1/responses`）遵守同一条规则：
**网关向客户端写出第一字节就是提交点**（SSE 响应头惰性提交，见 `stream_session.go`）。

- 提交**之前**失败（上游 200 但首帧前就 EOF / 空闲超时、序列化失败等）：按协议回标准 HTTP
  错误信封，状态码来自 `policyFor`（如 502 / 504 / 429），客户端可以按状态码重试；
- 提交**之后**失败（流已开始时上游断流 / 空闲超时）：HTTP 状态已固定 200，只能在流内收尾——
  OpenAI 流发 `data: {"error":{...}}` + `data: [DONE]`；Anthropic 流发 `event: error`
  （终止事件，不再补 `message_delta` / `message_stop`）；Responses 流发 `event: error` 且
  载荷为 `{"type":"error","message":…}`（透传与合成两条路径一致）；
- 空成功流也会建立 SSE 响应（OpenAI 补 `[DONE]`）；Anthropic 的 `message_start`、Responses
  合成路径的 `response.created` 都在收到首个上游 chunk（或干净结束）时才发出，因此首帧前故障
  不会伪装成 200 的流内错误。

#### 上下文契约：`/v1/responses` 服务端历史暂存（链式续接）

三套协议中，`/v1/chat/completions` 与 `/v1/messages` 仍按「调用方每轮发完整历史」工作
（和桌面端一致）：网关不存对话，也不会替你补上一轮。但 `/v1/responses` 自 2026-11-20
起支持**服务端对话历史暂存 + 重放**，解决反代 / magpie 插件客户端携带
`previous_response_id` 续接时的「失忆」问题：

- **其余模型（chat/completions 合成路径，如 `glm-5.3-flash`）**：每轮 `/v1/responses`
  响应完成后，网关把该轮的 input 与 output 存进进程内暂存（按 response id 索引）。
  下一轮带 `previous_response_id` 时，网关沿链重组完整 input 再送上游——客户端无需
  自己维护历史，链式续接不再回 400，也不会失忆。新响应有自己的 id，可继续链接。
  - **暂存上限**：默认 TTL 24 小时、每个进程最多 500 轮，可用环境变量调整：
    - `DEEPAI2API_HISTORY_TTL_HOURS`（默认 `24`）
    - `DEEPAI2API_HISTORY_MAX_ENTRIES`（默认 `500`）
  - **有效上下文上限（40000 tokens，与字节闸门对齐）**：上游目录统一标称 320,000，
    但 2026-11-22 issue #7 实测：请求体约 196 KB（196,608 B）起上游静默丢掉开头的
    system / 最初几轮（纯英文约 40k tokens，西里尔文约 69k，判据是字节不是 token）；
    2026-12-15 issue #16 生产日志印证：客户端照 320k 组历史 → 头被砍 → Agent 反复重跑
    同一批 Shell，直到 ~1.6 MB 才被上游 400。旧「2026-11-20 实测 9 个免费模型 320k」
    只探尾部、测不出砍头，已废弃。
    - 所有模型的可用上限统一按 `min(标称值, 40000)` 计算；`/v1/models` 的
      `deepai.context_window` **现在就是该可用值**（上游原值另放 `catalog_context_window`，
      `effective_context_window` 保留为同值别名），并附 `context_body_bytes`（默认 196608）。
    - **请求体字节闸门**：`DEEPAI2API_CONTEXT_BODY_BYTES`（默认 `196608`，`0`/负数关闭）。
      `/v1/chat/completions`、`/v1/messages`、`/v1/responses` 全部生效，默认处置
      `body_cap_mode=reject`：超限直接回 400 `invalid_request_error`（带字节数 / 上限 /
      压缩提示，`error.code` 为 OpenAI 标准值 `context_length_exceeded`，让客户端触发
      自动压缩而不是盲重试），不再把已知会被截断的请求送上游。控制台仍可改回 `warn`（只记
      `body_near_cap` + WARN，阈值 90%）。
    - 网关重放时若超过有效窗口，先由网关裁剪并在 input 留下「中间历史已省略」标记，
      也不让上游偷偷砍历史。
    - **环境变量覆写**（排查 / 临时调整用）：
      - `DEEPAI2API_EFFECTIVE_CONTEXT_WINDOW`：全局覆写（旧行为保留）。如 `64000`；
        设 `0`/负数关闭上限。优先级最高。
      - `DEEPAI2API_CONTEXT_WINDOWS`：按模型 JSON 覆写，例如
        `{"glm-5.3-flash":320000}`（值 `0`/负数 = 该模型不设上限，
        JSON 格式错误则忽略）。优先级低于全局覆写、高于内置 40000 上限。
    - 单发探测（不链式）实测：唯一随机 ASCII 160,000 bytes → 上游
      `input_tokens=100,761`（比值约 1.59 tokens/byte）；重复填充会被前缀缓存，
      `input_tokens` 不可作为窗口判断依据。
  - **自动上下文压缩（`truncation`）**：重放整条链后若超过有效窗口（见上）：
    - `"truncation":"auto"`：网关自动裁掉最旧的**中段**轮次（保留开头系统 / 首条消息
      与最近的可容纳范围，并插入一条「中间历史已省略」说明），照常送上游。
    - 未设或 `"default"`：回明确 400 `invalid_request_error`，消息写明 token 估算与
      有效窗口 / 标称值，并提示「请由客户端压缩历史，或改用 `truncation:auto`」。
      **绝不静默砍历史**——那正是「失忆」的根源。
    - token 估算：ASCII 按 ~1.6 bytes/token、非 ASCII 按 ~1 token/字粗估
      （实测与上游 `input_tokens` 偏差在 ±30% 内）；只在上限判断时计算，
      正常情况零额外开销。
  - **生命周期**：进程内存储，**重启后历史清空**。重启后客户端若仍带旧的
    `previous_response_id`，网关找不到记录会回 400 `unsupported_parameter`——
    此时客户端应重新发送完整 `input`（或在重启后先开新对话）。
  - 仍**不支持**：`conversation`（服务端会话）与 `input` 里的 `item_reference`
    ——它们依赖上游保存的状态，网关无从重建，会回明确的 400 `unsupported_parameter`。
- **`openai-responses` 模型（如 `gpt-6.2-astra`）**：请求**原样透传**到上游 `/responses`，
  `previous_response_id` / `conversation` 能否续接取决于上游
  （2026-11-19 该模型持续 429，尚未验证；桌面端自身从不使用链式续接）。

**受益的客户端用法**：任何在「同一窗口」连续多轮、且依赖服务端状态的 Responses 客户端
（典型是 Claude Code / Codex 经反代、magpie 插件反代）——现在可以放心用
`previous_response_id` 续接，不必每轮重发整段历史。非链式用法（每轮 `input` 直接带
完整历史）行为不变，不会回归。

排障：请求日志（控制台日志页「消息」列 / `<数据文件>-logs.jsonl` 的 `messages`、
`system` 字段）记录每次请求回喂的消息条数与是否带系统提示，不含正文——
链式续接时该条数会随轮次增长，说明历史确实被重放。

2026-11-22 起同一行日志还带 **`body_bytes`**（实际发往上游的请求体字节数）与
**`body_near_cap`**（达到 `DEEPAI2API_CONTEXT_BODY_BYTES` 的 90% 时置 `true`）。
默认 `body_cap_mode=reject` 会在超限时直接回 400（见上）。`messages` 正常增长但模型仍
失忆时，先看 `body_bytes`：超过约 196 KB 就是上游静默砍头（issue #7），而不是网关丢历史。

Claude Code 只需：

```bash
export ANTHROPIC_BASE_URL=http://127.0.0.1:10087
export ANTHROPIC_API_KEY=sk-...        # 网关密钥；未签发时可留空
export ANTHROPIC_MODEL=glm-5.3-flash
```

### DeepAI 原生能力扩展

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/v1/deepai/theos` | 当前账号免费额度 / 余额 |
| GET | `/v1/deepai/usage` | 订阅与用量摘要 |
| POST | `/v1/deepai/web_search` | 上游联网搜索（`{query, num_results}`） |
| POST | `/v1/deepai/find_service` | 上游服务推荐 |

### 管理接口（账号 / 入池）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/admin/api/accounts` | `action=enroll`：验活并写入号池 |
| POST | `/admin/api/checkin` | 配额探测。可选 `id` / `group` / `stale_only` / `limit`；响应带 `total` / `probed` / `remaining`，按批推进 |
| POST | `/admin/api/login/start` | 发起浏览器登录，返回 `session_id` / `port` / `loopback` / `expires_in` |
| POST | `/admin/api/login/poll` | 轮询登录结果（本机回调自动收，`status=pending\|ok\|error\|expired`） |
| POST | `/admin/api/login/callback` | **粘贴回调 URL 完成登录**（`{session_id, callback}`）。Docker / 远程部署必用：浏览器落在 `127.0.0.1:<port>/auth-callback?code=…&state=…` 打不开时，把地址栏完整 URL 粘回来即可 |
| GET | `/admin/api/exits` | 出口预检事实：`{exits:[{proxy,ok,err,age_sec}],failed}`（`proxy` 是归一化 `host:port`，不含凭据）。预检失败的出口会被网关「沿用全局出口」兜底，所以判出口死活看这里，不看账号 checkin |
| POST | `/admin/api/exits` | `{"action":"probe","proxy":"host:port"}` 立刻重探一条；不传 `proxy` 探全部已知出口（账号在用 / 已探测 / 代理池里的）。强制重探跳过 10 分钟预检缓存，返回新快照 |

#### 已下线的端点：`/admin/api/state`

`GET /admin/api/state` 曾在一次响应里**拍平下发全部账号**（603 个号约 430KB），
已于 2026-05-20（RFC 8594 的 `Sunset`）下线，现在返回 `410 Gone`。
它由两个端点取代：

| 需要什么 | 用哪个 |
| --- | --- |
| 元信息（设置 / 统计 / 密钥 / 模型 / 车道 / 延迟） | `GET /admin/api/overview` |
| 账号列表（分页 + 过滤 + 排序） | `GET /admin/api/accounts?offset=&limit=&group=&status=&q=&sort=&order=` |

如果你还有脚本在用旧端点，迁移就是两次请求：

```bash
curl -s -H "X-Admin-Password: $DEEPAI2API_ADMIN_PASSWORD"      http://127.0.0.1:10087/admin/api/overview
curl -s -H "X-Admin-Password: $DEEPAI2API_ADMIN_PASSWORD"      'http://127.0.0.1:10087/admin/api/accounts?limit=200&offset=0'
```

### 控制台

| 路径 | 说明 |
| --- | --- |
| `/` | 内嵌单页控制台（无外部依赖） |
| `/ping` | `pong` |
| `/health` | 账号 / 模型 / 机器指纹摘要；`ready` / `degraded` / `blocked` 三个计数（口径见 [pool.md](pool.md) §6.4 末段）；`encrypted` = 磁盘上已密文、`master_key_set` = 已配主密钥（两者都 false 就是「上游 Key 明文落盘」）；`exits_failed` = 出口预检失败的出口数（>0 说明有账号在沿用全局出口，详见 `GET /admin/api/exits`）；`canary_*` 见下 |
| `/metrics` | Prometheus 文本格式指标（与 `/admin/api/*` 同级鉴权）：请求量/状态码分类、**分端点延迟直方图**、**签到耗时/阻塞/超时**、**上游错误码分布**、**形状兜底次数**、在途请求、号池分布、goroutine/堆 |
| `/admin/api/version` | 当前版本 + 最新 release 比对（服务端代查 GitHub，缓存 6h；离线时只回当前版本，不影响控制台） |
| `/admin/api/*` | 账号、密钥、日志、统计、设置、配额、登录 |

> 每个响应都会回写 `X-Request-Id`（合法的传入值原样回显），访问日志是一行一条
> JSON（`event=access` 带 `request_id` / `status` / `ms` / `bytes`），可直接 `jq` 过滤。

#### `/healthz` 的上游自检字段（canary）

网关每 15 分钟借号池发一次**免费模型**的最小请求（`max_tokens:8`、非流式），走与真实
请求完全相同的路径（选号 → 签到 → 出口 → 车道 → 协议），用来提前发现车道收紧（426）、
请求体形状变更（400）、全池被按出口判 VPN、上游协议改动——这些以前只能等用户报错。

| 字段 | 含义 |
| --- | --- |
| `canary_ok` | 最近一次自检是否走通整条链路 |
| `canary_age_sec` | 距今秒数；`0` = 启动后还没跑过（首轮延后 45s） |
| `canary_model` | 本次自检用的模型（默认取目录默认模型，当前 `glm-5.3-flash`） |
| `models_unavailable` | 被上游明确判 `model_not_found` 的模型 ID 列表（10 分钟时效）：连续 2 次失败进入，成功一次清除；`default_model` 会跳过它们自动降级（v0.3.12） |
| `canary_error` | 失败原因；`skipped: …` 表示本次不计结论（池忙 / 没账号 / **出口预检未通过走了直连**——
直连撞 DNS 污染必超时，那不是上游结论），结论保留上一次 |

没有可用账号或全池并发满时跳过（不刷新结论），不消耗 Theos。

---

