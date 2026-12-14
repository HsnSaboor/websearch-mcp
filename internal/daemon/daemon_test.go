package daemon

import (
	"context"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/HsnSaboor/websearch-mcp/internal/config"
	"github.com/HsnSaboor/websearch-mcp/internal/model"
	"github.com/HsnSaboor/websearch-mcp/internal/service"
)

type fakeService struct{}

func (fakeService) Search(context.Context, service.SearchParams) (model.SearchResponse, error) {
	return model.SearchResponse{Query: "q", Results: []model.SearchResult{{Title: "from-daemon", URL: "https://example.com/"}}}, nil
}
func (fakeService) Fetch(context.Context, service.FetchParams) (model.FetchResponse, error) {
	return model.FetchResponse{Content: "fetched"}, nil
}
func (fakeService) GithubReadme(context.Context, service.URLParams) (string, error) {
	return "readme", nil
}
func (fakeService) Article(context.Context, service.ArticleParams) (string, error) {
	return "article", nil
}
func (fakeService) Stats(context.Context) (model.Stats, error) { return model.Stats{Uptime: "1s"}, nil }
func (fakeService) Engines() []string                          { return []string{"bing"} }

func testConfig(t *testing.T) config.Config {
	t.Helper()
	dir := t.TempDir()
	return config.Config{
		SocketPath:  filepath.Join(dir, "daemon.sock"),
		RuntimeDir:  dir,
		IdleTimeout: 2 * time.Second,
		CacheTTL:    time.Minute,
		CacheSize:   8,
	}
}

func waitSocket(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		conn, err := net.Dial("unix", path)
		if err == nil {
			conn.Close()
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("daemon socket did not appear")
}

func startDaemon(t *testing.T, cfg config.Config) (context.CancelFunc, chan error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, cfg, fakeService{}) }()
	waitSocket(t, cfg.SocketPath)
	return cancel, done
}

func TestClientRoundTripAndStop(t *testing.T) {
	cfg := testConfig(t)
	cancel, done := startDaemon(t, cfg)
	defer cancel()

	client := NewClient(cfg, fakeService{})
	res, err := client.Search(context.Background(), service.SearchParams{Query: "q"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Results) != 1 || res.Results[0].Title != "from-daemon" {
		t.Fatalf("unexpected result %+v", res)
	}
	stats, err := client.Stats(context.Background())
	if err != nil || !stats.Daemon {
		t.Fatalf("stats = %+v err=%v", stats, err)
	}
	if err := client.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("daemon did not stop")
	}
}

func TestIdleShutdown(t *testing.T) {
	cfg := testConfig(t)
	cfg.IdleTimeout = 100 * time.Millisecond
	_, done := startDaemon(t, cfg)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("daemon did not exit after idle timeout")
	}
}
