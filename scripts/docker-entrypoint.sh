#!/bin/sh
# 容器入口：可选地把本容器接入 tailnet，然后启动网关。
#
# 为什么要进 tailnet：号池的住宅出口放在另一台机器的 mihomo 上，那些端口只在
# tailnet 内可达（公网入站被云厂商挡掉，CF 隧道又不允许 CONNECT —— 见
# docs/changes.md §112/§113）。userspace 模式不需要 NET_ADMIN / /dev/net/tun，
# 普通用户即可运行，所以 alpine 里的 uid 10001 也能用。
#
# 没有 TS_AUTHKEY 时行为与以前完全一致（直接 exec 网关），不影响现有部署。
set -e

# 平台给的运行身份（tailscale 要求在 root 下才能设 operator，先把它打出来）。
echo "[entrypoint] uid=$(id -u) user=$(id -un) home=${HOME:-?}"

# 镜像里的 tailscaled 是官方静态包（1.106，Alpine 自带的 1.66 没有 --operator）。
# --operator 把网关用户授权为 daemon 的操作者，否则非 root 的 `tailscale up`
# 会被 "Use 'sudo tailscale ...' or --operator" 拒绝。
if [ -n "${TS_AUTHKEY:-}" ]; then
	TS_SOCK=/tmp/tailscaled.sock
	TS_STATE_DIR=/data/tailscale
	mkdir -p "$TS_STATE_DIR"

	# socks5-server 只是顺带的调试入口；网关走的是 tailnet 直连对端 IP。
	tailscaled \
		--tun=userspace-networking \
		--socks5-server=127.0.0.1:1055 \
		--state="$TS_STATE_DIR/tailscaled.state" \
		--socket="$TS_SOCK" \
		--port="${TS_PORT:-41641}" &
	TS_PID=$!

	# --operator 必须给：容器以非 root 运行，没有它 `tailscale up` 会以
	# "Use 'sudo tailscale ...' or --operator" 拒绝执行（v0.1.37 踩过）。
	#
	# 等 daemon 的 unix socket 就绪（最多 30s）。
	i=0
	while [ "$i" -lt 30 ]; do
		[ -S "$TS_SOCK" ] && break
		i=$((i + 1))
		sleep 1
	done

	# 1.106 的 tailscaled 没有 --operator（1.66 也没有，试过两次），改由 CLI 设定：
	# 这一步失败不致命，下面 up 失败会把原因打出来，网关照常启动。
	tailscale --socket="$TS_SOCK" set --operator="$(id -un)" 2>&1 | sed 's/^/[tailscale] /' || true

	# 首次用 authkey 登录；已登录时这条只是空操作（状态存在 /data 卷里）。
	if ! tailscale --socket="$TS_SOCK" up \
		--authkey="$TS_AUTHKEY" \
		--hostname="${TS_HOSTNAME:-deepaicode2api}" \
		--accept-dns=false \
		--accept-routes=false 2>&1 | sed 's/^/[tailscale] /'; then
		# 平台若把容器锁成非 root，Linux 的 tailscaled 只允许 root 改 prefs，
		# 这里拿不到网就不要再等：启动时间不能被它拖成分钟级。
		echo "[tailscale] up failed; continuing without tailnet"
		exec deepaicode2api "$@"
	fi

	i=0
	TS_IP=""
	while [ "$i" -lt 30 ]; do
		TS_IP=$(tailscale --socket="$TS_SOCK" ip -4 2>/dev/null | head -1)
		[ -n "$TS_IP" ] && break
		i=$((i + 1))
		sleep 1
	done
	echo "[tailscale] tailnet ip: ${TS_IP:-<none>} (daemon pid $TS_PID)"
fi

exec su-exec app:app deepaicode2api "$@"
