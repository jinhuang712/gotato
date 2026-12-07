# 031. A notice is a Message of its own kind, kept in the Record

Decided: 2026-10-18

## The problem
Gotato and the service sometimes have to tell the model something the user did not say: the last reply was cut at the output limit, the user has been away for hours, or something happened outside the conversation.

## The choice
A notice is a Message of its own kind, appended once to the Record and never changed. A wire API carries it as tagged text in a user turn. Where a model takes a system message in the middle of a conversation, its wire sends the notice as one in the places the provider takes one, since the provider reads such a message as the operator's and text in a user turn cannot imitate it.

## Not chosen
- A tagged user Message: the simplest, but it starts a new Round, so Claude and OpenAI lose the reasoning in flight, and the model may take it as the user's request.
- Text added to each request and never kept: nothing stored, but its place and words can change between requests and instances, which breaks the cache, and Claude refuses a thinking block whose prefix changed.
- A system message for every notice: a provider takes one only on some models, only right after a user turn and only before a reply, so a notice after a reply would have no form.
- A list of such models in the bridge: the bridge reads no name, so the team states the fact as it states every other.

## Consequences
The model never takes a notice for the user, and it never starts a Round. The cache and Claude's check of thinking blocks hold. It is a fourth kind of Message, which each wire API carries in a user turn or as a system message. Which of the two is read from the Messages and the model's facts alone, so every Instance sends the same bytes, and a notice keeps its form once a reply follows it.
