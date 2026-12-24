package manager

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jncss/goisam"
)

// Info is what is known about the whole file.
type Info struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	Free   int64  `json:"free"` // bytes inside that can be used again
	Pages  uint64 `json:"pages"`
	Page   int    `json:"page"` // its size
	Format int    `json:"format"`
}

// Info tells what there is to know about the file.
func (s *Service) Info(ctx context.Context) (i Info, err error) {
	err = s.use(ctx, func(_ context.Context, db *goisam.DB) error {
		st := db.Stats()
		i = Info{Path: s.path, Free: int64(st.FreePages+st.PendingPages) * int64(st.PageSize),
			Pages: uint64(st.NumPages), Page: int(st.PageSize), Format: int(st.Format)}
		fi, err := os.Stat(s.path)
		if err == nil {
			i.Size = fi.Size()
		}
		return err
	})
	return i, err
}

// Check reads the whole file to see that it is correct.
func (s *Service) Check(ctx context.Context) error {
	return s.use(ctx, func(ctx context.Context, db *goisam.DB) error { return db.CheckContext(ctx) })
}

// Backup makes a backup in a folder, and returns the name of the new file. It keeps
// the last ones, or all of them if keep is 0.
func (s *Service) Backup(ctx context.Context, dir string, keep int) (name string, err error) {
	if err := needed("dir", dir); err != nil {
		return "", err
	}
	if keep < 0 {
		return "", &Error{Message: tr("It is not a valid number"), Field: "keep"}
	}
	err = s.use(ctx, func(ctx context.Context, db *goisam.DB) error {
		path, err := db.BackupContext(ctx, dir, &goisam.BackupOptions{Keep: keep})
		name = filepath.Base(path)
		if err != nil && path != "" {
			return errors.New(tr("The backup %s is made, but the old ones could not be deleted: %s", name, explain(err).Error()))
		}
		return err
	})
	return name, err
}

// Sizes are those of a file before and after compacting it.
type Sizes struct {
	Before int64 `json:"before"`
	After  int64 `json:"after"`
}

// Compact copies the file to a new one, without free space, and checks the copy.
func (s *Service) Compact(ctx context.Context, path string) (z Sizes, err error) {
	if err := newFile(path); err != nil {
		return z, err
	}
	err = s.use(ctx, func(ctx context.Context, db *goisam.DB) error {
		before := db.Stats()
		after, err := compact(ctx, db, path)
		size := func(st goisam.Stats) int64 { return int64(st.NumPages) * int64(st.PageSize) }
		z = Sizes{size(before), size(after)}
		return err
	})
	return z, err
}

// compact copies a database to a new file, which it checks. If it is stopped, it
// leaves none.
func compact(ctx context.Context, db *goisam.DB, path string) (goisam.Stats, error) {
	if err := db.CopyToContext(ctx, path); err != nil {
		return goisam.Stats{}, err
	}
	// If the original had something wrong, so does the copy.
	made, err := goisam.Open(path, &goisam.Options{ReadOnly: true})
	if err != nil {
		return goisam.Stats{}, err
	}
	st := made.Stats()
	err = made.CheckContext(ctx)
	made.Close()
	if err != nil && ctx.Err() != nil { // it is not known whether it is correct
		os.Remove(path)
	}
	return st, err
}

// newFile checks the field of a form with a file that is going to be made.
func newFile(path string) error {
	if err := needed("file", path); err != nil {
		return err
	}
	return inField("file", mustBeNew(path))
}

// The readers and writers with a context stop when it does.
type ctxWriter struct {
	ctx context.Context
	w   io.Writer
}

func (w ctxWriter) Write(b []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	return w.w.Write(b)
}

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (r ctxReader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(b)
}

// Dump writes a table of the open file as JSON, or all of them if table is "".
func (s *Service) Dump(ctx context.Context, path, table string) error {
	if err := newFile(path); err != nil {
		return err
	}
	return s.use(ctx, func(ctx context.Context, db *goisam.DB) error {
		var names []string
		if table != "" {
			names = []string{table}
		}
		return dump(ctx, db, path, names)
	})
}

// DumpFile writes all the tables of a file that is not open as JSON.
func (s *Service) DumpFile(ctx context.Context, from, path string) error {
	if err := errors.Join(needed("from", from), newFile(path)); err != nil {
		return explain(err)
	}
	ctx, done := s.stoppable(ctx)
	defer done()
	db, _, err := openDB(from, false, true)
	if err != nil {
		return explain(err)
	}
	defer db.Close()
	return explain(dump(ctx, db, path, nil))
}

// dump writes some tables to a new file, or all of them if there are no names. If
// it cannot finish, it leaves none.
func dump(ctx context.Context, db *goisam.DB, path string, names []string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(ctxWriter{ctx, f})
	err = db.Dump(w, names...)
	err = errors.Join(err, w.Flush(), f.Close())
	if err != nil {
		os.Remove(path)
	}
	return err
}

// Loaded is what there was in a dump.
type Loaded struct {
	Tables  int `json:"tables"`
	Records int `json:"records"`
}

// Load adds what a dump has to the open file: all of it, or nothing.
func (s *Service) Load(ctx context.Context, from string) (l Loaded, err error) {
	if err := needed("from", from); err != nil {
		return l, err
	}
	err = s.use(ctx, func(ctx context.Context, db *goisam.DB) error {
		if s.fileRO {
			return errReadOnly()
		}
		l, err = load(ctx, from, db.Load)
		return err
	})
	s.forgetTimes()
	return l, err
}

// LoadNew makes a file with what there is in a dump.
func (s *Service) LoadNew(ctx context.Context, from, path string) (l Loaded, err error) {
	if err := errors.Join(needed("from", from), newFile(path)); err != nil {
		return l, explain(err)
	}
	ctx, done := s.stoppable(ctx)
	defer done()
	l, err = load(ctx, from, func(r io.Reader) (goisam.LoadStats, error) { return goisam.Load(path, r) })
	return l, explain(err)
}

func load(ctx context.Context, from string, f func(io.Reader) (goisam.LoadStats, error)) (Loaded, error) {
	in, err := os.Open(from)
	if err != nil {
		return Loaded{}, err
	}
	defer in.Close()
	st, err := f(ctxReader{ctx, in})
	return Loaded{int(st.Tables), int(st.Records)}, err
}

// Restore makes a file from a backup.
func (s *Service) Restore(ctx context.Context, from, path string) error {
	if err := errors.Join(needed("from", from), newFile(path)); err != nil {
		return explain(err)
	}
	ctx, done := s.stoppable(ctx)
	defer done()
	return explain(goisam.RestoreContext(ctx, from, path))
}

// Convert makes a file from one with the previous version of the format, which is
// not touched. goisam checks the new one before giving it its name.
func (s *Service) Convert(ctx context.Context, from, path string) error {
	if err := errors.Join(needed("from", from), newFile(path)); err != nil {
		return explain(err)
	}
	if err := s.mustBeOld(from); err != nil {
		return fieldError("from", err)
	}
	ctx, done := s.stoppable(ctx)
	defer done()
	return explain(goisam.UpgradeContext(ctx, from, path))
}

// mustBeOld returns an error if a file does not have to be converted, or cannot be.
func (s *Service) mustBeOld(path string) error {
	s.mu.RLock()
	open := s.isOpen(path)
	s.mu.RUnlock()
	if !open {
		db, err := goisam.Open(path, &goisam.Options{MustExist: true, ReadOnly: true})
		if isOld(err) {
			return nil
		}
		if err != nil {
			return err
		}
		db.Close()
	}
	return errors.New(tr("This file already has the current version of the format"))
}

// NameFor suggests a path that is free for a file made from another one.
func (s *Service) NameFor(path string) string {
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(path, ext) + "-new"
	for name, i := base+ext, 2; ; name, i = fmt.Sprint(base, i, ext), i+1 {
		if _, err := os.Lstat(name); err != nil {
			return name
		}
	}
}

// Choose asks for a file or a folder with a window of the system: kind is "open",
// "save" or "folder". now is what the form has, or "". It returns "" if the user
// cancels.
func (s *Service) Choose(kind, title, now string) (path string, err error) {
	if s.opts.Dialogs == nil {
		return "", &Error{Message: "there are no dialogs"}
	}
	dir, name := s.startDir(), ""
	if now != "" {
		dir, name = filepath.Dir(now), filepath.Base(now)
		if kind == "folder" {
			dir = now
		}
	}
	switch kind {
	case "open":
		path, err = s.opts.Dialogs.OpenFile(title, dir)
	case "save":
		path, err = s.opts.Dialogs.SaveFile(title, dir, name)
	case "folder":
		path, err = s.opts.Dialogs.Folder(title, dir)
	default:
		err = fmt.Errorf("unknown dialog %q", kind)
	}
	if err == nil && path != "" {
		s.state.Lock()
		defer s.state.Unlock()
		s.dir = path
		if kind != "folder" {
			s.dir = filepath.Dir(path)
		}
	}
	return path, explain(err)
}

// startDir is the folder where the windows to choose files start.
func (s *Service) startDir() string {
	s.state.Lock()
	dir := s.dir
	s.state.Unlock()
	if dir == "" && s.mu.TryRLock() { // a long operation is no reason to wait
		if s.path != "" {
			dir = filepath.Dir(s.path)
		}
		s.mu.RUnlock()
	}
	if dir == "" {
		dir, _ = os.UserHomeDir()
	}
	return dir
}

const maxRecent = 10

func (s *Service) recentFile() string { return filepath.Join(s.opts.Config, "recent.json") }

// Recent returns the last files that have been opened and still exist, the last one
// first.
func (s *Service) Recent() []string {
	return slices.DeleteFunc(s.readRecent(), func(p string) bool {
		_, err := os.Stat(p)
		return err != nil
	})
}

func (s *Service) readRecent() []string {
	list := []string{}
	if s.opts.Config != "" {
		if b, err := os.ReadFile(s.recentFile()); err == nil && json.Unmarshal(b, &list) != nil {
			list = []string{}
		}
	}
	return list
}

// addRecent puts a file at the start of the list. It is only a help: nothing is said
// if it cannot be saved.
func (s *Service) addRecent(path string) {
	if s.opts.Config == "" {
		return
	}
	list := slices.DeleteFunc(s.readRecent(), func(p string) bool { return p == path })
	list = slices.Insert(list, 0, path)
	b, err := json.MarshalIndent(list[:min(len(list), maxRecent)], "", "  ")
	if err == nil && os.MkdirAll(s.opts.Config, 0o700) == nil {
		os.WriteFile(s.recentFile(), b, 0o600)
	}
}
