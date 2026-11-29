# Gotato Desktop — Proposal

> A Go agent harness built as a service: cheap enough to run by the dozen, the same at a desk and in the cloud, with a native desktop app as its first way in.

---

## In short

You want an agent to do one small thing: rename a set of files, read a log, check a claim. The agent app on your desk answers by starting a process that holds hundreds of megabytes, so you do the small thing yourself. Later a long task runs on your laptop, you close the lid and it stops, because the harness on your desk is not the one that runs in the cloud.

Gotato Desktop is an agent harness written in Go as a service, built inside the Gotato monorepo at `apps/desktop`. An agent in it is a goroutine while it works and a record in a store while it waits, so starting one costs little and many run at once. The same harness runs at a desk and on a server, and a native desktop app is the first of several ways into it.

---

## Why it should exist

Agent harnesses today are built as apps. Each session is a process on a JavaScript runtime, with its own copies of the tools it talks to, and the harness is tied to the terminal or the window it shipped in. That shape makes an agent a heavy thing: costly to start, costly to keep, hard to run by the dozen and impossible to carry elsewhere.

A harness built as a service has none of these limits. Sessions share one process, a waiting Session holds nothing, and what runs behind a window runs just as well behind a command or an HTTP endpoint. Gotato's runtime already gives Go that foundation for cloud services. Gotato Desktop builds the harness on it and brings it to the desk.

One machine shows the weight of the app shape. On 2026-11-29 it ran two desktop agent apps and ten sessions of one agent CLI, in whatever state a working day had left them:

| What ran | Processes | Memory held |
|---|---|---|
| Antigravity desktop app | 13 | 2,079 MB |
| Claude desktop app | 9 | 1,692 MB |
| Claude Code sessions | 10 | 461 MB at the median |

---

### What Go gives

Gotato Desktop is Go from the runtime to the window, and 5 things follow from that:

- **A Session is a goroutine**: Sessions talk through channels, so no messaging layer has to be built between them.
- **Input and output do not block**: Reading a file or calling a model runs in its own goroutine while everything else goes on.
- **Many calls cost little**: Ten model calls or ten Sessions at once add goroutines and no processes.
- **Resources are shared**: One connection to an MCP server serves every Session, where a process for each session starts the server again.
- **One binary runs everywhere**: The same code builds for every platform with no second runtime to install.

---

### Pain points

Gotato Desktop eases 4 pains.

---

#### An agent is too heavy for a small job

The person has a small job that an agent could do in a minute. Starting one means a new process, and a session that wants its own skills or MCP servers starts those again too. Starting an MCP server for each session is slow in the maintainer's own use; no number is recorded yet. The table above shows what the processes hold once they run. So the small job is done by hand, and ten agents at once are out of the question.

---

#### The desk and the cloud run different harnesses

A long task runs on the laptop. The person closes the lid, and the task stops. To let it go on in the cloud, they would start again in another product, because the harness there is a different one with other tools, other skills and another idea of a session.

---

#### Giving memory back means archiving

A session is over for now, and its memory should go back to the machine. The apps tie that to archiving the conversation. Archiving is thorough: to continue later, the person opens an archive inbox and searches it by hand. What they wanted was to mark the task as done and find it again where they left it.

---

#### A change needs a reload

An MCP server or a plugin is updated while a session is open. The session then needs a reload command or a restart before the change counts. Claude Code has a command for exactly this, `/reload-plugins`. The person stops their work to tell the tool what it could have seen by itself.

---

## Why now

2 things changed:

- **Gotato's runtime reached 0.3.0 on 2026-11-29**: A Go runtime now exists that keeps a Session as a record and drops an idle one from memory.
- **MyGo was first released on 2026-09-27**: A Go toolkit now draws native UI with no cgo, with text editing for input methods and virtualized lists.

Before both, an agent harness and its desktop app in Go alone needed a runtime and a UI toolkit that nobody had written.

---

## The idea

Gotato Desktop is a harness that behaves like a service, and everything a person touches is a way into it.

```
ways in         a native window · a command with no window · an HTTP endpoint
                   │
harness         tools · skills · rules · configuration, shared by every Session
                   │
Gotato runtime  the loop, the Session and its record
```

The harness holds what an agent needs and has no window of its own. Because of that, the Session a person starts at the desk is the same kind of thing as one that runs on a server, and it can be reached from either.

---

## What we want

11 wants:

- **Start an agent for a small job**: A new Session costs a goroutine and a record, so starting one is never a decision.
- **Run many at once**: Dozens of Sessions work side by side in one process and share what they can.
- **Take the work elsewhere**: A Session started at the desk can go on at a server, because both run the same harness.
- **Use the harness without the app**: The window is one way in, and a command or an endpoint reaches the same harness.
- **Set a finished task aside**: Marking a conversation as done hides it and keeps it whole.
- **Never manage memory**: An idle conversation leaves memory by itself and comes back when it is opened.
- **Change a skill and keep working**: A changed skill, rule or MCP server counts from the next request with no reload.
- **Leave it open all day**: One native binary holds less memory than the desktop agent apps it replaces.
- **Do the day's work in it**: Code, documents and tools over MCP are all within reach of one conversation.
- **See what the model sees**: The window shows what each request holds and what a compaction took out.
- **Extend it in Go**: An extension is Go code, as flexible as the extensions of the most open agent CLIs.

---

## What we don't want

6 things `apps/desktop` refuses to become:

- **A web app in a window**: A webview brings back the browser engine whose weight Gotato Desktop exists to remove.
- **An IDE**: A language server and a debugger are products of their own, and editors already do both well.
- **An approval system**: A dialog before each tool call trains the person to click through it.
- **Machinery ahead of use**: A control plane, a scheduler or an evaluation platform built before daily work asks for it serves nobody yet.
- **A terminal UI**: It is a second interface to build and keep, and agent CLIs already fill that place.
- **A part of the runtime library**: The core runtime module (`../..`) stays a minimal library for cloud services; `apps/desktop` stays in its own Go module and uses only the runtime's public API.

---

## Who it is for

| Who | What they get |
|---|---|
| The maintainer, first | a tool for the day's own work |
| Go developers, later | the harness as a Go SDK once it is frozen |
| Teams that run agents on servers, later | the harness they already use at the desk |
| The runtime | numbers from real use against a real model |

---

## Risks

7 risks:

- **MyGo is young**: 83 releases came out between 2026-09-27 and 2026-11-17, so `apps/desktop` pins a version and fixes what fails.
- **A native part falls short**: With no webview to fall back on a failing part is fixed until it passes, which can hold the checkpoint that judges the window for a long time.
- **A service is built before a tool**: A harness designed as a service invites machinery nobody uses yet, so each mechanism has to come from daily work that hurt without it.
- **A general harness bends the runtime**: `apps/desktop` is a module of its own with `boundary_test.go` barring `gotato/internal/`, so the runtime keeps its own bar and contracts.
- **A desk checks half the runtime**: One person on one machine never makes two instances compete for a Session, so the runtime keeps its own checks for that.
- **A changed configuration costs a cache**: A change rewrites the front of the next request, and the cost of that is not measured yet.
- **No approval leaves one boundary**: A shell tool can do anything the person can, and what stands in its way is the person who watches and stops it.
