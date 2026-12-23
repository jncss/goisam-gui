package manager

import (
	"context"
	"errors"
	"slices"
	"unicode/utf8"

	"github.com/jncss/goisam"
)

// maxEdited is how many characters a value can have to be edited.
const maxEdited = 50_000

// The reasons why a field of a form cannot be changed.
const (
	fixedKey    = "key"    // the primary key of a record that already exists
	fixedSerial = "serial" // the database gives the number
	fixedLong   = "long"
)

// FormField is a field of the form of a record.
type FormField struct {
	Text    string `json:"text"`
	Null    bool   `json:"null"`
	Escaped bool   `json:"escaped"` // Text has \r and the like
	Fixed   string `json:"fixed"`   // why it cannot be changed, or ""
}

// Form is what is needed to edit or add a record.
type Form struct {
	Columns []Column    `json:"columns"`
	Fields  []FormField `json:"fields"`
	Name    string      `json:"name"` // the key, for the user; "" = a new record
	Version string      `json:"version"`
}

// Form returns the form to edit a record; with copy, to add one like it; and
// without a key, to add one.
func (s *Service) Form(ctx context.Context, table, pk string, copy bool) (f Form, err error) {
	err = s.view(ctx, func(tx *goisam.Tx) error {
		t, d, times, err := s.openTable(tx, table)
		if err != nil {
			return err
		}
		start, vals, err := startOf(t, d, pk)
		if err != nil {
			return err
		}
		adding := pk == "" || copy
		f = Form{Columns: columns(d, times)}
		if !adding {
			f.Name, f.Version = keyName(vals), version(start)
		} else if copy {
			f.Version = version(start)
		}
		free := false
		for i, fd := range d.Fields {
			ff := toForm(start[i], times[i])
			switch {
			case adding && fd.Serial && len(d.Fields) > 1:
				ff = FormField{Fixed: fixedSerial}
			case adding && fd.Serial:
				ff = FormField{Null: true}
			case !adding && inKey(d, fd.Name):
				ff.Fixed = fixedKey
			case adding && start[i] == nil && !fd.Nullable:
				ff.Null = false // nothing has been written yet
			}
			free = free || ff.Fixed == ""
			f.Fields = append(f.Fields, ff)
		}
		if !free {
			return errors.New(tr("There is nothing to edit: all the fields are in the key"))
		}
		return nil
	})
	return f, err
}

func inKey(d goisam.Def, field string) bool {
	return slices.ContainsFunc(d.Key, func(k goisam.KeyField) bool { return k.Name == field })
}

// startOf returns the values that a form begins with. In a new record, nil is also
// a value that has to be given.
func startOf(t *goisam.Table, d goisam.Def, pk string) (row, key []any, err error) {
	if pk != "" {
		if key, err = decode(pk); err != nil {
			return nil, nil, err
		}
		if row, err = t.Get(key...); err != nil {
			return nil, nil, err
		}
		return row, key, nil
	}
	row = make([]any, len(d.Fields))
	for i, f := range d.Fields {
		row[i] = f.Default
	}
	return row, nil, nil
}

func toForm(v any, isTime bool) FormField {
	if v == nil {
		return FormField{Null: true}
	}
	f := FormField{Text: format(v, isTime)}
	if s, ok := v.(string); ok && !editable(s) {
		f.Text, f.Escaped = escape(s, true), true
	}
	if utf8.RuneCountInString(f.Text) > maxEdited {
		return FormField{Fixed: fixedLong}
	}
	return f
}

// Input is what the user has written in a field.
type Input struct {
	Text    string `json:"text"`
	Null    bool   `json:"null"`
	Escaped bool   `json:"escaped"` // as in the FormField
}

// Save saves the form of a record and returns its key. changes only has the fields
// that the user has touched: the others stay exactly as they were. version is that
// of the form.
func (s *Service) Save(ctx context.Context, table, pk string, copy bool, version string, changes map[string]Input) (saved string, err error) {
	err = s.update(ctx, func(tx *goisam.Tx) error {
		t, d, times, err := s.openTable(tx, table)
		if err != nil {
			return err
		}
		row, _, err := startOf(t, d, pk)
		if err != nil {
			return err
		}
		if pk != "" {
			if err := unchanged(row, version); err != nil {
				return err
			}
		}
		adding := pk == "" || copy
		known := 0
		serial := -1
		for i, f := range d.Fields {
			in, ok := changes[f.Name]
			if ok {
				known++
			}
			if adding && f.Serial {
				serial = i
				row[i] = nil
			}
			switch {
			case ok && !adding && inKey(d, f.Name):
				return errors.New(tr("The primary key of a record cannot be changed"))
			case ok && in.Null && !f.Nullable && !f.Serial:
				return fieldError(f.Name, errors.New(tr("It cannot be NULL")))
			case ok && in.Null:
				row[i] = nil
			case ok:
				if row[i], err = fromForm(f, times[i], in); err != nil {
					return fieldError(f.Name, err)
				}
			case adding && row[i] == nil && !f.Nullable && !f.Serial:
				// Nobody has written anything: only a text can be empty.
				if f.Kind != goisam.String && f.Kind != goisam.Bytes && f.Kind != goisam.Bool {
					return fieldError(f.Name, errors.New(tr("A value is needed")))
				}
				row[i] = zeroValue(f.Kind)
			}
		}
		if known != len(changes) {
			return errors.New(tr("Another program has changed the fields of the table"))
		}
		switch {
		case !adding:
			err = t.Update(row...)
		case serial >= 0:
			var n int64
			n, err = t.InsertSerial(row...)
			row[serial] = n
		default:
			err = t.Insert(row...)
		}
		saved = encode(key(d, row))
		var c *goisam.ConflictError
		if errors.As(err, &c) && c.Table == table && len(c.Fields) > 0 && !errors.Is(err, goisam.ErrInUse) {
			return fieldError(c.Fields[0], err)
		}
		return err
	})
	if err != nil {
		saved = ""
	}
	return saved, err
}

func fromForm(f goisam.Field, isTime bool, in Input) (any, error) {
	if f.Kind == goisam.String && in.Escaped {
		return unescape(in.Text)
	}
	return parse(f.Kind, isTime, in.Text)
}

// unchanged checks that a record is still as the user has seen it.
func unchanged(row []any, seen string) error {
	if version(row) != seen {
		return errors.New(tr("Another program has changed this record: read it again"))
	}
	return nil
}

// Delete deletes a record, and those that depend on it.
func (s *Service) Delete(ctx context.Context, table, pk, version string) error {
	return s.change(ctx, table, func(t *goisam.Table) error {
		vals, err := decode(pk)
		if err != nil {
			return err
		}
		row, err := t.Get(vals...)
		if err != nil {
			return err
		}
		if err := unchanged(row, version); err != nil {
			return err
		}
		return t.Delete(vals...)
	})
}
