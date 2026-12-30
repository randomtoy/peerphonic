import { useEffect, useEffectEvent } from "react";
import { media } from "./api";
import type { usePlayback } from "./usePlayback";

export function useMediaSession(player: ReturnType<typeof usePlayback>) {
  const { current, state, index, queue, duration } = player;
  const session = navigator.mediaSession;
  const previous = index > 0;
  const next = index + 1 < queue.length;
  const active = !!current;

  const dispatch = useEffectEvent((event: MediaSessionActionDetails) => {
    switch (event.action) {
      case "play":
        if (player.state === "paused" || player.state === "error")
          player.toggle();
        break;
      case "pause":
        if (player.state === "playing" || player.state === "loading")
          player.toggle();
        break;
      case "previoustrack":
        player.prev();
        break;
      case "nexttrack":
        player.next();
        break;
      case "seekto":
        if (event.seekTime !== undefined && player.duration) {
          player.seek(Math.max(0, Math.min(event.seekTime, player.duration)));
        }
        break;
    }
  });

  useEffect(() => {
    if (!session || !current || typeof MediaMetadata === "undefined") return;
    session.metadata = new MediaMetadata({
      title: current.title,
      album: current.album,
      artist: current.artist,
      artwork: current.coverArt
        ? [{ src: media("getCoverArt", current.coverArt) + "&size=420" }]
        : [],
    });
    return () => {
      session.metadata = null;
    };
  }, [session, current]);

  useEffect(() => {
    if (!session || !active) return;
    const actions: MediaSessionAction[] = ["play", "pause"];
    if (previous) actions.push("previoustrack");
    if (next) actions.push("nexttrack");
    if (duration) actions.push("seekto");
    const enabled: MediaSessionAction[] = [];
    for (const action of actions) {
      try {
        session.setActionHandler(action, (event) => dispatch(event));
        enabled.push(action);
      } catch {
        /* The browser may only implement some actions. */
      }
    }
    return () => {
      for (const action of enabled) session.setActionHandler(action, null);
    };
  }, [session, active, previous, next, duration]);

  useEffect(() => {
    if (!session || !active) return;
    session.playbackState = state === "playing" ? "playing" : "paused";
    return () => {
      session.playbackState = "none";
    };
  }, [session, active, state]);
}
