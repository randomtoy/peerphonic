# Peerphonic Helm chart

The chart installs Peerphonic, PostgreSQL, persistent storage, and optional
frontends, Jackett and slskd. The dashboard (`web.enabled`) and listener player
(`player.enabled`) run in separate Deployments.

For [managed Jackett](../../../docs/installation/kubernetes.md#enable-managed-jackett),
set `jackett.enabled` and supply the bootstrap key. The optional
[FlareSolverr sidecar](../../../docs/installation/kubernetes.md#optional-flaresolverr-for-jackett)
requires Jackett. Setting `jackett.flareSolverr.enabled` to `true` allows 120 seconds
for browser checks and defaults `jackett.timeoutSeconds` to 150. An explicit
`jackett.timeoutSeconds` takes precedence.

Enable the [listener player](../../../docs/installation/kubernetes.md#listener-player)
in your values file. It defaults to off.

```yaml
player:
  enabled: true
```

Set `player.enabled` to `false` and upgrade the release to remove the player.
The dashboard and backend keep their own Services.

See the repository's [Kubernetes installation guide](../../../docs/installation/kubernetes.md)
for a generic installation, storage choices, ingress, P2P networking, backups,
and upgrades. All chart options and supported Secret key mappings are listed in
[`values.yaml`](values.yaml).
