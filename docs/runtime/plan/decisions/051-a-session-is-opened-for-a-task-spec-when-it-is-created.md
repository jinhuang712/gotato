# 051. A Session is opened for a TaskSpec when it is created

Decided: 2026-11-03

## The problem
[044](044-an-agent-profile-and-a-task-spec-are-registered-inline-or-from-a-store.md) lets a Run open a Session for a TaskSpec, but only through `RunRequest.Task`, which takes no Session ID. Over HTTP every run route acts on a Session that exists, so a TaskSpec cannot be run at all, and a caller who retries cannot tell whether the first Run opened a Session.

## The choice
Whatever creates a Session may name a TaskSpec: `host.CreateSessionRequest` gains `Task` and `TaskSpec`, through the one function `RunRequest` uses, and a caller-chosen `ID` makes the create the retry point. Over HTTP, `POST /v1/sessions` takes `task`, a registered name and never a value, and `GET /v1/tasks` lists the registered TaskSpecs.

## Not chosen
- A route `POST /v1/tasks/{name}/runs`: a second way to create a Session over HTTP, with no ID to retry by.
- A TaskSpec value in the HTTP body: any caller could then shape a Session's bounds and Background.
- `RunRequest.Task` removed, so only create opens a TaskSpec Session: the two share one path, so the shortcut costs nothing.
- A TaskSpec set on an existing Session: the Background belongs at the start ([006](006-the-request-is-laid-out-for-the-cache-and-a-change-is-appended.md)).

## Consequences
A scheduler creates a Session for its TaskSpec with an ID it derives, then runs it, and a retry of either call is safe. HTTP gains one field and one route.
