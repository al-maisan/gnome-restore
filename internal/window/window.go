// SPDX-License-Identifier: GPL-2.0-or-later

// Package window holds the window data exchanged with the shell extension
// and the helpers used to match and compare windows.
package window

import (
	"errors"
	"fmt"
	"unicode/utf8"
)

// Limits shared with the extension's input checks.
const (
	MaxWorkspace = 35
	MaxMonitor   = 64
	MaxCoord     = 100000
	// maxTitleRunes caps the cost of the O(n*m) title comparison.
	maxTitleRunes = 256
)

// Geometry is where a window sits; it is what gets restored.
type Geometry struct {
	Workspace  int  `json:"workspace"`
	Monitor    int  `json:"monitor"`
	X          int  `json:"x"`
	Y          int  `json:"y"`
	Width      int  `json:"width"`
	Height     int  `json:"height"`
	Maximized  bool `json:"maximized"`
	Fullscreen bool `json:"fullscreen"`
	Above      bool `json:"above"`
	Sticky     bool `json:"sticky"`
}

// Window is one top-level window as reported by the extension.
type Window struct {
	ID    string `json:"id"`
	Class string `json:"wm_class"`
	Title string `json:"title"`
	// Seq is mutter's stable sequence: increases in window creation order.
	Seq uint64 `json:"seq"`
	Geometry
}

// Snapshot is the reply of the extension's List call.
type Snapshot struct {
	DynamicWorkspaces bool     `json:"dynamic_workspaces"`
	Windows           []Window `json:"windows"`
}

// Validate checks the ranges the extension accepts.
func (g Geometry) Validate() error {
	switch {
	case g.Workspace < 0 || g.Workspace > MaxWorkspace:
		return fmt.Errorf("workspace %d out of range", g.Workspace)
	case g.Monitor < 0 || g.Monitor > MaxMonitor:
		return fmt.Errorf("monitor %d out of range", g.Monitor)
	case g.X < -MaxCoord || g.X > MaxCoord || g.Y < -MaxCoord || g.Y > MaxCoord:
		return errors.New("position out of range")
	case g.Width < 1 || g.Width > MaxCoord || g.Height < 1 || g.Height > MaxCoord:
		return errors.New("size out of range")
	}
	return nil
}

// Usable reports whether the window has been drawn; on Wayland a new window
// has no size until its first frame and moves sent before that are lost.
func (w Window) Usable() bool { return w.Width > 50 && w.Height > 50 }

// Close reports whether cur already matches target, with tolerance tol (px)
// for position and size because client-side decorations shift frames a bit.
func Close(cur, target Geometry, tol int) bool {
	if cur.Sticky != target.Sticky || cur.Maximized != target.Maximized || cur.Fullscreen != target.Fullscreen {
		return false
	}
	if !target.Sticky && cur.Workspace != target.Workspace {
		return false
	}
	if target.Maximized || target.Fullscreen {
		return true
	}
	return abs(cur.X-target.X) <= tol && abs(cur.Y-target.Y) <= tol &&
		abs(cur.Width-target.Width) <= tol && abs(cur.Height-target.Height) <= tol
}

// Similarity returns 1 - levenshtein(a, b)/max(len): 1 for equal titles,
// 0 for nothing in common.
func Similarity(a, b string) float64 {
	ra, rb := truncate(a), truncate(b)
	if len(ra) == 0 && len(rb) == 0 {
		return 1
	}
	return 1 - float64(levenshtein(ra, rb))/float64(max(len(ra), len(rb)))
}

func truncate(s string) []rune {
	if utf8.RuneCountInString(s) <= maxTitleRunes {
		return []rune(s)
	}
	return []rune(s)[:maxTitleRunes]
}

func levenshtein(a, b []rune) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
