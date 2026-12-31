package observability

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

type AuditMiddleware struct {
	store  ports.AuditStore
	logger *slog.Logger
	now    func() time.Time
}

func NewAuditMiddleware(store ports.AuditStore, logger *slog.Logger) *AuditMiddleware {
	return &AuditMiddleware{store: store, logger: logger, now: time.Now}
}

func (m *AuditMiddleware) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if !isAuditedMutation(request) {
			next.ServeHTTP(writer, request)
			return
		}
		requestID := strings.TrimSpace(request.Header.Get("X-Request-ID"))
		if importRoute(request) != "" || requestID == "" || len(requestID) > 128 {
			requestID = randomRequestID()
		}
		writer.Header().Set("X-Request-ID", requestID)
		observed := &responseObserver{ResponseWriter: writer}
		next.ServeHTTP(observed, request)
		status := observed.status
		if status == 0 {
			status = http.StatusOK
		}
		actor, _, ok := request.BasicAuth()
		if !ok || strings.TrimSpace(actor) == "" {
			actor = "anonymous"
		}
		remote := request.RemoteAddr
		if host, _, err := net.SplitHostPort(remote); err == nil {
			remote = host
		}
		path := request.URL.Path
		if route := importRoute(request); route != "" {
			path = route
			if status == http.StatusUnauthorized || status == http.StatusTooManyRequests {
				actor = "anonymous"
			}
		}
		entry := domain.AuditEntry{
			OccurredAt: m.now().UTC(), RequestID: requestID, Actor: actor,
			RemoteAddress: remote, Method: request.Method, Path: path, Status: status,
		}
		if err := m.store.AppendAuditEntry(context.WithoutCancel(request.Context()), entry); err != nil {
			m.logger.Error("record administrative audit entry", "error", err, "request_id", requestID)
		}
		m.logger.Info("administrative request", "request_id", requestID, "actor", actor,
			"remote", remote, "method", request.Method, "path", path, "status", status)
	})
}

func isAuditedMutation(request *http.Request) bool {
	if request.URL.Path != "/api/v1" && !strings.HasPrefix(request.URL.Path, "/api/v1/") {
		return false
	}
	switch request.Method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func randomRequestID() string {
	buffer := make([]byte, 12)
	if _, err := rand.Read(buffer); err != nil {
		return time.Now().UTC().Format("20060102T150405.000000000")
	}
	return hex.EncodeToString(buffer)
}

func importRoute(r *http.Request) string {
	for _, prefix := range []string{"/api/v1/imports", "/api/v1/torrents"} {
		if r.URL.Path != prefix && !strings.HasPrefix(r.URL.Path, prefix+"/") {
			continue
		}
		_, route, _ := strings.Cut(r.Pattern, " ")
		if route == prefix || strings.HasPrefix(route, prefix+"/") {
			return route
		}
		return prefix + "/..."
	}
	return ""
}
