package server

import (
	"context"
	"testing"

	"github.com/Autumn-27/artex/db"
)

// Regression guard for the transport-config validation errors connectMCP
// (mcpdiscover.go) returns, under the 2026-11-25 English-only runtime. All four
// error paths (stdio missing command, http/sse missing URL, unknown transport)
// return before dialing, so connectMCP is called directly without DB or
// network and the returned message is asserted. trMsg is the identity under
// the English-only runtime, so every branch returns its English literal.
// TestConnectMCPErrorsEnglish drives the transport-config validation branches
// of connectMCP that return before any dial, so no DB or network is needed.
// The transport enum values (stdio/http/sse) and URLs are wire identifiers and
// stay ASCII.
func TestConnectMCPErrorsEnglish(t *testing.T) {
	// Constants pinned directly.
	for _, c := range []struct{ label, msg string }{
		{"stdio_no_command", errMCPStdioNoCommand},
		{"http_no_url", errMCPHTTPNoURL},
		{"sse_no_url", errMCPSSENoURL},
		{"unknown_transport", errMCPUnknownTransportFmt},
	} {
		assertEnglishError(t, c.label, c.msg)
	}

	// Real paths, branch by branch.
	paths := []struct {
		label string
		srv   *db.MCPServer
		want  string
	}{
		{"stdio_missing_command", &db.MCPServer{Transport: "stdio", Command: ""}, "The stdio transport has no command"},
		{"http_missing_url", &db.MCPServer{Transport: "http", URL: ""}, "The http transport has no URL"},
		{"sse_missing_url", &db.MCPServer{Transport: "sse", URL: ""}, "The sse transport has no URL"},
		{"unknown_transport_path", &db.MCPServer{Transport: "websocket"}, `Unknown transport: "websocket"`},
	}
	for _, c := range paths {
		_, err := connectMCP(context.Background(), c.srv)
		if err == nil {
			t.Fatalf("%s: validation should not pass", c.label)
		}
		if err.Error() != c.want {
			t.Fatalf("%s: error = %q, want %q", c.label, err.Error(), c.want)
		}
		assertEnglishError(t, c.label, err.Error())
	}
}
