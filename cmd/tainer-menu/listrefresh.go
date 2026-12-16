package main

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

// The registry merge, after the Mac menu's ListRefresher: `tainer list
// --json` names every registered project, so pods the watch stream has
// never reported still get a (stopped) row. The stream keeps owning live
// state; a failed refresh keeps the previous list.

// listInterval is how often the list is refreshed, as on the Mac.
var listInterval = time.Minute

// listedProject is one entry of `tainer list --json`.
type listedProject struct {
	Name   string
	Domain string
	Path   string // the project folder; "" when the CLI didn't send one
}

// parseList reads the single `{"v":1,"projects":[...]}` document; false
// for an error envelope, a malformed document, or no output at all.
func parseList(lines []string) ([]listedProject, bool) {
	var doc struct {
		Projects *[]struct {
			Name   *string `json:"name"`
			Domain string  `json:"domain"`
			Path   string  `json:"path"`
		} `json:"projects"`
	}
	text := strings.Join(lines, "\n")
	if text == "" || json.Unmarshal([]byte(text), &doc) != nil || doc.Projects == nil {
		return nil, false
	}
	out := make([]listedProject, 0, len(*doc.Projects))
	for _, p := range *doc.Projects {
		if p.Name == nil {
			return nil, false
		}
		out = append(out, listedProject{Name: *p.Name, Domain: p.Domain, Path: p.Path})
	}
	return out, true
}

// refreshList runs `list --json` and folds a good answer into the state.
func (a *app) refreshList() {
	r := execCLI(a.ctx, a.cli, []string{"list", "--json"}, "")
	projects, ok := parseList(r.lines)
	if !r.ran || !ok {
		return
	}
	a.mu.Lock()
	a.listed = projects
	a.mu.Unlock()
	onStateChanged()
}

// runListLoop refreshes at once, then every listInterval until ctx ends.
func (a *app) runListLoop(ctx context.Context) {
	for {
		a.refreshList()
		select {
		case <-ctx.Done():
			return
		case <-time.After(listInterval):
		}
	}
}
