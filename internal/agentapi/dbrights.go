package agentapi

// The users, roles and rights of databases: the /v1/db-rights/... routes of
// fbagent. A change is made in two steps. A plan is a check the agent stores:
// it changes nothing and holds the exact statements for each database. An
// apply runs a stored plan, one transaction for each database.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
)

// DBRightsNote is one line the planner wrote for a database: info, warning
// or block.
type DBRightsNote struct {
	Level string `json:"level"`
	Code  string `json:"code"`
	Text  string `json:"text"`
}

// DBRightsPlanDB is one database of a plan. Statements, Stays and the notes
// of level info come only for the database the request named.
type DBRightsPlanDB struct {
	Database       string         `json:"database"`
	State          string         `json:"state"` // pending, ready, nothing, blocked, skipped, error
	Reason         string         `json:"reason,omitempty"`
	Message        string         `json:"message,omitempty"`
	StatementCount int            `json:"statement_count"`
	Statements     []string       `json:"statements,omitempty"`
	Notes          []DBRightsNote `json:"notes,omitempty"`
	Stays          []string       `json:"stays,omitempty"`
}

// DBRightsPlan is a stored plan as GET /v1/db-rights/plans/{id} answers it.
type DBRightsPlan struct {
	PlanID     string           `json:"plan_id"`
	Kind       string           `json:"kind"`
	Grantee    string           `json:"grantee"`
	State      string           `json:"state"` // building, ready, failed, applied
	Message    string           `json:"message,omitempty"`
	Databases  []DBRightsPlanDB `json:"databases"`
	Expired    bool             `json:"expired"`
	Done       int              `json:"done"`
	Total      int              `json:"total"`
	Counts     map[string]int   `json:"counts"`
	Statements int              `json:"statements"`
	ExpiresAt  string           `json:"expires_at"`
}

// DBRightsStart is the 202 of a new plan (PlanID) or of an apply (RunID).
type DBRightsStart struct {
	PlanID string `json:"plan_id"`
	RunID  string `json:"run_id"`
	State  string `json:"state"`
	Total  int    `json:"total"`
}

// DBRightsRunDB is one database of a run.
type DBRightsRunDB struct {
	Database   string `json:"database"`
	State      string `json:"state"` // pending, done, failed, busy, changed, cancelled
	Statements int    `json:"statements"`
	Error      string `json:"error,omitempty"`
}

// DBRightsRun is one apply of a plan.
type DBRightsRun struct {
	RunID       string          `json:"run_id"`
	PlanID      string          `json:"plan_id"`
	Kind        string          `json:"kind"`
	Grantee     string          `json:"grantee"`
	RequestedBy string          `json:"requested_by"`
	StartedAt   string          `json:"started_at"`
	FinishedAt  string          `json:"finished_at"`
	State       string          `json:"state"` // running, done, partial, failed, cancelled
	Counts      map[string]int  `json:"counts"`
	Databases   []DBRightsRunDB `json:"databases"`
}

// DBRightsTargets lists what a plan can be aimed at: the databases the agent
// knows (with the reason a database is skipped), the group jobs whose scope
// can name the databases, and the security databases.
func (c *Client) DBRightsTargets(ctx context.Context) (json.RawMessage, error) {
	var out json.RawMessage
	return out, c.do(ctx, http.MethodGet, "/v1/db-rights/targets", nil, nil, &out)
}

// DBRightsGrantees reads the users, the roles and the membership of one
// database. fresh reads the database again and not the agent's short cache.
func (c *Client) DBRightsGrantees(ctx context.Context, db string, fresh bool) (json.RawMessage, error) {
	q := url.Values{"db": {db}}
	if fresh {
		q.Set("fresh", "1")
	}
	var out json.RawMessage
	return out, c.do(ctx, http.MethodGet, "/v1/db-rights/grantees", q, nil, &out)
}

// DBRightsGrid reads the grid of rights: by grantee (the objects and the
// rights of one grantee) or by object (the grantees of one object).
func (c *Client) DBRightsGrid(ctx context.Context, q url.Values) (json.RawMessage, error) {
	var out json.RawMessage
	return out, c.do(ctx, http.MethodGet, "/v1/db-rights/grid", q, nil, &out)
}

// DBRightsPlanCreate asks the agent to build a plan: body is
// {"targets": ..., "intent": ...}. The plan is built in the background.
func (c *Client) DBRightsPlanCreate(ctx context.Context, body any) (DBRightsStart, error) {
	var out DBRightsStart
	return out, c.do(ctx, http.MethodPost, "/v1/db-rights/plans", nil, body, &out)
}

// GetDBRightsPlan reads a stored plan. With db the answer carries the
// statements of that database.
func (c *Client) GetDBRightsPlan(ctx context.Context, planID, db string) (DBRightsPlan, error) {
	var q url.Values
	if db != "" {
		q = url.Values{"db": {db}}
	}
	var out DBRightsPlan
	return out, c.do(ctx, http.MethodGet, "/v1/db-rights/plans/"+url.PathEscape(planID), q, nil, &out)
}

// ApplyDBRightsPlan starts the run of a stored plan.
func (c *Client) ApplyDBRightsPlan(ctx context.Context, planID, requestedBy string) (DBRightsStart, error) {
	var out DBRightsStart
	body := map[string]string{"requested_by": requestedBy}
	return out, c.do(ctx, http.MethodPost, "/v1/db-rights/plans/"+url.PathEscape(planID)+"/apply", nil, body, &out)
}

// GetDBRightsRun reads one run.
func (c *Client) GetDBRightsRun(ctx context.Context, runID string) (DBRightsRun, error) {
	var out DBRightsRun
	return out, c.do(ctx, http.MethodGet, "/v1/db-rights/runs/"+url.PathEscape(runID), nil, nil, &out)
}

// GetDBRightsRuns lists the runs, newest first.
func (c *Client) GetDBRightsRuns(ctx context.Context, limit int) (json.RawMessage, error) {
	var q url.Values
	if limit > 0 {
		q = url.Values{"limit": {strconv.Itoa(limit)}}
	}
	var out json.RawMessage
	return out, c.do(ctx, http.MethodGet, "/v1/db-rights/runs", q, nil, &out)
}

// CancelDBRightsRun asks a run to stop: it stops between two databases.
func (c *Client) CancelDBRightsRun(ctx context.Context, runID string) (json.RawMessage, error) {
	var out json.RawMessage
	return out, c.do(ctx, http.MethodDelete, "/v1/db-rights/runs/"+url.PathEscape(runID), nil, nil, &out)
}
