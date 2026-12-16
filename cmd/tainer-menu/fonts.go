package main

import (
	"sync"

	"gioui.org/font"
	"gioui.org/font/gofont"
	"gioui.org/text"
	"golang.org/x/image/math/fixed"
)

// popupFace prefers a desktop sans face, the way the Mac popover uses the
// system font; the bundled Go fonts are the last resort, so text always has
// a face. Static faces only: Gio's shaper doesn't resolve variable fonts,
// which is how Ubuntu Sans, Ubuntu and Adwaita Sans ship, so naming them
// would only fall through to Go.
const popupFace font.Typeface = "Noto Sans, DejaVu Sans, sans-serif, Go"

var (
	shaperOnce sync.Once
	shaper     *text.Shaper
)

// popupShaper is built once: indexing the system fonts takes a moment,
// and the popup is created afresh on every open. Only one popup exists at
// a time, and only its window goroutine shapes text.
func popupShaper() *text.Shaper {
	shaperOnce.Do(func() {
		shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
		// System faces are found on first use; shape a word now so that
		// cost lands here, off the first frame.
		shaper.LayoutString(text.Parameters{Font: font.Font{Typeface: popupFace}, PxPerEm: fixed.I(16)}, "tainer")
		for _, ok := shaper.NextGlyph(); ok; _, ok = shaper.NextGlyph() {
		}
	})
	return shaper
}

// warmFonts indexes the fonts in the background, so the first open
// doesn't wait for it.
func warmFonts() { go popupShaper() }
