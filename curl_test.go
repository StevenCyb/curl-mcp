package main

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// newExec creates a MockRunner-backed curlExecutor for testing.
func newExec(t *testing.T) (*curlExecutor, *Mockrunner) {
	t.Helper()
	ctrl := gomock.NewController(t)
	m := NewMockrunner(ctrl)
	return &curlExecutor{r: m}, m
}

func okResult(body string) *curlResult {
	return &curlResult{
		stdout:   "HTTP/1.1 200 OK\r\ncontent-type: application/json\r\n\r\n" + body,
		exitCode: 0,
	}
}

func getText(t *testing.T, result map[string]any) string {
	t.Helper()
	content, ok := result["content"].([]map[string]any)
	require.True(t, ok && len(content) > 0, "content envelope missing or empty: %#v", result)
	text, ok := content[0]["text"].(string)
	require.True(t, ok, "text is not a string: %T", content[0]["text"])
	return text
}

func TestHandleGet_Success(t *testing.T) {
	exec, m := newExec(t)
	m.EXPECT().Run(gomock.Any(), gomock.Any()).Return(okResult(`{"ok":true}`), nil)
	result, err := exec.handleGet(map[string]any{"url": "https://example.com"})
	require.NoError(t, err)
	text := getText(t, result)
	assert.Contains(t, text, "Curl GET Request: https://example.com")
	assert.Contains(t, text, `{"ok":true}`)
}

func TestHandleGet_FollowRedirectsDefault(t *testing.T) {
	exec, m := newExec(t)
	m.EXPECT().Run(gomock.Any(), gomock.Any()).DoAndReturn(func(args []string, _ int) (*curlResult, error) {
		assert.Contains(t, args, "-L", "expected -L flag when follow_redirects is not set")
		return okResult(""), nil
	})
	_, _ = exec.handleGet(map[string]any{"url": "https://example.com"})
}

func TestHandleGet_NoFollowRedirects(t *testing.T) {
	exec, m := newExec(t)
	m.EXPECT().Run(gomock.Any(), gomock.Any()).DoAndReturn(func(args []string, _ int) (*curlResult, error) {
		assert.NotContains(t, args, "-L", "unexpected -L flag when follow_redirects=false")
		return okResult(""), nil
	})
	_, _ = exec.handleGet(map[string]any{
		"url":              "https://example.com",
		"follow_redirects": false,
	})
}

func TestHandleGet_WithHeaders(t *testing.T) {
	exec, m := newExec(t)
	m.EXPECT().Run(gomock.Any(), gomock.Any()).DoAndReturn(func(args []string, _ int) (*curlResult, error) {
		assert.Contains(t, args, "Authorization: Bearer tok")
		assert.Contains(t, args, "X-Foo: bar")
		return okResult(""), nil
	})
	_, _ = exec.handleGet(map[string]any{
		"url":     "https://example.com",
		"headers": []any{"Authorization: Bearer tok", "X-Foo: bar"},
	})
}

func TestHandleGet_TimeoutClamped(t *testing.T) {
	exec, m := newExec(t)
	m.EXPECT().Run(gomock.Any(), gomock.Any()).DoAndReturn(func(args []string, _ int) (*curlResult, error) {
		assert.Contains(t, args, "30", "expected timeout clamped to 30")
		return okResult(""), nil
	})
	_, _ = exec.handleGet(map[string]any{
		"url":     "https://example.com",
		"timeout": float64(999),
	})
}

func TestHandleGet_InvalidURL(t *testing.T) {
	tests := []struct{ url string }{
		{"ftp://example.com"},
		{"not-a-url"},
		{""},
	}
	for _, tc := range tests {
		exec, _ := newExec(t)
		_, err := exec.handleGet(map[string]any{"url": tc.url})
		assert.Error(t, err, "expected error for url %q", tc.url)
	}
}

func TestHandleGet_ExecutorError(t *testing.T) {
	exec, m := newExec(t)
	m.EXPECT().Run(gomock.Any(), gomock.Any()).Return(nil, fmt.Errorf("network failure"))
	_, err := exec.handleGet(map[string]any{"url": "https://example.com"})
	require.Error(t, err)
	require.ErrorContains(t, err, "network failure")
}

func TestHandlePost_Success(t *testing.T) {
	exec, m := newExec(t)
	m.EXPECT().Run(gomock.Any(), gomock.Any()).DoAndReturn(func(args []string, _ int) (*curlResult, error) {
		assert.Contains(t, args, "POST")
		assert.Contains(t, args, `{"name":"test"}`)
		return okResult(`{"created":true}`), nil
	})
	result, err := exec.handlePost(map[string]any{
		"url":  "https://example.com/api",
		"data": `{"name":"test"}`,
	})
	require.NoError(t, err)
	text := getText(t, result)
	assert.Contains(t, text, "Curl POST Request")
}

func TestHandlePost_DefaultContentType(t *testing.T) {
	exec, m := newExec(t)
	m.EXPECT().Run(gomock.Any(), gomock.Any()).DoAndReturn(func(args []string, _ int) (*curlResult, error) {
		assert.Contains(t, args, "Content-Type: application/json")
		return okResult(""), nil
	})
	_, _ = exec.handlePost(map[string]any{
		"url":  "https://example.com",
		"data": "{}",
	})
}

func TestHandlePost_CustomContentType(t *testing.T) {
	exec, m := newExec(t)
	m.EXPECT().Run(gomock.Any(), gomock.Any()).DoAndReturn(func(args []string, _ int) (*curlResult, error) {
		assert.Contains(t, args, "Content-Type: application/x-www-form-urlencoded")
		return okResult(""), nil
	})
	_, _ = exec.handlePost(map[string]any{
		"url":          "https://example.com",
		"data":         "a=b",
		"content_type": "application/x-www-form-urlencoded",
	})
}

func TestHandlePost_EmptyData(t *testing.T) {
	exec, _ := newExec(t)
	_, err := exec.handlePost(map[string]any{
		"url":  "https://example.com",
		"data": "",
	})
	assert.Error(t, err)
}

func TestHandlePost_InvalidURL(t *testing.T) {
	exec, _ := newExec(t)
	_, err := exec.handlePost(map[string]any{
		"url":  "ftp://example.com",
		"data": "{}",
	})
	assert.Error(t, err)
}

func TestHandleCustom_Success(t *testing.T) {
	exec, m := newExec(t)
	m.EXPECT().Run(gomock.Any(), gomock.Any()).Return(okResult("pong"), nil)
	result, err := exec.handleCustom(map[string]any{
		"args": []any{"-X", "GET", "https://example.com"},
	})
	require.NoError(t, err)
	text := getText(t, result)
	assert.Contains(t, text, "CUSTOM")
}

func TestHandleCustom_EmptyArgs(t *testing.T) {
	exec, _ := newExec(t)
	_, err := exec.handleCustom(map[string]any{
		"args": []any{},
	})
	assert.Error(t, err)
}

func TestHandleCustom_BlockedFlags(t *testing.T) {
	blocked := []string{
		"--config", "-K",
		"--output", "-o",
		"--remote-name", "-O",
		"--upload-file", "-T",
		"--form", "-F",
		"--data-binary",
		"--trace", "--trace-ascii",
	}
	for _, flag := range blocked {
		exec, _ := newExec(t)
		_, err := exec.handleCustom(map[string]any{
			"args": []any{flag, "https://example.com"},
		})
		assert.Error(t, err, "expected error for blocked flag %q", flag)
	}
}

func TestHandleDownload_MetadataOnly(t *testing.T) {
	headResult := &curlResult{stdout: "HTTP/1.1 200 OK\r\ncontent-length: 42\r\n\r\n", exitCode: 0}
	exec, m := newExec(t)
	m.EXPECT().Run(gomock.Any(), gomock.Any()).DoAndReturn(func(args []string, _ int) (*curlResult, error) {
		assert.Contains(t, args, "-I", "expected HEAD flag in metadata call")
		return headResult, nil
	})
	result, err := exec.handleDownload(map[string]any{
		"url": "https://example.com/file.bin",
	})
	require.NoError(t, err)
	text := getText(t, result)
	assert.Contains(t, text, "Metadata only")
}

func TestHandleDownload_WithOutputFile(t *testing.T) {
	headResult := &curlResult{stdout: "HTTP/1.1 200 OK\r\n\r\n", exitCode: 0}
	dlResult := &curlResult{exitCode: 0}
	exec, m := newExec(t)
	gomock.InOrder(
		m.EXPECT().Run(gomock.Any(), gomock.Any()).Return(headResult, nil),
		m.EXPECT().Run(gomock.Any(), gomock.Any()).DoAndReturn(func(args []string, _ int) (*curlResult, error) {
			assert.Contains(t, args, "-o", "expected -o flag in download call")
			return dlResult, nil
		}),
	)
	result, err := exec.handleDownload(map[string]any{
		"url":         "https://example.com/file.bin",
		"output_file": "/tmp/file.bin",
	})
	require.NoError(t, err)
	text := getText(t, result)
	assert.Contains(t, text, "File saved to: /tmp/file.bin")
}

func TestHandleDownload_InvalidURL(t *testing.T) {
	exec, _ := newExec(t)
	_, err := exec.handleDownload(map[string]any{
		"url": "ftp://example.com",
	})
	assert.Error(t, err)
}

func TestHandleDownload_HeadError(t *testing.T) {
	exec, m := newExec(t)
	m.EXPECT().Run(gomock.Any(), gomock.Any()).Return(nil, fmt.Errorf("connection refused"))
	_, err := exec.handleDownload(map[string]any{"url": "https://example.com"})
	require.Error(t, err)
}

func TestCall_UnknownTool(t *testing.T) {
	exec, _ := newExec(t)
	_, err := exec.call("no_such_tool", nil)
	require.Error(t, err)
	assert.ErrorContains(t, err, "no_such_tool")
}

func TestValidateURL(t *testing.T) {
	tests := []struct {
		url  string
		want bool
	}{
		{"https://example.com", true},
		{"http://example.com/path?q=1", true},
		{"ftp://example.com", false},
		{"file:///etc/passwd", false},
		{"not-a-url", false},
		{"", false},
		{"https://", false},
	}
	for _, tc := range tests {
		err := validateURL(tc.url)
		if tc.want {
			assert.NoError(t, err, "url %q should be valid", tc.url)
		} else {
			assert.Error(t, err, "url %q should be invalid", tc.url)
		}
	}
}

func TestValidateCurlArgs_AllowsSafeFlags(t *testing.T) {
	safe := []string{"-X", "GET", "-H", "Accept: */*", "https://example.com"}
	assert.NoError(t, validateCurlArgs(safe))
}

func TestValidateCurlArgs_BlocksEqualsForm(t *testing.T) {
	assert.Error(t, validateCurlArgs([]string{"--config=evil"}))
}

func TestFormatResponse_SplitsHeadersAndBody(t *testing.T) {
	res := &curlResult{stdout: "HTTP/1.1 200 OK\r\n\r\nbody content", exitCode: 0}
	out := formatResponse(res, "GET", "https://x.com")
	text := getText(t, out)
	assert.Contains(t, text, "Headers:")
	assert.Contains(t, text, "Body:")
	assert.Contains(t, text, "body content")
}

func TestFormatResponse_NoSplitFallsBack(t *testing.T) {
	res := &curlResult{stdout: "raw output no crlf", exitCode: 0}
	out := formatResponse(res, "GET", "https://x.com")
	text := getText(t, out)
	assert.Contains(t, text, "Response:")
}

func TestFormatResponse_IncludesStderr(t *testing.T) {
	res := &curlResult{stdout: "", stderr: "SSL error", exitCode: 60}
	out := formatResponse(res, "GET", "https://x.com")
	text := getText(t, out)
	assert.Contains(t, text, "Errors/Warnings:")
	assert.Contains(t, text, "SSL error")
}

func TestLimitedBuffer_Truncates(t *testing.T) {
	var b limitedBuffer
	b.limit = 5
	n, err := b.Write([]byte("hello world"))
	require.NoError(t, err)
	assert.Equal(t, 11, n, "Write should report full len")
	assert.Equal(t, "hello", b.String(), "expected truncation to 5 bytes")
	_, _ = b.Write([]byte("more"))
	assert.Equal(t, 5, b.Len(), "expected length to stay at 5")
}

func TestArgHelpers(t *testing.T) {
	args := map[string]any{
		"str":   "hello",
		"num":   float64(42),
		"flag":  true,
		"slice": []any{"a", "b"},
	}

	assert.Equal(t, "hello", stringArg(args, "str", "def"))
	assert.Equal(t, "def", stringArg(args, "missing", "def"))
	assert.Equal(t, 42, intArg(args, "num", 0))
	assert.Equal(t, 7, intArg(args, "missing", 7))
	assert.True(t, boolArg(args, "flag", false))
	assert.True(t, boolArg(args, "missing", true))
	assert.True(t, boolArg(map[string]any{"x": "True"}, "x", false), "'True' should coerce to true")
	assert.False(t, boolArg(map[string]any{"x": "false"}, "x", true), "'false' should coerce to false")
	slice := stringSlice(args, "slice")
	assert.Equal(t, []string{"a", "b"}, slice)
	assert.Nil(t, stringSlice(args, "missing"))
}

func TestClamp(t *testing.T) {
	tests := []struct{ v, min, max, want int }{
		{5, 1, 10, 5},
		{0, 1, 10, 1},
		{99, 1, 10, 10},
		{1, 1, 1, 1},
	}
	for _, tc := range tests {
		assert.Equal(t, tc.want, clamp(tc.v, tc.min, tc.max), "clamp(%d,%d,%d)", tc.v, tc.min, tc.max)
	}
}
