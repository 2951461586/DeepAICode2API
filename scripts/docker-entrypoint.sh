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

# Altare 的 files API 根目录与容器的持久数据卷不一定同一处（dataPath=/data），
# 先打印一眼；SEED_DEBUG=1 时把两边目录都摊出来，用于定位。
if [ "${SEED_DEBUG:-0}" = "1" ]; then
	for d in /data /app /home/app /root; do
		echo "[seed] $d: $(ls -A "$d" 2>/dev/null | tr '\n' ' ')"
	done
fi

# 种子文件：app home 里的 deepaicode2api-data.json / pool.txt / mihomo/config.yaml
# 在 /data 缺状态文件时补进去（SEED_FROM_HOME=1 则无条件覆盖一次）。
for src in /app /home/app /root; do
	[ -f "$src/deepaicode2api-data.json" ] || continue
	if [ "${SEED_FROM_HOME:-0}" = "1" ] || [ ! -f /data/deepaicode2api-data.json ]; then
		cp -a "$src"/. /data/ 2>/dev/null || true
		echo "[seed] copied $src -> /data"
	fi
	break
done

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
