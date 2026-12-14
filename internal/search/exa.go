package search

import (
	"context"
	"fmt"
	"strings"

	"github.com/HsnSaboor/websearch-mcp/internal/httpx"
	"github.com/HsnSaboor/websearch-mcp/internal/model"
)

type exa struct{ client *httpx.Client }

func NewExa(c *httpx.Client) Engine { return &exa{client: c} }

func (e *exa) Name() string { return "exa" }

// Exa's keyless MCP endpoint is the same free stateless surface opencode uses.
const exaMCPEndpoint = "https://mcp.exa.ai/mcp"

func (e *exa) Search(ctx context.Context, query string, limit int) ([]model.SearchResult, error) {
	raw, err := callMCPTool(ctx, e.client, exaMCPEndpoint, "web_search_exa", map[string]any{
		"query":      query,
		"numResults": limit,
	}, nil)
	if err != nil {
		return nil, err
	}
	text, err := decodeMCPToolText(raw)
	if err != nil {
		return nil, err
	}
	return parseExaText(text, limit), nil
}

func parseExaText(text string, limit int) []model.SearchResult {
	blocks := strings.Split(text, "\n\n---\n\n")
	out := make([]model.SearchResult, 0, len(blocks))
	for _, block := range blocks {
		if len(out) >= limit {
			break
		}
		var title, link, published, author string
		var body strings.Builder
		inBody := false
		for _, line := range strings.Split(block, "\n") {
			switch {
			case strings.HasPrefix(line, "Title:"):
				title = strings.TrimSpace(strings.TrimPrefix(line, "Title:"))
			case strings.HasPrefix(line, "URL:"):
				link = strings.TrimSpace(strings.TrimPrefix(line, "URL:"))
			case strings.HasPrefix(line, "Published:"):
				published = strings.TrimSpace(strings.TrimPrefix(line, "Published:"))
			case strings.HasPrefix(line, "Author:"):
				author = strings.TrimSpace(strings.TrimPrefix(line, "Author:"))
			case strings.HasPrefix(line, "Highlights:"), strings.HasPrefix(line, "Text:"):
				inBody = true
			default:
				if inBody {
					body.WriteString(line)
					body.WriteByte('\n')
				}
			}
		}
		if link == "" {
			continue
		}
		if title == "" {
			title = link
		}
		desc := clean(body.String())
		if desc == "" {
			desc = clean(fmt.Sprintf("%s %s", author, published))
		}
		out = append(out, model.SearchResult{
			Title:       title,
			URL:         link,
			Description: truncate(desc, 320),
			Source:      hostOf(link),
			Engine:      "exa",
		})
	}
	return out
}
