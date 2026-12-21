#!/bin/sh
# 部署到 Altare Docker App（现行生产，2026-12-14 起）。
#
# 流程：换镜像 tag → 等 app 变 live → /healthz 版本门禁（version + 基本状态）。
# 镜像由 .github/workflows/image.yml 在 tag 推送时构建，所以先把 tag 推到 GitHub。
#
# 用法：
#   sh scripts/deploy-altare.sh v0.3.8                 # 换 tag 并门禁
#   sh scripts/deploy-altare.sh v0.3.8 deepaicode2api https://deepaicode2api.go.altare.global
#
# 回滚：把上一个能用的 tag 再跑一遍（/data 不动，状态、账号、出口配置都在里面）。
# 前置：altr 已登录（altr whoami），GHCR 上该 tag 已构建完成。
set -eu

# Altare 控制面偶发 EOF（12-21 实测）：改 tag / 查 digest / redeploy 这些关键调用重试 3 次，
# 否则一次抖动会让部署假失败，或跳过 redeploy 后白等 5 分钟版本门禁。
altr_retry() {
	n=0
	while :; do
		if out=$(altr "$@" 2>&1); then
			printf '%s\n' "$out"
			return 0
		fi
		# 上一次指令已经触发部署时，重试会回 already deploying：当作成功，由后面的门禁等待
		case "$out" in
		*"already deploying"*)
			printf '%s\n' "$out"
			return 0
			;;
		esac
		n=$((n + 1))
		if [ "$n" -ge 3 ]; then
			printf '%s\n' "$out" >&2
			return 1
		fi
		sleep 2
	done
}

VER=${1:-}
if [ -z "$VER" ]; then
	echo "用法: sh scripts/deploy-altare.sh vX.Y.Z [app] [url]" >&2
	exit 1
fi
case "$VER" in
v[0-9]*.[0-9]*.[0-9]*) ;;
*)
	echo "版本号必须是 vX.Y.Z，实际：$VER" >&2
	exit 1
	;;
esac

APP=${2:-deepaicode2api}
URL=${3:-https://deepaicode2api.go.altare.global}
IMG="ghcr.io/2951461586/deepaicode2api-gw:$VER"

echo "应用：$APP  镜像：$IMG  地址：$URL"

# 1) 先确认镜像已经在 GHCR 上（tag 没推 / CI 还没跑完就换 tag 会拉到旧镜像或失败）
if command -v gh >/dev/null 2>&1; then
	digest=$(gh api "user/packages/container/deepaicode2api-gw/versions?per_page=30" \
		--jq ".[] | select(.metadata.container.tags | index(\"$VER\")) | .name" 2>/dev/null | head -1)
	if [ -z "$digest" ]; then
		echo "GHCR 上找不到 $VER：先 git push origin $VER 并等 image.yml 成功" >&2
		exit 1
	fi
	echo "镜像 digest：$digest"
fi

# 2) 换 tag（新 tag 会重新部署；/data 保留）
if ! set_out=$(altr_retry docker set "$APP" --tag "$VER"); then
	echo "altr docker set 失败（已重试 3 次）" >&2
	exit 1
fi
printf '%s\n' "$set_out" | sed 's/^/  /'

# 2b) 同名 tag 可能只改配置不拉镜像（2026-12-19 实测：tag 已是目标版本、digest 还是旧镜像，
#     平台不再部署 → 版本门禁白等 5 分钟）：digest 落后就显式 redeploy 一次。
info_json=$(altr_retry docker info "$APP" --json || true)
if printf '%s' "$info_json" | tr -d ' \n' | grep -q '"updateAvailable":true'; then
	echo "  tag 已指向 $VER 但运行镜像落后，执行 redeploy"
	if ! redeploy_out=$(altr_retry docker redeploy "$APP"); then
		echo "altr docker redeploy 失败（已重试 3 次）" >&2
		exit 1
	fi
	printf '%s\n' "$redeploy_out" | sed 's/^/  /'
fi

# 3) 等 live + /healthz 版本门禁（最多 5 分钟）
i=0
ver_ok=0
while [ "$i" -lt 60 ]; do
	status=$(altr docker info "$APP" 2>/dev/null | sed -n '1p' | awk '{print $2}')
	body=$(curl -fsS -m 15 "$URL/healthz" 2>/dev/null || true)
	got=$(printf '%s' "$body" | sed -n 's/.*"version":"\([^"]*\)".*/\1/p')
	if [ "$status" = "live" ] && [ "$got" = "$VER" ]; then
		ver_ok=1
		break
	fi
	i=$((i + 1))
	sleep 5
done

if [ "$ver_ok" != "1" ]; then
	echo "版本门禁未通过：status=${status:-?} healthz.version=${got:-?}（期望 $VER）" >&2
	echo "看日志：altr logs $APP --since 10m" >&2
	exit 1
fi

printf '%s' "$body" | sed -n 's/.*"canary_ok":\([a-z]*\).*/canary_ok=\1/p' | sed 's/^/  /'
echo "部署完成：$VER（回滚就用上一个 tag 再跑一遍本脚本）"
