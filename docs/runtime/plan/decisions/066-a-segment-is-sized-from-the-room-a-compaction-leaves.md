# 066. A Segment is sized from the room a compaction leaves

Decided: 2026-12-09

## The problem
The Segments' budget was a quarter of the line a Session compacts at, and one Segment had no limit of its own. A talk with no tool results kept every reply word for word, so its first compaction freed nothing and the next message could end `limit_exceeded`, and its second merged every reply away. Under a price tier of 100K tokens the Segments could take so much room that a Session compacted again after 8 requests.

## The choice
- The Segments together hold an eighth of the room the line leaves once the kept tail and what the model reads again after a compaction are taken out, 50K tokens at most. That room is the line less 20K tokens of tail and 32K read again, each at most a share of a small line.
- One Segment holds half of that. Past it, the newest of what it closes stays word for word, and before them the user's messages, the newest, with the refs of what is left out between them, as a merge keeps them.
- Two Segments of little more than a Recap fit at any line, so the budget is 4K tokens at least, or a quarter of a line too small for that.
- The eighth comes from 227 recorded conversations of one person: how often a later reply drew on what was said before, by how far back it was, set against what each kept token costs in every request and in room. Over 72 cases of prices, lines and how a gap costs, 12% was the share least wrong in the worst case, in money and in requests.

## Not chosen
- A share of the line, as before: under a low line the tail and what is read again leave little room, and the same share of it is far too much.
- Keeping every Segment as it was, with no merge: the room for work shrinks with each compaction, and a talk's first Segment alone can fill the line.
- A size by the kind of Session, talk or development: the two drew on their past alike, by distance, so one rule does.
- The share with the least mean cost, about 2%: the model then forgets more, and the worst case was larger.

## Consequences
A Session keeps seven eighths of its room for work however often it compacts. A long talk compacts to a few thousand tokens and goes on. The reread and the curve were measured on one person's work with another agent, so the eighth is set again once Gotato's own Sessions measure them.
