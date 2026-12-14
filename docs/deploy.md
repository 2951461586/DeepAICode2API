# 九、部署（Docker）

> 原 `README.md` 的一节，2026-12 拆分独立成文：**章节编号沿用旧章**，既有 `§二` / `§6.4` 一类引用照旧命中。
> 返回 [README](../README.md)

---

## 九、部署（Docker）

**方式一：直接拉取 GHCR 预构建多架构镜像（推荐，v0.1.31 起由 `.github/workflows/image.yml` 自动构建 `linux/amd64` + `linux/arm64`）**：

```bash
sudo install -m 600 /dev/null /etc/deepaicode2api.env   # 机密（账号 / 口令 / 代理 / 机器指纹）
DEEPAI2API_IMAGE=ghcr.io/2951461586/deepaicode2api-gw:latest \
  docker compose up -d --no-build
# 或固定某个 tag，工作站换镜像见 scripts/deploy-workstation.sh
```

**镜像保留策略**（已固化进 `scripts/deploy-vm.sh`，不需要手敲）：GHCR 上只留「当前版 + 上一版」
（例如 `v0.2.1` / `latest` 与 `v0.2.0`），更早的 tag 连它的多架构子清单一起删。
每个 release 会生成 5 个版本（1 个带 tag 的 multi-arch index + 4 个平台清单）：**先删带 tag 的 index，
再删时间戳不晚于「最新待删带 tag 版本」的无标签清单** —— 既不能反过来删子清单，也不能用最老保留版的时间戳作截断（Buildx 会先推平台子清单再推 index，用保留版截断会把保留版自己的子清单一起删掉）。
需要 `gh` 的 `read:packages` + `delete:packages` scope：

```bash
gh auth refresh --hostname github.com -s read:packages,delete:packages
sh scripts/deploy-vm.sh --prune-registry -n   # 先干跑看清要删什么
sh scripts/deploy-vm.sh --prune-registry      # 真删（保留最近 2 个带 tag 版本）
```

删完用 `docker manifest inspect ghcr.io/2951461586/deepaicode2api-gw:<tag>` 抽查保留的 tag
仍可拉、被删的 tag 确实已消失。**少于 3 个带 tag 版本时脚本直接跳过**——没东西可删时
绝不动手（2026-12-04 手写版曾因多行 `keep` 列表匹配失败，把两个保留版本一起删掉）。

**方式二：本机源码构建与单机回滚（`scripts/deploy.sh`）**：

```bash
docker build -t deepaicode2api .
docker run -d --name deepaicode2api \
  -p 10087:10087 \
  -e DEEPAI_API_KEY=<api-key> \
  -e DEEPAI_MACHINE_ID=<原始机器UUID> \
  -e DEEPAI2API_ADMIN_PASSWORD=<管理密码> \
  -v $PWD/data:/data \
  -e DEEPAI2API_DATA_PATH=/data/deepaicode2api-data.json \
  deepaicode2api

sh scripts/deploy.sh v0.1.34                            # build → 不可变 tag → up → 健康检查
DEEPAI2API_IMAGE=<旧 tag> sh scripts/deploy.sh           # 回滚到指定镜像
```

- 机密统一放 `DEEPAI2API_ENV_FILE`（默认 `/etc/deepaicode2api.env`，0600），
  **不要**留在代码目录；`.env` 只放 `VERSION` / `DEEPAI2API_IMAGE` / `DEEPAI2API_ADDR` 这类部署参数；
- 容器自带 `healthcheck`（镜像内 `wget /healthz`，30s 一次）与 `mem_limit: 512m`；
  之前没有 healthcheck，进程假死时 `unless-stopped` 永远不会重启（2026-11-22 线上复盘）；

**方式三：VM（systemd）部署 + 清理，一条命令（`scripts/deploy-vm.sh`）**

线上 `liziai` 是 root + systemd + 单个二进制（不是容器），以前靠手敲
`scp → sha256 → install → restart`，两次人工上线都漏了「旧回滚副本 / 本地 dist 残留」的清理。
现在这四件事绑在一条命令里：

```bash
sh scripts/deploy-vm.sh v0.2.1            # 用 dist/ 已有产物：scp → sha256 双侧核对 → 备份旧版
                                          # → install → restart → /healthz 版本门禁（失败自动回滚）
                                          # → 只留 KEEP_ROLLBACK(1) 份回滚副本 → 清 dist → 清 GHCR
sh scripts/deploy-vm.sh v0.2.1 --build    # 先跑 scripts/release.sh 构建再部署
sh scripts/deploy-vm.sh v0.2.1 -n         # 干跑：只打印将要做什么，不碰线上
```

- 健康门禁看的是 **`/healthz` 里的 `version` 是否等于本次版本**，不是只看 200 ——
  旧进程仍在、或二进制没换成功时也会 200；
- 门禁失败会打印最近 20 行日志并自动 `install` 回滚副本，再退出 1；
- 可覆盖：`DEPLOY_HOST` / `BIN_PATH` / `SERVICE` / `HEALTH_URL` / `KEEP_ROLLBACK` / `WAIT`。
- **出口池自愈**：`scripts/pool-heal.py` 由 `deepaicode2api-poolheal.timer` 每 30 分钟跑一轮
  （线上 `/root/pool_heal.py` 是它的拷贝）——用网关自身路径判死出口，再 `rotate-exit` / 新建候选 / 挪号；
  只原子改写 `PROXY_POOL_FILE`（mtime 热重载），不重启服务。目标出口数用 `POOL_TARGET` 调，默认 3。
  两条实测口径（2026-12-13）：新建候选从 `cl` 开始试（`COUNTRIES[0]` 就是它）；候选按**出口 IP** 判重，
  但**不要用 `curl_ok` 当最终判据**——它用同一把 `/root/.sk`，撞上 `check_in_refused`（账号级节流）
  会把好出口全判死，真正的判据是网关 `admin checkin`。

> `X-DeepAI-Code-Theos: 9` 是当前客户端（0.3.58 / 0.3.59）的车道（0.3.52–0.3.57 是 8，0.3.41–0.3.50 是 7）。车道门槛由上游随时调整：
> 2026-11-18 是「只有 7」，2026-11-19 放宽成 ≤7 通过，2026-11-25 变为 7 / 8 窗口，2026-11-28 实测 7 已返回 426（仅 8 通过），
> 2026-12-04 复测放宽成 ≤8，2026-12-06 上午开放 8 / 9 过渡窗口、**15:45（0.3.58 发布后）收紧为仅 9 通过（7 / 8 / 10 均 426）**（见 `docs/recon.md` §3）。
> 判断协议是否跟进要看 `/theos` 回的 `lane_version`（控制台概览的「上游车道」）。
> `X-DeepAI-Code-Machine` 是计量模型的必需头，但只在**当日免费额度还没发下来**时硬性要求：
> 缺头回 `403 machine_required`（body 带 `check_in`）；额度已发（`refresh_at` 有值）后缺头仍 200（2026-12-04 实测）。
> 容器里通常读不到宿主机的 SMBIOS UUID，因此 `DEEPAI_MACHINE_ID` 在容器部署时**必填**。
> 填桌面端所在机器的原始 UUID 即可复用同一份每日免费额度。
>
> **容器里的「浏览器登录」要走粘贴回调**：上游把浏览器送到
> `http://127.0.0.1:<随机会话端口>/auth-callback?code=…&state=…`，而这个
> `127.0.0.1` 是**宿主机自己的回环**；网关监听在容器内（而且端口是每次登录
> 随机分配的），`-p` 也映射不到容器的 loopback。所以浏览器会停在“无法访问”
> 的页面上 —— 这是预期行为，不是网关坏了。把**地址栏里的完整 URL**粘到控制台
> 「浏览器登录 → 粘贴回调 URL」里（`POST /admin/api/login/callback`），由网关
> 完成 code → Key 兑换并入池。`code` 是一次性的，同一段 URL 只能兑换一次；
> `state` 必须与本次会话匹配（只粘 `code` 会被拒）。
>
> Linux 上也可以用 `--network host` 让容器共享宿主回环，本机回调就能直接工作；
> Docker Desktop（Windows/macOS）不具备这个语义。

---

## 九·三、部署到 Altare（Docker App）

> 2026-12-14 实测通过（Altare Go 机器上同构验证后迁 App）。适合「没有自己的 VM」时用，
> 代价是容器跑在 uid 10001、没有 systemd，tailscaled 起不来（见 changes §113）——
> 出口只能靠同容器内的 mihomo，不能用 tailnet 里的住宅出口。

平台口径：Docker App 的**数据目录在重新部署镜像时保留**（`/data`），换 tag 只替换数据目录以外的文件；
自带 `https://<name>.go.altare.global`，自有域名用 `altr domains add`。资源从团队池扣
（免费池 6 GB 内存 / 150% CPU / 10 GB 盘 / 4 个 slot）。

```bash
# 1) 镜像：tag 推送即由 image.yml 构建（amd64 + arm64 → GHCR，包名 deepaicode2api-gw，public）
git tag v0.3.2 && git push origin v0.3.2

# 2) 建 app（数据目录 = 镜像的 VOLUME /data）
altr docker create deepaicode2api ghcr.io/2951461586/deepaicode2api-gw:v0.3.2 \
  --port 10087 --memory 1024 --cpu 50 --disk 3072 --location nl-ams

# 3) 变量（值不要写进 shell 历史，用 --env-file）
altr docker env set deepaicode2api DEEPAI2API_ADMIN_PASSWORD=… DEEPAI2API_MASTER_KEY=… \
  DEEPAI_MACHINE_ID=… PROXY_POOL_FILE=/data/pool.txt

# 4) 状态文件 / 出口配置 / 池文件都放 /data（持久、不进镜像）
#    /data/deepaicode2api-data.json   （可从现有部署整份拷贝，密文需同一把 MASTER_KEY）
#    /data/mihomo/config.yaml        （存在才会启动 mihomo，见 scripts/docker-entrypoint.sh）
#    /data/pool.txt                  （http://127.0.0.1:1796x，一行一条）

# 5) 换版本：只换 tag，/data 不动
altr docker set deepaicode2api --tag v0.3.3
altr docker info deepaicode2api          # digest / 最近部署
```

- 镜像里带 mihomo（`MIHOMO_VERSION` 可覆盖），入口脚本在 `/data/mihomo/config.yaml` 存在时
  用循环拉起它（崩了 5 秒后自愈）；没传配置时整段跳过，行为与旧镜像一致。
- 端口只支持 TCP，网关是纯 HTTP，正好够用。
- 排查：`altr logs deepaicode2api --since 1h`（应用日志）、`/data/mihomo.log`（出口代理）。
- **验证前置**：先用 Altare Go 机器跑同一份二进制 + 同一份 mihomo 配置，确认上游不因
  Altare 入口主机判 VPN —— 2026-12-14 实测 17 次请求全 200，出口 IP 与 liziai 完全一致。

---

## 九·五、版本与发布

版本号在构建时通过 `-ldflags -X main.version=...` 注入，缺省为 `dev`：

```bash
make build                       # Makefile 自动取 git describe 作为版本
go build -ldflags "-X main.version=v0.1.2" -o bin/deepaicode2api .
./bin/deepaicode2api -version    # 打印版本后退出
```

- **控制台**顶部显示该版本号；点它打开 releases 页。
- **更新检查**：控制台启动时请求 `/admin/api/version`，服务端代查
  `api.github.com/repos/<owner>/<repo>/releases/latest` 并缓存 6 小时。
  离线、被墙或仓库不可达时只返回当前版本（`error` 字段说明原因），
  不会影响控制台使用，也不会在界面上弹错误。
- **开发构建**（`version=dev`）不做更新比对：否则永远提示「有新版本」。
- **Docker 构建**默认 `VERSION=docker`（解析不出 semver，因此不比对、也不提示升级）。
  想要控制台显示真实版本并在有新版时高亮：

  ```bash
  VERSION=$(git describe --tags) docker compose up -d --build
  # 等价：make docker（自动带上 git describe 的版本）
  ```
- 发版流程：`git tag v0.1.5 && git push origin v0.1.5`，再用
  `sh scripts/release.sh v0.1.5 --publish` 交叉编译各平台二进制并创建 GitHub Release
  （脚本构建前会清掉 `dist/` 里上一版的 `deepaicode2api_*` 产物：`gh release upload`
  传的是 `dist/*`，残留的旧二进制会被一起传上去）。
- **命名规则（硬约束）**：tag 与 Release 标题**一律 `vX.X.X`（三段数字）**，
  **不接任何描述后缀**（不要「v0.1.23 — 修复……」，不要日期、不要中文）。
  描述写进 release notes（`dist/release-notes-<ver>.md`）与 `docs/changes.md`。
  `release.sh` 会校验格式（不合规直接退出），并在 Release 已存在时把标题改回版本号
  本身；控制台的更新比对只看 `tag_name`，与标题无关。

