#!/bin/sh
# 把某个 release 的 linux 二进制部署到 VM（默认 liziai，systemd）并清理旧回滚点。
#
# 为什么需要它：这台生产是「root + systemd + 单个二进制」，既不走 docker compose
# 也不走工作站换镜像，上线一直是手敲 scp / install / restart。两次人工上线都漏了
# 同一件事——旧回滚副本与本地 dist 残留没人清。把「部署 + 清理」写死成一条命令，
# 清理就不再依赖记性。
#
# 用法（在仓库根目录）：
#   sh scripts/deploy-vm.sh v0.2.1            # 用 dist/ 里已有的产物
#   sh scripts/deploy-vm.sh v0.2.1 --build    # 先跑 scripts/release.sh 构建
#   sh scripts/deploy-vm.sh v0.2.1 -n         # 只打印将要做什么（不碰线上）
#   sh scripts/deploy-vm.sh --prune-registry  # 只清 GHCR 旧镜像（保留当前 + 上一版）
#
# 会覆盖的环境变量：
#   DEPLOY_HOST        ssh 别名（默认 liziai）
#   DEPLOY_SSH_OPTS    ssh/scp 额外参数（默认 -o ProxyCommand=none，见下）
#   BIN_PATH           线上二进制路径（默认 /usr/local/bin/deepaicode2api）
#   SERVICE            systemd 服务名（默认 deepaicode2api）
#   HEALTH_URL         健康检查地址（默认 http://127.0.0.1:10087/healthz）
#   KEEP_ROLLBACK      保留几个回滚副本（默认 1）
#   WAIT               健康检查最长等待秒数（默认 30）
set -eu

cd "$(dirname "$0")/.."

HOST=${DEPLOY_HOST:-liziai}
# 默认绕开 ~/.ssh/config 里的 ProxyCommand：本机 tailscaled 在跑时可直连 tailnet，
# 而那份 config 里的 socks5 代理（127.0.0.1:1055）不一定起着。
SSH_OPTS=${DEPLOY_SSH_OPTS:--o ProxyCommand=none}
BIN=${BIN_PATH:-/usr/local/bin/deepaicode2api}
SVC=${SERVICE:-deepaicode2api}
HEALTH=${HEALTH_URL:-http://127.0.0.1:10087/healthz}
KEEP=${KEEP_ROLLBACK:-1}
WAIT=${WAIT:-30}

dry=0
build=0
prune_registry_only=0
ver=""
for a in "$@"; do
	case "$a" in
	-n | --dry-run) dry=1 ;;
	--build) build=1 ;;
	--prune-registry) prune_registry_only=1 ;;
	v[0-9]*.[0-9]*.[0-9]*) ver="$a" ;;
	*)
		echo "未知参数：$a" >&2
		exit 2
		;;
	esac
done

say() { if [ "$dry" -eq 1 ]; then echo "  [dry] $*"; else echo "  $*"; fi; }
run() { if [ "$dry" -eq 1 ]; then echo "  [dry] $*"; else "$@"; fi; }
remote() { if [ "$dry" -eq 1 ]; then echo "  [dry] ssh $HOST $*"; else ssh $SSH_OPTS "$HOST" "$@"; fi; }

# --- GHCR 旧镜像清理：留「当前版 + 上一版」，更早的连平台清单一起删 ---
# 每个 release 生成 5 个版本（1 个带 tag 的 multi-arch index + 4 个平台清单）。
# 必须先删带 tag 的 index、再删时间戳更早的无标签清单，反过来会把 index 弄坏。
prune_registry() {
	pkg=user/packages/container/deepaicode2api-gw/versions
	tags=$(gh api "$pkg?per_page=100" --jq '.[] | select((.metadata.container.tags|length)>0) | "\(.id) \(.updated_at) \(.metadata.container.tags|join("|"))"' | sort -k2)
	# 保留列表必须是**单行空格分隔**：多行 $keep 与 " $id " 的 case 匹配永远失败，
	# 2026-12-04 就是这样把两个保留版本也删了。
	keep=$(printf '%s\n' "$tags" | tail -n 2 | cut -d' ' -f1 | tr '\n' ' ')
	keep_trim=$(printf '%s' "$keep" | tr -d '[:space:]')
	count=$(printf '%s\n' "$tags" | grep -c . || true)
	echo "== GHCR 带标签版本 $count 个；保留：${keep:-（无）}"
	# 少于 3 个就没有可删的；keep 为空说明 API 异常，一律不删。
	if [ "${count:-0}" -lt 3 ] || [ -z "$keep_trim" ]; then
		echo "  无需清理"
		return 0
	fi
	# 截断时间戳取「最新待删带 tag 版本」，而不是「最老保留版」：
	# buildx 先推 4 个平台子清单再推 multi-arch index（早 1–3 秒），
	# 用最老保留版做 < 截断会把该保留版自己的子清单一起删掉。
	cut=$(printf '%s\n' "$tags" | head -n $((count - 2)) | tail -n 1 | cut -d' ' -f2)
	if [ -z "$cut" ]; then
		echo "  截断时间戳为空，跳过无标签清理" >&2
		return 1
	fi
	printf '%s\n' "$tags" | while read -r id _ names; do
		[ -n "${id:-}" ] || continue
		disp=$(printf '%s' "$names" | tr '|' ',')
		case " $keep " in
		*" $id "*) echo "  保留 $disp" ; continue ;;
		esac
		say "删除 $disp ($id)"
		[ "$dry" -eq 1 ] || gh api -X DELETE "$pkg/$id" --silent
	done
	# 无标签清单：只删时间戳 <= 「最新待删带 tag 版本」的，不动保留版的平台子清单。
	gh api "$pkg?per_page=100" --jq ".[] | select((.metadata.container.tags|length)==0 and .updated_at <= \"$cut\") | .id" |
		while read -r id; do
			[ -n "$id" ] || continue
			say "删除无标签清单 $id"
			[ "$dry" -eq 1 ] || gh api -X DELETE "$pkg/$id" --silent
		done
	echo "== GHCR 现状："
	gh api "$pkg?per_page=100" --jq '.[] | select((.metadata.container.tags|length)>0) | .metadata.container.tags|join(",")' | sed 's/^/  /'
}

if [ "$prune_registry_only" -eq 1 ]; then
	prune_registry
	exit 0
fi

[ -n "$ver" ] || {
	echo "用法：sh scripts/deploy-vm.sh vX.Y.Z [--build] [-n] | --prune-registry" >&2
	exit 2
}

if [ "$build" -eq 1 ]; then
	say "构建 $ver（scripts/release.sh，未加 --publish）"
	[ "$dry" -eq 1 ] || sh scripts/release.sh "$ver"
fi

ART="dist/deepaicode2api_${ver}_linux_amd64"
[ -f "$ART" ] || {
	echo "缺少 ${ART}：先 sh scripts/release.sh $ver" >&2
	exit 1
}

LOCAL_SHA=$(sha256sum "$ART" 2>/dev/null | cut -d' ' -f1 || shasum -a 256 "$ART" | cut -d' ' -f1)
echo "== 部署 $ver → $HOST:$BIN（sha256 ${LOCAL_SHA%%??????????????????????????????????????????????}…）"

REMOTE_TMP="/tmp/deepaicode2api-$ver"
if [ "$dry" -eq 0 ]; then
	scp $SSH_OPTS "$ART" "$HOST:$REMOTE_TMP" >/dev/null
fi
say "scp $ART → $HOST:$REMOTE_TMP"

# 1) 核对传输完整性：两个 sha256 不一致说明包坏了，此时绝不能动线上二进制。
if [ "$dry" -eq 0 ]; then
	REMOTE_SHA=$(ssh $SSH_OPTS "$HOST" "sha256sum $REMOTE_TMP | cut -d' ' -f1")
	[ "$REMOTE_SHA" = "$LOCAL_SHA" ] || {
		echo "!! sha256 不一致（本地 $LOCAL_SHA / 远端 $REMOTE_SHA），中止" >&2
		exit 1
	}
fi
say "sha256 双侧一致"

# 2) 记录当前版本并留一个回滚副本（命名带版本号，便于按保留数清理）。
if [ "$dry" -eq 1 ]; then
	CUR_VER="v?(dry)"
else
	CUR_VER=$(ssh $SSH_OPTS "$HOST" "$BIN -version 2>/dev/null | awk '{print \$2}'" || true)
fi
say "当前线上版本：${CUR_VER:-未知}"
if [ "$dry" -eq 0 ] && [ -n "${CUR_VER:-}" ] && [ "$CUR_VER" != "$ver" ]; then
	ssh $SSH_OPTS "$HOST" "cp -f $BIN $BIN.rollback-$CUR_VER"
	say "备份 $BIN → $BIN.rollback-$CUR_VER"
fi

# 3) 装新二进制并重启。
run remote "install -m 0755 $REMOTE_TMP $BIN && rm -f $REMOTE_TMP"
run remote "systemctl restart $SVC"

# 4) 健康门禁：/healthz 必须回 200 且 version 就是本次版本。
# 只看 200 不够——旧进程还在、或者二进制没换成功时也会 200。
health_ok=0
i=0
while [ "$i" -lt "$WAIT" ]; do
	if [ "$dry" -eq 1 ]; then health_ok=1; break; fi
	body=$(ssh $SSH_OPTS "$HOST" "curl -sS -m 5 $HEALTH" 2>/dev/null || true)
	case "$body" in
	*"\"version\":\"$ver\""*) health_ok=1; break ;;
	esac
	i=$((i + 3))
	sleep 3
done

if [ "$health_ok" -ne 1 ]; then
	echo "!! 健康检查未通过（${WAIT}s）：/healthz 里没有 $ver" >&2
	ssh $SSH_OPTS "$HOST" "journalctl -u $SVC -n 20 --no-pager -o cat" >&2 || true
	if [ -n "${CUR_VER:-}" ] && [ "$CUR_VER" != "$ver" ]; then
		echo "!! 自动回滚到 $CUR_VER" >&2
		ssh $SSH_OPTS "$HOST" "install -m 0755 $BIN.rollback-$CUR_VER $BIN && systemctl restart $SVC" || true
	fi
	exit 1
fi
say "健康检查通过：$ver"

# 5) 保留最近 KEEP 个回滚副本，其余删除（线上备份的唯一清理点）。
say "保留最近 $KEEP 个回滚副本，清理更早的"
if [ "$dry" -eq 1 ]; then
	echo "  [dry] ssh $HOST 'ls -1t $BIN.rollback-* | tail -n +$((KEEP + 1)) | xargs -r rm -f'"
else
	ssh $SSH_OPTS "$HOST" "ls -1t $BIN.rollback-* 2>/dev/null | tail -n +$((KEEP + 1)) | xargs -r rm -f; ls -la $BIN*"
fi

# 6) 本地 dist 只留本次版本的产物与最近两份 release notes。
say "清理 dist/ 里其它版本的产物"
if [ "$dry" -eq 1 ]; then
	echo "  [dry] rm -f dist/deepaicode2api_<旧版本>_* ; ls dist/release-notes-v*.md | sort -V | head -n -2 | xargs -r rm -f"
else
	for f in dist/deepaicode2api_*; do
		case "$f" in *"$ver"*) continue ;; esac
		rm -f "$f"
	done
	ls dist/release-notes-v*.md 2>/dev/null | sort -V | head -n -2 | xargs -r rm -f
	ls -la dist/
fi

echo
echo "== 完成：$HOST 上是 $ver；回滚：install -m 0755 $BIN.rollback-<上一版> $BIN && systemctl restart $SVC"
[ "$dry" -eq 1 ] || prune_registry
