// SPDX-License-Identifier: GPL-2.0-or-later

package daemon

import (
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/al-maisan/gnome-restore/internal/window"
)

// Tracker decides when the current windows become the saved layout.
//
// At logout apps quit one by one before the daemon is stopped; saving then
// would replace the layout with a partial one. So a snapshot is saved only
// once the set of windows has been unchanged for Settle. Moves within an
// unchanged set are saved right away; title-only changes at most every
// TitleInterval to spare the disk. An empty set is never saved: it is what
// a logout leaves behind, never a layout worth restoring.
type Tracker struct {
	Settle        time.Duration
	TitleInterval time.Duration

	ids       string
	changed   time.Time
	saved     []window.Window
	savedAt   time.Time
	haveSaved bool
}

// NewTracker returns a Tracker; saved is the layout already on disk.
func NewTracker(now time.Time, saved []window.Window) *Tracker {
	t := &Tracker{Settle: 20 * time.Second, TitleInterval: time.Minute, changed: now, savedAt: now}
	if saved != nil {
		t.saved = normalize(saved)
		t.haveSaved = true
	}
	return t
}

// Observe returns the snapshot to save, if any.
func (t *Tracker) Observe(now time.Time, current []window.Window) ([]window.Window, bool) {
	snap := normalize(current)
	ids := idKey(snap)
	if ids != t.ids {
		t.ids = ids
		t.changed = now
	}
	if len(snap) == 0 || now.Sub(t.changed) < t.Settle {
		return nil, false
	}
	switch {
	case !t.haveSaved || !sameLayout(snap, t.saved):
	case !sameTitles(snap, t.saved) && now.Sub(t.savedAt) >= t.TitleInterval:
	default:
		return nil, false
	}
	t.saved, t.savedAt, t.haveSaved = snap, now, true
	return snap, true
}

// normalize drops windows without a size and sorts by creation order.
func normalize(wins []window.Window) []window.Window {
	out := make([]window.Window, 0, len(wins))
	for _, w := range wins {
		if w.Class != "" && w.Geometry.Validate() == nil {
			out = append(out, w)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return out
}

func idKey(wins []window.Window) string {
	ids := make([]string, len(wins))
	for i, w := range wins {
		ids[i] = w.ID
	}
	return strings.Join(ids, ",")
}

func sameLayout(a, b []window.Window) bool {
	return slices.EqualFunc(a, b, func(x, y window.Window) bool {
		return x.ID == y.ID && x.Class == y.Class && x.Geometry == y.Geometry
	})
}

func sameTitles(a, b []window.Window) bool {
	return slices.EqualFunc(a, b, func(x, y window.Window) bool { return x.Title == y.Title })
}
