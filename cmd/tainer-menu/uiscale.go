package main

import (
	"math"

	"gioui.org/unit"
)

// uiScale enlarges the whole popup on Linux. Its sizes are the Mac's
// points, which a retina popover shows physically larger; at 1x the same
// numbers read small. One factor scales layout and text together, so no
// size has to be retouched.
const uiScale = 1.18

// popupWidth is the Mac's width; windowWidth is what Linux asks for.
const (
	popupWidth  = unit.Dp(340)
	windowWidth = popupWidth * uiScale
)

// scaledMetric is the desktop's metric with uiScale applied.
func scaledMetric(m unit.Metric) unit.Metric {
	m.PxPerDp *= uiScale
	m.PxPerSp *= uiScale
	return m
}

// crispSp nudges a text size so it lands on whole pixels: unhinted text
// at a fractional pixel size renders soft.
func crispSp(m unit.Metric, sp unit.Sp) unit.Sp {
	if m.PxPerSp <= 0 {
		return sp
	}
	px := math.Max(1, math.Round(float64(sp)*float64(m.PxPerSp)))
	return unit.Sp(px / float64(m.PxPerSp))
}

// windowDp is the window height, in the desktop's own dp, that fits px
// pixels of content laid out at the scaled metric m.
func windowDp(px int, m unit.Metric) unit.Dp {
	return unit.Dp(math.Ceil(float64(px) * uiScale / float64(m.PxPerDp)))
}
