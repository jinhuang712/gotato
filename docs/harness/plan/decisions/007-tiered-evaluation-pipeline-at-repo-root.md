# 007. Tiered evaluation pipeline at the repository root

Decided: 2026-11-29

---

## The problem

Evaluating Gotato as both a runtime library and a general-purpose desktop harness spans effectiveness, latency, exact token/cache cost, multi-agent coordination, native UI resource footprint, and crash/hot-reload durability. Placing evaluation tooling solely inside `apps/desktop` ties runtime and cross-CLI comparisons to desktop UI dependencies, while running full live LLM suites unconditionally burns time and API budget.

---

## The choice

The evaluation harness is designed as an independent Go module at `/eval/` in the repository root, executing across Gotato Runtime, `apps/desktop`, and baseline agent CLIs (`claude`, `codex`, `agy`, `opencode`, `pi`) under a unified metrics and cost-guardrail model:

- **Independent root `/eval/` Go module:** Holds reproducible task specs (plus `--extra-tasks <dir>` for private real-world tasks outside version control), CLI/harness adapters, exact cost accounting at the rates of the model catalog (including `cache_write` and sub-agent spend), pure-function `metrics/` and `judge/` packages, `--variant` ablation support with `gotato-eval diff`, and a mandatory `--max-cost` circuit breaker.
- **6 dimensions and 40 metrics:** Measures `D1 Effectiveness` (`T1–T8`), `D2 Time & Latency` (`L1–L5`), `D3 Cost & Tokens` (`C1–C8`), `D4 Behavior & Multi-Agent` (`B1–B6`), `D5 Systems & Desktop UX` (`S1–S8`), and `D6 Durability & Hot-Reload` (`R1–R5`).
- **4 execution tiers with explicit trigger authorization:**
  - **Tier 0 (`$0`, seconds):** Mandatory in CI and on every change (`scripts/check.sh` plus deterministic fake-model fault, RCU snapshot, SSE reattach, and IME checks).
  - **Tier 1 (smoke, `~$0.5–2`, 1–3 min):** 5–8 representative tasks on 1 model at `pass@1`. An agent may run Tier 1 autonomously after modifying prompts, tools, context assembly, or compaction, bounded by `--max-cost`.
  - **Tier 2 (targeted suites & `--variant` ablations):** Focused suites for UI/Resources, Context/Compaction, Multi-Agent/Protocol, or A/B ablations. An agent proposes a run with an estimated cost and duration; the maintainer approves (or runs as a checkpoint gate).
  - **Tier 3 (full milestone suite):** Full task set × `pass^3` × multiple models × baseline CLIs × real-model crash recovery. Initiated by the maintainer only at milestone or release gates.
- **Built in stages, for our own iteration first (2026-12-03):** the task set stays small and varied and gives clues for the next change; the run of one agent comes first, then variants and baselines, and the comparison with the baseline CLIs is of low priority.

---

## Not chosen

- **Embedding the evaluation suite inside `apps/desktop`:** Couples cross-CLI headless comparisons and runtime benchmarks to the desktop module's dependency graph and Go version constraints.
- **A `pricing.yaml` of its own:** The model catalog already holds the rates of each model, and a second table would be a second home for one fact.
- **Running live model suites on every commit or building a hosted web eval platform:** Wastes API budget and violates the rule against building heavy web control planes ahead of use.

---

## Consequences

- Automated `$0` durability and regression checks run continuously while real-model API spend stays strictly budgeted and authorized by tier.
- Ablation runs (`--variant`) can measure the exact token, cache, latency, and quality impact of any harness or prompt change against recorded baselines.
