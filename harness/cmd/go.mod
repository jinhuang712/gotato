module github.com/jinhuang712/gotato/harness/cmd

go 1.27.4

require (
	github.com/jinhuang712/gotato v0.3.10
	github.com/jinhuang712/gotato/adapters/mcp v0.1.1
	github.com/jinhuang712/gotato/harness v0.1.1
	github.com/jinhuang712/gotato/models v0.1.1
	github.com/modelcontextprotocol/go-sdk v1.8.0
)

require (
	github.com/JohannesKaufmann/dom v0.3.1 // indirect
	github.com/JohannesKaufmann/html-to-markdown/v2 v2.5.2 // indirect
	github.com/google/jsonschema-go v0.4.3 // indirect
	github.com/jinhuang712/gotato/adapters/http v0.1.1 // indirect
	github.com/segmentio/asm v1.1.3 // indirect
	github.com/segmentio/encoding v0.5.4 // indirect
	github.com/yosida95/uritemplate/v3 v3.0.2 // indirect
	golang.org/x/net v0.63.0 // indirect
	golang.org/x/oauth2 v0.35.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.44.0 // indirect
	golang.org/x/time v0.15.0 // indirect
)

replace github.com/jinhuang712/gotato => ../..

replace github.com/jinhuang712/gotato/adapters/http => ../../adapters/http

replace github.com/jinhuang712/gotato/adapters/mcp => ../../adapters/mcp

replace github.com/jinhuang712/gotato/harness => ..

replace github.com/jinhuang712/gotato/models => ../../models
