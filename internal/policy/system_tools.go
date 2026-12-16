package policy

// SystemTools is the frozen fbmcp tool surface (single source of truth for
// the kernel's toolMeta, the D6.2 drift check, and fbmcpctl gate's live
// Appendix A statement). Keep in sync ONLY by editing here — cmd/fbmcp
// aliases it. Preconditions are part of the surface definition.
func SystemTools() []ToolMeta {
	return []ToolMeta{
		{Name: "fb_ping", Tier: 0, Scope: "database"},
		{Name: "fb_db_list", Tier: 0, Scope: "database"},
		{Name: "fb_db_health", Tier: 0, Scope: "database"},
		{Name: "fb_job_status", Tier: 0, Scope: "database"},
		{Name: "fb_confirm", Tier: 0, Scope: "database"}, // gate entry point, not a mutation
		{Name: "fb_cancel", Tier: 0, Scope: "database"},
		{Name: "fb_demo_write", Tier: 1, Scope: "database", RetrySafe: true},
		{Name: "fb_info", Tier: 0, Scope: "database", MinFB: "2.5"},
		{Name: "fb_connected_dbs", Tier: 0, Scope: "instance", MinFB: "2.5"},
		{Name: "fb_db_register", Tier: 2, Scope: "instance"},
		{Name: "fb_config_reload", Tier: 0, Scope: "instance"},
		{Name: "fb_sessions", Tier: 0, Scope: "database", MinFB: "2.5"},
		{Name: "fb_transactions", Tier: 0, Scope: "database", MinFB: "2.5"},
		{Name: "fb_analyze_query", Tier: 0, Scope: "database", MinFB: "2.5"},
		{Name: "fb_index_advice", Tier: 0, Scope: "database", MinFB: "2.5"}, // C.2: plan analysis → proposed CREATE INDEX DDL (apply via fb_write)
		{Name: "fb_index_stats", Tier: 0, Scope: "database", MinFB: "2.5"},
		{Name: "fb_gstat", Tier: 0, Scope: "database"}, // ADR-003 gstat route; no MinFB — utility route, works without a server
		{Name: "fb_schema_list", Tier: 0, Scope: "database", MinFB: "2.5"},
		{Name: "fb_describe", Tier: 0, Scope: "database", MinFB: "2.5"},
		{Name: "fb_diff_schema", Tier: 0, Scope: "database", MinFB: "2.5"}, // C.3: two dbs or snapshot-vs-now
		{Name: "fb_diff_data", Tier: 0, Scope: "database", MinFB: "2.5"},   // C.3: bounded key-based data diff
		{Name: "fb_activity_sample", Tier: 0, Scope: "database", MinFB: "2.5"},
		{Name: "fb_trends", Tier: 0, Scope: "database", MinFB: "2.5"}, // C.4: sampler history → capacity projections
		{Name: "fb_lwmonitoring", Tier: 0, Scope: "instance"},
		{Name: "fb_backup_start", Tier: 1, Scope: "database"},
		{Name: "fb_restore_test", Tier: 1, Scope: "database"},
		{Name: "fb_validate", Tier: 1, Scope: "database"},
		{Name: "fb_sweep", Tier: 1, Scope: "database"},
		{Name: "fb_set_forcewrite", Tier: 1, Scope: "database"},
		{Name: "fb_set_readonly", Tier: 1, Scope: "database"},
		{Name: "fb_service_status", Tier: 0, Scope: "instance"},
		{Name: "fb_write", Tier: 1, Scope: "database"},                                 // dynamic tier: classified per request
		{Name: "fb_migration_status", Tier: 0, Scope: "database", MinFB: "2.5"},        // C.1: dir vs history
		{Name: "fb_migration_plan", Tier: 0, Scope: "database", MinFB: "2.5"},          // C.1: dry-run classification
		{Name: "fb_migration_apply", Tier: 1, Scope: "database"},                       // C.1: ADR-030 batch gate; dynamic tier per batch
		{Name: "fb_migration_rollback_plan", Tier: 0, Scope: "database", MinFB: "2.5"}, // C.1: renders recorded down sections
		{Name: "fb_query", Tier: 0, Scope: "database", MinFB: "2.5"},                   // read-only tx; fallback into fb_write's gated flow for refused EXECUTE PROCEDURE
		{Name: "fb_query_check", Tier: 0, Scope: "database", MinFB: "2.5"},             // phase10: compile-only draft validation (prepare on the RO pool, never executes)
		{Name: "fb_index_rebuild", Tier: 1, Scope: "database"},
		{Name: "fb_index_drop", Tier: 1, Scope: "database"},
		{Name: "fb_session_kill", Tier: 1, Scope: "database"},
		{Name: "fb_user_create", Tier: 1, Scope: "database"},
		{Name: "fb_user_drop", Tier: 1, Scope: "database"},
		{Name: "fb_role_create", Tier: 1, Scope: "database"},
		{Name: "fb_grant", Tier: 1, Scope: "database"},
		{Name: "fb_revoke", Tier: 1, Scope: "database"},
		{Name: "fb_comment_set", Tier: 1, Scope: "database"},
		{Name: "fb_db_create", Tier: 1, Scope: "database"},
		{Name: "fb_db_drop", Tier: 3, Scope: "database"},
		{Name: "fb_shutdown_window", Tier: 2, Scope: "database", Preconditions: []Precondition{
			{Name: "verified_backup_exists", Op: "true", Why: "verified backup required"},
			{Name: "backup_freshness", Op: "lt", Value: 24.0, Why: "backup < 24h"},
		}},
		{Name: "fb_config_get", Tier: 0, Scope: "instance"},
		{Name: "fb_config_diff", Tier: 0, Scope: "instance"},
		{Name: "fb_config_set", Tier: 2, Scope: "instance"},
		{Name: "fb_window_open", Tier: 1, Scope: "database"},
		{Name: "fb_set_page_buffers", Tier: 1, Scope: "database"},
		{Name: "fb_restore_replace", Tier: 2, Scope: "database", Preconditions: []Precondition{
			{Name: "verified_backup_exists", Op: "true", Why: "verified backup required"},
			{Name: "backup_freshness", Op: "lt", Value: 24.0, Why: "backup < 24h"},
		}},
		{Name: "fb_backup_nbackup", Tier: 1, Scope: "database"},
		{Name: "fb_trace_start", Tier: 1, Scope: "database"},
		{Name: "fb_trace_stop", Tier: 1, Scope: "database"},
		{Name: "fb_trace_list", Tier: 0, Scope: "database"},
		{Name: "fb_effective_access", Tier: 0, Scope: "database"},
		{Name: "fb_schedule_list", Tier: 0, Scope: "database"},
		{Name: "fb_schedule_create", Tier: 1, Scope: "database"}, // dynamic: max tier of target
		{Name: "fb_schedule_delete", Tier: 1, Scope: "database"},
		{Name: "fb_retention_run", Tier: 1, Scope: "database"},
		{Name: "fb_service_start", Tier: 2, Scope: "instance"},
		{Name: "fb_service_stop", Tier: 2, Scope: "instance"},
		{Name: "fb_service_restart", Tier: 2, Scope: "instance"},
		// Phase 9: fbagent Local API bridge (phase9_plan.md). Instance-scoped
		// proxies to the co-located fbagent; Tier-2 tools key the maintenance
		// window off the db argument exactly like fb_service_*.
		{Name: "fb_agent_instances", Tier: 0, Scope: "instance"},
		{Name: "fb_agent_status", Tier: 0, Scope: "instance"},
		{Name: "fb_agent_databases", Tier: 0, Scope: "instance"},
		{Name: "fb_agent_artifact_list", Tier: 0, Scope: "instance"},
		{Name: "fb_agent_artifact_get", Tier: 0, Scope: "instance"},
		{Name: "fb_agent_job_status", Tier: 0, Scope: "instance"},
		{Name: "fb_agent_operation", Tier: 0, Scope: "instance"},
		{Name: "fb_agent_dbaccess", Tier: 0, Scope: "instance"},
		{Name: "fb_agent_dbaccess_check", Tier: 0, Scope: "instance"}, // POST but a pure policy evaluation
		{Name: "fb_agent_update_status", Tier: 0, Scope: "instance"},
		{Name: "fb_agent_runs", Tier: 0, Scope: "instance"},                  // run-now documents (2.60+)
		{Name: "fb_agent_license", Tier: 0, Scope: "instance"},               // entitlements + status line
		{Name: "fb_agent_license_request", Tier: 0, Scope: "instance"},       // vendor activation request
		{Name: "fb_agent_product_update_status", Tier: 0, Scope: "instance"}, // hqmonitor/hqclusternode/hqbirdrcm state
		{Name: "fb_agent_cluster", Tier: 0, Scope: "instance"},               // GET /v1/cluster (fbagent 3.1.0+)
		{Name: "fb_agent_job_run", Tier: 1, Scope: "instance"},               // dynamic: hot-list families classify Tier 2 via EvaluateMeta
		{Name: "fb_agent_run_cancel", Tier: 1, Scope: "instance"},            // DELETE a queued/waiting run-now run
		{Name: "fb_agent_license_set", Tier: 1, Scope: "instance"},           // install the vendor license document
		{Name: "fb_agent_config_reload", Tier: 1, Scope: "instance"},
		{Name: "fb_agent_pprof", Tier: 1, Scope: "instance"},
		{Name: "fb_agent_cluster_pairing", Tier: 1, Scope: "instance"}, // dynamic: action=status reads at Tier 0; on/off Tier 1 (fbagent cluster_pairing)
		{Name: "fb_agent_cluster_rcm", Tier: 1, Scope: "instance"},     // POST /v1/cluster/rcm: make the RCM of a new cluster (Firebird does not stop)
		// fbagent DBA operations (/v1/dba/..., fbagent DBA_ASSISTANT_PLAN.ru.md
		// §3): reads and checks are Tier 0; a run takes its tier from the class
		// of the check.
		{Name: "fb_agent_tools_running", Tier: 0, Scope: "instance"}, // Firebird tools in the process table
		{Name: "fb_agent_dba_ops", Tier: 0, Scope: "instance"},
		{Name: "fb_agent_dba_database", Tier: 0, Scope: "instance"},
		{Name: "fb_agent_dba_runs", Tier: 0, Scope: "instance"},
		{Name: "fb_agent_dba_check", Tier: 0, Scope: "instance"}, // POST, but changes nothing
		{Name: "fb_agent_dba_output", Tier: 0, Scope: "instance"},
		{Name: "fb_agent_dba_cancel", Tier: 1, Scope: "instance"},
		// Users, roles and rights through fbagent (/v1/db-rights/...): a plan
		// changes no database; an apply is approved out of band by a person.
		{Name: "fb_agent_rights_targets", Tier: 0, Scope: "instance"},
		{Name: "fb_agent_rights_grantees", Tier: 0, Scope: "instance"},
		{Name: "fb_agent_rights_grid", Tier: 0, Scope: "instance"},
		{Name: "fb_agent_rights_plan", Tier: 0, Scope: "instance"}, // POST, but changes no database
		{Name: "fb_agent_rights_runs", Tier: 0, Scope: "instance"},
		{Name: "fb_agent_rights_cancel", Tier: 1, Scope: "instance"},
		{Name: "fb_agent_rights_apply", Tier: 1, Scope: "instance"}, // out of band only, for every identity
		{Name: "fb_agent_dba_run", Tier: 1, Scope: "instance"},      // dynamic: read/normal 1, disruptive 2, destructive 3, critical refused
		{Name: "fb_agent_restart", Tier: 2, Scope: "instance"},
		{Name: "fb_agent_stop", Tier: 2, Scope: "instance"},
		{Name: "fb_agent_start", Tier: 2, Scope: "instance"},
		{Name: "fb_agent_update_apply", Tier: 2, Scope: "instance"},
		{Name: "fb_agent_product_update_apply", Tier: 2, Scope: "instance"}, // product stop/swap/start, same window key
		// Phase 11: discovery + registration of co-located fbagents
		// (phase11, D1/D2). Discover is a pure local read (SCM registry +
		// files, no HTTP, no tokens); register persists a credentialed
		// local target into fbmcp.yaml → out-of-band Tier 2.
		{Name: "fb_agent_discover", Tier: 0, Scope: "instance"},
		{Name: "fb_agent_register", Tier: 2, Scope: "instance"},
		{Name: "fb_firebird_log", Tier: 0, Scope: "instance"},
		{Name: "fb_agent_perf_report", Tier: 0, Scope: "instance"},
		{Name: "fb_agent_backup_config", Tier: 0, Scope: "instance"},
		// ADR-037: candidate file + /v1/config/reload; rewrites the agent's
		// job configuration → out-of-band Tier 2.
		{Name: "fb_agent_config_set", Tier: 2, Scope: "instance"},
		// HQbird cluster manager (RCM) bridge (docs/rcm-cluster-plan.ru.md).
		// Instance-scoped; db is the audit key, Tier 2 keys the window on it.
		{Name: "fb_cluster_status", Tier: 0, Scope: "instance"},
		{Name: "fb_cluster_probe", Tier: 0, Scope: "instance"},
		{Name: "fb_cluster_verify", Tier: 0, Scope: "instance"}, // POST, but only COUNT(*) reads
		{Name: "fb_cluster_rcm_password", Tier: 1, Scope: "instance"},
		{Name: "fb_cluster_link", Tier: 1, Scope: "instance"},
		{Name: "fb_cluster_replica_folder", Tier: 1, Scope: "instance"},
		{Name: "fb_cluster_enroll", Tier: 1, Scope: "instance"},
		{Name: "fb_cluster_publication", Tier: 1, Scope: "instance"},
		{Name: "fb_cluster_firebird_restart", Tier: 2, Scope: "instance"},
		{Name: "fb_cluster_reinit", Tier: 2, Scope: "instance"},
		{Name: "fb_cluster_unlink", Tier: 2, Scope: "instance"},
		// Cluster services: the logical databases RCM moves between hosts
		// (switchover, failover, rejoin). The checks are POSTs that change
		// nothing, so the read tool is Tier 0.
		{Name: "fb_cluster_service", Tier: 0, Scope: "instance"},
		{Name: "fb_cluster_service_put", Tier: 1, Scope: "instance"},
		{Name: "fb_cluster_service_policy", Tier: 1, Scope: "instance"},
		{Name: "fb_cluster_resume", Tier: 1, Scope: "instance"},
		{Name: "fb_cluster_operation_cancel", Tier: 1, Scope: "instance"},
		{Name: "fb_cluster_router_sync", Tier: 1, Scope: "instance"},
		{Name: "fb_cluster_switchover", Tier: 2, Scope: "instance"},
		{Name: "fb_cluster_failover", Tier: 2, Scope: "instance"}, // data loss: the operator accepts it in the args and out of band
		{Name: "fb_cluster_rejoin", Tier: 2, Scope: "instance"},
		{Name: "fb_cluster_service_delete", Tier: 2, Scope: "instance"},
	}
}
