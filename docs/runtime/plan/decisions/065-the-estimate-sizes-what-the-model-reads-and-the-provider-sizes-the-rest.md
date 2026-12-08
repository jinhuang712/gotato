# 065. The estimate sizes what the model reads, and the provider's count sizes the rest

Decided: 2026-12-03; the rate of a compaction's budgets on 2026-12-09

## The problem
The estimate of a request sized each Message as its JSON at 4 bytes a token. A Tool Result's text sat in it twice, a reasoning signature counted, and every Message paid for its JSON keys, so the five numbers a Turn reported could not tell which part of a Context grows. A tokenizer also packs bytes at its own rate: on 414 texts of the harness's recorded runs, a Claude model counted 1 token for 2.25 bytes and a GPT tokenizer 1 for 3.47, 1.55 times fewer tokens for the same text, whatever kind of text it was.

## The choice
- A piece of a request is sized by the bytes the model reads of it, once: the text, a Tool call's ID, Tool and arguments, a Tool Result's output. A signature and the JSON around a Message count nowhere.
- A part of a request is its bytes over 4. The parts tell how a request divides, and the provider's count of the same request tells its size, so a reader that has both scales the parts to that count.
- Against the ceiling, a Session's size is the provider's count of the last request, and what came after its reply at the rate of that count, at most a token a byte.
- The kept tail and the Segments' budget count at a rate taken between two counts: what the provider's count grew by from the first reply since the last Checkpoint to the last one, over the estimate of what came between. What a provider adds of its own is in both counts and falls out.
- A Segment's Messages are known by their IDs, which the Record gives them, so a user message kept word for word in a Segment counts with its Segment.

## Not chosen
- Every part at the rate of the provider's last count: a provider adds tokens of its own beside a request, a tool prompt among them, so a small request's rate runs several times too high, and it would carry into every part.
- A count by the kind of text, word by word, such as an estimator tuned to one tokenizer: it fitted one tokenizer within 10% at the median and missed the other by half, because the gap between tokenizers is larger than the gap between kinds of text.
- A rate per model in the catalog: it needs a measure of every model, and a model behind a team's own gateway has none.

## Consequences
A part reads in bytes over 4, so for a Claude model the parts add up to about 0.56 of the provider's count, and the first request of a Session, which nothing was counted before, is sized at 4 bytes a token. What came after the last reply is sized at the provider's rate, so a large Tool Result moves the size by what the provider will count. On 14 compactions of recorded conversations with Claude Haiku 5.5, the rate between two counts was 1.4 to 2.4, and alike for alike content; over the 3 requests after a compaction it read up to 3.5, since a model's hidden reasoning is in the count and not in the estimate. With fewer than two counts, a budget still counts bytes over 4.
