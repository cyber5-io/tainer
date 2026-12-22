package main

import (
	"fmt"
	"reflect"
	"testing"
)

func TestViewModelPillPerState(t *testing.T) {
	pods := []podInfo{{Name: "blog", Running: true}, {Name: "shop"}}
	cases := []struct {
		name   string
		engine string
		pods   []podInfo
		pill   string
		tone   pillTone
		counts string
	}{
		{"before the first hello", "", nil, "CONNECTING", toneRecovering, "Tainer is getting ready"},
		{"healthy with pods", "healthy", pods, "HEALTHY", toneHealthy, "1 of 2 pods running"},
		{"healthy and idle", "healthy", []podInfo{{Name: "shop"}}, "HEALTHY", toneHealthy, "0 of 1 pods running"},
		{"healthy, nothing yet", "healthy", nil, "HEALTHY", toneHealthy, "No pods yet"},
		{"recovering", "recovering", pods, "RECOVERING", toneRecovering, "Tainer is getting ready"},
		{"failed", "failed", pods, "UNREACHABLE", toneUnreachable, "Tainer is not responding"},
		{"unknown state reads as recovering", "rebooting", pods, "RECOVERING", toneRecovering, "Tainer is getting ready"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := buildView(snapshot{Engine: c.engine, Pods: c.pods})
			if v.Pill != c.pill || v.Tone != c.tone || v.Counts != c.counts {
				t.Fatalf("got (%q, %v, %q), want (%q, %v, %q)", v.Pill, v.Tone, v.Counts, c.pill, c.tone, c.counts)
			}
		})
	}
}

func TestViewModelCountSegmentsEmboldenDigits(t *testing.T) {
	got := countSegments("12 of 3 pods running")
	want := []countSegment{{"12", true}, {" of ", false}, {"3", true}, {" pods running", false}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if got := countSegments("No pods yet"); !reflect.DeepEqual(got, []countSegment{{"No pods yet", false}}) {
		t.Fatalf("got %+v", got)
	}
	if got := countSegments(""); len(got) != 0 {
		t.Fatalf("empty line must have no segments, got %+v", got)
	}
}

func TestViewModelPartialPodCountsAsRunning(t *testing.T) {
	if !podFromData(PodData{Name: "blog", State: "partial"}).Running {
		t.Fatal("a partial pod has containers up, so it counts as running")
	}
	if podFromData(PodData{Name: "blog", State: "stopped"}).Running {
		t.Fatal("stopped is not running")
	}
}

func TestViewModelRowsRunningFirstThenAlphabetical(t *testing.T) {
	v := buildView(snapshot{Engine: "healthy", Pods: []podInfo{
		{Name: "zeta"}, {Name: "beta", Running: true}, {Name: "alpha"}, {Name: "gamma", Running: true},
	}})
	var got []string
	for _, r := range v.Rows {
		got = append(got, r.Name)
	}
	if want := []string{"beta", "gamma", "alpha", "zeta"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestViewModelRowsDoNotReorderTheSnapshot(t *testing.T) {
	pods := []podInfo{{Name: "b"}, {Name: "a", Running: true}}
	buildView(snapshot{Engine: "healthy", Pods: pods})
	if pods[0].Name != "b" {
		t.Fatal("buildView must not sort the caller's slice")
	}
}

func TestViewModelButtonSets(t *testing.T) {
	v := buildView(snapshot{Engine: "healthy", Pods: []podInfo{
		{Name: "blog", Domain: "blog.tainer.me", Running: true}, {Name: "shop"},
	}})
	if got, want := v.Rows[0].Actions, []podAction{actOpen, actRestart, actStop, actManage}; !reflect.DeepEqual(got, want) {
		t.Fatalf("running row: got %v, want %v", got, want)
	}
	if got, want := v.Rows[1].Actions, []podAction{actStart, actManage}; !reflect.DeepEqual(got, want) {
		t.Fatalf("stopped row: got %v, want %v", got, want)
	}
}

func TestViewModelActionLabelsAndTints(t *testing.T) {
	labels := map[podAction]string{
		actOpen:    "Open blog in browser",
		actRestart: "Restart blog",
		actStop:    "Stop blog",
		actStart:   "Start blog",
		actManage:  "Manage blog",
	}
	for a, want := range labels {
		if got := a.label("blog"); got != want {
			t.Errorf("%v: got %q, want %q", a, got, want)
		}
	}
	for _, a := range []podAction{actStart, actManage} {
		if !a.teal() {
			t.Errorf("%v is tinted teal on the Mac", a)
		}
	}
	for _, a := range []podAction{actOpen, actRestart, actStop} {
		if a.teal() {
			t.Errorf("%v uses the plain icon colour on the Mac", a)
		}
	}
}

func TestViewModelRowTitleIsTheDomainWhenKnown(t *testing.T) {
	v := buildView(snapshot{Engine: "healthy", Pods: []podInfo{
		{Name: "blog", Domain: "blog.tainer.me", Running: true}, {Name: "shop"},
	}})
	if v.Rows[0].Title != "blog.tainer.me" || v.Rows[1].Title != "shop" {
		t.Fatalf("titles: %q, %q", v.Rows[0].Title, v.Rows[1].Title)
	}
	if v.Rows[0].Domain != "blog.tainer.me" || !v.Rows[0].Running || v.Rows[1].Running {
		t.Fatalf("row fields: %+v", v.Rows)
	}
}

func TestViewModelBusyRowShowsWorkingState(t *testing.T) {
	v := buildView(snapshot{Engine: "healthy",
		Pods: []podInfo{{Name: "blog", Running: true}, {Name: "shop"}},
		Busy: map[string]bool{"blog": true},
	})
	blog, shop := v.Rows[0], v.Rows[1]
	if !blog.Busy || len(blog.Actions) != 0 || blog.Working != "Working on blog" {
		t.Fatalf("busy row: %+v", blog)
	}
	if shop.Busy || len(shop.Actions) == 0 || shop.Working != "" {
		t.Fatalf("idle row: %+v", shop)
	}
}

func TestViewModelEmptyStateCopy(t *testing.T) {
	if v := buildView(snapshot{Engine: "healthy"}); v.Empty != "No pods yet" || len(v.Rows) != 0 {
		t.Fatalf("empty: %q, rows %d", v.Empty, len(v.Rows))
	}
	if v := buildView(snapshot{Engine: "healthy", Pods: []podInfo{{Name: "a"}}}); v.Empty != "" {
		t.Fatalf("a list with pods has no empty state, got %q", v.Empty)
	}
}

func TestViewModelEveryPodGetsARowNoOverflow(t *testing.T) {
	var pods []podInfo
	for i := range 40 {
		pods = append(pods, podInfo{Name: fmt.Sprintf("pod%02d", i)})
	}
	if v := buildView(snapshot{Engine: "healthy", Pods: pods}); len(v.Rows) != 40 {
		t.Fatalf("the list scrolls, it never truncates: got %d rows", len(v.Rows))
	}
}

func TestViewModelDashboardGate(t *testing.T) {
	cases := map[string]string{
		"healthy":    "",
		"":           "tainer is starting up…",
		"recovering": "tainer is starting up…",
		"failed":     "tainer is not responding",
	}
	for engine, want := range cases {
		if got := buildView(snapshot{Engine: engine}).DashboardHelp; got != want {
			t.Errorf("engine %q: got %q, want %q", engine, got, want)
		}
	}
}

func TestViewModelDoctorRow(t *testing.T) {
	cases := []struct {
		run     doctorRun
		title   string
		symbol  rowSymbol
		busy    bool
		enabled bool
	}{
		{doctorRun{}, "Run Doctor — check & heal", symbolPulse, false, true},
		{doctorRun{Running: true}, "Running doctor…", symbolPulse, true, false},
		{doctorRun{Done: &doctorOutcome{Kind: outcomeHealthy}}, "Everything looks healthy", symbolCheck, false, true},
		{doctorRun{Done: &doctorOutcome{Kind: outcomeFixed, Fixed: 1}}, "Fixed: 1 issue", symbolCheck, false, true},
		{doctorRun{Done: &doctorOutcome{Kind: outcomeFixed, Fixed: 3}}, "Fixed: 3 issues", symbolCheck, false, true},
		{doctorRun{Done: &doctorOutcome{Kind: outcomeFailing, Check: "dns"}}, "Needs attention: dns", symbolWarning, false, true},
		{doctorRun{Done: &doctorOutcome{Kind: outcomeFailing}}, "Doctor found a problem", symbolWarning, false, true},
		{doctorRun{Done: &doctorOutcome{Kind: outcomeCouldNotRun}}, "Doctor couldn't run — see notification", symbolWarning, false, true},
	}
	for _, c := range cases {
		d := buildView(snapshot{Engine: "healthy", Doctor: c.run}).Doctor
		if d.Title != c.title || d.Symbol != c.symbol || d.Busy != c.busy || d.Enabled != c.enabled {
			t.Errorf("%+v: got %+v", c.run, d)
		}
	}
}

func TestViewModelVersionChip(t *testing.T) {
	if v := buildView(snapshot{Version: "1.7.0"}); v.Version != "1.7.0" {
		t.Fatalf("got %q", v.Version)
	}
}

func TestViewModelLinks(t *testing.T) {
	if got := browseURL("blog.tainer.me"); got != "https://blog.tainer.me" {
		t.Errorf("browse: %q", got)
	}
	if linkNewPod != "https://my.tainer.me/new" || linkDashboard != "https://my.tainer.me" {
		t.Errorf("dashboard links: %q, %q", linkNewPod, linkDashboard)
	}
	if got := manageURL("blog"); got != "https://my.tainer.me/pods/blog" {
		t.Errorf("manage: %q", got)
	}
	if got := manageURL("my blog"); got != "https://my.tainer.me/pods/my%20blog" {
		t.Errorf("manage escapes the path: %q", got)
	}
}

func TestViewModelListedProjectsJoinAsStoppedRows(t *testing.T) {
	v := buildView(snapshot{
		Engine: "healthy",
		Pods:   []podInfo{{Name: "blog", Domain: "blog.tainer.me", Running: true}},
		Listed: []listedProject{
			{Name: "blog", Domain: "stale.tainer.me"},
			{Name: "archive", Domain: "archive.tainer.me"},
			{Name: "zine"},
		},
	})
	var got []string
	for _, r := range v.Rows {
		got = append(got, fmt.Sprintf("%s/%s/%v", r.Name, r.Title, r.Running))
	}
	want := []string{"blog/blog.tainer.me/true", "archive/archive.tainer.me/false", "zine/zine/false"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("the stream owns live state, listed projects add stopped rows: got %v, want %v", got, want)
	}
	if v.Counts != "1 of 3 pods running" {
		t.Fatalf("counts cover every pod: %q", v.Counts)
	}
	if r := v.Rows[1]; !reflect.DeepEqual(r.Actions, []podAction{actStart, actManage}) {
		t.Fatalf("a listed pod starts and manages: %v", r.Actions)
	}
}

func TestViewModelListedOnlyIsNotEmpty(t *testing.T) {
	v := buildView(snapshot{Engine: "healthy", Listed: []listedProject{{Name: "blog"}}})
	if v.Empty != "" || len(v.Rows) != 1 || v.Counts != "0 of 1 pods running" {
		t.Fatalf("got %+v", v)
	}
}

func TestViewModelTainerReleaseIsAButton(t *testing.T) {
	if v := buildView(snapshot{Engine: "healthy"}); v.TainerNote != "" || v.TainerClick {
		t.Fatalf("no release, no note: %+v", v)
	}
	v := buildView(snapshot{Engine: "healthy", TainerUpdate: "1.7.1"})
	if v.TainerNote != "tainer 1.7.1 is ready — install it" || !v.TainerClick {
		t.Fatalf("got %q click=%v", v.TainerNote, v.TainerClick)
	}
}

func TestViewModelTainerUpdateRunningShowsAndDisarms(t *testing.T) {
	v := buildView(snapshot{Engine: "healthy", TainerUpdate: "1.7.1", TainerBusy: true})
	if v.TainerNote != "Updating tainer…" || v.TainerClick {
		t.Fatalf("got %q click=%v", v.TainerNote, v.TainerClick)
	}
}

func TestViewModelCheckRowPerState(t *testing.T) {
	cases := []struct {
		name string
		s    snapshot
		want checkRow
	}{
		{"idle", snapshot{}, checkRow{Title: "Check for updates", Symbol: symbolSync, Enabled: true}},
		{"checking", snapshot{Checking: true, CheckOutcome: checkUpToDate}, checkRow{Title: "Checking for updates…", Symbol: symbolSync, Busy: true}},
		{"up to date", snapshot{CheckOutcome: checkUpToDate}, checkRow{Title: "Up to date", Symbol: symbolCheck, Enabled: true}},
		{"could not check", snapshot{CheckOutcome: checkCouldNot}, checkRow{Title: "Couldn't check for updates", Symbol: symbolWarning, Enabled: true}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := buildView(c.s).Check; got != c.want {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestViewModelBulkRowVisibility(t *testing.T) {
	pods := []podInfo{{Name: "a"}, {Name: "b"}, {Name: "c"}}
	one := map[string]string{"a": ""}
	two := map[string]string{"a": "", "b": ""}
	cases := []struct {
		name string
		s    snapshot
		want bool
	}{
		{"one pod update", snapshot{Pods: pods, PodUpdates: one}, false},
		{"two pod updates", snapshot{Pods: pods, PodUpdates: two}, true},
		{"a run in flight empties the list", snapshot{Pods: pods, Bulk: bulkRun{Running: true, Current: "a"}}, true},
		{"an outcome on show", snapshot{Pods: pods, Bulk: bulkRun{Outcome: &bulkOutcome{Updated: 2}}}, true},
		{"no pods to list", snapshot{PodUpdates: two}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := buildView(c.s).Bulk != nil; got != c.want {
				t.Fatalf("visible %v, want %v", got, c.want)
			}
		})
	}
}

func TestViewModelBulkRowPerState(t *testing.T) {
	pods := []podInfo{{Name: "a"}, {Name: "b"}}
	two := map[string]string{"a": "", "b": ""}
	cases := []struct {
		name string
		bulk bulkRun
		want bulkRow
	}{
		{"idle", bulkRun{}, bulkRow{Title: "Update all pods", Symbol: symbolDownload, Enabled: true}},
		{"running", bulkRun{Running: true, Current: "a"}, bulkRow{Title: "Updating all pods…", Symbol: symbolDownload, Busy: true, Muted: true}},
		{"all updated", bulkRun{Outcome: &bulkOutcome{Updated: 2}}, bulkRow{Title: "All pods updated", Symbol: symbolCheck, Muted: true}},
		{"some failed", bulkRun{Outcome: &bulkOutcome{Updated: 1, Failed: 1}}, bulkRow{Title: "1 pod updated, 1 failed", Symbol: symbolWarning, Muted: true}},
		{"plural", bulkRun{Outcome: &bulkOutcome{Updated: 2, Failed: 3}}, bulkRow{Title: "2 pods updated, 3 failed", Symbol: symbolWarning, Muted: true}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := buildView(snapshot{Pods: pods, PodUpdates: two, Bulk: c.bulk}).Bulk
			if got == nil || *got != c.want {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestViewModelPodWithAnUpdateLeadsWithIt(t *testing.T) {
	v := buildView(snapshot{Engine: "healthy",
		Pods:       []podInfo{{Name: "blog", Running: true}, {Name: "shop"}, {Name: "wiki"}},
		PodUpdates: map[string]string{"blog": "web, db", "shop": ""},
	})
	rows := map[string]podRow{}
	for _, r := range v.Rows {
		rows[r.Name] = r
	}
	if r := rows["blog"]; !r.HasUpdate || r.UpdateHelp != "Update available: web, db" ||
		!reflect.DeepEqual(r.Actions, []podAction{actUpdate, actOpen, actRestart, actStop, actManage}) {
		t.Fatalf("blog: %+v", r)
	}
	if r := rows["shop"]; !r.HasUpdate || r.UpdateHelp != "Update available" ||
		!reflect.DeepEqual(r.Actions, []podAction{actUpdate, actStart, actManage}) {
		t.Fatalf("shop: %+v", r)
	}
	if r := rows["wiki"]; r.HasUpdate || r.UpdateHelp != "" || r.Actions[0] == actUpdate {
		t.Fatalf("wiki: %+v", r)
	}
	if actUpdate.label("blog") != "Update blog" {
		t.Fatalf("label %q", actUpdate.label("blog"))
	}
}

func TestViewModelBulkRunHidesUpdateButtonsAndMarksTheCurrentPod(t *testing.T) {
	v := buildView(snapshot{Engine: "healthy",
		Pods:       []podInfo{{Name: "blog"}, {Name: "shop"}},
		PodUpdates: map[string]string{"shop": ""},
		Bulk:       bulkRun{Running: true, Current: "blog"},
	})
	blog, shop := v.Rows[0], v.Rows[1]
	if !blog.Updating || !blog.Busy || blog.Note != "updating…" || len(blog.Actions) != 0 || blog.Working != "Working on blog" {
		t.Fatalf("the pod being updated shows the spinner and note: %+v", blog)
	}
	if !reflect.DeepEqual(shop.Actions, []podAction{actStart, actManage}) || shop.Note != "" {
		t.Fatalf("other pods lose the update button while the run goes: %+v", shop)
	}
}

func TestViewModelConfirmAsksAboutRunningPods(t *testing.T) {
	v := buildView(snapshot{Engine: "healthy", Confirm: []string{"blog"}})
	if v.Confirm != "blog restarts while it updates." {
		t.Fatalf("got %q", v.Confirm)
	}
	v = buildView(snapshot{Engine: "healthy", Confirm: []string{"blog", "shop"}})
	if v.Confirm != "blog, shop restart while they update." {
		t.Fatalf("got %q", v.Confirm)
	}
	if v := buildView(snapshot{Engine: "healthy"}); v.Confirm != "" {
		t.Fatalf("no question, no line: %q", v.Confirm)
	}
}

func TestViewModelConfirmTakesTheUpdateRowsPlace(t *testing.T) {
	asking := buildView(snapshot{Engine: "healthy", TainerUpdate: "1.7.0", Confirm: []string{"blog"}})
	if asking.TainerNote != "" || asking.Confirm == "" {
		t.Fatalf("the question replaces the update rows: %+v", asking)
	}
	answered := buildView(snapshot{Engine: "healthy", TainerUpdate: "1.7.0"})
	if answered.TainerNote == "" || answered.Confirm != "" {
		t.Fatalf("an answer restores them: %+v", answered)
	}
}

// The Mac's pod symbol: a stopped pod whose parts are in place restarts fast
// and shows the filled box; anything else shows the outline.
func TestViewModelStoppedPodWithItsPartsShowsTheFilledBox(t *testing.T) {
	cases := []struct {
		data  PodData
		ready bool
	}{
		{PodData{Name: "a", State: "stopped", Total: 3}, true},
		{PodData{Name: "b", State: "stopped", Total: 0}, false},
		{PodData{Name: "c", State: "running", Running: 3, Total: 3}, false},
		{PodData{Name: "d", State: "partial", Running: 1, Total: 3}, false},
	}
	for _, c := range cases {
		p := podFromData(c.data)
		if p.Ready != c.ready {
			t.Errorf("%s: Ready = %v, want %v", c.data.Name, p.Ready, c.ready)
		}
		v := buildView(snapshot{Engine: "healthy", Pods: []podInfo{p}})
		if v.Rows[0].Ready != c.ready {
			t.Errorf("%s: row Ready = %v, want %v", c.data.Name, v.Rows[0].Ready, c.ready)
		}
		want := iconPod
		if c.ready {
			want = iconPodReady
		}
		if got := podIcon(v.Rows[0]); got != want {
			t.Errorf("%s: icon %q, want %q", c.data.Name, got, want)
		}
	}
	// A project only the registry knows has never been set up: outline.
	v := buildView(snapshot{Engine: "healthy", Listed: []listedProject{{Name: "new"}}})
	if v.Rows[0].Ready || podIcon(v.Rows[0]) != iconPod {
		t.Error("a registry-only project shows the outline box")
	}
}
