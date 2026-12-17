#!/bin/bash
#
# Tests for postinst.sh. Each case runs the script with fake groupadd,
# systemctl, usermod and id on PATH that only record what they were asked,
# then checks who joined the cyberstack group and what the user was told.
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

printf '%d passed, %d failed\n' "$PASSES" "$FAILS"
[ "$FAILS" -eq 0 ]
