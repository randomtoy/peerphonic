# Kubernetes installation

The Helm chart installs:

- one Peerphonic backend pod;
- the optional administration dashboard and independent listener player;
- a dedicated PostgreSQL StatefulSet and PVC by default;
- an optional Jackett sidecar with its own PVC and optional FlareSolverr support
- an optional slskd sidecar sharing the Peerphonic data PVC;
- Services for HTTP, BitTorrent TCP/UDP, and Soulseek TCP;
- optional Ingress and scheduled metadata backups.

The backend intentionally uses one replica and the `Recreate` strategy. Torrent
sessions, slskd, cache state, and the default `ReadWriteOnce` claim are not safe
to run as independent active replicas.

## Requirements

- Kubernetes with a default StorageClass or explicitly selected classes;
- Helm 3 or newer;
- a music PVC, a single-node `hostPath`, or an initially empty library;
- an ingress controller if using Ingress;
- reachable TCP/UDP services if accepting inbound P2P traffic.

## Create a values file

The following example disables Soulseek and mounts an existing music claim:

```yaml
auth:
  adminUsername: admin
  adminPassword: choose-a-private-password

database:
  driver: postgres
  url: postgres://peerphonic:choose-a-database-password@peerphonic-postgresql:5432/peerphonic?sslmode=disable

postgresql:
  auth:
    password: choose-a-database-password
    postgresPassword: choose-a-postgres-admin-password
  primary:
    persistence:
      storageClass: standard
      size: 10Gi

slskd:
  enabled: false

music:
  existingClaim: music-library

persistence:
  storageClass: standard
  size: 50Gi

ingress:
  enabled: true
  className: nginx
  hosts:
    - host: music.example.com
      paths:
        - path: /
          pathType: Prefix
```

Save it outside the repository as `peerphonic-values.yaml`. Replace the storage
class, host, claim, and every password. For production, create Kubernetes
Secrets instead of storing credentials in values. The supported existing-secret
names and key mappings are documented in the chart's `values.yaml`.

## Install from the repository

```bash
helm upgrade --install peerphonic deploy/helm/peerphonic \
  --namespace peerphonic \
  --create-namespace \
  --values peerphonic-values.yaml \
  --wait \
  --timeout 10m
```

Check the deployment:

```bash
kubectl -n peerphonic get pods,services,ingress,pvc
kubectl -n peerphonic rollout status deployment/peerphonic
kubectl -n peerphonic rollout status deployment/peerphonic-web
kubectl -n peerphonic exec deployment/peerphonic -c peerphonic -- \
  wget -qO- http://127.0.0.1:8080/api/v1/ready
```

Published releases can also be installed from the OCI chart repository. Choose
an existing release version instead of copying the example version literally:

```bash
helm upgrade --install peerphonic \
  oci://ghcr.io/randomtoy/charts/peerphonic \
  --version VERSION \
  --namespace peerphonic \
  --create-namespace \
  --values peerphonic-values.yaml
```

## Enable managed Jackett

For external Jackett or Prowlarr servers, use
[Settings → Torrent discovery](../user-guide.md#set-up-torrent-discovery).
Enter the Torznab URL reachable from the pod and the API key separately
over HTTPS. Peerphonic encrypts these keys in the database. Preserve
`/data/peerphonic.auth.key` on the backend PVC even with PostgreSQL.
External connections work with or without the sidecar.

For a managed sidecar, generate a random key with `openssl rand -hex 16`.
Store it as `jackett-api-key` in the Secret selected by `auth.existingSecret`.
Override the name with `auth.keys.jackettApiKey`. If Helm creates the Secret, provide
`jackett.apiKey` in a private values file.

```yaml
jackett:
  enabled: true
  timeoutSeconds: 15
  persistence:
    size: 1Gi
```

The sidecar listens on loopback and has no Service. The chart keeps its PVC
when disabled or uninstalled. Use `jackett.persistence.existingClaim` to reuse
an existing configuration. The mounted key must match the key Jackett saved on
first start. Back up this claim separately from Peerphonic. The dashboard
allows **Configure RuTracker** and **Check** without opening port 9117.
See [discovery diagnostics](../operations.md#torrent-discovery-diagnostics)
if the tracker is unavailable.

To disable Jackett, turn off both `jackett.flareSolverr.enabled` and
`jackett.enabled`, then upgrade the release.
Keep the key and claim for a later upgrade. When reusing a retained PVC, put
its name in `jackett.persistence.existingClaim` before enabling the sidecar.

### Optional FlareSolverr for Jackett

If RuTracker requires a browser check, merge these settings into your existing
values file and upgrade the release. Keep the same Jackett key and PVC.

```yaml
jackett:
  enabled: true
  timeoutSeconds: 150
  flareSolverr:
    enabled: true
    resources:
      requests: {cpu: 100m, memory: 256Mi}
      limits: {cpu: "2", memory: 1Gi}
```

With FlareSolverr enabled, Jackett allows 120 seconds per browser check.
The chart defaults to 150 seconds for Peerphonic requests to Jackett in this
mode, or 15 seconds otherwise. Review any explicit `jackett.timeoutSeconds`
on upgrade because it overrides the default.

The chart defaults to FlareSolverr off. The repository's
[`values-k3s.yaml`](../../deploy/values-k3s.yaml) enables it. The browser runs as
a separate non-root container with no Secret or PVC mounts. It listens only on
`127.0.0.1:8191` inside the backend pod. Keep this port private.
Allow time for browser startup, then [verify the connection](../operations.md#torrent-discovery-diagnostics).

To remove the browser, set `jackett.flareSolverr.enabled: false`, restore the
previous timeout and upgrade. On its next start, Jackett clears the managed URL and restores the previous browser timeout.
The backend restarts briefly on either change.

## Listener player

The player is disabled by default. To run it as a separate Deployment,
merge this block into the same `peerphonic-values.yaml` used for installation.

```yaml
player:
  enabled: true
```

This creates one stateless Nginx replica, a ClusterIP Service on port 80,
and a ConfigMap. Set `player.replicaCount` to scale the frontend. The player
needs no music mount, volume claim, or database credentials. Its proxy uses
the release's backend Service and forwards only the session and music routes
used by the player. Keep `web.enabled` independent of this setting.

For remote access, give the player a dedicated HTTPS host. The following
example adds a listener Ingress while the top-level `ingress` settings
continue to configure the dashboard. Use an existing TLS Secret or arrange
certificate issuance with your ingress controller.

```yaml
player:
  enabled: true
  ingress:
    enabled: true
    className: nginx
    hosts:
      - host: listen.example.com
        paths:
          - path: /
            pathType: Prefix
    tls:
      - secretName: peerphonic-player-tls
        hosts:
          - listen.example.com
```

Apply changes with the same Helm upgrade command, namespace and values file
as above. For the release named `peerphonic`, verify the player with

```bash
kubectl -n peerphonic rollout status deployment/peerphonic-player
helm test peerphonic -n peerphonic
kubectl -n peerphonic port-forward service/peerphonic-player 8082:80
```

Open `http://localhost:8082` for local checks in browsers that accept secure
cookies on localhost. Use HTTPS if the browser rejects the session cookie.
The player image defaults to `ghcr.io/randomtoy/peerphonic-player` with the
chart app version. For development builds, set `player.image.repository` and
`player.image.tag` to a reachable build matching the backend. The K3s workflow
uses the same commit tag for all three images.

To remove the player, set `player.enabled: false` and upgrade again. Helm
removes its Deployment, Service, ConfigMap and Ingress. The backend keeps
the catalog, playlists and saved playback queues.

## Enable bundled slskd

slskd runs as a sidecar so it and Peerphonic see growing download files on the
same PVC. Add the following values and use a real Soulseek account:

```yaml
slskd:
  enabled: true
  apiKey: replace-with-at-least-16-random-characters
  webUsername: slskd
  webPassword: choose-a-private-web-password
  soulseekUsername: your-soulseek-username
  soulseekPassword: your-soulseek-password
```

The slskd HTTP Service is `ClusterIP`. For maintenance, open a temporary local
tunnel instead of exposing its API publicly:

```bash
kubectl -n peerphonic port-forward service/peerphonic-slskd 5030:5030
```

## Music storage

The portable option is a read-only PVC:

```yaml
music:
  existingClaim: music-library
  readOnly: true
```

For a single-node home cluster, `music.hostPath` can reference a node directory.
It ties the pod to data available on that node and is not suitable for arbitrary
rescheduling. If neither a claim nor host path is provided, `/music` is empty
ephemeral storage.

The Peerphonic data claim stores its credential key, torrent metadata, cache,
Soulseek state, partial downloads, and completed downloads. PostgreSQL uses a
separate claim.

## Ingress and P2P networking

The dashboard Ingress also routes `/api` and `/rest`, so OpenSubsonic clients can
use the same hostname. Terminate TLS at the ingress controller and do not expose
the service over plain HTTP on an untrusted network.

BitTorrent needs TCP and UDP, while Soulseek needs TCP. In clusters with a load
balancer, use:

```yaml
peerphonic:
  torrentService:
    type: LoadBalancer

slskd:
  networkService:
    type: LoadBalancer
```

`NodePort` is also supported when the corresponding node and router ports are
forwarded explicitly. UPnP from inside Kubernetes is usually unreliable because
the pod does not own the node's LAN address.

## Backups and upgrades

Enable scheduled metadata backups on the data PVC:

```yaml
backup:
  enabled: true
  schedule: "0 3 * * *"
```

PostgreSQL backups use `pg_dump`; SQLite deployments use Peerphonic's snapshot
command. Archives contain metadata and the credential key, not music or cached
media. Apply retention using the storage platform or a reviewed cleanup policy.

Upgrade with the same values file and a newer chart or image version. Review
release notes, take a backup, and keep `--wait` enabled so Helm reports failed
rollouts.
