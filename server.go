package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
)

const fourMB = 4 << 20

// JSON-RPC / MCP error codes.
const (
	codeInvalidParams  = -32602
	codeMethodNotFound = -32601
	codeInternalError  = -32603
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type server struct {
	curl *curlExecutor
}

func newServer() *server {
	return &server{curl: &curlExecutor{r: defaultRunner{}}}
}

func (s *server) run() error {
	return s.runRW(os.Stdin, os.Stdout)
}

func (s *server) runRW(r io.Reader, w io.Writer) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, fourMB), fourMB)
	enc := json.NewEncoder(w)

	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}

		var req rpcRequest
		if err := json.Unmarshal(line, &req); err != nil {
			continue
		}

		if len(req.ID) == 0 || string(req.ID) == "null" {
			continue
		}

		if err := enc.Encode(s.dispatch(&req)); err != nil {
			return fmt.Errorf("encode response: %w", err)
		}
	}

	return scanner.Err()
}

func (s *server) dispatch(req *rpcRequest) *rpcResponse {
	switch req.Method {
	case "initialize":
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": "2024-11-05",
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "curl-mcp-server", "version": "1.0.0"},
			},
		}
	case "tools/list":
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"tools": toolList()},
		}
	case "tools/call":
		return s.handleToolCall(req)
	case "ping":
		return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}
	default:
		return errResp(req.ID, codeMethodNotFound, "method not found: "+req.Method)
	}
}

func (s *server) handleToolCall(req *rpcRequest) *rpcResponse {
	var p struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &p); err != nil {
		return errResp(req.ID, codeInvalidParams, "invalid params: "+err.Error())
	}

	result, err := s.curl.call(p.Name, p.Arguments)
	if err != nil {
		return errResp(req.ID, codeInternalError, err.Error())
	}

	return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: result}
}

func errResp(id json.RawMessage, code int, msg string) *rpcResponse {
	return &rpcResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error:   &rpcError{Code: code, Message: msg},
	}
}
