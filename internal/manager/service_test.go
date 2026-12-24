package manager

import (
	"cmp"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jncss/goisam"
)

var ctx = context.Background()

// open returns the service with a new file, made by fill.
func open(t *testing.T, fill func(tx *goisam.Tx) error) *Service {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := goisam.Open(path, &goisam.Options{NoSync: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(db.Update(fill), db.Close()); err != nil {
		t.Fatal(err)
	}
	s := New(Options{Lang: "en"})
	if _, err := s.Open(path, false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// fails checks the text of an error and the field that it is about.
func fails(t *testing.T, err error, field, text string) {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) || e.Field != field || !strings.Contains(e.Message, text) {
		t.Errorf("error %+v, want %q in the field %q", err, text, field)
	}
}

var itemsDef = goisam.Def{
	Name: "items",
	Fields: []goisam.Field{
		{Name: "id", Kind: goisam.Int64, Serial: true},
		{Name: "n", Kind: goisam.Int64, Nullable: true},
		{Name: "s", Kind: goisam.String},
	},
	Key: []goisam.KeyField{{Name: "id"}},
	Indexes: []goisam.Index{
		{Name: "n", Fields: []goisam.KeyField{{Name: "n"}}},
		{Name: "sn", Fields: []goisam.KeyField{{Name: "s", Text: true}, {Name: "n", Desc: true}}},
	},
}

// compareItems is the order of an index of itemsDef, written independently.
func compareItems(index string, a, b []any) int {
	n := func(a, b any) int {
		switch {
		case a == nil && b == nil:
			return 0
		case a == nil:
			return -1
		case b == nil:
			return 1
		}
		return cmp.Compare(a.(int64), b.(int64))
	}
	c := 0
	switch index {
	case "n":
		c = n(a[1], b[1])
	case "sn":
		c = cmp.Or(strings.Compare(goisam.Fold(a[2].(string)), goisam.Fold(b[2].(string))), -n(a[1], b[1]))
	}
	return cmp.Or(c, cmp.Compare(a[0].(int64), b[0].(int64)))
}

// TestRecordsRandom walks a table at random as the grid does, in any order and with
// any filter, and compares each page with all the records sorted in memory.
func TestRecordsRandom(t *testing.T) {
	for seed := range int64(60) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			testRecordsRandom(t, rand.New(rand.NewSource(seed)))
		})
	}
}

func testRecordsRandom(t *testing.T, rnd *rand.Rand) {
	words := []string{"Anna", "ANNA", "Ànna", "Bernat", "", "zoe"}
	all := make([][]any, rnd.Intn(40))
	for i := range all {
		var n any
		if rnd.Intn(4) > 0 {
			n = int64(rnd.Intn(4))
		}
		all[i] = []any{int64(i + 1), n, words[rnd.Intn(len(words))]}
	}
	s := open(t, func(tx *goisam.Tx) error {
		table, err := tx.CreateTable(itemsDef)
		for _, r := range all {
			err = errors.Join(err, table.Insert(r...))
		}
		return err
	})
	filters := []struct {
		c  Condition
		ok func(r []any) bool
	}{
		{Condition{Field: "n", Op: opEqual, Value: "2"}, func(r []any) bool { return r[1] == int64(2) }},
		{Condition{Field: "n", Op: opEqual, Exact: encode([]any{int64(1)})}, func(r []any) bool { return r[1] == int64(1) }},
		{Condition{Field: "n", Op: opNot, Value: "2"}, func(r []any) bool { return r[1] != int64(2) }},
		{Condition{Field: "n", Op: opMoreEq, Value: "1"}, func(r []any) bool { return r[1] != nil && r[1].(int64) >= 1 }},
		{Condition{Field: "n", Op: opNull}, func(r []any) bool { return r[1] == nil }},
		{Condition{Field: "s", Op: opContains, Value: "NN"}, func(r []any) bool { return strings.Contains(goisam.Fold(r[2].(string)), "nn") }},
		{Condition{Field: "s", Op: opEqual, Value: "Anna"}, func(r []any) bool { return r[2] == "Anna" }},
	}
	for range 15 {
		q := Query{Table: "items", Index: []string{"", "n", "sn"}[rnd.Intn(3)], Auto: rnd.Intn(2) == 0, Reverse: rnd.Intn(2) == 0}
		want := slices.Clone(all)
		for range rnd.Intn(3) {
			f := filters[rnd.Intn(len(filters))]
			q.Where = append(q.Where, f.c)
			want = slices.DeleteFunc(want, func(r []any) bool { return !f.ok(r) })
		}
		n := 1 + rnd.Intn(8)
		p, err := s.Records(ctx, q, "", false, n)
		ok(t, err)
		if (!q.Auto || q.Index != "") && p.Index != q.Index {
			t.Fatalf("order %q, want %q", p.Index, q.Index)
		}
		slices.SortFunc(want, func(a, b []any) int {
			c := compareItems(p.Index, a, b)
			if q.Reverse {
				return -c
			}
			return c
		})
		check := func(what string, p Page, from, to int) {
			t.Helper()
			var got, expected []string
			for _, r := range p.Rows {
				got = append(got, r.Key)
			}
			for _, r := range want[max(0, from):min(len(want), max(0, to))] {
				expected = append(expected, encode(r[:1]))
			}
			if !slices.Equal(got, expected) {
				t.Fatalf("%s %+v: %v, want %v", what, q, got, expected)
			}
			if p.Start && from > 0 || p.End && to < len(want) {
				t.Fatalf("%s: start %v, end %v, but it is %d-%d of %d", what, p.Start, p.End, from, to, len(want))
			}
			if !p.Start && from <= 0 && what == "around" || !p.End && to >= len(want) && what == "around" {
				t.Fatalf("%s: start %v, end %v, and it is all: %d-%d of %d", what, p.Start, p.End, from, to, len(want))
			}
		}
		check("first", p, 0, n)
		c, err := s.Count(ctx, q, true)
		ok(t, err)
		if c != (Counted{len(want), true}) {
			t.Fatalf("count %+v, want %d", c, len(want))
		}
		last, err := s.Records(ctx, q, "", true, n)
		ok(t, err)
		check("last", last, max(0, len(want)-n), len(want))
		if len(want) == 0 {
			continue
		}
		i := rnd.Intn(len(want))
		key := encode(want[i][:1])
		around, err := s.Around(ctx, q, key, "", n)
		ok(t, err)
		check("around", around, i-n, i+n)
		if around.Rows[around.Found].Key != key {
			t.Fatalf("found %d", around.Found)
		}
		next, err := s.Records(ctx, q, around.Rows[around.Found].Pos, false, n)
		ok(t, err)
		check("next", next, i+1, i+1+n)
		prev, err := s.Records(ctx, q, around.Rows[around.Found].Pos, true, n)
		ok(t, err)
		check("previous", prev, i-n, i)
	}
}

func TestValues(t *testing.T) {
	vals := []any{nil, int64(math.MinInt64), uint64(math.MaxUint64), math.Inf(-1), math.Copysign(0, -1), 0.1, true, "", "a\xff\"ñ\n", []byte{}, []byte{0, 255}}
	got, err := decode(encode(vals))
	ok(t, err)
	if len(got) != len(vals) || !slices.EqualFunc(got, vals, same) {
		t.Errorf("%#v, want %#v", got, vals)
	}
	for _, bad := range []string{"", "x", `[["i"]]`, `[["z","1"]]`, `[["i","a"]]`} {
		if _, err := decode(bad); err == nil {
			t.Errorf("%q is accepted", bad)
		}
	}
	for _, s := range []string{"a\r\nb", "\x00", "\\n", "\xffñ", "a\u200bb"} {
		if got, err := unescape(escape(s, true)); err != nil || got != s {
			t.Errorf("%q becomes %q, %v", s, got, err)
		}
	}
	date := time.Date(2026, 12, 31, 23, 59, 59, 123456000, time.UTC).UnixMicro()
	if v, err := parse(goisam.Int64, true, format(date, true)); v != date || err != nil {
		t.Errorf("date %v, %v", v, err)
	}
}

var peopleDef = goisam.Def{
	Name: "people",
	Fields: []goisam.Field{
		{Name: "id", Kind: goisam.Int64, Serial: true},
		{Name: "name", Kind: goisam.String},
		{Name: "email", Kind: goisam.String, Nullable: true},
		{Name: "age", Kind: goisam.Int64, Nullable: true},
		{Name: "born", Kind: goisam.Int64, Nullable: true},
		{Name: "active", Kind: goisam.Bool},
		{Name: "big", Kind: goisam.Uint64},
	},
	Key:     []goisam.KeyField{{Name: "id"}},
	Indexes: []goisam.Index{{Name: "email", Fields: []goisam.KeyField{{Name: "email"}}, Unique: true}},
}

var petsDef = goisam.Def{
	Name:    "pets",
	Fields:  []goisam.Field{{Name: "name", Kind: goisam.String}, {Name: "owner", Kind: goisam.Int64, Ref: "people", Cascade: true}},
	Key:     []goisam.KeyField{{Name: "name"}},
	Indexes: []goisam.Index{{Name: "owner", Fields: []goisam.KeyField{{Name: "owner"}}}},
}

func people(t *testing.T) *Service {
	born := time.Date(1990, 5, 1, 0, 0, 0, 0, time.UTC).UnixMicro()
	return open(t, func(tx *goisam.Tx) error {
		p, err := tx.CreateTable(peopleDef)
		if err != nil {
			return err
		}
		pets, err := tx.CreateTable(petsDef)
		return errors.Join(err,
			p.Insert(nil, "Anna\r\n", "anna@x", int64(30), born, true, uint64(math.MaxUint64)),
			p.Insert(nil, "Bernat", nil, nil, nil, false, uint64(1)),
			pets.Insert("Rex", int64(1)))
	})
}

func row(t *testing.T, s *Service, table string, pk ...any) []any {
	t.Helper()
	var r []any
	ok(t, s.db.View(func(tx *goisam.Tx) error {
		t, err := tx.Table(table)
		if err != nil {
			return err
		}
		r, err = t.Get(pk...)
		return err
	}))
	return r
}

func TestEdit(t *testing.T) {
	s := people(t)
	one := encode([]any{int64(1)})
	before := row(t, s, "people", int64(1))
	f, err := s.Form(ctx, "people", one, false)
	ok(t, err)
	if f.Fields[0].Fixed != fixedKey || !f.Fields[1].Escaped || f.Fields[1].Text != `Anna\r\n` || f.Fields[4].Text != "1990-05-01 00:00:00" || f.Fields[6].Text != "18446744073709551615" {
		t.Errorf("form %+v", f)
	}
	// What is not touched stays exactly the same.
	_, err = s.Save(ctx, "people", one, false, f.Version, map[string]Input{"age": {Text: " 31 "}})
	ok(t, err)
	before[3] = int64(31)
	if got := row(t, s, "people", int64(1)); !slices.EqualFunc(got, before, same) {
		t.Errorf("%#v, want %#v", got, before)
	}
	// Someone has changed it since the form was shown: it was us.
	_, err = s.Save(ctx, "people", one, false, f.Version, map[string]Input{"age": {Text: "32"}})
	fails(t, err, "", "Another program has changed this record")
	fails(t, s.Delete(ctx, "people", one, f.Version), "", "Another program has changed this record")

	f, err = s.Form(ctx, "people", one, false)
	ok(t, err)
	for _, c := range []struct {
		field string
		in    Input
		text  string
	}{
		{"age", Input{Text: "x"}, "not a valid int64"},
		{"age", Input{Text: ""}, "A value is needed"},
		{"born", Input{Text: "1/5/90"}, "The date must be like"},
		{"big", Input{Text: "-1"}, "not a valid uint64"},
		{"big", Input{Null: true}, "cannot be NULL"},
		{"name", Input{Text: `\q`, Escaped: true}, "for a backslash"},
	} {
		_, err := s.Save(ctx, "people", one, false, f.Version, map[string]Input{c.field: c.in})
		fails(t, err, c.field, c.text)
	}
	_, err = s.Save(ctx, "people", one, false, f.Version, map[string]Input{"id": {Text: "9"}})
	fails(t, err, "", "primary key")
	_, err = s.Save(ctx, "people", one, false, f.Version, map[string]Input{"other": {Text: "9"}})
	fails(t, err, "", "changed the fields")
	if got := row(t, s, "people", int64(1)); !slices.EqualFunc(got, before, same) {
		t.Errorf("an error has changed it: %#v", got)
	}
}

func TestAdd(t *testing.T) {
	s := people(t)
	f, err := s.Form(ctx, "people", "", false)
	ok(t, err)
	if f.Fields[0].Fixed != fixedSerial || !f.Fields[2].Null || f.Fields[6].Null {
		t.Errorf("form %+v", f)
	}
	_, err = s.Save(ctx, "people", "", false, "", map[string]Input{"name": {Text: "Carla"}})
	fails(t, err, "big", "A value is needed")
	_, err = s.Save(ctx, "people", "", false, "", map[string]Input{"big": {Text: "1"}, "email": {Text: "anna@x"}})
	fails(t, err, "email", "There is already a record in people.email with anna@x")
	key, err := s.Save(ctx, "people", "", false, "", map[string]Input{"big": {Text: "1"}, "email": {Text: ""}})
	ok(t, err)
	if want := encode([]any{int64(3)}); key != want { // the failed ones use no number
		t.Errorf("key %s, want %s", key, want)
	}
	if got := row(t, s, "people", int64(3)); got[1] != "" || got[2] != "" || got[3] != nil || got[5] != false {
		t.Errorf("%#v", got)
	}

	// A copy keeps what cannot be typed too.
	one := encode([]any{int64(1)})
	f, err = s.Form(ctx, "people", one, true)
	ok(t, err)
	_, err = s.Save(ctx, "people", one, true, f.Version, map[string]Input{"email": {Null: true}})
	ok(t, err)
	if got := row(t, s, "people", int64(4)); got[1] != "Anna\r\n" || got[2] != nil || got[6] != uint64(math.MaxUint64) {
		t.Errorf("%#v", got)
	}
	_, err = s.Save(ctx, "pets", "", false, "", map[string]Input{"name": {Text: "Tom"}, "owner": {Text: "99"}})
	fails(t, err, "owner", "does not exist: 99")
}

func TestReferences(t *testing.T) {
	s := people(t)
	one := encode([]any{int64(1)})
	refs, err := s.Referrers(ctx, "people", one)
	ok(t, err)
	if len(refs) != 1 || refs[0] != (Referrer{"pets", "owner", true, Counted{1, true}}) {
		t.Errorf("%+v", refs)
	}
	rex := encode([]any{"Rex"})
	rec, err := s.Record(ctx, "pets", rex)
	ok(t, err)
	if rec.Values[1].To != one {
		t.Errorf("%+v", rec)
	}
	rec, err = s.Record(ctx, "people", one)
	ok(t, err)
	ok(t, s.Delete(ctx, "people", one, rec.Version))
	_, err = s.Record(ctx, "pets", rex)
	fails(t, err, "", "The record no longer exists")
}

func TestStructure(t *testing.T) {
	s := people(t)
	fails(t, s.CreateTable(ctx, "people", "id", "int64", true), "name", "already a table")
	fails(t, s.CreateTable(ctx, " ", "id", "int64", true), "name", "required")
	ok(t, s.CreateTable(ctx, "towns", "code", "string", false))
	fails(t, s.AddField(ctx, "towns", NewField{Name: "since", Kind: "int64", Value: "soon"}), "value", "not a valid")
	ok(t, s.AddField(ctx, "towns", NewField{Name: "since", Kind: "int64", Value: "2026-12-31"}))
	fails(t, s.AddField(ctx, "towns", NewField{Name: "since", Kind: "int64"}), "name", "")
	ok(t, s.AddField(ctx, "people", NewField{Name: "town", Kind: "string", Nullable: true}))
	fails(t, s.SetRef(ctx, "people", "town", "towns", false), "table", "First add an index")
	fails(t, s.AddIndex(ctx, "people", Index{Name: "email", Fields: []KeyField{{Name: "town"}}}), "name", "already an index")
	fails(t, s.AddIndex(ctx, "people", Index{Name: "x"}), "fields", "at least one")
	ok(t, s.AddIndex(ctx, "people", Index{Name: "town", Fields: []KeyField{{Name: "town", Text: true}, {Name: "age", Desc: true}}}))
	fails(t, s.SetRef(ctx, "people", "town", "pets", false), "table", "ignores case")
	ok(t, s.RenameIndex(ctx, "people", "town", "where"))
	ok(t, s.RenameField(ctx, "people", "town", "place"))
	st, err := s.Structure(ctx, "people")
	ok(t, err)
	if last := st.Columns[len(st.Columns)-1]; last.Name != "place" || st.LastSerial != 2 || st.Columns[0].Key != 1 || last.Key != 0 || !st.Columns[4].Time || st.Columns[3].Time {
		t.Errorf("%+v", st)
	}
	if ix := st.Indexes[1]; ix.Name != "where" || !slices.Equal(ix.Fields, []KeyField{{"place", false, true}, {"age", true, false}}) {
		t.Errorf("%+v", ix)
	}
	ok(t, s.DropIndex(ctx, "people", "where"))
	ok(t, s.DropField(ctx, "people", "place"))
	ok(t, s.RenameTable(ctx, "people", "persons"))
	fails(t, s.ClearTable(ctx, "persons"), "", "It is in use: pets.owner")
	fails(t, s.DropTable(ctx, "persons"), "", "It is in use: pets.owner refers to this table")
	ok(t, s.DropTable(ctx, "pets"))
	ok(t, s.ClearTable(ctx, "persons"))
	tables, err := s.Tables(ctx)
	ok(t, err)
	if !slices.Equal(tables, []TableInfo{{"persons", 0, true}, {"towns", 0, true}}) {
		t.Errorf("%+v", tables)
	}
	_, err = s.Structure(ctx, "people")
	fails(t, err, "", "The table no longer exists")
}

func TestShowAsTime(t *testing.T) {
	s := people(t)
	fails(t, s.ShowAsTime(ctx, "people", "name", true), "", "Only the int64")
	ok(t, s.ShowAsTime(ctx, "people", "born", false))
	rec, err := s.Record(ctx, "people", encode([]any{int64(1)}))
	ok(t, err)
	if rec.Values[4].Text != "641520000000000" {
		t.Errorf("%+v", rec.Values[4])
	}
}

// The file tells that a field is a date, whatever its values.
func TestMarkAsDate(t *testing.T) {
	s := people(t)
	fails(t, s.MarkAsDate(ctx, "people", "name", true), "", "Only the int64")
	fails(t, s.MarkAsDate(ctx, "people", "id", true), "", "numbered by itself")
	fails(t, s.MarkAsDate(ctx, "people", "none", true), "", "no longer has the field")
	check := func(marked bool, text string) {
		t.Helper()
		st, err := s.Structure(ctx, "people")
		ok(t, err)
		if c := st.Columns[3]; c.Marked != marked || c.Time != marked {
			t.Errorf("%+v, want %v", c, marked)
		}
		rec, err := s.Record(ctx, "people", encode([]any{int64(1)}))
		ok(t, err)
		if rec.Values[3].Text != text {
			t.Errorf("%q, want %q", rec.Values[3].Text, text)
		}
	}
	check(false, "30")
	ok(t, s.MarkAsDate(ctx, "people", "age", true))
	check(true, "1970-01-01 00:00:00.00003")
	path := s.path
	ok(t, s.Close())
	_, err := s.Open(path, false)
	ok(t, err)
	check(true, "1970-01-01 00:00:00.00003")
	ok(t, s.MarkAsDate(ctx, "people", "age", false))
	check(false, "30")
}

func TestVersions(t *testing.T) {
	st := New(Options{Lang: "en"}).Start("")
	if mine, lib := Versions(); mine == "" || st.Version != mine || st.Goisam != lib {
		t.Errorf("%q, %q, %+v", mine, lib, st)
	}
	// Not with those of the test: before Go 1.27 it does not have its dependencies.
	dep := func(d debug.Module) *debug.BuildInfo {
		d.Path = "github.com/jncss/goisam"
		return &debug.BuildInfo{Main: debug.Module{Version: "v1.2.3"}, Deps: []*debug.Module{{Path: "other", Version: "v9.0.0"}, &d}}
	}
	for _, c := range []struct {
		info      *debug.BuildInfo
		mine, lib string
	}{
		{dep(debug.Module{Version: "v0.18.0"}), "v1.2.3", "v0.18.0"},
		{dep(debug.Module{Version: "v0.18.0", Replace: &debug.Module{Path: "../goisam"}}), "v1.2.3", "../goisam"},
		{&debug.BuildInfo{}, "(devel)", "?"},
	} {
		if mine, lib := versionsIn(c.info); mine != c.mine || lib != c.lib {
			t.Errorf("%q, %q; want %q, %q", mine, lib, c.mine, c.lib)
		}
	}
}

func TestReadOnly(t *testing.T) {
	path := people(t).path
	s := New(Options{Lang: "en", ReadOnly: true})
	defer s.Close()
	o, err := s.Open(path, false)
	ok(t, err)
	if !o.ReadOnly {
		t.Error("it can be written")
	}
	for _, err := range []error{
		s.DropTable(ctx, "pets"),
		s.Delete(ctx, "pets", encode([]any{"Rex"}), ""),
		func() error { _, err := s.Load(ctx, path); return err }(),
		func() error { _, err := s.Open(path+"2", true); return err }(),
	} {
		fails(t, err, "", "only for reading")
	}
}

func TestStop(t *testing.T) {
	s := people(t)
	err := s.use(ctx, func(ctx context.Context, _ *goisam.DB) error {
		s.Stop()
		<-ctx.Done()
		return fmt.Errorf("reading: %w", ctx.Err())
	})
	var e *Error
	if !errors.As(err, &e) || e.Code != codeStopped {
		t.Errorf("%+v", err)
	}
	if len(s.stops) != 0 {
		t.Error("the call is still there")
	}
}

func TestFiles(t *testing.T) {
	s := people(t)
	path := s.path
	dir := t.TempDir()
	in := func(name string) string { return filepath.Join(dir, name) }
	ok(t, s.Check(ctx))
	i, err := s.Info(ctx)
	ok(t, err)
	if i.Path != path || i.Size == 0 || i.Pages == 0 || i.Page == 0 || i.Format == 0 {
		t.Errorf("%+v", i)
	}
	name, err := s.Backup(ctx, dir, 0)
	ok(t, err)
	_, err = s.Compact(ctx, in("compact.db"))
	ok(t, err)
	_, err = s.Compact(ctx, in("compact.db"))
	fails(t, err, "file", "already exists")
	ok(t, s.Dump(ctx, in("pets.json"), "pets"))
	ok(t, s.Dump(ctx, in("all.json"), ""))
	fails(t, s.Dump(ctx, in("all.json"), ""), "file", "already exists")
	ok(t, s.DumpFile(ctx, in("compact.db"), in("compact.json")))
	a, _ := os.ReadFile(in("all.json"))
	b, _ := os.ReadFile(in("compact.json"))
	if len(a) == 0 || string(a) != string(b) {
		t.Error("the dumps are not the same")
	}
	_, err = s.Load(ctx, in("pets.json"))
	fails(t, err, "", "There is already a record in pets.name with Rex")
	l, err := s.LoadNew(ctx, in("all.json"), in("loaded.db"))
	ok(t, err)
	if l != (Loaded{2, 3}) {
		t.Errorf("%+v", l)
	}
	ok(t, s.Restore(ctx, in(name), in("restored.db")))
	fails(t, s.Restore(ctx, in(name), in("restored.db")), "file", "already exists")
	fails(t, s.Convert(ctx, path, in("no.db")), "from", "already has the current version")

	_, err = s.Open(path, false)
	fails(t, err, "", "already open")
	_, err = s.Open(in("none.db"), false)
	fails(t, err, "", "does not exist")
	_, err = s.Open(in("loaded.db"), true)
	fails(t, err, "", "already exists")
	if s.path != path {
		t.Error("an error has closed the file")
	}
	for _, n := range []string{"loaded.db", "restored.db", "compact.db"} {
		_, err = s.Open(in(n), false)
		ok(t, err)
		ok(t, s.Check(ctx))
		if got := row(t, s, "people", int64(1)); got[1] != "Anna\r\n" {
			t.Errorf("%s: %#v", n, got)
		}
	}
	ok(t, s.Close())
	_, err = s.Tables(ctx)
	fails(t, err, "", "There is no file open")
}

// stopAfter is a context that ends after having been looked at some times.
type stopAfter struct {
	context.Context
	left int
}

func (c *stopAfter) Err() error {
	if c.left == 0 {
		return context.Canceled
	}
	c.left--
	return nil
}

// Wherever it is stopped, also while it checks the copy, compact leaves no file.
func TestCompactStopped(t *testing.T) {
	s := people(t)
	dir := t.TempDir()
	for n := 0; ; n++ {
		_, err := compact(&stopAfter{ctx, n}, s.db, filepath.Join(dir, "new.db"))
		if err == nil {
			if n < 3 {
				t.Errorf("it has only looked at the context %d times", n)
			}
			break
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("stopped at %d: %v", n, err)
		}
		if files, err := os.ReadDir(dir); err != nil || len(files) > 0 {
			t.Fatalf("stopped at %d: it has left %v, %v", n, files, err)
		}
	}
}

// The operations with whole files can be stopped, and then they leave nothing.
func TestStopFiles(t *testing.T) {
	s := people(t)
	from := t.TempDir()
	name, err := s.Backup(ctx, from, 0)
	ok(t, err)
	backup := filepath.Join(from, name)
	old := oldFile(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "new.db")
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	for what, do := range map[string]func() error{
		"check":   func() error { return s.Check(stopped) },
		"backup":  func() error { _, err := s.Backup(stopped, dir, 0); return err },
		"compact": func() error { _, err := s.Compact(stopped, path); return err },
		"restore": func() error { return s.Restore(stopped, backup, path) },
		"convert": func() error { return s.Convert(stopped, old, path) },
	} {
		var e *Error
		if err := do(); !errors.As(err, &e) || e.Code != codeStopped {
			t.Errorf("%s: %+v", what, err)
		}
		if files, err := os.ReadDir(dir); err != nil || len(files) > 0 {
			t.Errorf("%s: it has left %v, %v", what, files, err)
		}
	}
}

// oldFile makes a file with the previous version of the format.
func oldFile(t *testing.T) string {
	t.Helper()
	old := filepath.Join(t.TempDir(), "old.db")
	in, err := os.Open("testdata/v0.9.0.goisam.gz")
	ok(t, err)
	defer in.Close()
	z, err := gzip.NewReader(in)
	ok(t, err)
	b, err := io.ReadAll(z)
	ok(t, err)
	ok(t, os.WriteFile(old, b, 0o600))
	return old
}

func TestConvert(t *testing.T) {
	old := oldFile(t)
	s := New(Options{Lang: "en"})
	defer s.Close()
	_, err := s.Open(old, false)
	var e *Error
	if !errors.As(err, &e) || e.Code != codeOld {
		t.Fatalf("%+v", err)
	}
	path := s.NameFor(old)
	if filepath.Base(path) != "old-new.db" {
		t.Error(path)
	}
	ok(t, s.Convert(ctx, old, path))
	if filepath.Base(s.NameFor(old)) != "old-new2.db" {
		t.Error(s.NameFor(old))
	}
	_, err = s.Open(path, false)
	ok(t, err)
	ok(t, s.Check(ctx))
}

func TestRecent(t *testing.T) {
	dir := t.TempDir()
	s := New(Options{Lang: "en", Config: filepath.Join(dir, "config")})
	defer s.Close()
	var want []string
	for i := range maxRecent + 2 {
		path := filepath.Join(dir, fmt.Sprint(i, ".db"))
		_, err := s.Open(path, true)
		ok(t, err)
		want = slices.Insert(want, 0, path)
	}
	ok(t, s.Close())
	ok(t, os.Remove(want[3]))
	want = slices.Delete(want[:maxRecent], 3, 4)
	if got := s.Recent(); !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
	ok(t, os.WriteFile(s.recentFile(), []byte("{"), 0o600))
	if got := s.Recent(); len(got) != 0 {
		t.Errorf("%v", got)
	}
}
