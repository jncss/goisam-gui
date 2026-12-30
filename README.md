# goisam-gui

**English** · [Català](README.ca.md)

Desktop application to manage [goisam](https://github.com/jncss/goisam) databases: it opens any
file, without knowing its Go structs. It is made with [Wails](https://wails.io). For the terminal
there is [goisam-tui](https://github.com/jncss/goisam-tui), which does the same.

![The records of a table, only those of a customer, with the whole of one at the side](docs/records-en.png)

- **Records**: browse tables of any size, filter by any field, sort by any index, add, edit, copy
  and delete, and follow the references between tables in both directions.
- **Structure**: make, rename, empty and delete tables; add, rename and delete fields and indexes;
  set references.
- **File**: check, back up, restore and compact; dump to JSON and load it; convert the files of the
  previous version of the format.
- **Assistant**: ask Claude about the data, or for Go code that works with them, with your own
  subscription.

## Installation

It needs Go 1.26 or later. The interface is inside the program: Node is not needed.

```bash
git clone https://github.com/jncss/goisam-gui
cd goisam-gui
make            # or make install; on Linux, make desktop puts it in ~/.local/bin and in the menu
```

| System | What else it needs |
|---|---|
| Linux | GTK 4 and WebKitGTK 6 |
| macOS | The Xcode command line tools |
| Windows | WebView2, which Windows 11 already has |

On Linux, `make` uses cgo if the development packages are installed (`gtk4-devel webkitgtk6.0-devel`
on Fedora, `libgtk-4-dev libwebkitgtk-6.0-dev` on Debian and Ubuntu). If they are not, it builds with
the `purego` tag, which only needs the libraries themselves. Wails still calls it experimental;
`make CGO=1` or `make CGO=0` chooses one.

Without make: `go build -tags production .`, or
`CGO_ENABLED=0 go build -tags production,purego .`

```
goisam-gui [-ro] [-lang en|ca] [file]
goisam-gui -version
```

| Option | |
|---|---|
| `-ro` | Open the file only for reading |
| `-lang` | `en` or `ca`. By default, the language of the system if it is one of them |
| `-version` | Tell the version of the application and that of goisam. They are also in the first screen and in the information of the file |

## The assistant

Ask in your language: “which customers have bought nothing this year?”, “write a program that exports
the invoices to CSV”. It looks at the structure, filters, adds up and groups by itself, and shows what it
has read. The code comes from the real tables and from the guide of goisam, and can be copied or saved.

It works with [Claude Code](https://claude.com/claude-code), the program of Anthropic, and the account
that you have signed in to there: a subscription to Claude is enough, and what you ask counts towards its
limits. There is nothing to configure here. It is looked for in the `PATH`, in the usual folders and in the
extension for VS Code, which brings its own. If you have not signed in, `claude auth login` does it.

- **It cannot change the file**, run commands or read other files: it only has three tools, to see the
  structure, to query and to read the guide. The programs that it writes are not run: read them first.
- **The records that it reads are sent to Anthropic.** Until you ask something, nothing is. Claude Code
  also keeps the conversations in this computer, in its folder.
- **The keys of the API are not used**, even if `ANTHROPIC_API_KEY` is set, so that nothing is paid by use
  without wanting to.
- It can be wrong. Each answer shows what it asked the database for.

## Keys

| | |
|---|---|
| `↑` `↓` `PgUp` `PgDn` `Home` `End` | Walk the records |
| `←` `→` | Select a field |
| `Enter`, or a double click | Edit the record |
| `Ctrl+N` | Add a record |
| `Del` | Delete it |
| `Ctrl+C` | Copy the value |
| `Ctrl+F` | Filter by the selected field; filters can be added up |
| `Alt+←` | Go back to what was shown before |
| `F5` | Read the data again |
| `Ctrl+O` | Open a file |
| `Ctrl+I` | Ask the assistant |

On macOS, `Cmd` also works in place of `Ctrl`. The right button shows what can be done with a value, a
field or a table. A click on the name of a field sorts by it, if there is an index that begins with it.

## Good to know

- **Other programs.** The file is opened in
  [shared mode](https://github.com/jncss/goisam/blob/master/docs/en/07-file.md), so programs that
  also use `Options.Shared` can work at the same time. If a program has it open without `Shared`, it
  cannot be opened here, and the other way round. A `-readers` file stays next to the database.
- **Changes are saved at once**, each one in its transaction. If another program has changed a record
  since it was shown, it is not overwritten or deleted.
- **There is no undo.** To empty or delete a table, or delete a field, its name has to be typed.
- **New files never replace others**, whatever the window to choose them says.
- **`Validate` is not called**: the rules that a program has in its Go structs are not known here.
- **Dates** are in UTC. goisam stores them as `int64`, and since 0.18 the file marks which fields are
  dates. Those without the mark are shown as dates if all their values look like one. The right button
  on the name of a field only changes how it is shown. The mark, which other programs also see, is
  changed in the structure; if a Go program opens the table with a struct, it goes back to what the
  struct says.
- **The long operations** can be stopped. Those that make a file leave none halfway.
- The primary key of a record cannot be edited: make a copy and delete the old one.
- New tables have a key of one field. Those with composite keys can be used, but not made here.
- **The theme** is that of the system, light or dark. The button with a moon changes it. On Windows and
  macOS, the title bar does not change until the next time that the application is opened.
- The theme and the list of recent files are in the configuration folder of the user, in
  `goisam-gui/settings.json` and `goisam-gui/recent.json`.

## How it is made

`internal/manager` has all that the application does, in Go and without Wails, with its tests. `ui` is
the page of the window: JavaScript modules that the browser reads as they are. `main.go` joins them.

The assistant runs `claude -p`, and gives it the tools with a server of the Model Context Protocol that only
listens on this computer, with a token, while it answers. `internal/manager/guide` is a copy of the guide of
goisam: after changing its version in `go.mod`, `make guide` copies it again.

`make check` does the checks of the CI, and `make help` shows the rest.

## License

[MIT](LICENSE)
