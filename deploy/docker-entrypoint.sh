#!/bin/sh
set -e

RUN_USER="wauleflow"
if ! id -u "$RUN_USER" >/dev/null 2>&1; then
    if id -u "wauleflow-api" >/dev/null 2>&1; then
        RUN_USER="wauleflow-api"
    elif id -u "yingflowapi" >/dev/null 2>&1; then
        RUN_USER="yingflowapi"
    else
        RUN_USER="sub2api"
    fi
fi

APP_BIN="/app/wauleflow-api"
if [ ! -x "$APP_BIN" ]; then
    if [ -x "/app/yingflowapi" ]; then
        APP_BIN="/app/yingflowapi"
    else
        APP_BIN="/app/sub2api"
    fi
fi

# Fix data directory permissions when running as root.
# Docker named volumes / host bind-mounts may be owned by root,
# preventing the non-root user from writing files.
if [ "$(id -u)" = "0" ]; then
    mkdir -p /app/data
    # Use || true to avoid failure on read-only mounted files (e.g. config.yaml:ro)
    chown -R "${RUN_USER}:${RUN_USER}" /app/data 2>/dev/null || true
    # Re-invoke this script as non-root user so the flag-detection below
    # also runs under the correct user.
    exec su-exec "${RUN_USER}" "$0" "$@"
fi

# Compatibility: if the first arg looks like a flag (e.g. --help),
# prepend the default binary so it behaves the same as ENTRYPOINT ["/app/wauleflow-api"].
if [ "${1#-}" != "$1" ]; then
    set -- "${APP_BIN}" "$@"
fi

exec "$@"
