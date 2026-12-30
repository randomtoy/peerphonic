# Native installation

Use a native installation when you want a single Peerphonic process with SQLite
and do not need the bundled web proxy or PostgreSQL.

## Requirements

- Go 1.25 or newer;
- a readable music directory;
- FFmpeg in `PATH` if clients need MP3 transcoding;
- optional: a separately installed slskd instance for Soulseek.

## Build

```bash
git clone https://github.com/randomtoy/peerphonic.git
cd peerphonic/backend
go build -o peerphonic ./cmd/peerphonic
```

## First start

Choose a private bootstrap password before creating the database:

```bash
PEERPHONIC_USERNAME=admin \
PEERPHONIC_PASSWORD='choose-a-private-password' \
./peerphonic serve \
  --music /absolute/path/to/Music \
  --database /absolute/path/to/peerphonic.db \
  --cache /absolute/path/to/peerphonic-cache \
  --torrents /absolute/path/to/torrents
```

The backend listens on `:8080`. Connect an OpenSubsonic client to
`http://localhost:8080`, or verify it directly:

```bash
curl 'http://localhost:8080/rest/ping?u=admin&p=choose-a-private-password&v=1.16.1&c=curl&f=json'
```

The configured username and password are bootstrap values. Once the database
contains users, changing those startup values does not overwrite existing
accounts. Use the dashboard or Peerphonic API to manage them.

## Run from a JSON configuration

Copy and edit the provided example:

```bash
cp config.example.json peerphonic.json
./peerphonic serve --config peerphonic.json
```

Configuration precedence is: defaults, JSON file, environment variables, then
CLI flags. See the [configuration reference](../configuration.md).

## Run as a service

Use the service manager supplied by your operating system. Give the service
account read access to the music directory and read/write access to the database,
credential key, cache, and torrent directories. Stop the process gracefully with
`SIGTERM` so active HTTP requests receive a shutdown window.

Back up both the SQLite database and its generated `<database>.auth.key` file.
The supported online backup command is described in [Operations](../operations.md).

## Optional torrent discovery

Add external Jackett or Prowlarr servers in the dashboard under
**Settings → Torrent discovery → Add connection** or through the
[settings API](../configuration.md#connection-settings-api).
Use a Torznab endpoint reachable by the Peerphonic process. Send the external
API key in its own field over HTTPS. Peerphonic encrypts it in the metadata
database with the credential key. Leave managed Jackett disabled for this setup.

For a separate Jackett process managed on the same host, bind its dashboard
to loopback and keep its configuration directory private and persistent.
Set these variables for the Peerphonic service and restart it.

```bash
export PEERPHONIC_JACKETT_ENABLED=true
export PEERPHONIC_JACKETT_URL=http://127.0.0.1:9117
export PEERPHONIC_JACKETT_API_KEY_FILE=/etc/peerphonic/jackett-api-key
```

The file must contain Jackett's current API key and be readable by the service
account. Alternatively set `PEERPHONIC_JACKETT_API_KEY` through the service
manager's secret mechanism and omit the file setting. Use [RuTracker setup](../configuration.md#configure-rutracker-in-managed-jackett)
only with a trusted Jackett instance whose dashboard is private.
To disconnect it, unset the three variables and restart Peerphonic. External
connections can be disabled individually without restarting.

## Optional dashboard

The dashboard in `web/` is static but expects `/api/` and `/rest/` to be proxied
to the backend. Docker Compose already supplies this proxy. For a native setup,
serve the directory through nginx or another web server and proxy both prefixes
to port `8080`; opening `index.html` directly is insufficient.
