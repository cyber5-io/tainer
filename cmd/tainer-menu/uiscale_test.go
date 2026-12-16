package main

import (
	"math"
	"testing"

	"gioui.org/unit"
)

func TestUIScaleMakesThePopupAbout400Wide(t *testing.T) {
	if windowWidth < 395 || windowWidth > 405 {
		t.Fatalf("window width %v dp, want about 400", windowWidth)
	}
	m := scaledMetric(unit.Metric{PxPerDp: 1, PxPerSp: 1})
	if m.PxPerDp < 1.15 || m.PxPerDp > 1.2 || m.PxPerSp != m.PxPerDp {
		t.Fatalf("scaled metric %+v, want text and layout up 15-20%%", m)
	}
}

func TestTextLandsOnWholePixels(t *testing.T) {
	for _, base := range []float32{1, 1.25, 1.5, 2} {
		m := scaledMetric(unit.Metric{PxPerDp: base, PxPerSp: base})
		for _, sp := range []unit.Sp{10, 10.5, 11, 12.5, 13} {
			px := float64(crispSp(m, sp)) * float64(m.PxPerSp)
			if math.Abs(px-math.Round(px)) > 1e-3 {
				t.Errorf("scale %v, %vsp lands on %.3fpx", base, sp, px)
			}
			if want := float64(sp) * float64(m.PxPerSp); math.Abs(px-want) > 0.5+1e-3 {
				t.Errorf("scale %v, %vsp moved from %.2fpx to %.2fpx", base, sp, want, px)
			}
		}
	}
}

// The window is sized in the desktop's own dp, not the scaled ones the
// content is laid out in.
func TestWindowDpUndoesTheContentScale(t *testing.T) {
	sys := unit.Metric{PxPerDp: 1.5, PxPerSp: 1.5}
	m := scaledMetric(sys)
	contentPx := 600
	got := windowDp(contentPx, m)
	if want := unit.Dp(math.Ceil(float64(contentPx) / float64(sys.PxPerDp))); math.Abs(float64(got-want)) > 1 {
		t.Fatalf("window %v dp, want %v", got, want)
	}
	if float64(got)*float64(sys.PxPerDp) < float64(contentPx) {
		t.Fatal("the window would cut the content off")
	}
}
