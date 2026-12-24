package manager

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jncss/goisam"
)

// countTime is how long can be spent counting records before telling how many there
// are at least.
const countTime = 200 * time.Millisecond

// TableInfo is a table in the list of all of them.
type TableInfo struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
	Exact bool   `json:"exact"` // Count is all of them, and not only those counted in time
}

// Tables returns the tables of the file.
func (s *Service) Tables(ctx context.Context) ([]TableInfo, error) {
	tables := []TableInfo{}
	deadline := time.Now().Add(countTime)
	err := s.view(ctx, func(tx *goisam.Tx) error {
		names, err := tx.Tables()
		if err != nil {
			return err
		}
		for _, name := range names {
			r, err := newReader(tx, view{table: name}, nil)
			if err != nil {
				return err
			}
			n, exact, err := r.count(deadline)
			if err != nil {
				return err
			}
			tables = append(tables, TableInfo{name, n, exact})
		}
		return nil
	})
	return tables, err
}

// Column is a field of a table.
type Column struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Time     bool   `json:"time"`   // an int64 that is shown as a date
	Marked   bool   `json:"marked"` // the file tells that it is a date
	Key      int    `json:"key"`    // place in the primary key, from 1; 0 = it is not there
	Nullable bool   `json:"nullable"`
	Serial   bool   `json:"serial"`
	Ref      string `json:"ref"`
	Cascade  bool   `json:"cascade"`
}

func columns(d goisam.Def, times []bool) []Column {
	cols := make([]Column, len(d.Fields))
	for i, f := range d.Fields {
		cols[i] = Column{Name: f.Name, Kind: f.Kind.String(), Time: times[i], Marked: f.Time, Nullable: f.Nullable, Serial: f.Serial, Ref: f.Ref, Cascade: f.Cascade,
			Key: 1 + slices.IndexFunc(d.Key, func(k goisam.KeyField) bool { return k.Name == f.Name })}
	}
	return cols
}

// KeyField is a field of the primary key or of an index.
type KeyField struct {
	Name string `json:"name"`
	Desc bool   `json:"desc"`
	Text bool   `json:"text"` // it ignores case and accents
}

func keyFields(fields []goisam.KeyField) []KeyField {
	list := make([]KeyField, len(fields))
	for i, k := range fields {
		list[i] = KeyField{k.Name, k.Desc, k.Text}
	}
	return list
}

// Index is an index of a table.
type Index struct {
	Name   string     `json:"name"`
	Unique bool       `json:"unique"`
	Fields []KeyField `json:"fields"`
}

// Structure is the definition of a table.
type Structure struct {
	Columns    []Column   `json:"columns"`
	Key        []KeyField `json:"key"`
	Indexes    []Index    `json:"indexes"`
	LastSerial int64      `json:"lastSerial,string"`
}

func structure(d goisam.Def, times []bool) Structure {
	st := Structure{Columns: columns(d, times), Key: keyFields(d.Key), Indexes: []Index{}}
	for _, ix := range d.Indexes {
		st.Indexes = append(st.Indexes, Index{ix.Name, ix.Unique, keyFields(ix.Fields)})
	}
	return st
}

// Structure returns the definition of a table.
func (s *Service) Structure(ctx context.Context, table string) (st Structure, err error) {
	err = s.view(ctx, func(tx *goisam.Tx) error {
		t, d, times, err := s.openTable(tx, table)
		if err != nil {
			return err
		}
		st = structure(d, times)
		st.LastSerial = t.LastSerial()
		return nil
	})
	return st, err
}

// CreateTable makes a table with a single field, the key. The others are added
// later.
func (s *Service) CreateTable(ctx context.Context, name, key, kind string, serial bool) error {
	k, err := kindOf(kind)
	if err != nil {
		return explain(err)
	}
	if err := errors.Join(needed("name", name), needed("key", key)); err != nil {
		return explain(err)
	}
	return s.update(ctx, func(tx *goisam.Tx) error {
		_, err := tx.CreateTable(goisam.Def{
			Name:   name,
			Fields: []goisam.Field{{Name: key, Kind: k, Serial: serial}},
			Key:    []goisam.KeyField{{Name: key}},
		})
		return inField("name", err)
	})
}

// needed returns an error if a field of a form is empty.
func needed(field, value string) error {
	if strings.TrimSpace(value) == "" {
		return &Error{Message: tr("This field is required"), Field: field}
	}
	return nil
}

// inField tells in which field of a form an error is shown.
func inField(field string, err error) error {
	if err == nil || errors.Is(err, context.Canceled) {
		return err
	}
	return fieldError(field, err)
}

// RenameTable changes the name of a table.
func (s *Service) RenameTable(ctx context.Context, old, name string) error {
	if err := needed("name", name); err != nil || old == name {
		return err
	}
	err := s.update(ctx, func(tx *goisam.Tx) error { return inField("name", tx.RenameTable(old, name)) })
	if err == nil {
		s.state.Lock()
		defer s.state.Unlock()
		if t, ok := s.times[old]; ok {
			s.times[name] = t
			delete(s.times, old)
		}
	}
	return err
}

// ClearTable deletes all the records of a table.
func (s *Service) ClearTable(ctx context.Context, table string) error {
	return s.change(ctx, table, (*goisam.Table).Clear)
}

// DropTable deletes a table with all its records.
func (s *Service) DropTable(ctx context.Context, table string) error {
	return s.update(ctx, func(tx *goisam.Tx) error { return tx.DropTable(table) })
}

// change does something with a table within a transaction.
func (s *Service) change(ctx context.Context, table string, f func(t *goisam.Table) error) error {
	return s.update(ctx, func(tx *goisam.Tx) error {
		t, err := tx.Table(table)
		if err != nil {
			return err
		}
		return f(t)
	})
}

// NewField is a field to be added to a table.
type NewField struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Nullable bool   `json:"nullable"`
	Value    string `json:"value"` // that of the records that are already there; "" = NULL or zero
}

// AddField adds a field to a table.
func (s *Service) AddField(ctx context.Context, table string, n NewField) error {
	k, err := kindOf(n.Kind)
	if err != nil {
		return explain(err)
	}
	if err := needed("name", n.Name); err != nil {
		return err
	}
	f := goisam.Field{Name: n.Name, Kind: k, Nullable: n.Nullable}
	if n.Value != "" {
		f.Default, err = parse(k, false, n.Value)
		if err != nil && k == goisam.Int64 {
			if date, e := parse(k, true, n.Value); e == nil {
				f.Default, err = date, nil
			}
		}
		if err != nil {
			return fieldError("value", err)
		}
	} else if !n.Nullable {
		f.Default = zeroValue(k)
	}
	return s.change(ctx, table, func(t *goisam.Table) error { return inField("name", t.AddField(f)) })
}

// RenameField changes the name of a field.
func (s *Service) RenameField(ctx context.Context, table, old, name string) error {
	if err := needed("name", name); err != nil || old == name {
		return err
	}
	return s.change(ctx, table, func(t *goisam.Table) error { return inField("name", t.RenameField(old, name)) })
}

// MarkAsDate makes the file tell whether an int64 field is a date. The values do not
// change.
func (s *Service) MarkAsDate(ctx context.Context, table, field string, isDate bool) error {
	return s.change(ctx, table, func(t *goisam.Table) error {
		d, err := t.Def()
		if err != nil {
			return err
		}
		i := fieldIndex(d, field)
		if i < 0 {
			return errors.New(tr("The table no longer has the field %s", field))
		}
		if d.Fields[i].Kind != goisam.Int64 {
			return errors.New(tr("Only the int64 fields can be dates"))
		}
		if d.Fields[i].Serial {
			return errors.New(tr("A field that is numbered by itself cannot be a date"))
		}
		return t.SetTime(field, isDate)
	})
}

// DropField deletes a field and its values.
func (s *Service) DropField(ctx context.Context, table, name string) error {
	return s.change(ctx, table, func(t *goisam.Table) error { return t.DropField(name) })
}

// AddIndex adds an index to a table. It reads all the records.
func (s *Service) AddIndex(ctx context.Context, table string, ix Index) error {
	if len(ix.Fields) == 0 {
		return &Error{Message: tr("Choose at least one field"), Field: "fields"}
	}
	if err := needed("name", ix.Name); err != nil {
		return err
	}
	def := goisam.Index{Name: ix.Name, Unique: ix.Unique}
	for _, k := range ix.Fields {
		def.Fields = append(def.Fields, goisam.KeyField{Name: k.Name, Desc: k.Desc, Text: k.Text})
	}
	return s.change(ctx, table, func(t *goisam.Table) error {
		err := t.AddIndex(def)
		if errors.Is(err, goisam.ErrIndexExists) {
			return fieldError("name", err)
		}
		return inField("fields", err)
	})
}

// RenameIndex changes the name of an index.
func (s *Service) RenameIndex(ctx context.Context, table, old, name string) error {
	if err := needed("name", name); err != nil || old == name {
		return err
	}
	return s.change(ctx, table, func(t *goisam.Table) error { return inField("name", t.RenameIndex(old, name)) })
}

// DropIndex deletes an index.
func (s *Service) DropIndex(ctx context.Context, table, name string) error {
	return s.change(ctx, table, func(t *goisam.Table) error { return t.DropIndex(name) })
}

// SetRef makes a field refer to another table, or to none if it is "".
func (s *Service) SetRef(ctx context.Context, table, field, ref string, cascade bool) error {
	return s.change(ctx, table, func(t *goisam.Table) error {
		d, err := t.Def()
		if err != nil {
			return err
		}
		i := fieldIndex(d, field)
		if i < 0 {
			return errors.New(tr("The table no longer has the field %s", field))
		}
		if d.Fields[i].Ref != "" {
			if err := t.DropRef(field); err != nil {
				return err
			}
		}
		if ref == "" {
			return nil
		}
		begins, folded := d.Key[0].Name == field, false
		for _, ix := range d.Indexes {
			if k := ix.Fields[0]; k.Name == field {
				begins, folded = begins || !k.Text, folded || k.Text
			}
		}
		if !begins && folded {
			return &Error{Message: tr("The index that begins with this field ignores case and accents: add another one that does not"), Field: "table"}
		} else if !begins {
			return &Error{Message: tr("First add an index that begins with this field"), Field: "table"}
		}
		return inField("table", t.AddRef(field, ref, cascade))
	})
}
