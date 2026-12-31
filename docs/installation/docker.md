# Docker installation

Docker Compose is the simplest installation that includes both the Peerphonic
backend and its administration dashboard.

## Requirements

- Docker Engine or Docker Desktop with Compose;
- an absolute path to a music directory;
- enough local disk space for metadata and the media cache.

## Start with Compose

```bash
git clone https://github.com/randomtoy/peerphonic.git
cd peerphonic

export MUSIC_DIR=/absolute/path/to/Music
export PEERPHONIC_USERNAME=admin
export PEERPHONIC_PASSWORD='choose-a-private-password'

docker compose -f deploy/compose.yaml up --build -d
```

The services are available at:

| Service | Address |
| --- | --- |
| OpenSubsonic and Peerphonic API | `http://localhost:8080` |
| Administration dashboard | `http://localhost:8081` |
| BitTorrent TCP and UDP | `42069` |

Set `PEERPHONIC_WEB_PORT` or `PEERPHONIC_TORRENT_PORT` before startup to change
the published dashboard or torrent port.

## Optional Jackett sidecar

With the standard Compose file, add external Jackett or Prowlarr servers in
[Settings → Torrent discovery](../user-guide.md#set-up-torrent-discovery).
Use a Torznab URL reachable from the backend container. Loopback refers to
the container itself. Enter each API key separately over HTTPS. Peerphonic
encrypts external keys in the database. The bootstrap secret below is only
for the optional sidecar.

To run a private Jackett alongside Peerphonic, add the override below.
The containers share a network namespace. Jackett listens only on loopback
and has its own persistent configuration directory.

Set `JACKETT_CONFIG_DIR` to a directory writable by UID 65532 and
`JACKETT_API_KEY_FILE` to a file readable by that UID. Keep both outside the
repository. On a new Linux installation, prepare them once with the following
commands. Reuse the same key and directory on subsequent starts.

```bash
export JACKETT_CONFIG_DIR=/srv/peerphonic/jackett
export JACKETT_API_KEY_FILE=/srv/peerphonic/jackett-key
sudo install -d -m 700 -o 65532 -g 65532 "$JACKETT_CONFIG_DIR"
if ! sudo test -e "$JACKETT_API_KEY_FILE"; then
  openssl rand -hex 16 | sudo install -m 400 -o 65532 -g 65532 /dev/stdin "$JACKETT_API_KEY_FILE"
fi
```

Include both files for subsequent Compose operations.

```bash
docker compose -f deploy/compose.yaml -f deploy/compose.jackett.yaml up --build -d
```

The key bootstraps the initial Jackett configuration. Changing only the mounted
file later leaves Jackett using its saved key. Keep the two in sync. Back up
the Jackett directory separately because it may contain tracker credentials.

Use **Settings → Torrent discovery → Configure RuTracker** to sign in and
**Check** to verify the connection. For failures see
[discovery diagnostics](../operations.md#torrent-discovery-diagnostics).

To disable Jackett, stop the combined stack and start the standard stack.
This briefly interrupts playback and keeps both data directories.

```bash
docker compose -f deploy/compose.yaml -f deploy/compose.jackett.yaml down
docker compose -f deploy/compose.yaml up -d
```

### Optional FlareSolverr for Jackett

For trackers that require a browser check, add the FlareSolverr override after
the Jackett override. Keep the same key and configuration directory.

```bash
docker compose -f deploy/compose.yaml -f deploy/compose.jackett.yaml \
  -f deploy/compose.flaresolverr.yaml up --build -d
docker compose -f deploy/compose.yaml -f deploy/compose.jackett.yaml \
  -f deploy/compose.flaresolverr.yaml exec jackett curl -fsS http://127.0.0.1:8191/health
```

Repeat the health check until the status is `ok`, then open a new login form. The browser shares
Peerphonic's network namespace and listens on loopback only. No additional key
or published port is required. The override defaults the Jackett timeout to
150 seconds unless `PEERPHONIC_JACKETT_TIMEOUT_SECONDS` is set. Jackett allows
120 seconds for the browser check.

To remove FlareSolverr, run `down` with all three files, then start the stack
with only the base and Jackett files. Include any other overrides you normally
use in both commands. Jackett removes the managed URL and restores the previous browser timeout on startup.

## Storage

Compose mounts the host music directory read-only at `/music`. Mutable data is
kept under `deploy/data/`:

```text
deploy/data/
├── peerphonic.db
├── peerphonic.db.auth.key
├── cache/
└── torrents/
```

Do not delete this directory during a normal upgrade. Back it up according to
[Operations](../operations.md). Cached remote media can be recreated, but the
database and credential key should be treated as persistent state.

## Manage the deployment

```bash
docker compose -f deploy/compose.yaml ps
docker compose -f deploy/compose.yaml logs -f
docker compose -f deploy/compose.yaml restart
docker compose -f deploy/compose.yaml down
```

After pulling changes, rebuild and recreate the services:

```bash
git pull --ff-only
docker compose -f deploy/compose.yaml up --build -d
```

## Build images directly

Both Dockerfiles use the repository root as their build context:

```bash
docker build -f deploy/Dockerfile -t peerphonic:local .
docker build -f web/Dockerfile -t peerphonic-web:local .
```

The backend image exposes port `8080`; the web image also listens internally on
`8080` and expects the backend to be resolvable as `peerphonic:8080`.

## Networking for torrents

Compose publishes the selected BitTorrent port over TCP and UDP. Forward the
same port from the router to the Docker host when inbound peers are required.
Native UPnP/NAT-PMP can be enabled with
`PEERPHONIC_TORRENT_PORT_FORWARDING=true`, but manual forwarding is usually more
predictable on servers.

## Optional slskd

The Compose file does not create a Soulseek account or bundled slskd service.
Connect an existing instance with:

```bash
export PEERPHONIC_SLSKD_URL=http://slskd:5030
export PEERPHONIC_SLSKD_API_KEY='a-long-private-api-key'
```

Peerphonic and slskd must see the same completed and incomplete directories.
Mount `deploy/data/cache/soulseek` into slskd and configure its `downloads` and
`incomplete` subdirectories accordingly. Keep the slskd API on a private
container network whenever possible. See [Music sources](../providers.md).
