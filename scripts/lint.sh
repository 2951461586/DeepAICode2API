#!/bin/sh
# 与 CI 一致的检查：格式 + vet + 架构边界 + 前端语法与冒烟 +（可选）测试。
# 传 --no-test 时只跑静态检查与前端冒烟（供 CI 复用，测试单独跑 -race）。
set -eu

cd "$(dirname "$0")/.."

run_tests=1
if [ "${1:-}" = "--no-test" ]; then
	run_tests=0
fi

files=$(gofmt -l . || true)
if [ -n "$files" ]; then
	echo "以下文件未格式化："
	echo "$files"
	echo "运行 make fmt 修复。"
	exit 1
fi

go vet ./...

# 架构边界门禁（docs/server-split-plan.md §五）：
# 非 internal/server 包禁止反向依赖 internal/server。
bad_deps=$(go list -f '{{.ImportPath}} {{.Imports}}' ./internal/... \
	| grep -v '^deepaicode2api/internal/server' \
	| grep 'deepaicode2api/internal/server' || true)
if [ -n "$bad_deps" ]; then
	echo "反向依赖违规（非 server 包禁止导入 internal/server）："
	echo "$bad_deps"
	exit 1
fi

# 运维脚本静态检查：pool-heal.py 是线上出口自愈的唯一实现（判死 / rotate / 增补），
# 但它不在 Go 测试里。py_compile 拦语法错误，--selfcheck 拦「改出口策略时写错分支」。
# 未安装 python3 时跳过（不阻塞只有 Go 工具链的环境）。
if command -v python3 >/dev/null 2>&1; then
	python3 -m py_compile scripts/pool-heal.py scripts/models-diff.py
	python3 scripts/pool-heal.py --selfcheck
	python3 scripts/models-diff.py --selfcheck
else
	echo "未安装 python3，跳过运维脚本检查"
fi
sh -n scripts/docker-entrypoint.sh

# 前端是零构建的 ES module：没有打包器帮忙做语法校验，这里用 node 的
# module 解析器逐文件过一遍。`--input-type=module` 是必须的：不带它时
# node --check 按 CJS 解析，会放过 ESM 的顶层 return 之类错误。
#
# 未安装 node 时跳过（不阻塞只有 Go 工具链的环境）；CI 的 ubuntu-latest 自带 node。
if command -v node >/dev/null 2>&1; then
	for f in internal/server/web/js/*.js internal/server/web/js/render/*.js internal/server/web/js/i18n/*.js; do
		if ! node --input-type=module --check <"$f"; then
			echo "JS 语法错误：$f"
			exit 1
		fi
	done
	node scripts/console-smoke.mjs >/dev/null
	echo "前端语法与冒烟：通过"
else
	echo "未安装 node，跳过前端检查"
fi

if [ "$run_tests" -eq 1 ]; then
	go test -count=1 ./...
fi
