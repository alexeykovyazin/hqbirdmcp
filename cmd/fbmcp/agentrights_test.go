package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aleks/fbmcp/internal/config"
	"github.com/aleks/fbmcp/internal/gate"
)

// rightsStub stands in for the /v1/db-rights routes of fbagent. The plan id
// picks the answer: p-ready (two ready databases and a blocked one),
// p-building, p-expired, p-nothing, p-slow (its run stays running), p-used
// (its apply answers 409).
type rightsStub struct {
	mu      sync.Mutex
	posts   []map[string]any // bodies of POST plans
	applies []map[string]any // bodies of POST plans/{id}/apply
	grid    string           // the last query of GET grid
	cancels int
}

const rightsStatement = `GRANT SELECT ON \"T1\" TO USER \"ANGELA\"`

func rightsStubPlan(id, db string) string {
	head := `{"plan_id":"` + id + `","kind":"changes","grantee":"ANGELA","expires_at":"2026-12-14T12:30:00Z",`
	switch id {
	case "p-building":
		return head + `"state":"building","done":1,"total":3,"counts":{"pending":2,"ready":1},"statements":0,"databases":[{"database":"/data/a.fdb","state":"ready","statement_count":1},{"database":"/data/b.fdb","state":"pending"}]}`
	case "p-expired":
		return head + `"state":"ready","expired":true,"counts":{"ready":1},"statements":1,"databases":[{"database":"/data/a.fdb","state":"ready","statement_count":1}]}`
	case "p-nothing":
		return head + `"state":"ready","counts":{"nothing":1},"statements":0,"databases":[{"database":"/data/a.fdb","state":"nothing"}]}`
	}
	one := func(path string) string {
		s := `{"database":"` + path + `","state":"ready","statement_count":1`
		if db == path {
			s += `,"statements":["` + rightsStatement + `"],"notes":[{"level":"info","code":"n1","text":"an info note"}],"stays":["SELECT on T2 through the role APP"]`
		}
		return s + `}`
	}
	return head + `"state":"ready","done":3,"total":3,"counts":{"ready":2,"blocked":1},"statements":2,"databases":[` +
		one("/data/a.fdb") + `,` + one("/data/b.fdb") + `,` +
		`{"database":"/data/c.fdb","state":"blocked","notes":[{"level":"block","code":"no_role","text":"the role APP is not in this database"}]}]}`
}

func (s *rightsStub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	write := func(status int, body string) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
	body := func() map[string]any {
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		return m
	}
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/v1/db-rights/"), "/"), "/")
	if !strings.HasPrefix(r.URL.Path, "/v1/db-rights/") {
		write(404, `{"error":{"code":"not_found","message":"no route"}}`)
		return
	}
	switch {
	case len(parts) == 1 && parts[0] == "targets":
		write(200, `{"databases":[{"database":"/data/a.fdb"}],"jobs":[],"security_databases":[{"id":"default"}],"limit":500,"enabled":true}`)
	case len(parts) == 1 && parts[0] == "grantees":
		write(200, `{"database":"`+r.URL.Query().Get("db")+`","users":[{"name":"ANGELA"}],"roles":[{"name":"APP"}]}`)
	case len(parts) == 1 && parts[0] == "grid":
		s.grid = r.URL.RawQuery
		write(200, `{"view":"grantee","columns":["S","U","D","I","R","X","G"],"rows":[{"type":"table","name":"T1","cells":{"S":"y"}}],"total":1}`)
	case len(parts) == 1 && parts[0] == "plans" && r.Method == http.MethodPost:
		s.posts = append(s.posts, body())
		write(202, `{"plan_id":"p-ready","state":"building","total":3}`)
	case len(parts) == 2 && parts[0] == "plans":
		write(200, rightsStubPlan(parts[1], r.URL.Query().Get("db")))
	case len(parts) == 3 && parts[0] == "plans" && parts[2] == "apply":
		s.applies = append(s.applies, body())
		if parts[1] == "p-used" {
			write(409, `{"error":{"code":"conflict","message":"the plan was applied already"}}`)
			return
		}
		write(202, `{"run_id":"r-`+strings.TrimPrefix(parts[1], "p-")+`","state":"running","total":2}`)
	case len(parts) == 1 && parts[0] == "runs":
		write(200, `{"runs":[{"run_id":"r-ready","state":"partial"}]}`)
	case len(parts) == 2 && parts[0] == "runs" && r.Method == http.MethodDelete:
		s.cancels++
		write(200, `{"run_id":"`+parts[1]+`","cancel_requested":true}`)
	case len(parts) == 2 && parts[0] == "runs":
		state := "partial"
		if parts[1] == "r-slow" {
			state = "running"
		}
		write(200, `{"run_id":"`+parts[1]+`","plan_id":"p-ready","kind":"changes","grantee":"ANGELA","requested_by":"tester","state":"`+state+`","counts":{"done":1,"changed":1},`+
			`"databases":[{"database":"/data/a.fdb","state":"done","statements":1},{"database":"/data/b.fdb","state":"changed","statements":0,"error":"the database changed since the plan"}]}`)
	default:
		write(404, `{"error":{"code":"not_found","message":"no route `+r.URL.Path+`"}}`)
	}
}

func newRightsGT(t *testing.T) (*gatedTools, *mcp.Server, *rightsStub) {
	t.Helper()
	gt := newTestGT(t)
	stub := &rightsStub{}
	srv := httptest.NewServer(stub)
	t.Cleanup(srv.Close)
	t.Setenv("FBMCP_TEST_AGENT_TOKEN", "tok9")
	cfg := gt.live()
	cfg.Agents = []config.Agent{{ID: "ag1", BaseURL: srv.URL, TokenEnv: "FBMCP_TEST_AGENT_TOKEN"}}
	gt.cfg = config.NewHandle(cfg)
	oldP, oldR, oldE := rightsPlanWait, rightsRunWait, rightsPollEvery
	rightsPlanWait, rightsRunWait, rightsPollEvery = 50*time.Millisecond, 50*time.Millisecond, 10*time.Millisecond
	t.Cleanup(func() { rightsPlanWait, rightsRunWait, rightsPollEvery = oldP, oldR, oldE })
	server := mcp.NewServer(&mcp.Implementation{Name: "rights-test", Version: "0"}, nil)
	registerAgentTools(server, gt)
	return gt, server, stub
}

// An apply is approved by a person: the request goes to the out-of-band
// queue for every identity, with no token in the reply and no window.
func TestRightsApplyGatePaths(t *testing.T) {
	gt, _, stub := newRightsGT(t)
	ctx := context.Background()

	// What cannot be applied makes no request.
	for _, tc := range []struct{ plan, want string }{
		{"", "plan_id is required"},
		{"p-building", "still builds the plan"},
		{"p-expired", "the plan expired"},
		{"p-nothing", "no database to change"},
	} {
		msg, denied := gt.requestAgentRightsApply(ctx, agentRightsApplyArg{PlanID: tc.plan})
		if !denied || !contains(msg, tc.want) {
			t.Fatalf("plan %q: denied=%v msg=%q", tc.plan, denied, msg)
		}
	}
	if n := len(gt.st.Pending()); n != 0 {
		t.Fatalf("%d pending request(s) for plans that cannot be applied", n)
	}

	// A ready plan: the approver sees the databases, the block of the third
	// one and the exact statements of the two that are changed.
	msg, denied := gt.requestAgentRightsApply(ctx, agentRightsApplyArg{PlanID: "p-ready", Reason: "ticket 7"})
	if denied {
		t.Fatalf("ready plan denied: %q", msg)
	}
	for _, want := range []string{
		"apply the stored plan p-ready", "changes for ANGELA", "[ready] /data/a.fdb: 1 statement(s)", "[blocked] /data/c.fdb",
		"block: the role APP is not in this database", "Statements for /data/a.fdb:", "Statements for /data/b.fdb:",
		`GRANT SELECT ON "T1" TO USER "ANGELA";`, "out-of-band",
	} {
		if !contains(msg, want) {
			t.Fatalf("the impact misses %q:\n%s", want, msg)
		}
	}
	if contains(msg, "In-band token") || contains(msg, "maintenance window") {
		t.Fatalf("the reply offers a token or asks for a window:\n%s", msg)
	}
	pend := gt.st.Pending()
	if len(pend) != 1 || pend[0].Tool != agentRightsApplyTool || !pend[0].OOBOnly || pend[0].Tier != 1 {
		t.Fatalf("pending = %+v", pend)
	}
	// The chat cannot approve it; the operator can.
	if _, err := gt.g.Confirm(pend[0].ID, pend[0].Identity, gate.ChannelInBand, "any"); !errors.Is(err, gate.ErrOOBOnly) {
		t.Fatalf("in-band confirm: %v", err)
	}
	if _, err := gt.g.Confirm(pend[0].ID, pend[0].Identity, gate.ChannelOutOfBand, ""); err != nil {
		t.Fatalf("out-of-band approve: %v", err)
	}

	// A preview makes no request.
	msg, denied = gt.requestAgentRightsApply(ctx, agentRightsApplyArg{PlanID: "p-ready", Mode: "preview"})
	if denied || !contains(msg, "Statements for /data/a.fdb:") || len(gt.st.Pending()) != 0 {
		t.Fatalf("preview: denied=%v pending=%d msg=%q", denied, len(gt.st.Pending()), msg)
	}
	stub.mu.Lock()
	defer stub.mu.Unlock()
	if len(stub.applies) != 0 {
		t.Fatalf("the request path applied a plan: %v", stub.applies)
	}
}

func TestRightsApplyExecutor(t *testing.T) {
	gt, _, stub := newRightsGT(t)
	ctx := context.Background()
	prog := func(float64, string) {}
	exec := gt.execs[agentRightsApplyTool]

	out, err := exec(ctx, "", map[string]any{"plan_id": "p-ready", "_grant_identity": "tester"}, prog)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	for _, want := range []string{"Run r-ready of plan p-ready", "state partial", "[done] /data/a.fdb: 1 statement(s)", "[changed] /data/b.fdb", "the database changed since the plan"} {
		if !contains(out, want) {
			t.Fatalf("apply out misses %q:\n%s", want, out)
		}
	}
	if contains(out, "Still running") {
		t.Fatalf("an ended run reads as running:\n%s", out)
	}
	stub.mu.Lock()
	body := stub.applies[len(stub.applies)-1]
	stub.mu.Unlock()
	if body["requested_by"] != "tester" {
		t.Fatalf("apply body = %v", body)
	}

	// A long run: the id and how to follow it.
	out, err = exec(ctx, "", map[string]any{"plan_id": "p-slow", "_grant_identity": "tester"}, prog)
	if err != nil || !contains(out, "Still running") || !contains(out, `fb_agent_rights_runs run_id="r-slow"`) || !contains(out, agentRightsCancelTool) {
		t.Fatalf("slow: %v %q", err, out)
	}

	// The agent refuses: nothing was applied, and what to do.
	if _, err = exec(ctx, "", map[string]any{"plan_id": "p-used"}, prog); err == nil || !contains(err.Error(), "applied already") || !contains(err.Error(), "make a new one") {
		t.Fatalf("used plan: %v", err)
	}
	if _, err = exec(ctx, "", map[string]any{}, prog); err == nil {
		t.Fatal("apply without plan_id accepted")
	}

	out, err = gt.execs[agentRightsCancelTool](ctx, "", map[string]any{"run_id": "r-slow"}, prog)
	if err != nil || !contains(out, "cancel_requested") || stub.cancels != 1 {
		t.Fatalf("cancel: %v %q", err, out)
	}
	if _, err := gt.execs[agentRightsCancelTool](ctx, "", map[string]any{}, prog); err == nil {
		t.Fatal("cancel without run_id accepted")
	}
}

func TestRightsReadToolsOverMCP(t *testing.T) {
	_, server, stub := newRightsGT(t)
	srvConn, cliConn := net.Pipe()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	go server.Run(ctx, &mcp.IOTransport{Reader: srvConn, Writer: srvConn})
	defer cliConn.Close()
	sess, err := mcp.NewClient(&mcp.Implementation{Name: "rights-test-client", Version: "0"}, nil).
		Connect(ctx, &mcp.IOTransport{Reader: cliConn, Writer: cliConn}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	call := func(name string, args map[string]any) (string, bool) {
		t.Helper()
		res, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		tc, _ := res.Content[0].(*mcp.TextContent)
		return tc.Text, res.IsError
	}
	if s, isErr := call("fb_agent_rights_targets", map[string]any{}); isErr || !contains(s, "security_databases") {
		t.Fatalf("targets: %v %q", isErr, s)
	}
	if s, isErr := call("fb_agent_rights_grantees", map[string]any{"database": "/data/a.fdb"}); isErr || !contains(s, "ANGELA") || !contains(s, "/data/a.fdb") {
		t.Fatalf("grantees: %v %q", isErr, s)
	}
	if s, isErr := call("fb_agent_rights_grantees", map[string]any{"database": " "}); !isErr || !contains(s, "database is required") {
		t.Fatalf("grantees without a database: %v %q", isErr, s)
	}
	if s, isErr := call("fb_agent_rights_grid", map[string]any{"database": "/data/a.fdb", "grantee": "ANGELA", "display": "granted", "system": true}); isErr || !contains(s, `"T1"`) {
		t.Fatalf("grid: %v %q", isErr, s)
	}
	stub.mu.Lock()
	q := stub.grid
	stub.mu.Unlock()
	for _, want := range []string{"db=%2Fdata%2Fa.fdb", "grantee=ANGELA", "display=granted", "system=1", "limit=200"} {
		if !contains(q, want) {
			t.Fatalf("grid query %q misses %q", q, want)
		}
	}

	// A new plan: the body goes to the agent as it was given, and the reply
	// shows the statements of the first database that is changed.
	targets := map[string]any{"source": "list", "databases": []any{"/data/a.fdb", "/data/b.fdb", "/data/c.fdb"}}
	intent := map[string]any{"kind": "changes", "changes": []any{map[string]any{
		"action": "grant", "grantee_type": "user", "grantee": "ANGELA", "privilege": "S", "object_type": "table", "object": "T1"}}}
	s, isErr := call("fb_agent_rights_plan", map[string]any{"targets": targets, "intent": intent})
	if isErr {
		t.Fatalf("plan: %q", s)
	}
	for _, want := range []string{
		"Plan p-ready: changes for ANGELA", "blocked 1, ready 2", "Statements for /data/a.fdb:", `GRANT SELECT ON "T1" TO USER "ANGELA";`,
		"note: an info note", "SELECT on T2 through the role APP", `fb_agent_rights_apply plan_id="p-ready"`, "out of band",
	} {
		if !contains(s, want) {
			t.Fatalf("the plan misses %q:\n%s", want, s)
		}
	}
	if contains(s, "Statements for /data/b.fdb:") {
		t.Fatalf("the plan shows a second database unasked:\n%s", s)
	}
	stub.mu.Lock()
	post := stub.posts[len(stub.posts)-1]
	stub.mu.Unlock()
	if tg, _ := post["targets"].(map[string]any); tg["source"] != "list" {
		t.Fatalf("plan body = %v", post)
	}
	if in, _ := post["intent"].(map[string]any); in["kind"] != "changes" || post["requested_by"] == "" {
		t.Fatalf("plan body = %v", post)
	}

	// A stored plan, with the statements of a named database.
	if s, isErr := call("fb_agent_rights_plan", map[string]any{"plan_id": "p-ready", "database": "/data/b.fdb"}); isErr || !contains(s, "Statements for /data/b.fdb:") || contains(s, "Statements for /data/a.fdb:") {
		t.Fatalf("plan by id: %v %q", isErr, s)
	}
	if s, isErr := call("fb_agent_rights_plan", map[string]any{"plan_id": "p-building"}); isErr || !contains(s, "still builds the plan (1 of 3 databases)") || contains(s, "fb_agent_rights_apply") {
		t.Fatalf("building plan: %v %q", isErr, s)
	}
	if s, isErr := call("fb_agent_rights_plan", map[string]any{"intent": intent}); !isErr || !contains(s, "targets and intent") {
		t.Fatalf("plan without targets: %v %q", isErr, s)
	}
	if s, isErr := call("fb_agent_rights_runs", map[string]any{}); isErr || !contains(s, "r-ready") {
		t.Fatalf("runs: %v %q", isErr, s)
	}
	if s, isErr := call("fb_agent_rights_runs", map[string]any{"run_id": "r-ready"}); isErr || !contains(s, "Run r-ready of plan p-ready") || !contains(s, "requested by tester") {
		t.Fatalf("one run: %v %q", isErr, s)
	}
	// The apply over MCP makes the request and shows no token.
	if s, isErr := call("fb_agent_rights_apply", map[string]any{"plan_id": "p-ready"}); isErr || contains(s, "In-band token") || !contains(s, "out-of-band") {
		t.Fatalf("apply over MCP: %v %q", isErr, s)
	}
}
