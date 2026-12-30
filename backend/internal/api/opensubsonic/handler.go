package opensubsonic

import (
	"context"
	"crypto/md5"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
	"github.com/randomtoy/peerphonic/backend/internal/core/services"
	"github.com/randomtoy/peerphonic/backend/internal/scanner"
)

const (
	apiVersion    = "1.16.1"
	serverVersion = "0.1.0"
	musicFolderID = "music"
)

type Handler struct {
	playerUser  func(*http.Request) (domain.User, bool)
	catalog     ports.Catalog
	streams     *services.StreamingService
	artwork     *services.ArtworkService
	playlists   *services.PlaylistService
	annotations *services.AnnotationService
	playQueue   *services.PlayQueueService
	auth        ports.Authenticator
	discovery   sourceDiscovery
	scans       scanController
	transcoder  ports.AudioTranscoder
}

type authenticatedUserKey struct{}

type fixedAuthenticator struct {
	username string
	password string
}

type scanController interface {
	Start() bool
	Status() scanner.Status
}

type sourceDiscovery interface {
	Search(ctx context.Context, query domain.SearchQuery) ([]domain.TrackSource, error)
	Add(ctx context.Context, id string) (domain.Track, error)
	Refresh(ctx context.Context, track domain.Track) error
	Result(id string) (domain.TrackSource, bool)
}

func NewHandler(
	catalog ports.Catalog,
	streams *services.StreamingService,
	artwork *services.ArtworkService,
	username, password string,
	scans ...scanController,
) http.Handler {
	return NewHandlerWithAuthenticator(
		catalog, streams, artwork, fixedAuthenticator{username: username, password: password}, scans...,
	)
}

func NewHandlerWithAuthenticator(
	catalog ports.Catalog,
	streams *services.StreamingService,
	artwork *services.ArtworkService,
	authenticator ports.Authenticator,
	scans ...scanController,
) http.Handler {
	return NewHandlerWithAuthenticatorAndDiscovery(
		catalog, streams, artwork, authenticator, nil, scans...,
	)
}

func NewHandlerWithAuthenticatorAndDiscovery(
	catalog ports.Catalog,
	streams *services.StreamingService,
	artwork *services.ArtworkService,
	authenticator ports.Authenticator,
	discovery *services.DiscoveryService,
	scans ...scanController,
) http.Handler {
	return NewHandlerWithAuthenticatorDiscoveryAndTranscoder(
		catalog, streams, artwork, authenticator, discovery, nil, scans...,
	)
}

func NewHandlerWithAuthenticatorDiscoveryAndTranscoder(
	catalog ports.Catalog,
	streams *services.StreamingService,
	artwork *services.ArtworkService,
	authenticator ports.Authenticator,
	discovery *services.DiscoveryService,
	transcoder ports.AudioTranscoder,
	scans ...scanController,
) *Handler {
	var source sourceDiscovery
	if discovery != nil {
		source = discovery
	}
	handler := &Handler{
		catalog: catalog, streams: streams, artwork: artwork,
		playlists: services.NewPlaylistService(catalog), auth: authenticator, discovery: source,
		transcoder: transcoder,
	}
	if store, ok := catalog.(ports.MediaAnnotationStore); ok {
		handler.annotations = services.NewAnnotationService(catalog, store)
	}
	if store, ok := catalog.(ports.PlayQueueStore); ok {
		handler.playQueue = services.NewPlayQueueService(catalog, store)
	}
	if len(scans) > 0 {
		handler.scans = scans[0]
	}
	return handler
}

// WithPlayerSessions enables a narrow subset of OpenSubsonic for browser clients.
func (h Handler) WithPlayerSessions(lookup func(*http.Request) (domain.User, bool)) http.Handler {
	h.playerUser = lookup
	return &h
}

func (h *Handler) playerRequest(r *http.Request, endpoint string) bool {
	if h.playerUser == nil || r.Header.Get("Sec-Fetch-Site") != "same-origin" ||
		r.Form.Has("u") || r.Form.Has("p") || r.Form.Has("t") || r.Form.Has("s") {
		return false
	}
	switch endpoint {
	case "getCoverArt", "stream":
		return r.Method == http.MethodGet || r.Method == http.MethodHead
	case "search3", "getAlbumList2", "getAlbum", "getStarred2", "getPlaylist", "getPlayQueue":
		return r.Method == http.MethodGet && r.Header.Get("X-Peerphonic-Player") == "1"
	case "getPlaylists":
		return r.Method == http.MethodGet && !r.Form.Has("username") && r.Header.Get("X-Peerphonic-Player") == "1"
	case "star", "unstar", "createPlaylist", "updatePlaylist", "deletePlaylist", "savePlayQueue":
		return r.Method == http.MethodPost && r.Header.Get("X-Peerphonic-Player") == "1"
	}
	return false
}

func (h *Handler) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	endpoint := strings.TrimSuffix(path.Base(request.URL.Path), ".view")
	if err := request.ParseForm(); err != nil {
		h.writeError(writer, request, http.StatusBadRequest, 10, "Invalid request parameters")
		return
	}
	var user domain.User
	var authenticated bool
	if h.playerRequest(request, endpoint) {
		writer.Header().Set("Cache-Control", "private, no-store")
		user, authenticated = h.playerUser(request)
		// A different tab can replace the host cookie while this player is still open.
		if expected := request.Form.Get("playerUser"); expected != "" && expected != user.Username {
			authenticated = false
		}
	} else {
		var err error
		user, err = h.authenticate(request)
		authenticated = err == nil
	}
	if !authenticated {
		h.writeError(writer, request, http.StatusUnauthorized, 40, "Wrong username or password")
		return
	}
	request = request.WithContext(context.WithValue(request.Context(), authenticatedUserKey{}, user))

	switch endpoint {
	case "ping":
		h.write(writer, request, http.StatusOK, response{})
	case "getLicense":
		h.write(writer, request, http.StatusOK, response{License: &license{Valid: true}})
	case "getUser":
		h.getUser(writer, request)
	case "getMusicFolders":
		h.write(writer, request, http.StatusOK, response{MusicFolders: &musicFolders{
			Folders: []musicFolder{{ID: musicFolderID, Name: "Music"}},
		}})
	case "getIndexes":
		h.getIndexes(writer, request)
	case "getMusicDirectory":
		h.getMusicDirectory(writer, request)
	case "getGenres":
		h.getGenres(writer, request)
	case "getArtists":
		h.getArtists(writer, request)
	case "getArtist":
		h.getArtist(writer, request)
	case "getAlbumList":
		h.getAlbumList(writer, request)
	case "getAlbumList2":
		h.getAlbumList2(writer, request)
	case "getAlbum":
		h.getAlbum(writer, request)
	case "getSongsByGenre":
		h.getSongsByGenre(writer, request)
	case "getRandomSongs":
		h.getRandomSongs(writer, request)
	case "getSong":
		h.getSong(writer, request)
	case "getCoverArt":
		h.getCoverArt(writer, request)
	case "search2":
		h.search2(writer, request)
	case "search3":
		h.search3(writer, request)
	case "getPlaylists":
		h.getPlaylists(writer, request)
	case "getPlaylist":
		h.getPlaylist(writer, request)
	case "createPlaylist":
		h.createPlaylist(writer, request)
	case "updatePlaylist":
		h.updatePlaylist(writer, request)
	case "deletePlaylist":
		h.deletePlaylist(writer, request)
	case "star":
		h.setStarred(writer, request, true)
	case "unstar":
		h.setStarred(writer, request, false)
	case "setRating":
		h.setRating(writer, request)
	case "scrobble":
		h.scrobble(writer, request)
	case "getStarred", "getStarred2":
		h.getStarred(writer, request, endpoint)
	case "getPlayQueue":
		h.getPlayQueue(writer, request)
	case "savePlayQueue":
		h.savePlayQueue(writer, request)
	case "getOpenSubsonicExtensions":
		h.write(writer, request, http.StatusOK, response{Extensions: &extensions{Items: []extension{}}})
	case "getScanStatus":
		h.getScanStatus(writer, request, false)
	case "startScan":
		h.getScanStatus(writer, request, true)
	case "stream":
		h.serveTrack(writer, request, false)
	case "download":
		h.serveTrack(writer, request, true)
	default:
		h.writeError(writer, request, http.StatusNotFound, 0, "Endpoint not implemented")
	}
}

func (h *Handler) getUser(writer http.ResponseWriter, request *http.Request) {
	username := strings.TrimSpace(request.Form.Get("username"))
	if username == "" {
		h.writeError(writer, request, http.StatusBadRequest, 10, "Required parameter username is missing")
		return
	}
	actor := authenticatedUser(request.Context())
	if username != actor.Username {
		h.writeError(writer, request, http.StatusForbidden, 50, "User is not authorized for the given operation")
		return
	}
	h.write(writer, request, http.StatusOK, response{User: &user{
		Username: username, ScrobblingEnabled: true, AdminRole: actor.IsAdmin(),
		SettingsRole: true, DownloadRole: true, PlaylistRole: true, CoverArtRole: true,
		CommentRole: h.annotations != nil, StreamRole: true, Folders: []string{musicFolderID},
	}})
}

func (h *Handler) search2(writer http.ResponseWriter, request *http.Request) {
	if !request.Form.Has("query") {
		h.writeError(writer, request, http.StatusBadRequest, 10, "Required parameter query is missing")
		return
	}
	payload := &searchResult2{Artists: []artist{}, Albums: []child{}, Songs: []child{}}
	if folderID := request.Form.Get("musicFolderId"); folderID != "" && folderID != musicFolderID {
		h.write(writer, request, http.StatusOK, response{SearchResult2: payload})
		return
	}

	artistOffset, artistCount, err := searchPageParameters(request, "artist")
	if err != nil {
		h.writeError(writer, request, http.StatusBadRequest, 10, err.Error())
		return
	}
	albumOffset, albumCount, err := searchPageParameters(request, "album")
	if err != nil {
		h.writeError(writer, request, http.StatusBadRequest, 10, err.Error())
		return
	}
	songOffset, songCount, err := searchPageParameters(request, "song")
	if err != nil {
		h.writeError(writer, request, http.StatusBadRequest, 10, err.Error())
		return
	}

	result, err := h.catalog.Search(request.Context(), ports.CatalogSearch{
		Text: request.Form.Get("query"), ArtistOffset: artistOffset, ArtistCount: artistCount,
		AlbumOffset: albumOffset, AlbumCount: albumCount, SongOffset: songOffset, SongCount: songCount,
	})
	if err != nil {
		h.writeError(writer, request, http.StatusInternalServerError, 0, "Failed to search the music catalog")
		return
	}
	for _, item := range result.Artists {
		payload.Artists = append(payload.Artists, artist{ID: item.ID, Name: item.Name})
	}
	for _, item := range result.Albums {
		payload.Albums = append(payload.Albums, albumChild(item))
	}
	for _, item := range result.Songs {
		payload.Songs = append(payload.Songs, trackChild(item))
	}
	for _, item := range h.externalSearchSongs(request, result.Songs, songCount) {
		payload.Songs = append(payload.Songs, trackChild(item))
	}
	h.write(writer, request, http.StatusOK, response{SearchResult2: payload})
}

func (h *Handler) getCoverArt(writer http.ResponseWriter, request *http.Request) {
	id := request.Form.Get("id")
	if id == "" {
		h.writeError(writer, request, http.StatusBadRequest, 10, "Required parameter id is missing")
		return
	}
	size := 0
	if value := request.Form.Get("size"); value != "" {
		var err error
		size, err = strconv.Atoi(value)
		if err != nil || size <= 0 || size > 2048 {
			h.writeError(writer, request, http.StatusBadRequest, 10, "Parameter size must be between 1 and 2048")
			return
		}
	}
	if h.artwork == nil {
		h.writeError(writer, request, http.StatusInternalServerError, 0, "Artwork storage is not configured")
		return
	}
	resolved, err := h.artwork.OpenSized(request.Context(), id, size)
	if errors.Is(err, ports.ErrNotFound) {
		h.writeError(writer, request, http.StatusNotFound, 70, "Cover art not found")
		return
	}
	if err != nil {
		h.writeError(writer, request, http.StatusInternalServerError, 0, "Failed to open cover art")
		return
	}
	defer resolved.Content.Close()
	writer.Header().Set("Content-Type", resolved.ContentType)
	if writer.Header().Get("Cache-Control") == "" {
		writer.Header().Set("Cache-Control", "private, max-age=86400")
	}
	http.ServeContent(writer, request, resolved.Name, resolved.ModTime, resolved.Content)
}

func (h *Handler) search3(writer http.ResponseWriter, request *http.Request) {
	if !request.Form.Has("query") {
		h.writeError(writer, request, http.StatusBadRequest, 10, "Required parameter query is missing")
		return
	}
	payload := &searchResult3{
		Artists: []artistID3{},
		Albums:  []albumID3{},
		Songs:   []child{},
	}
	if folderID := request.Form.Get("musicFolderId"); folderID != "" && folderID != musicFolderID {
		h.write(writer, request, http.StatusOK, response{SearchResult3: payload})
		return
	}

	artistOffset, artistCount, err := searchPageParameters(request, "artist")
	if err != nil {
		h.writeError(writer, request, http.StatusBadRequest, 10, err.Error())
		return
	}
	albumOffset, albumCount, err := searchPageParameters(request, "album")
	if err != nil {
		h.writeError(writer, request, http.StatusBadRequest, 10, err.Error())
		return
	}
	songOffset, songCount, err := searchPageParameters(request, "song")
	if err != nil {
		h.writeError(writer, request, http.StatusBadRequest, 10, err.Error())
		return
	}

	result, err := h.catalog.Search(request.Context(), ports.CatalogSearch{
		Text:         request.Form.Get("query"),
		ArtistOffset: artistOffset, ArtistCount: artistCount,
		AlbumOffset: albumOffset, AlbumCount: albumCount,
		SongOffset: songOffset, SongCount: songCount,
	})
	if err != nil {
		h.writeError(writer, request, http.StatusInternalServerError, 0, "Failed to search the music catalog")
		return
	}
	for _, artist := range result.Artists {
		payload.Artists = append(payload.Artists, artistID3{
			ID: artist.ID, Name: artist.Name, AlbumCount: artist.AlbumCount,
		})
	}
	for _, album := range result.Albums {
		payload.Albums = append(payload.Albums, makeAlbumID3(album))
	}
	for _, song := range result.Songs {
		payload.Songs = append(payload.Songs, trackChild(song))
	}
	for _, song := range h.externalSearchSongs(request, result.Songs, songCount) {
		payload.Songs = append(payload.Songs, trackChild(song))
	}
	h.write(writer, request, http.StatusOK, response{SearchResult3: payload})
}

func (h *Handler) externalSearchSongs(
	request *http.Request, local []domain.Track, requested int,
) []domain.Track {
	if !h.canUseClientDiscovery(request) || requested <= len(local) {
		return nil
	}
	query := strings.TrimSpace(request.Form.Get("query"))
	if length := len([]rune(query)); length < 3 || length > 200 {
		return nil
	}
	remaining := requested - len(local)
	searchLimit := min(max(remaining*4, remaining), 200)
	results, err := h.discovery.Search(request.Context(), domain.SearchQuery{Text: query, Limit: searchLimit})
	if err != nil {
		return nil
	}
	seen := make(map[string]struct{}, len(local)+remaining)
	for _, track := range local {
		seen[trackSearchIdentity(track)] = struct{}{}
	}
	remote := make([]domain.Track, 0, remaining)
	for _, result := range results {
		if result.Track.ID == "" || result.Availability.RequiresApproval {
			continue
		}
		identity := trackSearchIdentity(result.Track)
		if _, exists := seen[identity]; exists {
			continue
		}
		seen[identity] = struct{}{}
		remote = append(remote, result.Track)
		if len(remote) == remaining {
			break
		}
	}
	return remote
}

func trackSearchIdentity(track domain.Track) string {
	return strings.ToLower(strings.Join([]string{
		strings.TrimSpace(track.Artist), strings.TrimSpace(track.Album), strings.TrimSpace(track.Title),
	}, "\x00"))
}

func (h *Handler) canUseClientDiscovery(request *http.Request) bool {
	return h.discovery != nil && authenticatedUser(request.Context()).HasPermission(domain.PermissionSoulseekClient)
}

func (h *Handler) discoveredResult(request *http.Request, id string) (domain.TrackSource, bool) {
	if !h.canUseClientDiscovery(request) {
		return domain.TrackSource{}, false
	}
	return h.discovery.Result(id)
}

func (h *Handler) getScanStatus(writer http.ResponseWriter, request *http.Request, start bool) {
	if h.scans == nil {
		h.writeError(writer, request, http.StatusInternalServerError, 0, "Music scanner is not configured")
		return
	}
	if start {
		h.scans.Start()
	}
	status := h.scans.Status()
	h.write(writer, request, http.StatusOK, response{ScanStatus: &scanStatus{
		Scanning: status.Scanning,
		Count:    status.Count,
	}})
}

func (h *Handler) getArtists(writer http.ResponseWriter, request *http.Request) {
	items, err := h.catalog.Artists(request.Context())
	if err != nil {
		h.writeError(writer, request, http.StatusInternalServerError, 0, "Failed to read the music catalog")
		return
	}
	groups := make(map[string][]artistID3)
	for _, item := range items {
		name := indexName(item.Name)
		groups[name] = append(groups[name], artistID3{
			ID: item.ID, Name: item.Name, AlbumCount: item.AlbumCount,
		})
	}
	names := make([]string, 0, len(groups))
	for name := range groups {
		names = append(names, name)
	}
	sort.Strings(names)
	payload := &artistsID3{IgnoredArticles: "The An A", Indexes: []indexID3{}}
	for _, name := range names {
		payload.Indexes = append(payload.Indexes, indexID3{Name: name, Artists: groups[name]})
	}
	h.write(writer, request, http.StatusOK, response{Artists: payload})
}

func (h *Handler) getGenres(writer http.ResponseWriter, request *http.Request) {
	items, err := h.catalog.Genres(request.Context())
	if err != nil {
		h.writeError(writer, request, http.StatusInternalServerError, 0, "Failed to read the music catalog")
		return
	}
	payload := &genresResponse{Genres: make([]genre, 0, len(items))}
	for _, item := range items {
		payload.Genres = append(payload.Genres, genre{
			Value: item.Name, SongCount: item.SongCount, AlbumCount: item.AlbumCount,
		})
	}
	h.write(writer, request, http.StatusOK, response{Genres: payload})
}

func (h *Handler) getArtist(writer http.ResponseWriter, request *http.Request) {
	id := request.Form.Get("id")
	if id == "" {
		h.writeError(writer, request, http.StatusBadRequest, 10, "Required parameter id is missing")
		return
	}
	artist, err := h.catalog.Artist(request.Context(), id)
	if errors.Is(err, ports.ErrNotFound) {
		h.writeError(writer, request, http.StatusNotFound, 70, "Artist not found")
		return
	}
	if err != nil {
		h.writeError(writer, request, http.StatusInternalServerError, 0, "Failed to read the music catalog")
		return
	}
	albums, err := h.catalog.AlbumsByArtist(request.Context(), id)
	if err != nil {
		h.writeError(writer, request, http.StatusInternalServerError, 0, "Failed to read the music catalog")
		return
	}
	item := &artistID3{ID: id, Name: artist.Name, AlbumCount: len(albums), Albums: []albumID3{}}
	for _, album := range albums {
		item.Albums = append(item.Albums, makeAlbumID3(album))
	}
	h.write(writer, request, http.StatusOK, response{ArtistDetail: item})
}

func (h *Handler) getAlbumList2(writer http.ResponseWriter, request *http.Request) {
	offset, limit, err := pageParameters(request)
	if err != nil {
		h.writeError(writer, request, http.StatusBadRequest, 10, err.Error())
		return
	}
	payload := &albumList2{Albums: []albumID3{}}
	if request.Form.Get("type") == "starred" {
		if request.Form.Has("musicFolderId") && request.Form.Get("musicFolderId") != musicFolderID {
			h.write(writer, request, http.StatusOK, response{AlbumList2: payload})
			return
		}
		if h.annotations == nil {
			h.writeError(writer, request, http.StatusInternalServerError, 0, "Media annotations are not configured")
			return
		}
		starred, err := h.annotations.Starred(request.Context(), requestUsername(request))
		if err != nil {
			h.writeAnnotationError(writer, request, err)
			return
		}
		start := min(offset, len(starred.Albums))
		end := min(start+limit, len(starred.Albums))
		for _, album := range starred.Albums[start:end] {
			payload.Albums = append(payload.Albums, makeAlbumID3(album))
		}
		h.write(writer, request, http.StatusOK, response{AlbumList2: payload})
		return
	}
	query, empty, err := albumListQuery(request, offset, limit)
	if err != nil {
		h.writeError(writer, request, http.StatusBadRequest, 10, err.Error())
		return
	}
	if empty || (request.Form.Has("musicFolderId") && request.Form.Get("musicFolderId") != musicFolderID) {
		h.write(writer, request, http.StatusOK, response{AlbumList2: payload})
		return
	}
	albums, err := h.catalog.Albums(request.Context(), query)
	if err != nil {
		h.writeError(writer, request, http.StatusInternalServerError, 0, "Failed to read the music catalog")
		return
	}
	payload.Albums = make([]albumID3, 0, len(albums))
	for _, album := range albums {
		payload.Albums = append(payload.Albums, makeAlbumID3(album))
	}
	h.write(writer, request, http.StatusOK, response{AlbumList2: payload})
}

func (h *Handler) getAlbumList(writer http.ResponseWriter, request *http.Request) {
	offset, limit, err := pageParameters(request)
	if err != nil {
		h.writeError(writer, request, http.StatusBadRequest, 10, err.Error())
		return
	}
	payload := &albumList{Albums: []child{}}
	if request.Form.Get("type") == "starred" {
		if request.Form.Has("musicFolderId") && request.Form.Get("musicFolderId") != musicFolderID {
			h.write(writer, request, http.StatusOK, response{AlbumList: payload})
			return
		}
		if h.annotations == nil {
			h.writeError(writer, request, http.StatusInternalServerError, 0, "Media annotations are not configured")
			return
		}
		starred, err := h.annotations.Starred(request.Context(), requestUsername(request))
		if err != nil {
			h.writeAnnotationError(writer, request, err)
			return
		}
		start := min(offset, len(starred.Albums))
		end := min(start+limit, len(starred.Albums))
		for _, item := range starred.Albums[start:end] {
			payload.Albums = append(payload.Albums, albumChild(item))
		}
		h.write(writer, request, http.StatusOK, response{AlbumList: payload})
		return
	}
	query, empty, err := albumListQuery(request, offset, limit)
	if err != nil {
		h.writeError(writer, request, http.StatusBadRequest, 10, err.Error())
		return
	}
	if empty || (request.Form.Has("musicFolderId") && request.Form.Get("musicFolderId") != musicFolderID) {
		h.write(writer, request, http.StatusOK, response{AlbumList: payload})
		return
	}
	albums, err := h.catalog.Albums(request.Context(), query)
	if err != nil {
		h.writeError(writer, request, http.StatusInternalServerError, 0, "Failed to read the music catalog")
		return
	}
	for _, item := range albums {
		payload.Albums = append(payload.Albums, albumChild(item))
	}
	h.write(writer, request, http.StatusOK, response{AlbumList: payload})
}

func albumListQuery(request *http.Request, offset, limit int) (ports.AlbumListQuery, bool, error) {
	query := ports.AlbumListQuery{Offset: offset, Limit: limit}
	switch listType := request.Form.Get("type"); listType {
	case "alphabeticalByName":
		query.Order = ports.AlbumOrderName
	case "alphabeticalByArtist":
		query.Order = ports.AlbumOrderArtist
	case "newest":
		query.Order = ports.AlbumOrderNewest
	case "random":
		query.Order = ports.AlbumOrderRandom
	case "byYear":
		fromYear, err := requiredYear(request, "fromYear")
		if err != nil {
			return ports.AlbumListQuery{}, false, err
		}
		toYear, err := requiredYear(request, "toYear")
		if err != nil {
			return ports.AlbumListQuery{}, false, err
		}
		query.FromYear, query.ToYear = fromYear, toYear
		if fromYear > toYear {
			query.Order = ports.AlbumOrderYearDesc
		} else {
			query.Order = ports.AlbumOrderYearAsc
		}
	case "highest", "frequent", "recent":
		return query, true, nil
	case "byGenre":
		query.Genre = strings.TrimSpace(request.Form.Get("genre"))
		if query.Genre == "" {
			return ports.AlbumListQuery{}, false, errors.New("required parameter genre is missing")
		}
	case "":
		return ports.AlbumListQuery{}, false, errors.New("required parameter type is missing")
	default:
		return ports.AlbumListQuery{}, false, fmt.Errorf("unsupported album list type %q", listType)
	}
	return query, false, nil
}

func requiredYear(request *http.Request, name string) (int, error) {
	value := request.Form.Get(name)
	year, err := strconv.Atoi(value)
	if err != nil || year < 0 {
		return 0, fmt.Errorf("parameter %s must be a non-negative integer", name)
	}
	return year, nil
}

func (h *Handler) getAlbum(writer http.ResponseWriter, request *http.Request) {
	id := request.Form.Get("id")
	if id == "" {
		h.writeError(writer, request, http.StatusBadRequest, 10, "Required parameter id is missing")
		return
	}
	tracks, err := h.catalog.TracksByAlbum(request.Context(), id)
	if err != nil {
		h.writeError(writer, request, http.StatusInternalServerError, 0, "Failed to read the music catalog")
		return
	}
	if len(tracks) == 0 {
		h.writeError(writer, request, http.StatusNotFound, 70, "Album not found")
		return
	}
	album := albumFromTracks(tracks)
	album.ID = id
	payload := makeAlbumID3(album)
	payload.Songs = make([]child, 0, len(tracks))
	for _, track := range tracks {
		payload.Songs = append(payload.Songs, trackChildForAlbum(track, id))
	}
	h.write(writer, request, http.StatusOK, response{Album: &payload})
}

func (h *Handler) getSongsByGenre(writer http.ResponseWriter, request *http.Request) {
	genreName := strings.TrimSpace(request.Form.Get("genre"))
	if genreName == "" {
		h.writeError(writer, request, http.StatusBadRequest, 10, "Required parameter genre is missing")
		return
	}
	offset, count, err := songListPageParameters(request)
	if err != nil {
		h.writeError(writer, request, http.StatusBadRequest, 10, err.Error())
		return
	}
	payload := &songs{Songs: []child{}}
	if request.Form.Has("musicFolderId") && request.Form.Get("musicFolderId") != musicFolderID {
		h.write(writer, request, http.StatusOK, response{SongsByGenre: payload})
		return
	}
	tracks, err := h.catalog.TracksByGenre(request.Context(), genreName, offset, count)
	if err != nil {
		h.writeError(writer, request, http.StatusInternalServerError, 0, "Failed to read the music catalog")
		return
	}
	payload.Songs = make([]child, 0, len(tracks))
	for _, track := range tracks {
		payload.Songs = append(payload.Songs, trackChild(track))
	}
	h.write(writer, request, http.StatusOK, response{SongsByGenre: payload})
}

func (h *Handler) getRandomSongs(writer http.ResponseWriter, request *http.Request) {
	query, err := randomTracksQuery(request)
	if err != nil {
		h.writeError(writer, request, http.StatusBadRequest, 10, err.Error())
		return
	}
	payload := &songs{Songs: []child{}}
	if request.Form.Has("musicFolderId") && request.Form.Get("musicFolderId") != musicFolderID {
		h.write(writer, request, http.StatusOK, response{RandomSongs: payload})
		return
	}
	tracks, err := h.catalog.RandomTracks(request.Context(), query)
	if err != nil {
		h.writeError(writer, request, http.StatusInternalServerError, 0, "Failed to read the music catalog")
		return
	}
	payload.Songs = make([]child, 0, len(tracks))
	for _, track := range tracks {
		payload.Songs = append(payload.Songs, trackChild(track))
	}
	h.write(writer, request, http.StatusOK, response{RandomSongs: payload})
}

func (h *Handler) getSong(writer http.ResponseWriter, request *http.Request) {
	id := request.Form.Get("id")
	if id == "" {
		h.writeError(writer, request, http.StatusBadRequest, 10, "Required parameter id is missing")
		return
	}
	track, err := h.catalog.Track(request.Context(), id)
	if errors.Is(err, ports.ErrNotFound) {
		if result, ok := h.discoveredResult(request, id); ok {
			track, err = result.Track, nil
		} else {
			h.writeError(writer, request, http.StatusNotFound, 70, "Song not found")
			return
		}
	}
	if err != nil {
		h.writeError(writer, request, http.StatusInternalServerError, 0, "Failed to read the music catalog")
		return
	}
	song := trackChild(track)
	h.write(writer, request, http.StatusOK, response{Song: &song})
}

func (h *Handler) getIndexes(writer http.ResponseWriter, request *http.Request) {
	artists, err := h.catalog.Artists(request.Context())
	if err != nil {
		h.writeError(writer, request, http.StatusInternalServerError, 0, "Failed to read the music catalog")
		return
	}
	groups := make(map[string][]artist)
	for _, item := range artists {
		name := indexName(item.Name)
		groups[name] = append(groups[name], artist{ID: item.ID, Name: item.Name})
	}
	names := make([]string, 0, len(groups))
	for name := range groups {
		names = append(names, name)
	}
	sort.Strings(names)
	indexes := &indexesResponse{}
	for _, name := range names {
		indexes.Indexes = append(indexes.Indexes, index{Name: name, Artists: groups[name]})
	}
	h.write(writer, request, http.StatusOK, response{Indexes: indexes})
}

func (h *Handler) getMusicDirectory(writer http.ResponseWriter, request *http.Request) {
	id := request.Form.Get("id")
	if id == "" {
		h.writeError(writer, request, http.StatusBadRequest, 10, "Required parameter id is missing")
		return
	}
	directory := &musicDirectory{ID: id}
	switch {
	case id == musicFolderID:
		directory.Name = "Music"
		artists, err := h.catalog.Artists(request.Context())
		if err != nil {
			h.writeError(writer, request, http.StatusInternalServerError, 0, "Failed to read the music catalog")
			return
		}
		for _, item := range artists {
			directory.Children = append(directory.Children, child{
				ID: item.ID, Parent: musicFolderID, Title: item.Name, Artist: item.Name, IsDir: true,
			})
		}
	case strings.HasPrefix(id, "artist_"):
		albums, err := h.catalog.AlbumsByArtist(request.Context(), id)
		if err != nil {
			h.writeError(writer, request, http.StatusInternalServerError, 0, "Failed to read the music catalog")
			return
		}
		if len(albums) == 0 {
			h.writeError(writer, request, http.StatusNotFound, 70, "Directory not found")
			return
		}
		directory.Name = albums[0].Artist
		for _, item := range albums {
			directory.Children = append(directory.Children, albumChild(item))
		}
	case strings.HasPrefix(id, "album_"):
		tracks, err := h.catalog.TracksByAlbum(request.Context(), id)
		if err != nil {
			h.writeError(writer, request, http.StatusInternalServerError, 0, "Failed to read the music catalog")
			return
		}
		if len(tracks) == 0 {
			h.writeError(writer, request, http.StatusNotFound, 70, "Directory not found")
			return
		}
		directory.Name = tracks[0].Album
		for _, item := range tracks {
			directory.Children = append(directory.Children, trackChildForAlbum(item, id))
		}
	default:
		h.writeError(writer, request, http.StatusNotFound, 70, "Directory not found")
		return
	}
	h.write(writer, request, http.StatusOK, response{Directory: directory})
}

func (h *Handler) serveTrack(writer http.ResponseWriter, request *http.Request, download bool) {
	id := request.Form.Get("id")
	if id == "" {
		h.writeError(writer, request, http.StatusBadRequest, 10, "Required parameter id is missing")
		return
	}
	if h.canUseClientDiscovery(request) {
		if _, ok := h.discovery.Result(id); ok {
			if _, err := h.discovery.Add(request.Context(), id); err != nil {
				h.writeError(writer, request, http.StatusInternalServerError, 0, "Failed to prepare the discovered song")
				return
			}
		}
	}
	resolved, err := h.streams.Open(request.Context(), id)
	if errors.Is(err, ports.ErrSourceUnavailable) && h.canUseClientDiscovery(request) {
		if track, trackErr := h.catalog.Track(request.Context(), id); trackErr == nil {
			if refreshErr := h.discovery.Refresh(request.Context(), track); refreshErr == nil {
				resolved, err = h.streams.Open(request.Context(), id)
			}
		}
	}
	if errors.Is(err, ports.ErrNotFound) && h.canUseClientDiscovery(request) {
		if _, addErr := h.discovery.Add(request.Context(), id); addErr == nil {
			resolved, err = h.streams.Open(request.Context(), id)
		} else if !errors.Is(addErr, services.ErrDiscoveryResultNotFound) {
			h.writeError(writer, request, http.StatusInternalServerError, 0, "Failed to add the discovered song")
			return
		}
	}
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			h.writeError(writer, request, http.StatusNotFound, 70, "Song not found")
			return
		}
		if errors.Is(err, ports.ErrSourceUnavailable) {
			h.writeError(writer, request, http.StatusServiceUnavailable, 0, "Song source is not available yet")
			return
		}
		h.writeError(writer, request, http.StatusInternalServerError, 0, "Failed to open the song")
		return
	}
	if h.shouldTranscode(request, resolved) {
		h.serveTranscodedTrack(writer, request, resolved, download)
		return
	}
	defer resolved.Content.Close()
	if resolved.ContentType != "" {
		writer.Header().Set("Content-Type", resolved.ContentType)
	}
	if download {
		writer.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{
			"filename": resolved.Name,
		}))
	}
	http.ServeContent(writer, request, resolved.Name, resolved.ModTime, resolved.Content)
}

func (h *Handler) shouldTranscode(request *http.Request, resolved ports.ResolvedSource) bool {
	if h.transcoder == nil || !strings.EqualFold(strings.TrimSpace(request.Form.Get("format")), "mp3") {
		return false
	}
	extension := strings.TrimPrefix(strings.ToLower(filepath.Ext(resolved.Name)), ".")
	return extension != "mp3" && !strings.EqualFold(resolved.ContentType, "audio/mpeg")
}

func (h *Handler) serveTranscodedTrack(
	writer http.ResponseWriter, request *http.Request, resolved ports.ResolvedSource, download bool,
) {
	bitRate := 0
	if value := strings.TrimSpace(request.Form.Get("maxBitRate")); value != "" {
		var err error
		bitRate, err = strconv.Atoi(value)
		if err != nil || bitRate < 32 || bitRate > 320 {
			_ = resolved.Content.Close()
			h.writeError(writer, request, http.StatusBadRequest, 10,
				"Parameter maxBitRate must be between 32 and 320")
			return
		}
	}
	transcoded, err := h.transcoder.Transcode(request.Context(), resolved, ports.AudioTranscodeOptions{
		TrackID: request.Form.Get("id"), Format: "mp3", BitRate: bitRate,
	})
	if err != nil {
		_ = resolved.Content.Close()
		h.writeError(writer, request, http.StatusInternalServerError, 0, "Failed to transcode the song")
		return
	}
	defer transcoded.Content.Close()
	writer.Header().Set("Content-Type", transcoded.ContentType)
	if download {
		writer.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{
			"filename": transcoded.Name,
		}))
	}
	if seekable, ok := transcoded.Content.(ports.ReadSeekCloser); ok && transcoded.Cached {
		http.ServeContent(writer, request, transcoded.Name, transcoded.ModTime, seekable)
		return
	}
	writer.WriteHeader(http.StatusOK)
	if request.Method != http.MethodHead {
		_, _ = io.Copy(writer, transcoded.Content)
	}
}

func (h *Handler) authenticate(request *http.Request) (domain.User, error) {
	username := request.Form.Get("u")
	providedPassword := request.Form.Get("p")
	if strings.HasPrefix(providedPassword, "enc:") {
		decoded, err := hex.DecodeString(strings.TrimPrefix(providedPassword, "enc:"))
		if err != nil {
			return domain.User{}, ports.ErrAuthenticationFailed
		}
		providedPassword = string(decoded)
	}
	if providedPassword != "" {
		return h.auth.AuthenticatePassword(request.Context(), username, providedPassword)
	}
	salt := request.Form.Get("s")
	token := request.Form.Get("t")
	return h.auth.AuthenticateToken(request.Context(), username, token, salt)
}

func (a fixedAuthenticator) AuthenticatePassword(
	_ context.Context, username, password string,
) (domain.User, error) {
	if subtle.ConstantTimeCompare([]byte(username), []byte(a.username)) != 1 ||
		subtle.ConstantTimeCompare([]byte(password), []byte(a.password)) != 1 {
		return domain.User{}, ports.ErrAuthenticationFailed
	}
	return domain.User{Username: a.username, Role: domain.UserRoleAdmin}, nil
}

func (a fixedAuthenticator) AuthenticateToken(
	_ context.Context, username, token, salt string,
) (domain.User, error) {
	if subtle.ConstantTimeCompare([]byte(username), []byte(a.username)) != 1 || salt == "" || token == "" {
		return domain.User{}, ports.ErrAuthenticationFailed
	}
	expected := fmt.Sprintf("%x", md5.Sum([]byte(a.password+salt)))
	if subtle.ConstantTimeCompare([]byte(strings.ToLower(token)), []byte(expected)) != 1 {
		return domain.User{}, ports.ErrAuthenticationFailed
	}
	return domain.User{Username: a.username, Role: domain.UserRoleAdmin}, nil
}

func authenticatedUser(ctx context.Context) domain.User {
	user, _ := ctx.Value(authenticatedUserKey{}).(domain.User)
	return user
}

func requestUsername(request *http.Request) string {
	return authenticatedUser(request.Context()).Username
}

func (h *Handler) writeError(writer http.ResponseWriter, request *http.Request, status, code int, message string) {
	h.write(writer, request, status, response{Error: &apiError{Code: code, Message: message}})
}

func (h *Handler) write(writer http.ResponseWriter, request *http.Request, status int, payload response) {
	h.decorateAnnotations(request.Context(), &payload)
	payload.XMLNS = "http://subsonic.org/restapi"
	payload.Status = "ok"
	if payload.Error != nil {
		payload.Status = "failed"
	}
	payload.Version = apiVersion
	payload.Type = "peerphonic"
	payload.ServerVersion = serverVersion
	payload.OpenSubsonic = true

	if strings.EqualFold(request.Form.Get("f"), "json") {
		writer.Header().Set("Content-Type", "application/json; charset=utf-8")
		writer.WriteHeader(status)
		_ = json.NewEncoder(writer).Encode(map[string]response{"subsonic-response": payload})
		return
	}
	writer.Header().Set("Content-Type", "application/xml; charset=utf-8")
	writer.WriteHeader(status)
	_, _ = writer.Write([]byte(xml.Header))
	_ = xml.NewEncoder(writer).Encode(payload)
}

func indexName(name string) string {
	for _, value := range strings.TrimSpace(name) {
		if unicode.IsLetter(value) {
			return strings.ToUpper(string(value))
		}
		break
	}
	return "#"
}

func albumChild(item domain.Album) child {
	return child{
		ID: item.ID, Parent: item.ArtistID, Title: item.Name, Album: item.Name,
		Artist: item.Artist, IsDir: true, Year: item.Year, SongCount: item.SongCount,
		Duration: int(item.Duration.Seconds()), CoverArt: item.CoverArtID, Genre: item.Genre,
	}
}

func trackChild(item domain.Track) child {
	return child{
		ID: item.ID, Parent: item.AlbumID, Title: item.Title, Album: item.Album,
		Artist: item.Artist, IsDir: false, Track: item.TrackNumber, Year: item.Year,
		Duration: int(item.Duration.Seconds()), Size: item.Size, BitRate: item.BitRate,
		Suffix: item.Suffix, ContentType: item.ContentType, Type: "music",
		AlbumID: item.AlbumID, ArtistID: item.ArtistID, DiscNumber: item.DiscNumber,
		CoverArt: item.CoverArtID, Genre: item.Genre,
	}
}

func trackChildForAlbum(item domain.Track, albumID string) child {
	result := trackChild(item)
	result.Parent = albumID
	result.AlbumID = albumID
	return result
}

func makeAlbumID3(item domain.Album) albumID3 {
	return albumID3{
		ID: item.ID, Parent: item.ArtistID, Name: item.Name, Title: item.Name,
		Album: item.Name, Artist: item.Artist, ArtistID: item.ArtistID, IsDir: true,
		SongCount: item.SongCount, Duration: int(item.Duration.Seconds()), Year: item.Year,
		CoverArt: item.CoverArtID, Genre: item.Genre,
	}
}

func albumFromTracks(tracks []domain.Track) domain.Album {
	first := tracks[0]
	album := domain.Album{
		ID: first.AlbumID, Name: first.Album, Artist: first.AlbumArtist,
		ArtistID: first.AlbumArtistID, Year: first.Year, SongCount: len(tracks),
		CoverArtID: first.CoverArtID, Genre: first.Genre,
	}
	for _, track := range tracks {
		album.Duration += track.Duration
		if album.Year == 0 && track.Year != 0 {
			album.Year = track.Year
		}
		if album.Genre == "" && track.Genre != "" {
			album.Genre = track.Genre
		}
	}
	return album
}

func pageParameters(request *http.Request) (offset, limit int, err error) {
	limit = 10
	if value := request.Form.Get("size"); value != "" {
		limit, err = strconv.Atoi(value)
		if err != nil || limit < 0 {
			return 0, 0, errors.New("parameter size must be a non-negative integer")
		}
	}
	if limit > 500 {
		limit = 500
	}
	if value := request.Form.Get("offset"); value != "" {
		offset, err = strconv.Atoi(value)
		if err != nil || offset < 0 {
			return 0, 0, errors.New("parameter offset must be a non-negative integer")
		}
	}
	return offset, limit, nil
}

func searchPageParameters(request *http.Request, kind string) (offset, count int, err error) {
	count = 20
	countName := kind + "Count"
	if value := request.Form.Get(countName); value != "" {
		count, err = strconv.Atoi(value)
		if err != nil || count < 0 {
			return 0, 0, fmt.Errorf("parameter %s must be a non-negative integer", countName)
		}
	}
	if count > 500 {
		count = 500
	}
	offsetName := kind + "Offset"
	if value := request.Form.Get(offsetName); value != "" {
		offset, err = strconv.Atoi(value)
		if err != nil || offset < 0 {
			return 0, 0, fmt.Errorf("parameter %s must be a non-negative integer", offsetName)
		}
	}
	return offset, count, nil
}

func songListPageParameters(request *http.Request) (offset, count int, err error) {
	count = 10
	if value := request.Form.Get("count"); value != "" {
		count, err = strconv.Atoi(value)
		if err != nil || count < 0 {
			return 0, 0, errors.New("parameter count must be a non-negative integer")
		}
	}
	if count > 500 {
		count = 500
	}
	if value := request.Form.Get("offset"); value != "" {
		offset, err = strconv.Atoi(value)
		if err != nil || offset < 0 {
			return 0, 0, errors.New("parameter offset must be a non-negative integer")
		}
	}
	return offset, count, nil
}

func randomTracksQuery(request *http.Request) (ports.RandomTracksQuery, error) {
	query := ports.RandomTracksQuery{Limit: 10, Genre: strings.TrimSpace(request.Form.Get("genre"))}
	if value := request.Form.Get("size"); value != "" {
		limit, err := strconv.Atoi(value)
		if err != nil || limit < 0 {
			return ports.RandomTracksQuery{}, errors.New("parameter size must be a non-negative integer")
		}
		query.Limit = min(limit, 500)
	}
	var err error
	query.FromYear, err = optionalYear(request, "fromYear")
	if err != nil {
		return ports.RandomTracksQuery{}, err
	}
	query.ToYear, err = optionalYear(request, "toYear")
	if err != nil {
		return ports.RandomTracksQuery{}, err
	}
	return query, nil
}

func optionalYear(request *http.Request, name string) (int, error) {
	value := request.Form.Get(name)
	if value == "" {
		return 0, nil
	}
	year, err := strconv.Atoi(value)
	if err != nil || year < 0 {
		return 0, fmt.Errorf("parameter %s must be a non-negative integer", name)
	}
	return year, nil
}
