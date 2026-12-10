package contract

import "testing"

// The ID of an MCP server's tool reads as its server and its tool, and the
// Daemon's own tools are none.
func TestMCPToolOf(t *testing.T) {
	cases := []struct {
		id, server, tool string
		ok               bool
	}{
		{"docs.search", "docs", "search", true},
		{"docs.v2.search", "docs", "v2.search", true},
		{ToolRead, "", "", false},
		{".search", "", "", false},
		{"docs.", "", "", false},
	}
	for _, c := range cases {
		server, tool, ok := MCPToolOf(c.id)
		if server != c.server || tool != c.tool || ok != c.ok {
			t.Errorf("MCPToolOf(%q) = %q, %q, %v; want %q, %q, %v", c.id, server, tool, ok, c.server, c.tool, c.ok)
		}
	}
}
