package manager

import (
	"context"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jncss/goisam"
)

const (
	maxCell  = 200     // characters of a value in the grid
	maxShown = 100_000 // bytes of a value in a whole record
	maxPage  = 1000    // records in one call
)

// Condition is a filter. Exact, if there is one, is a value as encode writes it,
// instead of Value.
type Condition struct {
	Field string `json:"field"`
	Op    string `json:"op"`
	Value string `json:"value"`
	Exact string `json:"exact,omitempty"`
}

// Query is a table seen in some order and with some conditions.
type Query struct {
	Table   string      `json:"table"`
	Index   string      `json:"index"` // "" = primary key
	Auto    bool        `json:"auto"`  // no order has been chosen: any can be used
	Reverse bool        `json:"reverse"`
	Where   []Condition `json:"where"`
}

// Row is a record in the grid. A NULL is a nil.
type Row struct {
	Key     string    `json:"key"`
	Pos     string    `json:"pos"` // its place in the order
	Version string    `json:"version"`
	Cells   []*string `json:"cells"`
}

// Page is a part of the records of a query.
type Page struct {
	Structure
	Index string `json:"index"` // the order that is really used
	Rows  []Row  `json:"rows"`
	// Start and End tell that there is nothing before the first one or after the
	// last one. False means that there may be.
	Start  bool `json:"start"`
	End    bool `json:"end"`
	Found  int  `json:"found"`  // the record that was asked for, or -1
	Hidden bool `json:"hidden"` // it exists, but the filters hide it
}

// reader opens the table of a query, and reads what is written in its conditions.
func (s *Service) reader(tx *goisam.Tx, q Query) (*reader, error) {
	_, d, times, err := s.openTable(tx, q.Table)
	if err != nil {
		return nil, err
	}
	v := view{table: q.Table, index: q.Index, auto: q.Auto && q.Index == "", reverse: q.Reverse}
	if !slices.ContainsFunc(d.Indexes, func(ix goisam.Index) bool { return ix.Name == q.Index }) {
		v.index = "" // another program may have dropped it
	}
	for _, c := range q.Where {
		i := fieldIndex(d, c.Field)
		if i < 0 {
			return nil, errors.New(tr("The table no longer has the field %s", c.Field))
		}
		cd, err := newCond(d.Fields[i], times[i], c)
		if err != nil {
			return nil, err
		}
		v.conds = append(v.conds, cd)
	}
	return newReader(tx, v, times)
}

// newCond reads what is written in a condition on a field.
func newCond(f goisam.Field, isTime bool, c Condition) (cond, error) {
	cd := cond{field: c.Field, op: c.Op}
	switch {
	case !slices.Contains(operators, c.Op):
		return cd, errors.New("unknown condition " + c.Op)
	case c.Op == opNull || c.Op == opNotNull:
	case c.Op == opContains || c.Op == opPrefix:
		if cd.text = goisam.Fold(c.Value); cd.text == "" {
			return cd, &Error{Message: tr("Write what to look for"), Field: "value"}
		}
	case c.Exact != "":
		vals, err := decode(c.Exact)
		if err != nil {
			return cd, err
		}
		if len(vals) != 1 || !sameType(vals[0], zeroValue(f.Kind)) {
			return cd, errors.New(tr("The field %s has changed: remove its filter", c.Field))
		}
		cd.val = vals[0]
	default:
		var err error
		if cd.val, err = parse(f.Kind, isTime, c.Value); err != nil {
			return cd, fieldError("value", err)
		}
	}
	return cd, nil
}

func sameType(a, b any) bool {
	switch a.(type) {
	case int64:
		_, ok := b.(int64)
		return ok
	case uint64:
		_, ok := b.(uint64)
		return ok
	case float64:
		_, ok := b.(float64)
		return ok
	case bool:
		_, ok := b.(bool)
		return ok
	case string:
		_, ok := b.(string)
		return ok
	case []byte:
		_, ok := b.([]byte)
		return ok
	}
	return false
}

func (r *reader) page() Page {
	return Page{Structure: structure(r.def, r.times), Index: r.index, Rows: []Row{}, Found: -1}
}

func (r *reader) rows(recs []record) []Row {
	rows := make([]Row, len(recs))
	for i, rec := range recs {
		row := Row{Key: encode(key(r.def, rec.row)), Pos: encode(rec.pos), Version: version(rec.row), Cells: make([]*string, len(rec.row))}
		for j, v := range rec.row {
			if v != nil {
				text := short(v, r.times[j], maxCell)
				row.Cells[j] = &text
			}
		}
		rows[i] = row
	}
	return rows
}

// short returns a value in one line and with at most n characters. It does not
// convert megabytes to show a few.
func short(v any, isTime bool, n int) string {
	cut := false
	switch x := v.(type) {
	case nil:
		return "NULL"
	case string:
		if len(x) > 4*n {
			v, cut = strings.ToValidUTF8(x[:4*n], ""), true
		}
	case []byte:
		if len(x) > n {
			v, cut = x[:n], true
		}
	}
	s := clean(format(v, isTime))
	if utf8.RuneCountInString(s) > n {
		s, cut = string([]rune(s)[:n]), true
	}
	if cut {
		s += "…"
	}
	return s
}

// Records reads up to n records from a place, without the one that is there. With
// "", from the start; or from the end, if it goes backward. They are always in the
// order of the query.
func (s *Service) Records(ctx context.Context, q Query, pos string, backward bool, n int) (p Page, err error) {
	n = max(1, min(n, maxPage))
	err = s.view(ctx, func(tx *goisam.Tx) error {
		r, err := s.reader(tx, q)
		if err != nil {
			return err
		}
		var from []any
		if pos != "" {
			if from, err = decode(pos); err != nil {
				return err
			}
		}
		recs, err := r.read(from, !backward, false, n+1)
		if err != nil {
			return err
		}
		more := len(recs) > n
		recs = recs[:min(n, len(recs))]
		if backward {
			slices.Reverse(recs)
		}
		p = r.page()
		p.Rows = r.rows(recs)
		p.Start = backward && !more || !backward && pos == ""
		p.End = !backward && !more || backward && pos == ""
		return nil
	})
	return p, err
}

// Around reads the record with some key and up to n more on each side. If it is no
// longer there, or the filters hide it, it reads those around a place.
func (s *Service) Around(ctx context.Context, q Query, pk, pos string, n int) (p Page, err error) {
	n = max(1, min(n, maxPage))
	err = s.view(ctx, func(tx *goisam.Tx) error {
		r, err := s.reader(tx, q)
		if err != nil {
			return err
		}
		p = r.page()
		var from []any
		if pos != "" {
			if from, err = decode(pos); err != nil {
				return err
			}
		}
		if pk != "" {
			vals, err := decode(pk)
			if err != nil {
				return err
			}
			row, err := r.t.Get(vals...)
			switch {
			case errors.Is(err, goisam.ErrNotFound):
			case err != nil:
				return err
			case !r.matches(row):
				p.Hidden = true
			default:
				from, p.Found = r.position(row), 0
			}
		}
		if len(from) != 0 && !r.fits(from) {
			from = nil // the place was of another order
		}
		after, err := r.read(from, true, true, n+1)
		if err != nil {
			return err
		}
		p.End = len(after) <= n
		p.Start = true
		recs := after[:min(n, len(after))]
		if from != nil {
			before, err := r.read(from, false, false, n+1)
			if err != nil {
				return err
			}
			p.Start = len(before) <= n
			before = before[:min(n, len(before))]
			slices.Reverse(before)
			if p.Found == 0 {
				p.Found = len(before)
			}
			recs = append(before, recs...)
		}
		p.Rows = r.rows(recs)
		return nil
	})
	return p, err
}

// fits tells whether a place can be one of the order of the reader.
func (r *reader) fits(pos []any) bool {
	fields := r.def.Key
	for _, ix := range r.def.Indexes {
		if ix.Name == r.index {
			fields = append(slices.Clone(ix.Fields), fields...)
		}
	}
	if len(pos) != len(fields) {
		return false
	}
	for i, k := range fields {
		if pos[i] != nil && !sameType(pos[i], zeroValue(r.def.Fields[fieldIndex(r.def, k.Name)].Kind)) {
			return false
		}
	}
	return true
}

// Counted is how many records there are. Without Exact, there are more.
type Counted struct {
	Count int  `json:"count"`
	Exact bool `json:"exact"`
}

// Count counts the records of a query: those that it can in a moment or, with all,
// all of them.
func (s *Service) Count(ctx context.Context, q Query, all bool) (c Counted, err error) {
	err = s.view(ctx, func(tx *goisam.Tx) error {
		r, err := s.reader(tx, q)
		if err != nil {
			return err
		}
		var deadline time.Time
		if !all {
			deadline = time.Now().Add(countTime)
		}
		c.Count, c.Exact, err = r.count(deadline)
		return err
	})
	return c, err
}

// Value is a field of a whole record.
type Value struct {
	Text  string `json:"text"`
	Null  bool   `json:"null"`
	Exact string `json:"exact"`           // for a filter; "" if it is too long
	Bytes int    `json:"bytes,omitempty"` // how many it has, if Text is not all of it
	To    string `json:"to,omitempty"`    // the key of the record that it refers to
}

// Record is a whole record.
type Record struct {
	Columns []Column `json:"columns"`
	Key     string   `json:"key"`
	Name    string   `json:"name"` // the key, for the user
	Version string   `json:"version"`
	Values  []Value  `json:"values"`
}

// Record returns a whole record.
func (s *Service) Record(ctx context.Context, table, pk string) (rec Record, err error) {
	err = s.view(ctx, func(tx *goisam.Tx) error {
		vals, err := decode(pk)
		if err != nil {
			return err
		}
		t, d, times, err := s.openTable(tx, table)
		if err != nil {
			return err
		}
		row, err := t.Get(vals...)
		if err != nil {
			return err
		}
		rec = Record{Columns: columns(d, times), Key: pk, Name: keyName(vals), Version: version(row)}
		for i, v := range row {
			rec.Values = append(rec.Values, whole(v, times[i], d.Fields[i].Ref != ""))
		}
		return nil
	})
	return rec, err
}

func whole(v any, isTime, ref bool) Value {
	if v == nil {
		return Value{Null: true}
	}
	var w Value
	switch x := v.(type) {
	case string:
		if len(x) > maxShown {
			v, w.Bytes = strings.ToValidUTF8(x[:maxShown], ""), len(x)
		}
		w.Text = v.(string)
		if !editable(w.Text) {
			w.Text = escape(w.Text, false)
		}
	case []byte:
		if len(x) > maxShown/2 {
			v, w.Bytes = x[:maxShown/2], len(x)
		}
		w.Text = "0x" + hex.EncodeToString(v.([]byte))
	default:
		w.Text = format(v, isTime)
	}
	if w.Bytes == 0 {
		w.Exact = encode([]any{v})
	}
	if ref {
		w.To = w.Exact
	}
	return w
}

func keyName(pk []any) string {
	var parts []string
	for _, v := range pk {
		parts = append(parts, short(v, false, 40))
	}
	return strings.Join(parts, ", ")
}

// Referrer is a field that refers to a table, and how many records do it to one.
type Referrer struct {
	Table   string `json:"table"`
	Field   string `json:"field"`
	Cascade bool   `json:"cascade"`
	Counted
}

// Referrers returns the fields that can refer to a record.
func (s *Service) Referrers(ctx context.Context, table, pk string) (refs []Referrer, err error) {
	refs = []Referrer{}
	err = s.view(ctx, func(tx *goisam.Tx) error {
		vals, err := decode(pk)
		if err != nil {
			return err
		}
		names, err := tx.Tables()
		if err != nil {
			return err
		}
		deadline := time.Now().Add(countTime)
		for _, name := range names {
			t, err := tx.Table(name)
			if err != nil {
				return err
			}
			d, err := t.Def()
			if err != nil {
				return err
			}
			for _, f := range d.Fields {
				if f.Ref != table {
					continue
				}
				// A table that others refer to has a single field in the key.
				r, err := newReader(tx, view{table: name, auto: true, conds: []cond{{field: f.Name, op: opEqual, val: vals[0]}}}, nil)
				if err != nil {
					return err
				}
				n, exact, err := r.count(deadline)
				if err != nil {
					return err
				}
				refs = append(refs, Referrer{name, f.Name, f.Cascade, Counted{n, exact}})
			}
		}
		return nil
	})
	return refs, err
}

// ShowAsTime tells whether a field is shown as a date, while the file is open here.
// MarkAsDate is what changes the file.
func (s *Service) ShowAsTime(ctx context.Context, table, field string, isTime bool) error {
	return s.view(ctx, func(tx *goisam.Tx) error {
		_, d, times, err := s.openTable(tx, table)
		if err != nil {
			return err
		}
		i := fieldIndex(d, field)
		if i < 0 || d.Fields[i].Kind != goisam.Int64 {
			return errors.New(tr("Only the int64 fields can be dates"))
		}
		times = slices.Clone(times) // someone else can be reading the old one
		times[i] = isTime
		s.state.Lock()
		defer s.state.Unlock()
		s.times[table] = tableTimes{d.Fields, times}
		return nil
	})
}
