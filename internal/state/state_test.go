// SPDX-License-Identifier: GPL-2.0-or-later

package state

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/al-maisan/gnome-restore/internal/window"
)

func TestSaveLoadRoundTrip(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "sub", "state.json")}
	want := State{Version: version, Session: "boot/42", Windows: []window.Window{
		{ID: "1", Class: "brave-browser", Title: "x", Seq: 3,
			Geometry: window.Geometry{Workspace: 2, X: 1, Y: 2, Width: 800, Height: 600, Maximized: true}},
	}}
	if err := s.Save(want); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	fi, err := os.Stat(s.Path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want 0600", fi.Mode().Perm())
	}
	entries, _ := os.ReadDir(filepath.Dir(s.Path))
	if len(entries) != 1 {
		t.Errorf("temp files left behind: %v", entries)
	}
}

func TestLoadMissing(t *testing.T) {
	st, err := Store{Path: filepath.Join(t.TempDir(), "none.json")}.Load()
	if err != nil || len(st.Windows) != 0 || st.Session != "" {
		t.Fatalf("got %+v, %v", st, err)
	}
}

func TestLoadRejectsBadFiles(t *testing.T) {
	for name, body := range map[string]string{
		"corrupt":     "{",
		"bad version": `{"version":99}`,
	} {
		p := filepath.Join(t.TempDir(), "state.json")
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := (Store{Path: p}).Load(); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestLoadDropsInvalidWindows(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state.json")
	body := `{"version":1,"windows":[
		{"wm_class":"a","width":100,"height":100},
		{"wm_class":"","width":100,"height":100},
		{"wm_class":"b","width":0,"height":100},
		{"wm_class":"c","workspace":999,"width":100,"height":100}]}`
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := Store{Path: p}.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Windows) != 1 || st.Windows[0].Class != "a" {
		t.Fatalf("got %+v", st.Windows)
	}
}

func TestDefaultPath(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "/x/state")
	if p, _ := DefaultPath(); p != "/x/state/gnome-restore/state.json" {
		t.Errorf("got %s", p)
	}
	t.Setenv("XDG_STATE_HOME", "relative")
	t.Setenv("HOME", "/home/u")
	if p, _ := DefaultPath(); p != "/home/u/.local/state/gnome-restore/state.json" {
		t.Errorf("got %s", p)
	}
}
