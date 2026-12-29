#!/usr/bin/env python3
"""出口池自愈（容器入口后台循环 / 旧 VM systemd timer 每 30 分钟）：清理死出口、补进新出口。

判定与替换的口径（都是踩坑换来的）：

- 出口的真相只有网关自己知道（它才做 CONNECT + 一次真实 GET 到上游）。
  所以判活的第一事实是网关的出口预检（`GET/POST /admin/api/exits`），
  **不是**账号 checkin 成功与否：预检失败的专属出口按设计会「沿用全局出口」，
  账号照样 200 —— 2026-12-25 Oxylabs 过期（CONNECT 407）时 13 条出口全报
  「活 / 无需替换」，4 条死出口就这样静静地留在池里，那 4 个号一直在走兜底。
- 强制重探（`{"action":"probe"}`）跳过网关 10 分钟的预检缓存：刚 rotate / 刚换
  候选必须立刻拿到新结论，等 TTL 会把判断带偏。
- 网关没有 /admin/api/exits（旧版本 / 回滚）时自动退回账号 checkin 判活，行为与旧版一致。
- 全池预检都失败时先确认「全局兜底路径」还通（有账号 checkin 成功）才动池子：
  否则是网络 / 上游整体故障，替换只会把能用的池子清空。
- 账号侧仍按旧口径细分：VPN 被拒待定、非出口类错误（账号 / 上游业务）不动、
  「直连撞 DNS 污染」（dial tcp 31.13/108.160/173.252...）等一轮再探。
- 替换顺序：先 rotate-exit（免费、不动池文件）→ 再新建候选（上限 CREATE_TRIES）
  → 都不成，就把这些号挪到现有最闲出口，死出口留到下轮，不影响服务。
- 改的是 PROXY_POOL_FILE（线上 /data/deepaicode2api.pool-v3.txt，mtime 热重载），不重启、不中断在途请求。
"""

import json
import os
import re
import subprocess
import sys
import time
from concurrent.futures import ThreadPoolExecutor

ENV = os.environ.get("DEEPAI2API_ENV_FILE", "/etc/deepaicode2api.env")
POOLFILE = (os.environ.get("POOL_HEAL_POOLFILE")
            or os.environ.get("PROXY_POOL_FILE")
            or "/etc/deepaicode2api.pool.txt")
LOCKFILE = os.environ.get("POOL_HEAL_LOCK", "/root/.pool_heal.lock")
URKEY = os.environ.get("POOL_HEAL_URKEY_FILE", "/root/.urkey")
SK = os.environ.get("POOL_HEAL_SK_FILE", "/root/.sk")
SKM = os.environ.get("POOL_HEAL_SKM_FILE", "/root/.skm")
API = os.environ.get("POOL_HEAL_UR_API", "https://api.bringyour.com")
GW = os.environ.get("POOL_HEAL_GW", "http://127.0.0.1:10087")
LANE = os.environ.get("POOL_HEAL_LANE", "10")
POOL_TARGET = int(os.environ.get("POOL_TARGET", "3"))  # 目标出口条数（不够就增补）
MAX_REPLACE = 2     # 每轮最多处理两条死出口（控住运行时长）
ROTATE_TRIES = 3    # 每条死出口的 rotate-exit 次数
CREATE_TRIES = 20   # 每条死出口最多建几次新候选
LOCK_STALE = 1500   # 锁超过这个秒数视为上次被杀留下的
COUNTRIES = [
    "cl", "hk", "tw", "ro", "tt", "be", "dz", "br", "mx", "ar", "pe", "co", "ph", "vn",
    "th", "id", "in", "pk", "ng", "ke", "eg", "ma", "tn", "bg", "rs", "si", "sk", "pl",
    "hu", "lt", "lv", "ee", "fi", "se", "no", "dk", "nl", "pt", "gr", "il", "ae", "sa",
    "tr", "ua", "kz", "jp", "kr", "sg", "my", "au", "nz", "us", "ca", "gb", "de", "fr",
    "es", "it", "ch",
]
FOREIGN_PREFIXES = ("glados",)  # 别的任务（GLaDOS 签到出口）的 client，不归本池管，任何清理路径都不许删


def foreign(desc):
    return (desc or "").strip().lower().startswith(FOREIGN_PREFIXES)


EXIT_ERRORS = (
    "not_available", "no-body", "timeout", "timed out", "connection reset",
    "context deadline", "dial tcp", "parse-fail", "EOF",
)
FALLBACK_ERRORS = ("dial tcp", "timed out", "timeout", "context deadline")


def log(*a):
    print(time.strftime("%H:%M:%S"), *a, flush=True)


def read_text(path):
    try:
        with open(path, encoding="utf-8") as f:
            return f.read()
    except OSError:
        return ""


def sh(args, timeout):
    """跑一条命令并只取 stdout；超时/异常都当空结果（调用方各自兜底）。"""
    try:
        return subprocess.run(args, capture_output=True, text=True, timeout=timeout).stdout
    except (OSError, subprocess.SubprocessError):
        return ""


def envval(key):
    v = (os.environ.get(key) or "").strip()
    if v:
        return v
    for line in read_text(ENV).splitlines():
        if line.startswith(key + "="):
            return line.split("=", 1)[1].strip()
    return ""


def ekey(u):
    """出口比较键：账号里存 host:port（无 scheme、无认证），池文件里可能带 scheme 与 user:pass@。"""
    u = (u or "").strip().lower()
    u = re.sub(r"^[a-z][a-z0-9+.-]*://", "", u)
    return u.rsplit("@", 1)[-1].rstrip("/")


def short(u):
    """日志里的出口短标签：只取 host 尾部，绝不把 user:pass@ 写进日志。"""
    return ekey(u).rsplit(":", 1)[0][-8:]


def admin(path, body):
    return sh(
        [
            "curl", "-sS", "-m", "240", "-X", "POST",
            "-H", "X-Admin-Password: " + envval("DEEPAI2API_ADMIN_PASSWORD"),
            "-H", "Content-Type: application/json",
            "-d", json.dumps(body),
            GW + path,
        ],
        250,
    )


def admin_get(path, timeout=70):
    return sh(
        [
            "curl", "-sS", "-m", str(timeout - 10),
            "-H", "X-Admin-Password: " + envval("DEEPAI2API_ADMIN_PASSWORD"),
            GW + path,
        ],
        timeout,
    )


def exit_snapshot(force_label=None, force=False):
    """网关的出口预检事实：{出口键: {"proxy","ok","err","age_sec"}}。

    出口键是归一化的 host:port（网关 proxy.EgressKey），与本文件 ekey() 同一个键。
    force=True 让网关立刻重探（跳过 10 分钟缓存）；force_label 指定只探一条。
    网关没这个端点（旧版 / 回滚）或读不到时返回 None —— 调用方据此退回旧口径。
    """
    if force:
        body = {"action": "probe"}
        if force_label:
            body["proxy"] = force_label
        raw = admin("/admin/api/exits", body)
    else:
        raw = admin_get("/admin/api/exits")
    try:
        d = json.loads(raw)
    except ValueError:
        return None
    if not isinstance(d, dict) or "exits" not in d:
        return None
    return {ekey(e.get("proxy")): e for e in (d.get("exits") or []) if e.get("proxy")}


def accounts():
    raw = sh(
        [
            "curl", "-sS", "-m", "30",
            "-H", "X-Admin-Password: " + envval("DEEPAI2API_ADMIN_PASSWORD"),
            GW + "/admin/api/accounts",
        ],
        40,
    )
    try:
        return json.loads(raw)["items"]
    except (ValueError, KeyError, TypeError):
        return []


def probe_account(aid):
    """通过网关实际路径探这个号（会用到它绑的出口）。"""
    try:
        res = json.loads(admin("/admin/api/checkin", {"id": aid})).get("results") or [{}]
    except ValueError:
        return False, "probe-crashed"
    return bool(res[0].get("ok")), (res[0].get("err") or "")[:120]


def ur_key():
    return (os.environ.get("UR_API_KEY") or "").strip() or read_text(URKEY).strip()


def ur_api(path, body=None, method="POST"):
    args = ["curl", "-sS", "-m", "60", "-X", method, "-H", "Authorization: Bearer " + ur_key()]
    if body is not None:
        args += ["-H", "Content-Type: application/json", "-d", json.dumps(body)]
    try:
        return json.loads(sh(args + [API + path], 70))
    except ValueError:
        return {}


def ur_clients():
    out = []
    for c in ur_api("/network/proxies", None, "GET").get("clients") or []:
        u = (c.get("proxy_client") or {}).get("https_proxy_url") or ""
        if u:
            out.append((c["client_id"], (c.get("device_name") or "?")[:26], u))
    return out


def curl_ok(url):
    """快速预筛（当前车道两次 200）。只是预筛，最终以网关为准；
    没有 /root/.sk（容器内）时跳过预筛，交给网关 checkin 判定。"""
    key = read_text(SK).strip()
    if not key:
        return True
    machine = read_text(SKM).strip()
    for _ in range(2):
        raw = sh(
            [
                "curl", "-sS", "--connect-timeout", "8", "-m", "30", "-x", url,
                "-H", "Api-Key: " + key,
                "-H", "X-DeepAI-Code-Machine: " + machine,
                "-H", "X-DeepAI-Code-Theos: " + LANE,
                "https://api.deepai.org/deepai_code/theos",
            ],
            40,
        )
        try:
            if (json.loads(raw).get("error") or {}).get("code"):
                return False
        except ValueError:
            return False
        time.sleep(3)
    return True


def read_pool():
    if os.path.exists(POOLFILE):
        return [ln.strip() for ln in read_text(POOLFILE).splitlines() if ln.strip()]
    return [u for u in (envval("PROXY_POOL") or "").split(",") if u.strip()]


def write_pool(urls):
    """原子写池文件；写不了只记日志（下一轮再试，不中断本轮）。"""
    tmp = POOLFILE + ".tmp"
    try:
        with open(tmp, "w", encoding="utf-8") as f:
            f.write("\n".join(urls) + "\n")
        os.chmod(tmp, 0o600)
        os.replace(tmp, POOLFILE)
        return True
    except OSError as e:
        log("  写池文件失败", e)
        return False


def exit_ip(url):
    """取这条隧道的出口 IP（失败返回空串）：多国新建常落到同一个住宅对端，
    这种「新 client 同一个 IP」不算增补，池子里多一条只会骗过 POOL_TARGET。"""
    return sh(["curl", "-sS", "-m", "25", "-x", url, "https://api.ipify.org"], 30).strip()


def create_exit(avoid=None):
    """新建一条共享隧道并预筛；返回 (url, client_id) 或 None。
    avoid 里是池子已在用的出口 IP（空串表示这次取不到，不参与比较）。"""
    for i in range(CREATE_TRIES):
        # 从 COUNTRIES[0] 开始取（cl 在首位）：2026-12-13 实测只有 cl 住宅对端干净，
        # us / gb 等一律 not_available；原先按时间取模轮转，20 次里撞不到几次 cl。
        cc = COUNTRIES[i % len(COUNTRIES)]
        r = ur_api(
            "/network/auth-client",
            {
                "description": f"deepai-heal-{cc}-{int(time.time() * 1000) % 1000000}",
                "device_spec": "resident proxy",
                "proxy_config": {"initial_device_state": {"country_code": cc}},
            },
        )
        url = (r.get("proxy_config_result") or {}).get("https_proxy_url") or ""
        if not url:
            if "limit" in json.dumps(r.get("error") or {}):
                log("    建不了：client 上限")
                return None
            continue
        if curl_ok(url):
            ip = exit_ip(url)
            # 取不到出口 IP 就判废：这种隧道一会儿挂一会儿通，进池只会让网关误以为增补成功
            # （实测 2026-12-09：一条 cl 候选 probe_settled 过了，随后整条隧道 curl 超时、网关判 not_available）。
            if not ip:
                log("    候选取不到出口 IP")
            elif avoid and ip in avoid:
                log("    候选与池内出口同 IP", ip)
            else:
                return url, r["client_id"]
        ur_api("/network/remove-clients", {"client_ids": [r["client_id"]]})
        time.sleep(1)
    return None


def probe_settled(aid, label=None, tries=4, wait=12):
    """探一个刚绑上 / 刚 rotate 的出口：网关的出口预检 + 账号 checkin 两边都要通。

    两个条件缺一不可：
      - 只有账号通 → 那是网关兜底全局出口走通的，出口本身可能 407 / 隧道不通；
      - 只有预检通 → 账号还没预热（预检落缓存前退直连，撞 DNS 污染 → dial tcp
        超时），下一轮再看。
    每次迭代都**强制重探**（跳过 10 分钟 TTL）：刚换的候选 / 刚 rotate 的出口
    缓存里还是旧结论（甚至没结论）。网关没 /admin/api/exits 时退回只判账号。
    """
    err = ""
    use_exit_api = label is not None
    for i in range(tries):
        if use_exit_api:
            snap = exit_snapshot(force_label=label, force=True)
            if snap is None:
                use_exit_api = False  # 旧版网关：退回旧口径
            else:
                st = snap.get(ekey(label))
                if st is None or not st.get("ok"):
                    err = "出口预检: " + ((st or {}).get("err") or "无结论")
                    if i + 1 < tries:
                        time.sleep(wait)
                    continue
        ok, e = probe_account(aid)
        if ok:
            return True, ""
        err = e
        if i + 1 < tries:
            time.sleep(wait)
    return False, err


def try_replace(url, ids):
    """处理一条有主死出口；返回 True 表示已换新/复活。"""
    urls_by_exit = [c for c in ur_clients() if ekey(c[2]) == ekey(url)]
    # 第一招：rotate-exit（URL 不变，出口 IP 换一个）
    if urls_by_exit:
        for i in range(ROTATE_TRIES):
            ur_api("/network/proxy/rotate-exit", {"client_id": urls_by_exit[0][0]})
            time.sleep(5)
            # rotate 后必须强制重探：网关缓存里还留着 rotate 前的失败结论，
            # 只看账号 checkin 更糟 —— 它会兜底全局出口，永远报成功。
            ok, err = probe_settled(ids[0], url, tries=2, wait=8)
            if ok:
                log("    rotate 后复活", short(url))
                return True
            log("    rotate", i + 1, err[:50])
    # 第二招：新建候选，走网关复验（避开池里其它出口已用的 IP）
    cand = create_exit({exit_ip(u) for u in read_pool() if ekey(u) != ekey(url)} - {""})
    if cand:
        new_url, cid = cand
        pool = read_pool()
        if new_url not in pool:
            write_pool(pool + [new_url])
        admin("/admin/api/accounts", {"action": "assign-proxy", "id": ids[0], "reassign": True, "proxy": new_url})
        ok, err = probe_settled(ids[0], new_url)
        if ok:
            kept = [u for u in read_pool() if ekey(u) != ekey(url)]
            if new_url not in kept:
                kept.append(new_url)
            write_pool(kept)
            for aid in ids[1:]:
                admin("/admin/api/accounts", {"action": "assign-proxy", "id": aid, "reassign": True})
            dead_clients = [c[0] for c in ur_clients() if ekey(c[2]) == ekey(url) and not foreign(c[1])]
            if dead_clients:
                ur_api("/network/remove-clients", {"client_ids": dead_clients})
            log("    换新出口", short(new_url), "→ 迁移", len(ids), "个号")
            return True
        log("    候选未过网关", short(new_url), err[:50])
        write_pool([u for u in read_pool() if u != new_url])
        ur_api("/network/remove-clients", {"client_ids": [cid]})
    # 第三招：把号挪到现有最闲出口（先从池里摘掉，避免又被选中）
    write_pool([u for u in read_pool() if ekey(u) != ekey(url)])
    for aid in ids:
        admin("/admin/api/accounts", {"action": "assign-proxy", "id": aid, "reassign": True})
    if ekey(url) not in [ekey(u) for u in read_pool()]:
        write_pool(read_pool() + [url])
    log("    挪号到现有出口", len(ids), "个（死出口留池等下轮）")
    return False


TOPUP_MARK = os.environ.get("POOL_HEAL_TOPUP_MARK", "/root/.pool_topup_fail")
TOPUP_COOLDOWN = 3 * 3600  # 增补失败后的冷却：新建出口目前整批被上游判 not_available，
                          # 没冷却的话每轮 30 分钟都要建/删 20 条 client


def mark_topup_fail():
    """记下增补失败时间；写不了只影响冷却，不影响本轮结果。"""
    try:
        with open(TOPUP_MARK, "w", encoding="utf-8") as f:
            f.write(str(int(time.time())))
    except OSError as e:
        log("  写增补标记失败", e)


def topup_cooling():
    try:
        return time.time() - os.path.getmtime(TOPUP_MARK) < TOPUP_COOLDOWN
    except OSError:
        return False


def topup(by_exit):
    """池子少于 POOL_TARGET 时增补一条，并用真实账号走网关验。"""
    pool = read_pool()
    if len(pool) >= POOL_TARGET:
        return
    if topup_cooling():
        log("  增补冷却中（上次新建全部被上游拒）")
        return
    cand = create_exit({exit_ip(u) for u in pool} - {""})
    if not cand:
        log("  增补失败（新建耗尽）")
        mark_topup_fail()
        return
    new_url, cid = cand
    counts = {k: len(v) for k, v in by_exit.items() if v}
    donor = (by_exit.get(max(counts, key=lambda k: counts[k])) or [None])[-1] if counts else None
    write_pool(pool + [new_url])
    if donor is None:
        log("  增补了出口但没有号可验")
        return
    admin("/admin/api/accounts", {"action": "assign-proxy", "id": donor, "reassign": True, "proxy": new_url})
    ok, err = probe_settled(donor, new_url)
    if ok:
        log("  增补成功", short(new_url))
        return
    log("  增补未过网关", short(new_url), err[:50])
    write_pool([u for u in read_pool() if u != new_url])
    admin("/admin/api/accounts", {"action": "assign-proxy", "id": donor, "reassign": True})
    ur_api("/network/remove-clients", {"client_ids": [cid]})
    # 刚才那次探测把号打成了 degraded，回滚后再签一次把它洗回来。
    probe_account(donor)
    mark_topup_fail()


def create_lock():
    try:
        fd = os.open(LOCKFILE, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
        with os.fdopen(fd, "w", encoding="utf-8") as f:
            f.write(str(os.getpid()))
        return True
    except FileExistsError:
        try:
            age = time.time() - os.path.getmtime(LOCKFILE)
        except OSError:
            return False
        if age <= LOCK_STALE:
            return False
        try:
            os.replace(LOCKFILE, LOCKFILE + ".stale")
        except OSError as e:
            log("清理陈旧锁失败", e)
            return False
        return create_lock()
    except OSError as e:
        log("创建锁失败", e)
        return False


def drop_lock():
    try:
        os.unlink(LOCKFILE)
    except OSError as e:
        log("删锁失败（下轮会按陈旧锁处理）", e)


def idle_exits(pool, accs):
    """只绑了停用号（enabled=false）的出口：池子超目标时该摘掉。

    2026-12-29 线上：`zupxzenogljb` 停用后它那条 `…edge-7…:7143` 没人用却在池里
    被每轮白探（探测 age 24min、24h 6 次 CONNECT 503），还占着 UR 名额。
    一个号都没绑的无主出口是有意的备用候选，不算闲置。"""
    bound = {}
    for a in accs:
        bound.setdefault(ekey(a.get("proxy")), []).append(bool(a.get("enabled", True)))
    return [u for u in pool if bound.get(ekey(u)) and not any(bound[ekey(u)])]


def drop_exit(url):
    """把一条出口从池文件里摘掉，并删掉它对应的 UR client（别的任务的除外）。"""
    write_pool([u for u in read_pool() if ekey(u) != ekey(url)])
    orphan = [c[0] for c in ur_clients() if ekey(c[2]) == ekey(url) and not foreign(c[1])]
    if orphan:
        ur_api("/network/remove-clients", {"client_ids": orphan})


def prune_orphans(pool):
    """UR 账号侧只留池子里的出口（计划上限是按 active proxy 算的，留垃圾会挡住增补）。
    例外：description 命中 FOREIGN_PREFIXES 的 client 属于其它消费方，不删。"""
    if not pool:
        return
    keep = {ekey(u) for u in pool}
    orphans = [c[0] for c in ur_clients() if ekey(c[2]) not in keep and not foreign(c[1])]
    if orphans:
        ur_api("/network/remove-clients", {"client_ids": orphans})
        log("  清掉池外 UR client", len(orphans))


def is_vpn_error(msg):
    """上游按出口判 VPN 时的文案（没有错误码，只能认字符串）。"""
    return "not available with a VPN" in msg


def vpn_to_replace(vpn, alive, pool_size):
    """决定 VPN 被拒的出口要不要替换。

    全池同时被判 VPN 多半是账号级封禁，rotate / 换出口都是白花时间；只有至少
    一条别的出口活着（或池子里就这一条，不换就彻底没服务）才当死出口处理。
    """
    if vpn and (alive or pool_size == 1):
        return list(vpn)
    return []


def exit_is_dead(state):
    """网关预检明确失败 → 这条出口死了。state None（没探过 / 旧网关）不算死。"""
    return bool(state) and not state.get("ok")


def account_verdict(fails):
    """账号 checkin 失败串的分类（纯逻辑）：vpn / suspect / fallback / dead。"""
    if not fails:
        return "ok"
    # VPN 拒结是出口级的（2026-12-10 实测：同一条出口上两个号都回这句，
    # 别的出口上的号 200）；但它拿不到错误码，只能按文案认。
    if all(is_vpn_error(e) for e in fails):
        return "vpn"
    if not all(any(k in e for k in EXIT_ERRORS) for e in fails):
        return "suspect"
    if all(any(k in e for k in FALLBACK_ERRORS) for e in fails):
        return "fallback"
    return "dead"


def judge_exit(state, fails):
    """一条出口的最终判定（纯逻辑，selfcheck 覆盖）。返回 (verdict, reason)。

    state 是网关的出口预检结论（None = 没探过 / 旧网关）；fails 是账号 checkin
    的失败串列表（None = 没探账号，例如无主出口）。

    exit-probe 排在最前，这是 2026-12-25 事故的正解：出口预检失败时**账号
    checkin 成功也不能算活** —— 那是网关沿用全局出口走通的。
    """
    if exit_is_dead(state):
        return "exit-probe", (state.get("err") or "")
    if not fails:
        return "alive", ""
    kind = account_verdict(fails)
    if kind == "ok":
        return "alive", ""
    return kind, fails[0][:70]


def find_dead(pool, by_exit):
    snap = exit_snapshot()
    use_exit_api = snap is not None
    states = snap if snap is not None else {}
    if not use_exit_api:
        log("  网关未提供 /admin/api/exits（旧版），按账号 checkin 判活")
    dead, vpn, alive = [], [], 0
    for url in pool:
        label = ekey(url)
        ids = by_exit.get(label, [])[:2]
        st = states.get(label)
        if use_exit_api and st is None:
            # 没有预检结论（从未被探测 / 出口还没分给账号）：让网关立刻探一次。
            # 不这么做，无主出口在容器里永远「活」（旧版 curl_ok 没有 /root/.sk
            # 时直接返回 True）。
            fresh = exit_snapshot(force_label=label, force=True)
            if fresh is None:
                use_exit_api = False
            else:
                states.update(fresh)
                st = fresh.get(label)
        fails = None
        if not exit_is_dead(st):
            if not ids:
                # 无主出口：只认出口预检（有结论才算活）
                verdict, why = judge_exit(st, None)
                if verdict == "alive":
                    log("  活", short(url))
                    alive += 1
                else:
                    log("  死（无预检结论）", short(url))
                    dead.append(url)
                continue
            with ThreadPoolExecutor(max_workers=2) as ex:
                res = list(ex.map(probe_account, ids))
            fails = [e for ok, e in res if not ok]
        verdict, why = judge_exit(st, fails)
        if verdict == "alive":
            log("  活", short(url))
            alive += 1
            continue
        if verdict == "exit-probe":
            log("  死（出口预检）", short(url), why[:70])
            dead.append(url)
            continue
        if verdict == "vpn":
            vpn.append(url)
            log("  VPN 被拒（待定）", short(url))
            continue
        if verdict == "suspect":
            log("  可疑（非出口错误，不动）", short(url), why[:60])
            continue
        if verdict == "fallback":
            log("  直连兜底失败，等 20s 复探", short(url))
            time.sleep(20)
            with ThreadPoolExecutor(max_workers=2) as ex:
                res = list(ex.map(probe_account, ids))
            if all(ok for ok, _ in res):
                log("  复探通过", short(url))
                alive += 1
                continue
        dead.append(url)
        log("  死", short(url), why[:70])

    # 全池出口预检都失败时先确认「全局兜底路径」还通：有账号 checkin 成功才说明
    # 是出口自己坏了；兜底也不通更像整体网络 / 上游故障，此时动池子只会把能用的
    # 出口全清掉（自愈循环反而制造事故）。
    probe_dead = [u for u in dead if exit_is_dead(states.get(ekey(u)))]
    if use_exit_api and dead and alive == 0 and len(probe_dead) == len(dead):
        ids = [aid for u in dead for aid in by_exit.get(ekey(u), [])[:1]]
        if not ids or not any(probe_account(aid)[0] for aid in ids[:3]):
            log("  全池出口预检失败且兜底也不通，疑似整体故障，本轮不动")
            return []
        log("  全池出口预检失败（全局兜底可用），按死出口处理")

    # 全池同时被判 VPN 多半是账号级封禁，此时 rotate / 换出口都是白花时间，
    # 所以只有至少一条别的出口活着（或池子里就这一条，不换就彻底没服务）时，
    # 才把 VPN 被拒的出口当死出口替换。
    if vpn and not vpn_to_replace(vpn, alive, len(pool)):
        for url in vpn:
            log("  全池都被判 VPN，本轮不动", short(url))
    for url in vpn_to_replace(vpn, alive, len(pool)):
        log("  VPN 被拒→按死出口替换", short(url))
        dead.append(url)
    return dead


def selfcheck():
    """纯逻辑自检（不联网）：CI 每次跑，防的是「改出口策略时静默写错一条分支」。"""
    a, b = "http://u:p@host-a:7119", "http://u:p@host-b:7119"
    assert ekey(a) == ekey(a)
    assert ekey(a) != ekey(b)
    # 同一个出口的不同 scheme / 大小写必须归一（同 IP 被当新出口是 12-09 的真 bug）
    assert ekey("HTTPS://u:p@Host-A:7119") == ekey(a), ekey("HTTPS://u:p@Host-A:7119")
    # 带认证的 socks5 池条目与账号里存的 host:port 必须归一（12-21 修的 5 条出口自愈盲区）
    assert ekey("socks5://user:pass@204.143.92.30:5599") == ekey("204.143.92.30:5599")
    assert "pass" not in short("socks5://user:pass@204.143.92.30:5599"), short("socks5://user:pass@204.143.92.30:5599")

    msg = "DeepAI is not available with a VPN"  # 线上原句：带空格、无错误码
    assert is_vpn_error(msg)
    assert not is_vpn_error("auth_required")
    assert not is_vpn_error("not_available")

    assert vpn_to_replace([a], alive=0, pool_size=1) == [a]
    assert vpn_to_replace([a], alive=1, pool_size=3) == [a]
    assert vpn_to_replace([a, b], alive=0, pool_size=2) == []
    assert vpn_to_replace([], alive=2, pool_size=2) == []

    # --- 出口预检优先（2026-12-25 Oxylabs 407 过期：账号能走兜底，出口是死的） ---
    ok_st = {"proxy": "198.65.8.40:6997", "ok": True, "err": ""}
    bad_st = {"proxy": "isp.oxylabs.io:8001", "ok": False,
              "err": "proxy: CONNECT 被拒（HTTP/1.1 407 Unauthorized）"}
    assert exit_is_dead(bad_st) and not exit_is_dead(ok_st) and not exit_is_dead(None)
    # 闲置出口：只绑停用号才算；有启用的号 / 无主出口都不算
    assert idle_exits([a], [{"proxy": "host-a:7119", "enabled": False}]) == [a]
    assert idle_exits([a], [{"proxy": "host-a:7119", "enabled": True}]) == []
    assert idle_exits([a], [{"proxy": "", "enabled": False}]) == []
    assert idle_exits([a, b], [{"proxy": "host-a:7119", "enabled": False},
                              {"proxy": "u:p@host-b:7119", "enabled": True}]) == [a]
    # 事故正解：账号 checkin 成功（经兜底）不能推翻出口预检失败
    assert judge_exit(bad_st, [])[0] == "exit-probe", judge_exit(bad_st, [])
    assert judge_exit(bad_st, None)[0] == "exit-probe"
    assert "407" in judge_exit(bad_st, [])[1]
    # 预检通过 + 账号全成功 = 真活
    assert judge_exit(ok_st, [])[0] == "alive"
    # 无主出口：有 ok 结论才算活；没结论（旧网关）沿用旧口径「活」
    assert judge_exit(ok_st, None)[0] == "alive"
    assert judge_exit(None, None)[0] == "alive"
    # 预检通过但账号失败：按账号侧细分，不动出口
    assert judge_exit(ok_st, [msg])[0] == "vpn"
    assert judge_exit(ok_st, ["上游 401 Unauthorized"])[0] == "suspect"
    assert judge_exit(ok_st, ["dial tcp 31.13.1.1:443: connect: connection refused"])[0] == "fallback"
    assert judge_exit(ok_st, ["not_available"])[0] == "dead"
    # 旧网关（无预检结论）时账号侧判据不变
    assert judge_exit(None, ["not_available"])[0] == "dead"
    assert judge_exit(None, ["unexpected EOF"])[0] == "dead"
    assert judge_exit(None, ["上游 401 Unauthorized"])[0] == "suspect"
    print("pool-heal selfcheck OK")


def main():
    if "--selfcheck" in sys.argv:
        selfcheck()
        return 0
    if not create_lock():
        log("上一轮还在跑，跳过")
        return 0
    try:
        pool, accs = read_pool(), accounts()
        if not pool or not accs:
            log("池/账号读不到", len(pool), len(accs))
            return 0
        by_exit = {}
        for a in accs:
            by_exit.setdefault(ekey(a.get("proxy")), []).append(a["id"])
        log("池", len(pool), "账号", len(accs), "出口", len(by_exit))

        prune_orphans(pool)
        # 池子超过目标才摘闲置出口；剩下是按目标保留的冗余。
        for url in idle_exits(pool, accs):
            if len(pool) <= POOL_TARGET:
                break
            drop_exit(url)
            log("  摘掉闲置出口（只绑停用号）", short(url))
            pool = [u for u in pool if ekey(u) != ekey(url)]
            by_exit.pop(ekey(url), None)
        dead = find_dead(pool, by_exit)
        if not dead:
            log("无需替换")
        else:
            if len(pool) - len(dead) < 1:
                log("警告：全部出口都被判死，本轮只处理头两条，人工介入")
            for url in dead[:MAX_REPLACE]:
                ids = by_exit.get(ekey(url)) or []
                log("  处理", short(url), "号", len(ids))
                if not ids:
                    # 无主死出口：直接从池里摘掉并删 UR client
                    drop_exit(url)
                    log("    已清理无主出口")
                    continue
                try_replace(url, ids)
            log("本轮结束：死", len(dead))
        # 增补必须每轮都跑：只在「有死出口」时补会让池子永久停在不足的状态。
        topup(by_exit)
        return 0
    finally:
        drop_lock()


if __name__ == "__main__":
    sys.exit(main())
