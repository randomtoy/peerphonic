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
export MUSIC_DIR="$work/music" PEERPHONIC_PASSWORD=test-only
export JACKETT_CONFIG_DIR="$work/config" JACKETT_API_KEY_FILE="$work/key"
mkdir "$MUSIC_DIR" "$JACKETT_CONFIG_DIR"
touch "$JACKETT_API_KEY_FILE"
base=("${compose[@]}" -p jackett-check -f compose.yaml)
"${base[@]}" config --format json | jq -e '
  .services.jackett == null and .services.peerphonic.environment.PEERPHONIC_JACKETT_ENABLED == null
' >/dev/null
"${base[@]}" -f compose.jackett.yaml config --format json | jq -e '
  .services as $s |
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
