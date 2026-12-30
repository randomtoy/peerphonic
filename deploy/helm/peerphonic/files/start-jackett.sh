#!/bin/sh
set -eu
umask 077
export HOME=/config TMPDIR=/tmp XDG_CONFIG_HOME=/config
mkdir -p /config/Jackett
# Jackett imports this bootstrap file only when creating ServerConfig.json.
if [ ! -s /config/Jackett/ServerConfig.json ]; then
    key=$(cat /run/secrets/jackett-api-key)
    test -n "$key"
    printf '%s' "$key" > /config/Jackett/api_key.txt
    unset key
fi
exec /app/Jackett/jackett --NoUpdates --ListenPrivate
