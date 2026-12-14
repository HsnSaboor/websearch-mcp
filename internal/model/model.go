// Package model holds the wire-independent data types shared by the search,
// fetch, daemon and MCP layers.
package model

// SearchResult is one web result. The first five fields mirror the shape used
// by open-websearch so existing clients keep working; Engines and Score are
// additive metadata from the ranking step.
type SearchResult struct {
	Title       string   `json:"title"`
	URL         string   `json:"url"`
	Description string   `json:"description"`
	Source      string   `json:"source"`
	Engine      string   `json:"engine"`
	Engines     []string `json:"engines,omitempty"`
	Score       float64  `json:"score,omitempty"`
}

// PartialFailure records an engine that failed without failing the whole
// search.
type PartialFailure struct {
	Engine  string `json:"engine"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// SearchResponse is the aggregate answer to a search request.
type SearchResponse struct {
	Query           string           `json:"query"`
	Engines         []string         `json:"engines"`
	TotalResults    int              `json:"totalResults"`
	Results         []SearchResult   `json:"results"`
	PartialFailures []PartialFailure `json:"partialFailures,omitempty"`
}

// Link is an anchor extracted from a fetched page.
type Link struct {
	Text string `json:"text"`
	Href string `json:"href"`
}

// FetchResponse is readable content pulled from a URL.
type FetchResponse struct {
	URL         string `json:"url"`
	FinalURL    string `json:"finalURL"`
	Title       string `json:"title,omitempty"`
	ContentType string `json:"contentType,omitempty"`
	Content     string `json:"content"`
	Truncated   bool   `json:"truncated,omitempty"`
	Links       []Link `json:"links,omitempty"`
}

// Stats describes the shared backend. It is intentionally tiny: it is useful
// for `websearch-mcp status` and for debugging multi-session setups.
type Stats struct {
	Daemon    bool   `json:"daemon"`
	PID       int    `json:"pid,omitempty"`
	Uptime    string `json:"uptime,omitempty"`
	CacheHits int64  `json:"cacheHits"`
	CacheMiss int64  `json:"cacheMiss"`
	Entries   int    `json:"cacheEntries"`
	Socket    string `json:"socket,omitempty"`
}
