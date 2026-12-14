// Package service defines the operation contract shared by the in-process
// backend and the daemon client, plus the wire envelope used between them.
package service

import (
	"context"
	"encoding/json"

	"github.com/HsnSaboor/websearch-mcp/internal/model"
)

// Method names on the daemon socket.
const (
	MethodSearch  = "search"
	MethodFetch   = "fetch"
	MethodGithub  = "fetch_github_readme"
	MethodArticle = "fetch_article"
	MethodStats   = "stats"
	MethodPing    = "ping"
	MethodStop    = "stop"
)

// SearchParams mirrors the MCP search tool arguments.
type SearchParams struct {
	Query   string   `json:"query"`
	Limit   int      `json:"limit,omitempty"`
	Engines []string `json:"engines,omitempty"`
}

// FetchParams mirrors the MCP web fetch tool arguments.
type FetchParams struct {
	URL          string `json:"url"`
	MaxChars     int    `json:"maxChars,omitempty"`
	IncludeLinks bool   `json:"includeLinks,omitempty"`
	Readability  bool   `json:"readability,omitempty"`
}

// URLParams is used by the GitHub README tool.
type URLParams struct {
	URL string `json:"url"`
}

// ArticleParams is used by site-specific article tools.
type ArticleParams struct {
	Kind string `json:"kind"`
	URL  string `json:"url"`
}

// Service is implemented by Backend (direct) and daemon.Client (shared).
type Service interface {
	Search(ctx context.Context, p SearchParams) (model.SearchResponse, error)
	Fetch(ctx context.Context, p FetchParams) (model.FetchResponse, error)
	GithubReadme(ctx context.Context, p URLParams) (string, error)
	Article(ctx context.Context, p ArticleParams) (string, error)
	Stats(ctx context.Context) (model.Stats, error)
	Engines() []string
}

// Request is one daemon RPC call.
type Request struct {
	ID     int64           `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

// Response is one daemon RPC reply.
type Response struct {
	ID     int64           `json:"id"`
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *Error          `json:"error,omitempty"`
}

// Error is a daemon-side failure.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
