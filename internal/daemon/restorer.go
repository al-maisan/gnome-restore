// SPDX-License-Identifier: GPL-2.0-or-later

package daemon

import (
	"sort"
	"time"

	"github.com/al-maisan/gnome-restore/internal/window"
)

// Assignment asks for window ID to be moved to Geometry.
type Assignment struct {
	ID       string
	Class    string
	Geometry window.Geometry
}

type placed struct {
	target   window.Geometry
	class    string
	attempts int
	last     time.Time
}

// Restorer pairs windows appearing after login with saved slots of the
// same app (wm_class). A window takes the slot with the most similar title
// once the score reaches Threshold; a window still unmatched after Wait
// (browsers change titles while pages load) takes the earliest-created
// remaining slot. Placed windows are re-checked and re-placed up to
// MaxAttempts times because Wayland clients may ignore the first move.
//
// With dynamic workspaces gnome-shell removes empty workspaces in between,
// so a window is only sent to a workspace at most one above the highest
// occupied one; others wait until lower workspaces fill up, or until Flush.
type Restorer struct {
	Threshold   float64
	Wait        time.Duration
	MaxAttempts int
	Retry       time.Duration
	Tolerance   int

	slots   map[string][]window.Window // class -> unclaimed saved windows
	seen    map[string]time.Time       // id -> first time seen usable
	handled map[string]bool            // ids placed or without a slot
	placed  map[string]*placed         // ids claimed: waiting, placed or being verified
	dynamic bool
}

// NewRestorer returns a Restorer for the saved windows.
func NewRestorer(saved []window.Window) *Restorer {
	r := &Restorer{
		Threshold:   0.8,
		Wait:        15 * time.Second,
		MaxAttempts: 3,
		Retry:       time.Second,
		Tolerance:   16,
		slots:       map[string][]window.Window{},
		seen:        map[string]time.Time{},
		handled:     map[string]bool{},
		placed:      map[string]*placed{},
	}
	for _, w := range saved {
		r.slots[w.Class] = append(r.slots[w.Class], w)
	}
	for _, s := range r.slots {
		sort.SliceStable(s, func(i, j int) bool { return s[i].Seq < s[j].Seq })
	}
	return r
}

// Pending returns the number of unclaimed slots for class.
func (r *Restorer) Pending(class string) int { return len(r.slots[class]) }

// Done reports whether every slot is claimed and every placement settled.
func (r *Restorer) Done() bool {
	for _, s := range r.slots {
		if len(s) > 0 {
			return false
		}
	}
	return len(r.placed) == 0
}

// Step takes the current windows and returns the moves to make now.
func (r *Restorer) Step(now time.Time, snap window.Snapshot) []Assignment {
	r.dynamic = snap.DynamicWorkspaces
	wins := append([]window.Window(nil), snap.Windows...)
	sort.SliceStable(wins, func(i, j int) bool { return wins[i].Seq < wins[j].Seq })

	var fresh []window.Window
	for _, w := range wins {
		if r.handled[w.ID] || !w.Usable() {
			continue
		}
		if len(r.slots[w.Class]) == 0 {
			r.handled[w.ID] = true // not part of the saved layout
			continue
		}
		if _, ok := r.seen[w.ID]; !ok {
			r.seen[w.ID] = now
		}
		fresh = append(fresh, w)
	}

	// pass 1: confident title matches, best pairs first
	type pair struct {
		win   int
		slot  int
		score float64
	}
	var pairs []pair
	for wi, w := range fresh {
		for si, s := range r.slots[w.Class] {
			if sc := window.Similarity(w.Title, s.Title); sc >= r.Threshold {
				pairs = append(pairs, pair{wi, si, sc})
			}
		}
	}
	sort.SliceStable(pairs, func(i, j int) bool { return pairs[i].score > pairs[j].score })
	taken := map[string]map[int]bool{}
	for _, p := range pairs {
		w := fresh[p.win]
		if r.handled[w.ID] || taken[w.Class][p.slot] {
			continue
		}
		if taken[w.Class] == nil {
			taken[w.Class] = map[int]bool{}
		}
		taken[w.Class][p.slot] = true
		r.assign(w, r.slots[w.Class][p.slot])
	}
	r.dropTaken(taken)

	// pass 2: windows that waited long enough take the earliest-created
	// remaining slot; low title scores are noise, creation order is not
	for _, w := range fresh {
		if r.handled[w.ID] || now.Sub(r.seen[w.ID]) < r.Wait || len(r.slots[w.Class]) == 0 {
			continue
		}
		r.assign(w, r.slots[w.Class][0])
		r.slots[w.Class] = r.slots[w.Class][1:]
	}
	return r.moves(now, wins)
}

// Flush returns the moves for windows still waiting for a reachable
// workspace, lowest workspace first, and ends all verification. Used when
// the restore time is up: workspaces then keep their order even if one in
// between stays empty.
func (r *Restorer) Flush() []Assignment {
	var out []Assignment
	for id, p := range r.placed {
		if p.attempts == 0 {
			out = append(out, Assignment{ID: id, Class: p.class, Geometry: p.target})
		}
	}
	clear(r.placed)
	sortByWorkspace(out)
	return out
}

func (r *Restorer) assign(w, slot window.Window) {
	r.handled[w.ID] = true
	r.placed[w.ID] = &placed{target: slot.Geometry, class: w.Class}
}

func (r *Restorer) dropTaken(taken map[string]map[int]bool) {
	for class, idx := range taken {
		var keep []window.Window
		for si, s := range r.slots[class] {
			if !idx[si] {
				keep = append(keep, s)
			}
		}
		r.slots[class] = keep
	}
}

// moves sends claimed windows to their slot and re-sends placements that
// did not stick.
func (r *Restorer) moves(now time.Time, wins []window.Window) []Assignment {
	byID := make(map[string]window.Window, len(wins))
	top := 0 // highest occupied workspace
	for _, w := range wins {
		byID[w.ID] = w
		if !w.Sticky {
			top = max(top, w.Workspace)
		}
	}
	ids := make([]string, 0, len(r.placed))
	for id := range r.placed {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := r.placed[ids[i]].target.Workspace, r.placed[ids[j]].target.Workspace
		return a < b || a == b && ids[i] < ids[j]
	})
	var out []Assignment
	for _, id := range ids {
		p := r.placed[id]
		w, ok := byID[id]
		switch {
		case !ok, p.attempts > 0 && window.Close(w.Geometry, p.target, r.Tolerance), p.attempts >= r.MaxAttempts:
			delete(r.placed, id)
			continue
		case p.attempts > 0 && now.Sub(p.last) < r.Retry:
			continue
		case r.dynamic && !p.target.Sticky && p.target.Workspace > top+1:
			continue // would land lower; wait for windows on the workspaces below
		}
		p.attempts++
		p.last = now
		if !p.target.Sticky {
			top = max(top, p.target.Workspace)
		}
		out = append(out, Assignment{ID: id, Class: p.class, Geometry: p.target})
	}
	return out
}

func sortByWorkspace(as []Assignment) {
	sort.Slice(as, func(i, j int) bool {
		a, b := as[i].Geometry.Workspace, as[j].Geometry.Workspace
		return a < b || a == b && as[i].ID < as[j].ID
	})
}
