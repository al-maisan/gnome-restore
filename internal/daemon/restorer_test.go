// SPDX-License-Identifier: GPL-2.0-or-later

package daemon

import (
	"testing"
	"time"

	"github.com/al-maisan/gnome-restore/internal/window"
)

var t0 = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

func win(id, class, title string, seq uint64, ws int) window.Window {
	return window.Window{ID: id, Class: class, Title: title, Seq: seq,
		Geometry: window.Geometry{Workspace: ws, X: 10 * ws, Y: 10, Width: 800, Height: 600}}
}

func targets(as []Assignment) map[string]int {
	m := map[string]int{}
	for _, a := range as {
		m[a.ID] = a.Geometry.Workspace
	}
	return m
}

func TestRestorerMatchesByTitle(t *testing.T) {
	r := NewRestorer([]window.Window{
		win("old1", "brave", "Mail - Inbox (2)", 1, 0),
		win("old2", "brave", "GitHub - Pull requests", 2, 3),
	})
	// new windows come up in a different order and slightly changed titles
	got := targets(r.Step(t0, []window.Window{
		win("a", "brave", "GitHub - Pull request", 5, 0),
		win("b", "brave", "Mail - Inbox (3)", 6, 0),
	}))
	if got["a"] != 3 || got["b"] != 0 || len(got) != 2 {
		t.Fatalf("got %v", got)
	}
}

func TestRestorerFallsBackAfterWait(t *testing.T) {
	r := NewRestorer([]window.Window{
		win("old1", "org.gnome.Terminal", "kuma@host: ~", 1, 1),
		win("old2", "org.gnome.Terminal", "vim notes", 2, 4),
	})
	wins := []window.Window{
		win("t1", "org.gnome.Terminal", "Terminal", 10, 0),
		win("t2", "org.gnome.Terminal", "Terminal", 11, 0),
	}
	if as := r.Step(t0, wins); len(as) != 0 {
		t.Fatalf("assigned before Wait: %v", as)
	}
	got := targets(r.Step(t0.Add(r.Wait), wins))
	// no title match: creation order decides
	if got["t1"] != 1 || got["t2"] != 4 {
		t.Fatalf("got %v", got)
	}
	if r.Pending("org.gnome.Terminal") != 0 {
		t.Fatal("slots left")
	}
}

func TestRestorerIgnoresUnknownAndUnsizedWindows(t *testing.T) {
	r := NewRestorer([]window.Window{win("old", "brave", "x", 1, 2)})
	unsized := win("u", "brave", "x", 3, 0)
	unsized.Width, unsized.Height = 0, 0
	as := r.Step(t0, []window.Window{win("f", "firefox", "x", 2, 0), unsized})
	if len(as) != 0 {
		t.Fatalf("got %v", as)
	}
	// once drawn it is placed
	if got := targets(r.Step(t0.Add(time.Second), []window.Window{win("u", "brave", "x", 3, 0)})); got["u"] != 2 {
		t.Fatalf("got %v", got)
	}
}

func TestRestorerRetriesUntilPlaced(t *testing.T) {
	r := NewRestorer([]window.Window{win("old", "slack", "Slack", 1, 2)})
	w := win("s", "slack", "Slack", 1, 0)
	if len(r.Step(t0, []window.Window{w})) != 1 {
		t.Fatal("not assigned")
	}
	if r.Done() {
		t.Fatal("done before verification")
	}
	// too early for a retry
	if as := r.Step(t0.Add(100*time.Millisecond), []window.Window{w}); len(as) != 0 {
		t.Fatalf("early retry: %v", as)
	}
	// still not moved: retried until MaxAttempts
	n := 0
	for i := 1; i <= 5; i++ {
		n += len(r.Step(t0.Add(time.Duration(i)*time.Second), []window.Window{w}))
	}
	if n != r.MaxAttempts-1 || !r.Done() {
		t.Fatalf("retries %d, done %v", n, r.Done())
	}
}

func TestRestorerStopsVerifyingWhenPlaced(t *testing.T) {
	r := NewRestorer([]window.Window{win("old", "slack", "Slack", 1, 2)})
	r.Step(t0, []window.Window{win("s", "slack", "Slack", 1, 0)})
	if as := r.Step(t0.Add(time.Second), []window.Window{win("s", "slack", "Slack", 1, 2)}); len(as) != 0 || !r.Done() {
		t.Fatalf("got %v, done %v", as, r.Done())
	}
}

func TestRestorerExtraWindowsBeyondSlots(t *testing.T) {
	r := NewRestorer([]window.Window{win("old", "brave", "a", 1, 2)})
	got := targets(r.Step(t0.Add(time.Hour), []window.Window{
		win("x", "brave", "a", 1, 0),
		win("y", "brave", "b", 2, 0),
	}))
	if len(got) != 1 || got["x"] != 2 {
		t.Fatalf("got %v", got)
	}
	// y never gets a slot and is not re-examined
	if as := r.Step(t0.Add(2*time.Hour), []window.Window{win("x", "brave", "a", 1, 2), win("y", "brave", "b", 2, 0)}); len(as) != 0 {
		t.Fatalf("got %v", as)
	}
}
