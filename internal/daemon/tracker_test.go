// SPDX-License-Identifier: GPL-2.0-or-later

package daemon

import (
	"testing"
	"time"

	"github.com/al-maisan/gnome-restore/internal/window"
)

func TestTrackerSavesOnlyAfterSettle(t *testing.T) {
	tr := NewTracker(t0, nil)
	wins := []window.Window{win("a", "brave", "x", 1, 0), win("b", "slack", "y", 2, 1)}
	if _, ok := tr.Observe(t0, wins); ok {
		t.Fatal("saved before settle")
	}
	snap, ok := tr.Observe(t0.Add(tr.Settle), wins)
	if !ok || len(snap) != 2 {
		t.Fatalf("got %v %v", snap, ok)
	}
	if _, ok := tr.Observe(t0.Add(tr.Settle+time.Second), wins); ok {
		t.Fatal("saved unchanged layout again")
	}
}

func TestTrackerIgnoresShrinkingAtLogout(t *testing.T) {
	tr := NewTracker(t0, nil)
	all := []window.Window{win("a", "brave", "x", 1, 0), win("b", "brave", "y", 2, 3)}
	if _, ok := tr.Observe(t0.Add(tr.Settle), all); ok {
		t.Fatal("first observe resets settle timer; must not save")
	}
	tr.Observe(t0.Add(2*tr.Settle), all) // saved
	// apps quit one after another; daemon is stopped before things settle
	now := t0.Add(3 * tr.Settle)
	for i, set := range [][]window.Window{all[:1], nil} {
		if _, ok := tr.Observe(now.Add(time.Duration(i)*time.Second), set); ok {
			t.Fatalf("saved partial set %v", set)
		}
	}
}

func TestTrackerSavesMovesImmediatelyOnceSettled(t *testing.T) {
	tr := NewTracker(t0, nil)
	w := win("a", "brave", "x", 1, 0)
	tr.Observe(t0, []window.Window{w})
	tr.Observe(t0.Add(tr.Settle), []window.Window{w})
	w.Workspace = 4
	snap, ok := tr.Observe(t0.Add(tr.Settle+time.Second), []window.Window{w})
	if !ok || snap[0].Workspace != 4 {
		t.Fatalf("move not saved: %v %v", snap, ok)
	}
}

func TestTrackerRateLimitsTitleChanges(t *testing.T) {
	tr := NewTracker(t0, nil)
	w := win("a", "brave", "x", 1, 0)
	tr.Observe(t0, []window.Window{w})
	at := t0.Add(tr.Settle)
	tr.Observe(at, []window.Window{w})
	w.Title = "y"
	if _, ok := tr.Observe(at.Add(time.Second), []window.Window{w}); ok {
		t.Fatal("title change saved too soon")
	}
	if _, ok := tr.Observe(at.Add(tr.TitleInterval), []window.Window{w}); !ok {
		t.Fatal("title change never saved")
	}
}

func TestTrackerSavesNewLayoutOverOldOne(t *testing.T) {
	old := []window.Window{win("old", "brave", "x", 1, 0)}
	tr := NewTracker(t0, old)
	cur := []window.Window{win("new", "brave", "x", 1, 0)}
	tr.Observe(t0, cur)
	if _, ok := tr.Observe(t0.Add(tr.Settle), cur); !ok {
		t.Fatal("new session layout not saved")
	}
}

func TestTrackerDropsInvalidWindows(t *testing.T) {
	tr := NewTracker(t0, nil)
	bad := win("b", "brave", "x", 2, 0)
	bad.Width = 0
	wins := []window.Window{bad, win("a", "brave", "x", 1, 0)}
	tr.Observe(t0, wins)
	snap, ok := tr.Observe(t0.Add(tr.Settle), wins)
	if !ok || len(snap) != 1 || snap[0].ID != "a" {
		t.Fatalf("got %v %v", snap, ok)
	}
}

func TestTrackerNeverSavesEmptySet(t *testing.T) {
	tr := NewTracker(t0, []window.Window{win("a", "brave", "x", 1, 0)})
	tr.Observe(t0, nil)
	if snap, ok := tr.Observe(t0.Add(time.Hour), nil); ok {
		t.Fatalf("saved empty set: %v", snap)
	}
}
