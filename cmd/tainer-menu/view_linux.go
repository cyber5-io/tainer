//go:build linux

package main

import (
	"reflect"

	"fyne.io/systray"
	"github.com/diamondburned/gotk4-adwaita/pkg/adw"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"
)

// The window's content, section for section after the Mac menu's
// MenuContent, StatusHeader and PodRow, in Adwaita's own widgets. Every
// word and every state comes from buildView; this file only lays it out.

type menuWindow struct {
	a   *app
	win *adw.ApplicationWindow
	vs  viewState // what the last apply showed
	set bool      // apply has run at least once

	tainerLogo, cyber5Logo *logo

	chip              *gtk.Label
	pill              *gtk.Box
	pillLabel         *gtk.Label
	tone              string
	counts            *gtk.Label
	notes             *gtk.Box
	check             *menuItem
	pods              *gtk.Box
	podsScroll        *gtk.ScrolledWindow
	empty             *gtk.Label
	bulk              *menuItem
	newPod, dashboard *menuItem
	doctor            *menuItem
}

func newMenuWindow(a *app) *menuWindow {
	m := &menuWindow{a: a}
	m.win = adw.NewApplicationWindow(&gtkApp.Application)
	m.win.SetTitle(windowTitle)
	m.win.SetResizable(false)
	m.win.SetDefaultSize(windowWidth, -1)

	content := gtk.NewBox(gtk.OrientationVertical, 0)
	content.SetMarginStart(6)
	content.SetMarginEnd(6)
	content.SetMarginTop(2)
	content.SetMarginBottom(6)

	content.Append(m.brandHeader())
	content.Append(m.statusHeader())
	m.notes = gtk.NewBox(gtk.OrientationVertical, 0)
	content.Append(m.notes)
	m.check = newMenuItem("", iconSync, "", false, func() {
		if m.vs.Check.Enabled {
			go m.a.checkNow()
		}
	})
	content.Append(m.check.btn)
	content.Append(separator())

	heading := gtk.NewLabel("PODS")
	heading.AddCSSClass("tm-heading")
	heading.AddCSSClass("dim-label")
	heading.SetXAlign(0)
	heading.SetMarginStart(8)
	heading.SetMarginTop(6)
	heading.SetMarginBottom(4)
	content.Append(heading)

	m.pods = gtk.NewBox(gtk.OrientationVertical, 0)
	m.podsScroll = gtk.NewScrolledWindow()
	m.podsScroll.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	m.podsScroll.SetPropagateNaturalHeight(true)
	m.podsScroll.SetMaxContentHeight(visibleRows * podRowHeight)
	m.podsScroll.SetChild(m.pods)
	content.Append(m.podsScroll)
	m.empty = gtk.NewLabel("")
	m.empty.AddCSSClass("dim-label")
	fill(m.empty)
	m.empty.SetMarginStart(8)
	m.empty.SetMarginTop(6)
	m.empty.SetMarginBottom(6)
	content.Append(m.empty)
	m.bulk = newMenuItem("", iconDownload, "tm-link", false, func() {
		if m.vs.Bulk != nil && m.vs.Bulk.Enabled {
			m.a.updateAllPods()
		}
	})
	m.bulk.btn.SetMarginTop(2)
	content.Append(m.bulk.btn)
	content.Append(separator())

	m.newPod = newMenuItem("New Pod", iconNewPod, "", false, func() {
		if m.vs.DashboardHelp == "" {
			openURL(linkNewPod)
		}
	})
	content.Append(m.newPod.btn)
	content.Append(newMenuItem(openProjectItem, iconFolder, "", false, func() {
		go m.a.openExistingProject()
	}).btn)
	m.dashboard = newMenuItem("Open Control Dashboard", iconDashboard, "tm-teal", true, func() {
		if m.vs.DashboardHelp == "" {
			openURL(linkDashboard)
		}
	})
	content.Append(m.dashboard.btn)
	m.doctor = newMenuItem("", iconPulse, "", false, func() {
		if m.vs.Doctor.Enabled {
			m.a.runDoctor()
		}
	})
	content.Append(m.doctor.btn)
	quit := newMenuItem("Quit tainer menu", iconQuit, "", false, func() { systray.Quit() })
	quit.btn.AddCSSClass("dim-label")
	content.Append(quit.btn)
	content.Append(separator())
	content.Append(m.footer())

	view := adw.NewToolbarView()
	// Close only, as the Mac's popover: this window comes and goes from the
	// tray, so there is nothing to minimise or maximise.
	header := adw.NewHeaderBar()
	header.SetDecorationLayout(":close")
	view.AddTopBar(header)
	view.SetContent(content)
	view.SetSizeRequest(windowWidth, -1)
	m.win.SetContent(view)

	keys := gtk.NewEventControllerKey()
	keys.ConnectKeyPressed(func(keyval, _ uint, _ gdk.ModifierType) bool {
		if keyval == gdk.KEY_Escape {
			m.win.Close()
			return true
		}
		return false
	})
	m.win.AddController(keys)
	m.win.ConnectCloseRequest(func() bool {
		// Closing the window on an unanswered restart question is a Cancel.
		m.a.answerConfirm(false)
		if menu == m {
			menu = nil
		}
		return false
	})
	m.win.NotifyProperty("scale-factor", m.paintLogos)
	m.paintLogos()
	return m
}

func (m *menuWindow) brandHeader() gtk.Widgetter {
	row := gtk.NewBox(gtk.OrientationHorizontal, 0)
	row.SetMarginStart(4)
	row.SetMarginEnd(8)
	row.SetMarginTop(4)
	row.SetMarginBottom(8)
	m.tainerLogo = newLogo(tainerLogo, tainerLogoHeight)
	row.Append(logoButton(m.tainerLogo, linkTainer))
	m.chip = gtk.NewLabel("")
	m.chip.AddCSSClass("tm-chip")
	m.chip.AddCSSClass("dim-label")
	m.chip.SetHExpand(true)
	m.chip.SetHAlign(gtk.AlignEnd)
	m.chip.SetVAlign(gtk.AlignCenter)
	row.Append(m.chip)
	return row
}

func (m *menuWindow) statusHeader() gtk.Widgetter {
	row := gtk.NewBox(gtk.OrientationHorizontal, 9)
	row.SetMarginStart(8)
	row.SetMarginEnd(8)
	row.SetMarginBottom(8)
	m.pill = gtk.NewBox(gtk.OrientationHorizontal, 5)
	m.pill.AddCSSClass("tm-pill")
	m.pill.SetVAlign(gtk.AlignCenter)
	dot := gtk.NewBox(gtk.OrientationHorizontal, 0)
	dot.AddCSSClass("tm-dot")
	dot.SetVAlign(gtk.AlignCenter)
	m.pill.Append(dot)
	m.pillLabel = gtk.NewLabel("")
	m.pill.Append(m.pillLabel)
	row.Append(m.pill)
	m.counts = gtk.NewLabel("")
	fill(m.counts)
	row.Append(m.counts)
	return row
}

func (m *menuWindow) footer() gtk.Widgetter {
	m.cyber5Logo = newLogo(cyber5Logo, cyber5LogoHeight)
	b := logoButton(m.cyber5Logo, linkCyber5)
	b.SetHAlign(gtk.AlignStart)
	b.SetMarginStart(4)
	b.SetMarginTop(6)
	return b
}

func (m *menuWindow) paintLogos() {
	dark := adw.StyleManagerGetDefault().Dark()
	scale := m.win.ScaleFactor()
	m.tainerLogo.paint(dark, scale)
	m.cyber5Logo.paint(dark, scale)
}

// apply brings every widget in line with the app's current state.
func (m *menuWindow) apply() {
	vs := buildView(m.a.snapshot())
	prev, first := m.vs, !m.set
	m.vs, m.set = vs, true

	m.chip.SetLabel(vs.Version)
	m.pillLabel.SetLabel(vs.Pill)
	if c := toneClass(vs.Tone); c != m.tone {
		if m.tone != "" {
			m.pill.RemoveCSSClass(m.tone)
		}
		m.pill.AddCSSClass(c)
		m.tone = c
	}
	m.counts.SetMarkup(countsMarkup(vs.Counts))

	if first || vs.TainerNote != prev.TainerNote || vs.Confirm != prev.Confirm {
		m.buildNotes(vs)
	}
	c := vs.Check
	m.check.update(c.Title, symbolIcon(c.Symbol), c.Busy, c.Enabled)

	if first || !reflect.DeepEqual(vs.Rows, prev.Rows) {
		m.buildRows(vs.Rows)
	}
	m.podsScroll.SetVisible(len(vs.Rows) > 0)
	m.empty.SetLabel(vs.Empty)
	m.empty.SetVisible(len(vs.Rows) == 0)

	m.bulk.btn.SetVisible(vs.Bulk != nil)
	if b := vs.Bulk; b != nil {
		m.bulk.update(b.Title, symbolIcon(b.Symbol), b.Busy, b.Enabled)
		if b.Muted {
			m.bulk.tint("")
			m.bulk.btn.AddCSSClass("dim-label")
		} else {
			m.bulk.tint("tm-link")
			m.bulk.btn.RemoveCSSClass("dim-label")
		}
	}

	ready := vs.DashboardHelp == ""
	m.newPod.btn.SetSensitive(ready)
	m.dashboard.btn.SetSensitive(ready)
	m.newPod.btn.SetTooltipText(vs.DashboardHelp)
	m.dashboard.btn.SetTooltipText(vs.DashboardHelp)

	d := vs.Doctor
	m.doctor.update(d.Title, symbolIcon(d.Symbol), d.Busy, d.Enabled)
}

// buildNotes lays out the rows under the status header: the newer-tainer
// row (a button that installs it, or the passive line while it installs),
// or the restart question while an update waits for an answer.
func (m *menuWindow) buildNotes(vs viewState) {
	clearBox(m.notes)
	if vs.TainerNote != "" && vs.TainerClick {
		m.notes.Append(newMenuItem(vs.TainerNote, iconDownload, "tm-link", true, func() { m.a.updateTainer() }).btn)
	} else if vs.TainerNote != "" {
		line := gtk.NewBox(gtk.OrientationHorizontal, 10)
		line.SetMarginStart(8)
		line.SetMarginEnd(8)
		line.SetMarginTop(4)
		line.SetMarginBottom(8)
		line.AddCSSClass("tm-link")
		icon := gtk.NewImageFromIconName(iconDownload)
		icon.SetPixelSize(16)
		icon.SetVAlign(gtk.AlignStart)
		line.Append(icon)
		note := gtk.NewLabel(vs.TainerNote)
		note.AddCSSClass("tm-pod-title")
		wrap(note)
		line.Append(note)
		m.notes.Append(line)
	}
	if vs.Confirm != "" {
		q := gtk.NewLabel(vs.Confirm)
		q.AddCSSClass("tm-pod-title")
		wrap(q)
		q.SetMarginStart(8)
		q.SetMarginEnd(8)
		q.SetMarginTop(4)
		q.SetMarginBottom(2)
		m.notes.Append(q)
		m.notes.Append(newMenuItem("Update", iconDownload, "tm-link", true, func() { m.a.answerConfirm(true) }).btn)
		cancel := newMenuItem("Cancel", iconCancel, "", false, func() { m.a.answerConfirm(false) })
		cancel.btn.AddCSSClass("dim-label")
		m.notes.Append(cancel.btn)
	}
	m.notes.SetVisible(vs.TainerNote != "" || vs.Confirm != "")
}

func (m *menuWindow) buildRows(rows []podRow) {
	clearBox(m.pods)
	for _, r := range rows {
		m.pods.Append(m.podRow(r))
	}
}

func (m *menuWindow) podRow(r podRow) gtk.Widgetter {
	row := gtk.NewBox(gtk.OrientationHorizontal, 10)
	row.AddCSSClass("tm-pod")
	row.SetSizeRequest(-1, podRowHeight)
	if !r.Running {
		row.AddCSSClass("tm-stopped")
	}
	icon := gtk.NewImageFromIconName(podIcon(r))
	icon.SetPixelSize(16)
	if r.Running {
		icon.AddCSSClass("tm-teal")
	} else {
		icon.AddCSSClass("dim-label")
	}
	row.Append(icon)

	title := gtk.NewLabel(r.Title)
	title.AddCSSClass("tm-pod-title")
	fill(title)
	switch {
	case r.HasUpdate:
		title.AddCSSClass("tm-link")
		title.SetTooltipText(r.UpdateHelp)
	case !r.Running:
		title.AddCSSClass("dim-label")
	}
	row.Append(title)

	if r.Busy {
		if r.Note != "" {
			note := gtk.NewLabel(r.Note)
			note.AddCSSClass("dim-label")
			note.AddCSSClass("caption")
			row.Append(note)
		}
		spin := adw.NewSpinner()
		spin.SetSizeRequest(16, 16)
		spin.SetMarginEnd(6)
		spin.SetTooltipText(r.Working)
		row.Append(spin)
		return row
	}
	for _, act := range r.Actions {
		name := r.Name
		b := gtk.NewButtonFromIconName(actionIcon(act))
		b.AddCSSClass("flat")
		b.AddCSSClass("tm-act")
		if c := actionClass(act); c != "" {
			b.AddCSSClass(c)
		}
		b.SetVAlign(gtk.AlignCenter)
		b.SetTooltipText(act.label(name))
		b.ConnectClicked(func() { m.a.perform(act, name) })
		row.Append(b)
	}
	return row
}

// menuItem is one full-width row button: an icon (a spinner while busy)
// and a title.
type menuItem struct {
	btn   *gtk.Button
	icon  *gtk.Image
	spin  *adw.Spinner
	label *gtk.Label
	class string
}

func newMenuItem(title, icon, class string, strong bool, onClick func()) *menuItem {
	mi := &menuItem{
		btn:   gtk.NewButton(),
		icon:  gtk.NewImageFromIconName(icon),
		spin:  adw.NewSpinner(),
		label: gtk.NewLabel(title),
	}
	mi.icon.SetPixelSize(16)
	mi.spin.SetSizeRequest(16, 16)
	mi.spin.SetVisible(false)
	fill(mi.label)
	line := gtk.NewBox(gtk.OrientationHorizontal, 10)
	line.Append(mi.icon)
	line.Append(mi.spin)
	line.Append(mi.label)
	mi.btn.SetChild(line)
	mi.btn.AddCSSClass("flat")
	mi.btn.AddCSSClass("tm-item")
	if strong {
		mi.btn.AddCSSClass("tm-strong")
	}
	mi.tint(class)
	mi.btn.ConnectClicked(onClick)
	return mi
}

func (mi *menuItem) update(title, icon string, busy, enabled bool) {
	mi.label.SetLabel(title)
	mi.icon.SetFromIconName(icon)
	mi.icon.SetVisible(!busy)
	mi.spin.SetVisible(busy)
	mi.btn.SetSensitive(enabled)
}

func (mi *menuItem) tint(class string) {
	if class == mi.class {
		return
	}
	if mi.class != "" {
		mi.btn.RemoveCSSClass(mi.class)
	}
	if class != "" {
		mi.btn.AddCSSClass(class)
	}
	mi.class = class
}

func logoButton(l *logo, link string) *gtk.Button {
	b := gtk.NewButton()
	b.AddCSSClass("flat")
	b.AddCSSClass("tm-logo")
	b.SetChild(l.clamp)
	b.SetCursorFromName("pointer")
	b.ConnectClicked(func() { openURL(link) })
	return b
}

// fill makes a one-line label take the row's spare width, ellipsized, and
// keeps its natural width from pushing the fixed-width window wider.
func fill(l *gtk.Label) {
	l.SetXAlign(0)
	l.SetHExpand(true)
	l.SetEllipsize(pango.EllipsizeEnd)
	l.SetMaxWidthChars(1)
}

// wrap is fill for text that wraps instead.
func wrap(l *gtk.Label) {
	l.SetXAlign(0)
	l.SetHExpand(true)
	l.SetWrap(true)
	l.SetMaxWidthChars(1)
}

func separator() gtk.Widgetter {
	s := gtk.NewSeparator(gtk.OrientationHorizontal)
	s.SetMarginStart(4)
	s.SetMarginEnd(4)
	s.SetMarginTop(4)
	s.SetMarginBottom(4)
	return s
}

func clearBox(b *gtk.Box) {
	for c := b.FirstChild(); c != nil; c = b.FirstChild() {
		b.Remove(c)
	}
}
