<div align="center">

<img src="docs/assets/logo.png" alt="DeepAICode2API" width="128" height="128">

# DeepAICode2API

把本机 **DeepAI Code 桌面端**的上游模型服务，逆向复刻成一个
**OpenAI / Anthropic 双协议兼容的 Go 网关**。

复用桌面端登录后写入的 API Key，无需另申请密钥；纯 Go 标准库实现，
单文件约 10 MB，零外部依赖。

**中文 / [English](README.en.md)**

[![ci](https://github.com/2951461586/DeepAICode2API/actions/workflows/ci.yml/badge.svg)](https://github.com/2951461586/DeepAICode2API/actions/workflows/ci.yml) [![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)](https://go.dev) [![deps](https://img.shields.io/badge/deps-0%20(stdlib)-00ADD8)](go.mod) [![tests](https://img.shields.io/badge/tests-706%20tests-brightgreen)](https://github.com/2951461586/DeepAICode2API/actions/workflows/ci.yml)
[![protocol](https://img.shields.io/badge/protocol-OpenAI%20%7C%20Anthropic-6b4fbb)](#接口清单摘要) [![docker](https://img.shields.io/badge/docker-ready-2496ED?logo=docker&logoColor=white)](docker-compose.yml) [![License](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![Ask DeepWiki](https://img.shields.io/badge/Ask%20DeepWiki-blue.svg?labelColor=000000&logo=data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAACAAAAAgCAYAAABzenr0AAAACXBIWXMAAAPoAAAD6AG1e1JrAAACIUlEQVRYw+2XP2gUQRTGv7d3JhYWQawkIBaCVWzETos0gmAnVoKNTSoLK0E7EQQrC20sBVFBtLPQRgTBtBaKjYgIQUSxiJq7fT+LvCGPJZdNLt4dQj5Y3u7sznzfzLw/s9IO/icANiniCujEfWdsQgBLxAbsbraPZcmBfcAt4DNwKQsZNfEUsAB8YRV12LfA6ZHuedg7AO7ed/c+UBcbQhbiu+6wXIM6EnZWkszMJe2Ke0n6I2la0v51hFeSMLN6OwIK6jJwEBdUYb2MAxRSz6sY4geiahFgLe1Hwq6YWe3us8AN4FQQU4QM64SPY69Xyr43fADgNjAPXHb3peSsD4FDQ0VLEjAHvIhBPS6AHvA1bBO9JPAXcHFbIRtJ5yzwIQZ9CZwAusDJENIkLqsG8DpNyIZJwSUk9wLHgakcesC1JCCjiHm1kYDNOEjptCxpSVK/8f73OFLxPLAYM3oCzEX7MXf/lJbc/8kWpA4HgQdpYI9IWAbeh83whi84cHXL+58EPBoQhnmm94EzwE3gZ2p/Dhzdbhg+TaRr01x7ftb4/jBwFzjXrCvDpmLW9crVLNeR9CaapoGemb2TdCERW1tNaBNQ8jktwmozqwtpqRNtdWAjARYk39IS12ZWRX7vmJmA71nQZgi36gN7gCvAj5xc3P0jcH7kx7Ik5IC73wsh14GZsZySow5002l4Jr0b6+m4eSyvpAn8lEzsx2QHo8RfUrlN+uPq4ksAAAAASUVORK5CYII=)](https://deepwiki.com/2951461586/DeepAICode2API)

</div>

| 能力 | 说明 |
| --- | --- |
| 双协议 | OpenAI `/v1/chat/completions`、`/v1/responses`；Anthropic `/v1/messages` |
| 协议对齐 | 车道 10 + `X-DeepAI-Code-Instance` + `/theos` 签到；区分 `social_login_required` / `machine_required` / `lane_version_unsupported` |
| 号池治理 | 分组轮询、失败换号、容量退避、按账号配额调度、策略拦截自动跳过 |
| 账号接入 | 浏览器登录（Google / Apple / 邮箱密码）、桌面端凭据导入、手工 API Key；入池自动分配机器指纹与代理 |
| 控制台 | 单页内嵌 UI：账号 / 密钥 / 日志 / 统计 / 设置 |
| 安全 | 密钥鉴权、管理口令、同源写保护、状态文件 AES-256-GCM 可选加密 |
| 可回归 | 706 个顶层用例（+ 51 处 `t.Run`）/ 22.8k 行测试，`go test -race` + gofmt / vet / 反向依赖门禁 / 22 个包覆盖率红线 / build / vulncheck 全绿 + 前端语法与冒烟 |

```text
┌──────────────┐  /v1/chat/completions   ┌────────────────┐   Api-Key + Theos 头   ┌─────────────────────────────┐
│ OpenAI SDK   │  /v1/responses          │ DeepAICode2API │  X-DeepAI-Code-Machine │ https://api.deepai.org      │
│ Claude Code  │  /v1/messages           │   （本网关）    │ ─────────────────────▶ │ /deepai_code/chat/completions│
│ pi / Cline   │  /v1/models             │                │  ◀───────────────────── │ /deepai_code/responses      │
└──────────────┘  SSE 流式 / 非流式       └───────┬────────┘      OpenAI 兼容 SSE    └─────────────────────────────┘
                                                  │ 自动读取
                                                  ▼
                          ~/.deepai-code/userdata/secrets/deepai-account.bin
                          {"apiKey":"…","username":"…","isPro":false}
```

---

## 快速开始

```bash
# 1) 编译（产物在 bin/；也可直接 go build -o deepaicode2api.exe .）
make build

# 2) 直接启动（会自动导入桌面端凭据 + 拉取模型目录）
./bin/deepaicode2api

# 3) 打开控制台
#    http://127.0.0.1:10087/

# 4) 添加账号（控制台）
#    「浏览器登录」用 Google / Apple / 邮箱密码登录上游；
#    也可以「导入本机桌面端」或「手工 API Key」
```

> **`.env` 现在由网关在启动时加载**（此前只在部分路径惰性加载，
> 写进 `.env` 的 `DEEPAI2API_MASTER_KEY` 对主进程不生效）。
> 状态文件里是上游 API Key 与账号密码，Windows 上 `0600` 不设 ACL，
> 因此首次部署就应开启加密。**先停掉正在运行的网关**，再执行：

```bash
printf 'DEEPAI2API_MASTER_KEY=%s\n' "$(openssl rand -hex 32)" >> .env
./bin/deepaicode2api -seal -yes   # 把存量明文（含 append-only 历史日志）封存
./bin/deepaicode2api              # 之后每次保存都自动加密
```

`-seal` 会打印密钥指纹（sha256 前 8 位）便于核对，并校验每个文件不再含明文；
**主密钥必须与备份一起保管，丢失后号池不可恢复**。
只改环境变量而不跑 `-seal` 时，主文件会在下一次保存时自动重写为密文，
但历史日志行会保持明文（读取端兼容混合格式，不会报错）。

启动日志示例：

```text
状态文件: …/deepaicode2api-data.json
机器指纹: a1b2c3d4e5f6…（用于上游按天发放免费 Theos）
已导入账号 desktop-…（~/.deepai-code/userdata/secrets/deepai-account.bin）
模型目录已更新：35 个模型，默认 nemotron-3.5-lightning-free
DeepAICode2API dev 已启动: http://127.0.0.1:10087/
```

### 调用示例

```bash
# OpenAI 风格
curl http://127.0.0.1:10087/v1/chat/completions \
  -H 'Content-Type: application/json' \
  -d '{"model":"nemotron-3.5-lightning-free","messages":[{"role":"user","content":"hi"}]}'

# 流式
curl -N http://127.0.0.1:10087/v1/chat/completions \
  -H 'Content-Type: application/json' \
  -d '{"model":"nemotron-3.5-lightning-free","messages":[{"role":"user","content":"hi"}],"stream":true}'
```

Python OpenAI SDK：

```python
from openai import OpenAI
client = OpenAI(base_url="http://127.0.0.1:10087/v1", api_key="sk-...")
print(client.chat.completions.create(
    model="nemotron-3.5-lightning-free",
    messages=[{"role": "user", "content": "hello"}],
).choices[0].message.content)
```

---

## 接口清单（摘要）

三个协议面共用同一个号池；完整请求 / 响应字段、错误码与复现命令见
[docs/api.md](docs/api.md)（协议细节与实测证据见 [docs/protocol.md](docs/protocol.md)、
[docs/recon.md](docs/recon.md)）。

| 端点 | 说明 |
| --- | --- |
| `POST /v1/chat/completions` | OpenAI Chat 兼容，`stream=true` 走 SSE |
| `POST /v1/responses` | OpenAI Responses 兼容（含服务端历史暂存 / 链式续接） |
| `POST /v1/messages` | Anthropic Messages 兼容（Claude Code 可直接用） |
| `GET /v1/models` | 上游模型目录（缓存 + 别名，含 `free` / Theos 字段） |
| `GET /healthz` · `GET /health` · `GET /metrics` | 存活探针 / 号池摘要 / Prometheus 指标 |
| `/console` 与 `/admin/api/*` | 控制台单页与管理接口（需管理口令） |

---

## 架构与目录

```text
main.go                     装配：参数 → 存储 → 路由 → 信号（不再放业务）
tasks.go                    后台任务：落盘 / 目录刷新 / 额度守护 / 签到预热 + 导入与封存命令
env.go                      启动参数与环境变量解析（默认值集中处，对照 [docs/config.md](docs/config.md) §五）
cmd/probe/                  诊断工具（验证凭据、目录、配额、单次推理）
internal/model/             核心领域模型与协议常量（Account / Model / Allowance / 车道与错误码）
internal/configenv/         统一环境变量解析助手（Or / Int / PositiveInt / Bool）
internal/envfile/           .env 加载（启动时生效）
internal/jsonx/             JSON 宽松取值工具
internal/logx/              标准库 log 接管为 JSONL（slog）
internal/machine/           跨平台机器指纹采集（SMBIOS / MachineGuid / IOPlatformUUID）
internal/sse/               纯 SSE 帧读取与写出
internal/httpx/             纯 HTTP 工具与中间件（JSON 响应 / 错误信封 / 解码 / gzip / ETag）
internal/proxy/             代理池（解析 / 轮询 / 脱敏标签 / 文件读取 / 出口冷却健康表）
internal/credimport/        桌面端凭据读取、手工 Key 与注册入池构造
internal/deepai/            上游客户端（client / lane / endpoints / oauth / checkin / proof / pkce / aliases）
internal/registry/          模型目录解析与别名
internal/pool/              纯选号策略（分组轮询 / 配额判定 / 冷却窗口），不依赖 Store
internal/accountview/       账号列表过滤 / 排序 / 分页投影
internal/store/             状态持久化（store_open / accounts / keys / models / telemetry / settings / reseal / state_seal）
internal/poolsvc/           号池运行时服务（并发槽位 / 探测去重 / 会话粘性 / 额度复探 / 连接预热）
internal/guard/             安全防护（按密钥限流、管理口令防爆破退避、CORS / 同源校验）
internal/observe/           可观测性（进程内直方图、Prometheus /metrics 导出、访问日志中间件）
internal/respstate/         /v1/responses 服务端历史暂存与窗口预算（history / replay / truncate / budget）
internal/gateway/           协议转换层（Anthropic ⇄ Chat / Responses ⇄ Chat / 用量解析），零 HTTP 与 deepai 依赖
internal/server/            HTTP 路由、流式收发、控制台管理接口（装配层）
  ├─ server.go / request.go / upstream.go / upstream_policy.go / lane.go / shape.go / bodycap.go
  ├─ chat.go / anthropic.go / responses.go / responses_stream.go / stream.go / idle.go / extensions.go
  ├─ admin.go / admin_api.go / admin_accounts.go / admin_actions.go / login.go / version.go
  ├─ proxyhealth.go / assignpool.go / warmcheckin.go / reqlog.go / observability.go / web.go
  └─ web/                   控制台静态资源包（assets.go：go:embed + ETag + CSP）
       ├─ index.html / login.html / style.css / favicon.ico / apple-touch-icon.png
       ├─ js/app.js / events.js / overview.js / api.js / actions.js / oauth.js / settings-form.js
       ├─ js/dom.js / dialog.js / ui.js / theme.js / theme-boot.js / pager.js / table.js / state.js / format.js / version.js / login.js
       ├─ js/i18n.js + js/i18n/（core.js / dict-shell.js / dict-pages.js）
       └─ js/render/        四个表格/表单渲染模块：accounts / keys / logs / settings
scripts/                    CI 门禁 / 发布部署 / 压测排障脚本（详见 scripts/README.md）
```

分层原则：

- **`model` / `httpx` / `sse` / `machine` / `configenv` / `jsonx` / `logx`** 是零内部依赖叶子包；
- **`deepai`** 只关心上游协议（路径、请求头、Proof、签到与错误语义），不知道号池存在；
- **`store`** 只负责持久化与配置归一化校验，**`pool` / `poolsvc`** 负责选号与运行时槽位；
- **`gateway` / `respstate` / `guard` / `observe`** 各自独立可测，不反向依赖 `internal/server`（由 `scripts/lint.sh` 与 CI 门禁强校验）。

---

## 文档地图

**先看「状态」再看内容**：`维护中` = 与当前代码一致、可当依据；`历史` = 保留的
过程记录，结论可能已被后来的复核推翻（以 [docs/changes.md](docs/changes.md)
与 [docs/recon.md](docs/recon.md) 的最新条为准）。

| 文件 | 内容 | 状态 |
| --- | --- | --- |
| `README.md` / `README.en.md` | 总览、快速开始、接口摘要、架构、文档地图（本文） | 维护中 |
| [docs/protocol.md](docs/protocol.md) | 逆向结论与关键事实：端点、请求头、车道、机器指纹 | 维护中 |
| [docs/models.md](docs/models.md) | 模型目录快照：免费 / 付费、上下文、Theos（随上游更新） | 维护中 |
| [docs/api.md](docs/api.md) | 接口清单全文：OpenAI / Anthropic / DeepAI 扩展 / 管理接口 | 维护中 |
| [docs/config.md](docs/config.md) | 命令行参数与环境变量全表 + 诊断工具 | 维护中 |
| [docs/pool.md](docs/pool.md) | 账号接入、号池分组、代理池、机器指纹、额度复探、验收口径 | 维护中 |
| [docs/console.md](docs/console.md) | 控制台各页面能力与缓存命中率口径 | 维护中 |
| [docs/deploy.md](docs/deploy.md) | Docker / GHCR / 工作站换镜像 / 版本与发布 | 维护中 |
| [docs/limitations.md](docs/limitations.md) | 限制、说明与**已知坑**（改动前先看） | 维护中 |
| [docs/recon.md](docs/recon.md) | 逆向速查与证据：上游端点、请求头、错误语义、复现命令 | 维护中 |
| [docs/changes.md](docs/changes.md) | 改造记录索引：根因、决策与验收（条目按版本分卷） | 维护中 |
| [docs/lessons.md](docs/lessons.md) | 工程经验沉淀：十批压测 → 可复用规则 + 改动前检查清单 | 维护中 |
| [docs/performance.md](docs/performance.md) | 压测数据与优化方案：单号 E2E、阶段分解、P0/P1/P2 收益测算 | 维护中（数据快照 2026-11-10） |
| [docs/pi-lens.md](docs/pi-lens.md) | 本仓的 pi-lens 配置说明：关了什么、为什么、怎么验证与恢复 | 维护中 |
| [docs/server-split-plan.md](docs/server-split-plan.md) | `internal/server` 拆包与架构边界治理方案（PR-1–PR-4，已实施） | 历史 |
| `docs/model-fingerprint-*.md` | 模型指纹实测快照（11-10 / 11-27 / 11-27-free） | 历史快照 |
| [docs/optimization-plan.md](docs/optimization-plan.md) · [-r2](docs/optimization-plan-r2.md) | 首轮 / 第二轮扫描的优化方案与收益测算 | 历史：已实施 |
| `.env.example` | 全部可配置项与说明 | 维护中 |
| `Makefile` | `make build / test / test-race / lint / cover` | 维护中 |

> 英文版 `README.en.md` 只保留总览与快速开始；深度文档目前只有中文版。

---

## License

MIT。本项目仅复刻本机已登录客户端的调用链路，请遵守 DeepAI 的服务条款。

> **客户端自身的声明（0.3.43 新增，0.3.44 / 0.3.45 / 0.3.47 / 0.3.48 / 0.3.50 / 0.3.52 / 0.3.53 / 0.3.54 / 0.3.55 / 0.3.56 / 0.3.57 / 0.3.58 / 0.3.59 / 0.3.60 仍在）**：`server.asar` 的 `src/deepai/api.ts` 在
> 车道头与签到旁边加了一段注释，援引 DeepAI ToS 第 4 条，明写这些请求头与签到是
> 「DeepAI Code 应用自识别用」，**不允许复制进其它客户端**。本项目只是复用本机
> 已登录客户端的既有链路、面向自己的账号，不做分发或代运营；如果你要把这套头
> 用到别处，先自行确认许可。

> **Logo 例外**：`docs/assets/logo.png` / `logo.ico` 取自 DeepAI Code 桌面端自身的应用图标
> （`resources/app.asar` 内 `apps/desktop/prod-resources/icon.png`），版权归其所有者，
> **不在 MIT 授权范围内**；这里只作为「这是哪个上游客户端的网关」的标识使用。
> 如需自行分发，请先确认图标的使用许可，或换成自己的图。
