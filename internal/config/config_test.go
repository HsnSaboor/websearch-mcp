package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// isolate points every config source at an empty temp dir so a developer's
// real config never leaks into the test.
func isolate(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("WEBSEARCH_MCP_CONFIG", "")
	t.Setenv("WEBSEARCH_MCP_ENGINES", "")
	t.Setenv("WEBSEARCH_MCP_SOCKET", "")
	t.Setenv("WEBSEARCH_MCP_RUNTIME_DIR", "")
	t.Setenv("WEBSEARCH_MCP_IDLE_TIMEOUT", "")
	t.Setenv("WEBSEARCH_MCP_CACHE_TTL", "")
	t.Setenv("WEBSEARCH_MCP_CACHE_SIZE", "")
	t.Setenv("WEBSEARCH_MCP_NO_DAEMON", "")
	t.Setenv("WEBSEARCH_MCP_USER_AGENT", "")
	t.Setenv("WEBSEARCH_MCP_PROXY", "")
	t.Setenv("WEBSEARCH_MCP_VERBOSE", "")
	return dir
}

func TestLoadDefaults(t *testing.T) {
	isolate(t)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DefaultLimit != 10 || cfg.MaxLimit != 50 {
		t.Fatalf("limits = %d/%d", cfg.DefaultLimit, cfg.MaxLimit)
	}
	if len(cfg.Engines) != 5 || cfg.Engines[0] != "exa" || cfg.Engines[2] != "tavily" {
		t.Fatalf("engines = %v", cfg.Engines)
	}
	if cfg.SocketPath == "" || cfg.IdleTimeout != 5*time.Minute {
		t.Fatalf("daemon defaults = %q %v", cfg.SocketPath, cfg.IdleTimeout)
	}
}

func TestEnvOverridesFile(t *testing.T) {
	dir := isolate(t)
	path := filepath.Join(dir, "config.json")
	body := `{"engines":"bing,exa","defaultLimit":7,"idleTimeout":"2m","cacheSize":9}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WEBSEARCH_MCP_CONFIG", path)
	t.Setenv("WEBSEARCH_MCP_ENGINES", "tavily, brave")
	t.Setenv("WEBSEARCH_MCP_CACHE_SIZE", "3")
	t.Setenv("WEBSEARCH_MCP_IDLE_TIMEOUT", "30s")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ConfigFile != path {
		t.Fatalf("config file = %q", cfg.ConfigFile)
	}
	if got := cfg.Engines; len(got) != 2 || got[0] != "tavily" || got[1] != "brave" {
		t.Fatalf("engines = %v", got)
	}
	if cfg.DefaultLimit != 7 || cfg.CacheSize != 3 || cfg.IdleTimeout != 30*time.Second {
		t.Fatalf("cfg = %+v", cfg)
	}
}

func TestNoDaemonEnvDisablesSocket(t *testing.T) {
	isolate(t)
	t.Setenv("WEBSEARCH_MCP_NO_DAEMON", "true")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SocketPath != "" {
		t.Fatalf("socket = %q", cfg.SocketPath)
	}
}

func TestInvalidDurationIsAnError(t *testing.T) {
	dir := isolate(t)
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"searchTimeout":"soon"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WEBSEARCH_MCP_CONFIG", path)
	if _, err := Load(); err == nil {
		t.Fatal("expected an error for an unparsable duration")
	}
}

func TestSplitListNormalizesAndDedupes(t *testing.T) {
	got := splitList(" Exa, bing ,, EXA\ttavily ")
	want := []string{"exa", "bing", "tavily"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
}
