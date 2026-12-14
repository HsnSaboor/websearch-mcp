package search

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/HsnSaboor/websearch-mcp/internal/httpx"
	"github.com/HsnSaboor/websearch-mcp/internal/model"
	"github.com/PuerkitoBio/goquery"
)

type brave struct{ client *httpx.Client }

func NewBrave(c *httpx.Client) Engine { return &brave{client: c} }

func (b *brave) Name() string { return "brave" }

func (b *brave) Search(ctx context.Context, query string, limit int) ([]model.SearchResult, error) {
	u := "https://search.brave.com/search?q=" + url.QueryEscape(query) + "&source=web"
	resp, err := b.client.Get(ctx, u)
	if err != nil {
		return nil, err
	}
	body, err := httpx.ReadBody(resp, 3<<20)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("brave: HTTP %d", resp.StatusCode)
	}
	doc, err := parseHTML(body)
	if err != nil {
		return nil, err
	}
	var out []model.SearchResult
	seen := map[string]struct{}{}
	doc.Find("#results .snippet").EachWithBreak(func(_ int, s *goquery.Selection) bool {
		if len(out) >= limit {
			return false
		}
		content := s.Find(".result-content").First()
		if content.Length() == 0 {
			return true
		}
		link := content.Find("> a").First()
		if link.Length() == 0 {
			link = content.Find("a").First()
		}
		href, _ := link.Attr("href")
		target := absURL("https://search.brave.com", href)
		title := clean(link.Find(".search-snippet-title").First().Text())
		if title == "" {
			title = clean(link.Text())
		}
		if title == "" || target == "" {
			return true
		}
		if _, ok := seen[target]; ok {
			return true
		}
		seen[target] = struct{}{}
		out = append(out, model.SearchResult{
			Title:       title,
			URL:         target,
			Description: truncate(clean(content.Find(".generic-snippet").First().Text()), 400),
			Source:      hostOf(target),
			Engine:      b.Name(),
		})
		return true
	})
	if len(out) == 0 {
		return nil, fmt.Errorf("brave returned no results")
	}
	return out, nil
}
