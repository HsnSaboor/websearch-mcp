package mcp

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/HsnSaboor/websearch-mcp/internal/config"
	"github.com/HsnSaboor/websearch-mcp/internal/model"
	"github.com/HsnSaboor/websearch-mcp/internal/service"
)

type fakeService struct {
	searches int
	fetches  int
}

func (f *fakeService) Search(_ context.Context, p service.SearchParams) (model.SearchResponse, error) {
	f.searches++
	return model.SearchResponse{
		Query:        p.Query,
		Engines:      []string{"bing"},
		TotalResults: 1,
		Results: []model.SearchResult{{
			Title: "Example", URL: "https://example.com/", Engine: "bing", Engines: []string{"bing"},
		}},
	}, nil
}

func (f *fakeService) Fetch(_ context.Context, p service.FetchParams) (model.FetchResponse, error) {
	f.fetches++
	return model.FetchResponse{URL: p.URL, FinalURL: p.URL, Title: "Example", Content: "# Example\n\nHello."}, nil
}

func (f *fakeService) GithubReadme(_ context.Context, p service.URLParams) (string, error) {
	return "# readme " + p.URL, nil
}

func (f *fakeService) Article(_ context.Context, p service.ArticleParams) (string, error) {
	return "article " + p.Kind + " " + p.URL, nil
}

func (f *fakeService) Stats(context.Context) (model.Stats, error) {
	return model.Stats{Daemon: true}, nil
}
func (f *fakeService) Engines() []string { return []string{"bing", "exa"} }

func newTestServer() (*Server, *fakeService) {
	svc := &fakeService{}
	return New(config.Config{DefaultLimit: 10, MaxLimit: 50, MaxMaxChars: 200000, DefaultMaxChars: 30000}, svc, svc.Engines()), svc
}

func handle(t *testing.T, s *Server, method string, params string) (any, *RPCError) {
	t.Helper()
	var raw json.RawMessage
	if params != "" {
		raw = json.RawMessage(params)
	}
	return s.Handle(context.Background(), Request{JSONRPC: "2.0", ID: json.RawMessage("1"), Method: method, Params: raw})
}

func TestLegacyInitializeAndToolsList(t *testing.T) {
	srv, _ := newTestServer()
	if _, rpcErr := handle(t, srv, "tools/list", `{}`); rpcErr == nil || rpcErr.Code != CodeInvalidParams {
		t.Fatalf("tools/list before initialize: %+v", rpcErr)
	}
	res, rpcErr := handle(t, srv, "initialize", `{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}`)
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	if got := res.(InitializeResult).ProtocolVersion; got != "2025-06-18" {
		t.Fatalf("protocolVersion = %q", got)
	}
	res, rpcErr = handle(t, srv, "tools/list", `{}`)
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	tools := res.(ListToolsResult).Tools
	if len(tools) != 6 {
		t.Fatalf("got %d tools", len(tools))
	}
	names := map[string]bool{}
	for _, tool := range tools {
		names[tool.Name] = true
		if tool.InputSchema == nil {
			t.Errorf("tool %s has no schema", tool.Name)
		}
	}
	for _, want := range []string{"search", "webfetch", "fetchGithubReadme", "fetchCsdnArticle", "fetchJuejinArticle", "fetchLinuxDoArticle"} {
		if !names[want] {
			t.Errorf("missing tool %s", want)
		}
	}
}

func TestModernDiscoverAndPerRequestMeta(t *testing.T) {
	srv, _ := newTestServer()
	res, rpcErr := handle(t, srv, "server/discover", `{}`)
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	disc := res.(DiscoverResult)
	if disc.ResultType != "complete" || len(disc.SupportedVersions) == 0 || disc.SupportedVersions[0] != VersionModern {
		t.Fatalf("discover = %+v", disc)
	}
	// No initialize: the per-request _meta is enough.
	res, rpcErr = handle(t, srv, "tools/list", `{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}`)
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	if len(res.(ListToolsResult).Tools) != 6 {
		t.Fatal("tools missing")
	}
	_, rpcErr = handle(t, srv, "tools/list", `{"_meta":{"io.modelcontextprotocol/protocolVersion":"1900-01-01"}}`)
	if rpcErr == nil || rpcErr.Code != CodeUnsupportedVersion {
		t.Fatalf("expected unsupported version, got %+v", rpcErr)
	}
}

func TestToolCallsAndAliases(t *testing.T) {
	srv, fake := newTestServer()
	if _, rpcErr := handle(t, srv, "initialize", `{"protocolVersion":"2025-11-25"}`); rpcErr != nil {
		t.Fatal(rpcErr)
	}
	res, rpcErr := handle(t, srv, "tools/call", `{"name":"search","arguments":{"query":"go mcp","limit":2}}`)
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	call := res.(CallToolResult)
	if call.ResultType != "complete" || call.IsError || fake.searches != 1 {
		t.Fatalf("call = %+v searches=%d", call, fake.searches)
	}
	if _, ok := call.StructuredContent.(model.SearchResponse); !ok {
		t.Fatalf("structured content type %T", call.StructuredContent)
	}
	// open-websearch's name remains a working alias even though the advertised tool is webfetch.
	res, rpcErr = handle(t, srv, "tools/call", `{"name":"fetchWebContent","arguments":{"url":"https://example.com/"}}`)
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	if call := res.(CallToolResult); call.IsError || fake.fetches != 1 || !strings.Contains(call.Content[0].Text, "Hello") {
		t.Fatalf("fetch alias = %+v fetches=%d", call, fake.fetches)
	}
	_, rpcErr = handle(t, srv, "tools/call", `{"name":"nope","arguments":{}}`)
	if rpcErr == nil || rpcErr.Code != CodeInvalidParams {
		t.Fatalf("unknown tool: %+v", rpcErr)
	}
}

func TestHTTPPost(t *testing.T) {
	srv, _ := newTestServer()
	body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}`
	req := httptest.NewRequest("POST", "/mcp", strings.NewReader(body))
	rec := httptest.NewRecorder()
	handleHTTPPost(context.Background(), srv, rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"protocolVersion":"2025-11-25"`) {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}
