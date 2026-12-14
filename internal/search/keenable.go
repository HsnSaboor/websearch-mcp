package search

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/HsnSaboor/websearch-mcp/internal/httpx"
	"github.com/HsnSaboor/websearch-mcp/internal/model"
)

// Keenable is open-websearch's keyless public search API. It is fast, needs no
// account and returns clean snippets, so it earns a place in the default set.
const keenableEndpoint = "https://api.keenable.ai/v1/search/public"

type keenable struct{ client *httpx.Client }

func NewKeenable(c *httpx.Client) Engine { return &keenable{client: c} }

func (k *keenable) Name() string { return "keenable" }

type keenableResponse struct {
	Results []struct {
		Title       string `json:"title"`
		URL         string `json:"url"`
		Description string `json:"description"`
		Snippet     string `json:"snippet"`
		PublishedAt string `json:"published_at"`
	} `json:"results"`
}

func (k *keenable) Search(ctx context.Context, query string, limit int) ([]model.SearchResult, error) {
	payload, err := json.Marshal(map[string]any{"query": query, "max_results": limit})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, keenableEndpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header = k.client.Headers()
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Keenable-Title", "websearch-mcp")
	resp, err := k.client.Do(req)
	if err != nil {
		return nil, err
	}
	body, err := httpx.ReadBody(resp, 2<<20)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("keenable: HTTP %d: %s", resp.StatusCode, truncate(clean(string(body)), 200))
	}
	var parsed keenableResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("keenable: decode: %w", err)
	}
	out := make([]model.SearchResult, 0, len(parsed.Results))
	for _, r := range parsed.Results {
		if r.URL == "" {
			continue
		}
		title := clean(r.Title)
		if title == "" {
			title = r.URL
		}
		desc := clean(r.Snippet)
		if desc == "" {
			desc = clean(r.Description)
		}
		desc = appendMeta(desc, r.PublishedAt)
		out = append(out, model.SearchResult{
			Title:       title,
			URL:         r.URL,
			Description: truncate(desc, 400),
			Source:      hostOf(r.URL),
			Engine:      k.Name(),
		})
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}
