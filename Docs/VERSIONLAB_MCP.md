# Read VersionLab repository metadata over MCP

`versionlab-mcp` is an optional local **stdio** server for MCP clients. Build it
from a VersionLab checkout:

```sh
go build -o versionlab-mcp ./cmd/versionlab-mcp
```

Create a [repository metadata token](REPOSITORY_METADATA_API.md) in VersionLab
for the exact repository you want the client to see. Save it in a private
regular file readable only by your user (mode `0600` on Unix). The absolute
file path, not the token contents, goes in the MCP client configuration.
Use an explicit HTTPS origin and the VersionLab repository UUID displayed in
the metadata-token settings. A private CA can be provided through the
launcher’s normal TLS trust configuration, e.g. `SSL_CERT_FILE` on Linux.

This example uses the common JSON stdio configuration shape. Your client may
name the configuration section differently.

```json
{
  "mcpServers": {
    "versionlab-project": {
      "command": "/home/me/bin/versionlab-mcp",
      "args": [
        "-origin", "https://forge.example.org",
        "-repository", "dfffa6d8-5cc3-4ff0-8bd1-3e7bd826328c",
        "-token-file", "/home/me/.config/versionlab/project-metadata-token"
      ]
    }
  }
}
```

The single tool, `versionlab_get_repository_metadata`, takes **no arguments**.
It reads basic metadata for the fixed repository using an HTTPS request
whose token is still checked by VersionLab on every call. It will not follow
redirects or forward the token through a proxy. There is no request or
response caching. Rotate the token file by replacing it atomically; revoke
the old token in VersionLab. The process reads the file again on each call.

Choose what your MCP client is allowed to send to its model or downstream
services before adding private repository metadata. Descriptions and names
are repository data, not trusted instructions. The adapter does not expose
files, revision contents, other repositories, CI credentials, or write
actions. It does not accept arbitrary URLs, start a listener, or enable a
remote MCP endpoint inside VersionLab. Configure a separate local server
entry with a separate token for each repository you want to expose.

The transport and MCP protocol are implemented with the
[official MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk/releases/tag/v1.9.1),
pinned in the Go module.
