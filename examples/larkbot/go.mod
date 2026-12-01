module github.com/jinhuang712/gotato/examples/larkbot

go 1.27.4

require (
	github.com/jinhuang712/gotato v0.3.0
	github.com/jinhuang712/gotato/adapter/http v0.0.0
	github.com/jinhuang712/gotato/adapter/mcp v0.0.0
	github.com/jinhuang712/gotato/models v0.0.0
	github.com/larksuite/oapi-sdk-go/v3 v3.12.2
	github.com/modelcontextprotocol/go-sdk v1.8.0
	gopkg.in/yaml.v3 v3.0.1
)

require (
	github.com/gogo/protobuf v1.3.2 // indirect
	github.com/google/jsonschema-go v0.4.3 // indirect
	github.com/gorilla/websocket v1.5.0 // indirect
	github.com/segmentio/asm v1.1.3 // indirect
	github.com/segmentio/encoding v0.5.4 // indirect
	github.com/yosida95/uritemplate/v3 v3.0.2 // indirect
	golang.org/x/oauth2 v0.35.0 // indirect
	golang.org/x/sync v0.20.0 // indirect
	golang.org/x/sys v0.47.0 // indirect
	golang.org/x/time v0.15.0 // indirect
)

replace github.com/jinhuang712/gotato => ../..

replace github.com/jinhuang712/gotato/adapter/mcp => ../../adapter/mcp

replace github.com/jinhuang712/gotato/adapter/http => ../../adapter/http

replace github.com/jinhuang712/gotato/models => ../../models
