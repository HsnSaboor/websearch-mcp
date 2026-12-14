package fetch

import (
	"context"
	"strings"
	"testing"
)

func TestValidateURLBlocksLocalTargets(t *testing.T) {
	ctx := context.Background()
	blocked := []string{
		"http://localhost/",
		"http://127.0.0.1/",
		"http://[::1]/",
		"http://169.254.169.254/latest/meta-data",
		"http://10.0.0.1/",
		"http://100.64.0.1/",
		"file:///etc/passwd",
		"https://user:pass@example.com/",
		"http://foo.local/",
	}
	for _, raw := range blocked {
		if _, err := validateURL(ctx, raw, false); err == nil {
			t.Errorf("expected %s to be blocked", raw)
		}
	}
	if _, err := validateURL(ctx, "https://example.com/path", false); err != nil {
		t.Errorf("example.com should be allowed: %v", err)
	}
}

func TestGithubRepoForms(t *testing.T) {
	cases := []string{
		"https://github.com/HsnSaboor/websearch-mcp",
		"https://github.com/HsnSaboor/websearch-mcp.git",
		"git@github.com:HsnSaboor/websearch-mcp.git",
		"ssh://git@github.com/HsnSaboor/websearch-mcp",
		"https://github.com/HsnSaboor/websearch-mcp/tree/main/internal",
	}
	for _, raw := range cases {
		owner, repo, ok := GithubRepo(raw)
		if !ok || owner != "HsnSaboor" || repo != "websearch-mcp" {
			t.Errorf("GithubRepo(%q) = %q/%q/%v", raw, owner, repo, ok)
		}
	}
	if _, _, ok := GithubRepo("https://gitlab.com/a/b"); ok {
		t.Error("gitlab should not parse")
	}
}

func TestTruncateCharsKeepsValidUTF8(t *testing.T) {
	got, truncated := truncateChars("héllo wörld", 5)
	if !truncated || got != "héllo" {
		t.Fatalf("got %q truncated=%v", got, truncated)
	}
}

func TestExtractReadable(t *testing.T) {
	html := `<!doctype html><html><head><title>Doc</title></head><body>
	<nav>menu</nav>
	<article><h1>Heading</h1><p>` + strings.Repeat("Readable paragraph text. ", 30) + `</p>
	<a href="/next">Next</a></article><footer>foot</footer></body></html>`
	out := extractReadable([]byte(html), "https://example.com/base/")
	if out.Title != "Doc" {
		t.Errorf("title = %q", out.Title)
	}
	if !strings.Contains(out.Markdown, "Readable paragraph text") {
		t.Errorf("markdown missing body: %q", out.Markdown[:min(len(out.Markdown), 120)])
	}
	if strings.Contains(out.Markdown, "menu") {
		t.Errorf("nav should be removed")
	}
	found := false
	for _, l := range out.Links {
		if l.Href == "https://example.com/next" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected absolute link, got %v", out.Links)
	}
}
