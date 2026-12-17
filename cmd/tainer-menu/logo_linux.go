//go:build linux

package main

import (
	_ "embed"
	"errors"
	"fmt"
	"os"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gdkpixbuf/v2"
	"github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

// The logos are drawn at the window's own scale: the tainer wordmark from
// its outlined SVG (packaging/brand), rendered at exactly the pixel height
// it shows at; the cyber5 mark, which has no vector source, from the Mac's
// @2x raster, which is exact at 2x and scaled down at 1x.

var (
	//go:embed assets/logo-tainer-dark.svg
	logoTainerDark []byte
	//go:embed assets/logo-tainer-light.svg
	logoTainerLight []byte
	//go:embed assets/logo-cyber5-dark@2x.png
	logoCyber5Dark []byte
	//go:embed assets/logo-cyber5-light@2x.png
	logoCyber5Light []byte
)

// logo is a brand mark in a picture, repainted when the colour scheme or
// the scale changes. The "-dark" asset is the one for dark backgrounds.
type logo struct {
	pic         *gtk.Picture
	light, dark []byte
	svg         bool
	height      int // logical pixels
}

func newLogo(light, dark []byte, svg bool, height int) *logo {
	pic := gtk.NewPicture()
	pic.SetCanShrink(true)
	pic.SetContentFit(gtk.ContentFitContain)
	return &logo{pic: pic, light: light, dark: dark, svg: svg, height: height}
}

type textureKey struct {
	data  *byte
	scale int
}

type texture struct {
	tex  *gdk.Texture
	w, h int // pixels
}

// textures caches rendered logos across opens; main loop only.
var textures = map[textureKey]texture{}

func (l *logo) paint(dark bool, scale int) {
	scale = max(scale, 1)
	data := l.light
	if dark {
		data = l.dark
	}
	key := textureKey{&data[0], scale}
	t, ok := textures[key]
	if !ok {
		var err error
		if l.svg {
			t, err = svgTexture(data, l.height*scale)
		} else {
			t, err = pngTexture(data)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "tainer-menu: logo:", err)
			return
		}
		textures[key] = t
	}
	// The picture is sized in logical pixels, from the texture's own aspect.
	w := (t.w*l.height + t.h/2) / t.h
	l.pic.SetPaintable(t.tex)
	l.pic.SetSizeRequest(w, l.height)
}

func pngTexture(data []byte) (texture, error) {
	tex, err := gdk.NewTextureFromBytes(glib.NewBytes(data))
	if err != nil {
		return texture{}, err
	}
	return texture{tex: tex, w: tex.Width(), h: tex.Height()}, nil
}

// svgTexture renders an SVG so its ink, margins trimmed, is inkPx tall.
func svgTexture(data []byte, inkPx int) (texture, error) {
	// A first pass at 8x its natural size finds how much of the picture
	// is ink; the second renders at the height that makes the ink inkPx.
	_, w0, h0, _, err := rasterSVG(data, 0, 0)
	if err != nil {
		return texture{}, err
	}
	pix, w, h, stride, err := rasterSVG(data, w0*8, h0*8)
	if err != nil {
		return texture{}, err
	}
	b, ok := inkBounds(pix, w, h, stride)
	if !ok {
		return texture{}, errors.New("the SVG drew nothing")
	}
	H := renderHeight(inkPx, float64(b.Dy())/float64(h))
	pix, w, h, stride, err = rasterSVG(data, (H*w0+h0/2)/h0, H)
	if err != nil {
		return texture{}, err
	}
	if b, ok = inkBounds(pix, w, h, stride); !ok {
		return texture{}, errors.New("the SVG drew nothing")
	}
	px := cropRGBA(pix, stride, b)
	mem := gdk.NewMemoryTexture(b.Dx(), b.Dy(), gdk.MemoryR8G8B8A8, glib.NewBytes(px), uint(b.Dx()*4))
	return texture{tex: &mem.Texture, w: b.Dx(), h: b.Dy()}, nil
}

// rasterSVG renders data through gdk-pixbuf's SVG loader (librsvg), at
// w×h when both are set, else at its natural size. The pixels are
// non-premultiplied RGBA.
func rasterSVG(data []byte, w, h int) (pix []byte, pw, ph, stride int, err error) {
	loader, err := gdkpixbuf.NewPixbufLoaderWithType("svg")
	if err != nil {
		return nil, 0, 0, 0, err
	}
	if w > 0 && h > 0 {
		loader.SetSize(w, h)
	}
	if err := loader.Write(data); err != nil {
		_ = loader.Close()
		return nil, 0, 0, 0, err
	}
	if err := loader.Close(); err != nil {
		return nil, 0, 0, 0, err
	}
	pb := loader.Pixbuf()
	if pb == nil {
		return nil, 0, 0, 0, errors.New("the SVG loader returned no image")
	}
	if pb.NChannels() != 4 || !pb.HasAlpha() {
		return nil, 0, 0, 0, errors.New("the SVG loader returned no alpha channel")
	}
	return pb.ReadPixelBytes().Data(), pb.Width(), pb.Height(), pb.Rowstride(), nil
}
