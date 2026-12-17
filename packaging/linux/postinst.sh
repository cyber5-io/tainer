#!/bin/sh
set -e

groupadd -f cyberstack
systemctl daemon-reload
systemctl enable --now cyberstack.socket

# The person who ran the install is the operator: put them in the group
# themselves. The manual hint remains for installs with no human attached
# (root logins, automation), and for accounts usermod can't edit (directory
# users: sssd, AD, LDAP) — root itself needs no group.
operator="${SUDO_USER:-}"
member=no
joined=no
if [ -n "$operator" ] && [ "$operator" != "root" ]; then
    if id -nG "$operator" 2>/dev/null | tr ' ' '\n' | grep -qx cyberstack; then
        member=yes # already a member — a quiet upgrade
    elif usermod -aG cyberstack "$operator" 2>/dev/null; then
        joined=yes
        cat <<MSG

tainer installed, and you're in the cyberstack group. Log out and back in
once (or run: newgrp cyberstack) and tainer is yours — no sudo needed.
MSG
    fi
fi
if [ "$member" = no ] && [ "$joined" = no ]; then
    cat <<'MSG'

tainer installed. To use it without sudo, add yourself to the cyberstack group:

    sudo usermod -aG cyberstack $USER

then log out and back in (or run: newgrp cyberstack).
MSG
fi

# The menu shows up now, in the operator's own desktop session, started by
# their own user manager (never root posing as them). Best effort and
# silent: with no session to reach (ssh, a server) nothing happens here, and
# the first tainer command in a desktop session or the next sign-in brings
# it instead. Only for someone already in the group: a session that
# predates joining it can't reach tainer, so a new member's menu waits for
# their next sign-in. TAINER_MENU_BIN exists for the tests.
menu="${TAINER_MENU_BIN:-/opt/tainer/bin/tainer-menu}"
menu_state=absent
if [ -x "$menu" ]; then
    menu_state=later
    if [ "$member" = yes ]; then
        owner=$(busctl --user --machine="$operator@.host" call org.freedesktop.DBus /org/freedesktop/DBus org.freedesktop.DBus NameHasOwner s io.cyber5.TainerMenu 2>/dev/null) || owner=""
        case "$owner" in
        "b true") menu_state=running ;;
        "b false")
            if systemd-run --machine="$operator@.host" --user --no-block --collect --quiet "$menu" >/dev/null 2>&1; then
                menu_state=started
            fi
            ;;
        esac
    fi
fi
if [ "$menu_state" = later ]; then
    echo "The tainer menu joins you the first time you run tainer, and at every sign-in after that."
fi

exit 0
