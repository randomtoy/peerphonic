import { defineConfig } from "vite";

const backend = process.env.PEERPHONIC_BACKEND || "http://127.0.0.1:8080";
const proxy = {
  "^/api/v1/player/session$": backend,
  "^/rest/(getAlbumList2|getAlbum|getStarred2|getCoverArt|stream|search3|star|unstar|getPlaylists|getPlaylist|createPlaylist|updatePlaylist|deletePlaylist|getPlayQueue|savePlayQueue)(\\?|$)":
    backend,
};
export default defineConfig({ server: { proxy }, preview: { proxy } });
