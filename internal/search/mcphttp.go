package search

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/HsnSaboor/websearch-mcp/internal/httpx"
)

// callMCPTool performs a stateless MCP tools/call over Streamable HTTP and
// returns the JSON-RPC result. Both plain JSON and SSE responses are handled,
// which is what makes the free keyless MCP search endpoints usable.
func callMCPTool(ctx context.Context, c *httpx.Client, endpoint, tool string, args any, headers map[string]string) (json.RawMessage, error) {
	payload := map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      tool,
			"arguments": args,
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header = c.Headers()
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	data, err := httpx.ReadBody(resp, 4<<20)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("MCP endpoint: HTTP %d", resp.StatusCode)
	}
	return extractMCPResult(data, resp.Header.Get("Content-Type"))
}

type mcpEnvelope struct {
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func extractMCPResult(data []byte, contentType string) (json.RawMessage, error) {
	try := func(raw []byte) (json.RawMessage, bool) {
		raw = bytes.TrimSpace(raw)
		if len(raw) == 0 || raw[0] != '{' {
			return nil, false
		}
		var env mcpEnvelope
		if err := json.Unmarshal(raw, &env); err != nil {
			return nil, false
		}
		if env.Error != nil {
			return nil, true
		}
		if len(env.Result) == 0 {
			return nil, false
		}
		return env.Result, true
	}
	if res, ok := try(data); ok {
		if res == nil {
			return nil, fmt.Errorf("MCP endpoint returned an error")
		}
		return res, nil
	}
	// SSE: find the last data: line that carries a JSON-RPC envelope.
	var last json.RawMessage
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if res, ok := try([]byte(payload)); ok && res != nil {
			last = res
		}
	}
	if len(last) > 0 {
		return last, nil
	}
	if strings.Contains(strings.ToLower(contentType), "text/event-stream") {
		return nil, fmt.Errorf("MCP endpoint returned no result event")
	}
	return nil, fmt.Errorf("MCP endpoint returned an invalid response")
}

type mcpToolOutput struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	IsError bool `json:"isError"`
}

func decodeMCPToolText(raw json.RawMessage) (string, error) {
	var out mcpToolOutput
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("decode MCP tool result: %w", err)
	}
	if out.IsError {
		for _, c := range out.Content {
			if c.Text != "" {
				return "", fmt.Errorf("%s", c.Text)
			}
		}
		return "", fmt.Errorf("MCP tool returned an error")
	}
	for _, c := range out.Content {
		if c.Type == "text" && c.Text != "" {
			return c.Text, nil
		}
	}
	return "", fmt.Errorf("MCP tool returned no text")
}
