// Package search implements keyless multi-engine web search and reciprocal
// rank fusion across engines.
package search

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"

	"github.com/HsnSaboor/websearch-mcp/internal/config"
	"github.com/HsnSaboor/websearch-mcp/internal/httpx"
	"github.com/HsnSaboor/websearch-mcp/internal/model"
)

// Engine is one search backend.
type Engine interface {
	Name() string
	Search(ctx context.Context, query string, limit int) ([]model.SearchResult, error)
}

// Request is a normalized search request.
type Request struct {
	Query   string
	Limit   int
	Engines []string
}

// Searcher fans a query out to engines and fuses the ranked lists.
type Searcher struct {
	client  *httpx.Client
	cfg     config.Config
	engines map[string]Engine
	order   []string
}

func New(cfg config.Config, client *httpx.Client) *Searcher {
	s := &Searcher{
		client:  client,
		cfg:     cfg,
		engines: map[string]Engine{},
	}
	s.register(NewDuckDuckGo(client))
	s.register(NewBing(client))
	s.register(NewBrave(client))
	s.register(NewExa(client))
	s.register(NewKeenable(client))
	s.register(NewHackerNews(client))
	s.register(NewParallel(client))
	s.register(NewTavily(client))
	return s
}

func (s *Searcher) register(e Engine) {
	if _, ok := s.engines[e.Name()]; ok {
		return
	}
	s.engines[e.Name()] = e
	s.order = append(s.order, e.Name())
}

// Engines lists the registered engine names in deterministic order.
func (s *Searcher) Engines() []string {
	return append([]string(nil), s.order...)
}

// Search executes req. Engine failures are reported as partial failures; the
// call only fails when every requested engine failed or the query is invalid.
func (s *Searcher) Search(ctx context.Context, req Request) (model.SearchResponse, error) {
	query := strings.TrimSpace(req.Query)
	if query == "" {
		return model.SearchResponse{}, fmt.Errorf("query must not be empty")
	}
	limit := req.Limit
	if limit <= 0 {
		limit = s.cfg.DefaultLimit
	}
	if limit > s.cfg.MaxLimit {
		limit = s.cfg.MaxLimit
	}
	names := req.Engines
	if len(names) == 0 {
		names = s.cfg.Engines
	}
	names = s.resolve(names)
	if len(names) == 0 {
		return model.SearchResponse{}, fmt.Errorf("no supported engines requested")
	}

	ctx, cancel := context.WithTimeout(ctx, s.cfg.SearchTimeout)
	defer cancel()

	perEngine := distribute(limit, len(names))
	type outcome struct {
		engine  string
		results []model.SearchResult
		err     error
	}
	ch := make(chan outcome, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		engine := s.engines[name]
		wg.Add(1)
		go func(name string, engine Engine, limit int) {
			defer wg.Done()
			ectx, ecancel := context.WithTimeout(ctx, s.cfg.EngineTimeout)
			defer ecancel()
			res, err := engine.Search(ectx, query, limit)
			ch <- outcome{engine: name, results: res, err: err}
		}(name, engine, perEngine[i])
	}
	go func() { wg.Wait(); close(ch) }()

	resp := model.SearchResponse{Query: query, Engines: names, Results: []model.SearchResult{}}
	var lists [][]model.SearchResult
	for out := range ch {
		if out.err != nil {
			resp.PartialFailures = append(resp.PartialFailures, model.PartialFailure{
				Engine:  out.engine,
				Code:    classify(out.err),
				Message: out.err.Error(),
			})
			continue
		}
		if len(out.results) > 0 {
			lists = append(lists, out.results)
		}
	}
	sort.Slice(resp.PartialFailures, func(i, j int) bool { return resp.PartialFailures[i].Engine < resp.PartialFailures[j].Engine })
	if len(lists) == 0 && len(resp.PartialFailures) == len(names) {
		return resp, fmt.Errorf("all engines failed: %s", resp.PartialFailures[0].Message)
	}
	resp.Results = fuse(lists, limit)
	resp.TotalResults = len(resp.Results)
	return resp, nil
}

func (s *Searcher) resolve(names []string) []string {
	out := make([]string, 0, len(names))
	seen := map[string]struct{}{}
	for _, raw := range names {
		name := NormalizeEngine(raw)
		if _, ok := s.engines[name]; !ok {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	return out
}

// NormalizeEngine accepts the spellings used by open-websearch.
func NormalizeEngine(raw string) string {
	compact := strings.NewReplacer(" ", "", ".", "", "_", "", "-", "").Replace(strings.ToLower(strings.TrimSpace(raw)))
	switch compact {
	case "ddg", "duckduckgo":
		return "duckduckgo"
	case "hn", "hackernews", "ycombinator":
		return "hackernews"
	case "sogou", "sougou", "搜狗":
		return "sogou"
	default:
		return compact
	}
}

func distribute(total, n int) []int {
	if n <= 0 {
		return nil
	}
	if total < n {
		// Every engine needs at least one slot: some APIs reject a zero limit.
		total = n
	}
	out := make([]int, n)
	for i := range out {
		out[i] = total / n
		if i < total%n {
			out[i]++
		}
	}
	return out
}

func classify(err error) string {
	if err == nil {
		return ""
	}
	if err == context.DeadlineExceeded || err == context.Canceled {
		return "timeout"
	}
	return "engine_error"
}

// fuse merges ranked lists with reciprocal rank fusion.
func fuse(lists [][]model.SearchResult, limit int) []model.SearchResult {
	type agg struct {
		result  model.SearchResult
		score   float64
		bestPos int
		engines map[string]struct{}
	}
	byURL := map[string]*agg{}
	for _, list := range lists {
		for pos, r := range list {
			key := CanonicalURL(r.URL)
			if key == "" {
				continue
			}
			a, ok := byURL[key]
			if !ok {
				r.URL = key
				a = &agg{result: r, bestPos: pos, engines: map[string]struct{}{}}
				byURL[key] = a
			}
			a.score += 1.0 / float64(60+pos+1)
			if pos < a.bestPos {
				a.bestPos = pos
			}
			if r.Engine != "" {
				a.engines[r.Engine] = struct{}{}
			}
			if len(r.Title) > len(a.result.Title) {
				a.result.Title = r.Title
			}
			if len(r.Description) > len(a.result.Description) {
				a.result.Description = r.Description
			}
			if a.result.Source == "" {
				a.result.Source = r.Source
			}
		}
	}
	out := make([]model.SearchResult, 0, len(byURL))
	for _, a := range byURL {
		for name := range a.engines {
			a.result.Engines = append(a.result.Engines, name)
		}
		sort.Strings(a.result.Engines)
		if len(a.result.Engines) > 0 {
			a.result.Engine = a.result.Engines[0]
		}
		a.result.Score = a.score + 0.01*float64(len(a.engines)-1)
		out = append(out, a.result)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].URL < out[j].URL
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// CanonicalURL normalizes a result URL for deduplication and returns "" for
// non-HTTP(S) URLs.
func CanonicalURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	u.Fragment = ""
	q := u.Query()
	for _, key := range []string{"utm_source", "utm_medium", "utm_campaign", "utm_term", "utm_content", "ref", "source", "fbclid", "gclid", "spm"} {
		q.Del(key)
	}
	u.RawQuery = q.Encode()
	u.Path = strings.TrimSuffix(u.Path, "/")
	if u.Path == "" {
		u.Path = "/"
	}
	return u.String()
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}
