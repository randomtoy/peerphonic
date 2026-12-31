# User guide

## Connect a music client

Use the OpenSubsonic endpoint exposed by your installation:

```text
Server:   https://music.example.com
Username: your Peerphonic account
Password: your Peerphonic password
```

For Docker Compose without TLS, the local address is `http://localhost:8080`.
Remote access should use HTTPS through a trusted reverse proxy or ingress.

Peerphonic supports password and token/salt authentication. A client should not
need to know whether a track is local, cached, from a torrent, or from Soulseek.

## First library scan

The server scans the configured music directory at startup by default and then
every five minutes. The **Sources** workspace shows the current scan, indexed
track count, recent maintenance runs, and file warnings. Administrators and
authorized source managers can start a scan manually.

Supported local formats include MP3, FLAC, Ogg/Vorbis, Opus, AAC, M4A/ALAC, WAV,
AIFF, WMA, APE, WavPack, and Musepack. Metadata comes from embedded tags when
available, with directory and filename fallbacks.

## Dashboard workspaces

- **Overview** summarizes the library, providers, cache, and current activity.
- **Sources** scans local music, searches torrent indexers and manages imported
  torrents and magnets.
- **Search** queries Soulseek when slskd is enabled and the account has access.
- **Activity** shows queued, downloading, stalled, failed, cached, and seeding
  work across remote providers.
- **Cache** shows retained media and supports track or album prefetch and pinning.
- **Catalog** manages artist aliases and targeted metadata overrides.
- **Users** creates accounts and delegates capabilities.
- **Settings** controls transfer limits and reports provider readiness.

The dashboard is an administration tool. Continue using an OpenSubsonic client
for normal browsing and playback.

## Accounts and permissions

Administrators always have every management capability. A regular user can be
granted individual capabilities:

| Capability | Effect |
| --- | --- |
| `dashboard.access` | Sign in to the dashboard |
| `monitoring.view` | View cache, downloads, peers, and transfers |
| `sources.manage` | Scan the library and manage torrents and transfer limits |
| `soulseek.search` | Search and preview Soulseek results in the dashboard |
| `soulseek.add` | Add Soulseek tracks or albums to the catalog |
| `soulseek.client-search` | Include temporary Soulseek results in client searches |
| `users.manage` | Manage regular user accounts |
| `catalog.manage` | Merge artist identities and edit track metadata |

Only administrators can assign capabilities, create administrators, or manage
administrator accounts. Delegated user managers cannot elevate themselves.

## Set up torrent discovery

Open **Settings → Torrent discovery** with the `sources.manage` permission.
Choose **Add connection** for an external Jackett or Prowlarr server. Enter
the Torznab URL and API key, then save. **Check** refreshes server and
authorization status. Expand the indexer list to see tracker status, search
modes and category IDs. An unknown status means the check could not establish
that capability.

For the [optional Jackett sidecar](configuration.md#configure-rutracker-in-managed-jackett),
choose **Configure RuTracker**. Allow up to two and a half minutes for each step when a browser check is required.
**Cancel** stops waiting for the form. Enter the tracker credentials and the CAPTCHA
if shown. **Test and save** verifies the login in Jackett. Request a new form
if the previous one expired or the login failed. When using an explicit
selection, include `rutracker` to search it.

If the form reports a browser check, ask the server operator to
[enable or check FlareSolverr](operations.md#torrent-discovery-diagnostics).
Once it is ready, click **New login form** and enter any CAPTCHA yourself.
A browser check failure does not establish whether the password was correct.

Use **Edit** or **Select indexers** to limit the selection. Leave the list
empty to use all advertised indexers. Smaller priority numbers run first.
Use **Search defaults** to set the initial scope and filters for everyone.
Saving changes invalidates earlier searches. **Disable** keeps the key for
later use. **Remove** deletes the connection and key.

## Search torrent indexers

With [Jackett or Prowlarr configured](configuration.md#search-sessions), open
**Sources → Torrent discovery**. Enter search terms, choose **Music**,
**Audiobooks** or **All audio**, then select **Search**. All audio includes
listings whose content type is still unknown. Switching modes starts a fresh
search with the current terms. If a result is open, confirm the new search
or cancel to keep your selection.

Results appear as each indexer responds. Check the status next to each
indexer for failures or rate limits. Partial results remain usable when
other indexers fail or skip the search. **Cancel** stops unfinished requests and
keeps the results already received. **Previous** and **Next** browse these
results without sending new queries to indexers. Searching alone does not
add anything to the library.

Choose **Load more** to request another batch from indexers with more
listings. The dashboard keeps the current scope, filters and sort order.
While a batch is loading, you can still review earlier results. If a request
times out, **Load more** can retry that indexer's unfinished page.

Open a result to compare its offers. Listings with the same info hash share
one card. Each offer keeps its own seeder count. The highest count among
matching offers determines its position when sorting by seeders. The open
card stays selected as results arrive or the sort order changes, even if
it moves to a different page.

Select **Preview** on an offer to browse its albums, discs and tracks.
Expand an album to see formats and file sizes. Album and disc totals count
audio only. **Skipped files** lists artwork and unsupported files included
in the overall size.

Names and numbers come from file and folder names. **Possible match** means
the inferred metadata matches a track in the library. It does not confirm
that the recordings are identical. Each file stays separate, including
different formats of the same track.

For a magnet, select **Fetch metadata from peers** only if you are
comfortable sharing your server's IP address with peers. **Cancel** or Esc
ends the wait. If no peers respond within 45 seconds, retry or choose a
torrent file. Preview leaves the library and media cache unchanged.

Check the total size, audio track count and file list before choosing
**Confirm selection**. Close the preview or press Esc to leave without
importing. If the indexer could not classify the offer, choose **Music** or
**Audiobook** first.
If the metadata changed, select **Preview again** and check the new contents.
Select **Import to library** to save the confirmed metadata and scan all
supported tracks. Opening another preview before importing replaces the
previous selection. Closing the dialog after submitting an import leaves
the scan running.

The source list shows the confirmed content type. Tracks are catalogued
before playback requests audio. An imported source may have no available
peers.

If the scanner is busy, Peerphonic saves the metadata and retries the scan
automatically. Wait in the preview or follow **Sources → Recent imports**
after closing it. Pending scans resume after a restart. **Check status**
reconnects to an ongoing job after an interruption. If the connection drops
while submitting the import, select **Import to library** again in the same
preview. Peerphonic returns the original result without starting a second
import.

**In catalog** means that every supported audio file was registered. A scan
warning can mean that tags could not be read and the track still uses its
filename. Choose **Open source** in the preview or in **Recent imports**
to highlight the imported torrent, where you can pause it or pin the cache.

**Failed** shows the reason for the failure. After fixing the issue, use
**Retry scan** to recheck the saved metadata. If the file is missing or
changed, restore it or preview the offer again. **Retry metadata fetch**
asks before contacting peers again. Peers can see the server's IP address.

Use **Filters** to narrow the current results by content type, collection,
indexer, format, size, year, author, series, seeders or freeleech. Enter
multiple formats separated by commas to match any of them. **Apply filters**
shows the page containing the open result when it still matches, or the
first page otherwise. **Clear filters** also removes the saved defaults
for this search. The next search starts with the server defaults again.

**Sort by** and **Order** apply to all received results. Relevance is the
default, with more seeders breaking ties. Missing values sort last. The
content type and format are estimates from indexer listings.

## Add a torrent source

Open **Sources**, then upload a `.torrent` file or paste a magnet link. Importing
metadata does not download every file. Peerphonic adds audio entries to the
catalog and requests a track when playback, prefetch, or pinning needs it.

Removing a source removes its catalog entries. Choose data deletion only when
the cached media is no longer needed. Active streams are protected from removal.

## Search Soulseek

Soulseek requires a reachable and authenticated slskd instance. Search results
may be added as an individual track or reviewed and added as a remote album.
Adding catalog metadata does not start the audio transfer; playback fetches the
selected file. Completed files stay in the shared cache.

Client-side Soulseek search is a separate permission. Local catalog matches are
returned first, and temporary remote matches fill remaining result slots. A
provider outage does not make local search fail.

## Download and offline buttons in clients

Peerphonic implements OpenSubsonic download endpoints for songs and collections.
An offline request may prefetch remote data before the client receives it. Large
albums and rare peers can take time; review **Activity** when a client appears to
wait. Completed cached data is reused by later playback and range requests.

## Favorites, playlists, and play queues

Favorites, ratings, playback history, playlists, and play queues are stored per
user. Multiple OpenSubsonic clients signed in as the same user share this state.
