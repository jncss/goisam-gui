// Package manager is the application without its window: the methods of Service are
// those that the interface calls. It knows nothing about Wails.
package manager

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jncss/goisam"
)

// Dialogs asks the user for files, with the windows of the system. All of them
// return "" if the user cancels.
type Dialogs interface {
	OpenFile(title, dir string) (string, error)
	SaveFile(title, dir, name string) (string, error)
	Folder(title, dir string) (string, error)
}

// Options are those of the command line.
type Options struct {
	File     string // to open at the start, or ""
	Lang     string // "" = that of the system
	ReadOnly bool
	Dialogs  Dialogs
	// Config is the folder for the settings and the list of recent files; with "" they
	// are not saved.
	Config string
	// ShowTheme changes the theme of what is not the page, or is nil.
	ShowTheme func(theme string)
	// Claude is the path of Claude Code, for the assistant; with "" it is looked for.
	Claude string
}

// Service has the open file. Its methods can be called at once: the ones that use
// the database share mu, and the ones that change which one is open do not.
//
// They keep no transaction open between calls. What the interface has seen of a
// record comes back as a version, to notice whether another program has changed it.
type Service struct {
	opts Options

	mu     sync.RWMutex
	db     *goisam.DB
	path   string
	fileRO bool

	state    sync.Mutex // for the ones below, and it is never held for long
	times    map[string]tableTimes
	stops    map[int]context.CancelFunc
	calls    int
	dir      string // where the last file was chosen
	settings settings

	chat *chat
}

// New returns the service, without any file open.
func New(o Options) *Service {
	lang := o.Lang
	if lang == "" {
		lang = environmentLanguage()
	}
	setLanguage(lang)
	s := &Service{opts: o, times: map[string]tableTimes{}, stops: map[int]context.CancelFunc{}, chat: newChat()}
	s.readSettings()
	return s
}

// ServiceShutdown closes the file. Wails calls it at the end.
func (s *Service) ServiceShutdown() error { return s.Close() }

// Start is what the interface needs to begin.
type Start struct {
	Lang     string            `json:"lang"`
	Texts    map[string]string `json:"texts"`
	Theme    string            `json:"theme"`
	ReadOnly bool              `json:"readOnly"`
	File     string            `json:"file"`
	MaxName  int               `json:"maxName"`
	Version  string            `json:"version"` // of the application
	Goisam   string            `json:"goisam"`  // that of goisam
}

// Start tells the interface how to begin. locale is the language of the web view,
// for the systems where the environment does not tell it.
func (s *Service) Start(locale string) Start {
	lang := s.opts.Lang
	if lang == "" {
		lang = environmentLanguage()
	}
	if lang == "" {
		lang = shortLanguage(locale)
	}
	setLanguage(lang)
	mine, lib := Versions()
	return Start{Version: mine, Goisam: lib, Lang: lang, Texts: languages[lang], Theme: s.Theme(), ReadOnly: s.opts.ReadOnly, File: s.opts.File, MaxName: goisam.MaxName}
}

// stoppable returns a context that Stop also ends.
func (s *Service) stoppable(ctx context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	s.state.Lock()
	defer s.state.Unlock()
	s.calls++
	id := s.calls
	s.stops[id] = cancel
	return ctx, func() {
		cancel()
		s.state.Lock()
		defer s.state.Unlock()
		delete(s.stops, id)
	}
}

// Stop stops what is going on, if it can be. The calls return the error themselves:
// one that was already saving ends well.
func (s *Service) Stop() {
	s.state.Lock()
	defer s.state.Unlock()
	for _, cancel := range s.stops {
		cancel()
	}
}

// use calls f with the open database, which cannot be closed meanwhile.
func (s *Service) use(ctx context.Context, f func(ctx context.Context, db *goisam.DB) error) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.db == nil {
		return explain(errors.New(tr("There is no file open")))
	}
	ctx, done := s.stoppable(ctx)
	defer done()
	return explain(f(ctx, s.db))
}

func (s *Service) view(ctx context.Context, f func(tx *goisam.Tx) error) error {
	return s.use(ctx, func(ctx context.Context, db *goisam.DB) error { return db.ViewContext(ctx, f) })
}

func (s *Service) update(ctx context.Context, f func(tx *goisam.Tx) error) error {
	return s.use(ctx, func(ctx context.Context, db *goisam.DB) error {
		if s.fileRO {
			return errReadOnly()
		}
		return db.UpdateContext(ctx, f)
	})
}

// Opened is the file that is open.
type Opened struct {
	Path     string `json:"path"`
	Name     string `json:"name"`
	ReadOnly bool   `json:"readOnly"`
}

// Open opens a database, or makes a new one. If there was one open it is closed, but
// only when the new one is right.
func (s *Service) Open(path string, create bool) (Opened, error) {
	o, err := s.open(path, create)
	if err == nil {
		s.ForgetChat() // it was about the other file
	}
	return o, explain(err)
}

func (s *Service) open(path string, create bool) (o Opened, err error) {
	if path, err = filepath.Abs(path); err != nil {
		return o, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.isOpen(path) {
		return o, errors.New(tr("This file is already open"))
	}
	if create {
		if s.opts.ReadOnly {
			return o, errReadOnly()
		}
		if err := mustBeNew(path); err != nil {
			return o, err
		}
	}
	db, readOnly, err := openDB(path, create, s.opts.ReadOnly)
	if err != nil {
		return o, err
	}
	if err := s.close(); err != nil {
		db.Close()
		return o, err
	}
	s.db, s.path, s.fileRO = db, path, readOnly
	s.forgetTimes()
	s.addRecent(path)
	return Opened{Path: path, Name: filepath.Base(path), ReadOnly: readOnly}, nil
}

// Close closes the file, if there is one open.
func (s *Service) Close() error {
	s.ForgetChat()
	s.mu.Lock()
	defer s.mu.Unlock()
	return explain(s.close())
}

func (s *Service) close() error {
	if s.db == nil {
		return nil
	}
	err := s.db.Close()
	if errors.Is(err, goisam.ErrBusy) {
		return err // it is still open
	}
	s.db, s.path, s.fileRO = nil, "", false
	return err
}

// isOpen tells whether path is the file that is open now.
func (s *Service) isOpen(path string) bool {
	if s.db == nil {
		return false
	}
	old, err := os.Stat(s.path)
	if err != nil {
		return false
	}
	now, err := os.Stat(path)
	return err == nil && os.SameFile(old, now)
}

// openDB opens a file in the best way that it can be, and tells whether it is only
// for reading.
func openDB(path string, create, readOnly bool) (db *goisam.DB, ro bool, err error) {
	// Shared lets the programs that also ask for it work meanwhile.
	opts := goisam.Options{MustExist: !create, Shared: true, ReadOnly: readOnly, BusyTimeout: 5 * time.Second}
	db, err = goisam.Open(path, &opts)
	if errors.Is(err, goisam.ErrNoShared) {
		opts.Shared = false
		db, err = goisam.Open(path, &opts)
	}
	if denied(err) && !create { // it may still be possible to read it
		opts.ReadOnly = true
		if db, err = goisam.Open(path, &opts); denied(err) {
			opts.Shared = false // this needs to write in the folder
			db, err = goisam.Open(path, &opts)
		}
	}
	return db, opts.ReadOnly, err
}

func denied(err error) bool {
	return errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EROFS)
}

func mustBeNew(path string) error {
	if _, err := os.Lstat(path); err == nil {
		return errors.New(tr("The file already exists: choose another name"))
	}
	return nil
}

// Error is an error for the user. The interface gets it whole.
type Error struct {
	Message string `json:"message"`
	Field   string `json:"field,omitempty"` // the one of the form that has to be changed
	Code    string `json:"code,omitempty"`
}

func (e *Error) Error() string { return e.Message }

// The codes of the errors that the interface does something with.
const (
	codeOld     = "old"     // the file has to be converted
	codeStopped = "stopped" // by the user
	codeGone    = "gone"    // what was shown no longer exists
	codeLogin   = "login"   // the user has to sign in to Claude Code
)

// fieldError is an error in what has been written in a field of a form.
func fieldError(field string, err error) error {
	return &Error{Message: explain(err).Error(), Field: field}
}

func errReadOnly() error { return errors.New(tr("The file is open only for reading")) }

// isOld tells whether a file could not be opened because it has the previous
// version of the format, the only one that goisam converts. ErrVersion is also for
// those before it and for the newer ones: only the text tells them apart.
func isOld(err error) bool {
	return errors.Is(err, goisam.ErrVersion) && strings.Contains(err.Error(), "goisam upgrade")
}

// explain returns an error with a text for the user, as an *Error.
func explain(err error) error {
	if err == nil {
		return nil
	}
	var done *Error
	if errors.As(err, &done) {
		return done
	}
	var c *goisam.ConflictError
	if errors.As(err, &c) {
		if e := explainConflict(c); e != nil {
			return e
		}
	}
	for _, k := range []struct {
		is         bool
		text, code string
	}{
		{errors.Is(err, context.Canceled), tr("Stopped"), codeStopped},
		{isOld(err), tr("The file has the previous version of the format: convert it first"), codeOld},
		{errors.Is(err, goisam.ErrVersion) && strings.Contains(err.Error(), "goisam dump"),
			tr("The file is too old to be converted: dump it with the goisam that made it, and load the dump here"), ""},
		{errors.Is(err, goisam.ErrVersion), tr("The file is of a newer version of goisam: update goisam-gui"), ""},
		{errors.Is(err, fs.ErrNotExist), tr("The file does not exist"), ""},
		{errors.Is(err, fs.ErrExist), tr("The file already exists: choose another name"), ""},
		{errors.Is(err, fs.ErrPermission), tr("There is no permission for this file or folder"), ""},
		{errors.Is(err, goisam.ErrLocked), tr("Another program has the file open, and not in shared mode"), ""},
		{errors.Is(err, goisam.ErrBusy), tr("Another program is writing: try again later"), ""},
		{errors.Is(err, goisam.ErrNotFound), tr("The record no longer exists"), codeGone},
		{errors.Is(err, goisam.ErrNoTable), tr("The table no longer exists"), codeGone},
		{errors.Is(err, goisam.ErrTableExists), tr("There is already a table with this name"), ""},
		{errors.Is(err, goisam.ErrIndexExists), tr("There is already an index with this name"), ""},
	} {
		if k.is {
			return &Error{Message: k.text, Code: k.code}
		}
	}
	return &Error{Message: firstUpper(clean(strings.TrimPrefix(err.Error(), "goisam: ")))}
}

func explainConflict(c *goisam.ConflictError) *Error {
	var values []string
	for _, v := range c.Values {
		values = append(values, short(v, false, 40))
	}
	where := c.Table + "." + strings.Join(c.Fields, ",")
	value := strings.Join(values, ", ")
	switch {
	case errors.Is(c.Err, goisam.ErrDuplicate):
		return &Error{Message: tr("There is already a record in %s with %s", where, value)}
	case errors.Is(c.Err, goisam.ErrNoRef):
		return &Error{Message: tr("%s refers to a record of %s that does not exist: %s", where, c.Ref, value)}
	case errors.Is(c.Err, goisam.ErrInUse) && len(values) > 0:
		return &Error{Message: tr("It is in use: %s refers to %s", where, value)}
	case errors.Is(c.Err, goisam.ErrInUse):
		return &Error{Message: tr("It is in use: %s refers to this table", where)}
	}
	return nil
}

func firstUpper(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return strings.ToUpper(string(r[:1])) + string(r[1:])
}

// tableTimes are the fields of a table that are shown as dates.
type tableTimes struct {
	fields []goisam.Field // those that the table had
	times  []bool
}

// timesOf tells which fields of a table are shown as dates. The first time, and if
// the fields change, it looks at the table.
func (s *Service) timesOf(t *goisam.Table, d goisam.Def) ([]bool, error) {
	s.state.Lock()
	known, ok := s.times[d.Name]
	s.state.Unlock()
	if ok && sameFields(known.fields, d.Fields) {
		return known.times, nil
	}
	times, err := timeFields(t, d)
	if err != nil {
		return nil, err
	}
	s.state.Lock()
	defer s.state.Unlock()
	s.times[d.Name] = tableTimes{d.Fields, times}
	return times, nil
}

func (s *Service) forgetTimes() {
	s.state.Lock()
	defer s.state.Unlock()
	clear(s.times)
}

func sameFields(a, b []goisam.Field) bool {
	return slices.EqualFunc(a, b, func(x, y goisam.Field) bool { return x.Name == y.Name && x.Kind == y.Kind && x.Time == y.Time })
}

// openTable opens a table with its definition and the fields that are dates.
func (s *Service) openTable(tx *goisam.Tx, name string) (t *goisam.Table, d goisam.Def, times []bool, err error) {
	if t, err = tx.Table(name); err != nil {
		return
	}
	if d, err = t.Def(); err != nil {
		return
	}
	times, err = s.timesOf(t, d)
	return
}
