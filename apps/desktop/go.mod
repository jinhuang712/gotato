module github.com/jinhuang712/gotato/apps/desktop

go 1.27.4

require (
	github.com/egoist/mygo v1.0.0-beta.4
	github.com/jinhuang712/gotato v0.3.0
	github.com/jinhuang712/gotato/harness v0.0.0
	github.com/jinhuang712/gotato/models v0.0.0
	golang.org/x/image v0.46.0
)

require (
	github.com/JohannesKaufmann/dom v0.3.1 // indirect
	github.com/JohannesKaufmann/html-to-markdown/v2 v2.5.2 // indirect
	github.com/ebitengine/purego v0.11.1 // indirect
	github.com/go-text/typesetting v0.3.5 // indirect
	github.com/jinhuang712/gotato/adapters/http v0.0.0 // indirect
	golang.org/x/net v0.63.0 // indirect
	golang.org/x/text v0.44.0 // indirect
)

replace github.com/jinhuang712/gotato => ../..

replace github.com/jinhuang712/gotato/adapters/http => ../../adapters/http

replace github.com/jinhuang712/gotato/models => ../../models

replace github.com/jinhuang712/gotato/harness => ../../harness
