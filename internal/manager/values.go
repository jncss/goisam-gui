package manager

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jncss/goisam"
)

const timeLayout = "2006-01-02 15:04:05.999999"

// timeLayouts are the ways to write a date, always in UTC. The seconds can have
// decimals.
var timeLayouts = []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02 15:04", "2006-01-02"}

// kinds are the types that a field can have, with those that a key can have first.
var kinds = []goisam.Kind{goisam.Int64, goisam.String, goisam.Uint64, goisam.Float64, goisam.Bool, goisam.Bytes}

func kindOf(name string) (goisam.Kind, error) {
	for _, k := range kinds {
		if k.String() == name {
			return k, nil
		}
	}
	return 0, fmt.Errorf("unknown type %q", name)
}

// format returns a value that is not NULL as text. All the numbers go to the
// interface like this: JavaScript cannot hold every int64.
func format(v any, isTime bool) string {
	switch x := v.(type) {
	case int64:
		if isTime {
			return time.UnixMicro(x).UTC().Format(timeLayout)
		}
	case []byte:
		return "0x" + hex.EncodeToString(x)
	case string:
		return x
	}
	return fmt.Sprint(v)
}

// editable tells whether a text field of a web page gives back exactly s. It
// changes the line breaks that are not \n, and has no way to type other control
// characters.
func editable(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool {
		return r != '\n' && r != '\t' && !unicode.IsPrint(r)
	})
}

// clean writes as \x1b or \n the characters that cannot be shown in one line.
func clean(s string) string {
	if utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return s
	}
	return escape(s, false)
}

// escape writes the characters that cannot be shown as in Go. With backslash,
// also the backslashes, so that unescape gives back exactly s.
func escape(s string, backslash bool) string {
	var b strings.Builder
	for len(s) > 0 {
		r, n := utf8.DecodeRuneInString(s)
		switch {
		case r == utf8.RuneError && n == 1:
			fmt.Fprintf(&b, `\x%02x`, s[0])
		case r == '\\' && backslash:
			b.WriteString(`\\`)
		case unicode.IsPrint(r):
			b.WriteRune(r)
		default:
			b.WriteString(strings.Trim(strconv.QuoteRune(r), "'"))
		}
		s = s[n:]
	}
	return b.String()
}

func unescape(s string) (string, error) {
	var b strings.Builder
	for len(s) > 0 {
		if s[0] != '\\' {
			b.WriteByte(s[0])
			s = s[1:]
			continue
		}
		r, multibyte, tail, err := strconv.UnquoteChar(s, 0)
		if err != nil {
			return "", errors.New(tr(`Write \\ for a backslash and \n for a new line`))
		}
		if multibyte {
			b.WriteRune(r)
		} else {
			b.WriteByte(byte(r))
		}
		s = tail
	}
	return b.String(), nil
}

// parse reads a value as format writes it.
func parse(kind goisam.Kind, isTime bool, s string) (v any, err error) {
	if kind == goisam.String {
		return s, nil
	}
	s = strings.TrimSpace(s)
	if s == "" && kind != goisam.Bytes {
		return nil, errors.New(tr("A value is needed"))
	}
	switch kind {
	case goisam.Int64:
		if isTime {
			for _, l := range timeLayouts {
				if t, err := time.Parse(l, s); err == nil {
					return t.UnixMicro(), nil
				}
			}
			return nil, errors.New(tr("The date must be like 2026-12-31 or 2026-12-31 23:59:59"))
		}
		v, err = strconv.ParseInt(s, 10, 64)
	case goisam.Uint64:
		v, err = strconv.ParseUint(s, 10, 64)
	case goisam.Float64:
		v, err = strconv.ParseFloat(s, 64)
	case goisam.Bool:
		v, err = strconv.ParseBool(s)
	case goisam.Bytes:
		v, err = hex.DecodeString(strings.TrimPrefix(s, "0x"))
	}
	if err != nil {
		return nil, errors.New(tr("It is not a valid %s", kind))
	}
	return v, nil
}

func zeroValue(k goisam.Kind) any {
	switch k {
	case goisam.Int64:
		return int64(0)
	case goisam.Uint64:
		return uint64(0)
	case goisam.Float64:
		return 0.0
	case goisam.Bool:
		return false
	case goisam.Bytes:
		return []byte{}
	}
	return ""
}

// encode writes some values so that decode gives back exactly the same ones. The
// interface keeps the keys and the places of the records like this, without looking
// inside.
func encode(vals []any) string {
	list := make([][]string, len(vals))
	for i, v := range vals {
		switch x := v.(type) {
		case nil:
			list[i] = []string{"n"}
		case int64:
			list[i] = []string{"i", strconv.FormatInt(x, 10)}
		case uint64:
			list[i] = []string{"u", strconv.FormatUint(x, 10)}
		case float64:
			list[i] = []string{"f", strconv.FormatUint(math.Float64bits(x), 16)}
		case bool:
			list[i] = []string{"b", strconv.FormatBool(x)}
		case string:
			list[i] = []string{"s", hex.EncodeToString([]byte(x))}
		case []byte:
			list[i] = []string{"x", hex.EncodeToString(x)}
		default:
			panic(fmt.Sprintf("goisam gives a %T", v))
		}
	}
	b, _ := json.Marshal(list) // strings cannot fail
	return string(b)
}

func decode(s string) ([]any, error) {
	var list [][]string
	if err := json.Unmarshal([]byte(s), &list); err != nil {
		return nil, err
	}
	vals := make([]any, len(list))
	for i, l := range list {
		if len(l) == 1 && l[0] == "n" {
			continue
		}
		if len(l) != 2 {
			return nil, fmt.Errorf("invalid key %q", s)
		}
		var err error
		switch l[0] {
		case "i":
			vals[i], err = strconv.ParseInt(l[1], 10, 64)
		case "u":
			vals[i], err = strconv.ParseUint(l[1], 10, 64)
		case "f":
			var bits uint64
			bits, err = strconv.ParseUint(l[1], 16, 64)
			vals[i] = math.Float64frombits(bits)
		case "b":
			vals[i], err = strconv.ParseBool(l[1])
		case "s":
			var b []byte
			b, err = hex.DecodeString(l[1])
			vals[i] = string(b)
		case "x":
			vals[i], err = hex.DecodeString(l[1])
		default:
			err = fmt.Errorf("invalid key %q", s)
		}
		if err != nil {
			return nil, err
		}
	}
	return vals, nil
}

// version identifies the contents of a record, to notice that they have changed.
func version(row []any) string {
	h := sha256.Sum256([]byte(encode(row)))
	return hex.EncodeToString(h[:])
}

func same(a, b any) bool {
	switch x := a.(type) {
	case []byte:
		y, ok := b.([]byte)
		return ok && bytes.Equal(x, y)
	case float64:
		y, ok := b.(float64)
		return ok && math.Float64bits(x) == math.Float64bits(y)
	}
	if _, ok := b.([]byte); ok {
		return false
	}
	return a == b
}

var (
	zeroTime = time.Time{}.UnixMicro()
	minDate  = time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC).UnixMicro()
	maxDate  = time.Date(2200, 1, 1, 0, 0, 0, 0, time.UTC).UnixMicro()
)

// isDate tells whether an int64 looks like a time.Time, with the same rule as the
// goisam tool: the zero one, or one between 1900 and 2200 that is not a small
// number.
func isDate(v int64) bool {
	const small = 1e11 // a little more than a day, in microseconds
	return v == zeroTime || v >= minDate && v < maxDate && (v > small || v < -small)
}
