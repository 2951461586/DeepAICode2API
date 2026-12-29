# `scripts/` 脚本索引

本目录包含 CI 门禁、发布部署以及压测排障三类脚本。所有路径保持稳定，供 `Makefile`、`.github/workflows/ci.yml`、`docs/performance.md` 与运维手册直接调用。

---

## 一、CI 与本地门禁

| 脚本 | 运行环境 | 用途 | 常用命令 |
| --- | --- | --- | --- |
| `lint.sh` | POSIX `sh` + Go + Node | 与 CI 一致的本地静态门禁：gofmt、go vet、反向依赖架构边界检查、前端全部 JS 语法检查、控制台 DOM 冒烟；默认附带 `go test`，传 `--no-test` 只跑静态检查与前端冒烟 | `sh scripts/lint.sh` / `sh scripts/lint.sh --no-test` |
| `coverage-gate.sh` | `bash` + Go | 按包检查最低单测覆盖率红线，防止重构搬移代码时遗漏测试 | `bash scripts/coverage-gate.sh` |
| `console-smoke.mjs` | Node.js（零依赖） | 控制台前端 DOM 冒烟测试：校验全部 ES 模块导出、i18n 词典一致性与关键交互逻辑 | `node scripts/console-smoke.mjs` |
| `models-diff.py` | Python 3（stdlib） | 模型目录比对（`drift-check.sh` / 每周 drift.yml 用）：结构性漂移（增删 / ctx / max）退出码 1，计费（只动 Theos/次）只报告（`--strict-billing` 才算失败）；`--sync` 按快照重写 `docs/models.md` 表格（保留名称 / 说明），`--selfcheck` 由 `lint.sh` 调 | `python3 scripts/models-diff.py <快照> docs/models.md [--sync]` |
| `drift-check.sh` | POSIX `sh` + curl | 上游 + 线上漂移体检（CI 每周跑）：① 客户端版本 `latest.yml` vs `AppVersion`；② 模型目录（需 `GATEWAY_KEY`）；③ 公开 `/healthz` 硬指标（`status=ok` / `canary_ok=true` / `ready>0` / `lane_drift=0`），任一不过退出码 1 | `sh scripts/drift-check.sh` |
| `race-shim.sh` | POSIX `sh`（Windows + scoop mingw） | 为只带 `ld.bfd.exe` 的 mingw runtime 补齐 `ld.exe`，使 Windows 下 `go test -race` 可用 | `sh scripts/race-shim.sh` |

---

## 二、发布与部署

| 脚本 | 运行环境 | 用途 | 常用命令 |
| --- | --- | --- | --- |
| `release.sh` | POSIX `sh` + Go（可选 `gh`） | 校验 `vX.X.X` 版本格式、清理旧产物、交叉编译多平台二进制，按需通过 `gh` 发布 GitHub Release | `sh scripts/release.sh v0.1.32` / `sh scripts/release.sh v0.1.32 --publish` |
| `deploy-altare.sh` | POSIX `sh` + `altr` + `gh` | **现行生产**：Altare Docker App 换镜像 tag（vX.Y.Z）→ 等 live → `/healthz` 版本门禁；回滚就用上一个 tag 再跑一遍 | `sh scripts/deploy-altare.sh v0.3.8` |
| `deploy-vm.sh` | POSIX `sh` + Tailnet SSH | **已停用**（liziai 真 VM + systemd + 二进制，2026-12-14 切 Altare 后清数据；2026-12-19 旧 VM 的 poolheal timer/残留已清理）；留作历史参考 | — |
| `deploy.sh` | POSIX `sh` + Docker | 单机构建 / 打不可变 tag / 启动容器 / 等待 `/healthz` 就绪；指定 `DEEPAI2API_IMAGE` 可直接回滚到旧镜像 | `sh scripts/deploy.sh v0.1.32` |
| `deploy-workstation.sh` | POSIX `sh` + Docker | 线上工作站拉取 GHCR 多架构镜像并热切换容器（免二进制拷贝） | `sh scripts/deploy-workstation.sh <tag>` |
| `pool-heal.py` | Python 3 + curl（容器入口后台循环每 30 分钟；旧 VM 的 systemd timer 兼容） | 出口池自愈：以网关出口预检为准判定死出口（`GET/POST /admin/api/exits`，预检失败的出口会被网关沿用全局出口、账号 checkin 仍成功，所以不能只看 checkin；旧网关自动回退 checkin 口径）→ `rotate-exit` / 新建候选 / 挪号（复验要出口预检 + checkin 双通），改 `PROXY_POOL_FILE` 热重载，不重启服务；池子超 `POOL_TARGET` 时摘掉只绑停用号的闲置出口。容器内读取 `DEEPAI2API_ADMIN_PASSWORD`、`UR_API_KEY`、`PROXY_POOL_FILE`（无 `/root/.sk` 时跳过 curl 预筛，交给网关复验）；VPN 被拒（文案里没错误码）按出口级判死，但全池同时被拒时不动 | `python3 scripts/pool-heal.py`（`POOL_TARGET` 可调目标出口数） |

---

## 三、压测与排障工具

| 脚本 | 运行环境 | 用途 | 常用命令 |
| --- | --- | --- | --- |
| `ab-arm.sh` | `bash` + Node | 启动状态副本网关 → 创建临时 Key → 调用 `ab-load.mjs` 压测 → 自动停服（见 `docs/performance.md` §14.5） | `CONC=28 TOTAL=56 bash scripts/ab-arm.sh ./bin/deepaicode2api` |
| `ab-load.mjs` | Node.js | 固定并发压测脚本，输出单行 JSON 汇总（区分 200 / 429 容量拒绝 / 其它错误） | `BASE=http://127.0.0.1:10087 KEY=sk-... CONC=28 TOTAL=56 node scripts/ab-load.mjs` |
| `cache-hit.mjs` | Node.js | 缓存命中率下钻分析：按模型 / 端点 / 小时 / 密钥拆解 `cached_tokens / prompt_tokens` | `ADMIN_PW=... node scripts/cache-hit.mjs` |
| `prefix-churn.mjs` | Node.js | 前缀抖动体检：按 `affinity` 分组检查 `prefix` 指纹稳定性，区分客户端重写前缀与换号/TTL 过期 | `ADMIN_PW=... node scripts/prefix-churn.mjs` |
| `measure-startup.py` | Python 3 | 测量进程启动到 `/health` 可服务的耗时（含上游不可达场景回归） | `python scripts/measure-startup.py <binary> <port> <dataPath>` |
| `audit.py` | Python 3（stdlib） | 生产审计快照 + 机检不变量 + 跨快照对账（`evidence/`，gitignored）：抓 healthz/overview/settings/accounts/models/logs/metrics，检查 /metrics 自洽、outcome 与 stats/日志增量相等、body-cap / model_not_found / idle 分布；有 FAIL 退出码 1 | `ADMIN_PW=… GATEWAY_KEY=… python scripts/audit.py [--prev evidence/<上次>]` |
| `console-e2e.mjs` | Node.js + 无头 Chrome（CDP） | 驱动无头 Chrome 验证控制台真实交互（零 JS 异常、账号表渲染、菜单弹出、表头排序、`?lang=en` 切换） | `BASE=http://127.0.0.1:10087 ADMIN_PW=... node scripts/console-e2e.mjs` |
