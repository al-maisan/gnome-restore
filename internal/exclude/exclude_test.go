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
	for _, c := range []string{"brave-browser", "org.gnome.Terminal", "Google-chrome", "äpp", "Tor Browser", "Mullvad VPN"} {
		if err := Valid(c); err != nil {
			t.Errorf("Valid(%q): %v", c, err)
		}
	}
	for _, c := range []string{"", " a", "a ", "a\tb", "a\nb", "#x", "a\x00b", "a\u00a0b", strings.Repeat("a", maxClass+1)} {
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
	os.WriteFile(p, []byte("slack\nbad\vname\n"), 0o644)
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
	if _, err := Add(p, []string{"bad\tname"}); err == nil {
		t.Fatal("invalid name added")
	}
	entries, _ := os.ReadDir(filepath.Dir(p))
	if len(entries) != 1 {
		t.Errorf("temp files left: %v", entries)
	}
}

func TestEditRefusesBrokenFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "exclude")
	os.WriteFile(p, []byte("bad\vname\n"), 0o644)
	if _, err := Add(p, []string{"slack"}); err == nil {
		t.Fatal("rewrote a file it cannot read")
	}
	data, _ := os.ReadFile(p)
	if string(data) != "bad\vname\n" {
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
	os.WriteFile(p, []byte("bad\vname\n"), 0o644)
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

func TestSpacesInNames(t *testing.T) {
	p := filepath.Join(t.TempDir(), "exclude")
	if _, err := Add(p, []string{"Tor Browser"}); err != nil {
		t.Fatal(err)
	}
	got, err := Load(p)
	if err != nil || !reflect.DeepEqual(got, []string{"Tor Browser"}) {
		t.Fatalf("got %v %v", got, err)
	}
	if removed, _ := Remove(p, []string{"Tor Browser"}); !reflect.DeepEqual(removed, []string{"Tor Browser"}) {
		t.Fatalf("remove: %v", removed)
	}
}

func TestSymlinkStaysSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "dotfiles", "exclude")
	os.MkdirAll(filepath.Dir(target), 0o755)
	os.WriteFile(target, []byte("slack\n"), 0o644)
	link := filepath.Join(dir, "config", "exclude")
	os.MkdirAll(filepath.Dir(link), 0o755)
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, err := Add(link, []string{"zoom"}); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("symlink replaced by a file")
	}
	if data, _ := os.ReadFile(target); string(data) != "slack\nzoom\n" {
		t.Fatalf("target: %q", data)
	}
}

// An edit by rename with the same size and mtime is still seen.
func TestWatcherSeesReplacedFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "exclude")
	os.WriteFile(p, []byte("aaaa\n"), 0o644)
	w := &Watcher{Path: p}
	if !w.Excluded()["aaaa"] {
		t.Fatal("not loaded")
	}
	fi, _ := os.Stat(p)
	other := filepath.Join(dir, "new")
	os.WriteFile(other, []byte("bbbb\n"), 0o644)
	os.Chtimes(other, fi.ModTime(), fi.ModTime())
	os.Rename(other, p)
	if !w.Excluded()["bbbb"] {
		t.Fatal("replaced file with the same size and mtime not seen")
	}
}
