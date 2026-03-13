package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"strings"
	"time"
)

const maxOutput = 1 << 20 // 1 MB per response

// runner abstracts the curl subprocess invocation for testing.
type runner interface {
	Run(args []string, timeout int) (*curlResult, error)
}

// defaultRunner is the production runner that calls execute.
type defaultRunner struct{}

func (defaultRunner) Run(args []string, timeout int) (*curlResult, error) {
	return execute(args, timeout)
}

// curlExecutor runs curl subprocesses and implements all MCP tools.
// The r field is injectable for testing; production code uses defaultRunner.
type curlExecutor struct {
	r runner
}

type curlResult struct {
	stdout   string
	stderr   string
	exitCode int
}

// call dispatches a tool call by name.
func (c *curlExecutor) call(name string, args map[string]any) (map[string]any, error) {
	switch name {
	case "curl_get":
		return c.handleGet(args)
	case "curl_post":
		return c.handlePost(args)
	case "curl_custom":
		return c.handleCustom(args)
	case "curl_download":
		return c.handleDownload(args)
	default:
		return nil, fmt.Errorf("unknown tool: %s", name)
	}
}

func (c *curlExecutor) handleGet(args map[string]any) (map[string]any, error) {
	u := requireString(args, "url")
	if err := validateURL(u); err != nil {
		return nil, err
	}

	timeout := clamp(intArg(args, "timeout", 10), 1, 30)
	curlArgs := []string{"-s", "-i", "--max-time", itoa(timeout)}

	if boolArg(args, "follow_redirects", true) {
		curlArgs = append(curlArgs, "-L")
	}
	for _, h := range stringSlice(args, "headers") {
		curlArgs = append(curlArgs, "-H", h)
	}
	curlArgs = append(curlArgs, u)

	res, err := c.r.Run(curlArgs, timeout)
	if err != nil {
		return nil, err
	}
	return formatResponse(res, "GET", u), nil
}

func (c *curlExecutor) handlePost(args map[string]any) (map[string]any, error) {
	u := requireString(args, "url")
	if err := validateURL(u); err != nil {
		return nil, err
	}
	data := requireString(args, "data")
	if data == "" {
		return nil, fmt.Errorf("data is required")
	}

	timeout := clamp(intArg(args, "timeout", 10), 1, 30)
	ct := stringArg(args, "content_type", "application/json")

	curlArgs := []string{
		"-s", "-i", "-X", "POST",
		"--max-time", itoa(timeout),
		"-H", "Content-Type: " + ct,
		"-d", data,
	}
	for _, h := range stringSlice(args, "headers") {
		curlArgs = append(curlArgs, "-H", h)
	}
	curlArgs = append(curlArgs, u)

	res, err := c.r.Run(curlArgs, timeout)
	if err != nil {
		return nil, err
	}
	return formatResponse(res, "POST", u), nil
}

func (c *curlExecutor) handleCustom(args map[string]any) (map[string]any, error) {
	rawArgs := stringSlice(args, "args")
	if len(rawArgs) == 0 {
		return nil, fmt.Errorf("args is required")
	}
	if err := validateCurlArgs(rawArgs); err != nil {
		return nil, err
	}

	timeout := clamp(intArg(args, "timeout", 10), 1, 30)
	curlArgs := append([]string{"-s", "-i", "--max-time", itoa(timeout)}, rawArgs...)

	res, err := c.r.Run(curlArgs, timeout)
	if err != nil {
		return nil, err
	}
	return formatResponse(res, "CUSTOM", strings.Join(rawArgs, " ")), nil
}

func (c *curlExecutor) handleDownload(args map[string]any) (map[string]any, error) {
	u := requireString(args, "url")
	if err := validateURL(u); err != nil {
		return nil, err
	}

	timeout := clamp(intArg(args, "timeout", 30), 1, 30)
	outputFile := stringArg(args, "output_file", "")

	meta, err := c.r.Run([]string{"-s", "-I", "--max-time", itoa(timeout), u}, timeout)
	if err != nil {
		return nil, err
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Download operation for: %s\n\nMetadata:\n%s\n", u, meta.stdout)

	if outputFile != "" {
		if _, err := c.r.Run([]string{"-s", "--max-time", itoa(timeout), "-o", outputFile, u}, timeout); err != nil {
			return nil, err
		}
		fmt.Fprintf(&b, "\nFile saved to: %s\n", outputFile)
	} else {
		b.WriteString("\nMetadata only (no file downloaded)\n")
	}

	if meta.stderr != "" {
		fmt.Fprintf(&b, "\nErrors: %s", meta.stderr)
	}
	return textContent(b.String()), nil
}

func execute(args []string, timeoutSec int) (*curlResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutSec)*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "curl", args...)

	var stdout limitedBuffer
	stdout.limit = maxOutput
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	exitCode := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			if ctx.Err() != nil {
				return nil, fmt.Errorf("curl timed out after %ds", timeoutSec)
			}
			return nil, fmt.Errorf("curl execution failed: %w", err)
		}
	}

	return &curlResult{
		stdout:   stdout.String(),
		stderr:   stderr.String(),
		exitCode: exitCode,
	}, nil
}

type limitedBuffer struct {
	bytes.Buffer

	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if remaining := b.limit - b.Len(); remaining > 0 {
		if len(p) > remaining {
			p = p[:remaining]
		}
		b.Buffer.Write(p)
	}
	return n, nil
}

func validateURL(raw string) error {
	p, err := url.Parse(raw)
	if err != nil || (p.Scheme != "http" && p.Scheme != "https") || p.Host == "" {
		return fmt.Errorf("only HTTP and HTTPS URLs are allowed")
	}
	return nil
}

func validateCurlArgs(args []string) error {
	blockedFlags := []string{
		"--config", "-K",
		"--output", "-o",
		"--remote-name", "-O",
		"--upload-file", "-T",
		"--form", "-F",
		"--data-binary",
		"--trace", "--trace-ascii",
	}
	for _, arg := range args {
		for _, bad := range blockedFlags {
			if arg == bad || strings.HasPrefix(arg, bad+"=") {
				return fmt.Errorf("blocked curl flag: %s", bad)
			}
		}
	}
	return nil
}

func formatResponse(res *curlResult, method, target string) map[string]any {
	var b strings.Builder
	fmt.Fprintf(&b, "Curl %s Request: %s\nExit Code: %d\n\n", method, target, res.exitCode)

	if res.stdout != "" {
		if idx := strings.Index(res.stdout, "\r\n\r\n"); idx != -1 {
			fmt.Fprintf(&b, "Headers:\n%s\n\nBody:\n%s", res.stdout[:idx], res.stdout[idx+4:])
		} else {
			fmt.Fprintf(&b, "Response:\n%s", res.stdout)
		}
	}
	if res.stderr != "" {
		fmt.Fprintf(&b, "\n\nErrors/Warnings:\n%s", res.stderr)
	}
	return textContent(b.String())
}

func textContent(text string) map[string]any {
	return map[string]any{
		"content": []map[string]any{{"type": "text", "text": text}},
	}
}

func requireString(args map[string]any, key string) string {
	s, _ := args[key].(string)
	return s
}

func stringArg(args map[string]any, key, def string) string {
	if s, ok := args[key].(string); ok {
		return s
	}
	return def
}

func intArg(args map[string]any, key string, def int) int {
	switch v := args[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	}
	return def
}

func boolArg(args map[string]any, key string, def bool) bool {
	switch v := args[key].(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(v, "true")
	}
	return def
}

func stringSlice(args map[string]any, key string) []string {
	v, exists := args[key]
	if !exists || v == nil {
		return nil
	}
	raw, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func itoa(n int) string {
	return fmt.Sprintf("%d", n)
}

func toolList() []map[string]any {
	return []map[string]any{
		{
			"name":        "curl_get",
			"description": "Execute a GET request using curl",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"url":     prop("The URL to request"),
					"headers": nullableArrayProp("Optional headers in format \"Key: Value\""),
					"timeout": map[string]any{
						"type": "number", "description": "Timeout in seconds (max 30)",
						"maximum": 30, "default": 10,
					},
				},
				"required": []string{"url"},
			},
		},
		{
			"name":        "curl_post",
			"description": "Execute a POST request using curl",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"url":  prop("The URL to request"),
					"data": prop("POST data to send"),
					"content_type": map[string]any{
						"type": "string", "description": "Content-Type header", "default": "application/json",
					},
					"headers": nullableArrayProp("Optional headers in format \"Key: Value\""),
					"timeout": map[string]any{
						"type": "number", "description": "Timeout in seconds (max 30)",
						"maximum": 30, "default": 10,
					},
				},
				"required": []string{"url", "data"},
			},
		},
		{
			"name":        "curl_custom",
			"description": "Execute a custom curl command with full control",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"args": arrayProp("Curl arguments (without the curl command itself)"),
					"timeout": map[string]any{
						"type": "number", "description": "Timeout in seconds (max 30)",
						"maximum": 30, "default": 10,
					},
				},
				"required": []string{"args"},
			},
		},
		{
			"name":        "curl_download",
			"description": "Download a file using curl and return metadata",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"url":         prop("The URL to download from"),
					"output_file": prop("Output file path (optional, uses URL filename if not provided)"),
					"timeout": map[string]any{
						"type": "number", "description": "Timeout in seconds (max 30)",
						"maximum": 30, "default": 30,
					},
				},
				"required": []string{"url"},
			},
		},
	}
}

func prop(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

func arrayProp(description string) map[string]any {
	return map[string]any{
		"type":        "array",
		"items":       map[string]any{"type": "string"},
		"description": description,
	}
}

func nullableArrayProp(description string) map[string]any {
	return map[string]any{
		"description": description,
		"default":     []any{},
		"oneOf": []any{
			map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			map[string]any{"type": "null"},
		},
	}
}
