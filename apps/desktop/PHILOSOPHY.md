# Philosophy

We believe an agent harness is a service, and that an agent in it should cost so little that nobody has to manage it. When a Session that waits holds nothing and one more Session is one more goroutine, the habits built around an agent's weight have no reason left: starting one only for a big job, running one at a time, archiving, reloading, closing a window to get memory back. Gotato Desktop is what a harness looks like once that belief is taken seriously, with a native desktop app in front of it.

---

## Is a harness an app or a service?

**A harness is a service, and an app is one way into it.**

The harnesses people know are apps. Each ships as the terminal or the window it runs in, and each session is a process of its own. That shape decides what an agent can be: something heavy that a person starts with intent and tends while it lives.

We take the other shape. Sessions share one process as goroutines, talk through channels and share what they can, such as one connection to an MCP server. Then an agent is cheap enough to start for a job of one minute, and a dozen of them can work at once. A window, a command and an endpoint are ways into the same harness, and none of them is the harness.

The cost is that one process holds every Session, so a fault that brings it down brings all of them down at once.

---

## How does a service grow?

**Designed as a service, grown by daily use.**

A harness shaped like a service invites the rest of a platform: a control plane, a scheduler, an evaluation platform, a host for extensions, a public SDK. Each is reasonable, and each can be built long before anyone needs it. We keep the shape and refuse the hurry. The harness is a service from its first day, and a mechanism joins it only when a day of our own work has hurt without it.

The cost is that others wait. The harness becomes a public SDK after it has carried real work and stopped changing, not before.

---

## Where does the harness run?

**The same harness runs at a desk and on a server.**

The tools, the skills and the configuration are the harness, and none of them needs a window. If they did, work begun at a desk could not go on elsewhere without a second harness that behaves almost the same. We would rather have one. A Session at the desk and a Session on a server are then the same kind of thing.

The cost is discipline: nothing the Agent needs may live in the window's code, however convenient that would be.

---

## Who frees the memory of a finished conversation?

**The runtime frees memory, and the person only says a thing is done.**

Most desktop agent apps hand this job to the person and call it archiving. That joins two things that have nothing to do with each other. Whether a task is finished is a fact about the person's work. Whether a conversation sits in memory is a fact about the machine. An app that joins them makes the person pay for the machine with their own order of things: they archive a conversation they still care about, only to get memory back.

Gotato Desktop keeps the two apart. The person marks a conversation as done to set it aside, and that is all the word means. The runtime keeps the conversation in its store, drops it from memory when it has been idle, and loads it again when it is opened. The cost is that the person cannot force memory back by hand, so the runtime has to get it right.

---

## What does a change of configuration ask of the person?

**A change takes effect by itself, and nobody reloads.**

Other harnesses ask for a reload or a restart after a skill, a rule or an MCP server changes. The reload exists for the harness's sake: it does not know that something changed, or it cannot swap it while it runs. We consider that a defect the person should never see. A change to a file is already a statement of what the person wants.

The stance has a limit. A change never reaches into a request that is under way, because the model's provider reuses the unchanged front of a request, and a change in the middle throws that away. So a change waits for the next request the person makes, and by then it counts.

---

## How native must the app be?

**Native all the way: one Go binary draws its own window, and a part that falls short is fixed, never swapped for a web page.**

A reasonable team would keep a webview in reserve. Rendering rich text is hard, a browser engine does it well, and the toolkit Gotato Desktop builds on is young. We refuse the reserve anyway. A web page inside the window is the first step back to the weight native Go UI exists to remove, and a fallback that exists gets used: every hard part would find its way into it.

Go is the reason this is worth the trouble. One language from the runtime to the window means one binary for every platform, no second runtime to install and no boundary where a Session has to be copied from one world into another.

The cost is real. When a native part fails its check, there is no quick way out and no date by which we give up. We fix it in `apps/desktop`, or in the toolkit, until it passes.

---

## How does the desktop app stay outside the runtime library?

**The desktop app and harness are users of the runtime library, not one of its layers.**

Gotato's core library (`../..`) is built for cloud services, and it keeps a general assistant, a ready-made client and a catalog of tools out of its root module. `apps/desktop` builds all three inside the same monorepo as a Go module of its own. Placed in the root module, the app would pull desktop dependencies and shortcuts into cloud services. Kept in `apps/desktop` with `boundary_test.go` barring `gotato/internal/`, it meets the runtime through its public API alone: when the public API falls short, the gap shows at once and is fixed in the runtime by its own rules.

---

## Who stands between the Agent and a tool?

**Nobody does. The person watches, and stops it when they must.**

An approval before each tool call looks safe and works the other way: asked thirty times in an hour, a person stops reading the question. We put the person where their attention holds, in front of what the Agent is doing, with a way to steer it or stop it at any moment. The cost is plain. A shell tool can do whatever the person can, and nothing but the person stands in its way.
