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
	st, err := backup.Status(d.opts.BaseDir)
	d.add(backupResult(st, err, sess != nil, time.Now()))
}

func backupResult(st *backup.State, err error, loggedIn bool, now time.Time) Result {
	r := Result{Name: backupCheck, Status: StatusOK}
	switch {
	case !loggedIn:
		r.Detail = "settings backup is off on this machine"
		r.Hint = "run `tainer login` to turn it on"
	case err != nil && !errors.Is(err, os.ErrNotExist):
		r.Status = StatusWarn
		r.Detail = "couldn't read the settings backup state"
		r.Hint = "run `tainer backup now`"
	case err != nil:
		r.Detail = "no settings backup yet"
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
