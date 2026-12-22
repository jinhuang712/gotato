module github.com/jinhuang712/gotato/harness

go 1.27.4

require (
	github.com/JohannesKaufmann/html-to-markdown/v2 v2.5.2
	github.com/jinhuang712/gotato v0.3.10
	github.com/jinhuang712/gotato/adapters/http v0.1.1
	github.com/jinhuang712/gotato/models v0.1.1
	golang.org/x/net v0.63.0
	golang.org/x/sys v0.50.0
)

require (
	github.com/JohannesKaufmann/dom v0.3.1 // indirect
	golang.org/x/text v0.44.0 // indirect
)

replace github.com/jinhuang712/gotato => ..

replace github.com/jinhuang712/gotato/adapters/http => ../adapters/http

replace github.com/jinhuang712/gotato/models => ../models
