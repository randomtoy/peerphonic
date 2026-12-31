# Architecture

Peerphonic uses hexagonal architecture so catalog and streaming behavior do not
depend on a particular database, filesystem, source network, or HTTP client.

```text
OpenSubsonic API       Peerphonic API
        \                 /
         application services
                  |
          domain and core ports
          /       |        \
 metadata      media       source providers
 storage       storage     local / torrent / Soulseek
```

Dependencies point inward. Core packages do not import SQLite, PostgreSQL, HTTP,
filesystem, Soulseek, or BitTorrent implementations.

## Core

The domain models logical artists, albums, tracks, physical source references,
users, cache state, and transfer state. Application services coordinate catalog
queries, source resolution, streaming, caching, playlists, annotations, and user
management through small ports.

Interfaces live near their consumers. A port is introduced at a real
infrastructure boundary, not merely for theoretical abstraction.

## Unified client search

Both OpenSubsonic search formats call `UnifiedSearchService.Search` with the
authenticated user and a `ports.CatalogSearch`. The HTTP adapter validates
parameters and translates results into the requested wire format.

1. Read the requested page through the catalog search port. It includes tracks
   already known through any provider, even when their audio is remote.
2. If song slots remain, check each registered provider's client permission
   and query rules. Run eligible `ports.SourceSearcher` calls concurrently
   under the request context. A provider may set a shorter timeout.
3. Merge successful batches in registration order, preserving each provider's
   ordering. Skip unavailable offers and duplicates on this page. A failed
   provider contributes no songs. Catalog errors and request cancellation
   propagate to the caller.

A `SearchHit` carries a logical track. For catalog matches, playback selects
the physical source later. External matches also carry an `ExternalOffer`
with a provider name, actions and cache policy. These describe the offer at
search time. The playback path must verify access again before opening media.
Search leaves the catalog and media cache unchanged.

The application registers the same optional Soulseek `DiscoveryService` for
client search and temporary ID lookup. It owns the in-memory results and
persists selected sources on playback or download. The dashboard can also
add a selection explicitly. Tracks imported from torrent files or
magnet links participate in catalog search after registration.

## Metadata storage

SQLite and PostgreSQL implement the same catalog-oriented ports. Migrations are
embedded separately for each database. Persistence rows are kept outside the
domain when representation differs.

Metadata storage includes the catalog, users, playlists, annotations, source
references, transfer settings, pin intent, audit records, and cache metadata.

## Media storage

Binary media is a separate concern from metadata. Local filesystem adapters hold
artwork, cached transcodes, remote audio, and temporary provider data. Core code
depends on blob and resolved-source ports rather than concrete paths.

## Source providers

Local files, torrents, and Soulseek implement provider boundaries. The streaming
service resolves a logical track to an available physical source and returns a
seekable stream. OpenSubsonic handlers never join swarms or call slskd directly.

Provider logic is separate from transport concerns such as peer discovery,
connections, piece transfer, and upload accounting. This keeps future providers
from spreading protocol-specific concepts through the core.

## APIs

`/rest/*` is the OpenSubsonic compatibility adapter. `/api/v1/*` exposes
Peerphonic-specific administration, source management, monitoring, and health.
The optional administration dashboard uses the Peerphonic API. The listener
player uses OpenSubsonic for music and a Peerphonic endpoint for browser
sessions. Third-party clients work without either web application.

## Deployment constraints

PostgreSQL removes the SQLite single-writer constraint, but Peerphonic still
runs one active backend replica because torrent sessions, slskd sidecar state,
local cache coordination, and `ReadWriteOnce` storage are stateful. Horizontal
replication requires explicit distributed ownership and is not currently
implemented.
