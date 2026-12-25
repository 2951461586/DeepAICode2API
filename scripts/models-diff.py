#!/usr/bin/env python3
"""比对线上 /v1/models 快照与 docs/models.md 的表格（ID / 上下文 / 最大输出 / Theos）。

漂移分两级（2026-12-25 一次扫描 14 处漂移里 13 处是上游灰度把 Theos 在 0 / 0.1 / 0.2
之间来回摇，长期让 CI 变红会把真信号淹掉）：

  - 结构性：增 / 删 / 改上下文 / 改最大输出 → 退出码 1
  - 计费：只改了 Theos/次 → 只报告，退出码 0（`--strict-billing` 时也算失败）

用法：
  models-diff.py <models.json> [docs/models.md]
  models-diff.py --sync <models.json> [docs/models.md]   # 按快照重写表格（保留名称 / 说明）
  models-diff.py --selfcheck
"""
import argparse
import datetime
import json
import re
import sys

ID_ROW = re.compile(
    r"^\| `([^`]+)` \| ([^|]+)\| ([\d,]+) \| ([\d,]+) \| \*?\*?(\d+(?:\.\d+)?)\*?\*? \|([^|]*)\|\s*$",
    re.M,
)


def as_num(raw) -> float:
    # Theos/次 可能是小数（2026-12-15 起 deepseek-v4.1-flash-1214 = 0.1）
    return float(str(raw).replace(",", "").strip() or 0)


def live_models(payload) -> dict:
    out = {}
    for m in payload.get("data") or []:
        d = m.get("deepai") or {}
        # v0.3.9 起 /v1/models 的 context_window 是网关裁剪后的可用值（40000），
        # 上游标称在 catalog_context_window；文档表格列的是上游目录值。
        out[m["id"]] = {
            "name": d.get("name", ""),
            "ctx": as_num(d.get("catalog_context_window", d.get("context_window", 0))),
            "mx": as_num(d.get("max_tokens", 0)),
            "th": as_num(d.get("theos_per_request") or 0),
        }
    return out


def parse_doc(text) -> list:
    rows = []
    for mid, name, ctx, mx, th, note in ID_ROW.findall(text):
        rows.append({
            "id": mid, "name": name.strip(),
            "ctx": as_num(ctx), "mx": as_num(mx), "th": as_num(th),
            "note": note.strip(),
        })
    return rows


def diff(live: dict, doc_rows: list):
    """返回 (结构性漂移, 计费漂移)，每项是一行可读描述。"""
    doc = {r["id"]: r for r in doc_rows}
    structural, billing = [], []
    for mid in sorted(set(live) - set(doc)):
        structural.append(f"+ 线上多出（未写进文档）: {mid}")
    for mid in sorted(set(doc) - set(live)):
        structural.append(f"- 线上已无（应从文档删除）: {mid}")
    for mid in sorted(set(doc) & set(live)):
        want, got = doc[mid], live[mid]
        if (want["ctx"], want["mx"]) != (got["ctx"], got["mx"]):
            structural.append(
                f"! {mid}: 文档 (ctx={want['ctx']:,.0f}, max={want['mx']:,.0f})"
                f" ≠ 线上 (ctx={got['ctx']:,.0f}, max={got['mx']:,.0f})")
        if want["th"] != got["th"]:
            billing.append(f"! {mid}: Theos/次 文档 {want['th']:g} ≠ 线上 {got['th']:g}")
    return structural, billing


def row_line(r) -> str:
    th = "**0**" if r["th"] == 0 else f"{r['th']:g}"
    return f"| `{r['id']}` | {r['name']} | {r['ctx']:,.0f} | {r['mx']:,.0f} | {th} | {r['note']} |"


def sync_table(text: str, live: dict) -> str:
    """按快照重写文档表格：表格按 (Theos/次, ID) 排序，名称 / 说明沿用旧行。"""
    old = {r["id"]: r for r in parse_doc(text)}
    today = datetime.date.today().isoformat()
    rows = []
    for mid in sorted(live, key=lambda i: (live[i]["th"], i)):
        o = old.get(mid) or {}
        rows.append({
            "id": mid,
            "name": o.get("name") or live[mid]["name"] or mid,
            "ctx": live[mid]["ctx"], "mx": live[mid]["mx"], "th": live[mid]["th"],
            "note": o.get("note") or f"自动同步（{today}，待补说明）",
        })
    lines = text.split("\n")
    head = next((i for i, ln in enumerate(lines) if ln.startswith("| ID | 名称 |")), None)
    if head is None:
        raise ValueError("文档里找不到 '| ID | 名称 |' 表头")
    i = head + 2
    while i < len(lines) and lines[i].startswith("| `"):
        i += 1
    return "\n".join(lines[:head + 2] + [row_line(r) for r in rows] + lines[i:])


def selfcheck() -> int:
    payload = {"data": [
        {"id": "b", "deepai": {"name": "B", "catalog_context_window": 1000, "max_tokens": 100, "theos_per_request": "0"}},
        {"id": "a", "deepai": {"name": "A", "catalog_context_window": 2000, "max_tokens": 200, "theos_per_request": "0.1"}},
        {"id": "c", "deepai": {"name": "C", "catalog_context_window": 3000, "max_tokens": 300, "theos_per_request": "2"}},
    ]}
    doc = (
        "| ID | 名称 | 上下文 | 最大输出 | Theos/次 | 说明 |\n"
        "| --- | --- | ---: | ---: | ---: | --- |\n"
        "| `a` | A 沿用名 | 2,000 | 200 | 0.1 | 说明 A |\n"
        "| `b` | B | 1,000 | 100 | **0** | 说明 B |\n"
        "| `gone` | Gone | 1,000 | 100 | 1 | 已下线 |\n"
    )
    live = live_models(payload)
    structural, billing = diff(live, parse_doc(doc))
    assert len(structural) == 2 and not billing, (structural, billing)
    assert any("线上多出" in s and s.endswith("c") for s in structural), structural
    assert any("线上已无" in s and "gone" in s for s in structural), structural

    # 只动 Theos/次 → 计费级，不算结构性
    doc2 = doc.replace("| 2,000 | 200 | 0.1 |", "| 2,000 | 200 | 0.2 |")
    structural2, billing2 = diff(live, parse_doc(doc2))
    assert len(structural2) == 2 and len(billing2) == 1 and "a" in billing2[0], (structural2, billing2)

    # 上下文变化 → 结构性
    doc3 = doc.replace("2,000", "9,000")
    structural3, _ = diff(live, parse_doc(doc3))
    assert any("ctx=9,000" in s for s in structural3), structural3

    # --sync：按 Theos/次排序、保留名称与说明、新增行带自动同步说明、下线行删除
    out = sync_table(doc, live)
    rows = parse_doc(out)
    assert [r["id"] for r in rows] == ["b", "a", "c"], [r["id"] for r in rows]
    a = next(r for r in rows if r["id"] == "a")
    assert a["name"] == "A 沿用名" and a["note"] == "说明 A" and a["th"] == 0.1, a
    c = next(r for r in rows if r["id"] == "c")
    assert "自动同步" in c["note"], c
    assert "gone" not in [r["id"] for r in rows]
    s4, b4 = diff(live, rows)
    assert not s4 and not b4, (s4, b4)
    print("models-diff selfcheck OK")
    return 0


def main() -> int:
    ap = argparse.ArgumentParser(description="比对线上 /v1/models 快照与 docs/models.md 表格")
    ap.add_argument("snapshot", nargs="?")
    ap.add_argument("doc", nargs="?", default="docs/models.md")
    ap.add_argument("--sync", action="store_true", help="按快照重写文档表格（保留名称 / 说明）")
    ap.add_argument("--strict-billing", action="store_true", help="Theos 漂移也算失败")
    ap.add_argument("--default", default="", help="当前默认模型（仅用于同步后的提示）")
    ap.add_argument("--selfcheck", action="store_true")
    args = ap.parse_args()

    if args.selfcheck:
        return selfcheck()
    if not args.snapshot:
        print("用法: models-diff.py <models.json> [docs/models.md] [--sync] [--strict-billing]", file=sys.stderr)
        return 2

    try:
        with open(args.snapshot, encoding="utf-8") as f:
            payload = json.load(f)
    except (OSError, ValueError) as e:
        print(f"读不了快照 {args.snapshot}: {e}", file=sys.stderr)
        return 2
    live = live_models(payload)
    if not live:
        print("快照里没有模型（data 为空）", file=sys.stderr)
        return 2

    try:
        with open(args.doc, encoding="utf-8") as f:
            text = f.read()
    except OSError as e:
        print(f"读不了文档 {args.doc}: {e}", file=sys.stderr)
        return 2

    total = len(live)
    free = sum(1 for m in live.values() if m["th"] == 0)

    if args.sync:
        try:
            with open(args.doc, "w", encoding="utf-8") as f:
                f.write(sync_table(text, live))
        except (OSError, ValueError) as e:
            print(f"写不了文档 {args.doc}: {e}", file=sys.stderr)
            return 2
        print(f"已按快照重写 {args.doc} 表格：{total} 个模型（{free} 免费 / {total - free} 付费）")
        print("请顺手改文档头部：条数 / 免费数 / 默认模型"
              + (f"（当前 {args.default}）" if args.default else "（看 /healthz 的 default_model）"))
        return 0

    structural, billing = diff(live, parse_doc(text))
    for line in structural:
        print(line)
    for line in billing:
        print(line)
    if structural or (args.strict_billing and billing):
        print(f"\n{len(structural)} 处结构性漂移"
              + (f" + {len(billing)} 处计费摆动" if billing else "")
              + f"：改 {args.doc} 表格（或 --sync）后重跑（共 {total} 个模型）")
        return 1
    if billing:
        print(f"\n计费摇摆：{len(billing)} 处 Theos/次 变动，不算失败（--strict-billing 可开启）；"
              f"目录 {total} 个模型（{free} 免费 / {total - free} 付费）")
        return 0
    print(f"目录一致：{total} 个模型（{free} 免费 / {total - free} 付费），四列零差异")
    return 0


if __name__ == "__main__":
    sys.exit(main())
