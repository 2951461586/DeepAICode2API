#!/bin/sh
# 上游漂移检查：客户端版本 + 模型目录。
#
# 这两件事以前是「发版前人工例行扫描」——126 条 changes 里十几次都是同一个动作，
# 每次要下载安装包、解 asar、对比 /v1/models、手抄表格。这里只固化成本最低的两项
# 自动判据（协议面逐字节复核仍需要人工，见 docs/recon.md）。
#
# 用法：
#   sh scripts/drift-check.sh                  # 只查客户端版本（公开数据）
#   GATEWAY_KEY=sk-... sh scripts/drift-check.sh   # 再加模型目录（走你自己的网关）
#   GATEWAY_URL=http://127.0.0.1:10087 GATEWAY_KEY=... sh scripts/drift-check.sh
#
# 退出码：0 = 无结构性漂移（客户端版本一致，计费摆动只报告）；
#         1 = 客户端版本落后 / 目录结构性漂移（增删 / ctx / max）。
# CI 每周跑一次（.github/workflows/drift.yml），发布前也应手动跑一次。
# 计费摆动不算失败（想要严格比对就自己跑 models-diff.py --strict-billing）。
set -eu

cd "$(dirname "$0")/.."
fail=0
tmp=$(mktemp)
trap 'rm -f "$tmp"' EXIT

# 1) 客户端版本：官方 latest.yml vs internal/model/types.go 的 AppVersion。
latest=$(curl -fsS -m 30 https://downloads.deepai.org/deepai-code/releases/latest.yml \
	| sed -n 's/^version: *//p' | head -1)
compiled=$(sed -n 's/.*AppVersion *= *"\([^"]*\)".*/\1/p' internal/model/types.go | head -1)
if [ -z "$latest" ] || [ -z "$compiled" ]; then
	echo "无法判定客户端版本（latest='$latest' compiled='$compiled'）：检查网络或源码行" >&2
	fail=1
elif [ "$latest" != "$compiled" ]; then
	echo "客户端版本漂移：上游 latest=$latest，网关 AppVersion=$compiled"
	echo "  → 需要同步：先看发布说明是否涉及协议面，再改 internal/model/types.go 与 docs"
	fail=1
else
	echo "客户端版本一致：$compiled"
fi

# 2) 模型目录：网关 /v1/models vs docs/models.md 表格。
if [ -z "${GATEWAY_KEY:-}" ]; then
	echo "模型目录：跳过（未设置 GATEWAY_KEY；它必须是网关签发的密钥，不是上游 Api-Key）"
else
	url="${GATEWAY_URL:-https://deepaicode2api.go.altare.global}"
	if ! curl -fsS -m 30 -H "Authorization: Bearer $GATEWAY_KEY" "$url/v1/models" -o "$tmp"; then
		echo "模型目录：拉取失败（$url）" >&2
		fail=1
	else
		python3 scripts/models-diff.py "$tmp" docs/models.md || fail=1
	fi
fi

exit "$fail"
