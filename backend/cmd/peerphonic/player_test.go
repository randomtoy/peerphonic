package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/randomtoy/peerphonic/backend/internal/config"
	"github.com/tcolgate/mp3"
)

func TestPlayerSession(t *testing.T) {
	root := t.TempDir()
	cfg := config.Config{MusicDir: filepath.Join(root, "music"), Database: filepath.Join(root, "catalog.db"),
		CacheDir: filepath.Join(root, "cache"), CacheSizeBytes: 1024, TorrentDir: filepath.Join(root, "torrents"),
		Username: "alice", Password: "test-password", Scan: true, AuthFailureLimit: 30}
	album := filepath.Join(cfg.MusicDir, "Artist", "Album")
	if err := os.MkdirAll(album, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(album, "Song.mp3"), bytes.Repeat(mp3.SilentBytes, 10), 0600); err != nil {
		t.Fatal(err)
	}
	app, err := buildApplication(context.Background(), cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	const session = "/api/v1/player/session"
	const login = `{"username":"alice","password":"test-password"}`
	var cookie *http.Cookie
	request := func(method, url, body, site string, header bool, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, url, strings.NewReader(body))
		r.Header.Set("Sec-Fetch-Site", site)
		if method == "POST" && strings.HasPrefix(url, "/rest/") {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		if header {
			r.Header.Set("X-Peerphonic-Player", "1")
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		if strings.HasPrefix(url, "/rest/stream") {
			r.Header.Set("Range", "bytes=2-9")
		}
		w := httptest.NewRecorder()
		app.handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d, want %d: %s", method, url, w.Code, want, w.Body.String())
		}
		return w
	}
	const origin = "same-origin"
	request("GET", session, "", origin, true, 204)
	request("POST", session, login, "same-site", true, 403)
	request("POST", session, login, origin, false, 403)
	request("POST", session, "{}", origin, true, 401)
	res := request("POST", session, login, origin, true, 200)
	cookies := res.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatal("missing session cookie")
	}
	cookie = cookies[0]
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode || cookie.MaxAge <= 0 || cookie.Path != "/" {
		t.Fatal("unsafe player cookie")
	}
	request("GET", session, "", origin, true, 200)
	request("GET", "/api/v1/users", "", origin, true, 401)
	request("GET", "/rest/startScan", "", origin, true, 401)
	request("GET", "/rest/search3?query=Song&u=other", "", origin, true, 401)
	result := request("GET", "/rest/search3?query=Song&f=json", "", origin, true, 200)
	var payload struct {
		Response struct {
			Search struct {
				Songs []struct{ ID string } `json:"song"`
			} `json:"searchResult3"`
		} `json:"subsonic-response"`
	}
	if err := json.Unmarshal(result.Body.Bytes(), &payload); err != nil || len(payload.Response.Search.Songs) != 1 {
		t.Fatal(result.Body.String())
	}
	id := payload.Response.Search.Songs[0].ID
	stream := "/rest/stream?id=" + id
	request("GET", stream, "", "same-site", false, 401)
	audio := request("GET", stream, "", origin, false, 206)
	if audio.Body.Len() != 8 || !strings.Contains(audio.Header().Get("Cache-Control"), "no-store") {
		t.Fatal("invalid private range response")
	}
	request("GET", "/rest/star?id="+id, "", origin, true, 401)
	request("POST", "/rest/star?id="+id, "", origin, false, 401)
	request("POST", "/rest/star?id="+id, "", origin, true, 200)
	for _, action := range []string{"createPlaylist", "updatePlaylist", "deletePlaylist", "savePlayQueue"} {
		request("GET", "/rest/"+action, "", origin, true, 401)
		request("POST", "/rest/"+action, "", origin, false, 401)
		request("POST", "/rest/"+action, "", "same-site", true, 401)
	}
	request("GET", "/rest/getPlaylists?username=bob", "", origin, true, 401)
	request("POST", "/rest/savePlayQueue", "playerUser=bob", origin, true, 401)
	created := request("POST", "/rest/createPlaylist?f=json", "name=Mix&songId="+id, origin, true, 200)
	var data struct {
		Response struct {
			Playlist struct{ ID string } `json:"playlist"`
			Queue    struct {
				Current  string
				Position int
				Entry    []struct{ ID string }
			} `json:"playQueue"`
		} `json:"subsonic-response"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &data); err != nil || data.Response.Playlist.ID == "" {
		t.Fatal(created.Body.String())
	}
	listID := data.Response.Playlist.ID
	request("POST", "/rest/updatePlaylist", "playlistId="+listID+"&name=Live&songIdToAdd="+id, origin, true, 200)
	list := request("GET", "/rest/getPlaylist?f=json&id="+listID, "", origin, true, 200)
	if !strings.Contains(list.Body.String(), `"songCount":2`) || !strings.Contains(list.Body.String(), `"name":"Live"`) {
		t.Fatal(list.Body.String())
	}
	request("POST", "/rest/savePlayQueue", "playerUser=alice&id="+id+"&id="+id+"&current="+id+"&position=12345", origin, true, 200)
	request("DELETE", session, "", "cross-site", true, 403)
	request("DELETE", session, "", origin, true, 204)
	request("GET", stream, "", origin, false, 401)
	cookie = request("POST", session, login, origin, true, 200).Result().Cookies()[0]
	saved := request("GET", "/rest/getPlayQueue?f=json", "", origin, true, 200)
	if err := json.Unmarshal(saved.Body.Bytes(), &data); err != nil {
		t.Fatal(err)
	}
	q := data.Response.Queue
	if q.Current != id || q.Position != 12345 || len(q.Entry) != 2 || q.Entry[1].ID != id {
		t.Fatal(saved.Body.String())
	}
	lists := request("GET", "/rest/getPlaylists?f=json", "", origin, true, 200)
	if !strings.Contains(lists.Body.String(), listID) {
		t.Fatal(lists.Body.String())
	}
	request("POST", "/rest/deletePlaylist", "id="+listID, origin, true, 200)
	request("GET", "/rest/getPlaylist?id="+listID, "", origin, true, 404)
	if err := app.catalog.UpdateUserPassword(context.Background(), "alice", []byte("changed"), []byte("changed")); err != nil {
		t.Fatal(err)
	}
	request("GET", session, "", origin, true, 204)
	request("GET", stream, "", origin, false, 401)
}
