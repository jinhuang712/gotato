# 041. A bash for large results lives in its own project

Decided: 2026-10-27

## The problem
Often the model wants one line, one field or the lines that match in a spilled Tool Result, which a person would do with `grep` or `jq`. A Session has no machine ([026](026-gotato-ships-no-machine-no-client-and-no-tool-catalog.md)), so the model has no `grep`.

## The choice
Gotato keeps out a read-only subset of bash over the Session's Record. The engine lives in its own project, [go-bash](https://github.com/jinhuang712/go-bash), which does not import Gotato. MCP tools and `read_result` ([040](040-a-large-tool-result-is-spilled-and-read-in-pages.md)) are enough for now.

## Not chosen
- Build the bash into Gotato: it was built and tested, about 9,500 lines of commands that are not the agent runtime, and it needs two hooks in the core that nothing else uses.

## Consequences
Paging is slower than a query, but it works on every result. If a bash for large results returns, it stays read-only on its own Session's data, with no machine, no `exec` and no sandbox, and gives the same output on every instance.
