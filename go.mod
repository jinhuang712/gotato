module github.com/jinhuang712/gotato

go 1.27.4

require (
	github.com/jinhuang712/gotato/models v0.0.0
	gopkg.in/yaml.v3 v3.0.1
)

retract (
	v0.1.1 // tagged by mistake before the first release; holds other code
	v0.1.0 // tagged by mistake before the first release; holds other code
)

replace github.com/jinhuang712/gotato/models => ./models
