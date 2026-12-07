// SPDX-License-Identifier: GPL-2.0-or-later

// Package state persists the saved window layout.
package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/al-maisan/gnome-restore/internal/window"
)

const (
	version = 1
	// MaxWindows caps what is loaded from disk.
	MaxWindows = 500
	maxBytes   = 4 << 20
)

// State is the on-disk content.
type State struct {
	Version int `json:"version"`
	// Session identifies the login session the layout was saved in (or
	// restored into); a restore runs only when it differs from the current one.
	Session string          `json:"session"`
	Windows []window.Window `json:"windows"`
}

// Store reads and writes the state file.
type Store struct{ Path string }

// DefaultPath is $XDG_STATE_HOME/gnome-restore/state.json.
func DefaultPath() (string, error) {
	dir := os.Getenv("XDG_STATE_HOME")
	if dir == "" || !filepath.IsAbs(dir) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(dir, "gnome-restore", "state.json"), nil
}

// Load returns the saved state. A missing file is an empty state; entries
// with invalid geometry are dropped.
func (s Store) Load() (State, error) {
	data, err := os.ReadFile(s.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return State{Version: version}, nil
	}
	if err != nil {
		return State{}, err
	}
	if len(data) > maxBytes {
		return State{}, fmt.Errorf("%s: larger than %d bytes", s.Path, maxBytes)
	}
	var st State
	if err := json.Unmarshal(data, &st); err != nil {
		return State{}, fmt.Errorf("%s: %w", s.Path, err)
	}
	if st.Version != version {
		return State{}, fmt.Errorf("%s: unsupported version %d", s.Path, st.Version)
	}
	valid := st.Windows[:0]
	for _, w := range st.Windows {
		if w.Class != "" && w.Geometry.Validate() == nil && len(valid) < MaxWindows {
			valid = append(valid, w)
		}
	}
	st.Windows = valid
	return st, nil
}

// Save writes the state atomically with mode 0600 (titles can be private).
func (s Store) Save(st State) error {
	st.Version = version
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.Path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".state-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if _, err := tmp.Write(data); err != nil {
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
	return os.Rename(tmp.Name(), s.Path)
}
