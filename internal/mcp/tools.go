package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/HsnSaboor/websearch-mcp/internal/config"
	"github.com/HsnSaboor/websearch-mcp/internal/service"
)

type toolHandler func(ctx context.Context, args json.RawMessage) (CallToolResult, error)

type registeredTool struct {
	Tool
	handle toolHandler
}

type toolRegistry struct {
	cfg     config.Config
	svc     service.Service
	tools   []registeredTool
	byName  map[string]int
	engines []string
}

func newToolRegistry(cfg config.Config, svc service.Service, engines []string) *toolRegistry {
	r := &toolRegistry{cfg: cfg, svc: svc, byName: map[string]int{}, engines: engines}
	search := r.searchTool()
	r.add(search)
	r.alias("search", search.Name)
	r.alias("websearch", search.Name)
	web := r.webFetchTool()
	r.add(web)
	r.alias("webfetch", web.Name)
	r.alias("fetchWebContent", web.Name)
	github := r.githubTool()
	r.add(github)
	r.alias("fetchGithubReadme", github.Name)
	r.add(r.articleTool("csdn", "fetchCsdnArticle", "Fetch full article content from a CSDN post URL", "MCP_TOOL_FETCH_CSDN_NAME"))
	r.add(r.articleTool("juejin", "fetchJuejinArticle", "Fetch full article content from a Juejin (掘金) post URL", "MCP_TOOL_FETCH_JUEJIN_NAME"))
	r.add(r.articleTool("linuxdo", "fetchLinuxDoArticle", "Fetch full article content from a linux.do post URL (the .json form)", "MCP_TOOL_FETCH_LINUXDO_NAME"))
	return r
}

func (r *toolRegistry) alias(from, to string) {
	if from == "" || to == "" || from == to {
		return
	}
	idx, ok := r.byName[to]
	if !ok {
		return
	}
	if _, exists := r.byName[from]; !exists {
		r.byName[from] = idx
	}
}

func (r *toolRegistry) add(t registeredTool) {
	if t.Name == "" {
		return
	}
	r.byName[t.Name] = len(r.tools)
	r.tools = append(r.tools, t)
}

func (r *toolRegistry) Tools() []Tool {
	out := make([]Tool, 0, len(r.tools))
	for _, t := range r.tools {
		out = append(out, t.Tool)
	}
	return out
}

func (r *toolRegistry) Call(ctx context.Context, name string, args json.RawMessage) (CallToolResult, error) {
	idx, ok := r.byName[name]
	if !ok {
		return CallToolResult{}, fmt.Errorf("unknown tool %q", name)
	}
	res, err := r.tools[idx].handle(ctx, args)
	if err != nil {
		return errorResult(err.Error()), nil
	}
	if res.ResultType == "" {
		res.ResultType = "complete"
	}
	return res, nil
}

func (r *toolRegistry) searchTool() registeredTool {
	name := envToolName("MCP_TOOL_SEARCH_NAME", "search")
	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"query": map[string]any{
				"type":        "string",
				"description": "Search query.",
			},
			"limit": map[string]any{
				"type":        "integer",
				"minimum":     1,
				"maximum":     r.cfg.MaxLimit,
				"default":     r.cfg.DefaultLimit,
				"description": "Maximum number of fused results.",
			},
			"engines": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string", "enum": r.engines},
				"description": "Engines to query. Defaults to " + strings.Join(r.cfg.Engines, ", ") + ". Engines run in parallel and results are fused.",
			},
		},
		"required":             []string{"query"},
		"additionalProperties": false,
	}
	return registeredTool{
		Tool: Tool{
			Name:        name,
			Title:       "Web Search",
			Description: "Search the web across multiple keyless engines (" + strings.Join(r.engines, ", ") + "). Engines run in parallel; results are deduplicated and rank-fused. No API key required.",
			InputSchema: schema,
			Annotations: map[string]any{"readOnlyHint": true, "openWorldHint": true},
		},
		handle: func(ctx context.Context, args json.RawMessage) (CallToolResult, error) {
			var p service.SearchParams
			if err := json.Unmarshal(args, &p); err != nil {
				return CallToolResult{}, fmt.Errorf("invalid arguments: %w", err)
			}
			if strings.TrimSpace(p.Query) == "" {
				return CallToolResult{}, fmt.Errorf("query must not be empty")
			}
			res, err := r.svc.Search(ctx, p)
			if err != nil {
				return CallToolResult{}, err
			}
			return structuredResult(res), nil
		},
	}
}

func (r *toolRegistry) webFetchTool() registeredTool {
	name := envToolName("MCP_TOOL_FETCH_WEB_NAME", "webfetch")
	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"url": map[string]any{"type": "string", "description": "Public HTTP(S) URL."},
			"maxChars": map[string]any{
				"type": "integer", "minimum": 1000, "maximum": r.cfg.MaxMaxChars,
				"default": r.cfg.DefaultMaxChars, "description": "Maximum characters of extracted content.",
			},
			"includeLinks": map[string]any{
				"type": "boolean", "default": false, "description": "Also return the page's outbound links.",
			},
			"readability": map[string]any{
				"type": "boolean", "default": true, "description": "Extract main-content Markdown (true) or plain text (false).",
			},
		},
		"required":             []string{"url"},
		"additionalProperties": false,
	}
	return registeredTool{
		Tool: Tool{
			Name:        name,
			Title:       "Web Fetch",
			Description: "Fetch a public HTTP(S) URL, extract readable Markdown, block private/local targets, and bound the download size. Also accepts the open-websearch name fetchWebContent.",
			InputSchema: schema,
			Annotations: map[string]any{"readOnlyHint": true, "openWorldHint": true},
		},
		handle: func(ctx context.Context, args json.RawMessage) (CallToolResult, error) {
			var a struct {
				URL          string `json:"url"`
				MaxChars     int    `json:"maxChars"`
				IncludeLinks bool   `json:"includeLinks"`
				Readability  *bool  `json:"readability"`
			}
			if err := json.Unmarshal(args, &a); err != nil {
				return CallToolResult{}, fmt.Errorf("invalid arguments: %w", err)
			}
			readability := true
			if a.Readability != nil {
				readability = *a.Readability
			}
			res, err := r.svc.Fetch(ctx, service.FetchParams{
				URL: a.URL, MaxChars: a.MaxChars, IncludeLinks: a.IncludeLinks, Readability: readability,
			})
			if err != nil {
				return CallToolResult{}, err
			}
			return CallToolResult{
				Content:           []Content{{Type: "text", Text: res.Content}},
				StructuredContent: res,
			}, nil
		},
	}
}

func (r *toolRegistry) githubTool() registeredTool {
	name := envToolName("MCP_TOOL_FETCH_GITHUB_NAME", "fetchGithubReadme")
	return registeredTool{
		Tool: Tool{
			Name:        name,
			Title:       "GitHub README",
			Description: "Fetch README content from a GitHub repository URL (HTTPS or SSH form).",
			InputSchema: urlSchema("GitHub repository URL."),
			Annotations: map[string]any{"readOnlyHint": true, "openWorldHint": true},
		},
		handle: func(ctx context.Context, args json.RawMessage) (CallToolResult, error) {
			var p service.URLParams
			if err := json.Unmarshal(args, &p); err != nil {
				return CallToolResult{}, fmt.Errorf("invalid arguments: %w", err)
			}
			text, err := r.svc.GithubReadme(ctx, p)
			if err != nil {
				return CallToolResult{}, err
			}
			return textResult(text), nil
		},
	}
}

func (r *toolRegistry) articleTool(kind, defaultName, description, env string) registeredTool {
	name := envToolName(env, defaultName)
	return registeredTool{
		Tool: Tool{
			Name:        name,
			Title:       capitalize(kind) + " Article",
			Description: description,
			InputSchema: urlSchema("Article URL."),
			Annotations: map[string]any{"readOnlyHint": true, "openWorldHint": true},
		},
		handle: func(ctx context.Context, args json.RawMessage) (CallToolResult, error) {
			var p service.URLParams
			if err := json.Unmarshal(args, &p); err != nil {
				return CallToolResult{}, fmt.Errorf("invalid arguments: %w", err)
			}
			text, err := r.svc.Article(ctx, service.ArticleParams{Kind: kind, URL: p.URL})
			if err != nil {
				return CallToolResult{}, err
			}
			return textResult(text), nil
		},
	}
}

func urlSchema(desc string) map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"url": map[string]any{"type": "string", "description": desc},
		},
		"required":             []string{"url"},
		"additionalProperties": false,
	}
}

func textResult(text string) CallToolResult {
	return CallToolResult{Content: []Content{{Type: "text", Text: text}}}
}

func errorResult(msg string) CallToolResult {
	return CallToolResult{Content: []Content{{Type: "text", Text: msg}}, IsError: true}
}

func structuredResult(v any) CallToolResult {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return errorResult(err.Error())
	}
	return CallToolResult{
		Content:           []Content{{Type: "text", Text: string(data)}},
		StructuredContent: v,
	}
}

func envToolName(env, def string) string {
	v := strings.TrimSpace(os.Getenv(env))
	switch {
	case v == "<disabled>":
		return ""
	case v == "":
		return def
	default:
		return v
	}
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
