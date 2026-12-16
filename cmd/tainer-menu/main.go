// tainer-menu — the tray face of the tainer stack on Linux.
//
// It consumes the `tainer watch --json` event stream and renders the
// stack's health as the brand mark in the system tray.
package main

import (
	"context"
	"os"
	"os/exec"
	"sync"
	"time"

	"fyne.io/systray"
)

var version = "dev"

// openPopup shows tainer's own window; the popup task assigns it.
var openPopup = func() {}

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
}

type app struct {
	icons iconSet

	mu          sync.Mutex // guards state, engine, pods, stopSpinner
	state       appState
	engine      EngineData
	pods        []podInfo
	stopSpinner chan struct{}
}

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	systray.Run(func() { onReady(ctx) }, cancel)
	// give runWatch's cancel path a moment to reap the watch child.
	time.Sleep(200 * time.Millisecond)
}

func onReady(ctx context.Context) {
	a := &app{icons: buildIconsStyle(os.Getenv("TAINER_MENU_ICON"))}
	a.setBarIcon(a.icons.idle, a.icons.idleTemplate)
	systray.SetTooltip("tainer")

	systray.SetOnTapped(func() { openPopup() })
	open := systray.AddMenuItem("Open tainer", "")
	doctor := systray.AddMenuItem("Run Doctor — check & heal", "")
	quit := systray.AddMenuItem("Quit tainer menu", "")
	go func() {
		for range open.ClickedCh {
			openPopup()
		}
	}()
	go func() {
		for range doctor.ClickedCh {
			runDoctorFix()
		}
	}()
	go func() {
		<-quit.ClickedCh
		systray.Quit()
	}()

	go startTrayHeal()

	go func() {
		_ = runWatch(ctx, tainerCLI, a.onEvent)
	}()
}

func (a *app) setBarIcon(b []byte, template bool) {
	if template {
		systray.SetTemplateIcon(b, b)
	} else {
		systray.SetIcon(b)
	}
}

// onEvent folds one watch event into the app state and re-renders.
// hello carries the full pod list (and resyncs after any reconnect);
// pod events are deltas for a single row.
func (a *app) onEvent(e Event) {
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
		return
	}
	a.applyEngine()
}

func podFromData(p PodData) podInfo {
	// A partial pod has containers up, so it counts as running (as on the Mac).
	return podInfo{Name: p.Name, Domain: p.Domain, Running: p.State == "running" || p.State == "partial"}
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
					a.setBarIcon(a.icons.recover_[i%len(a.icons.recover_)], a.icons.spinnerTemplate)
					i++
				}
			}
		}()
	}
}

// runDoctorFix fires the installed tainer doctor and lets it work on its own.
func runDoctorFix() {
	cmd := exec.Command(tainerCLI, "doctor", "--fix", "--json")
	if err := cmd.Start(); err != nil {
		return
	}
	go func() { _ = cmd.Wait() }()
}
