# 二、支持的模型

> 原 `README.md` 的一节，2026-12 拆分独立成文：**章节编号沿用旧章**，既有 `§二` / `§6.4` 一类引用照旧命中。
> 返回 [README](../README.md)

---

## 二、支持的模型

模型目录**完全由上游下发**：网关只做缓存与别名，上游新增或下线模型都无需改代码。
下表是 2026-12-10 从线上 `/v1/models` 导出的**实时目录**（32 个：11 免费 / 21 付费）。
**2026-12-10 复核（客户端 0.3.59、车道 9）：目录仍 32 条，逐字段与 12-09 零差异，`default` 仍
`glm-5.3-flash`**；0.3.59 客户端多认一个**可选**的 `compaction` 字段（上下文压缩策略），但上游
尚未下发，网关也不解码（缺省时客户端走自带默认）。
**2026-12-09 复核（客户端仍 0.3.58、车道 9）：目录 31 → 32 条，三处字段变动 —— 重新上线免费
`mimo-2.6-flash`（320k / 131k，text+image；实测有效上限仍是 140k）、`mimo-2.6-pro` 由免费改为
**1 Theos**、`muse-ember` 改名 **`Muse Ember 1.1`** 且标称上下文 320k → **1,048,576**（实测仍 320k，
见下方「有效上下文上限」）**；其余 29 个逐字段不变，`default` 仍 `glm-5.3-flash`。

**2026-12-05 复核（客户端 0.3.57）：新增免费 `inkling-2-mini`（320k / 131k，text+image）、
付费 `minimax-m4`（3 Theos）与 `step-5`（3 Theos / 64k 输出）**；其余 28 个逐字段不变，`default` 仍 `glm-5.3-flash`。

**2026-12-04 复核（客户端 0.3.56）：新增付费 `glm-5.4`（4 Theos），下线免费 `mimo-2.6-flash`，
`ergo-1.0` 由免费改为付费（2 Theos）**；其余 25 个逐字段不变，`default` 仍 `glm-5.3-flash`。
同轮也补上了上一轮漏跟的改名 / 改价：`gpt-6.1-sol` / `gpt-6.1-terra` / `gpt-6-astra` →
`gpt-6.2-sol` / `gpt-6.2-astra`（astra 50 → 40 Theos），`gemini-4-argon` / `solar-mini-4` 下线、
新增 `gemini-4-neon`（12 Theos）。
`Theos/次` 取自上游 `theosPerRequest`（字符串），`0` 即免费。控制台「模型目录」页读的是同一份数据。
（11-20 / 11-25 两轮复核均与当轮快照逐字段零差异；`glyph-cluster` 的 `contextWindow` 自 11-14 起是 256,000；
网关 `FetchModels` 按上游实际返回列表原样透传，不做额外硬编码过滤。）

| ID | 名称 | 上下文 | 最大输出 | Theos/次 | 说明 |
| --- | --- | ---: | ---: | ---: | --- |
| `claude-haiku-5-5` | Claude Haiku 5.5 | 95,000 | 64,000 | **0** | 免费，唯一非 320k 的免费模型 |
| `deepai-cyber` | DeepAI Cyber | 320,000 | 131,072 | **0** | 免费，纯文本 |
| `deepseek-v4.1-flash` | DeepSeek V4.1 Flash 1017 | 320,000 | 131,072 | **0** | 免费（上游下拉是 `DeepSeek V4.1 Flash 1017`，桌面端会把旧名改写成它） |
| `glm-5.3-flash` | GLM 5.3 Flash | 320,000 | 131,072 | **0** | 免费，默认模型；实测 320k 完整（见下方「有效上下文上限」） |
| `glyph-cluster` | Glyph Cluster | 256,000 | 131,072 | **0** | 免费，纯文本；实测上限 **256k**（260k 完整、320k 硬拒绝） |
| `gpt-6-luna` | GPT-6 Luna | 320,000 | 128,000 | **0** | 免费 |
| `inkling-2-mini` | Inkling 2 Mini | 320,000 | 131,072 | **0** | 免费（2026-12-05 新增） |
| `mimo-2.6-flash` | MiMo 2.6 Flash | 320,000 | 131,072 | **0** | 免费（2026-12-09 重新上线；实测有效上限 140k，见下方） |
| `minimax-m3.1-flash` | MiniMax M3.1 Flash | 320,000 | 131,072 | **0** | 免费 |
| `muse-ember` | Muse Ember 1.1 | 1,048,576 | 131,072 | **0** | 免费；2026-12-09 改名并把标称上下文抬到 1,048,576（实测仍 320k，见下方） |
| `qwen-3.8-flash` | Qwen 3.8 Flash | 320,000 | 128,000 | **0** | 免费 |
| `mimo-2.6-pro` | MiMo 2.6 Pro | 320,000 | 131,072 | 1 | 付费（2026-12-09 起由免费改为 1 Theos） |
| `deepseek-v4.1-flash-fast` | DeepSeek V4.1 Flash 1017 Fast | 320,000 | 131,072 | 2 | 付费 |
| `ergo-1.0` | Ergo 1.0 | 320,000 | 131,072 | 2 | 付费（2026-12-04 起不再免费），纯文本 |
| `minimax-m3` | MiniMax M3 | 320,000 | 131,000 | 2 | 付费，纯文本 |
| `glm-5.3` | GLM 5.3 | 320,000 | 131,072 | 3 | 付费，纯文本 |
| `kimi-k3` | Kimi K3 | 320,000 | 131,072 | 3 | 付费 |
| `kimi-k3.1-pro` | Kimi K3.1 Pro | 320,000 | 131,072 | 3 | 付费 |
| `minimax-m4` | MiniMax M4 | 320,000 | 131,072 | 3 | 付费（2026-12-05 新增） |
| `step-5` | Step 5 | 320,000 | 64,000 | 3 | 付费（2026-12-05 新增） |
| `glm-5.4` | GLM 5.4 | 320,000 | 128,000 | 4 | 付费（2026-12-04 新增） |
| `muse-spark-1.3` | Muse Spark 1.3 | 320,000 | 131,072 | 6 | 付费 |
| `gemini-4-hydrogen` | Gemini 4 Hydrogen | 320,000 | 131,072 | 8 | 付费 |
| `claude-sonnet-5-5` | Claude Sonnet 5.5 | 320,000 | 64,000 | 10 | 付费 |
| `gemini-4-carbon` | Gemini 4 Carbon | 320,000 | 131,072 | 10 | 付费 |
| `gpt-6.2-sol` | GPT-6.2 Sol | 320,000 | 128,000 | 10 | 付费 |
| `gemini-4-neon` | Gemini 4 Neon | 320,000 | 131,072 | 12 | 付费 |
| `claude-opus-5-5` | Claude Opus 5.5 | 320,000 | 64,000 | 15 | 付费 |
| `muse-wonder` | Muse Wonder | 320,000 | 131,072 | 15 | 付费 |
| `qwen-3.8-max-prime` | Qwen 3.8 Max Prime | 320,000 | 131,072 | 15 | 付费 |
| `claude-fable-5-2` | Claude Fable 5.2 | 320,000 | 64,000 | 20 | 付费 |
| `gpt-6.2-astra` | GPT-6.2 Astra | 320,000 | 128,000 | 40 | 付费，仅 `/v1/responses` |

说明：

- 只有 `deepai-cyber` / `ergo-1.0` / `glm-5.3` / `glyph-cluster` / `minimax-m3` 是纯文本
  （`input: [text]`），其余都接受图片输入（`input: [text, image]`）；全部支持推理（`reasoning`）；
- **车道 7 / 8 / 9 的目录把 `contextWindow` 统一收敛到 320,000，只有 `glyph-cluster`
  是 256,000**（0.3.41 起的线上目录）。**2026-12-09（车道 9）唯一例外是 `muse-ember`：
  标称值改成 1,048,576，但实测仍只吃 320k**，网关的实测表因此按 320k 处理它。
  **2026-11-19 复测：车道 5 / 6 / 7 拿到的目录完全一致**（当时 27 个模型零差异），
  0.3.37 时代的分车道差异已消失；网关按上游原样透传；
- **2026-11-14 起上游 `/deepai_code/models` 要求 `Api-Key`**：不带 Key 一律 401
  `auth_required`（此前「带不带都返回同一份目录」的结论已失效）。网关的目录刷新与
  车道探测因此都借用号池里一个账号的凭据；运维上要知道的坑见 [limitations.md](limitations.md) §10.1；
- `gpt-6.2-astra` 的 `api` 是 `openai-responses`，必须走 `/v1/responses`，
  用 `/v1/chat/completions` 调用会被上游拒绝；
- 付费模型按 `Theos/次` 计量，从账号的每日额度 / 余额里扣；额度耗尽后上游返回 403（见 [pool.md](pool.md) §6.4.1）；
- 上游若还下发 `theosPerSecond`（按秒计费），控制台会在「每秒计费」列显示，
  `/v1/models` 的 `deepai` 元信息里也能读到；
- **以线上 `/v1/models` 为准**：仓库里不放状态文件（`deepaicode2api-data*.json`
  是运行期产物，含上游 Key，已 gitignore 且已清理）；本表与 `/v1/models` 不一致时，
  先在控制台点「刷新模型目录」再按本表格式重新导出。
- **内置兜底条目与线上对齐**：目录为空（首启未拉到 / 刷新失败）时 `/v1/models`
  只回一条 `glm-5.3-flash`，字段取线上实测值（ctx **320,000**、maxTokens 131,072、
  免费、text+image、reasoning）。旧构建写的是 `1,048,576`，会让客户端按 1M
  上下文组请求后被上游拒（v0.1.11 已修，见 `docs/changes/entries-061-090.md` §70）。

内置别名（可在控制台覆盖，共 13 个，全部指向默认免费模型 `glm-5.3-flash`）：

- `deepai` / `deepai-code` / `default`
- `gpt-4` / `gpt-4o` / `gpt-4o-mini` / `gpt-4.1` / `gpt-3.5-turbo`
- `claude-3-5-sonnet` / `claude-sonnet-4` / `claude-3-haiku`
- `deepseek-chat` / `glm-4-flash`
- `deepai/<id>`、`openai/<id>` 前缀会被自动剥离（`deepai:` / `openai:` 同效）

无法识别的模型名**默认**回落到「兜底模型」→ 目录默认模型，保证任意客户端开箱即用；
控制台打开「**严格模型模式**」后改为返回 `404 invalid_request_error`，并列出相近的
目录 ID，不再静默替换（模型指纹 / 渠道核对场景一定要开）。

---

