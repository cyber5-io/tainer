package main

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"
)

// Updates, after the Mac menu's UpdateChecker, BulkUpdate and the update
// half of ActionRunner/AppModel. `update --check --json` runs shortly after
// launch, once a day, after an update and on "Check for updates"; it only
// checks, and a failed check is silent and keeps the previous answer. On
// Linux tainer itself updates with its package, so a newer tainer is only
// noted; pod updates run from the menu.

var (
	updateLaunchDelay = 10 * time.Second
	updateInterval    = 24 * time.Hour
	// updateOutcomeHold is how long the check and bulk rows show how they ended.
	updateOutcomeHold = 4 * time.Second
)

// reservedUpdateTargets are words the CLI always reads as update targets,
// never as a project name.
var reservedUpdateTargets = map[string]bool{"core": true, "tainer": true, "menu": true, "resume": true}

// releaseInfo is the `tainer` object of `update --check --json`.
type releaseInfo struct {
	Installed       string `json:"installed"`
	Available       string `json:"available"`
	UpdateAvailable bool   `json:"updateAvailable"`
	Notes           string `json:"notes"`
}

// updateCheckDoc is what a check found.
type updateCheckDoc struct {
	Tainer *releaseInfo
	Pods   map[string]string // only pods with an update: name -> parts
	// The release couldn't be fetched and nothing was cached.
	ReleaseUnavailable bool
}

type checkOutcome int

const (
	checkNone checkOutcome = iota
	checkUpToDate
	checkCouldNot
)

type bulkOutcome struct{ Updated, Failed int }

// bulkRun is the "Update all pods" row's state.
type bulkRun struct {
	Running bool
	Current string // the pod being updated now
	Outcome *bulkOutcome
}

// updateState is the update half of the app state. Guarded by app.mu.
type updateState struct {
	tainer     *releaseInfo
	pods       map[string]string
	checking   bool
	recheck    bool // a check was asked for while one ran
	tainerBusy bool // tainer's own update is running
	outcome    checkOutcome
	outcomeGen int
	bulk       bulkRun
	bulkGen    int
	confirm    []string // running pods the pending update asks about
	pending    []string // the update the question is for
	pendingAll bool     // the pending update is "Update all pods"
}

// parseUpdateCheck reads the single document of `update --check --json`
// tolerantly; false for an error envelope, a malformed document, one
// without any check keys, or no output.
func parseUpdateCheck(lines []string) (updateCheckDoc, bool) {
	var doc struct {
		Pods *[]struct {
			Name            *string `json:"name"`
			UpdateAvailable bool    `json:"updateAvailable"`
			Parts           string  `json:"parts"`
		} `json:"pods"`
		Tainer       *releaseInfo     `json:"tainer"`
		Menu         *json.RawMessage `json:"menu"`
		CheckedAt    *string          `json:"checkedAt"`
		ReleaseCheck string           `json:"releaseCheck"`
		Error        *json.RawMessage `json:"error"`
	}
	text := strings.Join(lines, "\n")
	if text == "" || json.Unmarshal([]byte(text), &doc) != nil {
		return updateCheckDoc{}, false
	}
	if doc.Error != nil || (doc.Pods == nil && doc.CheckedAt == nil && doc.Tainer == nil && doc.Menu == nil) {
		return updateCheckDoc{}, false
	}
	out := updateCheckDoc{Tainer: doc.Tainer, Pods: map[string]string{}, ReleaseUnavailable: doc.ReleaseCheck == "unavailable"}
	if doc.Pods != nil {
		for _, p := range *doc.Pods {
			if p.Name == nil {
				return updateCheckDoc{}, false
			}
			if p.UpdateAvailable {
				out.Pods[*p.Name] = p.Parts
			}
		}
	}
	return out, true
}

// hasUpdates reports whether the last answer found anything. Caller holds a.mu.
func (a *app) hasUpdates() bool {
	return (a.updates.tainer != nil && a.updates.tainer.UpdateAvailable) || len(a.updates.pods) > 0
}

// runUpdateLoop checks after updateLaunchDelay, then every updateInterval
// until ctx ends.
func (a *app) runUpdateLoop(ctx context.Context) {
	wait := updateLaunchDelay
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		a.checkUpdates()
		wait = updateInterval
	}
}

// checkUpdates runs one check. A call while one runs asks for one more run
// once it finishes, so a re-check after an update is never lost.
func (a *app) checkUpdates() { a.runCheck() }

// checkNow is "Check for updates": a check whose end shows on its row for
// updateOutcomeHold — "Up to date" or "Couldn't check for updates". Found
// updates show as their rows instead.
func (a *app) checkNow() {
	succeeded, ran := a.runCheck()
	if !ran {
		return
	}
	a.mu.Lock()
	outcome := checkNone
	switch {
	case !succeeded:
		outcome = checkCouldNot
	case !a.hasUpdates():
		outcome = checkUpToDate
	}
	a.updates.outcomeGen++
	gen := a.updates.outcomeGen
	a.updates.outcome = outcome
	a.mu.Unlock()
	onStateChanged()
	if outcome == checkNone {
		return
	}
	a.spawn(func() {
		time.Sleep(updateOutcomeHold)
		a.mu.Lock()
		rest := a.updates.outcomeGen == gen
		if rest {
			a.updates.outcome = checkNone
		}
		a.mu.Unlock()
		if rest {
			onStateChanged()
		}
	})
}

// runCheck returns whether the last run got an answer; ran is false when
// this call only queued a re-check.
func (a *app) runCheck() (succeeded, ran bool) {
	a.mu.Lock()
	if a.updates.checking {
		a.updates.recheck = true
		a.mu.Unlock()
		return false, false
	}
	a.updates.checking = true
	a.mu.Unlock()
	onStateChanged()
	for {
		a.mu.Lock()
		a.updates.recheck = false
		a.mu.Unlock()
		succeeded = a.checkOnce()
		a.mu.Lock()
		again := a.updates.recheck && a.ctx.Err() == nil
		if !again {
			a.updates.checking = false
		}
		a.mu.Unlock()
		if !again {
			break
		}
	}
	onStateChanged()
	return succeeded, true
}

// checkOnce is false when the check didn't run, failed, or couldn't reach
// the release.
func (a *app) checkOnce() bool {
	r := execCLI(a.ctx, a.cli, []string{"update", "--check", "--json"}, "")
	doc, ok := parseUpdateCheck(r.lines)
	if !r.ran || !ok {
		return false
	}
	a.mu.Lock()
	a.updates.tainer = doc.Tainer
	a.updates.pods = doc.Pods
	a.mu.Unlock()
	return !doc.ReleaseUnavailable
}

// updateOne runs `update <pod> --json` with the row busy, and reports
// whether it ran and succeeded; failures go to a notification.
func (a *app) updateOne(pod string) bool {
	a.mu.Lock()
	if a.busy[pod] {
		a.mu.Unlock()
		return false
	}
	target := pod
	if reservedUpdateTargets[pod] {
		// Updated by its folder path, which the CLI never mistakes for a target.
		target = ""
		for _, l := range a.listed {
			if l.Name == pod {
				target = l.Path
			}
		}
	}
	if target == "" {
		a.mu.Unlock()
		notify(pod + ": update it from its folder with tainer update ./" + pod)
		return false
	}
	if a.busy == nil {
		a.busy = map[string]bool{}
	}
	a.busy[pod] = true
	a.mu.Unlock()
	onStateChanged()
	ctx, cancel := actionContext()
	_, msg := runCLI(ctx, a.cli, []string{"update", target, "--json"}, false)
	cancel()
	a.mu.Lock()
	delete(a.busy, pod)
	a.mu.Unlock()
	onStateChanged()
	wakeWatch()
	if msg != "" {
		notify(pod + ": " + msg)
		return false
	}
	return true
}

// updateTainer is the newer-tainer row's click: the CLI updates tainer
// itself (download, checksum, pkexec apt), then the menu re-checks so the
// row clears. Clicks while it runs, or with nothing to install, do nothing.
func (a *app) updateTainer() {
	a.mu.Lock()
	if a.updates.tainerBusy || a.updates.tainer == nil || !a.updates.tainer.UpdateAvailable {
		a.mu.Unlock()
		return
	}
	a.updates.tainerBusy = true
	a.mu.Unlock()
	onStateChanged()
	a.spawn(func() {
		_, msg := runCLI(a.ctx, a.cli, []string{"update", "core", "--yes", "--json"}, false)
		a.mu.Lock()
		a.updates.tainerBusy = false
		a.mu.Unlock()
		onStateChanged()
		if msg != "" {
			notify("tainer couldn’t update: " + msg)
			return
		}
		a.checkUpdates()
	})
}

// updatePods is a pod row's update button: running pods restart while they
// update, so it asks first. Not while "Update all pods" runs.
func (a *app) updatePods(names []string) {
	a.requestUpdate(names, false)
}

// updateAllPods is "Update all pods": one pod at a time, in the order the
// menu lists them. A click while a run is in flight does nothing.
func (a *app) updateAllPods() {
	a.mu.Lock()
	names := make([]string, 0, len(a.updates.pods))
	for n := range a.updates.pods {
		names = append(names, n)
	}
	sort.Strings(names)
	var listed []string
	for _, p := range allPods(a.pods, a.listed) {
		listed = append(listed, p.Name)
	}
	a.mu.Unlock()
	a.requestUpdate(bulkOrder(names, listed), true)
}

func (a *app) requestUpdate(names []string, all bool) {
	a.mu.Lock()
	if len(names) == 0 || a.updates.bulk.Running || a.updates.confirm != nil {
		a.mu.Unlock()
		return
	}
	running := map[string]bool{}
	for _, p := range a.pods {
		if p.Running {
			running[p.Name] = true
		}
	}
	var ask []string
	for _, n := range names {
		if running[n] {
			ask = append(ask, n)
		}
	}
	if ask != nil {
		a.updates.confirm, a.updates.pending, a.updates.pendingAll = ask, names, all
		a.mu.Unlock()
		onStateChanged()
		return
	}
	a.mu.Unlock()
	a.spawn(func() { a.startUpdate(names, all) })
}

// answerConfirm is the restart question's Update (true) or Cancel (false).
func (a *app) answerConfirm(ok bool) {
	a.mu.Lock()
	names, all := a.updates.pending, a.updates.pendingAll
	asked := a.updates.confirm != nil
	a.updates.confirm, a.updates.pending, a.updates.pendingAll = nil, nil, false
	a.mu.Unlock()
	if !asked {
		return
	}
	onStateChanged()
	if ok {
		a.spawn(func() { a.startUpdate(names, all) })
	}
}

func (a *app) startUpdate(names []string, all bool) {
	if !all {
		for _, n := range names {
			a.updateOne(n)
		}
		a.checkUpdates()
		return
	}
	a.mu.Lock()
	if a.updates.bulk.Running {
		a.mu.Unlock()
		return
	}
	a.updates.bulkGen++
	gen := a.updates.bulkGen
	a.updates.bulk = bulkRun{Running: true}
	a.mu.Unlock()
	var o bulkOutcome
	for _, n := range names {
		a.mu.Lock()
		a.updates.bulk.Current = n
		a.mu.Unlock()
		onStateChanged()
		if a.updateOne(n) {
			o.Updated++
		} else {
			o.Failed++
		}
	}
	a.mu.Lock()
	a.updates.bulk = bulkRun{Outcome: &o}
	a.mu.Unlock()
	onStateChanged()
	a.spawn(func() {
		time.Sleep(updateOutcomeHold)
		a.mu.Lock()
		rest := a.updates.bulkGen == gen && !a.updates.bulk.Running
		if rest {
			a.updates.bulk.Outcome = nil
		}
		a.mu.Unlock()
		if rest {
			onStateChanged()
		}
	})
	a.checkUpdates()
}

// spawn runs f in the background, tracked by a.bg.
func (a *app) spawn(f func()) {
	a.bg.Add(1)
	go func() {
		defer a.bg.Done()
		f()
	}()
}

// bulkOrder is names in the order the menu lists them, so the run walks
// down the visible list; names not in the list follow in their own order.
func bulkOrder(names, listed []string) []string {
	wanted := map[string]bool{}
	for _, n := range names {
		wanted[n] = true
	}
	var out []string
	seen := map[string]bool{}
	for _, n := range listed {
		if wanted[n] && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	for _, n := range names {
		if !seen[n] {
			out = append(out, n)
		}
	}
	return out
}

// runResume is the launch-time safety net: it brings back pods an
// interrupted update left stopped, if any. Its output is ignored.
func (a *app) runResume() {
	execCLI(a.ctx, a.cli, []string{"update", "resume"}, "")
}
