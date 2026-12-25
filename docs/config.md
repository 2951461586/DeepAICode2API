# 五、命令行参数与环境变量

> 原 `README.md` 的一节，2026-12 拆分独立成文：**章节编号沿用旧章**，既有 `§二` / `§6.4` 一类引用照旧命中。
> 返回 [README](../README.md)

---

## 五、命令行参数与环境变量

| 参数 | 环境变量 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `-host` | `DEEPAI2API_HOST` | `127.0.0.1` | 监听地址 |
| `-port` | `DEEPAI2API_PORT` | `10087` | 监听端口 |
| `-data` | `DEEPAI2API_DATA_PATH` | 用户配置目录 | 状态文件 |
| `-deepai-dir` | `DEEPAI2API_DATA_DIR` | 自动探测 | 桌面端数据目录 |
| `-admin-password` | `DEEPAI2API_ADMIN_PASSWORD` | 空 | 管理密码 |
| `-allow-insecure` | `DEEPAI2API_ALLOW_INSECURE` | `false` | 允许非回环监听但不设管理密码 |
| `-import` | — | — | 仅导入凭据后退出 |
| `-no-import` | — | — | 启动时不自动导入 |
| `-seal` | — | — | 把状态/统计/日志中的存量明文封存为密文后退出（需 `DEEPAI2API_MASTER_KEY`） |
| `-yes` | — | — | 配合 `-seal` 确认不可逆操作 |
| `-version` | — | — | 打印版本 |

其他环境变量：

| 变量 | 说明 |
| --- | --- |
| `DEEPAI_API_KEY` | 直接添加一个上游账号（可选） |
| `DEEPAI_API_KEY_NAME` | 配合 `DEEPAI_API_KEY` 指定该账号展示名称（可选） |
| `DEEPAI_MACHINE_ID` | 覆盖机器指纹原始 UUID（容器部署必填） |
| `DEEPAI2API_MASTER_KEY` | 状态文件加密主密钥（64 位 hex / base64，32 字节），留空则明文；写在 `.env` 即可，启动时自动加载 |
| `DEEPAI_API_ORIGIN` | 覆盖上游地址（自建测试） |
| `DEEPAI_PROOF` | `X-DeepAI-Code-Proof` 的生成方式：`off`（默认）/ `random`（协议面对齐，32 位随机 hex）/ `helper`（调真 helper 产出真实自证） |
| `DEEPAI_PROOF_HELPER` | `helper` 模式的二进制绝对路径（桌面端自带 `t3-resource-monitor`，缺失/超时/输出不合规时省略该头） |
| `DEEPAI2API_ADMIN_PASSWORD` | 管理密码（控制台 / 管理接口） |
| `PROXY_POOL` | 推理代理池（逗号或换行分隔完整 URL；入池时按账号轮询分配；兼容旧别名 `DEEPAI_REGISTER_PROXY_POOL`）。容器入口在设置 `PROXY_POOL_FILE` 时仅用它首启播种池文件，随后对网关 unset |
| `PROXY_POOL_FILE` | 代理池文件（每行一个；mtime 热重载，容器内由 `pool-heal.py` 后台循环维护，当前线上为 `/data/deepaicode2api.pool-v3.txt`） |
| `UR_API_KEY` | 仅容器入口使用：URnetwork API Key；与 `PROXY_POOL_FILE` 同时设置时启用出口池自愈后台循环 |
| `POOL_TARGET` | 仅 `pool-heal.py` 使用：目标出口数下限（默认 3；当前线上 8，池文件现有 10 条出口） |
| `DEEPAI2API_ENV_FILE` | 指定 `.env` 路径 |
| `DEEPAI2API_LOGIN_PKCE` | 浏览器登录是否带 PKCE（默认 `true`，与桌面端 0.3.61 一致）；`0` 退回只发 `state`+`port` 的旧形态 |
| `DEEPAI2API_HISTORY_TTL_HOURS` | `/v1/responses` 服务端历史暂存存活小时数（默认 `24`） |
| `DEEPAI2API_HISTORY_MAX_ENTRIES` | `/v1/responses` 服务端历史暂存最多轮次（默认 `500`） |
| `DEEPAI2API_EFFECTIVE_CONTEXT_WINDOW` | 上下文上限的全局覆写（优先级最高；默认统一 40000，见上方上下文契约；`0`/负数关闭） |
| `DEEPAI2API_CONTEXT_WINDOWS` | 按模型覆写上下文上限，JSON 对象如 `{"glm-5.3-flash":320000}`（值 `0`/负数 = 该模型不设上限；格式错误忽略） |
| `DEEPAI2API_CONTEXT_BODY_BYTES` | 单次请求体安全上限（字节，默认 `196608` ≈ 192 KiB）：上游实测约 196 KB 起静默截断开头（issue #7）；默认 `body_cap_mode=reject` 超限直接 400；`0`/负数关闭 |
| `T3CODE_HOME` / `DEEPAI_CODE_HOME` | 桌面端数据目录 |

### 诊断工具

```bash
go run ./cmd/probe -usage                 # 凭据 + 模型目录 + 配额
go run ./cmd/probe -prompt "hello"        # 真实调用一次
go run ./cmd/probe -prompt "hi" -stream   # 流式调用
go run ./cmd/probe -key <api-key>         # 直接验证某个 Key
```

---

