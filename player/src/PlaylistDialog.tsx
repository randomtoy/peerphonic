import { useSwipe } from "./useSwipe";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import {
  ArrowDown,
  ArrowUp,
  ListEnd,
  ListMusic,
  ListPlus,
  ListStart,
  MinusCircle,
  Plus,
  Trash2,
  X,
} from "lucide-react";
import {
  request,
  update,
  SessionExpired,
  type Playlist,
  type Track,
} from "./api";

export type Action =
  | {
      kind: "track";
      track: Track;
      queueIndex?: number;
      remove?: { playlist: Playlist; index: number };
    }
  | { kind: "create"; tracks: Track[] }
  | { kind: "rename" | "delete"; playlist: Playlist };

const plural = new Intl.PluralRules("ru");
export function countLabel(count: number) {
  const form = plural.select(count);
  return (
    count +
    " " +
    (form === "one" ? "трек" : form === "few" ? "трека" : "треков")
  );
}

type Props = {
  action: Action;
  username: string;
  index: number;
  length: number;
  enqueue: (track: Track, next: boolean) => void;
  move: (from: number, to: number | null) => void;
  close: () => void;
  done: (message: string, changed?: string, open?: Playlist | null) => void;
  exit: () => void;
};

export function PlaylistDialog({
  action,
  username,
  index,
  length,
  enqueue,
  move,
  close,
  done,
  exit,
}: Props) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [mode, setMode] = useState<Action["kind"] | "pick">(action.kind);
  const [name, setName] = useState(
    action.kind === "rename" ? action.playlist.name : "",
  );
  const [lists, setLists] = useState<Playlist[]>();
  const [busy, setBusy] = useState(false);
  const pull = useSwipe("y", undefined, busy ? undefined : close);
  const [error, setError] = useState("");
  const track = action.kind === "track" ? action.track : undefined;
  const at = action.kind === "track" ? action.queueIndex : undefined;
  const remove = action.kind === "track" ? action.remove : undefined;
  const playlist = "playlist" in action ? action.playlist : undefined;
  const tracks =
    action.kind === "create" ? action.tracks : track ? [track] : [];
  useLayoutEffect(() => {
    const el = dialog.current!;
    el.showModal();
    return () => el.close();
  }, []);
  useEffect(() => {
    if (mode !== "pick") return;
    const controller = new AbortController();
    request("getPlaylists", {}, controller.signal)
      .then((data) => {
        setLists(
          data.playlists?.playlist.filter((p) => p.owner === username) ?? [],
        );
      })
      .catch((err) => {
        if (controller.signal.aborted) return;
        if (err instanceof SessionExpired) exit();
        else setError("Не удалось загрузить плейлисты.");
      });
    return () => controller.abort();
  }, [mode]);
  async function run(task: () => Promise<void>) {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      await task();
    } catch (err) {
      if (err instanceof SessionExpired) exit();
      else setError("Не удалось изменить плейлист. Повторите попытку.");
    } finally {
      setBusy(false);
    }
  }
  async function reorder(direction: number) {
    if (!remove?.playlist.entry) return;
    const ids = remove.playlist.entry.map((t) => t.id);
    const from = remove.index;
    const to = from + direction;
    [ids[from], ids[to]] = [ids[to], ids[from]];
    await update(username, "createPlaylist", {
      playlistId: remove.playlist.id,
      songId: ids,
    });
    done("Порядок треков изменён", remove.playlist.id);
  }
  async function submit() {
    const title = name.trim();
    if (mode === "delete" && playlist) {
      await update(username, "deletePlaylist", { id: playlist.id });
      done("Плейлист удалён", playlist.id, null);
    } else if (mode === "rename" && playlist && title) {
      await update(username, "updatePlaylist", {
        playlistId: playlist.id,
        name: title,
      });
      done("Название изменено", playlist.id, { ...playlist, name: title });
    } else if (mode === "create" && title) {
      const result = await update(username, "createPlaylist", {
        name: title,
        songId: tracks.map((t) => t.id),
      });
      done(
        "Создан плейлист «" + title + "»",
        result.playlist?.id,
        tracks.length ? undefined : result.playlist,
      );
    }
  }
  const title =
    mode === "track"
      ? track?.title
      : mode === "pick"
        ? "Добавить в плейлист"
        : mode === "delete"
          ? "Удалить плейлист?"
          : mode === "rename"
            ? "Переименовать"
            : "Новый плейлист";
  return (
    <dialog
      className="sheet glass"
      ref={dialog}
      aria-labelledby="sheet-title"
      onCancel={(e) => {
        e.preventDefault();
        if (!busy) close();
      }}
      onClick={(e) => {
        if (e.target === e.currentTarget && !busy) close();
      }}
    >
      <div className="sheet-body">
        <div className="sectiontop" {...pull}>
          <h2 id="sheet-title">{title}</h2>
          <button aria-label="Закрыть" disabled={busy} onClick={close}>
            <X />
          </button>
        </div>
        {mode === "track" && track ? (
          <>
            <p>{track.artist}</p>
            <button disabled={busy} onClick={() => setMode("pick")}>
              <ListPlus />
              Добавить в плейлист
            </button>
            {at === undefined || at <= index ? (
              <>
                {length > 0 && (
                  <button
                    disabled={busy}
                    onClick={() => {
                      enqueue(track, true);
                      done("Трек будет следующим");
                    }}
                  >
                    <ListStart />
                    Слушать следующим
                  </button>
                )}
                <button
                  disabled={busy}
                  onClick={() => {
                    enqueue(track, false);
                    done("Трек добавлен в очередь");
                  }}
                >
                  <ListEnd />В конец очереди
                </button>
              </>
            ) : (
              <>
                {at > index + 1 && (
                  <button
                    onClick={() => {
                      move(at, at - 1);
                      close();
                    }}
                  >
                    <ArrowUp />
                    Выше в очереди
                  </button>
                )}
                {at < length - 1 && (
                  <button
                    onClick={() => {
                      move(at, at + 1);
                      close();
                    }}
                  >
                    <ArrowDown />
                    Ниже в очереди
                  </button>
                )}
                <button
                  onClick={() => {
                    move(at, null);
                    done("Трек убран из очереди");
                  }}
                >
                  <MinusCircle />
                  Убрать из очереди
                </button>
              </>
            )}
            {remove && remove.index > 0 && (
              <button disabled={busy} onClick={() => run(() => reorder(-1))}>
                <ArrowUp />
                Выше в плейлисте
              </button>
            )}
            {remove && remove.index + 1 < remove.playlist.songCount && (
              <button disabled={busy} onClick={() => run(() => reorder(1))}>
                <ArrowDown />
                Ниже в плейлисте
              </button>
            )}
            {remove && (
              <button
                disabled={busy}
                className="danger"
                onClick={() =>
                  run(async () => {
                    await update(username, "updatePlaylist", {
                      playlistId: remove.playlist.id,
                      songIndexToRemove: String(remove.index),
                    });
                    done("Трек убран из плейлиста", remove.playlist.id);
                  })
                }
              >
                <MinusCircle />
                Убрать из плейлиста
              </button>
            )}
          </>
        ) : mode === "pick" && track ? (
          <>
            <button
              className="accent"
              disabled={busy}
              onClick={() => {
                setError("");
                setMode("create");
              }}
            >
              <Plus />
              Новый плейлист
            </button>
            {!lists && !error && <p role="status">Загрузка…</p>}
            {lists?.map((p) => (
              <button
                key={p.id}
                disabled={busy}
                onClick={() =>
                  run(async () => {
                    await update(username, "updatePlaylist", {
                      playlistId: p.id,
                      songIdToAdd: track.id,
                    });
                    done("Добавлено в «" + p.name + "»", p.id);
                  })
                }
              >
                <ListMusic />
                <span>{p.name}</span>
                <small>{countLabel(p.songCount)}</small>
              </button>
            ))}
          </>
        ) : (
          <form
            onSubmit={(e) => {
              e.preventDefault();
              void run(submit);
            }}
          >
            {mode === "delete" ? (
              <p>
                Плейлист «{playlist?.name}» будет удалён. Треки останутся в
                медиатеке.
              </p>
            ) : (
              <>
                {tracks.length > 0 && (
                  <p>
                    {tracks.length === 1
                      ? tracks[0].title
                      : countLabel(tracks.length)}
                  </p>
                )}
                <input
                  aria-label="Название плейлиста"
                  placeholder="Название плейлиста"
                  autoFocus
                  required
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                />
              </>
            )}
            <button
              className={mode === "delete" ? "danger" : "confirm"}
              disabled={busy || (mode !== "delete" && !name.trim())}
            >
              {mode === "delete" ? (
                <>
                  <Trash2 />
                  Удалить
                </>
              ) : mode === "rename" ? (
                "Сохранить"
              ) : (
                "Создать"
              )}
            </button>
          </form>
        )}
        {error && <p role="alert">{error}</p>}
      </div>
    </dialog>
  );
}
