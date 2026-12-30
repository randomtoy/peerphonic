import {
  useLayoutEffect,
  useMemo,
  type CSSProperties,
  useEffect,
  useRef,
  useState,
  type FormEvent,
} from "react";
import { createRoot } from "react-dom/client";
import {
  AudioLines,
  ChevronLeft,
  Contrast,
  Disc3,
  Heart,
  Library,
  LogOut,
  Ellipsis,
  ListMusic,
  ListPlus,
  Plus,
  Pencil,
  Trash2,
  Maximize2,
  Minimize2,
  Pause,
  Play,
  Search,
  Shuffle,
  SkipBack,
  SkipForward,
  Volume2,
  VolumeX,
  X,
} from "lucide-react";
import {
  media,
  request,
  session,
  SessionExpired,
  type Album,
  type Playlist,
  update,
  type Track,
} from "./api";
import { Backdrop } from "./Backdrop";
import { useSwipe } from "./useSwipe";
import { useQueueMotion } from "./useQueueMotion";
import { useMediaSession } from "./useMediaSession";
import { usePlayback } from "./usePlayback";
import { PlaylistDialog, countLabel, type Action } from "./PlaylistDialog";
import "./style.css";

const brand = (
  <div className="word">
    <AudioLines />
    Peerphonic
  </div>
);
const time = (v = 0) =>
  Math.floor(v / 60) + ":" + String(Math.floor(v % 60)).padStart(2, "0");

function Cover({ id, size = 144 }: { id?: string; size?: number }) {
  const [failed, setFailed] = useState<string>();
  return id && failed !== id ? (
    <img
      src={media("getCoverArt", id) + "&size=" + size}
      draggable={false}
      alt=""
      loading="lazy"
      onError={() => setFailed(id)}
    />
  ) : (
    <span className="placeholder">
      <Disc3 />
    </span>
  );
}

function App() {
  const [user, setUser] = useState<string | null>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  useEffect(() => {
    session("GET")
      .then(setUser)
      .catch(() => {
        setUser(null);
        setError("Сервер недоступен. Проверьте подключение.");
      });
  }, []);
  async function login(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      await session("POST", new FormData(e.currentTarget));
      const name = await session("GET");
      if (!name)
        throw new Error(
          "Откройте плеер по HTTPS и разрешите cookie для этого сайта.",
        );
      setUser(name);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Ошибка входа");
    } finally {
      setBusy(false);
    }
  }
  if (user) return <Player username={user} exit={() => setUser(null)} />;
  return (
    <main className="login">
      <section>
        {brand}
        {user === undefined ? (
          <p role="status">Подключение…</p>
        ) : (
          <form onSubmit={login}>
            <h1>Войти в медиатеку</h1>
            <label>
              Пользователь
              <input
                name="username"
                autoComplete="username"
                required
                autoCapitalize="none"
              />
            </label>
            <label>
              Пароль
              <input
                name="password"
                type="password"
                autoComplete="current-password"
                required
              />
            </label>
            {error && <p role="alert">{error}</p>}
            <button disabled={busy}>{busy ? "Вход…" : "Войти"}</button>
          </form>
        )}
      </section>
    </main>
  );
}

type View =
  "library" | "now" | "find" | "favorites" | "album" | "playlists" | "playlist";

function Player({ username, exit }: { username: string; exit: () => void }) {
  const [view, setView] = useState<View>("library");
  const [query, setQuery] = useState("");
  const [albums, setAlbums] = useState<Album[]>([]);
  const [songs, setSongs] = useState<Track[]>([]);
  const [album, setAlbum] = useState<Album>();
  const [lists, setLists] = useState<Playlist[]>([]);
  const [playlist, setPlaylist] = useState<Playlist>();
  const [action, setAction] = useState<Action>();
  const [toast, setToast] = useState("");
  const [loading, setLoading] = useState(true);
  const [page, setPage] = useState(0);
  const [retry, setRetry] = useState(0);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [dense, setDense] = useState(() => {
    try {
      return localStorage.getItem("peerphonic.dense") === "1";
    } catch {
      return false;
    }
  });
  function toggleTransparency() {
    setDense(!dense);
    try {
      localStorage.setItem("peerphonic.dense", dense ? "0" : "1");
    } catch {
      /* The preference still applies to this page. */
    }
  }
  const [solo, setSolo] = useState(false);
  const [saving, setSaving] = useState(false);
  const [liked, setLiked] = useState(new Map<string, boolean>());
  const searchButton = useRef<HTMLButtonElement>(null);
  const previous = useRef<View>("library");
  const player = usePlayback(username, exit, () => {
    session("GET")
      .then((u) => {
        if (!u) exit();
      })
      .catch(() => {});
  });
  useMediaSession(player);
  const { current, state, queue, index } = player;
  const progress = player.duration
    ? Math.min(player.elapsed / player.duration, 1)
    : 0;
  const art = useRef<HTMLButtonElement>(null);
  const oldArt = useRef<DOMRect | undefined>(undefined);
  function expand(value: boolean) {
    oldArt.current = art.current?.getBoundingClientRect();
    setSolo(value);
  }
  useLayoutEffect(() => {
    const target = art.current;
    const from = oldArt.current;
    oldArt.current = undefined;
    if (
      !target ||
      !from ||
      matchMedia("(prefers-reduced-motion: reduce)").matches
    )
      return;
    target.getAnimations().forEach((a) => a.cancel());
    const rect = target.getBoundingClientRect();
    if (!rect.width) return;
    const dx = from.x - rect.x + (from.width - rect.width) / 2;
    const dy = from.y - rect.y + (from.height - rect.height) / 2;
    const style = getComputedStyle(target);
    target.animate(
      [
        {
          transform:
            "translate(" +
            dx +
            "px," +
            dy +
            "px) scale(" +
            from.width / rect.width +
            ")",
        },
        { transform: "none" },
      ],
      {
        duration: parseFloat(style.getPropertyValue("--move")),
        easing: style.getPropertyValue("--spring").trim(),
      },
    );
  }, [solo]);
  const now = view === "now" && !!current;
  const cover = current ? current.coverArt : album?.coverArt;
  const browse = useRef<{ view: View; scroll: number }>({
    view: "library",
    scroll: 0,
  });
  const restoreScroll = useRef<number | null>(null);
  const queueList = useQueueMotion(queue, index, now && !solo);
  const coverSwipe = useSwipe(
    "x",
    index + 1 < queue.length ? player.next : undefined,
    index > 0 ? player.prev : undefined,
  );
  const miniSwipe = useSwipe("y", () => navigate("now"));
  const collapseSwipe = useSwipe("y", undefined, () =>
    navigate(browse.current.view, true),
  );
  const openButton = useRef<HTMLButtonElement>(null);
  useLayoutEffect(() => {
    if (view === "now" || restoreScroll.current === null) return;
    if (loading) return;
    window.scrollTo(0, restoreScroll.current);
    restoreScroll.current = null;
    openButton.current?.focus({ preventScroll: true });
  }, [loading, view]);
  const active = !!current && (liked.get(current.id) ?? !!current.starred);
  const paused = state === "paused" || state === "error";
  const pageSize = 24;
  const pageQuery = view === "find" ? query.trim() : "";
  const albumID = album?.id;
  const playlistID = playlist?.id;
  const owner = playlist?.owner === username;
  useEffect(() => {
    if (!toast) return;
    const timer = window.setTimeout(() => setToast(""), 2500);
    return () => window.clearTimeout(timer);
  }, [toast]);
  function navigate(next: View, returning = false) {
    if (next === "now" && view !== "now" && !returning)
      browse.current = { view, scroll: window.scrollY };
    restoreScroll.current = null;
    if (
      view === "now" &&
      next !== "now" &&
      next === browse.current.view &&
      (returning || next === "library")
    ) {
      restoreScroll.current = browse.current.scroll;
      setLoading(true);
    }
    if (view !== next || next === "now") window.scrollTo(0, 0);
    setSolo(false);
    setToast("");
    setError("");
    setNotice("");
    if (next === "find" && !returning) {
      if (view !== "find") previous.current = view;
      setQuery("");
    }
    if (next === "library") setAlbum(undefined);
    setView(next);
  }
  function closeSearch() {
    navigate(previous.current, true);
    searchButton.current?.focus();
  }
  useEffect(() => {
    if (view === "now") return;
    const controller = new AbortController();
    setLoading(true);
    setError("");
    setSongs([]);
    setAlbums([]);
    async function load() {
      let list: { album?: Album[]; song?: Track[] } | undefined;
      const signal = controller.signal;
      if (view === "playlists") {
        const result = await request("getPlaylists", {}, signal);
        if (!signal.aborted) setLists(result.playlists?.playlist ?? []);
      } else if (view === "playlist" && playlistID) {
        const result = await request("getPlaylist", { id: playlistID }, signal);
        if (!signal.aborted) setPlaylist(result.playlist);
        list = { song: result.playlist?.entry };
      } else if (view === "album" && albumID) {
        list = {
          song: (await request("getAlbum", { id: albumID }, signal)).album
            ?.song,
        };
      } else if (view === "favorites") {
        list = (await request("getStarred2", {}, signal)).starred2;
      } else if (view === "find") {
        if (pageQuery)
          list = (
            await request(
              "search3",
              { query: pageQuery, artistCount: "0", songCount: "50" },
              signal,
            )
          ).searchResult3;
      } else {
        list = (
          await request(
            "getAlbumList2",
            {
              type: "newest",
              size: String(pageSize),
              offset: String(page * pageSize),
            },
            signal,
          )
        ).albumList2;
      }
      if (!signal.aborted) {
        setAlbums(list?.album ?? []);
        setSongs(list?.song ?? []);
      }
    }
    const timer = setTimeout(
      () =>
        load()
          .catch((err) => {
            if (controller.signal.aborted) return;
            if (err instanceof SessionExpired) exit();
            else setError("Не удалось загрузить медиатеку.");
          })
          .finally(() => {
            if (!controller.signal.aborted) setLoading(false);
          }),
      pageQuery ? 250 : 0,
    );
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [view, pageQuery, page, albumID, playlistID, retry]);
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (action || e.altKey || e.ctrlKey || e.metaKey || e.isComposing) return;
      if (
        current &&
        e.target === document.body &&
        (e.key === " " || e.key === "ArrowLeft" || e.key === "ArrowRight")
      ) {
        e.preventDefault();
        if (e.key === " ") {
          if (!e.repeat) player.toggle();
        } else if (player.duration)
          player.seek(
            Math.min(
              player.duration,
              Math.max(0, player.elapsed + (e.key === "ArrowRight" ? 5 : -5)),
            ),
          );
        return;
      }
      if (e.key !== "Escape") return;
      if (view === "find") {
        e.preventDefault();
        closeSearch();
      } else if (solo) expand(false);
      else if (now) navigate(browse.current.view, true);
    };
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  });
  async function favorite() {
    if (!current || saving) return;
    setSaving(true);
    setNotice("");
    try {
      await update(username, active ? "unstar" : "star", { id: current.id });
      setLiked((prev) => new Map(prev).set(current.id, !active));
    } catch (err) {
      if (err instanceof SessionExpired) exit();
      else setNotice("Не удалось обновить избранное.");
    } finally {
      setSaving(false);
    }
  }
  async function logout() {
    try {
      await player.beforeLogout();
      await session("DELETE");
      exit();
    } catch {
      setNotice("Не удалось выйти. Повторите попытку.");
    }
  }
  function rows(tracks: Track[], offset = 0) {
    const occurrences = new Map<string, number>();
    return tracks.slice(offset).map((t, n) => {
      const occurrence = occurrences.get(t.id) ?? 0;
      occurrences.set(t.id, occurrence + 1);
      return (
        <div className="track-line" key={t.id + ":" + occurrence}>
          <button
            className="row"
            onClick={() => {
              player.select(tracks, n + offset);
              navigate("now");
            }}
          >
            <Cover id={t.coverArt} />
            <span>
              <b>{t.title}</b>
              <small>{t.artist}</small>
            </span>
            <span className="time">{t.duration ? time(t.duration) : "—"}</span>
          </button>
          <button
            aria-label={"Действия · " + t.title}
            onClick={() =>
              setAction({
                kind: "track",
                track: t,
                queueIndex: now ? n + offset : undefined,
                remove:
                  view === "playlist" && owner && playlist
                    ? { playlist, index: n }
                    : undefined,
              })
            }
          >
            <Ellipsis />
          </button>
        </div>
      );
    });
  }
  // Audio time updates should not rebuild every track and artwork element.
  const upcoming = useMemo(
    () => (now && !solo ? rows(queue, index + 1) : null),
    [now, solo, queue, index],
  );
  const catalogRows = useMemo(
    () => (!now ? rows(songs) : null),
    [songs, view, owner, playlist, now],
  );
  return (
    <main
      className={[
        "scene",
        dense ? "dense" : "",
        solo ? "solo" : "",
        now ? "listening" : "browsing",
      ].join(" ")}
    >
      <audio {...player.audioProps} />
      <Backdrop cover={cover} />
      <header>
        {brand}
        <nav className="glass" aria-label="Разделы">
          <span
            className="selection"
            style={{ transform: now ? "none" : "translateX(100%)" }}
          />
          <button
            disabled={!current}
            aria-pressed={now}
            onClick={() => navigate("now")}
          >
            <AudioLines />
            Сейчас играет
          </button>
          <button aria-pressed={!now} onClick={() => navigate("library")}>
            <Library />
            Медиатека
          </button>
        </nav>
        <div className="options">
          <button
            ref={searchButton}
            className="glass"
            aria-label="Поиск"
            aria-pressed={view === "find"}
            onClick={() => (view === "find" ? closeSearch() : navigate("find"))}
          >
            <Search />
          </button>
          <button
            className="glass"
            aria-label="Уменьшить прозрачность"
            aria-pressed={dense}
            onClick={toggleTransparency}
          >
            <Contrast />
          </button>
          <button
            className="glass"
            aria-label="Выйти"
            title={"Выйти · " + username}
            onClick={logout}
          >
            <LogOut />
          </button>
        </div>
      </header>
      {action && (
        <PlaylistDialog
          action={action}
          username={username}
          index={index}
          length={queue.length}
          enqueue={player.enqueue}
          move={player.move}
          close={() => setAction(undefined)}
          exit={exit}
          done={(message, changed, open) => {
            setAction(undefined);
            if (open === null) {
              setPlaylist(undefined);
              navigate("playlists");
            } else if (open) {
              setPlaylist(open);
              navigate("playlist");
            }
            setToast(message);
            if (
              changed &&
              (view === "playlists" ||
                (view === "playlist" && changed === playlistID))
            )
              setRetry((n) => n + 1);
          }}
        />
      )}
      {toast && (
        <div role="status" className="toast">
          {toast}
        </div>
      )}
      {player.syncError && <p role="alert">{player.syncError}</p>}
      {notice && <p role="alert">{notice}</p>}
      {now ? (
        <div className="stage">
          <section className="hero">
            <button
              type="button"
              className="collapse"
              aria-label="Свернуть плеер"
              {...collapseSwipe}
              onClick={() => navigate(browse.current.view, true)}
            >
              <span />
            </button>
            <button
              type="button"
              className="art"
              ref={art}
              aria-label={solo ? "Вернуться к очереди" : "Открыть обложку"}
              {...coverSwipe}
              onClick={() => expand(!solo)}
            >
              <Cover id={cover} key={cover} size={960} />
            </button>
            <div className="detail">
              <div aria-live="polite" key={current.id}>
                <h1>{current.title}</h1>
                <div className="artist">
                  {[current.artist, current.album].filter(Boolean).join(" · ")}
                </div>
              </div>
              <button
                className="glass"
                aria-label="Действия с текущим треком"
                onClick={() => setAction({ kind: "track", track: current })}
              >
                <Ellipsis />
              </button>
              <button
                className="glass"
                aria-label="В избранное"
                aria-pressed={active}
                disabled={saving}
                onClick={favorite}
              >
                <Heart fill={active ? "currentColor" : "none"} />
              </button>
            </div>
          </section>
          {!solo && (
            <section className="list">
              <div className="sectiontop">
                <h2>Дальше в очереди</h2>
                <button
                  className="glass"
                  aria-label="Сохранить очередь как плейлист"
                  title="Сохранить очередь как плейлист"
                  onClick={() => setAction({ kind: "create", tracks: queue })}
                >
                  <ListPlus />
                </button>
                <button
                  className="glass"
                  aria-label="Перемешать очередь"
                  disabled={queue.length - index < 3}
                  onClick={player.shuffle}
                >
                  <Shuffle />
                </button>
              </div>
              {index + 1 < queue.length ? (
                <div ref={queueList}>{upcoming}</div>
              ) : (
                <p>Это последний трек в очереди.</p>
              )}
            </section>
          )}
        </div>
      ) : (
        <section className="catalog" key={view}>
          {view === "find" ? (
            <div className="query glass">
              <Search />
              <input
                type="search"
                autoFocus={restoreScroll.current === null}
                aria-label="Поиск по медиатеке"
                placeholder="Трек, альбом или исполнитель"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
              />
              <button aria-label="Закрыть поиск" onClick={closeSearch}>
                <X />
              </button>
            </div>
          ) : (
            <div className="sectiontop">
              {view !== "library" && (
                <button
                  className="glass"
                  aria-label={
                    view === "playlist" ? "К плейлистам" : "К альбомам"
                  }
                  onClick={() =>
                    navigate(view === "playlist" ? "playlists" : "library")
                  }
                >
                  <ChevronLeft />
                </button>
              )}
              <h1>
                {view === "playlists"
                  ? "Плейлисты"
                  : view === "playlist"
                    ? playlist?.name
                    : view === "album"
                      ? album?.name
                      : view === "favorites"
                        ? "Избранное"
                        : "Недавно добавлено"}
              </h1>
              {view === "playlists" && (
                <button
                  className="glass"
                  aria-label="Создать плейлист"
                  onClick={() => setAction({ kind: "create", tracks: [] })}
                >
                  <Plus />
                </button>
              )}
              {view === "playlist" && owner && playlist && (
                <>
                  <button
                    className="glass"
                    aria-label="Переименовать плейлист"
                    onClick={() => setAction({ kind: "rename", playlist })}
                  >
                    <Pencil />
                  </button>
                  <button
                    className="glass"
                    aria-label="Удалить плейлист"
                    onClick={() => setAction({ kind: "delete", playlist })}
                  >
                    <Trash2 />
                  </button>
                </>
              )}
              {view === "library" && (
                <button
                  className="glass"
                  aria-label="Избранное"
                  onClick={() => navigate("favorites")}
                >
                  <Heart />
                </button>
              )}
            </div>
          )}
          {view === "library" && (
            <button
              className="glass text library-lists"
              onClick={() => navigate("playlists")}
            >
              <ListMusic />
              Плейлисты
            </button>
          )}
          {loading ? (
            <p role="status">Загрузка…</p>
          ) : error ? (
            <div role="alert">
              {error}
              <button
                className="glass text"
                onClick={() => setRetry((n) => n + 1)}
              >
                Повторить
              </button>
            </div>
          ) : (
            <>
              {view === "playlists" && (
                <>
                  {!lists.length && (
                    <p>
                      Пока нет плейлистов. Нажмите «+», чтобы создать первый.
                    </p>
                  )}
                  <div className="albums playlists">
                    {lists.map((p, i) => (
                      <button
                        key={p.id}
                        className="album"
                        onClick={() => {
                          setPlaylist(p);
                          navigate("playlist");
                        }}
                      >
                        <span
                          className={"placeholder list-art tone-" + (i % 4)}
                        >
                          <ListMusic />
                        </span>
                        <b>{p.name}</b>
                        <small>
                          {countLabel(p.songCount)}
                          {p.owner !== username ? " · " + p.owner : ""}
                        </small>
                      </button>
                    ))}
                  </div>
                </>
              )}
              {(view === "album" || view === "playlist") &&
                songs.length > 0 && (
                  <button
                    className="glass text"
                    onClick={() => {
                      player.select(songs, 0);
                      navigate("now");
                    }}
                  >
                    <Play />
                    {view === "playlist"
                      ? "Слушать плейлист"
                      : "Слушать альбом"}
                  </button>
                )}
              {view === "find" && !pageQuery ? (
                <p>Начните вводить название или имя исполнителя.</p>
              ) : (
                view !== "playlists" &&
                !songs.length &&
                !albums.length && (
                  <p>
                    {view === "library"
                      ? page
                        ? "Больше альбомов нет."
                        : "В медиатеке пока нет альбомов."
                      : view === "playlist"
                        ? "Плейлист пуст. Откройте меню трека и выберите «Добавить в плейлист»."
                        : view === "favorites"
                          ? "В избранном пока пусто."
                          : "Ничего не найдено."}
                  </p>
                )
              )}
              {view === "playlist" && owner && !songs.length && (
                <button className="glass text" onClick={() => navigate("find")}>
                  <Search />
                  Найти треки
                </button>
              )}
              {songs.length > 0 && <div className="songs">{catalogRows}</div>}
              <div className="albums">
                {albums.map((a) => (
                  <button
                    className="album"
                    key={a.id}
                    onClick={() => {
                      setAlbum(a);
                      navigate("album");
                    }}
                  >
                    <Cover id={a.coverArt} size={420} />
                    <b>{a.name}</b>
                    <small>{a.artist}</small>
                  </button>
                ))}
              </div>
              {view === "library" && (
                <div className="pages">
                  {page > 0 && (
                    <button
                      className="glass text"
                      onClick={() => setPage(page - 1)}
                    >
                      Назад
                    </button>
                  )}
                  {albums.length === pageSize && (
                    <button
                      className="glass text"
                      onClick={() => setPage(page + 1)}
                    >
                      Дальше
                    </button>
                  )}
                </div>
              )}
            </>
          )}
        </section>
      )}
      {current && (
        <footer className={now ? "glass bar" : "glass bar mini-bar"}>
          {!now && (
            <button
              className="mini"
              ref={openButton}
              {...miniSwipe}
              onClick={() => navigate("now")}
              aria-label={"Открыть плеер · " + current.title}
            >
              <Cover id={current.coverArt} />
              <span>
                <b>{current.title}</b>
                <small>{current.artist}</small>
              </span>
            </button>
          )}
          <div className="transport">
            <button
              aria-label="Предыдущий"
              disabled={!index}
              onClick={player.prev}
            >
              <SkipBack />
            </button>
            <button
              className="play"
              aria-label={paused ? "Воспроизвести" : "Пауза"}
              onClick={player.toggle}
            >
              {paused ? <Play /> : <Pause />}
            </button>
            <button
              aria-label="Следующий"
              disabled={index + 1 >= queue.length}
              onClick={player.next}
            >
              <SkipForward />
            </button>
          </div>
          {!now && (
            <div className="mini-progress" aria-hidden="true">
              <span style={{ transform: "scaleX(" + progress + ")" }} />
            </div>
          )}
          <div className="meter">
            <span>{time(player.elapsed)}</span>
            <input
              type="range"
              aria-label="Позиция воспроизведения"
              aria-valuetext={
                time(player.elapsed) + " из " + time(player.duration)
              }
              min={0}
              max={player.duration}
              step="0.1"
              value={player.elapsed}
              style={{ "--fill": progress * 100 + "%" } as CSSProperties}
              disabled={!player.duration}
              onChange={(e) => player.seek(e.target.valueAsNumber)}
            />
            <span>{player.duration ? time(player.duration) : "–:––"}</span>
          </div>
          <div className="sound">
            <button aria-label="Звук" onClick={player.mute}>
              {player.volume ? <Volume2 /> : <VolumeX />}
            </button>
            <input
              type="range"
              aria-label="Громкость"
              min={0}
              max={1}
              step="0.01"
              value={player.volume}
              style={{ "--fill": player.volume * 100 + "%" } as CSSProperties}
              onChange={(e) => player.changeVolume(e.target.valueAsNumber)}
            />
          </div>
          <button
            className="expand"
            aria-label={solo ? "Показать очередь" : "Развернуть обложку"}
            onClick={() => {
              if (!now) navigate("now");
              expand(!solo);
            }}
          >
            {solo ? <Minimize2 /> : <Maximize2 />}
          </button>
          {state === "loading" && (
            <span className="status" role="status">
              Подготовка трека…
            </span>
          )}
          {state === "error" && (
            <button className="status" onClick={player.toggle}>
              Трек недоступен · Повторить
            </button>
          )}
        </footer>
      )}
    </main>
  );
}

createRoot(document.getElementById("root")!).render(<App />);
