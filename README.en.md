<div align="center">

<img src="docs/assets/logo.png" alt="DeepAICode2API" width="128" height="128">

# DeepAICode2API

A reverse-engineered **Go gateway** for the upstream model service behind the local
**DeepAI Code desktop app**, speaking both the **OpenAI and Anthropic protocols**.

It reuses the API key the desktop app writes after sign-in, so no separate key is needed.
It is pure Go standard library, ships as a single ~10 MB binary, and has zero external
dependencies.

> Version facts (client version, protocol lane, model count) are maintained in the Chinese
> docs first; if the two disagree, **[中文 README](README.md) is the source of truth**.

**[中文](README.md) / English**

[![ci](https://github.com/2951461586/DeepAICode2API/actions/workflows/ci.yml/badge.svg)](https://github.com/2951461586/DeepAICode2API/actions/workflows/ci.yml) [![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)](https://go.dev) [![deps](https://img.shields.io/badge/deps-0%20(stdlib)-00ADD8)](go.mod) [![tests](https://img.shields.io/badge/tests-706%20tests-brightgreen)](https://github.com/2951461586/DeepAICode2API/actions/workflows/ci.yml)
[![protocol](https://img.shields.io/badge/protocol-OpenAI%20%7C%20Anthropic-6b4fbb)](#3-endpoint-reference) [![docker](https://img.shields.io/badge/docker-ready-2496ED?logo=docker&logoColor=white)](docker-compose.yml) [![License](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![Ask DeepWiki](https://img.shields.io/badge/Ask%20DeepWiki-blue.svg?labelColor=000000&logo=data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAACAAAAAgCAYAAABzenr0AAAACXBIWXMAAAPoAAAD6AG1e1JrAAACIUlEQVRYw+2XP2gUQRTGv7d3JhYWQawkIBaCVWzETos0gmAnVoKNTSoLK0E7EQQrC20sBVFBtLPQRgTBtBaKjYgIQUSxiJq7fT+LvCGPJZdNLt4dQj5Y3u7sznzfzLw/s9IO/icANiniCujEfWdsQgBLxAbsbraPZcmBfcAt4DNwKQsZNfEUsAB8YRV12LfA6ZHuedg7AO7ed/c+UBcbQhbiu+6wXIM6EnZWkszMJe2Ke0n6I2la0v51hFeSMLN6OwIK6jJwEBdUYb2MAxRSz6sY4geiahFgLe1Hwq6YWe3us8AN4FQQU4QM64SPY69Xyr43fADgNjAPXHb3peSsD4FDQ0VLEjAHvIhBPS6AHvA1bBO9JPAXcHFbIRtJ5yzwIQZ9CZwAusDJENIkLqsG8DpNyIZJwSUk9wLHgakcesC1JCCjiHm1kYDNOEjptCxpSVK/8f73OFLxPLAYM3oCzEX7MXf/lJbc/8kWpA4HgQdpYI9IWAbeh83whi84cHXL+58EPBoQhnmm94EzwE3gZ2p/Dhzdbhg+TaRr01x7ftb4/jBwFzjXrCvDpmLW9crVLNeR9CaapoGemb2TdCERW1tNaBNQ8jktwmozqwtpqRNtdWAjARYk39IS12ZWRX7vmJmA71nQZgi36gN7gCvAj5xc3P0jcH7kx7Ik5IC73wsh14GZsZySow5002l4Jr0b6+m4eSyvpAn8lEzsx2QHo8RfUrlN+uPq4ksAAAAASUVORK5CYII=)](https://deepwiki.com/2951461586/DeepAICode2API)

</div>

| Capability | Details |
| --- | --- |
| Dual protocol | OpenAI `/v1/chat/completions`, `/v1/responses`; Anthropic `/v1/messages` |
| Protocol alignment | Lane 10 + `X-DeepAI-Code-Instance` + `/theos` check-in; distinguishes `social_login_required` / `machine_required` / `lane_version_unsupported` |
| Account-pool governance | Group round-robin, failover, capacity backoff, per-account quota scheduling, automatic skip of policy-blocked accounts |
| Account onboarding | Browser sign-in (Google / Apple / email+password), desktop credential import, manual API key; pool entry assigns a machine fingerprint and a proxy automatically |
| Console | Single embedded page: accounts / keys / logs / stats / settings |
| Security | Key auth, admin password, same-origin write protection, optional AES-256-GCM state-file encryption |
| Regression suite | 706 top-level tests (+ 51 `t.Run` subtests) / 22.8k lines of tests; `go test -race` + gofmt / vet / reverse-dep boundary / 22-package coverage gate / build / vulncheck all green; plus front-end syntax and console smoke checks |

```text
┌──────────────┐  /v1/chat/completions   ┌────────────────┐   Api-Key + Theos headers   ┌─────────────────────────────┐
│ OpenAI SDK   │  /v1/responses          │ DeepAICode2API │  X-DeepAI-Code-Machine      │ https://api.deepai.org      │
│ Claude Code  │  /v1/messages           │   (gateway)    │ ──────────────────────────▶ │ /deepai_code/chat/completions│
│ pi / Cline   │  /v1/models             │                │ ◀────────────────────────── │ /deepai_code/responses      │
└──────────────┘  SSE streaming / JSON   └───────┬────────┘      OpenAI-compatible SSE  └─────────────────────────────┘
                                                 │ read automatically
                                                 ▼
                          ~/.deepai-code/userdata/secrets/deepai-account.bin
                          {"apiKey":"…","username":"…","isPro":false}
```

## Quick start

```bash
# 1) Build (outputs to bin/; or just: go build -o deepaicode2api.exe .)
make build

# 2) Start it (imports desktop credentials and pulls the model catalog automatically)
./bin/deepaicode2api

# 3) Open the console
#    http://127.0.0.1:10087/

# 4) Add an account (console)
#    "Browser sign-in" logs into upstream with Google / Apple / email+password;
#    you can also "Import local desktop" or "Manual API key"
```

> **`.env` is now loaded by the gateway at startup** (previously only lazily on some paths, so a
> `DEEPAI2API_MASTER_KEY` written there did not apply to the main process).
> The state file holds upstream API keys and account passwords; on Windows `0600` sets no ACL, so
> enable encryption on the first deployment. **Stop the running gateway first**, then:

```bash
printf 'DEEPAI2API_MASTER_KEY=%s\n' "$(openssl rand -hex 32)" >> .env
./bin/deepaicode2api -seal -yes   # seal existing plaintext (including append-only history logs)
./bin/deepaicode2api              # every later save is encrypted automatically
```

`-seal` prints a key fingerprint (first 8 chars of sha256) for verification and checks that no file
still contains plaintext. **Keep the master key together with your backups; losing it makes the
pool unrecoverable.** If you only set the env var without running `-seal`, the main file is rewritten
as ciphertext on the next save, but historical log lines stay plaintext (readers accept mixed
formats and will not error).

Sample startup log:

```text
state file: …/deepaicode2api-data.json
machine fingerprint: a1b2c3d4e5f6… (used by upstream for the daily free Theos)
imported account desktop-… (~/.deepai-code/userdata/secrets/deepai-account.bin)
model catalog updated: 35 models, default nemotron-3.5-lightning-free
DeepAICode2API dev started: http://127.0.0.1:10087/
```

### Call examples

```bash
# OpenAI style
curl http://127.0.0.1:10087/v1/chat/completions \
  -H 'Content-Type: application/json' \
  -d '{"model":"nemotron-3.5-lightning-free","messages":[{"role":"user","content":"hi"}]}'

# Streaming
curl -N http://127.0.0.1:10087/v1/chat/completions \
  -H 'Content-Type: application/json' \
  -d '{"model":"nemotron-3.5-lightning-free","messages":[{"role":"user","content":"hi"}],"stream":true}'
```

Python OpenAI SDK:

```python
from openai import OpenAI
client = OpenAI(base_url="http://127.0.0.1:10087/v1", api_key="sk-...")
print(client.chat.completions.create(
    model="nemotron-3.5-lightning-free",
    messages=[{"role": "user", "content": "hello"}],
).choices[0].message.content)
```

---

## Endpoint summary

All three protocol surfaces share one account pool. Full request/response fields, error codes and
reproduction commands: [docs/api.md](docs/api.md) (protocol details and measured evidence:
[docs/protocol.md](docs/protocol.md), [docs/recon.md](docs/recon.md)).

| Endpoint | What it is |
| --- | --- |
| `POST /v1/chat/completions` | OpenAI Chat compatible; `stream=true` uses SSE |
| `POST /v1/responses` | OpenAI Responses compatible (with server-side history replay) |
| `POST /v1/messages` | Anthropic Messages compatible (Claude Code works as-is) |
| `GET /v1/models` | Upstream model catalog (cached + aliased, with `free` / Theos fields) |
| `GET /healthz` · `GET /health` · `GET /metrics` | Liveness / pool summary / Prometheus metrics |
| `/console` and `/admin/api/*` | Embedded console and admin API (admin password required) |

---

## Architecture and layout

```text
main.go                     wiring: flags → storage → routes → signals (no business logic)
tasks.go                    background tasks: persistence / catalog refresh / quota guardian / check-in warming + import and seal commands
env.go                      flag and environment parsing (defaults centralized; see §5)
cmd/probe/                  diagnostic tool (validate credentials, catalog, quota, and one-shot inference)
internal/model/             core domain models and protocol constants (Account / Model / Allowance / lane & error codes)
internal/configenv/         unified env parsing helpers (Or / Int / PositiveInt / Bool)
internal/envfile/           .env loading (effective at startup)
internal/jsonx/             lenient JSON accessors
internal/logx/              redirects stdlib log output to JSONL (`slog`)
internal/machine/           cross-platform machine fingerprint collection (SMBIOS / MachineGuid / IOPlatformUUID)
internal/sse/               pure SSE frame reader and writer
internal/httpx/             pure HTTP helpers and middleware (JSON responses / error envelope / decode / gzip / ETag)
internal/proxy/             proxy pool (parse / round-robin / masked labels / file loading / egress cooldown health)
internal/credimport/        desktop credential import, manual API key, and registration account builders
internal/deepai/            upstream client (client / lane / endpoints / oauth / checkin / proof / pkce / aliases)
internal/registry/          model catalog resolution and aliases
internal/pool/              pure account-selection policy (group round-robin / quota checks / cooldowns); no Store dep
internal/accountview/       account list filtering, sorting, and pagination projection
internal/store/             state persistence (store_open / accounts / keys / models / telemetry / settings / reseal / state_seal)
internal/poolsvc/           pool runtime service (concurrency slots / probe dedupe / session stickiness / re-probe / warm-up)
internal/guard/             security guards (per-key rate limiter, admin brute-force backoff, CORS / same-origin checks)
internal/observe/           observability (in-process histograms, Prometheus /metrics exposition, access-log middleware)
internal/respstate/         /v1/responses server-side history cache & budgets (history / replay / truncate / budget)
internal/gateway/           protocol translation (Anthropic ⇄ Chat / Responses ⇄ Chat / usage parsing); zero HTTP/deepai deps
internal/server/            HTTP routes, streaming I/O, console admin APIs (assembly layer)
  ├─ server.go / request.go / upstream.go / upstream_policy.go / lane.go / shape.go / bodycap.go
  ├─ chat.go / anthropic.go / responses.go / responses_stream.go / stream.go / idle.go / extensions.go
  ├─ admin.go / admin_api.go / admin_accounts.go / admin_actions.go / login.go / version.go
  ├─ proxyhealth.go / assignpool.go / warmcheckin.go / reqlog.go / observability.go / web.go
  └─ web/                   console static asset package (assets.go: go:embed + ETag + CSP)
       ├─ index.html / login.html / style.css / favicon.ico / apple-touch-icon.png
       ├─ js/app.js / events.js / overview.js / api.js / actions.js / oauth.js / settings-form.js
       ├─ js/dom.js / dialog.js / ui.js / theme.js / theme-boot.js / pager.js / table.js / state.js / format.js / version.js / login.js
       ├─ js/i18n.js + js/i18n/ (core.js / dict-shell.js / dict-pages.js)
       └─ js/render/        four table/form render modules: accounts / keys / logs / settings
scripts/                    CI gates, release/deploy helpers, bench & diagnostics (see scripts/README.md)
```

Layering principles:

- **`model` / `httpx` / `sse` / `machine` / `configenv` / `jsonx` / `logx`** are zero-internal-dependency leaf packages;
- **`deepai`** handles only the upstream wire protocol (paths, headers, proof, check-in, error semantics) and knows nothing about the pool;
- **`store`** handles persistence and settings normalization/validation, while **`pool` / `poolsvc`** own account selection and runtime slots;
- **`gateway` / `respstate` / `guard` / `observe`** are independently testable and must never import `internal/server` (enforced by `scripts/lint.sh` and CI).

---

## Documentation map

The deep-dive documents are **Chinese only** (they are updated several times a week against live
upstream behaviour; maintaining a second full translation is what made the previous 1,000-line
README drift out of sync). Status column: `maintained` = matches current code; `history` = kept for
the record.

| File | Contents | Status |
| --- | --- | --- |
| [docs/protocol.md](docs/protocol.md) | Wire protocol essentials: endpoints, headers, lane, machine fingerprint | maintained |
| [docs/models.md](docs/models.md) | Model catalog snapshot: free / paid, context, Theos | maintained |
| [docs/api.md](docs/api.md) | Full endpoint reference (OpenAI / Anthropic / DeepAI extensions / admin) | maintained |
| [docs/config.md](docs/config.md) | All flags and environment variables + diagnostic tools | maintained |
| [docs/pool.md](docs/pool.md) | Onboarding, grouping, proxy pool, machine fingerprint, quota re-probe, acceptance | maintained |
| [docs/console.md](docs/console.md) | Console pages and cache-hit accounting | maintained |
| [docs/deploy.md](docs/deploy.md) | Docker / GHCR / workstation image swap / versioning and releases | maintained |
| [docs/limitations.md](docs/limitations.md) | Limitations, notes and **known pitfalls** (read before changing code) | maintained |
| [docs/recon.md](docs/recon.md) | Reverse-engineering evidence: endpoints, headers, error semantics | maintained |
| [docs/changes.md](docs/changes.md) | Change-log index (entries split into per-version files) | maintained |
| [docs/lessons.md](docs/lessons.md) | Engineering rules distilled from load tests, plus a pre-change checklist | maintained |
| [docs/performance.md](docs/performance.md) | Load-test data and optimisation plan | maintained (data snapshot 2026-11-10) |
| [docs/pi-lens.md](docs/pi-lens.md) | pi-lens configuration for this repo | maintained |
| [docs/server-split-plan.md](docs/server-split-plan.md) | `internal/server` split plan (PR-1–PR-4, implemented) | history |
| `docs/model-fingerprint-*.md` | Model fingerprint snapshots | history |
| [docs/optimization-plan.md](docs/optimization-plan.md) · [-r2](docs/optimization-plan-r2.md) | First/second scan optimisation plans | history: implemented |
| `.env.example` | Every configurable knob with comments | maintained |
| `Makefile` | `make build / test / test-race / lint / cover` | maintained |

---

## License

MIT. This project only replicates the call path of an already-signed-in local client; please observe
DeepAI's terms of service.

> **The client's own declaration (added in 0.3.43, still present in 0.3.44 / 0.3.45 / 0.3.47 / 0.3.48 / 0.3.50 / 0.3.52 / 0.3.53 / 0.3.54 / 0.3.55 / 0.3.56 / 0.3.57 / 0.3.58 / 0.3.59 / 0.3.60, and extended in 0.3.52 to cover the `--attest` helper)**: in
> `server.asar`'s `src/deepai/api.ts`, next to the lane header and check-in, a comment cites DeepAI
> ToS §4 and states explicitly that these headers and the check-in exist for "DeepAI Code app
> self-identification" and **must not be copied into other clients**. This project only reuses the
> existing path of an already-signed-in local client, for its own accounts, and does not distribute
> or operate it on others' behalf; if you want to use these headers elsewhere, confirm permission
> yourself first.

> **Logo exception**: `docs/assets/logo.png` / `logo.ico` are extracted from the DeepAI Code desktop
> app's own icon (`apps/desktop/prod-resources/icon.png` inside `resources/app.asar`). Copyright
> remains with its owner and is **outside the MIT license**; it is used here solely to identify which
> upstream client this gateway targets. Confirm permission or replace the icon before redistributing.
