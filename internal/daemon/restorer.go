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
type Restorer struct {
	Threshold   float64
	Wait        time.Duration
	MaxAttempts int
	Retry       time.Duration
	Tolerance   int

	slots   map[string][]window.Window // class -> unclaimed saved windows
	seen    map[string]time.Time       // id -> first time seen usable
	handled map[string]bool            // ids placed or without a slot
	placed  map[string]*placed         // ids being verified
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
func (r *Restorer) Step(now time.Time, current []window.Window) []Assignment {
	wins := append([]window.Window(nil), current...)
	sort.SliceStable(wins, func(i, j int) bool { return wins[i].Seq < wins[j].Seq })

	out := r.verify(now, wins)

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
		out = append(out, r.assign(now, w, r.slots[w.Class][p.slot]))
	}
	r.dropTaken(taken)

	// pass 2: windows that waited long enough take the earliest-created
	// remaining slot; low title scores are noise, creation order is not
	for _, w := range fresh {
		if r.handled[w.ID] || now.Sub(r.seen[w.ID]) < r.Wait || len(r.slots[w.Class]) == 0 {
			continue
		}
		out = append(out, r.assign(now, w, r.slots[w.Class][0]))
		r.slots[w.Class] = r.slots[w.Class][1:]
	}
	return out
}

func (r *Restorer) assign(now time.Time, w, slot window.Window) Assignment {
	r.handled[w.ID] = true
	r.placed[w.ID] = &placed{target: slot.Geometry, class: w.Class, attempts: 1, last: now}
	return Assignment{ID: w.ID, Class: w.Class, Geometry: slot.Geometry}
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

// verify re-sends placements that did not stick.
func (r *Restorer) verify(now time.Time, wins []window.Window) []Assignment {
	byID := make(map[string]window.Window, len(wins))
	for _, w := range wins {
		byID[w.ID] = w
	}
	var out []Assignment
	for id, p := range r.placed {
		w, ok := byID[id]
		switch {
		case !ok, window.Close(w.Geometry, p.target, r.Tolerance), p.attempts >= r.MaxAttempts:
			delete(r.placed, id)
		case now.Sub(p.last) >= r.Retry:
			p.attempts++
			p.last = now
			out = append(out, Assignment{ID: id, Class: p.class, Geometry: p.target})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
