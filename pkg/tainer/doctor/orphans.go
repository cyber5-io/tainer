package doctor

import (
	"context"
	"fmt"
	"sort"
	"strings"

	tainer "github.com/cyber5-io/tainer/pkg/tainer"
	"github.com/cyber5-io/tainer/pkg/tainer/engine"
	"github.com/cyber5-io/tainer/pkg/tainer/pod"
)

const orphansCheck = "orphaned containers"

// orphanedPods returns the pods the engine holds that no registered project
// owns. The pinned control pod is infrastructure and is never one of them;
// the routers carry no pod label, so they never appear in pod.List at all.
func orphanedPods(pods []pod.Pod, registered []string) []pod.Pod {
	known := make(map[string]bool, len(registered))
	for _, n := range registered {
		known[n] = true
	}
	var out []pod.Pod
	for _, p := range pods {
		if !known[p.Name] && !tainer.IsPinnedProject(p.Name) {
			out = append(out, p)
		}
	}
	return out
}

// checkOrphans spots containers left behind by a delete that couldn't reach
// the engine: they name a pod that no registered project owns. With Fix it
// force-removes them. It runs only when the caller supplied the registry.
func (d *run) checkOrphans(ctx context.Context, eng *engine.Client) {
	if d.opts.RegisteredPods == nil {
		return
	}
	d.start(orphansCheck)
	if eng == nil || !d.agentUp {
		d.add(Result{Name: orphansCheck, Status: StatusSkip, Detail: "waiting on tainer"})
		return
	}
	pods, err := pod.List(ctx, eng)
	d.orphanResult(pods, err, func(name string) error { return eng.Remove(ctx, name, true) })
}

// orphanResult renders the check from an engine listing. remove is only
// called under Fix, once per orphaned container.
func (d *run) orphanResult(pods []pod.Pod, listErr error, remove func(name string) error) {
	if d.opts.RegisteredPods == nil {
		return
	}
	if listErr != nil {
		d.add(Result{Name: orphansCheck, Status: StatusWarn,
			Detail: "couldn't look: " + listErr.Error(),
			Hint:   "run `tainer doctor` again once tainer's back up"})
		return
	}
	orphans := orphanedPods(pods, d.opts.RegisteredPods)
	if len(orphans) == 0 {
		d.add(Result{Name: orphansCheck, Status: StatusOK, Detail: "nothing left behind"})
		return
	}
	// An empty registry beside live pods means the projects file is
	// unreadable or belongs to another home folder, not that every pod is
	// debris. Never remove on that evidence. (registry.SelfHeal prunes
	// registrations, but nothing outside tests calls it, so a pruned
	// registration can't turn a live pod into an orphan within a run.)
	if len(d.opts.RegisteredPods) == 0 {
		d.add(Result{Name: orphansCheck, Status: StatusWarn,
			Detail: "tainer's project list is empty but pods are running, so nothing was cleared",
			Hint:   "check the projects file and that you're in your own home folder, then run `tainer doctor` again"})
		return
	}
	names := make([]string, 0, len(orphans))
	for _, p := range orphans {
		names = append(names, p.Name)
	}
	sort.Strings(names)
	list := strings.Join(names, ", ")

	if !d.opts.Fix {
		d.add(Result{Name: orphansCheck, Status: StatusWarn,
			Detail: "no project owns the containers of: " + list,
			Hint:   "run `tainer doctor --fix` to clear them"})
		return
	}
	var failed []string
	for _, p := range orphans {
		for _, c := range p.Containers {
			if c.Name == "" {
				continue
			}
			if err := remove(c.Name); err != nil {
				failed = append(failed, p.Name)
				break
			}
		}
	}
	if len(failed) > 0 {
		d.add(Result{Name: orphansCheck, Status: StatusWarn,
			Detail: fmt.Sprintf("couldn't clear every container left behind by %s", strings.Join(failed, ", ")),
			Hint:   "run `tainer doctor --fix` again"})
		return
	}
	d.add(Result{Name: orphansCheck, Status: StatusOK,
		Detail: "cleared the containers left behind by " + list, Fixed: true})
}
