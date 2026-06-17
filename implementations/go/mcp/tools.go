package mcp

// This file re-exports tool definitions for convenience.
// The actual tool logic lives in server.go.

// ToolNames returns the MCP tool names exposed by Vela.
func ToolNames() []string {
	return []string{"vela-store", "vela-compile", "vela-find", "vela-compile-status"}
}
