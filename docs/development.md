# Development

## Repository layout

```text
peerphonic/
├── backend/
│   ├── cmd/peerphonic/
│   ├── internal/core/
│   ├── internal/adapters/
│   ├── internal/api/
│   ├── migrations/
│   └── postgresmigrations/
├── web/
├── player/
├── deploy/
│   └── helm/peerphonic/
└── docs/
```

The backend follows hexagonal boundaries described in
[Architecture](architecture.md). The web dashboard is static and the backend
must remain usable without it.

## Backend checks

```bash
cd backend
go test ./...
go vet ./...
```

Add tests for meaningful behavior and focused adapter integration. Database
schema changes require migrations for both supported metadata backends where
applicable.

## Torrent discovery acceptance

Run these checks from `backend/`. Set `PEERPHONIC_TEST_POSTGRES_URL` to a
dedicated test database to include PostgreSQL. The application test creates
and drops its own schema. Without the URL only its SQLite case runs.

```bash
go test -count=1 ./cmd/peerphonic -run 'TestDiscoveryToOpenSubsonic|TestDiscoveryMetadataAPI|TestManagedRuTrackerAPI'
go test -count=1 ./internal/adapters/providers/torrent -run 'TestOpenSubsonicSeekFromLocalPeer|TestPreviewExchangesOnlyMetadata'
```

The application tests use local HTTP fixtures. The playback test transfers
synthetic bytes between two loopback peers. It checks forward and backward
seeks and verifies that neither neighbouring file is selected or downloaded.

For a release, also exercise real services outside CI with a controlled
multi-disc torrent and a local seed.

1. Follow [connection setup](user-guide.md#set-up-torrent-discovery) on a
   clean installation. Check managed Jackett first, then external Jackett and
   Prowlarr separately with the sidecar off. Record which trackers were
   actually tested. For RuTracker, complete any CAPTCHA in Peerphonic and
   check the configuration again after restarting Jackett.
2. Search in Cyrillic, preview the discography, cancel and reopen it. Verify
   the album and track counts and zero media transfer. Confirm and import
   twice. Expect a single source. Check [diagnostics](operations.md#torrent-discovery-diagnostics)
   for failed indexers and verify that logs and metrics omit credentials,
   signed links and search text.
3. Disable the connection, restart and rescan. Use OpenSubsonic
   `search3` and `getAlbum` to check IDs and disc order. Seek within one
   track using `stream` and HTTP Range. Expect `206` and the requested
   bytes. Check manual import, local playback and any configured Soulseek
   connection again.

## Dashboard check

```bash
node --check web/app.js && node --check web/discovery-settings.js
```

For interactive work, serve `web/` through a proxy that forwards `/api/` and
`/rest/` to a running backend. The Docker setup provides this routing.

## Helm checks

The chart requires secrets. Existing-secret placeholders are sufficient for
render validation:

```bash
helm lint --strict deploy/helm/peerphonic \
  --set auth.existingSecret=peerphonic-auth \
  --set postgresql.auth.existingSecret=peerphonic-postgresql

helm template peerphonic deploy/helm/peerphonic \
  --set auth.existingSecret=peerphonic-auth \
  --set postgresql.auth.existingSecret=peerphonic-postgresql \
  >/tmp/peerphonic.yaml
```

## Jackett deployment checks

Run `deploy/check-jackett.sh` with Bash, Helm, Docker Compose and jq.
It checks both Compose configurations and the packaged chart with Jackett
disabled, enabled and using existing storage. It uses placeholder credentials
and needs neither a running Docker daemon nor a Kubernetes cluster.

## Container builds

```bash
docker build -f deploy/Dockerfile -t peerphonic:dev .
docker build -f web/Dockerfile -t peerphonic-web:dev .
docker build -f player/Dockerfile -t peerphonic-player:dev .
```

## Branches and commits

Use a branch prefix that describes the change:

```text
feature/*
fix/*
docs/*
refactor/*
```

Keep commits small and logically complete. Do not combine unrelated changes or
leave the repository knowingly broken between completed milestones.

GitHub Actions run backend tests and vet, dashboard syntax checks, container
builds, and Helm validation. Version tags publish the packaged Helm
chart and multi-architecture backend, dashboard, and listener player images.
