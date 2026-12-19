#!/bin/sh
# 容器入口：可选地把本容器接入 tailnet，然后把网关降权到 app(10001) 启动。
#
# 为什么需要 tailnet：号池的住宅出口放在另一台机器的 mihomo 上，那些端口只在
# tailnet 内可达（公网入站被云厂商挡住，CF 隧道又不允许 CONNECT，见
# docs/changes/entries-091-114.md §112/§113）。
#
# ⚠ 已知限制：Linux 的 tailscaled 只允许 root（或事先设好的 operator）执行
# `tailscale up`。Altare 的 docker app 把容器固定跑在 uid 10001，所以本机
# 目前会走到 "Access denied: checkprefs access denied" 分支 —— 网关照常启动，
# 只是没有 tailnet。平台允许 root（或给镜像预置 operator 的 state）时自动生效。
#
# 没设 TS_AUTHKEY 时行为与旧版完全一致。
set -e

echo "[entrypoint] uid=$(id -u) user=$(id -un) home=${HOME:-?}"

# 平台的文件 API 与容器的持久卷 /data 不是同一块存储（实测：files put 写的文件在容器里看不见，
# files ls 也看不到容器自己写的状态文件），所以首启的状态与出口配置用环境变量播种：
#   DEEPAI2API_SEED_STATE_B64  gzip+base64 的状态文件（仅 /data 缺状态文件时写入）
#   MIHOMO_CONFIG_B64          gzip+base64 的 mihomo config（仅 /data/mihomo 缺配置时写入）
# 两者都只做一次（成功后落 .seed-*-done 标记）；之后状态就活在 /data 里，不再覆盖。
# 用标记而不是「文件不存在才写」：首次启动往往已经由空库写过一份状态，
# 那时播种会被跳过，反而要人工删文件。
if [ ! -f /data/.seed-state-done ] && [ -n "${DEEPAI2API_SEED_STATE_B64:-}" ]; then
	printf '%s' "$DEEPAI2API_SEED_STATE_B64" | base64 -d | gunzip > /data/deepaicode2api-data.json \
		&& touch /data/.seed-state-done \
		&& echo "[seed] state written from DEEPAI2API_SEED_STATE_B64"
fi
if [ ! -f /data/.seed-mihomo-done ] && [ -n "${MIHOMO_CONFIG_B64:-}" ]; then
	mkdir -p /data/mihomo
	printf '%s' "$MIHOMO_CONFIG_B64" | base64 -d | gunzip > /data/mihomo/config.yaml \
		&& touch /data/.seed-mihomo-done \
		&& echo "[seed] mihomo config written from MIHOMO_CONFIG_B64"
fi

# 代理池文件（PROXY_POOL_FILE）热重载：平台变量里只有 PROXY_POOL 时，首次启动把它
# 播种成池文件；之后自愈循环只改文件，不重启。网关启动前会 unset PROXY_POOL，
# 否则网关的 LoadProxyPool 会优先读环境变量而忽略文件（见文件末尾）。
if [ -n "${PROXY_POOL_FILE:-}" ]; then
	if [ ! -s "$PROXY_POOL_FILE" ] && [ -n "${PROXY_POOL:-}" ]; then
		mkdir -p "$(dirname "$PROXY_POOL_FILE")" 2>/dev/null || true
		printf '%s\n' "$PROXY_POOL" | tr ',;' '\n\n' \
			| sed 's/^[[:space:]]*//; s/[[:space:]]*$//' | sed '/^$/d' > "$PROXY_POOL_FILE.tmp"
		chmod 600 "$PROXY_POOL_FILE.tmp"
		chown 10001:10001 "$PROXY_POOL_FILE.tmp" 2>/dev/null || true
		mv "$PROXY_POOL_FILE.tmp" "$PROXY_POOL_FILE"
		echo "[pool] seeded $PROXY_POOL_FILE from PROXY_POOL"
	fi
fi

# 住宅出口：/data/mihomo/config.yaml 存在就拉一份 mihomo，池文件里的
# http://127.0.0.1:1796x 才有落地。没传配置时整段跳过，行为与旧镜像一致。
# 用循环兜住崩溃：mihomo 死了网关照旧能跑，但会退回直连被上游判 VPN，
# 与其等症状出现，不如 5 秒后自己拉起来。
if [ -f /data/mihomo/config.yaml ]; then
	mkdir -p /data/mihomo
	(
		while :; do
			mihomo -d /data/mihomo -f /data/mihomo/config.yaml >>/data/mihomo.log 2>&1 || true
			echo "[mihomo] exited, restarting in 5s" >>/data/mihomo.log
			sleep 5
		done
	) &
	echo "[mihomo] started (config=/data/mihomo/config.yaml)"
	# 等 PROXY_POOL 里每个 127.0.0.1:PORT 真的在听（首次要下订阅，实测 6–45s）。
	# 不等的话网关首轮出口预检会失败、退直连，被上游判 VPN 后把号标成 error
	# （2026-12-14 实测 11/12 个号被标）。用 /proc/net/tcp 而不是 nc -z：
	# Alpine 的 busybox 不一定带 -z。
	pool_text="${PROXY_POOL:-}"
	if [ -n "${PROXY_POOL_FILE:-}" ] && [ -r "$PROXY_POOL_FILE" ]; then
		pool_text="$pool_text
$(cat "$PROXY_POOL_FILE")"
	fi
	for p in $(printf '%s' "$pool_text" | tr ',; ' '\n\n\n' |
		sed -n 's#.*127\.0\.0\.1:\([0-9]*\).*#\1#p'); do
		hex=$(printf '%04X' "$p")
		i=0
		while [ "$i" -lt 60 ]; do
			grep -q ":$hex 00000000:0000 0A" /proc/net/tcp 2>/dev/null && break
			i=$((i + 1))
			sleep 1
		done
		echo "[mihomo] port $p ready after ${i}s"
	done
	# 等完再把 mihomo 自己的日志摊到 stdout：平台的 files API 读不到 /data，
	# 出口不生效时只能靠这几行判断是订阅没下来还是节点被拒。
	tail -n 20 /data/mihomo.log 2>/dev/null | sed 's/^/[mihomo] /' || true
fi

# 出口池自愈：容器没有 systemd，用入口脚本后台循环代替旧 VM 的 timer。
# 只在配置了 PROXY_POOL_FILE 与 UR_API_KEY 时启用；网关仍由末尾 exec 启动。
if [ -n "${PROXY_POOL_FILE:-}" ]; then
	export POOL_HEAL_POOLFILE="$PROXY_POOL_FILE"
	export POOL_HEAL_LOCK="${POOL_HEAL_LOCK:-/data/.pool_heal.lock}"
	export POOL_HEAL_TOPUP_MARK="${POOL_HEAL_TOPUP_MARK:-/data/.pool_topup_fail}"
	if [ -s "$PROXY_POOL_FILE" ] && [ -n "${UR_API_KEY:-}" ]; then
		(
			sleep "${POOL_HEAL_INITIAL_DELAY:-120}"
			while :; do
				su-exec app:app python3 /usr/local/bin/pool-heal.py 2>&1 | sed 's/^/[pool-heal] /' || true
				sleep "${POOL_HEAL_INTERVAL:-1800}"
			done
		) &
		echo "[pool-heal] started (file=$PROXY_POOL_FILE interval=${POOL_HEAL_INTERVAL:-1800}s)"
	elif [ -z "${UR_API_KEY:-}" ]; then
		echo "[pool-heal] skipped: UR_API_KEY not set"
	else
		echo "[pool-heal] skipped: pool file missing/empty: $PROXY_POOL_FILE"
	fi
	# 网关 LoadProxyPool 优先读 PROXY_POOL：unset 后才会读 PROXY_POOL_FILE 并从文件热重载。
	unset PROXY_POOL DEEPAI_REGISTER_PROXY_POOL
fi

if [ -n "${TS_AUTHKEY:-}" ]; then
	TS_SOCK=/tmp/tailscaled.sock
	TS_STATE_DIR=/data/tailscale
	mkdir -p "$TS_STATE_DIR"

	# userspace 模式不需要 NET_ADMIN / /dev/net/tun；socks5-server 只是顺带的调试入口。
	tailscaled \
		--tun=userspace-networking \
		--socks5-server=127.0.0.1:1055 \
		--state="$TS_STATE_DIR/tailscaled.state" \
		--socket="$TS_SOCK" \
		--port="${TS_PORT:-41641}" &
	TS_PID=$!

	# 等 daemon 的 unix socket 就绪（最多 30s）。
	i=0
	while [ "$i" -lt 30 ]; do
		[ -S "$TS_SOCK" ] && break
		i=$((i + 1))
		sleep 1
	done

	# 非 root 时这一步也会被拒：失败不致命，下面 up 会再说一次原因。
	tailscale --socket="$TS_SOCK" set --operator="$(id -un)" 2>&1 | sed 's/^/[tailscale] /' || true

	# 注意：不能用 `up ... | sed` 判断成败 —— POSIX sh 没有 pipefail，管道退出码是 sed 的 0。
	TS_UP_FAIL=0
	TS_UP_OUT=$(tailscale --socket="$TS_SOCK" up \
		--authkey="$TS_AUTHKEY" \
		--hostname="${TS_HOSTNAME:-deepaicode2api}" \
		--accept-dns=false \
		--accept-routes=false 2>&1) || TS_UP_FAIL=1
	printf '%s\n' "$TS_UP_OUT" | sed 's/^/[tailscale] /'

	if [ "$TS_UP_FAIL" = "1" ]; then
		# 拿不到网就别再等：启动时间不能被它拖成分钟级。
		echo "[tailscale] up failed; continuing without tailnet"
		exec su-exec app:app deepaicode2api "$@"
	fi

	i=0
	TS_IP=""
	while [ "$i" -lt 20 ]; do
		TS_IP=$(tailscale --socket="$TS_SOCK" ip -4 2>/dev/null | head -1)
		[ -n "$TS_IP" ] && break
		i=$((i + 1))
		sleep 1
	done
	echo "[tailscale] tailnet ip: ${TS_IP:-<none>} (daemon pid $TS_PID)"
fi

exec su-exec app:app deepaicode2api "$@"
