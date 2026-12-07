// SPDX-License-Identifier: GPL-2.0-or-later

package window

import (
	"math"
	"strings"
	"testing"
)

func TestSimilarity(t *testing.T) {
	cases := []struct {
		a, b string
		want float64
	}{
		{"", "", 1},
		{"abc", "abc", 1},
		{"abc", "", 0},
		{"abcd", "abcx", 0.75},
		{"kitten", "sitting", 1 - 3.0/7},
		{"äöü", "äöx", 1 - 1.0/3},
	}
	for _, c := range cases {
		if got := Similarity(c.a, c.b); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("Similarity(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestSimilarityTruncatesLongTitles(t *testing.T) {
	long := strings.Repeat("a", 10000)
	if got := Similarity(long, long+"b"); got != 1 {
		t.Errorf("got %v, want 1 (difference beyond cap)", got)
	}
}

func TestClose(t *testing.T) {
	base := Geometry{Workspace: 2, X: 100, Y: 100, Width: 800, Height: 600}
	moved := base
	moved.X += 5
	far := base
	far.X += 50
	otherWS := base
	otherWS.Workspace = 1
	max1 := Geometry{Workspace: 2, Maximized: true, Width: 1920, Height: 1080}
	max2 := Geometry{Workspace: 2, Maximized: true, X: 7, Width: 10, Height: 10}
	sticky := Geometry{Sticky: true, Workspace: 0, X: 100, Y: 100, Width: 800, Height: 600}
	stickyOther := sticky
	stickyOther.Workspace = 3

	cases := []struct {
		name      string
		cur, want Geometry
		ok        bool
	}{
		{"same", base, base, true},
		{"within tolerance", moved, base, true},
		{"too far", far, base, false},
		{"other workspace", otherWS, base, false},
		{"maximized ignores rect", max2, max1, true},
		{"maximized vs not", base, max1, false},
		{"sticky ignores workspace", stickyOther, sticky, true},
	}
	for _, c := range cases {
		if got := Close(c.cur, c.want, 16); got != c.ok {
			t.Errorf("%s: got %v, want %v", c.name, got, c.ok)
		}
	}
}

func TestValidate(t *testing.T) {
	ok := Geometry{Workspace: 1, X: -10, Y: 0, Width: 100, Height: 100}
	if err := ok.Validate(); err != nil {
		t.Fatalf("valid geometry rejected: %v", err)
	}
	bad := []Geometry{
		{Workspace: -1, Width: 1, Height: 1},
		{Workspace: MaxWorkspace + 1, Width: 1, Height: 1},
		{Monitor: -1, Width: 1, Height: 1},
		{X: MaxCoord + 1, Width: 1, Height: 1},
		{Width: 0, Height: 1},
		{Width: 1, Height: MaxCoord + 1},
	}
	for _, g := range bad {
		if g.Validate() == nil {
			t.Errorf("invalid geometry accepted: %+v", g)
		}
	}
}

func TestUsable(t *testing.T) {
	if (Window{Geometry: Geometry{Width: 0, Height: 0}}).Usable() {
		t.Error("zero-size window reported usable")
	}
	if !(Window{Geometry: Geometry{Width: 800, Height: 600}}).Usable() {
		t.Error("normal window reported unusable")
	}
}
