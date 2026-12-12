#!/bin/sh
# Runs Crate as PUID:PGID (default 1000:1000) so files in /data match the
# host user. When started as non-root (e.g. `--user`), runs as-is.
set -eu

if [ "$(id -u)" != "0" ]; then
    exec "$@"
fi

PUID="${PUID:-1000}"
PGID="${PGID:-1000}"

if [ "$(id -g crate)" != "$PGID" ]; then
    groupmod -o -g "$PGID" crate
fi
if [ "$(id -u crate)" != "$PUID" ]; then
    usermod -o -u "$PUID" crate
fi

DATA="${CRATE_DATA_DIR:-/data}"
mkdir -p "$DATA"
# Only walk the tree when ownership is wrong (avoids slow chowns on big archives).
if [ "$(stat -c %u "$DATA")" != "$PUID" ] || [ "$(stat -c %g "$DATA")" != "$PGID" ]; then
    echo "entrypoint: fixing ownership of $DATA to $PUID:$PGID"
    chown -R "$PUID:$PGID" "$DATA"
fi
chown "$PUID:$PGID" /home/crate

export HOME=/home/crate
exec setpriv --reuid="$PUID" --regid="$PGID" --init-groups "$@"
