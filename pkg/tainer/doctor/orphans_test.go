package doctor

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/cyber5-io/tainer/pkg/tainer/pod"
)

func podOf(name string, containers ...string) pod.Pod {
	p := pod.Pod{Name: name}
	for _, c := range containers {
		p.Containers = append(p.Containers, pod.Container{Name: c})
	}
	return p
}

// A pod the engine knows but the registry doesn't is flagged; registered
// pods and the pinned control pod never are.
func TestOrphanedPods(t *testing.T) {
	pods := []pod.Pod{podOf("a", "tainer-a-web"), podOf("b", "tainer-b-web"), podOf("control", "tainer-control-app")}
	got := orphanedPods(pods, []string{"a"})
	if len(got) != 1 || got[0].Name != "b" {
		t.Fatalf("orphans = %+v, want only b", got)
	}
}

func TestOrphansWarnWithoutFix(t *testing.T) {
	d := &run{opts: Options{RegisteredPods: []string{"a"}}}
	var removed []string
	d.orphanResult([]pod.Pod{podOf("a", "tainer-a-web"), podOf("b", "tainer-b-web", "tainer-b-db")}, nil,
		func(n string) error { removed = append(removed, n); return nil })
	r := d.report.Results[0]
	if r.Name != "orphaned containers" || r.Status != StatusWarn || !strings.Contains(r.Detail, "b") || r.Hint == "" || r.Fixed {
		t.Fatalf("result = %+v", r)
	}
	if len(removed) != 0 {
		t.Fatalf("removed %v without --fix", removed)
	}
}

func TestOrphansFixRemovesOnlyOrphans(t *testing.T) {
	d := &run{opts: Options{Fix: true, RegisteredPods: []string{"a"}}}
	var removed []string
	d.orphanResult([]pod.Pod{podOf("a", "tainer-a-web"), podOf("b", "tainer-b-web", "tainer-b-db")}, nil,
		func(n string) error { removed = append(removed, n); return nil })
	if want := []string{"tainer-b-web", "tainer-b-db"}; !reflect.DeepEqual(removed, want) {
		t.Fatalf("removed = %v, want %v", removed, want)
	}
	r := d.report.Results[0]
	if r.Status != StatusOK || !r.Fixed {
		t.Fatalf("result = %+v", r)
	}
}

func TestOrphansFixFailureStaysWarn(t *testing.T) {
	d := &run{opts: Options{Fix: true, RegisteredPods: []string{"a"}}}
	d.orphanResult([]pod.Pod{podOf("a", "tainer-a-web"), podOf("b", "tainer-b-web")}, nil, func(string) error { return errors.New("busy") })
	r := d.report.Results[0]
	if r.Status != StatusWarn || r.Fixed || !strings.Contains(r.Detail, "b") || strings.Contains(r.Detail, "tainer-b-web") {
		t.Fatalf("result = %+v", r)
	}
}

// An empty registry next to live pods means the registry is unreadable or
// from another home folder, not that every pod is debris: never remove.
func TestOrphansEmptyRegistryNeverRemoves(t *testing.T) {
	{
		d := &run{opts: Options{Fix: true, RegisteredPods: []string{}}}
		d.orphanResult([]pod.Pod{podOf("a", "tainer-a-web"), podOf("b", "tainer-b-web")}, nil,
			func(n string) error { t.Fatalf("removed %s", n); return nil })
		r := d.report.Results[0]
		if r.Status != StatusWarn || r.Fixed || r.Hint == "" || strings.Contains(strings.ToLower(r.Detail+r.Hint), "engine") {
			t.Fatalf("result = %+v", r)
		}
	}
}

func TestOrphansNoneIsOK(t *testing.T) {
	d := &run{opts: Options{RegisteredPods: []string{"a"}}}
	d.orphanResult([]pod.Pod{podOf("a", "tainer-a-web")}, nil, nil)
	if r := d.report.Results[0]; r.Status != StatusOK {
		t.Fatalf("result = %+v", r)
	}
}

// Couldn't list: a gentle warn, never a failure, and nothing is removed.
func TestOrphansListErrorIsDegraded(t *testing.T) {
	d := &run{opts: Options{Fix: true, RegisteredPods: []string{"a"}}}
	d.orphanResult(nil, errors.New("socket gone"), func(string) error { t.Fatal("removed"); return nil })
	r := d.report.Results[0]
	if r.Status != StatusWarn || !strings.Contains(r.Detail, "couldn't look") {
		t.Fatalf("result = %+v", r)
	}
}

func TestOrphansEngineDownSkips(t *testing.T) {
	d := &run{opts: Options{RegisteredPods: []string{"a"}}}
	d.checkOrphans(t.Context(), nil)
	if r := d.report.Results[0]; r.Status != StatusSkip || r.Name != "orphaned containers" {
		t.Fatalf("result = %+v", r)
	}
}

// Without a registry list the check can't tell orphans from pods: it stays quiet.
func TestOrphansNeedRegistry(t *testing.T) {
	d := &run{}
	d.orphanResult([]pod.Pod{podOf("b", "tainer-b-web")}, nil, nil)
	if len(d.report.Results) != 0 {
		t.Fatalf("results = %+v", d.report.Results)
	}
}
