#!/usr/bin/env python3
"""Produce a single inspectable root installer; no runtime downloads."""
from pathlib import Path
import sys

helper = Path(__file__).with_name('mu-maintain').read_text()
actions = ('status', 'nginx-check', 'nginx-reload', 'nginx-restart',
           'packages-check', 'packages-update', 'config-backup')
rules = 'mu ALL=(root) NOPASSWD: ' + ', '.join('/usr/local/sbin/mu-maintain ' + a for a in actions) + '\n'
installer = '''#!/bin/sh
set -eu
[ "$(id -u)" -eq 0 ] || { echo 'Run as root' >&2; exit 1; }
PATH=/usr/sbin:/usr/bin:/sbin:/bin
export PATH
umask 077
cd /
getent passwd mu >/dev/null
command -v visudo >/dev/null
command -v flock >/dev/null
command -v logger >/dev/null
visudo -c
for target in /usr/local/sbin/mu-maintain /etc/sudoers.d/mu-maintenance; do
    if [ -e "$target" ] || [ -L "$target" ]; then
        echo "Already exists: $target; review it before replacing" >&2
        exit 1
    fi
done
stage=$(mktemp -d /root/mu-maintenance-install.XXXXXXXX)
trap 'rm -rf "$stage"' EXIT
cat > "$stage/mu-maintain" <<'HELPER'
''' + helper + '''HELPER
cat > "$stage/sudoers" <<'RULES'
''' + rules + '''RULES
/bin/sh -n "$stage/mu-maintain"
visudo -cf "$stage/sudoers"
install -o root -g root -m 0755 "$stage/mu-maintain" /usr/local/sbin/mu-maintain
install -o root -g root -m 0440 "$stage/sudoers" /etc/sudoers.d/mu-maintenance
if ! visudo -c; then
    rm -f /etc/sudoers.d/mu-maintenance /usr/local/sbin/mu-maintain
    exit 1
fi
echo 'Installed fixed maintenance operations. No services restarted or packages updated.'
'''
Path(sys.argv[1]).write_text(installer)
