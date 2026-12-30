# Peerphonic player

The listener client uses React, TypeScript and Vite. It supports sign-in, album
browsing, search, favorites, playlists, and a saved playback queue. It needs the
matching Peerphonic backend. The administration dashboard is independent.

## Local development

Start the [backend](../docs/installation/local.md) with a music directory.
From this directory, with Node.js 24 and npm installed, run

```sh
npm ci
npm run dev
```

Open the printed localhost URL and sign in with an existing Peerphonic account.
The development and preview servers proxy player requests to
`http://127.0.0.1:8080`. Set `PEERPHONIC_BACKEND` before starting either
server to use a different backend. Run `npm run build` for type checking and
a production build, then `npm run preview` to inspect it. Run `npm test` for
gesture thresholds, queue restoration, ordering, and retry tests.

## Docker Compose

Follow the [Docker setup](../docs/installation/docker.md) to set the music
directory and password, then run from the repository root

```sh
docker compose -f deploy/compose.yaml --profile player up --build -d
```

Open [the player](http://localhost:8082) on the Docker host. Set
`PEERPHONIC_PLAYER_PORT` to change the published port. For remote browsers,
terminate HTTPS in front of the player and forward all requests to its Nginx
service. Keep proxy buffering disabled for streaming. The default Compose
profile still starts only the backend and the administration dashboard.

## Kubernetes

Set `player.enabled: true` in the [Helm values](../docs/installation/kubernetes.md#listener-player)
to deploy the listener frontend independently of the dashboard. Docker and
Helm share the [Nginx configuration](../deploy/helm/peerphonic/files/player.conf).

## Session and playback

Use HTTPS for deployment. Local development relies on a browser that supports
secure cookies on localhost and sends Fetch Metadata headers. If the browser
rejects the session cookie on HTTP (including WebKit on localhost), serve
the player and its proxy through HTTPS. The player
uses a host-only HTTP-only cookie, same-origin requests, and a separate
`/api/v1/player/session` endpoint. Session IDs expire after 12 hours.
Logging out, changing an account, or restarting the backend invalidates
the corresponding sessions. The dashboard still uses its own authentication.

## Touch and keyboard controls

| Action | Touch | Alternative |
| --- | --- | --- |
| Open Now Playing | Swipe up on the mini-player title or artwork | Select the mini-player or **Сейчас играет** |
| Return to the previous list and scroll position | Pull down the handle above the cover | Activate the handle or press Escape |
| Change tracks | Swipe left for next or right for previous on the cover | Use the transport buttons |
| Expand the cover or show the queue | Tap the cover | Use the expand button or Escape to exit |
| Dismiss a track menu | Pull its heading down | Press Escape or the close button |

Vertical swipes on the cover scroll the page. With focus outside a control,
Space toggles playback and the arrow keys seek five seconds left or right.
Where supported, Media Session exposes playback controls to the operating
system. Availability varies by device and browser.

The contrast button saves the reduced-transparency preference on this browser.
System settings for reduced motion and transparency apply automatically.

## Playlists and queue

Open **Медиатека → Плейлисты** to create or play a playlist. Use a track’s
**…** menu to add it to a playlist, play it next, or append it to the queue.
Owners can rename or delete a playlist, reorder tracks and remove individual
entries. Other listeners’ public playlists are read-only.

In **Сейчас играет**, use **…** to move or remove upcoming tracks. The list
button next to shuffle saves the entire queue as a new playlist, including
played tracks. Editing that playlist leaves the active queue alone.

The backend stores the queue, current song and playback position per account
through OpenSubsonic. The player saves changes on track selection, queue
edits, pause, seek, and logout. It also checks for changes every 15 seconds
and attempts a final save when the page is hidden. An abrupt close or a
network failure can lose progress since the last successful save.

After login or reload, press Play to resume. Restoring the queue alone never
requests an audio stream. OpenSubsonic identifies the current track by ID.
For repeated tracks the browser keeps an optional per-account index hint.
Without a matching hint, playback resumes at the first matching entry.
Concurrent clients share the last queue saved on the server.

The browser plays original streams in formats supported by the device.
See the [design and release checks](../docs/web-player.md) for remaining work.
