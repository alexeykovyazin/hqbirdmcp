# fbagent bridge (phase 9, extended in phase 11)

fbmcp can proxy the **fbagent** Local API — the loopback HTTP surface of the
co-located HQBird agent service (documented in the fbagent repo,
`docs/API_REFERENCE.md`, release 2.21.0 at the time of writing). This gives
the MCP client governed access to data and operations fbmcp cannot reach
otherwise:

- the **artifact hub**: LWM summaries/raw samples, backup status & size
  snapshots, per-database `metrics` / `index_stats` / `advanced_stats`
  JSONL, `gstat_full` logs, processed traces, perf reports, deadlock
  reports, metadata bundles, disk & filesystem-health records, redacted
  agent config snapshots;
- the agent's **36-job scheduler** (`sweep`, `collect_metadata`,
  `process_traces`, `find_deadlocks`, `sql_script`, …);
- the **frozen engine-control contract** (stop → start → TCP readiness with
  async operations and coalescing) and the Firebird **update** pipeline;
- the API 2.60+ additions: **run-now** documents (`/v1/runs` — list, get,
  cancel behind a run-now job acceptance), the **license** surface
  (GET/PUT `/v1/license`, `/v1/license/request`) and the generic
  **product update** routes (`hqmonitor`, `hqclusternode`, `hqbirdrcm`).

Not bridged (host-dependent, no fbmcp use today): the Linux-only
`replconf/install` and `databases-root` routes (404 on Windows), and the
deprecated `hqmonitor-update/*` aliases (use `products/hqmonitor/update/*`).

The bridge is **additive**: native `fb_*` tools stay; where the two overlap,
the tables below say which side to prefer.

## Configuration (`fbmcp.yaml`)

```yaml
agents:
  - id: fb1
    base_url: http://127.0.0.1:13050   # loopback enforced (see Security)
    token_env: FBMCP_AGENT_TOKEN       # env var NAME; value resolved env-first, keyring fallback
    instance_id: fb1                   # used in /v1/instances/{id} paths; default "fb1"
    timeout_seconds: 130               # poll budget; MUST exceed the agent's restart_timeout_seconds (120)
    tier2_jobs: []                     # extra job names classified Tier 2 by fb_agent_job_run
    allow_non_loopback: false          # keep false (see Security)
```

- The bridge is **disabled** unless at least one agent is configured
  (config validation passes with an empty `agents:` list).
- Exactly one agent → every tool targets it; several → pass `agent: <id>`.
- Token: `FBMCP_AGENT_TOKEN=<the agent's local_api.token>` in the
  environment, or `fbmcpctl secret set FBMCP_AGENT_TOKEN` (OS keyring).
  Never put the token value in the YAML — only the env-var **name**.

## Tool inventory

Per-tool reference (args, tiers, confirmation channels):
[tool-reference.md](tool-reference.md) → section *fbagent bridge*. Summary:

| Tier | Tools |
|---|---|
| 0 (29) | `fb_agent_cluster` (fbagent 3.1.0+), `fb_agent_instances`, `fb_agent_status`, `fb_agent_databases`, `fb_agent_artifact_list`, `fb_agent_artifact_get`, `fb_agent_job_status`, `fb_agent_operation`, `fb_agent_dbaccess`, `fb_agent_dbaccess_check`, `fb_agent_update_status`, `fb_agent_runs`, `fb_agent_license`, `fb_agent_license_request`, `fb_agent_product_update_status`, `fb_agent_discover`, `fb_agent_perf_report`, `fb_agent_backup_config`, `fb_agent_tools_running`, `fb_agent_dba_ops`, `fb_agent_dba_database`, `fb_agent_dba_runs`, `fb_agent_dba_check`, `fb_agent_dba_output`, `fb_agent_rights_targets`, `fb_agent_rights_grantees`, `fb_agent_rights_grid`, `fb_agent_rights_plan`, `fb_agent_rights_runs` (+ `fb_firebird_log`, instance-scoped, agent optional) |
| 1 (11) | `fb_agent_job_run` (dynamic), `fb_agent_dba_run` (dynamic: class of the check), `fb_agent_run_cancel`, `fb_agent_dba_cancel`, `fb_agent_rights_apply` (out of band only), `fb_agent_rights_cancel`, `fb_agent_license_set`, `fb_agent_config_reload`, `fb_agent_pprof`, `fb_agent_cluster_pairing` (dynamic: `status` is Tier 0), `fb_agent_cluster_rcm` (fbagent 3.1.0+) |
| 2 (7) | `fb_agent_restart`, `fb_agent_stop`, `fb_agent_start`, `fb_agent_update_apply`, `fb_agent_product_update_apply`, `fb_agent_register`, `fb_agent_config_set` |

Async agent operations (202 → `operation_id`) are polled internally
(~2 s ticks, bounded by `timeout_seconds`, progress via the job runner);
if the budget runs out the tool returns the `operation_id` and the client
can resume later with Tier-0 `fb_agent_operation`.

## One-time DBA operations

An fbagent with capability `dba_ops` serves `/v1/dba/...`: one-time DBA
actions on its host — shutdown and online, copy, nbackup unlock, online and
exclusive validation, mend, gstat, sweep, ICU fix, history cleanup, the
database properties, trace sessions, limbo transactions, the stop of a
Firebird tool or of a gbak. The database is named by its full path as the
agent knows it.

1. `fb_agent_dba_ops` lists the operations, their class and parameters;
   `fb_agent_dba_database` shows the state of a database;
   `fb_agent_tools_running` shows the Firebird tools that run now.
2. `fb_agent_dba_check` (Tier 0) shows the check lines and the exact
   commands (passwords masked). It changes nothing.
3. `fb_agent_dba_run` calls the check itself and takes the tier from its
   class: `read`/`normal` Tier 1, `disruptive` Tier 2 (window on `db`),
   `destructive` Tier 3 (disabled), `critical` refused — Firebird stop,
   start and restart stay with `fb_agent_stop`/`start`/`restart`.
4. `fb_agent_dba_runs` and `fb_agent_dba_output` follow the run;
   `fb_agent_dba_cancel` (Tier 1) stops it.

## Users, roles and rights

The agent can change the roles, the membership and the rights on objects
in one database or in a group of them (`/v1/db-rights/...`; the agent key
`dba_ops.allow_rights` switches the changes on). A change has two steps.

1. `fb_agent_rights_targets` lists the databases, the group jobs and the
   security databases. `fb_agent_rights_grantees` and
   `fb_agent_rights_grid` show what is granted now.
2. `fb_agent_rights_plan` (Tier 0) asks the agent for a plan. A plan
   changes no database: the agent reads every database of the group,
   works out the exact statements for each one and stores them for 30
   minutes. A database that cannot take the change is `blocked`, with the
   reason.
3. `fb_agent_rights_apply` runs a stored plan. **A person approves it out
   of band** (the tray or `fbmcp ctl approve`), for every identity: the
   reply has no token and `fb_confirm` cannot approve it. No maintenance
   window is needed, because a GRANT stops nothing. The approver sees the
   databases and the exact statements. The agent checks every database
   again before it changes it; a database that changed since the plan is
   left as it is (`changed`).
4. `fb_agent_rights_runs` follows the run; `fb_agent_rights_cancel`
   (Tier 1) stops it between two databases.

`fb_grant`, `fb_revoke` and `fb_role_create` stay: they work on one
registry database over SQL, with the in-band confirmation of Tier 1.

## Phase 11: discovery, logs, perf reports, job settings

**Discover and register.** `fb_agent_discover` (Tier 0) reads the Windows
service registry (`HQbirdFBAgent-*` → `--run <agent_config.json>`) or, on Linux,
the systemd units whose ExecStart runs `fbagent --run <config>` (listen line
from the journal when the config is not readable), derives
`base_url` and `instance_id` by the agent's own listen rule, and never reads
tokens. Per candidate it prints the two follow-up steps:

1. The operator stores the agent's `local_api.token` under the suggested
   name: `fbmcpctl secret set FBMCP_AGENT_TOKEN_P<port>` (never harvested
   by fbmcp, never typed into chat).
2. `fb_agent_register` (Tier 2, OOB) appends the `agents:` entry, reloads
   the kernel config and checks the identity via `GET /v1/instances`.

**Diagnostics reads (Tier 0).** `fb_firebird_log` reads the live
`firebird.log` through the Services API (no agent needed);
`archived=true` lists the agent's rotated copies (the agent API serves
names only). `fb_agent_perf_report` returns the newest trace performance
report or deadlock report. `fb_agent_backup_config` shows job-family
settings from the newest config snapshot, secrets masked.

**Config writes (ADR-037).** `fb_agent_config_set` (Tier 2, OOB) composes
a whole config from the live `agent_config.json`, writes
`agent_config_pending_<UTC>.json` beside it and calls
`POST /v1/config/reload` — the agent validates, backs up, installs and
rolls back. It needs `config_path` on the `agents:` entry and **read
access to the live file** (plus create rights on its directory). That
file holds the agent token and Firebird credentials, so granting access
is an explicit operator decision:

```powershell
icacls C:\HQbird\fbagent-p3055\agent_config.json /grant "<fbmcp account>:R"
icacls C:\HQbird\fbagent-p3055 /grant "<fbmcp account>:(AD,WD)"
```

Without it the tool refuses with this instruction; use HQ Monitor instead.

**Engine control (RCM contract).** `fb_agent_restart`/`stop`/`start` run a
preflight (`GET /v1/instances/{id}`: instance id match, state not
`unknown`), send `{requested_by, reason, coalesce:true, timeout_sec}`,
retry once on Windows error 1056, wait for the instance (never re-issue)
when the agent reports `work_continues`, and post-check state plus a TCP
probe on the Firebird port. When hqclusternode is installed, the call is
refused unless `args.cluster_override=true`: the node owns restarts
(restart window, `pending_restart`).
## Governance

- Tier 0 needs no confirmation; Tier 1 confirms in-band
  (`fb_confirm` + token); Tier 2 requires an open maintenance window and
  **out-of-band** approval (`fbmcpctl approve` / tray), identical to
  `fb_service_restart`.
- The **`db` argument** (a registry database id) is the audit key on every
  bridge tool and the **window key** for Tier-2 tools: open the window
  against a co-located registry database (`fb_window_open`), then pass the
  same `db` to the bridge tool. On multi-instance hosts this proves
  "downtime authorized on this host", not per-instance intent — the same
  trust level as `fb_service_restart`.
- `fb_agent_job_run` is Tier 1 with a **dynamic tier** (same mechanism as
  `fb_write`): the hot-list families `restore`, `sql_script`, `vbackup`,
  `grpvbackup`, `nbackup_dump`, `grpnbackup_dump` (plus per-agent
  `tier2_jobs`) classify as Tier 2.
- **Double governance:** the fbmcp gate approves the *request*; execution
  happens inside the agent under the agent's own scheduler and policy.
  fbmcp's audit records who requested what; the agent's logs record the
  execution. Do not assume fbmcp policy constrains agent-side execution.
- `requested_by` on every run/engine/update request is filled with the
  confirming identity — the agent side shows who drove it.

## Which side to use (overlap matrix)

| Want | Use |
|---|---|
| Agent artifacts (LWM, gstat-full, per-db metrics/index stats, traces, deadlocks, metadata) | bridge only |
| Agent scheduler jobs (36 families) | `fb_agent_job_run` |
| Engine service control | `fb_service_start`/`stop`/`restart` for direct SCM control of a registry instance; `fb_agent_restart`/`stop`/`start` when the agent owns supervision (frozen contract, coalescing) |
| Sweeps/backups/SQL on a registry database | native `fb_*` tools — governed end-to-end by fbmcp |

## Security

- **Loopback only.** The agent rejects non-loopback binds, and fbmcp
  config validation enforces a loopback `base_url` unless
  `allow_non_loopback: true` is set explicitly (not recommended).
- **SSRF stance:** `base_url` comes only from `fbmcp.yaml`; no tool accepts
  a host/URL argument. Artifact scopes/paths are validated client-side
  (no separators or `..` in database folder keys), mirroring the agent's
  own pathguard.
- The Bearer token never appears in config files, tool output, or audit
  detail (audit scrubbing drops `token`-keyed fields).
- The chaos harness strips `agents:` from its derived config — a killed
  kernel can never resurrect into a live-agent call.

## Error mapping

The agent's error envelope maps onto fbmcp's structured error codes
(`errdoc`); the agent's own code and message ride along in the text:

| Agent response | fbmcp code |
|---|---|
| transport failure | `agent-unreachable` |
| 401 | `agent-auth` (check `token_env`) |
| 404 / `not_found` | `agent-not-found` |
| 400/405 / `denied` | `agent-remote-denied` |
| 503 / `unavailable` | `agent-unavailable` (feature not wired on the agent) |
| 5xx / `service_error` | `agent-remote-error` |
| operation `error.code=timeout` / poll deadline | `agent-timeout` (poll later with `fb_agent_operation`) |
| 413 / `payload_too_large` | `agent-payload-too-large` (retry with `tail=`) |

## Troubleshooting

| Symptom | Likely cause |
|---|---|
| "no agent configured" | no `agents:` entry in `fbmcp.yaml` (bridge disabled by default) |
| `agent-auth` on every call | token mismatch: env/keyring value ≠ agent's `local_api.token` |
| `agent-unreachable` | agent not running, `local_api.enabled: false`, or wrong port (default listen is `127.0.0.1:(10000 + firebird.port)` → 13050 for 3050) |
| `agent-unavailable` on artifacts | the agent's `data_path`/collector has not produced the artifact yet |
| Tier-2 tool always "no open maintenance window" | the window must be opened for the **same `db`** you pass to the tool |
| `agent-timeout` on restarts | `agents[].timeout_seconds` ≤ the agent's `restart_timeout_seconds`; raise it |

## Local lab (this dev host)

Five agents run on this host: `C:\HQbird\fbagent-p3053/54/55/56/65`
(services `HQbirdFBAgent-p<port>`, Local API `127.0.0.1:1<port>`). The
p3055 agent has **instance_id `honor2025261022-p3055`** (not the `fb1`
default — every instance-scoped call 404s without it; `fb_agent_discover`
reports it). It supervises the FB5 instance
(`FirebirdServerHQBirdInstanceFB5`, port 3055) that the soak kernel
attaches to, so Tier-2 engine tools are opt-in and coordinated.

Run the live suites (`go test ./...` runs them green-skipped without env):

```bash
FBMCP_AGENT_TOKEN=<local_api.token> FBMCP_AGENT_LIVE=1   go test ./cmd/fbmcp -run AgentLive -v          # full Tier A matrix
FBMCP_AGENT_TOKEN=<...> FBMCP_AGENT_LIVE=1   go test ./internal/agentapi -run TestLive -v   # client-level, GET-only
```

Tier B adds `FBMCP_AGENT_LIVE_EXTENDED=1` (CPU-sampled pprof, lwm job
triggers); Tier C adds `FBMCP_AGENT_LIVE_ENGINE=yes-restart-fb5`
(**restarts/stops the FB5 service** — pause `fbmcp-soak-week` first; the
suite skips itself when the agent reports an update in progress). Suite
design, fixtures, and safety model: `phase9_live_test_plan.md` (AIDBA root).

## Tests

- `internal/agentapi`: httptest fixtures for the full error mapping, the
  202 → poll lifecycle, artifact guards, and coalescing shapes
  (`go test ./internal/agentapi/`).
- `cmd/fbmcp` (`TestAgent*`): config resolution, gate paths (Tier-1 token,
  Tier-2 window denial, hot-list escalation, `tier2_jobs` override),
  executor polling against the stub, and one MCP end-to-end call.
- Live: `FBMCP_AGENT_LIVE=1` plus `FBMCP_AGENT_LIVE_URL` /
  `FBMCP_AGENT_LIVE_TOKEN_ENV` runs the read suite against a real agent
  (phase 9M).
