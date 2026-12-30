import { useEffect, useRef, useState } from "react";
import { media, type Track } from "./api";

type State = "paused" | "loading" | "playing" | "error";

export function usePlayback(onError: () => void) {
  const audio = useRef<HTMLAudioElement>(null);
  const [queue, setQueue] = useState<Track[]>([]);
  const [index, setIndex] = useState(0);
  const [state, setState] = useState<State>("paused");
  const [elapsed, setElapsed] = useState(0);
  const [duration, setDuration] = useState(0);
  const [volume, setVolume] = useState(1);
  const lastVolume = useRef(1);
  const generation = useRef(0);
  const current = queue[index];

  useEffect(() => {
    const el = audio.current!;
    return () => {
      generation.current++;
      el.pause();
      el.removeAttribute("src");
      el.load();
    };
  }, []);

  function start() {
    const el = audio.current!;
    const id = ++generation.current;
    setState("loading");
    void el.play().catch((err) => {
      if (id === generation.current && err.name !== "AbortError")
        setState("error");
    });
  }

  function select(tracks: Track[], i: number) {
    const track = tracks[i];
    if (!track) return;
    const el = audio.current!;
    setQueue(tracks);
    setIndex(i);
    setElapsed(0);
    setDuration(track.duration || 0);
    el.src = media("stream", track.id);
    start();
  }
  function toggle() {
    const el = audio.current!;
    if (!current) return;
    if (state === "error") return select(queue, index);
    if (el.paused) start();
    else {
      generation.current++;
      el.pause();
      setState("paused");
    }
  }
  function changeVolume(v: number) {
    if (v > 0) lastVolume.current = v;
    audio.current!.volume = v;
    setVolume(v);
  }
  function shuffle() {
    const tracks = [...queue];
    for (let i = tracks.length - 1; i > index + 1; i--) {
      const j = index + 1 + Math.floor(Math.random() * (i - index));
      [tracks[i], tracks[j]] = [tracks[j], tracks[i]];
    }
    setQueue(tracks);
  }
  const audioProps = {
    ref: audio,
    preload: "none",
    onPlaying: () => {
      if (!audio.current!.paused) setState("playing");
    },
    onWaiting: () => {
      if (!audio.current!.paused) setState("loading");
    },
    onPause: () => {
      if (audio.current!.paused && !audio.current!.error) setState("paused");
    },
    onTimeUpdate: () => setElapsed(audio.current!.currentTime),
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
        select(queue, index + 1);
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
    mute: () => changeVolume(volume > 0 ? 0 : lastVolume.current),
    seek: (v: number) => {
      audio.current!.currentTime = v;
      setElapsed(v);
    },
    next: () => select(queue, index + 1),
    prev: () => select(queue, index - 1),
  };
}
