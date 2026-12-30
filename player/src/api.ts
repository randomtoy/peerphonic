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
type Library = { album?: Album[]; song?: Track[] };
type ResponseData = {
  status: string;
  albumList2?: Library;
  album?: Album;
  searchResult3?: Library;
  starred2?: Library;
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

export async function request(
  endpoint: string,
  params: Record<string, string> = {},
  signal?: AbortSignal,
) {
  const query = new URLSearchParams({
    ...params,
    f: "json",
    c: "peerphonic-player",
    v: "1.16.1",
  });
  const response = await fetch("/rest/" + endpoint + "?" + query, {
    headers,
    signal,
    method: endpoint === "star" || endpoint === "unstar" ? "POST" : "GET",
  });
  if (response.status === 401) throw new SessionExpired();
  if (!response.ok) throw new Error("Ошибка сервера");
  const payload: ResponseData = (await response.json())["subsonic-response"];
  if (payload.status !== "ok") throw new Error("Операция недоступна");
  return payload;
}
