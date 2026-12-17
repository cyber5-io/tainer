//go:build linux

package main

import (
	_ "embed"
	"errors"
	"fmt"
	"os"

	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gdkpixbuf/v2"
	"github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

// The logos are the Mac app's own @2x rasters (the complete brand marks;
// no vector of them exists). Each is laid out at its Mac size in logical
// pixels and drawn from a texture of exactly that size times the window's
// scale: at 2x the @2x pixels as they are, at 1x scaled down once, here.

var (
	//go:embed assets/logo-tainer-dark@2x.png
	logoTainerDark []byte
	//go:embed assets/logo-tainer-light@2x.png
	logoTainerLight []byte
	//go:embed assets/logo-cyber5-dark@2x.png
	logoCyber5Dark []byte
	//go:embed assets/logo-cyber5-light@2x.png
	logoCyber5Light []byte
)

// logo is a brand mark in a picture, repainted when the colour scheme or
// the scale changes. The "-dark" asset is the one for dark backgrounds.
//
// A picture asks for its texture's size in pixels as logical pixels, so a
// 2x texture would lay out twice too big; the clamp holds it to the
// logical width, and the height follows from the aspect.
type logo struct {
	pic         *gtk.Picture
	clamp       *adw.Clamp
	light, dark []byte
	height      int // logical pixels
}

func newLogo(light, dark []byte, height int) *logo {
	pic := gtk.NewPicture()
	pic.SetCanShrink(true)
	pic.SetContentFit(gtk.ContentFitContain)
	clamp := adw.NewClamp()
	clamp.SetChild(pic)
	return &logo{pic: pic, clamp: clamp, light: light, dark: dark, height: height}
}

type textureKey struct {
	data  *byte
	scale int
}

type texture struct {
	tex  *gdk.Texture
	plan logoPlan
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
		if t, err = logoTexture(data, l.height, scale); err != nil {
			fmt.Fprintln(os.Stderr, "tainer-menu: logo:", err)
			return
		}
		textures[key] = t
	}
	l.pic.SetPaintable(t.tex)
	l.pic.SetSizeRequest(t.plan.W, t.plan.H)
	l.clamp.SetMaximumSize(t.plan.W)
	l.clamp.SetTighteningThreshold(t.plan.W)
}

// logoTexture decodes a PNG and lays it on a texture per planLogo.
func logoTexture(data []byte, height, scale int) (texture, error) {
	loader, err := gdkpixbuf.NewPixbufLoaderWithType("png")
	if err != nil {
		return texture{}, err
	}
	if err := loader.Write(data); err != nil {
		_ = loader.Close()
		return texture{}, err
	}
	if err := loader.Close(); err != nil {
		return texture{}, err
	}
	pb := loader.Pixbuf()
	if pb == nil {
		return texture{}, errors.New("the PNG decoded to nothing")
	}
	if pb.NChannels() != 4 || !pb.HasAlpha() || pb.BitsPerSample() != 8 {
		return texture{}, errors.New("the logo is not 8-bit RGBA")
	}
	plan := planLogo(pb.Width(), pb.Height(), height, scale)
	if !plan.Native(pb.Width(), pb.Height()) {
		pb = pb.ScaleSimple(plan.ScaleW, plan.ScaleH, gdkpixbuf.InterpHyper)
		if pb == nil {
			return texture{}, errors.New("scaling the logo failed")
		}
	}
	px := cropRGBA(pb.ReadPixelBytes().Data(), pb.Rowstride(), box{X1: plan.ScaleW, Y1: plan.ScaleH})
	px = padRGBA(px, plan.ScaleW, plan.ScaleH, plan.DevW)
	mem := gdk.NewMemoryTexture(plan.DevW, plan.ScaleH, gdk.MemoryR8G8B8A8, glib.NewBytes(px), uint(plan.DevW*4))
	return texture{tex: &mem.Texture, plan: plan}, nil
}
