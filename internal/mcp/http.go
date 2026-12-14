package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"time"
)

// ServeHTTP exposes the same request handler over the Streamable HTTP
// transport. It is stateless: every POST is self-contained, so several agent
// sessions can share one listener without session bookkeeping.
func ServeHTTP(ctx context.Context, srv *Server, addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	mux.Handle("/mcp", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			handleHTTPPost(ctx, srv, w, r)
		case http.MethodGet, http.MethodDelete:
			w.Header().Set("Allow", "POST")
			http.Error(w, "stateless server: POST only", http.StatusMethodNotAllowed)
		default:
			w.Header().Set("Allow", "POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	}))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ok\n")
	})
	server := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()
	err = server.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func handleHTTPPost(ctx context.Context, srv *Server, w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxStdioMessage))
	if err != nil {
		http.Error(w, "read error", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()
	var req Request
	if err := json.Unmarshal(body, &req); err != nil {
		writeHTTP(w, http.StatusBadRequest, Response{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &RPCError{Code: CodeParseError, Message: "parse error"}})
		return
	}
	if req.JSONRPC == "" {
		req.JSONRPC = "2.0"
	}
	if req.IsNotification() {
		_, _ = srv.Handle(ctx, req)
		w.WriteHeader(http.StatusAccepted)
		return
	}
	res, rpcErr := srv.Handle(ctx, req)
	status := http.StatusOK
	if rpcErr != nil && rpcErr.Code == CodeUnsupportedVersion {
		status = http.StatusBadRequest
	}
	writeHTTP(w, status, Response{JSONRPC: "2.0", ID: req.ID, Result: res, Error: rpcErr})
}

func writeHTTP(w http.ResponseWriter, status int, resp Response) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(resp)
}
