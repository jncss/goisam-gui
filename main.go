// The goisam-gui command manages goisam databases in a window: it shows and edits the
// records, the tables and their definition, and checks, copies, dumps, loads and
// converts the files.
package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/jncss/goisam-gui/internal/manager"
)

//go:embed ui
var ui embed.FS

//go:embed icon.png
var icon []byte

const usage = `Usage: goisam-gui [-ro] [-lang en|ca] [file]
       goisam-gui -version

Manages a goisam database in a window.
  -ro        opens it only for reading
  -lang      language of the application (by default, that of the system)
  -version   tells the version of the application and that of goisam`

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	o, version, err := options(args)
	if err != nil {
		if !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintf(stderr, "goisam-gui: %v\n\n", err)
		}
		fmt.Fprintln(stderr, usage)
		return 2
	}
	if version {
		mine, lib := manager.Versions()
		fmt.Fprintf(stdout, "goisam-gui %s  ·  goisam %s\n", mine, lib)
		return 0
	}
	if dir, err := os.UserConfigDir(); err == nil {
		o.Config = filepath.Join(dir, "goisam-gui")
	}
	files, err := fs.Sub(ui, "ui")
	if err != nil {
		fmt.Fprintln(stderr, "goisam-gui:", err)
		return 1
	}
	d := &dialogs{}
	o.Dialogs = d
	o.ShowTheme = showTheme
	service := manager.New(o)
	app := application.New(application.Options{
		Name:        "goisam-gui",
		Description: "Manager of goisam databases",
		Icon:        icon,
		// Wails logs as errors those that the methods return, which the user already sees.
		Logger:   slog.New(slog.DiscardHandler),
		Services: []application.Service{application.NewService(service)},
		Assets:   application.AssetOptions{Handler: application.AssetFileServerFS(files)},
		Mac:      application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
		Linux:    application.LinuxOptions{ApplicationID: "io.github.jncss.goisam_gui"},
	})
	d.app = app
	setMenu(app)
	theme := service.Theme()
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) { showTheme(theme) })
	d.window = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "goisam", URL: "/", Width: 1180, Height: 760, MinWidth: 640, MinHeight: 420,
		DefaultContextMenuDisabled: true,
		Linux:                      application.LinuxWindow{Icon: icon},
		Windows: application.WindowsWindow{Theme: map[string]application.Theme{
			manager.LightTheme: application.Light, manager.DarkTheme: application.Dark}[theme]},
		Mac: application.MacWindow{Appearance: map[string]application.MacAppearanceType{
			manager.LightTheme: application.NSAppearanceNameAqua, manager.DarkTheme: application.NSAppearanceNameDarkAqua}[theme]},
	})
	if err := app.Run(); err != nil {
		fmt.Fprintln(stderr, "goisam-gui:", err)
		return 1
	}
	return 0
}

func options(args []string) (o manager.Options, version bool, err error) {
	flags := flag.NewFlagSet("goisam-gui", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.BoolVar(&o.ReadOnly, "ro", false, "")
	flags.StringVar(&o.Lang, "lang", "", "")
	flags.BoolVar(&version, "version", false, "")
	if err := flags.Parse(args); err != nil {
		return o, false, err
	}
	if o.Lang != "" && !manager.Language(o.Lang) {
		return o, false, errors.New("the languages are en, ca")
	}
	if flags.NArg() > 1 {
		return o, false, errors.New("only one file can be opened")
	}
	o.File = flags.Arg(0)
	return o, version, nil
}

// dialogs are the windows of the system to choose files.
type dialogs struct {
	app    *application.App
	window application.Window
}

func (d *dialogs) OpenFile(title, dir string) (string, error) {
	return chosen(d.app.Dialog.OpenFile().CanChooseFiles(true).SetTitle(title).SetDirectory(dir).AttachToWindow(d.window).PromptForSingleSelection())
}

func (d *dialogs) Folder(title, dir string) (string, error) {
	return chosen(d.app.Dialog.OpenFile().CanChooseFiles(false).CanChooseDirectories(true).CanCreateDirectories(true).
		SetTitle(title).SetDirectory(dir).AttachToWindow(d.window).PromptForSingleSelection())
}

func (d *dialogs) SaveFile(title, dir, name string) (string, error) {
	return chosen(d.app.Dialog.SaveFileWithOptions(&application.SaveFileDialogOptions{Title: title, Directory: dir, Filename: name,
		CanCreateDirectories: true, AllowOtherFileTypes: true, Window: d.window}).PromptForSingleSelection())
}

// chosen makes no error of cancelling, which on Windows is one.
func chosen(path string, err error) (string, error) {
	if err != nil && err.Error() == "cancelled by user" {
		return "", nil
	}
	return path, err
}
