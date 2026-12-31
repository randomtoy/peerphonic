# Configuration reference

Peerphonic applies configuration in this order, with later sources taking
precedence:

1. built-in defaults;
2. JSON configuration file;
3. `PEERPHONIC_*` environment variables;
4. command-line flags.

Pass a JSON file with `--config peerphonic.json` or set `PEERPHONIC_CONFIG`.
See [`backend/config.example.json`](../backend/config.example.json) for a complete
example.

## Server and storage

| JSON field | Environment | CLI | Default |
| --- | --- | --- | --- |
| `address` | `PEERPHONIC_ADDRESS` | `--address` | `:8080` |
| `music_dir` | `PEERPHONIC_MUSIC_DIR` | `--music` | required |
| `metadata_driver` | `PEERPHONIC_METADATA_DRIVER` | `--metadata-driver` | `sqlite` |
| `database` | `PEERPHONIC_DATABASE` | `--database` | `peerphonic.db` |
| `database_url` | `PEERPHONIC_DATABASE_URL` | `--database-url` | empty |
| `credential_key_path` | `PEERPHONIC_CREDENTIAL_KEY_PATH` | `--credential-key` | `<database>.auth.key` |
| `cache_dir` | `PEERPHONIC_CACHE_DIR` | `--cache` | `cache` |
| `cache_size_bytes` | `PEERPHONIC_CACHE_SIZE_BYTES` | `--cache-size` | 10 GiB |
| `scan_on_start` | `PEERPHONIC_SCAN_ON_START` | `--scan` | `true` |
| `scan_interval_seconds` | `PEERPHONIC_SCAN_INTERVAL_SECONDS` | `--scan-interval` | `300` |
| `ffmpeg_path` | `PEERPHONIC_FFMPEG_PATH` | `--ffmpeg` | `ffmpeg` |

PostgreSQL requires `metadata_driver=postgres` and a `database_url`. SQLite is
the zero-configuration default. An empty FFmpeg path disables transcoding.

## Bootstrap authentication

| JSON field | Environment | CLI | Default |
| --- | --- | --- | --- |
| `username` | `PEERPHONIC_USERNAME` | `--username` | `admin` |
| `password` | `PEERPHONIC_PASSWORD` | `--password` | `admin` |
| `auth_failure_limit` | `PEERPHONIC_AUTH_FAILURE_LIMIT` | `--auth-failure-limit` | `10` |
| `auth_failure_window_seconds` | `PEERPHONIC_AUTH_FAILURE_WINDOW_SECONDS` | `--auth-failure-window` | `60` |
| `auth_block_seconds` | `PEERPHONIC_AUTH_BLOCK_SECONDS` | `--auth-block-time` | `60` |

Never expose a first start with the default password. Bootstrap values create
the initial account only when no users exist; they do not reset database users.
The credential key protects reversible credentials needed for OpenSubsonic token
authentication and must be backed up with the metadata database.

## BitTorrent

| JSON field | Environment | CLI | Default |
| --- | --- | --- | --- |
| `torrent_dir` | `PEERPHONIC_TORRENT_DIR` | `--torrents` | `torrents` |
| `torrent_seed` | `PEERPHONIC_TORRENT_SEED` | `--torrent-seed` | `true` |
| `torrent_port` | `PEERPHONIC_TORRENT_PORT` | `--torrent-port` | `42069` |
| `torrent_port_forwarding` | `PEERPHONIC_TORRENT_PORT_FORWARDING` | `--torrent-port-forwarding` | `false` |
| `torrent_upload_limit_bytes_per_second` | `PEERPHONIC_TORRENT_UPLOAD_LIMIT_BYTES_PER_SECOND` | `--torrent-upload-limit` | `0` |
| `torrent_download_limit_bytes_per_second` | `PEERPHONIC_TORRENT_DOWNLOAD_LIMIT_BYTES_PER_SECOND` | `--torrent-download-limit` | `0` |
| `torrent_max_active_downloads` | `PEERPHONIC_TORRENT_MAX_ACTIVE_DOWNLOADS` | `--torrent-max-downloads` | `3` |

Port `0` selects a random listen port. Transfer limit `0` means unlimited.
Transfer limits saved through the dashboard or API override startup values on
later runs.

## Torrent discovery

External Jackett and Prowlarr connections work independently of the managed
Jackett settings below. See [Docker](installation/docker.md#optional-jackett-sidecar)
and [Kubernetes](installation/kubernetes.md#enable-managed-jackett) for sidecar setup.

| JSON field | Environment | CLI | Default |
| --- | --- | --- | --- |
| `jackett_enabled` | `PEERPHONIC_JACKETT_ENABLED` | `--jackett-enabled` | `false` |
| `jackett_url` | `PEERPHONIC_JACKETT_URL` | `--jackett-url` | `http://127.0.0.1:9117` |
| `jackett_timeout_seconds` | `PEERPHONIC_JACKETT_TIMEOUT_SECONDS` | `--jackett-timeout` | `15` |
| `jackett_api_key_file` | `PEERPHONIC_JACKETT_API_KEY_FILE` | `--jackett-api-key-file` | empty |
| — | `PEERPHONIC_JACKETT_API_KEY` | — | empty |

With managed Jackett enabled, supply exactly one key source. Peerphonic reads
a mounted key file on demand. The API reports whether the sidecar is enabled
independently of its availability.

### Connection settings API

Use HTTP Basic authentication over HTTPS with the `sources.manage` permission.
`GET /api/v1/settings/discovery` returns the current version, external connections,
managed indexer selections, default filters and read-only `jackettEnabled` flag.
Keys are write-only. Back up the credential key with the database to preserve
access to external connections.

`PUT /api/v1/settings/discovery` replaces the complete settings in one operation.
Send the version from GET and omit `jackettEnabled`. A stale write returns 409.
A first configuration with one external connection can look like this.

```json
{
  "version": 0,
  "connections": [{
    "name": "Home",
    "provider": "jackett",
    "url": "https://jackett.example/api/v2.0/indexers/all/results/torznab",
    "timeoutSeconds": 15,
    "apiKey": "<external API key>",
    "indexers": [{"id": "rutracker", "priority": 1, "categories": [3000]}]
  }],
  "jackettIndexers": [],
  "filters": {"scope": "music", "formats": ["flac"], "minSeeders": 1}
}
```

- Use `jackett` or `prowlarr` and an HTTP(S) Torznab endpoint without credentials,
  query parameters or fragments. Timeouts range from 1 to 300 seconds.
- Omit `id` for a new connection. Keep its assigned ID when editing. Omit
  `apiKey` to keep the current key. Changing the endpoint or provider requires
  a fresh key. Set `disabled` to `true` to skip searches and checks while keeping
  the key. Omitting a connection removes it and its stored key.
- Indexer IDs are scoped to a connection. Lower priorities come first. Use
  `jackettIndexers` for the managed instance. An empty list selects the defaults.
- Filter settings support `scope` (`music`, `audiobook`, `all`), `collectionKind`,
  `formats`, `minSizeBytes`, `maxSizeBytes`, `fromYear`, `toYear`, `minSeeders`
  and `freeleechOnly`.

### Connection checks

Saving settings starts a background check of new and changed connections.
A failed check leaves the settings saved and does not affect server readiness.
No probes run on startup or on a schedule. Both endpoints below require
`sources.manage`.

- `GET /api/v1/settings/discovery/status` reads the in-memory status list without
  contacting providers. It includes `managed-jackett` even when disabled.
- `POST /api/v1/settings/discovery/check` accepts `{"connectionId":"managed-jackett"}`
  or a saved external connection ID. It refreshes that connection and returns
  its status. Overlapping checks share one request. Unknown or disabled IDs
  return 404. A concurrent edit can invalidate a pending check and return 409.

The response separates `server` reachability from `authorization`. Each entry in
`indexers` reports its own API `state`, upstream `tracker` state and advertised
search fields and category IDs. A successful capabilities request alone leaves
authorization and tracker reachability `unknown`. Managed Jackett can also
test its trackers. This can contact the tracker even before a search. Peerphonic
does not call administrative endpoints on external servers.

Check for `checking: true` while a probe is pending. Completed results include
`checkedAt` and expire after six hours or on restart. After a temporary
capabilities failure, the next search after 30 seconds retries the failed
indexers. Healthy capabilities keep their original expiry. A manual check
refreshes all indexers immediately. Possible states include
`available`, `unavailable`, `unknown`, `disabled`, `denied`, `rate_limited`,
`timeout` and `invalid_response`. A reachable server can still report a failed
indexer. Use the final Torznab URL because probes do not follow redirects.

### Configure RuTracker in managed Jackett

These operations require `sources.manage` and the optional **managed** Jackett.
Keep its administrative port private. Peerphonic uses the sidecar's local
dashboard session for setup and tracker tests. A Jackett dashboard password
prevents automatic login. The API key remains separate and is used for
Torznab. Configure external Jackett and Prowlarr instances in their own UIs.

If a tracker requires a browser check, enable the optional FlareSolverr
container in [Compose](installation/docker.md#optional-flaresolverr-for-jackett)
or [Helm](installation/kubernetes.md#optional-flaresolverr-for-jackett).
Jackett may send tracker requests, including credentials and cookies, to
this local browser. Use a trusted image and keep its API private. A tracker
can still ask for a CAPTCHA or decline the request.

The Jackett startup script uses `jq` to update `FlareSolverrUrl` and
`FlareSolverrMaxTimeout` atomically on both new and existing volumes. A different saved URL blocks activation.
Keep the sidecar off to retain that integration, or clear the URL in Jackett
before enabling it.

The managed sidecar sets `FlareSolverrMaxTimeout` to `120000` milliseconds.
With the sidecar enabled, the Compose override and Helm chart default to 150
seconds per Jackett request, including form preparation and login testing.
Shorter explicit values still apply. The dashboard stops waiting after 160
seconds per request. Allow at least 160 seconds on any reverse proxy in front
of the API. If a submission times out, check the saved state before retrying.

Use the base path `/api/v1/settings/discovery/managed-jackett/rutracker`.
Send JSON over HTTPS with `Content-Type: application/json` for both writes.
The API accepts no query parameters, connection IDs or destination URLs.

1. **GET** the base path to read `{"configured":false}` or
   `{"configured":true}`. This reads Jackett's configured indexers without
   opening a login form. Use the discovery connection check for reachability.
2. **POST** `{}` to the base path followed by `/setup` when the user starts
   setup. Jackett requests the tracker login page. Peerphonic returns
   `setupId`, `expiresAt` and, when needed, a `captchaImage` data URL.
   Display the image to the user. Only the latest form is valid, for five
   minutes and for the Peerphonic account that opened it.
3. **PUT** the completed form to the base path. Omit `captchaText` when
   no image was returned.

```json
{
  "setupId": "ID_FROM_SETUP",
  "username": "TRACKER_USERNAME",
  "password": "TRACKER_PASSWORD",
  "captchaText": "ANSWER_FROM_USER"
}
```

Jackett checks the login and tests the indexer. A successful response is
`{"configured":true}`. Reload the settings version and repeat any earlier
search before importing. An empty managed indexer selection automatically
includes configured trackers. For an explicit selection, add `rutracker`
to `jackettIndexers` if needed.

Peerphonic keeps the form binding in memory. It does not persist the tracker
credentials, cookies, image or answer. Each submission to Jackett consumes
the form, including failed attempts. After a timeout, check the configuration
before opening another form.

| HTTP status | Meaning |
| --- | --- |
| 400 / 415 | Correct the fields or JSON content type. |
| 401 / 403 | Authenticate with a Peerphonic account that has `sources.manage`. |
| 404 | Managed Jackett is disabled. |
| 409 | Another operation is running, or the form expired or was replaced. |
| 422 | Jackett rejected the credentials or CAPTCHA. Start a new setup. |
| 429 | Wait before retrying. |
| 502 | Check Jackett availability, administrative access and response format. |
| 503 | Jackett reported a browser check. The message distinguishes missing FlareSolverr configuration from a failed check. |
| 504 | Check the Jackett timeout and verify the saved state before retrying. |

### Search sessions

Open **Sources → Torrent discovery** or use the API with `sources.manage`.
Searches use configured connections and leave the library and downloads unchanged.

- `POST /api/v1/discovery/searches` starts a search. Send a JSON body such as
  `{"scope":"music","text":"Winter"}`. The response is HTTP 202 with a temporary
  `searchId` and a polling URL in `Location`.
- `GET /api/v1/discovery/searches/{searchId}?offset=0&limit=50` returns the
  current page, total count and per-indexer progress in `sources`. Poll once
  per second while `state` is `running`. Stop polling on `completed`,
  `failed` and `cancelled`. Check individual source failures even if the
  search completed. Paging reads existing results without contacting indexers.
- `POST /api/v1/discovery/searches/{searchId}/more` requests the next batch
  from every source with `hasMore`. Wait for the current batch to finish and
  send its number, for example `{"batch":1}`. HTTP 202 returns the new batch
  number and the same polling URL. Resume polling with the same filters.
  A duplicate, stale, cancelled or exhausted request returns HTTP 409.
  Refresh the session before trying again. A transient failure can leave a
  source eligible for an explicit retry at its previous position.
- `DELETE /api/v1/discovery/searches/{searchId}` cancels outstanding work
  and returns HTTP 204. Completed results remain readable until expiry.

The required `scope` is `music`, `audiobook` or `all`. Music searches accept
`artist`, `album` and the boolean `discography`. Audiobook searches accept
`author`, `bookTitle` and `series`. All scopes accept `text`. Supply at least
one nonempty text field and at most 512 characters across the fields.
Changing scope starts a new session.

Peerphonic runs up to four indexer jobs at once and requests up to 100 results
per indexer per batch. A page contains up to 50 results. Sessions are private to the
user who started them and expire after 30 minutes or on restart. Requests
for another user's session or an expired ID return HTTP 404. When running
multiple replicas, route each session's requests to the same instance.

#### Filtering and sorting results

Use query parameters on the polling URL. The server filters and sorts all
received results before applying `offset` and `limit`. The response's `total`
counts matching collections. Source counts are cumulative before filtering.

Listings with the same verified info hash share a temporary collection ID
and retain separate offers. Titles alone cannot establish identity.
Conflicting classifications remain unknown. Sorting uses the highest seeder
count among matching offers. Counts from different offers are never added.

Pass `anchorId` with the selected collection ID to follow it across changes
in result order. If it still matches, the server returns the page containing
that ID and its starting `offset`. Omit the anchor for explicit navigation.

| Parameter | Meaning |
| --- | --- |
| `contentKind` | `music`, `audiobook` or `unknown` within the search scope |
| `collectionKind` | `album`, `single`, `compilation`, `discography`, `book`, `book_series`, `author_collection` or `unknown` |
| `author`, `series` | Case-insensitive substring of the corresponding metadata field |
| `connectionId`, `indexerId` | Supply both IDs from a source in the response |
| `format` | Repeat for alternatives, e.g. `format=flac&format=mp3` |
| `minSizeBytes`, `maxSizeBytes`, `fromYear`, `toYear`, `minSeeders` | Inclusive bounds. Zero disables a bound |
| `freeleechOnly` | Set to `true` to require confirmed freeleech |
| `sort` | `relevance` (default), `title`, `size`, `seeders`, `publishedAt` or `year` |
| `order` | `asc` or `desc`. Title defaults to ascending, other sorts to descending |

Each session captures the saved filter `defaults` at startup. The submitted
scope determines what the indexers search. Supplying any result filter
replaces the saved result filters for that GET only. Use `defaults=false`
to clear them all. Send the same parameters on subsequent polls and pages.

Every returned offer must satisfy all active offer filters. Unknown values
fail a corresponding filter and sort last in either direction. Relevance
prioritizes exact matches, then phrases, then individual words. More seeders
break relevance ties. Equal keys retain the original result order.

#### Prepare metadata for one offer

Use `POST /api/v1/discovery/searches/{searchId}/metadata` with the result's
`id` and one of its `offers[].offerId` values from the polling response.

```json
{"resultId":"RESULT_ID","offerId":"OFFER_ID"}
```

The session owner needs `sources.manage`. The endpoint accepts only these two
IDs. It returns the IDs and `kind`. A `torrent` response includes `sizeBytes`
for the metadata file. A `magnet` response means peer metadata is still
needed. No peer connection, import or scan starts during this request.

The server accepts only download URLs on the configured scheme, host, port
and proxy base path for the selected indexer. Supported paths are Jackett's
`/dl/{indexerId}` and Prowlarr's `/{indexerId}/download` and
`/api/v1/indexer/{indexerId}/download`. Configure the indexer to proxy downloads
through that server. Direct tracker URLs and HTTP redirects are rejected.
A redirect to a valid magnet is handled locally.

The connection timeout and a 16 MiB file limit apply. Peerphonic checks the
torrent's info hash when the listing supplies one. It keeps only the last
successfully prepared offer in session memory until another selection,
expiry or restart. The response omits credentials, addresses and raw metadata.

- HTTP 404 indicates an unknown, expired or inaccessible selection.
- HTTP 409 indicates changed discovery settings or a mismatched info hash.
  Run a new search before selecting an offer again.
- HTTP 422 indicates an untrusted location, unsupported offer, invalid
  metadata or an oversized response.
- HTTP 429, 502 and 504 indicate rate limiting, an upstream failure and a
  timeout respectively.

#### Preview an offer

Send the same two IDs to `POST /api/v1/discovery/searches/{searchId}/preview`.
For a torrent file, the response includes `preview.tracks`, `preview.files`
and `preview.totalBytes`. The file count and size include non-audio files.

The `preview.albums` array groups tracks by artist, album and disc. Each
album and disc has an audio-only `sizeBytes` total. A disc or track number
of zero means the number is unknown. A track includes its title, format and
byte size. The optional `skippedFiles` array lists relative paths, sizes and
reasons (`artwork` or `unsupported`) for files excluded from the track list.

Peerphonic compares the inferred artist, album, title, disc and track number
against current library metadata using the catalog's normalization rules.
Unknown artist or album placeholders are excluded. Each matching file gets
`possibleMatch: true` and contributes to `possibleMatches`. Formats and file
sizes do not affect matching. If a catalog lookup fails, `matchesUnavailable`
is true and no partial matches are reported. Preview never merges tracks.

A magnet initially returns `needsPeers: true`. After explicit consent, repeat
the request with the same IDs and `"fetchPeers": true`. Selecting a different
offer invalidates that confirmation (HTTP 409). Cancel the HTTP request to
stop waiting. A peer timeout after 45 seconds returns HTTP 504. Unsafe file
paths and torrents without supported audio return distinct HTTP 422 messages.

Peerphonic first checks for saved metadata with the same info hash. Otherwise
it uses an isolated DHT client on an ephemeral port. It ignores trackers,
explicit peers, web seeds and metadata URLs from the magnet. Tracker-only
releases need a torrent file. Preview does not request audio, write media,
start an import or interrupt existing playback.

#### Confirm a reviewed offer

A completed preview returns a temporary `previewId` and `contentKind`.
The metadata endpoint and a magnet awaiting peer consent do not issue
preview IDs. Send the latest selection to
`POST /api/v1/discovery/searches/{searchId}/confirm`.

```json
{"resultId":"RESULT_ID","offerId":"OFFER_ID","previewId":"PREVIEW_ID","contentKind":"music"}
```

When the preview type is `unknown`, choose `music` or `audiobook`. For a known
type, omit the field or send the same value. An invalid choice returns HTTP
422. The server rechecks `sources.manage`, session ownership and the discovery
settings version. It resolves the same offer again and compares the entire
torrent file with the reviewed bytes. For a magnet it checks the URI and
the saved metadata without opening another peer connection.

A replaced preview or changed metadata returns HTTP 409. Preview again
before confirming. A settings change requires a new search. A timeout can
be retried with the same IDs while the session is valid. Success returns
`confirmed: true` and the selected type. Confirmation is held in the search
session only and does not start an import.

#### Import a confirmed offer

Send `POST /api/v1/discovery/searches/{searchId}/import` as the search owner
with `sources.manage`. Only the three IDs from confirmation are accepted.

```json
{"resultId":"RESULT_ID","offerId":"OFFER_ID","previewId":"PREVIEW_ID"}
```

The server checks the current settings version and imports the verified
metadata from the session. It does not retrieve the offer again. HTTP 201
returns `import.sourceId`, `import.tracks` and `import.state` after the scan.
If the scanner is busy, the server saves the metadata and returns HTTP 202
with `import.state` set to `scanning` and an `import.jobId`. It retries the
scan automatically. HTTP 409 indicates a stale or unconfirmed selection, a
settings change or a conflicting import for the same source.

If a response is lost, resend the same three IDs within the same search
session. The server rechecks access and settings and returns the original
receipt. For current status, match the job ID against `id` in
`GET /api/v1/imports`. This list survives restarts. Search sessions do not.

A completed magnet preview normally supplies the same bytes as a torrent
file. If a confirmed magnet has only its reference and review digest left,
the URI importer retrieves metadata in isolation and verifies the digest
before saving it. HTTP 202 includes `import.jobId` for tracking via
`GET /api/v1/imports`. A magnet awaiting its first preview cannot be imported
through this endpoint.

The confirmed type is stored in a `.kind` file next to the torrent metadata
and returned as `contentKind` by `GET /api/v1/torrents`. Manual uploads and
magnet submissions remain available and do not reset an existing type.

File uploads and magnets share one job per source in the torrent directory
under `imports/`. A deferred manual file upload returns HTTP 202 with a
top-level `jobId`. After a restart, Peerphonic checks the saved file against
its digest and the confirmed type, then resumes pending scans without
fetching metadata again. Missing or changed files are reported as failed.
Removing a source through Peerphonic clears its job.

#### Import status

Read `GET /api/v1/imports` with `sources.manage`. Each job has one of four
states.

| State | Meaning |
| --- | --- |
| `fetching_metadata` | Waiting for magnet metadata. |
| `scanning` | Waiting for the scanner, scanning or checking the catalog. |
| `ready` | The catalog contains a source for every supported audio file. |
| `failed` | The job could not finish. See the sanitized `error` field. |

To retry a failed job, POST its exact `updatedAt` and `retryFrom` values
as JSON to `/api/v1/imports/{id}/retry` with `sources.manage`. A `scanning`
retry checks the saved metadata and content type before rescanning.
A `fetching_metadata` retry contacts peers again and requires explicit
confirmation in the dashboard. HTTP 202 returns the resumed job. HTTP 409
indicates a stale attempt or missing or changed metadata. Refresh the job
list or review the source again. Never send a URL, file or magnet to retry.

Peerphonic checks the provider and file key for each audio file, including
different formats of the same song. A local copy cannot satisfy this check.
An import fails if the scanner skips the selected torrent, a source is
missing or the database check fails. Other torrents' warnings are ignored.
The optional `warnings` count includes issues such as unreadable cached tags
that still allow registration. The import response also includes this count.
Manual and scheduled scans update completed jobs too. If a previously
skipped file is restored, the next scan can verify it and clear the error.
Catalog readiness does not guarantee peer availability.

## Soulseek and slskd

| JSON field | Environment | CLI | Default |
| --- | --- | --- | --- |
| `slskd_url` | `PEERPHONIC_SLSKD_URL` | `--slskd-url` | disabled |
| `slskd_api_key` | `PEERPHONIC_SLSKD_API_KEY` | — | empty |
| `slskd_timeout_seconds` | `PEERPHONIC_SLSKD_TIMEOUT_SECONDS` | `--slskd-timeout` | `15` |
| `slskd_downloads_dir` | `PEERPHONIC_SLSKD_DOWNLOADS_DIR` | `--slskd-downloads` | `<cache>/soulseek/downloads` |
| `slskd_incomplete_dir` | `PEERPHONIC_SLSKD_INCOMPLETE_DIR` | `--slskd-incomplete` | `<cache>/soulseek/incomplete` |
| `slskd_max_active_downloads` | `PEERPHONIC_SLSKD_MAX_ACTIVE_DOWNLOADS` | `--slskd-max-downloads` | `2` |
| `slskd_retry_attempts` | `PEERPHONIC_SLSKD_RETRY_ATTEMPTS` | `--slskd-retry-attempts` | `3` |
| `slskd_prebuffer_bytes` | `PEERPHONIC_SLSKD_PREBUFFER_BYTES` | `--slskd-prebuffer-bytes` | `1048576` |
| `slskd_prebuffer_timeout_seconds` | `PEERPHONIC_SLSKD_PREBUFFER_TIMEOUT_SECONDS` | `--slskd-prebuffer-timeout` | `15` |

Peerphonic authenticates to slskd with `X-API-Key`. Use HTTPS or a private
container network because the API key is long-lived. Downloads and incomplete
paths must refer to storage shared with slskd.
