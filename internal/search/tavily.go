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

// tavily is opencode's keyless Tavily endpoint: the public API accepts
// anonymous requests when the keyless access-mode header is set.
const tavilyEndpoint = "https://api.tavily.com/search"

type tavily struct{ client *httpx.Client }

func NewTavily(c *httpx.Client) Engine { return &tavily{client: c} }

func (t *tavily) Name() string { return "tavily" }

type tavilyResponse struct {
	Results []struct {
		Title   string `json:"title"`
		URL     string `json:"url"`
		Content string `json:"content"`
	} `json:"results"`
}

func (t *tavily) Search(ctx context.Context, query string, limit int) ([]model.SearchResult, error) {
	payload, err := json.Marshal(map[string]any{
		"query":        query,
		"search_depth": "basic",
		"max_results":  limit,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tavilyEndpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header = t.client.Headers()
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Tavily-Access-Mode", "keyless")
	resp, err := t.client.Do(req)
	if err != nil {
		return nil, err
	}
	body, err := httpx.ReadBody(resp, 2<<20)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tavily: HTTP %d: %s", resp.StatusCode, truncate(clean(string(body)), 200))
	}
	var parsed tavilyResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("tavily: decode: %w", err)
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
		out = append(out, model.SearchResult{
			Title:       title,
			URL:         r.URL,
			Description: truncate(clean(r.Content), 400),
			Source:      hostOf(r.URL),
			Engine:      t.Name(),
		})
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}
