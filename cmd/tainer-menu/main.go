// tainer-menu — the tray face of the tainer stack on Linux.
//
// It consumes the `tainer watch --json` event stream and renders the
// stack's health as the brand mark in the system tray.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"runtime"
	"sync"
	"time"

	"fyne.io/systray"
)

var version = "dev"

// openPopup toggles tainer's own window and presentPopup brings it up;
// window_linux.go assigns both.
var (
	openPopup    = func(*app) {}
	presentPopup = func(*app) {}
)

// runApp runs the tray (and on Linux the window's main loop) until quit.
// window_linux.go swaps in the GTK application; elsewhere it is the tray
// alone.
var runApp = func(onReady, onExit func()) { systray.Run(onReady, onExit) }

// appReady hands the window layer the app once the tray is up.
var appReady = func(*app) {}

// onStateChanged tells an open window to redraw. It is called with a.mu
// released, so the redraw can take the lock.
var onStateChanged = func() {}

const (
	spinnerFrame = 160 * time.Millisecond
	tainerCLI    = "/opt/tainer/bin/tainer"
)

type appState int

const (
	stateIdle       appState = iota // healthy, no pods running
	stateActive                     // healthy, pods running
	stateRecovering                 // stack unreachable, watchdogs at work
	stateFailed                     // daemon reports healing failed
)

type podInfo struct {
	Name    string
	Domain  string
	Running bool
	Ready   bool // stopped with its parts in place, so it starts fast
}

type app struct {
	icons iconSet
	ctx   context.Context
	cli   string

	bg sync.WaitGroup // background update work, so tests can wait it out

	mu             sync.Mutex // guards everything below
	state          appState
	engine         EngineData
	pods           []podInfo
	listed         []listedProject // every registered project, from `list --json`
	updates        updateState
	openingFolders map[string]bool // folders Open Existing Project is starting
	picking        bool            // the folder picker is open
	stopSpinner    chan struct{}
	busy           map[string]bool // pods with an action in flight
	doctor         doctorRun
	doctorGen      int
}

// snapshot copies out what the popup renders.
func (a *app) snapshot() snapshot {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := snapshot{
		Version: version,
		Engine:  a.engine.State,
		Pods:    append([]podInfo(nil), a.pods...),
		Listed:  append([]listedProject(nil), a.listed...),
		Busy:    make(map[string]bool, len(a.busy)),
		Doctor:  a.doctor,
	}
	for k, v := range a.busy {
		s.Busy[k] = v
	}
	u := a.updates
	if u.tainer != nil && u.tainer.UpdateAvailable {
		s.TainerUpdate = u.tainer.Available
	}
	s.TainerBusy = u.tainerBusy
	s.PodUpdates = make(map[string]string, len(u.pods))
	for k, v := range u.pods {
		s.PodUpdates[k] = v
	}
	s.Checking, s.CheckOutcome, s.Bulk = u.checking, u.outcome, u.bulk
	if u.bulk.Outcome != nil {
		o := *u.bulk.Outcome
		s.Bulk.Outcome = &o
	}
	if u.confirm != nil {
		s.Confirm = append([]string(nil), u.confirm...)
	}
	return s
}

func main() {
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	markStarted()
	// Set before Run, so the item goes on the bus already saying it is
	// not a menu: hosts then send a left click to Activate. A tap before
	// onReady waits in openRequests.
	systray.SetOnTapped(requestOpen)
	ctx, cancel := context.WithCancel(context.Background())
	runApp(func() { onReady(ctx) }, cancel)
	// give runWatch's cancel path a moment to reap the watch child.
	time.Sleep(200 * time.Millisecond)
}

func onReady(ctx context.Context) {
	a := &app{icons: buildTrayIcons(runtime.GOOS, os.Getenv("TAINER_MENU_ICON")), ctx: ctx, cli: tainerCLI}
	a.setBarIcon(a.icons.idle, a.icons.idleTemplate)
	systray.SetTooltip("tainer")
	appReady(a)

	open := systray.AddMenuItem("Open tainer", "")
	quit := systray.AddMenuItem("Quit tainer menu", "")
	go func() {
		for range open.ClickedCh {
			presentPopup(a)
		}
	}()
	go func() {
		<-quit.ClickedCh
		systray.Quit()
	}()
	go func() {
		for range openRequests {
			openPopup(a)
		}
	}()

	go startTrayHeal()

	go func() {
		_ = runWatch(ctx, tainerCLI, a.onEvent)
	}()
	go a.runListLoop(ctx)
	go a.runUpdateLoop(ctx)
	// Safety net for an update that was interrupted: bring back the pods it stopped.
	// The Mac's "Restarting N pods…" header reads the resume file, which only its self-update writes; revisit when Linux updates itself.
	go a.runResume()
}

func (a *app) setBarIcon(icon trayIcon, template bool) {
	if template {
		systray.SetTemplateIcon(icon[0], icon[0])
	} else {
		setTrayIcon(icon)
	}
}

// onEvent folds one watch event into the app state and re-renders.
// hello carries the full pod list (and resyncs after any reconnect);
// pod events are deltas for a single row.
func (a *app) onEvent(e Event) {
	if a.fold(e) {
		onStateChanged()
	}
}

// fold applies e under the lock and reports whether anything changed.
func (a *app) fold(e Event) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch {
	case e.Hello != nil:
		a.pods = a.pods[:0]
		for _, p := range e.Hello.Pods {
			a.pods = append(a.pods, podFromData(p))
		}
		a.engine = e.Hello.Engine
	case e.Engine != nil:
		a.engine = *e.Engine
	case e.Pod != nil:
		np := podFromData(*e.Pod)
		found := false
		for i := range a.pods {
			if a.pods[i].Name == np.Name {
				a.pods[i] = np
				found = true
				break
			}
		}
		if !found {
			a.pods = append(a.pods, np)
		}
	default:
		return false
	}
	a.applyEngine()
	return true
}

func podFromData(p PodData) podInfo {
	// A partial pod has containers up, so it counts as running (as on the Mac).
	return podInfo{
		Name: p.Name, Domain: p.Domain,
		Running: p.State == "running" || p.State == "partial",
		Ready:   p.State == "stopped" && p.Total > 0,
	}
}

// applyEngine derives the app state from the last engine state and pod
// table. Caller holds a.mu.
func (a *app) applyEngine() {
	switch a.engine.State {
	case "recovering":
		a.setState(stateRecovering)
	case "failed":
		a.setState(stateFailed)
	default:
		for _, p := range a.pods {
			if p.Running {
				a.setState(stateActive)
				return
			}
		}
		a.setState(stateIdle)
	}
}

// setState swaps the tray icon, managing the spinner goroutine for the
// recovering state. Caller holds a.mu.
func (a *app) setState(s appState) {
	if s == a.state {
		return
	}
	if a.state == stateRecovering && a.stopSpinner != nil {
		close(a.stopSpinner)
		a.stopSpinner = nil
	}
	a.state = s
	switch s {
	case stateIdle:
		a.setBarIcon(a.icons.idle, a.icons.idleTemplate)
	case stateActive:
		a.setBarIcon(a.icons.active, a.icons.activeTemplate)
	case stateFailed:
		a.setBarIcon(a.icons.failed, a.icons.failedTemplate)
	case stateRecovering:
		stop := make(chan struct{})
		a.stopSpinner = stop
		go func() {
			i := 0
			t := time.NewTicker(spinnerFrame)
			defer t.Stop()
			for {
				select {
				case <-stop:
					return
				case <-t.C:
					// A tick can win the select after setState has already
					// moved on; paint only while this spinner is still current.
					a.mu.Lock()
					if a.stopSpinner == stop {
						a.setBarIcon(a.icons.recover_[i%len(a.icons.recover_)], a.icons.spinnerTemplate)
					}
					a.mu.Unlock()
					i++
				}
			}
		}()
	}
}
