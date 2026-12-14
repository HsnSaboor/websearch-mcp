package fetch

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/HsnSaboor/websearch-mcp/internal/httpx"
	md "github.com/JohannesKaufmann/html-to-markdown"
	"github.com/PuerkitoBio/goquery"
)

// ArticleKind identifies a site-specific article extractor.
type ArticleKind string

const (
	ArticleCSDN    ArticleKind = "csdn"
	ArticleJuejin  ArticleKind = "juejin"
	ArticleLinuxDo ArticleKind = "linuxdo"
)

// Article fetches a site-specific article and returns Markdown text.
func (f *Fetcher) Article(ctx context.Context, kind ArticleKind, rawURL string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "", fmt.Errorf("invalid URL")
	}
	switch kind {
	case ArticleCSDN:
		if !strings.EqualFold(u.Hostname(), "blog.csdn.net") || !strings.Contains(u.Path, "/article/details/") {
			return "", fmt.Errorf("URL must be a blog.csdn.net article URL")
		}
	case ArticleJuejin:
		if !strings.EqualFold(u.Hostname(), "juejin.cn") || !strings.Contains(u.Path, "/post/") {
			return "", fmt.Errorf("URL must be a juejin.cn post URL")
		}
	case ArticleLinuxDo:
		if !strings.EqualFold(u.Hostname(), "linux.do") || !strings.HasSuffix(u.Path, ".json") {
			return "", fmt.Errorf("URL must be a linux.do .json post URL")
		}
	default:
		return "", fmt.Errorf("unsupported article type %q", kind)
	}

	ctx, cancel := context.WithTimeout(ctx, f.cfg.FetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header = f.client.Headers()
	resp, err := f.client.Do(req)
	if err != nil {
		return "", err
	}
	body, err := httpx.ReadBody(resp, f.cfg.FetchMaxBytes)
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("fetch article: HTTP %d", resp.StatusCode)
	}
	if kind == ArticleLinuxDo {
		return linuxDoJSON(body)
	}
	return htmlArticle(body, u.String(), kind)
}

func linuxDoJSON(raw []byte) (string, error) {
	var payload struct {
		PostStream struct {
			Posts []struct {
				Cooked string `json:"cooked"`
			} `json:"posts"`
		} `json:"post_stream"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return "", fmt.Errorf("decode linux.do post: %w", err)
	}
	if len(payload.PostStream.Posts) == 0 || strings.TrimSpace(payload.PostStream.Posts[0].Cooked) == "" {
		return "", fmt.Errorf("linux.do post has no content")
	}
	conv := md.NewConverter("https://linux.do", true, nil)
	out, err := conv.ConvertString(payload.PostStream.Posts[0].Cooked)
	if err != nil {
		return stripTags(payload.PostStream.Posts[0].Cooked), nil
	}
	return normalizeMarkdown(out), nil
}

func htmlArticle(raw []byte, baseURL string, kind ArticleKind) (string, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	doc.Find("script, style, noscript, template, iframe").Remove()
	selectors := map[ArticleKind][]string{
		ArticleCSDN:   {"#content_views", "article.baidu_pl", ".article_content"},
		ArticleJuejin: {".article-content", "#article-root", "article"},
	}
	var node *goquery.Selection
	for _, sel := range selectors[kind] {
		if s := doc.Find(sel).First(); s.Length() > 0 && len(strings.TrimSpace(s.Text())) > 120 {
			node = s
			break
		}
	}
	conv := md.NewConverter(baseURL, true, nil)
	if node != nil {
		if html, err := node.Html(); err == nil {
			if out, err := conv.ConvertString(html); err == nil {
				return normalizeMarkdown(out), nil
			}
		}
	}
	extracted := extractReadable(raw, baseURL)
	if extracted.Markdown == "" {
		return "", fmt.Errorf("no readable article content found")
	}
	return extracted.Markdown, nil
}
