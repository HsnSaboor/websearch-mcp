package daemon

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/HsnSaboor/websearch-mcp/internal/config"
	"github.com/HsnSaboor/websearch-mcp/internal/model"
	"github.com/HsnSaboor/websearch-mcp/internal/service"
)

var errTransport = errors.New("daemon unavailable")

// Client talks to the shared daemon and transparently falls back to an
// in-process backend if the daemon cannot be started (restricted sandboxes,
// read-only filesystems, ...). The fallback is correct, just not shared.
type Client struct {
	cfg       config.Config
	fallback  service.Service
	mu        sync.Mutex
	lastSpawn time.Time
}

func NewClient(cfg config.Config, fallback service.Service) *Client {
	return &Client{cfg: cfg, fallback: fallback}
}

func (c *Client) Search(ctx context.Context, p service.SearchParams) (model.SearchResponse, error) {
	var out model.SearchResponse
	err := c.call(ctx, service.MethodSearch, p, &out, true)
	if errors.Is(err, errTransport) {
		return c.fallback.Search(ctx, p)
	}
	return out, err
}

func (c *Client) Fetch(ctx context.Context, p service.FetchParams) (model.FetchResponse, error) {
	var out model.FetchResponse
	err := c.call(ctx, service.MethodFetch, p, &out, true)
	if errors.Is(err, errTransport) {
		return c.fallback.Fetch(ctx, p)
	}
	return out, err
}

func (c *Client) GithubReadme(ctx context.Context, p service.URLParams) (string, error) {
	var out string
	err := c.call(ctx, service.MethodGithub, p, &out, true)
	if errors.Is(err, errTransport) {
		return c.fallback.GithubReadme(ctx, p)
	}
	return out, err
}

func (c *Client) Article(ctx context.Context, p service.ArticleParams) (string, error) {
	var out string
	err := c.call(ctx, service.MethodArticle, p, &out, true)
	if errors.Is(err, errTransport) {
		return c.fallback.Article(ctx, p)
	}
	return out, err
}

func (c *Client) Stats(ctx context.Context) (model.Stats, error) {
	var out model.Stats
	err := c.call(ctx, service.MethodStats, struct{}{}, &out, false)
	if errors.Is(err, errTransport) {
		return c.fallback.Stats(ctx)
	}
	if err == nil {
		out.Daemon = true
		out.Socket = c.cfg.SocketPath
		if pid, err := readPID(c.cfg.RuntimeDir); err == nil {
			out.PID = pid
		}
	}
	return out, err
}

// Stop asks the shared daemon to exit. It is a no-op when no daemon is running.
func (c *Client) Stop(ctx context.Context) error {
	if c.cfg.SocketPath == "" {
		return nil
	}
	var out bool
	err := c.call(ctx, service.MethodStop, struct{}{}, &out, false)
	if errors.Is(err, errTransport) {
		return nil
	}
	return err
}

// Engines mirrors the local backend's compiled-in engine list; it is static
// configuration, not daemon state.
func (c *Client) Engines() []string { return c.fallback.Engines() }

var idCounter atomic.Int64

func (c *Client) call(ctx context.Context, method string, params, out any, spawn bool) error {
	if c.cfg.SocketPath == "" {
		return errTransport
	}
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	req := service.Request{ID: idCounter.Add(1), Method: method, Params: raw}
	resp, err := c.roundTrip(ctx, req)
	if err != nil {
		if !spawn || !c.ensureDaemon(ctx) {
			return errTransport
		}
		resp, err = c.roundTrip(ctx, req)
		if err != nil {
			return errTransport
		}
	}
	if !resp.OK {
		if resp.Error != nil {
			return fmt.Errorf("%s", resp.Error.Message)
		}
		return fmt.Errorf("daemon request failed")
	}
	if out == nil || len(resp.Result) == 0 {
		return nil
	}
	return json.Unmarshal(resp.Result, out)
}

func (c *Client) roundTrip(ctx context.Context, req service.Request) (service.Response, error) {
	d := net.Dialer{Timeout: 2 * time.Second}
	conn, err := d.DialContext(ctx, "unix", c.cfg.SocketPath)
	if err != nil {
		return service.Response{}, err
	}
	defer conn.Close()
	deadline := time.Now().Add(2 * time.Minute)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = conn.SetDeadline(deadline)
	data, err := json.Marshal(req)
	if err != nil {
		return service.Response{}, err
	}
	if _, err := conn.Write(append(data, '\n')); err != nil {
		return service.Response{}, err
	}
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		return service.Response{}, err
	}
	var resp service.Response
	if err := json.Unmarshal(line, &resp); err != nil {
		return service.Response{}, err
	}
	return resp, nil
}

// ensureDaemon starts the daemon once and waits briefly for its socket.
func (c *Client) ensureDaemon(ctx context.Context) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ping(ctx) {
		return true
	}
	// A recent failed spawn should not be retried on every tool call.
	if !c.lastSpawn.IsZero() && time.Since(c.lastSpawn) < 5*time.Second {
		return false
	}
	c.lastSpawn = time.Now()

	if err := os.MkdirAll(c.cfg.RuntimeDir, 0o700); err != nil {
		return false
	}
	lock, err := acquireLock(filepath.Join(c.cfg.RuntimeDir, "spawn.lock"))
	if err != nil {
		// Another session is already spawning; just wait for the socket.
		return c.waitForSocket(ctx, 3*time.Second)
	}
	defer lock.Close()
	if c.ping(ctx) {
		return true
	}
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	devnull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return false
	}
	defer devnull.Close()
	logFile, err := os.OpenFile(filepath.Join(c.cfg.RuntimeDir, "daemon.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return false
	}
	defer logFile.Close()
	cmd := exec.Command(exe, daemonArgs(c.cfg)...)
	cmd.Stdin = devnull
	cmd.Stdout = devnull
	cmd.Stderr = logFile
	cmd.Env = os.Environ()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return false
	}
	_ = cmd.Process.Release()
	return c.waitForSocket(ctx, 3*time.Second)
}

func (c *Client) waitForSocket(ctx context.Context, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if c.ping(ctx) {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(25 * time.Millisecond):
		}
	}
	return false
}

func (c *Client) ping(ctx context.Context) bool {
	req := service.Request{ID: 0, Method: service.MethodPing}
	resp, err := c.roundTrip(ctx, req)
	return err == nil && resp.OK
}

// daemonArgs forwards the client's resolved settings so the shared daemon
// behaves exactly as the session that spawned it would have.
func daemonArgs(cfg config.Config) []string {
	args := []string{"daemon", "--socket", cfg.SocketPath, "--idle-timeout", cfg.IdleTimeout.String()}
	if len(cfg.Engines) > 0 {
		args = append(args, "--engines", strings.Join(cfg.Engines, ","))
	}
	return args
}

func readPID(dir string) (int, error) {
	data, err := os.ReadFile(filepath.Join(dir, "daemon.pid"))
	if err != nil {
		return 0, err
	}
	var pid int
	_, err = fmt.Sscan(string(data), &pid)
	return pid, err
}
