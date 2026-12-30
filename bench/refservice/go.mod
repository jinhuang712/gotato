module github.com/jinhuang712/gotato/bench/refservice

go 1.27.5

require (
	github.com/jinhuang712/gotato v0.4.0
	github.com/jinhuang712/gotato/adapters/http v0.2.0
	github.com/jinhuang712/gotato/models v0.2.0
)

replace github.com/jinhuang712/gotato => ../..

replace github.com/jinhuang712/gotato/adapters/http => ../../adapters/http

replace github.com/jinhuang712/gotato/models => ../../models
