package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/cyber5-io/tainer/pkg/tainer/engine"
	"github.com/cyber5-io/tainer/pkg/tainer/manifest"
	"github.com/cyber5-io/tainer/pkg/tainer/pod"
	"github.com/cyber5-io/tainer/pkg/tainer/registry"
	"github.com/cyber5-io/tainer/pkg/tainer/runtime"
	"github.com/cyber5-io/tainer/pkg/tainer/tui"
)

// stdinIsTerminal is a variable so tests can stand in for a real terminal.
var stdinIsTerminal = func() bool { return tui.IsTTY(os.Stdin.Fd()) }

type deleteFlags struct {
	clean, nuke, yes bool
}

// parseDeleteArgs reads delete's flags, which may come before or after the
// pod's name, and returns the positional arguments in order.
func parseDeleteArgs(args []string) (deleteFlags, []string, error) {
	var f deleteFlags
	fs := flag.NewFlagSet("delete", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.BoolVar(&f.clean, "clean", false, "")
	fs.BoolVar(&f.nuke, "nuke", false, "")
	fs.BoolVar(&f.yes, "yes", false, "")
	fs.BoolVar(&f.yes, "y", false, "")
	var names []string
	rest := args
	for {
		if err := fs.Parse(rest); err != nil {
			return f, nil, withCode("invalid-arguments", err)
		}
		if fs.NArg() == 0 {
			return f, names, nil
		}
		names = append(names, fs.Arg(0))
		rest = fs.Args()[1:]
	}
}

// deleteTier maps the flags to a tier. Bare delete forgets, --clean cleans,
// --nuke nukes; asking for two at once is a conflict.
func deleteTier(clean, nuke bool) (pod.DeleteTier, error) {
	switch {
	case clean && nuke:
		return 0, withCode("flag-conflict", errors.New("--clean and --nuke can't go together. Pick one: --clean keeps your database export, --nuke wipes everything tainer put in the folder."))
	case clean:
		return pod.TierClean, nil
	case nuke:
		return pod.TierNuke, nil
	}
	return pod.TierForget, nil
}

// resolveDeleteTarget finds the pod to delete from the registry alone. A name
// must be registered; with no name, the working directory must be exactly a
// registered pod's folder. A subdirectory of a pod deliberately does not
// resolve: delete is too final to guess from wherever you happen to be.
func resolveDeleteTarget(names []string) (string, error) {
	switch len(names) {
	case 0:
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		if resolved, err := filepath.EvalSymlinks(cwd); err == nil {
			cwd = resolved
		}
		if name, ok := registry.FindByPath(cwd); ok {
			return name, nil
		}
		for name, p := range registry.All() {
			if r, err := filepath.EvalSymlinks(p.Path); err == nil && r == cwd {
				return name, nil
			}
		}
		return "", withCode("project-not-found", errors.New("This folder isn't a pod's home. Name the pod you want gone: `tainer delete <name>`."))
	case 1:
		if _, ok := registry.Get(names[0]); !ok {
			return "", withCode("project-not-found", fmt.Errorf("No pod called %q. `tainer list` shows what you have.", names[0]))
		}
		return names[0], nil
	}
	return "", withCode("invalid-arguments", errors.New("delete takes one pod name at a time"))
}

// deleteError gives a failed delete its envelope code: the engine's own
// refusals keep their codes, anything else is delete-failed.
func deleteError(err error) error {
	var refused *pod.DeleteRefusedError
	if errors.As(err, &refused) {
		return withCode(refused.Code, err)
	}
	return withCode("delete-failed", err)
}

// cmdDelete removes a pod for good, at one of three depths:
//
//	tainer delete [pod]            forget it: containers, address and registration go, every file stays
//	tainer delete [pod] --clean    also remove the app and tainer's scaffolding; data/ stays with a database export
//	tainer delete [pod] --nuke     remove everything tainer put in the folder, data/ included
//
// Flags:
//
//	--yes / -y       skip the confirmation (required with --json or when not at a terminal)
//	--plain          force plain-text output (default when piped)
//	--json           emit a machine-readable result
//	--no-color       drop colors but keep the structured layout
//
// The pod is named or is the current folder exactly; a subdirectory of a pod
// does not count.
func cmdDelete(args []string) {
	pinnedOverride, args := stripPinnedOverride(args)
	oflags, rest := tui.ParseOutputFlags(args)
	mode := resolveMode(oflags, false)

	flags, names, err := parseDeleteArgs(rest)
	must(err)
	tier, err := deleteTier(flags.clean, flags.nuke)
	must(err)
	if len(names) == 1 {
		must(guardPinned(names[0], pinnedOverride))
	}
	name, err := resolveDeleteTarget(names)
	must(err)
	must(guardPinned(name, pinnedOverride))

	reg, _ := registry.Get(name)
	remove, keep, err := pod.DeletePlan(name, tier)
	must(deleteError(err))

	interactive := mode != tui.ModeJSON && stdinIsTerminal()
	if !flags.yes {
		if !interactive {
			must(withCode("confirmation-required", fmt.Errorf("Deleting %s needs your say-so. Add --yes to go ahead.", name)))
		}
		if !askDeleteConfirmation(name, reg, tier, remove, keep, mode) {
			fmt.Println("Okay, nothing changed.")
			return
		}
	}

	ctx, cancel := ctxWithTimeout(15 * time.Minute)
	defer cancel()
	switch mode {
	case tui.ModeJSON:
		runDeleteJSON(ctx, name, tier)
	case tui.ModePlain:
		runDeletePlain(ctx, name, reg.Path, tier)
	default:
		runDeleteStyled(ctx, name, reg.Path, tier)
	}
}

func askDeleteConfirmation(name string, reg registry.Project, tier pod.DeleteTier, remove, keep []pod.DeleteItem, mode tui.OutputMode) bool {
	liveDomain := ""
	hasDB := true // an unreadable manifest is treated as having a database, as the engine does
	if m, err := manifest.LoadFromDir(reg.Path); err == nil {
		hasDB = m.HasDatabase()
		if tier == pod.TierNuke && m.Live != nil {
			liveDomain = m.Live.Domain
		}
	}
	fmt.Println(deletePromptText(name, reg.Path, tier, remove, keep, liveDomain, hasDB))
	if tier == pod.TierNuke {
		return confirmTypedName(name, mode, hasDB)
	}
	return confirm(bufio.NewReader(os.Stdin), os.Stdout, "Delete "+name+"?")
}

// deletePromptText is the safety moment: what is about to happen, where, and
// what goes and stays. The lists come from a plan made before anything runs,
// so they describe the intent, not a promise: a clean that can't export the
// database refuses later and changes nothing.
func deletePromptText(name, dir string, tier pod.DeleteTier, remove, keep []pod.DeleteItem, liveDomain string, hasDB bool) string {
	var b strings.Builder
	switch tier {
	case pod.TierForget:
		fmt.Fprintf(&b, "This deletes %s from tainer: its containers, its address and its settings. Your files in %s stay put.\n", name, dir)
	case pod.TierClean:
		fmt.Fprintf(&b, "This deletes %s and clears its app and tainer's scaffolding out of %s.", name, dir)
		if hasDB {
			b.WriteString(" Your database is exported into data/ first, and data/ stays.\n")
		} else {
			b.WriteString(" data/ stays.\n")
		}
	default:
		fmt.Fprintf(&b, "This wipes %s and everything tainer put in %s", name, dir)
		if hasDB {
			b.WriteString(", your database included")
		}
		b.WriteString(". There's no undo.\n")
		if liveDomain != "" {
			fmt.Fprintf(&b, "Your live site at %s isn't touched; only this local copy goes.\n", liveDomain)
		}
	}
	writeDeleteList(&b, "Goes:", dir, remove)
	writeDeleteList(&b, "Stays:", dir, keep)
	return strings.TrimRight(b.String(), "\n") + "\n"
}

func writeDeleteList(b *strings.Builder, title, dir string, items []pod.DeleteItem) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintf(b, "\n%s\n", title)
	for _, it := range items {
		fmt.Fprintf(b, "  %s", relativeTo(dir, it.Path))
		if it.Note != "" {
			fmt.Fprintf(b, "  (%s)", it.Note)
		}
		b.WriteString("\n")
	}
}

// relativeTo shows p relative to dir when it lives inside it.
func relativeTo(dir, p string) string {
	if dir == "" {
		return p
	}
	rel, err := filepath.Rel(dir, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return p
	}
	if rel == "." {
		return p
	}
	return rel
}

// deleteSummaryText is what the user reads when it's done. What was left
// alone is part of the pitch, so it gets its own line.
func deleteSummaryText(name, dir string, tier pod.DeleteTier, rep *pod.DeleteReport) string {
	var b strings.Builder
	switch tier {
	case pod.TierForget:
		fmt.Fprintf(&b, "%s is deleted. Your files in %s are exactly as you left them.\n", name, dir)
	case pod.TierClean:
		fmt.Fprintf(&b, "%s is deleted and %s is tidied.", name, dir)
		if rep.Export != "" {
			fmt.Fprintf(&b, " Your database is safe in %s.", relativeTo(dir, rep.Export))
		}
		b.WriteString("\n")
	default:
		fmt.Fprintf(&b, "%s is wiped.\n", name)
	}
	if len(rep.Kept) > 0 && tier != pod.TierForget {
		fmt.Fprintf(&b, "Left alone in %s:", dir)
		var left []string
		for _, it := range rep.Kept {
			if it.Path == dir {
				left = append(left, "the folder itself")
				continue
			}
			left = append(left, relativeTo(dir, it.Path))
		}
		fmt.Fprintf(&b, " %s\n", strings.Join(left, ", "))
	}
	if len(rep.Leftovers) > 0 && tier != pod.TierForget {
		fmt.Fprintf(&b, "Still in %s, and yours: %s\n", dir, strings.Join(rep.Leftovers, ", "))
	}
	for _, w := range rep.Warnings {
		fmt.Fprintf(&b, "Heads up: %s\n", w)
	}
	return b.String()
}

// openDeleteEngine brings the engine up if it isn't running: a pod's
// containers survive on the engine's disk across restarts, so a delete after a
// reboot still has containers to stop and a database to export.
var openDeleteEngine = func(ctx context.Context) (*engine.Client, error) {
	return runtime.Engine(ctx, runtime.Options{AutoStart: true})
}

// withDeleteEngine runs fn with the engine, or with nil when it can't be
// reached even after trying to start it; Delete then carries on with a
// warning.
func withDeleteEngine(ctx context.Context, fn func(eng *engine.Client) error) error {
	eng, err := openDeleteEngine(ctx)
	if err != nil {
		return fn(nil)
	}
	defer eng.Close()
	return fn(eng)
}

func doDelete(ctx context.Context, name string, tier pod.DeleteTier) (*pod.DeleteReport, error) {
	var rep *pod.DeleteReport
	err := withDeleteEngine(ctx, func(eng *engine.Client) error {
		var derr error
		rep, derr = pod.Delete(ctx, eng, name, tier)
		return derr
	})
	return rep, err
}

// deleteFailureText words a failed delete honestly. A refusal happened before
// anything changed and carries its own explanation; anything else may have
// gone part-way, so it never claims nothing was deleted.
func deleteFailureText(err error) (headline, detail string) {
	var refused *pod.DeleteRefusedError
	if errors.As(err, &refused) {
		return "Delete stopped", refused.Msg
	}
	return "Delete didn't finish", err.Error()
}

func runDeleteStyled(ctx context.Context, name, dir string, tier pod.DeleteTier) {
	started := time.Now()
	tui.Bookend(name, "delete")
	var rep *pod.DeleteReport
	err := tui.RunSpinner("deleting "+name, func() error {
		var derr error
		rep, derr = doDelete(ctx, name, tier)
		return derr
	})
	if err != nil {
		fmt.Println()
		head, detail := deleteFailureText(err)
		tui.BookendCloseError(time.Since(started), head, detail)
		os.Exit(1)
	}
	fmt.Print(deleteSummaryText(name, dir, tier, rep))
	tui.BookendClose(time.Since(started), "Done")
}

func runDeletePlain(ctx context.Context, name, dir string, tier pod.DeleteTier) {
	started := time.Now()
	fmt.Printf("deleting %s...\n", name)
	rep, err := doDelete(ctx, name, tier)
	must(deleteError(err))
	fmt.Print(deleteSummaryText(name, dir, tier, rep))
	fmt.Printf("(%.1fs)\n", time.Since(started).Seconds())
}

func runDeleteJSON(ctx context.Context, name string, tier pod.DeleteTier) {
	started := time.Now()
	rep, err := doDelete(ctx, name, tier)
	must(deleteError(err))
	emitDeleteJSON(name, tier, rep, time.Since(started))
}

var deleteTierNames = map[pod.DeleteTier]string{
	pod.TierForget: "forget",
	pod.TierClean:  "clean",
	pod.TierNuke:   "nuke",
}

func emitDeleteJSON(name string, tier pod.DeleteTier, rep *pod.DeleteReport, elapsed time.Duration) {
	removed, kept := rep.Removed, rep.Kept
	if removed == nil {
		removed = []pod.DeleteItem{}
	}
	if kept == nil {
		kept = []pod.DeleteItem{}
	}
	out := struct {
		Pod       string           `json:"pod"`
		Tier      string           `json:"tier"`
		Deleted   bool             `json:"deleted"`
		Export    string           `json:"export,omitempty"`
		Removed   []pod.DeleteItem `json:"removed"`
		Kept      []pod.DeleteItem `json:"kept"`
		Leftovers []string         `json:"leftovers,omitempty"`
		Warnings  []string         `json:"warnings,omitempty"`
		ElapsedMs int64            `json:"elapsedMs"`
	}{
		Pod:       name,
		Tier:      deleteTierNames[tier],
		Deleted:   true,
		Export:    rep.Export,
		Removed:   removed,
		Kept:      kept,
		Leftovers: rep.Leftovers,
		Warnings:  rep.Warnings,
		ElapsedMs: elapsed.Milliseconds(),
	}
	jsonDoc(out)
}
