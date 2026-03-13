# curl-mcp

A lightweight [Model Context Protocol (MCP)](https://modelcontextprotocol.io) server that exposes `curl` as a set of tools. Written in Go — no runtime dependencies, single binary.

<img alt="Preview" src=".assets/preview.png" width="400">

## Tools

| Tool            | Description                                     |
| --------------- | ----------------------------------------------- |
| `curl_get`      | HTTP GET request                                |
| `curl_post`     | HTTP POST request with body                     |
| `curl_custom`   | Any curl command (restricted flag set)          |
| `curl_download` | Fetch file metadata and optionally save to disk |

All tools enforce:

- **HTTP / HTTPS only** — other schemes are rejected
- **Timeout clamped to 30 s**
- **Output capped at 1 MB** per response
- **Blocked flags** for `curl_custom`: `--config`, `--output`, `--remote-name`, `--upload-file`, `--form`, `--data-binary`, `--trace`, `--trace-ascii`

---

## Requirements

| Dependency | Version                          |
| ---------- | -------------------------------- |
| Go         | 1.21 +                           |
| curl       | any version available in `$PATH` |

---

## Install or Build

Install in one step (places the binary in `$GOPATH/bin`):

```bash
go install github.com/StevenCyb/curl-mcp@latest
```

or build from source:

```bash
# Clone / download the source
git clone https://github.com/StevenCyb/curl-mcp.git
cd curl-mcp

# Build a binary
go build -o curl-mcp .

# (Optional) install system-wide
sudo mv curl-mcp /usr/local/bin/
```

---

The server communicates over **stdio** using newline-delimited JSON-RPC 2.0 — the standard MCP transport. Configure your client to launch the binary as a subprocess.

### Claude Desktop

```json
{
  "mcpServers": {
    "curl": {
      "command": "/usr/local/bin/curl-mcp"
    }
  }
}
```

### VS Code (Copilot / MCP extension)

```json
{
  "mcp.servers": {
    "curl": {
      "type": "stdio",
      "command": "/usr/local/bin/curl-mcp"
    }
  }
}
```

### LM Studio

```json
{
  "mcpServers": {
    "curl": {
      "command": "/usr/local/bin/curl-mcp"
    }
  }
}
```

### Generic MCP host

Any host that supports the stdio transport can launch the server with:

```bash
/usr/local/bin/curl-mcp
```

The process reads JSON-RPC requests from **stdin** and writes responses to **stdout**. Log output goes to **stderr**.

## License

MIT
