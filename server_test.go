package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func newTestServer(t *testing.T) *server {
	t.Helper()
	exec, m := newExec(t)
	m.EXPECT().Run(gomock.Any(), gomock.Any()).
		Return(&curlResult{stdout: "HTTP/1.1 200 OK\r\n\r\nok", exitCode: 0}, nil).
		AnyTimes()
	return &server{curl: exec}
}

func rawID(t *testing.T, n int) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(n)
	require.NoError(t, err)
	return b
}

func makeReq(t *testing.T, method string, params any, id int) *rpcRequest {
	t.Helper()
	req := &rpcRequest{
		JSONRPC: "2.0",
		ID:      rawID(t, id),
		Method:  method,
	}
	if params != nil {
		b, err := json.Marshal(params)
		require.NoError(t, err)
		req.Params = b
	}
	return req
}

func TestDispatch_Initialize(t *testing.T) {
	s := newTestServer(t)
	resp := s.dispatch(makeReq(t, "initialize", map[string]any{
		"protocolVersion": "2024-11-05",
		"clientInfo":      map[string]any{"name": "test", "version": "1"},
	}, 1))
	require.Nil(t, resp.Error)
	result, ok := resp.Result.(map[string]any)
	require.True(t, ok, "result is not a map")
	assert.Equal(t, "2024-11-05", result["protocolVersion"])
	info, _ := result["serverInfo"].(map[string]any)
	assert.Equal(t, "curl-mcp-server", info["name"])
}

func TestDispatch_Ping(t *testing.T) {
	resp := newTestServer(t).dispatch(makeReq(t, "ping", nil, 2))
	assert.Nil(t, resp.Error)
}

func TestDispatch_ToolsList(t *testing.T) {
	resp := newTestServer(t).dispatch(makeReq(t, "tools/list", nil, 3))
	require.Nil(t, resp.Error)
	result, ok := resp.Result.(map[string]any)
	require.True(t, ok)
	tools, ok := result["tools"].([]map[string]any)
	require.True(t, ok, "tools is not []map[string]any: %T", result["tools"])
	assert.Len(t, tools, 4)
	names := make(map[string]bool)
	for _, tool := range tools {
		names[tool["name"].(string)] = true
	}
	for _, want := range []string{"curl_get", "curl_post", "curl_custom", "curl_download"} {
		assert.True(t, names[want], "tool %q not found in list", want)
	}
}

func TestDispatch_UnknownMethod(t *testing.T) {
	resp := newTestServer(t).dispatch(makeReq(t, "no/such/method", nil, 4))
	require.NotNil(t, resp.Error)
	assert.Equal(t, codeMethodNotFound, resp.Error.Code)
}

func TestDispatch_ToolCall_Success(t *testing.T) {
	resp := newTestServer(t).dispatch(makeReq(t, "tools/call", map[string]any{
		"name":      "curl_get",
		"arguments": map[string]any{"url": "https://example.com"},
	}, 5))
	assert.Nil(t, resp.Error)
}

func TestDispatch_ToolCall_InvalidParams(t *testing.T) {
	req := &rpcRequest{
		JSONRPC: "2.0",
		ID:      rawID(t, 6),
		Method:  "tools/call",
		Params:  json.RawMessage(`not json`),
	}
	resp := newTestServer(t).dispatch(req)
	require.NotNil(t, resp.Error)
	assert.Equal(t, codeInvalidParams, resp.Error.Code)
}

func TestDispatch_ToolCall_UnknownTool(t *testing.T) {
	resp := newTestServer(t).dispatch(makeReq(t, "tools/call", map[string]any{
		"name":      "no_such_tool",
		"arguments": map[string]any{},
	}, 7))
	require.NotNil(t, resp.Error)
	assert.Equal(t, codeInternalError, resp.Error.Code)
}

func TestRunRW_MultipleMessages(t *testing.T) {
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	require.NoError(t, newTestServer(t).runRW(strings.NewReader(input), &out))

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	require.Len(t, lines, 3, "expected 3 responses")
	for i, line := range lines {
		var resp rpcResponse
		require.NoError(t, json.Unmarshal([]byte(line), &resp), "response %d is not valid JSON", i+1)
		assert.Nil(t, resp.Error, "response %d should have no error", i+1)
	}
}

func TestRunRW_SkipsMalformedLines(t *testing.T) {
	input := "not json\n{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"ping\"}\n"
	var out bytes.Buffer
	require.NoError(t, newTestServer(t).runRW(strings.NewReader(input), &out))
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	assert.Len(t, lines, 1, "malformed line should be skipped")
}

func TestRunRW_SkipsNotifications(t *testing.T) {
	input := "{\"jsonrpc\":\"2.0\",\"id\":null,\"method\":\"ping\"}\n{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"ping\"}\n"
	var out bytes.Buffer
	require.NoError(t, newTestServer(t).runRW(strings.NewReader(input), &out))
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	assert.Len(t, lines, 1, "notification (id=null) should be skipped")
}

func TestRunRW_EmptyInput(t *testing.T) {
	var out bytes.Buffer
	require.NoError(t, newTestServer(t).runRW(strings.NewReader(""), &out))
	assert.Zero(t, out.Len(), "expected no output for empty input")
}
