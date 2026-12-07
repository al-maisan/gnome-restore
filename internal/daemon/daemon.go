// SPDX-License-Identifier: GPL-2.0-or-later

// Package daemon restores the saved layout after login and then keeps it up
// to date.
package daemon

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"time"

	"github.com/al-maisan/gnome-restore/internal/shell"
	"github.com/al-maisan/gnome-restore/internal/state"
	"github.com/al-maisan/gnome-restore/internal/window"
)

// Shell is the extension's interface.
type Shell interface {
	Ready(ctx context.Context) (bool, error)
	List(ctx context.Context) (window.Snapshot, error)
	Place(ctx context.Context, id string, g window.Geometry) error
}

// Store persists the layout.
type Store interface {
	Load() (state.State, error)
	Save(state.State) error
}

// Spawners start apps that do not reopen their own windows. They are run
// once with one window argument per missing window.
var Spawners = map[string]Spawner{
	"org.gnome.Terminal": {Command: "gnome-terminal", WindowArg: "--window"},
}

// maxSpawn caps the windows a spawner opens at login: any app can claim a
// spawner's wm_class and get up to state.MaxWindows windows saved.
const maxSpawn = 16

// Spawner describes how to open n windows of an app.
type Spawner struct {
	Command   string
	WindowArg string
}

// Daemon wires the pieces together.
type Daemon struct {
	Shell   Shell
	Store   Store
	Session string // identifies this login
	// Ending is closed when the session starts to end; from then on nothing
	// is saved. nil means never.
	Ending <-chan struct{}
	// Excluded returns the apps (wm_class) never saved or restored; it is
	// asked again on every poll, so changes apply at once. nil: none.
	Excluded func() map[string]bool
	Log      *slog.Logger
	// Start launches a command without waiting for it; nil uses exec.
	Start func(name string, args ...string) error

	Poll           time.Duration
	RestorePoll    time.Duration
	RestoreTimeout time.Duration
	CallTimeout    time.Duration
	Now            func() time.Time
}

// New returns a Daemon with production timings.
func New(sh Shell, st Store, session string, log *slog.Logger) *Daemon {
	return &Daemon{
		Shell: sh, Store: st, Session: session, Log: log,
		Start:          startDetached,
		Poll:           2 * time.Second,
		RestorePoll:    500 * time.Millisecond,
		RestoreTimeout: 2 * time.Minute,
		CallTimeout:    5 * time.Second,
		Now:            time.Now,
	}
}

// Run blocks until ctx is cancelled. It never saves on exit: at logout the
// window set is already shrinking and must not overwrite the layout.
func (d *Daemon) Run(ctx context.Context) error {
	if err := d.waitReady(ctx); err != nil {
		return err
	}
	st, err := d.Store.Load()
	if err != nil {
		// keep the bad file untouched until a new layout is saved
		d.Log.Warn("cannot load saved layout, starting empty", "err", err)
		st = state.State{}
	}
	saved := d.keep(st.Windows)
	st.Windows = saved // excluded apps are never written again
	if st.Session != d.Session && len(saved) > 0 {
		d.restore(ctx, saved)
		if ctx.Err() != nil {
			return nil
		}
		// mark this login as restored so a daemon restart does not move
		// windows again; never write once the session is ending
		if !d.ending() {
			st.Session = d.Session
			if err := d.Store.Save(st); err != nil {
				d.Log.Error("save failed", "err", err)
			}
		}
	} else if st.Session == d.Session {
		d.Log.Info("layout already restored in this session")
	}
	d.track(ctx, saved)
	return nil
}

func (d *Daemon) waitReady(ctx context.Context) error {
	logged, warned := false, false
	for {
		cctx, cancel := context.WithTimeout(ctx, d.CallTimeout)
		ok, err := d.Shell.Ready(cctx)
		cancel()
		if ok {
			return nil
		}
		switch {
		case errors.Is(err, shell.ErrNotShell):
			if !warned {
				d.Log.Warn("another process holds the extension's bus name, waiting", "err", err)
				warned = true
			}
		case !logged:
			d.Log.Info("waiting for the gnome-restore extension", "err", err)
			logged = true
		}
		if !sleep(ctx, d.Poll) {
			return ctx.Err()
		}
	}
}

func (d *Daemon) restore(ctx context.Context, saved []window.Window) {
	d.Log.Info("restoring layout", "windows", len(saved))
	r := NewRestorer(saved)
	deadline := d.Now().Add(d.RestoreTimeout)
	spawned := false
	for ctx.Err() == nil && !d.ending() && !r.Done() && d.Now().Before(deadline) {
		snap, err := d.list(ctx)
		if err != nil {
			d.Log.Debug("list failed", "err", err)
		} else {
			if !spawned {
				d.spawn(snap.Windows, r)
				spawned = true
			}
			d.place(ctx, r.Step(d.Now(), snap))
		}
		sleep(ctx, d.RestorePoll)
	}
	if ctx.Err() != nil || d.ending() {
		return
	}
	d.place(ctx, r.Flush())
	if !r.Done() {
		d.Log.Info("restore finished with unclaimed windows (app not started?)")
	} else {
		d.Log.Info("restore finished")
	}
}

func (d *Daemon) place(ctx context.Context, as []Assignment) {
	for _, a := range as {
		cctx, cancel := context.WithTimeout(ctx, d.CallTimeout)
		err := d.Shell.Place(cctx, a.ID, a.Geometry)
		cancel()
		if err != nil {
			d.Log.Warn("place failed", "class", a.Class, "id", a.ID, "err", err)
		} else {
			d.Log.Debug("placed", "class", a.Class, "id", a.ID, "workspace", a.Geometry.Workspace)
		}
	}
}

func (d *Daemon) ending() bool {
	select {
	case <-d.Ending:
		return true
	default:
		return false
	}
}

// spawn opens the windows of apps that cannot reopen them on their own.
func (d *Daemon) spawn(current []window.Window, r *Restorer) {
	open := map[string]int{}
	for _, w := range current {
		open[w.Class]++
	}
	for class, sp := range Spawners {
		n := r.Pending(class) - open[class]
		if n <= 0 {
			continue
		}
		if n > maxSpawn {
			d.Log.Warn("too many windows to open, opening fewer", "command", sp.Command, "missing", n, "max", maxSpawn)
			n = maxSpawn
		}
		args := make([]string, n)
		for i := range args {
			args[i] = sp.WindowArg
		}
		if err := d.Start(sp.Command, args...); err != nil {
			d.Log.Warn("cannot start app", "command", sp.Command, "err", err)
			continue
		}
		d.Log.Info("started app", "command", sp.Command, "windows", n)
	}
}

func (d *Daemon) track(ctx context.Context, saved []window.Window) {
	t := NewTracker(d.Now(), saved)
	for ctx.Err() == nil {
		if d.ending() {
			d.Log.Info("session ending, saving stopped")
			<-ctx.Done()
			return
		}
		if cur, err := d.list(ctx); err != nil {
			// extension off (screen locked, shell going down): skip, never save
			d.Log.Debug("list failed", "err", err)
		} else if snap, ok := t.Observe(d.Now(), d.keep(cur.Windows)); ok && !d.ending() {
			if err := d.Store.Save(state.State{Session: d.Session, Windows: snap}); err != nil {
				d.Log.Error("save failed", "err", err)
			} else {
				d.Log.Debug("layout saved", "windows", len(snap))
			}
		}
		sleep(ctx, d.Poll)
	}
}

// keep drops the windows of excluded apps.
func (d *Daemon) keep(wins []window.Window) []window.Window {
	if d.Excluded == nil {
		return wins
	}
	ex := d.Excluded()
	if len(ex) == 0 {
		return wins
	}
	out := make([]window.Window, 0, len(wins))
	for _, w := range wins {
		if !ex[w.Class] {
			out = append(out, w)
		}
	}
	return out
}

func (d *Daemon) list(ctx context.Context) (window.Snapshot, error) {
	cctx, cancel := context.WithTimeout(ctx, d.CallTimeout)
	defer cancel()
	return d.Shell.List(cctx)
}

func sleep(ctx context.Context, dur time.Duration) bool {
	t := time.NewTimer(dur)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// startDetached runs a command from $HOME and reaps it in the background.
func startDetached(name string, args ...string) error {
	path, err := exec.LookPath(name)
	if err != nil {
		return err
	}
	cmd := exec.Command(path, args...)
	if home, err := os.UserHomeDir(); err == nil {
		cmd.Dir = home
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		if err := cmd.Wait(); err != nil {
			var ee *exec.ExitError
			if !errors.As(err, &ee) {
				slog.Warn("app wait failed", "command", name, "err", err)
			}
		}
	}()
	return nil
}
