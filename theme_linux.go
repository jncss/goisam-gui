package main

import (
	"github.com/ebitengine/purego"
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/jncss/goisam-gui/internal/manager"
)

// showTheme changes the theme of GTK, which is that of the title bar, the dialogs to
// choose files and, for the page, what it takes as that of the system. Wails has no
// option for it. If it cannot be done, only the page changes.
func showTheme(theme string) {
	application.InvokeSync(func() {
		gtk, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		var (
			minorVersion func() uint32
			settings     func() uintptr
			reset        func(settings uintptr, name string)
			set          func(object uintptr, name string, value int32, end uintptr)
		)
		purego.RegisterLibFunc(&minorVersion, gtk, "gtk_get_minor_version")
		purego.RegisterLibFunc(&settings, gtk, "gtk_settings_get_default")
		purego.RegisterLibFunc(&reset, gtk, "gtk_settings_reset_property")
		purego.RegisterLibFunc(&set, gtk, "g_object_set")
		s := settings()
		if s == 0 {
			return
		}
		name, values := "gtk-interface-color-scheme", map[string]int32{manager.DarkTheme: 2, manager.LightTheme: 3}
		if minorVersion() < 20 {
			name, values = "gtk-application-prefer-dark-theme", map[string]int32{manager.DarkTheme: 1, manager.LightTheme: 0}
		}
		if v, ok := values[theme]; ok {
			set(s, name, v, 0)
		} else {
			reset(s, name)
		}
	})
}
