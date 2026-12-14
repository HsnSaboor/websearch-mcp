package search

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/HsnSaboor/websearch-mcp/internal/httpx"
	"github.com/HsnSaboor/websearch-mcp/internal/model"
	"github.com/PuerkitoBio/goquery"
)

type bing struct{ client *httpx.Client }

func NewBing(c *httpx.Client) Engine { return &bing{client: c} }

func (b *bing) Name() string { return "bing" }

func (b *bing) Search(ctx context.Context, query string, limit int) ([]model.SearchResult, error) {
	u := "https://www.bing.com/search?q=" + url.QueryEscape(query) + "&setlang=en&cc=us&mkt=en-US&ensearch=1&count=" + fmt.Sprint(min(limit*2, 30))
	resp, err := b.client.Get(ctx, u)
	if err != nil {
		return nil, err
	}
	body, err := httpx.ReadBody(resp, 3<<20)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("bing: HTTP %d", resp.StatusCode)
	}
	doc, err := parseHTML(body)
	if err != nil {
		return nil, err
	}
	var out []model.SearchResult
	seen := map[string]struct{}{}
	doc.Find("#b_results li.b_algo, #b_topw li.b_algo").EachWithBreak(func(_ int, s *goquery.Selection) bool {
		if len(out) >= limit {
			return false
		}
		link := s.Find("h2 a").First()
		title := clean(link.Text())
		href, _ := link.Attr("href")
		target := decodeBingURL(href)
		if title == "" || target == "" {
			return true
		}
		if _, ok := seen[target]; ok {
			return true
		}
		seen[target] = struct{}{}
		desc := clean(s.Find(".b_caption p").First().Text())
		if desc == "" {
			desc = clean(s.Find(".b_snippet").First().Text())
		}
		out = append(out, model.SearchResult{
			Title:       title,
			URL:         target,
			Description: desc,
			Source:      hostOf(target),
			Engine:      b.Name(),
		})
		return true
	})
	if len(out) == 0 && strings.Contains(strings.ToLower(string(body)), "captcha") {
		return nil, fmt.Errorf("bing requested a captcha")
	}
	return out, nil
}

func decodeBingURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	if strings.HasSuffix(strings.ToLower(u.Hostname()), "bing.com") && strings.HasPrefix(u.Path, "/ck/a") {
		encoded := u.Query().Get("u")
		if strings.HasPrefix(encoded, "a1") {
			encoded = encoded[2:]
		}
		decoded, err := base64.RawURLEncoding.DecodeString(encoded)
		if err == nil {
			target := strings.TrimSpace(string(decoded))
			if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
				return target
			}
		}
		return ""
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	q := u.Query()
	for _, k := range []string{"utm_source", "utm_medium", "utm_campaign", "ref", "source"} {
		q.Del(k)
	}
	u.RawQuery = q.Encode()
	return u.String()
}
