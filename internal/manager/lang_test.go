package manager

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// textsInCode returns the texts that the Go code and the interface show.
func textsInCode(t *testing.T) map[string]bool {
	found := map[string]bool{}
	for _, o := range operators {
		if len(o) > 3 {
			found[o] = true
		}
	}
	mine, _ := filepath.Glob("*.go")
	theirs, _ := filepath.Glob("../../ui/*.js")
	if len(theirs) == 0 {
		t.Fatal("the interface is not there")
	}
	call := regexp.MustCompile("\\btr\\(\\s*(\"(?:[^\"\\\\]|\\\\.)*\"|`[^`]*`|[^)\\s])")
	for _, path := range slices.Concat(mine, theirs) {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		code := regexp.MustCompile(`(?m)(func|function) tr\(.*$|^\s*//.*$`).ReplaceAllString(string(b), "")
		for _, m := range call.FindAllStringSubmatch(code, -1) {
			s, err := strconv.Unquote(m[1])
			if err != nil {
				t.Errorf("%s: tr must be called with a literal text, so that this test sees it: %s", path, m[0])
			}
			found[s] = true
		}
	}
	return found
}

func TestTranslations(t *testing.T) {
	code := textsInCode(t)
	verbs := regexp.MustCompile(`%[a-z]`)
	for lang, texts := range languages {
		if lang == "en" {
			continue
		}
		for s := range code {
			tx, ok := texts[s]
			if !ok {
				t.Errorf("%s: missing %q", lang, s)
			} else if !slices.Equal(verbs.FindAllString(s, -1), verbs.FindAllString(tx, -1)) {
				t.Errorf("%s: %q has other values than %q", lang, tx, s)
			}
		}
		for s := range texts {
			if !code[s] {
				t.Errorf("%s: %q is not used", lang, s)
			}
		}
	}
}

// TestOperators checks that the interface has the same conditions.
func TestOperators(t *testing.T) {
	b, err := os.ReadFile("../../ui/records.js")
	if err != nil {
		t.Fatal(err)
	}
	var quoted []string
	for _, o := range operators {
		quoted = append(quoted, strconv.Quote(o))
	}
	if want := "const operators = [" + strings.Join(quoted, ", ") + "];"; !strings.Contains(string(b), want) {
		t.Errorf("records.js does not have %s", want)
	}
}

func TestLanguage(t *testing.T) {
	for _, c := range []struct{ all, lang, locale, want string }{
		{"", "ca_ES.UTF-8", "en-US", "ca"}, {"", "en_US.UTF-8", "ca-ES", "en"}, {"", "fr_FR", "ca", "en"},
		{"C.UTF-8", "ca_ES", "", "en"}, {"ca_AD", "en_US", "", "ca"}, {"", "", "ca-ES", "ca"}, {"", "", "ca", "ca"}, {"", "", "", "en"},
	} {
		t.Setenv("LC_ALL", c.all)
		t.Setenv("LC_MESSAGES", "")
		t.Setenv("LANG", c.lang)
		if got := New(Options{}).Start(c.locale).Lang; got != c.want {
			t.Errorf("LC_ALL=%q LANG=%q %q: %s, want %s", c.all, c.lang, c.locale, got, c.want)
		}
		if got := New(Options{Lang: "ca"}).Start(c.locale).Lang; got != "ca" {
			t.Errorf("-lang ca: %s", got)
		}
	}
}
