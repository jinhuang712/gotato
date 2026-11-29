# AGENTS.md

This file tells a new window how the work goes in `apps/desktop` (Gotato Desktop and its harness), before it touches anything. The repository-wide monorepo and runtime rules live in [../../AGENTS.md](../../AGENTS.md), and `scripts/check.sh apps/desktop` runs gofmt, build, vet, `-race` tests and `golangci-lint` on this module.

**Read again after a compaction.** When the window is new or was compacted, read the `what-we-build` skill and every guide of it in full if it is installed, then every doc in the read order below, before anything else. A compacted window has lost what was decided, and only the docs still hold it.

---

## Tags

A list of tagged lines holds one family, and the sentence before it says which. The 5 tags run in this order:

| Family | Tag | Means |
|---|---|---|
| Definition | `[YES]` | what a thing is or holds |
| Definition | `[NO]` | what it is not or leaves out |
| Rule | `[MUST]` | required |
| Rule | `[NEVER]` | forbidden |
| Rule | `[BETTER]` | preferred, not required |

---

## Read order

12 docs:

1. [PROPOSAL.md](PROPOSAL.md) holds why Gotato Desktop should exist and what it refuses to become.
2. [PHILOSOPHY.md](PHILOSOPHY.md) holds the stances every change follows.
3. [DESIGNS.md](DESIGNS.md) holds the guidelines every design must meet.
4. [GLOSSARY.md](GLOSSARY.md) holds one name for each thing.
5. [plan/GOALS.md](plan/GOALS.md) holds what is checked and how.
6. [FEATURES.md](FEATURES.md) holds what Gotato Desktop does and will do, with a file for each group in [features/](features/).
7. [plan/ROADMAP.md](plan/ROADMAP.md) holds when, and how far along.
8. [plan/ISSUES.md](plan/ISSUES.md) holds the agreed work that adds no capability.
9. [plan/TODO.md](plan/TODO.md) holds what nobody has agreed on yet.
10. [specs/decisions/](specs/decisions/) holds the choices made and the ones not taken.
11. [CHANGELOG.md](CHANGELOG.md) holds what changed in each release.
12. [README.md](README.md) holds what a visitor reads first.

---

## Layout

5 facts:

- `apps/desktop/` holds the reasons and the contract: PROPOSAL · PHILOSOPHY · DESIGNS · GLOSSARY · FEATURES · CHANGELOG · README · AGENTS.
- `features/` holds one file for each feature group.
- `plan/` holds GOALS · ROADMAP · ISSUES · TODO, with `plan/evidence/` for the files that issues and TODO items point to.
- `specs/decisions/` holds one short file for each decision.
- `CLAUDE.md` only loads this file; changes that touch the runtime follow [../../AGENTS.md](../../AGENTS.md) and run `../../scripts/check.sh`.

---

## While you work

5 rules:

- [MUST] follow these rules strictly unless the user rejects one.
- [MUST] read every doc you work on in full.
- [NEVER] give a doc to a subagent to read or write.
- [NEVER] use a script or a search in place of reading a doc in full.
- [NEVER] check the goals for a small change.

Work meets 14 cases. Follow every branch that applies, since several can hold at once:

```
What is happening?
├── The user stops you
│   └── stop at once, with all your agents
├── A doc and something disagree
│   ├── The user says something a doc contradicts
│   │   └── say so before you act
│   └── You find a contradiction
│       ├── tell the user
│       └── pick no side
├── You are about to change something
│   ├── read the doc that owns it first
│   └── The work needs the code
│       └── a subagent may read it
├── You change something
│   ├── check what you touched against the rules
│   ├── You make a choice the DECISIONS guide counts as one
│   │   └── write it down at once
│   ├── You change a fact or a rule
│   │   └── search the docs for what it now contradicts
│   ├── Something in the update tree below happens
│   │   └── update the docs it names in the same change
│   └── The change lands
│       └── before you report, fix what it left behind in the docs and `TODO.md`
├── A piece of work ends
│   ├── The work at hand is done and nothing is next
│   │   └── go through `TODO.md` with the user
│   └── A checkpoint ends or a release is near
│       ├── check the goals it names
│       └── A checkpoint ends
│           └── run the skill's start pass if it is installed
└── Other developers build on the project
    ├── say it may need a wiki
    └── let the user pick its form
```

Read only the docs the work needs.

```
What do you read?
├── Your window is new or was compacted
│   └── read again as the rule at the top says, then every doc in the read order
├── You need to know where things stand
│   └── scan ROADMAP · ISSUES · TODO · GOALS
├── You are about to change something
│   └── What does it change?
│       ├── Why the project exists or how it thinks
│       │   ├── its reason, its wants or who it is for           PROPOSAL
│       │   ├── a stance that steers the whole project           PHILOSOPHY
│       │   └── a commitment the design must meet                DESIGNS
│       ├── What it does, and when
│       │   ├── what the user sees or does                       FEATURES
│       │   ├── how a screen looks                               specs/UIUX
│       │   ├── a command, its output or an exit code            CLI
│       │   ├── an effect with a test or a number                GOALS
│       │   ├── when it comes or how far along it is             ROADMAP
│       │   ├── agreed work that adds no capability              ISSUES
│       │   ├── a question nobody has answered                   TODO
│       │   └── what shipped in a release                        CHANGELOG
│       ├── How it is built
│       │   ├── how the parts fit                                specs/ARCHITECTURE
│       │   ├── how a part works inside                          specs/
│       │   └── a choice between ways                            specs/decisions/
│       └── How it is used and kept
│           ├── what a visitor reads first                       README
│           ├── how to install it                                INSTALL
│           ├── how to set up, run the checks or send a change   CONTRIBUTING
│           ├── a term of the project                            GLOSSARY
│           └── a rule for how the work is done                  AGENTS
└── A doc and something disagree
    └── read the doc that owns the fact and the thing that disagrees with it
```

Update only the docs an event affects.

```
What just happened?
├── A requirement was agreed
│   ├── FEATURES           what it does
│   ├── ROADMAP            when it comes
│   └── GOALS              the effect it must have
├── Other work was agreed
│   ├── ISSUES             what it is and why
│   └── ROADMAP            when it comes
├── A change was done
│   ├── CHANGELOG          what shipped
│   ├── FEATURES           its status
│   ├── ROADMAP            its progress
│   ├── ISSUES             without the issue it did
│   ├── specs/             how the part works now
│   ├── ARCHITECTURE       how the parts fit now
│   ├── CLI                how it is called now
│   └── README, INSTALL    how it is used now
├── A decision was made       decisions/
├── A question stayed open    TODO
├── A todo was done           delete it from TODO
├── A number moved            GOALS
├── A commitment changed      DESIGNS
└── A new term appeared       GLOSSARY
```

---

## How we work

7 rules, from what the maintainer stated:

- [MUST] build a checkpoint's checks before its features and see them fail first: evals · tests · end-to-end tests · checks · measurements.
- [MUST] judge a checkpoint by running the same checks again.
- [MUST] fix the Gotato runtime (the root module) by its own rules (`../../AGENTS.md`) when it lacks something it should provide, and build in `apps/desktop` only what belongs to an application.
- [NEVER] work around a gap of the runtime inside `apps/desktop`, and never import `github.com/jinhuang712/gotato/internal/`.
- [MUST] measure first, and compare with the baselines before judging a number.
- [NEVER] build a check for a checkpoint that has not started.
- [NEVER] set a numeric limit before a measurement exists to set it against.
