package httpx

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/HsnSaboor/websearch-mcp/internal/config"
)

func TestHeadersCarryBrowserDefaults(t *testing.T) {
	c := New(config.Config{UserAgent: "test-agent"})
	h := c.Headers()
	if h.Get("User-Agent") != "test-agent" {
		t.Fatalf("user agent = %q", h.Get("User-Agent"))
	}
	if h.Get("Accept-Language") == "" || h.Get("Accept") == "" {
		t.Fatalf("missing defaults: %v", h)
	}
}

func TestReadBodyIsBounded(t *testing.T) {
	resp := &http.Response{Body: io.NopCloser(strings.NewReader("0123456789"))}
	body, err := ReadBody(resp, 4)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "0123" {
		t.Fatalf("body = %q", body)
	}
}

func TestReadBodyDefaultLimit(t *testing.T) {
	long := strings.Repeat("x", 2<<20)
	resp := &http.Response{Body: io.NopCloser(strings.NewReader(long))}
	body, err := ReadBody(resp, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) != 1<<20 {
		t.Fatalf("len = %d", len(body))
	}
}
