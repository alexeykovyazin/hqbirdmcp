package main

// The users, roles and rights of databases through fbagent
// (/v1/db-rights/...). A change is made in two steps:
//
//   - Tier 0: fb_agent_rights_targets, fb_agent_rights_grantees,
//     fb_agent_rights_grid, fb_agent_rights_plan (the agent stores the plan
//     and changes no database), fb_agent_rights_runs;
//   - fb_agent_rights_apply runs a stored plan. A person approves it out of
//     band (the fbmcp tray or fbmcp ctl approve): the model gets no token and
//     fb_confirm cannot approve it. No maintenance window is needed: a GRANT
//     stops nothing;
//   - Tier 1: fb_agent_rights_cancel.
//
// fb_grant, fb_revoke and fb_role_create stay: they work on one registry
// database over SQL. These tools work on the databases of the agent, one or
// a group, and the agent plans the statements.

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aleks/fbmcp/internal/agentapi"
	"github.com/aleks/fbmcp/internal/config"
	"github.com/aleks/fbmcp/internal/identity"
	"github.com/aleks/fbmcp/internal/policy"
)

const (
	agentRightsApplyTool  = "fb_agent_rights_apply"
	agentRightsCancelTool = "fb_agent_rights_cancel"

	// rightsListCap is how many databases of a plan or of a run a reply
	// lists one by one.
	rightsListCap = 50
	// rightsShownDBs is for how many databases the approver sees the exact
	// statements; rightsSQLCap bounds that text.
	rightsShownDBs = 5
	rightsSQLCap   = 16 << 10
)

// The short waits: for a plan to be built, and for a run after its start.
// Variables for the tests.
var (
	rightsPlanWait  = 20 * time.Second
	rightsRunWait   = 10 * time.Second
	rightsPollEvery = time.Second
)

const rightsAbout = "Users, roles and rights of the databases of the fbagent. A database is named by its full path as the agent knows it (fb_agent_rights_targets lists them)."

const rightsIntentDoc = `the change, one of four kinds:
{"kind":"changes","changes":[{"action":"grant|revoke","grantee_type":"user|role","grantee":"NAME","privilege":"S|U|D|I|R|X|G","object_type":"table|view|procedure|function|package|sequence|exception","object":"NAME"}],"create_missing_role":false};
{"kind":"membership","membership":[{"action":"grant|revoke","role":"ROLE","member":"USER"}]};
{"kind":"role_create","role":{"name":"ROLE","comment":"","members":["USER"],"read_only":false}};
{"kind":"read_only","read_only":{"grantee_type":"user|role","grantee":"NAME","revoke_write":false,"execute":"none|all"}}.
Privileges: S select, U update, D delete, I insert, R references, X execute, G usage`

const rightsTargetsDoc = `where: {"source":"list","databases":["full path", ...]} or {"source":"job","job":"id of a group job"} or {"source":"security_db","security_database_id":"id"} (ids: fb_agent_rights_targets)`

// formatRightsCounts is the counts of a plan or of a run as "ready 2,
// blocked 1", in a fixed order of names.
func formatRightsCounts(counts map[string]int) string {
	names := make([]string, 0, len(counts))
	for k, n := range counts {
		if n > 0 {
			names = append(names, k)
		}
	}
	sort.Strings(names)
	parts := make([]string, 0, len(names))
	for _, k := range names {
		parts = append(parts, fmt.Sprintf("%s %d", k, counts[k]))
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, ", ")
}

// oneLine keeps a text of the agent on one line of a reply.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// formatRightsPlan is a stored plan as text: the header, the databases with
// their state, and the statements of every database that carries them.
func formatRightsPlan(p agentapi.DBRightsPlan) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Plan %s: %s", p.PlanID, p.Kind)
	if p.Grantee != "" {
		fmt.Fprintf(&b, " for %s", oneLine(p.Grantee))
	}
	fmt.Fprintf(&b, "\nstate %s", p.State)
	if p.Expired {
		b.WriteString(" (expired: make a new plan)")
	}
	if p.Message != "" {
		fmt.Fprintf(&b, ": %s", oneLine(p.Message))
	}
	fmt.Fprintf(&b, "\ndatabases: %d (%s); statements in all: %d", len(p.Databases), formatRightsCounts(p.Counts), p.Statements)
	if p.ExpiresAt != "" {
		fmt.Fprintf(&b, "\ncan be applied until %s", p.ExpiresAt)
	}
	b.WriteString("\n")
	for i, d := range p.Databases {
		if i == rightsListCap {
			fmt.Fprintf(&b, "... and %d more database(s)\n", len(p.Databases)-rightsListCap)
			break
		}
		fmt.Fprintf(&b, "[%s] %s", d.State, d.Database)
		switch {
		case d.State == "ready":
			fmt.Fprintf(&b, ": %d statement(s)", d.StatementCount)
		case d.Message != "":
			fmt.Fprintf(&b, ": %s", oneLine(d.Message))
		case d.Reason != "":
			fmt.Fprintf(&b, ": %s", d.Reason)
		}
		b.WriteString("\n")
		for _, n := range d.Notes {
			if n.Level == "block" || n.Level == "warning" {
				fmt.Fprintf(&b, "    %s: %s\n", n.Level, oneLine(n.Text))
			}
		}
	}
	for _, d := range p.Databases {
		if len(d.Statements) == 0 && len(d.Stays) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\nStatements for %s:\n", d.Database)
		for _, s := range d.Statements {
			b.WriteString("  " + s + ";\n")
		}
		for _, n := range d.Notes {
			if n.Level == "info" {
				fmt.Fprintf(&b, "  note: %s\n", oneLine(n.Text))
			}
		}
		if len(d.Stays) > 0 {
			b.WriteString("  What stays after the change:\n")
			for _, s := range d.Stays {
				b.WriteString("    " + oneLine(s) + "\n")
			}
		}
	}
	return b.String()
}

// formatRightsRun is one run as text.
func formatRightsRun(r agentapi.DBRightsRun) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Run %s of plan %s: %s", r.RunID, r.PlanID, r.Kind)
	if r.Grantee != "" {
		fmt.Fprintf(&b, " for %s", oneLine(r.Grantee))
	}
	fmt.Fprintf(&b, "\nstate %s; databases: %s", r.State, formatRightsCounts(r.Counts))
	if r.RequestedBy != "" {
		fmt.Fprintf(&b, "; requested by %s", oneLine(r.RequestedBy))
	}
	b.WriteString("\n")
	for i, d := range r.Databases {
		if i == rightsListCap {
			fmt.Fprintf(&b, "... and %d more database(s)\n", len(r.Databases)-rightsListCap)
			break
		}
		fmt.Fprintf(&b, "[%s] %s: %d statement(s)", d.State, d.Database, d.Statements)
		if d.Error != "" {
			fmt.Fprintf(&b, ": %s", oneLine(d.Error))
		}
		b.WriteString("\n")
	}
	return b.String()
}

// rightsReadyDBs lists the databases of a plan that an apply changes.
func rightsReadyDBs(p agentapi.DBRightsPlan) []string {
	var out []string
	for _, d := range p.Databases {
		if d.State == "ready" {
			out = append(out, d.Database)
		}
	}
	return out
}

// waitRightsPlan reads a plan until the agent has built it, for at most
// rightsPlanWait. db asks for the statements of one database.
func waitRightsPlan(ctx context.Context, cl *agentapi.Client, planID, db string) (agentapi.DBRightsPlan, error) {
	deadline := time.Now().Add(rightsPlanWait)
	for {
		p, err := cl.GetDBRightsPlan(ctx, planID, db)
		if err != nil || p.State != "building" || !time.Now().Before(deadline) {
			return p, err
		}
		select {
		case <-ctx.Done():
			return p, ctx.Err()
		case <-time.After(rightsPollEvery):
		}
	}
}

// --- fb_agent_rights_apply ---

// agentRightsApplyArg is the fb_agent_rights_apply argument schema.
type agentRightsApplyArg struct {
	Agent  string `json:"agent,omitempty" jsonschema:"agent registry id (optional when exactly one agent is configured)"`
	Db     string `json:"db,omitempty" jsonschema:"registry database id (audit key)"`
	PlanID string `json:"plan_id" jsonschema:"id of a plan from fb_agent_rights_plan"`
	Reason string `json:"reason,omitempty" jsonschema:"why; recorded with the request"`
	Mode   string `json:"mode,omitempty" jsonschema:"preview = dry run"`
}

// requestAgentRightsApply is the pre-gate body of fb_agent_rights_apply: it
// reads the stored plan, refuses one that cannot be applied, shows the
// approver the databases and the exact statements, then asks the gate.
// Returns (text, denied).
func (gt *gatedTools) requestAgentRightsApply(ctx context.Context, a agentRightsApplyArg) (string, bool) {
	planID := strings.TrimSpace(a.PlanID)
	if planID == "" {
		return "fbagent bad-request: plan_id is required (make a plan with fb_agent_rights_plan)", true
	}
	cl, acfg, err := gt.agentClient(a.Agent)
	if err != nil {
		return err.Error(), true
	}
	plan, err := cl.GetDBRightsPlan(ctx, planID, "")
	if err != nil {
		return err.Error(), true
	}
	ready := rightsReadyDBs(plan)
	planText := formatRightsPlan(plan)
	switch {
	case plan.State == "building":
		return planText + "\nNothing was applied: the agent still builds the plan. Read it again with fb_agent_rights_plan.", true
	case plan.Expired:
		return planText + "\nNothing was applied: the plan expired. Make a new one with fb_agent_rights_plan.", true
	case plan.State != "ready":
		return planText + "\nNothing was applied: only a plan in the state ready can be applied.", true
	case len(ready) == 0:
		return planText + "\nNothing was applied: the plan has no database to change.", true
	}

	// The exact statements, for the first databases. The plan is stored on
	// the agent and does not change: the approval of this plan_id covers
	// the statements of every database of it.
	var sql strings.Builder
	shown := 0
	for _, db := range ready {
		if shown == rightsShownDBs || sql.Len() >= rightsSQLCap {
			break
		}
		one, err := cl.GetDBRightsPlan(ctx, planID, db)
		if err != nil {
			return err.Error(), true
		}
		for _, d := range one.Databases {
			if d.Database != db || len(d.Statements) == 0 {
				continue
			}
			fmt.Fprintf(&sql, "\nStatements for %s:\n", db)
			for _, s := range d.Statements {
				sql.WriteString("  " + s + ";\n")
			}
			shown++
		}
	}
	text := sql.String()
	if len(text) > rightsSQLCap {
		text = text[:rightsSQLCap] + "\n  ... (cut)\n"
	}
	if rest := len(ready) - shown; rest > 0 {
		text += fmt.Sprintf("\nThe other %d database(s) get the statements of the same plan; read them with fb_agent_rights_plan plan_id=%q database=<path>.\n", rest, planID)
	}
	impact := fmt.Sprintf("Change users, roles or rights through fbagent %q: apply the stored plan %s.\n%s%s\nOnly the databases in the state ready are changed, each one in its own transaction. The agent checks every database again before it changes it; a database that changed since the plan is left as it is.\nA person approves this request out of band. requested_by records the approving identity.",
		acfg.ID, planID, planText, text)
	argsMap := map[string]any{
		"agent": a.Agent, "plan_id": planID, "reason": a.Reason,
		// For the record of the request: what the plan was.
		"kind": plan.Kind, "grantee": plan.Grantee, "databases": len(ready), "statements": plan.Statements,
	}
	meta := policy.ToolMeta{Name: agentRightsApplyTool, Tier: 1, Scope: "instance"}
	id := identity.Caller(ctx)
	d := gt.eng.EvaluateMeta(id, a.Db, meta)
	// Out of band only, for every identity: no token goes to the model.
	id.OOBOnly = true
	return gt.finishGated(id, meta, d, func() string { return impact }, a.Db, argsMap, a.Mode)
}

// runAgentRightsApply is the executor of fb_agent_rights_apply: it starts
// the run of the plan and waits a short time for its end.
func (gt *gatedTools) runAgentRightsApply(ctx context.Context, dbID string, args map[string]any, prog func(float64, string)) (string, error) {
	if prog == nil {
		prog = func(float64, string) {}
	}
	cl, acfg, err := gt.agentClient(agentStr(args["agent"]))
	if err != nil {
		return "", err
	}
	planID := agentStr(args["plan_id"])
	if planID == "" {
		return "", fmt.Errorf("plan_id is required")
	}
	start, err := cl.ApplyDBRightsPlan(ctx, planID, agentStr(args["_grant_identity"]))
	if err != nil {
		return "", fmt.Errorf("%w\nNothing was applied. A plan can be applied once and for a limited time: make a new one with fb_agent_rights_plan", err)
	}
	prog(0.2, "run "+start.RunID+" started")
	deadline := time.Now().Add(rightsRunWait)
	var run agentapi.DBRightsRun
	for {
		run, err = cl.GetDBRightsRun(ctx, start.RunID)
		if err != nil {
			return fmt.Sprintf("agent %q run %s started, its state could not be read: %v\nFollow it with fb_agent_rights_runs run_id=%q.", acfg.ID, start.RunID, err, start.RunID), nil
		}
		if run.State != "running" || !time.Now().Before(deadline) {
			break
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(rightsPollEvery):
		}
	}
	out := fmt.Sprintf("agent %q:\n%s", acfg.ID, formatRightsRun(run))
	if run.State == "running" {
		out += fmt.Sprintf("\nStill running. Follow it with fb_agent_rights_runs run_id=%q; stop it with %s.", run.RunID, agentRightsCancelTool)
	}
	return out, nil
}

// --- registration ---

func registerAgentRights(server *mcp.Server, gt *gatedTools) {
	registerAgentRead(server, gt, "fb_agent_rights_targets", rightsAbout+" What a change can be aimed at (GET /v1/db-rights/targets): the databases with the reason a database cannot be used, the group jobs, the security databases, the limit of a group, and whether changes are switched on in the agent (dba_ops.allow_rights).",
		func(ctx context.Context, cl *agentapi.Client, acfg config.Agent, a agentArg) (string, error) {
			raw, err := cl.DBRightsTargets(ctx)
			if err != nil {
				return "", err
			}
			return prettyJSON(raw), nil
		})

	type granteesArg struct {
		agentArg
		Database string `json:"database" jsonschema:"full path of the database as the agent knows it"`
		Fresh    bool   `json:"fresh,omitempty" jsonschema:"read the database again, not the short cache of the agent"`
	}
	registerAgentRead(server, gt, "fb_agent_rights_grantees", rightsAbout+" The users, the roles and the membership of one database (GET /v1/db-rights/grantees), with the users of its security database.",
		func(ctx context.Context, cl *agentapi.Client, acfg config.Agent, a granteesArg) (string, error) {
			if strings.TrimSpace(a.Database) == "" {
				return "", fmt.Errorf("fbagent bad-request: database is required")
			}
			raw, err := cl.DBRightsGrantees(ctx, a.Database, a.Fresh)
			if err != nil {
				return "", err
			}
			return prettyJSON(raw), nil
		})

	type gridArg struct {
		agentArg
		Database    string `json:"database" jsonschema:"full path of the database as the agent knows it"`
		View        string `json:"view,omitempty" jsonschema:"grantee (default): the objects and the rights of one grantee; object: the grantees of one object"`
		GranteeType string `json:"grantee_type,omitempty" jsonschema:"user or role; for view=grantee"`
		Grantee     string `json:"grantee,omitempty" jsonschema:"name of the user or of the role; for view=grantee"`
		ObjectType  string `json:"object_type,omitempty" jsonschema:"table, view, procedure, function, package, sequence, exception; for view=object"`
		Object      string `json:"object,omitempty" jsonschema:"name of the object; for view=object. Without it view=object lists the objects"`
		Type        string `json:"type,omitempty" jsonschema:"filter of view=grantee: only objects of this type"`
		Display     string `json:"display,omitempty" jsonschema:"filter: granted or not_granted"`
		Name        string `json:"name,omitempty" jsonschema:"filter: part of the name"`
		System      bool   `json:"system,omitempty" jsonschema:"show system objects too"`
		Limit       int    `json:"limit,omitempty" jsonschema:"most rows (default 200 here; the agent allows 5000)"`
		Fresh       bool   `json:"fresh,omitempty" jsonschema:"read the database again"`
	}
	registerAgentRead(server, gt, "fb_agent_rights_grid", rightsAbout+" The grid of rights (GET /v1/db-rights/grid). Columns S U D I R X G = select, update, delete, insert, references, execute, usage. A cell: y granted, g with grant option, p for some columns only, pg both. 'also' says where else the right comes from: a role, PUBLIC, a system privilege, the owner.",
		func(ctx context.Context, cl *agentapi.Client, acfg config.Agent, a gridArg) (string, error) {
			if strings.TrimSpace(a.Database) == "" {
				return "", fmt.Errorf("fbagent bad-request: database is required")
			}
			q := url.Values{"db": {a.Database}}
			for k, v := range map[string]string{
				"view": a.View, "grantee_type": a.GranteeType, "grantee": a.Grantee, "object_type": a.ObjectType,
				"object": a.Object, "type": a.Type, "display": a.Display, "name": a.Name,
			} {
				if v != "" {
					q.Set(k, v)
				}
			}
			if a.System {
				q.Set("system", "1")
			}
			if a.Fresh {
				q.Set("fresh", "1")
			}
			limit := a.Limit
			if limit <= 0 {
				limit = 200
			}
			q.Set("limit", strconv.Itoa(limit))
			raw, err := cl.DBRightsGrid(ctx, q)
			if err != nil {
				return "", err
			}
			return prettyJSON(raw), nil
		})

	type planArg struct {
		agentArg
		PlanID   string         `json:"plan_id,omitempty" jsonschema:"read a stored plan; without it a new plan is made from targets and intent"`
		Database string         `json:"database,omitempty" jsonschema:"show the statements of this database of the plan (default: the first database that is changed)"`
		Targets  map[string]any `json:"targets,omitempty" jsonschema:"for a new plan"`
		Intent   map[string]any `json:"intent,omitempty" jsonschema:"for a new plan"`
	}
	registerAgentRead(server, gt, "fb_agent_rights_plan", rightsAbout+" Makes or reads a plan of a change (POST /v1/db-rights/plans, GET /v1/db-rights/plans/{id}). A plan changes no database: the agent reads every database of the group, works out the exact statements for each one and stores them for 30 minutes. A database is ready, nothing (already so), blocked (a block note says why), skipped or error. Apply a ready plan with fb_agent_rights_apply. targets: "+rightsTargetsDoc+". intent: "+rightsIntentDoc+".",
		func(ctx context.Context, cl *agentapi.Client, acfg config.Agent, a planArg) (string, error) {
			planID := strings.TrimSpace(a.PlanID)
			if planID == "" {
				if len(a.Targets) == 0 || len(a.Intent) == 0 {
					return "", fmt.Errorf("fbagent bad-request: give plan_id to read a plan, or targets and intent to make one")
				}
				body := map[string]any{"targets": a.Targets, "intent": a.Intent, "requested_by": identity.Caller(ctx).Name}
				start, err := cl.DBRightsPlanCreate(ctx, body)
				if err != nil {
					return "", err
				}
				planID = start.PlanID
			}
			plan, err := waitRightsPlan(ctx, cl, planID, a.Database)
			if err != nil {
				return "", err
			}
			if plan.State == "building" {
				return formatRightsPlan(plan) + fmt.Sprintf("\nThe agent still builds the plan (%d of %d databases). Read it again: fb_agent_rights_plan plan_id=%q.", plan.Done, plan.Total, planID), nil
			}
			// The statements come for one database: ask for the first one
			// that is changed when the caller named none.
			if a.Database == "" {
				if ready := rightsReadyDBs(plan); len(ready) > 0 {
					if one, err := cl.GetDBRightsPlan(ctx, planID, ready[0]); err == nil {
						plan = one
					}
				}
			}
			out := formatRightsPlan(plan)
			if n := len(rightsReadyDBs(plan)); plan.State == "ready" && !plan.Expired && n > 0 {
				out += fmt.Sprintf("\nNext: show the plan to the user. To apply it call %s plan_id=%q; a person approves the request out of band.", agentRightsApplyTool, planID)
				if n > 1 {
					out += fmt.Sprintf(" The statements of another database: fb_agent_rights_plan plan_id=%q database=<path>.", planID)
				}
			}
			return out, nil
		})

	type runsArg struct {
		agentArg
		RunID string `json:"run_id,omitempty" jsonschema:"one run with its databases; without it the list of runs"`
		Limit int    `json:"limit,omitempty" jsonschema:"most runs of the list, newest first"`
	}
	registerAgentRead(server, gt, "fb_agent_rights_runs", "runs of the changes of users, roles and rights (GET /v1/db-rights/runs): one run (run_id) with the state of every database, or the list, newest first. States of a database: done, failed, busy (another change ran), changed (the database changed since the plan; nothing was applied to it), cancelled.",
		func(ctx context.Context, cl *agentapi.Client, acfg config.Agent, a runsArg) (string, error) {
			if id := strings.TrimSpace(a.RunID); id != "" {
				run, err := cl.GetDBRightsRun(ctx, id)
				if err != nil {
					return "", err
				}
				return formatRightsRun(run), nil
			}
			raw, err := cl.GetDBRightsRuns(ctx, a.Limit)
			if err != nil {
				return "", err
			}
			return prettyJSON(raw), nil
		})

	// fb_agent_rights_cancel — Tier 1: a run stops between two databases.
	gt.registerToolEx(server, policy.ToolMeta{Name: agentRightsCancelTool, Tier: 1, Scope: "instance"},
		"Cancel a running change of users, roles and rights (agent of %s). The run stops between two databases: a database that is done stays changed. A run that ended answers 409 conflict.",
		func(ctx context.Context, dbID string, args map[string]any, prog func(float64, string)) (string, error) {
			cl, acfg, err := gt.agentClient(agentStr(args["agent"]))
			if err != nil {
				return "", err
			}
			runID := agentStr(args["run_id"])
			if runID == "" {
				return "", fmt.Errorf("run_id is required")
			}
			raw, err := cl.CancelDBRightsRun(ctx, runID)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("agent %q rights run %s cancel:\n%s", acfg.ID, runID, prettyJSON(raw)), nil
		}, nil)

	// fb_agent_rights_apply — a person approves it out of band.
	mcp.AddTool(server, &mcp.Tool{Name: agentRightsApplyTool, Description: rightsAbout + " Applies a stored plan of fb_agent_rights_plan: GRANT, REVOKE, CREATE ROLE in every ready database of the plan, one transaction for each database. A person approves the request out of band (the fbmcp tray, or fbmcp ctl approve on the server): fb_confirm cannot approve it, and no maintenance window is needed. The approver sees the databases and the exact statements. Then follow the job with fb_job_status and the run with fb_agent_rights_runs."},
		func(ctx context.Context, req *mcp.CallToolRequest, a agentRightsApplyArg) (*mcp.CallToolResult, any, error) {
			msg, denied := gt.requestAgentRightsApply(ctx, a)
			if denied {
				return errText(msg)
			}
			return text(msg), nil, nil
		})
	gt.execs[agentRightsApplyTool] = gt.runAgentRightsApply
}
