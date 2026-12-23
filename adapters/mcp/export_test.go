package mcp

// The names below left the public API; the external tests reach them here.

var (
	ConvertResult = convertResult
	EffectOf      = effectOf
	SlimSchema    = slimSchema
	FirstText     = firstText
)

// ListGen is the count of changes that the server told the last connection of.
func (s *ToolSet) ListGen() uint64 { return s.conn.last().changed.Load() }
