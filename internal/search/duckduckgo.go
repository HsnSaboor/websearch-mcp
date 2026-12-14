package search

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/HsnSaboor/websearch-mcp/internal/httpx"
	"github.com/HsnSaboor/websearch-mcp/internal/model"
	"github.com/PuerkitoBio/goquery"
)

type duckDuckGo struct{ client *httpx.Client }

func NewDuckDuckGo(c *httpx.Client) Engine { return &duckDuckGo{client: c} }

func (d *duckDuckGo) Name() string { return "duckduckgo" }

func (d *duckDuckGo) Search(ctx context.Context, query string, limit int) ([]model.SearchResult, error) {
	res, err := d.html(ctx, query, limit)
	if err == nil && len(res) > 0 {
		return res, nil
	}
	lite, liteErr := d.lite(ctx, query, limit)
	if liteErr == nil && len(lite) > 0 {
		return lite, nil
	}
	if err != nil {
		return nil, err
	}
	if liteErr != nil {
		return nil, liteErr
	}
	return nil, fmt.Errorf("duckduckgo returned no results")
}

func (d *duckDuckGo) html(ctx context.Context, query string, limit int) ([]model.SearchResult, error) {
	form := url.Values{"q": {query}, "kl": {"us-en"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://html.duckduckgo.com/html/", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header = d.client.Headers()
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := d.client.Do(req)
	if err != nil {
		return nil, err
	}
	body, err := httpx.ReadBody(resp, 2<<20)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("duckduckgo html: HTTP %d", resp.StatusCode)
	}
	doc, err := parseHTML(body)
	if err != nil {
		return nil, err
	}
	var out []model.SearchResult
	doc.Find("div.result, div.web-result").EachWithBreak(func(_ int, s *goquery.Selection) bool {
		if len(out) >= limit {
			return false
		}
		class, _ := s.Attr("class")
		if strings.Contains(class, "result--ad") {
			return true
		}
		title := clean(s.Find("a.result__a").First().Text())
		href, _ := s.Find("a.result__a").First().Attr("href")
		if title == "" {
			title = clean(s.Find("h2").First().Text())
		}
		if href == "" {
			href, _ = s.Find("h2 a").First().Attr("href")
		}
		link := decodeDDG(href)
		if title == "" || link == "" {
			return true
		}
		snippet := clean(s.Find(".result__snippet").First().Text())
		out = append(out, model.SearchResult{
			Title:       title,
			URL:         link,
			Description: snippet,
			Source:      hostOf(link),
			Engine:      d.Name(),
		})
		return true
	})
	if len(out) == 0 && strings.Contains(strings.ToLower(string(body)), "anomaly") {
		return nil, fmt.Errorf("duckduckgo requested a bot challenge")
	}
	return out, nil
}

func (d *duckDuckGo) lite(ctx context.Context, query string, limit int) ([]model.SearchResult, error) {
	endpoint := "https://lite.duckduckgo.com/lite/?q=" + url.QueryEscape(query)
	resp, err := d.client.Get(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	body, err := httpx.ReadBody(resp, 2<<20)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("duckduckgo lite: HTTP %d", resp.StatusCode)
	}
	doc, err := parseHTML(body)
	if err != nil {
		return nil, err
	}
	var out []model.SearchResult
	doc.Find("a.result-link").EachWithBreak(func(_ int, s *goquery.Selection) bool {
		if len(out) >= limit {
			return false
		}
		title := clean(s.Text())
		href, _ := s.Attr("href")
		link := decodeDDG(href)
		if title == "" || link == "" {
			return true
		}
		row := s.Closest("tr")
		snippet := clean(row.NextAll().Find("td.result-snippet").First().Text())
		out = append(out, model.SearchResult{
			Title:       title,
			URL:         link,
			Description: snippet,
			Source:      hostOf(link),
			Engine:      d.Name(),
		})
		return true
	})
	return out, nil
}

func decodeDDG(href string) string {
	href = strings.TrimSpace(href)
	if href == "" {
		return ""
	}
	if strings.HasPrefix(href, "//") {
		href = "https:" + href
	}
	u, err := url.Parse(href)
	if err != nil {
		return ""
	}
	if strings.Contains(u.Hostname(), "duckduckgo.com") {
		if target := u.Query().Get("uddg"); target != "" {
			return target
		}
	}
	if u.Scheme == "http" || u.Scheme == "https" {
		return u.String()
	}
	return ""
}
