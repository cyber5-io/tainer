#!/bin/sh
set -e

groupadd -f cyberstack
systemctl daemon-reload
systemctl enable --now cyberstack.socket

# The person who ran the install is the operator: put them in the group
# themselves. The manual hint remains for installs with no human attached
# (root logins, automation) — and root itself needs no group.
operator="${SUDO_USER:-}"
if [ -n "$operator" ] && [ "$operator" != "root" ]; then
    if id -nG "$operator" 2>/dev/null | tr ' ' '\n' | grep -qx cyberstack; then
        : # already a member — a quiet upgrade
    else
        usermod -aG cyberstack "$operator"
        cat <<MSG

tainer installed, and you're in the cyberstack group. Log out and back in
once (or run: newgrp cyberstack) and tainer is yours — no sudo needed.
MSG
    fi
else
    cat <<'MSG'

tainer installed. To use it without sudo, add yourself to the cyberstack group:

    sudo usermod -aG cyberstack $USER

then log out and back in (or run: newgrp cyberstack).
MSG
fi

if [ -x /opt/tainer/bin/tainer-menu ]; then
    echo "The tainer menu joins you at your next sign-in — or open 'tainer menu' from the app grid now."
fi

exit 0
