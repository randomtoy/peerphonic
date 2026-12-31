// Package jackett implements the private sidecar's administrative protocol.
// External indexers only use the separate Torznab adapter.
package jackett

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

const (
	indexers    = "/api/v2.0/indexers"
	config      = indexers + "/rutracker/config"
	maxResponse = 2 << 20
)

type Admin struct {
	base string
	http *http.Client
}

func New(base string) *Admin {
	return &Admin{base: strings.TrimRight(base, "/"), http: &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// The private sidecar uses Jackett's local UI session for administration.
// Only retain its session cookie for the immediately following operation.
// Never follow the dashboard redirect or forward a Peerphonic cookie.
func (a *Admin) session(ctx context.Context) (*http.Cookie, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.base+"/UI/Login?cookiesChecked=1", nil)
	if err != nil {
		return nil, ports.ErrSidecarUnavailable
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return nil, transportError(ctx)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusFound {
		for _, cookie := range resp.Cookies() {
			if cookie.Name == "Jackett" && cookie.Value != "" && (!cookie.Secure || req.URL.Scheme == "https") {
				return cookie, nil
			}
		}
		return nil, ports.ErrSidecarDenied
	}
	if resp.StatusCode == http.StatusOK {
		return nil, ports.ErrSidecarDenied
	}
	return nil, statusError(resp.StatusCode)
}

func transportError(ctx context.Context) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return ports.ErrSidecarUnavailable
}

func statusError(status int) error {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusFound:
		return ports.ErrSidecarDenied
	case http.StatusTooManyRequests:
		return ports.ErrSidecarLimited
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return context.DeadlineExceeded
	}
	if status >= 500 {
		return ports.ErrSidecarUnavailable
	}
	return ports.ErrSidecarResponse
}

// Jackett can include the submitted password and stack trace in an error
// response. Never propagate response bodies or transport errors.
func (a *Admin) request(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	cookie, err := a.session(ctx)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, a.base+path, bytes.NewReader(body))
	if err != nil {
		return nil, ports.ErrSidecarUnavailable
	}
	req.AddCookie(cookie)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return nil, transportError(ctx)
	}
	defer resp.Body.Close()
	if method == http.MethodPost && resp.StatusCode == http.StatusNoContent {
		return nil, nil
	}
	configError := path == config && (resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusInternalServerError)
	if !configError && (method != http.MethodGet || resp.StatusCode != http.StatusOK) {
		return nil, statusError(resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return nil, transportError(ctx)
	}
	if len(data) > maxResponse {
		return nil, ports.ErrSidecarResponse
	}
	if configError {
		return nil, setupError(method, resp.StatusCode, data)
	}
	return data, nil
}

// Jackett has no stable error codes. Match only its message, never the
// submitted form or stack trace, and return a fixed error to the caller.
func setupError(method string, status int, data []byte) error {
	var failure struct {
		Result, Error string
		Config        json.RawMessage
	}
	if json.Unmarshal(data, &failure) != nil || failure.Result != "error" {
		return statusError(status)
	}
	message := strings.ToLower(failure.Error)
	switch {
	case strings.Contains(message, "flaresolverr is not configured"):
		return ports.ErrTrackerChallengeRequired
	case strings.Contains(message, "flaresolverr"):
		return ports.ErrTrackerChallengeFailed
	case method == http.MethodPost && len(failure.Config) > 0:
		return ports.ErrTrackerRejected
	default:
		return statusError(status)
	}
}

func (a *Admin) Configured(ctx context.Context) (bool, error) {
	body, err := a.request(ctx, http.MethodGet, indexers+"?configured=true", nil)
	if err != nil {
		return false, err
	}
	var list []struct {
		ID         string
		Configured bool
	}
	if json.Unmarshal(body, &list) != nil || list == nil {
		return false, ports.ErrSidecarResponse
	}
	for _, item := range list {
		if item.ID == "rutracker" {
			return item.Configured, nil
		}
	}
	return false, nil
}

func (a *Admin) Prepare(ctx context.Context) (string, error) {
	// Jackett can swallow its 60s upstream timeout and return a normal
	// form without a CAPTCHA. Stop waiting before accepting that fallback.
	ctx, cancel := context.WithTimeout(ctx, 55*time.Second)
	defer cancel()
	body, err := a.request(ctx, http.MethodGet, config, nil)
	if err != nil {
		return "", err
	}
	// Unrelated fields can contain HTML, hidden settings and old credentials.
	var fields []struct {
		ID, Type string
		Value    json.RawMessage
	}
	if json.Unmarshal(body, &fields) != nil {
		return "", ports.ErrSidecarResponse
	}
	var image string
	var username, password, answer bool
	for _, f := range fields {
		switch f.ID {
		case "username":
			username = f.Type == "inputstring"
		case "password":
			password = f.Type == "inputstring" || f.Type == "password"
		case "captchatext":
			answer = f.Type == "inputstring"
		case "captchaimage":
			if f.Type != "displayimage" || json.Unmarshal(f.Value, &image) != nil {
				return "", ports.ErrSidecarResponse
			}
		}
	}
	if !username || !password {
		return "", ports.ErrSidecarResponse
	}
	if image == "" {
		return "", nil
	}
	prefix, encoded, ok := strings.Cut(image, ",")
	if !answer || !ok || (prefix != "data:image/jpeg;base64" && prefix != "data:image/png;base64" && prefix != "data:image/gif;base64") {
		return "", ports.ErrSidecarResponse
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(raw) > 512<<10 {
		return "", ports.ErrSidecarResponse
	}
	// Jackett labels all challenge images as JPEG, even when the bytes are PNG.
	switch mime := http.DetectContentType(raw); mime {
	case "image/jpeg", "image/png", "image/gif":
		return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(raw), nil
	}
	return "", ports.ErrSidecarResponse
}

func (a *Admin) Configure(ctx context.Context, username, password, captchaText string) error {
	// Jackett interprets this form value as a request to keep the previous
	// account's password. Peerphonic always requires fresh credentials.
	if password == "|||%%PREVJACKPASSWD%%|||" {
		return ports.ErrTrackerRejected
	}
	// Omitted fields keep their sidecar values. RuTracker's ApplyConfiguration
	// requests an indexer test, so 204 confirms both login and testing.
	body, err := json.Marshal([]map[string]string{
		{"id": "username", "value": username},
		{"id": "password", "value": password},
		{"id": "captchatext", "value": captchaText},
	})
	if err != nil {
		return ports.ErrSidecarResponse
	}
	_, err = a.request(ctx, http.MethodPost, config, body)
	return err
}

var safeID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)

func (a *Admin) Test(ctx context.Context, id string) ports.DiscoveryState {
	if !safeID.MatchString(id) {
		return ports.DiscoveryInvalidResponse
	}
	_, err := a.request(ctx, http.MethodPost, indexers+"/"+id+"/test", nil)
	switch {
	case err == nil:
		return ports.DiscoveryAvailable
	case errors.Is(err, ports.ErrSidecarDenied), errors.Is(err, context.Canceled):
		return ports.DiscoveryUnknown
	case errors.Is(err, ports.ErrSidecarLimited):
		return ports.DiscoveryRateLimited
	case errors.Is(err, context.DeadlineExceeded):
		return ports.DiscoveryTimeout
	case errors.Is(err, ports.ErrSidecarResponse):
		return ports.DiscoveryInvalidResponse
	default:
		return ports.DiscoveryUnavailable
	}
}
