# Peerphonic player

The listener client uses React, TypeScript and Vite. This first slice supports
sign-in, album browsing, search, favorites, an in-memory queue, and playback
while browsing. It needs the matching Peerphonic backend. The administration
dashboard is independent.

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
a production build, then `npm run preview` to inspect it.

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

## Session and playback

Use HTTPS for deployment. Local development relies on a browser that supports
secure cookies on localhost and sends Fetch Metadata headers. The player
uses a host-only HTTP-only cookie, same-origin requests, and a separate
`/api/v1/player/session` endpoint. Session IDs expire after 12 hours.
Logging out, changing an account, or restarting the backend invalidates
the corresponding sessions. The dashboard still uses its own authentication.

Favorites are saved per account. Reloading the page clears the playback queue.
The browser plays original streams in formats supported by the device.
See the [design and release checks](../docs/web-player.md) for remaining work.
