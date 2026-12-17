package main

// launchGate decides what an application activate does. The first one is
// this launch's own and shows nothing (the menu starts in the tray).
// Later ones are second launches asking for the window; one that arrives
// before the app is ready is held and served once it is.
type launchGate struct {
	launched, ready, pending bool
}

// activate reports whether this activate should present the window now.
func (g *launchGate) activate() bool {
	if !g.launched {
		g.launched = true
		return false
	}
	if !g.ready {
		g.pending = true
		return false
	}
	return true
}

// markReady records that the app is ready and reports whether a held
// activate should present the window now.
func (g *launchGate) markReady() bool {
	g.ready = true
	p := g.pending
	g.pending = false
	return p
}
