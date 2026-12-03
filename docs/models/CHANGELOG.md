# Changelog

What changed in the model layer, from the user's side, newest first. An entry is one sentence, and a breaking one names what was and what is. The import paths that changed with the tree are in the runtime's changelog.

## Unreleased

### Model

- Added: `models.ModelFacts.Images`, `ImageEdgePixels` and `ImagePixels` state whether a model takes images and the largest it reads in full, and `models/provider` fills them from the catalog, whose `Model.Inputs` keeps the source's kinds of input and whose Anthropic models carry their measured limits: 2,576 pixels on the long edge and 3.75 megapixels for the high-resolution ones, 1,568 and 1.15 megapixels for the earlier ones.
- Added: A Tool Result's image Parts reach the model on every wire: inside the result on the Anthropic Messages and Responses wires, and on the chat-completions wire in one user message after the results, whose tool messages hold text alone; a result of text alone is sent as before.
- Added: `wire.Responses.ChatGPTPlan` shapes a request as a ChatGPT plan takes it, `provider.ChatGPT` names the provider that turns it on, and a plan's refusals, such as its usage limit, are not retried.
- Added: The model layer is the module `models`, which requires no other module of this repository, with two new packages: `models/catalog`, a catalog of providers and their models, and `models/provider`, which builds a `models.Model` from a catalog entry and a key.
- Added: `models.ReplyBuilder` builds the assistant Message from the `ModelEvent`s of a stream, for a program that calls a Model without a Session, and its `CutOff` gives what arrived when a stream breaks.
- Added: `models.WithModelRetryReporter` puts a function in the `ctx` that is told of each repeated call, for a program that calls a Model without a Session.
- Added: `models.ModelFacts.PriceTierTokens` states the prompt size past which a provider charges a higher rate, and `models/provider` fills it from the catalog's rates.
- Changed: The Anthropic Messages wire sends `Sampling.ReasoningEffort` as `output_config.effort`, where it refused a request that set it as `not_supported`.
