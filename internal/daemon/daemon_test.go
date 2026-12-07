// SPDX-License-Identifier: GPL-2.0-or-later

package daemon

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/al-maisan/gnome-restore/internal/shell"
	"github.com/al-maisan/gnome-restore/internal/state"
	"github.com/al-maisan/gnome-restore/internal/window"
)

type fakeShell struct {
	mu     sync.Mutex
	wins   []window.Window
	placed map[string]window.Geometry
	listOK bool
}

func (f *fakeShell) Ready(context.Context) (bool, error) { return true, nil }

func (f *fakeShell) List(context.Context) (window.Snapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.listOK {
		return window.Snapshot{}, errors.New("extension off")
	}
	return window.Snapshot{Windows: slices.Clone(f.wins)}, nil
}

func (f *fakeShell) Place(_ context.Context, id string, g window.Geometry) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.wins {
		if f.wins[i].ID == id {
			f.wins[i].Geometry = g
			f.placed[id] = g
			return nil
		}
	}
	return errors.New("no such window")
}

type memStore struct {
	mu    sync.Mutex
	st    state.State
	saves int
}

func (m *memStore) Load() (state.State, error) { m.mu.Lock(); defer m.mu.Unlock(); return m.st, nil }
func (m *memStore) Save(s state.State) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.st = s
	m.saves++
	return nil
}

func testDaemon(sh Shell, st Store, session string, started *[]string) *Daemon {
	d := New(sh, st, session, slog.New(slog.NewTextHandler(io.Discard, nil)))
	d.Poll, d.RestorePoll, d.RestoreTimeout = time.Millisecond, time.Millisecond, time.Second
	d.Start = func(name string, args ...string) error {
		*started = append(*started, append([]string{name}, args...)...)
		return nil
	}
	return d
}

func runFor(d *Daemon, dur time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), dur)
	defer cancel()
	_ = d.Run(ctx)
}

func TestRunRestoresAndSpawnsTerminals(t *testing.T) {
	sh := &fakeShell{listOK: true, placed: map[string]window.Geometry{},
		wins: []window.Window{win("n1", "brave", "Mail", 1, 0)}}
	st := &memStore{st: state.State{Session: "old", Windows: []window.Window{
		win("o1", "brave", "Mail", 1, 3),
		win("o2", "org.gnome.Terminal", "a", 2, 1),
		win("o3", "org.gnome.Terminal", "b", 3, 2),
	}}}
	var started []string
	d := testDaemon(sh, st, "new", &started)
	d.RestoreTimeout = 20 * time.Millisecond // spawned terminals never show up here
	runFor(d, 100*time.Millisecond)

	if g, ok := sh.placed["n1"]; !ok || g.Workspace != 3 {
		t.Fatalf("brave not restored: %v", sh.placed)
	}
	if !slices.Equal(started, []string{"gnome-terminal", "--window", "--window"}) {
		t.Fatalf("started %v", started)
	}
	if st.st.Session != "new" {
		t.Fatalf("session not marked: %q", st.st.Session)
	}
}

func TestRunSkipsRestoreInSameSession(t *testing.T) {
	sh := &fakeShell{listOK: true, placed: map[string]window.Geometry{},
		wins: []window.Window{win("n1", "brave", "Mail", 1, 0)}}
	st := &memStore{st: state.State{Session: "s", Windows: []window.Window{win("o1", "brave", "Mail", 1, 3)}}}
	var started []string
	runFor(testDaemon(sh, st, "s", &started), 50*time.Millisecond)
	if len(sh.placed) != 0 || len(started) != 0 {
		t.Fatalf("restored again: %v %v", sh.placed, started)
	}
}

func TestRunNeverSavesWhenListFails(t *testing.T) {
	sh := &fakeShell{placed: map[string]window.Geometry{}}
	st := &memStore{st: state.State{Session: "s", Windows: []window.Window{win("o1", "brave", "Mail", 1, 3)}}}
	var started []string
	d := testDaemon(sh, st, "s", &started)
	runFor(d, 50*time.Millisecond)
	if st.saves != 0 || len(st.st.Windows) != 1 {
		t.Fatalf("layout overwritten: %+v", st.st)
	}
}

func TestRunStopsSavingWhenSessionEnds(t *testing.T) {
	sh := &fakeShell{listOK: true, placed: map[string]window.Geometry{},
		wins: []window.Window{win("n1", "brave", "Mail", 1, 0)}}
	st := &memStore{st: state.State{Session: "s", Windows: []window.Window{win("o1", "brave", "Mail", 1, 3)}}}
	var started []string
	d := testDaemon(sh, st, "s", &started)
	ending := make(chan struct{})
	close(ending)
	d.Ending = ending
	now := t0
	d.Now = func() time.Time { now = now.Add(time.Minute); return now } // every poll is past Settle
	runFor(d, 50*time.Millisecond)
	if st.saves != 0 {
		t.Fatalf("saved after session end: %+v", st.st)
	}
}

func TestRunDoesNotMarkRestoredWhenSessionEnds(t *testing.T) {
	sh := &fakeShell{listOK: true, placed: map[string]window.Geometry{}}
	st := &memStore{st: state.State{Session: "old", Windows: []window.Window{win("o1", "brave", "Mail", 1, 3)}}}
	var started []string
	d := testDaemon(sh, st, "new", &started)
	ending := make(chan struct{})
	close(ending)
	d.Ending = ending
	runFor(d, 50*time.Millisecond)
	if st.saves != 0 || st.st.Session != "old" {
		t.Fatalf("state written after session end: %+v", st.st)
	}
}

func TestRunSavesWhileSessionRuns(t *testing.T) {
	sh := &fakeShell{listOK: true, placed: map[string]window.Geometry{},
		wins: []window.Window{win("n1", "brave", "Mail", 1, 0)}}
	st := &memStore{st: state.State{Session: "s"}}
	var started []string
	d := testDaemon(sh, st, "s", &started)
	d.Ending = make(chan struct{})
	var mu sync.Mutex
	now := t0
	d.Now = func() time.Time { mu.Lock(); defer mu.Unlock(); now = now.Add(time.Minute); return now }
	runFor(d, 50*time.Millisecond)
	if st.saves == 0 || len(st.st.Windows) != 1 {
		t.Fatalf("not saved: %+v", st.st)
	}
}

func TestRunNeitherRestoresNorSpawnsExcludedApps(t *testing.T) {
	sh := &fakeShell{listOK: true, placed: map[string]window.Geometry{},
		wins: []window.Window{win("n1", "brave", "Mail", 1, 0), win("n2", "slack", "Slack", 2, 0)}}
	st := &memStore{st: state.State{Session: "old", Windows: []window.Window{
		win("o1", "brave", "Mail", 1, 3),
		win("o2", "slack", "Slack", 2, 2),
		win("o3", "org.gnome.Terminal", "a", 3, 1),
	}}}
	var started []string
	d := testDaemon(sh, st, "new", &started)
	d.Excluded = func() map[string]bool { return map[string]bool{"slack": true, "org.gnome.Terminal": true} }
	runFor(d, 100*time.Millisecond)
	if _, ok := sh.placed["n2"]; ok {
		t.Fatal("excluded app restored")
	}
	if g, ok := sh.placed["n1"]; !ok || g.Workspace != 3 {
		t.Fatalf("other app not restored: %v", sh.placed)
	}
	if len(started) != 0 {
		t.Fatalf("excluded terminal started: %v", started)
	}
}

func TestRunDoesNotSaveExcludedApps(t *testing.T) {
	sh := &fakeShell{listOK: true, placed: map[string]window.Geometry{},
		wins: []window.Window{win("n1", "brave", "Mail", 1, 0), win("n2", "slack", "Slack", 2, 0)}}
	st := &memStore{st: state.State{Session: "s"}}
	var started []string
	d := testDaemon(sh, st, "s", &started)
	var mu sync.Mutex
	excluded := map[string]bool{"slack": true}
	d.Excluded = func() map[string]bool { mu.Lock(); defer mu.Unlock(); return excluded }
	now := t0
	d.Now = func() time.Time { mu.Lock(); defer mu.Unlock(); now = now.Add(time.Minute); return now }
	runFor(d, 50*time.Millisecond)
	st.mu.Lock()
	got := st.st.Windows
	st.mu.Unlock()
	if len(got) != 1 || got[0].Class != "brave" {
		t.Fatalf("saved %+v", got)
	}

	// the list changes while the daemon runs: the next save has the app
	mu.Lock()
	excluded = map[string]bool{}
	mu.Unlock()
	runFor(d, 50*time.Millisecond)
	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.st.Windows) != 2 {
		t.Fatalf("change not applied: %+v", st.st.Windows)
	}
}

// squatShell is not ready while another process holds the bus name.
type squatShell struct {
	*fakeShell
	mu     sync.Mutex
	squats int
}

func (s *squatShell) Ready(context.Context) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.squats > 0 {
		s.squats--
		return false, fmt.Errorf("%w (test)", shell.ErrNotShell)
	}
	return true, nil
}

func TestWaitReadyWarnsOnceWhileNameIsSquatted(t *testing.T) {
	sh := &squatShell{fakeShell: &fakeShell{placed: map[string]window.Geometry{}}, squats: 5}
	var started []string
	d := testDaemon(sh, &memStore{}, "s", &started)
	var logs bytes.Buffer
	d.Log = slog.New(slog.NewTextHandler(&logs, nil))
	if err := d.waitReady(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(logs.String(), "level=WARN"); n != 1 || sh.squats != 0 {
		t.Fatalf("%d warnings, %d squats left:\n%s", n, sh.squats, logs.String())
	}
}

func TestSpawnIsCapped(t *testing.T) {
	var saved []window.Window
	for i := range 40 {
		saved = append(saved, win(fmt.Sprint("o", i), "org.gnome.Terminal", "t", uint64(i), 0))
	}
	var started []string
	d := testDaemon(&fakeShell{}, &memStore{}, "s", &started)
	var logs bytes.Buffer
	d.Log = slog.New(slog.NewTextHandler(&logs, nil))
	d.spawn(nil, NewRestorer(saved))
	if len(started) != 1+maxSpawn || !strings.Contains(logs.String(), "level=WARN") {
		t.Fatalf("started %d args, log:\n%s", len(started), logs.String())
	}
}

func TestRunDropsExcludedAppsFromRestoredState(t *testing.T) {
	sh := &fakeShell{listOK: true, placed: map[string]window.Geometry{},
		wins: []window.Window{win("n1", "brave", "Mail", 1, 0)}}
	st := &memStore{st: state.State{Session: "old", Windows: []window.Window{
		win("o1", "brave", "Mail", 1, 3),
		win("o2", "slack", "Slack", 2, 2),
	}}}
	var started []string
	d := testDaemon(sh, st, "new", &started)
	d.Excluded = func() map[string]bool { return map[string]bool{"slack": true} }
	d.RestoreTimeout = 20 * time.Millisecond
	runFor(d, 50*time.Millisecond)
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.saves == 0 || st.st.Session != "new" || len(st.st.Windows) != 1 || st.st.Windows[0].Class != "brave" {
		t.Fatalf("saved %d times: %+v", st.saves, st.st)
	}
}
