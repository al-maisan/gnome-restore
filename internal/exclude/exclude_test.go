// SPDX-License-Identifier: GPL-2.0-or-later

package exclude

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestValid(t *testing.T) {
	for _, c := range []string{"brave-browser", "org.gnome.Terminal", "Google-chrome", "äpp"} {
		if err := Valid(c); err != nil {
			t.Errorf("Valid(%q): %v", c, err)
		}
	}
	for _, c := range []string{"", "a b", "a\tb", "a\nb", "#x", "a\x00b", strings.Repeat("a", maxClass+1)} {
		if Valid(c) == nil {
			t.Errorf("Valid(%q) accepted", c)
		}
	}
}

func TestLoad(t *testing.T) {
	p := filepath.Join(t.TempDir(), "exclude")
	if got, err := Load(p); err != nil || got != nil {
		t.Fatalf("missing file: %v %v", got, err)
	}
	os.WriteFile(p, []byte("# apps I arrange by hand\n\n  slack  \nbrave-browser\n"), 0o644)
	got, err := Load(p)
	if err != nil || !reflect.DeepEqual(got, []string{"slack", "brave-browser"}) {
		t.Fatalf("got %v %v", got, err)
	}
	os.WriteFile(p, []byte("slack\nbad name\n"), 0o644)
	if _, err := Load(p); err == nil || !strings.Contains(err.Error(), ":2:") {
		t.Fatalf("invalid line: %v", err)
	}
}

func TestAddRemove(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "exclude")
	added, err := Add(p, []string{"slack", "brave-browser", "slack"})
	if err != nil || !reflect.DeepEqual(added, []string{"slack", "brave-browser"}) {
		t.Fatalf("add: %v %v", added, err)
	}
	if added, _ := Add(p, []string{"slack"}); added != nil {
		t.Fatalf("added again: %v", added)
	}
	// comments survive edits
	data, _ := os.ReadFile(p)
	os.WriteFile(p, append([]byte("# keep me\n"), data...), 0o644)
	removed, err := Remove(p, []string{"slack", "nope"})
	if err != nil || !reflect.DeepEqual(removed, []string{"slack"}) {
		t.Fatalf("remove: %v %v", removed, err)
	}
	data, _ = os.ReadFile(p)
	if string(data) != "# keep me\nbrave-browser\n" {
		t.Fatalf("file: %q", data)
	}
	fi, _ := os.Stat(p)
	if fi.Mode().Perm() != 0o644 {
		t.Errorf("mode %v", fi.Mode().Perm())
	}
	if _, err := Add(p, []string{"bad name"}); err == nil {
		t.Fatal("invalid name added")
	}
	entries, _ := os.ReadDir(filepath.Dir(p))
	if len(entries) != 1 {
		t.Errorf("temp files left: %v", entries)
	}
}

func TestEditRefusesBrokenFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "exclude")
	os.WriteFile(p, []byte("bad name\n"), 0o644)
	if _, err := Add(p, []string{"slack"}); err == nil {
		t.Fatal("rewrote a file it cannot read")
	}
	data, _ := os.ReadFile(p)
	if string(data) != "bad name\n" {
		t.Fatalf("file changed: %q", data)
	}
}

func TestWatcher(t *testing.T) {
	p := filepath.Join(t.TempDir(), "exclude")
	var errs []error
	w := &Watcher{Path: p, OnError: func(err error) { errs = append(errs, err) }}
	if len(w.Excluded()) != 0 {
		t.Fatal("missing file not empty")
	}
	Add(p, []string{"slack"})
	if !w.Excluded()["slack"] {
		t.Fatal("change not seen")
	}
	// a broken edit keeps the last good list and is reported once
	time.Sleep(10 * time.Millisecond)
	os.WriteFile(p, []byte("bad name\n"), 0o644)
	first, second := w.Excluded(), w.Excluded() // the second call must not report again
	if !first["slack"] || !second["slack"] || len(errs) != 1 {
		t.Fatalf("broken file: %v, errors %v", second, errs)
	}
	os.Remove(p)
	if len(w.Excluded()) != 0 {
		t.Fatal("removed file not empty")
	}
}

func TestDefaultPath(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/x/config")
	if p, _ := DefaultPath(); p != "/x/config/gnome-restore/exclude" {
		t.Errorf("got %s", p)
	}
	t.Setenv("XDG_CONFIG_HOME", "rel")
	t.Setenv("HOME", "/home/u")
	if p, _ := DefaultPath(); p != "/home/u/.config/gnome-restore/exclude" {
		t.Errorf("got %s", p)
	}
}
