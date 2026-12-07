// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/al-maisan/gnome-restore/internal/window"
)

type result struct {
	code           int
	stdout, stderr string
}

func runCmd(t *testing.T, path string, wins []window.Window, listErr error, args ...string) result {
	t.Helper()
	var out, errOut bytes.Buffer
	e := env{stdout: &out, stderr: &errOut, excludePath: path,
		list: func(context.Context) (window.Snapshot, error) { return window.Snapshot{Windows: wins}, listErr }}
	code := command(args[0], args[1:], e)
	return result{code, out.String(), errOut.String()}
}

func TestExcludeInclude(t *testing.T) {
	p := filepath.Join(t.TempDir(), "gnome-restore", "exclude")
	if r := runCmd(t, p, nil, nil, "exclude"); r.code != 0 || r.stdout != "" {
		t.Fatalf("empty list: %+v", r)
	}
	r := runCmd(t, p, nil, nil, "exclude", "slack", "brave-browser", "slack")
	if r.code != 0 || r.stdout != "excluded: slack\nexcluded: brave-browser\n" {
		t.Fatalf("exclude: %+v", r)
	}
	if r := runCmd(t, p, nil, nil, "exclude", "slack"); r.stdout != "already excluded: slack\n" {
		t.Fatalf("again: %+v", r)
	}
	if r := runCmd(t, p, nil, nil, "exclude"); r.stdout != "slack\nbrave-browser\n" {
		t.Fatalf("list: %+v", r)
	}
	if r := runCmd(t, p, nil, nil, "include", "slack", "nope"); r.code != 0 || r.stdout != "included: slack\nnot excluded: nope\n" {
		t.Fatalf("include: %+v", r)
	}
	if data, _ := os.ReadFile(p); string(data) != "brave-browser\n" {
		t.Fatalf("file: %q", data)
	}
}

func TestCommandErrors(t *testing.T) {
	p := filepath.Join(t.TempDir(), "exclude")
	for _, c := range []struct {
		args []string
		code int
		msg  string
	}{
		{[]string{"exclude", "bad\tname"}, 1, "control character"},
		{[]string{"exclude", " padded"}, 1, "starts or ends with a space"},
		{[]string{"include"}, 2, "needs at least one app"},
		{[]string{"windows", "x"}, 2, "takes no arguments"},
		{[]string{"bogus"}, 2, `unknown command "bogus"`},
	} {
		r := runCmd(t, p, nil, nil, c.args...)
		if r.code != c.code || !strings.Contains(r.stderr, c.msg) {
			t.Errorf("%v: %+v", c.args, r)
		}
	}
	if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
		t.Error("a failed command wrote the list")
	}
	if r := runCmd(t, p, nil, nil, "help"); r.code != 0 || !strings.Contains(r.stdout, "exclude") || r.stderr != "" {
		t.Errorf("help: %+v", r)
	}
}

func TestWindows(t *testing.T) {
	p := filepath.Join(t.TempDir(), "exclude")
	os.WriteFile(p, []byte("slack\nzoom\n"), 0o644)
	wins := []window.Window{{Class: "brave-browser"}, {Class: "slack"}, {Class: "brave-browser"}}
	r := runCmd(t, p, wins, nil, "windows")
	want := "APP            WINDOWS  \n" +
		"brave-browser  2        \n" +
		"slack          1        excluded\n" +
		"zoom           0        excluded\n"
	if r.code != 0 || r.stdout != want {
		t.Fatalf("got %+v\nwant\n%s", r, want)
	}
	r = runCmd(t, p, nil, errors.New("no such name"), "windows")
	if r.code != 1 || !strings.Contains(r.stderr, "log out and back in once") {
		t.Fatalf("no extension: %+v", r)
	}
}

func TestShow(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"brave-browser", "brave-browser"},
		{"Tor Browser", "Tor Browser"},
		{"Ünïcode", "Ünïcode"},
		{"evil\x1b]0;pwned\x07", `"evil\x1b]0;pwned\a"`},
		{"rtl\u202eexe", `"rtl\u202eexe"`},
		{"nb\u00a0space", `"nb\u00a0space"`},
		{" padded", `" padded"`},
		{"#hash", `"#hash"`},
		{"", `""`},
		{"bad\xffutf8", `"bad\xffutf8"`},
	} {
		if got := show(c.in); got != c.want {
			t.Errorf("show(%q) = %s, want %s", c.in, got, c.want)
		}
	}
}

func TestOutputQuotesOddNames(t *testing.T) {
	p := filepath.Join(t.TempDir(), "exclude")
	os.WriteFile(p, []byte("rtl\u202eexe\n"), 0o644)
	r := runCmd(t, p, []window.Window{{Class: "evil\x1b[2J"}}, nil, "windows")
	if r.code != 0 || strings.ContainsAny(r.stdout, "\x1b\u202e") ||
		!strings.Contains(r.stdout, `"evil\x1b[2J"`) || !strings.Contains(r.stdout, `"rtl\u202eexe"`) {
		t.Fatalf("windows: %+v", r)
	}
	if r := runCmd(t, p, nil, nil, "exclude"); r.stdout != "\"rtl\\u202eexe\"\n" {
		t.Fatalf("exclude list: %+v", r)
	}
	if r := runCmd(t, p, nil, nil, "include", "rtl\u202eexe", "x\u202e"); r.stdout != "included: \"rtl\\u202eexe\"\nnot excluded: \"x\\u202e\"\n" {
		t.Fatalf("include: %+v", r)
	}
	if r := runCmd(t, p, nil, nil, "exclude", "bad\x1bname"); r.code != 1 || strings.Contains(r.stderr, "\x1b") {
		t.Fatalf("error: %+v", r)
	}
}
