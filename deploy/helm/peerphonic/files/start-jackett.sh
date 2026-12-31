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

# The original marker was empty. Save the previous timeout once on upgrade
# so disabling the sidecar can restore it even after multiple restarts.
if [ "$enabled" = true ] || [ -f "$marker" ]; then
    tmp=$(mktemp "$config.XXXXXX")
    trap 'rm -f "$tmp" "$tmp.previous"' EXIT
    previous=55000
    if [ -s "$marker" ]; then
        previous=$(cat "$marker")
    elif [ -s "$config" ]; then
        previous=$(jq -e '.FlareSolverrMaxTimeout // 55000' "$config")
    fi

    if [ -s "$config" ]; then
        jq -es --arg url "$url" --arg enabled "$enabled" --argjson previous "$previous" '
            if length != 1 or (.[0] | type) != "object" then error("invalid Jackett configuration")
            else .[0] end |
            if $enabled == "true" then
                if (.FlareSolverrUrl // "") != "" and .FlareSolverrUrl != $url then
                    error("clear the existing Jackett FlareSolverr URL before enabling the sidecar")
                else .FlareSolverrUrl = $url | .FlareSolverrMaxTimeout = 120000 end
            elif .FlareSolverrUrl == $url then
                .FlareSolverrUrl = null |
                if .FlareSolverrMaxTimeout == 120000 then .FlareSolverrMaxTimeout = $previous else . end
            else . end
        ' "$config" > "$tmp"
    elif [ "$enabled" = true ]; then
        jq -n --arg url "$url" '{FlareSolverrUrl: $url, FlareSolverrMaxTimeout: 120000}' > "$tmp"
    fi
    if [ "$enabled" = true ] && [ ! -s "$marker" ]; then
        printf '%s\n' "$previous" > "$tmp.previous"
        mv "$tmp.previous" "$marker"
    fi
    if [ -s "$tmp" ]; then
        mv "$tmp" "$config"
    fi
    if [ "$enabled" != true ]; then
        rm -f "$marker"
    fi
fi
exec /app/Jackett/jackett --NoUpdates --ListenPrivate
