// Package httpx centralises HTTP client construction, browser-ish headers and
// bounded body reads so every engine and fetcher behaves the same way.
package httpx

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"time"

	"github.com/HsnSaboor/websearch-mcp/internal/config"
)

const maxErrorBody = 4096

// Client wraps one pooled http.Client. A single client is shared by all
// goroutines in the process (and therefore all MCP sessions when running
// through the daemon), which is the main reason connection setup is cheap.
type Client struct {
	HTTP *http.Client
	UA   string
}

func New(cfg config.Config) *Client {
	jar, _ := cookiejar.New(nil)
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          64,
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ExpectContinueTimeout: time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
	}
	if cfg.ProxyURL != "" {
		if u, err := url.Parse(cfg.ProxyURL); err == nil {
			transport.Proxy = http.ProxyURL(u)
		}
	}
	return &Client{
		HTTP: &http.Client{Transport: transport, Jar: jar},
		UA:   cfg.UserAgent,
	}
}

// Headers returns a fresh browser-like header set. Callers add their own
// Content-Type or Accept values as needed.
func (c *Client) Headers() http.Header {
	h := http.Header{}
	h.Set("User-Agent", c.UA)
	h.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,*/*;q=0.8")
	h.Set("Accept-Language", "en-US,en;q=0.9")
	h.Set("Cache-Control", "no-cache")
	h.Set("Pragma", "no-cache")
	h.Set("Upgrade-Insecure-Requests", "1")
	return h
}

// Do sends req with the shared client. The caller owns resp.Body.
func (c *Client) Do(req *http.Request) (*http.Response, error) {
	return c.HTTP.Do(req)
}

// Get is a convenience for simple GETs with browser headers.
func (c *Client) Get(ctx context.Context, rawURL string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header = c.Headers()
	return c.Do(req)
}

// ReadBody reads at most max bytes and always closes the body.
func ReadBody(resp *http.Response, max int64) ([]byte, error) {
	defer resp.Body.Close()
	if max <= 0 {
		max = 1 << 20
	}
	return io.ReadAll(io.LimitReader(resp.Body, max))
}

// ReadAll closes a response body and returns up to max bytes.
func ReadAll(r io.ReadCloser, max int64) ([]byte, error) {
	defer r.Close()
	if max <= 0 {
		max = 1 << 20
	}
	return io.ReadAll(io.LimitReader(r, max))
}
