# websearch-mcp

A keyless web-search and web-fetch MCP server in Go: the engines from
[open-websearch](https://github.com/Aasish11/open-websearch) fused with the
free, stateless search providers used by [opencode](https://opencode.ai), plus
a readable-Markdown fetcher.

No API keys, no accounts, no background service to babysit. One binary serves
any number of MCP sessions through a single shared, on-demand backend.

## Highlights

- **Keyless search** across Exa, Parallel, Tavily, Keenable, DuckDuckGo, Bing,
  Brave and Hacker News. Engines run in parallel and their ranked lists are
  merged with reciprocal rank fusion (RRF), so agreement between engines wins.
- **Web fetch** with SSRF protection (private/loopback/link-local targets are
  refused, redirects are re-validated), bounded downloads, readability
  extraction and Markdown output.
- **Latest MCP revision**: speaks the stateless `2026-07-28` model (per-request
  `_meta`, `server/discover`) *and* the legacy `initialize` handshake for every
  older client (`2025-11-25` back to `2024-11-05`).
- **One backend, many sessions**: each MCP client gets a ~4 MB stdio frontend;
  all search/fetch work happens in one shared daemon over a Unix socket, which
  exits after an idle timeout. Six concurrent sessions measured one daemon at
  ~23 MB RSS total.
- **Fast**: ~4 ms process start, ~1.2 s for a fused four-engine search, ~0.8 s
  for a typical page fetch.

## Install

```sh
git clone https://github.com/HsnSaboor/websearch-mcp ~/code/websearch-mcp
cd ~/code/websearch-mcp
make install           # builds and installs to ~/.local/bin/websearch-mcp
```

Go 1.24+ is required.

## MCP client setup

### pi

`~/.pi/agent/mcp.json`:

```json
{
  "mcpServers": {
    "search": { "command": "websearch-mcp" }
  }
}
```

### opencode

`opencode.json`:

```json
{
  "mcp": {
    "search": { "type": "local", "command": ["websearch-mcp"] }
  }
}
```

### Any stdio client

Run `websearch-mcp`; JSON-RPC goes over stdin/stdout and logs stay out of the
protocol stream. For HTTP clients use `websearch-mcp serve --http 127.0.0.1:3010`
and point the client at `http://127.0.0.1:3010/mcp`.

## Tools

| Tool | Purpose |
| --- | --- |
| `search` (aliases `websearch`) | Fused multi-engine web search |
| `webfetch` (alias `fetchWebContent`) | Fetch a URL as readable Markdown |
| `fetchGithubReadme` | README of a GitHub repository |
| `fetchCsdnArticle` | Full CSDN article |
| `fetchJuejinArticle` | Full Juejin article |
| `fetchLinuxDoArticle` | Full linux.do post |

Tool names can be overridden with `MCP_TOOL_*_NAME` environment variables, as
in open-websearch.

## CLI

```sh
websearch-mcp                    # MCP over stdio (what clients run)
websearch-mcp serve --http ADDR  # MCP Streamable HTTP
websearch-mcp search QUERY       # one-shot search
websearch-mcp fetch URL          # one-shot fetch
websearch-mcp status             # shared backend status
websearch-mcp stop               # stop the shared backend
```

Common flags: `--socket PATH`, `--no-daemon`, `--engines LIST`,
`--idle-timeout 5m`, `--verbose`.

## Engines

| Engine | Transport | Default |
| --- | --- | --- |
| `exa` | keyless MCP over HTTP | yes |
| `parallel` | keyless MCP over HTTP | yes |
| `keenable` | keyless JSON API | yes |
| `duckduckgo` | HTML + lite fallback | yes |
| `tavily` | keyless JSON API | yes |
| `bing` | HTML | no |
| `brave` | HTML | no |
| `hackernews` | JSON API | no |

Select with `--engines exa,parallel,tavily` or the `engines` tool argument.
A failing engine is reported as a partial failure; the search only fails when
every requested engine fails.

## Configuration

Configuration is resolved from defaults, then an optional JSON file, then the
environment (highest priority).

Config file: `$WEBSEARCH_MCP_CONFIG` or `$XDG_CONFIG_HOME/websearch-mcp/config.json`.

```json
{
  "engines": "exa,parallel,tavily,keenable,duckduckgo",
  "defaultLimit": 10,
  "maxLimit": 50,
  "engineTimeout": "6s",
  "searchTimeout": "12s",
  "fetchTimeout": "20s",
  "idleTimeout": "5m",
  "cacheTTL": "15m",
  "cacheSize": 256
}
```

Environment overrides: `WEBSEARCH_MCP_ENGINES`, `WEBSEARCH_MCP_SOCKET`,
`WEBSEARCH_MCP_RUNTIME_DIR`, `WEBSEARCH_MCP_IDLE_TIMEOUT`,
`WEBSEARCH_MCP_CACHE_TTL`, `WEBSEARCH_MCP_CACHE_SIZE`,
`WEBSEARCH_MCP_NO_DAEMON`, `WEBSEARCH_MCP_USER_AGENT`,
`WEBSEARCH_MCP_PROXY`, `WEBSEARCH_MCP_VERBOSE`.

## Architecture

```
client (pi / opencode / ...) ──stdio──▶ websearch-mcp frontend
                                           │ Unix socket
                                           ▼
                              shared daemon (one per user)
                              ├─ engine fan-out + RRF
                              ├─ response cache (TTL + LRU)
                              ├─ singleflight dedupe
                              └─ safe fetcher
```

- The frontend is stateless and cheap (~4 MB). It never performs network I/O
  itself.
- The first tool call spawns the daemon behind a file lock; later sessions
  connect to the same socket. The daemon serves all connections concurrently
  and exits after the idle timeout, so nothing lingers.
- Identical concurrent requests from different sessions collapse into one
  upstream call (singleflight), and repeated queries hit the shared cache.
- If the socket cannot be created (read-only sandbox, restricted `/run`), the
  frontend transparently falls back to running the backend in-process, so it
  still works everywhere.

Runtime files live in `$XDG_RUNTIME_DIR/websearch-mcp/` (socket, pid, log).

## Development

```sh
make check   # gofmt + go vet + go test
make race    # tests under the race detector
make build
```

Layout:

```
cmd/websearch-mcp      CLI entry point
internal/mcp           JSON-RPC, stdio + Streamable HTTP transports, tools
internal/service       operation contract, in-process backend, caching
internal/daemon        shared Unix-socket backend (client + server)
internal/search        engines, fusion, URL canonicalisation
internal/fetch         SSRF-safe fetch, readability, GitHub/articles
internal/httpx         pooled HTTP client and bounded body reads
internal/cache         TTL + LRU generic cache
internal/config        defaults, file and environment resolution
internal/model         shared wire types
```
