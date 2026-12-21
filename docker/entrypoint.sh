#!/bin/sh
# Starts Tidepool in the container: makes sure there is an app key, runs
# migrations, then hands the process over to the server.
set -e

if [ -z "$APP_KEY" ]; then
    # APP_KEY encrypts sessions, OAuth secrets and ctx.Encrypt values, so a
    # generated key is kept on the data volume to survive restarts.
    key_file=/data/app_key
    if [ ! -s "$key_file" ]; then
        ./app key:generate --show > "$key_file"
        chmod 600 "$key_file"
        echo "Generated APP_KEY in $key_file; back it up with the rest of /data." >&2
    fi
    APP_KEY=$(cat "$key_file")
    export APP_KEY
fi

if [ "${TIDEPOOL_MIGRATE:-true}" = "true" ]; then
    ./app migrate --force
fi

exec "$@"
