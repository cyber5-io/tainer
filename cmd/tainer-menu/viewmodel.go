package main

import (
	"fmt"
	"net/url"
	"sort"
	"strings"
)

// The popup's view model: a pure derivation of what the window shows from
// the app state. Wording mirrors the Mac menu (StackState.swift,
// ViewModels.swift) so both apps say the same thing.

const (
	linkTainer    = "https://tainer.dev/go/tainerapp"
	linkCyber5    = "https://cyber5.io/go/tainerapp"
	linkDashboard = "https://my.tainer.me"
	linkNewPod    = "https://my.tainer.me/new"
)

func browseURL(domain string) string { return "https://" + domain }

func manageURL(pod string) string {
	return (&url.URL{Scheme: "https", Host: "my.tainer.me", Path: "/pods/" + pod}).String()
}

// snapshot is the app state the popup renders, copied out under the lock.
type snapshot struct {
	Version string
	Engine  string // "" until the first hello; then healthy | recovering | failed
	Pods    []podInfo
	Listed  []listedProject
	Busy    map[string]bool
	Doctor  doctorRun

	TainerUpdate string            // the newer tainer release; "" when none
	TainerBusy   bool              // tainer's own update is running
	PodUpdates   map[string]string // pod -> the parts with an update
	Checking     bool
	CheckOutcome checkOutcome
	Bulk         bulkRun
	Confirm      []string // running pods an update asks about; nil when not asking
}

type pillTone int

const (
	toneHealthy pillTone = iota
	toneRecovering
	toneUnreachable
)

type podAction int

const (
	actOpen podAction = iota
	actRestart
	actStop
	actStart
	actManage
	actUpdate
)

func (a podAction) label(pod string) string {
	switch a {
	case actOpen:
		return "Open " + pod + " in browser"
	case actRestart:
		return "Restart " + pod
	case actStop:
		return "Stop " + pod
	case actStart:
		return "Start " + pod
	case actUpdate:
		return "Update " + pod
	default:
		return "Manage " + pod
	}
}

// teal reports whether the action's icon carries the brand tint.
func (a podAction) teal() bool { return a == actStart || a == actManage }

// verb is the CLI verb for the actions the CLI runs.
func (a podAction) verb() string {
	switch a {
	case actRestart:
		return "restart"
	case actStop:
		return "stop"
	case actStart:
		return "start"
	}
	return ""
}

type podRow struct {
	Name    string
	Domain  string
	Title   string // the domain when known, else the name
	Running bool
	Ready   bool // stopped with its parts in place (the Mac's filled box)
	Busy    bool
	Working string // accessible label while busy
	Actions []podAction

	HasUpdate  bool
	UpdateHelp string
	Updating   bool   // the pod "Update all pods" is on now
	Note       string // shown beside the spinner
}

type checkRow struct {
	Title   string
	Symbol  rowSymbol
	Busy    bool
	Enabled bool
}

type bulkRow struct {
	Title   string
	Symbol  rowSymbol
	Busy    bool
	Enabled bool
	Muted   bool
}

type countSegment struct {
	Text       string
	Emphasised bool
}

type rowSymbol int

const (
	symbolPulse rowSymbol = iota
	symbolCheck
	symbolWarning
	symbolSync
	symbolDownload
)

type outcomeKind int

const (
	outcomeHealthy outcomeKind = iota
	outcomeFixed
	outcomeFailing
	outcomeCouldNotRun
)

// doctorOutcome is what a finished doctor run found.
type doctorOutcome struct {
	Kind   outcomeKind
	Fixed  int
	Check  string
	Detail string
}

// doctorRun is the doctor row's state: idle, running, or showing an outcome.
type doctorRun struct {
	Running bool
	Done    *doctorOutcome
}

type doctorRow struct {
	Title   string
	Symbol  rowSymbol
	Busy    bool
	Enabled bool
}

type viewState struct {
	Version       string
	Pill          string
	Tone          pillTone
	Counts        string
	Rows          []podRow
	Empty         string // shown instead of rows when there are none
	DashboardHelp string // why the dashboard button is disabled; "" when enabled
	Doctor        doctorRow
	TainerNote    string
	// TainerClick arms the note: clicking it installs the newer tainer.
	TainerClick bool
	Check       checkRow
	Bulk        *bulkRow // nil when hidden
	Confirm     string   // the restart warning awaiting an answer
}

func buildView(s snapshot) viewState {
	v := viewState{Version: s.Version}
	all := allPods(s.Pods, s.Listed)
	running := 0
	for _, p := range all {
		if p.Running {
			running++
		}
	}
	switch s.Engine {
	case "":
		v.Pill, v.Tone, v.Counts = "CONNECTING", toneRecovering, "Tainer is getting ready"
		v.DashboardHelp = "tainer is starting up…"
	case "healthy":
		v.Pill, v.Tone = "HEALTHY", toneHealthy
		if len(all) == 0 {
			v.Counts = "No pods yet"
		} else {
			v.Counts = fmt.Sprintf("%d of %d pods running", running, len(all))
		}
	case "failed":
		v.Pill, v.Tone, v.Counts = "UNREACHABLE", toneUnreachable, "Tainer is not responding"
		v.DashboardHelp = "tainer is not responding"
	default:
		v.Pill, v.Tone, v.Counts = "RECOVERING", toneRecovering, "Tainer is getting ready"
		v.DashboardHelp = "tainer is starting up…"
	}

	for _, p := range all {
		r := podRow{Name: p.Name, Domain: p.Domain, Title: p.Name, Running: p.Running, Ready: p.Ready}
		if p.Domain != "" {
			r.Title = p.Domain
		}
		parts, hasUpdate := s.PodUpdates[p.Name]
		if hasUpdate {
			r.HasUpdate, r.UpdateHelp = true, "Update available"
			if parts != "" {
				r.UpdateHelp += ": " + parts
			}
		}
		r.Updating = s.Bulk.Current == p.Name
		r.Busy = s.Busy[p.Name] || r.Updating
		switch {
		case r.Busy:
			r.Working = "Working on " + p.Name
			if r.Updating {
				r.Note = "updating…"
			}
		case p.Running:
			r.Actions = []podAction{actOpen, actRestart, actStop, actManage}
		default:
			r.Actions = []podAction{actStart, actManage}
		}
		// Pod updates wait while "Update all pods" runs.
		if !r.Busy && hasUpdate && !s.Bulk.Running {
			r.Actions = append([]podAction{actUpdate}, r.Actions...)
		}
		v.Rows = append(v.Rows, r)
	}
	if len(v.Rows) == 0 {
		v.Empty = "No pods yet"
	}
	v.Doctor = buildDoctorRow(s.Doctor)
	// An unanswered restart question takes the update rows' place.
	if s.Confirm != nil {
		v.Confirm = podsWarning(s.Confirm)
	} else if s.TainerBusy {
		v.TainerNote = "Updating tainer…"
	} else if s.TainerUpdate != "" {
		v.TainerNote = "tainer " + s.TainerUpdate + " is ready — install it"
		v.TainerClick = true
	}
	v.Check = buildCheckRow(s.Checking, s.CheckOutcome)
	// The bulk row shows while there are 2+ pod updates, and stays through a
	// run and its outcome even though the run empties the update list.
	if len(v.Rows) > 0 && (len(s.PodUpdates) >= 2 || s.Bulk.Running || s.Bulk.Outcome != nil) {
		b := buildBulkRow(s.Bulk)
		v.Bulk = &b
	}
	return v
}

func buildCheckRow(checking bool, o checkOutcome) checkRow {
	switch {
	case checking:
		return checkRow{Title: "Checking for updates…", Symbol: symbolSync, Busy: true}
	case o == checkUpToDate:
		return checkRow{Title: "Up to date", Symbol: symbolCheck, Enabled: true}
	case o == checkCouldNot:
		return checkRow{Title: "Couldn't check for updates", Symbol: symbolWarning, Enabled: true}
	}
	return checkRow{Title: "Check for updates", Symbol: symbolSync, Enabled: true}
}

func buildBulkRow(b bulkRun) bulkRow {
	switch {
	case b.Running:
		return bulkRow{Title: "Updating all pods…", Symbol: symbolDownload, Busy: true, Muted: true}
	case b.Outcome == nil:
		return bulkRow{Title: "Update all pods", Symbol: symbolDownload, Enabled: true}
	case b.Outcome.Failed == 0:
		return bulkRow{Title: "All pods updated", Symbol: symbolCheck, Muted: true}
	}
	noun := "pods"
	if b.Outcome.Updated == 1 {
		noun = "pod"
	}
	return bulkRow{Title: fmt.Sprintf("%d %s updated, %d failed", b.Outcome.Updated, noun, b.Outcome.Failed), Symbol: symbolWarning, Muted: true}
}

// podsWarning is the question before an update restarts running pods.
func podsWarning(names []string) string {
	if len(names) == 1 {
		return names[0] + " restarts while it updates."
	}
	return strings.Join(names, ", ") + " restart while they update."
}

// allPods is the stream's pods plus registered projects the stream has not
// reported (shown as stopped), running first, then by name.
func allPods(stream []podInfo, listed []listedProject) []podInfo {
	known := make(map[string]bool, len(stream))
	for _, p := range stream {
		known[p.Name] = true
	}
	pods := append([]podInfo(nil), stream...)
	for _, l := range listed {
		if !known[l.Name] {
			known[l.Name] = true
			pods = append(pods, podInfo{Name: l.Name, Domain: l.Domain})
		}
	}
	sort.SliceStable(pods, func(i, j int) bool {
		if pods[i].Running != pods[j].Running {
			return pods[i].Running
		}
		return pods[i].Name < pods[j].Name
	})
	return pods
}

func buildDoctorRow(run doctorRun) doctorRow {
	switch {
	case run.Running:
		return doctorRow{Title: "Running doctor…", Symbol: symbolPulse, Busy: true}
	case run.Done == nil:
		return doctorRow{Title: "Run Doctor — check & heal", Symbol: symbolPulse, Enabled: true}
	}
	o := run.Done
	switch o.Kind {
	case outcomeFixed:
		noun := "issues"
		if o.Fixed == 1 {
			noun = "issue"
		}
		return doctorRow{Title: fmt.Sprintf("Fixed: %d %s", o.Fixed, noun), Symbol: symbolCheck, Enabled: true}
	case outcomeFailing:
		title := "Doctor found a problem"
		if o.Check != "" {
			title = "Needs attention: " + o.Check
		}
		return doctorRow{Title: title, Symbol: symbolWarning, Enabled: true}
	case outcomeCouldNotRun:
		return doctorRow{Title: "Doctor couldn't run — see notification", Symbol: symbolWarning, Enabled: true}
	default:
		return doctorRow{Title: "Everything looks healthy", Symbol: symbolCheck, Enabled: true}
	}
}

// countSegments splits digit runs out so the view can embolden them.
func countSegments(line string) []countSegment {
	var out []countSegment
	start := 0
	for i := 0; i <= len(line); i++ {
		if i == len(line) || (i > start && isDigit(line[i]) != isDigit(line[start])) {
			if i > start {
				out = append(out, countSegment{line[start:i], isDigit(line[start])})
			}
			start = i
		}
	}
	return out
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }
