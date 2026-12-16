#!/bin/sh
set -e

groupadd -f cyberstack
systemctl daemon-reload
systemctl enable --now cyberstack.socket

cat <<'MSG'

tainer installed. To use it without sudo, add yourself to the cyberstack group:

    sudo usermod -aG cyberstack $USER

then log out and back in (or run: newgrp cyberstack).
MSG

if [ -x /opt/tainer/bin/tainer-menu ]; then
    echo "The tainer menu joins you at your next sign-in — or open 'tainer menu' from the app grid now."
fi

exit 0
