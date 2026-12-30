import type { PlayQueue, Track } from "./api";

export type Queue = { tracks: Track[]; index: number; seconds: number };

export function restore(saved: PlayQueue, hint = -1): Queue | undefined {
  const tracks = saved.entry;
  if (!tracks.length) return;
  // OpenSubsonic identifies the current song by ID, even for repeated entries.
  const index =
    saved.current &&
    saved.changedBy === "peerphonic-player" &&
    tracks[hint]?.id === saved.current
      ? hint
      : tracks.findIndex((track) => track.id === saved.current);
  if (index < 0) return { tracks, index: 0, seconds: 0 };
  const seconds = (saved.position ?? 0) / 1000;
  return { tracks, index, seconds: Math.max(0, seconds) };
}

export function queueParams({ tracks, index, seconds }: Queue) {
  return {
    id: tracks.map((t) => t.id),
    current: tracks[index].id,
    position: String(Math.round(seconds * 1000)),
  };
}

// One write in flight. If the listener skips or seeks repeatedly, only send the
// most recent pending snapshot after the server finishes the previous one.
export function queueWriter(
  write: (snapshot: Queue) => Promise<void>,
  onError: (error: unknown) => void,
) {
  let pending: Queue | undefined;
  let running: Promise<void> | undefined;
  let saved: Queue | undefined;
  async function drain() {
    while (pending) {
      const next = pending;
      pending = undefined;
      if (
        saved?.tracks === next.tracks &&
        saved.index === next.index &&
        saved.seconds === next.seconds
      )
        continue;
      try {
        await write(next);
        saved = next;
      } catch (error) {
        saved = undefined;
        onError(error);
      }
    }
    running = undefined;
  }
  return (snapshot: Queue) => {
    pending = snapshot;
    if (!running) {
      // Defer until running has been assigned, even for a duplicate snapshot.
      running = Promise.resolve().then(drain);
    }
    return running;
  };
}
