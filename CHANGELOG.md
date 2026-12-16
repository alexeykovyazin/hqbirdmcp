# Changelog

Versions follow ADR-038 (`YYYY.N.N`, own line). Older builds were `dev`.

## [Unreleased]

## [2027.2.26] - 2026-12-16

- Users, roles and rights through fbagent (`/v1/db-rights/...`), for one
  database or a group. Tier 0: `fb_agent_rights_targets`,
  `fb_agent_rights_grantees`, `fb_agent_rights_grid` (the rights of a
  grantee or the grantees of an object), `fb_agent_rights_plan` (the
  agent works out and stores the exact statements for every database;
  changes nothing), `fb_agent_rights_runs`. `fb_agent_rights_apply` runs
  a stored plan and is approved by a person out of band, for every
  identity: the reply has no token, `fb_confirm` cannot approve it, and
  no maintenance window is needed. The approver sees the databases and
  the exact statements. Tier 1: `fb_agent_rights_cancel`. `fb_grant`,
  `fb_revoke` and `fb_role_create` stay as they are. 137 tools.
- Go 1.26.12 (it was 1.26.11): fixes GO-2026-7037, GO-2026-7049,
  GO-2026-7051 and GO-2026-7052 in `net/http`, and GO-2026-7039 in
  `mime/multipart`.

## [2027.2.25] - 2026-11-23

- One-time DBA operations through fbagent (`/v1/dba/...`, capability
  `dba_ops`). Tier 0: `fb_agent_tools_running` (Firebird tools that run
  now), `fb_agent_dba_ops` (the catalog), `fb_agent_dba_database` (state of
  a database; `tables=true` lists its tables), `fb_agent_dba_runs`,
  `fb_agent_dba_check` (check lines and the exact commands, changes
  nothing), `fb_agent_dba_output` (at most 64 KB, says when it was cut).
  Tier 1: `fb_agent_dba_cancel`. `fb_agent_dba_run` calls the check first,
  runs nothing when it blocks, and takes its tier from the class of the
  check: read/normal Tier 1, disruptive Tier 2, destructive Tier 3
  (disabled), critical refused (Firebird stop/start/restart stay with
  `fb_agent_stop`/`start`/`restart`). The approver sees the check lines and
  the exact commands. On a 409 the run checks once more and runs once more,
  only when the class and the commands are the ones that were approved.
- Docs: runbook (en, pt-BR), hqbird, agent-bridge, tool-reference and the
  example config describe the HQbird cluster tools and the `rcm:` section;
  Go 1.26.11 in the requirements; version examples 2027.2.24.

## [2027.2.24] - 2026-11-15

- Cluster services through fbmcp (RCM 2027.5.11+, hqcluster3
  `docs/rcm.md`, "The Services pages"): what an operator does on the
  Services pages of the RCM UI, as tools.
  `fb_cluster_service` (Tier 0): the services with their master, replicas,
  routers, problems and what may start now; one service, its rule, the
  operations and the steps of one; the routers; `locate`; and the checks
  that change nothing (`check_switchover`, `check_failover`,
  `check_resume`).
  Tier 1: `fb_cluster_service_put` (create or replace a definition, with
  the check of RCM in the request), `fb_cluster_service_policy` (the rule
  of the automatic failover), `fb_cluster_resume`,
  `fb_cluster_operation_cancel`, `fb_cluster_router_sync`.
  Tier 2 (window + approval out of band): `fb_cluster_switchover`,
  `fb_cluster_failover` (needs `accept_data_loss: true`),
  `fb_cluster_rejoin`, `fb_cluster_service_delete`. A start carries a
  request id and waits for the operation; the answer lists its steps and
  says what is left to do.
  Playbook `prompts/cluster-services.md`.

## [2027.2.23] - 2026-11-14

- Cluster from scratch on kit 2027.2.29: `fb_agent_cluster` (Tier 0) and
  `fb_agent_cluster_rcm` (Tier 1) make the RCM through fbagent 3.1.0;
  `fb_cluster_link` takes `replica_of` and `new_master`; the probe has a row
  per agent; `fb_cluster_unlink` (Tier 2) takes a server out of the cluster
  (RCM removes its members and revokes its agent); `fb_cluster_status
  view=agents`. Playbook `prompts/cluster-setup.md`. Go 1.26.11
  (GO-2026-6859).
- Docs: runbook, remote, hqbird, claude-desktop and tool-reference use the
  `--config` forms and say which tools the client does not see. New: the
  full guide in Portuguese (Brazil), `docs/runbook-pt-br.md`.

## [2027.2.21] - 2026-11-09

Operator CLI and the tool list for an HQbird install.

- `fbmcp ctl` prints one line per command. Config is `--config`, `$FBMCP_CONFIG`, `./fbmcp.yaml`, the file next to the program, or the HQbird default.
- `approve` asks before it runs, can `--deny` with a reason, and does not create a state folder from a typo.
- `doctor` logs in to each database with the read-only user and the admin user, and every FAIL ends with a Fix line.
- Gated tools check arguments before the gate. A missing or string `on` no longer turns Forced Writes off.
- The tool list hides tools the caller cannot use. `fb_demo_write` is registered only when `FBMCP_DEMO_TOOLS=1`.
- README and the en/ru/pt quickstart describe the HQbird path, the new ctl forms, and the read-only user.

## [2027.2.20] - 2026-11-04

First versioned release; HQbird 2027 setups and fbagent install it by default.

- `fbmcp version` prints `{"version":"..."}` and exits (no config, no
  kernel); fbagent reads it for product updates.
- The operator CLI runs as `fbmcp ctl <command>`; `fbmcpctl` is a link or
  a thin wrapper.
- `fbmcp ctl hqbird-install`: one idempotent command for HQbird servers.
  It finds the Firebird lines (fbagent services, `--agent-config`,
  `--lines-stdin`), writes `fbmcp.yaml` entries and secrets for them,
  keeps the operator's own entries, sets up the service (Windows
  `NT SERVICE\fbmcp`; Linux `fbmcp.service` as `firebird` with sudoers for
  the Firebird units), the posture marker, and remote mode with
  `--allow-from` (self-signed certificate, firewall rule, `doctor --remote`).
  API keys stay a separate step (`fbmcp ctl apikey new`). See
  `docs/hqbird.md`.
- `apikey new --config fbmcp.yaml` adds the identity to the config and
  stores the key in its `secrets.dir`; before, it only printed the entry.
- Linux unit: `ReadWritePaths` covers `/opt/hqbird` (HQbird 2027 agent
  folders).
- `scripts/make-release.ps1`: build, Authenticode on the signing machine,
  tag.
