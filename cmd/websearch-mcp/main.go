// Command websearch-mcp is a keyless web-search and web-fetch MCP server with
// a shared on-demand backend.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/HsnSaboor/websearch-mcp/internal/config"
	"github.com/HsnSaboor/websearch-mcp/internal/daemon"
	"github.com/HsnSaboor/websearch-mcp/internal/mcp"
	"github.com/HsnSaboor/websearch-mcp/internal/service"
)

const version = "1.0.0"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "websearch-mcp:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "--version", "-v", "version":
			fmt.Println("websearch-mcp", version)
			return nil
		case "--help", "-h", "help":
			usage()
			return nil
		}
	}
	cmd := "stdio"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd = args[0]
		args = args[1:]
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	switch cmd {
	case "stdio", "":
		cf, fs := parseCommon("stdio")
		if err := fs.Parse(args); err != nil {
			return err
		}
		cfg = cf.apply(cfg)
		backend := service.NewBackend(cfg)
		svc, _ := buildService(cfg, backend)
		server := mcp.New(cfg, svc, backend.Engines())
		return mcp.ServeStdio(ctx, server)

	case "serve":
		cf, fs := parseCommon("serve")
		httpAddr := fs.String("http", "127.0.0.1:3011", "HTTP listen address for Streamable HTTP")
		if err := fs.Parse(args); err != nil {
			return err
		}
		cfg = cf.apply(cfg)
		backend := service.NewBackend(cfg)
		svc, _ := buildService(cfg, backend)
		server := mcp.New(cfg, svc, backend.Engines())
		fmt.Fprintln(os.Stderr, "websearch-mcp: MCP Streamable HTTP on", *httpAddr)
		return mcp.ServeHTTP(ctx, server, *httpAddr)

	case "daemon":
		cf, fs := parseCommon("daemon")
		if err := fs.Parse(args); err != nil {
			return err
		}
		cfg = cf.apply(cfg)
		if cfg.SocketPath == "" {
			return fmt.Errorf("daemon requires a socket path")
		}
		return daemon.Serve(ctx, cfg, service.NewBackend(cfg))

	case "search":
		cf, fs := parseCommon("search")
		limit := fs.Int("limit", 10, "maximum results")
		asJSON := fs.Bool("json", false, "print JSON")
		if err := fs.Parse(args); err != nil {
			return err
		}
		cfg = cf.apply(cfg)
		query := strings.Join(fs.Args(), " ")
		if strings.TrimSpace(query) == "" {
			return fmt.Errorf("usage: websearch-mcp search [flags] QUERY")
		}
		svc, _ := buildService(cfg, service.NewBackend(cfg))
		res, err := svc.Search(ctx, service.SearchParams{Query: query, Limit: *limit, Engines: splitEngines(*cf.engines)})
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(res)
		}
		for i, r := range res.Results {
			fmt.Printf("%d. %s\n   %s\n   %s\n", i+1, r.Title, r.URL, r.Description)
		}
		for _, f := range res.PartialFailures {
			fmt.Fprintf(os.Stderr, "engine %s failed: %s\n", f.Engine, f.Message)
		}
		return nil

	case "fetch":
		cf, fs := parseCommon("fetch")
		maxChars := fs.Int("max-chars", 30000, "maximum characters")
		includeLinks := fs.Bool("links", false, "include outbound links")
		if err := fs.Parse(args); err != nil {
			return err
		}
		cfg = cf.apply(cfg)
		if fs.NArg() != 1 {
			return fmt.Errorf("usage: websearch-mcp fetch [flags] URL")
		}
		svc, _ := buildService(cfg, service.NewBackend(cfg))
		res, err := svc.Fetch(ctx, service.FetchParams{URL: fs.Arg(0), MaxChars: *maxChars, IncludeLinks: *includeLinks, Readability: true})
		if err != nil {
			return err
		}
		fmt.Println(res.Content)
		if *includeLinks {
			for _, l := range res.Links {
				fmt.Printf("- [%s](%s)\n", l.Text, l.Href)
			}
		}
		return nil

	case "status":
		cf, fs := parseCommon("status")
		asJSON := fs.Bool("json", false, "print JSON")
		if err := fs.Parse(args); err != nil {
			return err
		}
		cfg = cf.apply(cfg)
		svc, _ := buildService(cfg, service.NewBackend(cfg))
		st, err := svc.Stats(ctx)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(st)
		}
		fmt.Printf("daemon: %v\nsocket: %s\npid: %d\nuptime: %s\ncache: %d hits, %d misses, %d entries\n",
			st.Daemon, st.Socket, st.PID, st.Uptime, st.CacheHits, st.CacheMiss, st.Entries)
		return nil

	case "stop":
		cf, fs := parseCommon("stop")
		if err := fs.Parse(args); err != nil {
			return err
		}
		cfg = cf.apply(cfg)
		_, client := buildService(cfg, service.NewBackend(cfg))
		if client != nil {
			return client.Stop(ctx)
		}
		return nil

	default:
		usage()
		return fmt.Errorf("unknown command %q", cmd)
	}
}

// buildService returns the MCP-facing service and, when the shared daemon is
// enabled, the concrete client used by status/stop.
func buildService(cfg config.Config, backend *service.Backend) (service.Service, *daemon.Client) {
	if cfg.SocketPath == "" {
		return backend, nil
	}
	client := daemon.NewClient(cfg, backend)
	return client, client
}

type commonFlags struct {
	socket      *string
	noDaemon    *bool
	engines     *string
	idleTimeout *time.Duration
	verbose     *bool
}

func parseCommon(name string) (commonFlags, *flag.FlagSet) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	return commonFlags{
		socket:      fs.String("socket", "", "Unix socket path for the shared daemon"),
		noDaemon:    fs.Bool("no-daemon", false, "run the backend inside this process"),
		engines:     fs.String("engines", "", "comma-separated default search engines"),
		idleTimeout: fs.Duration("idle-timeout", 0, "daemon idle timeout (e.g. 5m)"),
		verbose:     fs.Bool("verbose", false, "verbose logging"),
	}, fs
}

func (c commonFlags) apply(cfg config.Config) config.Config {
	if c.socket != nil && *c.socket != "" {
		cfg.SocketPath = *c.socket
	}
	if c.noDaemon != nil && *c.noDaemon {
		cfg.SocketPath = ""
	}
	if c.engines != nil && *c.engines != "" {
		cfg.Engines = splitEngines(*c.engines)
	}
	if c.idleTimeout != nil && *c.idleTimeout > 0 {
		cfg.IdleTimeout = *c.idleTimeout
	}
	if c.verbose != nil && *c.verbose {
		cfg.Verbose = true
	}
	return cfg
}

func splitEngines(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' })
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func usage() {
	fmt.Fprint(os.Stderr, `websearch-mcp `+version+`

Usage:
  websearch-mcp [flags]              MCP over stdio (default)
  websearch-mcp serve [--http ADDR]  MCP over Streamable HTTP
  websearch-mcp search QUERY        one-shot search
  websearch-mcp fetch URL           one-shot web fetch
  websearch-mcp status              shared backend status
  websearch-mcp stop                stop the shared backend
  websearch-mcp daemon              run the shared backend (internal)

Common flags:
  --socket PATH      Unix socket for the shared daemon
  --no-daemon        run everything in this process
  --engines LIST     default engines (bing,duckduckgo,startpage,exa,...)
  --idle-timeout D   daemon idle timeout (default 5m)
`)
}
