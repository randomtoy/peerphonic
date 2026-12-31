# OpenSubsonic compatibility

OpenSubsonic is an external compatibility adapter. Peerphonic-specific
administration endpoints use `/api/v1/*`; music clients use `/rest/*`.

## Authentication

Peerphonic supports plain password, hex-encoded password, and token/salt
authentication. XML and JSON response formats are available. Use HTTPS whenever
the server is reachable over an untrusted network.

## Implemented endpoints

```text
/rest/ping[.view]
/rest/getLicense[.view]
/rest/getMusicFolders[.view]
/rest/getIndexes[.view]
/rest/getMusicDirectory[.view]
/rest/getGenres[.view]
/rest/getArtists[.view]
/rest/getArtist[.view]
/rest/getAlbumList[.view]
/rest/getAlbumList2[.view]
/rest/getAlbum[.view]
/rest/getSongsByGenre[.view]
/rest/getRandomSongs[.view]
/rest/getSong[.view]
/rest/getCoverArt[.view]
/rest/search2[.view]
/rest/search3[.view]
/rest/getPlaylists[.view]
/rest/getPlaylist[.view]
/rest/createPlaylist[.view]
/rest/updatePlaylist[.view]
/rest/deletePlaylist[.view]
/rest/star[.view]
/rest/unstar[.view]
/rest/setRating[.view]
/rest/scrobble[.view]
/rest/getStarred[.view]
/rest/getStarred2[.view]
/rest/getPlayQueue[.view]
/rest/savePlayQueue[.view]
/rest/getOpenSubsonicExtensions[.view]
/rest/getScanStatus[.view]
/rest/startScan[.view]
/rest/stream[.view]
/rest/download[.view]
```

This is not a promise of complete Subsonic compatibility. Clients can rely on
extensions or response quirks outside this list.

## Streaming and range requests

The stream endpoint resolves local, cached, torrent, or Soulseek media through
the same application service. It supports HTTP range requests after a source can
provide the requested bytes. Remote sources may need a prebuffer and can fail
when their peers disappear.

Reverse proxies should disable response buffering for `/rest/stream` and
`/rest/download` and allow long-lived upstream responses. The bundled web nginx
and Helm configuration already do this.

## Transcoding

When FFmpeg is available, a request with `format=mp3` is transcoded while
streaming. A completely read result is cached and reused with normal range and
content-length behavior. Set `ffmpeg_path` to an empty value to disable
transcoding and return original formats.

## Search behavior

`search2` and `search3` share the same selection rules and retain their own
response formats. Both require `query`. An empty value browses the catalog.
An unknown `musicFolderId` returns empty lists.

Artists, albums and songs have independent offsets and counts. Offsets default
to 0 and counts to 20, capped at 500 per group. A zero count skips that group.
Artists and albums always come from the catalog. Catalog songs appear first.

When slskd is configured and the user has `soulseek.client-search`, a trimmed
query of 3–200 Unicode characters can fill unused song slots from Soulseek.
For example, 12 catalog songs with `songCount=20` leave room for up to eight
external matches. A full page, `songCount=0` or an empty query skips external
search. An external failure leaves the catalog response intact.

Peerphonic skips external songs with missing IDs or approval requirements.
It suppresses repeated artist, album and title combinations within the page,
ignoring case and surrounding whitespace.

**Paging is limited to the catalog.** The `songOffset` parameter skips catalog
songs only. Temporary matches can repeat across pages.

`getSong` accepts a temporary ID without adding the song. The first `stream`
or `download` saves the selected track and available alternatives, then opens
the media through normal buffered playback. The original ID remains usable
through a catalog alias when the logical ID changes. If an unsaved result
expires, repeat the search to obtain a current match.

## Smoke test

Run the basic discovery flow against a live server:

```bash
PEERPHONIC_URL=http://localhost:8080 \
PEERPHONIC_USERNAME=admin \
PEERPHONIC_PASSWORD=password \
backend/scripts/opensubsonic-smoke.sh
```

Set `PEERPHONIC_TRACK_ID` to include a byte-range streaming check.
