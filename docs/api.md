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
  - **有效上下文上限（按模型实测值，避免上游静默丢历史）**：2026-11-20 把 11 个
    免费模型全部实测（纯透传 + 唯一随机 ASCII 阶梯，附多轮对照），有效窗口按模型查表：
    - **9 个免费模型**：`glm-5.3-flash`、`deepseek-v4.1-flash`、`qwen-3.8-flash`、
      `minimax-m3.1-flash`、`muse-ember`（2026-12-09 标称抬到 1,048,576，实测仍 320k）、
      `gpt-6-luna`、`mimo-2.6-pro`（2026-12-09 转付费，表项保留）、`deepai-cyber`、
      `ergo-1.0`（现已转付费，表项保留）→ **320,000**（等于标称值，不再人为砍到 120k）。
    - **`glyph-cluster` → 256,000**（260k 完整，320k 被上游硬拒绝 400，目录标 256k 一致）。
    - **`mimo-2.6-flash` → 140,000**（140k 完整，170k 起上游「静默截断」：
      `prompt_tokens` 掉到 5,296 ≈ 3%；上限落在 140k–170k，保守取 140k。该模型 2026-12-04 下线、
      2026-12-09 重新上线，表项继续生效）。
    - `claude-haiku-5-5` 标称 95,000，按通用规则取 `min(标称值, 320,000)`。
    - 未知 / 付费模型 → `min(标称值, 320,000)`，不再一律硬压 120k。
    - **请求体字节闸门（2026-11-22，issue #7）**：上游真正的悬崖是**请求体约 196 KB**，
      不是 token 数 —— 第三方网关交叉实测：195,809 B 完整读入，196,811 B 起上游静默丢掉开头
      （system / 最初几轮），`usage.prompt_tokens` 钉在 ~40k。目录标称 320k 在纯英文下
      （~4.2 B/token）要 ~512 KB 才会被本包的 token 估算触发，拦不住，所以重放另加一道
      `DEEPAI2API_CONTEXT_BODY_BYTES`（默认 `196608`，`0`/负数关闭）：超限时同样走上面两条
      路径（`truncation:auto` 裁剪或 400 明确报错）。
    - `/v1/models` 的 `deepai` 元信息因此新增 **`effective_context_window`**（按模型实测上限）与
      **`context_body_bytes`**（字节闸门的值）；`context_window` 仍是上游标称值，不篡改，
      方便客户端 / 脚本自行取用真实上限。
    - 网关重放时若超过各模型的有效窗口，先由网关裁剪并在 input 留下
      「中间历史已省略」标记，也不让上游偷偷砍历史。
    - **环境变量覆写**（排查 / 临时调整用）：
      - `DEEPAI2API_EFFECTIVE_CONTEXT_WINDOW`：全局覆写（旧行为保留）。如 `64000`；
        设 `0`/负数关闭上限。优先级最高。
      - `DEEPAI2API_CONTEXT_WINDOWS`：按模型 JSON 覆写，例如
        `{"mimo-2.6-flash":140000,"glm-5.3-flash":320000}`（值 `0`/负数 = 该模型不设上限，
        JSON 格式错误则忽略）。优先级低于全局覆写、高于内置实测表。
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
**`body_near_cap`**（达到 `DEEPAI2API_CONTEXT_BODY_BYTES` 的 90% 时置 `true`，
只在日志里提示、不阻断）。`messages` 正常增长但模型仍失忆时，先看 `body_bytes`：
超过约 196 KB 就是上游静默砍头（issue #7），而不是网关丢历史。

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
| `/health` | 账号 / 模型 / 机器指纹摘要；`ready` / `degraded` / `blocked` 三个计数（口径见 [pool.md](pool.md) §6.4 末段）；`encrypted` = 磁盘上已密文、`master_key_set` = 已配主密钥（两者都 false 就是「上游 Key 明文落盘」）；`canary_*` 见下 |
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
| `canary_model` | 本次用的免费模型（默认 `glm-5.3-flash`） |
| `canary_error` | 失败原因；`skipped: …` 表示本次不计结论（池忙 / 没账号 / **出口预检未通过走了直连**——
直连撞 DNS 污染必超时，那不是上游结论），结论保留上一次 |

没有可用账号或全池并发满时跳过（不刷新结论），不消耗 Theos。

---

