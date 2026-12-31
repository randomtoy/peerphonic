# Peerphonic web player

**Status — First implementation in progress.** The [listener app](../player/README.md)
supports browser sessions, albums, search, favorites, playlists, queue
editing, and playback resume. This document describes the full first-release target.
The [web dashboard](../web/README.md) remains the administration UI.

The player is an optional browser client for the same catalog that third-party
OpenSubsonic clients use. A listener chooses a track once. The backend resolves
its source, and playback continues while the listener browses the library.

## First release

Start with **Now Playing** as the main listening view. Keep **Library** one
tap away and make search accessible from either view. Both views share one
queue, one current track, and one playback position.

| View | Listener experience |
| --- | --- |
| Now Playing | Large square artwork, title, artist, album, favorite button, and upcoming tracks in playback order. Expand the artwork to hide the queue and restore it without restarting playback. |
| Library | Browse artists, albums, tracks, genres, favorites, and playlists. Show recently added albums and offer to resume a saved queue when available. |
| Search | Find artists, albums, and tracks. Keep the search field and transport in place as results narrow. Provide a clear empty state and a way back. |
| Player controls | Previous, play or pause, next, seek, elapsed time, duration, volume, mute, shuffle, repeat, and queue access. Keep controls available across views. |

On wide screens, place artwork on the left, the queue on the right, and
playback controls in a floating bar below. At viewport widths of 700 CSS
pixels or less, stack navigation, artwork, track details, controls, and queue.
Keep the main controls within thumb reach. Use a compact player when browsing
on a phone. Preserve the selected track and scroll position when returning.

Save favorites, playlists, and the queue per account. Support adding a track
next or at the end of the queue. Offer keyboard-accessible queue actions even
if drag and drop is added later.

On phones, the mini-player keeps artwork, title, artist, playback progress,
play/pause and next visible while browsing. The expanded player keeps its
transport above the scrolling queue. [Touch and keyboard controls](../player/README.md#touch-and-keyboard-controls)
provide alternatives to every swipe. Only the cover accepts horizontal
track changes. A short or diagonal drag should leave the track unchanged.

### Playback feedback

| Event | Response |
| --- | --- |
| Play requested | Acknowledge the tap immediately. Show “Preparing track…” if the stream takes time to open. |
| Media starts | Switch to playing when the audio element reports playback. Drive elapsed time from the media clock. |
| Buffer runs out | Retain the playhead, indicate buffering, and keep pause and skip available. Show buffered ranges only when known. |
| Source unavailable | Keep the queue intact. Offer retry and skip without exposing provider credentials, paths, or peer identities. |
| Track changes during preparation | Cancel the previous request where possible. Ignore late events from the previous track. |

## Visual design

Use **Adaptive Glass** by default. Derive a soft background from the current
artwork, darken the area behind text, and keep the original cover sharp.
Use a graphite fallback (`#0A0C0D`) when artwork is missing. Reserve lime
(`#D4FF78` in the prototype) for the brand, favorites, and selected items.
Use system sans-serif typography and tabular digits for time.

Apply the Liquid Glass treatment to the navigation capsule, transport bar,
and floating buttons. Keep track rows directly on the background. Use a
subtle inner highlight and shadow to separate controls from artwork. Prepare
a small blurred background once per cover and crossfade it on track changes.
On narrow screens, use tinted surfaces to avoid repeatedly blurring the
entire backdrop.

Maintain visible keyboard focus, accessible names for icon buttons, and
touch targets of at least 44 × 44 CSS pixels. Escape closes search or exits
the expanded view. Restore focus to the originating control. Honor reduced
transparency where supported and provide a manual high-opacity option.

### Motion

Use shared timing values across views. Start feedback on input and allow the
next action to interrupt a transition. Audio never waits for an animation.

| Token | Duration | Use |
| --- | ---: | --- |
| `tap` | 140 ms | Press and release, color changes, seek thumb feedback |
| `move` | 260 ms | Navigation indicator, queue movement, cover transition, expanded view |
| `fade` | 360 ms | Crossfade between artwork backgrounds |

Use `cubic-bezier(.22,.68,.24,1)` for ordinary transitions. For the active
navigation indicator and button feedback, use a damped spring with damping
ratio 0.78 and normalized angular frequency 8 over the transition. The
prototype samples the curve at 31 points for CSS `linear()` and falls back
to `cubic-bezier(.23,1.16,.42,1)`. Keep time labels steady as seconds change.

Animate transforms and opacity. Reuse track rows across play, pause, volume,
and favorite changes. When shuffling, move existing rows from their previous
positions. Clean up outgoing artwork after interruptions. With
`prefers-reduced-motion: reduce`, update state immediately and keep the
same visible feedback through icons, labels, and selection.

## Implementation boundaries

Build a separate `player/` application using React, TypeScript, and Vite.
Keep one long-lived `HTMLAudioElement` above the routes. Use the Media
Session API where available. Keep transport state separate from catalog
queries and cache invalidation.

| Capability | Backend contract |
| --- | --- |
| Catalog and artwork | OpenSubsonic `getArtists`, `getArtist`, `getAlbumList2`, `getAlbum`, `getSong`, `getCoverArt` |
| Search and playback | `search3` and `stream` using the returned catalog or temporary song ID |
| Favorites and playlists | `star`, `unstar`, `getStarred2`, and playlist endpoints |
| Resume | `savePlayQueue` and `getPlayQueue` with ordered IDs, current track, and position in milliseconds |

Use [OpenSubsonic](opensubsonic.md) under `/rest/*` for music operations.
Keep Peerphonic-specific browser session handling under `/api/v1/*`. Implement
same-origin session authentication for API, artwork, and audio requests,
including range requests. Use secure, HTTP-only, same-site cookies, protect
state changes against CSRF, and revoke sessions on logout. Keep reusable
credentials out of browser storage, media URLs, and logs. Preserve existing
authentication for external clients.

Search follows the same [catalog-first rules](opensubsonic.md#search-behavior)
as other clients. Pass the song ID through unchanged. If an unsaved temporary
match has expired, the listener can search again.

The [backend](architecture.md) owns source selection, access control, cache
policy, and transcoding. Use the same playback flow for local and remote
tracks. The browser needs no direct access to providers or storage.

### Component choices

The prototype uses CSS and the Web Animations API without adding runtime
dependencies. Keep that approach for simple feedback. The versions below
identify the packages reviewed for the prototype, not application dependencies.

| Project | Package reviewed | Decision |
| --- | --- | --- |
| Motion | `motion@15.0.4` | Evaluate for transitions between shared layouts in React. |
| NumberFlow | `number-flow@0.6.2`, `@number-flow/react@0.6.2` | Keep playback time steady. Revisit for statistics. |
| React Bits | Documentation only | Skip decorative backgrounds that compete with cover art. |
| Liquid Glass React | `liquid-glass-react@1.1.1` | Retain CSS glass surfaces that work without displacement filters. |
| dnd kit | `@dnd-kit/react@0.5.4` | Evaluate when adding manual queue sorting. |
| Animate UI | `@animate-ui/react@2.5.2` | Consider individual menus or dialogs if needed. |
| Magic UI | Documentation only | Keep idle screens free of looping effects. |
| affectUI | Documentation only | No component required for the listening flow. |
| Bézier Easing | `bezier-easing@3.2.0` | Use the browser's built-in easing functions. |

The prototype review covered the public security pages of nine projects and
two candidate npm dependency sets. Neither audit reported known vulnerabilities.
All 21 distinct package archives matched their lockfile integrity values.
These checks cover the reviewed versions only. Recheck the actual application
lockfile and any copied component source before adoption.

## Deployment

Package the static build and an Nginx reverse proxy in a separate, optional
`peerphonic-player` image. The player needs no database, persistent volume,
or music directory mount.

| Environment | Configuration |
| --- | --- |
| Docker Compose | Enable the [optional service](../player/README.md#docker-compose) with `--profile player` on host port 8082 by default. Keep backend port 8080 and dashboard port 8081. |
| Kubernetes | [Enable the listener player](installation/kubernetes.md#listener-player) with `player.enabled`. It has its own Deployment, Service, proxy ConfigMap, and optional Ingress. |

Serve the player and its API calls from one origin, for example
`music.example.com`. Proxy music and session routes to the backend. Forward
range requests, disable response buffering for streams, and allow long reads.
Keep administrative routes on a separately controlled host. The player must
work with the dashboard disabled. Disabling both web applications must leave
third-party clients operational.

## Prototype measurements

On 30 December 2026, a Playwright run in Chrome 159 compared 24 taps per
version at 390 × 844 CSS pixels, device scale factor 2, and 4× CPU slowdown.
Click durations came from Event Timing and frame intervals from
`requestAnimationFrame`. These are observations from one emulated run.

| Measurement | Original | Optimized |
| --- | ---: | ---: |
| Median click duration | 56 ms | 40 ms |
| Longest click duration | 168 ms | 128 ms |
| 95th percentile frame interval | 16.8 ms | 16.7 ms |
| Intervals over 33.5 ms | 4 of 781 | 1 of 801 |
| Longest main-thread task over 50 ms | 52 ms | 64 ms |

In a separate comparison at 864 CSS pixels wide, narrowing search results
moved the original transport bar by 324 pixels. The optimized bar stayed in
place. The runs also covered a 1440 × 900 desktop viewport, a 320-pixel
layout, and reduced motion. These measurements predate integration with the backend. Test real audio on physical devices before release.

## First-release checks

- Start a real local track, navigate between views, search, and edit favorites
  without restarting playback. Restore the saved queue and position after login.
- Exercise preparation, buffering, retry, skip, and rapid track changes with
  a delayed source. Verify that an earlier request cannot take over playback.
- Test keyboard navigation, touch, reduced motion, reduced transparency,
  missing artwork, very light covers, long titles, and empty search results.
- Repeat the motion comparison on iOS Safari and Android Chrome. Inspect
  input latency, long tasks, idle activity, and interrupted transitions.
- Verify authenticated artwork, streaming, seeking, logout, and account
  isolation. Test Compose and Helm both with and without the player.

Defer personalized mixes, listening history views, synchronized lyrics,
additional themes, and PWA installation until the core listening flow works.
Use the saved queue for resume and `getAlbumList2` with `type=newest` for
recent additions. The current `recent` and `frequent` album lists return
empty results and cannot yet populate listening history.
