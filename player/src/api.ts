export type Track = {
  id: string;
  title: string;
  artist?: string;
  album?: string;
  coverArt?: string;
  duration?: number;
  starred?: string;
};
export type Album = {
  id: string;
  name: string;
  artist: string;
  coverArt?: string;
  songCount: number;
  song?: Track[];
};
export type Playlist = {
  id: string;
  name: string;
  owner: string;
  songCount: number;
  duration: number;
  entry?: Track[];
};
export type PlayQueue = {
  entry: Track[];
  current?: string;
  position?: number;
  changedBy?: string;
};
type Library = { album?: Album[]; song?: Track[] };
type ResponseData = {
  status: string;
  albumList2?: Library;
  album?: Album;
  searchResult3?: Library;
  starred2?: Library;
  playlists?: { playlist: Playlist[] };
  playlist?: Playlist;
  playQueue?: PlayQueue;
};

const headers = { "X-Peerphonic-Player": "1" };
export class SessionExpired extends Error {}

export async function session(
  method: "GET" | "POST" | "DELETE",
  credentials?: FormData,
): Promise<string | null> {
  const response = await fetch("/api/v1/player/session", {
    method,
    headers: { ...headers, "Content-Type": "application/json" },
    body: credentials
      ? JSON.stringify(Object.fromEntries(credentials))
      : undefined,
  });
  if (response.status === 204) return null;
  if (response.status === 401)
    throw new Error("Проверьте имя пользователя и пароль.");
  if (response.status === 429)
    throw new Error("Слишком много попыток. Попробуйте позже.");
  if (!response.ok) throw new Error("Не удалось подключиться к серверу.");
  return (await response.json()).username;
}

export function media(endpoint: "stream" | "getCoverArt", id: string) {
  return (
    "/rest/" +
    endpoint +
    "?" +
    new URLSearchParams({ id, c: "peerphonic-player", v: "1.16.1" })
  );
}

type Read =
  | "getAlbumList2"
  | "getAlbum"
  | "search3"
  | "getStarred2"
  | "getPlaylists"
  | "getPlaylist"
  | "getPlayQueue";
type Write =
  | "star"
  | "unstar"
  | "createPlaylist"
  | "updatePlaylist"
  | "deletePlaylist"
  | "savePlayQueue";
const client = { f: "json", c: "peerphonic-player", v: "1.16.1" };

export function request(
  endpoint: Read,
  params: Record<string, string> = {},
  signal?: AbortSignal,
) {
  return send(endpoint, new URLSearchParams({ ...client, ...params }), {
    signal,
  });
}

export function update(
  playerUser: string,
  endpoint: Write,
  params: Record<string, string | string[]>,
  keepalive = false,
) {
  const body = new URLSearchParams({ playerUser });
  for (const [key, value] of Object.entries(params)) {
    for (const item of Array.isArray(value) ? value : [value])
      body.append(key, item);
  }
  return send(endpoint, new URLSearchParams(client), {
    method: "POST",
    body,
    keepalive: keepalive && body.toString().length < 64000,
  });
}

async function send(
  endpoint: Read | Write,
  query: URLSearchParams,
  options: RequestInit,
) {
  const response = await fetch("/rest/" + endpoint + "?" + query, {
    headers,
    ...options,
  });
  if (response.status === 401) throw new SessionExpired();
  if (!response.ok) throw new Error("Ошибка сервера");
  const payload: ResponseData = (await response.json())["subsonic-response"];
  if (payload.status !== "ok") throw new Error("Операция недоступна");
  return payload;
}
