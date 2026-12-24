package manager

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/jncss/goisam"
)

// guide has the pages of the guide of goisam that help to write programs, from the
// version of go.mod. They are copied with make guide.
//
//go:embed guide/*.md
var guide embed.FS

// toolServer gives Claude Code the tools to look at the open file: a server of the
// Model Context Protocol, only for this computer and for who knows the token. No tool
// can change anything.
type toolServer struct {
	s     *Service
	path  string // the file that the conversation is about
	token string
	url   string
	http  *http.Server
	ctx   context.Context // ends with the answer
}

func (s *Service) serveTools(ctx context.Context, path string) (*toolServer, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	t := &toolServer{s: s, path: path, token: rand.Text(), url: "http://" + l.Addr().String() + "/mcp", ctx: ctx}
	t.http = &http.Server{Handler: t, ReadHeaderTimeout: 10 * time.Second}
	go t.http.Serve(l)
	return t, nil
}

func (t *toolServer) close() { t.http.Close() }

// config is what Claude Code needs to find the server.
func (t *toolServer) config() []byte {
	b, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{toolsName: map[string]any{
		"type": "http", "url": t.url, "headers": map[string]string{"Authorization": "Bearer " + t.token},
	}}})
	return b
}

const toolsName = "goisam"

type rpcRequest struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (t *toolServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+t.token)) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if r.Method != http.MethodPost { // there are no messages of its own to send
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "only POST", http.StatusMethodNotAllowed)
		return
	}
	var req rpcRequest
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
	if err == nil {
		err = json.Unmarshal(b, &req)
	}
	if err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	if len(req.ID) == 0 { // a notification
		w.WriteHeader(http.StatusAccepted)
		return
	}
	answer := map[string]any{"jsonrpc": "2.0", "id": req.ID}
	if result, e := t.handle(r.Context(), req); e != nil {
		answer["error"] = e
	} else {
		answer["result"] = result
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(answer)
}

func (t *toolServer) handle(ctx context.Context, req rpcRequest) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		json.Unmarshal(req.Params, &p)
		if p.ProtocolVersion == "" {
			p.ProtocolVersion = "2025-06-18"
		}
		mine, _ := Versions()
		return map[string]any{
			"protocolVersion": p.ProtocolVersion, // what is used here is the same in all of them
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": toolsName, "version": mine},
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": json.RawMessage(toolList)}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, &rpcError{-32602, err.Error()}
		}
		// Either the call or the whole answer can be stopped.
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		defer context.AfterFunc(t.ctx, cancel)()
		text, err := t.call(ctx, p.Name, p.Arguments)
		if err != nil {
			text = err.Error()
		}
		return map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}, "isError": err != nil}, nil
	}
	return nil, &rpcError{-32601, "unknown method " + req.Method}
}

func (t *toolServer) call(ctx context.Context, name string, args json.RawMessage) (string, error) {
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	read := func(v any) error {
		d := json.NewDecoder(strings.NewReader(string(args)))
		d.DisallowUnknownFields() // a condition with another name must not be ignored
		return d.Decode(v)
	}
	var result any
	switch name {
	case "schema":
		var a struct {
			Tables []string `json:"tables"`
		}
		if err := read(&a); err != nil {
			return "", err
		}
		err := t.view(ctx, func(tx *goisam.Tx) (err error) {
			result, err = t.s.schema(tx, a.Tables)
			return err
		})
		if err != nil {
			return "", err
		}
	case "query":
		var q question
		if err := read(&q); err != nil {
			return "", err
		}
		err := t.view(ctx, func(tx *goisam.Tx) (err error) {
			result, err = newAsker(t.s, tx).answer(q)
			return err
		})
		if err != nil {
			return "", err
		}
	case "goisam_guide":
		var a struct {
			Page string `json:"page"`
		}
		if err := read(&a); err != nil {
			return "", err
		}
		if strings.ContainsAny(a.Page, `/\`) {
			return "", errors.New("there is no such page")
		}
		b, err := guide.ReadFile("guide/" + a.Page + ".md")
		if err != nil {
			return "", errors.New("there is no such page")
		}
		return string(b), nil
	default:
		return "", fmt.Errorf("unknown tool %q", name)
	}
	b, err := json.Marshal(result)
	return string(b), err
}

// view reads the file of the conversation, and not another one opened since.
func (t *toolServer) view(ctx context.Context, f func(tx *goisam.Tx) error) error {
	return t.s.view(ctx, func(tx *goisam.Tx) error {
		if t.s.path != t.path { // view holds mu
			return errors.New("the file of this conversation is no longer open")
		}
		return f(tx)
	})
}

// tableSchema is a table for the assistant.
type tableSchema struct {
	Name    string        `json:"name"`
	Records int           `json:"records"`
	Exact   bool          `json:"records_exact"` // or else there are more
	Fields  []fieldSchema `json:"fields"`
	Key     []KeyField    `json:"primary_key"`
	Indexes []Index       `json:"indexes"`
}

type fieldSchema struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Date     bool   `json:"date,omitempty"`
	Nullable bool   `json:"nullable,omitempty"`
	Serial   bool   `json:"serial,omitempty"`
	Ref      string `json:"ref,omitempty"`
	Cascade  bool   `json:"cascade,omitempty"`
}

func (s *Service) schema(tx *goisam.Tx, names []string) ([]tableSchema, error) {
	if len(names) == 0 {
		var err error
		if names, err = tx.Tables(); err != nil {
			return nil, err
		}
	}
	list := []tableSchema{}
	a, deadline := newAsker(s, tx), time.Now().Add(countTime)
	for _, name := range names {
		k, err := a.table(name)
		if err != nil {
			return nil, err
		}
		r, err := newReader(tx, view{table: name}, nil)
		if err != nil {
			return nil, err
		}
		ts := tableSchema{Name: name, Key: keyFields(k.def.Key), Indexes: structure(k.def, k.times).Indexes}
		if ts.Records, ts.Exact, err = r.count(deadline); err != nil {
			return nil, err
		}
		for i, f := range k.def.Fields {
			ts.Fields = append(ts.Fields, fieldSchema{f.Name, f.Kind.String(), k.times[i], f.Nullable, f.Serial, f.Ref, f.Cascade})
		}
		list = append(list, ts)
	}
	return list, nil
}

// toolList are the tools, as Claude sees them.
const toolList = `[
{
  "name": "schema",
  "description": "The tables of the open goisam database: how many records each one has, its fields, its primary key and its indexes. A field with ref holds the key of a record of that other table. A field with date is an int64 that holds a time.Time, in microseconds and UTC, and is shown and compared as a date. Call it before any query and before writing Go code.",
  "inputSchema": {"type": "object", "additionalProperties": false, "properties": {
    "tables": {"type": "array", "items": {"type": "string"}, "description": "Only these tables. By default, all of them."}
  }},
  "annotations": {"readOnlyHint": true, "openWorldHint": false}
},
{
  "name": "query",
  "description": "Reads records of a table, or adds them up by groups. It cannot change anything.\n\nWherever a field is asked for, it can be a path: \"customer.city\" follows the reference (ref) of the field customer to the record of the other table, and it can follow more than one. A date can end in :year, :month or :day, as in \"date:month\", which gives texts like 2026, 2026-03 or 2026-03-31.\n\nWithout group_by or aggregates it gives records. With them, one row for each group (or a single one without group_by), with the columns of group_by and then those of the aggregates, which are called like count, sum(total) or sum(price*units).\n\nTo know which records have none in another table, use not in with a query: customers where id not in {table: invoices, field: customer}.\n\nmore tells that there are more rows than those shown. Do not add up rows by hand: use aggregates, which read all the records.",
  "inputSchema": {"type": "object", "additionalProperties": false, "required": ["table"], "$defs": {
    "filter": {"type": "object", "additionalProperties": false, "required": ["field", "op"], "properties": {
      "field": {"type": "string"},
      "op": {"enum": ["=", "!=", "<", "<=", ">", ">=", "contains", "starts with", "is NULL", "is not NULL", "in", "not in"], "description": "contains and starts with ignore case and accents; the others are exact. != also gives the records with NULL; not in does not."},
      "value": {"type": ["string", "number", "boolean"], "description": "Dates like 2026-12-31 or 2026-12-31 23:59:59, in UTC. Bytes like 0x1f2e. Integers that are very large, as a string."},
      "values": {"type": "array", "items": {"type": ["string", "number", "boolean"]}, "description": "For in and not in."},
      "query": {"type": "object", "additionalProperties": false, "required": ["table", "field"], "description": "For in and not in, instead of values: those of a field of the records of a table.", "properties": {
        "table": {"type": "string"}, "field": {"type": "string"},
        "where": {"type": "array", "items": {"$ref": "#/$defs/filter"}}
      }}
    }}
  }, "properties": {
    "table": {"type": "string"},
    "where": {"type": "array", "items": {"$ref": "#/$defs/filter"}, "description": "All of them must be satisfied."},
    "fields": {"type": "array", "items": {"type": "string"}, "description": "Those to show of each record. By default, all of the table. Ask only for the needed ones."},
    "group_by": {"type": "array", "items": {"type": "string"}},
    "aggregates": {"type": "array", "items": {"type": "object", "additionalProperties": false, "required": ["fn"], "properties": {
      "fn": {"enum": ["count", "sum", "avg", "min", "max", "distinct"], "description": "distinct counts the different values. NULL is not taken into account."},
      "field": {"type": "string", "description": "It can only be missing in count, which then counts records."},
      "times": {"type": "string", "description": "In sum and avg, another field that multiplies it, as in price by units."}
    }}},
    "order_by": {"type": "array", "items": {"type": "object", "additionalProperties": false, "required": ["by"], "properties": {
      "by": {"type": "string", "description": "A field or, with groups, one of the columns, as in sum(total)."},
      "desc": {"type": "boolean"}
    }}},
    "limit": {"type": "integer", "minimum": 1, "maximum": 200, "description": "50 by default."}
  }},
  "annotations": {"readOnlyHint": true, "openWorldHint": false}
},
{
  "name": "goisam_guide",
  "description": "A page of the guide of the Go package github.com/jncss/goisam, of the version that this program uses. Read the pages that you need before writing Go code: the API is not one that you know.",
  "inputSchema": {"type": "object", "additionalProperties": false, "required": ["page"], "properties": {
    "page": {"enum": ["01-first-steps", "02-structs", "03-records", "04-queries", "05-transactions", "06-relations", "07-file", "08-errors", "09-recipes", "10-dynamic-tables", "12-reference"], "description": "02-structs: tags, types and what happens if the struct is not like the table. 03-records: Insert, Get, Update, Modify, Upsert, Delete. 04-queries: By, Where, OrderBy, sums and groups. 05-transactions: Update, View, OpenAll. 06-relations: ref, Join. 07-file: Options, Shared, backups. 09-recipes: pagination, tests, web server. 10-dynamic-tables: without structs. 12-reference: all the functions, and long."}
  }},
  "annotations": {"readOnlyHint": true, "openWorldHint": false}
}
]`
