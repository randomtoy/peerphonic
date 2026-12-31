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

## Unified search acceptance

Run from `backend/`. The provider fixtures need no external accounts or network
services.

```bash
go test -race -count=1 ./internal/core/services ./internal/api/opensubsonic \
  -run 'TestUnifiedSearch|TestClientSearch|TestSearch3|TestLegacyDiscovery|TestStreamRefreshes'
go test -race -count=1 ./internal/adapters/providers/soulseek \
  -run 'TestSlskdResolveAfterEnqueuedTransferAlreadyFailed|TestSlskdResolveRejectsFailedTransferBeforeOpeningStream'
```

The service tests cover permission and query boundaries, concurrent providers,
timeouts, cancellation, deduplication and per-offer actions. The HTTP tests
exercise both response formats, temporary song lookup, the first stream or
download and recovery from stale sources. Keep the existing catalog-only
offset behavior covered until external pagination has its own contract.

To add a track search provider, register a `ClientSearchProvider` in
`cmd/peerphonic/app.go` only when configured. Supply a uniquely named
`ports.SourceSearcher`, a client permission and a capability function. Set
query limits and a timeout where needed. Respect context cancellation and
return opaque IDs that remain distinct across providers. Before enabling
client results, implement temporary ID lookup and playback for that source,
including download and cache restrictions. Search capabilities alone cannot
enforce those restrictions.

## Dashboard check

```bash
node --check web/app.js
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
