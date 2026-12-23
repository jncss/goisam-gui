package main

import "github.com/wailsapp/wails/v3/pkg/application"

// setMenu puts the usual menus: without them there is no Cmd+C.
func setMenu(app *application.App) { app.Menu.Set(application.DefaultApplicationMenu()) }
