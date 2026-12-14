package search

import (
	"testing"

	"github.com/HsnSaboor/websearch-mcp/internal/model"
)

func TestCanonicalURL(t *testing.T) {
	cases := map[string]string{
		"https://Example.com/a/?utm_source=x&b=2&a=1#frag": "https://example.com/a?a=1&b=2",
		"//example.com/x/":       "https://example.com/x",
		"ftp://example.com/file": "",
		"not a url":              "",
	}
	for in, want := range cases {
		if got := CanonicalURL(in); got != want {
			t.Errorf("CanonicalURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFuseDedupesAndRanksByConsensus(t *testing.T) {
	listA := []model.SearchResult{
		{Title: "shared", URL: "https://example.com/shared", Engine: "a"},
		{Title: "only-a", URL: "https://example.com/a", Engine: "a"},
	}
	listB := []model.SearchResult{
		{Title: "shared result", URL: "https://example.com/shared/", Engine: "b"},
		{Title: "only-b", URL: "https://example.com/b", Engine: "b"},
	}
	out := fuse([][]model.SearchResult{listA, listB}, 10)
	if len(out) != 3 {
		t.Fatalf("got %d results, want 3", len(out))
	}
	if out[0].URL != "https://example.com/shared" {
		t.Fatalf("shared result should rank first, got %s", out[0].URL)
	}
	if len(out[0].Engines) != 2 || out[0].Engines[0] != "a" || out[0].Engines[1] != "b" {
		t.Fatalf("engines = %v", out[0].Engines)
	}
	if out[0].Title != "shared result" {
		t.Fatalf("expected longest title to win, got %q", out[0].Title)
	}
}

func TestNormalizeEngine(t *testing.T) {
	cases := map[string]string{
		"DuckDuckGo":   "duckduckgo",
		"duck-duck-go": "duckduckgo",
		"HN":           "hackernews",
		" StartPage ":  "startpage",
	}
	for in, want := range cases {
		if got := NormalizeEngine(in); got != want {
			t.Errorf("NormalizeEngine(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDistribute(t *testing.T) {
	got := distribute(10, 4)
	want := []int{3, 3, 2, 2}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("distribute = %v, want %v", got, want)
		}
	}
}

func TestParseExaText(t *testing.T) {
	text := `Title: First result
URL: https://example.com/one
Published: N/A
Author: N/A
Highlights:
A useful snippet.

---

Title: Second
URL: https://example.com/two
Author: Jane
Published: 2026-01-02
Text:
More text here.`
	out := parseExaText(text, 8)
	if len(out) != 2 {
		t.Fatalf("got %d results", len(out))
	}
	if out[0].URL != "https://example.com/one" || out[0].Description != "A useful snippet." {
		t.Fatalf("first = %+v", out[0])
	}
	if out[1].Source != "example.com" || out[1].Title != "Second" {
		t.Fatalf("second = %+v", out[1])
	}
}
