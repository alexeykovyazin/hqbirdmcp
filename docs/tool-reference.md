# fbmcp MCP tool reference

Catalog of tools the server advertises. Source of truth is `toolMeta` in [`cmd/fbmcp/main.go`](../cmd/fbmcp/main.go). This file is honesty-linted (C15): every `fb_*` name here must exist, and every `toolMeta` name must appear here.

Examples use instance ids **`fb3`**, **`fb4`**, **`fb5`** and database ids **`spike3`**, **`spike4`**, **`spike5`** (the dev host). Tools take a registry id (`db` or `instance`), never a file path or connection string.

A client sees only the tools it can use. The tool list hides Tier 3, tools above the identity's max tier, `fb_confirm` / `fb_cancel` for a read-only identity, the fbagent tools while `agents:` is empty (`fb_agent_discover` and `fb_agent_register` stay), the migration tools while no database has `migrations_dir`, and the cluster tools while there is no `rcm:` section. A direct call to a hidden tool gets a clear refusal. `fb_demo_write` is registered only with `FBMCP_DEMO_TOOLS=1`.

## How confirmation works

| Tier | Meaning | How to confirm |
|---|---|---|
| 0 | Read / gate entry | No confirm |
| 1 | Mutation | In-band: `fb_confirm` with `request_id` + token from the pending statement |
| 2 | High impact | **Out-of-band only:** the tray, or `fbmcpctl approve <request_id>` on the server |
| 3 | Critical | Compiled in, **disabled** (`fb_db_drop`) |

Gated tools (tier ≥ 1) also accept `mode`: `preview` (impact text only) or `execute` (default → pending action). Nested parameters go in `args`.

Async work returns a job id; poll with `fb_job_status`.

## Live config (`fbmcp.yaml`)

The kernel applies YAML in-process ([ADR-012](decisions/ADR-012-config-reload.md)). Claude and extra stdio clients keep the same D8 kernel; they do not restart. `fb_db_list` / `fb_db_health` see new ids after apply.

| Trigger | When |
|---|---|
| File watcher | Hand-edits of `fbmcp.yaml` (directory watch, ~400ms debounce). Identical content is a no-op. |
| `fb_config_reload` | Explicit apply. Use after rotating TLS cert/key **files** when the YAML paths are unchanged (bytes are not watched). |
| `fb_db_register` | After out-of-band confirm writes YAML (add-only; no Claude/process restart). |

Reload drains only affected database/instance ids (running jobs, traces, matching pending actions, then `CloseDB`). Add-only and `retention.keep_days` skip drain. Timeout 30s or a refuse keeps the old snapshot.

Refused: `state.dir` change; ADR-022 (loopback bind, missing cert/key, zero identities); duplicate database paths.

`fb_db_create` copies a file only. To manage the new file, add a `databases:` entry and let the watcher or `fb_config_reload` pick it up.

---

## Kernel / session

| Tool | Tier | Args | What it does |
|---|---|---|---|
| `fb_ping` | 0 | — | Liveness: `pong`, `server_name`, caller identity and its max tier |
| `fb_db_list` | 0 | — | Registered databases + online/offline |
| `fb_db_health` | 0 | `db` | Probe one registry id |
| `fb_confirm` | 0 | `request_id`, `token` | Confirm a **Tier 1** pending action (Tier ≥ 2 is rejected in-band) |
| `fb_cancel` | 0 | `request_id` | Cancel a pending action or a job |
| `fb_job_status` | 0 | `job_id` | Job state / progress |
| `fb_config_reload` | 0 | — | Re-read `fbmcp.yaml` and apply to the live kernel (no Claude/process restart) |
| `fb_demo_write` | 1 | `db` | Demo gate path; **no real mutation**; listed only with `FBMCP_DEMO_TOOLS=1` |

---

## Read / inspect (Tier 0)

| Tool | Args | What it does |
|---|---|---|
| `fb_info` | `db` | Engine version, ODS, dialect, page size, RO / Forced Writes |
| `fb_connected_dbs` | `instance` | Active databases on that instance via Services API; maps paths back to managed `db` ids when possible |
| `fb_sessions` | `db` | Attachments (user, address, state) + running statements |
| `fb_transactions` | `db` | OIT / OAT / OST / Next and gap sizes |
| `fb_analyze_query` | `db`, `query`, optional `explain` | Access plan (read-only; 60s / output cap) |
| `fb_index_advice` | `db`, `query`, optional `recheck_of` (advisory id) | Plan analysis (C.2): finds **natural (full) table scans** with sargable predicates and proposes `CREATE INDEX` DDL with an estimate-only benefit (Firebird cannot simulate an uncreated index; assumed distinctness, labeled as such). Conservative: subqueries, `OR`, ambiguous columns and function-wrapped predicates yield "no advice" with a reason. **DDL is never applied here** — run it via `fb_write`. Existing indexes with the same leading columns suppress the advice. `recheck_of` re-plans a previously advised query and reports which scans were resolved |
| `fb_query` | `db`, `sql`, optional `max_rows` (default 100, max 1000) | **Default for reads.** One `SELECT` / `WITH…SELECT` / `EXECUTE PROCEDURE` on an engine-enforced **read-only transaction** (RO-user pool) — no confirmation. Returns rows, the statement's access plan and execution statistics (per-table on FB 5+). An `EXECUTE PROCEDURE` the engine refuses on the RO transaction is routed into `fb_write`'s gated flow (confirmation still required). Every call — ok / error / fallback / denied — is logged to `<state.dir>/query-log.jsonl` (NDJSON: query, params, plan, stats, per-table stats). Successful results additionally carry typed `columns` (`{name, type}`), a `result_id`, and `_meta.ui.resourceUri` → the **result grid** resource (see [grid.md](grid.md)) |
| `fb_query_check` | `db`, `sql` | **Compile-only draft validation** (phase 10): prepares the statement on the read-only transaction and closes it — the statement is **never executed** (no rows touched, no procedure bodies run). Returns `kind` (select/procedure) + `bind_params`; compile errors carry a structured `{code, hint, remediation}` envelope (`sql-compile`, `sql-object-missing`). Column names/types are a post-execute fact — `fb_query` reports them. Validate AI-built drafts here before `fb_query` (query-builder playbook) |
| `fb_index_stats` | `db` | Index stats + unused/duplicate advisories |
| `fb_gstat` | `db`, optional `mode` (header\|records, default header), `tables` (records: restrict analysis), `system` | Raw `gstat` output (ADR-003 subprocess route): header page dump (`-h`, no auth, works without a running server) or record/index statistics (`-r`, authenticated), optionally limited to specific tables |
| `fb_schema_list` | `db` | User tables / views / procedures / triggers |
| `fb_describe` | `db`, `table` | Columns, types, nullability |
| `fb_activity_sample` | `db`, `seconds` (1–30) | MON$ IO / record-stat deltas |
| `fb_effective_access` | `db`, `user` | Object privileges for a user/role (cap 200; no role expansion) |
| `fb_trace_list` | `db` | Engine traces + traces this server started |
| `fb_service_status` | `instance` | OS Firebird service status (read-only) |
| `fb_config_get` | `instance`, optional `param` | Read `firebird.conf` registry keys |
| `fb_config_diff` | `instance` | Diff vs registry defaults; flags restart-required |
| `fb_schedule_list` | `db` | Durable schedule grants |
| `fb_lwmonitoring` | `instance`, optional `query` (1-4, default 1), `db` (required for levels 2-4) | HQBird lightweight monitoring (`isc_action_svc_lwmonitoring` via `fbsvcmgr`, ADR-028) — DB/attachment/transaction counts without MON$ table overhead; all Firebird versions |

Min Firebird 2.5 for the MON$-backed reads (`fb_info` … `fb_activity_sample`).

`fb_query` notes: writes are refused twice — the read-only transaction (engine TPB) and the RO user's grants. A PSQL `IN AUTONOMOUS TRANSACTION` block does not inherit the read-only TPB but still executes as the RO user, so privileges gate it; verify `ro_user` holds no write grants via `fb_effective_access`. Bind parameters are not supported — send literal SQL; tool arguments (`max_rows`) are what the query log records as `params`. Heavy reads are bounded by the row cap (1000), 4 KiB value truncation, and a 30 s statement timeout.

---

## Discovery / registration

| Tool | Tier | Args | What it does |
|---|---|---|---|
| `fb_db_register` | 2 | `instance`, `path`, optional `db` + per-db overrides (`backup_dir`, `work_dir`, `ro_user`, `ro_secret_env`, `admin_user`, `admin_secret_env`) | Persist a discovered database into `fbmcp.yaml`; applied live after **OOB** confirm |

Typical path: `fb_connected_dbs` → `fb_db_register` (`mode=preview` then `execute`) → `fbmcpctl approve` → `fb_db_list`.

---

## Backup, restore, housekeeping

| Tool | Tier | Args | What it does |
|---|---|---|---|
| `fb_backup_start` | 1 | `db`, optional `args.parallel_workers` (1-64) | Full gbak into `backup_dir`; catalog **unverified**. `parallel_workers` is HQBird/FB5 multi-thread backup (native driver support, all versions) |
| `fb_backup_nbackup` | 1 | `db`, `args.level` 0\|1\|2 | Incremental nbackup; level N needs catalog level N−1. No parallel-workers support (page-copy based) |
| `fb_restore_test` | 1 | `db`, optional `args.parallel_workers` (1-64), `args.no_matviews` (bool, FB 5.0+) | Restore newest backup into **work dir**; never touches the source DB; marks catalog verified. `parallel_workers` speeds up index creation during restore. `no_matviews` skips materialized-view refresh via the gbak CLI fallback (the driver has no Services-API field) |
| `fb_restore_replace` | 2 | `db`, optional `args.no_matviews` (bool, FB 5.0+) | In-place replace from newest backup (`.pre-restore` + `CloseDB`). Needs open window + verified backup &lt; 24h. **OOB only.** Cannot be scheduled |
| `fb_retention_run` | 1 | `db`, `args.keep_days`, `args.dry_run` (default **true**) | Delete only catalog-verified artifacts past keep days. `keep_days=0` = keep everything. Uncataloged files are never touched |
| `fb_validate` | 1 | `db` | Online validation (findings only, no repair) |
| `fb_sweep` | 1 | `db` | Manual sweep |

---

## Database state / exclusive window

| Tool | Tier | Args | What it does |
|---|---|---|---|
| `fb_window_open` | 1 | `db`, `args.hours` (default 2, max 24) | Open a maintenance window (required for Tier 2) |
| `fb_shutdown_window` | 2 | `db`, `args.mode` force\|attach\|tran, `args.kick` | Exclusive window: pools down → `gfix -shut` → always `gfix -online`. Needs verified backup &lt; 24h. **OOB** |
| `fb_set_forcewrite` | 1 | `db`, `args.on` bool | Toggle Forced Writes |
| `fb_set_readonly` | 1 | `db`, `args.readonly` bool | Toggle read-only |
| `fb_set_page_buffers` | 1 | `db`, `args.buffers` | `gfix` page buffers |

---

## SQL / DDL / DCL

| Tool | Tier | Args | What it does |
|---|---|---|---|
| `fb_write` | 1+ (classified) | `db`, `sql`, `mode` | Generic script on the **admin** pool. Mixed tiers denied. Irreversible / Tier 2 needs verified backup &lt; 24h. Includes HQBird/FB5-only extensions: `CREATE/ALTER INDEX ... CONCURRENTLY`, `ALTER INDEX ... VALIDATE UNIQUE`, `CREATE/ALTER/RECREATE MATERIALIZED VIEW`, `REFRESH MATERIALIZED VIEW [CONCURRENTLY\|DROP DATA] [CASCADE]`, `ALTER VIEW ... TO [NOT] MATERIALIZED` (ADR-027; denied on engines below 5.0 by the `MinFB` gate) |
| `fb_trends` | `db`, optional `hours` (default 24), `threshold_gb` | C.4 capacity trends from the sampler history (one sample per database every `trends.interval_seconds`, default 300 s, stored under `<state.dir>/trends/`): size least-squares projection ("threshold in ~N days"), attachment-spike anomaly flag (mean+3σ), window IO deltas (engine restarts detected via counter resets). History starts when the kernel first ran with the sampler enabled (`trends.disabled: true` opts out; `trends.retention_days` default 30). **Side effect, stated plainly:** each tick briefly attaches to every configured database; even read-only-transaction attachments make the engine touch the file (housekeeping on attach/detach — normal client behavior, but byte-level file comparisons will see changes). Disable if a database must stay byte-idle |
| `fb_diff_schema` | `db`, optional `vs_db`, `use_snapshot`, `save_snapshot` | C.3 schema diff: two registered databases, or db vs its stored snapshot (snapshot-vs-now is the default with no `vs_db`). Grouped "would need CREATE / ALTER / DROP" output; `save_snapshot` persists the current schema under `<state.dir>/schema-snapshots/`. Read-only |
| `fb_diff_data` | `db`, `vs_db`, `table`, optional `row_cap` (default 100k), `sample_rows` (default 10) | C.3 bounded data diff: streams both databases ordered by the table's primary key, counts only-in-A / only-in-B / differing rows with samples. **Refuses** tables above `row_cap` instead of truncating. Requires a PK on both sides. Read-only |
| `fb_migration_status` | `db` | Migration state: files in the database's `migrations_dir` vs `FBMCP_MIGRATIONS` history (applied / pending / tamper / uninitialized) |
| `fb_migration_plan` | `db`, optional `baseline` | Dry-run: per-statement classification (ADR-019 tiers), batch tier, checksums, down-section presence. Executes nothing |
| `fb_migration_apply` | `db`, optional `mode`, `baseline` | **Gated batch (ADR-030):** one confirmation for all pending migrations — manifest is argHash-bound (any file change ⇒ re-request), statements re-classified and checksums re-verified at execution time, each migration atomic with its history row. Batch escalates to Tier 2 (out-of-band + verified-backup preconditions) if any statement is Tier 2. `baseline:true` records the current schema as version 0 (INSERT only) |
| `fb_migration_rollback_plan` | `db`, optional `to_version` | Renders the down sections **recorded at apply time** (immune to later file edits), statements classified; executes nothing — paste into `fb_write` |
| `fb_index_rebuild` | 1 | `args.index`, `args.action` rebuild\|statistics, optional `args.advisory_id` | INACTIVE+ACTIVE or SET STATISTICS |
| `fb_index_drop` | 1 | `args.index` or `args.advisory_id` | DROP INDEX; **refused if the index backs a constraint** |
| `fb_comment_set` | 1 | `args.on` TABLE\|COLUMN, `args.name`, `args.column`, `args.text` | COMMENT ON |
| `fb_db_create` | 1 | `db` (template id), `args.filename` (bare name) | Copy template into work dir. Add a `databases:` YAML entry, then watcher / `fb_config_reload` |
| `fb_db_drop` | 3 | — | **Disabled stub.** Dual-control not implemented |

---

## Users, grants, sessions, trace

| Tool | Tier | Args | What it does |
|---|---|---|---|
| `fb_user_create` | 1 | `args.user`, `args.password` | CREATE USER; password is not audited |
| `fb_user_drop` | 1 | `args.user` | DROP USER; refuses SYSDBA / operating identity / registry RO user |
| `fb_role_create` | 1 | `args.role` | CREATE ROLE |
| `fb_grant` | 1 | `args.privilege`, `args.on`, `args.name`, `args.to` | GRANT (preview shows privilege diff) |
| `fb_revoke` | 1 | `args.privilege`, `args.on`, `args.name`, `args.from` | REVOKE; lockout guards on SYSDBA / admin / RO |
| `fb_session_kill` | 1 | `args.attachment_id` or `args.attachment_ids` | DELETE FROM MON$ATTACHMENTS; **refuses the server’s own connection** |
| `fb_trace_start` | 1 | `args.template` `audit-lite` \| `performance` \| `errors` | Named templates only (no free-form config) |
| `fb_trace_stop` | 1 | `args.session_id` | Stop a trace this server started |

---

## Instance config and OS service

| Tool | Tier | Args | What it does |
|---|---|---|---|
| `fb_config_set` | 2 | `db` or `args.instance`, `args.param`, `args.value` | Atomic `firebird.conf` write (registry-validated). Never auto-restarts. **OOB** |
| `fb_service_start` | 2 | `db` or `args.instance` | Start OS Firebird service. Refuses without `posture.verified`. **OOB** |
| `fb_service_stop` | 2 | same | Stop OS service. **OOB** |
| `fb_service_restart` | 2 | same | Restart OS service. **OOB** |

`fb_config_set` / service control change **Firebird**, not `fbmcp.yaml`. YAML listen/TLS/identities/databases use the live-config path above.

---

## Scheduler (durable grants)

Fire path does **not** call the human gate. Creating a schedule is gated once. Unknown database ids are skipped (no `Submit`).

| Tool | Tier | Args | What it does |
|---|---|---|---|
| `fb_schedule_create` | max of target | `db`, `target`, `cron` (5-field), `timezone` (IANA, required), optional `window_required`, `missed_run` skip\|catchup-once, `args` | Persist grant. Forbidden: Tier 3, `fb_restore_replace`. Allowed targets include `nightly_verify`, `fb_backup_start`, `fb_restore_test`, `fb_index_rebuild`, `fb_validate`, `fb_sweep`, `fb_retention_run` |
| `fb_schedule_delete` | 1 | `db`, `args.id` | Delete a grant |
| `fb_schedule_list` | 0 | `db` | List grants |

`nightly_verify` is a workflow: `fb_backup_start` → `fb_restore_test` (source DB untouched).

---

## fbagent bridge (phase 9)

Proxies to the co-located **fbagent** Local API (loopback HTTP, Bearer token) —
see [agent-bridge.md](agent-bridge.md). Disabled unless an `agents:` entry
exists in `fbmcp.yaml`:

```yaml
agents:
  - id: fb1
    base_url: http://127.0.0.1:13050   # loopback enforced
    token_env: FBMCP_AGENT_TOKEN       # env var name; keyring fallback
    instance_id: fb1                   # default
    timeout_seconds: 130               # must exceed the agent's restart_timeout_seconds
    tier2_jobs: []                     # optional extra Tier-2 job names
```

`agent` selects the target when several are configured. `db` is the audit
key everywhere and the **maintenance-window key for every Tier-2 tool** —
open the window against a co-located registry database (`fb_window_open`),
exactly like `fb_service_restart`. Tier-1/2 tools take the generic gated shape
(`db`, `args`, `mode=preview`).

**Governance note:** the fbmcp gate approves the *request*; the job itself
executes under the agent's own scheduler and policy, outside fbmcp's gate.

| Want | Use |
|---|---|
| Agent artifacts (LWM, gstat-full, per-db metrics/index stats, traces, deadlocks, metadata) | bridge only |
| Agent scheduler jobs (36 families) | `fb_agent_job_run` |
| Service control | `fb_service_start`/`stop`/`restart` (direct SCM) or `fb_agent_restart`/`stop`/`start` (agent-supervised restart contract) |
| SQL sweeps/backups on a registry db | native `fb_*` tools (governed end-to-end) |

| Tool | Tier | Args | What it does |
|---|---|---|---|
| `fb_agent_instances` | 0 | `agent?`, `db?`, `instance_id?` | fbagent-managed instance(s): state, uptime, port |
| `fb_agent_status` | 0 | `agent?`, `db?`, `section?` (backups\|upgrade), `view?` (health) | agent `server_status.json` (or one slice of it) |
| `fb_agent_databases` | 0 | `agent?`, `db?` | latest active-databases artifact from the collector |
| `fb_agent_artifact_list` | 0 | `agent?`, `db?`, `scope`, `glob` | glob listing under `server_level/` or a database folder (max 200) |
| `fb_agent_artifact_get` | 0 | `agent?`, `db?`, `scope`, `path`, `tail?`/`date?`/`at?`/`limit?` | one artifact; query params are route-specific (validated client-side); over-cap → retry with `tail` |
| `fb_agent_job_status` | 0 | `agent?`, `db?`, `job`, `db_filter?` | job family's persistent status document |
| `fb_agent_operation` | 0 | `agent?`, `db?`, `operation_id` | poll an async operation (pruned ids → 404) |
| `fb_agent_dbaccess` | 0 | `agent?`, `db?` | DatabaseAccess policy inventory (mode, roots, aliases) |
| `fb_agent_dbaccess_check` | 0 | `agent?`, `db?`, `path` | evaluate a path against the policy (pure read despite the POST) |
| `fb_agent_update_status` | 0 | `agent?`, `db?` | firebird-updater runtime state sidecar |
| `fb_agent_job_run` | 1 (dynamic → 2) | `job`, `job_id?`, `db_keys?`, `params?`, `request_id?`/`expires_at?` (run-now), `db?`, `agent?`, `mode?` | run one agent scheduler job and poll the operation. Hot list `restore`, `sql_script`, `vbackup`, `grpvbackup`, `nbackup_dump`, `grpnbackup_dump` (+ `tier2_jobs:`) escalates to Tier 2 (window on `db`, **OOB**) |
| `fb_agent_config_reload` | 1 | `db`, `args.agent?` | hot-reload `agent_config.json` into the running scheduler |
| `fb_agent_pprof` | 1 | `db`, `args.agent?`, `args.cpu_seconds?` (0–30) | synchronous profile of the agent process |
| `fb_agent_restart` | 2 | `db` (window key), `args.agent?`, `args.reason?`, `args.coalesce?`, `args.cluster_override?` | HQbirdRCM contract: preflight `GET /v1/instances/{id}` (instance id match, state not `unknown`) → POST `{requested_by, reason, coalesce:true, timeout_sec}` → poll; one retry on Windows 1056; failed + `work_continues` waits for the instance and never re-issues; post-check state `running` + TCP probe on the Firebird port. Refused when hqclusternode is installed unless `cluster_override=true`. Preview shows the live preflight. **OOB** |
| `fb_agent_stop` | 2 | same | same contract; post-check state `stopped`, no TCP probe, no 1056 retry. **OOB** |
| `fb_agent_start` | 2 | same | start + wait for TCP readiness. **OOB** |
| `fb_agent_update_apply` | 2 | same | apply the prepared Firebird update; the nested auto-restart is polled and reported. **OOB** |
| `fb_agent_runs` | 0 | `agent?`, `db?`, `run_id?`, `job?`, `job_id?`, `active?`, `limit?` | run-now documents (API 2.60+): one run (`run_id`) or a filtered list, newest first; finished runs kept 7 days (200 max) |
| `fb_agent_license` | 0 | `agent?`, `db?` | verified license entitlements + the status line the agent writes to `server_level/license` |
| `fb_agent_license_request` | 0 | `agent?`, `db?` | the activation request a vendor needs to issue a host-bound license (holds no secret) |
| `fb_agent_product_update_status` | 0 | `agent?`, `db?`, `product` (hqmonitor\|hqclusternode\|hqbirdrcm) | `{product}`-update-state.json from the agent config dir (404 until the first check) |
| `fb_agent_run_cancel` | 1 | `db`, `args.agent?`, `args.run_id` | cancel a queued/waiting run-now run; **409 conflict** once it runs |
| `fb_agent_license_set` | 1 | `db`, `args.agent?`, `args.license` | install the vendor license document as `license.json` (agent verifies before writing; 400 `license_invalid`) |
| `fb_agent_cluster_pairing` | 0 (`status`) / 1 (`on`, `off`) | `db?`, `args.agent?`, `args.action?` (status\|on\|off), `args.hours?` (1–24, default 24), `args.rcm_allow?`, `args.reason?` | the cluster pairing window of the host (the pairing port of the agent's slot, 7450–7459: an RCM may invite the host into its cluster), as `fbagent --cluster-pairing status\|on\|off`. `status` (default) reads it without confirmation: `open` until `expires`, or `closed` with the reason (`window_closed`, `window_ended`, `claimed`, `in_cluster`, `not_free`), the certificate fingerprint, `rcm_allow`, the firewall note. `on` / `off` need `fb_confirm`; the request shows the window as it is now. Since kit 2027.2.29 the setup opens the window only with `--cluster-pairing on`. Needs fbagent with capability `cluster_pairing` (Local API `GET`/`POST /v1/cluster/pairing`); an older agent answers 404 and the reply names the CLI |
| `fb_agent_cluster` | 0 | `agent?`, `db?` | cluster state of the host (`GET /v1/cluster`, fbagent 3.1.0+): `free` \| `in_cluster` \| `rcm_owner`, cluster id, slot, pairing and node ports, the local RCM (installed, staged, running, owner), warnings, and the next step |
| `fb_agent_cluster_rcm` | 1 | `db?`, `args.agent?`, `args.cluster_id?` (DNS label), `args.reason?` | make this host the cluster master: the agent starts the RCM of its slot (`POST /v1/cluster/rcm`, operation `cluster_rcm`, waits up to 11 min). The request shows the cluster state and refuses early on `rcm_owned`, `in_cluster`, `rcm_not_staged`. The reply names the RCM URL, CA hash and the file with the first RCM password (never the password). Next: `sudo fbmcp ctl hqbird-install` on the host (writes the `rcm:` section and the password secret), reconnect, then `fb_cluster_rcm_password` |
| `fb_agent_product_update_apply` | 2 | `db` (window key), `args.agent?`, `args.product`, `args.reason?` | queue job `{product}_update`: release check → stop / single-file swap / start / health-check, revert on failure; result carries `action` and per-install outcomes. **OOB** |
| `fb_agent_discover` | 0 | `db?` | enumerate co-located fbagents from the Windows service registry (`HQbirdFBAgent-*` → `--run` config path) or Linux systemd units (ExecStart runs `fbagent --run <config>`; listen line from the journal), derive `base_url`/`instance_id` by the agent's own listen rule (config → log line → defaults); never reads tokens; prints the exact `fbmcpctl secret set` + `fb_agent_register` follow-up per candidate |
| `fb_agent_register` | 2 | `db?`, `id`, `base_url`, `token_env`, `instance_id?`, `config_path?`, `mode?` | persist one discovered fbagent into `fbmcp.yaml` `agents:` (ADR-031 validation: loopback, token_env; duplicate id/base_url refused); after apply, best-effort identity check via `GET /v1/instances` reports verified / token-missing / other-agent. **OOB** |
| `fb_firebird_log` | 0 | `instance`, `tail?`, `archived?`, `glob?`, `agent?` | read the instance's live `firebird.log` through the Services API (the engine's get-log service action, service credentials of the `instances:` entry; works without an agent); `tail` default 100, max 5000. `archived=true` lists the co-located fbagent's rotated log / conf-change copies (`server/firebird/files/watched`) — names only, the agent API serves no content for them |
| `fb_agent_perf_report` | 0 | `agent?`, `db?`, `report?` | newest trace performance report (`report=perf`, default: top slow queries grouped by plan) or deadlock/conflict report (`report=deadlocks`) from the agent artifact hub; refresh with `fb_agent_job_run job=process_traces\|find_deadlocks` |
| `fb_agent_backup_config` | 0 | `agent?`, `db?`, `family?` | job-family settings (default: vbackup, nbackup, restore, sweep, grp_sweep; or one of gfix_check, index_recalc, sql_script, scheduler, storage) from the agent's newest config snapshot; keys containing token/password/secret/credential are masked a second time on the fbmcp side |
| `fb_agent_config_set` | 2 | `agent?`, `db?`, `family`, `job_id?`, `task?`, `patch`, `mode?` | ADR-037: compose a whole `agent_config.json` from the live file (needs `config_path` and read access) with one narrow patch — one family (vbackup, nbackup, restore, sweep, grp_sweep, gfix_check, index_recalc, scheduler), optionally one job (`job_id`) or scheduler task (`task`: enabled/schedule/timeout_seconds); existing settings only, same JSON type; credentials, ids, command/binary fields, job lists and enabling command blocks are refused. Writes `agent_config_pending_<UTC>.json`, waits the agent's settle time, calls `POST /v1/config/reload`, reports `promoted_from` / `restart_required_for`. Approval is bound to the live file's sha256; refuses when another candidate is waiting. **OOB** |
| `fb_agent_tools_running` | 0 | `agent?`, `db?` | Firebird tools (gbak, nbackup, gstat, gfix, isql…) that run on the agent's host now, from the process table (`GET /v1/dba/tools`, no attach): pid, action, database, command, owner (job, DBA run), whether it can be stopped |
| `fb_agent_dba_ops` | 0 | `agent?`, `db?`, `database?` | catalog of the one-time DBA operations (`GET /v1/dba/ops`): id, class (`read`, `normal`, `disruptive`, `destructive`, `critical`), scope, title, help, parameters; with `database` (full path as the agent knows it) the default commands of each, password masked |
| `fb_agent_dba_database` | 0 | `agent?`, `db?`, `database`, `tables?` | state of one database from its header, the files and the agent's data (`GET /v1/dba/database`, no attach): shutdown mode, nbackup state, read only, forced writes, transactions, connections, last copy and validation. `tables=true` adds the user tables (`POST /v1/dba/tables`, attaches) |
| `fb_agent_dba_runs` | 0 | `agent?`, `db?`, `run_id?`, `op?`, `database?`, `active?`, `limit?` | DBA runs (`GET /v1/dba/runs`): one run with its state, step, commands and their outcome, or a filtered list, newest first |
| `fb_agent_dba_check` | 0 | `agent?`, `db?`, `op`, `database?`, `params?` | the check of one operation (`POST /v1/dba/ops/{op}/check`; changes nothing, may attach): check lines (`ok`/`warn`/`block`), class, exact commands (password masked), details; the reply names the tier `fb_agent_dba_run` will need. The confirm token is never shown |
| `fb_agent_dba_output` | 0 | `agent?`, `db?`, `run_id`, `tail?` | what the tools of a run printed (`GET /v1/dba/runs/{id}/output`): the start, or the last `tail` lines; at most 64 KB reaches the model and the reply says when it was cut (the agent's own view stops at 2 MB) |
| `fb_agent_dba_cancel` | 1 | `db`, `args.agent?`, `args.run_id` | cancel a running DBA run (`DELETE /v1/dba/runs/{id}`); steps marked always (an unlock, a return to online) still run; **409 conflict** for an ended run or an operation that cannot be stopped |
| `fb_agent_dba_run` | 1 (dynamic → 2/3) | `op`, `database?`, `params?`, `reason?`, `db?`, `agent?`, `mode?` | run one DBA operation. fbmcp calls the check first: a blocked or refused check runs nothing. The tier comes from the class of the check: `read`/`normal` Tier 1 (`fb_confirm`), `disruptive` Tier 2 (window on `db`, **OOB**), `destructive` Tier 3 (disabled: use the Tools page of the HQbird console), `critical` refused (Firebird stop/start/restart: `fb_agent_stop`/`start`/`restart`). The approver sees the title, the database path, the check lines and the exact commands. The run sends the confirm token (and the file name) of the check, the gate request id as `request_id` and the confirming identity as `requested_by`; on a 409 it checks once more and, when the class is the same and nothing blocks, runs once more. It waits about 10 s: a fast run reports its end and the last output lines, a long one its `run_id` (follow with `fb_agent_dba_runs` / `fb_agent_dba_output`) |
| `fb_agent_rights_targets` | 0 | `agent?`, `db?` | what a change of users, roles and rights can be aimed at (`GET /v1/db-rights/targets`): the databases with the reason a database cannot be used, the group jobs, the security databases, the limit of a group, and whether changes are switched on in the agent (`dba_ops.allow_rights`) |
| `fb_agent_rights_grantees` | 0 | `agent?`, `db?`, `database`, `fresh?` | the users, the roles and the membership of one database (`GET /v1/db-rights/grantees`), with the users of its security database |
| `fb_agent_rights_grid` | 0 | `agent?`, `db?`, `database`, `view?`, `grantee_type?`, `grantee?`, `object_type?`, `object?`, `type?`, `display?`, `name?`, `system?`, `limit?`, `fresh?` | the grid of rights (`GET /v1/db-rights/grid`): `view=grantee` — the objects and the rights of one grantee; `view=object` — the grantees of one object (without `object`: the list of objects). Columns `S U D I R X G`; a cell is `y`, `g` (with grant option), `p` (some columns), `pg`; `also` says where else the right comes from (a role, PUBLIC, a system privilege, the owner). At most 200 rows unless `limit` is given |
| `fb_agent_rights_plan` | 0 | `agent?`, `db?`, `plan_id?`, `database?`, `targets?`, `intent?` | make a plan from `targets` and `intent` (`POST /v1/db-rights/plans`) or read a stored one (`plan_id`). A plan changes no database: the agent works out the exact statements for every database of the group and stores them for 30 minutes. The reply lists the databases (`ready`, `nothing`, `blocked` with the reason, `skipped`, `error`) and the statements of one database (`database`, default: the first that is changed). Intent kinds: `changes`, `membership`, `role_create`, `read_only` |
| `fb_agent_rights_runs` | 0 | `agent?`, `db?`, `run_id?`, `limit?` | runs of the changes (`GET /v1/db-rights/runs`): one run with the state of every database (`done`, `failed`, `busy`, `changed`, `cancelled`), or the list, newest first |
| `fb_agent_rights_cancel` | 1 | `db`, `args.agent?`, `args.run_id` | cancel a running change (`DELETE /v1/db-rights/runs/{id}`): the run stops between two databases, a database that is done stays changed; **409 conflict** for an ended run |
| `fb_agent_rights_apply` | 1 (out of band only) | `plan_id`, `reason?`, `db?`, `agent?`, `mode?` | apply a stored plan (`POST /v1/db-rights/plans/{id}/apply`): GRANT, REVOKE, CREATE ROLE in every `ready` database, one transaction for each. **A person approves it out of band** (tray or `fbmcp ctl approve`) for every identity: the reply carries no token and `fb_confirm` cannot approve it. No maintenance window is needed. The approver sees the databases and the exact statements (of the first 5 databases). A plan that is still built, expired or has nothing to change makes no request |

## HQbird cluster (RCM)

Calls the operator API of the HQbird cluster manager (`hqbirdrcm`) on this
host: HTTPS with the cluster CA, HTTP Digest login, `X-Admin-User:
fbmcp:<identity>` for the RCM audit. Shown only when `fbmcp.yaml` has an
`rcm:` section; `fbmcp ctl hqbird-install` writes it on an HQbird host and
copies the first RCM password into the secret `FBMCP_RCM_PASSWORD`:

```yaml
rcm:
  url: https://127.0.0.1:7444          # loopback only, unless allow_non_loopback
  ca_file: /opt/hqbirdrcm/certs/ca.crt
  user: rcmadmin                       # default
  password_env: FBMCP_RCM_PASSWORD     # default (env, secret file or keyring)
  timeout_seconds: 900                 # wait budget of link/reinit/verify
```

`db` is the audit key; Tier 2 keys the maintenance window on it, like
`fb_agent_restart`. The order of a new cluster is in
[prompts/cluster-setup.md](../prompts/cluster-setup.md). The pairing window
of a host and the start of the RCM on the master are agent tools:
`fb_agent_cluster_pairing`, `fb_agent_cluster`, `fb_agent_cluster_rcm`
(fbagent bridge), on the fbmcp of that host.

| Tool | Tier | Arguments | What it does |
|---|---|---|---|
| `fb_cluster_status` | 0 | `db?`, `view?`, `id?` | `overview` (health, cluster, nodes, databases) or one view: `nodes`, `databases`, `commands`, `command`, `alerts`, `releases`, `node`, `config`, `reinit`, `verify`, `link` (`id` default `latest`), `agents` (agents RCM knows: members, revoked) |
| `fb_cluster_probe` | 0 | `db?`, `hosts` | `POST /v1/admin/pair/probe`: one row per agent (`host` probes the slot ports 7450–7459, `host:port` one slot): pairing state, instance, Firebird port, node port, versions, certificate fingerprint, member ids, own RCM; closed or skipped ports in a separate list |
| `fb_cluster_verify` | 0 | `db?`, `master_node`, `master_db`, `replica_node`, `replica_db?` | `POST /v1/verify` and wait: `COUNT(*)` of every table, verdict `ok` \| `desynced` \| `no_tables` \| `timeout` \| `failed` |
| `fb_cluster_rcm_password` | 1 | `db?` | new random 24-character password of the RCM user (clears `must_change`), stored in the fbmcp secret first, old value put back if RCM refuses; never printed. Refused when the secret comes from an environment variable |
| `fb_cluster_link` | 1 | `db?`, `args.hosts`, `args.master?`, `args.new_master?`, `args.replica_of?`, `args.rcm_url?` | the request probes the hosts (`host` or `host:port`) and shows their fingerprints (compare with the installer line `Pairing:`) and pins them; the confirmed run probes again and links only with the same fingerprints, then waits for the link job. A host for a cluster that has a master needs `replica_of` (master node) or `new_master=true`; without them RCM refuses with `lone_master` |
| `fb_cluster_replica_folder` | 1 | `db?`, `args.node`, `args.root?` | `POST …/databases/root/prepare` + `PUT …/config {"databases":{"root"}}`; default `/databases/replica/<node>` |
| `fb_cluster_enroll` | 1 | `db?`, `args.node`, `args.root`, `args.recursive?`, `args.template?`, `args.scansync?` | the request shows the RCM dry run; the run enrolls the folder and waits for the node command |
| `fb_cluster_publication` | 1 | `db?`, `args.node`, `args.db_id?` | publication sync of the node (or one database) and wait for the command |
| `fb_cluster_firebird_restart` | 2 | `db` (window key), `args.node` | Firebird restart through the cluster node service (`ignore_window`: the fbmcp window is the gate). **OOB** |
| `fb_cluster_reinit` | 2 | `db` (window key), `args.node`, `args.db_id?` (empty/`all` = every database), `args.to?`, `args.mode?` (smooth\|standard), `args.remove_old_replica?`, `args.allow_restart?`, `args.hold_on_long_transactions?`, `args.force?` | initialize or re-initialize replicas; one database waits for the reinit job (phase, percent; RCM code and error on failure). **OOB** |
| `fb_cluster_unlink` | 2 | `db` (window key), `args.node?` or `args.agent?` (one of them) | take a server out of the cluster: RCM removes every member of its agent and their links (`PUT` of the cluster document, pinned to the revision of the request), then revokes the agent; fbagent 3.1.0+ stops its node and becomes `free`. Not the RCM host; a master with replicas only after them (the request shows the RCM check). `args.agent` of an agent with no members only revokes it. **OOB** |
| `fb_cluster_service` | 0 | `db?`, `view?`, `service?`, `id?`, `target?`, `query?` | cluster services (a logical database RCM moves between hosts): `list` (default: master, replicas, routers, problems, `allowed_actions`, the running operation), `show`, `master`, `policy`, `operations`, `operation` (steps, the line of the point of no return), `routers`, `locate` (`query`), and the checks that change nothing: `check_switchover`, `check_failover` (with the data loss report), `check_resume` |
| `fb_cluster_service_put` | 1 | `db?`, `args.service`, `args.members` (one `{host, master_node, replica_node, path, priority?}` per host), `args.alias?`, `args.router_port?`, `args.new?`, `args.if_match?` | `PUT /v1/services/{id}`: create a service or replace its definition; the request runs `?check=1` and shows whether RCM accepts it; `new` = only create (`If-None-Match: *`), `if_match` = the `updated_at` read before (`409 conflict` when the service changed). The rule of the automatic failover stays |
| `fb_cluster_service_policy` | 1 | `db?`, `args.service`, `args.auto_failover?`, `args.max_data_loss_sec?`, `args.failover_delay_sec?`, `args.min_interval_sec?`, `args.fence_mode?` (route\|shutdown) | `PUT …/policy`: the rule of the automatic failover; an arg left out keeps its value; the request shows the rule now and then. After one automatic failover the rule turns itself off |
| `fb_cluster_resume` | 1 | `db?`, `args.service` | `POST …/resume`: a `failed` service goes to `ok` or `degraded_no_replica` once its master serves; the request shows the checks |
| `fb_cluster_operation_cancel` | 1 | `db?`, `args.id` | `POST /v1/operations/{id}/cancel`: only before the point of no return; the old master is brought online again |
| `fb_cluster_router_sync` | 1 | `db?`, `args.router?` | `POST /v1/routers/{id}/sync`: a new version of the routing table; every router takes it |
| `fb_cluster_switchover` | 2 | `db` (window key), `args.service`, `args.target_host?`, `args.quiesce_timeout_sec?`, `args.apply_timeout_sec?`, `args.settle_sec?`, `args.force_sec?`, `args.wait?` | `POST …/switchover` with a request id, then wait for the operation: the master moves with no data loss, the old master becomes its replica. The request shows the checks of RCM. Applications cannot write while the old master is shut down. **OOB** |
| `fb_cluster_failover` | 2 | `db` (window key), `args.service`, `args.accept_data_loss` (must be `true`), `args.target_host?`, `args.apply_timeout_sec?`, `args.wait?` | `POST …/failover`: the master host is lost, a replica takes over with the segments it has; what the master did not ship is lost. The request shows the checks and the data loss report. A `failed` service may fail over once the node of its master is stopped. **OOB** |
| `fb_cluster_rejoin` | 2 | `db` (window key), `args.service`, `args.host?`, `args.wait?` | `POST …/rejoin`: a host becomes the replica of the master again (after a failover, or a switchover whose rejoin failed); the old file is kept as `<name>.pre-reinit-<time>.fdb`. **OOB** |
| `fb_cluster_service_delete` | 2 | `db` (window key), `args.service` | `DELETE /v1/services/{id}`: only the record of RCM goes; the request shows what stays and what is lost, and warns about an old master that still waits for its fence. **OOB** |

---

## Operator CLI (not MCP)


These are host commands, not tools Claude can call:

```
fbmcpctl approve [request_id] [--yes]          # list, or approve one (asks y/N)
fbmcpctl approve --deny <request_id> [--reason TEXT] [--yes]
fbmcpctl status
fbmcpctl setup [--write-posture]
fbmcpctl doctor [--remote]
```

`fbmcp ctl` = `fbmcpctl`. Each command takes `--config <file>`; without it
the config is found as in the README (`FBMCP_CONFIG`, current folder, next
to the program, HQbird default). `fbmcpctl help` lists all commands.

Spike state dir: `C:\HQbirdData\output\fbmcp-spike\state`.

Playbooks (how to combine tools): [`prompts/`](../prompts/).

## Result grid in the chat (phase 10)

Successful `fb_query` calls with a result set additionally store a typed
payload (schema 1, ADR-036) in an in-memory, identity-scoped registry
(TTL default 30 min, ≤ 32 results per identity, nothing persisted) and
return `_meta.ui.resourceUri: ui://fbmcp/results/<result_id>`. MCP-Apps
clients fetch the resource and render a **sortable grid inside the chat**;
clients without Apps support render the tool's `structuredContent` — the
text view is byte-identical either way. Details, config (`grid:` block),
and the client support matrix: [`grid.md`](grid.md).
