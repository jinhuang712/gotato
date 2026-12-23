// Package wire is the bridge to a model over HTTP. It provides the Model that
// Gotato calls a provider through: a Client, built from four layers a team can
// replace, over one description of the model.
//
//   - The wire API, an API, writes a request and reads its reply.
//     ChatCompletions, Responses, AnthropicMessages and Gemini are shipped, and
//     a new protocol is one type outside Gotato.
//   - The Connection says where to send it and as whom, with the timeouts
//     NewHTTPClient puts on the HTTP client and any other authentication in its
//     RoundTripper.
//   - Retry, set with WithRetry, says how often to send again.
//   - A Classifier, set with WithClassifier, says what a failure means.
//     DefaultClassifier holds this package's own tables.
//
// The model is a models.ModelConfig: its name, its facts (the window, the cache
// retention, how it takes reasoning) and its default sampling. Gotato keeps no
// table of providers or models and guesses nothing from a name or an address:
// what the model is, the team states.
//
//	client, err := wire.New(wire.AnthropicMessages{}, wire.Connection{
//		Endpoint: "https://llm.example.com/v1/messages",
//		APIKey:   key,
//	}, models.ModelConfig{
//		Name:  "a-model",
//		Facts: models.ModelFacts{Window: models.WindowTokens(200_000)},
//	})
//
// The package builds on the provider-neutral Model contract of models and on
// net/http only.
package wire
