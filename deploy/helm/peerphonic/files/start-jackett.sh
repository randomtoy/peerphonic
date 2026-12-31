#!/bin/sh
set -eu
umask 077
export HOME=/config TMPDIR=/tmp XDG_CONFIG_HOME=/config
dir=/config/Jackett
mkdir -p "$dir"
config=$dir/ServerConfig.json
marker=$dir/.peerphonic-flaresolverr
url=http://127.0.0.1:8191
enabled=${JACKETT_FLARESOLVERR_ENABLED:-false}

# Jackett imports this bootstrap file when the config has no API key.
if [ ! -s "$config" ]; then
    key=$(cat /run/secrets/jackett-api-key)
    test -n "$key"
    printf '%s' "$key" > "$dir/api_key.txt"
    unset key
fi

# Only undo a URL we manage. Never replace the original on a parse/write error.
if [ "$enabled" = true ] || [ -f "$marker" ]; then
    tmp=$(mktemp "$config.XXXXXX")
    trap 'rm -f "$tmp"' EXIT
    if [ -s "$config" ]; then
        jq -es --arg url "$url" --arg enabled "$enabled" '
            if length != 1 or (.[0] | type) != "object" then error("invalid Jackett configuration")
            else .[0] end |
            if $enabled == "true" then
                if (.FlareSolverrUrl // "") != "" and .FlareSolverrUrl != $url then
                    error("clear the existing Jackett FlareSolverr URL before enabling the sidecar")
                else .FlareSolverrUrl = $url end
            elif .FlareSolverrUrl == $url then .FlareSolverrUrl = null
            else . end
        ' "$config" > "$tmp"
    elif [ "$enabled" = true ]; then
        jq -n --arg url "$url" '{FlareSolverrUrl: $url}' > "$tmp"
    fi
    if [ "$enabled" = true ]; then
        touch "$marker"
    fi
    if [ -s "$tmp" ]; then
        mv "$tmp" "$config"
    fi
    if [ "$enabled" != true ]; then
        rm -f "$marker"
    fi
fi
exec /app/Jackett/jackett --NoUpdates --ListenPrivate
