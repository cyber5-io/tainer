package main

import (
	"image"
	"math"
	"testing"
	"time"
)

func TestSpinnerBarsPulseHalfACycleApart(t *testing.T) {
	top, bot := barOpacities(0)
	if top != 1 || math.Abs(bot-0.25) > 1e-9 {
		t.Fatalf("phase 0: %v %v", top, bot)
	}
	top, bot = barOpacities(0.5)
	if math.Abs(top-0.25) > 1e-9 || bot != 1 {
		t.Fatalf("phase 0.5: %v %v", top, bot)
	}
	for p := 0.0; p < 1; p += 0.05 {
		top, bot := barOpacities(p)
		if top < 0.25 || top > 1 || bot < 0.25 || bot > 1 || max(top, bot) < 0.6 {
			t.Fatalf("phase %v: %v %v (one bar is always bright)", p, top, bot)
		}
	}
}

func TestSpinnerPhaseWrapsEachPeriod(t *testing.T) {
	if spinnerPhase(time.Unix(0, 0)) != 0 {
		t.Error("phase at the epoch")
	}
	at := time.Unix(0, 0).Add(spinnerPeriod*2 + spinnerPeriod/4)
	if math.Abs(spinnerPhase(at)-0.25) > 1e-9 {
		t.Errorf("2.25 periods: %v", spinnerPhase(at))
	}
	if p := spinnerPhase(time.Unix(0, 0).Add(-300 * time.Millisecond)); p < 0 || p >= 1 {
		t.Errorf("before the epoch: %v", p)
	}
}

// The spinner draws only filled rectangles, and every one of them lies
// inside its own box at any size: nothing can reach across the popup.
func TestSpinnerGeometryStaysInItsBox(t *testing.T) {
	for _, w := range []int{14, 16, 18, 20, 24, 30, 32, 48} {
		g := spinnerGeometry(w)
		box := image.Rect(0, 0, w, g.height)
		if g.height <= 0 || g.height > w {
			t.Fatalf("width %d: height %d", w, g.height)
		}
		if len(g.brackets) != 6 || len(g.bars) != 2 {
			t.Fatalf("width %d: %d brackets, %d bars", w, len(g.brackets), len(g.bars))
		}
		for _, r := range append(append([]image.Rectangle{}, g.brackets...), g.bars...) {
			if r.Empty() || !r.In(box) {
				t.Errorf("width %d: rect %v empty or outside %v", w, r, box)
			}
		}
		if !g.bars[0].Intersect(g.bars[1]).Empty() {
			t.Errorf("width %d: bars overlap: %v %v", w, g.bars[0], g.bars[1])
		}
	}
	// Pinned at the pod row's 24px: the Mac grid (45x36) scaled to 24x19.
	g := spinnerGeometry(24)
	if g.height != 19 || g.bars[0] != image.Rect(6, 6, 18, 8) || g.brackets[0] != image.Rect(1, 1, 3, 18) {
		t.Errorf("24px geometry: height %d bars %v bracket %v", g.height, g.bars, g.brackets[0])
	}
}
