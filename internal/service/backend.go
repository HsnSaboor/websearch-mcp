package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/HsnSaboor/websearch-mcp/internal/cache"
	"github.com/HsnSaboor/websearch-mcp/internal/config"
	"github.com/HsnSaboor/websearch-mcp/internal/fetch"
	"github.com/HsnSaboor/websearch-mcp/internal/httpx"
	"github.com/HsnSaboor/websearch-mcp/internal/model"
	"github.com/HsnSaboor/websearch-mcp/internal/search"
)

// Backend is the real implementation of every operation. It owns the shared
// caches and the singleflight group, so duplicate concurrent calls from
// several agent sessions collapse into one upstream request.
type Backend struct {
	cfg      config.Config
	searcher *search.Searcher
	fetcher  *fetch.Fetcher

	searchCache *cache.Cache[model.SearchResponse]
	fetchCache  *cache.Cache[model.FetchResponse]
	textCache   *cache.Cache[string]

	group  singleflight.Group
	start  time.Time
	errors atomic.Int64
}

func NewBackend(cfg config.Config) *Backend {
	return &Backend{
		cfg:         cfg,
		searcher:    search.New(cfg, httpx.New(cfg)),
		fetcher:     fetch.New(cfg),
		searchCache: cache.New[model.SearchResponse](cfg.CacheSize, cfg.CacheTTL),
		fetchCache:  cache.New[model.FetchResponse](cfg.CacheSize, cfg.CacheTTL),
		textCache:   cache.New[string](cfg.CacheSize, cfg.CacheTTL),
		start:       time.Now(),
	}
}

// Engines lists the search backends compiled into this build.
func (b *Backend) Engines() []string { return b.searcher.Engines() }

func (b *Backend) Search(ctx context.Context, p SearchParams) (model.SearchResponse, error) {
	key := cacheKey("search", normalizeSearch(p))
	if v, ok := b.searchCache.Get(key); ok {
		return v, nil
	}
	v, err, _ := b.group.Do(key, func() (any, error) {
		if cached, ok := b.searchCache.Get(key); ok {
			return cached, nil
		}
		res, err := b.searcher.Search(ctx, search.Request{Query: p.Query, Limit: p.Limit, Engines: p.Engines})
		if err != nil {
			return nil, err
		}
		b.searchCache.Set(key, res)
		return res, nil
	})
	if err != nil {
		b.errors.Add(1)
		return model.SearchResponse{}, err
	}
	return v.(model.SearchResponse), nil
}

func (b *Backend) Fetch(ctx context.Context, p FetchParams) (model.FetchResponse, error) {
	key := cacheKey("fetch", p)
	if v, ok := b.fetchCache.Get(key); ok {
		return v, nil
	}
	v, err, _ := b.group.Do(key, func() (any, error) {
		if cached, ok := b.fetchCache.Get(key); ok {
			return cached, nil
		}
		res, err := b.fetcher.Web(ctx, p.URL, fetch.Options{MaxChars: p.MaxChars, IncludeLinks: p.IncludeLinks, Readability: p.Readability})
		if err != nil {
			return nil, err
		}
		b.fetchCache.Set(key, res)
		return res, nil
	})
	if err != nil {
		b.errors.Add(1)
		return model.FetchResponse{}, err
	}
	return v.(model.FetchResponse), nil
}

func (b *Backend) GithubReadme(ctx context.Context, p URLParams) (string, error) {
	return b.text(ctx, cacheKey("github", p), func() (string, error) {
		return b.fetcher.GithubReadme(ctx, p.URL)
	})
}

func (b *Backend) Article(ctx context.Context, p ArticleParams) (string, error) {
	return b.text(ctx, cacheKey("article", p), func() (string, error) {
		return b.fetcher.Article(ctx, fetch.ArticleKind(p.Kind), p.URL)
	})
}

func (b *Backend) text(ctx context.Context, key string, fn func() (string, error)) (string, error) {
	if v, ok := b.textCache.Get(key); ok {
		return v, nil
	}
	v, err, _ := b.group.Do(key, func() (any, error) {
		if cached, ok := b.textCache.Get(key); ok {
			return cached, nil
		}
		res, err := fn()
		if err != nil {
			return nil, err
		}
		b.textCache.Set(key, res)
		return res, nil
	})
	if err != nil {
		b.errors.Add(1)
		return "", err
	}
	return v.(string), nil
}

func (b *Backend) Stats(context.Context) (model.Stats, error) {
	h1, m1, e1 := b.searchCache.Stats()
	h2, m2, e2 := b.fetchCache.Stats()
	h3, m3, e3 := b.textCache.Stats()
	return model.Stats{
		CacheHits: h1 + h2 + h3,
		CacheMiss: m1 + m2 + m3,
		Entries:   e1 + e2 + e3,
		Uptime:    time.Since(b.start).Round(time.Second).String(),
	}, nil
}

func normalizeSearch(p SearchParams) SearchParams {
	p.Query = strings.TrimSpace(p.Query)
	if len(p.Engines) > 1 {
		p.Engines = append([]string(nil), p.Engines...)
		sort.Strings(p.Engines)
	}
	return p
}

func cacheKey(prefix string, v any) string {
	data, _ := json.Marshal(v)
	sum := sha256.Sum256(data)
	return prefix + ":" + hex.EncodeToString(sum[:12])
}
