package search

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"github.com/HsnSaboor/websearch-mcp/internal/httpx"
	"github.com/HsnSaboor/websearch-mcp/internal/model"
)

type hackerNews struct{ client *httpx.Client }

func NewHackerNews(c *httpx.Client) Engine { return &hackerNews{client: c} }

func (h *hackerNews) Name() string { return "hackernews" }

type hnResponse struct {
	Hits []struct {
		ObjectID    string `json:"objectID"`
		Title       string `json:"title"`
		URL         string `json:"url"`
		Author      string `json:"author"`
		Points      int    `json:"points"`
		StoryText   string `json:"story_text"`
		CommentText string `json:"comment_text"`
	} `json:"hits"`
}

func (h *hackerNews) Search(ctx context.Context, query string, limit int) ([]model.SearchResult, error) {
	endpoint := fmt.Sprintf("https://hn.algolia.com/api/v1/search?query=%s&hitsPerPage=%d", url.QueryEscape(query), limit)
	resp, err := h.client.Get(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	body, err := httpx.ReadBody(resp, 2<<20)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("hackernews: HTTP %d", resp.StatusCode)
	}
	var parsed hnResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("hackernews: decode: %w", err)
	}
	out := make([]model.SearchResult, 0, len(parsed.Hits))
	for _, hit := range parsed.Hits {
		link := hit.URL
		if link == "" {
			link = "https://news.ycombinator.com/item?id=" + hit.ObjectID
		}
		title := clean(hit.Title)
		if title == "" {
			title = link
		}
		desc := clean(stripHTML(hit.StoryText))
		if desc == "" {
			desc = clean(stripHTML(hit.CommentText))
		}
		if desc == "" {
			desc = fmt.Sprintf("%d points by %s", hit.Points, hit.Author)
		}
		out = append(out, model.SearchResult{
			Title:       title,
			URL:         link,
			Description: truncate(desc, 280),
			Source:      hostOf(link),
			Engine:      h.Name(),
		})
	}
	return out, nil
}

func stripHTML(raw string) string {
	if raw == "" {
		return ""
	}
	doc, err := parseHTML([]byte(raw))
	if err != nil {
		return raw
	}
	return doc.Text()
}
