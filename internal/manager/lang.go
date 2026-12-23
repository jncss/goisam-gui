package manager

import (
	"fmt"
	"os"
	"strings"
	"sync/atomic"
)

// languages are those of the interface, with the translation of each text from
// English.
var languages = map[string]map[string]string{"en": {}, "ca": catalan}

var texts atomic.Pointer[map[string]string]

// Language tells whether there is a translation to a language.
func Language(name string) bool { return languages[name] != nil }

func setLanguage(name string) {
	t := languages[name]
	texts.Store(&t)
}

// environmentLanguage returns the language that the environment asks for, or "" if
// it does not tell: Windows and macOS do not use it.
func environmentLanguage() string {
	for _, v := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if s := os.Getenv(v); s != "" {
			return shortLanguage(s)
		}
	}
	return ""
}

// shortLanguage returns the language of a locale like ca_ES.UTF-8 or ca-ES, or
// English if there is no translation.
func shortLanguage(locale string) string {
	lang, _, _ := strings.Cut(strings.ToLower(strings.ReplaceAll(locale, "-", "_")), "_")
	lang, _, _ = strings.Cut(lang, ".")
	if Language(lang) {
		return lang
	}
	return "en"
}

// tr returns a text in the current language, with some values.
func tr(format string, args ...any) string {
	if t := texts.Load(); t != nil && (*t)[format] != "" {
		format = (*t)[format]
	}
	if len(args) == 0 {
		return format
	}
	return fmt.Sprintf(format, args...)
}
