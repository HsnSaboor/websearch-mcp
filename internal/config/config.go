// Package config resolves runtime settings from defaults, an optional JSON
// file and environment variables (environment wins).
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	AppName        = "websearch-mcp"
	DefaultEngines = "exa,parallel,tavily,keenable,duckduckgo"
)

// Config is the fully resolved runtime configuration.
type Config struct {
	// Search
	Engines       []string      `json:"engines"`
	DefaultLimit  int           `json:"defaultLimit"`
	MaxLimit      int           `json:"maxLimit"`
	EngineTimeout time.Duration `json:"engineTimeout"`
	SearchTimeout time.Duration `json:"searchTimeout"`

	// Fetch
	FetchTimeout    time.Duration `json:"fetchTimeout"`
	FetchMaxBytes   int64         `json:"fetchMaxBytes"`
	DefaultMaxChars int           `json:"defaultMaxChars"`
	MaxMaxChars     int           `json:"maxMaxChars"`

	// Shared backend
	RuntimeDir  string        `json:"runtimeDir"`
	SocketPath  string        `json:"socketPath"`
	IdleTimeout time.Duration `json:"idleTimeout"`
	CacheTTL    time.Duration `json:"cacheTTL"`
	CacheSize   int           `json:"cacheSize"`

	// Network
	UserAgent string `json:"userAgent"`
	ProxyURL  string `json:"proxyUrl"`
	Verbose   bool   `json:"verbose"`

	ConfigFile string `json:"-"`
}

type fileConfig struct {
	Engines         *string `json:"engines"`
	DefaultLimit    *int    `json:"defaultLimit"`
	MaxLimit        *int    `json:"maxLimit"`
	EngineTimeout   *string `json:"engineTimeout"`
	SearchTimeout   *string `json:"searchTimeout"`
	FetchTimeout    *string `json:"fetchTimeout"`
	FetchMaxBytes   *int64  `json:"fetchMaxBytes"`
	DefaultMaxChars *int    `json:"defaultMaxChars"`
	MaxMaxChars     *int    `json:"maxMaxChars"`
	RuntimeDir      *string `json:"runtimeDir"`
	IdleTimeout     *string `json:"idleTimeout"`
	CacheTTL        *string `json:"cacheTTL"`
	CacheSize       *int    `json:"cacheSize"`
	UserAgent       *string `json:"userAgent"`
	ProxyURL        *string `json:"proxyUrl"`
}

// Load resolves configuration. Explicit command-line overrides are applied by
// the caller after Load.
func Load() (Config, error) {
	cfg := Config{
		Engines:         splitList(DefaultEngines),
		DefaultLimit:    10,
		MaxLimit:        50,
		EngineTimeout:   6 * time.Second,
		SearchTimeout:   12 * time.Second,
		FetchTimeout:    20 * time.Second,
		FetchMaxBytes:   2 << 20,
		DefaultMaxChars: 30000,
		MaxMaxChars:     200000,
		IdleTimeout:     5 * time.Minute,
		CacheTTL:        15 * time.Minute,
		CacheSize:       256,
		UserAgent:       "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/136.0.0.0 Safari/537.36",
	}

	cfg.RuntimeDir = defaultRuntimeDir()
	cfg.SocketPath = filepath.Join(cfg.RuntimeDir, "daemon.sock")

	path := os.Getenv("WEBSEARCH_MCP_CONFIG")
	if path == "" {
		if dir, err := os.UserConfigDir(); err == nil {
			path = filepath.Join(dir, AppName, "config.json")
		}
	}
	if path != "" {
		if data, err := os.ReadFile(path); err == nil {
			cfg.ConfigFile = path
			var fc fileConfig
			if err := json.Unmarshal(data, &fc); err != nil {
				return cfg, fmt.Errorf("parse %s: %w", path, err)
			}
			if err := applyFile(&cfg, fc); err != nil {
				return cfg, fmt.Errorf("parse %s: %w", path, err)
			}
		} else if !os.IsNotExist(err) {
			return cfg, fmt.Errorf("read %s: %w", path, err)
		}
	}

	applyEnv(&cfg)
	return cfg, nil
}

func applyFile(cfg *Config, fc fileConfig) error {
	if fc.Engines != nil {
		cfg.Engines = splitList(*fc.Engines)
	}
	if fc.DefaultLimit != nil {
		cfg.DefaultLimit = *fc.DefaultLimit
	}
	if fc.MaxLimit != nil {
		cfg.MaxLimit = *fc.MaxLimit
	}
	if fc.FetchMaxBytes != nil {
		cfg.FetchMaxBytes = *fc.FetchMaxBytes
	}
	if fc.DefaultMaxChars != nil {
		cfg.DefaultMaxChars = *fc.DefaultMaxChars
	}
	if fc.MaxMaxChars != nil {
		cfg.MaxMaxChars = *fc.MaxMaxChars
	}
	if fc.RuntimeDir != nil {
		cfg.RuntimeDir = *fc.RuntimeDir
		cfg.SocketPath = filepath.Join(cfg.RuntimeDir, "daemon.sock")
	}
	if fc.CacheSize != nil {
		cfg.CacheSize = *fc.CacheSize
	}
	if fc.UserAgent != nil {
		cfg.UserAgent = *fc.UserAgent
	}
	if fc.ProxyURL != nil {
		cfg.ProxyURL = *fc.ProxyURL
	}
	durations := []struct {
		raw  *string
		dst  *time.Duration
		name string
	}{
		{fc.EngineTimeout, &cfg.EngineTimeout, "engineTimeout"},
		{fc.SearchTimeout, &cfg.SearchTimeout, "searchTimeout"},
		{fc.FetchTimeout, &cfg.FetchTimeout, "fetchTimeout"},
		{fc.IdleTimeout, &cfg.IdleTimeout, "idleTimeout"},
		{fc.CacheTTL, &cfg.CacheTTL, "cacheTTL"},
	}
	for _, d := range durations {
		if d.raw == nil {
			continue
		}
		v, err := time.ParseDuration(*d.raw)
		if err != nil {
			return fmt.Errorf("%s: %w", d.name, err)
		}
		*d.dst = v
	}
	return nil
}

func applyEnv(cfg *Config) {
	if v := os.Getenv("WEBSEARCH_MCP_ENGINES"); v != "" {
		cfg.Engines = splitList(v)
	}
	if v := os.Getenv("WEBSEARCH_MCP_SOCKET"); v != "" {
		cfg.SocketPath = v
		cfg.RuntimeDir = filepath.Dir(v)
	}
	if v := os.Getenv("WEBSEARCH_MCP_RUNTIME_DIR"); v != "" {
		cfg.RuntimeDir = v
		if os.Getenv("WEBSEARCH_MCP_SOCKET") == "" {
			cfg.SocketPath = filepath.Join(v, "daemon.sock")
		}
	}
	if v := os.Getenv("WEBSEARCH_MCP_IDLE_TIMEOUT"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			cfg.IdleTimeout = d
		}
	}
	if v := os.Getenv("WEBSEARCH_MCP_CACHE_TTL"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			cfg.CacheTTL = d
		}
	}
	if v := os.Getenv("WEBSEARCH_MCP_CACHE_SIZE"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.CacheSize = n
		}
	}
	if v := os.Getenv("WEBSEARCH_MCP_NO_DAEMON"); v == "1" || strings.EqualFold(v, "true") {
		cfg.SocketPath = ""
	}
	if v := os.Getenv("WEBSEARCH_MCP_USER_AGENT"); v != "" {
		cfg.UserAgent = v
	}
	if v := os.Getenv("WEBSEARCH_MCP_PROXY"); v != "" {
		cfg.ProxyURL = v
	}
	if v := os.Getenv("WEBSEARCH_MCP_VERBOSE"); v == "1" || strings.EqualFold(v, "true") {
		cfg.Verbose = true
	}
}

func defaultRuntimeDir() string {
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		return filepath.Join(dir, AppName)
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("%s-%d", AppName, os.Getuid()))
}

func splitList(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' })
	out := make([]string, 0, len(parts))
	seen := map[string]struct{}{}
	for _, p := range parts {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == "" {
			continue
		}
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	return out
}
