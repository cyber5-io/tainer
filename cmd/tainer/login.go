package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/cyber5-io/tainer/pkg/tainer/accounts"
	"github.com/cyber5-io/tainer/pkg/tainer/backup"
	"github.com/cyber5-io/tainer/pkg/tainer/config"
	"github.com/cyber5-io/tainer/pkg/tainer/tui"
)

// accountsDir is the directory holding the signed-in account (account.json):
// ~/.cyberstack of the invoking user, or TAINER_ACCOUNTS_DIR when set. It
// fails rather than fall back to a relative path.
func accountsDir() (string, error) {
	if dir := os.Getenv("TAINER_ACCOUNTS_DIR"); dir != "" {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", errors.New("cannot determine home directory; set TAINER_ACCOUNTS_DIR")
	}
	return filepath.Join(home, ".cyberstack"), nil
}

// withAccountsDir resolves the accounts directory for an account command and
// runs fn with it, reporting a failure in the mode the args select.
func withAccountsDir(args []string, fn func(dir string) int) {
	dir, err := accountsDir()
	if err != nil {
		flags, _ := tui.ParseOutputFlags(args)
		if flags.JSON {
			jsonActive = true
		}
		exitFn(accountFailTo(os.Stdout, flags.JSON, "internal-error", err.Error()))
		return
	}
	exitFn(fn(dir))
}

func cmdLogin(args []string) {
	withAccountsDir(args, func(dir string) int {
		return runLogin(args, os.Stdin, os.Stdout, dir, accounts.NewClient())
	})
}

func cmdLogout(args []string) {
	withAccountsDir(args, func(dir string) int {
		return runLogout(args, os.Stdout, dir, accounts.NewClient())
	})
}

func cmdWhoami(args []string) {
	withAccountsDir(args, func(dir string) int {
		return runWhoami(args, os.Stdout, dir, accounts.NewClient())
	})
}

// accountFailure converts an accounts client error into an envelope slug and a
// human message.
func accountFailure(err error) (slug, msg string) {
	var ae *accounts.APIError
	if errors.As(err, &ae) {
		switch ae.Code {
		case "invalid_credentials":
			return "login-failed", "incorrect email or password"
		case "email_unverified":
			return "email-unverified", "verify your email address before signing in"
		case "weak_password":
			return "weak-password", "use at least 10 characters"
		case "password_too_long":
			return "password-too-long", "use at most 128 characters"
		case "too_many_attempts", "rate_limited":
			return "too-many-attempts", "too many attempts, try again later"
		}
		if ae.Status < 500 {
			return "command-failed", err.Error()
		}
	}
	return "id-unreachable", "could not reach the tainer accounts service"
}

// accountFailTo reports err in the mode in use and returns the exit status.
func accountFailTo(out io.Writer, asJSON bool, slug, msg string) int {
	if asJSON {
		return failTo(out, slug, msg)
	}
	fmt.Fprintln(os.Stderr, "tainer:", msg)
	return 1
}

type loginInput struct {
	Email      string `json:"email"`
	Password   string `json:"password"`
	DeviceName string `json:"deviceName"`
}

// runLogin implements `tainer login`. Under --json it reads one JSON object
// from stdin; otherwise it prompts. It returns the process exit code.
func runLogin(args []string, stdin io.Reader, out io.Writer, dir string, c *accounts.Client) int {
	flags, rest := tui.ParseOutputFlags(args)
	asJSON := flags.JSON
	if asJSON {
		jsonActive = true
	}
	if len(rest) > 0 {
		return accountFailTo(out, asJSON, "invalid-arguments", "usage: tainer login")
	}

	rd := bufio.NewReader(stdin)
	var in loginInput
	if asJSON {
		dec := json.NewDecoder(io.LimitReader(stdin, 1<<16))
		if err := dec.Decode(&in); err != nil {
			return failTo(out, "invalid-arguments", `stdin must be one JSON object {"email","password","deviceName"}`)
		}
	} else {
		var err error
		if in, err = promptLogin(rd, stdin); err != nil {
			return accountFailTo(out, false, "invalid-arguments", err.Error())
		}
	}
	in.Email = strings.TrimSpace(in.Email)
	if in.Email == "" || in.Password == "" {
		return accountFailTo(out, asJSON, "invalid-arguments", "email and password are required")
	}
	if in.DeviceName == "" {
		host, _ := os.Hostname()
		if host == "" {
			host = "unknown"
		}
		in.DeviceName = host + " · tainer"
	}

	tp, err := c.Login(in.Email, in.Password, in.DeviceName)
	if err != nil {
		slug, msg := accountFailure(err)
		return accountFailTo(out, asJSON, slug, msg)
	}
	user, err := c.Me(tp.AccessToken)
	if err != nil {
		slug, msg := accountFailure(err)
		return accountFailTo(out, asJSON, slug, msg)
	}
	sess := &accounts.Session{
		Email:                user.Email,
		UserID:               user.ID,
		RefreshToken:         tp.RefreshToken,
		AccessToken:          tp.AccessToken,
		AccessTokenExpiresAt: time.Now().Add(time.Duration(tp.ExpiresIn) * time.Second),
	}
	if err := accounts.Save(dir, sess); err != nil {
		return accountFailTo(out, asJSON, "command-failed", "could not save the session: "+err.Error())
	}
	// The restore offer is interactive only. Whatever happens to it, the
	// push that follows protects an unrestored backup by itself: it records
	// a pending restore instead of uploading over it.
	keyErr := establishBackupKey(dir, in.Password, sess, c)
	if keyErr != nil {
		fmt.Fprintln(os.Stderr, keyErr)
	}
	if !asJSON {
		fmt.Fprintf(out, "Logged in as %s\n", user.Email)
		if keyErr != nil {
			return 0
		}
		restored, declined := false, false
		if offer, _ := backup.Offer(config.BaseDir(), dir, c); offer != nil {
			if offer.Stale {
				fmt.Fprintln(out, staleBackupMessage)
			} else {
				restored = offerRestore(rd, out, dir, c, offer)
				declined = !restored
			}
		}
		if restored {
			return 0
		}
		_ = backup.TryPush(config.BaseDir(), dir, c)
		if st, err := backup.Status(config.BaseDir()); err == nil && st.RestorePending {
			fmt.Fprintln(out, restorePendingMessage(st))
		} else if declined {
			fmt.Fprintln(out, "Run `tainer backup restore` to restore them later.")
		}
		return 0
	}
	doc := struct {
		LoggedIn         bool                 `json:"loggedIn"`
		UserID           string               `json:"userId"`
		Email            string               `json:"email"`
		RestoreAvailable *restoreAvailableDoc `json:"restoreAvailable,omitempty"`
	}{LoggedIn: true, UserID: user.ID, Email: user.Email}
	if keyErr == nil {
		_ = backup.TryPush(config.BaseDir(), dir, c)
		if st, err := backup.Status(config.BaseDir()); err == nil {
			doc.RestoreAvailable = restoreAvailableOf(st)
		}
	}
	return writeAccountDoc(out, doc)
}

// staleBackupMessage is shown at login when this computer's only backup was
// made before a password reset.
const staleBackupMessage = "A backup of this computer exists, but backups from before the password reset can't be opened."

// restoreAvailableDoc is the JSON form of a pending restore.
type restoreAvailableDoc struct {
	CreatedAt  string `json:"createdAt,omitempty"`
	Generation int    `json:"generation"`
}

func restoreAvailableOf(st *backup.State) *restoreAvailableDoc {
	if st == nil || !st.RestorePending {
		return nil
	}
	d := &restoreAvailableDoc{Generation: st.PendingGeneration}
	if t := st.PendingTime(); !t.IsZero() {
		d.CreatedAt = jsonTime(t)
	}
	return d
}

// restorePendingMessage tells the user a backup of this computer is waiting
// to be restored, and how to restore or replace it.
func restorePendingMessage(st *backup.State) string {
	when := ""
	if t := st.PendingTime(); !t.IsZero() {
		when = " from " + t.Local().Format("2 Jan 2006")
	}
	return "A backup of this computer" + when + " hasn't been restored — `tainer backup restore` to bring it back, or `tainer backup now` to replace it."
}

// offerRestore asks whether to restore the settings backed up for this
// computer and, on a yes, restores them. The default answer is no. A restore
// failure is reported but never fails the login. It reports whether the
// settings were restored.
func offerRestore(rd *bufio.Reader, out io.Writer, dir string, c *accounts.Client, offer *accounts.BackupInfo) bool {
	fmt.Fprintf(out, "Settings for this computer were backed up on %s (generation %d).\n", offer.CreatedAt.Local().Format("2 Jan 2006"), offer.Generation)
	fmt.Fprint(out, "Restore them now? [y/N] ")
	line, _ := rd.ReadString('\n')
	if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
		fmt.Fprintln(out, "Skipped.")
		return false
	}
	sum, err := backup.Restore(config.BaseDir(), dir, c, false)
	if err != nil {
		fmt.Fprintln(os.Stderr, "tainer: restore failed:", err)
		fmt.Fprintln(out, "Run `tainer backup restore` to try again.")
		return false
	}
	printRestoreSummary(out, sum)
	_ = backup.TryPush(config.BaseDir(), dir, c)
	return true
}

// promptLogin asks for the email and password on the terminal. The password is
// read without echo when stdin is a terminal; piped input is read line by line.
func promptLogin(rd *bufio.Reader, stdin io.Reader) (loginInput, error) {
	var in loginInput
	fmt.Fprint(os.Stderr, "Email: ")
	line, err := rd.ReadString('\n')
	if err != nil && line == "" {
		return in, errors.New("no email given")
	}
	in.Email = strings.TrimSpace(line)

	fmt.Fprint(os.Stderr, "Password: ")
	if f, ok := stdin.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		pw, err := term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return in, fmt.Errorf("read password: %w", err)
		}
		in.Password = string(pw)
		return in, nil
	}
	pw, _ := rd.ReadString('\n')
	in.Password = strings.TrimRight(pw, "\r\n")
	return in, nil
}

// runWhoami implements `tainer whoami`: the signed-in account and a usable
// access token, refreshed on demand. Being signed out is not an error.
func runWhoami(args []string, out io.Writer, dir string, c *accounts.Client) int {
	flags, _ := tui.ParseOutputFlags(args)
	asJSON := flags.JSON
	if asJSON {
		jsonActive = true
	}
	loggedOut := func() int {
		if !asJSON {
			fmt.Fprintln(out, "Not logged in")
			return 0
		}
		return writeAccountDoc(out, struct {
			LoggedIn bool `json:"loggedIn"`
		}{false})
	}

	sess, err := accounts.Ensure(dir, c)
	offline := false
	if err != nil {
		var ae *accounts.APIError
		switch {
		case errors.As(err, &ae) && (ae.Code == "session_expired" || ae.Code == "session_revoked" || ae.Code == "invalid_token"):
			_ = accounts.Clear(dir)
			return loggedOut()
		case isUnreachable(err):
			stored, lerr := accounts.Load(dir)
			if lerr != nil || stored == nil || !time.Now().Before(stored.AccessTokenExpiresAt) {
				return accountFailTo(out, asJSON, "id-unreachable", "could not reach the tainer accounts service")
			}
			sess, offline = stored, true
		default:
			slug, msg := accountFailure(err)
			return accountFailTo(out, asJSON, slug, msg)
		}
	}
	if sess == nil {
		return loggedOut()
	}
	if !asJSON {
		fmt.Fprintln(out, sess.Email)
		return 0
	}
	doc := struct {
		LoggedIn             bool   `json:"loggedIn"`
		UserID               string `json:"userId"`
		Email                string `json:"email"`
		AccessToken          string `json:"accessToken"`
		AccessTokenExpiresAt string `json:"accessTokenExpiresAt"`
		Offline              bool   `json:"offline,omitempty"`
	}{true, sess.UserID, sess.Email, sess.AccessToken, jsonTime(sess.AccessTokenExpiresAt), offline}
	return writeAccountDoc(out, doc)
}

// isUnreachable reports a transport-level failure or an id-service 5xx; any
// other error from the accounts client is an answer from the service.
func isUnreachable(err error) bool {
	var ae *accounts.APIError
	if errors.As(err, &ae) {
		return ae.Status >= 500
	}
	return true
}

// logoutRevokeTimeout caps the courtesy server-side revoke on logout: the
// local sign-out never waits on a slow or unreachable id service. A var so
// tests can shorten it.
var logoutRevokeTimeout = 3 * time.Second

// runLogout implements `tainer logout`: best-effort server-side revoke, then
// the local session is always removed.
func runLogout(args []string, out io.Writer, dir string, c *accounts.Client) int {
	flags, _ := tui.ParseOutputFlags(args)
	asJSON := flags.JSON
	if asJSON {
		jsonActive = true
	}
	if sess, err := accounts.Load(dir); err == nil && sess != nil {
		rc := *c
		rc.HTTP = &http.Client{Timeout: logoutRevokeTimeout}
		_ = rc.Logout(sess.RefreshToken)
	}
	if err := accounts.Clear(dir); err != nil {
		return accountFailTo(out, asJSON, "command-failed", "could not remove the session: "+err.Error())
	}
	if err := backup.ClearKeyCache(dir); err != nil {
		return accountFailTo(out, asJSON, "command-failed", "could not remove the backup key: "+err.Error())
	}
	if !asJSON {
		fmt.Fprintln(out, "Logged out")
		return 0
	}
	return writeAccountDoc(out, struct {
		LoggedOut bool `json:"loggedOut"`
	}{true})
}

func writeAccountDoc(out io.Writer, payload any) int {
	if err := writeJSONDoc(out, payload, true); err != nil {
		return failTo(out, "internal-error", err.Error())
	}
	return 0
}
