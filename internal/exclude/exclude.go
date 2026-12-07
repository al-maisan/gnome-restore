// SPDX-License-Identifier: GPL-2.0-or-later

// Package exclude keeps the apps (by wm_class) whose windows are never saved
// or restored. The list is a text file, one wm_class per line; '#' starts a
// comment line.
package exclude

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

const (
	maxClass = 256
	maxBytes = 1 << 20
)

// DefaultPath is $XDG_CONFIG_HOME/gnome-restore/exclude.
func DefaultPath() (string, error) {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" || !filepath.IsAbs(dir) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "gnome-restore", "exclude"), nil
}

// Valid checks a wm_class given on the command line or found in the file.
// Inner spaces are fine ("Tor Browser"); outer ones would not survive the
// trimming of file lines.
func Valid(class string) error {
	switch {
	case class == "":
		return errors.New("empty app name")
	case len(class) > maxClass:
		return fmt.Errorf("app name longer than %d bytes", maxClass)
	case strings.HasPrefix(class, "#"):
		return fmt.Errorf("app name %q starts with '#'", class)
	case strings.TrimSpace(class) != class:
		return fmt.Errorf("app name %q starts or ends with a space", class)
	}
	for _, r := range class {
		if unicode.IsControl(r) || r != ' ' && unicode.IsSpace(r) {
			return fmt.Errorf("app name %q has a control character", class)
		}
	}
	return nil
}

// Load returns the excluded classes in file order. A missing file is an
// empty list; an invalid line is an error, so a typo is not silently ignored.
func Load(path string) ([]string, error) {
	lines, err := readLines(path)
	if err != nil {
		return nil, err
	}
	var classes []string
	for i, l := range lines {
		c := strings.TrimSpace(l)
		if c == "" || strings.HasPrefix(c, "#") {
			continue
		}
		if err := Valid(c); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, i+1, err)
		}
		classes = append(classes, c)
	}
	return classes, nil
}

// Add appends the classes not yet listed and returns those it added.
func Add(path string, classes []string) ([]string, error) {
	return edit(path, classes, func(lines []string, have map[string]bool, c string) []string {
		if have[c] {
			return lines
		}
		have[c] = true
		return append(lines, c)
	})
}

// Remove deletes the classes' lines and returns those it removed.
func Remove(path string, classes []string) ([]string, error) {
	return edit(path, classes, func(lines []string, have map[string]bool, c string) []string {
		if !have[c] {
			return lines
		}
		delete(have, c)
		kept := lines[:0]
		for _, l := range lines {
			if strings.TrimSpace(l) != c {
				kept = append(kept, l)
			}
		}
		return kept
	})
}

// edit applies change for each class and writes the file if anything
// changed; comments and order are kept. It returns the classes changed.
func edit(path string, classes []string, change func([]string, map[string]bool, string) []string) ([]string, error) {
	for _, c := range classes {
		if err := Valid(c); err != nil {
			return nil, err
		}
	}
	if _, err := Load(path); err != nil {
		return nil, err // never rewrite a file we cannot read
	}
	lines, err := readLines(path)
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, l := range lines {
		have[strings.TrimSpace(l)] = true
	}
	var changed []string
	for _, c := range classes {
		n := len(lines)
		before := have[c]
		lines = change(lines, have, c)
		if have[c] != before || len(lines) != n {
			changed = append(changed, c)
		}
	}
	if len(changed) == 0 {
		return nil, nil
	}
	return changed, write(path, lines)
}

func readLines(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(data) > maxBytes {
		return nil, fmt.Errorf("%s: larger than %d bytes", path, maxBytes)
	}
	s := strings.TrimRight(string(data), "\n")
	if s == "" {
		return nil, nil
	}
	return strings.Split(s, "\n"), nil
}

// write replaces the file atomically. A symlinked list (dotfiles) stays a
// symlink: its target is replaced.
func write(path string, lines []string) error {
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".exclude-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	body := ""
	if len(lines) > 0 {
		body = strings.Join(lines, "\n") + "\n"
	}
	if _, err := tmp.WriteString(body); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Watcher re-reads the list when the file changes.
type Watcher struct {
	Path string
	// OnError is told about a list that cannot be read; the last good list
	// stays in use meanwhile.
	OnError func(error)

	seen    fs.FileInfo // nil: no file
	classes map[string]bool
	loaded  bool
}

// Excluded returns the current list.
func (w *Watcher) Excluded() map[string]bool {
	fi, err := os.Stat(w.Path)
	if err != nil {
		fi = nil
	}
	if w.loaded && unchanged(w.seen, fi) {
		return w.classes
	}
	classes, err := Load(w.Path)
	if err != nil {
		if w.OnError != nil {
			w.OnError(err)
		}
		if w.classes == nil {
			w.classes = map[string]bool{}
		}
		// retry on the next change only
	} else {
		w.classes = make(map[string]bool, len(classes))
		for _, c := range classes {
			w.classes[c] = true
		}
	}
	w.loaded, w.seen = true, fi
	return w.classes
}

// unchanged reports whether a and b (nil: no file) are the same version of
// the file: same file (an edit by rename makes a new one), mtime and size.
func unchanged(a, b fs.FileInfo) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return os.SameFile(a, b) && a.ModTime().Equal(b.ModTime()) && a.Size() == b.Size()
}
