package doctor

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/cyber5-io/tainer/pkg/tainer/accounts"
	"github.com/cyber5-io/tainer/pkg/tainer/backup"
)

const backupCheck = "backup"

// checkBackup reports the state of the settings backup. It is advisory and
// never fails the report. It runs only when the caller says where the
// accounts and config directories are.
func (d *run) checkBackup(context.Context) {
	if d.opts.AccountsDir == "" || d.opts.BaseDir == "" {
		return
	}
	d.start(backupCheck)
	sess, _ := accounts.Load(d.opts.AccountsDir)
	kc, _ := backup.LoadKeyCache(d.opts.AccountsDir)
	st, err := backup.Status(d.opts.BaseDir)
	d.add(backupResult(st, err, sess != nil && kc != nil, time.Now()))
}

// backupResult renders the check. enabled means a session and a cached
// backup key are both present: a session alone (every user logged in before
// backups existed) still has backups off until the next login.
func backupResult(st *backup.State, err error, enabled bool, now time.Time) Result {
	r := Result{Name: backupCheck, Status: StatusOK}
	switch {
	case !enabled:
		r.Detail = "settings backup is off on this machine"
		r.Hint = "run `tainer login` to turn it on"
	case err != nil && !errors.Is(err, os.ErrNotExist):
		r.Status = StatusWarn
		r.Detail = "couldn't read the settings backup state"
		r.Hint = "run `tainer backup now`"
	case err != nil:
		r.Detail = "no settings backup yet"
	case st.RestorePending:
		r.Status = StatusWarn
		r.Detail = "a backup of this computer hasn't been restored"
		if t := st.PendingTime(); !t.IsZero() {
			r.Detail = "a backup of this computer from " + t.Local().Format("2 Jan 2006") + " hasn't been restored"
		}
		r.Hint = "run `tainer backup restore` to bring it back, or `tainer backup now` to replace it"
	case st.KeyMismatch:
		r.Status = StatusWarn
		r.Detail = "settings backup is paused"
		r.Hint = "log in again to resume backups"
	case st.Error != "":
		r.Status = StatusWarn
		r.Detail = "last settings backup failed: " + st.Error
		r.Hint = "run `tainer backup now` to see the full error"
	default:
		r.Detail = "settings backed up " + backup.RelativeTime(st.LastSuccess, now)
	}
	return r
}
