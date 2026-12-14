// Package daemon runs the shared, on-demand backend over a Unix socket. One
// process serves every MCP session and exits after an idle period, which keeps
// multi-session setups from spawning a full HTTP stack per agent.
package daemon

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/HsnSaboor/websearch-mcp/internal/config"
	"github.com/HsnSaboor/websearch-mcp/internal/model"
	"github.com/HsnSaboor/websearch-mcp/internal/service"
)

const maxMessage = 8 << 20

// Serve runs the daemon until ctx is cancelled, an idle timeout expires with
// no clients, or a stop request arrives.
func Serve(ctx context.Context, cfg config.Config, svc service.Service) error {
	if err := os.MkdirAll(cfg.RuntimeDir, 0o700); err != nil {
		return err
	}
	lock, err := acquireLock(filepath.Join(cfg.RuntimeDir, "daemon.lock"))
	if err != nil {
		if errors.Is(err, errLocked) {
			return nil // another daemon already owns the socket
		}
		return err
	}
	defer lock.Close()

	_ = os.Remove(cfg.SocketPath)
	ln, err := net.Listen("unix", cfg.SocketPath)
	if err != nil {
		return err
	}
	defer func() {
		ln.Close()
		os.Remove(cfg.SocketPath)
	}()
	if err := os.Chmod(cfg.SocketPath, 0o600); err != nil {
		return err
	}
	writePID(cfg.RuntimeDir, os.Getpid())

	var (
		mu     sync.Mutex
		active int
		timer  *time.Timer
		stop   = make(chan struct{})
		once   sync.Once
	)
	shutdown := func() { once.Do(func() { close(stop) }) }
	touch := func() {
		mu.Lock()
		defer mu.Unlock()
		if timer != nil {
			timer.Stop()
		}
		timer = time.AfterFunc(cfg.IdleTimeout, func() {
			mu.Lock()
			idle := active == 0
			mu.Unlock()
			if idle {
				shutdown()
			}
		})
	}
	touch()

	var wg sync.WaitGroup
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			active++
			mu.Unlock()
			touch()
			wg.Add(1)
			go func() {
				defer wg.Done()
				handleConn(conn, svc, cfg, shutdown)
				mu.Lock()
				active--
				mu.Unlock()
				touch()
			}()
		}
	}()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sig)
	select {
	case <-ctx.Done():
	case <-stop:
	case <-sig:
	}
	ln.Close()
	wg.Wait()
	mu.Lock()
	if timer != nil {
		timer.Stop()
	}
	mu.Unlock()
	return nil
}

func handleConn(conn net.Conn, svc service.Service, cfg config.Config, shutdown func()) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Minute))
	reader := bufio.NewReaderSize(conn, 64<<10)
	line, err := readMessage(reader)
	if err != nil {
		return
	}
	var req service.Request
	if err := json.Unmarshal(line, &req); err != nil {
		writeResponse(conn, service.Response{OK: false, Error: &service.Error{Code: "invalid_request", Message: "invalid JSON request"}})
		return
	}
	if req.Method == service.MethodStop {
		writeResponse(conn, service.Response{ID: req.ID, OK: true, Result: json.RawMessage(`true`)})
		shutdown()
		return
	}
	resp := dispatch(context.Background(), svc, req)
	writeResponse(conn, resp)
}

func dispatch(ctx context.Context, svc service.Service, req service.Request) service.Response {
	resp := service.Response{ID: req.ID, OK: false}
	result, err := call(ctx, svc, req)
	if err != nil {
		resp.Error = &service.Error{Code: "operation_failed", Message: err.Error()}
		return resp
	}
	data, err := json.Marshal(result)
	if err != nil {
		resp.Error = &service.Error{Code: "encode_failed", Message: err.Error()}
		return resp
	}
	resp.OK = true
	resp.Result = data
	return resp
}

func call(ctx context.Context, svc service.Service, req service.Request) (any, error) {
	switch req.Method {
	case service.MethodSearch:
		var p service.SearchParams
		if err := decodeParams(req.Params, &p); err != nil {
			return nil, err
		}
		return svc.Search(ctx, p)
	case service.MethodFetch:
		var p service.FetchParams
		if err := decodeParams(req.Params, &p); err != nil {
			return nil, err
		}
		return svc.Fetch(ctx, p)
	case service.MethodGithub:
		var p service.URLParams
		if err := decodeParams(req.Params, &p); err != nil {
			return nil, err
		}
		return svc.GithubReadme(ctx, p)
	case service.MethodArticle:
		var p service.ArticleParams
		if err := decodeParams(req.Params, &p); err != nil {
			return nil, err
		}
		return svc.Article(ctx, p)
	case service.MethodStats:
		return svc.Stats(ctx)
	case service.MethodPing:
		return "pong", nil
	default:
		return nil, fmt.Errorf("unknown method %q", req.Method)
	}
}

func decodeParams(raw json.RawMessage, dst any) error {
	if len(raw) == 0 {
		raw = json.RawMessage(`{}`)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("invalid params: %w", err)
	}
	return nil
}

func readMessage(r *bufio.Reader) ([]byte, error) {
	var buf []byte
	for {
		chunk, err := r.ReadSlice('\n')
		buf = append(buf, chunk...)
		if len(buf) > maxMessage {
			return nil, fmt.Errorf("message too large")
		}
		if err == nil {
			return buf, nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if errors.Is(err, io.EOF) && len(buf) > 0 {
			return buf, nil
		}
		return nil, err
	}
}

func writeResponse(w io.Writer, resp service.Response) {
	data, err := json.Marshal(resp)
	if err != nil {
		return
	}
	data = append(data, '\n')
	_, _ = w.Write(data)
}

func writePID(dir string, pid int) {
	_ = os.WriteFile(filepath.Join(dir, "daemon.pid"), []byte(fmt.Sprint(pid)), 0o600)
}

// StatsWithDaemon marks stats as coming from the shared daemon.
func StatsWithDaemon(s model.Stats, socket string, pid int) model.Stats {
	s.Daemon = true
	s.Socket = socket
	s.PID = pid
	return s
}
