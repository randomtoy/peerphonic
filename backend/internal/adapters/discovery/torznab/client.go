package torznab

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/randomtoy/peerphonic/backend/internal/core/ports"
)

const maxResponse = 2 << 20

type Client struct {
	http       *http.Client
	mu         sync.Mutex
	retryAfter map[string]time.Time
}

func New() *Client {
	// Even a same-host redirect can send a key to another application.
	return &Client{http: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}}
}

type response struct {
	state      ports.DiscoveryState
	reached    bool
	data       []byte
	retryAfter string
}

// Do not propagate transport errors, response descriptions or URLs. All three
// may contain credentials, including when an upstream echoes the request.
func (c *Client) request(ctx context.Context, method, endpoint string, params url.Values) response {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, nil)
	if err != nil {
		return response{state: ports.DiscoveryInvalidResponse}
	}
	req.URL.RawQuery = params.Encode()
	resp, err := c.http.Do(req)
	if err != nil {
		return response{state: transportState(err)}
	}
	defer resp.Body.Close()
	out := response{reached: true, retryAfter: resp.Header.Get("Retry-After")}
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		out.state = ports.DiscoveryDenied
	case http.StatusTooManyRequests:
		out.state = ports.DiscoveryRateLimited
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		out.state = ports.DiscoveryTimeout
	case http.StatusGone:
		out.state = ports.DiscoveryDisabled
	case http.StatusNoContent:
		out.state = ports.DiscoveryAvailable
	case http.StatusOK, http.StatusBadRequest:
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
		if err != nil {
			out.state = transportState(err)
			break
		}
		if len(body) > maxResponse {
			out.state = ports.DiscoveryInvalidResponse
			break
		}
		var fault struct {
			XMLName xml.Name `xml:"error"`
			Code    int      `xml:"code,attr"`
		}
		if xml.Unmarshal(body, &fault) == nil {
			switch fault.Code {
			case 100, 101, 102, 401, 403:
				out.state = ports.DiscoveryDenied
			case 429:
				out.state = ports.DiscoveryRateLimited
			case 410:
				out.state = ports.DiscoveryDisabled
			default:
				out.state = ports.DiscoveryUnavailable
			}
		} else if resp.StatusCode == http.StatusOK {
			out.state, out.data = ports.DiscoveryAvailable, body
		} else {
			out.state = ports.DiscoveryInvalidResponse
		}
	default:
		out.state = ports.DiscoveryUnavailable
	}
	return out
}

func transportState(err error) ports.DiscoveryState {
	if errors.Is(err, context.DeadlineExceeded) {
		return ports.DiscoveryTimeout
	}
	if errors.Is(err, context.Canceled) {
		return ports.DiscoveryUnknown
	}
	return ports.DiscoveryUnavailable
}

func (c *Client) torznab(ctx context.Context, endpoint, key, operation string) response {
	params := url.Values{"apikey": {key}, "t": {operation}}
	if operation == "indexers" {
		params.Set("configured", "true")
	}
	return c.request(ctx, http.MethodGet, endpoint, params)
}

func (c *Client) testTracker(ctx context.Context, base, id string) ports.DiscoveryState {
	// The private Jackett administration endpoint confirms a test with 204.
	result := c.request(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/v2.0/indexers/"+id+"/test", nil)
	if result.state == ports.DiscoveryDenied || (result.state == ports.DiscoveryAvailable && result.data != nil) {
		return ports.DiscoveryUnknown
	}
	return result.state
}
