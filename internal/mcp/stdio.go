package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"sync"
)

const maxStdioMessage = 10 << 20

// ServeStdio speaks newline-delimited JSON-RPC over stdin/stdout until EOF or
// context cancellation. Requests run concurrently (bounded), except
// initialize/discover, which are answered in order so a legacy client can
// never race its handshake.
func ServeStdio(ctx context.Context, srv *Server) error {
	lines := make(chan []byte)
	readErr := make(chan error, 1)
	go func() {
		in := bufio.NewScanner(os.Stdin)
		in.Buffer(make([]byte, 64<<10), maxStdioMessage)
		for in.Scan() {
			line := bytes.TrimSpace(in.Bytes())
			if len(line) == 0 {
				continue
			}
			copied := append([]byte(nil), line...)
			select {
			case lines <- copied:
			case <-ctx.Done():
				return
			}
		}
		readErr <- in.Err()
	}()

	out := &syncWriter{w: os.Stdout}
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	handle := func(req Request) {
		res, rpcErr := srv.Handle(ctx, req)
		out.write(Response{JSONRPC: "2.0", ID: req.ID, Result: res, Error: rpcErr})
	}

	for {
		select {
		case <-ctx.Done():
			wg.Wait()
			return nil
		case line := <-lines:
			var req Request
			if err := json.Unmarshal(line, &req); err != nil {
				out.write(Response{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &RPCError{Code: CodeParseError, Message: "parse error"}})
				continue
			}
			if req.JSONRPC == "" {
				req.JSONRPC = "2.0"
			}
			if req.IsNotification() {
				_, _ = srv.Handle(ctx, req)
				continue
			}
			if req.Method == "initialize" || req.Method == "server/discover" {
				handle(req)
				continue
			}
			wg.Add(1)
			sem <- struct{}{}
			go func(req Request) {
				defer wg.Done()
				defer func() { <-sem }()
				handle(req)
			}(req)
		case err := <-readErr:
			wg.Wait()
			if err != nil && err != io.EOF {
				return err
			}
			return nil
		}
	}
}

type syncWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (s *syncWriter) write(resp Response) {
	data, err := json.Marshal(resp)
	if err != nil {
		return
	}
	data = append(data, '\n')
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _ = s.w.Write(data)
}
