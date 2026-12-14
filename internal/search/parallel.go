package search

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/HsnSaboor/websearch-mcp/internal/httpx"
	"github.com/HsnSaboor/websearch-mcp/internal/model"
)

// parallel is opencode's keyless Parallel search endpoint. It answers a
// stateless MCP tools/call, so no session or API key is needed.
const parallelMCPEndpoint = "https://search.parallel.ai/mcp"

type parallel struct{ client *httpx.Client }

func NewParallel(c *httpx.Client) Engine { return &parallel{client: c} }

func (p *parallel) Name() string { return "parallel" }

func (p *parallel) Search(ctx context.Context, query string, limit int) ([]model.SearchResult, error) {
	raw, err := callMCPTool(ctx, p.client, parallelMCPEndpoint, "web_search", map[string]any{
		"objective":      query,
		"search_queries": []string{query},
	}, nil)
	if err != nil {
		return nil, err
	}
	text, err := decodeMCPToolText(raw)
	if err != nil {
		return nil, err
	}
	return parseParallelText(text, limit)
}

func parseParallelText(text string, limit int) ([]model.SearchResult, error) {
	var payload struct {
		Results []struct {
			URL         string   `json:"url"`
			Title       string   `json:"title"`
			PublishDate string   `json:"publish_date"`
			Excerpts    []string `json:"excerpts"`
		} `json:"results"`
	}
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		return nil, fmt.Errorf("parallel: decode: %w", err)
	}
	out := make([]model.SearchResult, 0, len(payload.Results))
	for _, r := range payload.Results {
		if r.URL == "" {
			continue
		}
		title := clean(r.Title)
		if title == "" {
			title = r.URL
		}
		desc := clean(joinExcerpts(r.Excerpts))
		if r.PublishDate != "" {
			desc = clean(desc + " | " + r.PublishDate)
		}
		out = append(out, model.SearchResult{
			Title:       title,
			URL:         r.URL,
			Description: truncate(desc, 400),
			Source:      hostOf(r.URL),
			Engine:      "parallel",
		})
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func joinExcerpts(parts []string) string {
	out := ""
	for _, p := range parts {
		if p = clean(p); p == "" {
			continue
		}
		if out != "" {
			out += " … "
		}
		out += p
	}
	return out
}
