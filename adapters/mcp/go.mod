module github.com/jinhuang712/gotato/adapters/mcp

go 1.27.4

require (
	github.com/jinhuang712/gotato v0.3.0
	github.com/jinhuang712/gotato/models v0.0.0
	github.com/modelcontextprotocol/go-sdk v1.8.0
)

require (
	github.com/google/jsonschema-go v0.4.3 // indirect
	github.com/segmentio/asm v1.1.3 // indirect
	github.com/segmentio/encoding v0.5.4 // indirect
	github.com/yosida95/uritemplate/v3 v3.0.2 // indirect
	golang.org/x/oauth2 v0.35.0 // indirect
	golang.org/x/sync v0.20.0 // indirect
	golang.org/x/sys v0.41.0 // indirect
	golang.org/x/time v0.15.0 // indirect
)

replace github.com/jinhuang712/gotato => ../..

retract v0.1.0 // tagged by mistake before the first release; requires a gotato v0.1.0 that holds other code

replace github.com/jinhuang712/gotato/models => ../../models
