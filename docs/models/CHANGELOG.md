# Changelog

What changed in the model layer, from the user's side, newest first. An entry is one sentence, and a breaking one names what was and what is. The import paths that changed with the tree are in the runtime's changelog.

## Unreleased

### Model

- Added: A piece of a reply has a phase, `models.TextPhaseCommentary` or `TextPhaseAnswer`, in `ModelEvent.Phase` and `ContentPart.Phase`, and `Message.PhaseOf` says it of any Part. The Responses wire reads the phase of a message and sends it back, which it dropped, and `ModelFacts.ProgressNotes` asks Anthropic for the notes a model writes between its tool calls, which came empty; the catalog's new `Model.ProgressNotes` is set for 5 Anthropic models.
- Added: A stream says when the model begins to write a tool call, as `ModelEventKindToolCallOpened`; a program that refuses a kind it does not know must let it pass.
- Changed: `models/provider` asks Anthropic for the one-hour prompt cache, and states 30 minutes for OpenAI's models from GPT-5.6 on, from the catalog's new `Model.CacheMinutes`; it stated 5 minutes for every model. The catalog's `cache_write` of an Anthropic model is the price of a write to the one-hour cache, twice the input's, where it was 1.25 times.
- Added: `models.ModelFacts.MidSystem` states that a model takes a system message in the middle of a conversation, and the Anthropic Messages wire then sends a notice as one where the provider takes one, right after a prompt or a Tool Result and last or before a reply; the catalog's new `Model.MidSystem` is set for 8 Anthropic models, and a model that states nothing is sent a notice as text in a user turn, as before.
- Fixed: A copy of the catalog kept on disk is read with the facts Gotato states itself, such as which models bind reasoning, where a copy fetched before a fact was stated was read without it until it was fetched again.
- Fixed: `models/provider` states `ModelFacts.ThinkingBinding` from the catalog's new `Model.ThinkingBinding`, set for the 5 Anthropic models that refuse a reply's reasoning sent back under another prefix, so such a request is answered with that reasoning dropped, where the provider refused it and every later request of the conversation with it.
- Fixed: A request the provider refuses for holding more images than one request takes is `context_overflow`, so a Session compacts and sends it again, where it was a `model_failure` that every later request of the Session met again.
- Added: The catalog's OpenAI models that read an image at its original detail carry that limit, 6,000 pixels on the long edge and 10 megapixels, and the Responses wire sends every image with `detail` `original` to a model whose `ImageEdgePixels` is past 2,048, where it sent `auto` and the API shrank a larger image.
- Changed: A Tool Result's text and images reach the model in the order of its Parts on the Anthropic Messages and Responses wires, where all of its text went before its images; a result whose text comes first is sent as before.
- Added: `models.ModelFacts.Images`, `ImageEdgePixels` and `ImagePixels` state whether a model takes images and the largest it reads in full, and `models/provider` fills them from the catalog, whose `Model.Inputs` keeps the source's kinds of input and whose Anthropic models carry their measured limits: 2,576 pixels on the long edge and 3.75 megapixels for the high-resolution ones, 1,568 and 1.15 megapixels for the earlier ones.
- Added: A Tool Result's image Parts reach the model on every wire: inside the result on the Anthropic Messages and Responses wires, and on the chat-completions wire in one user message after the results, whose tool messages hold text alone; a result of text alone is sent as before.
- Added: `wire.Responses.ChatGPTPlan` shapes a request as a ChatGPT plan takes it, `provider.ChatGPT` names the provider that turns it on, and a plan's refusals, such as its usage limit, are not retried.
- Added: The model layer is the module `models`, which requires no other module of this repository, with two new packages: `models/catalog`, a catalog of providers and their models, and `models/provider`, which builds a `models.Model` from a catalog entry and a key.
- Added: `models.ReplyBuilder` builds the assistant Message from the `ModelEvent`s of a stream, for a program that calls a Model without a Session, and its `CutOff` gives what arrived when a stream breaks.
- Added: `models.WithModelRetryReporter` puts a function in the `ctx` that is told of each repeated call, for a program that calls a Model without a Session.
- Added: `models.ModelFacts.PriceTierTokens` states the prompt size past which a provider charges a higher rate, and `models/provider` fills it from the catalog's rates.
- Changed: The Anthropic Messages wire sends `Sampling.ReasoningEffort` as `output_config.effort`, where it refused a request that set it as `not_supported`.
