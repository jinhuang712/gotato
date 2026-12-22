module github.com/jinhuang712/gotato/apps/desktop

go 1.27.4

require (
	github.com/egoist/mygo v1.0.0-beta.14
	github.com/jinhuang712/gotato v0.3.10
	github.com/jinhuang712/gotato/harness v0.1.1
	github.com/jinhuang712/gotato/harness/cmd v0.0.0-00010101000000-000000000000
	github.com/jinhuang712/gotato/models v0.1.1
	github.com/modelcontextprotocol/go-sdk v1.8.0
	golang.org/x/image v0.46.0
	golang.org/x/sys v0.50.0
)

require (
	github.com/JohannesKaufmann/dom v0.3.1 // indirect
	github.com/JohannesKaufmann/html-to-markdown/v2 v2.5.2 // indirect
	github.com/cloudflare/circl v1.6.2 // indirect
	github.com/ebitengine/purego v0.11.1 // indirect
	github.com/go-text/typesetting v0.3.5 // indirect
	github.com/google/jsonschema-go v0.4.3 // indirect
	github.com/jinhuang712/gotato/adapters/http v0.1.1 // indirect
	github.com/jinhuang712/gotato/adapters/mcp v0.1.1 // indirect
	github.com/segmentio/asm v1.1.3 // indirect
	github.com/segmentio/encoding v0.5.4 // indirect
	github.com/yosida95/uritemplate/v3 v3.0.2 // indirect
	golang.org/x/crypto v0.59.0 // indirect
	golang.org/x/net v0.63.0 // indirect
	golang.org/x/oauth2 v0.35.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/text v0.44.0 // indirect
	golang.org/x/time v0.15.0 // indirect
)

replace github.com/jinhuang712/gotato => ../..

replace github.com/jinhuang712/gotato/adapters/http => ../../adapters/http

replace github.com/jinhuang712/gotato/models => ../../models

replace github.com/jinhuang712/gotato/harness => ../../harness

replace github.com/jinhuang712/gotato/harness/cmd => ../../harness/cmd

replace github.com/jinhuang712/gotato/adapters/mcp => ../../adapters/mcp
