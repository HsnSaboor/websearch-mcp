// Package fetch retrieves web pages and articles with SSRF protection,
// bounded downloads and readability-based Markdown extraction.
package fetch

import (
	"context"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/HsnSaboor/websearch-mcp/internal/config"
	"github.com/HsnSaboor/websearch-mcp/internal/httpx"
	"github.com/HsnSaboor/websearch-mcp/internal/model"
)

// Options controls a single web fetch.
type Options struct {
	MaxChars     int
	IncludeLinks bool
	Readability  bool
}

// Fetcher owns the safe HTTP client used for all user-supplied URLs.
type Fetcher struct {
	cfg    config.Config
	client *httpx.Client
}

func New(cfg config.Config) *Fetcher {
	c := httpx.New(cfg)
	if tr, ok := c.HTTP.Transport.(*http.Transport); ok {
		tr.DialContext = safeDialContext
	}
	c.HTTP.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return fmt.Errorf("too many redirects")
		}
		_, err := validateURL(req.Context(), req.URL.String(), true)
		return err
	}
	return &Fetcher{cfg: cfg, client: c}
}

// Web fetches a public URL and returns readable content.
func (f *Fetcher) Web(ctx context.Context, rawURL string, opts Options) (model.FetchResponse, error) {
	if _, err := validateURL(ctx, rawURL, true); err != nil {
		return model.FetchResponse{}, err
	}
	maxChars := opts.MaxChars
	if maxChars <= 0 {
		maxChars = f.cfg.DefaultMaxChars
	}
	if maxChars < 1000 {
		maxChars = 1000
	}
	if maxChars > f.cfg.MaxMaxChars {
		maxChars = f.cfg.MaxMaxChars
	}

	ctx, cancel := context.WithTimeout(ctx, f.cfg.FetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return model.FetchResponse{}, err
	}
	req.Header = f.client.Headers()
	req.Header.Set("Accept", "text/markdown,text/plain,text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	resp, err := f.client.Do(req)
	if err != nil {
		return model.FetchResponse{}, err
	}
	body, err := httpx.ReadBody(resp, f.cfg.FetchMaxBytes+1)
	if err != nil {
		return model.FetchResponse{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return model.FetchResponse{}, fmt.Errorf("fetch: HTTP %d", resp.StatusCode)
	}
	if int64(len(body)) > f.cfg.FetchMaxBytes {
		body = body[:f.cfg.FetchMaxBytes]
	}
	contentType := resp.Header.Get("Content-Type")
	if contentType == "" && len(body) > 0 {
		contentType = http.DetectContentType(body)
	}
	mediaType, _, _ := mime.ParseMediaType(contentType)

	out := model.FetchResponse{
		URL:         rawURL,
		FinalURL:    resp.Request.URL.String(),
		ContentType: mediaType,
	}
	switch {
	case strings.Contains(mediaType, "html") || mediaType == "application/xhtml+xml":
		extracted := extractReadable(body, out.FinalURL)
		out.Title = extracted.Title
		if opts.Readability {
			out.Content = extracted.Markdown
		} else {
			out.Content = plainText(body)
		}
		if opts.IncludeLinks {
			out.Links = extracted.Links
		}
	case strings.HasPrefix(mediaType, "text/") || strings.Contains(mediaType, "json") ||
		strings.Contains(mediaType, "xml") || mediaType == "application/javascript":
		out.Content = string(body)
	default:
		return out, fmt.Errorf("unsupported content type %q", mediaType)
	}
	out.Content, out.Truncated = truncateChars(out.Content, maxChars)
	if strings.TrimSpace(out.Content) == "" {
		return out, fmt.Errorf("no readable content found")
	}
	return out, nil
}

func plainText(raw []byte) string {
	doc, err := parseDoc(raw)
	if err != nil {
		return string(raw)
	}
	doc.Find("script, style, noscript, template, iframe, svg, canvas").Remove()
	return strings.Join(strings.Fields(doc.Text()), " ")
}

// truncateChars cuts on a rune boundary so the result is always valid UTF-8.
func truncateChars(s string, max int) (string, bool) {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s, false
	}
	runes := []rune(s)
	return strings.TrimSpace(string(runes[:max])), true
}

func hostAllowed(u *url.URL, host string) bool {
	return strings.EqualFold(u.Hostname(), host)
}
