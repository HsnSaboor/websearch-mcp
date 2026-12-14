package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/HsnSaboor/websearch-mcp/internal/config"
	"github.com/HsnSaboor/websearch-mcp/internal/service"
)

const (
	serverName    = "websearch-mcp"
	serverVersion = "1.0.0"
)

// Server dispatches MCP requests. It is safe for concurrent use.
type Server struct {
	cfg   config.Config
	svc   service.Service
	tools *toolRegistry

	mu                sync.Mutex
	legacyInitialized bool
}

func New(cfg config.Config, svc service.Service, engines []string) *Server {
	return &Server{cfg: cfg, svc: svc, tools: newToolRegistry(cfg, svc, engines)}
}

func (s *Server) serverInfo() Implementation {
	return Implementation{Name: serverName, Title: "Web Search MCP", Version: serverVersion}
}

func (s *Server) capabilities() map[string]any {
	return map[string]any{"tools": map[string]any{"listChanged": false}}
}

func (s *Server) instructions() string {
	return "Use search for web search, webfetch to read a URL, and the fetch* tools for GitHub READMEs and CSDN/Juejin/linux.do articles. Searches are keyless and results are rank-fused across engines."
}

func (s *Server) discover() DiscoverResult {
	return DiscoverResult{
		ResultType:        "complete",
		SupportedVersions: SupportedVersions,
		Capabilities:      s.capabilities(),
		ServerInfo:        s.serverInfo(),
		Instructions:      s.instructions(),
	}
}

func (s *Server) initialize(raw json.RawMessage) (InitializeResult, *RPCError) {
	var p initializeParams
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &p); err != nil {
			return InitializeResult{}, &RPCError{Code: CodeInvalidParams, Message: "invalid initialize params"}
		}
	}
	version := Version202511
	for _, v := range SupportedVersions {
		if v == p.ProtocolVersion {
			version = v
			break
		}
	}
	s.mu.Lock()
	s.legacyInitialized = true
	s.mu.Unlock()
	return InitializeResult{
		ProtocolVersion: version,
		Capabilities:    s.capabilities(),
		ServerInfo:      s.serverInfo(),
		Instructions:    s.instructions(),
	}, nil
}

// Handle processes one request and returns either a result or a JSON-RPC
// error. Notifications return (nil, nil).
func (s *Server) Handle(ctx context.Context, req Request) (any, *RPCError) {
	switch req.Method {
	case "initialize":
		res, err := s.initialize(req.Params)
		if err != nil {
			return nil, err
		}
		return res, nil
	case "server/discover":
		return s.discover(), nil
	case "notifications/initialized", "notifications/cancelled", "notifications/roots/list_changed":
		return nil, nil
	case "ping":
		return map[string]any{}, nil
	}

	meta, rpcErr := s.meta(req.Params)
	if rpcErr != nil {
		return nil, rpcErr
	}
	if meta.ProtocolVersion != "" {
		if !supportedVersion(meta.ProtocolVersion) {
			return nil, &RPCError{
				Code:    CodeUnsupportedVersion,
				Message: "Unsupported protocol version",
				Data: map[string]any{
					"supported": SupportedVersions,
					"requested": meta.ProtocolVersion,
				},
			}
		}
	} else {
		s.mu.Lock()
		initialized := s.legacyInitialized
		s.mu.Unlock()
		if !initialized {
			return nil, &RPCError{Code: CodeInvalidParams, Message: "server not initialized"}
		}
	}

	switch req.Method {
	case "tools/list":
		return ListToolsResult{ResultType: "complete", Tools: s.tools.Tools()}, nil
	case "tools/call":
		return s.callTool(ctx, req.Params)
	case "resources/list":
		return map[string]any{"resultType": "complete", "resources": []any{}}, nil
	case "prompts/list":
		return map[string]any{"resultType": "complete", "prompts": []any{}}, nil
	default:
		return nil, &RPCError{Code: CodeMethodNotFound, Message: fmt.Sprintf("method not found: %s", req.Method)}
	}
}

func (s *Server) callTool(ctx context.Context, raw json.RawMessage) (any, *RPCError) {
	var p callParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, &RPCError{Code: CodeInvalidParams, Message: "invalid tools/call params"}
	}
	if p.Name == "" {
		return nil, &RPCError{Code: CodeInvalidParams, Message: "tool name is required"}
	}
	if _, ok := s.tools.byName[p.Name]; !ok {
		return nil, &RPCError{Code: CodeInvalidParams, Message: fmt.Sprintf("Unknown tool: %s", p.Name)}
	}
	if len(p.Arguments) == 0 {
		p.Arguments = json.RawMessage(`{}`)
	}
	res, err := s.tools.Call(ctx, p.Name, p.Arguments)
	if err != nil {
		return nil, &RPCError{Code: CodeInternal, Message: err.Error()}
	}
	return res, nil
}

func (s *Server) meta(raw json.RawMessage) (requestMeta, *RPCError) {
	if len(raw) == 0 {
		return requestMeta{}, nil
	}
	var envelope struct {
		Meta requestMeta `json:"_meta"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return requestMeta{}, &RPCError{Code: CodeInvalidParams, Message: "invalid request params"}
	}
	return envelope.Meta, nil
}

func supportedVersion(v string) bool {
	for _, s := range SupportedVersions {
		if s == v {
			return true
		}
	}
	return false
}
