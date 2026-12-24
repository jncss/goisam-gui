package manager

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jncss/goisam"
)

// The limits of what the assistant reads at once. Reading more is asked for with
// another question, or with a sum.
const (
	maxAnswerRows  = 200
	defAnswerRows  = 50
	maxAnswerCell  = 500       // characters of a value
	maxAnswerBytes = 40_000    // of all the rows
	maxGroups      = 200_000   // in memory
	maxFollowed    = 50_000    // records of other tables in memory
	maxInValues    = 1_000_000 // in memory, from a query within another one
)

// question is what the assistant can ask about the data. It has no way to change
// them. The fields can be paths: customer.city follows the reference of the field
// customer, and date:month is a part of a date.
type question struct {
	Table      string      `json:"table"`
	Where      []filter    `json:"where"`
	Fields     []string    `json:"fields"`
	GroupBy    []string    `json:"group_by"`
	Aggregates []aggregate `json:"aggregates"`
	OrderBy    []order     `json:"order_by"`
	Limit      int         `json:"limit"`
}

type filter struct {
	Field  string    `json:"field"`
	Op     string    `json:"op"`
	Value  scalar    `json:"value"`
	Values []scalar  `json:"values"`
	Query  *subquery `json:"query"`
}

// subquery gives the values of a field, for the conditions in and not in.
type subquery struct {
	Table string   `json:"table"`
	Field string   `json:"field"`
	Where []filter `json:"where"`
}

type aggregate struct {
	Fn    string `json:"fn"`
	Field string `json:"field"`
	Times string `json:"times"` // another field, that multiplies it
}

func (a aggregate) label() string {
	switch {
	case a.Field == "":
		return a.Fn
	case a.Times != "":
		return a.Fn + "(" + a.Field + "*" + a.Times + ")"
	}
	return a.Fn + "(" + a.Field + ")"
}

type order struct {
	By   string `json:"by"`
	Desc bool   `json:"desc"`
}

// scalar is a value as text, although it is written as a number or a boolean.
type scalar string

func (s *scalar) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		return json.Unmarshal(b, (*string)(s))
	}
	if len(b) > 0 && (b[0] == '{' || b[0] == '[' || b[0] == 'n') {
		return errors.New("a value must be a string, a number or a boolean; for NULL use the condition is NULL")
	}
	*s = scalar(b)
	return nil
}

// found is the answer to a question.
type found struct {
	Columns []string `json:"columns"`
	Rows    [][]any  `json:"rows"`
	More    bool     `json:"more"` // there are more rows than these
}

const (
	opIn    = "in"
	opNotIn = "not in"
)

// The conditions, as they are easier to write.
var plainOperators = map[string]string{"!=": opNot, "<=": opLessEq, ">=": opMoreEq}

// asker answers questions within a transaction.
type asker struct {
	s      *Service
	tx     *goisam.Tx
	tables map[string]*known
	rows   map[string][]any // records of other tables, by table and key
}

type known struct {
	t     *goisam.Table
	def   goisam.Def
	times []bool
}

func newAsker(s *Service, tx *goisam.Tx) *asker {
	return &asker{s: s, tx: tx, tables: map[string]*known{}, rows: map[string][]any{}}
}

func (a *asker) table(name string) (*known, error) {
	if k := a.tables[name]; k != nil {
		return k, nil
	}
	t, d, times, err := a.s.openTable(a.tx, name)
	if errors.Is(err, goisam.ErrNoTable) {
		return nil, fmt.Errorf("there is no table %q: look at the schema", name)
	} else if err != nil {
		return nil, err
	}
	k := &known{t, d, times}
	a.tables[name] = k
	return k, nil
}

// path is the way from a record to a value.
type path struct {
	name  string
	hops  []hop // the references to follow
	field int   // in the last table
	def   goisam.Field
	time  bool
	part  string // layout of the part of a date, or ""
}

type hop struct {
	field int
	to    *known
	table string
}

var dateParts = map[string]string{"year": "2006", "month": "2006-01", "day": "2006-01-02"}

// path finds a field. The name of a field can have any character, so one that is
// called exactly like that goes first.
func (a *asker) path(k *known, name string) (*path, error) {
	if i := fieldIndex(k.def, name); i >= 0 {
		return &path{name: name, field: i, def: k.def.Fields[i], time: k.times[i]}, nil
	}
	if i := strings.LastIndexByte(name, ':'); i > 0 && dateParts[name[i+1:]] != "" {
		p, err := a.path(k, name[:i])
		if err != nil {
			return nil, err
		}
		if !p.time || p.part != "" {
			return nil, fmt.Errorf("%s is not a date", name[:i])
		}
		return &path{name: name, hops: p.hops, field: p.field, def: goisam.Field{Name: name, Kind: goisam.String}, part: dateParts[name[i+1:]]}, nil
	}
	for i, c := range name {
		if c != '.' {
			continue
		}
		f := fieldIndex(k.def, name[:i])
		if f < 0 {
			continue
		}
		ref := k.def.Fields[f].Ref
		if ref == "" {
			return nil, fmt.Errorf("%s.%s does not refer to another table", k.def.Name, name[:i])
		}
		to, err := a.table(ref)
		if err != nil {
			return nil, err
		}
		p, err := a.path(to, name[i+1:])
		if err != nil {
			return nil, err
		}
		p.name, p.hops = name, append([]hop{{f, to, ref}}, p.hops...)
		return p, nil
	}
	return nil, fmt.Errorf("the table %s has no field %q: look at the schema", k.def.Name, name)
}

func (a *asker) paths(k *known, names []string) ([]*path, error) {
	list := make([]*path, len(names))
	for i, n := range names {
		var err error
		if list[i], err = a.path(k, n); err != nil {
			return nil, err
		}
	}
	return list, nil
}

// value returns the value at the end of a path. It is NULL if a reference is.
func (a *asker) value(p *path, row []any) (any, error) {
	for _, h := range p.hops {
		v := row[h.field]
		if v == nil {
			return nil, nil
		}
		id := encode([]any{h.table, v})
		other, ok := a.rows[id]
		if !ok {
			var err error
			if other, err = h.to.t.Get(v); errors.Is(err, goisam.ErrNotFound) {
				other = nil
			} else if err != nil {
				return nil, err
			}
			if len(a.rows) >= maxFollowed {
				clear(a.rows)
			}
			a.rows[id] = other
		}
		if other == nil {
			return nil, nil
		}
		row = other
	}
	v := row[p.field]
	if p.part != "" && v != nil {
		return time.UnixMicro(v.(int64)).UTC().Format(p.part), nil
	}
	return v, nil
}

// test is a condition that is not only on a field of the table.
type test struct {
	p   *path
	c   cond
	in  map[string]bool // of encoded values, for in and not in
	not bool
}

// scan calls f with the records of a table that satisfy some conditions.
func (a *asker) scan(k *known, where []filter, f func(row []any) (bool, error)) error {
	v := view{table: k.def.Name, auto: true}
	var tests []test
	for _, w := range where {
		p, err := a.path(k, w.Field)
		if err != nil {
			return err
		}
		if w.Op == opIn || w.Op == opNotIn {
			in, err := a.set(p, w)
			if err != nil {
				return err
			}
			tests = append(tests, test{p: p, in: in, not: w.Op == opNotIn})
			continue
		}
		op := cmp.Or(plainOperators[w.Op], w.Op)
		c, err := newCond(p.def, p.time, Condition{Field: w.Field, Op: op, Value: string(w.Value)})
		if err != nil {
			return fmt.Errorf("condition on %s: %w", w.Field, err)
		}
		if len(p.hops) == 0 && p.part == "" {
			v.conds = append(v.conds, c) // perhaps with an index
		} else {
			tests = append(tests, test{p: p, c: c})
		}
	}
	r, err := newReader(a.tx, v, k.times)
	if err != nil {
		return err
	}
	return r.each(func(row []any) (bool, error) {
		for _, t := range tests {
			v, err := a.value(t.p, row)
			if err != nil {
				return false, err
			}
			ok := false
			if t.in != nil {
				ok = v != nil && t.in[encode([]any{v})] != t.not
			} else {
				ok = t.c.holds(v, t.p.time)
			}
			if !ok {
				return true, nil
			}
		}
		return f(row)
	})
}

// set returns the values of a condition in or not in.
func (a *asker) set(p *path, w filter) (map[string]bool, error) {
	in := map[string]bool{}
	if w.Query == nil {
		if len(w.Values) == 0 {
			return nil, fmt.Errorf("the condition %s on %s needs values or a query", w.Op, w.Field)
		}
		for _, s := range w.Values {
			v, err := parse(p.def.Kind, p.time, string(s))
			if err != nil {
				return nil, fmt.Errorf("condition on %s: %w", w.Field, err)
			}
			in[encode([]any{v})] = true
		}
		return in, nil
	}
	k, err := a.table(w.Query.Table)
	if err != nil {
		return nil, err
	}
	of, err := a.path(k, w.Query.Field)
	if err != nil {
		return nil, err
	}
	if of.def.Kind != p.def.Kind {
		return nil, fmt.Errorf("%s is %s and %s.%s is %s: they cannot be compared", w.Field, p.def.Kind, w.Query.Table, w.Query.Field, of.def.Kind)
	}
	err = a.scan(k, w.Query.Where, func(row []any) (bool, error) {
		v, err := a.value(of, row)
		if v != nil {
			in[encode([]any{v})] = true
		}
		if len(in) > maxInValues {
			return false, errors.New("the query within the condition has too many values")
		}
		return true, err
	})
	return in, err
}

// answer reads the records of a question, or adds them up.
func (a *asker) answer(q question) (found, error) {
	k, err := a.table(q.Table)
	if err != nil {
		return found{}, err
	}
	if q.Limit <= 0 {
		q.Limit = defAnswerRows
	}
	q.Limit = min(q.Limit, maxAnswerRows)
	if len(q.GroupBy) > 0 || len(q.Aggregates) > 0 {
		return a.groups(k, q)
	}
	return a.records(k, q)
}

func (a *asker) records(k *known, q question) (found, error) {
	if len(q.Fields) == 0 {
		for _, f := range k.def.Fields {
			q.Fields = append(q.Fields, f.Name)
		}
	}
	paths, err := a.paths(k, q.Fields)
	if err != nil {
		return found{}, err
	}
	var by []string
	for _, o := range q.OrderBy {
		by = append(by, o.By)
	}
	keys, err := a.paths(k, by)
	if err != nil {
		return found{}, err
	}
	// The values to order by go after those to show.
	all := slices.Concat(paths, keys)
	var rows [][]any
	sorted := func() { sortRows(rows, q.OrderBy, func(i int) int { return len(paths) + i }) }
	more := false
	err = a.scan(k, q.Where, func(row []any) (bool, error) {
		vals := make([]any, len(all))
		for i, p := range all {
			if vals[i], err = a.value(p, row); err != nil {
				return false, err
			}
		}
		rows = append(rows, vals)
		if len(rows) <= q.Limit {
			return true, nil
		}
		more = true
		if len(keys) == 0 {
			return false, nil
		}
		if len(rows) >= 10*maxAnswerRows { // only the first ones are needed
			sorted()
			rows = slices.Delete(rows, q.Limit, len(rows))
		}
		return true, nil
	})
	if err != nil {
		return found{}, err
	}
	sorted()
	times := make([]bool, len(paths))
	for i, p := range paths {
		times[i] = p.time
	}
	return shown(q.Fields, times, rows, q.Limit, more), nil
}

func sortRows(rows [][]any, by []order, at func(i int) int) {
	slices.SortStableFunc(rows, func(x, y []any) int {
		for i, o := range by {
			c := compareAny(x[at(i)], y[at(i)])
			if o.Desc {
				c = -c
			}
			if c != 0 {
				return c
			}
		}
		return 0
	})
}

// compareAny compares two values of the same column. NULL goes first, and the texts
// are as in a printed list.
func compareAny(a, b any) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return -1
	case b == nil:
		return 1
	}
	switch x := a.(type) {
	case *big.Int:
		return x.Cmp(b.(*big.Int))
	case string:
		y := b.(string)
		return cmp.Or(strings.Compare(goisam.Fold(x), goisam.Fold(y)), strings.Compare(x, y))
	}
	return compare(a, b)
}

// sum is an aggregate of the records of a group.
type sum struct {
	n        int64
	ints     big.Int
	floats   float64
	min, max any
	seen     map[string]bool
}

type summed struct {
	aggregate
	field, times *path // or nil
	float        bool  // the sum is not of integers
}

func (a *asker) summed(k *known, g aggregate) (s summed, err error) {
	s.aggregate = g
	if g.Field == "" {
		if g.Fn != "count" || g.Times != "" {
			return s, fmt.Errorf("the aggregate %s needs a field", g.Fn)
		}
		return s, nil
	}
	if s.field, err = a.path(k, g.Field); err != nil {
		return s, err
	}
	if g.Times != "" {
		if s.times, err = a.path(k, g.Times); err != nil {
			return s, err
		}
	}
	switch g.Fn {
	case "sum", "avg":
	case "count", "distinct", "min", "max":
		if g.Times != "" {
			return s, errors.New("times is only for sum and avg")
		}
		return s, nil
	default:
		return s, fmt.Errorf("unknown aggregate %q", g.Fn)
	}
	for _, p := range []*path{s.field, s.times} {
		if p == nil {
			continue
		}
		switch {
		case p.def.Kind == goisam.Float64:
			s.float = true
		case p.time || p.def.Kind != goisam.Int64 && p.def.Kind != goisam.Uint64:
			return s, fmt.Errorf("%s is not a number", p.name)
		}
	}
	return s, nil
}

func integer(v any) *big.Int {
	if u, ok := v.(uint64); ok {
		return new(big.Int).SetUint64(u)
	}
	return big.NewInt(v.(int64))
}

func float(v any) float64 {
	switch x := v.(type) {
	case int64:
		return float64(x)
	case uint64:
		return float64(x)
	}
	return v.(float64)
}

func (a *asker) add(s *sum, g summed, row []any) error {
	if g.field == nil {
		s.n++
		return nil
	}
	v, err := a.value(g.field, row)
	if v == nil || err != nil {
		return err
	}
	var by any
	if g.times != nil {
		if by, err = a.value(g.times, row); by == nil || err != nil {
			return err
		}
	}
	s.n++
	switch g.Fn {
	case "sum", "avg":
		if g.float {
			f := float(v)
			if by != nil {
				f *= float(by)
			}
			s.floats += f
			return nil
		}
		i := integer(v)
		if by != nil {
			i.Mul(i, integer(by))
		}
		s.ints.Add(&s.ints, i)
	case "distinct":
		if s.seen == nil {
			s.seen = map[string]bool{}
		}
		s.seen[encode([]any{v})] = true
		if len(s.seen) > maxInValues {
			return errors.New("there are too many distinct values")
		}
	case "min":
		if s.min == nil || compareAny(v, s.min) < 0 {
			s.min = v
		}
	case "max":
		if s.max == nil || compareAny(v, s.max) > 0 {
			s.max = v
		}
	}
	return nil
}

// result is NULL if there was nothing to add up, except when counting.
func (s *sum) result(g summed) any {
	switch g.Fn {
	case "count":
		return s.n
	case "distinct":
		return int64(len(s.seen))
	case "min":
		return s.min
	case "max":
		return s.max
	}
	switch {
	case s.n == 0:
		return nil
	case g.Fn == "sum" && g.float:
		return s.floats
	case g.Fn == "sum":
		return &s.ints
	case g.float:
		return s.floats / float64(s.n)
	}
	f, _ := new(big.Rat).SetFrac(&s.ints, big.NewInt(s.n)).Float64()
	return f
}

func (a *asker) groups(k *known, q question) (found, error) {
	if len(q.Fields) > 0 {
		return found{}, errors.New("fields is not used with group_by or aggregates: the columns are those of group_by and then the aggregates")
	}
	if len(q.Aggregates) == 0 {
		q.Aggregates = []aggregate{{Fn: "count"}}
	}
	by, err := a.paths(k, q.GroupBy)
	if err != nil {
		return found{}, err
	}
	names, times := slices.Clone(q.GroupBy), []bool{}
	for _, p := range by {
		times = append(times, p.time)
	}
	list := make([]summed, len(q.Aggregates))
	for i, g := range q.Aggregates {
		if list[i], err = a.summed(k, g); err != nil {
			return found{}, err
		}
		names = append(names, g.label())
		times = append(times, (g.Fn == "min" || g.Fn == "max") && list[i].field.time)
	}
	at := make([]int, len(q.OrderBy))
	for i, o := range q.OrderBy {
		if at[i] = slices.Index(names, o.By); at[i] < 0 {
			return found{}, fmt.Errorf("it cannot be ordered by %q: the columns are %s", o.By, strings.Join(names, ", "))
		}
	}
	type group struct {
		key  []any
		sums []sum
	}
	all, inOrder := map[string]*group{}, []*group{}
	if len(by) == 0 { // there is always one, although there are no records
		inOrder = append(inOrder, &group{sums: make([]sum, len(list))})
		all["[]"] = inOrder[0]
	}
	err = a.scan(k, q.Where, func(row []any) (bool, error) {
		key := make([]any, len(by))
		for i, p := range by {
			if key[i], err = a.value(p, row); err != nil {
				return false, err
			}
		}
		id := encode(key)
		g := all[id]
		if g == nil {
			if len(all) >= maxGroups {
				return false, errors.New("there are too many groups")
			}
			g = &group{key, make([]sum, len(list))}
			all[id], inOrder = g, append(inOrder, g)
		}
		for i := range list {
			if err := a.add(&g.sums[i], list[i], row); err != nil {
				return false, err
			}
		}
		return true, nil
	})
	if err != nil {
		return found{}, err
	}
	rows := make([][]any, len(inOrder))
	for i, g := range inOrder {
		rows[i] = g.key
		for j := range list {
			rows[i] = append(rows[i], g.sums[j].result(list[j]))
		}
	}
	sortRows(rows, q.OrderBy, func(i int) int { return at[i] })
	return shown(names, times, rows, q.Limit, len(rows) > q.Limit), nil
}

// shown writes the values of some rows, only those of the columns, for JSON.
func shown(columns []string, times []bool, rows [][]any, limit int, more bool) found {
	f := found{Columns: columns, Rows: [][]any{}, More: more}
	size := 0
	for _, row := range rows[:min(limit, len(rows))] {
		out := make([]any, len(columns))
		for i := range columns {
			out[i] = forJSON(row[i], times[i])
		}
		b, _ := json.Marshal(out) // forJSON leaves nothing that can fail
		if size += len(b); size > maxAnswerBytes && len(f.Rows) > 0 {
			f.More = true
			break
		}
		f.Rows = append(f.Rows, out)
	}
	return f
}

func forJSON(v any, isTime bool) any {
	switch x := v.(type) {
	case int64:
		if isTime {
			return format(x, true)
		}
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return fmt.Sprint(x)
		}
	case []byte:
		return short(x, false, maxAnswerCell)
	case string:
		if utf8.RuneCountInString(x) > maxAnswerCell {
			return string([]rune(x)[:maxAnswerCell]) + "…"
		}
	}
	return v
}
