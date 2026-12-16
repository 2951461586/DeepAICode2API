#!/usr/bin/env python3
"""比对线上 /v1/models 快照与 docs/models.md 的表格（ID / 上下文 / 最大输出 / Theos）。

用法：models-diff.py <models.json> [docs/models.md]

只核对**表格里写死的四列**，不核对说明文字：说明是给人看的，四列是会
因为上游改价 / 改上下文而真实漂移的部分。任何差异都以可执行的形式打印
（哪一行、改成什么），退出码 1。
"""
import json
import re
import sys

ID_ROW = re.compile(
    r"^\| `([^`]+)` \| ([^|]+)\| ([\d,]+) \| ([\d,]+) \| \*?\*?(\d+(?:\.\d+)?)\*?\*? \|",
    re.M,
)


def as_num(raw) -> float:
    # Theos/次 可能是小数（2026-12-15 起 deepseek-v4.1-flash-1214 = 0.1）
    return float(str(raw).replace(",", "").strip() or 0)


def main() -> int:
    if len(sys.argv) < 2:
        print("用法: models-diff.py <models.json> [docs/models.md]", file=sys.stderr)
        return 2
    snap = sys.argv[1]
    doc_path = sys.argv[2] if len(sys.argv) > 2 else "docs/models.md"

    try:
        with open(snap, encoding="utf-8") as f:
            payload = json.load(f)
    except (OSError, ValueError) as e:
        print(f"读不了快照 {snap}: {e}", file=sys.stderr)
        return 2
    live = {m["id"]: m["deepai"] for m in payload.get("data") or []}
    if not live:
        print("快照里没有模型（data 为空）", file=sys.stderr)
        return 2

    try:
        with open(doc_path, encoding="utf-8") as f:
            rows = ID_ROW.findall(f.read())
    except OSError as e:
        print(f"读不了文档 {doc_path}: {e}", file=sys.stderr)
        return 2
    doc = {mid: (as_num(ctx), as_num(mx), as_num(th))
           for mid, _name, ctx, mx, th in rows}

    problems = 0
    for mid in sorted(set(live) - set(doc)):
        print(f"+ 线上多出（未写进 {doc_path}）: {mid}")
        problems += 1
    for mid in sorted(set(doc) - set(live)):
        print(f"- 线上已无（应从 {doc_path} 删除）: {mid}")
        problems += 1
    for mid in sorted(set(doc) & set(live)):
        want = doc[mid]
        # v0.3.9 起 /v1/models 的 context_window 是网关裁剪后的可用值（40000），
        # 上游标称在 catalog_context_window；文档表格列的是上游目录值。
        ctx = live[mid].get("catalog_context_window", live[mid]["context_window"])
        got = (as_num(ctx), as_num(live[mid]["max_tokens"]),
               as_num(live[mid]["theos_per_request"] or 0))
        if want != got:
            print(f"! {mid}: 文档 {want} ≠ 线上 {got}（ctx, max_tokens, theos）")
            problems += 1

    total = len(live)
    free = sum(1 for m in live.values() if m["free"])
    if problems:
        print(f"\n{problems} 处漂移：改 {doc_path} 表格后重跑（共 {total} 个模型）")
        return 1
    print(f"目录一致：{total} 个模型（{free} 免费 / {total - free} 付费），四列零差异")
    return 0


if __name__ == "__main__":
    sys.exit(main())
