package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/cyber5-io/tainer/pkg/tainer/accounts"
	"github.com/cyber5-io/tainer/pkg/tainer/backup"
	"github.com/cyber5-io/tainer/pkg/tainer/config"
	"github.com/cyber5-io/tainer/pkg/tainer/tui"
)

const backupUsage = "usage: tainer backup now | status | restore [--overwrite]"

const backupOffMessage = "settings backup is off on this machine — run `tainer login` to turn it on"

func cmdBackup(args []string) {
	withAccountsDir(args, func(dir string) int {
		return runBackup(args, os.Stdout, config.BaseDir(), dir, accounts.NewClient())
	})
}

// backupEnabled reports whether this machine has a session and a cached data
// key, the two things a backup needs.
func backupEnabled(dir string) bool {
	sess, err := accounts.Load(dir)
	if err != nil || sess == nil {
		return false
	}
	kc, err := backup.LoadKeyCache(dir)
	return err == nil && kc != nil
}

// runBackup implements `tainer backup now|status|restore`. This is the one
// surface where a backup failure is loud. It returns the process exit code.
func runBackup(args []string, out io.Writer, baseDir, dir string, c *accounts.Client) int {
	flags, rest := tui.ParseOutputFlags(args)
	asJSON := flags.JSON
	if asJSON {
		jsonActive = true
	}
	usage := func() int { return accountFailTo(out, asJSON, "invalid-arguments", backupUsage) }
	if len(rest) == 0 {
		return usage()
	}
	switch rest[0] {
	case "now":
		if len(rest) != 1 {
			return usage()
		}
		return backupNow(out, asJSON, baseDir, dir, c)
	case "status":
		if len(rest) != 1 {
			return usage()
		}
		return backupStatus(out, asJSON, baseDir, dir, c)
	case "restore":
		overwrite := false
		for _, a := range rest[1:] {
			if a != "--overwrite" {
				return usage()
			}
			overwrite = true
		}
		return backupRestore(out, asJSON, baseDir, dir, c, overwrite)
	}
	return usage()
}

func backupNow(out io.Writer, asJSON bool, baseDir, dir string, c *accounts.Client) int {
	if !backupEnabled(dir) {
		return accountFailTo(out, asJSON, "backup-off", backupOffMessage)
	}
	if err := backup.Push(baseDir, dir, c, backup.PushOptions{Force: true}); err != nil {
		return accountFailTo(out, asJSON, "backup-failed", err.Error())
	}
	st, err := backup.Status(baseDir)
	if err != nil {
		return accountFailTo(out, asJSON, "backup-failed", "could not read the backup state: "+err.Error())
	}
	if st.KeyMismatch {
		return accountFailTo(out, asJSON, "backup-failed", "log in again to resume backups")
	}
	if st.Error != "" {
		return accountFailTo(out, asJSON, "backup-failed", st.Error)
	}
	if !asJSON {
		fmt.Fprintf(out, "Settings backed up (generation %d)\n", st.Generation)
		return 0
	}
	return writeAccountDoc(out, struct {
		BackedUp    bool   `json:"backedUp"`
		Generation  int    `json:"generation"`
		LastSuccess string `json:"lastSuccess"`
	}{true, st.Generation, st.LastSuccess})
}

type backupMachineDoc struct {
	Label       string `json:"label"`
	Generation  int    `json:"generation"`
	Stale       bool   `json:"stale"`
	CreatedAt   string `json:"createdAt,omitempty"`
	ThisMachine bool   `json:"thisMachine"`
}

// listMachines returns the account's backups, this machine's first; ok is
// false when they could not be fetched.
func listMachines(dir string, c *accounts.Client) (docs []backupMachineDoc, ok bool) {
	sess, err := accounts.Ensure(dir, c)
	if err != nil || sess == nil {
		return nil, false
	}
	list, err := c.ListBackups(sess.AccessToken)
	if err != nil {
		return nil, false
	}
	me, _ := backup.MachineHash()
	var rest []backupMachineDoc
	for _, b := range list {
		d := backupMachineDoc{Label: b.Label, Generation: b.Generation, Stale: b.Stale, ThisMachine: me != "" && b.Machine == me}
		if !b.CreatedAt.IsZero() {
			d.CreatedAt = jsonTime(b.CreatedAt)
		}
		if d.ThisMachine {
			docs = append(docs, d)
		} else {
			rest = append(rest, d)
		}
	}
	return append(docs, rest...), true
}

func backupStatus(out io.Writer, asJSON bool, baseDir, dir string, c *accounts.Client) int {
	if !backupEnabled(dir) {
		if asJSON {
			return writeAccountDoc(out, struct {
				Enabled bool `json:"enabled"`
			}{false})
		}
		fmt.Fprintln(out, backupOffMessage)
		return 0
	}
	st, err := backup.Status(baseDir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return accountFailTo(out, asJSON, "command-failed", "could not read the backup state: "+err.Error())
	}
	if st == nil {
		st = &backup.State{}
	}
	machines, listed := listMachines(dir, c)
	if asJSON {
		return writeAccountDoc(out, struct {
			Enabled     bool                 `json:"enabled"`
			LastAttempt string               `json:"lastAttempt,omitempty"`
			LastSuccess string               `json:"lastSuccess,omitempty"`
			Generation  int                  `json:"generation,omitempty"`
			Error       string               `json:"error,omitempty"`
			KeyMismatch bool                 `json:"keyMismatch,omitempty"`
			Restore     *restoreAvailableDoc `json:"restoreAvailable,omitempty"`
			Machines    []backupMachineDoc   `json:"machines,omitempty"`
		}{true, st.LastAttempt, st.LastSuccess, st.Generation, st.Error, st.KeyMismatch, restoreAvailableOf(st), machines})
	}
	fmt.Fprintln(out, "Settings backup: on")
	if st.LastSuccess == "" {
		fmt.Fprintln(out, "Last backup: none yet")
	} else {
		fmt.Fprintf(out, "Last backup: %s (generation %d)\n", backup.RelativeTime(st.LastSuccess, time.Now()), st.Generation)
	}
	if st.RestorePending {
		fmt.Fprintln(out, restorePendingMessage(st))
	}
	switch {
	case st.KeyMismatch:
		fmt.Fprintln(out, "Problem: log in again to resume backups")
	case st.Error != "":
		fmt.Fprintln(out, "Problem: "+st.Error)
	}
	switch {
	case !listed:
		fmt.Fprintln(out, "Machines: could not be listed right now")
	case len(machines) > 0:
		fmt.Fprintln(out, "Machines:")
		for _, m := range machines {
			line := "  " + m.Label
			if m.ThisMachine {
				line += " (this computer)"
			}
			line += fmt.Sprintf("  generation %d", m.Generation)
			if m.CreatedAt != "" {
				if t, err := time.Parse("2006-01-02T15:04:05.000Z07:00", m.CreatedAt); err == nil {
					line += "  " + t.Format("2 Jan 2006")
				}
			}
			if m.Stale {
				line += "  (out of date)"
			}
			fmt.Fprintln(out, line)
		}
	}
	return 0
}

func backupRestore(out io.Writer, asJSON bool, baseDir, dir string, c *accounts.Client, overwrite bool) int {
	sum, err := backup.Restore(baseDir, dir, c, overwrite)
	if err != nil {
		return accountFailTo(out, asJSON, "restore-failed", err.Error())
	}
	if !asJSON {
		printRestoreSummary(out, sum)
		return 0
	}
	skipped := sum.Skipped
	if skipped == nil {
		skipped = []string{}
	}
	return writeAccountDoc(out, struct {
		Restored       bool     `json:"restored"`
		Projects       int      `json:"projects"`
		Rematerialized int      `json:"rematerialized"`
		GitRemotes     int      `json:"gitRemotes"`
		Skipped        []string `json:"skipped"`
	}{true, sum.Projects, sum.Rematerialized, sum.GitRemotes, skipped})
}

func printRestoreSummary(out io.Writer, sum *backup.RestoreSummary) {
	fmt.Fprintf(out, "Restored settings: %d projects, %d folders recreated, %d with git remotes\n", sum.Projects, sum.Rematerialized, sum.GitRemotes)
	if sum.Rematerialized > 0 {
		fmt.Fprintln(out, "Config and git remotes are back; the code comes from git (run `git pull` in each recreated folder) or from your own file backup.")
	}
	for _, s := range sum.Skipped {
		fmt.Fprintln(out, "  skipped "+s)
	}
}
