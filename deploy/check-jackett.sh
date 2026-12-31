#!/usr/bin/env bash
# Validate both distributions without a Docker daemon, cluster or real credentials.
set -euo pipefail
cd "$(dirname "$0")"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

if docker compose version >/dev/null 2>&1; then
  compose=(docker compose)
else
  compose=(docker-compose)
fi
unset PEERPHONIC_JACKETT_TIMEOUT_SECONDS
export MUSIC_DIR="$work/music" PEERPHONIC_PASSWORD=test-only
export JACKETT_CONFIG_DIR="$work/config" JACKETT_API_KEY_FILE="$work/key"
mkdir "$MUSIC_DIR" "$JACKETT_CONFIG_DIR"
touch "$JACKETT_API_KEY_FILE"
base=("${compose[@]}" -p jackett-check -f compose.yaml)
"${base[@]}" config --format json | jq -e '
  .services.flaresolverr == null and .services.jackett == null and .services.peerphonic.environment.PEERPHONIC_JACKETT_ENABLED == null
' >/dev/null
"${base[@]}" -f compose.jackett.yaml config --format json | jq -e '
  .services as $s |
  $s.peerphonic.environment.PEERPHONIC_JACKETT_TIMEOUT_SECONDS == "15" and
  $s.flaresolverr == null and
  $s.jackett.network_mode == "service:peerphonic" and
  ($s.jackett.ports | length) == 0 and
  all($s.peerphonic.ports[]; .target != 9117) and
  any($s.jackett.volumes[]; .target == "/config" and .source == env.JACKETT_CONFIG_DIR) and
  any($s.jackett.volumes[]; .target == "/start-jackett.sh" and .read_only) and
  all(($s.jackett, $s.peerphonic); any(.secrets[]; .source == "jackett-api-key")) and
  $s.peerphonic.environment.PEERPHONIC_JACKETT_ENABLED == "true" and
  $s.peerphonic.environment.PEERPHONIC_JACKETT_URL == "http://127.0.0.1:9117" and
  $s.peerphonic.environment.PEERPHONIC_JACKETT_API_KEY_FILE == "/run/secrets/jackett-api-key"
' >/dev/null

auth=(--set auth.existingSecret=peerphonic-auth --set postgresql.auth.existingSecret=peerphonic-db)
helm lint --strict helm/peerphonic "${auth[@]}" --set jackett.enabled=true
helm package helm/peerphonic --destination "$work" >/dev/null
chart=("$work"/peerphonic-*.tgz)
render=(helm template example "${chart[0]}" "${auth[@]}")
"${render[@]}" > "$work/off"
if grep -qi jackett "$work/off"; then
  echo "Jackett appeared in the default deployment" >&2
  exit 1
fi

"${render[@]}" --set jackett.enabled=true --set auth.keys.jackettApiKey=custom-key > "$work/on"
grep -q 'name: jackett$' "$work/on"
grep -q 'key: "custom-key"$' "$work/on"
grep -q 'value: /run/secrets/jackett-api-key$' "$work/on"
grep -q 'mountPath: /config$' "$work/on"
grep -q 'claimName: example-peerphonic-jackett$' "$work/on"
grep -q 'helm.sh/resource-policy: keep' "$work/on"
grep -q -- '--ListenPrivate' "$work/on"
# No Service, Ingress, host port or container port should advertise the dashboard.
test "$(grep -c '9117' "$work/on")" -eq 1
grep -q 'value: http://127.0.0.1:9117$' "$work/on"

"${render[@]}" --set jackett.enabled=true --set jackett.persistence.existingClaim=existing-config > "$work/reuse"
grep -q 'claimName: existing-config$' "$work/reuse"
if grep -q 'name: example-peerphonic-jackett$' "$work/reuse"; then
  echo "Unexpected second Jackett claim" >&2
  exit 1
fi

# A generated Secret must contain the bootstrap key exactly once.
generated=(helm template example "${chart[0]}" --set slskd.enabled=false
  --set database.driver=sqlite --set postgresql.enabled=false
  --set auth.adminPassword=test-only --set jackett.enabled=true)
if "${generated[@]}" > /dev/null 2>"$work/error"; then
  echo "Managed Jackett accepted an empty bootstrap key" >&2
  exit 1
fi
grep -q 'jackett.apiKey is required' "$work/error"
"${generated[@]}" --set-string jackett.apiKey=bootstrap-test-value > "$work/generated"
grep -q '"jackett-api-key": "bootstrap-test-value"' "$work/generated"
test "$(grep -c bootstrap-test-value "$work/generated")" -eq 1

# FlareSolverr is a separate opt-in and shares only the network namespace.
"${base[@]}" -f compose.jackett.yaml -f compose.flaresolverr.yaml config --format json | jq -e '
  .services as $s |
  $s.peerphonic.environment.PEERPHONIC_JACKETT_TIMEOUT_SECONDS == "150" and
  $s.jackett.environment.JACKETT_FLARESOLVERR_ENABLED == "true" and
  $s.flaresolverr.network_mode == "service:peerphonic" and
  $s.flaresolverr.environment.HOST == "127.0.0.1" and
  ($s.flaresolverr | [.ports, .volumes, .secrets] | all(length == 0)) and
  all($s.peerphonic.ports[]; .target != 8191)
' >/dev/null
test "$(grep -c 'name: flaresolverr$' "$work/on")" -eq 0
if "${render[@]}" --set jackett.flareSolverr.enabled=true >/dev/null 2>"$work/error"; then
  echo "FlareSolverr requires managed Jackett" >&2
  exit 1
fi
grep -q 'requires jackett.enabled' "$work/error"
"${render[@]}" -f values-k3s.yaml > "$work/solver"
grep -q 'name: flaresolverr$' "$work/solver"
"${render[@]}" --set jackett.enabled=true --set jackett.flareSolverr.enabled=true > "$work/solver-default"
"${render[@]}" --set jackett.enabled=true --set jackett.flareSolverr.enabled=true --set jackett.timeoutSeconds=180 > "$work/solver-custom"
check_timeout() {
  grep -A1 'name: PEERPHONIC_JACKETT_TIMEOUT_SECONDS$' "$work/$1" | grep -q "value: \"$2\"$"
}
check_timeout on 15
check_timeout solver 150
check_timeout solver-default 150
check_timeout solver-custom 180
grep -q 'value: "127.0.0.1"$' "$work/solver"
test "$(grep -c '8191' "$work/solver")" -eq 1
grep -q 'url=http://127.0.0.1:8191$' "$work/solver"

# Exercise the packaged entrypoint on a temporary volume without starting Jackett.
sed -e "s|/config|$work/config|g" -e "s|/run/secrets/jackett-api-key|$work/key|g" \
    -e 's|^exec /app/Jackett/jackett .*|exit 0|' helm/peerphonic/files/start-jackett.sh > "$work/start"
printf 'bootstrap' > "$work/key"
config="$work/config/Jackett/ServerConfig.json"
start() { JACKETT_FLARESOLVERR_ENABLED="$1" sh "$work/start"; }
start false
test ! -e "$config"
start true
test "$(cat "$work/config/Jackett/api_key.txt")" = bootstrap
jq -e '.FlareSolverrUrl == "http://127.0.0.1:8191" and .FlareSolverrMaxTimeout == 120000' "$config" >/dev/null
start false
jq -e '.FlareSolverrMaxTimeout == 55000 and .FlareSolverrUrl == null' "$config" >/dev/null
# Upgrade an existing volume with the legacy empty ownership marker.
touch "$work/config/Jackett/.peerphonic-flaresolverr"
echo '{"APIKey":"existing","Port":9117,"FlareSolverrUrl":"http://127.0.0.1:8191","FlareSolverrMaxTimeout":70000}' > "$config"
start true
start true
jq -e '.APIKey == "existing" and .Port == 9117 and .FlareSolverrMaxTimeout == 120000 and
  .FlareSolverrUrl == "http://127.0.0.1:8191"' "$config" >/dev/null
start false
jq -e '.APIKey == "existing" and .FlareSolverrUrl == null and .FlareSolverrMaxTimeout == 70000' "$config" >/dev/null
for value in '{"FlareSolverrUrl":"http://custom"}' 'invalid-json'; do
  echo "$value" > "$config"
  start false
  if start true 2>/dev/null; then
    echo "Unexpected Jackett configuration replacement" >&2
    exit 1
  fi
  test "$(cat "$config")" = "$value"
done
