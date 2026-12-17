#!/bin/bash
#
# Tests for postinst.sh. Each case runs the script with fake groupadd,
# systemctl, usermod, id, busctl and systemd-run on PATH that only record
# what they were asked, then checks who joined the cyberstack group, whether
# the menu was started in the operator's session, and what the user was told.
#
# The fakes' answers come from the environment of each run:
#   BUS=false|true|fail  what busctl says to NameHasOwner (default true: running)
#   LAUNCH=ok|fail       how systemd-run ends (default ok)
#   MENU=yes|no          whether the menu binary exists (default no)
#   USERMOD=ok|fail      how usermod ends (default ok; fail = a directory user
#                        usermod can't edit, exit 6)
#
#   bash packaging/linux/postinst_test.sh
#
# Runs on the bash that ships with macOS (3.2) and on Linux.
set -u

HERE=$(cd "$(dirname "$0")" && pwd)
SCRIPT="$HERE/postinst.sh"
FAILS=0
PASSES=0

fail() {
	FAILS=$((FAILS + 1))
	printf '    FAIL: %s\n' "$*"
}
pass() { PASSES=$((PASSES + 1)); }

check() { # check DESCRIPTION COMMAND...
	local what="$1"
	shift
	if "$@"; then pass; else fail "$what"; fi
}
logged() { grep -qF -- "$1" "$LOG"; }
said() { grep -qF -- "$1" "$OUT"; }

# run GROUPS_OF_SUDO_USER [SUDO_USER]
# Runs postinst.sh with stubs. The fake `id -nG` answers $1; the second
# argument, when given, becomes SUDO_USER (empty string = unset).
run() {
	local groups="$1"
	ROOT=$(mktemp -d)
	LOG="$ROOT/log"
	OUT="$ROOT/out"
	: >"$LOG"
	mkdir "$ROOT/bin"
	for tool in groupadd systemctl usermod; do
		printf '#!/bin/sh\necho "%s $*" >>"%s"\n' "$tool" "$LOG" >"$ROOT/bin/$tool"
		chmod +x "$ROOT/bin/$tool"
	done
	if [ "${USERMOD:-ok}" = fail ]; then
		printf '#!/bin/sh\necho "usermod $*" >>"%s"\necho "usermod: user '"'"'%s'"'"' does not exist in /etc/passwd" >&2\nexit 6\n' "$LOG" "${2:-}" >"$ROOT/bin/usermod"
	fi
	case "${BUS:-true}" in
	fail) printf '#!/bin/sh\necho "busctl $*" >>"%s"\necho "Failed to connect to bus" >&2\nexit 1\n' "$LOG" >"$ROOT/bin/busctl" ;;
	*) printf '#!/bin/sh\necho "busctl $*" >>"%s"\necho "b %s"\n' "$LOG" "${BUS:-true}" >"$ROOT/bin/busctl" ;;
	esac
	if [ "${LAUNCH:-ok}" = fail ]; then
		printf '#!/bin/sh\necho "systemd-run $*" >>"%s"\necho "Failed to start transient service unit: boom" >&2\nexit 1\n' "$LOG" >"$ROOT/bin/systemd-run"
	else
		printf '#!/bin/sh\necho "systemd-run $*" >>"%s"\n' "$LOG" >"$ROOT/bin/systemd-run"
	fi
	chmod +x "$ROOT/bin/busctl" "$ROOT/bin/systemd-run"
	MENU_BIN="$ROOT/tainer-menu"
	if [ "${MENU:-no}" = yes ]; then
		printf '#!/bin/sh\n' >"$MENU_BIN"
		chmod +x "$MENU_BIN"
	fi
	export TAINER_MENU_BIN="$MENU_BIN"
	printf '#!/bin/sh\necho "id $*" >>"%s"\necho "%s"\n' "$LOG" "$groups" >"$ROOT/bin/id"
	chmod +x "$ROOT/bin/id"
	if [ $# -ge 2 ]; then
		SUDO_USER="$2" PATH="$ROOT/bin:$PATH" sh "$SCRIPT" >"$OUT" 2>&1
	else
		PATH="$ROOT/bin:$PATH" env -u SUDO_USER sh "$SCRIPT" >"$OUT" 2>&1
	fi
	STATUS=$?
}

echo "postinst.sh"

echo "  sudo install by a user not yet in the group"
run "lenineto adm sudo" lenineto
check "exits clean" [ "$STATUS" -eq 0 ]
check "joins them to cyberstack" logged "usermod -aG cyberstack lenineto"
check "tells them they are in" said "you're in the cyberstack group"
check "tells them to sign out and back in" said "og out and back in"
check "does not show the manual command" bash -c '! grep -qF "usermod -aG cyberstack \$USER" "$0"' "$OUT"

echo "  sudo install by a user already in the group"
run "lenineto adm cyberstack" lenineto
check "exits clean" [ "$STATUS" -eq 0 ]
check "does not run usermod" bash -c '! grep -q usermod "$0"' "$LOG"
check "stays quiet about groups" bash -c '! grep -qi "group" "$0"' "$OUT"

echo "  install with no SUDO_USER (root login, automation)"
run "root" ""
check "exits clean" [ "$STATUS" -eq 0 ]
check "does not run usermod" bash -c '! grep -q usermod "$0"' "$LOG"
check "shows the manual command" said 'usermod -aG cyberstack $USER'

echo "  sudo as root itself"
run "root" root
check "exits clean" [ "$STATUS" -eq 0 ]
check "does not run usermod" bash -c '! grep -q usermod "$0"' "$LOG"
check "shows the manual command" said 'usermod -aG cyberstack $USER'

echo "  the daemon socket is still enabled in every case"
run "lenineto" lenineto
check "group is still created" logged "groupadd -f cyberstack"
check "socket is still enabled" logged "systemctl enable --now cyberstack.socket"

echo "  the menu starts in the operator's session when it isn't running"
MENU=yes BUS=false run "lenineto cyberstack" lenineto
check "exits clean" [ "$STATUS" -eq 0 ]
check "asks the operator's own bus" logged "busctl --user --machine=lenineto@.host call org.freedesktop.DBus /org/freedesktop/DBus org.freedesktop.DBus NameHasOwner s io.cyber5.TainerMenu"
check "starts it through their user manager" logged "systemd-run --machine=lenineto@.host --user --no-block"
check "starts the menu itself" logged "$TAINER_MENU_BIN"
check "says nothing about the menu: it is there" bash -c '! grep -qi "menu" "$0"' "$OUT"

echo "  a running menu is left alone"
MENU=yes BUS=true run "lenineto cyberstack" lenineto
check "exits clean" [ "$STATUS" -eq 0 ]
check "starts nothing" bash -c '! grep -q systemd-run "$0"' "$LOG"
check "says nothing about the menu" bash -c '! grep -qi "menu" "$0"' "$OUT"

echo "  no operator to start it for"
MENU=yes BUS=false run "root" ""
check "exits clean" [ "$STATUS" -eq 0 ]
check "asks no bus" bash -c '! grep -q busctl "$0"' "$LOG"
check "starts nothing" bash -c '! grep -q systemd-run "$0"' "$LOG"
check "says when the menu will show up" said "first time you run tainer"
MENU=yes BUS=false run "root" root
check "not for root either" bash -c '! grep -q systemd-run "$0"' "$LOG"

echo "  no session to reach (ssh, a server)"
MENU=yes BUS=fail run "lenineto cyberstack" lenineto
check "exits clean" [ "$STATUS" -eq 0 ]
check "starts nothing" bash -c '! grep -q systemd-run "$0"' "$LOG"
check "keeps the bus error to itself" bash -c '! grep -q "Failed to connect" "$0"' "$OUT"
check "says when the menu will show up" said "first time you run tainer"

echo "  the launch itself fails"
MENU=yes BUS=false LAUNCH=fail run "lenineto cyberstack" lenineto
check "the install still exits clean" [ "$STATUS" -eq 0 ]
check "keeps the failure to itself" bash -c '! grep -q "boom" "$0"' "$OUT"
check "says when the menu will show up" said "first time you run tainer"

echo "  usermod can't add a directory user (sssd, AD, LDAP)"
USERMOD=fail run "lenineto adm" lenineto
check "the install still exits clean" [ "$STATUS" -eq 0 ]
check "tried usermod" logged "usermod -aG cyberstack lenineto"
check "keeps usermod's error to itself" bash -c '! grep -q "does not exist" "$0"' "$OUT"
check "shows the manual command" said 'usermod -aG cyberstack $USER'
check "does not claim they joined" bash -c '! grep -qF "you'"'"'re in the cyberstack group" "$0"' "$OUT"
MENU=yes BUS=false USERMOD=fail run "lenineto adm" lenineto
check "starts no menu that couldn't reach tainer" bash -c '! grep -q systemd-run "$0"' "$LOG"

echo "  joined the group in this install: the menu waits for the sign-in"
MENU=yes BUS=false run "lenineto adm" lenineto
check "exits clean" [ "$STATUS" -eq 0 ]
check "joins them to cyberstack" logged "usermod -aG cyberstack lenineto"
check "asks no bus" bash -c '! grep -q busctl "$0"' "$LOG"
check "starts nothing" bash -c '! grep -q systemd-run "$0"' "$LOG"
check "says when the menu will show up" said "first time you run tainer"

echo "  no menu installed (an arch without one)"
MENU=no BUS=false run "lenineto cyberstack" lenineto
check "exits clean" [ "$STATUS" -eq 0 ]
check "asks no bus" bash -c '! grep -q busctl "$0"' "$LOG"
check "says nothing about a menu" bash -c '! grep -qi "menu" "$0"' "$OUT"

printf '%d passed, %d failed\n' "$PASSES" "$FAILS"
[ "$FAILS" -eq 0 ]
