package search

import (
	"bytes"
	"net/url"
	"strings"

	"github.com/PuerkitoBio/goquery"
)

func parseHTML(data []byte) (*goquery.Document, error) {
	return goquery.NewDocumentFromReader(bytes.NewReader(data))
}

func clean(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "\u00a0", " ")), " ")
}

func firstText(root *goquery.Selection, selectors ...string) string {
	for _, sel := range selectors {
		if node := root.Find(sel).First(); node.Length() > 0 {
			if t := clean(node.Text()); t != "" {
				return t
			}
		}
	}
	return ""
}

func firstAttr(root *goquery.Selection, attr string, selectors ...string) string {
	for _, sel := range selectors {
		if node := root.Find(sel).First(); node.Length() > 0 {
			if v, ok := node.Attr(attr); ok && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
	}
	return ""
}

func absURL(base, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "//") {
		return "https:" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	if u.IsAbs() {
		return u.String()
	}
	if base == "" {
		return raw
	}
	b, err := url.Parse(base)
	if err != nil {
		return raw
	}
	return b.ResolveReference(u).String()
}

func truncate(s string, n int) string {
	if n <= 0 || len(s) <= n {
		return s
	}
	return strings.TrimSpace(s[:n])
}

// appendMeta joins a snippet and its metadata without leaving a dangling
// separator when either side is empty.
func appendMeta(desc, meta string) string {
	meta = clean(meta)
	switch {
	case meta == "":
		return desc
	case desc == "":
		return meta
	default:
		return desc + " | " + meta
	}
}
