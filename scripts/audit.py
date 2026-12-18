#!/usr/bin/env python3
"""生产审计快照：把「原始素材」一次抓全 + 机检不变量 + 跨快照对账。

用法：
  ADMIN_PW=... GATEWAY_KEY=sk-... python scripts/audit.py [--base URL] [--out DIR] [--prev DIR]

产物（目录默认 evidence/audit-<UTC时间>/）：
  healthz.json / overview.json / settings.json / accounts.json / models.json
  logs.json / metrics.txt / v1models.json / manifest.json / summary.json

退出码：0 = 无 FAIL；1 = 有 FAIL（WARN 不影响）。

机检的不变量（对应 v0.3.12 的「单一结果事实流」）：
  - /metrics 状态码分类之和 == 请求耗时样本数（同一中间件写入）；
  - healthz 基本自洽（ready<=accounts、版本/lane 字段在）；
  - 直方图 +Inf 桶非空会告警（p99 被边界截断）；
  - 给了 --prev 且同一进程（计数器单调）时：
      Δgateway_outcomes_total == Δstats.total_requests
      Δoutcomes_failed       == Δstats.failed_requests
      且等于 logs 窗口（since prev.ts）里的条数与失败条数。
"""
import argparse
import contextlib
import json
import os
import re
import sys
import time
import urllib.error
import urllib.parse
import urllib.request

with contextlib.suppress(AttributeError):
    sys.stdout.reconfigure(encoding="utf-8", errors="replace")  # type: ignore[attr-defined]


def fetch(url, headers=None, timeout=25):
    scheme = urllib.parse.urlparse(url).scheme
    if scheme not in ("http", "https"):
        raise ValueError(f"unsupported scheme for audit: {scheme!r}")
    hdrs = {"User-Agent": "deepaicode2api-audit/1.0"}
    hdrs.update(headers or {})
    req = urllib.request.Request(url, headers=hdrs)  # nosemgrep  # nosec B310 - scheme checked above
    try:
        with urllib.request.urlopen(req, timeout=timeout) as r:  # nosemgrep  # nosec B310 - scheme checked above
            return r.status, r.read()
    except urllib.error.HTTPError as e:
        return e.code, e.read()
    except Exception as e:  # noqa: BLE001 - 审计工具要把失败记录下来而不是崩
        return 0, str(e).encode()


def write_bytes(path, data):
    try:
        with open(path, "wb") as f:
            f.write(data)
        return True
    except OSError as e:
        print(f"WARN: 写不了 {path}: {e}")
        return False


def write_text(path, text):
    try:
        with open(path, "w", encoding="utf-8", newline="\n") as f:
            f.write(text)
        return True
    except OSError as e:
        print(f"WARN: 写不了 {path}: {e}")
        return False


def read_text(path):
    try:
        with open(path, encoding="utf-8", errors="replace") as f:
            return f.read()
    except OSError as e:
        print(f"WARN: 读不了 {path}: {e}")
        return ""


def parse_metrics(text):
    """只抽审计需要的少数指标（Prometheus 文本解析保持最小）。"""
    out = {
        "outcomes": {},
        "classes": {},
        "dur_count": None,
        "hist_beyond_max": {},  # endpoint -> (+Inf 桶 - le=600 桶) = 超过最大桶上界的样本数
        "upstream_errors": [],
        "log_requests": None,
        "log_failed": None,
        "inflight": None,
    }
    inf_re = re.compile(r'^gateway_request_duration_seconds_bucket\{endpoint="([^"]+)",le="\+Inf"\} (\d+)$')
    max_re = re.compile(r'^gateway_request_duration_seconds_bucket\{endpoint="([^"]+)",le="600"\} (\d+)$')
    dur_re = re.compile(r'^gateway_request_duration_seconds_count (\d+)$')
    inf_map, max_map = {}, {}
    for line in text.splitlines():
        if line.startswith("gateway_outcomes_total{"):
            m = re.match(r'gateway_outcomes_total\{class="([^"]+)"\} (\d+)$', line)
            if m:
                out["outcomes"][m.group(1)] = int(m.group(2))
            continue
        if line.startswith("gateway_requests_total{"):
            m = re.match(r'gateway_requests_total\{class="([^"]+)"\} (\d+)$', line)
            if m:
                out["classes"][m.group(1)] = int(m.group(2))
            continue
        if line.startswith("gateway_log_requests_total "):
            out["log_requests"] = int(line.rsplit(" ", 1)[1])
            continue
        if line.startswith("gateway_log_failed_total "):
            out["log_failed"] = int(line.rsplit(" ", 1)[1])
            continue
        if line.startswith("gateway_inflight_requests "):
            out["inflight"] = int(line.rsplit(" ", 1)[1])
            continue
        if line.startswith("gateway_upstream_errors_total{"):
            out["upstream_errors"].append(line)
            continue
        dm = dur_re.match(line)
        if dm:
            out["dur_count"] = int(dm.group(1))
            continue
        m = inf_re.match(line)
        if m:
            inf_map[m.group(1)] = int(m.group(2))
            continue
        m = max_re.match(line)
        if m:
            max_map[m.group(1)] = int(m.group(2))
    for ep, inf in inf_map.items():
        beyond = inf - max_map.get(ep, 0)
        if beyond > 0:
            out["hist_beyond_max"][ep] = beyond
    return out


def log_summary(logs, since=0):
    entries = [e for e in logs if e.get("time", 0) >= since]
    st = {}
    errs = {}
    dup400 = 0
    seen = {}
    for e in entries:
        s = e.get("status")
        st[str(s)] = st.get(str(s), 0) + 1
        err = e.get("err") or ""
        if err:
            if "上下文安全上限" in err or "196608" in err:
                k = "body_cap"
            elif "not available on this endpoint" in err or "model_not_found" in err:
                k = "model_not_found"
            elif "2m0s" in err:
                k = "upstream_idle_2m"
            elif "unexpected EOF" in err:
                k = "unexpected_eof"
            else:
                k = err[:60]
            errs[k] = errs.get(k, 0) + 1
        if s == 400:
            key = (e.get("model"), e.get("endpoint"), e.get("body_bytes"))
            seen[key] = seen.get(key, 0) + 1
    dup400 = sum(v - 1 for v in seen.values() if v > 1)
    span = [e.get("time", 0) for e in entries]
    return {
        "n": len(entries),
        "status": st,
        "errors": dict(sorted(errs.items(), key=lambda kv: -kv[1])),
        "dup_body_400": dup400,
        "since": min(span) if span else 0,
        "until": max(span) if span else 0,
    }


def fetch_reconcile_triple(base, admin):
    """抓一组「尽量同一时刻」的 metrics / stats / logs（线上有并发流量，
    顺序抓取会差 1 条；调用方用不等重试直到三处增量一致）。"""
    _, mb = fetch(base + "/metrics", admin)
    mp = parse_metrics(mb.decode("utf-8", "replace"))
    _, ob = fetch(base + "/admin/api/overview", admin)
    try:
        od = json.loads(ob.decode("utf-8", "replace"))
    except ValueError:
        od = {}
    _, lb = fetch(base + "/admin/api/logs?limit=2000", admin)
    try:
        logs = (json.loads(lb.decode("utf-8", "replace")).get("logs") or [])
    except ValueError:
        logs = []
    return mp, (od.get("stats") or {}), logs


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--base", default=os.environ.get("BASE", "https://deepaicode2api.go.altare.global"))
    ap.add_argument("--admin-pw", default=os.environ.get("ADMIN_PW") or os.environ.get("DEEPAI2API_ADMIN_PASSWORD", ""))
    ap.add_argument("--key", default=os.environ.get("GATEWAY_KEY", ""))
    ap.add_argument("--out", default="")
    ap.add_argument("--prev", default="", help="上一次审计目录：做增量对账")
    args = ap.parse_args()

    base = args.base.rstrip("/")
    now = time.time()
    stamp = time.strftime("%Y%m%dT%H%M%SZ", time.gmtime(now))
    outdir = args.out or os.path.join("evidence", f"audit-{stamp}")
    try:
        os.makedirs(outdir, exist_ok=True)
    except OSError as e:
        print(f"FAIL: 建不了输出目录 {outdir}: {e}")
        return 1
    admin = {"X-Admin-Password": args.admin_pw} if args.admin_pw else {}
    keyhdr = {"Authorization": "Bearer " + args.key} if args.key else {}

    targets = [
        ("healthz", "/healthz", {}),
        ("overview", "/admin/api/overview", admin),
        ("settings", "/admin/api/settings", admin),
        ("accounts", "/admin/api/accounts?limit=200", admin),
        ("models", "/admin/api/models", admin),
        ("logs", "/admin/api/logs?limit=2000", admin),
        ("metrics", "/metrics", admin),
    ]
    if args.key:
        targets.append(("v1models", "/v1/models", keyhdr))

    manifest = {"base": base, "ts": int(now), "files": {}}
    for name, path, hdr in targets:
        code, body = fetch(base + path, hdr)
        manifest["files"][name] = {"path": path, "status": code, "bytes": len(body)}
        fn = os.path.join(outdir, name + (".txt" if name == "metrics" else ".json"))
        write_bytes(fn, body)

    def load(name):
        fn = os.path.join(outdir, name + ".json")
        if not os.path.exists(fn):
            return None
        try:
            with open(fn, encoding="utf-8") as f:
                return json.load(f)
        except (OSError, ValueError):
            return None

    health = load("healthz") or {}
    overview = load("overview") or {}
    logs_doc = load("logs") or {}
    logs = logs_doc.get("logs") or []
    mp = parse_metrics(read_text(os.path.join(outdir, "metrics.txt")))
    stats = overview.get("stats") or {}

    checks = []

    def check(name, level, detail=""):
        checks.append({"name": name, "level": level, "detail": detail})

    # --- 自洽检查 ---
    if health:
        check("health.status", "PASS" if health.get("status") == "ok" else "FAIL", str(health.get("status")))
        accts, ready = health.get("accounts", 0), health.get("ready", 0)
        check("health.ready<=accounts", "PASS" if ready <= accts else "FAIL", f"{ready}/{accts}")
        check("health.version", "PASS" if health.get("version") else "FAIL", str(health.get("version")))
        if int(health.get("lane_drift", 0) or 0) != 0:
            check("health.lane_drift", "WARN", str(health.get("lane_drift")))
        if health.get("canary_ok"):
            check("health.canary_ok", "PASS", f"age={health.get('canary_age_sec')}s model={health.get('canary_model')}")
        else:
            lvl = "WARN" if int(health.get("canary_age_sec", 0) or 0) == 0 else "FAIL"
            check("health.canary_ok", lvl, f"age={health.get('canary_age_sec')}s err={health.get('canary_error')}")
        if health.get("models_unavailable"):
            check("health.models_unavailable", "WARN", ",".join(health["models_unavailable"]))
    else:
        check("healthz", "FAIL", "抓不到 /healthz")

    if mp["classes"]:
        s = sum(mp["classes"].values())
        ok = mp["dur_count"] == s
        check("metrics.classes==dur_count", "PASS" if ok else "FAIL", f"classes={s} dur_count={mp['dur_count']}")
    if mp["outcomes"]:
        tot = sum(mp["outcomes"].values())
        check("metrics.outcomes_present", "PASS", f"total={tot} failed={mp['outcomes'].get('failed')}")
    else:
        check("metrics.outcomes_present", "WARN", "缺少 gateway_outcomes_total（旧版本或未启用）")
    for ep, n in (mp.get("hist_beyond_max") or {}).items():
        if n > 0:
            check("metrics.hist_beyond_max", "WARN", f"{ep}: {n} 个样本超过最大桶 600s")

    if logs:
        ls = log_summary(logs)
        if "model_not_found" in ls["errors"]:
            check("logs.model_not_found", "WARN", f"{ls['errors']['model_not_found']} 条")
        if ls["dup_body_400"] > 0:
            check("logs.dup_body_400", "WARN", f"{ls['dup_body_400']} 条重复请求体 400")

    # --- 跨快照对账（同一进程：计数器单调） ---
    delta = None
    if args.prev:
        try:
            with open(os.path.join(args.prev, "summary.json"), encoding="utf-8") as f:
                prev = json.load(f)
        except (OSError, ValueError) as e:
            check("reconcile.prev", "FAIL", f"读不了上一次快照: {e}")
            prev = None
        if prev:
            prev_ts = int(prev.get("ts", 0))
            po = (prev.get("metrics") or {}).get("outcomes") or {}
            co = mp["outcomes"]
            ps = (prev.get("stats") or {})
            same_proc = (
                prev.get("version") == health.get("version")
                and bool(po) and bool(co)
                and co.get("failed", 0) >= po.get("failed", 0)
                and co.get("ok", 0) >= po.get("ok", 0)
                and co.get("client_gone", 0) >= po.get("client_gone", 0)
                and stats.get("total_requests", 0) >= ps.get("total_requests", 0)
            )
            if not same_proc:
                check("reconcile.same_process", "WARN", "进程重启过或旧版本缺 outcome 计数，跳过增量对账")
            else:
                # 线上请求是并发进来的：单次抓取会错开 1 条。重抓直到三处增量一致（最多 8 次）。
                win: dict[str, int | bool] = {}
                oldest = 0
                covered = False
                for _ in range(8):
                    mp_r, stats_r, logs_r = fetch_reconcile_triple(base, admin)
                    co_r = mp_r["outcomes"]
                    d_out_tot = sum(co_r.values()) - sum(po.values())
                    d_out_fail = co_r.get("failed", 0) - po.get("failed", 0)
                    d_stats_tot = stats_r.get("total_requests", 0) - ps.get("total_requests", 0)
                    d_stats_fail = stats_r.get("failed_requests", 0) - ps.get("failed_requests", 0)
                    ls = log_summary(logs_r, since=prev_ts)
                    oldest = min((e.get("time", 0) for e in logs_r), default=0)
                    covered = bool(logs_r) and oldest > 0 and oldest <= prev_ts
                    fail_logs = 0
                    for e in logs_r:
                        if e.get("time", 0) < prev_ts:
                            continue
                        st = e.get("status")
                        if (st >= 400 or e.get("err")) and st != 499:
                            fail_logs += 1
                    win = {
                        "since": prev_ts, "outcomes_total": d_out_tot, "stats_total": d_stats_tot, "logs_n": ls["n"],
                        "outcomes_failed": d_out_fail, "stats_failed": d_stats_fail, "logs_failed": fail_logs,
                        "logs_covered": covered,
                    }
                    if d_out_tot == d_stats_tot == ls["n"] and d_out_fail == d_stats_fail == fail_logs:
                        break
                    time.sleep(0.5)
                delta = win
                eq_tot = win.get("outcomes_total") == win.get("stats_total") == win.get("logs_n")
                eq_fail = win.get("outcomes_failed") == win.get("stats_failed") == win.get("logs_failed")
                if not covered:
                    check("reconcile.window_coverage", "WARN", f"日志最老一条 {oldest} 晚于 prev={prev_ts}（limit 截断）")
                else:
                    check("reconcile.total", "PASS" if eq_tot else "FAIL", f"Δoutcomes={win.get('outcomes_total')} Δstats={win.get('stats_total')} Δlogs={win.get('logs_n')}")
                    check("reconcile.failed", "PASS" if eq_fail else "FAIL", f"Δoutcomes_failed={win.get('outcomes_failed')} Δstats_failed={win.get('stats_failed')} Δlogs_failed={win.get('logs_failed')}")

    summary = {
        "ts": int(now),
        "base": base,
        "version": health.get("version"),
        "health": {k: health.get(k) for k in (
            "status", "accounts", "ready", "degraded", "blocked", "models", "default_model",
            "models_unavailable", "lane", "lane_upstream", "lane_drift", "canary_ok",
            "canary_age_sec", "canary_model", "quota_fresh")},
        "stats": {
            "total_requests": stats.get("total_requests"),
            "failed_requests": stats.get("failed_requests"),
            "total_cost": stats.get("total_cost"),
            "day": stats.get("day"),
        },
        "metrics": mp,
        "logs": log_summary(logs),
        "reconcile": delta,
        "checks": checks,
        "manifest": manifest["files"],
    }
    write_text(os.path.join(outdir, "summary.json"), json.dumps(summary, ensure_ascii=False, indent=2))
    write_text(os.path.join(outdir, "manifest.json"), json.dumps(manifest, ensure_ascii=False, indent=2))

    fails = [c for c in checks if c["level"] == "FAIL"]
    warns = [c for c in checks if c["level"] == "WARN"]
    print(f"audit -> {outdir}")
    print(f"version={health.get('version')} status={health.get('status')} models={health.get('models')} default={health.get('default_model')}")
    print(f"stats: total={stats.get('total_requests')} failed={stats.get('failed_requests')} | metrics outcomes={mp['outcomes'] or '-'}")
    ls = summary["logs"]
    print(f"logs window: n={ls['n']} status={ls['status']} top_err={list(ls['errors'].items())[:4]}")
    for c in checks:
        print(f"  [{c['level']}] {c['name']}: {c['detail']}")
    if delta:
        print(f"  reconcile delta: {delta}")
    print(f"checks: {len(checks)}  FAIL={len(fails)} WARN={len(warns)}")
    return 1 if fails else 0


if __name__ == "__main__":
    sys.exit(main())
