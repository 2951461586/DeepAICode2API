#!/usr/bin/env bash
# 每包最低覆盖率门禁。
#
# 为什么需要：结构治理把代码搬进新包时，测试很容易留在原地。PR-4 抽走
# internal/poolsvc（号池的全部并发原语）后，它的同包覆盖率一度只有 8.8%，
# 而 go test ./... 照样全绿 —— 覆盖率门禁是唯一能拦住这类「搬走代码、
# 留下测试」的自动检查。
#
# 阈值覆盖全部核心业务与并发包，留 ~10–15% 合理缓冲防小改动误报，
# 同时能立刻拦住「搬走代码、留下测试」或大段删测的退化。
#
# 用法：scripts/coverage-gate.sh   （CI 里在 go test 之后跑）
set -euo pipefail

# 包 → 最低覆盖率（整数百分比）
#
# 2026-12 补全：此前只盖了 12 个包，其余 10 个（含 model / observe / sse 这类
# 协议与指标相关包）没有下限——重构时静默掉覆盖率，go test ./... 依旧全绿。
# 现在 internal/... 下每个有测试的包都有阈值，末段还有「漏设」断言。
declare -A MIN=(
  [deepaicode2api/internal/accountview]=70
  [deepaicode2api/internal/configenv]=90
  [deepaicode2api/internal/credimport]=85
  [deepaicode2api/internal/deepai]=75
  [deepaicode2api/internal/envfile]=65
  [deepaicode2api/internal/gateway]=80
  [deepaicode2api/internal/guard]=75
  [deepaicode2api/internal/httpx]=75
  [deepaicode2api/internal/jsonx]=90
  [deepaicode2api/internal/logx]=80
  [deepaicode2api/internal/machine]=62
  [deepaicode2api/internal/model]=80
  [deepaicode2api/internal/observe]=68
  [deepaicode2api/internal/pool]=80
  [deepaicode2api/internal/poolsvc]=70
  [deepaicode2api/internal/proxy]=70
  [deepaicode2api/internal/registry]=80
  [deepaicode2api/internal/respstate]=70
  [deepaicode2api/internal/server]=68
  # 控制台静态资源包：只有 embed + ETag 分支，覆盖率天然低，只要不为 0
  [deepaicode2api/internal/server/web]=15
  [deepaicode2api/internal/sse]=72
  [deepaicode2api/internal/store]=70
)

set +e
out=$(go test -count=1 -cover ./internal/... 2>&1)
test_rc=$?
set -e
printf '%s\n' "$out" | grep -E '^(ok|FAIL|---)' || true
if [ "$test_rc" -ne 0 ]; then
  echo "::error::覆盖率门禁：go test 失败（exit $test_rc）"
  exit "$test_rc"
fi

fail=0
while IFS= read -r pkg; do
  pct=$(printf '%s\n' "$out" | awk -v p="$pkg" '
    $1=="ok" && $2==p {
      for (i = 1; i <= NF; i++) {
        if ($i == "coverage:") { gsub("%", "", $(i+1)); print $(i+1); exit }
      }
    }')
  if [ -z "${pct:-}" ]; then
    echo "::error::覆盖率门禁：读不到 $pkg 的覆盖率（该包编译失败或没有测试）"
    fail=1
    continue
  fi
  want=${MIN[$pkg]}
  if awk -v got="$pct" -v want="$want" 'BEGIN { exit !(got + 0 < want + 0) }'; then
    echo "::error::覆盖率门禁：$pkg = ${pct}% < ${want}%"
    fail=1
  else
    echo "覆盖率门禁通过：$pkg = ${pct}%（阈值 ${want}%）"
  fi
done < <(printf '%s\n' "${!MIN[@]}" | sort)

# 漏设断言：任何「跑出了覆盖率」的 internal 包都必须有下限，新增包不许静默裸奔。
while IFS= read -r pkg; do
  [ -n "$pkg" ] || continue
  if [ -z "${MIN[$pkg]:-}" ]; then
    echo "::error::覆盖率门禁：$pkg 没有设下限（请在 scripts/coverage-gate.sh 的 MIN 里补一行）"
    fail=1
  fi
done < <(printf '%s\n' "$out" | awk '$1=="ok" && $2 ~ /^deepaicode2api\/internal\// { print $2 }' | sort)

exit "$fail"
