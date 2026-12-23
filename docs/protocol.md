# 一、逆向结论

> 原 `README.md` 的一节，2026-12 拆分独立成文：**章节编号沿用旧章**，既有 `§二` / `§6.4` 一类引用照旧命中。
> 返回 [README](../README.md)

---

## 一、逆向结论

DeepAI Code 是 **Electron + 本地 t3code server** 架构（应用版本 **0.3.61**，车道 10；
0.3.20 → 0.3.30 → 0.3.32 → 0.3.35 → 0.3.36 → 0.3.37 → 0.3.41 → 0.3.42 → 0.3.43 → 0.3.44 → 0.3.45 → 0.3.47 → 0.3.48 → 0.3.50 → 0.3.52 → 0.3.53 → 0.3.54 → 0.3.55 → 0.3.56 → 0.3.57 → 0.3.58 → 0.3.59 → 0.3.60 → 0.3.61 的 wire protocol 逐项比对：
**0.3.41 抬了车道（6 → 7），0.3.42 / 0.3.43 / 0.3.44 / 0.3.45 / 0.3.47 / 0.3.48 协议面零变更（车道仍 7），0.3.50 的 agent 运行时迁移（pi → dsh）不碰请求头 / 指纹 / 签到 / 推理端点 / 请求体字段，0.3.52 把车道抬到 8（7 → 8）并新增自证头 `X-DeepAI-Code-Proof`——除此之外请求头集合、指纹、签到形态、推理端点、请求体仍逐字未变；0.3.53–0.3.57 均为客户端可靠性/界面轮，协议面零变更（车道仍 8）；0.3.58 将车道抬至 9（8 → 9），其余 6 个头、Proof 输入与常驻 JSONL helper、心跳、PKCE、机器指纹、端点与顶层 `openai-completions.js`（`f0dd1d00…`）全部逐字符相同；0.3.59 是插件市场 / 自定义端点轮，车道仍 9，6 个头、端点、心跳、机器指纹、Proof 输入与两个 `openai-completions` 副本全部逐字节相同（客户端侧只多认一个可选的目录字段 `compaction`）；0.3.60 将车道抬至 10（9 → 10），其余 6 个头、端点、心跳、机器指纹、Proof 输入逐字符相同（客户端侧新增可选目录字段 `harness`，`dsh-llm-pi-ai` 内联副本随上游 pi-ai 升级拆文件但字段集合未变）；0.3.61 车道仍 10，6 个头、端点集合、Proof 输入、机器指纹算法、`openai-completions` chunk 逐字节相同（`binCli` 拆分重组但推理协议面零变更；新增的只有赞助位专用的可选 beacon 段 `ad=`、`/gravity-display-proxy` 的 `X-DeepAI-Code-Surface: cli` 与 `/deepai_code/device/` CLI 设备登录，网关不用跟）**；
0.3.56 只在上游侧新增了买额度入口（`POST /theos/checkout`）与 `/theos` 的 `packages` 字段、登录兑换响应里的可选 `account_id` / `legacy_account_ids`，网关不实现、只登记；
0.3.45 新增的 DeepAI Connect（`/connect/*`、`/sponsored/authorize`、PKCE 登录）与
0.3.47 的登录指引 / 恢复提示 / 启动与存储错误文案、0.3.48 的启动配对令牌修复与目录权限恢复指引、
0.3.50 的 DeepSeek / OpenCode 托管 harness 路由、0.3.52 的编排 v2 / ACP provider / harness 运行时探测改动，
都是账号、远程主机与本地编排面，不进推理链路；`sessions/save_records` 只服务历史备份）。
真正干活的不是桌面壳，而是 `resources/server.asar` 里的 t3code server；
它把上游能力封装成本地回环 HTTP 服务，再交给 Pi（编码 agent）调用。

### 1.1 关键事实

| 环节 | 逆向结果 |
| --- | --- |
| 应用形态 | Electron 壳（`app.asar`）+ 独立 server（`server.asar`，约 200 MB） |
| 数据目录 | `T3CODE_HOME` 或 `~/.deepai-code`，状态目录为 `<base>/userdata` |
| **凭据落盘** | `<stateDir>/secrets/deepai-account.bin`，**明文 JSON**（文件权限 0600） |
| 凭据内容 | `{apiKey, username, isPro}`，`apiKey` 为 UUID 格式 |
| **推理入口** | `POST https://api.deepai.org/deepai_code/chat/completions` |
| Responses 入口 | `POST https://api.deepai.org/deepai_code/responses`（仅 `api=openai-responses` 模型） |
| 模型目录 | `GET https://api.deepai.org/deepai_code/models` |
| 配额 | `GET https://api.deepai.org/deepai_code/theos` |
| 用量 | `GET https://api.deepai.org/get_usage_summary` |
| 语音转写 | `POST https://api.deepai.org/speech_to_text`（字段 `voiceRecording`） |
| 联网搜索 | `POST https://api.deepai.org/deepai_code/web_search` |
| **鉴权** | 请求头 `Api-Key: <apiKey>`（不是 `Authorization`） |
| 协议头 | `X-DeepAI-Code-Theos: 10`（计费车道版本；0.3.41–0.3.50 为 7，0.3.52–0.3.57 为 8，0.3.58–0.3.59 为 9，**0.3.60 起抬到 10，0.3.61 仍是 10**）。**车道门槛是服务端行为**：2026-11-18 只有 7 通过；2026-11-19 放宽为 ≤7 通过；2026-11-25 窗口为 7 / 8 通过；2026-11-28 / 11-30 复测仅 8 通过；2026-12-06 上午开放 8 / 9 窗口，**同日 15:45（0.3.58 发布后）收紧为仅 9 通过（7 / 8 / 10 均返 426）**；2026-12-16 实测 **9 / 10 放行、11 返 426**（`docs/recon.md` §3） |
| 自证头 | `X-DeepAI-Code-Proof`（0.3.52 新增，车道 8）：值由随包原生常驻 helper `t3-resource-monitor --attest`（JSONL 一行一答）用本构建密钥算出，`/theos` 送「签到证明」`{n,a,m,i,v}`、模型调用送「请求标签」`{n,b}`（`n` 取最近一次 `/theos` 返回的 `checkIn.nonce`，空 nonce 时省略该头）。网关按 `DEEPAI_PROOF` 三档实现：`off`（默认，不发）、`random`（32 位随机 hex，**只对齐协议面**）、`helper`（常驻进程池调用 `DEEPAI_PROOF_HELPER`，5s 超时/异常自动重启，失败则省略该头） |
| 进程实例 | `X-DeepAI-Code-Instance: <32 位 hex>`（每个出口代理随机一次，随该代理的所有 JSON 请求发出；桌面端是每进程一次） |
| 签到 | `/theos` 响应带 `check_in:{nonce, seconds}`；下次 `/theos` 回传 `X-DeepAI-Code-Check-In` 与 `X-DeepAI-Code-Beacon: v=…;up=…;pi=0\|1`（`focus` 只在焦点状态已知时才追加） |
| **机器指纹** | `X-DeepAI-Code-Machine: sha256(原始机器 UUID)`，用于按天发放免费 Theos；计量模型缺失时回 `machine_required` |
| 会话粘性 | `X-Session-Affinity`（body 里的 `prompt_cache_key` 也会被上游使用）；网关另把它绑定到具体账号，让同一会话的前缀缓存留在同一个号上（见 [limitations.md](limitations.md)） |
| 容量拒绝 | `409 {"error":{"code":"session_busy"}}` + `Retry-After` |
| 账号策略 | `403 social_login_required`：0.3.19 的阶段性收窄，2026-11-09 复测已解除；网关仍按 `blocked` 终态处理（见 `docs/recon.md` §4.1） |
| 浏览器登录 | `GET https://api.deepai.org/deepai_code/desktop_auth/?state=…&port=…&code_challenge=…&code_challenge_method=S256`（`SignInURL` 域名钉死 `api.deepai.org`）→ 本机 `/auth-callback?code=…` → `POST /deepai_code/desktop_auth/exchange/v2/`（带 `code_verifier`，404 时自动回退 `/exchange/`，409/5xx 自动退避重试）。PKCE 与 0.3.45–0.3.61 桌面端一致，可用 `DEEPAI2API_LOGIN_PKCE=0` 退回旧形态 |

### 1.2 上游本身就是 OpenAI 兼容的

`chat/completions` 的请求 / 响应与 OpenAI 完全一致，响应还额外带了
OpenRouter 风格的 `provider`、`reasoning`、`reasoning_details`、`cost` 等字段
（`id: gen-…`、`usage.cost_details.upstream_inference_*`、`native_finish_reason`）。
注意 `provider` 是**真实推理后端名**（`InferenceNet` / `Wafer` / `Reka` / …），
**替身分支现在不带 `provider` 字段**（旧版的 `provider: "DeepAI"` 已消失），
判断真/替身要同时看 `provider` 是否缺失、`model` 是否回显请求的 `z-ai/<id>`、
`id` 前缀是 `gen-` 还是 `gen_`（完整判据表见 `docs/recon.md` §3.1）。
因此本网关不需要做复杂的协议还原，重点在：

1. **凭据导入**：从桌面端明文凭据文件读取并去重；
2. **账号池**：多 Key 轮询、失败换号、`session_busy` 等待重试；
3. **模型治理**：动态目录缓存、别名、兜底模型；
4. **协议适配**：为 Anthropic 客户端和 Responses 客户端做翻译；
5. **可观测性**：请求日志、token / 成本统计、配额探测、控制台。

### 1.3 机器指纹怎么来的

桌面端逻辑（`src/deepai/machineId.ts`）：

- Windows：`(Get-CimInstance Win32_ComputerSystemProduct).UUID`，固件占位 UUID 时回落
  到注册表 `HKLM\SOFTWARE\Microsoft\Cryptography\MachineGuid`；
- macOS：`ioreg` 的 `IOPlatformUUID`；
- Linux：`/sys/class/dmi/id/product_uuid`，其次 `/etc/machine-id`；
- 最终取 `sha256(小写原始值)`，原始值绝不上传。

本网关复刻了同一套逻辑。容器 / 无 SMBIOS 环境可用
`DEEPAI_MACHINE_ID=<原始UUID>` 显式覆盖。

---

