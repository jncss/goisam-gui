package manager

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTheme(t *testing.T) {
	shown := ""
	o := Options{Lang: "en", Config: filepath.Join(t.TempDir(), "config"), ShowTheme: func(theme string) { shown = theme }}
	is := func(want string) {
		t.Helper()
		if got := New(o).Start("").Theme; got != want {
			t.Errorf("%s, want %s", got, want)
		}
	}
	is(SystemTheme)
	for _, theme := range []string{DarkTheme, LightTheme, SystemTheme, DarkTheme} {
		ok(t, New(o).SetTheme(theme))
		is(theme)
		if shown != theme {
			t.Errorf("the window has %s, want %s", shown, theme)
		}
	}
	if New(o).SetTheme("blue") == nil {
		t.Error("there is no such theme")
	}
	is(DarkTheme)
	for _, wrong := range []string{"{", `{"theme": "blue"}`, `{"theme": 1}`} {
		ok(t, os.WriteFile(New(o).settingsFile(), []byte(wrong), 0o600))
		is(SystemTheme)
	}

	// Without a folder it lasts while the application is open.
	s := New(Options{Lang: "en"})
	ok(t, s.SetTheme(DarkTheme))
	if s.Theme() != DarkTheme {
		t.Error(s.Theme())
	}
}
