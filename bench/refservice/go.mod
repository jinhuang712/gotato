module github.com/jinhuang712/gotato/bench/refservice

go 1.27.4

require (
	github.com/jinhuang712/gotato v0.3.0
	github.com/jinhuang712/gotato/adapters/http v0.0.0
	github.com/jinhuang712/gotato/models v0.0.0
)

replace github.com/jinhuang712/gotato => ../..

replace github.com/jinhuang712/gotato/adapters/http => ../../adapters/http

replace github.com/jinhuang712/gotato/models => ../../models
