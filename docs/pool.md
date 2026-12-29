# 六、账号接入与号池治理

> 原 `README.md` 的一节，2026-12 拆分独立成文：**章节编号沿用旧章**，既有 `§二` / `§6.4` 一类引用照旧命中。
> 返回 [README](../README.md)

---

## 六、账号接入与号池治理

> **邮箱注册链路已移除**（2026-11-10）：控制台「批量注册」页、
> `/admin/api/register`、`cmd/register` 与 `internal/register` 包均已删除。
> 账号接入只保留浏览器登录、桌面端导入与手工 API Key 三种方式；号池治理
> （分组、代理池、机器指纹、额度复探）不受影响。历史设计与实测留在
> `docs/changes.md` / `docs/lessons.md`，代码不再提供该能力。

### 6.1 账号接入方式

| 方式 | 入口 | 说明 |
| --- | --- | --- |
| 浏览器登录 | 控制台「浏览器登录」/ `POST /admin/api/login/start` | DeepAI 登录页支持 Google / Apple / 邮箱密码；本机 `127.0.0.1` 回调换 Key，入池自动分配机器指纹与代理 |
| 桌面端导入 | 启动参数 `-import` / 控制台「导入本机桌面端」 | 读取桌面端 `deepai-account.bin` |
| 手工 API Key | `POST /admin/api/accounts {"action":"manual"}` | 只填 Key，随后用 `assign-machine` / `assign-proxy` 补全 |

浏览器登录的完整链路见 `docs/recon.md` §4.2。Google 侧登录必须在浏览器里完成：
上游 OAuth 的 `redirect_uri` 固定在 deepai.org，code 换 token 需要它的
`client_secret`，服务端无法代办。

### 6.2 号池分组与轮询

- 账号有 `group`（默认 `default`）；
- API Key 也有 `group`，请求进来后只会在对应分组内轮询；
- 未绑定分组的 Key 使用全部分组；
- 管理员在控制台创建密钥时可指定分组。

这样可以用一个网关同时服务多个批次 / 租户，而不会串号。

### 6.3 代理池

- 推理与入池共用同一代理池：`PROXY_POOL`（逗号 / 换行分隔的完整 URL）或
  `PROXY_POOL_FILE`（每行一个）；
- 浏览器登录入池时按轮询自动分配一个出口；存量账号可随时补绑：
  `POST /admin/api/accounts {"action":"assign-proxy"}`
  （默认只补空值；`"reassign":true` 覆盖、`"clear":true` 回滚；
  可用 `"id"` 或 `"group"` 限定范围；`"proxy":"http://…"` 直接指定池内目标出口，
  用于把单个号从慢出口挪走）；
- 容器部署（Altare Docker App）的定时自愈：镜像内置 `scripts/pool-heal.py`，入口脚本在
  `PROXY_POOL_FILE` 与 `UR_API_KEY` 都配置时启动后台循环（代替旧 VM 的 systemd timer），
  每 30 分钟判死 / rotate / 增补，只原子改写 `PROXY_POOL_FILE`（mtime 热重载，不重启网关）；
  首次启动可用 `PROXY_POOL` 播种池文件，网关启动前会 unset `PROXY_POOL`；`POOL_TARGET`
  控制目标出口数（当前线上 8；池文件 10 条）；池子超过目标时会摘掉「只绑停用号的闲置出口」
  （2026-12-29 起，`idle_exits` + 池文件 / UR client 一并清；一个号都没绑的无主出口是备用候选，不动）；
  旧 VM 的 systemd timer 与 `/root/pool_heal.py*`、`/root/.urkey`、
  `/root/.sk`、`/root/.skm` 等残留已于 2026-12-19 清理；
- **选号计划**（v0.3.12 / v0.3.13）：排序由纯函数 `pool.PlanOrder`（失败数升序 + 游标轮询，
  额度档优先、零余额免费兜底）给出；`pool.PlanRoute` 把「同号重试 > 会话粘性 > 常规轮询
  （先避开冷却出口，全部冷却才兜底）」合成唯一候选表（理由 `retry_same` / `sticky` /
  `quota` / `fallback`，可单测、可回放），`poolsvc.Route` 按计划顺序占用在途槽位；
- 推理侧按账号绑定的代理调用上游（`Server.clientFor`），管理接口只展示
  `host:port`，不泄露代理凭据；
- **出口死活只认网关预检**（v0.3.19 起，2026-12-25 Oxylabs 407 过期事故的正解）：
  专属出口要先过预检（CONNECT + 一次真实 `GET /deepai_code/theos`），预检失败的
  出口按设计「沿用全局出口」——所以**账号 checkin 成功不代表出口是活的**（它可能是
  经全局兜底走通的）。`GET /admin/api/exits` 下发每条出口的预检结论
  （`{proxy, ok, err, age_sec}`，proxy 是归一化的 `host:port`）；
  `POST /admin/api/exits {"action":"probe"[,"proxy":"host:port"]}` 立刻重探
  （跳过 10 分钟缓存，等 TTL 会把刚换的候选判错）。只能探「已知出口」
  （账号在用 / 已探测 / 代理池配置里的），不接受任意 URL。
  `/healthz` 与概览带 `exits_failed`（>0 就是有账号在沿用全局出口）。`pool-heal.py`
  判活、`probe_settled`（rotate / 新候选 / 增补复验）都以这份事实为准，网关没这个
  端点（旧版 / 回滚）时自动退回旧的账号 checkin 口径；`checkin` 响应的每条结果也带
  上了 `exit` 字段（账号成功但出口失败时一眼可见）；
- 多样化出口有价值：每日免费 Theos 是**按网络（出口 IP）限额**发放的
  （见 `docs/recon.md` 的 `network_bound`），把 14 个号分散到 12 个出口后，
  有额度的账号从 5 个提升到 10 个。
- **出口是否可用只能实测，且按「出口 IP」去重，不按国别**（2026-12-13 全量筛选，58 国各建 1 条、
  真实 `/theos` 判活）：干净 **5 国**（`cl` / `tw` / `dz` / `mx` / `co`）、`not_available` **38 国**、
  **8 国根本没有隧道**（`br` / `pk` / `ke` / `ma` / `tn` / `pl` / `no` / `fr`，取不到出口 IP）。
  同一国家不同客户端的对端行为也不同：`cl` 永远落同一个 IP（`rotate-exit` 也换不动），
  而 `tw` / `dz` / `mx` / `co` 每次新建就换 IP —— 所以「多出口」是能拿到的，前提是**按 IP 判重**，
  否则同一对端会被当成两条出口（会让 `POOL_TARGET` 失效）。明细见 `docs/changes.md` 条目 128。
- **`check_in_refused` 是账号级节流，不是出口判死**：同一把 Key 在几分钟内打了 ~95 次 `/theos`
  后开始全量返回 `{"type":"check_in_refused","message":"DeepAI models are temporarily unavailable…"}`，
  而同期网关用别的号照常 200。批量筛出口 / 判死时不要用同一把 Key 狂打（`pool-heal.py` 的
  `curl_ok` 用的就是同一把 `/root/.sk`，撞上节流会把好出口全判死，增补验证应走网关 `admin checkin`）。

### 6.4 机器指纹（为什么每号一个）

上游按 `X-DeepAI-Code-Machine` **每天发放一次**免费 Theos，因此：

- 每个账号在入池时生成一个独立的机器 UUID（`deepai.NewMachineUUID`），
  之后 `/theos` 与推理全程使用它（`Account.MachineID`）；
- 没有账号级指纹时才回退到进程级 `MachineID()`（桌面端导入 / 历史账号）；
- 共用指纹时，同一台机器上的多个账号会互相抵消额度 —— 这是旧版本
  池内 `granted=0` 的根因；
- 存量账号可一键补齐（只补空值，不覆盖已有指纹）：

```bash
curl -s -X POST http://127.0.0.1:10087/admin/api/accounts   -H "X-Admin-Password: $DEEPAI2API_ADMIN_PASSWORD"   -d '{"action":"assign-machine"}'
# {"ok":true,"assigned":20}
```

补齐后会自动异步重探配额。调度侧也会优先挑有额度的账号（`hasQuota`），
已知 `balance=0` 的账号只在全组都没额度时才兜底。

### 6.4.1 额度自动复探

上游按 `refresh_at` 每天发放一次额度。早期只能人工点「刷新全部配额」，
653 个号一次要 11 分钟，还会因为关掉页面（`r.Context()` 取消）中断一半。
现在三层自动机制覆盖：

| 层 | 触发 | 范围 | 失败处理 |
| --- | --- | --- | --- |
| 入池复探 | 入池后 45s / 2min / 6min | 新账号 | 采信成功结果 |
| 按需复探 | 推理选中「快照已过期」的账号 | 仅用到的号，每 15min 最多一次 | 不改 `Status` / `Failures`（上游抖一下不该被调度误判） |
| 后台守护 | 每 5 分钟一批（≤24 个） | `refresh_at` 已过 / 从未探测 / 超 6h 未探 | 同上 |

三条路径共享一张在途去重表与**全局 4 个探测槽位**：653 个号的快照同时过期时，
不会因为一波流量就叠出上百个并行 `/theos`（那是最容易被风控的形态）。
拿不到槽位的会在下一轮补上。

`/admin/api/checkin` 改为分批 + 进度语义：

```bash
# 只探 g2 分组里额度已过时的账号，本批最多 50 个
curl -s -X POST localhost:10087/admin/api/checkin   -H "X-Admin-Password: $DEEPAI2API_ADMIN_PASSWORD"   -d '{"group":"g2","stale_only":true,"limit":50}'
# → {"ok":true,"total":120,"probed":50,"remaining":70,"results":[…]}
```

控制台「刷新全部配额」会按 `remaining` 自动翻页，直到整池都探过；
`/health` 额外给出 `quota_fresh`（15 分钟内探过）与 `quota_due`（守护会去重探）。

`/health` 的三个账号计数（`ready` / `degraded` / `blocked`）口径：

| 字段 | 含义 |
| --- | --- |
| `ready` | 停用的不算；`blocked` 不算（不会自愈）；`error` 只有**错误还新鲜**（10 分钟内）时不算 |
| `degraded` | `error` 且错误在 10 分钟内 —— 控制台胶囊会额外显示「N 个近期失败」 |
| `blocked` | 被上游策略拦截（`social_login_required` 等），需要人工处理 |

`status=error` 只是「上一次请求失败」，不代表账号坏了：调度器只跳过 `blocked`，
所以 `error` 号照常参与轮询；超过 `deepai.ErrorStaleAfter`（10 分钟）没有再失败，
后台 30s 的巡检会把它改回 `ok`。

瞬时失败（EOF / reset / 超时 / 429 频控 / 5xx / 容量拒绝 / 签到限流）连 `error`
都不会标，只累加 `failures` 与 `last_err`；**今日额度到顶**（`Too many requests today`）
例外 —— 它当天不会自愈，所以会标成 `error` 并计入 `degraded`，直到次日 `refresh_at`。

### 6.5 实测：补齐机器指纹前后的额度对比

同一份号池（21 个账号：1 个桌面端导入 + 20 个历史邮箱号，11 个代理），
用 `assign-machine` 补齐前后各跑一次 `/admin/api/checkin`：

| 指标 | 补齐前 | 补齐后 |
| --- | --- | --- |
| 有独立机器指纹的账号 | 0 / 21 | **21 / 21**（21 个互不相同） |
| `balance > 0` 的账号 | **0 / 21** | **20 / 21** |
| 典型配额 | `balance=0.00000 granted=0.00000` | `balance=200.00000 granted=200.00000` |
| 配额刷新 | — | `refresh_at=2026-11-07T04:03:03Z`（次日 UTC 04:03） |
| 连续 8 次真实推理 | — | **8/8 HTTP 200**，落在 **8 个不同账号** |

唯一 `balance=0` 的是桌面端导入的账号（`source=desktop`，单独在
`default` 分组）——它当天在原机器指纹下的额度已被先前使用消耗。

> 注意：`/theos` 的 `balance` 精度是 5 位小数，单次请求成本约 `1.8e-6`，
> 所以小额调用看不出余额下降；要看消耗请查 `/v1/deepai/usage`。

### 6.6 验收口径

| 维度 | 怎么看 |
| --- | --- |
| 额度 | `assign-machine` 后 `balance > 0` 的比例；三层复探是否在 10 分钟内补齐 |
| 推理 | 真实模型 200 率与 provider 分支（判据见 `docs/recon.md` §3.1） |
| 健康 | `/health` 的 `quota_fresh` / `quota_due`，日志里的 `quota` / `pool` 事件 |
| 调度 | 同一分组内轮询是否公平；`blocked` 是否被跳过 |

同配置复跑两批以上才有对照意义（`docs/lessons.md` §4.4）。

### 6.7 安全与合规

- 号池只用于管理**自己的** DeepAI 账号；请遵守上游服务条款；
- 状态文件权限 `0600`；但 **Windows 上 `0600` 不设 ACL**，同机其他用户仍可读，
  因此强烈建议配置 `DEEPAI2API_MASTER_KEY` 开启整文件加密（见 [console.md](console.md)）；
- 上游按机器发放每日免费额度，本项目不绕过该限制。

---

