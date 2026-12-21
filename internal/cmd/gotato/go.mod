module github.com/jinhuang712/gotato/internal/cmd/gotato

go 1.27.4

require (
	github.com/jinhuang712/gotato v0.3.10
	github.com/jinhuang712/gotato/adapters/http v0.1.1
	github.com/jinhuang712/gotato/models v0.1.1
)

require gopkg.in/yaml.v3 v3.0.1 // indirect

replace github.com/jinhuang712/gotato => ../../..

replace github.com/jinhuang712/gotato/adapters/http => ../../../adapters/http

replace github.com/jinhuang712/gotato/models => ../../../models
