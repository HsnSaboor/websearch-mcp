package fetch

import (
	"bytes"
	"net/url"
	"strings"

	"github.com/HsnSaboor/websearch-mcp/internal/model"
	md "github.com/JohannesKaufmann/html-to-markdown"
	"github.com/PuerkitoBio/goquery"
	readability "github.com/go-shiori/go-readability"
)

type extracted struct {
	Title    string
	Markdown string
	Links    []model.Link
}

// extractReadable turns an HTML document into clean Markdown. It prefers
// Mozilla-style readability scoring and falls back to the document body when
// readability refuses a page (common for docs and single-page apps).
func extractReadable(raw []byte, baseURL string) extracted {
	base, _ := url.Parse(baseURL)
	out := extracted{}
	content := ""
	if article, err := readability.FromReader(bytes.NewReader(raw), base); err == nil {
		out.Title = strings.TrimSpace(article.Title)
		content = article.Content
	}
	if content == "" || len(strings.TrimSpace(stripTags(content))) < 200 {
		if doc, err := goquery.NewDocumentFromReader(bytes.NewReader(raw)); err == nil {
			doc.Find("script, style, noscript, template, iframe, svg, canvas, nav, footer, aside, form").Remove()
			if out.Title == "" {
				out.Title = strings.TrimSpace(doc.Find("title").First().Text())
			}
			body := doc.Find("body").First()
			if body.Length() == 0 {
				body = doc.Selection
			}
			if html, err := body.Html(); err == nil {
				content = html
			}
		}
	}
	if content == "" {
		return out
	}
	conv := md.NewConverter(baseURL, true, nil)
	if markdown, err := conv.ConvertString(content); err == nil {
		out.Markdown = markdown
	} else {
		out.Markdown = stripTags(content)
	}
	out.Markdown = normalizeMarkdown(out.Markdown)
	out.Links = extractLinks(raw, baseURL)
	return out
}

func normalizeMarkdown(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\u00a0", " ")
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " \t")
	}
	s = strings.Join(lines, "\n")
	for strings.Contains(s, "\n\n\n") {
		s = strings.ReplaceAll(s, "\n\n\n", "\n\n")
	}
	return strings.TrimSpace(s)
}

func stripTags(s string) string {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(s))
	if err != nil {
		return s
	}
	return doc.Text()
}

func parseDoc(raw []byte) (*goquery.Document, error) {
	return goquery.NewDocumentFromReader(bytes.NewReader(raw))
}

func extractLinks(raw []byte, baseURL string) []model.Link {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(raw))
	if err != nil {
		return nil
	}
	base, _ := url.Parse(baseURL)
	seen := map[string]struct{}{}
	var links []model.Link
	doc.Find("a[href]").EachWithBreak(func(_ int, a *goquery.Selection) bool {
		href, _ := a.Attr("href")
		u, err := url.Parse(strings.TrimSpace(href))
		if err != nil {
			return true
		}
		if base != nil {
			u = base.ResolveReference(u)
		}
		if u.Scheme != "http" && u.Scheme != "https" {
			return true
		}
		if hostIsLocal(u.Hostname()) {
			return true
		}
		key := u.String()
		if _, ok := seen[key]; ok {
			return true
		}
		seen[key] = struct{}{}
		links = append(links, model.Link{Text: strings.Join(strings.Fields(a.Text()), " "), Href: key})
		return len(links) < 200
	})
	return links
}
