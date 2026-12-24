package manager

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jncss/goisam"
)

// The program of the tests is also a false Claude Code.
func TestMain(m *testing.M) {
	if how := os.Getenv("GOISAM_FALSE_CLAUDE"); how != "" {
		falseClaude(how)
		return
	}
	os.Exit(m.Run())
}

func date(s string) int64 {
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return d.UnixMicro()
}

// The data of the shop. Biel has no invoices, and one invoice has no customer.
var (
	shopCities    = map[int64]string{1: "Girona", 2: "Vic", 3: "Girona"}
	shopCustomers = map[int64]string{1: "Anna", 2: "Biel", 3: "Àngels"}
	shopInvoices  = [][]any{ // id, customer, date, total, units, rate
		{int64(1), int64(1), date("2026-01-10"), int64(100), uint64(2), 0.5},
		{int64(2), int64(3), date("2026-01-20"), int64(250), uint64(1), 1.5},
		{int64(3), int64(1), date("2026-03-05"), int64(-40), uint64(3), 2.0},
		{int64(4), nil, date("2025-12-31"), int64(7), uint64(5), 0.0},
	}
)

func openShop(t *testing.T) *Service {
	return open(t, func(tx *goisam.Tx) error {
		key := []goisam.KeyField{{Name: "id"}}
		customers, err := tx.CreateTable(goisam.Def{Name: "customers", Key: key, Fields: []goisam.Field{
			{Name: "id", Kind: goisam.Int64, Serial: true}, {Name: "name", Kind: goisam.String}, {Name: "city", Kind: goisam.String}}})
		if err != nil {
			return err
		}
		for _, id := range slices.Sorted(maps.Keys(shopCities)) {
			err = errors.Join(err, customers.Insert(id, shopCustomers[id], shopCities[id]))
		}
		invoices, e := tx.CreateTable(goisam.Def{Name: "invoices", Key: key, Fields: []goisam.Field{
			{Name: "id", Kind: goisam.Int64, Serial: true}, {Name: "customer", Kind: goisam.Int64, Nullable: true, Ref: "customers"},
			{Name: "date", Kind: goisam.Int64, Time: true}, {Name: "total", Kind: goisam.Int64}, {Name: "units", Kind: goisam.Uint64}, {Name: "rate", Kind: goisam.Float64}},
			Indexes: []goisam.Index{{Name: "customer", Fields: []goisam.KeyField{{Name: "customer"}}}}})
		if err = errors.Join(err, e); err != nil {
			return err
		}
		for _, r := range shopInvoices {
			err = errors.Join(err, invoices.Insert(r...))
		}
		return err
	})
}

func askData(s *Service, args string) (string, error) {
	t := &toolServer{s: s, path: s.path}
	return t.call(ctx, "query", json.RawMessage(args))
}

func TestQuestions(t *testing.T) {
	s := openShop(t)
	for _, c := range []struct{ args, want string }{
		{`{"table": "customers", "fields": ["name"], "order_by": [{"by": "name"}]}`,
			`{"columns":["name"],"rows":[["Àngels"],["Anna"],["Biel"]],"more":false}`},
		{`{"table": "invoices", "fields": ["id", "customer.city", "date"], "where": [{"field": "total", "op": ">=", "value": 7}], "order_by": [{"by": "total", "desc": true}], "limit": 2}`,
			`{"columns":["id","customer.city","date"],"rows":[[2,"Girona","2026-01-20 00:00:00"],[1,"Girona","2026-01-10 00:00:00"]],"more":true}`},
		{`{"table": "invoices", "fields": ["id"], "limit": 1}`, `{"columns":["id"],"rows":[[1]],"more":true}`},
		{`{"table": "invoices", "fields": ["id", "customer.name"], "where": [{"field": "customer", "op": "is NULL"}]}`,
			`{"columns":["id","customer.name"],"rows":[[4,null]],"more":false}`},
		{`{"table": "invoices", "fields": ["id"], "where": [{"field": "date", "op": ">=", "value": "2026-01-01"}, {"field": "customer.name", "op": "starts with", "value": "ANG"}]}`,
			`{"columns":["id"],"rows":[[2]],"more":false}`},
		{`{"table": "invoices", "fields": ["id"], "where": [{"field": "date:month", "op": "=", "value": "2026-01"}]}`,
			`{"columns":["id"],"rows":[[1],[2]],"more":false}`},
		{`{"table": "invoices", "fields": ["id"], "where": [{"field": "customer", "op": "!=", "value": 1}]}`,
			`{"columns":["id"],"rows":[[2],[4]],"more":false}`},
		{`{"table": "invoices", "fields": ["id"], "where": [{"field": "customer.city", "op": "in", "values": ["Girona", "Olot"]}]}`,
			`{"columns":["id"],"rows":[[1],[2],[3]],"more":false}`},
		{`{"table": "customers", "fields": ["name"], "where": [{"field": "id", "op": "not in", "query": {"table": "invoices", "field": "customer"}}]}`,
			`{"columns":["name"],"rows":[["Biel"]],"more":false}`},
		{`{"table": "customers", "fields": ["name"], "where": [{"field": "id", "op": "in", "query": {"table": "invoices", "field": "customer", "where": [{"field": "date", "op": ">", "value": "2026-02-01"}]}}]}`,
			`{"columns":["name"],"rows":[["Anna"]],"more":false}`},
		{`{"table": "invoices", "aggregates": [{"fn": "count"}, {"fn": "count", "field": "customer"}, {"fn": "sum", "field": "total"}, {"fn": "sum", "field": "total", "times": "units"}, {"fn": "sum", "field": "total", "times": "rate"}, {"fn": "min", "field": "date"}, {"fn": "max", "field": "customer.name"}, {"fn": "distinct", "field": "customer"}]}`,
			`{"columns":["count","count(customer)","sum(total)","sum(total*units)","sum(total*rate)","min(date)","max(customer.name)","distinct(customer)"],"rows":[[4,3,317,365,345,"2025-12-31 00:00:00","Anna",2]],"more":false}`},
		{`{"table": "invoices", "where": [{"field": "id", "op": ">", "value": 90}], "aggregates": [{"fn": "count"}, {"fn": "sum", "field": "total"}, {"fn": "avg", "field": "total"}]}`,
			`{"columns":["count","sum(total)","avg(total)"],"rows":[[0,null,null]],"more":false}`},
		{`{"table": "invoices", "group_by": ["date:year", "customer.city"], "aggregates": [{"fn": "avg", "field": "total"}], "order_by": [{"by": "avg(total)", "desc": true}]}`,
			`{"columns":["date:year","customer.city","avg(total)"],"rows":[["2026","Girona",103.33333333333333],["2025",null,7]],"more":false}`},
		{`{"table": "invoices", "group_by": ["customer"], "order_by": [{"by": "count", "desc": true}], "limit": 1}`,
			`{"columns":["customer","count"],"rows":[[1,2]],"more":true}`},
	} {
		got, err := askData(s, c.args)
		if err != nil || got != c.want {
			t.Errorf("%s\n got %s, %v\nwant %s", c.args, got, err, c.want)
		}
	}
	for args, want := range map[string]string{
		`{"table": "nothing"}`:                                                                                               `no table "nothing"`,
		`{"table": "invoices", "fields": ["price"]}`:                                                                         `no field "price"`,
		`{"table": "invoices", "fields": ["total.price"]}`:                                                                   "does not refer",
		`{"table": "invoices", "fields": ["total:month"]}`:                                                                   "not a date",
		`{"table": "invoices", "where": [{"field": "total", "op": "like", "value": "1"}]}`:                                   "unknown condition",
		`{"table": "invoices", "where": [{"field": "total", "op": "=", "value": "x"}]}`:                                      "not a valid int64",
		`{"table": "invoices", "where": [{"field": "total", "op": "=", "value": null}]}`:                                     "",
		`{"table": "invoices", "where": [{"field": "total", "op": "in"}]}`:                                                   "needs values",
		`{"table": "invoices", "where": [{"field": "total", "op": "in", "query": {"table": "customers", "field": "name"}}]}`: "cannot be compared",
		`{"table": "invoices", "aggregates": [{"fn": "sum", "field": "date"}]}`:                                              "not a number",
		`{"table": "invoices", "aggregates": [{"fn": "sum"}]}`:                                                               "needs a field",
		`{"table": "invoices", "aggregates": [{"fn": "count"}], "order_by": [{"by": "total"}]}`:                              "the columns are count",
		`{"table": "invoices", "filter": []}`:                                                                                "unknown field",
	} {
		if _, err := askData(s, args); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error %v, want %q", args, err, want)
		}
	}
}

// TestQuestionLimits checks that a long answer is cut, and that ordering keeps the
// first ones although not all the records are in memory.
func TestQuestionLimits(t *testing.T) {
	const n = 5000
	s := open(t, func(tx *goisam.Tx) error {
		table, err := tx.CreateTable(itemsDef)
		for i := range n {
			err = errors.Join(err, table.Insert(int64(i+1), int64(i*7919%n), strings.Repeat("à", 600)))
		}
		return err
	})
	got, err := askData(s, `{"table": "items", "fields": ["n"], "order_by": [{"by": "n", "desc": true}], "limit": 3}`)
	if want := `{"columns":["n"],"rows":[[4999],[4998],[4997]],"more":true}`; err != nil || got != want {
		t.Errorf("%s, %v", got, err)
	}
	got, err = askData(s, `{"table": "items", "limit": 9999}`)
	var f found
	ok(t, errors.Join(err, json.Unmarshal([]byte(got), &f)))
	if len(got) > maxAnswerBytes+2000 || !f.More || len(f.Rows) == 0 || f.Rows[0][2] != strings.Repeat("à", maxAnswerCell)+"…" {
		t.Errorf("%d bytes, %d rows, more %v", len(got), len(f.Rows), f.More)
	}
}

// post calls a tool server as Claude Code does.
func post(url, token, body string) (int, string, error) {
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("Authorization", token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	return res.StatusCode, string(b), err
}

func TestToolServer(t *testing.T) {
	s := openShop(t)
	srv, err := s.serveTools(ctx, s.path)
	ok(t, err)
	defer srv.close()
	for _, token := range []string{"", "Bearer ", "Bearer x", srv.token} {
		if code, _, err := post(srv.url, token, `{"id": 1, "method": "tools/list"}`); err != nil || code != http.StatusUnauthorized {
			t.Errorf("token %q: %d %v", token, code, err)
		}
	}
	call := func(body string) string {
		t.Helper()
		code, text, err := post(srv.url, "Bearer "+srv.token, body)
		if err != nil || code != http.StatusOK {
			t.Fatalf("%s: %d %v", body, code, err)
		}
		return text
	}
	if code, _, err := post(srv.url, "Bearer "+srv.token, `{"method": "notifications/initialized"}`); err != nil || code != http.StatusAccepted {
		t.Errorf("notification: %d %v", code, err)
	}
	if got := call(`{"id": 1, "method": "initialize", "params": {"protocolVersion": "2025-03-26"}}`); !strings.Contains(got, `"protocolVersion":"2025-03-26"`) {
		t.Error(got)
	}
	var list struct {
		Result struct {
			Tools []struct {
				Name        string
				InputSchema struct {
					Properties map[string]struct{ Enum []string }
				}
			}
		}
	}
	ok(t, json.Unmarshal([]byte(call(`{"id": 1, "method": "tools/list"}`)), &list))
	if len(list.Result.Tools) != 3 {
		t.Fatalf("%+v", list)
	}
	// The pages that it offers are those that there are.
	var pages []string
	files, _ := guide.ReadDir("guide")
	for _, f := range files {
		pages = append(pages, strings.TrimSuffix(f.Name(), ".md"))
	}
	if got := list.Result.Tools[2].InputSchema.Properties["page"].Enum; !slices.Equal(got, pages) {
		t.Errorf("pages %v, want %v", got, pages)
	}
	if got := call(`{"id": 1, "method": "tools/call", "params": {"name": "schema", "arguments": {}}}`); !strings.Contains(got, `\"ref\":\"customers\"`) || !strings.Contains(got, `"isError":false`) {
		t.Error(got)
	}
	for _, params := range []string{`{"name": "goisam_guide", "arguments": {"page": "../tools"}}`, `{"name": "delete"}`, `{"name": "query", "arguments": {"table": "x"}}`} {
		if got := call(`{"id": 1, "method": "tools/call", "params": ` + params + `}`); !strings.Contains(got, `"isError":true`) {
			t.Errorf("%s: %s", params, got)
		}
	}
	// With another file open, it no longer answers.
	_, err = s.Open(filepath.Join(t.TempDir(), "other.db"), true)
	ok(t, err)
	if got := call(`{"id": 1, "method": "tools/call", "params": {"name": "schema"}}`); !strings.Contains(got, "no longer open") {
		t.Error(got)
	}
}

// TestGuide checks that the pages are those of the goisam of go.mod.
func TestGuide(t *testing.T) {
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/jncss/goisam").Output()
	if err != nil {
		t.Skip("there is no go command: ", err)
	}
	files, err := guide.ReadDir("guide")
	ok(t, err)
	lines := func(b []byte) []byte { return bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")) }
	for _, f := range files {
		mine, err := guide.ReadFile("guide/" + f.Name())
		ok(t, err)
		theirs, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(out)), "docs", "en", f.Name()))
		if err != nil || !bytes.Equal(lines(mine), lines(theirs)) {
			t.Errorf("%s is not that of this version of goisam: run make guide (%v)", f.Name(), err)
		}
	}
}

// falseClaude does what Claude Code would. What it finds wrong is its answer.
func falseClaude(how string) {
	if len(os.Args) == 3 && os.Args[1] == "auth" {
		if how == "out" {
			fmt.Println(`{"loggedIn": false, "authMethod": "none"}`)
			os.Exit(1)
		}
		fmt.Println(`{"loggedIn": true, "authMethod": "claude.ai", "subscriptionType": "pro"}`)
		return
	}
	flags := flag.NewFlagSet("claude", flag.ExitOnError)
	texts := map[string]*string{}
	for _, name := range []string{"output-format", "setting-sources", "mcp-config", "tools", "allowedTools", "permission-mode", "system-prompt-file", "model", "resume"} {
		texts[name] = flags.String(name, "-", "")
	}
	for _, name := range []string{"p", "verbose", "include-partial-messages", "strict-mcp-config", "disable-slash-commands"} {
		flags.Bool(name, false, "")
	}
	flags.Parse(os.Args[1:])
	say := func(v any) { b, _ := json.Marshal(v); fmt.Println(string(b)) }
	type m = map[string]any
	message := func(content m) {
		say(m{"type": "assistant", "session_id": "s1", "message": m{"content": []m{content}}})
	}
	result := func(text string, isError bool) {
		say(m{"type": "result", "subtype": "success", "session_id": "s1", "is_error": isError, "result": text})
	}
	question, _ := io.ReadAll(os.Stdin)
	switch how {
	case "fails":
		fmt.Fprintln(os.Stderr, "No conversation found")
		os.Exit(1)
	case "limit":
		say(m{"type": "assistant", "session_id": "s1", "error": "rate_limit", "message": m{"content": []m{{"type": "text", "text": "limit"}}}})
		result("You've hit your limit", true)
		os.Exit(1)
	case "out":
		say(m{"type": "assistant", "session_id": "s1", "error": "authentication_failed", "message": m{"content": []m{{"type": "text", "text": "Not logged in"}}}})
		result("Not logged in", true)
		os.Exit(1)
	case "slow":
		message(m{"type": "text", "text": "wait"})
		time.Sleep(time.Minute)
		return
	}
	var problems []string
	for _, v := range os.Environ() {
		if strings.HasPrefix(v, "ANTHROPIC_") {
			problems = append(problems, v)
		}
	}
	if *texts["tools"] != "" || *texts["setting-sources"] != "" || *texts["allowedTools"] != "mcp__goisam" {
		problems = append(problems, fmt.Sprint(os.Args))
	}
	if system, err := os.ReadFile(*texts["system-prompt-file"]); err != nil || !strings.Contains(string(system), `"test.db"`) || strings.Contains(string(system), "{file}") || strings.Contains(string(system), "{version}") || strings.Contains(string(system), "{today}") {
		problems = append(problems, "the system prompt")
	}
	var config struct {
		Servers map[string]struct {
			URL     string
			Headers map[string]string
		} `json:"mcpServers"`
	}
	b, err := os.ReadFile(*texts["mcp-config"])
	if err := errors.Join(err, json.Unmarshal(b, &config)); err != nil {
		problems = append(problems, err.Error())
	}
	say(m{"type": "stream_event", "event": m{"type": "content_block_start", "content_block": m{"type": "text"}}})
	for _, text := range []string{"I ", "look."} {
		say(m{"type": "stream_event", "event": m{"type": "content_block_delta", "delta": m{"type": "text_delta", "text": text}}})
	}
	message(m{"type": "text", "text": "I look."})
	args := m{"table": "customers", "aggregates": []m{{"fn": "count"}}}
	message(m{"type": "tool_use", "name": "mcp__goisam__query", "input": args})
	body, _ := json.Marshal(m{"id": 1, "method": "tools/call", "params": m{"name": "query", "arguments": args}})
	_, answer, err := post(config.Servers["goisam"].URL, config.Servers["goisam"].Headers["Authorization"], string(body))
	if err != nil || !strings.Contains(answer, `[[3]]`) {
		problems = append(problems, answer, fmt.Sprint(err))
	}
	fmt.Println("this is not JSON")
	message(m{"type": "text", "text": fmt.Sprintf("%q resume=%s model=%s problems=%v", question, *texts["resume"], *texts["model"], problems)})
	result("", false)
}

func withFalseClaude(t *testing.T, how string) *Service {
	t.Helper()
	t.Setenv("GOISAM_FALSE_CLAUDE", how)
	t.Setenv("ANTHROPIC_API_KEY", "sk-secret")
	s := openShop(t)
	me, err := os.Executable()
	ok(t, err)
	s.opts.Claude, s.opts.Config = me, t.TempDir()
	return s
}

// wholeAnswer waits for the end of the answer.
func wholeAnswer(t *testing.T, s *Service) (a Answer) {
	t.Helper()
	for version := -1; !a.Done; version = a.Version {
		var err error
		a, err = s.Answer(ctx, version)
		ok(t, err)
	}
	return a
}

func TestAsk(t *testing.T) {
	s := withFalseClaude(t, "answers")
	state, err := s.Assistant(ctx)
	if err != nil || !state.LoggedIn || state.Plan != "pro" {
		t.Fatalf("%+v %v", state, err)
	}
	fails(t, s.Ask(" ", ""), "question", "required")
	fails(t, s.Ask("x", "--resume"), "", "Unknown model")
	check := func(want string) {
		t.Helper()
		a := wholeAnswer(t, s)
		if a.Error != nil || len(a.Parts) != 3 || a.Parts[0] != (Part{Kind: "text", Text: "I look."}) || a.Parts[1].Kind != "query" || a.Parts[1].Text != "customers" || a.Parts[2].Text != want {
			t.Fatalf("%+v %v\nwant %s", a, a.Error, want)
		}
	}
	ok(t, s.Ask("/help me", ""))
	check(`"Question:\n/help me" resume=- model=- problems=[]`)
	ok(t, s.Ask("more", "haiku"))
	check(`"Question:\nmore" resume=s1 model=haiku problems=[]`)
	s.ForgetChat()
	ok(t, s.Ask("other", ""))
	check(`"Question:\nother" resume=- model=- problems=[]`)
	// The files with the token are gone.
	if left, _ := filepath.Glob(filepath.Join(s.opts.Config, "assistant", "*")); len(left) != 0 {
		t.Errorf("left: %v", left)
	}
}

func TestAskFails(t *testing.T) {
	for how, want := range map[string]Error{
		"fails": {Message: "Claude Code has failed: No conversation found"},
		"limit": {Message: "You've hit your limit"},
		"out":   {Message: "You have to sign in to Claude Code", Code: codeLogin},
	} {
		t.Run(how, func(t *testing.T) {
			s := withFalseClaude(t, how)
			ok(t, s.Ask("x", ""))
			if a := wholeAnswer(t, s); a.Error == nil || *a.Error != want || len(a.Parts) != 0 {
				t.Errorf("%+v %v", a, a.Error)
			}
			if state, err := s.Assistant(ctx); err != nil || state.LoggedIn != (how != "out") {
				t.Errorf("%+v %v", state, err)
			}
		})
	}
	s := New(Options{})
	fails(t, s.Ask("x", ""), "", "no file open")
}

func TestStopAnswer(t *testing.T) {
	s := withFalseClaude(t, "slow")
	begins := func() {
		t.Helper()
		ok(t, s.Ask("x", ""))
		for version := -1; ; {
			a, err := s.Answer(ctx, version)
			ok(t, err)
			if len(a.Parts) > 0 {
				return
			}
			version = a.Version
		}
	}
	begins()
	fails(t, s.Ask("y", ""), "", "still answering")
	s.StopAnswer()
	if a := wholeAnswer(t, s); a.Error == nil || a.Error.Code != codeStopped || a.Parts[0].Text != "wait" {
		t.Errorf("%+v %v", a, a.Error)
	}
	begins()
	start := time.Now()
	ok(t, s.Close()) // it does not wait for the answer
	if d := time.Since(start); d > 20*time.Second {
		t.Error(d)
	}
	if a := wholeAnswer(t, s); !a.Done {
		t.Error("it goes on")
	}
}

func TestClaudeEnv(t *testing.T) {
	t.Setenv("NO_PROXY", "intranet")
	got := claudeEnv([]string{"PATH=/bin", "ANTHROPIC_API_KEY=x", "ANTHROPIC_BASE_URL=x", "CLAUDE_CODE_USE_BEDROCK=1", "CLAUDECODE=1", "CLAUDE_CODE_OAUTH_TOKEN=t", "CLAUDE_CONFIG_DIR=/c"})
	want := []string{"PATH=/bin", "CLAUDE_CODE_OAUTH_TOKEN=t", "CLAUDE_CONFIG_DIR=/c", "NO_PROXY=127.0.0.1,intranet"}
	if len(got) < 4 || !slices.Equal(got[:4], want) {
		t.Errorf("%q", got)
	}
}

func TestSaveCode(t *testing.T) {
	s, dir := New(Options{}), t.TempDir()
	for name, c := range map[string][2]string{
		"a.go":  {"package  a\nvar x=1", "package a\n\nvar x = 1\n"},
		"b.go":  {"this is not Go", "this is not Go"},
		"c.txt": {"a  b", "a  b"},
	} {
		path := filepath.Join(dir, name)
		ok(t, s.SaveCode(path, c[0]))
		if b, err := os.ReadFile(path); err != nil || string(b) != c[1] {
			t.Errorf("%s: %q %v", name, b, err)
		}
		fails(t, s.SaveCode(path, "x"), "file", "already exists")
	}
}
