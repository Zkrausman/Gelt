# Gelt Robinhood MCP Integration (`pkg/robinhood`)

The `pkg/robinhood` package provides OAuth 2.0 PKCE authentication and Model Context Protocol (MCP) connectivity helpers. Its legacy order API is locked with `tier3_locked`; this package does not route orders.

## Architecture

```mermaid
graph TD
    CLI["cmd/gelt/main.go buy/sell"] --> Denied["tier3_locked; no config read or transport"]
    MCP["pkg/robinhood/mcp.go ExecuteMCPOrder"] --> Denied
    Other["Other MCP/OAuth features"] --> Auth["Configured credentials"]
    Auth --> Server["Configured MCP server"]
```

## Features

- **OAuth 2.0 PKCE Interactive Login**: Automatically launches browser login flow with local HTTP callback handler to acquire bearer authentication tokens.
- **MCP Tool Invocation**: Order dispatch is unavailable. `ExecuteMCPOrder` always returns `ErrTier3Locked` without reading configuration, entropy, or network state.
- **Config Persistence**: Saves endpoint URLs and bearer tokens securely in `~/.gemini/gelt_mcp.json`.
