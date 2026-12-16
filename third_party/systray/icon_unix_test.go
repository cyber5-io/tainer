//go:build linux

package systray

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func pngOf(t *testing.T, w, h int, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, c.A
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// Hosts read IconPixmap as straight (not premultiplied) ARGB; a half-clear
// pixel must keep its full colour or dimmed states come out twice as dark.
func TestArgbIsStraightAlpha(t *testing.T) {
	px := convertToPixels(pngOf(t, 1, 1, color.NRGBA{R: 255, G: 128, B: 0, A: 128}))
	if want := []byte{128, 255, 128, 0}; !bytes.Equal(px.Pix, want) {
		t.Fatalf("ARGB %v, want %v", px.Pix, want)
	}
}

func TestSetIconSizesPublishesEverySize(t *testing.T) {
	defer func() {
		instance.lock.Lock()
		instance.iconPixmaps, instance.iconData = nil, nil
		instance.lock.Unlock()
	}()
	SetIconSizes(pngOf(t, 22, 22, color.NRGBA{A: 255}), pngOf(t, 48, 48, color.NRGBA{A: 255}))
	spec := (&tray{iconPixmaps: instance.iconPixmaps}).createPropSpec()
	pxs := spec["org.kde.StatusNotifierItem"]["IconPixmap"].Value.([]PX)
	if len(pxs) != 2 || pxs[0].W != 22 || pxs[1].W != 48 || pxs[1].H != 48 {
		t.Fatalf("pixmaps %+v", pxs)
	}
}
