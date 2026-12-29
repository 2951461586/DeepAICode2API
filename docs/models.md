# 二、支持的模型

> 原 `README.md` 的一节，2026-12 拆分独立成文：**章节编号沿用旧章**，既有 `§二` / `§6.4` 一类引用照旧命中。
> 返回 [README](../README.md)

---

## 二、支持的模型

模型目录**完全由上游下发**：网关只做缓存与别名，上游新增或下线模型都无需改代码。
下表是 **2026-12-29 06:01Z** 从线上 `/v1/models` 导出的实时目录
（42 个：16 免费 / 26 付费，`default` 为 `glm-5.3-flash`；新增 `deepai-cyber-hug` / `-janitor` /
`-nerd` / `-snack` 四个 cyber 档）。
**上游目录在灰度摇摆**：12-25 08:44Z 还是「38 条 3 免费 / 默认 `nemotron-3.5-lightning-free`」，
12-29 已摆回「16 免费 / 默认 `glm-5.3-flash`」（13 个 flash 档再次标 0 Theos）；
12-23 曾在一日之内摆过「39 条 4 免费 / 默认 nemotron」与「39 条 17 免费 / 默认 glm-5.3-flash」，
12-22 之前在「35 条 4 免费 / 默认 nemotron」与「35 条 13 免费 / 默认 glm-5.3-flash」之间交替，
序列与观测时点见 [limitations.md](limitations.md)；历次目录变更（31→32→33→35→39→38→42、改名、改价、下线）见
[changes.md](changes.md) 条目 118–133、139–141、144–145。

> `scripts/models-diff.py` 把漂移分两级：结构性（增 / 删 / ctx / max）退出码 1，计费（只动 Theos/次）
> 只报告、不算失败（`--strict-billing` 才失败）—— 上游灰度一天摇几次计费，不分开就会把 CI 长期标红。
> `--sync <快照> docs/models.md` 按快照重写本表（保留名称 / 说明），写完顺手改上面的条数与默认模型。

> v0.3.9 起 `/v1/models` 的 `context_window` 是网关裁剪后的可用值（40000），上游标称另放
> `catalog_context_window`；本表「上下文」列列的是**上游目录标称值**，`models-diff.py` 按它比对。
>
> `compaction`（上下文压缩策略）是 0.3.59 客户端**可选**认的目录字段，上游尚未下发，
> 网关也不解码（缺省时客户端走自带默认）。0.3.60 新增的可选目录字段 `harness`（`"deepseek"`）同样未下发、不解码。

`Theos/次` 取自上游 `theosPerRequest`（字符串），`0` 即免费；控制台「模型目录」页读同一份数据。
网关 `FetchModels` 按上游实际返回原样透传，不做额外硬编码过滤。

| ID | 名称 | 上下文 | 最大输出 | Theos/次 | 说明 |
| --- | --- | ---: | ---: | ---: | --- |
| `beam-contributor` | Beam Contributor | 320,000 | 131,072 | **0** | 免费，纯文本（2026-12-18 新增） |
| `claude-haiku-5-5` | Claude Haiku 5.5 | 95,000 | 64,000 | **0** | 付费（12-18 起 0.3，12-19~12-23 多次摆动 0/0.3）；上下文 95k（当前最小） |
| `deepseek-v4.1-flash` | DeepSeek V4.1 Flash 1214 | 320,000 | 131,072 | **0** | 付费（12-22/23 在 0 与 0.1 之间摇摆；上游下拉是 `DeepSeek V4.1 Flash 1214`） |
| `flint-v1.1` | Flint v1.1 | 262,144 | 196,608 | **0** | 免费，纯文本（2026-12-21 新增；同日 `subq-savant-1.4` 下线，12-22 由 `subq-savant-1.5` 接替） |
| `glm-5.3-flash` | GLM 5.3 Flash | 320,000 | 131,072 | **0** | 付费（12-18 起 0.1，12-19~12-23 多次摆动 0/0.1）；实测 320k 完整（见 [api.md](api.md) 上下文契约） |
| `gpt-6-luna` | GPT-6 Luna | 320,000 | 128,000 | **0** | 付费（12-18 起 0.2，12-19~12-23 多次摆动 0/0.2）；`/v1/responses` 长请求高峰偶发 `unexpected EOF`（见 [limitations](limitations.md)） |
| `hy4-flash` | Tencent HY4 Flash | 320,000 | 64,000 | **0** | 2026-12-22 新增（免费 / 0.1 摆动） |
| `inkling-2-mini` | Inkling 2 Mini | 320,000 | 131,072 | **0** | 付费（12-18 起 0.2，12-19~12-23 多次摆动 0/0.2） |
| `ling-3.0-flash` | Ling 3.0 Flash | 256,000 | 32,000 | **0** | 2026-12-22 新增，**纯文本**（免费 / 0.1 摆动） |
| `mimo-2.6-flash` | MiMo 2.6 Flash | 320,000 | 131,072 | **0** | 付费（12-18 起 0.2，12-19~12-23 多次摆动 0/0.2）；实测有效上限 140k |
| `minimax-m3.1-flash` | MiniMax M3.1 Flash | 320,000 | 131,072 | **0** | 付费（12-18 起 0.2，12-19~12-23 多次摆动 0/0.2） |
| `mistral-5-nano` | Mistral 5 Nano | 320,000 | 262,144 | **0** | 2026-12-22 新增（免费 / 0.1 摆动） |
| `muse-ember` | Muse Ember 1.1 | 320,000 | 131,072 | **0** | 付费（12-18 起 0.1，12-19~12-23 多次摆动 0/0.1；标称上下文 12-18 从 1,048,576 改回 320,000） |
| `nemotron-3.5-lightning-free` | Nemotron 3.5 Lightning Free | 320,000 | 65,000 | **0** | 免费，纯文本，**当前默认模型**（2026-12-18 新增；12-22/23 曾在 `glm-5.3-flash` 与它之间摇摆） |
| `qwen-4-35b-a3b` | Qwen 4 35B A3B | 320,000 | 262,144 | **0** | 付费（12-18 起 0.1，12-19~12-23 多次摆动 0/0.1） |
| `subq-savant-1.5` | SubQ Savant 1.5 | 320,000 | 131,072 | **0** | 2026-12-22 新增，接替 12-21 下线的 `subq-savant-1.4`（免费 / 0.1 摆动） |
| `deepai-cyber-snack` | DeepAI Cyber-Snack | 320,000 | 131,072 | 0.1 | 2026-12-29 新增（付费） |
| `deepai-cyber` | DeepAI Cyber | 320,000 | 131,072 | 0.3 | 付费（12-18 起 0.3），纯文本 |
| `deepai-cyber-janitor` | DeepAI Cyber-Janitor | 320,000 | 131,072 | 0.3 | 2026-12-29 新增（付费） |
| `deepai-cyber-nerd` | DeepAI Cyber-Nerd | 320,000 | 131,072 | 0.3 | 2026-12-29 新增（付费） |
| `mimo-2.6-pro` | MiMo 2.6 Pro | 320,000 | 131,072 | 1 | 付费（2026-12-09 起由免费改为 1 Theos） |
| `deepai-cyber-hug` | DeepAI Cyber-Hug | 320,000 | 131,072 | 2 | 2026-12-29 新增（付费） |
| `deepseek-v4.1-flash-fast` | DeepSeek V4.1 Flash 1214 Ultrafast | 320,000 | 131,072 | 2 | 付费 |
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
| `claude-sonnet-5-5` | Claude Sonnet 5.6 | 320,000 | 64,000 | 10 | 付费（2026-12-22 复核名称由 5.5 改为 5.6） |
| `gemini-4-carbon` | Gemini 4 Carbon | 320,000 | 131,072 | 10 | 付费 |
| `gpt-6.2-sol` | GPT-6.2 Sol | 320,000 | 128,000 | 10 | 付费 |
| `gemini-4-neon` | Gemini 4 Neon | 320,000 | 131,072 | 12 | 付费 |
| `claude-opus-5-5` | Claude Opus 5.6 | 320,000 | 64,000 | 15 | 付费（2026-12-22 复核名称由 5.5 改为 5.6） |
| `muse-wonder` | Muse Wonder | 320,000 | 131,072 | 15 | 付费 |
| `qwen-3.8-max-prime` | Qwen 3.8 Max Prime | 320,000 | 131,072 | 15 | 付费 |
| `claude-fable-5-2` | Claude Fable 5.2 | 320,000 | 64,000 | 20 | 付费 |
| `gpt-6.3-astra` | GPT-6.3 Astra | 320,000 | 128,000 | 40 | 付费，仅 `/v1/responses`（2026-12-15 替代下线的 `gpt-6.2-astra`） |

说明：

- 只有 `beam-contributor` / `deepai-cyber` / `ergo-1.0` / `flint-v1.1` / `glm-5.3` /
  `ling-3.0-flash` / `minimax-m3` / `nemotron-3.5-lightning-free` 是纯文本（`input: [text]`），其余都接受图片输入
  （`input: [text, image]`）；全部支持推理（`reasoning`）；
- **车道 7 / 8 / 9 的目录把 `contextWindow` 统一收敛到 320,000**（`glyph-cluster` 已下线，
  它此前是 256,000，见 `docs/changes.md`）。`muse-ember` 曾在 2026-12-09 标称到 1,048,576，
  但 2026-12-18 复核时上游已改回 320,000（网关本按 320k 处理，无行为变化）。
  **计费面 12-18 起反复调整**：12-18 免费模型从 11 缩到 4 个（`glm-5.3-flash` /
  `deepseek-v4.1-flash` / `muse-ember` / `qwen-4-35b-a3b` 等 9 个 flash 档改为 0.1–0.3 Theos/次），
  12-19 / 12-22 / 12-23 又反复摆回「9 个 flash 档 0 Theos / `default=glm-5.3-flash`」，
  12-22 起新增 4 个模型（`mistral-5-nano` / `hy4-flash` / `subq-savant-1.5` / `ling-3.0-flash`）后总数到 39；
  **2026-12-23 07:16Z–07:19Z 是「17 免费 / 默认 glm-5.3-flash」，07:58Z v0.3.18 重启后回到本表的
  「4 免费 / 35 付费 / 默认 nemotron-3.5-lightning-free」**（4 个新模型 0.1 Theos）；
  **12-25 `glyph-cluster` 下线（39 → 38 条），当日 08:36Z 曾摇到「16 免费 / 默认 glm-5.3-flash」，
  08:40Z 起回到本表「3 免费 / 35 付费 / 默认 nemotron」**。
  网关 `requireQuota` 按 `theosPerRequest > 0` 自动决定计费选号、`default` 跟目录，
  四份目录（A 35 条 4 免费 / B 35 条 13 免费 / C 39 条 17 免费 / D 39 条 4 免费）交替时**无需改代码**，只按当前目录自适应（见 [limitations.md](limitations.md)）。
  **2026-11-19 复测：车道 5 / 6 / 7 拿到的目录完全一致**（当时 27 个模型零差异），
  0.3.37 时代的分车道差异已消失；网关按上游原样透传；
- **2026-11-14 起上游 `/deepai_code/models` 要求 `Api-Key`**：不带 Key 一律 401
  `auth_required`（此前「带不带都返回同一份目录」的结论已失效）。网关的目录刷新与
  车道探测因此都借用号池里一个账号的凭据；运维上要知道的坑见 [limitations.md](limitations.md) §10.1；
- `gpt-6.3-astra` 的 `api` 是 `openai-responses`，必须走 `/v1/responses`，
  用 `/v1/chat/completions` 调用会被上游拒绝；
- 付费模型按 `Theos/次` 计量，从账号的每日额度 / 余额里扣；额度耗尽后上游返回 403（见 [pool.md](pool.md) §6.4.1）；
- 上游若还下发 `theosPerSecond`（按秒计费），控制台会在「每秒计费」列显示，
  `/v1/models` 的 `deepai` 元信息里也能读到；
- **以线上 `/v1/models` 为准**：仓库里不放状态文件（`deepaicode2api-data*.json`
  是运行期产物，含上游 Key，已 gitignore 且已清理）；本表与 `/v1/models` 不一致时，
  先看 `scripts/drift-check.sh` 的报告，计费摆动不用改表，结构性漂移用
  `python3 scripts/models-diff.py --sync <快照> docs/models.md` 重写表格。
- **内置兜底条目**：目录为空（首启未拉到 / 刷新失败）时 `/v1/models`
  只回一条 `glm-5.3-flash`（ctx 320,000、maxTokens 131,072、text+image、reasoning；
  内置条目写免费，与 12-22 起的线上价一致，仅离线兜底用）。旧构建写的是 `1,048,576`，会让客户端按 1M
  上下文组请求后被上游拒（v0.1.11 已修，见 `docs/changes/entries-061-090.md` §70）。

内置别名（可在控制台覆盖，共 13 个，全部指向代码内兜底模型 `glm-5.3-flash`；
该模型 12-18~12-21 标为 0.1 Theos、12-22 起回到免费）：

- `deepai` / `deepai-code` / `default`
- `gpt-4` / `gpt-4o` / `gpt-4o-mini` / `gpt-4.1` / `gpt-3.5-turbo`
- `claude-3-5-sonnet` / `claude-sonnet-4` / `claude-3-haiku`
- `deepseek-chat` / `glm-4-flash`
- `deepai/<id>`、`openai/<id>` 前缀会被自动剥离（`deepai:` / `openai:` 同效）

无法识别的模型名**默认**回落到「兜底模型」→ 目录默认模型，保证任意客户端开箱即用；
控制台打开「**严格模型模式**」后改为返回 `404 invalid_request_error`，并列出相近的
目录 ID，不再静默替换（模型指纹 / 渠道核对场景一定要开）。

---

