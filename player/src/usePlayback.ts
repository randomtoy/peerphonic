import { useEffect, useRef, useState } from "react";
import { media, request, update, SessionExpired, type Track } from "./api";
import { queueParams, queueWriter, restore, type Queue } from "./queue";

type State = "paused" | "loading" | "playing" | "error";

export function usePlayback(
  username: string,
  exit: () => void,
  onError: () => void,
) {
  const audio = useRef<HTMLAudioElement>(null);
  const [queue, setQueue] = useState<Track[]>([]);
  const [index, setIndex] = useState(0);
  const [state, setState] = useState<State>("paused");
  const [elapsed, setElapsed] = useState(0);
  const [duration, setDuration] = useState(0);
  const [volume, setVolume] = useState(1);
  const [syncError, setSyncError] = useState("");
  const lastVolume = useRef(1);
  const generation = useRef(0);
  const latest = useRef<Queue | undefined>(undefined);
  const edited = useRef(false);
  const pendingSeek = useRef<number | undefined>(undefined);
  const seekTimer = useRef<number | undefined>(undefined);
  const current = queue[index];
  const hintKey = "peerphonic.queueIndex." + username;

  const [save] = useState(() =>
    queueWriter(
      async (snapshot) => {
        await update(username, "savePlayQueue", queueParams(snapshot), true);
        try {
          localStorage.setItem(hintKey, String(snapshot.index));
        } catch {
          /* Storage is optional. The queue lives on the server. */
        }
        setSyncError("");
      },
      (error) => {
        if (error instanceof SessionExpired) exit();
        else
          setSyncError("Не удалось сохранить очередь. Повторим автоматически.");
      },
    ),
  );

  function flush() {
    window.clearTimeout(seekTimer.current);
    const snapshot = latest.current;
    if (!snapshot || !edited.current) return;
    const el = audio.current!;
    const seconds = pendingSeek.current ?? (el.ended ? 0 : el.currentTime);
    return save({ ...snapshot, seconds });
  }

  function show(snapshot: Queue) {
    latest.current = snapshot;
    setQueue(snapshot.tracks);
    setIndex(snapshot.index);
    setElapsed(snapshot.seconds);
    setDuration(snapshot.tracks[snapshot.index].duration || 0);
  }

  useEffect(() => {
    const el = audio.current!;
    const controller = new AbortController();
    void request("getPlayQueue", {}, controller.signal)
      .then(({ playQueue }) => {
        if (controller.signal.aborted || latest.current || !playQueue) return;
        let hint = -1;
        try {
          hint = Number(localStorage.getItem(hintKey) ?? -1);
        } catch {
          /* Optional hint. */
        }
        const snapshot = restore(playQueue, hint);
        if (!snapshot) return;
        show(snapshot);
        pendingSeek.current = snapshot.seconds;
        // No stream request until the listener explicitly resumes.
      })
      .catch((error) => {
        if (controller.signal.aborted) return;
        if (error instanceof SessionExpired) exit();
        else
          setSyncError("Не удалось восстановить очередь. Обновите страницу.");
      });
    const timer = window.setInterval(flush, 15000);
    const hidden = () => {
      if (document.hidden) void flush();
    };
    document.addEventListener("visibilitychange", hidden);
    window.addEventListener("pagehide", flush);
    return () => {
      controller.abort();
      document.removeEventListener("visibilitychange", hidden);
      window.removeEventListener("pagehide", flush);
      window.clearInterval(timer);
      window.clearTimeout(seekTimer.current);
      generation.current++;
      el.pause();
      el.removeAttribute("src");
      el.load();
    };
  }, []);

  function start() {
    const el = audio.current!;
    const id = ++generation.current;
    edited.current = true;
    setState("loading");
    void el.play().catch((err) => {
      if (id === generation.current && err.name !== "AbortError")
        setState("error");
    });
  }

  function select(tracks: Track[], i: number) {
    const track = tracks[i];
    if (!track) return;
    show({ tracks, index: i, seconds: 0 });
    pendingSeek.current = undefined;
    audio.current!.src = media("stream", track.id);
    start();
    void save(latest.current!);
  }
  function toggle() {
    const el = audio.current!;
    if (!current) return;
    if (!el.hasAttribute("src") || state === "error") {
      pendingSeek.current = pendingSeek.current ?? el.currentTime;
      el.src = media("stream", current.id);
      start();
    } else if (el.paused) start();
    else {
      generation.current++;
      el.pause();
      setState("paused");
      void flush();
    }
  }
  function changeVolume(v: number) {
    if (v > 0) lastVolume.current = v;
    audio.current!.muted = v === 0;
    audio.current!.volume = v;
    setVolume(v);
  }
  function edit(tracks: Track[]) {
    if (!latest.current) {
      show({ tracks, index: 0, seconds: 0 });
      pendingSeek.current = 0;
    } else {
      latest.current = { ...latest.current, tracks };
      setQueue(tracks);
    }
    edited.current = true;
    void flush();
  }
  function enqueue(track: Track, next: boolean) {
    const tracks = [...queue];
    tracks.splice(next ? index + 1 : tracks.length, 0, track);
    edit(tracks);
  }
  function move(from: number, to: number | null) {
    if (
      from <= index ||
      from >= queue.length ||
      (to !== null && (to <= index || to >= queue.length))
    )
      return;
    const tracks = [...queue];
    const [track] = tracks.splice(from, 1);
    if (to !== null) tracks.splice(to, 0, track);
    edit(tracks);
  }
  function shuffle() {
    const tracks = [...queue];
    for (let i = tracks.length - 1; i > index + 1; i--) {
      const j = index + 1 + Math.floor(Math.random() * (i - index));
      [tracks[i], tracks[j]] = [tracks[j], tracks[i]];
    }
    edit(tracks);
  }
  const audioProps = {
    ref: audio,
    preload: "none",
    onLoadedMetadata: () => {
      const el = audio.current!;
      if (pendingSeek.current === undefined) return;
      const position =
        pendingSeek.current < el.duration ? pendingSeek.current : 0;
      pendingSeek.current = undefined;
      el.currentTime = position;
      setElapsed(position);
    },
    onPlaying: () => {
      if (!audio.current!.paused) setState("playing");
    },
    onWaiting: () => {
      if (!audio.current!.paused) setState("loading");
    },
    onPause: () => {
      const el = audio.current!;
      if (el.paused && !el.error) {
        setState("paused");
        if (!el.ended) void flush();
      }
    },
    onTimeUpdate: () => {
      if (pendingSeek.current === undefined)
        setElapsed(audio.current!.currentTime);
    },
    onDurationChange: () => {
      const seconds = audio.current!.duration;
      if (Number.isFinite(seconds)) setDuration(seconds);
    },
    onError: () => {
      if (audio.current!.error) {
        setState("error");
        onError();
      }
    },
    onEnded: () => {
      if (audio.current!.ended) {
        setState("paused");
        if (index + 1 < queue.length) select(queue, index + 1);
        else void flush();
      }
    },
  };
  return {
    audioProps,
    queue,
    index,
    current,
    state,
    select,
    toggle,
    elapsed,
    duration,
    shuffle,
    volume,
    changeVolume,
    enqueue,
    move,
    syncError,
    beforeLogout: async () => {
      audio.current!.pause();
      await flush();
    },
    mute: () => changeVolume(volume > 0 ? 0 : lastVolume.current),
    seek: (v: number) => {
      const el = audio.current!;
      edited.current = true;
      if (el.readyState === 0) pendingSeek.current = v;
      else el.currentTime = v;
      setElapsed(v);
      window.clearTimeout(seekTimer.current);
      seekTimer.current = window.setTimeout(flush, 350);
    },
    next: () => select(queue, index + 1),
    prev: () => select(queue, index - 1),
  };
}
