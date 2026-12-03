# Decisions

Architecture decisions of the harness. The numbers are shared with the decisions of the window, in [../../../../apps/desktop/plan/decisions/README.md](../../../../apps/desktop/plan/decisions/README.md), so each number names one decision. Repository-wide and runtime decisions live in [../../../runtime/plan/decisions/README.md](../../../runtime/plan/decisions/README.md).

## The index

| No. | Decided | Decision |
|---|---|---|
| [001](001-the-desktop-app-and-harness-live-in-the-gotato-monorepo.md) | 2026-11-29 | The desktop app and harness live in the Gotato monorepo |
| [003](003-a-headless-command-and-no-terminal-ui.md) | 2026-11-29 | A headless command and no terminal UI |
| [004](004-one-go-module-until-someone-outside-imports-the-harness.md) | 2026-11-29 | One Go module until someone outside imports the harness |
| [005](005-client-daemon-separation-with-single-binary-self-spawn.md) | 2026-11-29 | Client–Daemon separation with single-binary self-spawn |
| [006](006-microservice-cluster-harness-with-rcu-registry-and-shared-layers.md) | 2026-11-29 | Microservice-cluster harness with RCU registry and shared layers |
| [007](007-tiered-evaluation-pipeline-at-repo-root.md) | 2026-11-29 | Tiered evaluation pipeline at the repository root |
| [008](008-a-client-derives-a-sessions-state-from-its-stream.md) | 2026-11-30 | A Client derives a Session's state from its stream |
| [010](010-a-catalog-supplies-the-models-and-plain-files-hold-the-choices.md) | 2026-11-30 | A catalog supplies the models, and plain files hold the choices |
| [011](011-one-door-into-the-daemon-and-one-into-the-runtime.md) | 2026-12-01 | One door into the Daemon, and one into the runtime |
| [012](012-the-providers-are-a-module-and-a-persons-choices-are-the-harnesss.md) | 2026-12-01 | The providers are a module of their own, and a person's choices are the harness's |
| [013](013-the-harness-is-a-module-of-its-own.md) | 2026-12-01 | The harness is a module of its own |
| [014](014-the-configuration-adds-up-by-layer-and-is-compared-when-a-run-is-admitted.md) | 2026-12-02 | The configuration adds up by layer, lives in two roots, and is compared when a Run is admitted |
| [015](015-an-interrupted-call-is-left-to-the-model.md) | 2026-12-02 | An interrupted call is left to the model, and the harness writes no result for it |
| [016](016-each-product-has-its-own-documents.md) | 2026-12-02 | Each product has its own documents |
| [017](017-edit-takes-one-replacement-as-two-strings.md) | 2026-12-03 | `edit` takes one replacement as two strings |
| [018](018-a-change-is-measured-against-its-base-and-every-run-is-kept.md) | 2026-12-03 | A change is measured against its base, and every run is kept |
| [019](019-a-chatgpt-plan-signs-in-through-openais-flow-for-open-source-apps.md) | 2026-12-04 | A ChatGPT plan signs in through OpenAI's flow for open-source apps |
