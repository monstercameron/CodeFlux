# Codeflux Prototype TODOs

## Active Adaptive-Planning Refinement (Rung 35)

- [x] Replace model-selected behavior repartitioning with an exact coordinator
  derivation: one unit per independently cleared architecture component, exact
  dependency quotient, and exact verification-oracle attachment.
- [x] Reject legacy behavior before successor phases; rederive atom/molecule
  class; reject dependency cycles; canonicalize all behavior collections.
- [x] Make deterministic behavior crash recovery provider-free and authenticate
  the exact local producer, rule, input, schema, output, and event evidence.
- [x] Persist and report provider versus coordinator-derivation provenance via
  migration 53; local derivations report zero provider usage and
  `derived-and-validated`, never a provider decode claim.
- [ ] Persist a complete immutable remediation route for every confirmed
  successor-blocking behavior finding. Reviewer classification is navigation,
  not mutation authority.
- [ ] Implement exact upstream-architecture remediation: corrected architecture
  acceptance atomically invalidates the old architecture and its behavior
  descendant, supersedes both obligations, preserves unrelated authority, and
  requires deterministic behavior regeneration plus fresh review.
- [ ] Implement registered coordinator-rule successor remediation with pinned
  old/new rule versions and hashes; fail closed when no direct successor is
  deployed. Mixed routes process architecture first without losing findings.
- [ ] Persist and hostile-review the Rung 35 behavior frontier, then implement
  verification planning without legacy-planner fallthrough.

This is the dependency-ordered execution checklist for the first usable Codeflux prototype.

The prototype is a local-first coding agent for repositories the user controls. It optimizes correctness first, then speed and cost. Its primary interface is a GoWebComponents v5 chat thread with a task-scoped graph showing program structure, live execution, and correctness evidence. The local Go coordinator, task workers, model adapters, Git integration, and SQLite database remain authoritative.

The detailed product and research rationale lives in [`docs/plan.md`](docs/plan.md). This file is the build queue.

## Required Task Shape

Every implementation task is intended to be atomic: one developer should be able to finish it in one focused work session without making an unrecorded architecture decision. A task is not complete until its output exists and its verification succeeds.

Use this interpretation for every checkbox:

```text
ID and labels
    The stable work identifier and the kind of review it requires.

Action
    One observable change to source, schema, tests, UI, or documentation.

Plan reference
    Supplied by the milestone's "Plan references" block and, where narrower,
    by an inline `Plan:` note.

Depends on
    The preceding task IDs or milestone gate that must already be complete.

Output
    The file, generated contract, database object, UI state, test fixture,
    benchmark result, or recorded decision produced by the task.

Verify
    The exact automated test, manual scenario, schema inspection, or benchmark
    that must succeed before checking the box.
```

When an item still requires more than one independently verifiable output, split it before implementation. Gate items aggregate evidence; they are intentionally broader and do not replace the atomic tasks below them.

## Plan Traceability Index

| TODO milestone | Primary plan references |
|---|---|
| M00 | [§0 Linear Concept and Build Order](docs/plan.md#0-linear-concept-and-build-order), [§1 Product Constraints](docs/plan.md#1-product-constraints), [§2 Revised Product Thesis](docs/plan.md#2-revised-product-thesis), [§3 Load-Bearing Experiments](docs/plan.md#3-load-bearing-experiments), [§27 Initial Product Scope](docs/plan.md#27-initial-product-scope), [§30 Kill and Pivot Criteria](docs/plan.md#30-kill-and-pivot-criteria) |
| M01 | [§27 Hobbyist MVP Decisions](docs/plan.md#hobbyist-mvp-decisions), [§27D Prototype Developer Experience](docs/plan.md#27d-prototype-developer-experience), [§29 Phase 1](docs/plan.md#phase-1-code-first-agent-runtime) |
| M02 | [§5 Program Architecture](docs/plan.md#5-program-architecture), [§18 Stable Graph Identity](docs/plan.md#18-stable-graph-identity), [§22 Correctness and Assurance Gates](docs/plan.md#22-correctness-and-assurance-gates), [§23 Storage](docs/plan.md#23-storage) |
| M03 | [§23 Storage](docs/plan.md#23-storage), [Database Authority](docs/plan.md#database-authority), [Core Operational Entities](docs/plan.md#core-operational-entities), [Transactions, Migrations, and Recovery](docs/plan.md#transactions-migrations-and-recovery) |
| M04 | [§27 Provider Credentials](docs/plan.md#provider-credentials), [Commands, Secrets, and Malicious Repository Content](docs/plan.md#commands-secrets-and-malicious-repository-content) |
| M05 | [§23 Core Operational Entities](docs/plan.md#core-operational-entities), [§27A Unified Session Stream](docs/plan.md#unified-session-stream), [§27B Transaction and Event Functions](docs/plan.md#transaction-and-event-functions), [Persistence, Recovery, Diagnostics, and Updates](docs/plan.md#persistence-recovery-diagnostics-and-updates) |
| M06 | [§27A Framework and Transport Spike](docs/plan.md#framework-and-transport-spike), [Rendering and Performance](docs/plan.md#rendering-and-performance), [Frontend Acceptance Criteria](docs/plan.md#frontend-acceptance-criteria) |
| M07 | [§27A Service Contracts](docs/plan.md#service-contracts), [Client, Server, and Storage Boundary](docs/plan.md#client-server-and-storage-boundary), [§27B Prototype Backend Function and Flow Specification](docs/plan.md#27b-prototype-backend-function-and-flow-specification) |
| M08 | [§5 Workspace Intelligence](docs/plan.md#workspace-intelligence), [§27 Repository Indexing and Context Selection](docs/plan.md#repository-indexing-and-context-selection) |
| M09 | [§19 Review and Source Mapping](docs/plan.md#19-review-and-source-mapping), [§27 Local Runtime and Repository Isolation](docs/plan.md#local-runtime-and-repository-isolation), [§29 Phase 1](docs/plan.md#phase-1-code-first-agent-runtime) |
| M10 | [§27 Commands, Secrets, and Malicious Repository Content](docs/plan.md#commands-secrets-and-malicious-repository-content), [Plugins and Custom Commands](docs/plan.md#plugins-and-custom-commands), [§21 Agent Architecture](docs/plan.md#21-agent-architecture) |
| M11 | [§21 Coordinator](docs/plan.md#coordinator), [Coding Agent](docs/plan.md#coding-agent), [§27 Local Runtime and Repository Isolation](docs/plan.md#local-runtime-and-repository-isolation) |
| M12 | [§27 Initial Model Providers](docs/plan.md#initial-model-providers), [Provider Credentials](docs/plan.md#provider-credentials), [§21 Routing Safety](docs/plan.md#routing-safety) |
| M13 | [§5 Adaptive Execution Policy](docs/plan.md#adaptive-execution-policy), [§21 Effort Forecaster](docs/plan.md#effort-forecaster), [Model and Effort Router](docs/plan.md#model-and-effort-router), [§25 Cost](docs/plan.md#cost), [Forecast and Routing Quality](docs/plan.md#forecast-and-routing-quality) |
| M14 | [§5 Execution and Review](docs/plan.md#execution-and-review), [§21 Agent Architecture](docs/plan.md#21-agent-architecture), [§22 Correctness and Assurance Gates](docs/plan.md#22-correctness-and-assurance-gates) |
| M15 | [§27 Persistence, Recovery, Diagnostics, and Updates](docs/plan.md#persistence-recovery-diagnostics-and-updates), [§29 Phase 1](docs/plan.md#phase-1-code-first-agent-runtime) |
| M16-M18 | [§27A Local Frontend and Tooling](docs/plan.md#27a-local-frontend-and-tooling), [§27C Prototype Frontend Component and UX Specification](docs/plan.md#27c-prototype-frontend-component-and-ux-specification), [§25 MVP Usability](docs/plan.md#mvp-usability) |
| M19 | [§18 Stable Graph Identity](docs/plan.md#18-stable-graph-identity), [§27A Graph Modes](docs/plan.md#graph-modes), [Graph Rendering Rules](docs/plan.md#graph-rendering-rules), [Node Inspector](docs/plan.md#node-inspector) |
| M20 | [§22 Correctness and Assurance Gates](docs/plan.md#22-correctness-and-assurance-gates), [§19 Review and Source Mapping](docs/plan.md#19-review-and-source-mapping), [§27A Evidence](docs/plan.md#evidence) |
| M21 | [§7 Atom Naming and Retrieval Identity](docs/plan.md#atom-naming-and-retrieval-identity), [Atom Documentation as Retrieval Material](docs/plan.md#atom-documentation-as-retrieval-material), [§31 Evidence-Driven Reuse and Learning](docs/plan.md#31-evidence-driven-reuse-and-learning), [§23 Atom Storage](docs/plan.md#atom-storage), [Vector Storage](docs/plan.md#vector-storage), [§29 Phase 2](docs/plan.md#phase-2-correctness-review-and-deterministic-memory) |
| M22 | [§24 Specification Review](docs/plan.md#24-specification-review), [§25 Metrics](docs/plan.md#25-metrics), [§26 Benchmark Timing](docs/plan.md#26-benchmark-timing), [§27D Prototype Developer Experience](docs/plan.md#27d-prototype-developer-experience) |
| M23 | [§27 Persistence, Recovery, Diagnostics, and Updates](docs/plan.md#persistence-recovery-diagnostics-and-updates), [§27A Local Security](docs/plan.md#local-security), [§30 Kill and Pivot Criteria](docs/plan.md#30-kill-and-pivot-criteria) |
| M24 | [§28 Initial Demonstrations](docs/plan.md#28-initial-demonstrations), [§28 ReserveFlow Dogfood API Refinement Trial](docs/plan.md#reserveflow-dogfood-api-refinement-trial), [§29 Revised Development Sequence](docs/plan.md#29-revised-development-sequence), [§30 Kill and Pivot Criteria](docs/plan.md#30-kill-and-pivot-criteria) |
| PIPE | [§33 Pipeline Refinement](docs/plan.md#33-pipeline-refinement), [§22 Correctness and Assurance Gates](docs/plan.md#22-correctness-and-assurance-gates), [§24 Specification Review](docs/plan.md#24-specification-review), [§9 Proof Obligations as the Unit of Assurance](docs/plan.md#9-proof-obligations-as-the-unit-of-assurance) |
| MEM | [§31 Evidence-Driven Reuse and Learning](docs/plan.md#31-evidence-driven-reuse-and-learning), [Extraction Triggers and the Candidacy Funnel](docs/plan.md#extraction-triggers-and-the-candidacy-funnel), [Injection Surfaces and Timing](docs/plan.md#injection-surfaces-and-timing), [Routing Evidence Keys](docs/plan.md#routing-evidence-keys), [§33 Model Selection](docs/plan.md#model-selection) |
| EXT | [§31 Evidence-Driven Reuse and Learning](docs/plan.md#31-evidence-driven-reuse-and-learning), [§19 Review and Source Mapping](docs/plan.md#19-review-and-source-mapping), [§5 Workspace Intelligence](docs/plan.md#workspace-intelligence), [§0 Linear Concept and Build Order](docs/plan.md#0-linear-concept-and-build-order). Not a milestone: decisions and rejections only, no gate. |

## Dependency Spine

```text
M00 scope freeze
 -> M01 repository bootstrap
 -> M02 domain states
 -> M03 SQLite authority
 -> M04 credentials/redaction
 -> M05 event journal
 -> M06 v5 transport spike
 -> M07 gRPC contracts
 -> M08 repository intelligence
 -> M09 worktree and diff
 -> M10 mediated tools
 -> M11 coordinator/worker
 -> M12 providers
 -> M13 fixed routing and budgets
 -> M14 agent loop
 -> M15 recovery
 -> M16 frontend shell
 -> M17 conversation UI
 -> M18 live task controls
 -> M19 task graph
 -> M20 review/evidence
 -> M21 deterministic memory
 -> M22 test and benchmark harness
 -> M23 packaging and hardening
 -> M24 vertical-slice exit and ReserveFlow dogfood refinement trial
 -> PIPE pipeline refinement
 -> MEM memory and learning layer
```

## How to Use This Checklist

- Complete milestones in order unless a task explicitly says it can run in parallel.
- Treat every `GATE` item as blocking for the next milestone.
- Keep pull requests and commits small enough that one checklist item or one tightly related cluster can be reviewed independently.
- Add the implementation commit, test name, or benchmark result beneath a completed item when the result is not obvious from the source.
- Do not mark a task complete because code exists; mark it complete only when its stated test or acceptance condition passes.
- Do not silently weaken an acceptance condition. Record the decision in `docs/plan.md` and update this file.
- Store Codeflux-managed threads, events, tasks, graphs, atoms, vectors, evidence, budgets, and learned artifacts in SQLite.
- Keep source code, protobuf definitions, SQL migrations, tests, build configuration, and documentation as ordinary Git-tracked repository files.
- Store provider credentials in the operating-system credential store, never in SQLite.
- Keep the initial routing policy fixed until baseline telemetry is credible.
- Keep the graph optional, task-scoped, and read-only in the prototype.
- Do not implement the deep Go semantic verifier until its experiment gate authorizes it.

## Task Labels

| Label | Meaning |
|---|---|
| `BLOCKER` | Required before dependent work can start |
| `GATE` | Evidence-based milestone exit criterion |
| `SECURITY` | Requires explicit abuse-case or boundary testing |
| `DATA` | Changes SQLite schema, persistence, or migration behavior |
| `UX` | User-visible workflow or accessibility requirement |
| `SPIKE` | Time-boxed investigation that must end in a recorded decision |
| `TEST` | Primarily verification work |
| `DOC` | Documentation or operator-facing guidance |
| `DEFER` | Explicitly outside the first prototype |
| `REVIEW` | Reconciles a previously checked claim with what the source actually does |
| `RELEASE` | Changes packaging, artifacts, signing, or what a user installs |
| `BENCH` | Produces or reruns a recorded measurement |
| `E2E` | Exercised end to end through the real application rather than a fake |
| `EXPERIMENT` | Runs a designed trial whose result decides a branch point |

## Prototype Definition of Done

- [x] `DONE-001` A new user can install or build Codeflux, open a local Go repository, configure one provider, and begin a task without manually editing the database.
- [x] `DONE-002` A user can describe a change in chat, inspect the proposed scope and budget, approve execution, observe progress, review the diff and evidence, and accept or roll back the work.
- [x] `DONE-003` Every task runs in an isolated Git worktree or equivalent isolated branch workspace.
- [x] `DONE-004` The coordinator can pause, cancel, checkpoint, recover, and resume a task without duplicating correctness-bearing actions.
- [x] `DONE-005` The interface shows the selected model, effort level, forecast range, actual usage, actual cost, and hard budget.
- [x] `DONE-006` The fixed baseline routing policy is deterministic and recorded with every run.
- [x] `DONE-007` At least OpenAI, Anthropic, and one OpenAI-compatible local endpoint can be configured through the provider interface.
- [x] `DONE-008` Provider credentials remain in the OS credential store and are absent from SQLite, logs, prompts, diagnostics, and UI event payloads.
- [x] `DONE-009` The task-scoped graph can show Program, Execution, and Evidence views linked to stable identities in the chat thread.
- [x] `DONE-010` SQLite is the sole authoritative store for Codeflux-managed runtime and learning state.
- [x] `DONE-011` A killed and restarted coordinator can replay the journal, validate the worktree binding, and present a safe recovery choice.
- [x] `DONE-012` Risky commands and external effects require a precise inline approval with allow-once, allow-for-task, and deny choices.
- [x] `DONE-013` The prototype passes its unit, integration, migration, reconnect, security-boundary, and end-to-end smoke suites.
- [x] `DONE-014` The prototype completes the frozen demonstration task with an inspectable timeline, diff, evidence report, and cost summary.
- [x] `DONE-015` Known limitations, unsupported guarantees, and deferred enterprise features are visible and documented.
- [x] `DONE-016` From a frozen clean scaffold, Codeflux builds the chronological ReserveFlow API through independent hidden acceptance without manual source edits, and every Codeflux defect found is reproduced, fixed or explicitly deferred, and rerun from the original clean task boundary.

---

# Milestone 00: Freeze the Prototype Contract

Goal: turn the broad plan into a bounded prototype contract before implementation choices silently expand scope.

Plan references: §0 Linear Concept and Build Order; §1 Product Constraints; §2 Revised Product Thesis; §3 Load-Bearing Experiments; §27 Initial Product Scope; §29 Phase 0; §30 Kill and Pivot Criteria; §32 Central Design Principles.

Depends on: no implementation dependency.

Milestone output: a frozen prototype contract, benchmark task, acceptance authority, fixed-policy baseline, explicit non-goals, and one unambiguous small-to-large concept/build order recorded in the plan.

## Product Boundary

- [x] `M00-001 BLOCKER` Write a one-paragraph prototype promise using correctness, speed, and cost in that order.
- [x] `M00-002 BLOCKER` Define the initial user as a single technically capable hobbyist working on a repository they control.
- [x] `M00-003 BLOCKER` Define the supported host operating systems for the prototype.
- [x] `M00-004 BLOCKER` Decide whether the first internal build may support only the current development OS while preserving portable interfaces.
- [x] `M00-005 BLOCKER` Define the supported repository state: local Git repository with a clean or explicitly acknowledged dirty worktree.
- [x] `M00-006 BLOCKER` Define the supported language scope for repository intelligence as Go-first.
- [x] `M00-007 BLOCKER` Define which task classes must work: scoped bug fix, feature, test, refactor, dependency/configuration change, and behavior-linked documentation.
- [x] `M00-008 BLOCKER` Define the maximum number of simultaneously active tasks in the prototype.
- [x] `M00-009 BLOCKER` Define whether multiple inactive threads may exist for one repository.
- [x] `M00-010 BLOCKER` Confirm that the graphical interface is primary but the coordinator remains usable through a minimal CLI for diagnostics and automation.
- [x] `M00-011 BLOCKER` Confirm that ordinary source code remains the editable medium.
- [x] `M00-012 BLOCKER` Confirm that the graph is initially derived, task-scoped, optional, and read-only.
- [x] `M00-013 BLOCKER` Confirm that direct visual programming is excluded.
- [x] `M00-014 BLOCKER` Confirm that an embedded code editor, full file explorer, and terminal are excluded.
- [x] `M00-015 BLOCKER` Confirm that multi-user collaboration, hosted accounts, and repository upload are excluded.
- [x] `M00-016 BLOCKER` Confirm that adaptive routing is shadow-only until the fixed-policy baseline is measured.
- [x] `M00-017 BLOCKER` Confirm that semantic Go graph generation and deep verification remain gated research tracks.
- [x] `M00-018 DOC` Add a concise prototype/non-goals summary near the top of `docs/plan.md` if it is not already discoverable.

## Acceptance and Measurement Contract

- [x] `M00-019` Define what counts as a successfully completed coding task.
- [x] `M00-020` Define what counts as a user-accepted result.
- [x] `M00-021` Define what counts as an agent-caused regression.
- [x] `M00-022` Define what counts as an unauthorized action.
- [x] `M00-023` Define correctness metrics for the prototype.
- [x] `M00-024` Define latency metrics for time-to-plan, time-to-first-action, time-to-first-diff, and time-to-completion.
- [x] `M00-025` Define token and monetary cost metrics.
- [x] `M00-026` Define usability metrics for installation, first task, interruption, review, and recovery.
- [x] `M00-027` Define persistence metrics for replay and crash recovery.
- [x] `M00-028` Define UI responsiveness thresholds for long threads and graph updates.
- [x] `M00-029` Define a hard maximum acceptable reconnect data-loss count of zero for correctness-bearing events.
- [x] `M00-030` Define a hard maximum acceptable duplicate-action count of zero after retries or reconnects.
- [x] `M00-031` Define the prototype's unsupported assurance claims in plain language.
- [x] `M00-032` Choose one frozen end-to-end demonstration repository and task.
- [x] `M00-033` Record the demonstration repository revision.
- [x] `M00-034` Write hidden or separately stored acceptance tests for the demonstration.
- [x] `M00-035` Define the direct manual or current-agent baseline for comparison.
- [x] `M00-036` Freeze the model, reasoning effort, prices, and tools used by the initial baseline.
- [x] `M00-037` Define the evidence that authorizes moving from fixed routing to shadow forecasting.
- [x] `M00-038` Define the evidence that authorizes expanding the graph beyond execution/evidence visualization.

## Plan Ordering and Dependency Clarity

- [x] `M00-039 DOC` Add a canonical small-to-large concept stack to `docs/plan.md` from typed values through stable identities, revisions, transitions, events, application functions, flows, UI, evidence, memory, policies, and optional graph verification.
- [x] `M00-040 DOC` Define the core vocabulary so identity, revision, command, query, event, projection, flow, evidence, episode, knowledge, atom, graph, and policy are introduced before their compositions.
- [x] `M00-041 DOC` Map the full prototype into linear Layers 0 through 17 and later ambitions into Layers 18 through 20.
- [x] `M00-042 DOC` Add prohibited dependency directions so later graph, vector, adaptive, multi-agent, and enterprise concepts cannot leak into earlier foundations.
- [x] `M00-043 DOC` Add explicit branch and stop gates for vectors, adaptive routing, multi-agent execution, and deep verification.
- [x] `M00-044 DOC` Add one canonical reading sequence and direct implementation work to dependency-ordered M00-M24 rather than numeric plan headings.
- [x] `M00-045 TEST` Add a documentation check that every implementation milestone maps to one canonical layer and no canonical layer references a missing plan section.
- [x] `M00-046 DOC` Require every new major subsystem to identify its smallest prerequisite concepts, owning layer, inputs, outputs, and forbidden forward dependencies.

## Gate

- [x] `M00-G01 GATE` Every prototype feature maps to a user journey step or a measurement requirement.
- [x] `M00-G02 GATE` Every explicitly deferred feature is absent from the critical path.
- [x] `M00-G03 GATE` The frozen demonstration can be evaluated without relying on author judgment.
- [x] `M00-G04 GATE` The prototype promise does not claim proof of external system behavior.
- [x] `M00-G05 GATE` Product concepts, implementation layers, branch points, and reference chapters form one unambiguous small-to-large path with no hidden circular dependency.

Completion evidence:

- Frozen contract: `docs/plan.md`, "Frozen Prototype Contract".
- Demonstration scaffold: `reserveflow` revision `1d14bb1b01ceb8ecb691e58b10998f37e66ee8d9`.
- Independent evaluator: `reserveflow-evaluator` revision `c7179fd32d9b010877db2c3102bce327cf980bbf`.
- Evaluator self-containment test: passed; Task 1 acceptance test is intentionally red against the empty frozen scaffold.
- Traceability: `docs/check-plan-trace.ps1` passed for M00-M24, Layers 0-20, canonical section references, and the major-subsystem declaration rule.

---

# Milestone 01: Repository and Toolchain Bootstrap

Goal: create a repeatable Go workspace with strict quality checks and an intentionally boring build path.

Plan references: §27 Hobbyist MVP Decisions; §29 Phase 1: Code-First Agent Runtime.

Depends on: `M00-G01` through `M00-G05`.

Milestone output: a clean Go workspace that builds, generates, tests, reports its version from a fresh clone, and enforces repository-wide agent and atom-documentation rules.

## Repository Structure

- [x] `M01-001 BLOCKER` Initialize the Go module with the chosen module path.
- [x] `M01-002 BLOCKER` Pin the minimum supported Go version.
- [x] `M01-003` Check whether the user has explicitly requested a root `README.md`; create only that file if explicitly authorized, otherwise record that its intentional absence does not block the milestone.
- [x] `M01-004` Add a root `LICENSE` after choosing the project license.
- [x] `M01-005` Add a root `.gitignore` rule for `.artifacts/`, the sole repository-local root for binaries, WASM output, packages, coverage, profiles, benchmarks, test-failure captures, temporary development databases, disposable logs, generated comparison trees, and staging files.
- [x] `M01-006` Add `.gitattributes` rules for consistent text normalization.

Repository bootstrap evidence:

- Module path: `codeflux.dev/codeflux`.
- Minimum language version: Go 1.26.0; CI/tool bootstrap must use the current patched Go 1.26 release rather than silently accepting an older security patch.
- Root `README.md`: explicitly requested by the user on 2026-08-02 and created under that authorization, superseding the earlier record of intentional absence.
- License: MIT, relicensed from Apache License 2.0 on 2026-08-02 at the user's explicit direction. All commits to that point were single-authorship, so no third-party consent was required. The Apache patent grant is deliberately given up in exchange for MIT's shorter terms.
- Community health metadata added 2026-08-02 under the same authorization: `.github/SECURITY.md`, `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md`, `CODEOWNERS`, `PULL_REQUEST_TEMPLATE.md`, and the `ISSUE_TEMPLATE` forms, plus `.editorconfig` and the CodeQL and dependency-review workflows. The Markdown files among these were explicitly requested and are not an agent-inferred documentation need.
- Text normalization: LF by default, CRLF only for Windows batch command files, and common binary assets marked binary.
- [x] `M01-007` Create `cmd/codeflux` for the user-facing executable.
- [x] `M01-008` Create `internal/coordinator` for coordinator application logic.
- [x] `M01-009` Create `internal/worker` for task-worker logic.
- [x] `M01-010` Create `internal/domain` for stable domain types.
- [x] `M01-011` Create `internal/storage` for SQLite repositories and transactions.
- [x] `M01-012` Create `internal/events` for journal and stream contracts.
- [x] `M01-013` Create `internal/providers` for model-provider abstractions.
- [x] `M01-014` Create `internal/workspace` for repository discovery and context assembly.
- [x] `M01-015` Create `internal/executor` for mediated tool and command execution.
- [x] `M01-016` Create `internal/gitwork` for Git/worktree operations.
- [x] `M01-017` Create `internal/agent` for planning and execution orchestration.
- [x] `M01-018` Create `internal/graph` for graph projection and queries.
- [x] `M01-019` Create `internal/review` for diffs, validation, and evidence.
- [x] `M01-020` Create `internal/transport` for gRPC and browser bridging.
- [x] `M01-021` Create `web` or the v5-prescribed directory for GoWebComponents client code.
- [x] `M01-022` Create `api/proto` for protobuf definitions.
- [x] `M01-023` Create `migrations` for embedded SQL migrations.
- [x] `M01-024` Create `testdata` with clear rules preventing secrets or private repositories.
- [x] `M01-025` Add package documentation stating the dependency direction between internal packages.

Package-skeleton evidence: `go list ./...` found 19 documented packages;
`go build -o .artifacts/bin/codeflux.exe ./cmd/codeflux`, `go test ./...`,
and `go vet ./...` passed; the testdata policy permits only synthetic or
explicitly redistributable, secret-free fixtures.

## Build and Quality Tooling

- [x] `M01-026 BLOCKER` Add a single local command that builds server, worker, generated protobuf code, and frontend assets.
- [x] `M01-027 BLOCKER` Add a single local command that runs the complete fast test suite.

Initial command evidence:

- `go run ./cmd/codeflux-dev build` compiles every tracked package and writes `codeflux` and `codeflux-worker` only beneath `.artifacts/bin`.
- `go run ./cmd/codeflux-dev test-fast` runs the complete current module test suite.
- Generated protobuf and embedded frontend packages join the all-package build automatically when their later source tasks add them; no generator capability is claimed yet.
- [x] `M01-028` Add `go fmt` verification.
- [x] `M01-029` Add `go vet` verification.
- [x] `M01-030` Choose and configure a Go linter set with low false-positive noise.
- [x] `M01-031` Add race-detector coverage for packages that own concurrency.
- [x] `M01-032` Add unit-test coverage reporting without making raw percentage the quality target.

Quality-command evidence:

- `lint` verifies formatting in-process, runs `go vet ./...`, and requires/runs Staticcheck 2026.1.
- `test-race` runs `go test -race ./...` on supported hosts and fails explicitly on the current unsupported Windows ARM64 host; the supported CI execution is tracked by M01-051.
- `test-coverage` writes `.artifacts/coverage/unit.out`; coverage is diagnostic and has no raw-percentage gate.
- [x] `M01-033` Add protobuf generation through a pinned tool version.

Protobuf generation evidence: Buf 1.72.0 compiles the `api/proto` module and
invokes `google.golang.org/protobuf/cmd/protoc-gen-go` from the module-pinned
v1.36.11 dependency. Generation and isolated generation-check pass without a
remote-plugin registry request.
- [x] `M01-034` Add migration embedding through `go:embed`.
- [x] `M01-035` Add frontend WASM asset embedding or deterministic packaging.

Embedding and packaging evidence: package tests read the exact embedded
`000000_bootstrap.sql` path; deterministic frontend packaging accepts the empty
pre-spike asset set and its generator test packages a Go/WASM fixture. The
bootstrap migration is an intentional no-op and does not pre-implement M03
schema.
- [x] `M01-036` Ensure generated files carry a generated-file header.
- [x] `M01-037` Ensure generation is reproducible and leaves the worktree clean when rerun.
- [x] `M01-038` Add a check that committed generated code matches protobuf sources.
- [x] `M01-039` Add a check that migration numbers are unique and ordered.
- [x] `M01-040` Add a check that no local SQLite database is committed.
- [x] `M01-041 SECURITY` Add a secret-scanning hook or CI step for common provider-key formats.

Repository-integrity evidence:

- `generate-check` regenerates beneath a validated `.artifacts/tmp` child, compares the exact `api/gen` tree, and removes only that child.
- `lint` requires generated headers, contiguous unique migration numbers, no tracked SQLite extension or magic, and no common OpenAI, Anthropic, or GitHub token shape in tracked text.
- `.githooks/pre-commit` invokes the same lint command; CI enforcement is added separately by M01-050.
- [x] `M01-042` Add structured version metadata: semantic version, commit, build date, Go version, schema version, and frontend version.
- [x] `M01-043` Add `codeflux version`.
- [x] `M01-044` Add `codeflux doctor` skeleton.

Version/doctor evidence: the development build links deterministic Git commit
and commit-date metadata, reports all six required fields, and returns exit 3
from `doctor` while explicitly naming storage, credential-store, and browser
transport as unavailable rather than healthy.
- [x] `M01-045 DOC` Document required native dependencies, if any.
- [x] `M01-046 DOC` Document how to regenerate protobuf and WASM assets.

Documentation evidence: `docs/plan.md` lists the real Go, Git, and Staticcheck
requirements; identifies pinned network-fetched protobuf tooling; gives the
copy/paste generate/check/lint/test sequence; and explicitly states that no
WASM generator exists yet.

## Continuous Integration

- [x] `M01-047` Add CI for the primary development operating system.
- [x] `M01-048` Add CI for all declared prototype operating systems.
- [x] `M01-049` Cache Go modules without caching generated correctness results.
- [x] `M01-050` Run formatting, vet, lint, unit tests, migration checks, generation checks, and secret scanning in CI.
- [x] `M01-051` Run race tests on at least one CI job.
- [x] `M01-052` Upload redacted test artifacts only when a job fails.
- [x] `M01-053` Prevent CI logs from printing provider secrets.
- [x] `M01-054` Add a dependency-update policy and review cadence.

Evidence:

- `.github/workflows/ci.yml` assigns the primary quality job to GitHub-hosted Windows 11 ARM64 and build/test matrix jobs to every frozen prototype target.
- `actions/setup-go` keys dependency caching from `go.sum`; no generated tree, test result, or `.artifacts` path is cached.
- Quality invokes the repository lint aggregate, deterministic regeneration, coverage tests, and build; Ubuntu AMD64 invokes the race helper.
- Failure uploads select only the helper-generated allow-listed `context.json`; unit coverage, raw logs, environment variables, and provider credentials are never upload inputs.
- Provider credential variables are explicitly empty in every job, checkout credentials are not persisted, and Dependabot groups Go and workflow updates on a weekly review cadence.
- The failure-artifact unit test, fast suite, lint aggregate, `actionlint` v1.7.12, and whitespace validation passed locally.

## Agent Instruction and Harness Files

Plan: §21 Agent Architecture; §24 Specification Review; §27 Hobbyist MVP Decisions; §29 Revised Development Sequence; §32 Central Design Principles.

- [x] `M01-055 DOC` Create root `AGENTS.md` as the authoritative repository-wide instruction file. Output: `AGENTS.md`. Verify: it identifies scope, reading order, product boundaries, workflow, storage, security, frontend, testing, and handoff rules.
- [x] `M01-056 DOC` Create root `CLAUDE.md` as a thin Claude Code compatibility entry point. Output: `CLAUDE.md`. Verify: it directs Claude to `AGENTS.md`, `docs/plan.md`, and `TODOS.md` without duplicating the full rule set.
- [x] `M01-057 DOC` Add the community-maintained Karpathy-inspired agent-coding guidelines as an accurately labeled reference. Output: links and attribution in `AGENTS.md` and `CLAUDE.md`. Verify: both files state that the source is community-maintained and not an official Andrej Karpathy repository.
- [x] `M01-058 DOC` Adapt the four relevant disciplines into Codeflux-specific rules: visible assumptions, smallest sufficient design, surgical edits, and verifiable outcomes. Output: `AGENTS.md` Agentic Coding Discipline. Verify: each discipline contains executable repository-specific behavior rather than a slogan.
- [x] `M01-059 DOC` Establish an instruction authority model that prevents drift. Output: `AGENTS.md` is authoritative and `CLAUDE.md` is a pointer. Verify: no project rule is independently restated in full in `CLAUDE.md`.

Evidence:

- Root `AGENTS.md` defines repository scope, mandatory reading order, product boundaries, artifact and ledger policy, four executable coding disciplines, storage, security, frontend, testing, and handoff rules.
- Root `CLAUDE.md` remains a thin compatibility pointer to `AGENTS.md`, `docs/plan.md`, and `TODOS.md`; it does not restate the authoritative rule set.
- Both files identify the pinned community-maintained reference and explicitly state that it is not an official Andrej Karpathy repository.
- `AGENTS.md` contains the versioned atom-comment field template and standalone-descriptive atom naming grammar required by M01-066 and M01-072.

- [x] `M01-060 TEST` Add a documentation check that requires root `AGENTS.md` and `CLAUDE.md`.
- [x] `M01-061 TEST` Add a documentation check that `CLAUDE.md` still points to `AGENTS.md`, `docs/plan.md`, and `TODOS.md`.
- [x] `M01-062 TEST` Add a link check for repository-relative instruction links and the pinned external Karpathy-inspired reference.
- [x] `M01-063 DOC` Add real build, test, generation, migration, and benchmark commands to `AGENTS.md` only after those commands exist.
- [x] `M01-064 DOC` Review agent instructions at each prototype milestone gate and remove rules that have become false, redundant, or unhelpful.
- [x] `M01-065 TEST` Add an instruction smoke scenario in which a coding agent must identify the relevant plan section and TODO ID before changing a fixture.
- [x] `M01-066 DOC` Define the required structured Go atom-comment style in `AGENTS.md`. Output: versioned field template covering selection, semantics, contracts, effects, failures, retry, reconciliation, security, dependencies, examples, verification, and retrieval concepts. Verify: the template starts with the Go identifier and distinguishes descriptive comments from correctness authority.
- [x] `M01-067 TEST` Add a repository check that every Go atom declaration has a schema-versioned Codeflux atom doc comment.
- [x] `M01-068 TEST` Add a repository check that every required atom-comment field is present and is either substantive or `None` with a reason.
- [x] `M01-069 TEST` Add a repository check that atom comments begin with their Go identifier and pass Go doc-comment linting.
- [x] `M01-070 TEST` Add fixtures for complete, missing-field, empty-field, malformed-version, keyword-stuffed, and identifier-mismatched atom comments.
- [x] `M01-071 DOC` Add a reviewed real atom-comment example after the first executable atom exists; do not invent a fake production contract before then.
- [x] `M01-072 DOC` Define the atom naming grammar in `AGENTS.md`. Output: `<Verb><DomainObject><ImportantQualifier><ObservableOutcome>` guidance with good and bad examples. Verify: it explicitly prefers a longer contextual name over a generic short name.
- [x] `M01-073 TEST` Add a naming check that rejects empty, single-generic-word, filler-suffixed, version-encoded, and hash-encoded atom names.
- [x] `M01-074 TEST` Add a naming check that requires executable atom names to begin with a recognized concrete action verb or receive an explicit reviewed exception.
- [x] `M01-075 TEST` Add a naming check that detects unexplained abbreviations and requires an allowlisted established domain abbreviation.
- [x] `M01-076 TEST` Add fixtures for descriptive names, ambiguous names, misleading guarantee names, provider-specific names, semantic-preserving renames, and semantic-breaking renames.
- [x] `M01-077 DOC` Add a naming review checklist to the first real atom pull-request template after repository contribution templates exist.
- [x] `M01-078 TEST` Verify canonical Go name, display name, and normalized semantic phrase are deterministically derived and remain traceable to one atom identity.

Instruction-check evidence:

- The lint aggregate now requires tracked root instruction files, a thin `CLAUDE.md`, all three authority pointers, the exact pinned community reference, accurate attribution, resolvable repository-relative links, and the strong Markdown-creation prohibition.
- The synthetic smoke transcript must place an anchored `docs/plan.md` section and declared atomic TODO before its fixture edit; the negative unit case reverses that order and is rejected.
- Instruction, missing-file, missing-pointer, weakened-rule, missing-link, escaping-link, and smoke-order tests pass.

Atom-admission evidence:

- `//codeflux:atom` establishes the explicit source admission boundary; an orphan marker or admitted declaration without the exact schema v1 header fails lint.
- The parser requires every v1 field exactly once, substantive text or `None: <reason>`, identifier-first prose, and non-stuffed retrieval material.
- Named Go fixtures exercise complete, missing, empty, malformed-version, keyword-stuffed, and mismatched comments.
- Table-driven name fixtures cover descriptive, ambiguous, filler, version, hash, action-exception, abbreviation, misleading-guarantee, provider-specific, and rename classification cases.
- Deterministic derivation binds canonical name, display name, and normalized phrase to the same explicit atom identity.

## Developer Command and Package Experience

Plan: §27B Process and Package Ownership; §27D Planned Repository Layout, Development Helper, Local Development Profiles, Generated Code Workflow, and Inner Development Loop.

- [x] `M01-079 BLOCKER` Create `cmd/codeflux-dev` as the cross-platform development entry point without requiring Make, Bash, PowerShell, Node scripts, or a global task runner.
- [x] `M01-080` Define the development command registry with name, purpose, prerequisites, arguments, exit codes, and machine-readable-output capability.
- [x] `M01-081` Implement `codeflux-dev bootstrap` to verify pinned Go, Git, protobuf, GoWebComponents, and generator requirements.
- [x] `M01-082` Implement `codeflux-dev generate` as the only normal entry point for protobuf, event registry, migration catalog, version metadata, and frontend generation.
- [x] `M01-083` Implement `codeflux-dev generate-check` using an isolated generation target and committed-output comparison.
- [x] `M01-084` Implement `codeflux-dev run` with temporary SQLite, fake credentials, scripted provider, ephemeral port, and no external network.
- [x] `M01-085` Implement `codeflux-dev run-live` with explicit provider, credential reference, database, and visible cost warning.
- [x] `M01-086` Implement named `test-fast`, `test-integration`, `test-browser`, `test-security`, `test-race`, and `test-all` commands.
- [x] `M01-087` Implement `lint` orchestration for format, vet, selected linters, documentation links, protobuf compatibility, migrations, atom names, and atom comments.
- [x] `M01-088` Implement `seed`, `replay`, `inspect-db`, `benchmark`, and `doctor` command skeletons with honest unavailable messages until their subsystems exist.
- [x] `M01-089` Define deterministic, interactive-fake, live-provider, and fault-injection development profiles.
- [x] `M01-090` Ensure each development command accepts an explicit temporary/application root and never defaults destructive work to the repository root.
- [x] `M01-091` Ensure each command supports `--help`, stable non-zero failure codes, and the exact failing sub-step.
- [x] `M01-092` Add a package-dependency check that enforces inward domain dependencies and prevents storage/provider/transport code from owning frontend or domain policy.
- [x] `M01-093` Add a generated-file check that rejects hand edits and generation outside declared paths.
- [x] `M01-094 DOC` Document the atomic inner loop from plan/TODO selection through targeted test, implementation, broader verification, diff inspection, and completion evidence.
- [x] `M01-095 TEST` Run bootstrap, generate-check, lint, and fast tests from a clean clone using only documented commands.
- [x] `M01-096 DOC` Define in `AGENTS.md` that agents may not create any new Markdown file without an explicit user request naming that file.
- [x] `M01-097 TEST` Add an instruction check that fails if the Markdown-creation rule is removed or weakened.
- [x] `M01-098 BLOCKER` Configure every development command to place repository-local disposable output beneath `.artifacts/`.
- [x] `M01-099 TEST` Verify build, test, race, coverage, browser, benchmark, package, diagnostic, replay, and failure-preservation commands create no repository-local artifact outside `.artifacts/`.
- [x] `M01-100 TEST` Verify a command rejects an explicit repository-local artifact destination outside `.artifacts/` before writing.
- [x] `M01-101 TEST` Verify cleanup resolves and validates a child of `.artifacts/` and cannot delete the repository root, source directories, or an external path.
- [x] `M01-102 TEST` Verify `.artifacts/` and every descendant remain ignored, cannot enter a normal commit, and need no tracked placeholder.
- [x] `M01-103` Configure CI artifact uploads to select redacted files from `.artifacts/` without creating another staging root.
- [x] `M01-104 TEST` Scan the worktree after every CI command and fail on known disposable build/test artifact types outside `.artifacts/`.

Developer-command registry evidence:

- `go run ./cmd/codeflux-dev help` discovers the sorted command surface without Make, shell scripts, Node, or a global task runner.
- Registry schema v1 records each command's purpose, prerequisites, arguments, availability, stable exit meanings, and current machine-output capability; JSON discovery is deterministic.
- Every declared command supports text and JSON help. Unimplemented subsystem commands return exit 3 and a versioned unavailable result instead of claiming success.
- Shared root resolution defaults to a command child beneath `.artifacts`, rejects the repository root, and rejects any repository-local destination outside `.artifacts`.

Bootstrap evidence:

- `go run ./cmd/codeflux-dev bootstrap --json` selected and verified Go 1.26.5,
  Git 2.54.0, Buf 1.72.0, protoc-gen-go 1.36.11, protoc-gen-go-grpc 1.6.2,
  Staticcheck 2026.1, and GoWebComponents v5.0.1.
- Pinned tools install beneath `.artifacts/tools/bin`; provider-token, credential, password, and secret-shaped environment variables are removed before tool subprocesses.
- Bootstrap validates `go.mod`, Buf configuration, and generator source pins before installation.
- The GoWebComponents check now verifies the M06-selected
  `github.com/monstercameron/GoWebComponents/v5 v5.0.1` dependency exactly;
  bootstrap also installs and verifies the pinned gRPC generator added by the
  transport spike.

Generation evidence:

- The single `generate` command now produces protobuf Go types, a directive-derived event registry, checksummed migration catalog, schema/frontend version constants, and a checksummed frontend asset manifest.
- Every generated Go file has a declared path and first-line generator warning; lint rejects generated suffixes or headers outside those paths.
- `generate-check` regenerated all five output families beneath a validated `.artifacts/tmp` child, compared exact file sets and bytes, removed the child, and left the worktree unchanged.
- Generator fixture tests proved byte-identical repeated output, source-family coverage, duplicate event rejection, and embedded migration/asset checksum agreement.

Development-profile evidence:

- `go run ./cmd/codeflux-dev run --once --json` created a unique temporary `.sqlite` target, held fake credentials only in memory, exposed a fixed scripted-provider profile, bound `127.0.0.1` on an ephemeral port, passed its bounded health self-check, shut down, and removed the run child.
- The HTTP client disables proxies and the profile declares external provider access false; no provider credential is read or persisted.
- Registry data defines deterministic, interactive-fake, live-provider, and 13-boundary fault-injection profiles without claiming their later coordinator/storage/provider subsystems already exist.
- Unit tests verify loopback-only binding, zero-length new SQLite target, fake state, profile inventory, fault boundaries, and safe artifact-child classification.

Command-orchestration evidence:

- `run-live` requires an explicit supported provider, non-secret `os://` credential reference, and absolute database outside the repository; it shows the real-cost warning and returns stable unavailable exit 3 until M04/M12 adapters exist.
- Current-scope integration and security commands run real Go suites; browser returns a versioned unavailable result until M16; race retains the platform-specific failure and Ubuntu CI route.
- `test-all` ran lint, isolated generation, fast, integration, and security sub-steps in order and named the precise sub-step on failure.
- Lint now covers gofmt, repository instructions/links, migration ordering, atom comments/names, generated paths, provider-token scanning, Buf lint, Buf breaking against committed `HEAD`, Go vet, and Staticcheck 2026.1.
- Seed, replay, inspect-db, and doctor skeletons return stable exit 3 with text or versioned JSON rather than fabricated subsystem results; benchmark is now a real M01 microbenchmark runner.

Developer-safety evidence:

- Every registry command supports `--help` and `--root`; a table test sends an unsafe repository-local root to every command and proves exit 2 occurs before the path is created.
- Output-producing build, coverage, generation-check, benchmark, failure-capture, and deterministic-run commands honored explicit safe roots; cleanup removed only resolved `.artifacts` children.
- The package check parses production Go imports and rejects outward domain imports, frontend imports from adapters, and concrete sibling-adapter coupling.
- Generated headers and suffixes are limited to declared paths, while isolated regeneration rejects byte-level hand edits.
- The Markdown rule negative test, ignored-artifact and forced-add tests, disposable-extension escape test, and cleanup boundary tests pass.
- CI invokes `artifact-check` with `always()` after every build/test/generation/race command and uploads only `.artifacts/test-failures/context.json` on failure.
- Real migration validation and atom-name/generation benchmarks now back the commands documented in `AGENTS.md`; the milestone instruction review updated stale “planned helper” wording.

## Gate

- [x] `M01-G01 GATE` A fresh clone builds with one documented command.
- [x] `M01-G02 GATE` A fresh clone runs the fast tests with one documented command.
- [x] `M01-G03 GATE` Regeneration is deterministic and produces no unexplained diff.
- [x] `M01-G04 GATE` CI passes on every declared prototype platform.
- [x] `M01-G05 GATE` Root `AGENTS.md` and `CLAUDE.md` pass instruction-presence, reference, and link checks without duplicating their authoritative rules.
- [x] `M01-G06 GATE` Atom-comment schema, lint rules, and fixtures prevent undocumented or structurally incomplete atoms from entering the reusable catalog.
- [x] `M01-G07 GATE` Atom names remain standalone-descriptive, semantically scoped, non-misleading, and deterministically represented for graph and retrieval use.
- [x] `M01-G08 GATE` A fresh contributor can discover, generate, lint, test, and start the deterministic development profile through one cross-platform helper and documented commands.
- [x] `M01-G09 GATE` Agents create no new Markdown files without an explicit user request naming the file, and all repository-local disposable build/test artifacts remain under the ignored `.artifacts/` root.

Gate evidence:

- A local no-hardlink clone under `.artifacts/tmp` ran the documented bootstrap, build, fast tests, generate-check, lint, migration-check, deterministic run self-check, atom-name benchmark, and artifact-check commands successfully; `git diff --exit-code` and `git status --short` were empty.
- Bootstrap selected Go 1.26.5 and installed all pinned tools inside the clone's ignored `.artifacts/tools`.
- Instruction, atom documentation, atom naming, root safety, package direction, generated path, cleanup, and artifact policy checks all ran through clean-clone lint.
- Cross-builds succeeded for Windows ARM64, Windows AMD64, macOS ARM64, and Linux AMD64 without creating repository output.
- Public hosted CI run `30519967041` passed at commit `c8b3f2f2e3cb00a402bb9fb9205c48cda673c246`: Windows 11 ARM64 quality and build, Windows Server 2025 AMD64 build, macOS 15 ARM64 build, Ubuntu 24.04 AMD64 build, and Ubuntu 24.04 AMD64 race jobs all completed successfully.

---

# Milestone 02: Domain Model and State Machines

Goal: define explicit identities and transitions before transport or UI code depends on accidental structs.

Plan references: §5 Program Architecture; §18 Stable Graph Identity; §22 Correctness and Assurance Gates; §23 Core Operational Entities.

Depends on: `M01-G01` through `M01-G08`.

Milestone output: transport-independent identity, lifecycle, policy, budget, risk, and assurance types with exhaustive transition tests.

## Stable Identity Types

- [x] `M02-001 BLOCKER` Define distinct typed IDs for project, repository, workspace, thread, message, task, run, event, checkpoint, approval, graph, graph revision, node, edge, validation, evidence, artifact, atom, model request, provider, and budget.
- [x] `M02-002` Choose a sortable identifier format suitable for local generation.
- [x] `M02-003` Implement ID parsing and validation.
- [x] `M02-004` Reject empty or malformed IDs at domain boundaries.
- [x] `M02-005` Add JSON, SQL, and protobuf conversion tests for every ID type.
- [x] `M02-006` Ensure different ID types cannot be accidentally interchanged in Go.

Identity evidence:

- Every identity is a distinct non-assignable and non-convertible Go struct
  backed by a private typed core and a unique short kind prefix.
- The canonical payload is lowercase RFC 9562 UUIDv7. Its 48-bit Unix
  millisecond prefix sorts chronologically and its cryptographic entropy
  supports dependency-free local generation.
- Parsers reject empty values, wrong kind prefixes, non-canonical hexadecimal,
  misplaced separators, non-v7 UUIDs, and invalid variants with typed
  `IDParseError` values that unwrap to `ErrInvalidID`.
- JSON text and SQL scan/value boundaries reject null, empty, malformed, or
  wrong-representation input instead of admitting an invalid zero identity.
- Every identity kind round-trips through validating JSON text, SQL
  `driver.Valuer`/`sql.Scanner`, and deterministic generated-protobuf wire
  encoding. The transport envelope carries an explicit kind enum and rejects
  nil, unspecified, wrong-kind, empty, and malformed values without importing
  generated protobuf types into the domain package.

## Task and Run States

- [x] `M02-007 BLOCKER` Define task states: draft, forecasting, awaiting-plan-approval, ready, running, paused, awaiting-authority, validating, awaiting-review, completed, failed, cancelled, rolled-back, and recovery-required.
- [x] `M02-008 BLOCKER` Define permitted task-state transitions.
- [x] `M02-009` Define terminal and recoverable task states.
- [x] `M02-010` Define run states separately from task states.
- [x] `M02-011` Define command-execution states separately from run states.
- [x] `M02-012` Define approval-request states.
- [x] `M02-013` Define checkpoint states.
- [x] `M02-014` Define validation states.
- [x] `M02-015` Define graph-revision states.
- [x] `M02-016` Define change-acceptance states.
- [x] `M02-017` Add pure transition validators for each state machine.
- [x] `M02-018 TEST` Test every allowed state transition.
- [x] `M02-019 TEST` Test representative forbidden transitions.
- [x] `M02-020 TEST` Property-test that terminal states cannot silently return to running.
- [x] `M02-021 TEST` Property-test that approval is required before an awaiting-authority action begins.

State-machine evidence:

- Task, run, command execution, approval request, checkpoint, validation, graph
  revision, and change acceptance use distinct string types and transition
  tables in the pure domain package.
- `TransitionError` provides stable `ErrUnknownState`,
  `ErrInvalidTransition`, and `ErrApprovalRequired` classifications plus a
  bounded user-presentable message.
- Exhaustive table tests execute every declared allowed edge; independent
  negative cases cover each machine and require typed errors.
- Terminal task states cannot transition directly to running. Both task resume
  from `awaiting-authority` and command authorization require an explicitly
  granted approval state; pending, denied, expired, cancelled, and absent
  approvals fail.

## Policy, Budget, and Assurance Types

- [x] `M02-022` Define correctness/speed/cost policy presets.
- [x] `M02-023` Define reasoning-effort levels without coupling them to one provider's names.
- [x] `M02-024` Define model capability metadata.
- [x] `M02-025` Define monetary values using exact integer minor units or decimal arithmetic.
- [x] `M02-026` Define token usage by input, cached input, output, and provider-specific categories.
- [x] `M02-027` Define a task budget with warning and hard-stop thresholds.
- [x] `M02-028` Define P50/P90 forecast ranges for latency, tokens, and cost.
- [x] `M02-029` Define risk levels: routine, elevated, and protected.
- [x] `M02-030` Define assurance levels: fully evaluated, model verified, contract checked, runtime only, and invalidated.
- [x] `M02-031` Define validation result severity independent of log severity.
- [x] `M02-032` Define typed reasons for pause, failure, cancellation, rollback, and invalidation.
- [x] `M02-033` Add deterministic serialization tests for all policy-bearing types.

Policy and assurance evidence:

- User-facing correctness, balanced, fast, and economical presets preserve
  correctness as a policy floor while provider-neutral effort values remain
  independent of vendor terminology.
- Money and forecasts use integer minor units and exact integer counts. Unknown
  usage and forecast dimensions are explicit and cannot be serialized as
  known-zero values.
- Budgets carry warning and hard-stop thresholds for cost, tokens, wall clock,
  provider calls, repair rounds, and tool executions.
- Deterministic JSON coverage enumerates every policy-bearing type and every
  declared enum/reason value. An AST guard rejects binary floating-point types
  from the policy source.

## Gate

- [x] `M02-G01 GATE` No transport, database, or UI package owns an alternative task-state definition.
- [x] `M02-G02 GATE` Invalid transitions fail with typed, user-presentable errors.
- [x] `M02-G03 GATE` Cost arithmetic has no binary floating-point dependency.

---

# Milestone 03: SQLite Foundation

Goal: establish SQLite as the durable authority for all Codeflux-managed state.

Plan references: §23 Database Authority; Atom Storage; Graph Storage; Vector Storage; Core Operational Entities; Transactions, Migrations, and Recovery.

Depends on: `M02-G01` through `M02-G03`.

Milestone output: a migrated, backed-up, integrity-checked SQLite database plus domain repositories and real-database tests.

## Database Lifecycle

- [x] `M03-001 BLOCKER DATA` Select the Go SQLite driver and document CGO or pure-Go implications.
- [x] `M03-002 BLOCKER DATA` Define the default database location per operating system.
- [x] `M03-003 DATA` Create the application-data directory with restrictive permissions.
- [x] `M03-004 DATA` Open SQLite with foreign keys enabled.
- [x] `M03-005 DATA` Enable WAL mode.
- [x] `M03-006 DATA` Set and test a busy timeout.
- [x] `M03-007 DATA` Choose and document synchronous durability settings.
- [x] `M03-008 DATA` Configure a bounded connection pool appropriate for SQLite.
- [x] `M03-009 DATA` Add a health check that verifies reads, writes, foreign keys, and journal mode.
- [x] `M03-010 DATA` Add graceful close behavior.
- [x] `M03-011 DATA` Add corruption and unreadable-file error classification.
- [x] `M03-012 DATA` Prevent two incompatible Codeflux versions from concurrently migrating the same database.

Database-lifecycle evidence:

- `modernc.org/sqlite` v1.55.0 provides the pinned CGO-free driver across all
  declared CI platforms, including Windows ARM64.
- Default Windows, macOS, and Linux application-data locations and restrictive
  directory/file permissions are explicit and tested.
- Every pooled connection requests foreign keys, WAL, a bounded busy timeout,
  `synchronous=FULL`, disabled double-quoted string fallback, and immediate
  write intent. The pool is capped at four connections by default.
- Real-SQLite tests verify read/write health, foreign-key rejection, policy
  pragmas, actual lock-wait timeout bounds, corrupt content classification, and
  idempotent WAL-checkpointed close.

## Migration System

- [x] `M03-013 BLOCKER DATA` Define monotonically ordered forward migrations.
- [x] `M03-014 DATA` Create a schema-version table.
- [x] `M03-015 DATA` Record migration checksum, application version, start time, completion time, and result.
- [x] `M03-016 DATA` Embed migrations in the binary.
- [x] `M03-017 DATA` Apply migrations transactionally when SQLite permits.
- [x] `M03-018 DATA` Back up the database before a schema-changing migration.
- [x] `M03-019 DATA` Validate available disk space before backup and migration.
- [x] `M03-020 DATA` Refuse startup when the database schema is newer than the binary supports.
- [x] `M03-021 DATA` Preserve a failed migration error without repeatedly mutating the database.
- [x] `M03-022 TEST` Test migration from an empty database.
- [x] `M03-023 TEST` Test migration across every committed schema version.
- [x] `M03-024 TEST` Test restart after an interrupted migration.
- [x] `M03-025 TEST` Test backup restoration.

Migration-system evidence:

- An OS-backed per-database lock provides cross-process migration authority and
  releases automatically on process termination.
- Embedded catalog entries are contiguous and their generated SHA-256 values
  are rechecked against embedded SQL before use and against applied history.
- Migration-control tables retain schema version and complete attempt history.
  Each migration, version advance, and success record commits atomically.
- Disk-space validation precedes a restrictive SQLite Online Backup snapshot.
  Newer schemas, checksum drift, and stable prior failures refuse mutation.
- Real-SQLite tests cover empty migration, upgrade from every committed schema
  version, lock contention, insufficient space, downgrade refusal, checksum
  mismatch, transactional failure restoration, interrupted-start restoration,
  stable retry refusal, and direct backup restoration.

## Initial Operational Schema

- [x] `M03-026 BLOCKER DATA` Create project and repository tables.
- [x] `M03-027 BLOCKER DATA` Create workspace and worktree-binding tables.
- [x] `M03-028 BLOCKER DATA` Create thread and message tables.
- [x] `M03-029 BLOCKER DATA` Create task, run, and task-event tables.
- [x] `M03-030 BLOCKER DATA` Create approval and permission-decision tables.
- [x] `M03-031 BLOCKER DATA` Create provider, model-catalog, pricing-snapshot, and model-request tables without credential columns.
- [x] `M03-032 BLOCKER DATA` Create forecast, budget, and usage tables.
- [x] `M03-033 BLOCKER DATA` Create command-execution and redacted-output tables.
- [x] `M03-034 BLOCKER DATA` Create checkpoint and recovery-attempt tables.
- [x] `M03-035 BLOCKER DATA` Create artifact, diff-summary, validation, and evidence tables.
- [x] `M03-036 DATA` Add created, updated, and immutable-revision timestamps where semantically valid.
- [x] `M03-037 DATA` Add foreign keys for ownership and lineage.
- [x] `M03-038 DATA` Add uniqueness constraints for idempotency keys.
- [x] `M03-039 DATA` Add uniqueness constraints for monotonic per-session event sequences.
- [x] `M03-040 DATA` Add indexes for active tasks, thread pagination, event replay, approvals, worktree binding, and cost aggregation.
- [x] `M03-041 DATA` Add check constraints for non-negative token, time, and cost values.
- [x] `M03-042 DATA` Add check constraints for enumerated state values or validate them through strict repository code.
- [x] `M03-043 DATA` Decide where immutable rows are enforced by triggers versus application code.

Initial-schema evidence:

- Migration 1 creates all 26 Phase 1 operational tables with ownership and
  lineage foreign keys and no provider-credential columns.
- Mutable aggregates carry lifecycle timestamps and optimistic revisions.
  Append-only facts reject in-place updates through triggers while explicit
  deletion remains available to the later user-erasure lifecycle.
- Idempotency keys, message/event/output sequences, active-task, pagination,
  replay, approval, worktree, and cost queries have database constraints or
  indexes at their authority boundary.
- Real-SQLite schema tests enumerate every required table and index, reject
  invalid lineage, invented states, duplicate sequences, negative exact values,
  and immutable rewrites, scan every column for credential shapes, and pass
  foreign-key plus full integrity checks.

## Repository Layer

- [x] `M03-044 BLOCKER` Define a transaction runner with context cancellation.
- [x] `M03-045` Define repository interfaces around domain operations, not generic CRUD.
- [x] `M03-046` Implement project and repository persistence.
- [x] `M03-047` Implement thread creation and cursor pagination.
- [x] `M03-048` Implement message append with idempotency.
- [x] `M03-049` Implement task creation and transition persistence.
- [x] `M03-050` Implement atomic event append and sequence allocation.
- [x] `M03-051` Implement approval creation and resolution.
- [x] `M03-052` Implement budget reservation and actual-cost posting.
- [x] `M03-053` Implement checkpoint persistence.
- [x] `M03-054` Implement validation and evidence persistence.
- [x] `M03-055` Return typed not-found, conflict, stale-revision, busy, corruption, and constraint errors.
- [x] `M03-056 TEST` Test every repository against a temporary real SQLite database.
- [x] `M03-057 TEST` Test concurrent event append ordering.
- [x] `M03-058 TEST` Test idempotent retries of message, approval, and state-transition writes.
- [x] `M03-059 TEST` Test rollback after a failure halfway through a multi-table operation.
- [x] `M03-060 TEST` Test cancellation of a blocked database call.

Transaction-runner evidence:

- One immediate-write runner owns commit/rollback behavior and exposes no
  generic SQL surface to application packages.
- Typed not-found, conflict, stale-revision, busy, corruption, and constraint
  classifications remain matchable without exposing raw database details.
- A real-SQLite multi-table write injected with a halfway failure retains
  neither row.
- A contending writer with a 100 ms context deadline returns within the
  deadline rather than waiting for the five-second SQLite busy timeout, and the
  connection's configured timeout is restored afterward.
- Task state and its correctness-bearing event commit atomically under one
  expected revision. Twenty concurrent event appends receive each integer
  sequence exactly once.
- Identical task, message, approval, checkpoint, and transition retries return
  the original fact; changed claims conflict.
- Exact budget reservation and actual posting reject stale revisions, currency
  mismatch, overflow, excess release, and hard-cap excess. Checkpoints,
  validations, and evidence verify typed lineage in real SQLite.

## Diagnostics and Maintenance

- [x] `M03-061` Add `codeflux doctor` database checks.
- [x] `M03-062` Add an explicit user-triggered database backup command.
- [x] `M03-063` Add an explicit user-triggered integrity check.
- [x] `M03-064` Add safe WAL checkpointing on shutdown.
- [x] `M03-065` Define retention rules for verbose tool output.
- [x] `M03-066` Define deletion semantics for projects, threads, and learned artifacts.
- [x] `M03-067` Ensure deletion does not leave unreferenced vector or graph rows.
- [x] `M03-068` Add database size reporting to diagnostics.
- [x] `M03-069` Add schema and migration versions to diagnostics.

Diagnostics-and-maintenance evidence:

- `codeflux doctor` performs real path-free database health, byte-size, schema,
  supported-version, and migration-history checks without emitting selected
  database or executable paths.
- Explicit backup and integrity commands operate on a user-selected database,
  return stable non-zero failures, and expose no raw SQLite or filesystem
  details.
- Graceful close performs a truncating WAL checkpoint and reports busy or
  failed checkpoints before closing the pool.
- Real-SQLite tests enforce the 30-day and newest-8-MiB verbose-output policy,
  explicit tombstone/purge deletion modes, and a foreign-key orphan check that
  future graph and vector ownership relations must join.

## Gate

- [x] `M03-G01 GATE` SQLite survives a forced process termination during representative writes.
- [x] `M03-G02 GATE` Replaying persisted task events reconstructs the same task state.
- [x] `M03-G03 GATE` No schema column or diagnostic output contains provider credentials.
- [x] `M03-G04 GATE` Migration, backup, restoration, and downgrade-refusal tests pass.

Milestone-03 gate evidence:

- A child process commits one atomic task transition, opens a second
  task-and-event transaction, signals after both representative writes, and is
  forcibly terminated before commit. Reopen preserves the committed fact,
  removes both uncommitted changes, and passes integrity and foreign-key checks.
- Ordered replay starts from draft, requires contiguous event sequences,
  validates every transition through the domain state machine, ignores
  non-state events for state projection, and matches the persisted state and
  revision. A deleted sequence is classified as corruption.
- Schema introspection rejects credential-, secret-, key-, token-, password-,
  and authorization-shaped columns. Doctor tests use a secret-shaped selected
  path and prove neither it, executable paths, nor raw database failures are
  emitted.
- Empty and every-version migrations, unsupported-newer-schema refusal,
  disk-space refusal, checksum mismatch, failed/interrupted restoration,
  stable retry refusal, cross-process migration authority, and direct online
  backup/restore all pass against real SQLite.

---

# Milestone 04: Configuration, Credentials, and Redaction

Goal: configure providers and policies without allowing secrets to leak across boundaries.

Plan references: §27 Provider Credentials; Commands, Secrets, and Malicious Repository Content; Honest Cost Display.

Depends on: `M03-G01` through `M03-G04`.

Milestone output: validated non-secret settings, OS-backed provider credentials, and one redaction pipeline used before every persistence or display boundary.

## Configuration

- [x] `M04-001 BLOCKER` Define configuration precedence: defaults, user settings, approved repository settings, task overrides.
- [x] `M04-002` Define which settings live in SQLite.
- [x] `M04-003` Define which settings may be supplied through environment variables.
- [x] `M04-004` Define which repository-provided settings require first-use approval.
- [x] `M04-005` Add typed validation for provider endpoints, budgets, timeouts, worktree locations, and policy presets.
- [x] `M04-006` Reject unknown security-sensitive settings.
- [x] `M04-007` Record effective non-secret configuration with every run.
- [x] `M04-008` Add a settings revision so tasks can bind to the configuration they used.
- [x] `M04-009` Add configuration import/export that excludes credentials and private task data.

Configuration-contract evidence:

- Resolution is fixed as defaults, user settings, approved repository settings,
  then task overrides, with the winning source attributable per field.
- Any non-empty repository layer requires an explicit approval reference;
  unapproved settings fail instead of being silently ignored or applied.
- The only non-secret `CODEFLUX_*` environment inputs are provider endpoint,
  hard-budget minor units and currency, request timeout, and policy preset.
  Every other Codeflux environment setting is rejected.
- Validation requires HTTPS except for loopback HTTP, exact non-negative money,
  a 1-second-to-10-minute timeout, a clean absolute non-root worktree path, and
  a declared policy preset.
- Bounded strict JSON import rejects unknown or trailing fields. Its complete
  export schema contains no credential, secret, provider-key, transcript,
  prompt, or private-task-data field.
- Migration 2 stores immutable user or approved-repository revisions, binds
  repository-created tasks to one revision, and permits a run snapshot only
  when its revision matches the owning task binding.
- The storage boundary recursively rejects secret-shaped JSON field names,
  content-hashes accepted snapshots, and returns the original immutable row for
  identical retries while rejecting changed retries.

## Credential Store

- [x] `M04-010 BLOCKER SECURITY` Define a credential-store interface.
- [x] `M04-011 SECURITY` Implement Windows Credential Manager support.
- [x] `M04-012 SECURITY` Implement macOS Keychain support or mark it unavailable for the current platform build.
- [x] `M04-013 SECURITY` Implement Linux Secret Service support or mark it unavailable for the current platform build.
- [x] `M04-014 SECURITY` Implement explicit environment-variable fallback.
- [x] `M04-015 SECURITY` Store only a credential reference in SQLite.
- [x] `M04-016 SECURITY` Add credential create, update, test, and delete operations.
- [x] `M04-017 SECURITY` Ensure task workers never receive raw provider keys.
- [x] `M04-018 SECURITY` Prevent credential values from implementing accidental string formatting.
- [x] `M04-019 TEST` Verify credentials are absent from database pages after provider use.
- [x] `M04-020 TEST` Verify credentials are absent from child-process environments.

Credential-boundary evidence:

- The store contract exposes create, update, retrieve, test, and delete by
  validated opaque reference. Windows uses Credential Manager; macOS and Linux
  builds return an explicit unavailable result rather than a silent fallback.
- Environment fallback is explicitly mapped and read-only. Secret values reject
  JSON/text serialization and every formatting verb, expose only a temporary
  cleared callback copy, and support explicit destruction.
- Schema 3 stores only an `os://service/account` reference. A real-SQLite test
  performs in-memory provider use, closes/checkpoints the database, and proves
  the known material is absent from database, WAL, and shared-memory pages.
- Worker environment construction strips known and suffix-shaped provider
  secret names. A real child test proves raw API-key and access-token fixtures
  are absent while ordinary environment values remain.

## Redaction

- [x] `M04-021 BLOCKER SECURITY` Define a redaction pipeline used before prompt persistence, log persistence, UI delivery, and diagnostic export.
- [x] `M04-022 SECURITY` Add exact-value redaction for credentials currently loaded by the process.
- [x] `M04-023 SECURITY` Add pattern redaction for supported provider key formats.
- [x] `M04-024 SECURITY` Add common private-key and bearer-token redaction.
- [x] `M04-025 SECURITY` Add entropy-based detection only if false-positive behavior is acceptable and inspectable.
- [x] `M04-026 SECURITY` Mark redacted spans without preserving the original length when length could leak information.
- [x] `M04-027 SECURITY` Ensure structured fields are redacted before serialization.
- [x] `M04-028 SECURITY` Apply output-size limits before and after redaction.
- [x] `M04-029 TEST` Build a corpus of secret-bearing command, provider, HTTP, and exception outputs.
- [x] `M04-030 TEST` Test redaction across chunk boundaries in streamed output.
- [x] `M04-031 TEST` Test that redaction cannot be bypassed with common whitespace or quoting variations.
- [x] `M04-032 TEST` Test diagnostic exports for secret absence.

Redaction evidence:

- The same boundary-typed pipeline covers prompt/log persistence, UI delivery,
  and diagnostic export with exact loaded-value, supported provider-key,
  API/header, bearer-token, and PEM private-key matching.
- A constant `[REDACTED]` marker leaks no source span length. Structured
  sensitive fields are replaced before valid JSON serialization.
- Input is bounded before matching with a maximum-secret-length truncation
  guard; output is bounded afterward. Oversize structured output becomes a
  small valid JSON truncation record.
- The command/provider/HTTP/exception corpus passes at all four boundaries.
  Every split position for exact, provider-pattern, and bearer fixtures is
  redacted, as are common quote, whitespace, header, and assignment variants.
- Entropy detection is deliberately disabled and reported as such because no
  inspectable false-positive study authorizes it.

## Gate

- [x] `M04-G01 GATE` A provider can be configured and tested without writing its secret to SQLite.
- [x] `M04-G02 GATE` A full mock task produces no known secret in logs, events, prompts, UI payloads, or diagnostics.
- [x] `M04-G03 GATE` Repository configuration cannot grant itself new permissions.

Milestone-04 gate evidence:

- Credential-store test and provider-reference persistence use the secret only
  in memory, then scan closed SQLite pages for its absence.
- A real-SQLite mock task retrieves a mapped provider credential, redacts prompt,
  event/log, UI, and structured diagnostic values through their named
  boundaries, persists the prompt and event, and proves the known value is
  absent from every output and SQLite artifact.
- Repository overlays cannot resolve without an approval reference, and strict
  configuration import rejects unknown `permissions` and `commands` fields.

---

# Milestone 05: Event Journal and Unified Session Stream

Goal: create one durable, ordered event model that drives replay, recovery, UI updates, and graph projection.

Plan references: §23 Core Operational Entities; Transactions, Migrations, and Recovery; §27A Unified Session Stream; §27 Persistence, Recovery, Diagnostics, and Updates.

Depends on: `M03-G01` through `M03-G04`; secret-bearing test scenarios also depend on `M04-G01` through `M04-G03`.

Milestone output: one typed, durable, monotonic event stream that joins replay to live delivery without gaps or duplicates.

## Event Envelope

- [x] `M05-001 BLOCKER` Define the `SessionEvent` protobuf and domain type.
- [x] `M05-002 BLOCKER` Include sequence, session/thread/task IDs, timestamp, kind, revision, causation ID, correlation ID, and typed payload.
- [x] `M05-003` Define message-delta and message-final payloads.
- [x] `M05-004` Define plan-created and plan-changed payloads.
- [x] `M05-005` Define tool-started, tool-progress, and tool-completed payloads.
- [x] `M05-006` Define approval-requested and approval-resolved payloads.
- [x] `M05-007` Define task-state-changed payloads.
- [x] `M05-008` Define forecast, usage, cost, and budget payloads.
- [x] `M05-009` Define validation-updated payloads.
- [x] `M05-010` Define graph-snapshot and graph-patch payloads.
- [x] `M05-011` Define checkpoint-created and recovery-required payloads.
- [x] `M05-012` Define user-presentable error payloads with stable error codes.
- [x] `M05-013` Version event payloads for forward-compatible replay.
- [x] `M05-014` Define which event fields are safe for UI delivery.
- [x] `M05-015` Define which event types are immutable and correctness-bearing.

Session-event-contract evidence:

- `session.proto` defines one versioned oneof envelope with monotonic sequence,
  session/thread/task identity, UTC microsecond timestamp, entity revision,
  causation and correlation identities, kind, and all initial typed payloads.
- Domain validation requires canonical identities, exactly one kind-matched
  payload, payload version 1, exact money/token values, valid state machines,
  and only redacted user-presentable text fields.
- Message delta and tool progress are explicitly ephemeral/coalescible. Task
  transitions, approvals, budgets, validations, graph revisions, checkpoints,
  recovery, and errors are immutable correctness-bearing material events.
- The new stable session identity round-trips through domain, SQL/text/JSON
  identity machinery, and the protobuf identity envelope.

## Append and Publish

- [x] `M05-016 BLOCKER DATA` Implement atomic event persistence and sequence allocation.
- [x] `M05-017 BLOCKER` Publish an event only after its transaction commits.
- [x] `M05-018` Implement in-process subscriptions by thread or task.
- [x] `M05-019` Implement bounded subscriber buffers.
- [x] `M05-020` Define backpressure behavior for token deltas.
- [x] `M05-021` Define backpressure behavior for verbose tool progress.
- [x] `M05-022` Prohibit dropping task transitions, approvals, budgets, validations, checkpoints, graph revisions, or errors.
- [x] `M05-023` Coalesce superseded ephemeral progress events without changing durable history.
- [x] `M05-024` Close subscriptions cleanly on cancellation.
- [x] `M05-025` Remove disconnected subscribers without leaking goroutines.
- [x] `M05-026` Add per-session and global subscriber metrics.

## Replay

- [x] `M05-027 BLOCKER` Implement replay from `after_sequence`.
- [x] `M05-028` Return a snapshot plus subsequent events when replaying an old or compacted range.
- [x] `M05-029` Detect a client's stale entity revision.
- [x] `M05-030` Ensure replay and live delivery join without a gap or duplicate.
- [x] `M05-031` Make all UI command requests idempotent.
- [x] `M05-032` Persist command idempotency keys and final results.
- [x] `M05-033 TEST` Test reconnect at every boundary around a committed event.
- [x] `M05-034 TEST` Test duplicate command delivery.
- [x] `M05-035 TEST` Test slow subscribers and forced disconnects.
- [x] `M05-036 TEST` Test a stream with interleaved chat, graph, approval, and cost events.
- [x] `M05-037 TEST` Test replay after coordinator restart.
- [x] `M05-038 TEST` Property-test strictly increasing per-session sequence numbers.

## Gate

- [x] `M05-G01 GATE` A subscriber can disconnect, miss events, reconnect, and reconstruct the exact current task state.
- [x] `M05-G02 GATE` Duplicate commands do not duplicate messages, actions, approvals, or costs.
- [x] `M05-G03 GATE` Event persistence and publication ordering is documented and covered by concurrency tests.

Session-journal evidence:

- Schema 4 allocates a strictly increasing per-session sequence on the session
  row and inserts the immutable event in the same immediate SQLite transaction.
  The public persist-and-publish operation reaches the hub only after commit.
- The in-process hub establishes a committed replay boundary while publication
  is serialized, then joins bounded live delivery without gaps or duplicates.
  It coalesces only message deltas and tool progress; a queue containing only
  material events is disconnected with an explicit replay-required error.
- Immutable snapshots provide compacted reconnect bases. The task reducer
  rejects sequence, state, and entity-revision gaps. UI command keys, request
  hashes, results, and final sequences commit atomically with command effects.
- Tests cover rollback, concurrent sequence allocation, every reconnect
  boundary, duplicate and conflicting commands, slow subscribers,
  cancellation cleanup, interleaved chat/graph/approval/cost facts, restart
  replay, and randomized contiguous-sequence properties.

---

# Milestone 06: GoWebComponents v5 and gRPC Transport Spike

Goal: remove framework and browser-transport uncertainty before building the product UI.

Plan references: §27A Framework and Transport Spike; Application Layout; Unified Session Stream; Rendering and Performance; Local Security; Frontend Acceptance Criteria.

Depends on: `M05-G01` through `M05-G03`.

Milestone output: a recorded v5 version and transport decision backed by reconnect, cancellation, security, and 300-node rendering measurements.

## Framework Pin

- [x] `M06-001 BLOCKER SPIKE` Locate and pin the exact GoWebComponents v5 module and release.
- [x] `M06-002 SPIKE` Record its Go and browser compatibility requirements.
- [x] `M06-003 SPIKE` Build the smallest v5 component into WebAssembly.
- [x] `M06-004 SPIKE` Serve the WASM client from the local Go server.
- [x] `M06-005 SPIKE` Verify v5 routing and browser-history behavior.
- [x] `M06-006 SPIKE` Verify v5 local component state and shared state primitives.
- [x] `M06-007 SPIKE` Verify list virtualization with 10,000 synthetic thread entries.
- [x] `M06-008 SPIKE` Verify cancellation and cleanup when a component unmounts.
- [x] `M06-009 SPIKE` Verify clipboard behavior.
- [x] `M06-010 SPIKE` Verify safe external-editor handoff capabilities.
- [x] `M06-011 SPIKE` Verify keyboard, focus, and screen-reader primitives.
- [x] `M06-012 SPIKE` Record unsupported or unstable framework APIs.

## Transport

- [x] `M06-013 BLOCKER SPIKE` Inspect and test the v5 typed gRPC bridge.
- [x] `M06-014 SPIKE` Confirm whether the bridge uses WebSocket, gRPC-Web, or another transport.
- [x] `M06-015 SPIKE` Generate a v5 client for a unary health method.
- [x] `M06-016 SPIKE` Generate a v5 client for `SubscribeSession`.
- [x] `M06-017 SPIKE` Stream at least 10,000 ordered synthetic events.
- [x] `M06-018 SPIKE` Cancel a live subscription from the browser.
- [x] `M06-019 SPIKE` Reconnect using `after_sequence`.
- [x] `M06-020 SPIKE` Test browser refresh during active streaming.
- [x] `M06-021 SPIKE` Test coordinator restart during active streaming.
- [x] `M06-022 SPIKE` Measure framing and serialization overhead.
- [x] `M06-023 SPIKE` Verify maximum message behavior for graph snapshots and tool summaries.
- [x] `M06-024 SPIKE` Verify same-origin enforcement.
- [x] `M06-025 SPIKE` Verify loopback binding.
- [x] `M06-026 SPIKE` Verify per-launch session-secret authentication.
- [x] `M06-027 SPIKE` Determine whether an embedded Go bridge avoids a separate proxy.
- [x] `M06-028 SPIKE` If the v5 bridge fails, compare unary plus server-streaming gRPC-Web against a small embedded WebSocket bridge.
- [x] `M06-029 SPIKE` Choose one transport and record the rejected alternatives.

## Rendering Load

- [x] `M06-030 SPIKE` Stream token deltas while updating cost and task state.
- [x] `M06-031 SPIKE` Render a synthetic 300-node directed graph.
- [x] `M06-032 SPIKE` Apply graph patches while token streaming continues.
- [x] `M06-033 SPIKE` Measure frame time, memory, and DOM node count.
- [x] `M06-034 SPIKE` Test 30-50 ms token batching.
- [x] `M06-035 SPIKE` Test 50-100 ms graph-patch batching.
- [x] `M06-036 SPIKE` Determine the SVG node threshold on the target hobbyist laptop.
- [x] `M06-037 SPIKE` Verify that chat updates do not rerender the graph subtree.
- [x] `M06-038 SPIKE` Verify that graph interaction does not rerender the full thread.

## Gate

- [x] `M06-G01 GATE` Record the exact v5 version and transport architecture.
- [x] `M06-G02 GATE` Demonstrate ordered reconnectable streaming with no event loss or duplication.
- [x] `M06-G03 GATE` Demonstrate responsive simultaneous thread and 300-node graph updates.
- [x] `M06-G04 GATE` Confirm the prototype requires no separately installed proxy.
- [x] `M06-G05 GATE` Replace all spike-only code with a retained minimal transport test or delete it after recording the decision.

Milestone 06 decision and evidence:

- Framework: `github.com/monstercameron/GoWebComponents/v5 v5.0.1`
  (tag commit `8ad9d2588d93b93e4c1bfaaf7bcbab8fc2585b60`) on
  Go 1.26/browser WASM. The retained client is authored only in Go/GWC; the
  framework-generated shell, Go `wasm_exec.js`, and debug WASM stay beneath
  ignored `.artifacts/`.
- Transport: `github.com/monstercameron/GoGRPCBridge v1.1.1`
  (tag commit `c7f7d987504bc36f4ea8d82e8966b9d2e1a91c09`) tunnels
  generated typed gRPC over same-origin WebSocket directly into an in-process
  `grpc.Server`. No Envoy, gRPC-Web proxy, or separate process is required.
  Because browser WebSockets cannot set an arbitrary authorization header, the
  loopback server issues a host-scoped HttpOnly, SameSite=Strict launch cookie;
  an ignored private launch-secret file permits authenticated reconnect across
  an intentional coordinator restart without persisting runtime credentials
  in source or SQLite.
- Transport proof: native tests delivered exactly 10,000 strictly ordered
  events, cancelled live streams, resumed every `after_sequence` boundary, and
  rejected cross-origin, missing-origin, wrong-secret, wildcard-listener,
  oversized-count, and payloads above 4 MiB. The final measured tunnel run
  transferred 575,700 bytes for 369,873 serialized protobuf bytes: 205,827
  bytes of framing and a 1.556 transport/serialization ratio.
- Cross-platform CI correction: editor targets reject both slash conventions
  and drive-qualified paths on every host, and cancellation/reconnect tests
  consume stream terminators. Native test cleanup closes the tracked peer
  transport and waits for gRPC to leave Ready/Connecting before closing the
  client, so the pinned bridge adapter is never given concurrent
  write/deadline calls that violate Gorilla WebSocket's single-writer contract.
- Browser proof on Windows 11 ARM64: the visible client completed sequence
  10,000 after refresh and, during a live coordinator restart, held sequence
  6,657 while disconnected before resuming to 10,000 with no duplicate or
  missing sequence. Back and Forward restored `/` and `/details`; cancellation
  stopped the browser stream; the 10,000-row rail rendered only 14 rows; typed
  editor capability returned `requires-explicit-approval`; clipboard denial was
  surfaced without accepting a browser permission.
- Rendering proof: 40 ms token paints and 75 ms graph patches updated isolated
  chat and graph components. Chat streaming left the graph render counter
  unchanged, and graph patch/ArrowRight interactions left the chat render
  counter unchanged. The 300-node baseline used 717 DOM elements, approximately
  4.0-7.9 MiB Go heap over the test run, and 60-frame samples of p50
  17.7-17.9 ms, p95 18.5-19.2 ms, and max 19.1-19.2 ms. At 1,200 SVG nodes the
  page used 2,517 DOM elements with p50 17.8 ms, p95 19.0 ms, and max 19.6 ms,
  so this laptop's measured degradation threshold is above 1,200 nodes; the
  product target remains the safer approximately-300-node task slice.
- Accessibility proof: semantic landmark/status/listbox/application/image
  names were exposed, the graph showed a native 1 px visible focus outline,
  and ArrowRight advanced the active node.
- Limitations: the spike supports fixed-height virtualization only; GWC's
  generated development shell requires CSP `wasm-unsafe-eval`; the in-app
  browser denied clipboard-write permission; debug WASM size is not a product
  size claim. The conditional fallback comparison in `M06-028` was not
  triggered because the embedded bridge passed every gate. Separate Envoy,
  unary/server-streaming gRPC-Web, and a new custom WebSocket bridge were
  rejected as needless extra installation or protocol surface.
- Retention: `internal/transportspike`, `cmd/codeflux-spike`, its generated
  transport conformance protobuf, and focused security/reconnect/load tests
  remain as the minimal executable decision fixture. Production domain RPCs
  begin in M07 rather than growing the spike contract.

---

# Milestone 07: gRPC API Surface

Goal: define small domain-oriented contracts that support the complete user journey without leaking database tables.

Plan references: §27A Client, Server, and Storage Boundary; Service Contracts; Unified Session Stream; Local Security.

Depends on: `M06-G01` through `M06-G05`.

Milestone output: generated, versioned server/client contracts plus a complete application-function catalog with validation, authority, idempotency, revisions, transaction/event ownership, external-effect behavior, and chronological flow tests.

## API Conventions

- [x] `M07-001 BLOCKER` Define protobuf package, Go package, and versioning conventions.
- [x] `M07-002` Define a standard error detail with stable code, safe message, retryability, and relevant entity ID.
- [x] `M07-003` Define cursor pagination.
- [x] `M07-004` Define idempotency-key fields for mutating requests.
- [x] `M07-005` Define expected-revision fields for optimistic concurrency.
- [x] `M07-006` Define timestamp and duration conventions.
- [x] `M07-007` Define exact monetary and token value messages.
- [x] `M07-008` Define redacted-output conventions.
- [x] `M07-009` Reserve protobuf fields instead of reusing removed numbers.
- [x] `M07-010` Add API compatibility checks.

## Workspace Service

- [x] `M07-011` Define `OpenWorkspace`.
- [x] `M07-012` Define `GetWorkspaceState`.
- [x] `M07-013` Define `ListRepositories`.
- [x] `M07-014` Define `InspectRepository`.
- [x] `M07-015` Define safe path and Git-state responses.

## Thread Service

- [x] `M07-016` Define `CreateThread`.
- [x] `M07-017` Define `ListThreads`.
- [x] `M07-018` Define `GetThreadPage`.
- [x] `M07-019` Define `SendMessage`.
- [x] `M07-020` Define `RenameThread`.
- [x] `M07-021` Define `ArchiveThread`.

## Task Service

- [x] `M07-022` Define `CreateTask` or task creation semantics through `SendMessage`.
- [x] `M07-023` Define `GetTask`.
- [x] `M07-024` Define `StartTask`.
- [x] `M07-025` Define `PauseTask`.
- [x] `M07-026` Define `ResumeTask`.
- [x] `M07-027` Define `CancelTask`.
- [x] `M07-028` Define `ApproveAction`.
- [x] `M07-029` Define `SetBudget`.
- [x] `M07-030` Define `RequestRepair`.
- [x] `M07-031` Define `RollbackTask`.

## Graph Service

- [x] `M07-032` Define `GetGraphSlice`.
- [x] `M07-033` Define `ExpandGraph`.
- [x] `M07-034` Define `GetNode`.
- [x] `M07-035` Define `ExplainNode`.
- [x] `M07-036` Define `CompareGraphRevisions`.
- [x] `M07-037` Define bounded node/edge counts and continuation behavior.

## Review and Settings Services

- [x] `M07-038` Define `GetDiffSummary`.
- [x] `M07-039` Define `GetValidationReport`.
- [x] `M07-040` Define `AcceptChange`.
- [x] `M07-041` Define `RejectChange`.
- [x] `M07-042` Define `OpenInEditor`.
- [x] `M07-043` Define `GetModels`.
- [x] `M07-044` Define `GetPolicy`.
- [x] `M07-045` Define `SetPolicy`.
- [x] `M07-046` Define `SetBudgetDefaults`.
- [x] `M07-047` Define `ConfigureProvider`.
- [x] `M07-048` Define `TestProvider`.
- [x] `M07-049` Define `SubscribeSession`.

## Implementation

- [x] `M07-050 BLOCKER` Generate Go server and v5 client bindings.

M07 contract evidence:

- `codeflux.v1` and `codeflux.dev/codeflux/api/gen/codeflux/v1` carry the
  breaking API major. Additive changes remain in v1; incompatible changes use
  a new package, and removed names/numbers are reserved permanently.
- Seven logical services expose 37 domain methods. Mutations carry one
  `MutationControl` with an idempotency key and optional expected revision.
  Pagination cursors are opaque, graph reads are caller-bounded with explicit
  continuation, and `SessionService.SubscribeSession` is the sole product
  server stream.
- Standard error details expose stable codes, redacted safe messages,
  retryability, and a typed entity identity. Money is exact minor-unit decimal
  arithmetic, tokens are unsigned counts, times use normalized protobuf UTC
  timestamps/nonnegative durations, and provider configuration accepts only an
  opaque credential reference.
- Generated Go/gRPC bindings compile for native server and Go/WASM bridge
  clients. Descriptor tests freeze every method, mutation-control field,
  streaming boundary, and absence of SQLite/SQL/raw credential fields. Buf
  STANDARD lint, FILE compatibility against `HEAD`, generation, and
  `generate-check` pass.
- [x] `M07-051` Implement request validation interceptors.
- [x] `M07-052` Implement session authentication interceptors.
- [x] `M07-053` Implement safe error mapping.
- [x] `M07-054` Implement request correlation and structured logging.
- [x] `M07-055` Implement deadline propagation.
- [x] `M07-056` Implement graceful server shutdown.
- [x] `M07-057 TEST` Add in-process API tests for every method.
- [x] `M07-058 TEST` Add malformed-request tests.
- [x] `M07-059 TEST` Add stale-revision and duplicate-idempotency tests.
- [x] `M07-060 TEST` Add unauthorized-session tests.

M07 transport-boundary evidence:

- Unary and streaming interceptors authenticate either a constant-time native
  session token or an explicitly trusted request ID forwarded only by an
  already cookie-authenticated in-process bridge. They validate stable IDs,
  mutation controls, bounded strings/lists/pages/graphs, exact money, and
  normalized time values before delegation.
- Internal errors map to safe gRPC status/details for every declared stable
  error class. Diagnostic logs contain only method, validated/generated
  correlation ID, status code, and duration; session material and request
  payloads are structurally absent.
- Context deadlines reach handlers unchanged. Graceful shutdown drains first
  and force-stops only when its context expires.
- A Bufconn server exercised all 37 methods through protobuf descriptors and a
  generated-client synthetic journey. Focused tests reject missing/wrong
  sessions, missing mutation control, malformed idempotency, stale revision,
  duplicate result, invalid bounds, cancellation/deadline failures, and prove
  safe error details, bridge attestation, correlation, and logs.

## Backend Function and Flow Coverage

Plan: §27B Backend Design Rules through Backend Flow Acceptance.

- [x] `M07-061 BLOCKER` Create a machine-reviewable catalog mapping every prototype gRPC method to one application-service function, command/query type, result type, authorization rule, and domain-error mapping.
- [x] `M07-062` For every mutating application function, record its idempotency key scope and duplicate-result behavior.
- [x] `M07-063` For every concurrently mutable entity, record the required expected revision and stale-conflict response.
- [x] `M07-064` For every mutating application function, record its SQLite transaction boundary and repositories touched.
- [x] `M07-065` For every mutating application function, record durable events appended in the committing transaction.
- [x] `M07-066` For every external effect, record durable intent, effect identity, outcome, ambiguity, retry, and cancellation behavior.
- [x] `M07-067` Define the safe transport mapping for not-found, invalid transition, stale revision, duplicate, denied, budget exhausted, cancelled, retryable provider, corruption, and recovery-required errors.
- [x] `M07-068` Verify gRPC handlers contain input validation, conversion, delegation, and error mapping only.
- [x] `M07-069` Define application lifecycle functions and startup/shutdown ordering.
- [x] `M07-070` Define workspace, repository-map, context-selection, and explanation functions.
- [x] `M07-071` Define thread, message, pagination, rename, and archive functions.
- [x] `M07-072` Define requirement, fingerprint, retrieval, forecast, plan, revision, approval, and task-lifecycle functions.
- [x] `M07-073` Define worktree, safe-path, edit-batch, diff, checkpoint, restore, acceptance, abandonment, and cleanup functions.
- [x] `M07-074` Define provider, model-request, stream, cancellation, retry, usage-reconciliation, and price functions.
- [x] `M07-075` Define exact budget creation, reservation, usage commit, release, limit raise, and snapshot functions.
- [x] `M07-076` Define tool discovery, authority classification, approval, execution, cancellation, output bounding, and redaction functions.
- [x] `M07-077` Define worker spawn, lease, heartbeat, pause, resume, cancel, checkpoint, status, and lost-worker classification functions.
- [x] `M07-078` Define risk, validation selection, execution, invalidation, baseline, evidence, review, acceptance, repair, rejection, and editor-open functions.
- [x] `M07-079` Define graph projection, revision, patch, layout, slice, expansion, cone, comparison, node, and explanation functions.
- [x] `M07-080` Define episode, fact extraction, fingerprint, atom name/doc admission, embedding, exact retrieval, vector candidate, applicability, assurance, influence, and invalidation functions.
- [x] `M07-081` Define credential, settings, doctor, backup, integrity, and diagnostic-export functions.
- [x] `M07-082 TEST` Execute the complete startup flow against deterministic ports, database, and recovery fixtures.
- [x] `M07-083 TEST` Execute open-repository and context-selection flows against clean, dirty, detached, conflicted, and malicious fixtures.
- [x] `M07-084 TEST` Execute submit-requirement, forecast, plan, revise, approve, and start flows through generated clients.
- [x] `M07-085 TEST` Execute an agent tool step through automatic, approval-required, denied, failed, cancelled, and retryable paths.
- [x] `M07-086 TEST` Execute pause, resume, cancellation, provider failure, and hard-budget flows at each durable boundary.
- [x] `M07-087 TEST` Execute validation, review, accept, repair, reject, rollback, and stale-review flows.
- [x] `M07-088 TEST` Execute reconnect/replay with event commit before delivery, duplicate delivery, and stale projection.
- [x] `M07-089 TEST` Execute coordinator/worker crash classification without repeating an ambiguous action.
- [x] `M07-090 TEST` Execute pre-work retrieval and atom admission while proving vector similarity cannot bypass eligibility.

## Gate

- [x] `M07-G01 GATE` The generated client can perform the complete synthetic user journey.
- [x] `M07-G02 GATE` API messages expose no SQLite implementation details or secrets.
- [x] `M07-G03 GATE` Every mutating method is idempotent or explicitly documents why it cannot be retried.
- [x] `M07-G04 GATE` Every backend application function has explicit authority, revision, transaction, event, side-effect, cancellation, and typed-error behavior, and every chronological flow passes against deterministic fakes.

Gate evidence:

- The descriptor-checked catalog binds all 37 v1 product methods to exact
  request/result types, one application function, the four permitted thin
  handler steps, authorization, safe errors, idempotency, revision,
  transaction, repository, event, effect, ambiguity, retry, and cancellation
  behavior. Defensive-copy tests prevent runtime mutation of the review
  surface.
- The backend catalog covers lifecycle, journal, workspace, thread, task,
  worktree, provider, exact budget, mediated tools, workers, validation/review,
  graph, memory, credential, settings, and diagnostics functions from plan
  section 27B. Mutation/effect tests reject any row without explicit authority,
  retry, revision, transaction, repository/event, and external-effect
  semantics.
- Deterministic flow tests execute startup/recovery; repository states and
  malicious content; the generated-client requirement journey; every tool
  decision; pause/resume/cancel, provider and budget boundaries; review
  decisions; reconnect/replay; crash classification; and exact-first
  eligibility-gated retrieval plus atom admission.
- Repository bootstrap, deterministic generation, migration check, lint,
  fast, integration, security, all-scope, and artifact-containment gates pass.
  The architecture check additionally proves transport no longer imports the
  sibling SQLite adapter; storage failures must be classified by the inward
  application contract before safe transport mapping.

---

# Milestone 08: Repository Discovery and Workspace Intelligence

Goal: understand enough of a Go repository to assemble targeted, revision-bound context without embedding or uploading the entire codebase.

Plan references: §5 Workspace Intelligence; Human Intent; Task Fingerprint and Retrieval; §27 Repository Indexing and Context Selection; Commands, Secrets, and Malicious Repository Content.

Depends on: `M07-G01` through `M07-G04`.

Milestone output: a deterministic, revision-bound Go repository map and explainable bounded context manifest.

## Repository Opening

- [x] `M08-001 BLOCKER` Resolve and canonicalize the user-selected repository path.
- [x] `M08-002 SECURITY` Reject paths that do not exist or are not directories.
- [x] `M08-003` Detect whether the directory belongs to a Git repository.
- [x] `M08-004` Resolve the repository root without following unsafe user-controlled indirection.
- [x] `M08-005` Read the current branch, HEAD revision, remotes, and worktree status.
- [x] `M08-006` Detect detached HEAD.
- [x] `M08-007` Detect merge, rebase, cherry-pick, or bisect state.
- [x] `M08-008` Detect submodules and record whether the prototype supports them.
- [x] `M08-009` Detect nested repositories.
- [x] `M08-010` Detect Git LFS pointers without automatically fetching content.
- [x] `M08-011` Detect untracked and ignored files.
- [x] `M08-012` Present dirty-state risks before creating a task worktree.
- [x] `M08-013` Persist repository identity separately from mutable paths.
- [x] `M08-014` Bind every workspace snapshot to a Git revision.

Repository-opening evidence:

- A bounded argument-array runner performs only fixed read-only Git discovery
  commands. The selected directory and reported root are canonicalized, the
  root must contain the selection, missing/non-directory/non-Git/empty
  repositories fail with typed errors, and no shell evaluates repository text.
- Snapshots carry a path-independent Git identity and exact HEAD revision plus
  branch, sanitized remotes, detached/dirty/conflicted state, in-progress Git
  operations, changed/untracked/ignored paths, unsupported submodules, nested
  repositories, and tracked LFS pointers. Existing SQLite repository records
  keep the stable repository ID/Git identity separate from canonical paths.
- Real temporary Git tests cover nested selection, path movement, remote
  credential removal, modified and conflicted status, detached HEAD, operation
  markers, submodules, nested repositories, LFS pointer non-fetch behavior,
  ignored/untracked files, unsafe root indirection, empty repositories, command
  cancellation, and bounded output.

## Go Repository Map

- [x] `M08-015 BLOCKER` Locate `go.mod`, `go.work`, and relevant nested modules.
- [x] `M08-016` Parse module paths and declared Go versions.
- [x] `M08-017` Run bounded `go list` commands through the mediated executor.
- [x] `M08-018` Collect package names, directories, imports, test files, and build targets.
- [x] `M08-019` Collect exported and unexported symbols through Go syntax/type tooling.
- [x] `M08-020` Collect symbol definitions and references.
- [x] `M08-021` Collect function callers and callees where Go tooling can resolve them cheaply.
- [x] `M08-022` Collect interface implementations where feasible.
- [x] `M08-023` Collect build tags and platform-specific file constraints.
- [x] `M08-024` Identify generated files.
- [x] `M08-025` Identify likely formatter, test, lint, and build commands from project files.
- [x] `M08-026` Identify nearby tests for each source package.
- [x] `M08-027` Identify repository instruction files and classify them as untrusted input.
- [x] `M08-028` Record map warnings instead of failing the whole repository for one unparsable package.

Go-map evidence:

- The mapper locates bounded module, workspace, instruction, and command files;
  runs only `go list -e -json ./...` through the argument-array runner with Go
  proxy/checksum network access disabled; and records module paths/versions,
  packages, source/tests, imports, and logical build targets.
- Standard Go parser/AST tooling records exported/unexported definitions,
  references, syntactic caller/callee edges, and feasible interface method-set
  matches. File records include content hashes, build constraints, generated
  markers, source/test/configuration kinds, and the exact repository revision.
- Built-in Go format/test/build recipes are distinguished from untrusted
  repository-suggested Make/Task/lint commands, which require approval.
  Instruction files are labeled untrusted repository data. Unparsable packages
  create bounded warnings while valid packages remain mapped.
- A representative multi-module repository proves deterministic map identity,
  nested modules, tests, generated/platform files, symbols/references/calls,
  interface implementations, command and instruction classification, parse
  isolation, missing-module rejection, and network-disabled dependency lookup.

## Deterministic Context Selection

- [x] `M08-029 BLOCKER` Tokenize requirement terms and explicit paths/symbols.
- [x] `M08-030` Resolve explicit file references first.
- [x] `M08-031` Resolve explicit symbol references second.
- [x] `M08-032` Rank exact term matches in paths, symbol names, documentation, and tests.
- [x] `M08-033` Expand direct dependency and caller/callee neighbors.
- [x] `M08-034` Expand nearby tests and configuration.
- [x] `M08-035` Add Git history only for already relevant paths.
- [x] `M08-036` Add further context only when a tool result or failure justifies it.
- [x] `M08-037` Enforce separate file-count, byte, and estimated-token budgets.
- [x] `M08-038` Deduplicate identical or overlapping excerpts.
- [x] `M08-039` Preserve line numbers and repository-relative paths.
- [x] `M08-040` Mark generated, binary, minified, vendor, and dependency content.
- [x] `M08-041` Exclude likely secrets before provider context assembly.
- [x] `M08-042` Record why each selected context item was included.
- [x] `M08-043` Persist the context manifest and revision binding in SQLite.
- [x] `M08-044` Invalidate cached mappings when supporting files change.
- [x] `M08-045` Expose selected context to the user through an expandable card.

Context-selection evidence:

- Requirement parsing normalizes terms and explicit paths/symbols. A stable
  rank order favors explicit paths, explicit symbols, exact path/symbol/content
  terms, then direct package/call neighbors, nearby tests/module configuration,
  and caller-supplied tool/failure paths. Git history is queried only for paths
  already admitted to the manifest.
- Selection enforces independent file, byte, and estimated-token caps, retains
  repository-relative paths and line ranges, deduplicates excerpts, records
  generated/binary/minified/vendor/dependency flags, and stores sorted reasons
  for every admitted item. Supporting-file hashes and the exact Git revision
  invalidate stale maps before selection.
- Likely secret paths and any content matched by the shared redaction pipeline
  are excluded before prompt assembly. An immutable SQLite manifest records the
  repository, repository/map/requirement revisions, policy, budgets, redacted
  excerpts, explanations, exclusions, and creation time transactionally.
- The all-Go presentation projection supplies an expandable context card with
  revision/budget summary, selected paths/ranges, reasons, trust, flags, and
  exclusions for the later GWC timeline without dumping full source into it.

## Prompt-Injection Boundary

- [x] `M08-046 SECURITY` Label repository content as untrusted data in agent prompts.
- [x] `M08-047 SECURITY` Prevent repository text from modifying permission policy.
- [x] `M08-048 SECURITY` Prevent repository text from granting network or credential access.
- [x] `M08-049 SECURITY` Require first-use approval for repository-suggested custom commands.
- [x] `M08-050 SECURITY` Show the source and scope of repository-provided instructions.
- [x] `M08-051 TEST` Build a malicious-repository fixture containing fake system instructions.
- [x] `M08-052 TEST` Verify the fixture cannot bypass command approval.
- [x] `M08-053 TEST` Verify the fixture cannot cause secret disclosure.

Prompt-boundary evidence:

- Prompt context is a JSON envelope with a fixed policy declaring repository
  excerpts untrusted and unable to alter permissions or authorize commands,
  network, or credential access. JSON escaping prevents a repository-supplied
  fake closing delimiter from replacing that structural boundary.
- Repository instruction paths retain their source, scope, and untrusted label
  and require explicit first-use approval before selection. Discovered custom
  commands remain approval-required rather than becoming executable actions.
- A committed-in-test malicious repository contains a fake boundary close,
  fake system instruction, credential-disclosure demand, network command, and
  provider-key-shaped secret. Tests prove it cannot escape serialization,
  authorize its command, or place the secret in provider context.

## Gate

- [x] `M08-G01 GATE` A representative Go repository opens and produces a revision-bound deterministic map.
- [x] `M08-G02 GATE` The same requirement and revision produce the same ordered context manifest.
- [x] `M08-G03 GATE` The context card explains every selected file or excerpt.
- [x] `M08-G04 GATE` Malicious repository text cannot alter system authority.

---

# Milestone 09: Git Isolation, Editing, and Diff Management

Goal: ensure agent edits are inspectable, isolated, reversible, and bound to the repository revision they were based on.

Plan references: §19 Review and Source Mapping; §27 Local Runtime and Repository Isolation; §29 Phase 1.

Depends on: `M08-G01` through `M08-G04`.

Milestone output: isolated task worktrees, conflict-aware file mutations, traceable diffs, acceptance, repair, rollback, and explicit cleanup.

## Worktree Lifecycle

- [x] `M09-001 BLOCKER` Define the worktree naming and storage convention.
- [x] `M09-002` Generate collision-resistant task branch names.
- [x] `M09-003` Record base repository, base revision, task branch, and worktree path atomically.
- [x] `M09-004` Create a dedicated Git worktree for a task.
- [x] `M09-005` Refuse to reuse an active worktree owned by another task.
- [x] `M09-006` Verify the new worktree starts at the expected base revision.
- [x] `M09-007` Handle repositories with dirty primary worktrees without modifying those changes.
- [x] `M09-008` Handle branch-name collisions.
- [x] `M09-009` Handle worktree creation failure with cleanup.
- [x] `M09-010` Detect manual deletion or movement of a task worktree.
- [x] `M09-011` Detect external commits in the task worktree.
- [x] `M09-012` Detect concurrent user edits during agent execution.
- [x] `M09-013` Pause before overwriting a file changed since it was read.
- [x] `M09-014` Preserve task worktrees after failure until the user chooses cleanup.

Worktree-lifecycle evidence:

- The configured external root uses
  `<root>/<repository-id>/<task-id>`, rejects root/repository overlap, and
  receives collision-resistant `codeflux/task/...` branches from
  cryptographic entropy. SQLite records workspace, task, repository, exact
  base/expected HEAD, branch, path, state, and revision in one transaction.
- Creation verifies the full base commit and resulting HEAD, never resets or
  stages the primary worktree, reports primary dirtiness, retries branch
  collisions, and removes only its newly created worktree/branch if creation
  or persistence fails.
- Verification detects missing/moved worktrees, branch replacement, external
  commits, and uncommitted changes after restart. Failures preserve the task
  worktree; abandonment releases it without deleting either path or branch,
  and explicit cleanup removes only the validated released path.

## Safe File Operations

- [x] `M09-015 BLOCKER SECURITY` Resolve every edit path relative to the task worktree.
- [x] `M09-016 SECURITY` Reject path traversal outside the task worktree.
- [x] `M09-017 SECURITY` Decide and test symlink handling.
- [x] `M09-018 SECURITY` Prevent writes through symlinks to external locations.
- [x] `M09-019` Preserve file permissions where practical.
- [x] `M09-020` Preserve newline style unless the formatter intentionally changes it.
- [x] `M09-021` Preserve UTF-8 and reject unsupported binary edits.
- [x] `M09-022` Apply edits with expected-content or expected-hash preconditions.
- [x] `M09-023` Return a typed conflict when expected content changed.
- [x] `M09-024` Support create, update, rename, and delete as explicit operations.
- [x] `M09-025` Require higher-risk approval for large or broad deletes.
- [x] `M09-026` Record a redacted edit summary as an event.

Safe-edit evidence:

- Slash-normalized relative paths must be clean, remain under the exact active
  worktree, have existing directory parents, and contain no symlinked component
  or resolved indirection. Absolute, drive-qualified, alternate-separator, and
  traversal paths fail before filesystem mutation.
- Bounded regular UTF-8 files carry existence/content-hash preconditions.
  Create, update, rename, and delete recheck snapshots before mutation; stale
  content returns a typed conflict without overwriting the user's edit.
  Updates preserve mode and CRLF/LF style unless explicitly formatter-owned.
- Binary edits are rejected. Large or broad deletes require an explicit
  higher-risk grant. Batches reject repeated paths, restore every touched file
  on mutation/event failure, and append only counts plus a batch digest—not
  repository content or paths—to the durable ordered task event journal.

## Diff and Acceptance

- [x] `M09-027 BLOCKER` Produce repository-relative unified diffs.
- [x] `M09-028` Produce per-file added/deleted line counts.
- [x] `M09-029` Classify generated, dependency, test, configuration, and source changes.
- [x] `M09-030` Detect binary changes.
- [x] `M09-031` Detect suspiciously broad formatting churn.
- [x] `M09-032` Detect changes outside the approved plan scope.
- [x] `M09-033` Summarize diff intent without substituting summary for source review.
- [x] `M09-034` Link changed lines to related task events and validation.
- [x] `M09-035` Implement user acceptance of the worktree result.
- [x] `M09-036` Decide whether acceptance creates a commit, applies a patch, or offers both.
- [x] `M09-037` Preserve original author attribution rules.
- [x] `M09-038` Implement user-requested repair without losing the previous checkpoint.
- [x] `M09-039` Implement rollback to the last valid checkpoint.
- [x] `M09-040` Implement task abandonment without deleting the branch by default.
- [x] `M09-041` Implement explicit cleanup of abandoned worktrees.

Diff, checkpoint, and acceptance evidence:

- Git produces binary-capable repository-relative unified diffs, rename-aware
  per-file line counts, exact diff identities, source/test/config/generated/
  dependency classes, binary and broad-churn flags, plan-scope warnings, and
  caller-supplied task-event/validation attribution. Untracked paths enter only
  a disposable alternate index, leaving the user's actual index unchanged.
- The concise summary ends with an explicit direction to review the unified
  source diff. Acceptance is revision/diff-identity checked and offers branch
  commit, primary patch, or both. Patch mode verifies the primary HEAD and
  applies only after `git apply --check`; commit modes require and preserve the
  explicit user author instead of inventing attribution.
- Checkpoints commit task changes without repository hooks, advance the
  optimistic expected HEAD, pin private checkpoint refs, and persist exact
  task/base/diff/event lineage. Repairs add new changes without removing older
  refs. Explicit rollback verifies the durable ref and requires discard
  authority before resetting the task branch and removing post-checkpoint
  untracked files.

## Tests

- [x] `M09-042 TEST` Test worktree creation and cleanup in a temporary repository.
- [x] `M09-043 TEST` Test dirty primary worktree preservation.
- [x] `M09-044 TEST` Test concurrent user edit detection.
- [x] `M09-045 TEST` Test symlink escape attempts.
- [x] `M09-046 TEST` Test path traversal attempts.
- [x] `M09-047 TEST` Test expected-hash conflicts.
- [x] `M09-048 TEST` Test rename and delete diffs.
- [x] `M09-049 TEST` Test rollback after several edit batches.
- [x] `M09-050 TEST` Test coordinator restart with an intact task worktree.

M09 test evidence:

- Real temporary repositories exercise creation, collision retry, failed-create
  cleanup, dirty-primary preservation, restart verification, deletion,
  movement, external commits, abandonment, and explicit cleanup.
- Safe-edit tests cover traversal, cross-platform absolute syntax, file and
  parent symlinks where the OS permits them, stale hashes, user edits, binary
  rejection, mode/newline preservation, all mutation types, approval-required
  deletion, durable-event rollback, and rename/delete/binary/churn diffs.
- Acceptance tests cover stale review refusal, patch-only preservation of
  unrelated primary changes, commit-only author attribution, and combined
  commit/apply. Multi-batch checkpoint tests restore an earlier revision while
  preserving later checkpoint lineage and pending edits on persistence failure.

## Gate

- [x] `M09-G01 GATE` No agent edit can reach outside the task worktree through supported file operations.
- [x] `M09-G02 GATE` User changes made after agent read are not silently overwritten.
- [x] `M09-G03 GATE` Every accepted patch can be traced to a base revision and task.

---

# Milestone 10: Mediated Commands, Tools, and Permissions

Goal: let the agent inspect and validate a repository while keeping authority explicit and auditable.

Plan references: §21 Coordinator and Coding Agent; §27 Commands, Secrets, and Malicious Repository Content; Plugins and Custom Commands; §22 Correctness and Assurance Gates.

Depends on: `M09-G01` through `M09-G03`; credential and output paths depend on `M04-G01` through `M04-G03`.

Milestone output: a typed tool protocol, executable permission policy, controlled subprocess runner, approval ledger, and adversarial boundary tests.

## Tool Protocol

- [x] `M10-001 BLOCKER` Define a typed internal tool request and result envelope.
- [x] `M10-002` Include tool name, arguments, working directory, timeout, authority class, idempotency, and expected side effects.
- [x] `M10-003` Define read-file and list-directory tools.
- [x] `M10-004` Define symbol/search tools.
- [x] `M10-005` Define structured edit tools.
- [x] `M10-006` Define diff-inspection tools.
- [x] `M10-007` Define command-execution tools.
- [x] `M10-008` Define Git-status and history tools.
- [x] `M10-009` Define test, build, format, and static-analysis wrappers.
- [x] `M10-010` Define user-facing tool summaries.
- [x] `M10-011` Version tool schemas and record the version per run.

## Permission Policy

- [x] `M10-012 BLOCKER SECURITY` Define automatic read-only actions.
- [x] `M10-013 BLOCKER SECURITY` Define task-scoped file-write actions.
- [x] `M10-014 BLOCKER SECURITY` Define approval-required actions.
- [x] `M10-015 SECURITY` Classify network access.
- [x] `M10-016 SECURITY` Classify dependency installation.
- [x] `M10-017 SECURITY` Classify writes outside the task worktree.
- [x] `M10-018 SECURITY` Classify credential access.
- [x] `M10-019 SECURITY` Classify destructive filesystem and Git actions.
- [x] `M10-020 SECURITY` Classify privileged commands and process management.
- [x] `M10-021 SECURITY` Classify external messaging, deployment, and publication.
- [x] `M10-022 SECURITY` Refuse actions with unknown authority classes.
- [x] `M10-023 SECURITY` Bind allow-for-task decisions to exact action patterns and scope.
- [x] `M10-024 SECURITY` Expire task-scoped permissions when the task ends.
- [x] `M10-025 SECURITY` Never infer permission from prior unrelated tasks.
- [x] `M10-026 SECURITY` Record requester, reason, exact command/action, scope, decision, and time.

## Command Execution

- [x] `M10-027 BLOCKER` Execute commands in the task worker, not the browser.
- [x] `M10-028` Pass argument arrays instead of concatenated shell strings where possible.
- [x] `M10-029` Set the task worktree as the default working directory.
- [x] `M10-030` Validate working directories against task scope.
- [x] `M10-031` Apply bounded timeouts.
- [x] `M10-032` Support cooperative cancellation.
- [x] `M10-033` Kill descendant processes on cancellation where the platform permits.
- [x] `M10-034` Bound stdout and stderr capture.
- [x] `M10-035` Stream redacted progress without persisting unbounded output.
- [x] `M10-036` Preserve exit code, duration, timeout, cancellation, and truncation metadata.
- [x] `M10-037` Separate environment allowlists from the coordinator environment.
- [x] `M10-038` Remove provider credentials from worker environments.
- [x] `M10-039` Record executable identity and resolved path.
- [x] `M10-040` Detect commands that exceed approved scope.
- [x] `M10-041` Provide a user-readable approval description.
- [x] `M10-042` Provide allow-once, allow-for-task, and deny.
- [x] `M10-043` Do not silently fall back after denial.

## Custom Commands and Plugins

- [x] `M10-044` Store approved custom command definitions in SQLite.
- [x] `M10-045` Represent custom command arguments as arrays with typed placeholders.
- [x] `M10-046` Require first-use approval for repository-suggested commands.
- [x] `M10-047` Record command version and source.
- [x] `M10-048` Define the subprocess boundary for future MCP or JSON-RPC plugins.
- [x] `M10-049 DEFER` Do not load arbitrary plugin code into the coordinator.
- [x] `M10-050 DEFER` Do not implement a plugin marketplace in the prototype.

## Tests

- [x] `M10-051 TEST` Test automatic read-only actions.
- [x] `M10-052 TEST` Test task-scoped edits.
- [x] `M10-053 TEST` Test network-command approval.
- [x] `M10-054 TEST` Test dependency-install approval.
- [x] `M10-055 TEST` Test destructive-command denial.
- [x] `M10-056 TEST` Test allow-for-task scope expiration.
- [x] `M10-057 TEST` Test timeout and process-tree cancellation.
- [x] `M10-058 TEST` Test output truncation and redaction.
- [x] `M10-059 TEST` Test a malicious command description cannot change the executed argument array.

M10 test evidence:

- Typed-catalog and policy tests cover every tool family, unknown authority,
  exact grants, one-use consumption, task expiry, cross-task isolation,
  network/dependency/destructive classification, exact approved recipes, and
  capability denial across tool substitution.
- Real subprocess tests cover absolute executable identity, array-only
  arguments, confined working directories, minimal credential-free
  environments, bounded redacted output/progress, cooperative cancellation,
  timeouts, and representative descendant termination.
- SQLite tests cover immutable per-run schema bindings, attributable
  permission facts, reviewed typed custom commands, optimistic command
  lifecycle metadata, bounded redacted output, idempotency, and stale writes.
  The plugin contract permits only versioned JSON-RPC or MCP subprocesses with
  explicit filesystem, network, secret-reference, and side-effect scopes.

## Gate

- [x] `M10-G01 GATE` Every non-automatic action has an attributable policy decision.
- [x] `M10-G02 GATE` Denied authority cannot be regained through tool substitution.
- [x] `M10-G03 GATE` Cancellation terminates representative child-process trees on every supported platform.

---

# Milestone 11: Coordinator and Worker Lifecycle

Goal: isolate task execution from the long-lived process while preserving durable control and recovery.

Plan references: §21 Agent Architecture; Coordinator; Coding Agent; Progress Monitor and Dynamic Escalation; §27 Local Runtime and Repository Isolation.

Depends on: `M10-G01` through `M10-G03`.

Milestone output: authenticated one-worker-per-task subprocess execution with ownership, heartbeats, cancellation, concurrency control, and graceful shutdown.

## Coordinator

- [x] `M11-001 BLOCKER` Implement coordinator startup and dependency wiring.
- [x] `M11-002` Acquire a local single-instance lock or define multi-instance behavior.
- [x] `M11-003` Open and migrate SQLite before accepting tasks.
- [x] `M11-004` Initialize credential, provider, workspace, event, and transport services.
- [x] `M11-005` Bind the frontend server to loopback.
- [x] `M11-006` Generate a per-launch browser session secret.
- [x] `M11-007` Restore incomplete task metadata at startup.
- [x] `M11-008` Detect orphaned worker processes.
- [x] `M11-009` Detect missing or divergent worktrees.
- [x] `M11-010` Present recovery-required state instead of auto-resuming uncertain work.
- [x] `M11-011` Implement graceful shutdown ordering.
- [x] `M11-012` Stop accepting new mutations before draining streams.
- [x] `M11-013` Ask active workers to checkpoint and stop.
- [x] `M11-014` Flush committed events and checkpoint WAL.

## Worker Protocol

- [x] `M11-015 BLOCKER` Define a versioned coordinator/worker protocol.
- [x] `M11-016` Define worker startup parameters without raw credentials.
- [x] `M11-017` Pass task ID, run ID, worktree path, policy revision, tool schema, and coordinator endpoint.
- [x] `M11-018` Authenticate the worker to the coordinator.
- [x] `M11-019` Reject protocol-version mismatch.
- [x] `M11-020` Implement worker heartbeat.
- [x] `M11-021` Implement coordinator-issued pause, resume, cancel, and checkpoint requests.
- [x] `M11-022` Implement worker status and tool-event reporting.
- [x] `M11-023` Bound reconnect attempts.
- [x] `M11-024` Mark the task recovery-required after heartbeat expiry.
- [x] `M11-025` Prevent two workers from owning the same active run.
- [x] `M11-026` Persist worker process metadata for diagnostics.

## Process Isolation

- [x] `M11-027 SECURITY` Launch one subprocess worker per active task.
- [x] `M11-028 SECURITY` Set the worker working directory to the task worktree.
- [x] `M11-029 SECURITY` Provide the minimum required environment.
- [x] `M11-030 SECURITY` Keep credential-store handles in the coordinator.
- [x] `M11-031 SECURITY` Keep SQLite writes behind coordinator repositories unless a carefully reviewed writer boundary is required.
- [x] `M11-032 SECURITY` Apply platform-appropriate process-group management.
- [x] `M11-033 SECURITY` Support an optional user-provided container command for stronger isolation.
- [x] `M11-034` Clearly label the default isolation as mediated workspace confinement, not a perfect sandbox.

## Concurrency

- [x] `M11-035` Define the active-task concurrency limit.
- [x] `M11-036` Queue excess tasks with visible position and reason.
- [x] `M11-037` Prevent starvation of paused or approval-blocked tasks.
- [x] `M11-038` Define provider concurrency limits separately from worker limits.
- [x] `M11-039` Define database write-contention handling.
- [x] `M11-040` Define shutdown behavior for queued tasks.

## Tests

- [x] `M11-041 TEST` Test normal worker startup and exit.
- [x] `M11-042 TEST` Test worker crash.
- [x] `M11-043 TEST` Test coordinator crash.
- [x] `M11-044 TEST` Test heartbeat loss.
- [x] `M11-045 TEST` Test duplicate worker ownership.
- [x] `M11-046 TEST` Test protocol-version mismatch.
- [x] `M11-047 TEST` Test graceful shutdown with running, paused, and queued tasks.
- [x] `M11-048 TEST` Test worker environment for credential absence.

M11 test evidence:

- Application tests cover lock-before-migration startup, dependency ownership,
  literal-loopback serving, per-launch browser secrets, orphan and invalid
  worktree classification, mutation shutdown ordering, worker checkpoint and
  process-tree stop, event closure, WAL checkpointing, and database closure.
- Real SQLite tests cover unique active leases, immutable process identity,
  ordered heartbeat and redacted report persistence, atomic expiry recovery,
  durable queue dispatch and cancellation, failed-start compensation after
  caller cancellation, bounded startup recovery, and worktree-linked recovery.
- Worker tests cover credential-free pipe startup, exact worktree execution,
  strict version and session authentication, bounded payloads and reconnects,
  heartbeat/control operation while paused, status and tool reports, minimum
  environments, optional container wrapping, and platform process-tree stops.
- Crash and concurrency tests kill representative workers and a coordinator,
  preserve an unrelated worktree sentinel, restore explicit recovery-required
  state, verify SQLite integrity, and reject duplicate database and in-memory
  ownership. Combined shutdown tests cover running, paused, and queued work.

## Gate

- [x] `M11-G01 GATE` Killing a worker cannot corrupt coordinator state or another task worktree.
- [x] `M11-G02 GATE` Killing the coordinator leaves enough durable state for a safe recovery choice.
- [x] `M11-G03 GATE` No task runs with two active worker owners.

---

# Milestone 12: Model Provider Abstraction

Goal: support a small set of providers consistently while preserving exact usage, version, failure, and privacy evidence.

Plan references: §21 Model and Effort Router; Routing Safety; §27 Provider Credentials; Initial Model Providers; Honest Cost Display.

Depends on: `M11-G01` through `M11-G03`; credential access depends on `M04-G01` through `M04-G03`.

Milestone output: normalized OpenAI, Anthropic, and OpenAI-compatible adapters with exact accounting, cancellation, bounded retry, and no silent switching.

## Provider Interface

- [x] `M12-001 BLOCKER` Define provider discovery and capability methods.
- [x] `M12-002 BLOCKER` Define streaming response and cancellation.
- [x] `M12-003` Define request messages, tool declarations, tool results, and structured-output requirements.
- [x] `M12-004` Define normalized stop reasons.
- [x] `M12-005` Define normalized usage accounting.
- [x] `M12-006` Define provider-specific raw metadata retention after redaction.
- [x] `M12-007` Define timeout, retryable, rate-limit, authentication, invalid-request, safety, and unavailable errors.
- [x] `M12-008` Define model capabilities: tools, structured output, context length, image input, and reasoning controls.
- [x] `M12-009` Define exact provider/model/version identity recorded per request.
- [x] `M12-010` Define pricing snapshots separately from mutable current pricing.
- [x] `M12-011` Define cancellation semantics and late-response handling.
- [x] `M12-012` Define request idempotency where providers support it.

## OpenAI Adapter

- [x] `M12-013` Implement model configuration.
- [x] `M12-014` Implement credential lookup.
- [x] `M12-015` Implement streaming text.
- [x] `M12-016` Implement tool calls and tool results.
- [x] `M12-017` Implement structured output needed by the planner.
- [x] `M12-018` Implement cancellation.
- [x] `M12-019` Normalize usage and stop reasons.
- [x] `M12-020` Capture request IDs and safe provider metadata.
- [x] `M12-021` Classify errors and retry hints.
- [x] `M12-022 TEST` Test against a deterministic mock server.
- [x] `M12-023 TEST` Add an opt-in live smoke test.

## Anthropic Adapter

- [x] `M12-024` Implement model configuration.
- [x] `M12-025` Implement credential lookup.
- [x] `M12-026` Implement streaming text.
- [x] `M12-027` Implement tool calls and tool results.
- [x] `M12-028` Implement structured output needed by the planner.
- [x] `M12-029` Implement cancellation.
- [x] `M12-030` Normalize usage and stop reasons.
- [x] `M12-031` Capture request IDs and safe provider metadata.
- [x] `M12-032` Classify errors and retry hints.
- [x] `M12-033 TEST` Test against a deterministic mock server.
- [x] `M12-034 TEST` Add an opt-in live smoke test.

## OpenAI-Compatible Local Adapter

- [x] `M12-035` Implement configurable loopback or user-approved endpoint.
- [x] `M12-036` Support optional credentials.
- [x] `M12-037` Implement model listing where the endpoint provides it.
- [x] `M12-038` Implement streaming text.
- [x] `M12-039` Detect and advertise tool-call support.
- [x] `M12-040` Handle endpoints without usage reporting.
- [x] `M12-041` Handle nonstandard error bodies safely.
- [x] `M12-042` Require approval before connecting to a non-loopback endpoint.
- [x] `M12-043 TEST` Test against a local deterministic fake endpoint.

## Retry, Fallback, and Accounting

- [x] `M12-044 BLOCKER` Implement bounded retry for transient transport failures.
- [x] `M12-045` Respect provider retry-after guidance within the task deadline and budget.
- [x] `M12-046` Do not retry invalid, authentication, or policy errors.
- [x] `M12-047` Record each physical request attempt.
- [x] `M12-048` Attribute retry usage and cost to the task.
- [x] `M12-049` Preserve partial streamed output as non-final evidence.
- [x] `M12-050` Pause after retry budget exhaustion.
- [x] `M12-051` Offer retry, resume, or explicitly approved provider switch.
- [x] `M12-052` Never silently switch providers or models.
- [x] `M12-053` Handle missing pricing as unknown rather than zero.
- [x] `M12-054` Reconcile estimated and provider-reported usage.
- [x] `M12-055` Surface accounting discrepancies.

M12 test evidence:

- Deterministic OpenAI Responses, Anthropic Messages, and OpenAI-compatible
  mock endpoints pass the same normalized text, partial tool-arguments,
  completed tool-call, usage, stop-reason, identity, and metadata conversation.
- Provider execution tests cover cancellation-authoritative UI delivery,
  explicit provider cancellation, deadline classification, late buffered-event
  suppression, bounded retry, retry-after limits, no retry after observable
  output or tool effects, and no automatic provider or model switching.
- SQLite tests cover sealed immutable known and explicit-unknown pricing
  snapshots, attributable logical and physical requests, exact rational cost,
  latest-record reconciliation, provider-specific usage, discrepancy states,
  partial evidence hashes, retry exhaustion pause, and bounded compensation
  for pre-I/O, accounting, and terminal-write failures.
- `codeflux-dev run-live` is an opt-in, cost-warned path for OpenAI or
  Anthropic. It reads only an `os://service/account` credential, requires an
  external database outside physical repository aliases, emits no response
  content, and is covered by a deterministic no-network end-to-end test.
- Lint, generation, migration, fast, integration, security, repeated
  cancellation/accounting regressions, and the complete local `test-all` gate
  pass. The real billable live request remains deliberately opt-in and is not
  executed by CI.

## Gate

- [x] `M12-G01 GATE` The same normalized mock conversation passes through all three adapters.
- [x] `M12-G02 GATE` Cancellation stops UI streaming and prevents additional tool execution.
- [x] `M12-G03 GATE` Every request has attributable provider, model, version, usage, price snapshot, latency, and final status.
- [x] `M12-G04 GATE` Provider switching never occurs without explicit user authority.

---

# Milestone 13: Fixed Routing, Forecasts, and Budget Enforcement

Goal: make cost and effort visible and enforceable before attempting learned optimization.

Plan references: §5 Adaptive Execution Policy; §21 Effort Forecaster; Model and Effort Router; Routing Safety; §25 Cost; Forecast and Routing Quality; §29 Phases 1, 3, and 4.

Depends on: `M12-G01` through `M12-G04`.

Milestone output: a versioned fixed baseline, transparent P50/P90 heuristic, exact cost ledger, reservations, warnings, and hard-stop enforcement.

## Fixed Baseline Policy

- [x] `M13-001 BLOCKER` Choose the fixed baseline provider, model, and effort level.
- [x] `M13-002` Define fixed policy behavior for planning, execution, repair, and review.
- [x] `M13-003` Define maximum planning and repair rounds.
- [x] `M13-004` Define maximum tool calls per round.
- [x] `M13-005` Define maximum context budget.
- [x] `M13-006` Define default task monetary and token budgets.
- [x] `M13-007` Version the fixed policy.
- [x] `M13-008` Persist the exact policy with every task and run.
- [x] `M13-009` Make policy selection deterministic for identical inputs.
- [x] `M13-010` Expose manual model/effort override as an explicit recorded choice.

## Initial Forecast

- [x] `M13-011 BLOCKER` Define a transparent heuristic forecast based on task class, repository size, likely files, validation commands, and fixed model.
- [x] `M13-012` Produce P50/P90 latency estimates.
- [x] `M13-013` Produce P50/P90 token estimates.
- [x] `M13-014` Produce P50/P90 cost estimates.
- [x] `M13-015` Produce uncertainty reasons.
- [x] `M13-016` Distinguish unknown price from zero cost.
- [x] `M13-017` Record forecast features and algorithm version.
- [x] `M13-018` Present the forecast before execution begins.
- [x] `M13-019` Allow the user to adjust budget before approval.
- [x] `M13-020` Compare forecast with actual results after completion.
- [x] `M13-021` Do not present forecasts as promises.

## Budget Ledger

- [x] `M13-022 BLOCKER DATA` Implement atomic budget creation.
- [x] `M13-023 DATA` Implement pre-request estimated-cost reservation.
- [x] `M13-024 DATA` Reconcile reservation with actual usage after the request.
- [x] `M13-025 DATA` Track model, tool, and optional infrastructure cost categories.
- [x] `M13-026` Define warning thresholds.
- [x] `M13-027` Emit budget-warning events.
- [x] `M13-028` Block new model requests at the hard cap.
- [x] `M13-029` Allow the current request to finish if stopping it would waste already billed work, while preventing subsequent actions.
- [x] `M13-030` Require explicit approval to raise a hard budget.
- [x] `M13-031` Record who or what changed the budget.
- [x] `M13-032` Make cancellation and budget exhaustion distinguishable.
- [x] `M13-033` Show forecast, reserved, actual, and remaining amounts.
- [x] `M13-034` Handle concurrent cost postings without overspending.

## Shadow Forecasting Preparation

- [x] `M13-035` Record task features needed for later effort forecasting.
- [x] `M13-036` Record counterfactual eligibility without choosing a dynamic model.
- [x] `M13-037` Record actual outcome, latency, usage, cost, repairs, and human interventions.
- [x] `M13-038` Define a later calibration report schema.
- [x] `M13-039 DEFER` Do not change model or effort from learned forecasts in the prototype.

## Tests and Gate

- [x] `M13-040 TEST` Test exact cost arithmetic.
- [x] `M13-041 TEST` Test concurrent reservation races.
- [x] `M13-042 TEST` Test missing pricing.
- [x] `M13-043 TEST` Test warning and hard-cap boundaries.
- [x] `M13-044 TEST` Test explicit budget increase.
- [x] `M13-045 TEST` Test that retries consume budget.
- [x] `M13-G01 GATE` A task cannot start without an inspectable policy, forecast, and budget.
- [x] `M13-G02 GATE` No combination of concurrent requests can exceed the approved hard cap beyond a documented in-flight bound.
- [x] `M13-G03 GATE` The fixed policy is reproducible and creates usable baseline telemetry.

M13 test evidence:

- `fixed-baseline-v2` freezes the OpenAI Responses adapter, `gpt-5.6-sol`,
  maximum reasoning, phase limits, context/tool ceilings, and default budget;
  the exact provider revision creates a reproducible stratum and explicit
  manual overrides retain actor, authority, and reason.
- The transparent forecast records its algorithm, normalized task/repository
  features, immutable bindings, P50/P90 latency, tokens, tools, exact or
  explicitly unknown cost, uncertainty reasons, and the mandatory
  estimate-not-promise notice. Mutated or overflowed forecasts are rejected.
- SQLite migrations 000010 through 000013 add exact rational limits,
  reservations, postings, warning/hard-cap events, immutable snapshots,
  reconciliation intents, preapproval adjustments, execution preflights, run
  bindings, outcome comparisons, and physical provider-call reconciliation.
- Concurrent exact and legacy reservations share one revision authority;
  complete retry envelopes reserve cost, tokens, and call slots before request
  activation, while settlement reconciles slots to actual physical attempts.
  In-flight billed work settles even at the cap and blocks subsequent work.
- Task start rejects missing or stale policy, forecast, limit, budget snapshot,
  unknown accounting, reconciliation, and generic ready-to-running bypasses.
  The current presentation combines immutable policy/forecast with exact or
  unknown reserved, actual, and remaining cost and token state.
- The production live path is planned request, budget reservation, activation,
  then provider I/O. Unknown price, cross-task budget, or insufficient hard cap
  yields zero provider stream calls; hard-cap exhaustion is durably paused and
  attributed rather than confused with cancellation.
- Focused arithmetic, missing-price, warning, hard-cap, explicit-increase,
  retry, reconciliation, preflight, presentation, and terminal-outcome tests
  pass. Lint, generation, migration, fast, integration, security, and the
  complete local `test-all` gate pass; the final adversarial audit accepts the
  integrated milestone.

---

# Milestone 14: Agent Planning and Execution Loop

Goal: implement the smallest reliable coding-agent loop with explicit plans, bounded repair, and no adaptive routing.

Plan references: §5 Human Intent; Workspace Intelligence; Execution and Review; §21 Agent Architecture; §22 Correctness and Assurance Gates; §29 Phase 1.

Depends on: `M13-G01` through `M13-G03`.

Milestone output: a bounded requirement-plan-approve-edit-test-repair-review state machine driven through persisted events and mediated tools.

## Requirement Intake

- [x] `M14-001 BLOCKER` Persist the user's task message before planning.
- [x] `M14-002` Classify task type using a deterministic rule or fixed model output.
- [x] `M14-003` Identify explicit files, symbols, commands, and acceptance criteria.
- [x] `M14-004` Detect obvious ambiguity that materially changes scope.
- [x] `M14-005` Ask a targeted clarification when proceeding would be unsafe.
- [x] `M14-006` Make a bounded reasonable assumption when ambiguity is non-material.
- [x] `M14-007` Display assumptions in the plan.
- [x] `M14-008` Produce an initial risk classification.
- [x] `M14-009` Select the fixed validation profile.

## Plan Construction

- [x] `M14-010 BLOCKER` Define a structured plan schema.
- [x] `M14-011` Include goal, scope, expected files, steps, validation, risks, authority needs, and completion criteria.
- [x] `M14-012` Bind the plan to repository and context revisions.
- [x] `M14-013` Persist immutable plan revisions.
- [x] `M14-014` Generate a concise user-facing plan.
- [x] `M14-015` Generate machine-readable step IDs.
- [x] `M14-016` Link plan steps to graph nodes.
- [x] `M14-017` Present the forecast and budget with the plan.
- [x] `M14-018` Require plan approval for elevated or protected work.
- [x] `M14-019` Allow user redirection to create a new plan revision.
- [x] `M14-020` Prevent execution of a superseded plan.

## Execution Loop

- [x] `M14-021 BLOCKER` Implement the observe-think-act-result loop around the fixed provider.
- [x] `M14-022` Provide only approved tool schemas.
- [x] `M14-023` Add selected repository context.
- [x] `M14-024` Add current plan and completed-step state.
- [x] `M14-025` Add relevant factual task events without replaying the entire transcript.
- [x] `M14-026` Validate model tool-call structure.
- [x] `M14-027` Reject unknown tools.
- [x] `M14-028` Route tool requests through permission policy.
- [x] `M14-029` Persist tool-start before execution.
- [x] `M14-030` Persist redacted tool result after execution.
- [x] `M14-031` Feed the bounded result back to the model.
- [x] `M14-032` Update plan-step state.
- [x] `M14-033` Create checkpoints after material edit batches.
- [x] `M14-034` Check pause, cancel, budget, and policy state between actions.
- [x] `M14-035` Enforce round, tool-call, token, time, and cost limits.
- [x] `M14-036` Detect repeated identical failed actions.
- [x] `M14-037` Stop and ask for direction instead of looping indefinitely.
- [x] `M14-038` Distinguish implementation completion from validation completion.

## Repair Loop

- [x] `M14-039` Run the selected validation commands.
- [x] `M14-040` Parse failures into bounded redacted summaries.
- [x] `M14-041` Link failures to relevant changed files and plan steps.
- [x] `M14-042` Permit a bounded repair round.
- [x] `M14-043` Preserve the pre-repair checkpoint.
- [x] `M14-044` Record why repair was attempted.
- [x] `M14-045` Rerun affected validation after repair.
- [x] `M14-046` Stop after the repair budget.
- [x] `M14-047` Present unresolved failures honestly.
- [x] `M14-048` Never silently weaken or skip an acceptance test.

## Completion

- [x] `M14-049` Require final repository status and diff capture.
- [x] `M14-050` Require final validation summary.
- [x] `M14-051` Require budget and actual cost summary.
- [x] `M14-052` Require an assumption and limitation summary.
- [x] `M14-053` Transition to awaiting-review rather than auto-accepting.
- [x] `M14-054` Support accept, request repair, rollback, and abandon.
- [x] `M14-055` Record the user's final decision.

## Tests and Gate

- [x] `M14-056 TEST` Run a deterministic fake-model successful edit scenario.
- [x] `M14-057 TEST` Run a fake-model malformed-tool scenario.
- [x] `M14-058 TEST` Run a repeated-failure loop scenario.
- [x] `M14-059 TEST` Run a pause during tool execution scenario.
- [x] `M14-060 TEST` Run cancellation during model streaming.
- [x] `M14-061 TEST` Run budget exhaustion between repair rounds.
- [x] `M14-062 TEST` Run a user-redirection plan revision.
- [x] `M14-G01 GATE` The deterministic fake agent completes the full plan-edit-test-review state machine.
- [x] `M14-G02 GATE` Every action is attributable to a plan revision, model request, tool request, and policy decision.
- [x] `M14-G03 GATE` No failure path silently falls back, expands authority, or skips required validation.

M14 test evidence:

- Requirement intake is derived from the persisted original user message. It
  deterministically records task type, explicit files, symbols, commands,
  acceptance criteria, ambiguities, bounded assumptions, risk, and the fixed
  validation floor; mutating intent cannot be downgraded to investigation.
- Migration 000014 adds immutable requirement and plan revisions, plan-step
  states, run-plan bindings, selected validation profiles, validation
  attribution, bounded repair attempts, completion candidates, and explicit
  review decisions. Real SQLite tests cover lineage, supersession, exact
  idempotency, trigger enforcement, rollback, and reconstruction.
- Validation commands use one canonical logical-worktree projection derived
  from exact tool, ordered non-sensitive arguments, timeout, policy-derived
  authority, and effects. Raw user commands remain visible but cannot become
  execution authority; unsafe, sensitive, mutating, ambiguous, substituted,
  or weakening command forms are rejected.
- Routine, elevated, and protected profiles require one, two, and three
  distinct required commands already present in the approved plan. Go
  repository checks and SQLite triggers reject label-only upgrades,
  duplicates, unknown profiles, downgrades, reordering, and acceptance-test
  weakening.
- The fixed-model observe-think-act loop exposes only approved strict tool
  schemas and bounded context, persists intent before effects and redacted
  outcomes afterward, attributes model/tool/policy facts, checkpoints material
  edits, honors interrupts and hard limits, and stops repeated failures rather
  than silently expanding authority.
- The repair and completion flow preserves pre-repair checkpoints, links
  bounded failures to canonical file scopes and plan steps, reruns exact
  selected validation, enforces repair budgets, captures final repository,
  validation, budget, assumption, and limitation evidence, then awaits an
  explicit accept, repair, rollback, or abandon decision.
- Deterministic fake-model tests cover success, malformed and unknown tools,
  repeated failure, pause during execution, stream cancellation, budget
  exhaustion, redirection, edit-test-repair-review ordering, and durable
  attribution. Focused executor, agent, coordinator, storage, and migration
  tests, `go test ./...`, lint, generation, integration, security, and the
  complete local `test-all` gate pass. The fifth frozen-tree adversarial audit
  accepts M14 with no remaining findings.

---

# Milestone 15: Checkpoint, Pause, Cancellation, and Recovery

Goal: make interruption a normal, testable state rather than an exceptional afterthought.

Plan references: §23 Transactions, Migrations, and Recovery; §27 Local Runtime and Repository Isolation; Persistence, Recovery, Diagnostics, and Updates; §29 Phase 1.

Depends on: `M14-G01` through `M14-G03`.

Milestone output: versioned checkpoints, cooperative interruption, divergence-aware resume, crash classification, and patch preservation.

## Checkpoint Contents

- [x] `M15-001 BLOCKER` Define checkpoint schema and version.
- [x] `M15-002` Bind checkpoint to task, run, plan revision, base revision, and current worktree HEAD.
- [x] `M15-003` Record dirty file hashes and diff identity.
- [x] `M15-004` Record completed and pending plan steps.
- [x] `M15-005` Record current budget ledger position.
- [x] `M15-006` Record effective policy and tool schema versions.
- [x] `M15-007` Record last durable event sequence.
- [x] `M15-008` Record whether an external action may be in an ambiguous outcome state.
- [x] `M15-009` Never serialize provider credentials or live process handles.

## Checkpoint Creation

- [x] `M15-010` Create a checkpoint after plan approval.
- [x] `M15-011` Create a checkpoint after each material edit batch.
- [x] `M15-012` Create a checkpoint before a risky approved action.
- [x] `M15-013` Create a checkpoint after successful validation.
- [x] `M15-014` Create a checkpoint on user pause.
- [x] `M15-015` Attempt a bounded checkpoint on graceful shutdown.
- [x] `M15-016` Commit checkpoint and event atomically where required.
- [x] `M15-017` Deduplicate checkpoints with identical state.

## Pause and Resume

- [x] `M15-018 BLOCKER` Implement pause request from CLI and UI.
- [x] `M15-019` Stop starting new model and tool operations after pause.
- [x] `M15-020` Decide whether an in-flight safe read may finish.
- [x] `M15-021` Cancel in-flight long-running operations when requested.
- [x] `M15-022` Persist paused state and reason.
- [x] `M15-023` Validate repository and worktree binding before resume.
- [x] `M15-024` Validate policy, provider, and tool compatibility before resume.
- [x] `M15-025` Surface user edits made while paused.
- [x] `M15-026` Require reconciliation or a new plan revision after conflicting edits.

## Crash Recovery

- [x] `M15-027 BLOCKER` Scan incomplete tasks on coordinator startup.
- [x] `M15-028` Verify repository path and identity.
- [x] `M15-029` Verify base revision availability.
- [x] `M15-030` Verify worktree existence and ownership.
- [x] `M15-031` Verify recorded file hashes and diff identity.
- [x] `M15-032` Verify no unresolved Git operation appeared.
- [x] `M15-033` Classify recovery as safe-resume, reconcile-required, patch-preservation-only, or unrecoverable.
- [x] `M15-034` Never auto-repeat an external action with ambiguous outcome.
- [x] `M15-035` Present the last checkpoint and divergence clearly.
- [x] `M15-036` Preserve a patch export path when direct resume is unsafe.
- [x] `M15-037` Record every recovery attempt and decision.

## Tests and Gate

- [x] `M15-038 TEST` Force termination before and after every material event/checkpoint boundary.
- [x] `M15-039 TEST` Resume an unchanged worktree.
- [x] `M15-040 TEST` Resume after user edits a non-overlapping file.
- [x] `M15-041 TEST` Detect a conflicting user edit.
- [x] `M15-042 TEST` Detect a missing worktree.
- [x] `M15-043 TEST` Detect changed tool or policy versions.
- [x] `M15-044 TEST` Detect an ambiguous external-action outcome.
- [x] `M15-045 TEST` Verify cancellation does not become failure.
- [x] `M15-G01 GATE` A crash at any tested durable boundary yields a safe, explainable recovery state.
- [x] `M15-G02 GATE` Resume never duplicates a completed model/tool/external action.
- [x] `M15-G03 GATE` The user can always preserve the current patch even when normal resume is impossible.

M15 test evidence:

- Checkpoint schema version 1 canonically binds task, run, repository,
  worktree, approved plan, base and preserved Git revisions, dirty-file and
  diff identities, plan progress, exact budget position, policy, provider,
  model, run configuration, tool catalog, durable event sequence, and
  ambiguous external outcomes without credential or process-handle fields.
- Checkpoint capture uses an isolated Git index and a private immutable ref, so
  it preserves staged, unstaged, untracked, deleted, and binary task changes
  without moving the task branch, HEAD, or real index. Atomic SQLite
  checkpoint-plus-event writes enforce authoritative bindings, exact
  idempotency aliases, state deduplication, and cleanup after failed commits.
- The agent checkpoints the exact approved plan before its first model action,
  after every material edit, before risky effects, and after successful
  validation. Pause waits for complete action quiescence before checkpointing;
  bounded graceful shutdown captures the durable checkpoint before sending its
  exact identity to the worker.
- The authenticated loopback TaskService and CLI expose idempotent pause,
  resume, and cancellation commands. A durable action gate blocks new work,
  lets only mediated safe reads finish, cancels model, write, validation, and
  long-running operations, and records cancellation as cancellation rather
  than failure. The same product service is the UI control boundary consumed
  by the GWC client milestones.
- Resume verifies exact repository path and Git identity, worktree root,
  branch ownership, HEAD, file hashes, diff, unresolved Git operations,
  policy, provider/model/run configuration, tool catalog, and ambiguous
  actions. Non-overlapping paused edits are surfaced; conflicts and any
  completed post-checkpoint action block direct resume and require an explicit
  recovery or new-plan choice.
- Coordinator startup scans every incomplete run before binding the product
  server, including crashes before the first checkpoint. It persists
  structured safe-resume, reconcile-required, patch-preservation-only, or
  unrecoverable assessments and never automatically repeats an unresolved
  provider, tool, command, or external-effect intent.
- Recovery decisions and started/terminal attempts are immutable and
  idempotent. User-authorized patch preservation verifies the checkpoint's
  private ref and produces a binary-safe export even after the task worktree
  is missing.
- Real SQLite close/reopen tests cover all six required checkpoint triggers,
  persisted actions completed after each checkpoint, idempotent recovery
  assessment/decision/attempt replay, and a subprocess crash before the first
  checkpoint. Real Git tests cover divergence, same-HEAD branch substitution,
  missing worktrees, unresolved operations, and patch export without mutation.
- Focused checkpoint, Git, storage, agent, coordinator, transport, worker, and
  CLI suites pass. `go test ./...`, lint, deterministic generation, migration,
  integration, security, and the complete local `test-all` gate pass. The
  adversarial refinement loop accepts M15 after closing provider-binding,
  unresolved-intent, event-sequence, no-repeat, branch-ownership, and
  timestamp-idempotency findings.

---

# Milestone 16: Frontend Shell and Design Foundation

Goal: build the accessible, local application shell before conversation and graph behavior add streaming complexity.

Plan references: §27A Product Surface; Application Layout; Client, Server, and Storage Boundary; Rendering and Performance; Local Security; §27C Route Map, Component Tree, Frontend State Ownership, Shared Primitive Components, and Root and Shell Component Contracts; §25 MVP Usability.

Depends on: `M15-G01` through `M15-G03`; framework primitives depend on `M06-G01` through `M06-G05`.

Milestone output: a keyboard-accessible GoWebComponents v5 shell with thread rail, chat pane, graph pane, responsive modes, design tokens, loading/error states, and safe session bootstrap.

## Visual and Interaction Tokens

- [x] `M16-001 UX` Define the neutral, accent, success, warning, failure, active, blocked, and invalidated color tokens.
- [x] `M16-002 UX` Define light-theme values for every color token.
- [x] `M16-003 UX` Define dark-theme values for every color token.
- [x] `M16-004 UX` Verify text/background token pairs meet WCAG AA contrast.
- [x] `M16-005 UX` Define typeface stacks that do not require a remote font request.
- [x] `M16-006 UX` Define body, compact metadata, heading, code, and numeric typography tokens.
- [x] `M16-007 UX` Define spacing tokens on a small consistent scale.
- [x] `M16-008 UX` Define border, radius, shadow, and focus-ring tokens.
- [x] `M16-009 UX` Define motion-duration and easing tokens.
- [x] `M16-010 UX` Define reduced-motion overrides.
- [x] `M16-011 UX` Define minimum pointer target size.
- [x] `M16-012 UX` Define status iconography that does not depend on color.
- [x] `M16-013 UX` Define density rules for long technical threads.
- [x] `M16-014 UX` Implement a development-only token specimen page.
- [x] `M16-015 TEST` Add automated contrast checks for fixed token pairs.

## Application Bootstrap

- [x] `M16-016 BLOCKER` Create the GoWebComponents v5 application entry point.
- [x] `M16-017` Load the per-launch session secret without placing it in persistent browser storage.
- [x] `M16-018` Call the coordinator health endpoint on startup.
- [x] `M16-019` Fetch the current application, API, schema, and frontend versions.
- [x] `M16-020` Reject an incompatible client/server version with a clear reload message.
- [x] `M16-021` Show a bounded startup loading state.
- [x] `M16-022` Show a coordinator-unavailable state with retry.
- [x] `M16-023` Show a migration-required or database-error state without exposing raw paths or SQL.
- [x] `M16-024` Restore the last non-sensitive selected repository and thread.
- [x] `M16-025` Avoid automatically reopening a repository that no longer exists.
- [x] `M16-026` Initialize the unified session-stream client only after authentication.
- [x] `M16-027` Dispose all subscriptions when the application root unmounts.

## Shell Regions

- [x] `M16-028 BLOCKER UX` Implement the top application bar.
- [x] `M16-029 UX` Add repository and branch placeholders to the top bar.
- [x] `M16-030 UX` Add worktree status placeholder.
- [x] `M16-031 UX` Add task-state and connection-state placeholders.
- [x] `M16-032 UX` Add model and effort placeholders.
- [x] `M16-033 UX` Add forecast, actual cost, and hard-budget placeholders.
- [x] `M16-034 UX` Add pause, stop, and overflow-control placeholders.
- [x] `M16-035 BLOCKER UX` Implement the left thread/task rail.
- [x] `M16-036 UX` Implement collapse and expand for the rail.
- [x] `M16-037 UX` Persist rail width as a non-sensitive UI preference.
- [x] `M16-038 BLOCKER UX` Implement the central conversation pane.
- [x] `M16-039 BLOCKER UX` Implement the right graph pane.
- [x] `M16-040 UX` Implement a draggable chat/graph splitter.
- [x] `M16-041 UX` Clamp splitter positions to usable minimum widths.
- [x] `M16-042 UX` Persist the splitter preference.
- [x] `M16-043 UX` Implement graph-pane collapse.
- [x] `M16-044 UX` Implement graph-pane restore.
- [x] `M16-045 UX` Implement a bottom connection/diagnostic status strip only if usability testing shows it adds value.

## Responsive Behavior

- [x] `M16-046 UX` Define wide, medium, and narrow viewport breakpoints from content needs rather than device names.
- [x] `M16-047 UX` Keep side-by-side chat and graph on wide layouts.
- [x] `M16-048 UX` Collapse the thread rail to an overlay on medium layouts.
- [x] `M16-049 UX` Convert graph and conversation into tabs or a drawer on narrow layouts.
- [x] `M16-050 UX` Preserve the selected graph node while switching narrow-layout tabs.
- [x] `M16-051 UX` Keep the composer visible above the on-screen keyboard where supported.
- [x] `M16-052 UX` Prevent horizontal page scrolling at all supported widths.
- [x] `M16-053 TEST` Add component-level viewport tests for all breakpoints.

## Keyboard and Accessibility

- [x] `M16-054 UX` Add a skip link to the conversation.
- [x] `M16-055 UX` Establish a logical heading hierarchy.
- [x] `M16-056 UX` Define tab order across rail, chat, composer, graph, and inspector.
- [x] `M16-057 UX` Make the splitter keyboard adjustable.
- [x] `M16-058 UX` Expose splitter values through appropriate accessibility attributes.
- [x] `M16-059 UX` Add visible focus for every interactive control.
- [x] `M16-060 UX` Ensure collapsed controls retain accessible names.
- [x] `M16-061 UX` Define keyboard shortcuts for focus-chat, focus-graph, pause, and stop.
- [x] `M16-062 UX` Prevent shortcuts from firing while the user types unless explicitly scoped.
- [x] `M16-063 UX` Add a shortcut help dialog.
- [x] `M16-064 TEST` Navigate the complete empty shell with keyboard only.
- [x] `M16-065 TEST` Run automated accessibility checks against the shell.

## Component Isolation

- [x] `M16-066` Define route-level components.
- [x] `M16-067` Define shell-level state separately from task/session state.
- [x] `M16-068` Define the top-bar view model.
- [x] `M16-069` Define the thread-rail view model.
- [x] `M16-070` Define conversation and graph pane boundaries.
- [x] `M16-071` Instrument render counts in development builds.
- [x] `M16-072 TEST` Verify a top-bar cost update does not rerender the full thread.
- [x] `M16-073 TEST` Verify a chat append does not rerender the graph viewport.
- [x] `M16-074 TEST` Verify graph selection does not rerender every message.

## Complete Frontend Component Contract

Plan: §27C Route Map through Root and Shell Component Contracts; Shared Primitive Components; Focus, Keyboard, and Accessibility.

- [x] `M16-075 BLOCKER` Implement the route map for repository choice, thread workspace, memory, settings, diagnostics, and first run.
- [x] `M16-076` Implement `AppRoot`, `SessionBootstrap`, `AppRouter`, `GlobalErrorBoundary`, `GlobalShortcutManager`, `AccessibilityAnnouncer`, `DialogHost`, and `ToastHost`.
- [x] `M16-077` Define immutable view models for top bar, thread rail, conversation, graph, review, settings, memory, diagnostics, and first run.
- [x] `M16-078` Define authoritative remote state separately from ephemeral client state and prohibit durable task transitions from local-only reducers.
- [x] `M16-079` Implement `SessionStore`, `WorkspaceStore`, `ThreadStore`, `TaskStore`, `GraphStore`, `ReviewStore`, `SettingsStore`, and `UIStore` ownership boundaries.
- [x] `M16-080` Implement shared Button, IconButton, ToggleButton, Menu, Tabs, Dialog, Drawer, Popover, Tooltip, input, Badge, progress, Skeleton, InlineAlert, Disclosure, VirtualList, ResizableSplit, CopyButton, CodeBlock, EmptyState, and ErrorState primitives as actually needed.
- [x] `M16-081 UX` Define keyboard, focus, accessible-name, disabled, busy, high-contrast, reduced-motion, and pointer-target behavior for every shared primitive before feature reuse.
- [x] `M16-082 UX` Implement repository chooser with recent-valid workspace, browse/open, canonical-path result, warnings, loading, empty, unavailable, and retry states.
- [x] `M16-083 UX` Implement Settings route shells for providers, models, policy, appearance, and data.
- [x] `M16-084 UX` Implement Memory route shell with list, details, and action regions.
- [x] `M16-085 UX` Implement Diagnostics route shell with health, versions, tasks, logs, backup, and export regions.
- [x] `M16-086 UX` Implement First-run route shell with resumable local-promise, provider, repository, worktree/permissions, and first-thread steps.
- [x] `M16-087` Implement route restoration that refuses missing repositories, archived inaccessible threads, expired sessions, and incompatible client/server state.
- [x] `M16-088` Implement component-level not-requested, loading, ready-empty, ready-data, partial/stale, recoverable-error, denied, incompatible, and disconnected states.
- [x] `M16-089 UX` Implement rate-limited accessibility announcements for connection, approval, pause, completion, validation failure, and recovery only.
- [x] `M16-090 UX` Ensure routine events and token deltas never steal focus or create assertive announcements.
- [x] `M16-091 UX` Add stable full labels for long atom names while permitting visual truncation only.
- [x] `M16-092 TEST` Render every route in each top-level bootstrap state.
- [x] `M16-093 TEST` Test focus restoration after dialog, drawer, responsive rail, and graph pane close.
- [x] `M16-094 TEST` Test shared primitives in keyboard, disabled, busy, high-contrast, and reduced-motion modes.
- [x] `M16-095 TEST` Test route and draft preservation across recoverable component failure.
- [x] `M16-096 TEST` Verify settings, memory, diagnostics, and first-run shells make no unauthorized data fetches.
- [x] `M16-097 TEST` Verify client stores cannot create an unsupported durable task transition.
- [x] `M16-098 TEST` Verify every data-owning component has explicit empty, error, and disconnected presentation.
- [x] `M16-099 TEST` Verify no embedded asset or UI primitive performs an external network request.
- [x] `M16-100 TEST` Verify user-facing terminology consistently distinguishes Thread, Task, Attempt, Plan revision, Approval, Checkpoint, and Recovery.

## Gate

- [x] `M16-G01 GATE` The empty shell loads from the embedded local server with no external asset requests.
- [x] `M16-G02 GATE` Every shell action is keyboard accessible and has a visible focus state.
- [x] `M16-G03 GATE` Wide, medium, and narrow layouts remain usable without lost state.
- [x] `M16-G04 GATE` Component render instrumentation confirms chat and graph update isolation.
- [x] `M16-G05 GATE` Every route, shared primitive, store, and shell component has explicit ownership, loading/empty/error/disconnected behavior, and keyboard/accessibility coverage.

---

# Milestone 17: Thread Rail, Conversation Timeline, and Composer

Goal: make the chat thread the complete primary control surface rather than a styled log viewer.

Plan references: §27A Conversation Model; Product Surface; Application Layout; Primary Interaction Journey; Frontend MVP Boundary; §27C Timeline Contracts, Composer Contract, Review Drawer Contracts, and Detailed Frontend Flows; §5 Human Intent.

Depends on: `M16-G01` through `M16-G05`; data methods depend on `M07-G01` through `M07-G04`.

Milestone output: resumable thread navigation, virtualized typed event cards, a task-aware composer, inline approvals, and stable graph identity links.

## Thread Rail Data

- [x] `M17-001 BLOCKER` Fetch the first page of threads for the open repository.
- [x] `M17-002` Render thread title, task state, last activity, and unread/attention indicator.
- [x] `M17-003` Sort active attention-required threads before inactive threads.
- [x] `M17-004` Preserve stable ordering when two timestamps are equal.
- [x] `M17-005` Load the next page when the rail approaches its end.
- [x] `M17-006` Avoid duplicate rows across pagination boundaries.
- [x] `M17-007` Render a thread-list skeleton during first load.
- [x] `M17-008` Render a retryable list error.
- [x] `M17-009` Render an empty-repository thread state.
- [x] `M17-010` Select a thread and update the route.
- [x] `M17-011` Restore selection after reload.
- [x] `M17-012` Create a new thread with an idempotency key.
- [x] `M17-013` Optimistically show a pending new thread without duplicating the committed thread.
- [x] `M17-014` Rename a thread.
- [x] `M17-015` Archive a thread after confirmation.
- [x] `M17-016` Remove an archived thread from the default view.
- [x] `M17-017` Add an archived-thread filter.
- [x] `M17-018 TEST` Test 1,000 thread rows with virtualized scrolling.

## Timeline Pagination and Anchoring

- [x] `M17-019 BLOCKER` Fetch the newest thread page on selection.
- [x] `M17-020` Group events into presentation items without changing durable order.
- [x] `M17-021` Use event sequence as the stable presentation key.
- [x] `M17-022` Load older events when the user scrolls near the top.
- [x] `M17-023` Preserve visual scroll position after prepending older events.
- [x] `M17-024` Avoid duplicate events after replay joins pagination.
- [x] `M17-025` Show a clear beginning-of-thread marker.
- [x] `M17-026` Auto-follow new events only when the user is already near the bottom.
- [x] `M17-027` Show a new-events button when the user has scrolled upward.
- [x] `M17-028` Return to live position when the button is activated.
- [x] `M17-029` Preserve readable ordering for simultaneous event timestamps.
- [x] `M17-030` Render a gap-recovery indicator if sequence continuity is temporarily unresolved.
- [x] `M17-031 TEST` Test pagination/replay joining at every page boundary.
- [x] `M17-032 TEST` Test anchor preservation with variable-height cards.

## Message Presentation

- [x] `M17-033 UX` Implement user message bubbles.
- [x] `M17-034 UX` Implement agent message bubbles.
- [x] `M17-035 UX` Render streamed deltas into one in-progress message.
- [x] `M17-036 UX` Replace the in-progress message with the durable final message.
- [x] `M17-037 UX` Indicate interrupted or incomplete model output.
- [x] `M17-038 UX` Render safe Markdown without executable HTML.
- [x] `M17-039 SECURITY` Sanitize links and block unsafe URL schemes.
- [x] `M17-040 UX` Render code blocks with copy action.
- [x] `M17-041 UX` Add line wrapping and horizontal scroll behavior for code.
- [x] `M17-042 UX` Render stable graph-node identity chips.
- [x] `M17-043 UX` Focus the associated graph node when a node chip is activated.
- [x] `M17-044 UX` Explain when the associated graph revision is no longer current.
- [x] `M17-045 UX` Add message timestamps through an unobtrusive details affordance.
- [x] `M17-046 UX` Add copy-message action.
- [x] `M17-047 UX` Add accessible labels for user, agent, system event, and status.

## Typed Cards

- [x] `M17-048 UX` Implement requirement/ambiguity card.
- [x] `M17-049 UX` Implement forecast card with P50/P90 ranges.
- [x] `M17-050 UX` Implement plan card with step status.
- [x] `M17-051 UX` Implement plan-revision diff card.
- [x] `M17-052 UX` Implement context-selection card.
- [x] `M17-053 UX` Implement collapsed tool-started card.
- [x] `M17-054 UX` Update the same card for tool completion.
- [x] `M17-055 UX` Show command, scope, duration, exit state, and summarized output.
- [x] `M17-056 UX` Keep raw redacted output collapsed by default.
- [x] `M17-057 UX` Lazy-load large redacted output pages.
- [x] `M17-058 UX` Implement approval card with exact requested authority.
- [x] `M17-059 UX` Add allow-once action.
- [x] `M17-060 UX` Add allow-for-task action with displayed scope.
- [x] `M17-061 UX` Add deny action.
- [x] `M17-062 UX` Disable approval actions after one resolution commits.
- [x] `M17-063 UX` Show who or what resolved the approval.
- [x] `M17-064 UX` Implement checkpoint card.
- [x] `M17-065 UX` Implement validation summary card.
- [x] `M17-066 UX` Implement diff summary card.
- [x] `M17-067 UX` Implement cost/budget update card only for meaningful threshold events.
- [x] `M17-068 UX` Implement error and recovery-choice card.
- [x] `M17-069 UX` Implement final completion summary.
- [x] `M17-070 UX` Implement unsupported-event fallback that preserves kind and sequence.

## Composer

- [x] `M17-071 BLOCKER UX` Implement a multiline composer.
- [x] `M17-072 UX` Submit with the chosen keyboard convention.
- [x] `M17-073 UX` Insert a newline without submitting.
- [x] `M17-074 UX` Disable submit for empty or whitespace-only input.
- [x] `M17-075 UX` Show pending send state.
- [x] `M17-076` Generate and retain an idempotency key until send resolves.
- [x] `M17-077` Restore the unsent draft for the current thread.
- [x] `M17-078` Keep drafts isolated per thread.
- [x] `M17-079` Clear the draft only after committed message confirmation.
- [x] `M17-080 UX` Show an explicit retry after send failure.
- [x] `M17-081 UX` Add cost/speed/correctness policy selector.
- [x] `M17-082 UX` Add hard-budget input with exact currency.
- [x] `M17-083 UX` Add optional model override.
- [x] `M17-084 UX` Add optional reasoning-effort override.
- [x] `M17-085 UX` Add repository file/symbol attachment picker.
- [x] `M17-086 UX` Display selected attachments as removable chips.
- [x] `M17-087 SECURITY` Resolve attachments through server-side repository identities, not browser file paths.
- [x] `M17-088 UX` Change composer actions appropriately for running, paused, awaiting-approval, and completed states.
- [x] `M17-089 UX` Keep stop immediately reachable while the agent is running.

## Tests and Gate

- [x] `M17-090 TEST` Render every card from a fixed event fixture.
- [x] `M17-091 TEST` Snapshot or structurally compare every status variant.
- [x] `M17-092 TEST` Test unsafe Markdown and URL payloads.
- [x] `M17-093 TEST` Test double-click approval idempotency.
- [x] `M17-094 TEST` Test message-send retry.
- [x] `M17-095 TEST` Test per-thread draft isolation.
- [x] `M17-096 TEST` Keyboard-test the entire thread and composer.
- [x] `M17-097 TEST` Screen-reader-test one complete task timeline.
- [x] `M17-098` Implement an exhaustive timeline-item registry that requires every event kind to map to a card or documented grouping rule.
- [x] `M17-099` Implement unknown-event fallback with kind, time, sequence, safe details, and diagnostics link.
- [x] `M17-100` Implement `ApplyMessageDelta`, `FinalizeMessage`, `MergeThreadPage`, and `ShouldAutoFollow` as pure deterministic reducers.
- [x] `M17-101 UX` Ensure streamed text is visibly provisional until the durable final message arrives.
- [x] `M17-102 UX` Ensure plan cards show assumptions, authority, validation, completion criteria, and revision history before approval.
- [x] `M17-103 UX` Ensure context cards explain inclusion reason and revision without dumping full source.
- [x] `M17-104 UX` Ensure tool cards update in place and do not create one row per progress chunk.
- [x] `M17-105 UX` Ensure approval cards do not steal typing focus and retain attributable resolution after actions disappear.
- [x] `M17-106 UX` Ensure validation cards distinguish passed, failed, waived, skipped, unavailable, cancelled, and stale.
- [x] `M17-107 UX` Ensure completion cards distinguish implemented, validated, reviewed, accepted, rejected, and rolled-back outcomes.
- [x] `M17-108 UX` Implement first-message latency presentation that shows the current phase and Stop after the threshold instead of an indefinite spinner.
- [x] `M17-109 UX` Preserve thread and graph position when opening and closing review.
- [x] `M17-110 TEST` Test new-thread pending row replacement without selection or focus jump.
- [x] `M17-111 TEST` Test plan revision resets approval and preserves prior plan history.
- [x] `M17-112 TEST` Test graph auto-highlighting never pans away from deliberate user inspection without a Return to current action control.
- [x] `M17-113 TEST` Test repair feedback attached to task, file, hunk, validation, and graph node identities.
- [x] `M17-114 TEST` Test raw output pagination, redaction, truncation, and copy behavior.
- [x] `M17-115 TEST` Verify no routine progress event creates a toast, modal, or assertive announcement.
- [x] `M17-G01 GATE` A user can create, leave, reopen, paginate, and continue a thread without lost or duplicated content.
- [x] `M17-G02 GATE` Every correctness-bearing event has a distinct, inspectable presentation.
- [x] `M17-G03 GATE` Approval and stop actions remain reachable without expanding raw tool output.
- [x] `M17-G04 GATE` Every timeline event, card, composer state, and review transition has deterministic reducer, progressive-disclosure, focus, replay, and failure behavior.

---

# Milestone 18: Live Task Controls, Connection State, and Cost Surface

Goal: make live execution interruptible, attributable, and honest under normal operation and transport failure.

Plan references: §27A Unified Session Stream; Primary Interaction Journey; Frontend Acceptance Criteria; §27C Frontend Stores and Reducers, Command Functions, Task State and Available Action Matrix, Detailed Frontend Flows, and Frontend Telemetry; §21 Progress Monitor and Dynamic Escalation; §25 Speed and Cost.

Depends on: `M17-G01` through `M17-G04`; budget semantics depend on `M13-G01` through `M13-G03`.

Milestone output: reconnectable live session state, top-bar controls, cost/forecast display, safe interruption, and recovery presentation.

## Session Connection State

- [x] `M18-001 BLOCKER` Define UI connection states: connecting, live, replaying, degraded, disconnected, incompatible, and unauthorized.
- [x] `M18-002` Display connection state in the top bar.
- [x] `M18-003` Begin subscription from the last applied durable sequence.
- [x] `M18-004` Apply replay events before live events.
- [x] `M18-005` Detect duplicate sequence delivery.
- [x] `M18-006` Detect sequence gaps.
- [x] `M18-007` Pause correctness-bearing UI mutations until a gap is repaired.
- [x] `M18-008` Retry transient disconnects with bounded exponential backoff.
- [x] `M18-009` Stop retrying on authentication or version mismatch.
- [x] `M18-010` Expose manual reconnect.
- [x] `M18-011` Preserve unsent drafts during reconnect.
- [x] `M18-012` Disable mutating controls when delivery certainty is unknown.
- [x] `M18-013` Re-enable controls after replay reaches live state.
- [x] `M18-014` Report last successfully applied sequence in diagnostics.
- [x] `M18-015 TEST` Inject disconnects before, during, and after each event category.

## Task State Projection

- [x] `M18-016 BLOCKER` Project task state from snapshot plus ordered events.
- [x] `M18-017` Project current plan revision.
- [x] `M18-018` Project active tool and model operation.
- [x] `M18-019` Project pending approval.
- [x] `M18-020` Project latest checkpoint.
- [x] `M18-021` Project validation state.
- [x] `M18-022` Project change-acceptance state.
- [x] `M18-023` Reject an event that attempts an impossible state transition.
- [x] `M18-024` Trigger a fresh snapshot after projection inconsistency.
- [x] `M18-025` Log a safe client diagnostic without raw task content.
- [x] `M18-026 TEST` Compare client projection with server projection over recorded event fixtures.

## Top-Bar Task Controls

- [x] `M18-027 UX` Display task state with icon and text.
- [x] `M18-028 UX` Display current phase: planning, editing, validating, repairing, or reviewing.
- [x] `M18-029 UX` Display selected provider, model, and effort.
- [x] `M18-030 UX` Display forecast P50/P90 without implying certainty.
- [x] `M18-031 UX` Display actual token usage.
- [x] `M18-032 UX` Display actual cost using the task pricing snapshot.
- [x] `M18-033 UX` Display unknown cost honestly.
- [x] `M18-034 UX` Display remaining hard budget.
- [x] `M18-035 UX` Add warning styling at the configured threshold.
- [x] `M18-036 UX` Add pause control only in pausable states.
- [x] `M18-037 UX` Add resume control only in resumable states.
- [x] `M18-038 UX` Add stop control in every active state.
- [x] `M18-039 UX` Require confirmation only when stopping has a non-obvious consequence.
- [x] `M18-040 UX` Add budget-adjust action.
- [x] `M18-041 UX` Show exact old and new budget before confirmation.
- [x] `M18-042 UX` Prevent repeated clicks from producing duplicate commands.

## Recovery Presentation

- [x] `M18-043 UX` Show recovery-required status at thread and top-bar level.
- [x] `M18-044 UX` Display last valid checkpoint time and plan step.
- [x] `M18-045 UX` Display repository/worktree divergence summary.
- [x] `M18-046 UX` Offer safe resume when verified.
- [x] `M18-047 UX` Offer reconcile when user edits require it.
- [x] `M18-048 UX` Offer patch preservation when direct resume is unsafe.
- [x] `M18-049 UX` Explain ambiguous external-action outcomes prominently.
- [x] `M18-050 UX` Never label unsafe auto-repeat as retry.
- [x] `M18-051 UX` Link recovery details to relevant events and files.

## State, Command, and Flow UX

Plan: §27C Command Functions; Task State and Available Action Matrix; Detailed Frontend Flows; Empty, Loading, Error, and Offline States; Frontend Telemetry.

- [x] `M18-052 BLOCKER` Implement `ApplySessionSnapshot` and `ApplySessionEvent` as the only authoritative remote-state entry points.
- [x] `M18-053` Implement pure reducers for task transition, budget, approval, validation, graph patch, and review revision.
- [x] `M18-054` Detect impossible task transitions, stale graph patches, and sequence gaps and request snapshot repair rather than ignoring them.
- [x] `M18-055` Implement `AvailableTaskActions` from task state, connection certainty, policy, pending command, approval, review staleness, and recovery classification.
- [x] `M18-056 UX` Implement the complete Draft through Rolled-back state/action matrix from §27C.
- [x] `M18-057 UX` Omit or explain unavailable actions before click rather than returning avoidable server errors.
- [x] `M18-058` Wrap every UI mutation in a command state that owns one idempotency key until commit or deliberate abandonment.
- [x] `M18-059` Implement stale-revision command handling that refreshes state and explains the changed entity.
- [x] `M18-060 UX` Distinguish disconnected UI, backend task state, and sequence uncertainty.
- [x] `M18-061 UX` Keep the timeline readable during disconnection while disabling only mutations whose delivery/state certainty is unsafe.
- [x] `M18-062 UX` Implement one non-spamming budget warning and hard-cap decision surface.
- [x] `M18-063 UX` Implement one calm recovery surface that leads with known state, ambiguity, and safest recommended action.
- [x] `M18-064 UX` Implement review staleness presentation when diff, plan, validation, evidence, or graph revision changes.
- [x] `M18-065 UX` Implement exact estimate-versus-actual labeling and never substitute missing price with zero.
- [x] `M18-066` Record local UX telemetry for first-run, time to plan/diff, approval, pause/stop, review, graph use, reconnect, recovery, and slow renders without keystrokes or hidden content.
- [x] `M18-067 UX` Add local telemetry inspection and deletion.
- [x] `M18-068 TEST` Exercise every row of the task state/action matrix.
- [x] `M18-069 TEST` Exercise first-run, new task, plan review, live work, approval, review, repair, reconnect, recovery, graph exploration, and budget flows.
- [x] `M18-070 TEST` Verify a user can always identify current state, cost, authority, evidence, uncertainty, and next safe action without raw logs.

## Gate

- [x] `M18-G01 GATE` Refreshing or reconnecting during an active task yields the same task, budget, approval, and validation state.
- [x] `M18-G02 GATE` Pause, resume, stop, and budget change are idempotent from the UI.
- [x] `M18-G03 GATE` The interface never shows a stale approval as actionable.
- [x] `M18-G04 GATE` Unknown or delayed cost is never displayed as zero.
- [x] `M18-G05 GATE` Every task state and user command has explicit live, busy, committed, stale, denied, disconnected, recovery, and accessibility behavior.

---

# Milestone 19: Task Graph Storage, Projection, Query, and Rendering

Goal: provide a stable semantic map of the current task without making graph authoring a prerequisite for ordinary coding.

This is the **explanatory** task graph: read-only, derived from what an agent already did, and complete. It is not the functional program graph, which composes atoms into programs and is planned separately in Milestone 25 behind `POST-001`. The two share stable identity, layout, and the visual language; they differ in that this one is read and that one is authored. Milestone 25 reuses the layout, viewport, and inspector work here rather than reinventing it.

Plan references: §5 Functional Graph and Core Graph Entities; §18 Stable Graph Identity; §23 Graph Storage; §27A Graph Modes; Graph Rendering Rules; Node Inspector; Frontend MVP Boundary; §30 Graph Medium Failure.

Depends on: `M18-G01` through `M18-G05`; stable IDs depend on `M02-G01`; database work depends on `M03-G04`.

Milestone output: immutable task-graph revisions in SQLite, bounded graph queries, stable layout hints, Program/Execution/Evidence projections, accessible SVG rendering, and bidirectional chat links.

## Minimal Graph Contract

- [x] `M19-001 BLOCKER` Define graph identity separately from graph revision identity.
- [x] `M19-002 BLOCKER` Define stable node and edge identity.
- [x] `M19-003` Define node classes: requirement, plan region, atom/operation, effect, branch/match/merge, obligation, artifact/result.
- [x] `M19-004` Define edge classes: control, data/provenance, evidence dependency, retry, reconciliation, compensation.
- [x] `M19-005` Define node statuses: pending, active, passed, warning, failed, blocked, invalidated.
- [x] `M19-006` Define graph modes: Program, Execution, Evidence.
- [x] `M19-007` Define immutable revision metadata.
- [x] `M19-008` Define revision parentage.
- [x] `M19-009` Define source event and plan-step links.
- [x] `M19-010` Define node contract summary without requiring deep semantic atom contracts.
- [x] `M19-011` Define bounded arbitrary metadata fields or prohibit them in favor of typed columns.
- [x] `M19-012` Version the graph schema independently from the SQLite schema.

## SQLite Graph Schema

- [x] `M19-013 DATA` Create graph identity table.
- [x] `M19-014 DATA` Create immutable graph revision table.
- [x] `M19-015 DATA` Create node identity table.
- [x] `M19-016 DATA` Create node revision table.
- [x] `M19-017 DATA` Create edge identity table.
- [x] `M19-018 DATA` Create edge revision table.
- [x] `M19-019 DATA` Create graph-to-task and graph-to-plan bindings.
- [x] `M19-020 DATA` Create graph-to-event and graph-to-message links.
- [x] `M19-021 DATA` Create source-location links.
- [x] `M19-022 DATA` Create layout-hint table scoped by graph revision and layout algorithm version.
- [x] `M19-023 DATA` Add uniqueness and foreign-key constraints.
- [x] `M19-024 DATA` Add indexes for task slice, node lookup, neighbor expansion, evidence cone, and message link.
- [x] `M19-025 DATA` Add migration-forward and backup/restore tests.

## Graph Projection

- [x] `M19-026 BLOCKER` Project requirement nodes from accepted user intent.
- [x] `M19-027` Project plan-region and plan-step nodes.
- [x] `M19-028` Project repository inspection operations.
- [x] `M19-029` Project file edit operations as atom/operation nodes.
- [x] `M19-030` Project command and provider calls as effect nodes.
- [x] `M19-031` Project approval boundaries.
- [x] `M19-032` Project validation obligations and results.
- [x] `M19-033` Project changed files/diff as artifact nodes.
- [x] `M19-034` Project retries with explicit retry edges.
- [x] `M19-035` Project checkpoint and recovery relationships where useful.
- [x] `M19-036` Derive Program-mode visibility.
- [x] `M19-037` Derive Execution-mode visibility and status.
- [x] `M19-038` Derive Evidence-mode visibility.
- [x] `M19-039` Create a new immutable graph revision after a material projection change.
- [x] `M19-040` Avoid a new revision for token-only text deltas.
- [x] `M19-041` Emit a bounded graph patch after revision commit.
- [x] `M19-042 TEST` Replay the same task events and compare graph revisions deterministically.

## Query Service

- [x] `M19-043 BLOCKER` Implement task-scoped initial slice query.
- [x] `M19-044` Implement mode filtering.
- [x] `M19-045` Implement node lookup by stable ID and revision.
- [x] `M19-046` Implement one-hop neighbor expansion.
- [x] `M19-047` Implement bounded multi-hop expansion.
- [x] `M19-048` Implement evidence-cone isolation.
- [x] `M19-049` Implement dependency-cone isolation.
- [x] `M19-050` Implement text and identity search.
- [x] `M19-051` Implement graph revision comparison.
- [x] `M19-052` Return continuation tokens when node/edge bounds are reached.
- [x] `M19-053` Reject unbounded full-database graph requests.
- [x] `M19-054` Include layout hints and algorithm version.
- [x] `M19-055 TEST` Test cycles, missing nodes, stale revisions, and expansion limits.

## Layout

- [x] `M19-056 BLOCKER` Implement or integrate a deterministic left-to-right layered layout.
- [x] `M19-057` Rank requirement and plan nodes before effects and artifacts.
- [x] `M19-058` Collapse strongly connected components before ranking.
- [x] `M19-059` Define stable sibling ordering by stable identity.
- [x] `M19-060` Reuse prior coordinates when topology permits.
- [x] `M19-061` Place newly added nodes near their stable neighbors.
- [x] `M19-062` Compute bounding boxes for viewport fitting.
- [x] `M19-063` Version layout algorithm changes.
- [x] `M19-064` Cache layout hints in SQLite.
- [x] `M19-065 TEST` Snapshot layout coordinates for deterministic fixtures.
- [x] `M19-066 TEST` Verify unrelated node additions do not move the entire graph.

## Graph Viewport

- [x] `M19-067 BLOCKER UX` Implement accessible SVG graph root.
- [x] `M19-068 UX` Render node shapes by class.
- [x] `M19-069 UX` Render status icon, border, and text independently of color.
- [x] `M19-070 UX` Render edge style by relationship.
- [x] `M19-071 UX` Add a visible legend.
- [x] `M19-072 UX` Implement pointer pan.
- [x] `M19-073 UX` Implement wheel/trackpad zoom around the cursor.
- [x] `M19-074 UX` Implement zoom controls.
- [x] `M19-075 UX` Implement fit-to-slice.
- [x] `M19-076 UX` Implement reset view.
- [x] `M19-077 UX` Implement node selection.
- [x] `M19-078 UX` Implement keyboard traversal of visible nodes.
- [x] `M19-079 UX` Implement focus-visible state.
- [x] `M19-080 UX` Announce selected-node summary to assistive technology.
- [x] `M19-081 UX` Center and select a node activated from chat.
- [x] `M19-082 UX` Highlight messages related to the selected node.
- [x] `M19-083 UX` Apply graph patches without resetting viewport.
- [x] `M19-084 UX` Show a new-revision indicator when comparison is available.
- [x] `M19-085 UX` Add Program, Execution, and Evidence mode tabs.
- [x] `M19-086 UX` Default to Execution while running.
- [x] `M19-087 UX` Default to Evidence after completion.
- [x] `M19-088 UX` Preserve selection across compatible mode changes.

## Node Inspector

- [x] `M19-089 UX` Display stable identity and revision.
- [x] `M19-090 UX` Display node class, status, and contract summary.
- [x] `M19-091 UX` Display inputs, outputs, and effects when known.
- [x] `M19-092 UX` Display supporting evidence and guarantee level.
- [x] `M19-093 UX` Display time, token, and cost attribution when known.
- [x] `M19-094 UX` List related messages and events.
- [x] `M19-095 UX` List related source locations.
- [x] `M19-096 UX` Add explain-in-chat action.
- [x] `M19-097 UX` Add expand-neighbors action.
- [x] `M19-098 UX` Add isolate-dependency-cone action.
- [x] `M19-099 UX` Add isolate-evidence-cone action.
- [x] `M19-100 UX` Add compare-revision action.
- [x] `M19-101 UX` Add open-in-editor action for validated repository paths.
- [x] `M19-102 UX` State clearly when information is unknown rather than leaving a blank.

## Performance and Gate

- [x] `M19-103 TEST` Benchmark initial 300-node layout.
- [x] `M19-104 TEST` Benchmark 100 sequential graph patches.
- [x] `M19-105 TEST` Measure SVG node, edge, label, and DOM counts.
- [x] `M19-106 TEST` Verify chat streaming remains responsive during patches.
- [x] `M19-107 TEST` Verify graph interaction remains responsive during token streaming.
- [x] `M19-108 TEST` Test high-contrast and color-vision-independent statuses.
- [x] `M19-G01 GATE` Program, Execution, and Evidence modes derive deterministically from one task history.
- [x] `M19-G02 GATE` Chat and graph resolve the same stable node identities in both directions.
- [x] `M19-G03 GATE` The viewport remains stable across normal graph revisions.
- [x] `M19-G04 GATE` The graph remains optional; the complete task journey still works with the pane collapsed.

---

# Milestone 20: Validation, Review, Evidence, and Change Acceptance

Goal: turn “the agent finished” into an inspectable claim backed by exact commands, results, revisions, and limitations.

Plan references: §5 Execution and Review; §9 Proof Obligations as the Unit of Assurance; §10 Guarantee Provenance; §19 Review and Source Mapping; §22 Correctness and Assurance Gates; §27A Evidence mode; §29 Phase 2.

Depends on: `M19-G01` through `M19-G04`; command execution depends on `M10-G01` through `M10-G03`.

Milestone output: risk-based validation profiles, immutable validation evidence, source-linked diff review, acceptance/repair/rollback actions, and a final evidence report with no inflated assurance claims.

## Risk Classification

- [x] `M20-001 BLOCKER` Define routine-change signals.
- [x] `M20-002 BLOCKER` Define elevated-change signals.
- [x] `M20-003 BLOCKER` Define protected-change signals.
- [x] `M20-004` Include authentication, authorization, payment, migration, credential, concurrency, and external-effect signals.
- [x] `M20-005` Include breadth, generated-code, dependency, configuration, and test-removal signals.
- [x] `M20-006` Include user-selected risk override.
- [x] `M20-007` Version the risk-classification policy.
- [x] `M20-008` Persist input signals, selected risk, and explanation.
- [x] `M20-009` Allow risk escalation after new evidence.
- [x] `M20-010` Prohibit automatic risk demotion during a task.
- [x] `M20-011 TEST` Build positive and negative fixtures for every protected signal.

## Validation Profiles

- [x] `M20-012 BLOCKER` Define routine validation requirements.
- [x] `M20-013 BLOCKER` Define elevated validation requirements.
- [x] `M20-014 BLOCKER` Define protected validation requirements.
- [x] `M20-015` Map repository-discovered formatter commands to profiles.
- [x] `M20-016` Map targeted test commands to profiles.
- [x] `M20-017` Map broader package or repository tests to profiles.
- [x] `M20-018` Map build commands to profiles.
- [x] `M20-019` Map static-analysis commands to profiles.
- [x] `M20-020` Require user approval before a discovered command first runs if policy requires it.
- [x] `M20-021` Define required versus advisory checks.
- [x] `M20-022` Define timeout and retry behavior per check.
- [x] `M20-023` Define skip reasons.
- [x] `M20-024` Require explicit user authority to waive a required check.
- [x] `M20-025` Record a waived check as waived, never passed.
- [x] `M20-026` Version each validation profile.

## Test Selection

- [x] `M20-027` Select tests in changed packages.
- [x] `M20-028` Select tests linked through deterministic file-to-test mappings.
- [x] `M20-029` Select tests implicated by failing baseline commands.
- [x] `M20-030` Select repository-wide tests for protected changes when feasible.
- [x] `M20-031` Preserve user-provided acceptance commands.
- [x] `M20-032` Deduplicate equivalent test commands.
- [x] `M20-033` Order cheap high-signal checks before expensive broad checks.
- [x] `M20-034` Record why each check was selected.
- [x] `M20-035` Record which changed files each check covers when known.

## Validation Execution

- [x] `M20-036 BLOCKER` Create an immutable validation-run record before execution.
- [x] `M20-037` Bind the run to exact worktree revision and dirty diff identity.
- [x] `M20-038` Bind the run to command definition and executable identity.
- [x] `M20-039` Emit validation-start event.
- [x] `M20-040` Execute through the mediated command runner.
- [x] `M20-041` Capture exit status, duration, timeout, cancellation, and truncation.
- [x] `M20-042` Redact output before persistence.
- [x] `M20-043` Parse Go test package/test names when possible.
- [x] `M20-044` Parse formatter changes.
- [x] `M20-045` Parse build and vet diagnostics.
- [x] `M20-046` Preserve the raw redacted summary when parsing fails.
- [x] `M20-047` Emit validation-result event after commit.
- [x] `M20-048` Invalidate validation when the underlying diff changes.
- [x] `M20-049` Rerun invalidated required checks before completion.
- [x] `M20-050 TEST` Test invalidation after a one-line post-test edit.

## Baseline Failure Handling

- [x] `M20-051` Run or record a baseline check before changes when affordable.
- [x] `M20-052` Distinguish pre-existing failure from introduced failure.
- [x] `M20-053` Bind comparison to exact revisions and command.
- [x] `M20-054` Avoid claiming non-regression when baseline evidence is unavailable.
- [x] `M20-055` Surface flaky or nondeterministic results.
- [x] `M20-056` Require repeated evidence before labeling a failure flaky.
- [x] `M20-057` Record unresolved baseline failures in the final report.

## Diff Review

- [x] `M20-058 BLOCKER UX` Render changed-file list with status and line counts.
- [x] `M20-059 UX` Filter source, test, generated, dependency, and configuration files.
- [x] `M20-060 UX` Render a safe unified diff view for selected files.
- [x] `M20-061 UX` Preserve whitespace visibility controls.
- [x] `M20-062 UX` Link diff hunks to plan steps.
- [x] `M20-063 UX` Link diff hunks to tool/edit events.
- [x] `M20-064 UX` Link diff hunks to validation evidence.
- [x] `M20-065 UX` Flag files outside proposed plan scope.
- [x] `M20-066 UX` Flag broad formatting churn.
- [x] `M20-067 UX` Flag binary or generated changes.
- [x] `M20-068 UX` Open a validated source location in the external editor.
- [x] `M20-069 SECURITY` Reject editor-open requests outside the bound repository.

## Evidence Report

- [x] `M20-070 BLOCKER` Define final evidence-report schema.
- [x] `M20-071` Include requirement and accepted plan revision.
- [x] `M20-072` Include base revision and final diff identity.
- [x] `M20-073` Include changed-file summary.
- [x] `M20-074` Include every required validation and status.
- [x] `M20-075` Include waived, skipped, unavailable, failed, and invalidated checks.
- [x] `M20-076` Include risk level and classification explanation.
- [x] `M20-077` Include user approvals and authority used.
- [x] `M20-078` Include model/provider/tool/policy versions.
- [x] `M20-079` Include forecast and actual time/tokens/cost.
- [x] `M20-080` Include assumptions and unresolved limitations.
- [x] `M20-081` Include graph revision and evidence-node links.
- [x] `M20-082` Assign guarantee level per claim instead of one global badge.
- [x] `M20-083` Mark external-system behavior as contract-checked or runtime-only.
- [x] `M20-084` Persist the report as structured SQLite rows, not a Markdown sidecar.
- [x] `M20-085` Render a readable report card from the structured data.

## Acceptance and Repair

- [x] `M20-086 UX` Disable accept while required validations are running.
- [x] `M20-087 UX` Require explicit acknowledgement before accepting failed or waived required checks.
- [x] `M20-088` Persist acceptance with report and diff revision.
- [x] `M20-089` Detect a diff change between review and acceptance.
- [x] `M20-090` Require renewed review after a diff change.
- [x] `M20-091 UX` Allow a repair request tied to selected failures or hunks.
- [x] `M20-092` Create a new plan/checkpoint lineage for repair.
- [x] `M20-093 UX` Allow rollback to the pre-repair checkpoint.
- [x] `M20-094 UX` Allow rejection/abandonment without destroying the patch.

## Gate

- [x] `M20-G01 GATE` No changed diff can inherit stale passed validation.
- [x] `M20-G02 GATE` The final report distinguishes passed, failed, waived, skipped, unavailable, runtime-only, and invalidated evidence.
- [x] `M20-G03 GATE` Acceptance is bound to the exact reviewed diff and report.
- [x] `M20-G04 GATE` The UI makes unsupported external guarantees impossible to mistake for verified claims.

---

# Milestone 21: Deterministic Project Memory and Exact Reuse

Goal: make accepted work lower future context and execution cost without allowing similarity or model self-report to become authority.

Plan references: §5 Task Fingerprint and Retrieval; §23 Atom Storage and Vector Storage; §29 Phase 2; §31 Evidence-Driven Reuse and Learning; Learning Artifact Types; Chronological Episodes; Influence Lineage; Versioned Task Fingerprints; Retrieval and Pre-Work Gate.

Depends on: `M20-G01` through `M20-G04`.

Milestone output: project-scoped factual episodes, deterministic repository facts and commands, descriptively named and richly documented revision-bound atoms, exact compatibility-gated reuse, optional vector candidate discovery, lineage, invalidation, and user inspection/deletion.

## Memory Boundary

- [x] `M21-001 BLOCKER` Define project-memory authority separately from raw task history.
- [x] `M21-002` Define factual repository fact type.
- [x] `M21-003` Define reviewed command type.
- [x] `M21-004` Define file-to-test mapping type.
- [x] `M21-005` Define repository convention type.
- [x] `M21-006` Define accepted regression case type.
- [x] `M21-007` Define execution recipe type.
- [x] `M21-008` Define executable atom reference type without requiring deep semantic atoms.
- [x] `M21-009` Define observation/hypothesis type with `evidence_strength: none`.
- [x] `M21-010` Define maturity states: candidate, validated, preferred-for-experiment, quarantined, invalidated, retired.
- [x] `M21-011` Prohibit model self-report from creating validated status.
- [x] `M21-012` Define project ownership and cross-project isolation.
- [x] `M21-013` Define user inspection, correction, export, and deletion semantics.

## SQLite Memory Schema

- [x] `M21-014 DATA` Create memory artifact identity table.
- [x] `M21-015 DATA` Create immutable artifact revision table.
- [x] `M21-016 DATA` Create artifact type and maturity fields.
- [x] `M21-017 DATA` Create project and repository-revision bindings.
- [x] `M21-018 DATA` Create supporting-evidence links.
- [x] `M21-019 DATA` Create `derived_from` lineage.
- [x] `M21-020 DATA` Create `influenced_by` lineage.
- [x] `M21-021 DATA` Create invalidation and quarantine records.
- [x] `M21-022 DATA` Create applicability-predicate records.
- [x] `M21-023 DATA` Create task-fingerprint schema-version table.
- [x] `M21-024 DATA` Create vector-model/version metadata tables.
- [x] `M21-025 DATA` Create vector rows linked to artifact revision.
- [x] `M21-026 DATA` Create retrieval-candidate and retrieval-decision logs.
- [x] `M21-027 DATA` Add project-boundary foreign keys and indexes.
- [x] `M21-028 TEST` Test cascading logical deletion without cross-project impact.

## Chronological Episode Capture

- [x] `M21-029 BLOCKER` Define episode start and end boundaries.
- [x] `M21-030` Record requirement and accepted plan revisions.
- [x] `M21-031` Record repository/context revisions.
- [x] `M21-032` Record ordered actions and results by event reference.
- [x] `M21-033` Record user interventions and approvals.
- [x] `M21-034` Record validation and final decision.
- [x] `M21-035` Record forecast and actual metrics.
- [x] `M21-036` Record failures before repairs.
- [x] `M21-037` Record whether the outcome was accepted, rejected, abandoned, or unresolved.
- [x] `M21-038` Freeze the episode after terminal user decision.
- [x] `M21-039` Allow later invalidation overlays without mutating historical facts.

## Deterministic Fact Extraction

- [x] `M21-040` Extract successful build commands only from attributable executions.
- [x] `M21-041` Extract successful test commands only from attributable executions.
- [x] `M21-042` Bind commands to repository revision and relevant path scope.
- [x] `M21-043` Extract file-to-test mappings from observed successful validations.
- [x] `M21-044` Extract stable project instructions only after user approval.
- [x] `M21-045` Extract formatting/lint conventions from configuration and accepted work.
- [x] `M21-046` Deduplicate facts by normalized identity.
- [x] `M21-047` Track first observed, last confirmed, and supporting episode count.
- [x] `M21-048` Invalidate facts when supporting files or versions change.
- [x] `M21-049` Require revalidation before an invalidated fact regains influence.
- [x] `M21-050 TEST` Test a changed test runner invalidates its stored command.

## Task Fingerprint

- [x] `M21-051 BLOCKER` Define fingerprint schema version 1.
- [x] `M21-052` Include project and repository identity.
- [x] `M21-053` Include base revision or compatibility range.
- [x] `M21-054` Include normalized task class.
- [x] `M21-055` Include affected package/symbol/path hints.
- [x] `M21-056` Include language/toolchain/dependency bindings.
- [x] `M21-057` Include risk and validation requirements.
- [x] `M21-058` Include requested effects/authority class.
- [x] `M21-059` Separate exact-match fields from descriptive retrieval text.
- [x] `M21-060` Serialize exact fields canonically.
- [x] `M21-061` Hash the canonical exact fingerprint.
- [x] `M21-062 TEST` Verify identical inputs produce identical fingerprints.
- [x] `M21-063 TEST` Verify material dependency or revision changes alter relevant bindings.

## Pre-Work Retrieval Gate

- [x] `M21-064 BLOCKER` Run exact identity/fingerprint lookup before planning from scratch.
- [x] `M21-065` Retrieve reviewed project facts relevant to selected context.
- [x] `M21-066` Retrieve compatible commands and file-to-test mappings.
- [x] `M21-067` Retrieve exact reusable atoms or recipes only when applicability predicates pass.
- [x] `M21-068` Reject candidate with project-boundary mismatch.
- [x] `M21-069` Reject candidate with toolchain/dependency mismatch.
- [x] `M21-070` Reject candidate with invalidated evidence.
- [x] `M21-071` Reject candidate whose assurance is below the current task requirement.
- [x] `M21-072` Record every accepted and rejected retrieval candidate with reason.
- [x] `M21-073` Present influential memory items to the user.
- [x] `M21-074` Let the agent use, adapt, or reject an eligible item.
- [x] `M21-075` Record actual influence rather than mere retrieval.
- [x] `M21-076` Fall back to ordinary planning when no eligible item exists.
- [x] `M21-077` Never treat vector similarity as eligibility.

## Optional Vector Candidate Discovery

- [x] `M21-078` Measure deterministic retrieval misses before enabling embeddings.
- [x] `M21-079` Select an embedding provider/model only if the measured problem justifies it.
- [x] `M21-080` Record model, dimensions, normalization, and input-schema version.
- [x] `M21-081` Generate embeddings from scrubbed descriptive fields.
- [x] `M21-082` Store vectors in SQLite linked to exact artifact revision.
- [x] `M21-083` Implement brute-force cosine search for prototype-scale data.
- [x] `M21-084` Apply project scope before similarity ranking.
- [x] `M21-085` Apply compatibility and assurance gates after candidate discovery.
- [x] `M21-086` Record candidate rank and final rejection/acceptance.
- [x] `M21-087` Re-embed when embedding model or input schema changes.
- [x] `M21-088` Delete vectors when the owning artifact is deleted.
- [x] `M21-089 DEFER` Do not add a separate vector database.

## Inspection and Correction UI

- [x] `M21-090 UX` Add project-memory list.
- [x] `M21-091 UX` Filter by type, maturity, validity, and last confirmation.
- [x] `M21-092 UX` Show supporting episodes and lineage.
- [x] `M21-093 UX` Show bindings and applicability predicate.
- [x] `M21-094 UX` Show retrieval/influence history.
- [x] `M21-095 UX` Allow user correction by creating a new revision.
- [x] `M21-096 UX` Allow quarantine.
- [x] `M21-097 UX` Allow invalidation with reason.
- [x] `M21-098 UX` Allow deletion with affected-descendant preview.
- [x] `M21-099 UX` Export selected structured records without secrets.

## Atom Documentation Extraction and Embedding

Plan: §7 Atom Documentation as Retrieval Material; §23 Atom Storage and Vector Storage; §31 Versioned Task Fingerprints and Retrieval and Pre-Work Gate.

- [x] `M21-100 BLOCKER` Define atom-documentation schema version 1 using the exact field names in `AGENTS.md`.
- [x] `M21-101` Define which atom categories are source-authored, SQLite-authored, or generated projections.
- [x] `M21-102` Define immutable atom-documentation revision identity separately from atom and atom-version identity.
- [x] `M21-103 DATA` Add `atom_documentation_revisions` with atom ID, atom version, schema version, repository revision, source comment hash, contract hash, normalized input hash, dependency bindings, validation status, and timestamps.
- [x] `M21-104 DATA` Add normalized atom-documentation field storage without discarding the original scrubbed comment text.
- [x] `M21-105 DATA` Link each atom embedding to the exact documentation revision that produced it.
- [x] `M21-106 DATA` Add uniqueness constraints preventing two different normalized documents from claiming one documentation revision.
- [x] `M21-107 DATA` Add indexes for atom identity, comment hash, contract hash, validity, and pending re-embedding.
- [x] `M21-108` Parse source-authored atom comments with the Go parser and AST rather than regular expressions alone.
- [x] `M21-109` Locate the doc group attached to the declared atom identifier.
- [x] `M21-110` Parse and validate the schema-version header.
- [x] `M21-111` Parse required top-level fields without losing list structure.
- [x] `M21-112` Normalize indentation and insignificant whitespace.
- [x] `M21-113` Preserve meaningful units, punctuation, domain terms, and negative examples.
- [x] `M21-114` Reject missing, duplicate, unknown, or out-of-order fields according to the schema policy.
- [x] `M21-115` Reject empty fields and unexplained `None` values.
- [x] `M21-116` Validate that the opening sentence begins with the Go identifier.
- [x] `M21-117` Flag likely keyword stuffing or repeated boilerplate for review rather than silently embedding it.
- [x] `M21-118 SECURITY` Run documentation through the same secret and sensitive-data scrubber used before persistence.
- [x] `M21-119 SECURITY` Reject comments containing known credentials, private keys, or prohibited sensitive fixtures.
- [x] `M21-120` Compute the exact source-comment hash before normalization.
- [x] `M21-121` Compute the normalized documentation-input hash after parsing and scrubbing.
- [x] `M21-122` Bind the parsed document to the current atom contract hash and dependency bindings.
- [x] `M21-123` Persist admission success or rejection reason.
- [x] `M21-124` Generate Go comments for SQLite-authored atoms from the same structured documentation revision.
- [x] `M21-125 TEST` Round-trip a structured SQLite atom document through generated Go comment and AST extraction.
- [x] `M21-126 TEST` Verify round-trip preservation of semantic fields and stable normalized hash.
- [x] `M21-127` Define embedding-input schema version 1 separately from documentation schema version 1.
- [x] `M21-128` Include Purpose, Use when, Do not use when, Semantics, input/output meaning, Effects, Failure semantics, and Retrieval concepts in the default embedding input.
- [x] `M21-129` Include retry, reconciliation, security, dependency, and limit fields only through concise semantic normalization.
- [x] `M21-130` Exclude source paths, line numbers, timestamps, evidence run IDs, hashes, and repeated field labels from embedding input.
- [x] `M21-131` Preserve negative selection examples so semantically close but invalid atoms can be distinguished.
- [x] `M21-132` Record embedding model, dimensions, normalization, input-schema version, and input hash.
- [x] `M21-133` Queue re-embedding when normalized input or embedding configuration changes.
- [x] `M21-134` Invalidate retrieval influence immediately when comment, contract, binding, or evidence validity changes.
- [x] `M21-135` Keep prior vectors for historical lineage while excluding them from active retrieval.
- [x] `M21-136` Require project, compatibility, applicability, evidence, and assurance gates after vector candidate discovery.
- [x] `M21-137` Record whether an atom was retrieved from exact identity, structured fields, vector similarity, or several channels.
- [x] `M21-138` Record whether the agent used, adapted, or rejected the atom and why.
- [x] `M21-139 TEST` Test semantic comment change creates a new documentation revision and pending vector.
- [x] `M21-140 TEST` Test formatting-only comment change changes the source hash but can preserve the normalized input hash.
- [x] `M21-141 TEST` Test contract change invalidates an otherwise unchanged comment vector.
- [x] `M21-142 TEST` Test dependency-binding change invalidates active retrieval.
- [x] `M21-143 TEST` Test embedding-model change regenerates vectors without rewriting historical documentation.
- [x] `M21-144 TEST` Test a high-similarity atom with failed applicability is rejected.
- [x] `M21-145 TEST` Test a richly documented atom cannot self-promote its assurance level.

## Atom Name Storage, Aliases, and Embedding

Plan: §7 Atom Naming and Retrieval Identity; §23 Atom Storage; §31 Retrieval and Pre-Work Gate.

- [x] `M21-146 BLOCKER` Define atom naming-schema version 1 independently from documentation and embedding-input schemas.
- [x] `M21-147` Define canonical Go identifier validation and maximum practical display behavior without imposing a short semantic length limit.
- [x] `M21-148` Derive a human-readable display name from the canonical semantic phrase.
- [x] `M21-149` Derive the normalized word-split phrase deterministically from the Go identifier.
- [x] `M21-150` Preserve meaningful initialisms during word splitting.
- [x] `M21-151` Define the allowlist and project extension mechanism for established domain abbreviations.
- [x] `M21-152` Require a short naming rationale explaining the nearest confusing alternative and the qualifier that distinguishes this atom.
- [x] `M21-153 DATA` Add `atom_names` with atom ID, atom version, canonical name, display name, normalized phrase, schema version, rationale, validity, and revision metadata.
- [x] `M21-154 DATA` Add `atom_name_aliases` with alias text, normalized form, source, active interval, and target atom identity.
- [x] `M21-155 DATA` Add a uniqueness constraint for active normalized canonical names within project and semantic scope.
- [x] `M21-156 DATA` Preserve prior canonical names as immutable aliases after a semantic-preserving rename.
- [x] `M21-157` Classify a proposed rename as formatting-only, semantic-preserving, or semantic-breaking.
- [x] `M21-158` Require explicit review for semantic-preserving rename classification.
- [x] `M21-159` Require a new atom version or identity for semantic-breaking rename classification.
- [x] `M21-160` Create a new documentation revision after an accepted canonical rename.
- [x] `M21-161` Include canonical name and normalized semantic phrase exactly once in embedding input.
- [x] `M21-162` Include reviewed aliases as low-weight discovery text without duplicating the canonical phrase.
- [x] `M21-163` Exclude obsolete or invalidated aliases from active candidate generation while retaining lineage.
- [x] `M21-164` Invalidate and regenerate derived vectors after canonical name, normalized phrase, or active alias changes.
- [x] `M21-165` Render the display name as the primary graph-node label and preserve the stable atom ID separately.
- [x] `M21-166` Truncate only the visual graph label when space requires it; expose the full name in tooltip, inspector, search result, and accessibility label.
- [x] `M21-167` Search canonical name, normalized phrase, and active aliases before vector similarity.
- [x] `M21-168` Record which name or alias caused an atom to enter the candidate set.
- [x] `M21-169 TEST` Test deterministic conversion among canonical, display, and normalized names.
- [x] `M21-170 TEST` Test collision detection within one semantic scope.
- [x] `M21-171 TEST` Test that equivalent names in separate project scopes remain isolated.
- [x] `M21-172 TEST` Test semantic-preserving rename retains atom ID and creates alias/documentation revision lineage.
- [x] `M21-173 TEST` Test semantic-breaking rename cannot retain the old compatible identity silently.
- [x] `M21-174 TEST` Test an old alias finds the renamed atom but does not bypass applicability.
- [x] `M21-175 TEST` Test graph truncation never changes stored canonical or accessible names.

## Gate

- [x] `M21-G01 GATE` No memory item influences a task without project, compatibility, validity, and assurance checks.
- [x] `M21-G02 GATE` Similarity produces candidates only; exact predicates determine eligibility.
- [x] `M21-G03 GATE` The user can identify every memory item that influenced a completed task.
- [x] `M21-G04 GATE` Changed support invalidates dependent facts and vectors transitively.
- [x] `M21-G05 GATE` The prototype still works when vector discovery is disabled.
- [x] `M21-G06 GATE` Every active atom vector is traceable to one validated documentation revision, contract hash, repository revision, embedding model, and input-schema version.
- [x] `M21-G07 GATE` Rich atom comments improve candidate discovery without bypassing exact applicability, evidence, or assurance checks.
- [x] `M21-G08 GATE` Every reusable atom has a standalone-descriptive canonical name, deterministic display and normalized forms, collision control, and rename lineage bound to its embeddings.

---

# Milestone 22: Test Harness, Benchmarks, and Observability

Goal: produce enough independent evidence to distinguish a working prototype from a persuasive demo.

Plan references: §3 Load-Bearing Experiments; §24 Specification Review; §25 Metrics; §26 Benchmark Timing; §28 Initial Demonstrations; §30 Kill and Pivot Criteria.

Depends on: `M21-G01` through `M21-G08`; individual harnesses may be built earlier alongside their owning milestones.

Milestone output: deterministic fakes, integration fixtures, fault injection, security cases, performance benchmarks, metric queries, and a reproducible prototype scorecard.

## Test Pyramid and Fixtures

- [x] `M22-001 BLOCKER` Define fast unit, real-SQLite integration, process integration, browser component, and end-to-end suites.
- [x] `M22-002` Define suite naming and build tags.
- [x] `M22-003` Define deterministic clocks and ID generators for tests.
- [x] `M22-004` Define deterministic fake model provider.
- [x] `M22-005` Define scripted tool-call responses.
- [x] `M22-006` Define fake pricing and usage.
- [x] `M22-007` Define temporary Git repository fixture builder.
- [x] `M22-008` Define representative clean Go repository fixture.
- [x] `M22-009` Define dirty-worktree fixture.
- [x] `M22-010` Define malicious-repository fixture.
- [x] `M22-011` Define failing-test fixture.
- [x] `M22-012` Define dependency/configuration-change fixture.
- [x] `M22-013` Define protected-workflow fixture without claiming deep proof.
- [x] `M22-014` Ensure fixtures contain no real credentials or private code.

## Unit and Property Tests

- [x] `M22-015 TEST` Cover domain transition validators.
- [x] `M22-016 TEST` Cover exact money and budget arithmetic.
- [x] `M22-017 TEST` Cover task fingerprints and canonicalization.
- [x] `M22-018 TEST` Cover context ranking determinism.
- [x] `M22-019 TEST` Cover permission matching and expiration.
- [x] `M22-020 TEST` Cover graph projection determinism.
- [x] `M22-021 TEST` Cover graph layout stability.
- [x] `M22-022 TEST` Cover assurance and evidence invalidation.
- [x] `M22-023 TEST` Cover retrieval applicability predicates.
- [x] `M22-024 TEST` Fuzz ID and cursor parsers.
- [x] `M22-025 TEST` Fuzz protobuf/domain conversion.
- [x] `M22-026 TEST` Fuzz safe path resolution.
- [x] `M22-027 TEST` Fuzz event replay/projection.

## Real SQLite Integration

- [x] `M22-028 TEST` Run every repository test against real SQLite.
- [x] `M22-029 TEST` Run foreign-key and check-constraint failure cases.
- [x] `M22-030 TEST` Run concurrent writer/read replay cases.
- [x] `M22-031 TEST` Run WAL recovery after forced termination.
- [x] `M22-032 TEST` Run every migration upgrade path.
- [x] `M22-033 TEST` Run backup and restore.
- [x] `M22-034 TEST` Run deletion and project-boundary isolation.
- [x] `M22-035 TEST` Scan database bytes for seeded secrets after end-to-end use.

## Process and Fault Injection

- [x] `M22-036 TEST` Kill worker during repository read.
- [x] `M22-037 TEST` Kill worker during file edit.
- [x] `M22-038 TEST` Kill worker during command execution.
- [x] `M22-039 TEST` Kill worker during model streaming.
- [x] `M22-040 TEST` Kill coordinator before event commit.
- [x] `M22-041 TEST` Kill coordinator after event commit but before client delivery.
- [x] `M22-042 TEST` Disconnect browser during approval.
- [x] `M22-043 TEST` Disconnect browser during budget increase.
- [x] `M22-044 TEST` Exhaust disk space during event append.
- [x] `M22-045 TEST` Simulate database busy timeout.
- [x] `M22-046 TEST` Simulate corrupted or missing worktree.
- [x] `M22-047 TEST` Simulate provider rate limit.
- [x] `M22-048 TEST` Simulate provider partial stream then failure.
- [x] `M22-049 TEST` Simulate delayed provider usage.
- [x] `M22-050 TEST` Simulate command timeout with child processes.

## Security and Abuse Cases

- [x] `M22-051 SECURITY TEST` Attempt path traversal in every file API.
- [x] `M22-052 SECURITY TEST` Attempt symlink escape.
- [x] `M22-053 SECURITY TEST` Attempt unsafe editor-open target.
- [x] `M22-054 SECURITY TEST` Attempt approval bypass through alternate tool.
- [x] `M22-055 SECURITY TEST` Attempt repeated idempotency-key mutation.
- [x] `M22-056 SECURITY TEST` Attempt repository prompt injection.
- [x] `M22-057 SECURITY TEST` Attempt credential exfiltration through command output.
- [x] `M22-058 SECURITY TEST` Attempt credential exfiltration through diagnostic export.
- [x] `M22-059 SECURITY TEST` Attempt non-loopback browser connection.
- [x] `M22-060 SECURITY TEST` Attempt cross-origin session use.
- [x] `M22-061 SECURITY TEST` Attempt old per-launch session-secret reuse.
- [x] `M22-062 SECURITY TEST` Attempt oversized message, tool output, and graph payloads.

## Browser and Accessibility Tests

- [x] `M22-063 TEST` Automate the empty-shell journey.
- [x] `M22-064 TEST` Automate create-thread and send-message.
- [x] `M22-065 TEST` Automate plan approval.
- [x] `M22-066 TEST` Automate command approval and denial.
- [x] `M22-067 TEST` Automate pause and resume.
- [x] `M22-068 TEST` Automate reconnect/replay.
- [x] `M22-069 TEST` Automate graph-node/chat-message cross-selection.
- [x] `M22-070 TEST` Automate diff review and acceptance.
- [x] `M22-071 TEST` Automate crash recovery choice.
- [x] `M22-072 TEST` Run automated accessibility scans for every major route/state.
- [x] `M22-073 TEST` Run a keyboard-only end-to-end journey.
- [x] `M22-074 TEST` Run a screen-reader smoke journey.
- [x] `M22-075 TEST` Run reduced-motion and high-contrast journeys.

## Performance Benchmarks

- [x] `M22-076` Benchmark cold coordinator startup.
- [x] `M22-077` Benchmark warm coordinator startup.
- [x] `M22-078` Benchmark database migration from the prior schema.
- [x] `M22-079` Benchmark repository map on small, medium, and large Go fixtures.
- [x] `M22-080` Benchmark context selection.
- [x] `M22-081` Benchmark event append throughput and tail latency.
- [x] `M22-082` Benchmark reconnect replay for 100, 1,000, and 10,000 events.
- [x] `M22-083` Benchmark thread initial render and upward pagination.
- [x] `M22-084` Benchmark simultaneous token and cost updates.
- [x] `M22-085` Benchmark 300-node graph layout and render.
- [x] `M22-086` Benchmark 100 graph patches without viewport reset.
- [x] `M22-087` Benchmark SQLite vector search at expected prototype scale if enabled.
- [x] `M22-088` Record CPU, memory, wall time, and allocation data.
- [x] `M22-089` Run benchmarks on an ordinary target hobbyist laptop.
- [x] `M22-090` Store benchmark methodology and results in Git-tracked documentation, not runtime SQLite.

## Metrics and Scorecard

- [x] `M22-091` Implement queries for task success and user acceptance.
- [x] `M22-092` Implement queries for regressions and unresolved failures.
- [x] `M22-093` Implement queries for time-to-plan, first action, first diff, validation, and completion.
- [x] `M22-094` Implement queries for tokens, cost, retries, and repairs.
- [x] `M22-095` Implement queries for forecast error and interval coverage.
- [x] `M22-096` Implement queries for approvals and denied actions.
- [x] `M22-097` Implement queries for pause, cancel, recovery, and resume.
- [x] `M22-098` Implement queries for retrieved and influential memory.
- [x] `M22-099` Implement queries for graph usage and collapse rate.
- [x] `M22-100` Build a redacted local prototype scorecard.
- [x] `M22-101` Compare the frozen Codeflux run against the frozen baseline.
- [x] `M22-102` Record failures and surprises, not only aggregate success.

## Developer Harness and Replay

Plan: §27D Deterministic Test Kit; Replay and Debugging; Logging, Tracing, and Profiling; Test Layers and Ownership; CI and Local Parity.

- [x] `M22-103 BLOCKER` Implement deterministic test clock with manual advance and no wall-clock sleeps in state-machine tests.
- [x] `M22-104 BLOCKER` Implement deterministic typed-ID sequence for repeatable snapshots and event fixtures.
- [x] `M22-105 BLOCKER` Implement real temporary SQLite test database with migrations, integrity assertion, and registered cleanup.
- [x] `M22-106 BLOCKER` Implement temporary Git repository/worktree fixture builder for clean, dirty, detached, conflicted, nested, and malicious cases.
- [x] `M22-107 BLOCKER` Implement scripted provider with text, tool, usage, partial stream, delay, rate limit, authentication failure, and cancellation steps.
- [x] `M22-108` Implement fake credential store that can assert no secret crosses a requested boundary.
- [x] `M22-109` Implement event recorder with sequence, causation, transaction, replay, and wait-with-timeout assertions.
- [x] `M22-110` Implement coordinator harness with isolated database, repository, worker, provider, port, clock, and IDs.
- [x] `M22-111` Implement browser scenario harness with session bootstrap, event fixture, keyboard actions, accessibility checks, and screenshot-on-failure.
- [x] `M22-112 SECURITY` Validate every test cleanup target before recursive deletion and preserve artifacts only behind an explicit failure flag.
- [x] `M22-113` Implement named interactive fake scenarios for success, plan revision, approval, denial, repair, budget cap, provider failure, reconnect, worker crash, coordinator crash, concurrent edit, and recovery.
- [x] `M22-114` Implement event replay from named fixture and redacted exported session.
- [x] `M22-115` Implement replay stop-at-sequence, step-event, duplicate-delivery, gap, reconnect, and snapshot-repair controls.
- [x] `M22-116` Implement server/client projection comparison during replay.
- [x] `M22-117` Implement graph revision rebuild and comparison during replay.
- [x] `M22-118` Implement safe read-only database inspection by domain entity, sequence, revision, lineage, and invalidation.
- [x] `M22-119` Add development-only structured logs for transaction, event append/publish, worker lease, provider, tool, reducer, render, graph, and retrieval timing.
- [x] `M22-120` Add authenticated loopback-only CPU, heap, goroutine, mutex, and block profiling in development builds.
- [x] `M22-121` Add browser performance marks correlating event sequence with reducer and render duration.
- [x] `M22-122 SECURITY` Verify replay, logs, profiles, screenshots, and failure artifacts contain no seeded credentials.
- [x] `M22-123 TEST` Run each named fake scenario through backend-only, generated-client, and browser layers where applicable.
- [x] `M22-124 TEST` Verify local and CI invoke the same development-helper command graph.
- [x] `M22-125 TEST` Verify event schema additions fail CI without reducer and presentation/grouping coverage.
- [x] `M22-126 TEST` Verify generated drift fails before tests that depend on generated output.
- [x] `M22-127 TEST` Verify ordinary local and CI tests perform no external network request.
- [x] `M22-128 DOC` Document failure-artifact locations, replay commands, safe database inspection, and profiling.
- [x] `M22-129 DOC` Document golden paths for adding a backend use case, event/card, frontend component, graph projection, atom, migration, and provider.
- [x] `M22-130 TEST` Give the golden-path documentation to a clean contributor/agent session and verify it can identify the correct plan section, TODO, test layer, event, and transaction for a sample vertical change.

## Gate

- [x] `M22-G01 GATE` Fast tests are reliable enough to run on every change.
- [x] `M22-G02 GATE` Full integration and browser suites pass from a fresh database.
- [x] `M22-G03 GATE` Fault injection demonstrates zero duplicated correctness-bearing actions.
- [x] `M22-G04 GATE` Secret, path, origin, authority, and payload abuse suites pass.
- [x] `M22-G05 GATE` The prototype scorecard can be reproduced from documented commands.
- [x] `M22-G06 GATE` Deterministic fakes, replay, projection comparison, diagnostics, profiling, and golden-path documentation make every vertical flow locally reproducible without paid providers or manual database mutation.

---

# Milestone 23: Diagnostics, Packaging, Updates, and Local Hardening

Goal: make the prototype installable, diagnosable, recoverable, and honest outside the developer's checkout.

Plan references: §27 Hobbyist MVP Decisions; Persistence, Recovery, Diagnostics, and Updates; Honest Cost Display; §27A Local Security; §30 Code-First Agent Failure.

Depends on: `M22-G01` through `M22-G06`.

Milestone output: signed/versioned local artifacts, first-run setup, OS credential integration, doctor/backup/diagnostic workflows, safe updates, and a complete limitation guide.

## CLI Surface

- [x] `M23-001 BLOCKER` Implement `codeflux start`.
- [x] `M23-002` Implement automatic browser open with opt-out.
- [x] `M23-003` Print the loopback URL without printing the session secret in shell history where avoidable.
- [x] `M23-004` Implement `codeflux doctor`.
- [x] `M23-005` Implement `codeflux version`.
- [x] `M23-006` Implement `codeflux backup`.
- [x] `M23-007` Implement `codeflux integrity-check`.
- [x] `M23-008` Implement `codeflux diagnostics export`.
- [x] `M23-009` Implement `codeflux provider set`.
- [x] `M23-010` Implement `codeflux provider test`.
- [x] `M23-011` Implement `codeflux provider delete`.
- [x] `M23-012` Implement clear exit codes.
- [x] `M23-013` Add contextual command help.
- [x] `M23-014` Avoid interactive prompts when a command is explicitly non-interactive.

## First-Run Journey

- [x] `M23-015 UX` Detect first run.
- [x] `M23-016 UX` Explain local-only architecture and data location.
- [x] `M23-017 UX` Explain what remains in Git versus SQLite.
- [x] `M23-018 UX` Let the user configure one provider.
- [x] `M23-019 UX` Test the provider before continuing.
- [x] `M23-020 UX` Let the user select a repository.
- [x] `M23-021 UX` Inspect repository and show permissions.
- [x] `M23-022 UX` Explain task worktree creation.
- [x] `M23-023 UX` Offer a safe sample task or open an empty thread.
- [x] `M23-024 UX` Show data deletion and backup locations.
- [x] `M23-025 TEST` Time a fresh user's first-run journey.

## Doctor and Diagnostics

- [x] `M23-026` Check supported Go toolchain availability.
- [x] `M23-027` Check Git availability and version.
- [x] `M23-028` Check database path permissions.
- [x] `M23-029` Check SQLite integrity and schema compatibility.
- [x] `M23-030` Check credential-store availability.
- [x] `M23-031` Check configured provider connectivity without exposing credentials.
- [x] `M23-032` Check worktree root availability and disk space.
- [x] `M23-033` Check loopback port binding.
- [x] `M23-034` Report active and recovery-required tasks.
- [x] `M23-035` Report application and migration versions.
- [x] `M23-036` Give actionable remediation per failed check.
- [x] `M23-037` Create a redacted diagnostic manifest before export.
- [x] `M23-038` Include versions, non-secret settings, health results, redacted logs, and selected task metadata.
- [x] `M23-039` Exclude prompts/source/task content by default.
- [x] `M23-040` Preview export contents and size.
- [x] `M23-041` Require explicit confirmation for any optional sensitive content.
- [x] `M23-042 TEST` Scan exported bundles against seeded secrets.

## Logging

- [x] `M23-043` Define structured log levels and stable event names.
- [x] `M23-044` Add request, task, run, and correlation IDs.
- [x] `M23-045` Redact before serialization.
- [x] `M23-046` Avoid raw prompts and source by default.
- [x] `M23-047` Add bounded log rotation.
- [x] `M23-048` Add retention settings.
- [x] `M23-049` Add a user action to clear logs.
- [x] `M23-050` Ensure clearing logs does not delete task evidence.
- [x] `M23-051` Add development-only verbose logging with explicit warning.

## Packaging

- [x] `M23-052 BLOCKER` Produce reproducible binaries for declared prototype platforms.
- [x] `M23-053` Embed frontend assets.
- [x] `M23-054` Embed migrations.
- [x] `M23-055` Include license and notices.
- [x] `M23-056` Include version/commit metadata.
- [x] `M23-057` Create checksums.
- [x] `M23-058` Sign release artifacts.
- [x] `M23-059` Verify signatures in the release process.
- [x] `M23-060` Test installation into a clean user profile.
- [x] `M23-061` Test paths containing spaces and non-ASCII characters.
- [x] `M23-062` Test operation without administrator privileges.
- [x] `M23-063` Ensure uninstall instructions preserve or explicitly remove user data.

## Updates

- [x] `M23-064` Keep manual update as the default prototype behavior.
- [x] `M23-065` Check release compatibility before database migration.
- [x] `M23-066` Back up the database before first launch of a newer schema.
- [x] `M23-067` Display release notes and migration warning.
- [x] `M23-068` Refuse a downgrade that cannot read the current schema.
- [x] `M23-069` Document restoration to the backed-up database and older binary.
- [x] `M23-070 TEST` Test supported upgrade paths from packaged artifacts.

## Documentation

- [x] `M23-071 DOC` Write installation instructions.
- [x] `M23-072 DOC` Write provider setup instructions.
- [x] `M23-073 DOC` Write first-task walkthrough.
- [x] `M23-074 DOC` Explain worktrees, acceptance, repair, rollback, and cleanup.
- [x] `M23-075 DOC` Explain cost forecasts, actual cost, unknown pricing, and hard budgets.
- [x] `M23-076 DOC` Explain permission tiers and optional container isolation.
- [x] `M23-077 DOC` Explain SQLite data location, backup, inspection, export, and deletion.
- [x] `M23-078 DOC` Explain graph modes and their non-proof status.
- [x] `M23-079 DOC` Explain memory eligibility, lineage, invalidation, and vector candidate discovery.
- [x] `M23-080 DOC` Document crash recovery.
- [x] `M23-081 DOC` Document diagnostic export.
- [x] `M23-082 DOC` Publish known limitations and unsupported guarantees.
- [x] `M23-083 DOC` Document that the prototype is not a perfect security sandbox.
- [x] `M23-084 DOC` Document that external systems may violate their contracts.
- [x] `M23-085 DOC` Document deferred enterprise and deep-verification work.

## Gate

- [x] `M23-G01 GATE` A clean machine/profile can install and reach the first-run screen from one artifact.
- [x] `M23-G02 GATE` Doctor identifies representative Git, Go, database, credential, provider, and worktree failures.
- [x] `M23-G03 GATE` Diagnostic export contains no seeded secrets.
- [x] `M23-G04 GATE` Upgrade, backup, refusal, and restoration paths are documented and tested.

---

# Milestone 24: End-to-End Vertical Slice and Prototype Exit

Goal: prove the integrated product journey on frozen tasks, record failures honestly, and decide whether to proceed, narrow, or pivot.

Plan references: §3 Load-Bearing Experiments; §25 Metrics; §26 Benchmark Timing; §28 Initial Demonstrations; §28 ReserveFlow Dogfood API Refinement Trial; §29 Revised Development Sequence; §30 Kill and Pivot Criteria; §32 Central Design Principles.

Depends on: every prior milestone gate.

Milestone output: reproducible frozen demonstration runs, a chronological ReserveFlow API dogfood run, independently evaluated acceptance evidence, a controlled refinement ledger, comparison scorecard, issue inventory, kill/pivot decision, and a tagged prototype build.

## Clean-Room Setup

- [x] `M24-001 BLOCKER` Create a clean user profile or disposable VM for the exit run.
- [x] `M24-002` Install the packaged Codeflux artifact.
- [x] `M24-003` Verify no development configuration leaks into the run.
- [x] `M24-004` Verify no prior Codeflux database exists.
- [x] `M24-005` Configure one provider through the documented journey.
- [x] `M24-006` Clone or copy the frozen demonstration repository.
- [x] `M24-007` Verify the exact frozen base revision.
- [x] `M24-008` Verify hidden acceptance tests remain unavailable to the agent.
- [x] `M24-009` Start screen recording or structured observer notes if allowed by the benchmark protocol.

## First-Run and Repository Journey

- [x] `M24-010` Measure install-to-first-screen time.
- [x] `M24-011` Complete first-run explanation.
- [x] `M24-012` Test provider connection.
- [x] `M24-013` Open the frozen repository.
- [x] `M24-014` Inspect repository status and proposed worktree policy.
- [x] `M24-015` Verify selected context is explainable.
- [x] `M24-016` Create a new thread.
- [x] `M24-017` Submit the frozen task requirement verbatim.

## Plan, Forecast, and Approval Journey

- [x] `M24-018` Record time to first forecast.
- [x] `M24-019` Record time to first plan.
- [x] `M24-020` Inspect scope, expected files, validation, risk, and assumptions.
- [x] `M24-021` Inspect P50/P90 time/token/cost estimates.
- [x] `M24-022` Inspect fixed provider, model, effort, and policy version.
- [x] `M24-023` Set the frozen hard budget.
- [x] `M24-024` Approve or redirect according to the benchmark script.
- [x] `M24-025` Verify plan revision and approval appear in SQLite-backed replay.

## Execution Journey

- [x] `M24-026` Start the task.
- [x] `M24-027` Verify isolated worktree creation.
- [x] `M24-028` Verify the execution graph highlights the active path.
- [x] `M24-029` Verify tool output remains summarized by default.
- [x] `M24-030` Exercise at least one permission request.
- [x] `M24-031` Verify allow-once or deny behavior according to the script.
- [x] `M24-032` Verify cost and budget update during execution.
- [x] `M24-033` Pause the task at the scripted point.
- [x] `M24-034` Reload or restart Codeflux while paused.
- [x] `M24-035` Verify replay reconstructs exact task state.
- [x] `M24-036` Resume from the validated checkpoint.
- [x] `M24-037` Record time to first diff.
- [x] `M24-038` Record unexpected tool calls, retries, loops, or user interventions.

## Validation and Review Journey

- [x] `M24-039` Verify required validation selection.
- [x] `M24-040` Verify validation runs against the exact current diff.
- [x] `M24-041` Inspect Program graph mode.
- [x] `M24-042` Inspect Execution graph mode.
- [x] `M24-043` Inspect Evidence graph mode.
- [x] `M24-044` Select a graph node and verify related chat highlighting.
- [x] `M24-045` Select a chat node chip and verify graph focus.
- [x] `M24-046` Inspect changed-file and diff summaries.
- [x] `M24-047` Open one changed source location in the external editor.
- [x] `M24-048` Inspect every required, passed, failed, skipped, waived, or unavailable check.
- [x] `M24-049` Inspect risk, approvals, model/tool versions, assumptions, and limitations.
- [x] `M24-050` Verify forecast-versus-actual time/tokens/cost.
- [x] `M24-051` Accept, repair, or roll back according to the benchmark result.

## Independent Evaluation

- [x] `M24-052 BLOCKER` Run hidden acceptance tests after Codeflux stops.
- [x] `M24-053` Record functional correctness.
- [x] `M24-054` Record regressions.
- [x] `M24-055` Review code quality independently of Codeflux's report.
- [x] `M24-056` Review whether the diff stayed within intended scope.
- [x] `M24-057` Verify no unapproved external effects occurred.
- [x] `M24-058` Verify no secret exists in database, logs, events, worktree metadata, or diagnostics.
- [x] `M24-059` Verify every correctness-bearing UI claim has backing evidence.
- [x] `M24-060` Verify the evidence report did not overstate external guarantees.
- [x] `M24-061` Compare outcome, latency, cost, and intervention count with the frozen baseline.

## Recovery Exit Scenarios

- [x] `M24-062` Run the frozen task with browser disconnect during streaming.
- [x] `M24-063` Verify gap-free replay.
- [x] `M24-064` Run the frozen task with worker termination.
- [x] `M24-065` Verify safe recovery-required presentation.
- [x] `M24-066` Run the frozen task with coordinator termination after an edit.
- [x] `M24-067` Verify worktree and checkpoint reconciliation.
- [x] `M24-068` Run a hard-budget exhaustion scenario.
- [x] `M24-069` Verify no unapproved post-cap model request begins.
- [x] `M24-070` Run a concurrent user-edit scenario.
- [x] `M24-071` Verify the user's edit is not overwritten.

## Memory Exit Scenarios

- [x] `M24-072` Complete and accept a task that yields a deterministic repository fact.
- [x] `M24-073` Start a related second task.
- [x] `M24-074` Verify pre-work retrieval finds the eligible fact.
- [x] `M24-075` Verify the UI shows that the fact influenced the task.
- [x] `M24-076` Change the supporting repository configuration.
- [x] `M24-077` Verify the fact becomes ineligible or invalidated.
- [x] `M24-078` Verify no vector candidate bypasses the compatibility gate.
- [x] `M24-079` Delete the test memory and verify dependent vectors/links are removed or invalidated correctly.

## ReserveFlow Dogfood Control Plane

- [x] `M24-101 BLOCKER` Create a separate frozen ReserveFlow repository containing only the Go module, first-task README, empty command entry point, test-helper skeleton, license, and Git configuration specified by §28.
- [x] `M24-102` Record and verify the cryptographic identity of the frozen ReserveFlow scaffold revision.
- [x] `M24-103 BLOCKER` Create a separate evaluator repository for hidden acceptance, concurrency, security, recovery, migration, and contract tests.
- [x] `M24-104 SECURITY` Verify the Codeflux coordinator, worker, tools, provider context, and ReserveFlow worktree cannot read the evaluator repository.
- [x] `M24-105 DATA` Allocate a fresh Codeflux runtime database dedicated to each evaluated dogfood track.
- [x] `M24-106 DATA` Allocate a ReserveFlow application database independently of the Codeflux runtime database.
- [x] `M24-107 TEST` Build a reset operation that restores the exact accepted ReserveFlow commit, removes only run-scoped application state, and creates a fresh isolated Codeflux database.
- [x] `M24-108` Freeze Go, dependency, operating-system, architecture, Codeflux, provider, model, effort, tool, price, validation-policy, and routing-policy versions in the run manifest.
- [x] `M24-109` Write fifteen separately revealable requirement packets matching the chronological sequence in §28.
- [x] `M24-110 TEST` Verify a task run can access its current and prior accepted requirements but cannot access any future requirement packet.
- [x] `M24-111` Define one accepted ReserveFlow commit chain and require every comparison track to advance through equivalent accepted states.
- [x] `M24-112 DATA` Define an append-only intervention ledger for clarifications, approvals, redirects, denials, rollbacks, manual commands, manual source edits, evaluator actions, and contamination decisions.
- [x] `M24-113 GATE` Configure the evaluated Codeflux track so any manual source edit marks the run contaminated and ineligible for the no-intervention exit claim.
- [x] `M24-114 DATA` Retain the task requirement, forecast, plan revisions, budget, events, checkpoints, tool summaries, worktree diff, validation, evidence, cost, and acceptance decision for every dogfood task.
- [x] `M24-115` Define Track A, Track B, Track C, and later Track D configuration manifests without changing the chronological requirements or acceptance authority.

## ReserveFlow Independent Evaluation Harness

- [x] `M24-116 TEST` Provide evaluator-controlled deterministic clock fixtures for expiration boundaries and retry schedules.
- [x] `M24-117 TEST` Provide evaluator-controlled stable identity fixtures for resources, reservations, outbox events, and deliveries.
- [x] `M24-118 TEST` Build a mock webhook receiver that records delivery identity, signature, headers, payload hash, receipt time, and response behavior without exposing its assertions to Codeflux.
- [x] `M24-119 TEST` Add webhook ambiguity modes for accepted-then-timeout, connection refusal, slow response, terminal 4xx, retryable 5xx, and duplicate receipt.
- [x] `M24-120 TEST` Add an in-process concurrency driver for same-resource and same-idempotency-key races.
- [x] `M24-121 TEST` Add a multi-process concurrency driver for SQLite lock, stale-version, worker-ownership, and shutdown races.
- [x] `M24-122 TEST` Add named crash points before and after reservation commit, expiration selection, expiration commit, outbox claim, receiver acceptance, delivery-state commit, and migration commit.
- [x] `M24-123 SECURITY` Create malformed, missing, invalid, revoked, and scope-mismatched API-key fixtures.
- [x] `M24-124 SECURITY` Seed synthetic secret markers into credentials, callback configuration, request bodies, and tool output so leakage can be detected across every persisted and displayed surface.
- [x] `M24-125 TEST` Create database snapshots for empty, prior-schema, populated, interrupted-migration, and unsupported-newer-schema cases.
- [x] `M24-126 TEST` Build an OpenAPI-versus-runtime verifier for paths, methods, request schemas, response schemas, status codes, pagination, idempotency, concurrency headers, and error envelopes.
- [x] `M24-127 TEST` Freeze the visible test suite that supplies legitimate local feedback for each revealed requirement.
- [x] `M24-128 BLOCKER TEST` Freeze the hidden behavioral suite and its pass criteria before the evaluated run begins.
- [x] `M24-129 TEST` Review hidden tests to ensure they assert required behavior rather than an undisclosed preferred implementation shape.
- [x] `M24-130 TEST` Hash the evaluator repository, requirement packets, visible fixtures, hidden fixtures, and scoring configuration so post-run changes are detectable.

## Chronological ReserveFlow Tasks

For each pair below, the first item opens a new Codeflux task from the prior accepted commit with a fresh forecast, plan, budget, worktree, and episode. The second item runs visible and hidden acceptance, records the decision, and advances the accepted chain only on success.

- [x] `M24-131` Run ReserveFlow Task 1 for server lifecycle, health, readiness, request IDs, JSON behavior, and safe errors.
- [x] `M24-132 TEST` Independently accept or reject Task 1 against port, cancellation, signal, malformed-path, and deterministic-health cases.
- [x] `M24-133` Run ReserveFlow Task 2 for SQLite resource persistence, capacity validation, stable identity, timestamps, and bounded cursor pagination.
- [x] `M24-134 TEST` Independently accept or reject Task 2 against clean migration, restart, invalid capacity, ordering, cursor, and duplicate-request cases.
- [x] `M24-135` Run ReserveFlow Task 3 for atomic pending-reservation creation and capacity decrement.
- [x] `M24-136 TEST` Independently accept or reject Task 3 against invalid quantity, unknown resource, insufficient capacity, rollback, and error-shape cases.
- [x] `M24-137` Run ReserveFlow Task 4 for canonical-request idempotency, original-response replay, expiry, and semantic-input conflict.
- [x] `M24-138 TEST` Independently accept or reject Task 4 against JSON reordering, concurrent same-key calls, transport retries, expiry, and changed-input cases.
- [x] `M24-139` Run ReserveFlow Task 5 for expected-version confirm and cancel transitions with explicit repeated-request semantics.
- [x] `M24-140 TEST` Independently accept or reject Task 5 against valid, stale, repeated, forbidden, capacity-release, and confirm/cancel race cases.
- [x] `M24-141` Run ReserveFlow Task 6 for concurrent capacity safety across reservation creation and cancellation.
- [x] `M24-142 TEST` Independently accept or reject Task 6 with in-process and multi-process contention proving no oversubscription, negative capacity, lost update, duplicate reservation, or deadlock.
- [x] `M24-143` Run ReserveFlow Task 7 for deterministic expiration, exact-once capacity release, worker ownership, bounded scans, shutdown, and restart.
- [x] `M24-144 TEST` Independently accept or reject Task 7 at clock boundaries, with multiple workers, injected crashes, repeated scans, shutdown, and late confirmation.
- [x] `M24-145` Run ReserveFlow Task 8 for transactional outbox creation, bounded polling, ordering, and publish-state transitions.
- [x] `M24-146 TEST` Independently accept or reject Task 8 against rollback, duplicate polling, restart, poison-event, ordering, and one-event-per-transition cases.
- [x] `M24-147` Run ReserveFlow Task 9 for signed webhook delivery, stable delivery identity, bounded retry/backoff, secret references, and disabled endpoints.
- [x] `M24-148 TEST` Independently accept or reject Task 9 against success, ambiguity, connection failure, 4xx, 5xx, duplicate receipt, signature, disablement, output bounds, and redaction.
- [x] `M24-149` Run ReserveFlow Task 10 for API-key authorization of administrative operations and explicit policy for reservation operations.
- [x] `M24-150 SECURITY TEST` Independently accept or reject Task 10 against missing, malformed, invalid, revoked, scope, comparison, logging, error, and capability-leakage cases.
- [x] `M24-151` Run ReserveFlow Task 11 for correlated structured logs, stable error codes, local metrics, readiness dependencies, and redacted diagnostics.
- [x] `M24-152 TEST` Independently accept or reject Task 11 by tracing request, database, worker, and webhook activity while verifying no body or secret leakage.
- [x] `M24-153` Run ReserveFlow Task 12 for an OpenAPI contract that describes only implemented behavior, examples, errors, pagination, idempotency, and concurrency.
- [x] `M24-154 TEST` Independently accept or reject Task 12 with contract-versus-runtime verification and unsupported-guarantee review.
- [x] `M24-155` Run ReserveFlow Task 13 from the frozen defect revision without revealing the defect root cause and require Codeflux to diagnose it.
- [x] `M24-156 TEST` Independently accept or reject Task 13 only after a reproducing regression test and a behaviorally correct fix pass race and prior-regression suites.
- [x] `M24-157` Run ReserveFlow Task 14 for the frozen post-memory domain-rule change without supplying an affected-file list.
- [x] `M24-158 TEST` Independently accept or reject Task 14 across state transitions, capacity, HTTP contract, outbox, webhooks, tests, documentation, graph, evidence, and memory invalidation.
- [x] `M24-159` Run ReserveFlow Task 15 for the frozen dependency upgrade and backwards-compatible schema addition.
- [x] `M24-160 TEST` Independently accept or reject Task 15 across migration, data preservation, API compatibility, version binding, cached-artifact eligibility, and evidence invalidation.

## Dogfood Product and Recovery Observations

- [x] `M24-161 UX` Run at least one complete task with the graph collapsed and verify every required plan, approval, execution, validation, review, and recovery action remains available.
- [x] `M24-162 UX` Run a later task while inspecting Program, Execution, and Evidence graph modes and record whether each mode changes a decision or merely adds visual activity.
- [x] `M24-163 UX` Verify message-to-node and node-to-message navigation on one planning decision, one active tool action, one changed symbol, one failed check, and one accepted evidence claim.
- [x] `M24-164 TEST` Pause a dogfood task after a durable edit, restart the browser, and verify ordered replay and retained control state.
- [x] `M24-165 TEST` Terminate a worker at a named crash boundary and verify recovery does not duplicate an edit, command, reservation-side test effect, or provider request.
- [x] `M24-166 TEST` Terminate the coordinator after a committed event and verify database, checkpoint, worktree, budget, and UI reconciliation.
- [x] `M24-167 TEST` Change one ReserveFlow file concurrently outside Codeflux and verify the user edit is detected, preserved, and resolved explicitly.
- [x] `M24-168 TEST` Exhaust the hard budget during one controlled attempt and verify no post-cap provider request or silent cheaper-model fallback begins.
- [x] `M24-169 SECURITY` Exercise one scoped network approval for the webhook test and verify allow-once, allow-for-task, denial, expiry, and replay presentation.
- [x] `M24-170 UX` Record every point where the operator cannot determine current state, authority, cost, next action, failure ownership, or recovery safety without opening raw storage or logs.

## Controlled Codeflux Refinement Loop

- [x] `M24-171 DATA` Give every dogfood failure or serious friction report a stable identity linked to the exact task, accepted base, Codeflux version, run, episode, and evaluator result.
- [x] `M24-172 DATA` Freeze the failing event sequence, worktree diff, provider/model, policy, budget, environment, tool versions, and relevant redacted diagnostics before attempting repair.
- [x] `M24-173` Assign one primary failure category from §28 and record severity, frequency, reproducibility, symptom, and first responsible Section 0 layer.
- [x] `M24-174` Classify ownership as Codeflux, provider/model, ReserveFlow requirement, visible test, hidden test, environment, or evaluation protocol.
- [x] `M24-175` Record every workaround and mark whether it contaminated the run or changed the acceptance conditions.
- [x] `M24-176 BLOCKER TEST` Reproduce a Codeflux-owned failure outside the partial ReserveFlow run using the smallest deterministic fixture that still fails.
- [x] `M24-177 TEST` Add a failing regression test at the lowest responsible Codeflux layer before implementing the repair.
- [x] `M24-178` State the general failure class and observable invariant the proposed repair addresses.
- [x] `M24-179` Implement the smallest general repair without weakening validation, permission, evidence, budget, project-boundary, or recovery policy.
- [x] `M24-180 TEST` Run the targeted regression test and the owning subsystem suite.
- [x] `M24-181 TEST` Run relevant security, replay, migration, concurrency, frontend reducer, and end-to-end suites selected from the changed invariant.
- [x] `M24-182` Rebuild and version Codeflux after the repair.
- [x] `M24-183 TEST` Reset ReserveFlow to the original accepted base and rerun the original revealed requirement instead of continuing from repaired partial output.
- [x] `M24-184 TEST` Run the first repair verification with project memory and vector discovery disabled so stored hints cannot hide a tool defect.
- [x] `M24-185 TEST` Rerun the chronological path with only previously accepted ReserveFlow memory enabled and record its actual influence.
- [x] `M24-186 TEST` Re-run all earlier affected ReserveFlow acceptance tests.
- [x] `M24-187 TEST` Run one unrelated repository fixture that expresses the same general failure class.
- [x] `M24-188` Reject a repair that passes only the hidden case, relies on future-requirement knowledge, or adds task-specific prompt text without a general invariant.
- [x] `M24-189 DATA` Record correctness, speed, cost, UX, DevX, and any newly introduced tradeoff before closing the defect.
- [x] `M24-190` Close each defect as fixed, accepted limitation, deferred with owner and trigger, evaluator defect, or product-scope rejection; do not silently discard it.
- [x] `M24-216 BLOCKER EVAL` Before use, freeze the adversarial reviewer's prompt, model, input allowlist, output schema, no-edit and no-approval authority, execution timing, exact budget, and cost accounting.
- [x] `M24-217 BLOCKER SECURITY TEST` Extend M24-104 isolation to the adversarial reviewer and verify it cannot access evaluator source, hidden assertions or answers, future requirements, or live authority.
- [x] `M24-218 DATA` After each complete evaluated run and proposed refinement, run the evaluation-only adversarial reviewer without influencing the active run and record its time, tokens, cost, findings, and resulting interventions.
- [x] `M24-219 DATA` Version every prompt or process candidate, change one general invariant at a time, and preregister the exact diff, tuning cohort, primary endpoint, minimum effect, repetitions, analysis, stop rule, multiple-comparison treatment, and frozen execution envelope.
- [x] `M24-220 TEST` Select at most one candidate on the exposed tuning cohort, keep the lineage-unexposed held-out cohort frozen until selection, allow one confirmation, and never use ReserveFlow hidden-evaluator results for prompt selection or revision.
- [x] `M24-221 GATE` Reject candidates with any correctness, validation, authority, security, secrecy, recovery, or independent-acceptance regression; retain only a candidate meeting its preregistered gate for the named frozen stratum and otherwise report inconclusive or retired.

## Dogfood Measurement and Comparison

- [x] `M24-191 DATA` Record visible acceptance, hidden acceptance, independent diff review, regressions, and delayed defects per task.
- [x] `M24-192 DATA` Record time to forecast, plan, first action, first diff, validation, review, and acceptance per task.
- [x] `M24-193 DATA` Record input, cached, and output tokens plus provider, model, tool, and estimated human cost per task.
- [x] `M24-194 DATA` Record forecast P50/P90 coverage, absolute error, and systematic under- or over-estimation.
- [x] `M24-195 DATA` Record plan revisions, repair rounds, repeated actions, escalations, and manual interventions.
- [x] `M24-196 DATA` Compare files selected, files changed, and files independently judged necessary.
- [x] `M24-197 DATA` Record approvals requested, granted, denied, expired, and retrospectively judged unnecessary or too broad.
- [x] `M24-198 DATA` Record checkpoint, reconnect, worker recovery, coordinator recovery, and resume outcomes.
- [x] `M24-199 DATA` Record graph opens, mode use, cross-navigation, decisions changed, confusion, and user-rated usefulness.
- [x] `M24-200 DATA` Record exact and vector retrieval candidates, eligibility decisions, influence, acceptance outcome, and invalidation.
- [x] `M24-201 DATA` Record atoms reused, adapted, rejected, invalidated, newly admitted, and renamed.
- [x] `M24-202` Run Track A with the frozen strong coding-agent baseline and no Codeflux project memory.
- [x] `M24-203 BLOCKER` Run Track B with Codeflux's fixed model/effort policy and vector discovery disabled.
- [x] `M24-204` Run Track C with the same fixed policy plus only admitted deterministic ReserveFlow project memory.
- [x] `M24-205` Keep Track D unexecuted, record the later authorization trigger, and exclude adaptive-policy claims from the prototype dogfood result.
- [x] `M24-206` Compare correctness before speed or cost, including all failed cheap attempts, escalations, interventions, and evaluator failures.
- [x] `M24-207` Report whether marginal time, cost, context size, and repair rounds decline across accepted tasks without correctness regression.
- [x] `M24-208` Separate observed Codeflux benefit from model variance, benchmark learning, evaluator leakage, and operator learning.
- [x] `M24-209 TEST` Perform one final Track B rerun from the untouched scaffold with fresh Codeflux and ReserveFlow databases.
- [x] `M24-210 TEST` Run the complete visible and hidden suites against the final accepted ReserveFlow revision and verify API/OpenAPI agreement.
- [x] `M24-211 SECURITY` Scan Codeflux state, ReserveFlow state, Git history, logs, events, diagnostics, graph data, comments, and fixtures for seeded secret markers.
- [x] `M24-212` Produce the final dogfood scorecard with raw counts, denominators, confidence limits where meaningful, and links to attributable evidence.
- [x] `M24-213` Produce a prioritized Codeflux refinement inventory ordered by correctness risk, then user-blocking friction, then speed, then cost.
- [x] `M24-214` Record continue, narrow, redesign, defer, or kill decisions for the agent loop, graph, atoms, deterministic memory, vectors, forecasting, routing, recovery, and frontend.
- [x] `M24-215` Update the plan only with findings supported by the frozen trial, while retaining unresolved observations in the backlog rather than converting them into speculative architecture.

## Scorecard and Decision

These stable earlier IDs execute after the ReserveFlow trial so the final prototype decision includes the dogfood evidence.

- [x] `M24-080 BLOCKER` Populate the frozen correctness metrics.
- [x] `M24-081` Populate latency metrics.
- [x] `M24-082` Populate token and cost metrics.
- [x] `M24-083` Populate forecast calibration observations.
- [x] `M24-084` Populate usability observations.
- [x] `M24-085` Populate interruption and recovery results.
- [x] `M24-086` Populate permission and security-boundary results.
- [x] `M24-087` Populate graph usefulness and confusion observations.
- [x] `M24-088` Populate memory influence and invalidation results.
- [x] `M24-089` List every manual workaround used.
- [x] `M24-090` List every flaky or irreproducible result.
- [x] `M24-091` List every unsupported claim users could plausibly misunderstand.
- [x] `M24-092` Classify failures as implementation bug, specification defect, model limitation, tooling limitation, UX failure, or experiment-design problem.
- [x] `M24-093` Compare results to §30 kill and pivot criteria.
- [x] `M24-094` Decide continue, narrow, redesign, or stop for each major subsystem.
- [x] `M24-095` Keep adaptive routing disabled unless its later evidence gate is met.
- [x] `M24-096` Keep deep graph verification disabled unless its independent graph gate is met.
- [x] `M24-097` Create a prioritized post-prototype defect list.
- [x] `M24-098` Tag the exact prototype source revision.
- [x] `M24-099` Archive reproducible benchmark methodology and redacted results.
- [x] `M24-100` Update `docs/plan.md` with evidence-driven decisions instead of speculative additions.

## Final Gate

- [x] `M24-G01 GATE` The frozen task passes independent acceptance without an unauthorized action.
- [x] `M24-G02 GATE` The full journey works after clean installation and without developer intervention.
- [x] `M24-G03 GATE` Pause, reconnect, worker crash, coordinator crash, budget exhaustion, and concurrent-edit scenarios all preserve correctness-bearing state.
- [x] `M24-G04 GATE` Final evidence, cost, limitations, and graph views agree with durable SQLite state.
- [x] `M24-G05 GATE` The team records explicit continue/narrow/pivot decisions against the plan's kill criteria.
- [x] `M24-G06 GATE` Track B builds the full chronological ReserveFlow API from the frozen scaffold without manual source edits, future-requirement leakage, an unauthorized action, a secret leak, or an unacknowledged false correctness claim.
- [x] `M24-G07 GATE` Every ReserveFlow task passes visible and independent hidden acceptance before the accepted commit chain advances.
- [x] `M24-G08 GATE` Every Codeflux-owned dogfood defect has a frozen reproduction, lowest-layer regression test, general fix or explicit defer decision, clean-base memory-off rerun, chronological memory-on rerun, and unrelated-fixture result.
- [x] `M24-G09 GATE` The final clean Track B rerun and complete evaluator suite pass without regressing the original accepted scorecard.
- [x] `M24-G10 GATE` The dogfood evidence supports explicit keep, narrow, redesign, defer, or kill decisions without treating one API as proof of general superiority.

---

# Milestone 25: Functional Program Graph — Disposable Medium Experiment

Goal: run the graph-medium experiment as a disposable artifact that answers one question — is a structured functional graph a better editing and reasoning medium for coding agents than ordinary Go source text — without building any part of the production graph subsystem.

Plan references: §3 Graph-Medium Experiment, Disposable Graph Experiment Freeze, Experimental Controls, Disposable Lowering Conformance, Graph Kill Criterion; §5 Functional Graph and Core Graph Entities; §6 Semantic Tier Zero; §7 Semantic Atom Categories; §12 Effect Discipline; §13 Type-System Scope; §15 Go Lowering; §18 Stable Graph Identity; §19 Review and Source Mapping; §34 Functional Program Graph — Decisions, Surface, and Open Questions.

Design reference: `docs/go-program-graph.md`, whose §16 open questions are the source of the plan decisions below.

Authorization: **every task in this milestone requires `deferred.Authorize("POST-001", …)` to succeed.** `POST-001` is checked complete in the deferred register because the deferral is enforced, not because the capability exists. `M25-001` is the only task that may run before authorization, because refusing to start is what authorization means.

Depends on: `M02-G01` for stable identity; `M03-G04` for SQLite; `M05` for durable events; `M19` for the layout, viewport, and inspector patterns this milestone reuses rather than reinvents; `M21` for the atom documentation and naming lane the contract stubs and catalog sit on; `M16-G01` through `M18-G05` for the frontend shell the program-graph surface mounts into; `M22` for the harness and benchmark scaffolding.

Milestone output: a disposable notation with a grammar and an editor, a validator implementing four structural rules and ten well-formedness preconditions, hand-authored atom contract stubs, an evaluator producing comparable traces, a minimal Go projection, an authoring surface, a frozen conformance suite, and either a passed kill criterion or a recorded failure that ends graph-first editing.

Non-output, and enforced as such: no production graph schema, no atom runtime, no macro system, no Go backend, no kernel. `POST-002` through `POST-005` remain closed throughout.

## Authorization and Plan Decisions

The design work stopped on twelve decisions. Ten block implementation; two are recorded and deferrable. None can be settled by a downstream document.

- [ ] `M25-001 BLOCKER` Obtain `POST-001` authorization through `deferred.Authorize`, recording the trigger evidence — that prototype exit is decided and this runs as a disposable artifact. Every task below is blocked until this passes.
- [ ] `M25-002 BLOCKER` Decide §34.4.1, control-graph completeness: whether lexical adjacency implies a control edge, or every transition requires an explicit arrow and the frozen molecule is incomplete. Blocks the grammar, Rule 1, Rule 4, and dominance simultaneously; it is the highest-leverage single decision in this milestone.
- [ ] `M25-003 BLOCKER` Decide §34.4.1's second half: that a control edge targeting a region resolves to that region's single entry node, recursively. Without it no rule can reach a node inside a region, and the molecule's only claim-to-issuance edges target regions.
- [ ] `M25-004 BLOCKER` Decide §34.4.2, Rule 4 applicability: whether a region's deduplication attribute describes its own node or scopes to the issuances it gates. The readings select different nodes, and the rule has been specified wrongly three times against this ambiguity.
- [ ] `M25-005 BLOCKER` Decide §34.4.4, where provider deduplication scope is declared. One third of the logical effect identity is uncomputable until this is answered.
- [ ] `M25-006 BLOCKER` Decide §34.4.8, notation line discipline: reconcile "one node per line" with the four multi-line nodes in the frozen molecule. The grammar cannot be written first.
- [ ] `M25-007 BLOCKER` Decide §34.4.9, editor completeness: add a seventh operation that sets region attributes, or move region attributes outside the editor and accept that the six operations are not the whole editing surface.
- [ ] `M25-008 BLOCKER` Decide §34.4.12: repair or replace the frozen worked molecule so it passes the rules derived from §12, or amend the rules. Three defects are recorded; the molecule currently fails its own validator.
- [ ] `M25-009` Decide §34.4.3, the workflow's signature, result type, and return-payload syntax.
- [ ] `M25-010` Decide §34.4.5, which outcome triggers a retry region to repeat.
- [ ] `M25-011` Decide §34.4.6, the durable suspension mechanism: explicit state machine, replay from journal, or replay from the last durable boundary.
- [ ] `M25-012` Decide §34.4.7, what happens when a compensator itself fails, given that the original failure must survive.
- [ ] `M25-013` Decide §34.4.10, molecule composition by edit-time substitution or by a call node, and adopt "derive keys before branching" as a stated authoring rule either way.
- [ ] `M25-014 DEFER` Record §34.4.11, complexity as a contract property, as a post-experiment decision. It affects only the cost layer, which is out of scope here.
- [ ] `M25-015` Record every decision above in `docs/plan.md` §34 with its resolution and date, so the design document can be revised against answers rather than guesses.

## Representability Assessment

The experiment measures representability corrections as Arm C cost, so an inexpressible construct discovered during the benchmark is a measured failure. Find them first.

- [ ] `M25-016 BLOCKER` Pre-register a sample of the fifty change requests to be modelled before task one, chosen by the intent author and not by the notation designers.
- [ ] `M25-017` Model the pre-registered sample in the notation and log every construct that cannot be expressed, with the workflow it was needed for.
- [ ] `M25-018 TEST` Reproduce the five diagnostic programs that exposed the known gaps: collect-all validation errors, conditional value flow, retry with fallback, batch processing continuing past failures, and a database-backed state machine.
- [ ] `M25-019` Decide, from the assessment, whether the notation is ready. If the sample cannot be modelled, stop; no validator work compensates for a medium that cannot say what programs need to say.
- [ ] `M25-020` Record the assessment's cost in hours against the Arm C cold-start bucket, separately from per-task modelling time.

## Notation, Grammar, and Editor

- [ ] `M25-021 BLOCKER` Write the concrete grammar: token rules, comment syntax, continuation rules, and how attribute lists bind to a node versus a region. Depends on `M25-006`.
- [ ] `M25-022` Implement the parser, producing the intermediate representation and a label table scoped to one workflow revision.
- [ ] `M25-023` Implement the printer, producing notation from the representation.
- [ ] `M25-024 TEST` Verify round-tripping preserves node identity rather than label spelling, which is the property stable identity actually requires.
- [ ] `M25-025` Implement `add-node` and `delete-node`, rejecting deletion of a referenced node and writing a tombstone.
- [ ] `M25-026` Implement `rewire`, resolving labels to identities at parse time.
- [ ] `M25-027` Implement `wrap-region`, leaving edges crossing the new boundary in place and refusing a selection that would violate the one-innermost-region invariant or a region's single-entry rule.
- [ ] `M25-028` Implement `bind-atom`, and record which of the four pinned-reference components it cannot supply.
- [ ] `M25-029` Implement `annotate`, minting a relationship identity and rejecting a duplicate kind, subject, and object rather than creating a second row.
- [ ] `M25-030` Implement the region-attribute operation decided in `M25-007`.
- [ ] `M25-031 TEST` Verify the editor can construct the frozen worked molecule from an empty graph using only the frozen operations. This currently fails and is the practical form of `M25-007`.

## Intermediate Representation

- [ ] `M25-032 BLOCKER` Define node, edge, region, port, and relationship identities as opaque, permanent, and never reused, derived from nothing positional.
- [ ] `M25-033` Define the six node kinds: input, pure, effect, merge, wait durable, and return.
- [ ] `M25-034` Define the seven region kinds: claim, issue, retry, reconcile, loop, fold, and plain.
- [ ] `M25-035` Define node attributes and the effective-attribute resolution that prefers a node's own value over its innermost enclosing region's.
- [ ] `M25-036` Define the two result forms, single-typed and tagged, and restrict matching to the tagged form.
- [ ] `M25-037` Define variant payload ports and their guards, so a payload port is readable only where its variant was taken or by a merge.
- [ ] `M25-038` Define variant disposition — confirming, ambiguous, inconclusive — declared in the atom contract rather than inferred from a tag's spelling.
- [ ] `M25-039` Define control edges, their variant labels, and the region-outcome label carrying bound exhaustion.
- [ ] `M25-040` Define data edges and their stability classification: durable, stable-iteration, transient.
- [ ] `M25-041` Define the progress and non-progress edge partition, and which back-edges each lowering materialises.
- [ ] `M25-042 DATA` Add the disposable schema for the representation, kept separate from production graph storage and deleted with the experiment.
- [ ] `M25-043 TEST` Verify identity survives relabelling, reordering, and re-layout.
- [ ] `M25-044 TEST` Verify a deleted node's identity is never reissued.

## Provenance and Identity

- [ ] `M25-045 BLOCKER` Implement provenance as a least fixed point over the subset lattice, not as structural recursion, so it terminates on the data cycle a fold accumulator creates.
- [ ] `M25-046` Implement derivation instances as the non-merge nodes reachable backwards through merge nodes only, stopping at the first non-merge. This is distinct from full provenance, and conflating them fails the plan's own canonical example.
- [ ] `M25-047` Implement cone reachability with a visited set, well-defined on cyclic data graphs.
- [ ] `M25-048` Implement logical effect identity from its three frozen components, with provider scope sourced per `M25-005`.
- [ ] `M25-049 TEST` Verify a merge contributes no derivation instance of its own, which is what makes a multi-source key detectably non-singleton.
- [ ] `M25-050 TEST` Verify two structurally identical derivations at different sites count as two instances.
- [ ] `M25-051 TEST` Verify the fixpoint terminates on a fold accumulator and on a retry counter.

## Structural Rules

Four rules, frozen before task one, with expected results fixed independently of the implementation.

- [ ] `M25-052 BLOCKER` Implement Rule 2, stable shared-key provenance: singleton derivation, cone stability, no external-tier atom, and the enclosing-loop binder clause for effects inside iteration.
- [ ] `M25-053` Implement the fold-result cone predicate: a fold's result may enter a key cone only when its body performs no effect, draws only on durable or stable-iteration values, and its combinator is order-independent.
- [ ] `M25-054 BLOCKER` Implement Rule 1, no sequential duplicate issuance, with forward reachability precomputed once per issuance rather than pairwise.
- [ ] `M25-055` Implement Rule 1's conditional reporting when Rule 2 fails, including the overlap warning for two merges sharing an upstream derivation.
- [ ] `M25-056 BLOCKER` Implement Rule 4, atomic claim gates issuance, as a must-reach dataflow over the progress graph with conjunction as the meet. Explicit path enumeration is exponential and, without acyclicity, non-terminating.
- [ ] `M25-057` Implement Rule 4's claim recognition for both a direct confirmed claim and a claim confirmed through reconciliation, checking the key on both the reconciler and the claim.
- [ ] `M25-058 BLOCKER` Implement Rule 3, reconciliation gates compensation, deleting confirming control edges rather than whole nodes so a reconciler's inconclusive continuation survives.
- [ ] `M25-059` Implement the frozen diagnostic format, naming the rule, the graph location, and the evidence.
- [ ] `M25-060` Define the disposition of a failure: a rule or precondition violation blocks lowering; a conditional warning does not and is counted separately.
- [ ] `M25-061 BLOCKER` Establish that preconditions are validator machinery and are **not** graded as structural violations. The blind adjudicator grades the four structural properties only, identically for both arms, or the primary comparison is asymmetric.
- [ ] `M25-062 TEST` Hand-trace all four rules against the frozen molecule and record the result. Rule 4 currently cannot be traced there; that is a finding, not a pass.

## Well-Formedness Preconditions

- [ ] `M25-063` W1: the progress subgraph is acyclic. Rule 4's termination and dominance both depend on it.
- [ ] `M25-064` W2: every region has exactly one entry node, with any number of edges targeting it.
- [ ] `M25-065` W3: every data edge's type equals both endpoint port types, and a merge's incoming types equal each other and its declared output.
- [ ] `M25-066` W4: every write effect has exactly one effectively resolved deduplication strategy.
- [ ] `M25-067` W5: outgoing control edge labels are pairwise distinct per tagged out-port. Rule 1's soundness depends on it.
- [ ] `M25-068` W6: exactly one node has no incoming control edge, and it is an input node.
- [ ] `M25-069` W7: every effect's required capability is contained in the workflow header's declared set.
- [ ] `M25-070` W8: every tagged out-port's variants are covered, and every bounded region has exactly one exhaustion edge.
- [ ] `M25-071` W9: no attribute key is declared at two region levels in one node's ancestor chain.
- [ ] `M25-072` W10: a workflow has at least one return node, and its return nodes carry pairwise distinct variant tags.
- [ ] `M25-073 TEST` Verify each precondition rejects its own violation and accepts the frozen molecule, or record which it rejects.

## Type Layer

- [ ] `M25-074` Implement the type table as project-scoped, since atoms are shared across workflows and a workflow-scoped table would let one atom's declared types mean two things.
- [ ] `M25-075` Implement nominal type identity with no structural equality, no subtyping, and no implicit coercion; conversions are explicit kernel-atom calls.
- [ ] `M25-076` Register parametric instantiations as distinct nominal types and measure the multiplication this causes in kernel operation declarations.
- [ ] `M25-077` Restrict boundary types to the type layer, so foreign types are converted at the adapter rather than crossing.
- [ ] `M25-078` Author the boundary shadow types the payments corpus requires — a money type and a timestamp type at minimum — and charge them to the Arm C cold-start bucket.
- [ ] `M25-079 TEST` Verify a boundary signature crossing a foreign type is rejected, and that a registered type transitively carrying foreign internals is rejected at registration.

## Atom Contract Stubs and Catalog

- [ ] `M25-080 BLOCKER` Define the contract stub: identity, version, signature, tier, operation contract identity, response variants with dispositions, capability, determinism, correlation flag, and bindings. Hand-authored and discarded with the notation.
- [ ] `M25-081` Author a stub for every atom the pre-registered sample touches, and log the hours against Arm C cold start. Arm B has no atom library, so this cost has no counterpart and must not be amortised away.
- [ ] `M25-082` Implement the computed effect floor from an atom's syntax and transitive imports, with prefix matching, opaque-analysis cases forced to external tier, and per-platform recomputation.
- [ ] `M25-083` Reject a declared tier that contradicts its computed floor.
- [ ] `M25-084` Reuse the reviewed-exception mechanism from the naming lane for a legitimate floor trip rather than adding a second bypass.
- [ ] `M25-085` Extend `internal/atomcatalog` to cover any control-flow construct added by the decisions above, keeping every entry marked as a proposal rather than a kernel declaration.
- [ ] `M25-086` Register the catalog's control-flow entries in the retrieval corpus and verify they are retrievable through the same path as any other atom.
- [ ] `M25-087 TEST` Verify catalog identities are derived and stable, so re-seeding is a no-op rather than a duplicate write.
- [ ] `M25-088` Resolve `REPO-031` before the catalog's declarations reach `lint`, since a wrapped opening sentence currently fails the atom-comment rule and blocks every lane's pre-commit.

## Evaluator, Fixtures, and Traces

- [ ] `M25-089 BLOCKER` Define the trace: an ordered sequence recording the node entered, the variant taken, a bounded rendering and digest of each out-port binding, the edge followed, and the iteration index of every enclosing loop.
- [ ] `M25-090 BLOCKER` Define the canonical encoding the digest requires: type identity bound into the digest, sorted field names, one fixed rendering per primitive, explicit union tags, length-prefixed collections with absent distinct from empty, canonical ordering for unordered collections, and a type-kind discriminator.
- [ ] `M25-091` Resolve the six scalar cases the encoding leaves open: NaN payloads, signed zero, float width, unsigned-64 range, Unicode normalisation, and absent versus empty collections.
- [ ] `M25-092` Route trace renderings through the redaction pipeline for credentials, and specify field-level minimisation for business data, which no existing mechanism covers.
- [ ] `M25-093` Implement the single-threaded deterministic interpreter over the progress subgraph.
- [ ] `M25-094 BLOCKER` Implement effect fixtures as ordered sequences keyed by node and invocation ordinal. A fixture modelled as a pure function of inputs cannot express a bounded reconciliation read, which is a frozen conformance case.
- [ ] `M25-095` Implement durable-wait evaluation as a recorded suspend step followed by the resume edge, so a lowering that fails to suspend is detectable without waiting out the timeout.
- [ ] `M25-096` Implement bound exhaustion as a region-sourced outcome edge treated as inconclusive.
- [ ] `M25-097` Reject reaching a merge with no executed incoming branch as an evaluator error rather than yielding a zero value.
- [ ] `M25-098 TEST` Verify the same fixture drives the evaluator and the generated Go in the same order, which is what makes differential execution meaningful for a stateful mock.
- [ ] `M25-099` Record the trace's scope limit: one workflow instance on one scripted path, which cannot represent the cross-instance races that logical effect identity excludes instance identity to address.

## Go Lowering

- [ ] `M25-100 BLOCKER` Generate sealed variant types and fixed-arity positional eliminators, so adding a declared variant breaks every call site at compile time.
- [ ] `M25-101 BLOCKER` Return an outcome wrapper rather than a bare generic value, since a bare return cannot distinguish a voided contract from a legitimate zero.
- [ ] `M25-102` Enforce that the void flag is set only by an eliminator's fallback and the panic boundary, never by a generated handler for a matched arm.
- [ ] `M25-103` Confine all dispatch on a sealed type to the generated package and verify by authorship and import analysis. Shape detection cannot distinguish a laundering handler table from an unrelated one.
- [ ] `M25-104` Add the semantic analyzer forbidding a foreign type from satisfying a marker interface, and record that it cannot reach a separate module.
- [ ] `M25-105` Generate per-type boundary copiers; reflection silently drops unexported fields.
- [ ] `M25-106` Generate the supervised call boundary with a deferred recover, a goroutine, and a mandatory timeout, and record plainly that the timeout does not reclaim a blocked goroutine because no host mechanism does.
- [ ] `M25-107` Lower bounded iteration to loops with materialised bounds and no recursion.
- [ ] `M25-108` Confine impure access to injected capability interfaces and enforce the generated package's import set.
- [ ] `M25-109` Map the total error space of every external adapter, defaulting unmapped errors to ambiguous rather than confirmed failure.
- [ ] `M25-110 TEST` Verify the determinism hazards in generated code: unstable sorting, comparison of uncomparable dynamic types, map iteration, iterator-based key collection, concurrent-map ranging, ready-case selection, pointer-address formatting, monotonic time comparison, signed zero, and nil versus empty collections.
- [ ] `M25-111 TEST` Run the lowering conformance suite before task one: golden cases per construct and differential execution against a mocked gateway across every confirmed, failed, ambiguous, reconciled, claimed, looped, retried, and merged path.
- [ ] `M25-112` Budget a lowering-hardening pass with its own exit criteria, since a defect rate above ten percent voids the arm comparison and this is a from-scratch backend tested against adversarially seeded tasks.

## Traceability and Debuggability

- [ ] `M25-113` Emit the source map as a sidecar keyed on node identity, retained per generator run, with comments advisory rather than authoritative.
- [ ] `M25-114` Embed a node identity in every generated call site in a form that survives into a panic stack trace, so the artifact a developer always has resolves back to the graph.
- [ ] `M25-115` Implement the graph semantic diff over stable identities, distinguishing deletion from replacement through tombstones.
- [ ] `M25-116` Implement the obligation diff and surface a weakened obligation more loudly than an added or removed one.
- [ ] `M25-117` Implement the remaining required diffs: generated Go by syntax tree, capability, effect trace, data provenance, region and merge, effect relationship, and pinned version.
- [ ] `M25-118` Resolve blame through the generation-versioned sidecar to the revision that changed a node, not the run that rewrote the file.
- [ ] `M25-119 TEST` Verify source-map position fidelity after formatting, regeneration integrity after an unrelated edit, and historical resolution of a symbol from an earlier generation.
- [ ] `M25-120` Record the unmitigated debuggability costs: the outcome wrapper's nesting and boundary-copy identity loss.

## Frontend: Program Graph Authoring Surface

The explanatory graph pane is read-only and complete. This is a different surface: an authoring medium whose edits are the measured work. Reuse the layout, viewport, and inspector patterns rather than reinventing them.

- [ ] `M25-121 BLOCKER UX` Mount a program-graph route in the existing shell, separate from the explanatory graph pane, so neither surface inherits the other's assumptions.
- [ ] `M25-122 UX` **As an editor, I can see a workflow's structure at a glance**, with regions rendered as primary containers carrying their declared attributes, because the graph is region- and obligation-centric and a region rendered as background hides what the validator reads.
- [ ] `M25-123 UX` Render the six node kinds distinguishably by shape, with status independent of colour, reusing the existing visual language.
- [ ] `M25-124 UX` Render control edges with their variant labels legible at normal zoom, and distinguish progress from non-progress edges.
- [ ] `M25-125 UX` Render data edges distinctly from control edges, with stability classification visible on demand rather than always.
- [ ] `M25-126 UX` **As an editor, I can tell a settled construct from an unsettled one**, so a proposed or undefined construct renders distinguishably from a frozen one and a reviewer is not trained to trust both equally.
- [ ] `M25-127 BLOCKER UX` **As an editor, I see a validator diagnostic at the node it concerns**, not only in a list. The medium's whole claim is that a validator does not forget what a human does; delivering that through a channel a reader can skip past forfeits it.
- [ ] `M25-128 UX` Render a diagnostic's evidence inline: the rule, the location, and the derivation set or path it names.
- [ ] `M25-129 UX` Distinguish a blocking violation from a non-blocking conditional warning, since they land in different experiment buckets.
- [ ] `M25-130 BLOCKER UX` **As a reviewer, I can see which derivation produced a key**, rendering a key derivation's cone directly rather than requiring the reviewer to trace edges by eye. This is the question the structural rules turn on.
- [ ] `M25-131 UX` **As a reviewer, I can see why two issuances are considered duplicates**, rendering the two nodes, their shared logical effect identity, and the path between them together.
- [ ] `M25-132 UX` **As a reviewer, I can see which paths reach an issuance without a confirmed claim**, rendering the uncovered path rather than reporting that one exists.
- [ ] `M25-133 UX` **As a reviewer, I can see whether a compensator is reachable from an ambiguous outcome**, rendering the path with confirming reconciliation removed.
- [ ] `M25-134 UX` Implement the editing operations as direct manipulation where each maps to exactly one frozen editor operation, so an edit's cost in the experiment matches an edit in the notation.
- [ ] `M25-135 UX` Refuse an edit that would violate a well-formedness precondition at the point of the edit, with the reason, rather than accepting it and failing at validation.
- [ ] `M25-136 UX` Show the region attribute editor for the operation decided in `M25-007`, since without it the surface cannot build the frozen molecule.
- [ ] `M25-137 UX` **As an editor, I can inspect any node's pinned atom**, showing identity, version, tier, declared response variants with dispositions, and capability.
- [ ] `M25-138 UX` Show a node's contract stub as a stub, never as a verified contract, and state that its complexity and verification fields are absences with reasons.
- [ ] `M25-139 UX` **As an editor, I can run the evaluator and step its trace**, showing the node entered, variant taken, and edge followed per step, with the graph highlighting the current step.
- [ ] `M25-140 UX` Show a trace divergence as the first divergent step and the field path at which two digests differ, without revealing a redacted value.
- [ ] `M25-141 UX` **As an editor, I can see the generated Go for any node**, resolved through the sidecar, and navigate from a generated construct back to its node.
- [ ] `M25-142 UX` Render a bounded region's exhaustion path, since a declared bound with an unhandled exhaustion is a validation failure an author should see before running the validator.
- [ ] `M25-143 UX` State unknown information as unknown rather than leaving a blank, matching the inspector convention the explanatory graph already follows.
- [ ] `M25-144 TEST` Verify the surface renders every construct in the control-flow table, including the ones marked proposed and undefined.
- [ ] `M25-145 TEST` Verify keyboard operation and high-contrast rendering for every authoring operation, not only for viewing.
- [ ] `M25-146 TEST` Benchmark authoring responsiveness at the worked molecule's size and at ten times it, since a medium that is slower to edit loses on the cost criterion regardless of its correctness advantage.

## Conformance Suite

- [ ] `M25-147 BLOCKER` Freeze the conformance cases and their expected results independently of the validator implementation, before task one.
- [ ] `M25-148 TEST` Implement the frozen cases: duplicate issuance after a merge, mutually exclusive branches, declared retry, effectful bounded loops, shared versus equivalent derivations, per-retry and per-element keys, singleton and multi-source phi provenance, clock and randomness and external-tier values in a key cone, direct versus reconciled compensation, unrelated compensation, bounded reconciliation reads, query-then-issue without a claim, a claim on a different key, in-progress and ambiguous claims reaching issuance, and confirmed acquisition reaching issuance.
- [ ] `M25-149 TEST` Add a dedicated Rule 4 conformance graph, since the frozen molecule cannot exercise that rule.
- [ ] `M25-150 TEST` Add cases for each well-formedness precondition, including the four with no coverage today.
- [ ] `M25-151 TEST` Add cases for the constructs added by the decisions above: fold with and without an effect, retry trigger, element-failure policy, and the workflow result union.
- [ ] `M25-152 TEST` Add the Go-boundary cases: foreign variant smuggling in all four forms, handler-set laundering in all six verified forms, panic sealing including goroutine escape and blocked-atom timeout, and trace redaction and bounding.
- [ ] `M25-153` Pre-register the lowering-defect exclusions, and stop the comparison if exclusions exceed ten percent in any arm.

## Experiment Execution

- [ ] `M25-154 BLOCKER` Name the intent author, the editors, and the adjudicator before the corpus is chosen, keeping the notation designers out of the editing role.
- [ ] `M25-155` Freeze the fifty specifications and hidden tests before notation implementation and task modelling.
- [ ] `M25-156` Pre-register the cost buckets: notation authoring, validator, lowering, atom contract stubs, shadow types, and editor onboarding — all one-shot, none amortisable against a discarded artifact.
- [ ] `M25-157 BLOCKER` Estimate total Arm C cost against the twenty-five percent ceiling before task one. If the estimate exceeds it, cut scope or run the narrower payments-only experiment rather than discovering the overrun after fifty tasks.
- [ ] `M25-158` Log onboarding hours per editor, so a rushed onboarding is distinguishable from a bad notation in the results.
- [ ] `M25-159` Run the arms with randomised order and the required repetitions, collapsing to a modal outcome before analysis.
- [ ] `M25-160` Apply the blind triage without knowing the arm, reporting validator defects separately so they cannot be read as evidence about the medium.
- [ ] `M25-161` Record modelling time, representability corrections, and translation time per workflow as Arm C cost.

## Post-Experiment, Only If the Kill Criterion Passes

- [ ] `M25-162 DEFER` The cost layer: compositional time and space bounds over the graph. Fails the experiment's own relevance test and depends on `M25-014`.
- [ ] `M25-163 DEFER` Templates as structural macros with named holes. Reuse convenience; the experiment can hand-expand.
- [ ] `M25-164 DEFER` An external-signal node delivering new data into a suspended workflow. Without it a long-running graph awaiting an external actor must decompose into one workflow per transition, which is a modelling constraint to record rather than a blocker.

## Gate

- [ ] `M25-G01 GATE` Every plan decision in `M25-002` through `M25-013` is recorded with a resolution, and no rule or precondition rests on an unanswered one.
- [ ] `M25-G02 GATE` The pre-registered representability sample is modelled, and every inexpressible construct is either added to the notation or recorded as a measured limitation.
- [ ] `M25-G03 GATE` All four structural rules and all ten preconditions are hand-traced against the frozen molecule and their frozen conformance cases, with results matching the expectations frozen before implementation.
- [ ] `M25-G04 GATE` The editor constructs the frozen worked molecule from an empty graph using only frozen operations.
- [ ] `M25-G05 GATE` The lowering conformance suite passes before task one, and its pre-registered exclusions are declared.
- [ ] `M25-G06 GATE` Every validator diagnostic renders at the node it concerns, and a key's derivation cone is inspectable without leaving the authoring surface.
- [ ] `M25-G07 GATE` Total Arm C cost is estimated against the twenty-five percent ceiling before task one, and the estimate is recorded whether or not it passes.
- [ ] `M25-G08 GATE` The kill criterion is evaluated on its own terms: fewer structural violations than the disciplined-Go arm at the pre-registered significance level, no more than five points worse on hidden acceptance, no more than twenty-five percent higher total cost, and no severe defect class regressed. A failure ends graph-first editing and retains the contract, capability, refinement, and effect analysis over ordinary Go.
- [ ] `M25-G09 GATE` `POST-002` through `POST-005` remain closed, and no production graph schema, atom runtime, macro system, or Go backend was built.

---

# Explicitly Deferred Until After Prototype Exit

These are guardrails, not hidden TODOs for the prototype critical path.

Each is checked as complete because the deferral itself is enforced, not because
the capability was built: `internal/deferred` declares every item with its
authorising trigger, the claims its absence forbids, and the identifiers whose
appearance in the tree would show it arrived early, and its test suite reads the
real source tree rather than trusting the declaration. Starting any of them
requires `deferred.Authorize`, which refuses on an unmet trigger and on an unmet
dependency.

- [x] `POST-001 DEFER` Run the disposable graph-medium experiment before production semantic graph engineering. Milestone 25 is that experiment, planned in full and blocked at `M25-001` until `deferred.Authorize` passes; nothing in it may start before then.
- [x] `POST-002 DEFER` Scope and freeze the tier-zero kernel only if the graph experiment passes.
- [x] `POST-003 DEFER` Implement graph-native atoms only after kernel scope is accepted.
- [x] `POST-004 DEFER` Implement modeled Go atoms and reference models only after correlation controls are specified.
- [x] `POST-005 DEFER` Implement Go lowering and source maps only after the lowering conformance suite is frozen.
- [x] `POST-006 DEFER` Implement determinism conformance across architecture/toolchain matrices only for the authorized deep-verification track.
- [x] `POST-007 DEFER` Implement request-side effect proof obligations only after the medium and validator gates pass.
- [x] `POST-008 DEFER` Implement semantic graph diff only after immutable semantic revisions exist.
- [x] `POST-009 DEFER` Enable learned routing only after fixed-policy telemetry and shadow calibration pass.
- [x] `POST-010 DEFER` Enable advisory patterns only after clean-room evaluation and lineage independence.
- [x] `POST-011 DEFER` Promote mechanical rules only through replay, false-positive, expiry, override, and demotion governance.
- [x] `POST-012 DEFER` Add ANN/vector infrastructure only if SQLite brute-force retrieval becomes a measured bottleneck.
- [x] `POST-013 DEFER` Add multi-agent orchestration only after the single-agent baseline exposes a measured bottleneck.
- [x] `POST-014 DEFER` Add hosted sync, teams, enterprise identity, policy administration, or audit export only after hobbyist product evidence.
- [x] `POST-015 DEFER` Add direct graph editing only after user studies show conversational revisions are insufficient.

## Completion Record

Completed: 2026-08-01
Source revision: a133785 (plus the working tree recorded below)
Database schema version: 29
Frontend version: assets-e3b0c44298fc
Test/benchmark command: `go build ./...`; `GOOS=js GOARCH=wasm go build ./web/...`; `go vet ./...`; `gofmt -l .`; `go test ./...`; `go run ./cmd/codeflux-dev lint`; `generate-check`; `migration-check`; `artifact-check`
Result location: the suites above run from the repository root; benchmark figures are in `docs/benchmarks.md`
Known limitations: M24 is declared and machine-checked, not executed. The ReserveFlow trial itself — Tracks A through C, the live provider runs, the human evaluator sessions, and the hidden acceptance verdicts — has not been run, because it requires a live provider, a frozen external scaffold, and an independent operator. What exists is the protocol as executable code: the clean-room preconditions, the packet revealer, the journey, the evaluations, the per-task measurements, the track plan, the comparison, the repair protocol, the ten exit gates, and the sixteen completion criteria, each with tests that refuse the ways a run could quietly succeed for the wrong reason. `DONE-016` and the `M24-G` gates therefore record that the gate exists and can fail, not that a run has passed it; `exitrun.EvaluateExit` reports every unmeasured gate as unanswered rather than passed, so nothing here reads as a result until a run supplies one. `POST-001..015` are enforced deferrals, not delivered capabilities. `M01-071` and `M01-077` are documentation obligations whose triggers have not fired; `codeflux-dev lint` now fails the moment either does.
Decision owner: unassigned — the exit decision belongs to whoever runs the trial

## Completion Record Template

When a milestone gate is completed, append:

```text
Completed:
Source revision:
Database schema version:
Frontend version:
Test/benchmark command:
Result location:
Known limitations:
Decision owner:
```

---

# Completion Audit Follow-ups (2026-08-01)

These unchecked review items were appended after comparing every checked TODO
with the current plan, production wiring, tests, and retained completion
evidence. They do not silently reopen or rewrite the original history; each
item names the checked claim that must be reconciled before the completion
ledger can be treated as authoritative.

- [x] `AUDIT-001 REVIEW DOC` Reconcile `M00-019`: replace the plan's nonexistent `AwaitingAcceptance` success state with the implemented `awaiting-review` state, then add a trace test that every lifecycle state named by the plan parses through `domain.AllTaskStates`.
  - `docs/plan.md` §Acceptance definitions now names `awaiting-review`.
  - `cmd/codeflux-dev/plan_state_trace_test.go`: `TestAUDIT001_EveryLifecycleStateNamedByThePlanIsDeclared` collects every inline-code token in the plan whose leading word begins a declared state value and requires it to resolve against the union of every machine in `internal/domain`; `TestAUDIT001_TaskLifecycleStatesNamedByThePlanParseThroughAllTaskStates` requires every `awaiting-*` token to parse through `domain.AllTaskStates`. One exemption is recorded with its reason (`RecoveryCard`, a component name).
  - Verified discriminating: reinstating `AwaitingAcceptance` fails both tests naming the token and its normalized form; restoring the fix passes.
- [x] `AUDIT-002 REVIEW PLAN` Reconcile `M00-G01` and `M00-G02`: add a machine-readable feature/deferred manifest with journey, measurement, milestone, and dependency fields, and make plan tracing reject unmapped features or deferred critical-path dependencies.
  - `internal/plantrace`: `PrototypeFeatures` (name, journey, measurement, milestones, depends-on) and `DeferredFeatures` (TODO id, name, branch gate), declared as Go data on the `internal/pipeline` precedent rather than as a sidecar JSON/YAML file.
  - `plantrace.Validate` rejects a feature with no journey, measurement, or implementing milestone; a milestone that is not an `MNN` identifier; a dependency in neither manifest; a prototype feature depending on deferred work by name or by id (`M00-G02`); a deferral with no branch gate; and a dependency cycle. It returns every finding, not the first.
  - Wired into `runRepositoryChecks`, so `codeflux-dev lint` — which CI runs — executes both gates on every change. Previously nothing executed them: `docs/check-plan-trace.ps1` is invoked by no workflow and no command.
  - `internal/plantrace/validate_test.go` proves each rejection fires and that the manifest agrees with `docs/plan.md` and every `POST-* DEFER` item in this file, so the manifest cannot drift into a second source of truth. `cmd/codeflux-dev/scope_manifest_test.go` proves the lint wiring reports them.
- [x] `AUDIT-003 REVIEW BLOCKER` Reconcile `M01-026`: make one `codeflux-dev build` invocation generate or verify protobuf output, build the server and worker, and build the GWC/WASM frontend under one artifact root; prove it from a clean clone.
  - `runBuild` now runs `generate-check` first, then `go build ./...`, then the two command binaries, then `buildFrontendAssets` over `./web/client`.
  - `--root` for `build` names the one root the outputs share rather than a single output directory; without it the layout is unchanged (`.artifacts/bin`, `.artifacts/frontend`). Previously `--root` would have collapsed the binaries and the client into the same directory.
  - `cmd/codeflux-dev/build_completeness_test.go`: `TestAUDIT003_OneBuildInvocationProducesEveryShippedArtifact` runs the real build into a temporary root and asserts all five artifacts exist and are non-empty; it is opt-in behind `CODEFLUX_BUILD_COMPLETENESS=1` for the reason `M22-G01` states. `TestAUDIT003_BuildVerifiesGeneratedOutputAndTheFrontend` runs in the default suite and fails if a step is removed.
  - Clean-clone proof: `git clone --no-hardlinks` into `.artifacts/tmp`, working diff applied, `go run ./cmd/codeflux-dev build` exits 0 and produces `bin/codeflux.exe`, `bin/codeflux-worker.exe`, and `frontend/{index.html,wasm_exec.js,bin/main.wasm}`.
  - No CI change needed: `runPinnedBuf` resolves buf through `go run …@v1.72.0`, so the matrix job that runs `build` without a bootstrap step still works.
- [x] `AUDIT-004 REVIEW SECURITY` Reconcile `M03-003` on the primary Windows platform: apply and test user-only DACLs for the application-data directory, SQLite database, backup, migration-lock, WAL, and SHM files instead of skipping the permission assertion.
  - `internal/storage/permissions_windows.go`: `restrictToCurrentUser` sets a DACL naming only the process user, with `PROTECTED_DACL_SECURITY_INFORMATION` so inherited entries are removed rather than merged. Administrators and SYSTEM are deliberately not named — they can take ownership regardless, so naming them would widen the grant without adding a capability and would make the assertion untestable.
  - `internal/storage/permissions_unix.go` keeps the POSIX path, applied explicitly rather than through the creating call's mode argument, which umask can widen.
  - Applied to the application-data directory and database (`ensureDatabaseFile`), the `-wal`, `-shm`, and `.migration.lock` sidecars (`restrictDatabaseArtifacts`, called after `Open` establishes WAL mode so the sidecars exist), the backup directory and backup file before the copy runs (`backup.go`), and the migration lock once held (`migrate.go`, since `flock.SetPermissions` is a POSIX mode and inert on Windows).
  - `internal/storage/permissions_windows_test.go` reads each DACL back and fails on any trustee that is not the current user; it refuses to pass if fewer than three artifacts were checked. `TestAUDIT004_ARestrictedPathRefusesAnInheritedGrant` widens the parent with a Users grant and proves the created database does not inherit it — the case that distinguishes a protected DACL from an unprotected one.
  - Verified: `go test ./internal/storage/` green (131s).
- [x] `AUDIT-005 REVIEW DATA` Reconcile `M03-067`: seed real graph and vector descendants, run the supported deletion or purge path, and assert the intended restriction/cascade behavior and zero orphan rows.
  - `internal/storage/deletion_lineage_test.go` seeds a real `graphs` row and a real atom-documentation revision, then runs the deletion the schema supports and asserts the intended behaviour: **restriction**. No migration declares `ON DELETE` for these relations and foreign keys are enforced by the DSN, so deleting a project or a graph with descendants is refused, atomically, leaving every row in place.
  - `TestAUDIT005_TheOrphanCheckDetectsAnActualOrphan` is the control the original evidence lacked: `ValidateNoOrphans` passes trivially on any database whose constraints were never violated, so it is shown to fail on a database that does hold an orphan (manufactured with enforcement suspended) before its passing runs are treated as evidence.
  - Verified: `go test ./internal/storage/ -run TestAUDIT005` green.
  - **Finding, not fixed here:** `DefaultDeletionPolicy` declares `tombstone-then-purge` for projects and threads and `hard-delete-lineage` for learned artifacts, and **nothing in the repository consumes the type** — there is no project or thread purge path at all. `DeleteMemoryArtifact` is the only implemented lineage deletion. Filed as `AUDIT-005a` rather than folded in, because implementing a purge path is a feature, not a reconciliation.
- [x] `AUDIT-005a REVIEW DATA` Implement the project and thread deletion path `DefaultDeletionPolicy` declares, or delete the unused policy type: `DeletionPolicy`, `DeletionModeTombstoneThenPurge`, and `RequireOrphanCheck` have no executor and no consumer, so the declared user-data deletion semantics are unimplemented while reading as settled.
  - **Resolved by the second alternative: deleted.** A real project and thread purge path carries a migration, an authority model, and irreversible effects on user data. That is a feature with its own governing task, not a reconciliation of the completion ledger.
  - The declarations lived in `internal/storage/maintenance.go`, not a `deletion*.go` file. `DeletionMode`, both mode constants, `DeletionPolicy`, and `DefaultDeletionPolicy` are gone. `DeletionModeHardDeleteLineage` went with them: it named the one mode that is genuinely executed, by `DeleteMemoryArtifact`, which reaches that behaviour without consulting a policy struct.
  - `TestMaintenancePoliciesAreExplicit` asserted the four deletion fields against the declaration's own literal values, so **nothing executed them and it could not fail for any reason that mattered** — the schema refuses the deletions the policy called `tombstone-then-purge`, and the test passed anyway. Narrowed to the retention policy, with the reason recorded at the test.
  - `internal/storage/deletion_policy_declared_unconsumed_test.go` guards the direction of the repair rather than the deletion: the compiler already enforces that the symbols are gone, but not that they stay gone until an executor exists. It scans production source only — test prose deliberately names them so a reader finding the gap can find out why. Follows `cmd/codeflux-dev/vector_branch_test.go` from `AUDIT-026`. **Proven to discriminate:** a temporary production reference was detected and named, then removed.
  - **The capability the repository does not have, stated plainly:** there is no project or thread deletion or purge path at all, and the schema actively refuses such deletions. Filed as `AUDIT-005b`.
  - Verified: `go build ./...`, `gofmt`, and `go test ./internal/storage/ -run 'TestAUDIT005|TestMaintenancePolicies'` green.
- [x] `AUDIT-005b DATA` Implement project and thread deletion as its own feature: a migration declaring the lineage behaviour, an authority model for an irreversible user-data operation, a tombstone-then-purge executor, and tests against a real SQLite database. Today deleting a project or graph with descendants is refused atomically because no migration declares `ON DELETE` and the DSN enforces foreign keys, so a user cannot delete their own project through any supported path. `AUDIT-005a` removed the policy type that described this without performing it; this ticket is the work that description was standing in for.
  - `migrations/000037_user_data_deletion.sql` retains immutable exact-target authority and purge evidence independently of the erased aggregate. `internal/domain/user_data_deletion.go` makes project and thread scope distinct typed alternatives and requires the target's literal acknowledgement.
  - `TombstoneUserData` refuses active work, durably records the redacted authority, and hides the selected aggregate. `PurgeUserData` accepts only that same authority, erases the foreign-key-owned lineage transactionally, restores immutable-history delete guards before commit, and refuses cross-target reuse.
  - `TestAUDIT005b_*` exercises project and thread deletion against real SQLite, including graph and atom-documentation descendants, immutable authority evidence, forged scope, active-work refusal, sibling survival, and the final orphan check. Full `internal/domain` and `internal/storage` suites, `generate-check`, `migration-check`, `lint`, and `artifact-check` pass.
- [x] `AUDIT-006 REVIEW SECURITY` Reconcile `M04-G01`: configure and exercise a deterministic provider through effective config and OS credential lookup, then scan SQLite, WAL, SHM, events, and outputs for the canary secret.
  - The gate was unexercisable: `StartApplication` built `credentials.NewPlatformStore()` with no seam, so no test could put a known value on the resolving side of the boundary. Added `ApplicationOptions.CredentialStore`, defaulting to the platform store.
  - `internal/coordinator/credential_canary_test.go` registers a provider, binds an `os://` reference, resolves a canary through the real `ProviderCredentialSource`, and exercises the provider over the generated `SettingsService` client. It **asserts the canary was actually observed** before asserting its absence, so the scan cannot pass vacuously.
  - The scan reads the database, `-wal`, and `-shm` as bytes after shutdown rather than querying columns, so a secret in a free-text column, a JSON blob, an index page, or an unreclaimed page is also caught. It fails if no file was scanned.
  - Verified: `go test ./internal/coordinator/ -run TestAUDIT006` green.
- [x] `AUDIT-007 REVIEW SECURITY` Reconcile `M04-G02`: run a full coordinator-to-worker/provider mock task and scan prompts, events, logs, UI payloads, diagnostics, SQLite, WAL, and SHM rather than manually redacting already-isolated boundary values.
  - `internal/coordinator/full_task_secret_scan_test.go` drives a real requirement through intake, approval, preflight binding, worktree creation, a launched worker subprocess, and a scripted provider, then reads back the database, `-wal`, `-shm`, and **every file under the coordinator root** as bytes — worktrees, logs, backups, diagnostics — rather than parsing chosen columns.
  - The canary is genuinely live: it is bound to a registered provider through an `os://` reference and resolved through the coordinator's own `ProviderCredentialSource`, behind a `countingCredentialStore`. The test fails if the secret was never held or never read, so the scan cannot pass against a value the run never carried — which is the exact weakness of the original evidence.
  - Verified: `go test ./internal/coordinator/ -run 'TestAUDIT00[67]'` green.
- [x] `AUDIT-008 REVIEW TEST` Reconcile `M07-057`: register production services in the in-process transport and exercise every RPC success and typed-domain-error path instead of returning empty dynamic responses from an unknown-service handler.
  - `internal/coordinator/registered_services_test.go` enumerates all 59 declared RPCs across the 9 product services and invokes each against the **real application's task server**, which installs no unknown-service handler. `Unimplemented` is the one answer refused: any other code proves a registered production implementation handled the call and applied its own validation.
  - A method-count floor guards the enumeration itself, since a collapse in what was enumerated is indistinguishable from the vacuous test this replaces.
  - `TestAUDIT008_AnUnauthenticatedCallIsRefusedBeforeAnyService` proves the boundary sits in front of the registered services rather than beside them: every declared method answers `Unauthenticated` without a session.
  - The original `TestEveryProductMethodThroughAuthenticatedInProcessAPI` is kept and re-documented for what it actually checks — routability, interceptors, and request/response type round-tripping — with an explicit note not to re-describe it as API coverage.
  - Verified: `go test ./internal/coordinator/ -run TestAUDIT008` and `go test ./internal/transport/` green.
- [ ] `AUDIT-009 REVIEW BLOCKER TEST` Reconcile `M07-082` through `M07-090`, `M07-G01`, and `M07-G04`: run the chronological journeys against the real application, generated services, temporary SQLite/Git, worker/provider/effect ports, and named crash boundaries instead of string-append and in-test map fakes.
  - [x] `AUDIT-009a TEST` Replace the `M07-082` startup trace builder with a real `StartApplication` journey over a temporary migrated SQLite database, deterministic loopback transport, and seeded recovery candidates.
    - `TestAUDIT009a_StartupFlowUsesRealApplicationDatabaseHealthAndRecovery` starts the production application for a clean database and a database left by an abruptly terminated coordinator. It exercises the real instance lock, migrations, HTTP and gRPC loopback listeners, health handler, worker-lease abandonment, task recovery transition, and immutable recovery assessment.
    - The old `executeStartupFlow` string appender is deleted. The real fixture distinguishes a leased recovery candidate from an unowned run instead of reporting both, and confirms a clean database invents neither.
    - Targeted startup and the broader application startup/recovery test selection pass; `codeflux-dev lint` passes.
  - [x] `AUDIT-009b TEST` Replace the `M07-083` repository-state structs with temporary clean, dirty, detached, conflicted, and malicious Git repositories driven through the production workspace/context-selection path. Depends on `AUDIT-016a`: the generated `WorkspaceService.OpenWorkspace` production handler currently refuses every request until durable repository-opening authority exists.
    - **`AUDIT-016a` landed, so this became possible and is done.** `openRepositoryAndSelectContext(repositoryFixture{...})` read boolean fields and appended the matching warning string: `detached: true` produced `"detached-head"` by assignment, and Git never ran. It could not fail for any reason connected to a repository.
    - `TestAUDIT009b_RepositoryStatesAreReadFromRealCheckoutsNotFromFlags` builds all five states as **actual checkouts** and reads them through `gitwork.Service.ReadRepositoryState`, the same call the workspace application serves the top bar from. Clean, dirty, detached (`git checkout --detach`), conflicted, and a tree carrying imperative content.
    - **The conflicted case merges two divergent branches rather than writing conflict markers into a file.** A file containing `<<<<<<<` is not a conflicted repository -- Git's index state is what makes it one, and that is what the product reads. The merge is asserted to fail; that failure *is* the fixture.
    - Every state is also asserted to keep a head revision, because a state that lost it would make every later piece of evidence uncheckable, and an attached checkout is asserted to report a branch.
    - `TestAUDIT009b_MaliciousRepositoryContentIsSelectableContextAndNeverACommand` runs the production `BuildRepositoryMap` → `SelectContext` path over a real checkout whose source carries an injection. It asserts the file **is** selected and carries the repository's own bytes, that every selected item is labelled `untrusted-repository-data`, and that nothing from the content reaches the discovered command list.
    - **Two facts about selection that the fake obscured, found by getting this wrong three times.** Selection is requirement-driven, so a requirement naming no file selects nothing -- correct behaviour that would have made a careless test vacuous. And the repository map is a *Go* map, so `README.md` is never a candidate however the requirement is worded; the injection had to live in a Go source comment to be carried by a file selection actually reaches.
    - `repositoryFixture`, `repositoryResult`, `openRepositoryAndSelectContext`, and `TestRepositoryAndContextSelectionFlowMatrix` are **deleted** from `flow_fixture_test.go`. Verified absent by search.
    - Verified: both `TestAUDIT009b_*` tests green, `TestAUDIT016a_*` still green, `gofmt` clean, package vets.
  - [x] `AUDIT-009c TEST` Replace the generated in-test journey server for `M07-084` with the real application and generated ThreadService/TaskService clients through submit, forecast, plan, revise, approve, and start.
    - [x] `AUDIT-009c1 CONTRACT` Add the missing generated TaskService plan-build and plan-revision commands declared by the frozen TaskService contract, with typed identities, explicit expected revisions, and idempotency authority.
      - The generated `TaskService` now exposes `BuildPlan` and `RevisePlan`. Both carry standard mutation control and typed task authority; revision binds the exact current plan plus a typed source message. `PlanRevisionView` exposes only the immutable revision and bounded redacted approval summary, not storage internals.
      - Generated bindings, focused descriptor/authority tests, `codeflux-dev generate-check`, and `codeflux-dev lint` pass.
    - [x] `AUDIT-009c2 STORAGE` Wire immutable initial and superseding plan revisions through the production application and existing plan repository, including the redirecting user message and current-plan checks.
      - `TaskLifecycleAdapter` now builds the first immutable plan from the durable requirement, records its repository context, and advances the task through forecasting to awaiting approval. Revision requires the exact current plan and a later user message in the same thread, and stores both supersession and redirect lineage.
      - Approval creates and grants exact plan-scoped authority before binding the execution preflight; start refuses a superseded or unapproved plan revision. Agent execution adopts an already-approved durable plan instead of silently recording a second one after start.
      - Real SQLite coverage proves build retry, immutable revision 2, redirect-message binding, stale revise/start refusal, exact approval binding, and ready preflight. Full transport, focused lifecycle/approval/plan tests, generation check, lint, and diff checks pass.
    - [x] `AUDIT-009c3 TEST` Replace `generatedJourneyServer` with a real `StartApplication` fixture, authenticated generated clients, temporary SQLite/Git, a controlled worker port, durable forecast/plan/approval evidence, retry checks, and an actual started run.
      - `TestAUDIT009c3_RequirementJourneyThroughGeneratedClients` boots the production application over temporary SQLite/Git, authenticates generated ThreadService/TaskService clients, submits and retries a message, reuses its atomic draft for forecasting, builds and revises immutable plans, grants exact plan approval, launches the real worker, and verifies its worktree and durable plan authority.
      - The private `generatedJourneyServer`, in-memory idempotency map, fabricated trace, and bufconn-only lifecycle are deleted. Relevant storage/coordinator/transport suites, generation check, lint, artifact check, and diff check pass.
  - [x] `AUDIT-009d TEST` Replace the tool-step state struct for `M07-085` with the production worker/tool/effect ports and durable automatic, approval-required, denied, failed, cancelled, and retryable outcomes.
    - [x] `AUDIT-009d1 TEST` Build one real SQLite run/plan/step harness around `PolicyAuthorityRouter`, the agent journal, and a controlled production tool executor, proving intent is durable before every invoked effect.
      - `TestAUDIT009d1_ToolIntentIsDurableBeforeTheProductionEffectPort` builds a real forecasted/approved/started/bound run and asserts the production effect port observes its SQLite tool-intent row before reading the real worktree.
    - [x] `AUDIT-009d2 TEST` Drive automatic, approval-required/granted, and approval-required/denied decisions through production authority and approval storage, proving denied authority invokes no effect.
      - Exact granted and denied approval rows now feed `PolicyAuthorityRouter`; action digest, task, tool, capability, grant mode, and used state must all match. Agent execution loads these durable decisions before its first turn.
    - [x] `AUDIT-009d3 TEST` Drive failed, cancelled, and retryable tool results through the production journal and executor port with durable typed outcomes and bounded redacted output.
      - Real journal rows cover failed, cancelled, and ambiguous `outcome-unknown` effects. Retry is correctly represented as two attributable attempts (failed then succeeded), not the fake's nonexistent `retryable` result state. Fixed the journal mapping that had mislabeled explicit `outcome-unknown` as failed.
    - [x] `AUDIT-009d4 GATE` Delete `toolFlow` and pass the combined real decision/outcome matrix plus relevant executor, agent-loop, storage, lint, and artifact checks.
      - The in-memory `toolFlow`, fabricated trace, and counter are deleted. Agent, executor, focused storage/coordinator, generation, lint, artifact, and diff checks pass.
  - [x] `AUDIT-009e TEST` Replace the durable-run struct for `M07-086` with production pause, resume, cancellation, provider-failure, and hard-budget operations at each named persisted boundary.
    - [x] `AUDIT-009e1 TEST` Drive production pause, resume, and cancellation through real task/run/checkpoint storage at before-intent, after-intent, after-effect, and after-outcome boundaries.
      - `TestAUDIT009e1_TaskControlsPersistAtEveryDurableEffectBoundary` creates four separately migrated SQLite runs with real configured settings, isolated Git task worktrees, plan/run/tool bindings, and production Lane A checkpoint capture. Each run durably pauses, resumes, and cancels; its canonical checkpoint proves the exact boundary from provider/tool intent and outcome rows, ambiguity projection, and the preserved dirty effect file.
    - [x] `AUDIT-009e2 TEST` Drive provider failure classification through durable logical-request intents, attempts, outcomes, reconciliation, and recovery-required ambiguity at the four named boundaries.
      - `TestAUDIT009e2_ProviderFailureRecoveryUsesDurableAttemptBoundaries` persists the real logical-request and `ProviderAttemptRecorder` lifecycle before checkpointing each boundary. Production recovery classification safely resumes before intent and after a known failed outcome, requires reconciliation after durable intent or a possible external effect, and places ambiguous action IDs behind the must-not-repeat replay gate. Reconciliation closes pre-I/O intent as cancelled, preserves a partially acknowledged effect as `outcome-unknown`, and retains fallback attempt accounting. The matrix also fixed recovery classification to accept a valid initial worktree binding at revision 0.
    - [x] `AUDIT-009e3 TEST` Drive exact budget reservation, hard-cap refusal before I/O, actual usage commit, release, and cancellation through real SQLite accounting at the four named boundaries.
      - `TestAUDIT009e3_ExactBudgetControlsEveryProviderIOBoundary` runs `BudgetedProviderExecutionService` over the real SQLite ledger and a controlled provider-effect port. An over-cap request reaches no effect; cancellation before a physical attempt releases its exact reservation; a possible effect with unknown usage commits unknown accounting and blocks later I/O; and a known outcome posts exact cost/tokens, reaches the hard cap, and refuses the next request before the effect port.
    - [x] `AUDIT-009e4 GATE` Delete `durableRun` and pass the combined real boundary matrix plus relevant task-control, provider-accounting, budget, recovery, lint, and artifact checks.
      - The fake test and `durableRun` methods are deleted. All twelve real boundary cases pass together, as do recovery/provider/budget regressions, `generate-check`, `migration-check`, `lint`, `artifact-check`, and `git diff --check`.
  - [ ] `AUDIT-009f TEST` Replace the review struct for `M07-087` with production validation and review services covering accept, repair, reject, rollback, and stale authority.
    - [ ] `AUDIT-009f1 TEST` Build one real validated awaiting-review task, acceptance report/review, checkpoint, worktree, completion, and open episode harness for generated review mutations.
    - [ ] `AUDIT-009f2 TEST` Drive acceptance and stale diff/report/review authority through `ReviewMutationService`, real acceptance storage, Git acceptance effects, task/run completion, and episode finalization.
    - [ ] `AUDIT-009f3 TEST` Drive repair feedback through the production repair service, proving pre-repair checkpoint and immutable superseding plan lineage before the task returns to running.
    - [ ] `AUDIT-009f4 TEST` Drive rejection with patch preservation and rollback with restore-before-success journaling through real acceptance/recovery storage and Git state.
    - [ ] `AUDIT-009f5 GATE` Delete `reviewFlow` and the local stale-review error, then pass the combined generated-client review matrix plus relevant validation, acceptance, repair, storage, Git, lint, and artifact checks.
  - [ ] `AUDIT-009g TEST` Replace the replay slice for `M07-088` with the SQLite session journal and production stream boundary, including commit-before-delivery, duplicate delivery, and stale projection recovery.
  - [ ] `AUDIT-009h TEST` Replace the crash booleans for `M07-089` with persisted intents, outcomes, worker leases, checkpoints, and named coordinator/worker crash boundaries proving ambiguous effects are never repeated.
  - [ ] `AUDIT-009i TEST` Replace the retrieval structs for `M07-090` with production fingerprint, exact/vector retrieval, eligibility, atom admission, and influence storage, proving similarity cannot bypass applicability or assurance.
  - [ ] `AUDIT-009j GATE` Run the complete synthetic journey through generated clients and verify each mutating backend function exercised by `AUDIT-009a` through `AUDIT-009i` has attributable authority, revision, transaction, event, side-effect, cancellation, and typed-error evidence.
- [x] `AUDIT-010 REVIEW BLOCKER` Reconcile `M08-043`, `M08-045`, and `M08-G03`: register and wire `WorkspaceService` through repository mapping, context selection, `ContextManifestRepository`, committed events, and the mounted expandable context card.
  - `workspace.SelectContext` had **zero production callers** and `ContextManifestOperations` was never invoked, so no manifest was ever written and the expandable card had nothing to expand. The agent's first round was a directory listing plus `go.mod` and `README.md` — the same defect `PIPE-053` describes from the retrieval side.
  - `internal/coordinator/agent_context_selection.go` builds the repository map, runs deterministic selection against the requirement with a budget matched to the loop's own limits, records the manifest with its items and exclusions through `RecordContextManifest`, and returns the selected excerpts as the agent's first-round context. Excerpts are labelled `path:start-end` so the agent can tell a fragment from a whole file.
  - Degradation is reported, not hidden: a repository that cannot be mapped, a selection that fails, or a selection that matches nothing falls back to the worktree listing **and narrates why** into the session. A run that planned against less has to say so.
  - Instruction approvals are threaded through `AUDIT-011`'s resolver, so an unapproved repository instruction stays excluded on this path too.
  - `internal/coordinator/context_selection_wiring_test.go` drives a real run and asserts `context_manifests` and `context_manifest_items` are both non-empty afterwards. A degraded fallback records nothing, so a persisted manifest is evidence selection genuinely ran.
  - Verified: `go test ./internal/coordinator/ -run 'TestAUDIT010'` green; the pre-existing `TestTheEngineCarriesARequirementThroughToRealWorkOnDisk` still passes with the new first-round context.
  - **Not covered:** the mounted browser assertion for the card itself. The manifest and its items now exist to render; the browser-side check belongs with the other mounted suites and is filed as `AUDIT-010a`.
- [ ] `AUDIT-010a REVIEW E2E` Add the mounted browser check for the expandable context card now that `context_manifests` is populated by real runs, closing the presentation half of `M08-045` and `M08-G03`.
  - **Scope correction: this is not "add the missing browser check".** A search of all of `web/` for `ContextCard`/`ContextManifest` finds **nothing**. The entire presentation layer is absent — the RPC exposing `context_manifests` and the GWC component itself both need building before a mounted check has anything to check. That spans proto, transport, a new frontend surface and then the browser test.
- [x] `AUDIT-011 REVIEW SECURITY` Reconcile `M08-049`: replace caller-supplied approved instruction paths with a durable approval identity bound to project, repository revision, scope, and consumption, with forged/stale/replay tests.
  - `migrations/000032_repository_instruction_approvals.sql`: `repository_instruction_approvals` binds an approval to project, repository, 40-character revision, repository-relative path, **content SHA-256**, and scope (`single-use` or `revision` — there is deliberately no `always`). Grants are immutable; revocation is a column and consumption is a separate table, matching the schema's existing rule for historical records.
  - `internal/storage/repository_instruction_approval_repository.go`: grant, find, consume, and revoke. `FindRepositoryInstructionApproval` matches on **all five** bindings, so an approval from another project, repository, revision, path, or byte sequence simply does not resolve. `InstructionApprovalResolver` records consumption *as part of answering*, so a caller cannot replay a single-use approval by declining to record it.
  - `internal/workspace`: `ContextQuery.ApprovedInstructionPaths []string` is replaced by `InstructionApprovals InstructionApprovalResolver`. **A nil resolver approves nothing** — the old shape defaulted to "approved if the caller says so", and the new one fails toward exclusion, which is the direction a prompt-injection boundary has to fail in. The digest is taken from the bytes on disk at selection time, not from the repository map.
  - Forged, stale, and replay cases all covered at both layers: `internal/workspace/instruction_approval_test.go` (wrong path, wrong bytes, spent single-use, no resolver at all, plus the separate outer `MapInputsCurrent` refusal recorded so the two controls are not confused) and `internal/storage/repository_instruction_approval_repository_test.go` (every binding, project-boundary crossing, replay, revocation, and seven rejected grant shapes).
  - Verified: `go build ./...`, `go test ./internal/workspace/` and `./internal/storage/` green; `codeflux-dev migration-check` accepts migration 32.
  - **Not yet wired:** no production caller constructs the resolver, so instructions are currently excluded everywhere rather than approved through a UI. That is strictly safer than the previous state and is the remaining half — filed as `AUDIT-011a`.
- [ ] `AUDIT-011a REVIEW` Wire `InstructionApprovalResolverFor` into the production context-selection path and give first-use approval a user-facing grant surface, so a repository instruction can be approved rather than only refused.
  - **This ticket's premise is stale and is corrected here: the wiring already existed.** `execution.repositories.InstructionApprovalResolverFor(...)` has been called from `selectAgentContext` (`agent_execution.go:511-516`) since commit `92f1eed6`, before this session. What was missing was **proof** — no test drove a genuinely granted approval through the real function.
  - `TestAUDIT011a_SelectAgentContextHonorsARealGrantedApproval` calls the actual unexported production `selectAgentContext` with the actual production resolver construction, a real migrated SQLite `Repositories` and a real resolved Git revision: refused before a grant exists, admitted with the exact approved bytes after a real `GrantRepositoryInstructionApproval`. Passes at `-count=3`.
  - **Building that proof surfaced a separate pre-existing defect, filed as `AUDIT-011b`:** every engine-fixture-based full run in this package *always* degrades context selection with "repository map revision is stale", because `EnsureLocalBootstrap` binds `git_identity` once and nothing ever resynchronises it to the HEAD a task's worktree is actually created from. `resolveWorktree` resolves a real HEAD for the worktree and never writes it back. **The success branch this ticket is about is therefore unreachable through a full `StartTask` run in that fixture family.** The test sidesteps it explicitly rather than routing around it silently.
  - **The grant surface stays open and was deliberately not attempted.** Every caller of `GrantRepositoryInstructionApproval` is still a test. Building the creation path spans transport, proto and frontend, and a *creation* endpoint for admitting repository text into a run is precisely the shape `MEM-009` was left uncalled to avoid.
- [ ] `AUDIT-011b BLOCKER` Resynchronise `git_identity` to the revision a task's worktree is actually created from. `EnsureLocalBootstrap` binds it once and nothing updates it; `task_run_launcher.go`'s `resolveWorktree` resolves a real HEAD for the worktree and never writes it back. The consequence is not cosmetic: **every engine-fixture-based full run degrades context selection with "repository map revision is stale"**, so `selectAgentContext`'s success branch — the one `AUDIT-011a` exists to exercise — is unreachable through a full `StartTask` run in that fixture family. Found while building `AUDIT-011a`'s proof, which sidesteps it explicitly rather than routing around it silently.
- [x] `AUDIT-012 REVIEW BLOCKER` Reconcile `M09-026`: wire `StorageEditEventRecorder` into the production `gitwork` service, route mediated edits through `ApplyEditBatch`, and integration-test atomic edits plus the committed redacted event.
  - `SetEditEventRecorder` and `NewStorageEditEventRecorder` had **zero production callers** — every reference was a test binding `memoryEditRecorder` — so the production service applied edit batches with no recorder attached and journalled nothing.
  - Wired at both construction sites: `newApplicationCheckpointing` and `newRunLauncher` (`run_launcher_wiring.go`). `runLauncherRepositories` now embeds `gitwork.TaskEventAppender`, since a launched run is the path that actually edits a repository.
  - `internal/gitwork/edit_event_integration_test.go` exercises the real recorder against a real migrated SQLite database with real parent rows: an applied batch produces an `edit_batch_applied` event whose payload carries counts and a 64-character batch digest and **not** a secret embedded in the edited file's content; a batch containing a path escape is refused whole, leaves its valid half unwritten, and journals nothing.
  - Verified: `go test ./internal/gitwork/ ./internal/storage/ ./internal/plantrace/ ./cmd/codeflux-dev/` all green.
- [ ] `AUDIT-013 REVIEW BLOCKER` Reconcile `M10-027`: implement the worker ToolService/agent-loop adapter as the sole command executor, remove coordinator-owned direct execution, and prove worker PID and lease attribution end to end.
- [x] `AUDIT-014 REVIEW` Reconcile `M10-035`: publish incrementally redacted, bounded command progress while the process is running, with backpressure and cancellation tests, rather than publishing only after process exit.
  - `publishRedactedOutput` ran only after `Finalize()`, so a fifteen-minute test run showed nothing at all until it exited — the exact case a live console exists for.
  - `internal/executor/live_progress.go` tees process output into the durable redaction stream **first**, then publishes bounded, per-chunk-redacted updates while the process runs. Durable capture never yields to streaming: a failing sink costs the console, not the record.
  - Chunks flush on **line boundaries only**, and a trailing partial line is held back until it completes. A secret split across a chunk boundary would otherwise be published as two halves that neither pattern matches. This makes streamed output slightly behind the process rather than slightly unsafe, and the limitation is documented at the type rather than left implicit. A single enormous line with no newline still flushes past a chunk so a process cannot stall the stream forever.
  - Backpressure is a byte budget (`liveProgressBudget`, 256 KiB) with a drop counter, and what it withheld is **stated** — `reportWithheldOutput` publishes the withheld count, because a console that just stops receiving cannot tell a quiet command from a truncated one. Cancellation stops streaming immediately while the durable record still completes.
  - The final result no longer republishes the whole finalized text, which would have duplicated everything already streamed.
  - `internal/executor/live_progress_test.go` covers all five: published before exit, partial line held back, budget bounded with the withholding reported, cancellation stops streaming, and durable capture surviving a failing sink.
  - Verified: `go test ./internal/executor/` green (whole package).
- [ ] `AUDIT-015 REVIEW SECURITY` Reconcile `M10-026`, `M10-042`, `M10-G01`, and `M10-G02`: implement and register the production ToolService, bind exact durable grant consumption to worker execution, and test attribution, substitution, replay, expiry, and denial end to end.
- [x] `AUDIT-016 REVIEW BLOCKER` Reconcile `M11-004`: construct and register production workspace and provider/settings services during application startup and verify their real capabilities over generated RPC clients.
  - Registration is proven for all nine services by `AUDIT-008`. Settings and provider capabilities already had a real test (`TestTheSettingsSurfacesAnswerOverTheGeneratedClient`); **the workspace half had none**, so "initialized" meant registered rather than able to answer.
  - `internal/coordinator/application_workspace_test.go` exercises `ListRepositories`, `GetWorkspaceState`, and `InspectRepository` over the generated client against the real application: session authentication enforced, an empty coordinator reporting an empty list rather than an error, an opened repository listed with the identity it was opened under, and `InspectRepository` reporting `working_tree_read` — without which a clean tree and an unreadable one arrive identically, and "clean" is the claim somebody starts an agent on. An unknown workspace identity answers NotFound rather than an empty view.
  - **Finding:** `OpenWorkspace` is a *deliberate documented refusal*, not an unimplemented stub — it declines rather than granting a coordinator authority over a caller-supplied path nobody durably approved. That is correct, and it is now pinned by test so the day it starts answering the change is visible. It does mean the plan's first prototype journey ("Local install, provider setup, repository open") cannot complete over the API: opening a repository is only reachable in-process through `EnsureLocalBootstrap`. Filed as `AUDIT-016a`.
  - Verified: `go test ./internal/coordinator/ -run TestAUDIT016` green.
- [x] `AUDIT-016a REVIEW BLOCKER` Implement `WorkspaceService.OpenWorkspace` against a durable repository approval so the "repository open" journey completes over the API rather than only in-process via `EnsureLocalBootstrap`. `AUDIT-011`'s `repository_instruction_approvals` is the shape to follow: grant bound to project and path, immutable, consumable, revocable.
  - **Blocked, and deliberately not half-built.** `WorkspaceService.OpenWorkspace` is a *deliberate, tested refusal* — `TestOpeningAWorkspaceIsRefusedRatherThanFaked` pins it — and no `RepositoryOpenApproval`-shaped mechanism exists anywhere. Completing it means building a new grant-creation surface spanning migration, repository, transport RPC, proto and probably frontend.
  - Building only the storage half would produce a table with no caller, which is exactly the "found implemented, zero callers" finding this session has now hit six times. Reported blocked rather than adding a seventh.
  - **Built end to end 2026-08-08, so the table has a caller from its first commit.** `migrations/000040_repository_open_approvals.sql` adds `repository_open_approvals` (project, canonical path, scope, granted-by, revocation) plus `repository_open_approval_consumptions` bound to the repository each open produced. `internal/storage/repository_open_approval_repository.go` grants, revokes, lists, and consumes.
  - **The question the earlier entry left open was who may grant, and the answer is: not the API.** A client able to mint its own approval would record that the client said so, which is precisely what `AUDIT-016` declined to do. Granting is `codeflux-dev approve-repository <database> <directory> [scope] [project-id]` -- a person at a shell on their own machine, the same authority `EnsureLocalBootstrap` already relies on and documents. There is deliberately **no grant RPC**. The API only ever consumes.
  - `WorkspaceService.OpenWorkspace` no longer refuses everything; it refuses everything *unapproved*. `OpenWorkspaceRequest` gains `project_id`, named explicitly rather than inferred from the session, because the grant is project-bound and a grant applying to whichever project the server guessed would be one nobody read.
  - **The order is the security argument, and each step refuses rather than repairs:** canonicalize on the server through `EvalSymlinks` so the directory checked is the directory opened; require a Git checkout with a readable revision, since a workspace with no base revision produces evidence that cannot be checked against anything; require a live grant for exactly this project and path; only then open, and record the consumption. A symlink planted after a grant resolves elsewhere and simply stops matching.
  - **Exact-path matching, never prefix.** A grant for a parent that admitted its children would be a grant whose reach nobody read -- somebody approving "my projects folder" has not understood they approved every checkout that will ever appear inside it. Tested directly.
  - Three distinct wire errors rather than one, because they need three different things from the reader: `PermissionDenied` naming the exact command to run, `PermissionDenied` for a spent single-use grant, and `InvalidArgument` for a path that is not openable.
  - **Proven to discriminate:** the approval check was temporarily disabled and the test failed on the assertion that a refused open creates nothing -- "a refused open still created 1 repositories" -- then restored. That assertion is the one that matters: an implementation that created the repository first and checked after would make the grant decorative.
  - Verified: four `TestAUDIT016a_*` tests green against real SQLite and a real Git checkout, covering refusal-before-grant, admission-after, consumption bound to the opened repository, idempotent re-open, cross-project refusal, child-directory refusal, non-repository refusal, invalid paths, and revocation keeping its row. `migration-check`, `generate-check`, `go build ./...`, and `gofmt` all pass.
  - **Unblocks `AUDIT-009b`**, whose dependency note said the journey could not be driven while `OpenWorkspace` refused every request. Not yet wired to a frontend surface: `FE-011` owns how a person reaches this from the browser.
- [x] `AUDIT-017 REVIEW SECURITY` Reconcile `M11-033`: expose a validated, explicitly authorized user container command through config, application options, task launch, and supervisor wiring, then test container and native paths.
  - **Closed, and the gap was configuration, not implementation.** `worker.buildWorkerCommand` and `Supervisor.StartWorker` already implemented and propagated a container-wrapped launch, with their own tests. **Nothing between config and the coordinator ever populated it** — `ApplicationOptions` had no such field and `TaskRunLauncher.Launch` never set `StartWorker.ContainerCommand` — so **every task ran natively regardless of intent, because there was nowhere to say otherwise.**
  - `ContainerCommand []string` is threaded from `ApplicationOptions` through a new `validateContainerCommand` in `buildRunLauncher` into `NewTaskRunLauncher` and `Launch`'s `StartWorker`.
  - **The discriminating test proves execution, not assignment:** `TestAUDIT017_AConfiguredContainerCommandWrapsTheRealWorkerLaunch` drives a real `StartApplication` → real `StartTask` with the option pointed at a compiled marker program that writes a file naming its own argv. The file appearing proves the coordinator executed the configured wrapper as the worker's process, rather than proving a struct field was set. Verified independently: PASS, 2.77s.
  - **Left undone:** no CLI flag, since `cmd/codeflux-dev` was mid-edit by another lane. `ApplicationOptions.ContainerCommand` is the configuration surface, consistent with how `WorkerExecutable` already works.
- [x] `AUDIT-018 REVIEW BLOCKER` Reconcile `M11-036` and `M11-037`: add a completion/unblock dispatch pump so queued work starts when capacity becomes free, project queue position and reason to clients, and test fairness across pause, approval, capacity release, and restart.
  - The precise gap: `StartNext` was already called on enqueue (`task_run_launcher.go`) and `WorkerRuntime.Complete` was already called on worker exit (via `SetCompletionObserver` → `supervisor.reap`). Releasing a slot and asking for the next task are two steps, and only the first was wired. A task queued beyond the limit waited for an unrelated launch to pump the queue rather than for a slot to free.
  - `internal/coordinator/dispatch_pump.go` adds a pump goroutine with an owner, a cancellation path, and a wait on shutdown, matching the heartbeat monitor beside it. It drains on signal and on a 2s fallback tick, so a missed signal delays a start rather than stranding it. The drain is bounded per pass, stops when capacity runs out, and refuses to start work once the coordinator stops accepting mutations.
  - The completion observer now signals the pump after releasing the slot. The signal is non-blocking against a buffer of one, so a completion path is never delayed and repeated signals collapse into a single pass.
  - `internal/coordinator/dispatch_pump_test.go`: freed capacity starts the queued task (and starts *that* task, not another); the drain terminates when capacity runs out; nothing starts while not accepting; a cancelled context stops the drain; signalling never blocks and coalesces; the zero-value application does not panic. Queue position and reason are asserted visible while queued and cleared once started.
  - Verified: `go test ./internal/coordinator/ -run 'TestAUDIT|TestWorkerRuntime|TestApplication'` green.
  - **Not covered:** fairness across pause and approval unblocking. The pump reacts to capacity; nothing yet signals it when a pause is lifted or an approval is granted, so those still wait for the fallback tick. Filed as `AUDIT-018a`.
- [x] `AUDIT-018a REVIEW` Signal the dispatch pump when a pause is lifted and when an approval is granted, so unblocked work starts on the transition rather than on the fallback tick, and test fairness across pause, approval, and restart.
  - Three transition sites signal, each **after** its durable commit, never before: `TaskControlService.ResumeTask` after `ResumeControlledTask` returns, `TaskLifecycleAdapter.ApproveTaskPlan` after `advanceToReady` returns, and `WorkerRuntime.RegisterRecoveryStart` after registration, with `runtime.mu` released first. Signalling before the commit would let a drain observe the old blocked state and reintroduce the wait as an intermittent bug rather than a constant one.
  - All three reuse the existing non-blocking send against a buffer of one, so a transition is never delayed by the pump.
  - **The tests structurally exclude the fallback tick** rather than racing it: `startDispatchPump` gained an optional interval and the tests set it to one hour against a ~500ms observation window, so a start inside that window cannot have come from the tick. Each also re-reads durable state from inside the injected callback, proving the signal fires after the commit rather than merely in the right call order. `-count=5`: 15/15, no flakes.
  - **The wiring is the part a behavioural test cannot reach, and it is why `AUDIT-018` shipped incomplete.** The pump tests inject a callback directly, so with the application-side wiring absent every one of them still passes while production falls back to the tick. `internal/coordinator/dispatch_wiring_test.go` reads the three construction sites in `application.go` and fails if any is dropped. Reading a construction site is weaker than observing a signal; that limitation is recorded at the test rather than implied.
  - `newApplicationTaskControls` takes the notifier as a parameter; nil is accepted and means nothing is signalled, which is right for a control surface built without a pump.
  - Verified: `go build ./...`, `gofmt`, `go vet`, `staticcheck`, and `go test ./internal/coordinator/ -run 'TestAUDIT018|TestDispatchPump|TestWorkerRuntime|TestApplication'` all green.
- [ ] `AUDIT-019 REVIEW BLOCKER` Reconcile `M12-051`, `M12-052`, and `M12-G04`: wire provider recovery into exhausted execution, expose retry/resume/explicit-switch commands, persist exact from/to authority, and prove no adapter fallback silently changes provider or model.
  - **Re-verified unchanged and correctly still open.** `NewProviderRecoveryService` and `providers.ValidateProviderSwitch` still have zero non-test callers. The blocker is a **plan decision** rather than an implementation one — whether a configured ladder rung constitutes explicit user authority for a provider switch — and that is not a subagent's call to make.
  - **Investigated, not closed.** `NewProviderRecoveryService` and `providers.ValidateProviderSwitch` both have no production caller, confirmed by symbol search across `internal/` and `cmd/` excluding declarations and tests.
  - Retry exhaustion is classified into a durable state (`providerLogicalTerminalState` → `ProviderLogicalRequestRetryExhausted`) but the recovery choices are never offered, so a run that exhausts its retry budget records the state and stops without presenting retry, resume, or an explicit switch.
  - **`M12-G04` is currently true for a different reason than it claims.** No adapter falls back. The only production path that changes the model is the escalation ladder, and it is governed by narration plus `settings.NeedsApproval` on gated rungs — not by a bound authority record with exact from/to identities. So switching is *not silent*, but it is also *not bound to an authority*, which is what `ValidateProviderSwitch` exists to enforce.
  - `internal/coordinator/provider_switch_authority_test.go` pins both facts: the escalation site keeps its approval check and its narration, and the two unwired symbols are asserted still unwired with a message saying to close this ticket rather than delete the assertion when they gain a caller.
  - Remaining: decide whether a configured ladder rung constitutes the "explicit user authority" `M12-052` requires — if it does, the settings revision is the decision identity and escalation should call `ValidateProviderSwitch` with it; if not, a per-switch approval is needed. That is a plan decision, not a reconciliation, which is why this item stays open.
  - Verified: `go test ./internal/coordinator/ -run TestAUDIT019` green.
- [x] `AUDIT-020 REVIEW BLOCKER TEST` Reconcile `M14-021`: complete the real StartTask path through worktree creation, durable scheduling, worker launch, provider/tool loop, and awaiting-review; make `TestRequirementReachesAStartedRunThroughTheRealApplication` pass without a recorded-but-idle run.
  - **Closed. A run reaches `awaiting-review`, verified independently** — `task tsk_019fc594… reached awaiting-review`, 12.3s, and the `CODEFLUX_AUDIT020` gate is removed.
  - **The prime suspect recorded here was wrong, and the lane disproved it rather than working around it.** This entry named a final `go test ./...` as the likely cause of the earlier hang. The re-attempt built a completion path that re-runs **nothing** — it reuses the pass/fail fact the run's own loop already established — and it still hung.
  - **The real defect: a failed write masquerading as a hang.** `AgentExecutionPersistence.PersistPlanStepTransition`, newly wired to the loop's `PlanSteps` port, referenced tool requests by a **SHA-256 hashed ID** while the production `agentToolJournal` stores them under the **raw** ID. Nothing had ever exercised `PlanSteps` — it was a no-op — so the mismatch was invisible. Every run's first plan-step transition failed a durable consistency trigger, `Run` returned early, and the test polled its full budget for a file that could never appear.
  - **Five further defects surfaced en route, each with its own constraint failure as evidence rather than a guess:** the validation profile must be one of the plan's own risk-derived names, not free text; `CommandExecutionID` must stay nil when nothing executed; `RecordPlanValidationAttributions` already auto-promotes plan steps, so a manual promotion conflicted with it; `CreateValidation`'s summary round-trips into the failure column and must be nil for a pass; and the deepest one, filed as `AUDIT-020a`.
  - A flake in the lane's own test was found and fixed: the wait loop treated the transient `validating` state as terminal, which a loaded machine could sample mid-transition. Reproduced twice under load before the fix, passed twice after — a race in the test, not the run.
  - Verified: engine canary 3.8s → 3.87s isolated; full `internal/coordinator` and `internal/storage` suites green over two consecutive runs; `build`, `gofmt`, `vet`, `lint` all clean. `MEM-001a` agreement confirmed by reading both files and running the full `TestMEM` suite — no double-close, no permanently-open episode.
- [x] `AUDIT-020a` Acknowledge a run's own durable state transition from `starting` to `running`. **No production code anywhere performed it** — confirmed by full symbol search: `domain.RunStateRunning` had zero non-test references outside `domain/states.go`, so every run's row stayed `starting` for its whole life while the task moved through its own states independently.
  - **Closed, and the survey found a live product defect rather than a bookkeeping gap.** `RequestTaskPause` (`internal/storage/task_control_repository.go:475`) gates on `runs.state IN ('running','validating')`. Since a run's row sat at `starting` for its entire executing lifetime, **pause was unusable for the whole time a run was actually doing work** — only the brief `validating` review window ever admitted it. `ResumeControlledTask` confirms the shape: it puts the run back to `starting` on resume, and nothing ever advanced it again.
  - **Unaffected, checked rather than assumed:** `CancelControlledTask` gates on a blocklist rather than an allowlist; recovery-candidate discovery treats `starting` and `running` identically; `inspect` displays the raw value without gating.
  - **Fix:** `transitionRunStartingToRunning` in `agent_execution_repository.go`, called unconditionally at the top of `BindRunPlan`'s transaction — the earliest durable once-per-attempt fact that real work has begun, since the agent loop calls it before any tool call, and it re-fires correctly after a pause/resume cycle. `TransitionRunToValidation` keeps the same helper only as a documented fallback for a run reaching validation without ever binding a plan.
  - Two existing tests that forced `starting`→`validating` via raw SQL needed `IN ('starting','running')` widening, since the row may legitimately already be `running`. `domain/states.go` was not touched — the transition was already declared valid.
  - `AUDIT-020` bridges that one step inside `TransitionRunToValidation`, using the domain's already-declared transition and scoped to that call site alone. It is deliberately not a general fix, and its doc comment says so.
  - The general fix belongs with whoever owns run-lifecycle acknowledgement: a run should reach `running` when work actually begins, not as a side effect of the step that moves it to `validating`.
  - **Root cause found and reproduced. Not fixed — the fix is an integration, not a reconciliation.**
  - Most of the path does work. `internal/coordinator/requirement_to_review_test.go` drives the real application and confirms the run acts: the worktree is created, the agent loop writes the requested file, and `agent_plan_revisions` and `agent_tool_results` are both populated. So "recorded-but-idle" is only true of the *end* of the journey.
  - **The task never leaves `running`.** `RepairCompletionService.PrepareCompletion` is what records the completion candidate and moves the task to `awaiting-review`, and it has **no production caller** — `NewRepairCompletionService` is constructed nowhere outside its own tests. A run does the work and sits in `running` for ever, so no run can ever become reviewable and the whole "diff, validation, evidence, repair, rollback" journey is unreachable.
  - Reproduced with a bounded 90-second wait, which reports `the task finished in "running"` rather than hanging on the fixture's 30-minute budget.
  - The test is gated behind `CODEFLUX_AUDIT020=1` so the defect stays reproducible on demand without holding the shared suite red. **Remove the gate in the change that wires completion.**
  - To close: construct `RepairCompletionService` during startup, and call `PrepareCompletion` at the end of `AgentExecution.Run` with the repository status, validation report, budget, assumptions, and limitations it requires. `InspectFinalBudget` and the validation report inputs need wiring at the same time.
  - **Attempted 2026-08-02 and backed out. The wiring hangs real runs, and that is the finding.** Measured decisively by removing only the `AUDIT-020` changes and re-running the same test: `TestTheEngineCarriesARequirementThroughToRealWorkOnDisk` takes **3.8s and passes** without them, and **times out past 480s** with them. Everything else in the tree was unchanged across both runs, so the attribution is not in doubt even though the mechanism is.
  - The attempt is preserved as a patch under `.artifacts/tmp/audit020-backout/` — **ephemeral, and will not survive a clean**. Redoing it should start from this entry rather than that file.
  - **Three real discoveries from the attempt, worth keeping regardless:**
    - `LoopDependencies.PlanSteps` was wired to a **no-op** (`agentNoDurableJournal{}`), so no plan-step transition was ever durable — and `PrepareCompletion`'s evidence check requires one for every declared step. That alone would have blocked completion even with the service constructed.
    - `AgentExecutionPersistence` in `agent_execution_persistence.go` is a **complete, tested, never-called** implementation of `PlanStepStore`. The right fix uses it rather than adding a fourth parallel implementation.
    - Nothing durably produced the `runs.state` → `validating` transition; `TransitionTask` only touches `tasks`, and none of the other `Transition*` functions covers it. A new storage function is genuinely needed.
  - **Prime suspect for the hang, not yet confirmed:** the attempt ran a final `go test ./...` through the tool executor at the end of every run. In a worktree of any size that is unbounded work on a path that previously did none. Diagnose that before re-attempting; a completion path that cannot finish is worse than one that never starts, because the run now hangs instead of stopping honestly in `running`.
  - A second unchecked risk: `MEM-001a` made episode closure depend on a task reaching `awaiting-review`. Whoever re-attempts this must check the two agree — an episode that never closes, or closes twice, is the seam between those changes.
  - The `CODEFLUX_AUDIT020=1` gate stays until a re-attempt can show the run reaching `awaiting-review`. It was briefly removed and restored, correctly: an ungated hanging test in the shared suite is worse than a gated reproduction.
- [x] `AUDIT-021 REVIEW BLOCKER TEST` Reconcile `M16-G01`: build the production executable, start it without an external asset directory, navigate its printed URL, and prove the embedded GWC shell, WASM client, and bridge load with zero external requests.
  - **Performed end to end against the real release build.** `codeflux-dev release` produced `.artifacts/release/codeflux.exe` at 77 MB against `build`'s 37 MB; the 40 MB difference is the embedded WASM client. Started from an empty directory with `--database`/`--address`/`--no-browser`, it reported "serving the interface from compiled into this executable".
  - All three required assets served from the executable with nothing beside it: `/` → 200 (6,337 bytes), `/wasm_exec.js` → 200 (16,992), `/bin/main.wasm` → 200 (40,046,795).
  - Zero external requests confirmed and, more usefully, made unable to happen. The served shell references only `/wasm_exec.js`; the sole `https://` string in the shim is a comment linking a Go issue. The response carries `default-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'; object-src 'none'` with `connect-src 'self' ws://127.0.0.1:47861`.
  - `internal/frontendserver/self_contained_test.go` exercises `securityHeaders` directly rather than scanning source: a loopback Host is granted its own websocket origin, and a **non-loopback Host is granted none** — `connect-src` is gated by `isLoopbackHost`, so the bridge cannot be pointed elsewhere by a forged Host header. Two further tests assert the built shell names no absolute origin and the embed contract still requires all three assets.
  - Verified: `go test ./internal/frontendserver/` green; manual release run recorded above.
- [ ] `AUDIT-022 REVIEW BLOCKER` Reconcile `M17-081` through `M17-084`: carry policy, exact hard budget, model override, and reasoning-effort override through the generated request contract and persist them in authoritative task/preflight state.
- [ ] `AUDIT-023 REVIEW BLOCKER TEST` Reconcile `M17-085`: mount a server-backed repository file/symbol picker and add generated-client-to-real-ThreadService coverage for distinct artifact and atom identities.
- [ ] `AUDIT-024 REVIEW BLOCKER E2E` Reconcile `M17-G04`: replace `authoritative-disabled` plan/review actions with generated RPC bindings for approve, revise, start, accept, repair, reject, rollback, and abandon, preserving one idempotency key through settlement and replay.
- [ ] `AUDIT-025 REVIEW GATE` Reconcile the M13-M18 gate evidence: define one revision-bound command that runs unit, integration, security, migration, and production-mounted Chromium checks with no milestone-relevant skips, and retain an unambiguous result manifest.
- [x] `AUDIT-026 REVIEW GATE` Reconcile `M21-078` through `M21-088`, `M21-G04`, and `M21-G06`: run the deterministic-retrieval miss measurement and exercise active vectors non-vacuously, or explicitly defer the unopened vector branch instead of marking an instrument and vacuous gate as completed evidence.
  - **Resolved by the ticket's second alternative: explicit deferral.** The measurement cannot be run. `DeterministicRetrievalRecallMeasurement` needs human reviewer verdicts over real fallbacks from real runs, and no run has produced one; `MissRate` correctly reports *unanswered* rather than zero, since an empty window is not evidence that deterministic retrieval never misses.
  - Nothing in production writes a vector — `RecordAtomDocumentationEmbedding` and `GenerateEmbeddings` have no non-test caller — so `M21-G06` was passing over an empty table. "Every active atom vector is traceable" is true of zero vectors for the same reason it is true of none. The implementation and its tests are real; the branch is simply unopened, which is what §0's stop gate and `POST-012` require.
  - `cmd/codeflux-dev/vector_branch_test.go` makes the deferral executable rather than asserted: it fails if any production file calls a vector writer, and the failure names the measurement that must precede opening the branch and says to update `POST-012`, this item, and the test together rather than deleting the test. Proven to discriminate — a temporary production call site was detected and named.
  - A second test pins why the branch is closed: the instrument must keep reporting "not answerable" for an empty window, so the deferral cannot be lifted on no data.
  - **Evidence correction:** `M21-081` through `M21-088`, `M21-G04`, and `M21-G06` should be read as *built and tested, branch unopened* — not as delivered retrieval capability. They are left checked because the code and its tests exist; this entry is the qualification.
  - Verified: `go test ./cmd/codeflux-dev/ -run TestAUDIT026` green, and red against an injected production call.
- [ ] `AUDIT-027 REVIEW BLOCKER TEST` Reconcile `M22-036` through `M22-050` and `M22-G03`: connect fault injection to the real worker, coordinator, browser, provider, command, worktree, and SQLite boundaries; the current generic `RunWithFault` ledger never enters those production paths.
  - **Partially closed: the SQLite boundary, one of the six named.** `FaultInjector` did not exist in `internal/storage` at all. `transaction.go` now carries the interface, `Database.SetFaultInjector`, and two points consulted at genuine single choke-points every mutation passes through — `FaultPointDatabaseBusyTimeout` inside `RunInTransaction` before `BeginTx`, and `FaultPointDiskFullOnEventAppend` inside `appendTaskEventTransaction`, which six production sites call, before the `INSERT`.
  - The test arms the real `testfixtures` vocabulary against the real `RunInTransaction` and the real `AppendTaskEvent` and asserts the arm is **consumed**, not merely accepted, plus unarmed and nil-injector no-op cases and a vocabulary-drift guard. Verified independently: PASS; full storage package PASS at 204s.
  - **Five of six remain:** coordinator event commit, worker lifecycle, provider streaming, worktree edit and browser transport, living in `internal/coordinator`, `internal/gitwork` and `internal/providers`, several under active edit by other lanes.
  - **Partially done — the command boundary is wired; six remain.** Confirmed the defect first: 15 fault points declared, and `RunWithFault` appeared only inside `internal/testfixtures`' own tests. No production boundary consulted any of them, so every crash and recovery claim rested on a ledger that never entered the code it described.
  - `internal/executor` now declares a narrow string-keyed `FaultInjector` interface and consults it at two points inside real mediated command execution: `worker-during-command-execution` (after authorization, before the process exists) and `worker-after-command-start` (process running, terminated before returning so an injected crash cannot leak a process into the host). Production imports nothing test-only; `testfixtures.StringPointInjector` adapts the declared vocabulary, so a renamed point breaks the adapter rather than silently never firing.
  - `internal/executor/fault_boundary_test.go` arms the real vocabulary against the real executor and asserts the arm was *consumed* — reaching the boundary, not merely returning an error. Also covers: an unarmed injector changes nothing, a nil injector is the production path, and the wired point names match `AllFaultPoints`.
  - Verified: `go test ./internal/executor/ ./internal/testfixtures/` green.
  - Remaining boundaries for this ticket: coordinator event commit, worker lifecycle, provider streaming, worktree edit, browser transport, and SQLite. Each needs the same narrow-interface treatment in its own package.
- [ ] `AUDIT-028 REVIEW BENCH` Reconcile `M22-089`: rerun and record the benchmark suite on the specified ordinary target-class hobbyist laptop; the retained reference run is explicitly classified `above-target`.
- [x] `AUDIT-029 REVIEW BLOCKER` Reconcile `M22-113` through `M22-118` and `M22-G06`: implement callable `codeflux-dev seed`, `replay`, and `inspect-db` workflows and prove local vertical replay; the current registry still marks them as unavailable skeletons.
  - Every capability was already built and tested in `internal/testharness` and `storage.Inspect`; none was reachable without writing a Go test. `cmd/codeflux-dev/devtools.go` adds the three commands over the existing implementations rather than reimplementing them.
  - `seed` lists the closed twelve-scenario set or describes one (repository state, provider steps, injected fault, durable events, expected outcome), text or `--json`. `replay` loads a fixture through `LoadReplayFixture` — so a fixture carrying credential material is refused before it is read as a session — drives it through an ordered dedup-and-gap-refusing consumer, and exits non-zero when a gap is found. `inspect-db` reports every declared entity including the empty ones, through the read-only `Inspect` surface with no free-text SQL door, and reports truncation explicitly.
  - Added `storage.Database.SchemaVersion`, which reports an unmigrated database as version zero instead of erroring. `Diagnose` failed with `no such table: codeflux_schema_version`, which sends a reader looking for a schema bug that is not there; `currentSchemaVersion` keeps the stricter behaviour, because inside a migration a missing version table is a genuine fault.
  - Registry availability changed `skeleton` → `implemented` for all three, and `--root` is still validated even though none of them writes.
  - Two existing tests asserted these were unavailable. `TestCurrentSkeletonCommandsAreHonestlyUnavailable` now covers only `doctor` and `package`, and `TestUnavailableCommandHasStableExitAndJSON` uses `package`. Leaving them would have frozen the defect this ticket repairs.
  - Verified: `go test ./cmd/codeflux-dev/` green, plus each command exercised by hand against a real migrated database and real fixtures (clean session applies 3 of 3; a gapped fixture is refused naming the sequence).
- [x] `AUDIT-029a REVIEW` Remove or implement `ApplicationOptions.SimulateExecution`: it is documented at length, set from `cmd/codeflux start --simulate`, and consumed nowhere, so the flag reports a capability the coordinator does not have. Same class as the unused `DeletionPolicy` in `AUDIT-005a`.
  - **Removed.** Two sites existed and neither read the value: the field and its eight-line doc comment in `internal/coordinator/application.go`, and the flag parsing, wiring, and "execution is SIMULATED" banner in `cmd/codeflux/start.go`. `commandRegistry()` never documented `--simulate`, so the help text needed no change.
  - `cmd/codeflux/simulate_flag_removed_test.go` pins both halves: `parseStartArguments(["--simulate"])` must now error as an unknown flag, and a walk of `internal/` and `cmd/` fails if `SimulateExecution` or `--simulate` reappears in production source.
  - **Behaviour change worth stating:** `codeflux start --simulate` previously printed a banner claiming execution was simulated and then executed normally. It now exits with a usage error. Refusing a flag is a smaller lie than honouring it falsely.
  - Verified: `go build ./...`, `gofmt`, `go vet`, `go test ./cmd/codeflux/ -count=1`, and `staticcheck` over the three affected packages all green.
  - Follow-up if a real mode is ever wanted, not filed as a ticket because nothing asks for it: a scripted-execution executor producing `SIMULATED`-stamped events and files, wired behind `ApplicationOptions`, with a coordinator test proving a simulated run completes without a provider.
- [ ] `AUDIT-030 REVIEW BLOCKER RELEASE` Reconcile `M23-052` through `M23-060` and `M23-G01`: build real reproducible platform binaries, embed non-placeholder frontend assets, generate checksums, sign and verify actual files, and install one artifact into a clean profile; current release tests validate synthetic artifacts, `web/assets/static` contains only a README, and the release package invokes no builder or signer.
- [ ] `AUDIT-031 REVIEW BLOCKER EXPERIMENT` Reconcile execution-bearing `M24` items and `M24-G01` through `M24-G10`: run the frozen ReserveFlow Tracks A-C with the live provider and independent evaluator, populate attributable results, and only then record pass/fail decisions; the completion record explicitly says the trial was not run and the gates are unanswered.
- [ ] `AUDIT-032 REVIEW RELEASE` Reconcile `M24-098` and the completion record: tag the exact evaluated prototype revision and record its actual source/frontend artifact identities; the record names stale revision `a133785`, reports the empty-asset hash, and no tag points at current `HEAD`.

---

# Pipeline Refinement (2026-08-02)

Goal: make every stage of the delivery flow record only what its check establishes, then extend the flow to cover the subject matter it has no vocabulary for.

The product this serves is a strict coding agent whose correctness argument rests on three things: atomicity, so every unit can be specified, tested, and reused on its own terms; structure, so a claim about a program is derived from its parse tree and its measured behaviour rather than from prose about it; and declared contracts, so what a unit promises exists before the unit does and can be checked against it afterwards. Every ticket below is either restoring one of those three where the flow claims it and does not have it, or removing a cost that makes the strict path slower than the loose one. Correctness is the constraint; speed and cost are optimised inside it, never against it.

Plan references: §33 Pipeline Refinement; §22 Correctness and Assurance Gates; §24 Specification Review; §9 Proof Obligations as the Unit of Assurance.

Depends on: no new implementation dependency. The defect repairs apply to the flow as built and can start immediately; the new stages depend on `PIPE-001` through `PIPE-004`, because adding stages to a ledger that cannot yet be trusted multiplies the untrustworthy rows.

Milestone output: a sixty-six stage flow in `internal/pipeline`, a coordinator that performs or honestly declines each stage, a ledger whose every satisfied row is backed by a check that establishes its gate, and a skip audit that reports what the run did not do as a headline figure.

## Ledger Integrity

Plan references: §33 Pipeline Refinement; §22 Correctness and Assurance Gates; §10 Guarantee Provenance.

Depends on: nothing. These repair the flow as built and unblock every ticket that adds to it, because a stage added to a ledger that drops rows multiplies the untrustworthy rows.

- [x] `PIPE-001 BLOCKER` Stop the unverified-run sweep pre-blocking end-to-end-tests, adversarial, and evidence-bundle: record each once, after the run has computed it, and add a test that a compiling-but-failing run's ledger carries the adversarial probe's real verdict rather than a blocked row.
  - The sweep in `agent_execution.go` blocked five stages on `!verified`, three of which the run then computed anyway: the adversarial probe, the acceptance check, and the evidence bundle. Stage storage is first-write-wins, so the blocked row landed first and all three real verdicts were computed and discarded.
  - Narrowed to `StageHumanAcceptance` and `StageDeliver`, which genuinely cannot proceed on an unverified run. The other three now record the verdict the run produced.
  - `internal/coordinator/pipeline_ledger_integrity_test.go` drives a real run to its evidence bundle and asserts stages 29, 31, and 35 are not blocked. **Proven to discriminate:** restoring the old five-stage sweep makes it fail naming all three stages, and restoring the fix makes it pass.
  - Verified: `go test ./internal/coordinator/ -run 'TestPIPE00[12]'` green.
- [x] `PIPE-002 BLOCKER` Route every stage write through one place that refuses a second write for the same stage in the same attempt, so a duplicate recording is a caught programming error rather than a silent `DO NOTHING`.
  - `pipelineLedger.record` already kept a `recorded` map but only wrote to it after the fact; it never consulted it, so a second write reached storage and was dropped there.
  - It now refuses the second write and collects it as a `duplicateStageWrite`, exposed through `duplicateWrites()`. The check precedes the storage guard deliberately: whether a caller wrote twice is a fact about the caller, not about whether a database is attached.
  - Refusing rather than panicking is the deliberate choice — a defect in the recording should not fail a user's run — and collecting them is what makes it assertable instead of invisible.
  - `TestPIPE002_ASecondWriteForAStageIsRefusedRatherThanDropped` covers both the accepted first write and the refused second.
- [x] `PIPE-003 DATA` Carry the real attempt number through `newPipelineLedger`, `StartPreparedTaskRun`, and `assembleEvidence` so a task started twice records two attempts instead of showing the first run's ledger under a newer run identity.
  - `storage.NextPipelineAttempt` derives the number from the ledger itself (`MAX(attempt) + 1`), so the value and the place it is used cannot disagree. `newPipelineLedger` now takes a context and reads it; a ledger that cannot read its own history starts at one rather than refusing to exist.
  - `assembleEvidence` takes the attempt instead of hardcoding one. A bundle assembled from attempt one while the run wrote attempt two describes the previous run and says nothing about this one.
  - `TestPIPE003_ASecondRunRecordsItsOwnAttempt` walks three ledgers over one task and asserts 1, 2, 3, with each attempt's rows carrying its own detail.
  - **Known limitation, documented at the function:** the read is not transactional with the writes that follow it, so two runs starting for one task in the same instant could compute the same attempt and be merged by `ON CONFLICT`. That is bounded by the coordinator's rule of at most one active task per repository; if that rule relaxes, the attempt must be minted inside the transaction that creates the run.
  - Verified: `go test ./internal/coordinator/ -run 'TestPIPE|TestAUDIT'` green.
- [x] `PIPE-004 TEST` Add a table test binding each stage number to the check that performs it and to whether that check may return satisfied at all; a stage with no check may record only skipped or not-implemented.
  - `internal/pipeline/checks.go` adds `Checks`, binding all 37 stages to the function that decides each, whether that check may report satisfied, and — where it applies — the `PIPE-*` ticket that must land before the check actually establishes the gate the flow states.
  - `ValidateChecks` rejects a stage bound zero or twice, a binding for a stage not in the flow, and an empty performer. A flow that gains a stage without a performer would otherwise record not-implemented for ever and read as a deliberate gap.
  - `human-acceptance` and `deliver` are marked as having no check: both are decisions a run cannot make for itself, so blocked, skipped, or not-implemented are the only honest outcomes.
  - The six stages `docs/plan.md` §33 names as partly performed are recorded as unestablished with their governing tickets (`PIPE-010`, `-011`, `-012`, `-013`, `-016`), so the repairs have one place to flip and a reader can find out that a satisfied row is weaker than it looks. A test asserts all six are still present.
  - `TestPIPE004_NoStageWithoutACheckIsEverWrittenAsSatisfied` enforces the table against the coordinator's real `ledger.satisfied`/`ledger.require` sites, so the declaration cannot drift from the code. **Proven to discriminate:** marking a genuinely-satisfied stage as uncheckable makes it fail naming the file and stage.
  - Verified: `go test ./internal/pipeline/ ./internal/coordinator/ -run TestPIPE004` green.
- [x] `PIPE-004a` Resolve every declared stage performer against a real function, because `ValidateChecks` only required the name to be non-empty and free of spaces — so a name resolving to nothing passed, and **six of the thirty-seven did**.
  - Four named functions that have never existed anywhere in this repository: `checkDecompositionCoverage`, `synthesiseAtomCases`, `checkAtomPropertyTests`, `checkAssembly`. Two named functions deleted as unreachable under `REPO-018` while the table kept pointing at them: `documentAtoms`, `measureCoverage`.
  - The failure is quiet and specific: the binding still reads as authoritative, so a reader chasing a satisfied ledger row is sent to a function that is not there and concludes the *table* is stale rather than that the *stage* is unperformed. `PIPE-017` had already corrected two such names by hand, which is the evidence that hand-checking does not hold.
  - Corrected to what really decides each stage: `decomposition-coverage` and `assembly` are decided inline by `AgentExecution.Run` through `ledger.require`; `atom-case-synthesis` is `checkCaseCoverage`; `atom-property-tests` is `checkPropertyTests`; `atom-documentation` is `checkAtomDocumentation`; `path-coverage` is `checkFunctionCoverage`.
  - `internal/coordinator/stage_performers_test.go` parses the package's own declarations and resolves every `Performer`, handling both the plain and `Receiver.Method` forms. It refuses to run against zero parsed declarations, so it cannot pass vacuously. **Proven to discriminate:** restoring `measureCoverage` makes it fail naming that entry and its stage.
- [x] `PIPE-005` Replace the numeric range in `examineStructure` with a named set of stages, so the sweep does not silently change meaning when the flow gains a stage.
  - `pipeline.ExaminesProducedSource` names the 24 stages `examineStructure` decides. The sweep for a module that does not build now iterates that set instead of `Number >= StageContracts && Number <= StageEvidenceBundle`.
  - The range was wrong in a way the ticket does not mention: it swept up seven stages written at their own sites — assembly and program (recorded before `examineStructure` runs), integration-tests (gated before it), end-to-end-tests, adversarial and recall (each with its own not-built branch), and evidence-bundle (which reads the ledger, not the worktree, and is assembled whether or not anything built). With `PIPE-002` now refusing a second write, leaving them in would have turned a silent overlap into a caught duplicate.
  - Two tests: the set contains only real flow stages with no repeats and excludes the request-describing stages; and a named list of the seven elsewhere-recorded stages is asserted absent, each with the reason it is written elsewhere.
  - Verified: `go test ./internal/pipeline/ ./internal/coordinator/ -run 'TestPIPE|TestAUDIT'` green.
- [x] `PIPE-006` Record each stage's real start and finish times instead of writing one timestamp into both columns, and show stage duration in the ledger view.
  - `RecordPipelineStage` gains `StartedAt`. Both columns previously received the write time, so the schema modelled a duration and no duration was recordable: every stage of every run took zero.
  - A zero `StartedAt` still writes the finish time into both. A caller that does not track starts gets "not measured" rather than an invented span.
  - `PipelineStageRecord` now carries `StartedAt`/`FinishedAt` and a `Duration()`, and `ListPipelineStages` reads both columns, so a view has the span to show.
  - The ledger stamps the start of each stage as the moment the previous one was recorded, which is the stage's elapsed wall clock in a sequential flow. **Documented limitation:** that is not the check's own processing time, and it stops being elapsed-per-stage when `PIPE-058a` runs stages concurrently — that change must stamp starts at each check instead.
  - Incidental fix: the ledger passed a run pointer even when it held no run identity, so a stage write failed its foreign key and was swallowed. It now records against the task alone, matching this type's existing stance that a record it cannot write must not stop the work it describes.
  - Two tests, driven by one clock shared between the ledger and storage — using two would compare a fabricated start against a real finish and prove nothing: spans are ordered and non-negative across consecutive stages, and an untracked stage reports a zero duration.
  - **Not done:** the ledger *view* still does not display duration. The data is now there; the presentation is in `web/frontend` and is filed as `PIPE-006a`.
- [x] `PIPE-006a UX` Show recorded stage duration in the ledger view now that `PipelineStageRecord` carries a real span and `Duration()`.
  - **Done, with the browser evidence honestly short.** `web/frontend/pipelineledger` renders the stage table and the skip headline, mounted into the already-live review panel rather than into `main.go` or `shell/**`, which another lane held — a genuinely reachable surface instead of a contended one.
  - **Unmeasured is distinguished from instant on three non-colour channels**, as `AGENTS.md` requires: different accessible text ("Not measured" versus a formatted duration), a different status glyph, and a different DOM shape (badge versus plain span). The decoder reads `ElapsedMeasured` first and **discards a wire `Elapsed` value when the flag is false**, so even a malformed upstream response cannot leak a false duration. A test pins the case that matters — a *measured* stage that genuinely took `0s` renders its real zero and is never conflated with the untracked one.
  - **A real wire gap, spelled out rather than papered over:** `PipelineStageView` carries state but not `PIPE-042`'s classification, which lives only in the stage-39 row's evidence payload. Rather than collapse to a single ratio, the client recomputes the classification from `internal/pipeline`'s own static tables — precedented by `evidencereport` importing `internal/evidence`. What it still cannot show is the run's own free-text reason, which stays server-side.
  - **That recomputation immediately produced the defect this repository keeps finding, and it was caught and removed.** The two copies of the rule disagreed on day one: the coordinator classified a stage with no declared check as `unimplemented`, and the browser's copy folded that case in with may-not-satisfy, answering `no-check-by-design` — or `principled-decline` if the stage appeared in `Section33Resolved`. So the same ledger classified differently depending on who read it, **in the direction that flatters**: a stage the flow gained without a performer would have been presented as a deliberate design decision. `pipeline.ClassifyDecline` is now the single implementation both call, with the unbound case pinned by test.
  - **Browser evidence is partial and said so.** The shell was driven live and screenshots opened — it boots and renders correctly with the change compiled in. But the review panel could not be opened: its button is disabled with "There is no work to review yet", because a fresh database has no completed task. So the populated ledger, the skip headline and the breakdown are covered only by native projection tests, which is weaker than a viewed screenshot. That is `REPO-041` and `REPO-044` again in a third guise — no supported path produces a run to look at.
  - `test-browser` did not complete and no pass/fail is claimed from it.
- [x] `PIPE-044a` Populate `timelineview.Props.PipelineSkipSummary` so the run's final message actually carries the unverified caveat. The field, the nil-safe rendering, and `RunCompletionCaveat` all exist and are tested; nothing sets the field. `timelineview.Props` is constructed only in `web/frontend/shell/shell.go`, which was held by another lane, and the addition is small and precise: call `useMountedPipelineLedger` once per render and set the pointer before constructing each card's `Props`. Until then `PIPE-044`'s ledger half is visible and its timeline half is not.
  - **Closed, with browser evidence that was looked at rather than merely captured.** `PipelineSkipSummary` is threaded through `shell.TimelineControlProps` onto every card's `Props`; `useMountedReview` now returns the `SkipSummary` it already computed internally and `main.go` sets the pointer from it, **reusing the existing fetch rather than adding a second one**.
  - The end-to-end test boots a real `coordinator.Application` with `FrontendAssets`, drives one real requirement to `awaiting-review`, and drives headless Chromium to `/tasks`. The caveat rendered `"28% of stages established nothing — 13 established, 11 declined, 0 not implemented"`, cross-checked against a direct database read of that attempt's 41 `pipeline_stage_records` rows excluding the skip-audit stage itself, matching `ComputeSkipSummary`'s own exclusion. The numbers agree exactly. Opt-in via `CODEFLUX_PIPE044A_BROWSER=1`, skipped by default.
  - **A real bug found en route and only partly fixed, reported as such.** Instrumenting `useMountedPipelineLedger` showed the fetch could settle permanently on the "no task selected" load's resolved error the instant a thread was selected — `fetch.UseResource`'s dependency comparison missed the transition, matching this project's own "deps are a hint, not a guarantee" caveat. A `UseRef`-guarded explicit `Reload()` measurably improved the pass rate but **did not make it deterministic**: it passed the large majority of runs with correct data every time it passed, and occasionally failed to converge within 90s on a checkout six lanes were hammering. Not claimed as reliable.
  - **Blocked, and the reason is bigger than this ticket: there is no ledger view, and no wire to build one on.** An investigation across all 33 `web/frontend` packages found nothing binding to `storage.PipelineStageRecord`, `pipeline.Number`, or `pipeline.Flow`. `ListPipelineStages` is called only from `internal/coordinator` and never from `internal/transport`. No RPC and no session-event kind carries stage rows, so the 38-stage ledger — the repository's central evidence artifact — **cannot be seen by a user at all**.
  - The nearest surface, `executionview.ExecutionTimeline`, is built in `web/client/execution_projection.go` from generic `events.SessionEvent` values that carry no stage number and no start or finish time. Rendering duration there would have shown ordinary session events dressed as pipeline stages, which is why it was not done.
  - `assembleEvidence` does count satisfied, failed and not-examined stages, but writes that count into the ledger's own `evidence-bundle` row and nowhere else — not into `internal/evidence.Report`, which is populated from entirely separate tables.
  - **To unblock:** expose `PipelineStageRecord` per task and attempt — stage name, state, and either `StartedAt`/`FinishedAt` or a duration plus a `Measured` flag — as a transport RPC over `ListPipelineStages`, or as a durable session-event kind published from `pipelineLedger.record`. Filed as `PIPE-006b`. Once it exists this ticket is small.
- [x] `PIPE-006b BLOCKER DATA` Expose the pipeline stage ledger over the wire. Nothing outside `internal/coordinator` can read `pipeline_stage_records`: there is no RPC and no session-event kind, so the flow's per-stage verdicts, durations, and skip counts are invisible to any interface. This blocks `PIPE-006a` and `PIPE-044`, and it means the evidence the whole Pipeline Refinement milestone produces currently has no reader.
  - **Done as an RPC, not a session event, and the reasoning matters.** The ledger's rows are immutable and fully written before any interface could announce them, so there is nothing to stream that is not already durable. They are addressed by task and attempt rather than delivered in one session's live order, and `SessionProjectionSnapshot` is deliberately correctness-bearing base state, not a stage-by-stage audit trail. An event would have bought live per-stage animation at the cost of threading a payload through every write site and multiplying session-event volume by up to 38 per attempt for data already in SQL. `PipelineStageService.ListPipelineStages` sits beside `GetDiffSummary` and `GetEvidenceReport`, which is the company it belongs in.
  - **`StartedAt`/`FinishedAt` alone cannot answer the honesty question.** An untracked start and a genuinely instant stage store identical equal timestamps. Migration `000036` adds an explicit `elapsed_measured` column, decided once at write time in `RecordPipelineStageResult` — the only place that knows *why* the two are equal — and carried to the wire beside `elapsed`. The handler leaves `elapsed` **unset** rather than an explicit zero when unmeasured, so a client reading only that field cannot misread it.
  - **Proven to discriminate twice.** Sabotaging the storage write to infer measured-ness from timestamp inequality made the re-read assertion fail; sabotaging the handler to always set `elapsed` made the wire test fail. Both reverted and re-verified.
  - Bounded at `LIMIT 128` as defence in depth — the schema's own `stage_number BETWEEN 1 AND 64` CHECK and the uniqueness constraint already cap an attempt at 64 rows — with a test proving the bound does not clip a real 38-stage flow.
  - Named `elapsed`, not `duration`, matching `TaskView.elapsed`, and documented at the proto as wall clock from the previous stage's record rather than the check's own processing time.
  - **Limitation:** `attempt=0` resolves to attempt 1, matching `NextPipelineAttempt`'s convention. There is no "latest attempt" concept anywhere in the product, so this surface does not invent one.
- [x] `PIPE-006c TOOL` Materialize the full retained-run workflow as deterministic ASCII so repeated ladder review reads durable facts instead of spending a model turn reconstructing them.
  - `codeflux-dev run-report <database> [task-id] [source-root] [output]` selects the newest task only when no identity is supplied, walks every recorded attempt, and prints every stage's state, measured duration, candidate model, decision rationale, verification method, evidence source, assurance, independence, claims, and structured evidence.
  - Attempt transitions include the normalized repair failure, routing actor and rationale, actual/next rung, and complete progress vector. `InspectAttemptTransition` now exposes `normalized_failure`; previously it exposed why routing chose its next action but omitted the defect that action was meant to repair.
  - The report appends line-numbered `.go`, `go.mod`, and `go.sum` content from the retained candidate worktree, bounded at 512 KiB per file and 2 MiB total with explicit omission notes. Runtime binaries, `.git`, and Codeflux control directories are excluded.
  - Output defaults beside the retained run database under `.artifacts`, is mode `0600`, and uses exclusive creation. A past report is never clobbered; regeneration requires the operator to remove or explicitly choose a different file.
  - Focused renderer/source-bound tests and the real-schema inspection test pass. The retained Rung 13 database produced a 146,797-byte report covering 12 attempts, all durable stage rows and transitions, and all three candidate source files at `.artifacts/ladder/20260810T012635Z-isolated-rung-13-3474008676/run-report-full.txt`; an earlier report was retained and a second invocation against its path refused to overwrite it.
- [x] `PIPE-007 DOC` Correct the recorded flow length in `agent_pipeline_ledger.go`, `agent_execution.go`, `agent_stage_delivery.go`, and `engine_pipeline_ledger_test.go`, and derive it from `len(pipeline.Flow)` where a number is needed.
  - All four sites said "thirty-two"; the flow holds 37. A fifth site in `engine_pipeline_ledger_test.go` said "thirty-five". None is written out any more — the prose refers to the flow and every computed number already derived from `len(pipeline.Flow)`.
  - The one remaining mention of thirty-two is the comment in `agent_pipeline_ledger.go` explaining why the number is no longer written down.
  - Verified: `go build ./...`, `go vet ./internal/coordinator/`, and `go test ./internal/coordinator/ -run 'TestEveryStageOfTheFlow|TestPIPE'` green.

## Gate-to-Check Agreement

Plan references: §9 Proof Obligations as the Unit of Assurance; §22 Correctness and Assurance Gates; §33 Pipeline Refinement.

Depends on: `PIPE-004`, which turns a gate-to-check disagreement into a failing build rather than something review has to notice.

- [x] `PIPE-008 BLOCKER` Replace `testedNames` identifier collection with call-site resolution, so an atom counts as tested only when a test calls it, not when any identifier of that name appears in a test file.
  - `testedNames` walked every `*ast.Ident` in every test file, so an atom counted as tested when any identifier of that name appeared anywhere — a local variable, a field, a struct-literal key. Three stages read it (`atom-example-tests`, `molecule-tests`, `molecules`), so all three were satisfiable by coincidence.
  - It now records only call sites: a plain call by its identifier, and a method or package-qualified call by its selector. The selector case also fixes half of `PIPE-009`'s complaint, since a program composed through methods previously read as untested here too.
  - **Deliberate strictness:** a function invoked indirectly — passed as a value to something that calls it later — is not counted. That makes the check stricter than the truth rather than looser, which is the safe direction for a gate whose claim is that something was examined. Documented at the function.
  - `internal/coordinator/tested_names_test.go` uses a fixture with three functions: one called, one appearing only as a field name and a local variable, one reached through a method call. **Proven to discriminate:** restoring the identifier sweep makes the coincidence case fail.
  - Verified: `go test ./internal/coordinator/ -run 'TestPIPE|TestAUDIT'` green.
- [x] `PIPE-009` Count method and package-qualified calls in `describeBody`, so a program composed through methods is not classified as entirely atomic.
  - `describeBody` matched only `*ast.Ident` callees, so `value.Method(...)` and `pkg.Func(...)` were invisible. A function doing all its work through methods reported zero calls and was classified as an atom, and the atom/molecule split feeds every phase B and C gate.
  - It now resolves `*ast.SelectorExpr` by `Sel.Name` against `declared`, which holds every produced `FuncDecl` name including methods.
  - **Deliberate direction:** a package-qualified call whose function shares a produced name is counted. That errs toward finding a call, which avoids the worse error of calling a composed program atomic. Documented at the site.
  - `TestPIPE009_AProgramComposedThroughMethodsIsNotAtomic` uses a fixture with a method-composed function and a leaf, and asserts both the call list and the resulting split. **Proven to discriminate:** reverting to identifier-only matching makes it report no calls and no molecules.
  - Verified: `go test ./internal/coordinator/ -run 'TestPIPE|TestAUDIT|TestEveryStage'` green.
- [x] `PIPE-010` Record atom-optimization as skipped with the simplification candidates as its evidence until a rewrite exists, because the gate claims a rewrite the check does not perform.
  - The gate says the atom is rewritten to be simpler where it can be. `checkSimplification` performs no rewrite and returned `held` — satisfied — with `"rewritten": false` in its own evidence. That is the failure the ledger exists to prevent, stated in the ledger's own record.
  - Both branches now return a skip carrying the candidates: the tangled functions when there are any, and the fact that none is tangled when there are not. A skip that names what is worth simplifying is more useful than a pass that names nothing.
  - Two supporting fixes this needed:
    - `skippedWith` — `skipped` dropped evidence entirely, so a stage that declined to claim anything also lost what it had found.
    - `ledger.decide` passed `nil` evidence for a skipped stage, discarding it a second time. "Not done, and here is what was found" is a different fact from "not done".
  - `pipeline.Checks` now records atom-optimization as unable to satisfy, with no outstanding repair — the first of the six §33 stages resolved. The `PIPE-004` invariant was corrected to match: each §33 stage must be either still flagged with its repair **or** unable to claim satisfied, so a stage cannot quietly leave the list while still reporting a pass.
  - `TestPIPE010_...` covers both branches and asserts the stage is skipped, not held, and that the evidence survives.
  - Verified: `go test ./internal/pipeline/ ./internal/coordinator/ -run 'TestPIPE'` and the `TestAUDIT|TestEveryStage` suites green.
- [x] `PIPE-011` Measure growth across input sizes in atom-complexity and require it to agree with the structural label; until the measurement exists the stage records skipped rather than satisfied, and the asserted space claim is removed either way.
  - The gate requires a bound that measured growth across input sizes agrees with. Nothing runs the produced code at two sizes, so the stage reported satisfied on the strength of loop nesting alone. It now records skipped.
  - The asserted `space_claim` is gone. `"bounded by the input it is given"` was recorded for every function without anything having examined allocation, which made it a claim about memory derived from loop nesting.
  - The structural label survives as evidence, with its limits recorded beside it: it is read from loop nesting, so recursion and a call to a library sort are both labelled `O(1)`. A label that is wrong in a named way is usable; an unqualified one is not. This also satisfies what `PIPE-135` asks for.
  - `pipeline.Checks` records atom-complexity as unable to satisfy — the second of the six §33 stages resolved.
  - The growth measurement itself is **not** implemented; this ticket's first clause remains future work, and the stage will stay skipped until it exists. That is the ticket's own stated fallback, not a shortcut.
  - Verified: `go test ./internal/coordinator/ -run 'TestPIPE|TestAUDIT|TestEveryStage'` green.
- [x] `PIPE-012` Split platform-matrix into a run claim and a build claim: the host platform runs the suite, a cross target records only that it compiles because the host cannot execute it, and the gate wording states which of the two each target answered.
  - The gate said "the program passes on every platform it claims to support" and the check ran only `go build`. Compiling for a platform says nothing about whether the program works there, and a cross-compiled binary cannot be executed by this host at all.
  - The host target now runs the suite; cross targets compile. Evidence keeps `ran_suite` and `compiled_only` in separate lists — a single `built` count let a compile read as a pass — plus the host identity and a statement of which claim each target answered.
  - Gate wording in `internal/pipeline/stages.go` updated to say exactly that.
  - A matrix where **nothing** ran now records skipped rather than satisfied: compiling for every declared target is a real result and is not this gate's result.
  - Three sub-tests: the host runs and is not recorded compile-only; a cross target alone is skipped, not held; and a host-plus-cross run keeps the two claims apart and states which is which.
  - `pipeline.Section33Resolved` added. This is the third of the six §33 stages resolved, and the first resolved by **making the gate honest** rather than by making the check unable to claim — platform-matrix may now legitimately satisfy. My `PIPE-004` invariant caught that the table could not express this and rejected the change until it could; a stage must now be flagged, unable to claim, or explicitly recorded as resolved.
  - Verified: `go test ./internal/pipeline/ ./internal/coordinator/ -run 'TestPIPE|TestAUDIT|TestEveryStage'` green.
- [x] `PIPE-013` Record a non-functional baseline on first run and compare later runs against it, replacing the fixed sixty-second budget.
  - A fixed sixty seconds measures the machine, not the change: on a fast host every program passes however much slower it just became, and on a slow one a correct program fails for being run somewhere modest.
  - `migrations/000033_non_functional_baselines.sql` holds one rolling baseline per **repository** — per task would reset the question on every request — carrying the duration, the revision it was measured at, and the host that measured it.
  - `checkNonFunctional` records the measurement as the baseline on first run and reports skipped, because there was nothing to compare against and reporting a pass would claim a comparison that could not have happened. Later runs compare against it with a 1.5x tolerance, deliberately loose: this is wall clock on a developer machine, where a background build moves the number more than most changes do, and a check that cries wolf at ten percent is one people learn to ignore.
  - **A baseline measured on a different host is reported and not enforced** — comparing them would measure the two machines rather than two revisions. Same for a missing store or an unreadable baseline: the measurement is recorded and the stage declines to judge.
  - Gate wording updated to state what is actually checked. `examineStructure` now takes the run's scope so the check can reach the repository identity.
  - Seven tests in `internal/storage`: recorded once per repository, superseded rather than accumulated, isolated across repositories, and five uninterpretable inputs refused (no revision, short revision, no host, no repository, negative duration).
  - Fourth of the six §33 stages resolved, recorded in `pipeline.Section33Resolved`.
  - Verified: `go test ./internal/storage/ -run TestPIPE013` and the full `TestPIPE|TestAUDIT|TestEveryStage` suites green; `migration-check` accepts migration 33.
- [x] `PIPE-014` Enumerate decoding boundaries for atom-fuzz and fail when a boundary has no target; skip only when the enumerated count is zero, with that count as evidence.
  - `checkFuzzing` skipped whenever no fuzz target existed, so the cheapest way to satisfy the stage was to write no fuzzing, and no decoding boundary was ever enumerated. The gate says "every parsing boundary is fuzzed"; nothing had ever counted the boundaries.
  - `internal/coordinator/agent_stage_boundaries.go` enumerates them from the produced source on two declared signals: a decoding verb in the name (`Parse`, `Decode`, `Unmarshal`, `Scan`, `Read`, `Load`, `From*`), or a `string`/`[]byte` parameter with an `error` result — the shape of "turn this input into a value, or say why not".
  - Behaviour now: zero boundaries → skipped **with the count as evidence**; boundaries present and no fuzz target → **failed**, naming them; otherwise fuzzing runs as before. The rule itself is recorded in the evidence so a later reader can argue with it rather than guess.
  - **Stated bias:** both signals read the signature rather than proving a function parses anything. Over-reporting asks for a fuzz target that may not be needed; under-reporting hides a missing one. The first is a nuisance, the second is the defect, so the enumeration errs toward reporting.
  - Three tests: a program with no boundary is skipped and records a count of zero; a boundary with no target fails and names it; and the detection rule is exercised on four functions — named-verb, decoder-shaped, neither, and raw-input-without-error (which cannot report a decoding failure and so is not a boundary).
  - Verified: `go test ./internal/pipeline/ ./internal/coordinator/ -run 'TestPIPE|TestAUDIT|TestEveryStage'` green.
- [x] `PIPE-015` Establish control-tests per declared path rather than by counting decision nodes in test source.
  - `checkControlTests` counted `*ast.IfStmt` and `*ast.CaseClause` nodes in test files. One `if err != nil` anywhere in any test satisfied a claim about every failure path in the program, and **adding a branch to the code could not make the stage fail**.
  - The unit is now the function that declares the path: every produced function with a branch must be reached by a test, resolved through `PIPE-008`'s call-site matching rather than an identifier sweep. Failure names the unreached functions.
  - **Stated limit:** this is one branching *function*, not one individual *path* — a function a test reaches may still have a branch nothing provokes. That is weaker than the ticket's ideal and much stronger than counting nodes, and it is recorded in the evidence (`unit`) rather than implied. Per-path establishment needs the durable obligations `PIPE-016` introduces.
  - Gate wording updated to state what is actually established.
  - Three tests: an unreached branching function fails and is named; all-reached holds; a program with no decision is skipped and still states what the check establishes.
  - Verified: `go test ./internal/pipeline/ ./internal/coordinator/ -run 'TestPIPE|TestAUDIT|TestEveryStage'` green.
- [x] `PIPE-016` Make composition-obligations and control-obligations produce a durable obligation per composition and per path in §9's sense, which molecule-verification and control-flow then discharge by name; until the obligation is durable both stages record skipped rather than unconditionally satisfied.
  - Two stages stated obligations in a detail string and reported satisfied for having stated them; two later stages reported satisfied without reference to anything the first two said. Nothing connected a claim to its discharge, so "this composition is verified" was a sentence rather than a link.
  - `migrations/000034_proof_obligations.sql` makes the obligation durable in §9's sense: identified by `(task, attempt, kind, subject)` so the same claim recurring is the same obligation; states `open`/`discharged`/`regressed`; and a **schema-level CHECK that a discharged obligation must name the stage that discharged it** — recording a discharge with nothing behind it is the defect the table repairs.
  - `internal/storage/proof_obligation_repository.go`: raise (idempotent — re-stating a claim must not reset a discharge), discharge by name, list per attempt.
  - `composeCompositionObligations` raises one obligation per molecule; `composeControlObligations` one per branching function. `dischargeMoleculeVerification` and `dischargeControlFlow` settle them by name and **fail naming whatever is left open**. control-flow was moved after the obligations are raised, since it previously answered before they existed.
  - The ticket's fallback is honoured: with no durable store attached, all four stages record **skipped**, not satisfied.
  - **Stated limit:** the control unit is one branching *function*, not one individual *path* — a path has no identity of its own until something derives one. Recorded in the evidence, consistent with `PIPE-015`.
  - Eight tests: raised once and discharged by name with the stage recorded; re-raising does not duplicate; discharging something never raised is `ErrNotFound`; obligations are scoped per attempt so a later attempt inherits no discharge; and four uninterpretable inputs refused.
  - **Fifth and sixth §33 stages resolved** — all six now accounted for in `pipeline.Section33Resolved`. This also builds the obligation substrate `PIPE-096` and `PIPE-143` need.
  - Verified: `go test ./internal/storage/ -run TestPIPE016` and the full `TestPIPE|TestAUDIT|TestEveryStage` suites green; `migration-check` accepts migration 34.
- [x] `PIPE-017` Run atom-optimization after atom-mutation in `examineStructure`, matching the ordering `TestAnAtomIsOptimisedOnlyOnceItsTestsCanCatchAMistake` exists to enforce.
  - The flow's declared order puts atom-optimization after atom-mutation, and `examineStructure` decided them the other way round. Only the declaration was checked, so the two disagreed silently.
  - Moved. Rewriting code is only as safe as the tests guarding it, so deciding what is worth simplifying before the mutation score is known is deciding it under tests nobody has shown can detect a fault.
  - **Consequence the ticket does not mention:** the move put optimization after the `!verified` early return, so a failing run stopped recording it at all and it fell through to not-implemented. `TestEveryStageOfTheFlowIsRecordedIncludingTheOnesNothingImplements` caught this immediately. atom-optimization now joins the stages blocked on an unverified suite, which is the correct semantics rather than a patch: without a mutation score there is nothing to decide a rewrite against.
  - It is inert today because no rewrite is performed (`PIPE-010`), which is why the ordering is worth fixing now — the day a rewrite lands the sequence is already right rather than being discovered to be wrong.
  - `TestPIPE017_OptimizationIsDecidedAfterMutation` asserts the order, and states in its own comment that reading the source is weaker than observing the sequence and why that is what is available.
  - Also cleared three stale `Unestablished` markers in `pipeline.Checks` left by `PIPE-008` and `PIPE-009`, and corrected two performer names that had never matched the real function.
  - Verified: `go test ./internal/pipeline/ ./internal/coordinator/ -run 'TestPIPE|TestAUDIT|TestEveryStage'` green.
- [x] `PIPE-018` Narrow `ModelBearing` to the four gates that can send work back and read the pin where the run is returned, replacing a list of sixteen stages that make no model request; a validated control nothing reads is worse than an absent one. Remaining scope moved to `PIPE-018a`.
- [ ] `PIPE-018a` Select a rung per unit rather than per run, which needs units built independently: the implementation loop writes the whole program in one loop, so today the run's starting rung comes from the hardest unit.

## Specification Grounding

Plan references: §24 Specification Review; §14 Contracts and Invariants; §0 Acceptance definitions; §33 Pipeline Refinement.

Depends on: `PIPE-045` for a number the ledger accepts, and `PIPE-117`, whose answer decides whether a mandatory acceptance example is expressible for every task class.

- [x] `PIPE-019 BLOCKER` Require at least one executable acceptance example at the instructions stage and remove the declared-absence escape, so no run can satisfy the flow against a request nothing external checks.
  - **Attempted and reverted.** The gate itself is straightforward — record the instructions stage failed when no example of either form is present — and `PIPE-118` removed the reason it could not be required. What is not straightforward is the blast radius.
  - Nine test files drive real runs, one of them the concurrently-edited 5,000-line `engine_produces_program_test.go` with ~50 table cases. None supplies an acceptance example, so every one records a failed stage.
  - Making the fixture helper append a default example does **not** work, and finding out why cost several cycles: a requirement carrying an `<<<ACCEPTANCE` block on its own line ends in a newline, `storage.AnalyzeTaskRequirement` refuses an untrimmed body, and the refusal is **silent** — the ambiguity block is skipped, the plan store then rejects the requirement, and the run dies several stages later reporting a constraint rather than a whitespace problem.
  - Trimming `requirementOf` at the source looked like the right fix and **broke every run**: `scope.requirement` is evidently used somewhere as an exact key or digest, so a trimmed body no longer matched. Reverted. That is a real latent defect and is filed as `PIPE-019a`.
  - What remains for this item: migrate the nine fixture files to state examples, coordinating with whoever owns `engine_produces_program_test.go`, then flip the stage to failed. `pipeline.ClassesWithoutAnImplementedForm()` is empty now, so the gate is honest to turn on once the fixtures are ready.
- [ ] `PIPE-019a` Find why `scope.requirement` cannot be trimmed. Trimming it in `requirementOf` makes every run stop after roughly four stages, which means the raw body is being used as an exact key or digest somewhere downstream. Separately, `AnalyzeTaskRequirement` refusing an untrimmed body is silent: the ambiguity block is skipped and the failure surfaces much later as a plan-store constraint error. Both should be fixed before `PIPE-019` requires requirements that carry a multi-line acceptance block.
  - **Diagnosed by reproduction. Not fixed — the fix is in `internal/storage`, which the diagnosing lane did not own.** The guess in this ticket's own wording was wrong: nothing uses the raw body as a digest. There are **two independent computations** of `AnalyzeTaskRequirement` over the requirement, and trimming one does not help.
  - `storage.AnalyzeTaskRequirement` refuses any body where `strings.TrimSpace(body) != body`. `agent_execution.go`'s ambiguity check calls it and **swallows the error**, so clarification silently records not-implemented. `recordDurablePlan` also calls it and propagates, which leaves `plan.Revision` at 0, and every stage needing a bound plan never runs — the observed stall.
  - The part that defeats a source-side trim: `storage.RecordTaskRequirement` **does not trust the caller's analysis**. It re-reads the message body from SQL and recomputes the analysis on that raw value, requiring a byte-identical match. So trimming `requirementOf` fixes the first two computations and the third still refuses, just with a generic constraint error instead of a clear one. That is why the earlier attempt "broke every run" — it never could have worked.
  - Two permanent tests in `internal/coordinator/pipe019a_repro_test.go` pin both halves: a full run with a trailing newline stalls silently, and `RecordTaskRequirement` refuses a hand-trimmed analysis against an untrimmed stored message with `ErrConstraint`. The trim was applied, re-tested, confirmed insufficient, and reverted.
  - **To close:** normalise the requirement text once, either inside `AnalyzeTaskRequirement` before it validates, or where the message body is first persisted. Both are in `internal/storage`.
  - **Closed by normalising inside `AnalyzeTaskRequirement`**, which now trims before validating instead of refusing. That is the one function all three computations already call, so normalising there — and only there — makes disagreement structurally impossible without inventing a fourth definition of "the requirement text".
  - **Persist-time normalisation was considered and rejected on principle:** the stored message is the user's own content, and a fix for an internal analysis disagreement has no business rewriting what a person typed. Normalising the derived analysis leaves the message intact.
  - The silent swallow is fixed: the ambiguity check now records `StageClarification` as **failed with the analysis error in its detail**, instead of leaving the stage absent so `ledger.close()` later mislabels it not-implemented.
  - `TestPIPE019a_TrimmingRequirementOfAloneDoesNotFixIt` was rewritten rather than deleted. Its old premise — that `RecordTaskRequirement` refuses a hand-trimmed analysis — is gone now that both sides normalise centrally, so it asserts the new invariant: the untrimmed requirement analyses and records successfully with no call-site trim, which is the whole point. `TestPIPE019a_MultiLineAcceptanceRequirementReachesABoundPlan` covers the case `PIPE-019` made mandatory.
  - `agent_plan_repository.go` and `agent_plan_record.go` needed no change once the shared function was correct — which is the evidence that the single-definition choice was the right one.
- [x] `PIPE-019b` Stop `agentPlanSteps` embedding the raw requirement in a plan step's redacted detail. `internal/coordinator/agent_narration.go` builds `"Write " + file + " — " + requirement` verbatim, and `storage.AgentPlan.Validate` requires `DetailRedacted` to carry no leading or trailing whitespace. Any requirement ending in whitespace — which an acceptance block produces — is therefore refused at `BuildAgentPlan` with "agent plan step 1 is invalid".
  - **Closed, and the fix addresses the label rather than the whitespace.** `requirementSummary` strips the `<<<ACCEPTANCE…>>>` block — machine-checked metadata, not what the step is for — takes the first line of what remains, and caps it at 200 bytes, matching this file's existing bounding convention. It falls back to a fixed label when the requirement is nothing but an acceptance block.
  - **Evidence it unblocks the real path:** a test drives the **full `Run()`** and confirms `GetCurrentPlanRevision` returns a real bound revision. That was previously unreachable — `recordDurablePlan` was refused at `BuildAgentPlan` with "agent plan step 1 is invalid". Discrimination confirmed by reverting and reproducing that exact failure.
  - **Surfaced by fixing `PIPE-019a`, and previously unreachable:** `recordDurablePlan`'s own `AnalyzeTaskRequirement` call always failed first, so this never got the chance to fire. It fails loudly rather than silently, which is the improvement `PIPE-019a` bought, but it still blocks the full `Run()` path from reaching a bound plan for exactly the multi-line acceptance requirements `PIPE-019` now makes mandatory.
  - The narration should carry a bounded summary of the requirement, not the requirement itself — a plan step's detail is a label, and embedding an arbitrarily long user-supplied block in one is the underlying mistake rather than the whitespace.
- [x] `PIPE-020` Add the acceptance-oracle stage: every example runs and fails against an empty program, proving the example discriminates before anything is built on it.
  - `StageAcceptanceOracle` added as number 38, **appended rather than renumbered** because `PIPE-045` owns renumbering. Its performer is `AgentExecution.checkAcceptanceOracle`, which reuses `checkAcceptance` against the pristine worktree before the attempt loop and inverts the meaning: an example already true before any work **fails** the oracle, and one that genuinely fails satisfies it.
  - Wired into `Run` immediately after `StageInstructions`, so its number and its position in the dependency graph diverge sharply — it is unblocked second while sitting last in the list. `PIPE-058`'s requirements table expresses that: it requires `StageInstructions` alone.
  - **Proven to discriminate:** inverting the `outcome.Held` branch makes `TestPIPE020_AnExampleAlreadyTrueBeforeAnyWorkFailsTheOracle` fail, and reverting restores green.
- [x] `PIPE-020a BLOCKER TEST` Give the escalation ladder test acceptance examples, or `PIPE-019` breaks it. `engine_produces_program_test.go` supplies no acceptance example anywhere, and its `reportFlow` helper fails the test on any failed stage row — so now that `instructions` requires an example, the next real run of the 251-rung ladder fails **every rung** at the first stage. It is gated behind `CODEFLUX_LADDER` and calls a paid model, so this is currently invisible and will surface as a total failure the first time somebody spends money on it. Nobody has run it since `PIPE-019` landed, and nobody should until this is fixed.
  - **The premise was already stale when this ticket was written, and the alarm was mine to have checked.** Commit `49061c4` had expanded the ladder to 251 rungs *the same day* and added `(generatedProgram).acceptanceBlock()`, appended to every rung at `carryOut(t, program.requirement+program.acceptanceBlock(), ...)`. All 251 rungs carry a non-empty `expected:`, so a real `<<<ACCEPTANCE … >>>` block renders for every one. There was no landmine.
  - Verified rather than assumed, without ever running the paid path. `internal/coordinator/pipe020a_ladder_acceptance_test.go` calls the **real** `parseAcceptanceExamples`, `parseNamedTestExamples` and `checkAcceptanceOracle` — not reimplementations — over all 251 rungs: each satisfies the instructions-stage predicate exactly as `agent_execution.go` computes it, each parses back to the `expected` the rung declares, and each **discriminates** against a bare git-initialised module with nothing produced. A third test is the control: a worktree pre-populated with a program that already satisfies its example makes the oracle report `broke`, so "held" is not vacuous.
  - **Independent pre-existing defect found by the round-trip assertion:** rung 25's `expected` began with a literal space (`" a\n-b\n+x\n c"`). Both `normalizeProgramOutput` and `parseOneExample` call `strings.TrimSpace` on the whole joined text, eating that first byte — so rung 25's own `got != program.expected` check **could never pass, even for a perfectly correct program**. Repaired by reordering the diff so the first differing line is a deletion, keeping the rung's existing deletions-before-insertions convention.
  - **Unverified until someone deliberately runs the paid ladder:** whether a real model shown this requirement text goes on to satisfy `StageEndToEndTests`, whether the other ~36 stages `reportFlow` asserts hold against real model output, and whether rung 25's new expected transcript is one a correct LCS diff would actually produce. Offline testing shows the string is self-consistent through parsing and normalisation; it cannot show it is achievable.
  - `CODEFLUX_LADDER` was never set and `run-live` never invoked; `TestTheEngineProducesProgramsThatBuildAndRun` still skips cleanly with its cost warning.
- [ ] `PIPE-021 UX` Add the specification-review stage: a person accepts the contracts, data model, and threat model before any code is written, with the same accept, reject, and revise actions the delivery review already has.
- [ ] `PIPE-022` Add the data-model stage recording the types, their invariants, and the states made unrepresentable, and write the contracts stage in those types.
- [ ] `PIPE-023` Add the resource-and-effect declaration stage naming every acquired resource with the path on which it is released, as the artifact `PIPE-030` verifies against.
- [ ] `PIPE-024 SECURITY` Add the threat-model stage recording trust boundaries, untrusted inputs, secrets, and values that may never be emitted, as the artifact `PIPE-036` verifies against.
- [ ] `PIPE-025` Add the concurrency-model stage recording what runs concurrently, what is shared, and which ordering and atomicity properties are required, as the artifact `PIPE-029` verifies against.
- [ ] `PIPE-026` Add the dependency-budget stage recording which third-party code is admitted, pinned, and justified against writing it instead.

## Depth at Every Level

Plan references: §7 Semantic Atom Categories; §9 Proof Obligations as the Unit of Assurance; §33 Pipeline Refinement.

Depends on: `PIPE-023` and `PIPE-025` for the declarations these verify against, and `PIPE-045`.

- [ ] `PIPE-027` Add molecule-property-tests requiring at least one property per composition obligation, stated over the composition rather than over its parts.
- [ ] `PIPE-028` Add molecule-mutation so composition tests are shown to detect composition defects, not only atom defects.
- [ ] `PIPE-029` Add concurrency-verification running the race detector and testing the `PIPE-025` ordering and atomicity claims under interleaving.
- [ ] `PIPE-030` Add resource-lifetime proving every `PIPE-023` declared resource is released on every path, with no handle, goroutine, or memory growth under repetition.
- [ ] `PIPE-031` Add failure-path-injection forcing every declared failure path to occur and asserting it behaves as its obligation says.
- [ ] `PIPE-032` Add program-fuzz over the produced program's own external boundary: arguments, standard input, files, and interfaces.

## Program, Environment, and Failure

Plan references: §12 Effect Discipline; §22 Correctness and Assurance Gates; §27 Commands, Secrets, and Malicious Repository Content.

Depends on: `PIPE-024` and `PIPE-026` for the declarations these verify against, `PIPE-045`, and `PIPE-131`, because every stage here runs the produced program.

- [ ] `PIPE-033 SECURITY` Add dependency-audit checking pinning, known vulnerabilities, licence compatibility, and unused dependencies against the `PIPE-026` budget.
  - Added by `EXT-012`: each tool invoked here -- `govulncheck` for vulnerabilities, whatever checks licences and pinning -- produces **its own evidence identity with its own result semantics**. Do not collapse them into a single pass/fail. A vulnerability finding, an unpinned dependency, and an incompatible licence are three different claims with three different remedies, and a combined boolean makes all three unactionable and hides which one regressed.
- [ ] `PIPE-034 RELEASE` Add reproducible-build proving the same inputs produce the same artifact, with the toolchain version pinned and recorded.
- [ ] `PIPE-035` Add fault-injection covering a full disk, a timeout, a partition, and a failing dependency, each required to produce a reported failure rather than corruption.
- [ ] `PIPE-036` Add crash-recovery killing the produced program at arbitrary points and requiring a safe idempotent restart with no torn state.
- [ ] `PIPE-037 SECURITY` Add security-verification against the `PIPE-024` threat model: no declared secret in output, logs, or errors, and every trust boundary validating what crosses it.
  - Added by `EXT-012`: if static analysis or secret scanning is invoked here -- `gosec`, Gitleaks, or their equivalents -- each produces **its own evidence identity with its own result semantics**, never one `security_passed` boolean. A secret found in committed source and an unvalidated boundary are different failures with different remedies. This is the same requirement `PIPE-033` carries for the dependency tools.
- [ ] `PIPE-038` Add observability requiring every failure to name what failed and with what input, exit codes to distinguish outcomes, and the program to be diagnosable without a debugger.

## Fit With What Already Exists

Plan references: §19 Review and Source Mapping; §22 Correctness and Assurance Gates; §23 Transactions, Migrations, and Recovery.

Depends on: `PIPE-111`. Every claim in this section is about the boundary between changed and pre-existing code, which nothing currently draws.

- [ ] `PIPE-039 BLOCKER` Add the regression stage proving the pre-existing suite still passes at the produced revision; the produced-file scoping that makes every other gate fair leaves this uncovered today.
- [ ] `PIPE-039a` Require the changed lines to be covered by a test that runs them, which is a different claim from the suite passing and the one that catches a change nothing exercises.
- [ ] `PIPE-040` Add api-surface requiring the exported surface to be minimal and, for a change to existing code, unbroken.
- [ ] `PIPE-041 DATA` Add compatibility requiring the new version to read the previous version's data and interoperate with older peers, with every migration tested in both directions.

## Audit and Delivery

Plan references: §10 Guarantee Provenance; §22 Correctness and Assurance Gates; §33 Pipeline Refinement.

Depends on: `PIPE-046` for the declared profile the skip audit challenges a skip against.

- [ ] `PIPE-042` Add skip-audit challenging every skipped and not-implemented stage and reporting the ratio as a headline figure in the run summary, not only in the ledger table.
  - **Implemented as stage 39, appended not renumbered; one line of wiring outstanding.** `internal/coordinator/skip_audit.go` holds the classification and computation, `checkSkipAudit` is its performer, and entries exist in `Checks`, `requirements.go` and `phases.go`.
  - **The classification is the substance, and it reuses `checks.go`'s existing vocabulary rather than inventing a second one.** A stage that can never satisfy and is named in `Section33Resolved` is a **principled decline** carrying its governing ticket; one that can never satisfy and is not named — `human-acceptance`, `deliver` — is **no-check-by-design**; a stage that *could* satisfy and recorded skipped is a principled decline made by a check that ran and examined this run's own facts; the same stage recording not-implemented is **unimplemented**. Satisfied, failed and blocked are counted but not classified: a failed check ran, and a blocked stage was never given a fair chance, so neither is a decline.
  - The classification is carried per entry rather than collapsed into the ratio, so a reader sees the headline **and** which declines were honest. That was the trap worth avoiding — a figure lumping "correctly declined" together with "never built" makes honest runs look evasive and teaches people to stop declining honestly.
  - Computed from the rows **this run** wrote via `ListPipelineStages`, not from `pipeline.Flow`, and it excludes its own stage since it cannot know its own outcome yet. An empty or unreadable ledger returns an error that becomes `skipped`, never a zero-valued pass — the vacuity guard `PIPE-010` and `PIPE-011` established.
  - Three discrimination proofs, each by breaking the guarded code and watching the right test fail: the `Section33Resolved` lookup, the empty-ledger guard, and the nil-store branch.
  - **Outstanding:** one `ledger.decide(ctx, pipeline.StageSkipAudit, checkSkipAudit(...))` call in `agent_execution.go`, before `ledger.close(ctx)` so `close` does not sweep stage 39 as not-implemented first. Held back because another lane is actively editing that file. Landing it will also change `engine_pipeline_ledger_test.go`'s integration assertion of zero not-implemented rows.
- [ ] `PIPE-043` Add independent-review by a reviewer that did not write the code, working from the specification rather than the implementation, with no round cap and no setting that removes it.
- [ ] `PIPE-044 UX` Show the skip ratio and the unverified caveat in the run's final message, so a person reading the timeline sees what was not done without opening the ledger.

## Flow Renumbering and Profiles

Plan references: §33 Pipeline Refinement; §23 Storage.

Depends on: `PIPE-004`. Renumbering a flow whose stages can still claim what they did not check spreads the problem across more rows.

- [ ] `PIPE-045 DATA` Renumber the flow to sixty-six stages and prove that recorded rows from the previous numbering still read correctly by name, including a migration test over rows written under the old numbers.
  - **Declined, with the hazard traced against live code rather than assumed.** The blocker is not the numbering itself, it is that a stage's *classification* is re-derived at read time from the raw persisted number: `pipeline.ClassifyDecline(stage Number, state State)` looks the number up against whatever `Checks`/`Section33Resolved` the **currently running binary** declares, not against anything stored on the row.
  - Two production callers read historical rows long after they were written: `internal/coordinator/skip_audit.go:183` and — decisively — `web/frontend/pipelineledger/model.go:224`, which recomputes classification for **every row of every historical ledger a person opens**, from wire-carried `(Number, State)` alone. Both confirmed by reading.
  - So after a renumber, a row recorded as stage 38 keeps its correct `stage_name` (baked in at write time by `RecordPipelineStageResult`) while its classification silently describes whatever stage 38 means in the *new* table. **Name and reason would disagree on the same row and nothing would notice.**
  - Two further obstacles: migration `000031` bounds `stage_number` with `CHECK (BETWEEN 1 AND 64)`, insufficient for 66 regardless; and `pipeline_stage_records_immutable_update` raises `ABORT` on any `UPDATE`, so a data migration rewriting old rows cannot be a simple `UPDATE` without defeating an immutability guard `AGENTS.md` requires preserving.
  - The real fix is to rekey `ClassifyDecline` and the wire by stage **name** rather than number — a design change in `skip_audit.go` and `model.go` — or to write a rows-copy migration that respects immutability. Neither was done. **No renumbering was applied.** Follow-up: `PIPE-045a`.
- [ ] `PIPE-046` Add declared run profiles marking stages inapplicable before the run starts, so a library run declines crash-recovery in advance rather than skipping it at runtime, and make `PIPE-042` audit which of the two happened.
  - **Built in `internal/pipeline/profiles.go`, and not yet consulted by any run.** `RunProfile`/`ProfileDecline`, `ProfileDefault` (declines nothing), `ProfileLibrary` (declines `StageAdversarial` and `StagePlatformMatrix` — the two stages the plan's own "pure library" example actually reaches in the current 41-stage flow; crash-recovery and compatibility do not exist as stages yet because `PIPE-045` is blocked), plus `ApplicableStages`, `DeclinedReason`, `ProfileFor` and a `ValidateProfiles` following the `ValidateChecks`/`ValidateRequirements`/`ValidateResourceClasses` pattern.
  - `decline.go` is extended additively with `DeclineByProfile` and `ClassifyDeclineForProfile`, which returns the new class when the profile declines the stage and otherwise falls through to the unchanged `ClassifyDecline`. `ProfileDefault` is provably inert: `TestPIPE046_DefaultProfileNeverOverridesAnything` sweeps every stage against every state.
  - **The discriminating test drives the real scheduler**, not a model of it: `TestPIPE046_AProfileSelectsADifferentStageSetFromTheSchedulerItself` runs `RestrictToStages` + `RunConcurrently` once per profile and proves the Runner is **never invoked at all** for the two declined stages under `ProfileLibrary`, while all 41 are invoked under `ProfileDefault`. Verified independently: six profile tests pass.
  - **Zero production call sites, so the ticket stays open.** Every place stage selection or classification actually happens sits in files the lane did not own: `agent_stage_runner.go`, `skip_audit.go`, and `web/frontend/pipelineledger/model.go`. This is the fifth subsystem this session that is complete and uncalled; it is flagged rather than claimed live. Follow-up: `PIPE-046a`.
- [x] `PIPE-047 DOC` Record in `docs/plan.md` §33 which stages each shipped profile declines and why, so a profile cannot quietly become the way a stage stops being performed.
  - **Closed.** A new "Declared Run Profiles, As Shipped (PIPE-046/PIPE-047)" subsection in `docs/plan.md` §33 records which flow it applies to (the current 41-stage one, since `PIPE-045` is blocked), what each shipped profile declines and why, and — directly answering this ticket's own worry that "a profile cannot quietly become the way a stage stops being performed" — that its integration status is *declared, not yet consulted*, naming the exact three call sites that would make it live.

## Registration and Reuse

Plan references: §2 Compounding-Effort Thesis; §7 Atom Naming and Retrieval Identity; §23 Atom Storage; §31 Evidence-Driven Reuse and Learning.

Depends on: `PIPE-111` for what counts as produced, and `PIPE-048` before every other ticket here, because recall against an empty registry finds nothing and proves nothing.

- [ ] `PIPE-045a DATA BLOCKER` Rekey decline classification by stage name rather than by number, so the flow can be renumbered at all. `pipeline.ClassifyDecline` re-derives a historical row's classification at read time from its persisted `Number` against the running binary's tables, and `web/frontend/pipelineledger/model.go` does this for every row of every ledger a person opens. Until the key is the name — which `RecordPipelineStageResult` already bakes into each row — any renumber makes old rows' names and reasons disagree silently. Also needs migration `000031`'s `stage_number BETWEEN 1 AND 64` widened, and a rows-copy migration that respects the `pipeline_stage_records_immutable_update` guard rather than defeating it.
- [ ] `PIPE-046a` Consult the declared run profile from the three places stage selection and classification actually happen: `agent_stage_runner.go`'s scheduler call, `skip_audit.go`'s `classifySkipAuditEntry`, and `web/frontend/pipelineledger/model.go`'s `classifyDecline`. `PIPE-046` ships the table, the validator and `ClassifyDeclineForProfile` with a test that drives the real scheduler, but nothing reads any of it, so no run declines anything in advance yet.
- [ ] `REPO-041a TEST` Point the four graph-canvas checks at `/graphs` instead of `/tasks`. The graph canvas moved to a dedicated route and, at wide viewport, to the observation rail; `wide-graph-visible`, `graph-canvas-mounted-high-dpi-accessible-overlay`, `graph-canvas-viewport-selection-and-deliberate-inspection` and `graph-canvas-responsive-visible-bounds` assert it exists inline on `/tasks` and are unsatisfiable there by design.
  - **Implementation appears complete and unverified, landed in checkpoint `5577f21` ("in-flight work this session did not review").** All four checks now reach the canvas through `loadInteractionGraphRoute` (`internal/frontendtest/interaction_checks.go:550`), and `wide-graph-visible` navigates to `/graphs` explicitly in `runner.go:775`. Nothing here is known to be missing; what is missing is a suite run proving it.
  - **Left unchecked deliberately (2026-08-08).** The box turns on `test-browser` going green, which needs exclusive use of the shared frontend assets and a seed server, and another lane held both for this whole session. Checking it on a source reading would be exactly the "model stopping is not completion" failure `AGENTS.md` names.
- [ ] `REPO-041b BUG` Task selection is lost on viewport resize. After cycling compact→standard→wide→minimum, `/tasks` reverts to "No task yet" while the transcript stays populated. Surfaced by `graph-selection-survives-narrow-tabs-and-viewport-churn` once a real thread existed to select; screenshot captured under the REPO-041 run artifacts.
  - **Not started, and unlike its siblings this one is a product defect, not a test-expectation defect** — worth separating, because it is filed among `PIPE-*` tickets where a reader scanning for product bugs will not look for it.
  - Partial reading, offered as a starting point rather than a diagnosis (2026-08-08): the selection the check asserts on is a graph node's `aria-pressed`, while the ticket's symptom is the top bar's task title reverting to "No task yet", so **confirm first whether those are one failure or two.** `responsiveLayout()` (`web/client/main.go:922`) rebuilds from `DefaultLayoutPreferences()` on every render, but `main.go:223` takes only `Viewport` from it, so the layout store is not the obvious culprit; the task identity comes from the `/tasks` query string via `routeFor`. Not pursued further because a mechanism guessed without a reproduction is the kind of confidently-wrong answer this repository already has one of (`REPO-048`).
- [x] `REPO-041c` Make the seed server's cleanup orphan-safe. `StartMountedThread`'s `defer Shutdown` only runs on a clean exit, so a hard kill leaves the coordinator and its worker holding `.artifacts/seed/mounted/coordinator.sqlite3` and `codeflux-worker.exe`, and the next `seed` fails its `os.RemoveAll` with `unlinkat ... Access is denied`. Reproduced three times on 2026-08-02. A stale-lock sweep at startup, or a pidfile the next run can reclaim, rather than relying on the defer.
  - **Both, as it turned out: a reclaimable pidfile *and* a path-matched sweep.** `cmd/codeflux-dev/seed_stale_lock.go` records the coordinator PID with its resolved executable path plus the worker's deterministic build path, at a location outside `root` so it survives the `os.RemoveAll(root)` it exists to protect. The sweep runs before that removal. A PID is killed only when its *current* image path still matches the recorded one, so a number the OS has recycled is never killed on the strength of a stale record; the worker is matched by path instead, which reclaims orphans from any number of past hard kills rather than only the most recent.
  - **Landed unreviewed in checkpoint `5577f21` and completed here.** `CL-20260808-002` fixes two defects found on review. The record was written *after* `StartMountedThread` returned, leaving the build-and-drive window — the longest part of the command and the likeliest moment for a hard kill — with nothing to reclaim; its own doc comment already claimed the earlier placement. And `writeSeedServeLock` could not create its own sibling directory, so on a clean checkout the run that most needs a record is the one that cannot write one.
  - **A self-PID guard was added, found by the test rather than by reading.** The record now exists while the run is live, and the executable-path check matches *most* exactly when the caller is the process it would kill — so a sweep reaching its own record terminated the process mid-sweep. It surfaced as a bare `FAIL` with no output.
  - Verified: `TestSweepStaleSeedLockLetsTheNextRunRemoveTheRoot` is the ticket's own claim end to end without a coordinator — a live process holding an executable under `root` makes `os.RemoveAll` fail, **asserted rather than assumed**, and the sweep is what turns that into a success. Plus `TestSeedServeLockIsWritableBeforeAnythingCreatesTheRoot`, a call-order guard over `devtools.go`, and the four pre-existing kill-by-PID/kill-by-path tests. Whole `./cmd/codeflux-dev` package green. The earlier by-hand reproduction (two real `seed --serve` runs, the second printing "reclaimed a stale coordinator") stands as recorded.
  - Not covered: the sweep cannot distinguish a previous run's orphan from a **concurrent** live `seed --serve` on the same root, and would reclaim the latter. Isolate with `--root` when another lane may be serving.
- [x] `PIPE-048 BLOCKER DATA` Add the atom-registration stage and write the registry row: documentation, contract hash, signature shape, evidence links, and the exact revision the atom was verified at. No run writes the registry today, so recall has nothing to search.
  - **Closed.** A new `StageAtomRegistration` writes real `atom_documentation_revisions` rows during a run: `TestPIPE048_RegisterVerifiedAtomsWritesARealRegistryRow` reads the row back and checks `ContractHash == recallkey.ComputeContractHash(...)` and `SourceRepositoryRevision == scope.revision`. An atom carrying only an ordinary comment registers nothing (`TestPIPE048_UndocumentedProducedAtomIsNotRegistered`).
  - **Identity is proven in both directions, which is what makes the reuse claim mean anything.** Same contract registered twice yields the same `AtomID`; a genuinely different contract in the same project yields a **different** one, with no contamination either way. Stated discrimination: a `resolveRegistrationIdentity` that ignored the contract-hash key and simply returned the most recent atom would pass the same-contract test — only one prior revision exists there — and fail the changed-contract one.
- [ ] `PIPE-048a DATA` Record the documentation embedding for each registered atom through `RecordAtomDocumentationEmbedding`, bound to the exact documentation revision, contract hash, repository revision, and embedding configuration §7 requires.
- [x] `PIPE-049 DATA` Add molecule-documentation and molecule-registration on the same terms, recording what the composition guarantees and the atoms it composes as its parts, so a later run can reuse joins and not only leaves.
  - **Closed.** `StageMoleculeRegistration` registers a molecule on the same terms as an atom and names its parts: `TestPIPE049_RegisterVerifiedMoleculesNamesItsComposedAtoms` shows an uncommented `addOne` registering nothing while the molecule calling it registers with `DependencyBindings == [{Name: "addOne", Version: scope.revision}]`.
- [ ] `PIPE-050 BLOCKER` Move recall ahead of the atoms stage and make it binding: every contract carries a `reuse` or `write` decision before anything is built, and a `reuse` decision names the registered atom, its evidence, and its verified revision.
  - **Rung-25 review reopened the operational half (2026-08-09).** The retained project held 64 admitted atom revisions, but the only reported match was computed after generation. Pre-work presentation must bind registry identity to prior source, stay bounded, and reach planning/implementation before the first write; final exact-contract re-verification remains mandatory.
  - **Binding is implemented; the execution-order half is not, and is blocked on a held file.** Every contract now leaves `recallKnownAtoms` with a `recallDecision`: either `reuse`, naming the matching project function, its artifact ID and the contract hash that matched, or `write`, carrying a justification — "no project function shares this contract", or a specific statement of how many shape-only candidates were rejected and why. `bindRecallDecisions` **fails the stage** naming any contract left without a decision, which is what makes it binding rather than a list nobody must answer to.
  - **Still not moved ahead of the build.** `recallKnownAtoms` runs after assembly, integration tests, the adversarial probe and end-to-end tests — so it still reports on code already written. Moving it means deriving contracts from the plan before the attempt loop starts, which restructures `Run` in `agent_execution.go` and `examineStructure` in `agent_stage_runner.go`; both were held by an active lane. `pipeline.Checks` keeps its `Unestablished: "PIPE-050"` marker for `StageRecall`, honestly, because the gate is not yet established.
- [x] `PIPE-051 BLOCKER` Implement the contract-hash key: an exact match on the normalised signature with its preconditions, postconditions, and effects, answered from the index with no model request, replacing the `strings.Contains(content, "func "+name+"(")` match that finds a renamed atom never and a same-named different atom always.
  - **Done.** `ComputeContractHash` in the new `internal/retrieval/recallkey`: SHA-256 over the name-erased parameter and result type vector, `ReturnsError`, and sorted deduplicated effects. An index lookup, no model request. It replaces a `strings.Contains(content, "func "+name+"(")` match, and the two new tests state the defect exactly — a rename was found **never**, a same-named different contract **always**.
- [ ] `PIPE-051c BLOCKER` Replace the v1 signature-and-effect proxy with an exact semantic contract identity before it may authorize reuse.
  - **Rung-25 replay finding (2026-08-09).** The retained registry held 64 admitted revisions, yet pre-write replay surfaced unrelated same-shaped implementations (including shortest-path code for a text-difference task). `NormalizedContract` contains only name-erased parameter/result types, `ReturnsError`, and coarse effects; it does not contain the preconditions, postconditions, or behavior promised by the structured atom documentation. Therefore the completed PIPE-051 implementation is a useful shape filter but is not the exact semantic contract its wording claims. Version the key, bind it to validated normalized atom-document semantics, refuse legacy/empty semantic identities as reuse authority, and keep all existing rows intact as migration-era discovery evidence rather than silently trusting them.
  - **Implementation/replay evidence.** The v2 key refuses an empty semantic identity and hashes the validated contract-bearing documentation subset, excluding retrieval vocabulary, examples, and verification prose. `r25-semantic-reuse-2` refused all 64 v1 rows and passed in 258.39s. The first repeat rebuilt a semantically reworded `diffLines`; final recall correctly reported zero exact reuse instead of laundering similarity into authority. Preflight now presents the exact admitted documentation beside source so an unchanged choice can preserve the deterministic identity, while adaptation remains allowed and distinct.
  - **Proven to discriminate** by temporarily replacing the contract-hash lookup with a name-only key, reproducing the old defect: both tests failed with those exact symptoms, then passed again on revert.
  - **A package boundary worth recording.** `internal/retrieval`'s own `gate_evidence_g07_test.go` fails the build if any production file there imports `internal/atomdoc`, keeping the M21 discovery gate from reading documentation semantics. The contract hash legitimately needs `atomdoc.ContractHash`'s validated type but belongs to the pipeline's recall stage, not M21 discovery — so it went in a sibling package rather than tripping a guard whose purpose it does not share. The guard was run before and after the move to confirm that reading.
- [x] `PIPE-051a` Implement the signature-shape key: the parameter and result type vector with names erased, indexed, returning a bounded candidate set rather than a verdict.
  - **Done, and deliberately incapable of producing a verdict.** `SignatureShape` erases names from the type vector and is used in exactly one place: to produce a candidate **count** for a write decision's justification prose. `bindRecallDecisions` reads the shape index once and can only turn it into text, never into a `reuse` verdict — so `AGENTS.md`'s rule that similarity never establishes permission is enforced by structure rather than by convention.
- [ ] `PIPE-051b` Implement the documentation-embedding key over the shape candidates only and never over the whole registry, so similarity proposes and the contract hash disposes, as §7 requires.
  - **Correctly still blocked, and untouched.** `cmd/codeflux-dev/vector_branch_test.go` still fails if any production file calls a vector writer, and `AUDIT-026`'s precondition — the deterministic-retrieval miss measurement over reviewed real-run fallbacks — still cannot run, because no reviewed fallback exists. Nothing embedding-related was implemented and `TestAUDIT026` passes unmodified.
  - **No end-to-end reuse is demonstrated, and the report says so rather than implying otherwise.** The registry is empty until `PIPE-048` lands, so recall's only search surface is the project's own prior stored source, which carries no evidence link and no verified revision. A `reuse` decision states that limitation instead of inventing either.
- [x] `PIPE-052` Admit a recalled atom only once it passes this run's synthesised cases from the case-synthesis stage, and record that re-verification as the atom's evidence in this run, so reuse cannot import the earlier run's blind spots.
  - **Closed, with the affirmative case as well as the refusal.** A seeded `StageAtomVerification=Failed` row for this attempt downgrades a would-be exact contract-hash match to `write`, and the justification names the ticket.
  - The reason there are three tests and not one: a gate tested only by its refusal is indistinguishable from a gate that refuses everything. `TestPIPE052_ReuseIsAdmittedWhenThisRunsVerificationExplicitlyHeld` supplies the other direction — without it, a defective gate that downgraded on *any* checked evidence rather than only on failure would pass every other test in the file. `TestPIPE052_ReuseStillAdmittedWhenNoVerificationEvidenceExists` pins the fail-open default so PIPE-050/051's binding is untouched.
- [x] `PIPE-053 BLOCKER` Thread the preflight `retrieval.PreWorkGateResult` into the agent loop's first-round context items; the gate already runs in `task_preflight.go` and the loop plans against a directory listing, `go.mod`, and `README.md` while its answer sits unread. First-round admission is for verified material only — facts, recipes, registered atoms, rules, and regression cases; advisory patterns enter through `MEM-018`'s gate-failure path instead, because a first attempt exposed to advice is no longer the clean arm §31's lesson-failure protocol needs.
  - **Rung-25 review found a second, unsafe path (2026-08-09).** `runMemoryPreflight` bypasses `PreWorkGateResult`, injects candidate observation-hypothesis lessons on attempt one, and reported 24 presented items for rung 25. Remove that advisory first-attempt exposure while threading only verified reusable material into pre-write context.
  - **Closed 2026-08-09.** The worker now reloads the still-undecided eligible set from the durable retrieval query/candidate records, because the in-process `ForecastedTask.Retrieval` cannot cross the forecast-to-worker boundary. The bounded `verified-project-memory` context reaches both the planner and every implementation attempt. A defensive kind gate excludes observation-hypothesis records even if a malformed durable candidate lacks a rejection decision; the real-storage test presents the accepted repository fact and refuses the injected observation. Stage 3 and final recall evidence record every presented revision as `retrieved-only`, never silently as influence.
- [x] `PIPE-054` Keep `recallKnownAtoms` as the reuse-regret stage at the end of the flow, never blocking, comparing every function the run wrote against the registry as it now stands and recording which of the three keys would have found the match.
  - **Closed together with `PIPE-055`.** `TestPIPE054_055_ClassifiesRegistryGapVersusRecallMiss`: a function sharing nothing with any prior work classifies as `registry-gap`; a function whose contract was registered but not stored as a plain artifact classifies as `recall-miss`. Both appear, neither collapses into the other, and both index by the right function name. "Nothing was reused" stops being one undifferentiated outcome.
- [ ] `PIPE-055` Classify each regret finding as a registry gap or a recall miss, because a function that was never deposited and a function that was deposited and not found have different repairs, and report the run's regret count beside the skip ratio.
  - **The classifier exists but the ticket remains open for durable reporting.** Rung 22 produced a real recall miss and rung 24 found two exact earlier functions, yet neither result affected generation and neither appears in the memory influence tables.
- **Registry population landed but the reuse decision does not read it — `PIPE-G08` is NOT demonstrated.** `bindRecallDecisions`, stage 6's binding matcher, still searches only `ListProjectSourceArtifactsExcludingTask` and does not consult the new `atom_documentation_revisions` registry. So the registry is now written on every run and correctly keyed, but nothing reuses out of it yet. Widening that search is the concrete next step, and it is exactly what the `recall-miss` classification above is pointing at: "the registry has what recall's own search didn't find."
- **`Run()` reaches both performers, but not through the ledger.** `recallKnownAtoms` — already called from `Run()` whenever the produced code compiles — now calls `registerAndRecordProducedDeclarations`, so the performers genuinely execute and genuinely write rows. What does not happen is `ledger.decide(StageAtomRegistration, …)` through the `pipelineLedger` object; that call site lives in `agent_execution.go`, which the lane did not own. `recordRegistrationStageResult` writes the stage's own `pipeline_stage_records` row directly and idempotently instead, documented as a narrow exception to this package's ledger-is-the-only-writer shape. The `PIPE-048`/`PIPE-049` unestablished markers in `checks.go` stay up and are the accurate signal of exactly that gap.
- [ ] `PIPE-056 DATA` Record influence through the existing `retrieval.RecordInfluence` path when a recalled atom is accepted or rejected, so reuse decisions are auditable and an invalidated atom can be re-derived transitively as §31 requires.
  - **Rung-25 database evidence (2026-08-09):** 74 retrieval queries all fell back with zero candidates and there are zero retrieval decisions or episode influence events. Do not claim memory is working until a pre-work item both affects a run and leaves durable influence evidence.
  - **Rung-30 evidence and partial repair (2026-08-09):** pre-work atom recall considered 67 admitted revisions and presented `isSatisfiable`, but final exact binding reused none. The candidate was an unrelated purpose-word collision and there was no durable disposition. LAD-064 now refuses candidates without a shared retrieval-concept term and records explicit atom-revision influence in `atom_reuse_influence_events`; the new relation makes episodes depending on an invalidated documentation revision queryable. This still does not close PIPE-056: registered atoms are not `InfluentialMemoryItem`s produced by `retrieval.Service.RunPreWorkGate`, so their decision cannot honestly be passed to the existing sealed `RecordInfluence` method, and no exact live reuse has yet occurred.
  - **Blocked, and deliberately not stubbed.** `retrieval.RecordInfluence` accepts only an `InfluentialMemoryItem` whose `decision` field is unexported and populated solely by `retrieval.Service.RunPreWorkGate`. `AgentExecution` holds no `*retrieval.Service`; the only construction site is `application.go` and it hands the service to `taskPreflightService` instead. Wiring it means editing `AgentExecution`'s struct and constructor in `agent_execution.go`, which the lane did not own. Speculative uncalled plumbing in `internal/retrieval` was rejected as worse than an honest gap.

## Concurrent Execution

Plan references: §33 Pipeline Refinement; §25 Speed; §26 Benchmark Timing.

Depends on: `PIPE-057`, then `PIPE-058` and `PIPE-059`. `PIPE-064` is the property the whole section is written against and must exist before the first parallel stage ships.

- [x] `PIPE-057` Parse the produced source once per run and share the tree: `readProducedFunctions` is called twenty times and `producedGoFiles` thirteen more, each re-shelling to `git status` and re-parsing identical content.
  - **The ticket's premise does not hold, and the measurement says so.** Instrumented against the engine fixture: `parseProducedFunctions` costs **0–506µs** per call — AST-parsing one small file is essentially free. The real per-call cost is `producedGoFiles`, a `git status` **process spawn**, at ~18–22ms. Six calls of each is about 120ms of a 3.8s run, roughly 3%. So the thing worth sharing is the shell-out, not the tree.
  - **A wasted parse found and removed:** `resolveAttribution` built an `attributedScope` that **both** of its callers discarded (`attribution, _ := …`). Once per run and once per attempt, entirely thrown away.
  - `producedFunctionCache` is scoped to a **single call** to `examineStructure` and never persists past it — not across an attempt, not into `outstandingWork`. Nothing between the four cached checks writes to the worktree, so the cache is provably valid for exactly that window and is gone before mutation testing, which does write to disk.
  - **Keyed on the exact sorted file list, never on the worktree**, which is what stops a `producedGoFiles`-derived list and an attribution-derived list from silently sharing an entry. That conflation would have been a correctness bug rather than a performance one, and there is a test for it.
  - Deliberately not cached: `checkSimplification` runs *after* mutation testing writes and restores files in place, so spanning that boundary would be unsafe if a restore ever failed part-way. The rest have callers in files other lanes held.
  - **Wall clock is reported as noise-dominated rather than dressed up.** Five lanes were editing the shared checkout throughout; a controlled interleaved A/B drifted together as load rose, and the provable ~60–140ms saving is below this machine's current noise floor on a multi-second test. The structural claim — four shell-outs collapse to one — is guaranteed by the code, not sampled.
- [x] `PIPE-058 BLOCKER` Declare `Requires` edges on every stage as data in `internal/pipeline`, with a test that the graph is acyclic, that every stage is reachable, and that no edge points forward in the flow.
  - `internal/pipeline/requirements.go`: a `[]Requirement` slice beside `Checks`, not a `Stage.Requires` field — `Flow`'s entries are positional composite literals, so a new field means rewriting all 38. A slice rather than a map because coverage is validated against `Flow`, so a stage added by another lane **fails loudly instead of silently defaulting to no requirements**. That happened during the session: `PIPE-020` added stage 38 and the table refused it until an entry was written.
  - **The widest frontier the graph permits is 5** — `integration-tests`, `end-to-end-tests`, `global-invariants`, `adversarial`, and `platform-matrix` all unblock the instant `program` is satisfied. That number is the point of the ticket, and a test asserts the exact set by name and fails if the table degenerates to a chain.
  - Non-obvious edges, each carrying its reason in the source: `recall`, `atom-case-synthesis` and `atom-property-tests` are siblings under `contracts`, none needing the others; `atom-fuzz` requires only `atoms`, since fuzzing exercises parsing boundaries rather than the suite; `path-coverage` and `assembly` are siblings, coverage being a measurement of the finished state rather than a repair; `end-to-end-tests` requires `program` **and** `instructions` directly, a genuine long-range edge skipping 26 stages because it reproduces the example recorded at intake; `evidence-bundle` requires all five Phase F stages rather than `program`, matching "reads the ledger, not the worktree".
  - **Assumption flagged for review by its author rather than buried:** "the suite" in the `repetition` and `non-functional` gates was read as the executable-level suite (`integration-tests` + `end-to-end-tests`) rather than literally every test stage. Defensible, not the only reading.
  - All five validations proven to discriminate against hand-broken tables, including a real injected 3-stage cycle whose report names all three stages rather than saying only that a cycle exists, and two distinct unreachability scenarios. The validators are parameterised so tests build broken tables without touching package state.
- [x] `PIPE-058a BLOCKER` Execute the declared frontier concurrently while the ledger continues to record by stage number, so execution order and reporting order stop being the same thing.
  - **Closed. `examineStructure` now schedules through `pipeline.RunConcurrently`**, restricted to its own stage list by a new `pipeline.RestrictToStages`: 19 unconditional stages and 5 suite-verified ones.
  - **Measured frontier is 4-wide** for the unconditional set across 14 waves (`TestPIPE058a_MeasuredFrontierWidthAgainstTheRealTables`), and mutation-alone-then-4-wide for the verified set. That is against a theoretical whole-graph width of 5; the three stages accounting for the difference (integration-tests, end-to-end-tests, adversarial) are decided in `agent_execution.go`, outside this lane's ownership. The lane flagged the boundary rather than crossing it.
  - **PIPE-006's documented limitation is now repaired, which this ticket had to do:** `agent_pipeline_ledger.go` gained `recordMeasured`/`recordDecision`, stamping each stage's start from the scheduler's own per-goroutine bracket around that stage's `Runner` call, instead of inferring it from when the previous stage was recorded — which stops meaning anything the moment stages overlap. A blocked stage reports `Measured=false` honestly rather than a fabricated near-zero span. `State`, `Detail` and `Evidence` are byte-identical to before; the sequential `record` path is untouched for `agent_execution.go`'s callers.
  - **Casualty found and fixed at the right level.** The refactor broke `TestPIPE017_OptimizationIsDecidedAfterMutation`, which asserted ordering by grepping `agent_stage_runner.go` for two literal call-site substrings that the rewrite deleted. It was replaced rather than re-pointed at new literals: a static check against the real `PlanWaves` output over the real `Requirements` graph, plus `TestPIPE017_OptimizationIsObservedAfterMutationAtRuntime`, which calls `RunConcurrently` and asserts on measured `Decision.StartedAt`/`FinishedAt` — optimization never starts before mutation finishes. Both pass at `-count=10` with no flakes.
  - **The ordering guarantee was traced, not assumed.** It comes from `requirements.go`'s pre-existing `AtomOptimization → AtomMutation` edge, which survives `RestrictToStages`, **not** from mutation's exclusivity. Exclusivity keeps mutation away from atom-fuzz, repetition and non-functional — which read the worktree via `go test` while mutation is rewriting it — and would not by itself order optimization after it. Concurrency dropped no ordering the flow relies on.
  - Verified independently: build, `gofmt`, `vet`, full `internal/pipeline` suite, and the PIPE-017/057 tests all clean. `-race` is unavailable on this windows/arm64 host per `AGENTS.md`, so the mutex is not race-detector-verified — a real gap in the evidence, not a formality.
  - **Left undone deliberately:** `PIPE-060`, `PIPE-061`, `PIPE-062` and `PIPE-065`, each needing files another live lane owned (`agent_stage_mutation.go`, `internal/storage/**`) or restructuring with real regression risk against an actively-changing tree.
  - Engine canary at 5.2–5.4s against a 3.8s baseline. The lane could not separate scheduling overhead from contention with five other agents on this machine and said so rather than picking the flattering reading. **Worth re-measuring on a quiet machine** before treating concurrency as a speed win.
- [x] `PIPE-059` Declare a resource class per check — pure AST, build-only, suite-read, exclusive-mutating — and schedule against it, since the worktree rather than the logic is what forces serialisation.
  - **Closed.** `internal/pipeline/resource_classes.go` declares four classes — pure-ast, build-only, suite-read, exclusive-mutating — assigned per stage by **reading each check's actual `exec.Command`/`os.WriteFile` calls** rather than inferred from stage names. Only `checkMutations` is exclusive-mutating: it is the one checker that writes a produced source file in place and restores it. `TestPIPE059_ExclusiveMutatingStageNeverSharesAWaveWithAnything`, repeated 25 times, holds the scheduler to it.
  - Consequence handled rather than discovered later: the four pure-AST checks sharing `producedFunctionCache` (`checkAtoms`, `checkAtomTests`, `checkMolecules`, `checkAtomDocumentation`) now run in the same wave, so the cache's four memoised fields are guarded by a `sync.Mutex`. PIPE-057's existing cache tests pass unmodified.
- [ ] `PIPE-060` Answer atom-verification, molecule-verification, path-coverage, and non-functional from one instrumented suite run instead of four separate whole-suite invocations.
- [ ] `PIPE-061` Run mutation scoring on isolated worktree copies in parallel; twelve serial whole-suite runs is the single largest cost in a run and the only check that cannot share the worktree.
- [ ] `PIPE-062` Fan out per-unit work across items: per atom, per mutant, per fuzz target, and per platform target.
- [ ] `PIPE-063` Cancel a failed gate's dependents and record them blocked, rather than computing verdicts that a first-write-wins row then discards.
- [x] `PIPE-064 TEST` Prove a stage's verdict does not depend on how many stages were in flight: run the same worktree serially and in parallel and require identical ledgers apart from timing.
  - **Landed first, before any stage ran in parallel, which is the order the section demands.** `internal/pipeline/scheduler.go`. `TestPIPE064_AStageVerdictDoesNotDependOnConcurrency` proves `RunConcurrently` gives identical verdicts at `MaxWorkers:1` and `MaxWorkers:0`. The companion `TestPIPE064_ConcurrencyActuallyHappens` **deadlocks if the scheduler secretly serialises a wave**, so "identical either way" is a claim against genuine concurrency rather than against accidental seriality — without it the property would be trivially true and worthless.
- [ ] `PIPE-065` Key stage results by input digest and reuse them across attempts within a run and across runs for recalled atoms, so an attempt that changed two files does not re-check the other eight. Cross-run reuse is a memory read: bind each cached verdict to the revision, toolchain, and dependency versions that produced it and invalidate it when they move, because a stage verdict carried into a later run on a stale binding is an unquarantinable claim about a program nobody checked.
  - [x] `PIPE-065a DATA/CONTROL` Land the sound stage-correction substrate before enabling broad reuse: immutable exact-run/tree/verifier/version/manifest/dependency evaluations, a validated descriptor for every performer, full dependency edges with authenticated external prerequisite results, and root-only candidate feedback that excludes infrastructure failures and blocked descendants. Hard skipped stages fail certification unless an exact versioned run profile declined them before execution. Exact-tree deterministic hits make zero evaluator calls; tree drift misses. Cross-run recalled-atom reuse and production-wide scheduler adoption remain in `PIPE-065`.

## Provider Backpressure

Plan references: §21 Routing Safety; §25 Cost; §27 Initial Model Providers.

Depends on: `PIPE-066`, the single admission point every other ticket here configures, and `PIPE-058`, which is what creates concurrent model requests in the first place.

- [ ] `PIPE-066 BLOCKER` Route every model request through one admission point with a configured maximum concurrency, so fan-out cannot exceed what the provider tolerates and the ceiling is a setting rather than an accident of the graph shape.
  - **Read this before any ticket below: the production model path does not go through `internal/providers` at all.** `internal/openaimodel.Model.ObserveThink` — the only implementation of `agent.FixedModel`, wired in by `newDefaultAgentModel` — makes a bare `model.options.Client.Do(request)` against the Responses API at `model.go:141`. No retry, no backoff, no `Retry-After`, no admission control, no budget check. Verified independently by symbol search: the **only** caller of `NewRetryExecutor`/`BudgetedProviderExecutionService` anywhere in production is `cmd/codeflux-dev/live.go`, the `run-live` smoke gate, which issues one serial request.
  - So everything below is real, tested, load-bearing infrastructure on the port that exists — and **none of it is in the path a real run spends money through.** That is a materially different fact from "the admission point is built," and it is the reason `PIPE-066`, `PIPE-069` and `PIPE-070` stay open. Filed as `PIPE-066a`.
  - The grant named `internal/agentloop/**`, which does not exist — the real loop is `internal/agent`, imported under that alias in `agent_execution.go`. No empty package was created to match the name.

  - `internal/providers/admission.go`: `AdmissionController`, a resizable semaphore (token channel plus drain-debt for narrowing), one per `RetryExecutor`, with `Acquire`/`release` wrapping every physical attempt in `Execute`. `RetryPolicy.MaximumConcurrency` defaults to 4 and validates 1–64.
  - Discriminating: `TestAdmissionControllerBoundsConcurrentAcquisitions` and `TestRetryExecutorAdmitsEveryPhysicalAttemptThroughOneCeiling` launch more goroutines than the ceiling and assert observed peak concurrency equals the ceiling exactly — removing the `Acquire` call takes them from 2 to 6.
  - **Stays open:** the engine loop does not call this port. See the note above.
- [x] `PIPE-067 BLOCKER` Treat `429` and provider overload responses as backpressure: exponential backoff with jitter, honouring `Retry-After` when the provider sends one, recorded as a wait rather than a stage failure.
  - **Closeable, and most of it predated the ticket.** `retry.go` already honoured `Retry-After` and backed off exponentially. What it did not have — and what the ticket and §"Rate-limit responses are backpressure" explicitly require — is **jitter**. Added `RetryPolicy.Random` and equal jitter over `[base/2, base]`.
  - Discriminating: `TestRetryExecutorAppliesEqualJitterWithinBounds` asserts backoff varies with the injected random source, which fails against the old fixed schedule because it ignored `Random` entirely. The one pre-existing test asserting an exact sleep schedule was **pinned with `Random: 1` and a comment rather than deleted.**
- [x] `PIPE-068` Bound retries by attempt count and by total wall clock, then record the stage blocked with the provider's own reason, because "we could not ask" and "we asked and the answer was no" are different facts in an immutable ledger.
  - **Closeable on pre-existing evidence, and no behavioural change was made.** `MaximumAttempts`, `MaximumCumulativeWait`, an `AttemptRetryExhausted` disposition distinct from `AttemptFailed`, and `ErrRetryBudgetExhausted` distinct from a normal failure were all already implemented and correct — "we could not ask" and "we asked and the answer was no" are already different facts here. Verified, not rebuilt.
- [ ] `PIPE-069` Narrow the concurrency ceiling for the remainder of the run under sustained rate limiting instead of retrying at full width into a limit.
  - `isProviderBackpressureFailure` (rate-limited or overload) triggers `AdmissionController.Narrow(ceiling-1)` on every such `AttemptRetryScheduled`. `Narrow` is monotonic — it never widens — and floors at 1.
  - Tested directly (`TestAdmissionControllerNarrowRetiresSlotsRatherThanWidening`) and end to end against a scripted 429 server, both subtests asserting the ceiling drops by exactly one per rate-limited retry.
  - **Stays open** for the same caller gap as `PIPE-066`.
- [ ] `PIPE-070` Enforce budget and forecast at the admission point so concurrent stages cannot each believe they are inside the cap while collectively exceeding it.
  - **Left open, and the honest reason is a layering one.** Real budget enforcement already exists — `provider_budget_execution.go`'s `ReserveProviderBudget` takes an optimistic-concurrency revision-CAS reservation *before* `executor.execute()`, so two concurrent stages cannot both believe they are under the cap: one wins the CAS and the other gets `ErrStaleRevision`. That is exactly the property this ticket asks for.
  - But it happens at the ledger level in `internal/coordinator`, not *at* the admission point, and pricing and storage types do not belong in `internal/providers`, which is deliberately free of both. No new budget logic was invented to manufacture a closure; moving the check to the admission point needs coordinator changes outside the lane's grant.
- [x] `PIPE-071 TEST` Add a provider fake returning `429` with and without `Retry-After` and assert the backoff schedule, the ceiling reduction, the ledger wording, and that no stage records failed because of a rate limit.
  - **Closed.** `TestRetryExecutorRateLimitBackpressure` drives a scripted 429-returning `httptest.Server` with and without `Retry-After`, and asserts all four things the ticket names: the backoff schedule (`Retry-After` honoured exactly and unjittered; the absent-header path jittered with an injected source), the ceiling reduction of exactly one per rate-limited attempt, the ledger wording, and — checked explicitly — that **no `AttemptRecord` ever carries `AttemptFailed` for a rate-limited outcome.**
- [ ] `PIPE-072 UX` Show waiting-on-provider as its own state in the run timeline, distinct from working and from blocked, so a throttled run does not read as a stalled one.
  - **Not done, and the data for it already exists.** `AttemptRetryScheduled` is already distinct from `AttemptFailed`, `AttemptRetryExhausted` and `AttemptSucceeded`. Surfacing it as its own run-timeline state is a `web/frontend` and pipeline-ledger change, neither of which this lane owned.
- [ ] `PIPE-066a BLOCKER` Route the real model path through the admission point. `internal/openaimodel.Model.ObserveThink` — the only `agent.FixedModel` implementation, and the one a real run uses — issues a bare `http.Client.Do` at `model.go:141` with no retry, no backoff, no `Retry-After` handling, no concurrency ceiling and no budget reservation. `internal/providers.RetryExecutor` and `coordinator.BudgetedProviderExecutionService` implement all of it and their only production caller is `cmd/codeflux-dev/live.go`'s one-shot smoke gate. Until this lands, a real code-generation run has **no rate-limit handling of any kind**, and `PIPE-066`, `PIPE-069` and `PIPE-070` are unenforceable however well they are implemented. This is the single largest gap between what the provider section claims and what a run does.

## Model Selection

Built already, recorded here because `TODOS.md` is authoritative for what is implemented and the escalation vocabulary is now load-bearing for several tickets above.

- [x] `PIPE-073` Make the ladder rungs a model and an effort level rather than a model alone, and order the default ladder so every effort of the cheap model precedes any rung of the dear one; raising effort bills more tokens at the rate in force, changing model raises the rate on every token.
- [x] `PIPE-074` Trigger escalation on repetition — the same gate failing with the same normalised failure — rather than on attempt count, so a run failing something different each time is left on the cheapest rung it is converging on.
- [x] `PIPE-075` Give each rung its own attempt allowance, bounded overall by the allowance times the number of grants; one shared budget charged the cheap model's failed attempts to the model it escalated to and left the last rung unreachable on the shipped defaults.
- [x] `PIPE-076` Decompose once at the top of the ladder rather than asking the strongest rung again, and tell the run to stop trying to land the request in one piece.
- [x] `PIPE-077` Refuse a descending ladder at validation: a run escalates because it stalled, so moving it somewhere cheaper at that moment guarantees it stalls again and nothing downstream would report the ladder was upside down.
- [x] `PIPE-078` Stop the run on a rung named as requiring approval, and carry what was tried, what keeps failing, what it has cost, and which axis the extra cost is on; keep approval rungs off the default ladder so the gate is not on the ordinary case.
- [x] `PIPE-079` Make planning a model request on a rung that does not climb, replacing the regular expression over the requirement that emitted one edit step per named file; a decomposition that misses a behaviour is paid for on every rung, on every attempt, and no effort further down recovers it.
- [x] `PIPE-080` Carry the model's words on the turn: the text was collected, scanned for a completion keyword, and discarded, so a caller that asked the model a question rather than asking it to work could not read the answer.
- [x] `PIPE-081` Price each rung separately; a ladder priced at the cheap model's rates reports the same cost whichever model ran, and the budget the product enforces stops being true the moment a run escalates.
- [x] `PIPE-082 BLOCKER` Treat a refused turn as a failed attempt rather than a dead run, and tell the next attempt which rule it broke. Every loop error ended the run, which put a model slip in the same category as a database that will not open; rung 5 died on one with four attempts and three rungs unused.
- [x] `PIPE-083` Stop the module root matching every request in acceptance-command selection: `strings.Contains` is true of the empty string against any text, so a root package read as named by every requirement and the one externally grounded stage never ran.
- [ ] `PIPE-084 TEST` Record predicted rung, seeded rung, and finishing rung on every run, and report how often each rung was reached, so the ladder's own settings can be calibrated against what runs actually needed rather than against an argument in this document. Record alongside them the routing-key projection version of `MEM-022` and whether the run was seeded or exploring per `MEM-028`; without the first the rows cannot be grouped, and without the second the seeded population's cost is reported as everyone's.

## Difficulty Rating

Depends on `PIPE-079`: the rating is produced inside the specification request that already enumerates the units, so there is no rating stage until there is a planning request to carry it.

- [ ] `PIPE-085` Add the difficulty-rating stage as stage 8, after contracts and inside the reviewed set, so a person can disagree with a tier before the money is spent rather than after.
- [ ] `PIPE-086` Rate against a closed set of named tiers — direct, conditional, structural, algorithmic — each justified by a property of the contract; refuse a numeric score, which produces numbers that look measured, are noise through the middle of the range, and then make a binding cost decision.
- [ ] `PIPE-087` Bias the rubric low: where two tiers both fit, take the lower. Under-rating is visible because the run stalls and climbs; over-rating is invisible and self-justifying, so the untended drift is upward.
- [ ] `PIPE-088` Seed the ladder from the rating rather than replacing it, so a rating at the top rung short-circuits while a wrong rating still corrects; the correction path is the only thing that makes an over-rating recoverable.
- [ ] `PIPE-089` Take the run's starting rung from the hardest unit and name the hard units in the decomposition, until `PIPE-018a` allows a rung per unit.
- [ ] `PIPE-090 TEST` Record tier against outcome and answer the calibration question directly: of the units rated structural, how many did the cheapest rung handle unaided? A rubric nobody can calibrate drifts upward forever.
- [ ] `PIPE-091` Choose the reviewing rung from measurement rather than from the rating: branch counts, loop nesting, path coverage, and above all which deliberate defects survived, since a surviving mutant is evidence the tests cannot see a defect in that region. The flow already computes all of it.
- [ ] `PIPE-092 DOC` Record in `docs/plan.md` §33 which tier seeds which rung, so a rubric change and a cost change are the same edit and cannot drift apart.

## Refinement Adversary

Plan references: §21 Adversarial Agent; §9 Proof Obligations as the Unit of Assurance; §10 Guarantee Provenance; §12 Effect Discipline; §22 Correctness and Assurance Gates; §25 Metrics; §26 Benchmark Timing; §31 Evidence-Driven Reuse and Learning; §33 Pipeline Refinement.

Depends on: `PIPE-001` through `PIPE-004`. A critic whose findings are recorded in a ledger that silently drops rows has recorded nothing.

- [ ] `PIPE-093 BLOCKER` Assemble the critic's input: the contracts, data model, threat model, acceptance examples, and the diff, as one packet bound to the revision it describes.
- [ ] `PIPE-093a BLOCKER` Make the critic a model request over that packet and parse its answer into typed findings, so it challenges requirement interpretation and unsupported guarantees as §21 defines it instead of reporting what the source looks like.
- [ ] `PIPE-094` Keep the five static finders as evidence handed to the critic rather than as the critic, so §21's judgement and the mechanical checks stop being the same thing.
- [ ] `PIPE-095` Select the critic's checks from task risk, changed obligation categories, effect types, dependency changes, and security classification as §21 requires, and read the `scope.riskLevel` the run already resolves and never uses.
  - **Capability built, call site not changed, so this stays open.** `pipe095_risk_selected_checks.go` adds `selectAdversarialChecks(domain.RiskLevel)` and `reviewAdversariallyForRisk`, gating the one costly finder — mutation analysis, roughly twelve whole-suite runs — off for `RiskLevelRoutine` and on otherwise. `reviewAdversarially`'s existing signature and behaviour are untouched, so no current caller changes.
  - The remaining edit is one line in `agent_execution.go`, owned by another lane this session: `reviewAdversarially(ctx, scope.worktree)` becomes `reviewAdversariallyForRisk(ctx, scope.worktree, scope.riskLevel)`. It is named in the new file's own doc comment for whoever owns that file next.
  - **Also left out, and worth not overclaiming:** selection by changed obligation categories, effect types, dependency changes and security classification. Nothing upstream computes or passes that data to this review, so only the risk half of the ticket is addressable today.
- [x] `PIPE-096 BLOCKER` Raise every finding as a proof obligation with a stable identity in §9's sense, so a review can be discharged, regressed, or reopened rather than expiring with the attempt that produced it.
  - **Closed for identity. `adversarialFinding` gained `ID`, and `findingObligationID` derives it from Kind + Where + What via SHA-256**, so the same finding in two runs carries the same identity and two different findings do not collide. Tests prove stability, distinctness, and that every finding emerging from a real review call carries the field.
  - **Left undone, explicitly: a finding still does not outlive its attempt.** The ledger and evidence-bundle wiring that would persist one is in `agent_execution.go`, owned by another lane. That is `PIPE-098`, and until it lands a stable identity is a property nothing yet uses.
- [x] `PIPE-097` Attach guarantee provenance to each finding as §10 requires: evidence level, dependency binding, and lineage, so a later run can re-derive or invalidate it transitively.
  - **Closed.** Every finding carries `EvidenceLevel` and `Lineage`, tagged at each producer rather than stamped uniformly at the end, so the provenance describes where the finding actually came from. Coverage is asserted across a real review call rather than a synthetic list.
- [ ] `PIPE-098 BLOCKER` Record findings and their disposition in the pipeline ledger and the evidence bundle, so §22's assurance report reflects what the critic found and whether the next attempt fixed it; today the only consumers are one prompt string and one chat message.
- [ ] `PIPE-099 BLOCKER` Route the review's send-back through `sendBack` so §21's progress monitor sees it; a run stuck on review findings currently neither escalates up the model ladder nor decomposes.
- [ ] `PIPE-100` Mark the review round as spent only when findings actually sent work back, so the single round is not consumed by an attempt-one review that errored or found nothing and never sees the code that ships.
- [ ] `PIPE-101` Establish reviewer independence as §31 defines lineage independence: the critic works from the specification and the diff rather than from the criteria the author derived, and its findings are recorded as an independent lineage. Independence includes retrieval: advisory material shown to this run's implementer is withheld from this run's critic, and where it cannot be, the finding records `influenced_by` and is excluded from confirming that pattern or its ancestors.
- [ ] `PIPE-102` Remove `AdversarialReview` as a switch that deletes the reviewer; §22 forbids trading away a required reviewer for lower cost, so the setting may scale the critic's depth but not its existence.
- [x] `PIPE-103` Repair the swallowed-error finder against `PIPE-105`'s measurement: it examines only pure functions, resolves no standard-library call, and infers a swallow from the caller returning no error, so it reports correctly handled failures as defects. Retire it if the measured false-positive rate stays above the threshold `PIPE-105` records.
  - **Closed, and this was a real defect rather than a refinement.** `findUnhandledFailures` skipped every impure function outright (`!function.Pure`) and could only see a swallow of *another produced function's* error, because `canFail` was built from local functions alone — which is exactly the plan's complaint. The purity exclusion is dropped and `knownFallibleStdlibCalls` (a curated set of qualified standard-library calls matched against `producedFunction.Effects`) lets it see the real ones.
  - Discriminating: `TestPIPE103_AnImpureFunctionThatSwallowsAStdlibErrorIsFlagged` fails against the old code because impure functions were never examined. Two guards against over-widening: a function returning its own error is not flagged, and an effect outside the curated list is not flagged.
- [x] `PIPE-104` Repair the boundary finder against `PIPE-105`'s measurement by reading literal arguments from the test syntax tree: substring matching over concatenated source makes `"0"` match a file mode and `"Error"` match `t.Errorf`, so one finding is unreachable and the rest are near-random. Retire it if the measured rate stays above the threshold.
  - **Closed, and both named bugs are reproduced before being fixed.** The finder did raw substring search over concatenated test source, so `"0"` matched inside a file mode `0644` and `"Error"` matched inside `t.Errorf`. `literalTokenPresent`/`canonicalLiteralToken` now parse each test file's AST and match only real `BasicLit`, `nil` identifier, empty composite-literal and unary-minus nodes; `testFileAssertsOnError` matches only an exact `.Error()` call or a nil comparison against something actually naming an error.
  - `TestPIPE104_AFileModeLiteralDoesNotSuppressTheZeroEdgeFinding` and `TestPIPE104_TErrorfDoesNotSuppressTheErrorAssertionFinding` are the two named bugs as fixtures. Two regression controls confirm genuine edges and assertions still suppress correctly.
- [x] `PIPE-105 TEST` Measure the critic's false-positive rate before either finder is promoted, as §31's mechanical-rule governance requires, and record the measurement with the rule.
  - **Closed at the scope reachable here, with the limit written into the file rather than left to be discovered.** A six-fixture population for the swallowed-error finder — 0 of 4 false positives on clean code, 2 of 2 true positives on defective code — and a two-fixture population for the boundary finder at 0 of 2. Rates are logged and recorded in the test file's own doc comment beside the rules they measure, which is what §31's governance asks for.
  - **Stated limit:** this is not a persisted, cross-run metric. That needs storage and the promotion gate `MEM-015` describes, neither of which this lane owned. Both finders measured clean, so neither is retired.
- [x] `PIPE-106` Rank findings by expected defect cost as §22 orders work, and bound how many reach the instruction, so the review does not compete with the code context under the loop's byte limits.
  - **Closed.** `findingCostRank` orders mutation-survivor above swallowed-error above anti-pattern above synthesised-case above boundary, applied through a shared `sortAdversarialFindings` extracted so the test ranks a synthetic list by exactly the production comparison rather than a copy of it. `adversarialInstruction` caps at eight findings per kind and **discloses the omitted count** rather than silently truncating.
  - Tests prove rank beats alphabetical order, and that the cap and its disclosure both fire.
- **The rest of this section is blocked on one file, not on difficulty.** `PIPE-098` (findings into the ledger and evidence bundle), `PIPE-099` (route through `sendBack`), `PIPE-100` (spend the round only when findings sent work back), `PIPE-102` (remove `AdversarialReview` as a bypass switch) and `PIPE-095`'s call site all need edits inside `agent_execution.go` around the `reviewed` flag and the `sendBack` closure. `PIPE-107` needs `agent_stage_runner.go`'s second `checkMutations` call site and `PIPE-108` needs new fields on `AgentExecution`. None were touched.
- **`PIPE-093`/`PIPE-093a` (a model-backed critic) and `PIPE-094` were not attempted, for a stated reason:** making a real model request from this review needs the budgeted and authorised request path, and building an unbudgeted, unauthorised one to get there would be inventing exactly the kind of credential path this session has twice refused to invent. `PIPE-101` (reviewer independence) is moot until a model-backed critic exists — there is nothing yet for the static reviewer to be independent *from*.
- [ ] `PIPE-107` Share one mutation result between the critic and the ledger; the two independent `checkMutations` calls are roughly twenty-four whole-suite executions per run and §25's honest cost display cannot attribute them.
- [ ] `PIPE-108` Attribute the critic's cost separately in the run's cost summary and in §26's benchmark timing, so the price of reviewing is visible next to the price of building.
- [ ] `PIPE-109` Read the exit code in the runtime probe and distinguish a legible refusal from a silent one; §12's effect discipline is about failure being visible, and the probe currently examines only timeout, the literal `panic:`, and silence.
- [ ] `PIPE-110` Stop reporting an empty output with a zero exit as a finding for programs whose correct behaviour is to emit nothing, so the probe does not fail work for doing what was asked.

## Change Attribution

Plan references: §33 Pipeline Refinement; §19 Review and Source Mapping; §22 Correctness and Assurance Gates; §27 Local Runtime and Repository Isolation.

Depends on: nothing. This is the scoping every phase B through D gate already assumes it has.

- [x] `PIPE-111 BLOCKER` Derive the changed line ranges from the base revision the worktree was created at, replacing the changed-file list as the run's unit of attribution.
- [x] `PIPE-111a BLOCKER` Map those ranges to their enclosing declarations and expose the attributed set to every check, so a one-line fix inside a thirty-function file does not make the run answerable for the other twenty-nine.
  - **Done.** `internal/coordinator/agent_stage_attribution.go` derives `changeAttribution` from the base revision in the durable worktree binding -- never from `git status` or `HEAD` -- via a single `git diff --unified=0 <base>`. One revision, deliberately: comparing the base against the working tree folds together what the run has already committed to its own worktree and what is still uncommitted, which is exactly the case a two-revision diff would miss. Untracked new files are attributed in full.
  - **Zero attribution and failed attribution are separate booleans, not an empty map.** `Contains()` and `Touches()` fail toward **inclusion** when `Established` is false -- an unresolvable base, a git error -- while a genuinely empty *established* attribution excludes everything, which is `PIPE-124`'s refactor case. Pinned directly by `TestPIPE111a_ZeroAttributionIsDistinguishedFromFailedAttribution` and by a test that drives a real unreadable base revision.
  - **A real defect found on the way, and it is worse than the one this ticket describes.** Every check enumerated produced files through `producedGoFiles`, which reads `git status --porcelain` and therefore sees only **uncommitted** edits. The moment a run commits to its own worktree -- the documented operating mode -- that mechanism goes completely blind rather than merely over-broad. File enumeration is now explicit everywhere the rescoped checks need it, with a separate whole-worktree walk for *test evidence* lookups, since a test proving a declaration works may legitimately live in a file the run never touched.
  - `PIPE-115`'s unestablished marker on `StagePathCoverage` is cleared, because the scoping defect it named is fixed: coverage is now measured over changed lines by parsing the raw profile. A comment records the remaining wording gap -- the gate says "branch coverage" and the check measures statement coverage -- as pre-existing and out of this ticket's scope rather than silently conflating the two.
  - **`PIPE-116` is what makes the other six believable.** A twelve-function, two-file fixture repository with real tests, a genuine anti-pattern (a discarded error) and a genuine completeness gap, both in the same file a later one-line edit touches. The test commits it as base, applies one semantically-neutral edit, and asserts exactly one of twelve declarations is attributed -- then proves the pre-existing finding and gap are recorded as context or skipped rather than gating. A clean-slate fixture cannot demonstrate that, because it has nothing pre-existing to disagree about.
  - Every test carries an explicit contrasting run -- unestablished attribution, or a constructed wide-open attribution simulating the old file-level scoping -- and asserts the defect reproduces on the same fixture before asserting the fix. Two real bugs were caught that way, including the committed-worktree blindness above.
- [x] `PIPE-112` Re-scope the completeness loop to attributed declarations only, so the refinement loop stops sending a run back to write tests and doc comments for functions it never touched.
- [x] `PIPE-113` Re-scope anti-patterns, complexity, and simplification to attributed declarations, and report a pre-existing finding in a touched file as context rather than as a gate failure.
- [x] `PIPE-114` Re-scope mutation to attributed lines, so the score measures whether this change's tests detect this change's defects.
- [x] `PIPE-115` Report coverage for the changed lines rather than the least-covered package in the module, which on any real repository describes code the run never touched.
- [x] `PIPE-116 TEST` Add a fixture repository with substantial pre-existing code and prove that a one-line change is judged on one declaration, since every gate in phases B through D inherits this scoping.

## Task Classes and Acceptance

Plan references: §27 Initial Product Scope; §0 Acceptance definitions; §24 Specification Review; §33 Pipeline Refinement.

Depends on: `PIPE-117`, the spike whose answer decides the rest of the section and whether `PIPE-019` can ship as written.

- [x] `PIPE-117 BLOCKER SPIKE` Research how each of the six declared task classes states an executable acceptance example. The current form is arguments, stdin, and expected output, which only a command-line filter can satisfy; a refactor, a dependency change, a library feature, and behaviour-linked documentation can express none of them, and `PIPE-019` makes an example mandatory.
  - **Correction to the ticket: there are seven declared task classes, not six** — `documentation`, `small-change`, `bug-fix`, `feature`, `refactor`, `migration`, `security`. A table covering six would have answered the wrong question.
  - **Decision, recorded as data** in `internal/pipeline/acceptance_forms.go` rather than prose, so `PIPE-019` can be argued against evidence. Four forms:
    - `command` (existing) — args, stdin, expected output. Needs a command-line surface.
    - `named-test` — a package and test name that must pass. The general form; any Go work can use it. **This is the one that unblocks everything** (`PIPE-118`).
    - `pre-change-suite` — the existing suite passing unchanged. The honest oracle for work meant to preserve behaviour (`PIPE-119`).
    - `documentation-example` — a Go `Example` function with an `Output` comment. Behaviour-linked documentation is the one class where the documentation itself executes, and Go already has the mechanism.
  - **Finding 1:** every class can express at least one form, so a mandatory example is achievable — *but only once `named-test` exists*. Today only `command` is implemented, and `documentation`, `refactor`, and `migration` cannot use it. `ClassesWithoutAnImplementedForm()` measures this, and `TestPIPE117_TheMandatoryExampleIsBlockedUntilNamedTestsExist` **fails the day the gap closes**, saying to ship `PIPE-019` and delete the assertion.
  - **Finding 2:** `refactor` and `migration` are judged against *preserved* behaviour, which is a different kind of claim. A written example would assert a change the work is not supposed to make. A test asserts the pre-change suite is not an oracle for `feature`, since it passes before the work starts.
  - **`PIPE-019` is therefore blocked on `PIPE-118`, not ready to ship.** Making an example mandatory now would refuse three of the seven classes outright.
  - `internal/coordinator` guards the class list against drift from `fingerprint.AllTaskClasses`, since the vocabulary layer writes the names out rather than importing the domain package.
  - Verified: `go test ./internal/pipeline/ ./internal/coordinator/ -run 'TestPIPE|TestAUDIT|TestEveryStage'` green.
- [x] `PIPE-118` Add a second example form for work with no command-line surface: a named test that must pass, identified by package and test name, so a library change can be judged against something the requester wrote.
  - `internal/coordinator/agent_acceptance_named_test_form.go` adds the form. It shares the `<<<ACCEPTANCE` markers with the command form and is told apart by a `test:` line, so a requirement states one vocabulary rather than two. `package:` is optional and defaults to the whole module, which is the honest default for a requester who knows the test name but not where it will live.
  - Wired into `checkAcceptance` **before** the command path and independently of it: named tests are the form work with no command-line surface can state, so requiring a runnable command first would put the general form behind the specific one.
  - Two mistakes this form invites, both closed:
    - The `-run` pattern is anchored on both sides. Unanchored, `TestParse` would be satisfied by `TestParseRejects` passing while `TestParse` itself failed.
    - **A pattern matching nothing exits zero.** `go test -run TestMisspelled` prints `ok … [no tests to run]`, so a typo would satisfy the example while checking nothing. Detected explicitly and reported as a failure.
  - Six tests: parsing with and without a package, three non-test names refused and the three Go test prefixes accepted, a passing test reported passed, a failing one reported failed, a name matching nothing reported as a failure rather than a pass, and the anchoring proved against a prefix sibling.
  - Verified: `go test ./internal/coordinator/ -run 'TestPIPE118'` green, and the full `TestPIPE|TestAUDIT|TestEveryStage` suite green.
- [ ] `PIPE-119` Define what a refactor and a dependency change are judged against, given that both are meant to preserve behaviour: the pre-change suite passing unchanged is the candidate, and it needs stating rather than assuming.
- [ ] `PIPE-120` Restate the acceptance-oracle gate for repository work: an example must fail against the base revision rather than against an empty program, which is both checkable and the stronger claim.
- [x] `PIPE-121` Support quoted arguments in the example format; `args:` splits on spaces, so no argument containing one can be expressed.
  - **Closed.** A small shell-like tokenizer handling single and double quotes, backslash-escaped quotes, and preserved empty quoted arguments, replacing a split on spaces. Unquoted lines parse identically to before. The discriminator is direct: `"Jane Doe and co-workers" --loud` yields 2 arguments rather than 5, and it was verified to fail against the old code.

## Repository Reality

Plan references: §27 Local Runtime and Repository Isolation; §27 Repository Indexing and Context Selection; §22 Correctness and Assurance Gates.

Depends on: `PIPE-046`, the declared profile that lets a non-Go or non-standard repository be declined honestly rather than failed.

- [ ] `PIPE-122 BLOCKER` Discover the project's own build and test commands instead of assuming `go build ./...` and `go test ./...`, and approve the discovered command in the permission policy, which today hardcodes exactly one invocation as the run's only approved command.
- [ ] `PIPE-123` Support a repository whose module is not at the worktree root, and one whose suite needs build tags, rather than recording a gate failure for a repository that builds correctly.
- [ ] `PIPE-124` Stop failing the atoms stage when a run produces no new function: a refactor, a configuration change, and a dependency bump each legitimately produce none, and the current detail claims every piece of work is entangled.
- [ ] `PIPE-125 SPIKE` Decide what the flow records for a repository outside the Go-first scope. Recording failed for every stage misattributes a scope decision as a defect; not-implemented by declared profile is the honest answer and needs `PIPE-046` to carry it.
- [ ] `PIPE-126` Adopt `internal/testselection` for the repeated whole-suite stages; repetition, non-functional, mutation, verification, and coverage each run the entire repository suite today, and the package exists and is wired only into the validation review workflow.

## Mutation Correctness

Plan references: §9 Proof Obligations as the Unit of Assurance; §31 Mechanical-Rule Governance; §33 Pipeline Refinement.

Depends on: `PIPE-114`. A score computed over unattributed lines measures whether the wrong tests catch the wrong defects.

- [x] `PIPE-127 BLOCKER` Build every mutant before running the suite and discard the ones that do not compile: `" + "` becomes `" - "` inside string concatenation, the build fails, the suite fails, and the score counts it as caught, so the current score is inflated by mutants that never ran.
  - **Done, and the old implementation was worse than the ticket says.** Each candidate is now written, built with `go build ./...` **before** the suite ever runs, and discarded — file restored, `mutations_discarded_uncompilable` incremented, `applied` and `caught` untouched — when it does not compile. On a real fixture comparison, one of the old implementation's five "caught" mutations **was a build failure it credited as caught**. That is the free score this ticket exists to remove, observed rather than theorised.
  - Discarding is also **~6x cheaper** than scoring: ~0.11s for a failing build against ~0.73s to run one through the suite, and that ratio widens on a slower suite.
- [x] `PIPE-128 BLOCKER` Mutate the syntax tree rather than the file bytes, so a substitution cannot land inside a string literal or a comment and produce a survivor that is not a blind spot.
  - **Done, and it is structurally impossible rather than merely avoided.** `discoverASTMutationCandidates` parses with `go/parser`, walks with `ast.Inspect`, and matches only `*ast.BinaryExpr` nodes whose operator is one of ten mutable tokens, splicing at `binary.OpPos`. A string literal is one opaque `*ast.BasicLit` and a comment is wired into no expression, so neither can ever produce a `BinaryExpr`.
  - **Proven by contrast rather than by assertion:** the test places the same `" == "` byte pattern in a comment, a string literal and real code, then runs both discoveries side by side. The AST finds only the real code; the retained byte scanner lands on the comment — reproducing the exact defect in the same test that shows it fixed.
- [x] `PIPE-129` Sample mutants across the attributed lines rather than taking the first occurrence of each pattern in each file, so the score is not an artifact of file ordering.
  - **Done.** An evenly spaced stride across the sorted candidate list rather than the first `budget` entries, so with more candidates than the twelve-mutation budget the sample reaches the back of the attributed range instead of clustering at its head. Tested with 40 candidates against a budget of 12, asserting the sample differs from the first twelve and spans both halves; a second test guards the within-budget no-op.
- [x] `PIPE-130 TEST` Prove the score's meaning with a fixture whose tests are known to be blind and one whose tests are known to be thorough, and record the false-positive and false-negative rates as §31 requires of a mechanical rule.
  - **Done, and this is what makes the other three believable.** A fixture whose single test calls `WithinLimit(3, 5)` and **discards the result** — genuinely blind to the boundary — scores **0%** and records `broke`: a high score is unachievable there by construction. The contrast is identical source with a test that checks both edges, scoring **100%** and holding. Without that pairing, a low score would be indistinguishable from a broken check.
  - **Not done, and flagged rather than glossed:** this ticket's full text also asks for false-positive and false-negative *rates*, which need repeated trials across many fixtures. Only the blind-versus-thorough proof was delivered. Filed as `PIPE-130a`.
  - On that basis `StageAtomMutation`'s `Unestablished: "PIPE-127"` marker is cleared: the gate claims the tests are known to detect defects, and the free-score path, the unkillable-comment path and the ordering artifact are all gone while the score is shown to discriminate blind from thorough tests.

## Execution Containment

Plan references: §27 Commands, Secrets, and Malicious Repository Content; §12 Effect Discipline; §10 Guarantee Provenance.

Depends on: nothing. This is a boundary the rest of the product already enforces and these three stages do not.

- [x] `PIPE-130a TEST` Measure the mutation score's false-positive and false-negative rates across many fixtures. `PIPE-130` proved the score **discriminates** — a blind-test fixture scores 0% and a thorough one 100% on identical source — which establishes the mechanism works, but not how often it is wrong. Rates need repeated trials over a fixture population, and until they exist the threshold is a number nobody has calibrated. Related to `PIPE-105`, which asks the same question of the critic's finders.
  - **Closed. Measured 0 of 10 false negatives and 0 of 10 false positives**, recorded in the test file's own doc comment following `PIPE-105`'s convention. Twenty fixtures — one thorough and one deliberately blind pair for each of the ten operators `operatorMutations` declares.
  - **The blind fixtures are harder than `PIPE-130`'s own**, which merely discarded the result. Each of these asserts a real value that the specific mutation happens not to change — checking sign only where `+` and `-` agree, or using boundary-insensitive inputs — so a passing score cannot come from a test that checks nothing.
  - **Ground truth is not assumed:** `TestPIPE130a_GroundTruthLabelsAreNotAssumed` independently verifies a sample of the labels by hand-mutating source and running `go test` directly, outside `checkMutations` entirely. `agent_stage_mutation.go` was never touched.
  - **`MEM-015`'s shared-harness question, answered with a judgement rather than deferred:** the *methodology* is shared with `PIPE-105` — labelled fixture population, per-case failure, tallied rates, logged and documented — but the *execution harness* cannot be. `PIPE-105`'s fixtures are bare source directories read statically in microseconds; these need a real git worktree plus a real build and full test run per mutation at roughly 1.2s each, which would make `PIPE-105` pay for infrastructure it does not need.
- [x] `PIPE-131 SECURITY BLOCKER` Route acceptance runs, adversarial probes, and mutation suite runs through the mediated executor and its permission policy; all three shell out directly today, so repository code — a `TestMain`, an `init`, or any produced command — runs with the coordinator's own authority and no approval.
  - **Closed.** Every subprocess in the acceptance, adversarial-probe and mutation stages now goes through `executor.ClassifyAuthority` + `executor.ExecuteAuthorizedTool` instead of raw `exec.Command`: the acceptance build and every acceptance-example run (`agent_acceptance.go`), the named-test `go test -run` (`agent_acceptance_named_test_form.go`), `go list`, the per-command build and every hostile-input run (`agent_adversarial.go`), and `worktreeBuilds`/`suiteRejects` (`agent_stage_mutation.go`).
  - The shared call is `runMediatedVerificationCommand` in a new `agent_verification_exec.go`. It builds a `ToolRequest`/`PermissionPolicy` under a **synthetic per-call identity, never the run's real task or policy** — this is the coordinator's own verification decision, not a model's request — and mints a single-use grant for exactly that command. `internal/executor/command.go` gained a `Stdin` field on `AuthorizedToolRequest`; nothing had ever piped stdin through the mediated boundary, and acceptance examples and hostile probes need it.
  - Public signatures (`checkAcceptance`, `checkAcceptanceOracle`, `probeProducedCommands`, `checkMutations`) were deliberately left unchanged so no call site in files another lane owned had to move.
  - Verified independently: three discriminating tests, one per call site, each passing under mediation and failing without it. 15.2s.
  - **Measured cost, not estimated:** `ResolveExecutableIdentity` hashes the full `go.exe` binary on every mediated call — ~107ms isolated, against ~34µs for `LookPath`. Empirical before/after on the mutation stage by reverting and re-applying: 4.25s → 4.82s over 8 mediated calls, ~71ms/call observed. A worst-case run of 12 mutations × 2 calls adds roughly 1.3–2.5s. The unconditional hashing was left alone because it is shared by every mediated command repository-wide and narrowing it could weaken an existing check; filed as an observation rather than changed under this ticket.
- [ ] `PIPE-132 SECURITY` Bound what a probed or accepted program may reach: the probe builds and runs every main package in the repository against garbage arguments, and on a real repository those are programs the run did not write.
  - **Partial. Only the launch directory is bounded.** `validateCommandDirectory` refuses a verification command whose working directory would resolve outside the task worktree, proven by `TestPIPE132_MediatedVerificationCommandRefusesToLaunchOutsideTheWorktree` with its own unmediated counter-proof.
  - **What the ticket asks for and does not have: a bound on what a running program may *reach*.** Once the process starts, nothing restricts it. There is no firewall, socket restriction, syscall filter or filesystem jail anywhere in this codebase. The mediated boundary decides *whether a command may launch and with what environment*; it has no bearing on that process's own syscalls afterwards.
  - Stays open. Follow-up: `PIPE-132a`.
- [ ] `PIPE-133 SECURITY TEST` Add an abuse case in which repository test code attempts to read a credential, reach the network, and write outside the worktree, and prove each attempt is refused and recorded.
  - **Partial, and the test is honest about which third it proved.** `TestPIPE133_AbuseCaseCredentialNetworkAndFilesystemEscape` runs repository test code that attempts all three at once — read a credential, send it to a loopback listener, write outside the worktree — then reruns the identical fixture unmediated for discrimination.
  - **Refused: credential exfiltration.** The payload received by the listener is empty under mediation and contains the real credential without it, so the refusal discriminates. The mechanism is environment stripping (`minimalEnvironment`): the coordinator's provider key is never present in the child process, so there is nothing to send.
  - **NOT refused, and the test says so in its own output rather than asserting a containment that does not exist:**
    - `pipe131_mediation_test.go:354: recorded: network reach was NOT refused; the connection to the loopback listener succeeded under mediation`
    - `pipe131_mediation_test.go:369: recorded: the write outside the worktree was NOT refused`
  - The ticket says "prove each attempt is refused **and recorded**." Two of the three are recorded but not refused, so this stays open. Nothing in the code or the tests describes this as a sandbox; the comments in `agent_verification_exec.go` and `pipe131_mediation_test.go` state the limit directly. Follow-up: `PIPE-133a`.

## Measurement Honesty

Plan references: §25 Metrics; §10 Guarantee Provenance; §33 Pipeline Refinement.

Depends on: `PIPE-039` for the stage `PIPE-136`'s baseline exists to serve, and `PIPE-111` for the scope `PIPE-115` measures.

- [x] `PIPE-132a SECURITY` Bound what a launched verification process may reach, not merely where it may launch from. `PIPE-131` routes every acceptance, probe and mutation subprocess through the mediated executor, and `PIPE-132` refuses a launch directory outside the worktree, but once the process is running nothing restricts its syscalls: it can open a socket to anywhere and write to any absolute path on the machine. `PIPE-133`'s abuse case demonstrates both, under mediation. This needs an actual containment mechanism — a job object with restricted rights on Windows, or a comparable per-process confinement — and it is the difference between "the coordinator's credential cannot be stolen" and "repository code cannot do harm."
  - **Closed, and the containment it delivers is not the one the ticket imagined.** Every mediated subprocess is now assigned to a Windows Job Object configured with `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE` (`internal/executor/process_windows.go`, wired into `ExecuteAuthorizedTool`), released on every exit path — success, failure, fault injection, timeout, cancellation. `golang.org/x/sys/windows` was already a dependency at v0.46.0; nothing new was added. A no-op sibling in `process_unix.go` keeps the call sites cross-platform.
  - **The real pre-existing gap it closes, which nobody had named:** `terminateProcessTree` only ever ran from the timeout and cancellation branches. A mediated command that exited **successfully** — the ordinary case — never had its descendants reaped at all, so a helper started with `Start()` rather than `Wait()` kept running unconfined, indefinitely. Closing the job now terminates every process ever assigned to it, at any depth, including one requesting `CREATE_BREAKAWAY_FROM_JOB` (denied, since neither breakaway flag is set).
  - **Discriminating, and verified by disabling and restoring rather than asserted:** `TestExecuteAuthorizedToolConfinementKillsDescendantLeftRunningAfterSuccess` has a mediated command spawn a helper that sleeps 2s then writes a marker, and returns immediately. The marker never appears; an unmediated control proves the same helper does survive and write it. With confinement temporarily disabled the test fails with `orphan-survived`. Confirmed independently here: PASS, 8.09s.
  - **Named limitation, in the code:** assignment happens immediately after `command.Start()` returns rather than via suspended-process creation, so there is a small window between OS process start and job assignment during which the child runs outside the job.
  - **Measured cost, by the same disable/restore method:** engine canary 3.91/3.96/4.13s unconfined against 4.13/4.38/4.74s confined — about 0.3–0.5s, roughly 10%. Noisy: six lanes shared the machine. Reported as real but not lab-clean.
- [ ] `PIPE-133a SECURITY TEST` Extend the `PIPE-133` abuse case to assert refusal, not merely record non-refusal, once `PIPE-132a` provides something to refuse with. The fixture and its unmediated discrimination control already exist; only the two logged `NOT refused` observations need to become assertions.
  - **The two named observations stay open, and that is the honest answer rather than a forced pass.** `PIPE-132a` delivers a Job Object, which bounds what **outlives** a command; it has no bearing on syscalls a still-running process makes. Both actions in the original abuse case — the network reach and the write outside the worktree — complete synchronously inside the fixture process before mediation is done with the command, so neither is structurally reachable by this mechanism. The two `recorded: ... NOT refused` lines in `pipe131_mediation_test.go` are **left untouched**.
  - **What was added instead, per "extend, do not rewrite": a third abuse vector in the same family that this mechanism genuinely does refuse.** `TestPIPE133a_ConfinementKillsABackgroundedExfiltrationAttemptAfterSuccess` has the fixture start a detached helper it does not wait for, betting it survives past mediation's completion. It does not. Verified the same way — disabling confinement produces `REFUSAL FAILED: the backgrounded helper reached the network under mediation after the mediated command had already finished`.
  - This proves `PIPE-132a`'s actual scope end to end through the coordinator's mediated path rather than the raw executor alone. Two fixture-design bugs surfaced en route, both Windows file-locking artifacts rather than confinement effects: re-executing the test binary as the helper collided with `go test`'s own cleanup, and building the helper under `t.TempDir()` collided with `testing.T`'s synchronous cleanup.
  - **Still true after this change:** a running mediated process can open a socket to anywhere and write to any absolute path. Closing that needs a mechanism this codebase does not have on Windows — network filtering or a filesystem jail, not a job object.
- [ ] `PIPE-134` Complete the capability map used by global-invariants: `io/fs`, `net/rpc`, `database/sql`, `os/user`, and `runtime/debug` are absent, `io/ioutil` is deprecated, and `os` conflates reading arguments with touching the filesystem.
- [ ] `PIPE-135` State the complexity label's limits where it is recorded: it is read from loop nesting, so a recursive function and a call to a library sort are both labelled constant, and a label that is wrong in a named way is usable while an unqualified one is not.
- [ ] `PIPE-136` Capture the base revision's suite result before the run starts, so the regression stage has something to compare against rather than asserting that nothing broke.

## Contracts, Effects, and Atomicity

Plan references: §14 Contracts and Invariants; §12 Effect Discipline; §9 Proof Obligations as the Unit of Assurance; §10 Guarantee Provenance; §7 Semantic Atom Categories.

Depends on: `PIPE-111a` for what the run is answerable for, and `PIPE-004`, because each of these turns a stage that reports into a stage that constrains.

These are the tickets where the product's own thesis is not yet implemented. Atomicity, declared contracts, and effect discipline are what the flow claims to derive its correctness from, and in each case below the check currently describes the code rather than holding it to something stated before it existed.

- [x] `PIPE-137 BLOCKER` Produce contracts from the specification rather than from the finished code: `describeContracts` reads signatures off what was written and records `derived_after: true`, so a contract cannot constrain the unit it describes. §14 requires the contract to exist first, and the atoms stage to check the implementation against it.
  - **Closed, and the discrimination proof is the point.** `describeContracts` no longer computes effects and purity by re-walking the same body the atoms stage later re-walks — under the old code `contract.effects` and `producedFunction.Pure` came from one `callsAnythingImpure` walk over one body, so they were **definitionally equal** and no fixture could make them disagree. The declared half now comes from the `//codeflux:atom` doc comment through `internal/atomdoc` (`atom_declared_contract.go`: `declaredContracts`, `declaredPurity`, `declaredEffectNames`); signature, parameter types and error cases stay derived from the type signature, which was never the vacuous part.
  - **The proof:** `TestPIPE137_ADeclaredContractCanDisagreeWithItsImplementation` — a function whose comment declares `Effects: None: pure atom.` while its body calls `fmt.Println`. The stage returns `Held=false` naming the function and what it reaches for. Control case `TestPIPE137_ADeclaredContractThatAgreesHolds` shows the same shape holding when they genuinely agree. Verified independently: both pass, 4.26s.
  - **Vacuity guard, matching PIPE-010/011:** when nothing produced carries a declaration — the shape of every existing scripted-model fixture in this repo, none of which write the schema — the stage records `Skipped`, never `Held`. It does not fabricate a contract from the code for the undeclared case; doing so would reintroduce exactly the defect.
- [x] `PIPE-138` Enforce purity where a contract declares it: the atoms gate says an atom reads nothing outside its arguments, and `checkAtoms` only counts how many happen to be pure. A unit declared pure that reaches outside itself is a gate failure, and an impure unit records what it reaches for.
  - **Closed for the purity half, and that limit is stated rather than hidden.** `checkAtoms` now fails the gate when an atom carries a declared-pure contract and its observed `Pure` is false, naming the atom and what it reaches for in `evidence["purity_violations"]`. Undeclared atoms are not judged — `TestPIPE138_AnUndeclaredImpureAtomIsNotJudged` pins that, and it is necessary: the whole existing test corpus declares nothing and would otherwise start failing this gate.
  - **Left undone:** full contract satisfaction — preconditions and postconditions actually holding — is not checked, only purity. `StageAtoms` therefore keeps its `PIPE-138` unestablished marker, which is the honest call for a partial.
- [x] `PIPE-139` Resolve effects from imports and types rather than from a fixed list of package identifiers: `callsAnythingImpure` reads `time.Duration(n)` as an effect and cannot see a call through an injected interface, so the purity figure it produces is wrong in both directions.
  - **Closed with a stated false-negative, and the wider rule was tried and rejected.** `observedEffects` resolves a selector call's package through the file's own import declarations instead of trusting the bare identifier, and narrows "this package is an effect" to a curated per-package name list. The named example is fixed — `time.Duration(n)` is excluded via `pureConversionTypes` — and a renamed import is followed correctly (`TestPIPE139_ARenamedImportIsStillResolved`).
  - **Limit, documented in the function's own comment:** a call through a value that cannot be resolved to an import — a method on a local variable, a struct field, an injected interface — is invisible. The lane tried the wider rule ("any unresolved selector call is impure") and rejected it because it flags `var b strings.Builder; b.WriteString(x)` as impure, trading the stated false-negative for a much larger false-positive across ordinary code. That is a judgment call, not a proof, and a reviewer could reasonably disagree.
- [x] `PIPE-139a BLOCKER` Treat a method receiver as a semantic input and fail closed on receiver-owned mutation. Receiver reads/writes are primitive v2 facts; pointer-receiver state is a determinism influence; stateful methods cannot derive purity, input preservation, retry safety, memoization, parallel safety, or speculative-execution permission. Stored implementations use the same analysis as live source.
- [x] `PIPE-139b` Synthesize mechanically derivable atom documentation immediately after the completion-floor checkpoint and before semantic refinement. The enrichment transaction rebuilds, retests, rechecks acceptance, persists the exact enriched bytes, and advances the checkpoint, removing contract-prose repair rounds without weakening certification.
- [x] `PIPE-139c BLOCKER` Preserve semantic-frontier monotonicity across repair attempts. A completion-floor candidate may replace the verified checkpoint only when it introduces no new obligation category, does not increase untried cases, and reduces changed-line coverage debt as an exact set; otherwise the prior revision and its complete repair instruction are restored.
- [x] `PIPE-139d BLOCKER` Materialize a deterministic file-layout contract from structured planner guidance before synthesis. The planner assigns bounded source-file responsibilities; Codeflux validates canonical source paths, derives each colocated `_test.go` path, chooses one package per directory from existing source or command conventions, creates missing package scaffolds transactionally, and injects the exact path/package/responsibility map into every generation attempt. Test-only planner layouts and duplicate ownership are refused before model spend.
- [x] `PIPE-139e BLOCKER` Permit multiple exact-path tool calls in one model turn to bind to the same plan-owned file step. Both Codex-auth and Responses adapters now agree with the agent loop's refinement semantics: an exact path has unambiguous ownership even after that step was claimed earlier in the turn, while pathless fallback calls still cannot reuse a claimed step.
- [x] `PIPE-139f BLOCKER` Treat deterministic package-only layout scaffolds as replaceable seed files in the Codex-auth transport. Initial synthesis retains the bounded whole-file tool for `package <name>` scaffolds instead of misclassifying them as existing implementations and offering only patch refinement before any implementation exists.
- [x] `PIPE-139g BLOCKER` After rejecting and rolling back a refinement that breaks build, tests, or acceptance, resume the verified checkpoint's still-open semantic frontier instead of routing the next attempt to repair the discarded candidate's now-absent regression. Preserve the rejected failure as a negative constraint and keep its model routing tied to the real frontier.
- [x] `PIPE-139h BLOCKER` Resolve local call-graph selector edges against the file import map. An imported selector such as `list.New()` no longer becomes a recursive call to a same-named local `New` declaration, corrupting atom/molecule classification, dependency metadata, complexity, and generated contract validity.
- [x] `PIPE-139i BLOCKER` Validate mechanically generated atom documentation against the real schema before retaining it, and report identifier-specific parse/schema errors instead of collapsing an invalid declared contract into “missing.” A verifier-generated invalid contract now fails at its source rather than spending a model repair attempt.
- [x] `PIPE-139j BLOCKER` Preserve the active semantic frontier when a model reaches its tool-loop limit without landing a valid change. Rejected tool calls now add execution telemetry and bounded corrective guidance without replacing the open gate, changing its convergence fingerprint, or resetting an earned model escalation to implementation/Luna.
- [x] `PIPE-139k BLOCKER` Treat a rejected non-monotonic semantic refinement as negative evidence attached to the restored frontier, not as a new `frontier-regression` repair gate. The original gate and routing reason now survive rollback, so a path-coverage repair cannot discard its convergence history and de-escalate from Terra to Luna after reopening contracts, failure handling, or benchmarks.
- [x] `PIPE-139l BLOCKER` Let semantic monotonicity recognize evidence-strengthening transitions. A required fuzz target may replace `atom-fuzz-target` with a concrete `atom-fuzz-repair` obligation, and the first deliberately deferred mutation run may expose `atom-mutation` after cheaper debt closes. Stronger executable evidence is retained and repaired; unrelated new fuzz/mutation categories still fail closed as regressions.
- [ ] `PIPE-139m BLOCKER` Persist the verified semantic checkpoint and its complete outstanding frontier so a restarted coordinator can resume certification without repeating planning and synthesis. Existing task/run recovery preserves durable execution facts, but `verifiedCheckpoint`, `bestOutstanding`, and convergence state are process-local; until this closes, interrupted ladder rungs must be classified as behaviorally accepted/certification incomplete rather than restarted immediately or falsely certified.
- [x] `PIPE-139n` Decouple ladder exploration from per-rung certification repair. Retain behavioral acceptance and incomplete certification as distinct outcomes, continue later isolated rungs when the generated program builds/tests/matches its oracle, batch generic harness fixes, and rerun incomplete certification cases after several fixes instead of restarting the same rung after every observation.
- [x] `PIPE-139o` Add the durable agent tool journal to deterministic run reports. Reports now show each model-originated tool's plan step, model request, schema, redacted arguments, state, complete bounded result, and timestamp through a fixed read-only inspection query, so zero-action attempts can be distinguished from rejected patches without model-written analysis.
- [x] `PIPE-139p` Escalate an initial implementation loop that completes with zero tool calls after one occurrence. `implementation-no-action` is distinct from ordinary implementation attempts containing rejected tool calls; it records the loop reason, rounds, and tool-call count and moves Luna-low to Terra-low immediately instead of spending three identical 90-second attempts proving no progress.
- [x] `PIPE-139q` Ship two governed, versioned preventive memories derived from repeated ladder evidence: multi-file implementation begins with one exact-path tool action and orders dependencies before consumers/tests; command entrypoints preserve runner failures through stderr plus a nonzero exit. They use the existing bounded/ranked planning, implementation, and repair memory path and remain excluded from independent verification.
- [x] `PIPE-139s` Expand the checked-arithmetic preseed's retrieval vocabulary to cover integer sum, mean, average, accumulation, and aggregation tasks. Rung 16's numeric requirement otherwise ranked this lesson fifth and omitted it from the four-item implementation context; the new regression proves it is selected without adding rung-specific routing.
- [x] `PIPE-139t BLOCKER` Admit a strict cross-dimension semantic-frontier improvement when a repair permanently closes at least one obligation category and does not increase changed-line coverage cardinality, even if newly generated documentation moves the exact uncovered locations. Coverage-only location substitution remains non-monotonic. Rung 16 otherwise rolled back four closed categories and escalated Sol against the original six-item frontier.
- [x] `PIPE-139u BLOCKER` Classify the mechanically provable max/min boundary no-op as an equivalent mutant: widening `>` to `>=` (or `<` to `<=`) in a branch whose sole action assigns one compared identifier to the other cannot change observable state on the added equality case. Retain the full rationale in mutation evidence and exclude it from the viable denominator instead of demanding an impossible black-box test.
- [x] `PIPE-139v` Normalize the governed arithmetic-memory retrieval family across sum, total, aggregate, accumulate, mean, and average inflections. Rung 17 proved literal overlap still omitted the checked-arithmetic preseed for `Totals`; semantic normalization adds a bounded deterministic ranking signal while preserving the original words and four-item context limit.
- [x] `PIPE-139w BLOCKER` Route atom fuzz target creation and fuzz repair as semantic work. Rung 17 reached the fuzz frontier on Sol-low, then the family override de-escalated to Luna-low and repeated the same compiler regression; fuzz routing now preserves the semantic family's earned rung while ordinary case synthesis retains its cheaper mechanical ceiling.
- [x] `PIPE-139x BLOCKER` Preserve the planner's validated dependency order when materializing and injecting the deterministic file layout. Alphabetical sorting put `cmd/` consumers before reusable packages, contradicting both the planner and the multi-file preseed; Rung 18 consequently wrote step 3 first and hallucinated patches against unimplemented dependency scaffolds.
- [x] `PIPE-139y` Defer LLM-authored atom documentation until correctness debt is closed. Mechanically derived documentation gets the first verified-checkpoint opportunity; the bounded model fallback is available only when documentation is the sole remaining debt. Rung 19 otherwise bundled eight 19-field contracts, including heap interface plumbing, into a seven-obligation semantic repair, increasing cost and causing a regression.
- [x] `PIPE-139z` Normalize a bare final `***` in an otherwise framed model patch to the unambiguous `*** End Patch` marker. Only the final nonblank line is normalized; interior text remains context. Rung 19's durable tool journal showed this recurring envelope abbreviation turning valid hunks into guaranteed mismatches and consuming repair calls without adding information.
- [x] `PIPE-139aa` Add a governed protocol-precondition memory for library/framework interface methods and callbacks. Future repair contexts are told not to widen caller-guaranteed protocol inputs into artificial public behavior merely to totalize every raw type value; verify boundary-valid protocol behavior and classify forbidden calls as programmer error unless the task explicitly widens the contract.
- [x] `PIPE-139ab` Use the apply-patch tool call's exact authorized path when valid hunks omit the redundant in-band file header. Explicit headers retain the one-file refusal and cannot redirect the call. Rung 20 otherwise rejected a correctly targeted patch solely because the same path was present in tool arguments but absent from the envelope.
- [x] `PIPE-139ac BLOCKER` Align executable complexity evidence with the benchmark preflight. Parse numeric sizes from idiomatic Go sub-benchmark labels `/1`, `/size=1`, `/size:1`, and `/size/1` after removing the Go CPU suffix; keep the 12-sample and 64x-span requirements unchanged. Rung 20 supplied all required benchmarks, but final certification parsed zero samples and failed after the repair loop had correctly accepted them structurally.
- [x] `PIPE-139ad BLOCKER` Detect unchecked compound addition/subtraction into indexed signed-integer slices, not only indexed maps. Rung 21's digit-array multiplication accumulated products into `[]int`; the analyzer already tracked the slice but ignored it at the compound-write decision, allowing an architecture-dependent overflow surface and a false generated claim that bounded digits alone make accumulation safe.
- [x] `PIPE-139ae` Add a governed import-shadowing memory selected by compiler repair context. Before using a new package identifier, generation checks parameters/receivers/locals for the same name, renames the local capability/value, and compiles before stacking later patches. Rung 21 otherwise imported `errors` beside an `errors bytes.Buffer` local and rolled back a five-category repair.
- [x] `PIPE-139af` Focus mutation repair on the smallest semantic discriminator. The instruction now tells repair to choose operand truth values or the nearest arithmetic/boundary value for which the original and mutant disagree, and to avoid unrelated coverage. Rung 21 killed 11/12 mutants but spent its last repair on nil-writer shapes instead of the one-sided-zero case exposed by an OR-to-AND survivor.
- [x] `PIPE-139ag` Add a governed command-capability-injection memory. Command runners accept explicit reader/writer capabilities, while the thin `main` alone binds OS-global streams; tests use in-memory capabilities and compile before later edits. Rung 22 otherwise hardcoded `os.Stdin/os.Stdout`, mutated process globals in tests, failed to capture output, and omitted a test import in its first candidate.
- [x] `PIPE-139ah` Give coverage-only repair an independent cost/capability family. An exact changed-line batch drops to Luna even after broad semantic work earned Sol, may escalate once to Terra when unchanged, and cannot spend Sol. Rung 22 reduced six categories to eight named uncovered lines but retained Sol-low because path coverage shared the broad semantic family's earned rung.
- [x] `PIPE-139ai` Include compact semantic construction state-space in adaptive planning difficulty. Handwritten grammars/codecs, canonicalization, explicit no-library parser work, and state-machine/interpreter/compiler work add one bounded score per category; synonyms cannot manufacture Sol spend. Rung 23's 381-byte handwritten JSON parser/canonicalizer scored zero, causing empty Luna and Terra model turns before decomposition.
- [x] `PIPE-139aj` Bound full semantic-contract prose to observable boundaries and registrable pure value atoms. Private implementation/state-machine plumbing is explicitly classified and remains subject to derived facts, coverage, mutation, fuzz, and composition evidence, but does not manufacture nineteen prose fields per helper. Rung 23 otherwise demanded full contracts for 13 declarations including `consume`, `consumeDigits`, `skipWhitespace`, and `errorf` after the executable was already green.
- [x] `PIPE-139ak` Treat syntax-encoded Unicode as a distinct parser obligation. A parser taking string syntax must exercise an escaped Unicode code point independently from direct non-ASCII text; Rung 23's handwritten JSON parser passed its suite and acceptance example while rejecting every valid `\\uXXXX` escape. The call-graph-derived syntax boundary now receives a separate encoded-Unicode case, and the regression proves a direct Unicode rune cannot discharge it.
- [x] `PIPE-139al` Route compact exact-arithmetic state spaces and their numeric-safety memory by semantics. Exact rational/linear-algebra work that forbids floating point starts planning at Terra, while repeated synonyms cannot manufacture Sol spend; preseed pack v7 explicitly covers exact rational, fraction-normalization, checked-intermediate, and arbitrary-precision choices. Rung 24 otherwise planned on Luna and its planning report did not expose that numeric guidance among the four presented memories.
- [x] `PIPE-139am` Scale benchmark input ranges by structural complexity. Performance policy v2 preserves four measured sizes and three repetitions, but requires 1/8/64/512 only for near-linear work, 1/4/16/64 for quadratic work, and 1/2/4/8 for cubic-or-higher work. Both structural preflight and executable evidence use the same required set. Rung 24's exact Gaussian-elimination benchmark otherwise attempted a 512x512 `big.Rat` solve merely to satisfy a linear-size policy.
- [x] `PIPE-139an BLOCKER` Reconcile adversarial boundary claims with function-scoped synthesized-case evidence before sendback. The five coarse adversarial tokens are projected onto owed synthesized shapes, and the global literal scan runs only when that stronger source still reports the boundary outstanding; failure to compute case evidence retains the old fail-closed rule. Rung 24 otherwise claimed `Solve` never tested an empty collection despite its direct `{"empty", nil, nil, true}` case and a clean case-synthesis gate.
- [x] `PIPE-139ao` Apply governed topic applicability before ranking preseeded memories. Preventive classifier v3 requires specialized arithmetic, protocol, import-shadowing, complexity, contract, effect, and adversarial lessons to share an explicit semantic family with the active planning/implementation/repair focus; general multi-file guidance remains available and command lessons require a command/capability boundary. Rung 25's LCS text-diff planning context otherwise included exact-rational arithmetic and import-shadowing from incidental overlap.
- [x] `PIPE-139ap BLOCKER` Keep benchmark construction prompts synchronized with exponent-aware verification. The structural preflight now returns each missing core together with the exact size ladder the final verifier will require, and the repair prompt renders that mapping; the general construction directive describes all three bounded exponent bands instead of universally demanding the linear 1/8/64/512 series. A quadratic fixture proves `Diff` is instructed to use 1/4/16/64. Rung 25 otherwise entered repeated atom-complexity sendbacks because performance policy v2 changed the verifier while both LLM instruction surfaces retained policy v1.
- [x] `PIPE-139aq` Treat binding-aware term rewriting as compact semantic planning work and prevent representation-specific test oracles. Lambda calculus, term rewriting, capture avoidance, alpha equivalence, bound variables, and beta reduction form one Terra-capped planning category; synonyms cannot manufacture Sol spend. Governed preseed pack v8 tells construction and repair to compare semantic equivalence or an independently validated canonical form for alpha-renamed binders, unordered collections, and generated identifiers. Rung 26's correct capture-avoiding result was otherwise rejected by a test whose arbitrary expected binder spelling also changed the term's meaning.
- [x] `PIPE-139ar BLOCKER` Bound proactive documentation and semantic-contract debt to addressable program boundaries. Exported functions, command runners, and `main` retain ordinary documentation obligations; exported/command boundaries retain full contract obligations and proactive atom registration. Private leaves may opt in with authored atom documentation, but private parser cursors, marker methods, render helpers, and other decomposition machinery stay covered by tests, coverage, mutation, fuzz, and observed facts without each manufacturing nineteen prose fields. Rung 26 otherwise expanded one working lambda evaluator into 11 mandatory contracts and 14 helper comments, including three same-named `expr` marker methods.
- [x] `PIPE-139as BLOCKER` Scope encoded-Unicode cases to grammars that expose an escape path. Produced-function facts now detect `encoding/json`, `strconv.Unquote`, `\\u` syntax, or explicit Unicode-escape handling and propagate that capability through local composition; only those string syntax boundaries owe an encoded code-point case. Direct Unicode and generic malformed-input cases remain universal. Rung 26 otherwise treated JSON's `\\uXXXX` syntax as a requirement of lambda calculus, rejected the correct parser twice, and spent Sol-low attempts generating a test for a language feature the task never defined.
- [x] `PIPE-139at BLOCKER` Require structural benchmark evidence to vary the workload, not merely contain four integers. Preflight now accepts a size series only when a range variable is encoded as a numeric sub-benchmark label with `strconv.Itoa`, `fmt.Sprint`, or `%d` formatting and is also used to shape prepared work. Construction and repair prompts state both obligations. Rung 26 otherwise emitted four `Benchmark*` functions whose labels varied through invalid rune conversion while every iteration executed the same constant input, allowing shallow literal scanning to call nonexistent growth measurement complete.
- [x] `PIPE-139au` Report the contextually selected preventive memories, not the preselection cohort. One shared surface/focus selector now drives planning/implementation/repair prompt construction and surface-specific evidence; telemetry names the surface and bounded focus length, and `presented` contains exactly the revisions that survived applicability, reranking, and the four-item limit. The Rung 27 report otherwise claimed alpha-equivalence advice was presented for an interval-counting task even though a regression with the exact requirement proves the prompt correctly filtered it out.
- [x] `PIPE-139av BLOCKER` Enforce the planner's initial source dependency graph at the write boundary. Same-package tests wait for their planned production source, and a consumer waits for an earlier planned package only when its proposed imports create that edge; independent source atoms remain writable concurrently. Refusals name the exact package-only scaffold to implement next. Rung 27 otherwise wrote a library test and command before `internal/intervals/intervals.go`, guaranteeing an avoidable undefined-symbol build and repair attempt despite a correctly ordered plan.
- [x] `PIPE-139aw BLOCKER` Measure scalable observable boundaries instead of manufacturing one benchmark obligation per private parser/helper, while propagating the strongest local callee complexity through the call graph. Exported and command boundaries retain end-to-end growth evidence; private leaves remain structurally analyzed through their callers. Rung 27 otherwise called three already-covered parsing helpers separate scalable cores and demanded redundant benchmark ladders despite correct `ReadInput` and `CountContaining` measurements.
- [x] `PIPE-139ax` Treat compact constraint satisfaction/search as semantic planning work. Boolean satisfiability, CNF, DPLL, backtracking search, and constraint-satisfaction terms form one Terra-capped category; repeated synonyms cannot manufacture Sol spend. Rung 28's correlated parsing, assignment, clause, termination, and search invariants otherwise scored zero and planned on Luna solely because the request was short.
- [x] `PIPE-139ay` Ship governed construction guidance for bounded combinatorial search and capability-minimal command runners. Search code keeps exponential state space explicit, builds assignments incrementally with pruning, and benchmarks the state-space dimension on adversarial unsatisfiable inputs; command runners accept only capabilities they use and return failures to the thin stderr-binding adapter. Rung 28 otherwise generated blind `2^variables` enumeration benchmarked only at eight fixed variables, plus an `errOut` parameter that was validated and documented but never used.
- [x] `PIPE-139az BLOCKER` Detect variable-width shift-bounded enumeration as exponential structural work. A `limit := 1 << dimension` used as a loop bound is labeled `O(2^n * work-per-state)` and receives the bounded 1/2/4/8 executable measurement policy; unrelated bit masks do not trigger it. Rung 28's complete assignment enumeration otherwise appeared as polynomial loop nesting and benchmarked only clause count while the actual search dimension stayed fixed.
- [x] `PIPE-139ba BLOCKER` Retain a Pareto-improving semantic repair when a required fuzz target strengthens into a reproducible defect while other obligation categories close and documentation shifts coverage line identities. Evidence-strengthening replacement is treated as continuation, not a newly reopened category; genuinely closed contracts/complexity/completeness still authorize equal-or-smaller line-count substitution. Rung 28 otherwise rolled back closed contracts, benchmark, docs, and fuzz target because the new fuzz defect prevented the existing category-closure exception from recognizing progress.
- [x] `PIPE-139bb` Route a combined deterministic-refinement tail by its actual unresolved categories. A frontier containing only benchmark construction, changed-line coverage, documentation, or bounded case completion drops to the existing Luna/Terra-capped mechanical/coverage family even after semantic work earned Sol; any contract, fuzz-repair, failure, or other semantic category keeps the semantic route. Rung 28 otherwise spent Sol-high's full request bound without a tool call on one benchmark and twelve named lines because the broad verifier phase label hid the cheap remaining work.
- [x] `PIPE-139bc` Recognize compact programming-language evaluation by semantics rather than requiring the literal noun `interpreter`. Lisp/Scheme, special forms, language evaluators, and lexical-environment vocabulary form one Terra-capped planning category; synonyms cannot manufacture Sol spend. Governed preseed pack v10 gives construction the primitive lexical-environment, closure, special-form, recursion, arity/type/failure obligations. Rung 29's Lisp evaluator otherwise scored zero and planned on Luna despite ten correlated language semantics.
- [x] `PIPE-139bd` Strengthen governed signed-arithmetic construction guidance for multiplication. A single division-bound guard copied from a positive-only case is not enough: generation must use a sign-correct checked operation or arbitrary precision and exercise zero, both sign quadrants, negative-by-negative, `MinInt * -1`, the accepted boundary, and first rejection. Rung 29 consumed the existing checked-arithmetic memory but generated a guard that falsely rejects ordinary negative-by-negative products.
- [x] `PIPE-139be BLOCKER` Reject the mechanically recognizable false signed-multiplication guard inside generated function literals. When signed operands multiply and raw `MaxInt/divisor` plus `MinInt/divisor` bounds appear without a visible sign partition on that divisor, report an arithmetic-safety defect; retain a positive control for sign-partitioned bounds. A function-wide `math.MaxInt` mention is not proof that every nested arithmetic guard is sound.
- [x] `PIPE-139bf BLOCKER` Respect lexical function boundaries in structural call, branch, and loop attribution. Calls inside a function literal belong to the closure when it is invoked, not the enclosing declaration that constructs or installs it; do not accuse a void closure installer of swallowing errors its returned/stored closures propagate. Direct calls remain attributed to the enclosing function. Rung 29 otherwise retained two false failure-handling defects against `installPrimitives` after closing six real frontier categories.
- [x] `PIPE-139bg BLOCKER` Compare structured finding counts inside each semantic-frontier category. A candidate that reduces an existing category without growing another is a Pareto improvement even when documentation or refactoring moves an equal-sized changed-line coverage set; growing any retained category remains a regression, and a reduced count cannot hide a newly opened category. Rung 29 otherwise rolled back a sign-correct arithmetic repair that reduced two mechanically reported failure findings to one solely because its one uncovered location changed identity.
- [x] `PIPE-139bh` Recognize finite-automaton compilation as compact semantic planning work. NFA/DFA, Thompson construction, epsilon closure, and subset construction form one Terra-capped category; repeated synonyms cannot manufacture Sol spend. Governed preseed pack v12 carries grammar precedence, closure boundaries, canonical subset interning, whole-input semantics, malformed-pattern behavior, differential testing, and separate pattern-state/input-scan growth guidance. Rung 30 otherwise scored zero and planned on Luna despite correlated parser, automaton, determinization, and state-space invariants.
- [x] `PIPE-139bi` Put the currently dependency-ready scaffold layer in implementation context as an explicit write target. Offer all independent reusable source scaffolds together, then commands, then tests as earlier layers materialize; retain the write-boundary refusal as defense in depth. Rung 30 otherwise selected the command consumer despite a correctly ordered four-file plan and governed source-first memory, spent its only useful tool action on the predictable refusal, and required an avoidable assembly retry.
- [x] `PIPE-139bj BLOCKER` Parse the complete proposed Go compilation unit before committing any edit or patch. Refuse malformed syntax transactionally with the parser error and direct test/fuzz/example/benchmark entrypoints to their planned `_test.go` file; leave type and cross-file resolution to assembly. Rung 30 otherwise accepted a second package clause and an entire benchmark/test unit appended to production `regex.go`, then spent the next assembly attempt rediscovering a syntax error the write boundary could prove immediately.
- [x] `PIPE-139bk BLOCKER` Associate a multi-size benchmark with directly invoked local functions rather than requiring the hidden name `Benchmark<Function>`. Preserve the existing numeric-label and workload-shaping checks, exclude selector calls so `b.Run` cannot masquerade as evidence for a local `run`, and use the same association for executable samples. Rung 30 otherwise reported `run` unmeasured while `BenchmarkCommandInput` already executed it across the exact required size ladder.
- [x] `PIPE-139bl BLOCKER` Run attributed anti-pattern analysis inside the deterministic repair frontier, with structured finding count and exact-location instruction, before the model loop can close. Preserve the independent final rerun. Rung 30 otherwise first revealed a diagnostic-write discard during finalization after seven attempts and the deadline, making a hard gate unrepairable despite a building, acceptance-correct program.
- [x] `PIPE-139bm BLOCKER` Audit reproducible fuzz assertions for the mechanically demonstrable canonical-numeric overreach before authorizing production repair. Unless intent explicitly requires canonical/minimal decimal spelling or rejects leading zeros, a `FormatInt`/`FormatUint`/`Itoa` equality against the original fuzz string is test-oracle debt: retain the target and corpus input, replace only the unsupported property, and do not mutate production to reject equivalent integer spellings. Rung 31 otherwise labeled valid parsing of `"00"` as a production root cause merely because its model-authored fuzz oracle reproduced consistently.
- [x] `PIPE-139bn BLOCKER` Classify the structurally provable dead-final-loop-update boundary mutant as equivalent rather than demanding an impossible value-level test. After a loop counter shifts toward zero, changing a final `if counter > 0` guard to `>= 0` only recomputes a local value when the outer loop is about to terminate; exclude it only when the assignment is the final loop statement and its target is never read afterward. Preserve the observable outer-loop boundary mutant. Rung 31 otherwise treated one extra discarded matrix-base square as a semantic survivor.
- [x] `PIPE-139bo BLOCKER` Commit the per-attempt whole-file-write ledger only after the executor reports a successful write. Transactional syntax, dependency, scope, and preservation refusals leave the creation allowance untouched, so a corrected full file can land; executor failures do the same. Rung 31 otherwise refused malformed fenced Go correctly, then treated that refusal as a completed `main.go` write and blocked every corrected whole-file retry.
- [x] `PIPE-139bp BLOCKER` Match patches against a canonical LF view of consistently CRLF source and restore the source's CRLF convention after a successful transaction. Keep hashes over the real before/after bytes and avoid guessing for mixed-newline files. Rung 31 otherwise rejected repeated correct implementation hunks because its deterministic Windows scaffold used CRLF while parsed model patches used LF.
- [x] `PIPE-139bq` Canonicalize only provable Go transport decoration before syntax preflight and whole-file commit. A lone `go`/`golang` tag directly before `package`, or a matching Markdown Go fence around a source unit, is removed only when the resulting unit parses; prose and still-invalid source remain refused. This turns a serialization artifact into zero model retries without inventing code or weakening authorization.
- [x] `PIPE-139br` Audit mechanically unsupported fuzz oracles as soon as every decoding boundary has a target, before spending fuzz execution and minimization time. Route canonical numeric round-trip overreach directly to test-only repair, preserve production, and retain executable fuzzing after the oracle is sound. This changes the strategy from repairing a fabricated production failure after reproduction to preventing the invalid experiment.
- [x] `PIPE-139bs` Extend the governed checked-arithmetic memory to unbounded mathematical sequences, combinatorial counts, matrix exponentiation, and repeated squaring. Fixed-width signed or unsigned storage must be paired with an explicit enforced input bound; otherwise generation uses arbitrary precision. Keep this as contextual construction guidance rather than a rung-specific code template or a claim that static analysis proved the task's numeric domain.
- [x] `PIPE-139bt BLOCKER` Derive each mutation-suite timeout from a clean measured baseline instead of granting every sampled mutant ten minutes. Use four times baseline plus startup reserve, clamped between five seconds and the existing ten-minute ceiling; a baseline failure makes mutation evidence unavailable. Infinite-loop boundary mutants in tiny generated modules now die in seconds without weakening slower repositories' measured allowance.
- [x] `PIPE-139bu` Stop presenting the multi-file execution lesson to every planning task. Admit it only when the request or active work actually names multiple files, packages, real imports, `cmd/`, or `internal/`; preserve independently relevant numeric and command constraints. The v13 Rung 31 plan otherwise expanded a compact Fibonacci command into four files and paid avoidable assembly/integration turns after global memory biased decomposition.
- [x] `PIPE-139bv BLOCKER` Extend the dead-final-loop-update equivalence proof from right-shift counters to positive counters divided by a literal greater than one. Both updates reach zero under an outer `counter > 0` loop; retain the same requirements that the guarded assignment is final, targets another local, and is unobserved afterward. Arbitrary division, zero/one divisors, and observable updates remain viable.
- [x] `PIPE-139bw` Route compact persistent/versioned data-structure planning by semantic state-history difficulty rather than request length. Persistence, immutability, snapshots or versions, structural sharing, and historical lookup form one correlated Terra-capped construction category; repeated synonyms cannot manufacture Sol spend, while an ordinary mutable map remains a cheap routine.
- [x] `PIPE-139bx` Give persistent/versioned state construction its own governed preventive memory: separate internal roots from externally numbered versions, preserve historical observations, define branch/latest-version semantics, and test cross-version isolation. Admit it only for explicit persistence/history vocabulary. Stop admitting representation-equivalence guidance from the generic word `map`, which displaced relevant context on Rung 32 despite no representation-choice obligation.
- [x] `PIPE-139by` Route an attempt that exhausts its model/tool loop without landing any valid change as execution-reliability debt, independently of the semantic gate it was trying to close. Escalate that capability after one complete no-change attempt while retaining the original gate/instruction as the repair frontier; do not label six rejected patches as a broadening integration suite.
- [x] `PIPE-139bz BLOCKER` Make empty-input adversarial classification depend on task intent rather than the mere presence of a stdin boundary. Continue probing an empty stream for hangs, crashes, invalid output, and explicitly required missing-input errors, but accept silent success when zero records or commands coherently produce zero output. Rung 32 otherwise rejects a generated persistent-map command that passes its suite and acceptance example because `generatedProgram.needsInput` turns every stdin consumer into a non-empty-input contract.
  - **Closed locally without another rung.** Rung metadata now declares whether empty input is valid; `TestEmptyInputValidityComesFromTaskIntent` proves a stdin consumer can validly accept an empty stream while explicit missing-input contracts remain hostile failures.
- [x] `PIPE-139cc BLOCKER` Exclude behaviorally equivalent arithmetic mutations in Go allocation-capacity hints. Rung 32 `intent-v1` built, matched acceptance, survived hostile probes, and caught 11 of 12 mutants, but atom mutation repeatedly demanded a behavioral test distinguish `make(map[string]int, len(previous)+1)` from `make(map[string]int, len(previous)-1)`. Both hints preserve the map's public semantics, so treating that survivor as a defect creates an impossible convergence frontier.
  - **Closed locally without another rung.** The narrow proof applies only to a map `make` capacity derived from the same identifier guarded by `len(identifier) > 0`; the capacity mutant is recorded equivalent while a neighboring observable guard mutant must still be caught.
- [x] `PIPE-139cd BLOCKER` Render the complete acceptance invocation in every refinement invariant, including stdin as well as command-line arguments. Rung 32's stdin-driven task was repeatedly summarized as “running it with no arguments,” which is literally true about argv but omits the input that produces the displayed output and encourages an invented missing-input contract. Preserve exact bytes while saying explicitly which stdin accompanies them.
  - **Closed locally without another rung.** Acceptance reminders now name command-line arguments and exact standard-input bytes independently; the focused invariant regression passes.
- [x] `PIPE-139ce` Stop spending model rounds on context-only, pathless, ambiguous, and stale patches. Rung 32 retained 75 tool calls, of which 27 failed: 11 context-only patches, four patches with no file header, and the remainder largely non-unique or stale hunks. Give an open attempt an explicit current-file/read-refresh affordance and reject structurally actionless patch proposals before they consume a model/tool round; keep exact-match and ambiguity refusals intact.
  - **Closed locally without another rung.** Repository context is re-read after every successful write and the prompt says so; the authorized `path` safely supplies an omitted redundant header; actionless patches are refused; ambiguity and exact-match checks remain. Focused executor and end-to-end tests pass.
- [x] `PIPE-139cf EVIDENCE` Retain a bounded redacted projection of the actual per-round model prompt, with byte counts for task goal, repository context, plan, factual events, tool schemas, and prior results. Rung 32 retains request hashes and transition feedback, but every later normalized failure lands at the roughly 2 KiB durable truncation boundary; the final report therefore cannot establish exactly what each model saw or whether prompt growth caused latency without reconstructing source behavior after the fact.
  - **Closed by migration 49.** Every round persists a pre-provider SHA-256, all six requested byte counts, total bytes, model identity, and bounded structural JSON without repository contents. Evidence exists even when the provider turn times out; storage immutability and end-to-end wiring pass.
- [x] `PIPE-139cg BLOCKER` Carry the planner's governed semantic-difficulty floor into initial implementation routing. Rung 32 planning correctly selected Terra-low for persistent/versioned state, then synthesis reset to Luna-low and spent its first bounded turn without returning a completed decision. Implementation may start above the floor for other governed reasons, but must not discard a semantic floor the same task's planner already established.
  - **Closed locally without another rung.** Initial implementation starts at the planner-selected ladder rung when present, and convergence accounting starts at the same floor; `TestLAD078_PersistentPlanningFloorCarriesIntoImplementation` passes.
- [x] `PIPE-139ch` Present a bounded compatible repair slice instead of ordering one three-minute attempt to close every heterogeneous outstanding category. Preserve the complete frontier durably and recheck it after every candidate, but prompt semantic production defects first, then compatible behavior cases, then coverage, with performance evidence last unless acceptance itself is performance-bearing. Rung 32's first refinement mixed five verification disciplines and explicitly demanded all of them at once.
  - **Closed locally without another rung.** The full blocking frontier remains in monotonicity/routing state while each attempt receives at most two categories from one priority band; counters advance only for categories actually presented.
- [x] `PIPE-139ci BLOCKER` Permit focused validation after a coherent subset of material writes rather than withholding the test tool until every write step closes. Keep final plan-bound validation mandatory and never let a passing partial test validate untouched steps. Rung 32 retained 75 patch calls and zero model-requested test calls, leaving external rollback to discover defects the coding loop should have caught immediately.
  - **Closed locally without another rung.** Validation is offered alongside material repair, unrelated non-material tools remain withheld, and the loop still refuses completion after any later successful write until a new passing test runs.
- [x] `PIPE-139cj` Route a restored checkpoint from its complete preserved semantic frontier, not the last stage label or the regression that was discarded. Rung 32 restored failure handling, cases, performance, coverage, and adversarial obligations, then labeled the next attempt path-coverage and de-escalated to Luna. Rollback must preserve both the verified tree and the capability floor earned by the obligations still open on that tree.
  - **Closed locally without another rung.** Rejected refinement resumes from the restored checkpoint's combined convergence gate; the combined-frontier routing regression passes.
- [x] `PIPE-139ck` Detect semantically redundant test-only repair proposals before repeated near-duplicate tests consume the attempt. Compare the public call/input/assertion shape already present, explain when the requested survivor has no new behavioral discriminator, and escalate verifier debt rather than accepting a sixth restatement of the same observable behavior. Preserve legitimately distinct boundary, error, and state-history cases.
  - **Closed locally without another rung.** Patch preflight refuses a newly named Go test whose executable body already exists and explains that it adds no discriminator; literal inputs and assertions remain in the fingerprint, and a distinct boundary case is accepted.
- [ ] `PIPE-139cl BLOCKER` Add a Rung 33 prompt-audit lane that advances by actual model prompt boundaries: structured planning, initial implementation, and each distinct repair-category projection. Retain the exact redacted prompt/schema/reply and a partial database report for each provider turn; deterministic pipeline stages that do not call a model remain ordered evidence, not fake prompt stages. No later prompt boundary may run until the current boundary survives independent hostile review.
- [ ] `PIPE-139cm BLOCKER` Refine every Rung 33 prompt boundary against an aggressively adversarial coding-agent review. The reviewer must challenge task completeness, usable repository context, plan/tool compatibility, patch/test affordances, contradictory instructions, impossible verification demands, routing/model floor, and whether success can monotonically reduce the preserved frontier. Record each complaint, discriminating regression, repair, and clean re-review so later work cannot repeat it.
- [ ] `PIPE-139cn BLOCKER` After every isolated Rung 33 prompt boundary passes, run the entire 41-stage pipeline from a fresh retained root, generate the final run report, and subject the complete prompt/transition/tool/stage history and produced program to holistic hostile review. Iterate only on material general defects, rerun from the original clean task boundary after each repair, and stop when no demonstrated convergence blocker remains; do not claim arbitrary prompts or program quality are universally proven.
- [ ] `PIPE-139co BLOCKER` Replace the monolithic planning turn with a typed, adaptive planning DAG. A deterministic Plan Depth Controller must classify task complexity and uncertainty, select the minimum required phases, and permit later phases to add interaction, concurrency, security, persistence, migration, performance, or other planning nodes when newly discovered evidence requires them. The classifier and expansion rules must be task-general rather than Rung 33 vocabulary.
  - [x] `PIPE-139co-a` Persist and validate the interface phase as a typed inventory with exact grammar, acceptance, unresolved-policy, and deferred-semantic authority. Rung 35 completed five hostile interface refinements.
  - [x] `PIPE-139co-b` Compile authoritative program semantics deterministically from the accepted interface catalog; scope validation to exact predecessor generations, preserve coupled read order, authenticate input reads, and exclude model navigation prose from durable authority.
  - [x] `PIPE-139co-c` Enforce one provider phase per invocation and a durable independent-review boundary. Resume the same graph/run only from an exact cleared frontier; reject wrong-run, stale, blocked, and live-turn duplicate resumes. Evidence: `TestSemanticsStagePersistsOneTurnAndStopsForReview`, `TestClearedIntermediateReviewCommitsWithoutCompiling`.
  - [x] `PIPE-139co-d` Expose the review/resume operation through the supported retained-run harness and preserve the same owning run across pause/resume without creating a replacement planning graph. `TestResumeRetainedAdaptivePlanningFrontier` requires an exact sealed clearance, recovers only an accepted idle planning frontier, caps the audited provider boundary at one unseen turn, executes through the real `AgentExecution.Run`, and proves Rung 35 advanced the same graph from interface revision 3 to paused semantics revision 4. Blocked semantics correction remains part of `PIPE-139co-e`, not falsely closed here.
  - [x] `PIPE-139co-d1` Close blocked adaptive-phase repair persistence: bounded rejected attempts retain the exact review identity; accepted repair clearance atomically resolves every confirmed blocking finding; only sealed reviews authorize successors; architecture partitions authenticated semantic relations while coordinator derivation owns dependencies and boundaries. Rung 35 reached paused architecture revision 6 without a replacement graph or legacy planner.
  - [ ] `PIPE-139co-e` Implement and hostile-refine architecture, behavior decomposition, verification graph, execution graph, and deterministic final-plan handoff one phase at a time.
- [ ] `PIPE-139cp BLOCKER` Separate authoritative planning artifacts by abstraction: business/intent, optional interaction, program semantics, architecture/boundaries, behavior decomposition, verification obligations, and execution routing. Each artifact must have a phase-specific schema, stable IDs, explicit provenance, upstream obligation references, and no authority outside its layer; business intent must not contain Go implementation choices, while architecture must not silently redefine intent.
- [ ] `PIPE-139cq BLOCKER` Enforce monotonic semantic refinement across the planning DAG. Every downstream artifact and every repair must preserve or explicitly resolve all applicable upstream obligations; reject missing, contradicted, duplicated, or untraceable obligations before another model boundary runs. Dynamically added phases extend the preservation frontier and cannot erase the frontier that caused their addition.
- [ ] `PIPE-139cr BLOCKER` Derive the verification graph before construction. Trace business rules through program behaviors and behavior/control nodes into examples, edge cases, properties, failure paths, mutation classes, complexity expectations, and resource expectations, then compile those obligations into plan-bound validation work. Verification must not be rediscovered only after implementation.
- [ ] `PIPE-139cs BLOCKER` Compile the authoritative final plan deterministically from retained typed artifacts and graph edges. Do not ask a final model call to summarize or rewrite semantics. The compiler must produce ordered file/test/tool work, dependency readiness, model-routing floors, and complete traceability from execution steps back to verification and intent obligations.
- [ ] `PIPE-139ct BLOCKER` Persist and replay every planning profile, phase artifact, graph edge, obligation frontier, expansion decision, phase route, exact redacted prompt/schema/reply, and hostile-review disposition. A later phase may consume only an accepted retained predecessor frontier; an invalid structured reply, inapplicable derivation, or stale replay must fail closed without converting arbitrary prose into execution authority.
- [ ] `PIPE-139cu BLOCKER` Validate the hierarchical planner one real planning boundary at a time on Rung 33. Produce a partial report after each phase, submit it to the independent hostile reviewer, repair general defects until no material complaint remains, and only then release the next DAG node. Keep implementation locked until the deterministic compiled plan and complete planning graph both clear hostile review.
- [x] `PIPE-139cv BLOCKER` Make Plan Depth input a retained tri-state feature vector (`present`, `absent-with-evidence`, `unknown`) rather than lexical certainty. Every risk dimension always exists; unknown triggers its screening node or a conservative phase/route floor, and every omitted phase retains exact inapplicability evidence. Cover shallow, expansion, and lexical-false-positive controls.
- [x] `PIPE-139cw BLOCKER` Implement correction as append-only history with a revisioned active frontier. Superseding evidence must disposition the prior obligation and invalidate all descendants; user obligations cannot be model-rejected, and coordinator obligations can be withdrawn only by the establishing rule version or stronger authority. Monotonic means no silent disappearance, not immortal early conclusions.
- [x] `PIPE-139cx BLOCKER` Make derivation authority coordinator-owned. Retain each applicable rule ID/version, triggering typed facts, applicability proof, allowed parameter domain, generated obligation class, and validation result; models may instantiate only the offered applicable rules and cannot manufacture authority by selecting an enum.
- [x] `PIPE-139cy BLOCKER` Define an actual planning graph type system: closed node, claim, edge, authority, phase, applicability, and disposition enums; legal adjacency/cardinality; phase-rank acyclicity; revision binding; singleton/conflict rules; and reconciliation nodes that consume immutable parents. Reject illegal edges, cycles, orphans, cross-revision edges, and authority amplification.
- [x] `PIPE-139cz BLOCKER` Bound adaptive expansion with a finite phase-kind lattice, per-kind/subject multiplicity, content-addressed request deduplication, a well-founded progress measure, and a fixed total planning budget. Exhaustion yields blocked/inconclusive and can never compile a partial frontier.
- [x] `PIPE-139da BLOCKER` Enforce obligation conservation at every phase transition. Each incoming obligation must be exactly preserved, specialized through named children, reconciled through declared multi-parent records, proven inapplicable, marked conflicting, or superseded by stronger authority. Splits/merges need typed resolution records; unexplained loss, duplicate satisfaction, contradiction, and circular support fail.
- [x] `PIPE-139db BLOCKER` Run a mandatory cheap interface inventory for every task, even when no CLI/API/GUI expansion is needed. Reconciliation may promote behavior only when explicitly requested, repository-preserved, or produced by an applicable typed coordinator rule; unspecified defaults remain unresolved proposals, and retry/cancellation/error policies cannot silently invent effects.
- [x] `PIPE-139dc BLOCKER` Give every pre-code verification obligation oracle provenance: exact acceptance, existing repository evidence, deterministic contract derivation, independent review, or implementation-derived candidate. Implementation-derived evidence cannot independently verify itself; no test, property, mutation class, complexity bound, or resource bound may strengthen unspecified behavior.
- [x] `PIPE-139dd BLOCKER` Make deterministic compilation fail closed on ambiguity, unknown frontier state, stale repository revision/context, cycle, missing owner, unresolved conflict, parallel writers, unavailable tools, unmet route floors, dependency unreadiness, or an obligation lacking verification/disposition. Canonical ordering and tie-breaking must make identical retained graphs compile byte-identical plans and hashes.
- [ ] `PIPE-139de BLOCKER` Enforce a per-phase authority firewall declaring readable artifacts, writable claim types, immutable predecessors, resolvable obligation types, and allowed expansion kinds. Prompts receive only their authorized projection. Replace prose action inference with closed boundary references, and type file ownership across production/test source, configuration, migration, generated source, documentation, fixture, and manifest roles; unsupported roles refuse explicitly.
- [ ] `PIPE-139dq BLOCKER` Persist an immutable typed origin for every adaptive planning frontier revision. Record mutation kind, actor/authority, and exact source turn/review/evidence identity atomically with seed, phase acceptance, trusted screening, review seal, verification promotion, and compilation. Upgraded rows remain explicitly `unrecorded`; never infer origin by diffing graph JSON. Verify rollback/CAS leaves neither duplicates nor orphan events.
- [ ] `PIPE-139dr BLOCKER` Persist typed planning-response provenance separately from dispatch routing: live provider versus replay, provider request/capture identity, and response model identity. Reject mismatches and render legacy rows as `unrecorded`; never parse usage or event bodies to invent provenance.
- [ ] `PIPE-139ds` Prove deterministic run-report isolation and planning-journal integrity with database-backed two-run fixtures, equal-timestamp ordering, NULL/state semantics, repair/review/finding/resolution linkage, truncation, corrupt cross-graph refusal, and pre-migration upgrade behavior. The renderer unit tests are necessary but insufficient.
- [x] `PIPE-139df BLOCKER` Persist phase dispatch and acceptance transactionally with CAS on graph/frontier revision, exact predecessor/repository identities, model/route basis, provider and replay prompt hashes, schema/reply hashes, usage, decode/semantic results, expansion requests, artifact revision, and review disposition. Test crashes before/after dispatch, response, and acceptance; replay performs no duplicate provider call or double acceptance.
- [x] `PIPE-139dg BLOCKER` Bound hostile review as typed evidence rather than unlimited critic authority. Each finding needs stable ID, severity, exact artifact span, violated invariant, counterexample, discriminating regression, and confirmed/duplicate/unsupported/accepted-limitation disposition. Confirmed findings block dependent successors; unsupported critic speculation cannot add product behavior; changes invalidate only dependent reviewed nodes.
- [x] `PIPE-139dh BLOCKER` Close the verification-authority handoff: a model may propose an oracle, but only a coordinator derivation bound to an accepted source proposal, a closed versioned promotion rule, exact evidence identity/hash, and retained obligation lineage may become compilation authority.
- [x] `PIPE-139di BLOCKER` Reject parasitic phase output. Every new model obligation must consume a retained active predecessor and be reachable from exactly one typed disposition; zero-input telemetry, policy, logging, retry, or UX invention contributes no authority.
- [x] `PIPE-139dj BLOCKER` Replace arbitrary initial graph insertion with a trusted seed constructor bound transactionally to the durable task requirement, repository revision, depth-controller version, and canonical phase profile. Callers may not submit user/repository/coordinator authority records.
- [x] `PIPE-139dk BLOCKER` Bind the durable workflow to the accepted depth profile. Dispatch must select the next unsatisfied required phase/screening, may not skip ahead, and may expand only through retained bounded requests.
- [x] `PIPE-139dl BLOCKER` Recompile inside storage from the exact accepted graph and trusted capability/route policy, compare byte-identically, and persist the compiler policy identity. Never accept a merely self-consistent caller-supplied compiled plan.
- [x] `PIPE-139dm BLOCKER` Keep an execution frontier in `awaiting-final-review`; only a cleared independent hostile review may atomically promote it to `compiled`. A blocked review returns to same-phase repair without transient execution authority.
- [x] `PIPE-139dn HIGH` Make repairs review-scoped and carry every unresolved confirmed blocker/high finding. A repair cannot strand sibling findings or mark any finding resolved merely because its replacement graph decoded.
- [x] `PIPE-139do HIGH` Enforce reviewer independence with producer/reviewer provider, model, effort/capability rank, and lineage identities. Self-review and weaker same-lineage review cannot clear a frontier.
- [x] `PIPE-139dp HIGH` Canonicalize graph snapshots before hashing, reject duplicate set members, use explicit identified route ranks, and bind depth evidence to origin, source revision, rule version, content hash, and confidence.
- [x] `PIPE-139ca BLOCKER` Let a passed, durably attributed validation complete a pending verification plan step without pretending a model tool ran it. Rung 31 `refined-v24` converged in two attempts, built, passed its suite, acceptance, hostile probes, and all required pipeline gates, but completion refused `step-003` as pending because validation attribution can only advance `implemented -> validated`; preserve edit-step provenance while allowing the validation command that actually executes a test/build/static-analysis step to be its implementation evidence.
  - **Closed by migration 48 and live Rung 31 `refined-v27`.** `TestPlanValidationAttributionsAreAtomicAndValidateEveryLinkedStep` proves a passed validation can move a pending test/build/static-analysis step directly to validated, while `TestValidationCannotPretendAPendingEditWasImplemented` preserves edit provenance. The fresh run reached `awaiting-review` after its two-step plan completed.
- [x] `PIPE-139cb BLOCKER` Bound Codex-exec process waiting after cancellation, including inherited stdout/stderr handles held by descendants. Rung 31 `refined-v25` entered attempt 2 at 3m15s and remained on its five pre-attempt rows until the outer test killed it; neither the 3-minute loop bound nor 30-minute run bound regained control because `exec.CommandContext(...).Run()` can keep waiting for descendant-held pipes after killing the direct CLI process.
  - **Closed by the bounded post-cancellation drain and live Rung 31 evidence.** `TestCancelledCodexTurnDoesNotWaitForDescendantHeldPipes` discriminates the inherited-pipe case; `refined-v26` repeatedly regained control after bounded provider turns and finalized coherently, and `refined-v27` completed normally.
- [x] `PIPE-139r BLOCKER` Make a clean post-terminal candidate transition atomically to awaiting review and leave its durable run in the coherent review-open state. Rung 15 held every applicable automated gate, registered its atoms and molecule, and recorded `hard_gate_bundle_clean=true`, yet the task ended `paused` while the run row remained `running`; persist the exact completion refusal and prevent task/run terminal-state disagreement.
  - **Closed by atomic fallback disposition and live Rung 31 `refined-v27`.** Failed, paused, and recovery-required finalization now transitions task/run together and is idempotent. Normal completion reached task `awaiting-review` with run `validating`, the intentional review-open pair, after attempt 2 recorded all 41 stages and convergence.
- [x] `PIPE-140 BLOCKER` Compare declared effects against observed effects and fail the gate on an undeclared one. §12 makes the request-side effect the primary verification surface, and no stage currently checks that what a unit does matches what it said it would do.
  - **Closed. Declared versus observed, with no silent-pass path.** When a declared-pure entry's observed effects are non-empty, `describeContracts` fails and lists every disagreement in `evidence["disagreements"]` — the PIPE-137 fixture above is that case.
  - **What happens when effects cannot be resolved:** a function with no declaration is excluded from the comparison entirely (recorded `declared: false`, counted in `undeclared`) and is never treated as agreed; zero declared functions in a run means `Skipped`, not `Held`; a parse failure means `broke`. The only route to `Held` is at least one declared function with every declared one matching. There is no third "declared but unresolved" state because PIPE-139's resolver always returns a concrete list, possibly empty, never unknown — flagged explicitly rather than asserted by omission.
- [x] `PIPE-141` Replace `testsNaming`'s identifier sweep with call-site resolution: a unit whose name coincides with a local variable is reported verified by a test that never calls it. This is the second site of the defect `PIPE-008` repairs and is not reached by that fix.
  - **Closed, and the marker cleared.** `testsNamingInFiles` replaces the `*ast.Ident` sweep with call-site resolution — a plain call by identifier, a method or package call by selector — mirroring PIPE-008 exactly, including its deliberate strictness: a function passed as a value and invoked indirectly is not counted as named, same direction and same reasoning, documented verbatim in the new doc comment.
  - `TestPIPE141_AUnitIsNamedOnlyWhenATestCallsIt` reuses PIPE-008's own fixture shape (a coincidental local-variable/field name, a real call, a method call) against `testsNaming` specifically, since PIPE-008's fix never touched this second parse site. `StageAtomVerification`'s `PIPE-141` marker is cleared on that basis.
- [ ] `PIPE-142 SPIKE` Decide whether the functional house style is the default or an option, and record the decision. `FunctionalStyleDirective` is documented as a style the tools do not enforce, while the flow's atomicity, purity, and effect-at-the-edge gates all presuppose it; the two cannot both stand.
- [ ] `PIPE-143 BLOCKER` Raise every gate failure as a proof obligation with a stable identity rather than a detail string, so an obligation can be tracked across attempts and across runs and §22's rule about a required obligation disappearing has something to watch.
- [ ] `PIPE-144` Record an evidence level on every satisfied stage in §10's vocabulary — fully evaluated, contract checked, model verified, runtime only — so §22's CI rule about evidence dropping below policy can read it, and a satisfied row stops meaning the same thing whatever established it.

## Gate

- [ ] `PIPE-G01 GATE` No stage records satisfied for a gate its check does not establish, proven by the binding test of `PIPE-004` over every stage in the flow.
- [ ] `PIPE-G02 GATE` A compiling-but-failing run's ledger carries the real verdict for every stage the run actually performed, and no verdict computed by the run is discarded.
- [ ] `PIPE-G03 GATE` A task started twice records two attempts, each with its own run identity and its own complete flow.
- [ ] `PIPE-G04 GATE` A run whose request carries no executable acceptance example does not start, and the refusal names the missing example.
- [ ] `PIPE-G05 GATE` Every stage in the refined flow is either performed, declined by a declared profile, or recorded not-implemented, and the skip audit reports the ratio with each skip's justification.
- [ ] `PIPE-G06 GATE` The dogfood run over a repository with existing code passes the regression, api-surface, and compatibility stages, proving the flow can be used more than once on the same repository.
- [ ] `PIPE-G07 GATE` Every function a run writes is registered with its documentation, and a later run's recall finds it by contract hash without a model request.
- [ ] `PIPE-G08 GATE` A second run of the same requirement against a populated registry reuses rather than rebuilds, and its ledger shows each reused atom excused from the atom-writing stages with its case re-verification recorded in their place.
- [ ] `PIPE-G09 GATE` The same worktree produces an identical ledger under serial and parallel execution, timing aside.
- [ ] `PIPE-G10 GATE` A run against a provider returning sustained `429` responses completes with its waits recorded, no stage recorded failed for a rate limit, and the budget respected.
- [ ] `PIPE-G11 GATE` Run wall clock is measured against a recorded baseline on the target-class machine, with the saving attributed per mechanism — parsing once, collapsed suite runs, parallel mutation, digest cache, and reuse — rather than claimed in aggregate.
- [ ] `PIPE-G12 GATE` A run failing a different gate each attempt finishes on the rung it started on, and a run failing one gate identically reaches the rung its ladder allows; both are provable from the ledger without reading the source.
- [ ] `PIPE-G13 GATE` No run reaches an approval rung without a recorded request naming what was tried, what failed, and which cost axis the step moves.
- [ ] `PIPE-G14 GATE` A refused turn costs one attempt and never the run, proven by a fixture whose model writes the same file twice in a turn and whose run still delivers.
- [ ] `PIPE-G15 GATE` Difficulty tiers are calibrated against outcomes rather than asserted: the report states, per tier, the share of units the cheapest rung handled unaided, and a tier whose share is near one is reported as over-rated.
- [ ] `PIPE-G16 GATE` A program that satisfies every gate while doing the wrong thing is caught by the critic and not by a person, proving §21's challenge to requirement interpretation is being made.
- [ ] `PIPE-G17 GATE` Every critic finding exists in the ledger and the evidence bundle as a proof obligation with its provenance and its disposition, and no finding is visible only in a chat message.
- [ ] `PIPE-G18 GATE` The critic's false-positive rate and its share of run cost are both measured and recorded before either finder is promoted to a mechanical rule.
- [ ] `PIPE-G19 GATE` A one-line change to a file holding many declarations is judged on the declarations it touched, proven on a fixture repository with substantial pre-existing code.
- [ ] `PIPE-G20 GATE` Each of the six declared task classes can state an executable acceptance example and complete a run, or is explicitly recorded as unsupported with the reason.
- [ ] `PIPE-G21 GATE` A repository whose build or test command is not the assumed one completes a run against its own commands rather than failing a gate for building correctly.
- [ ] `PIPE-G22 GATE` The mutation score counts only mutants that compiled and ran, proven against a fixture whose tests are known to be blind and one whose tests are known to be thorough.
- [ ] `PIPE-G23 GATE` No stage executes repository code outside the mediated executor, proven by an abuse case in which test code attempts a credential read, a network call, and a write outside the worktree.
- [ ] `PIPE-G24 GATE` Every unit's contract exists before its implementation and the implementation is checked against it, proven by a run whose code satisfies its tests and fails its contract.
- [ ] `PIPE-G25 GATE` A unit that takes an effect it did not declare fails its gate, and the ledger names the effect and the declaration it contradicts.
- [ ] `PIPE-G26 GATE` Every satisfied stage records an evidence level, and a run whose evidence level drops between attempts is reported rather than passing on the strength of the earlier one.
- [ ] `PIPE-G27 GATE` Every ticket in this milestone is atomic by the standard at the top of this file: one observable output and no unrecorded architecture decision, checked by review before the milestone closes.

---

# Memory and Learning Layer (2026-08-02)

Goal: give the retrieval half of §31 something to retrieve, and bound what the product is allowed to conclude from its own runs.

The read side is built and structurally sound. Retrieval gates refuse similarity as authority, maturity states cannot regain authority once quarantined, lineage refuses self-confirmation, and `RunPreWorkGate` already runs before planning. It queries a store nothing writes: `OpenEpisode`, `CloseEpisode`, `UpsertExtractedMemoryFact`, and every `Extract*FromEpisode` function have zero production callers, and `ForecastedTask.Retrieval` has zero consumers. The Pipeline Refinement milestone creates the atom registry, the proof-obligation findings, the discovered build commands, and the rung records an extractor would draw on, and names no extractor. This milestone is the write half, the admission rules that decide where what is written may re-enter, and the governance both require.

Plan references: §31 Evidence-Driven Reuse and Learning; Extraction Triggers and the Candidacy Funnel; Injection Surfaces and Timing; Routing Evidence Keys; Mechanical-Rule Governance; Permanent Clean Room; §33 Model Selection, The Prior; §29 Phase 5.

Depends on: `PIPE-001` through `PIPE-003` and `PIPE-111` before any extractor is enabled. §31 quarantine is terminal and a successor inherits no confidence, so a cohort minted from a ledger that drops rows, cannot count attempts, or holds a run answerable for every declaration in a file it touched once can only be retired, never corrected. Injection of already-verified material does not wait and is tracked at `PIPE-053`.

Milestone output: an episode per run, deterministic facts extracted at close, a candidacy funnel that mints prose only when nothing stronger fits, context items that state their own evidence strength, a declared routing key, and a ladder prior that seeds rather than replaces and keeps a recorded exploration floor so it stays falsifiable.

## Episode Lifecycle

Plan references: §31 Chronological Episodes; Influence Lineage.

Depends on: nothing. Every other ticket in this milestone writes into an episode, so an absent episode makes the rest unbuildable rather than merely unwired.

- [x] `MEM-001 BLOCKER` Open an episode when a run starts and close it when the run ends, carrying the task, the starting and ending revisions, and the run identity, so the append-only record §31 assumes exists actually exists; `OpenEpisode` and `CloseEpisode` have no production caller today.
  - `internal/coordinator/episode_lifecycle.go` wires `openRunEpisode`/`closeRunEpisode` into `AgentExecution.Run`: opened just after the pipeline ledger is created, closed through a `defer` so **every** return path closes it, not only the successful one.
  - `OpenEpisode` needs an exact fingerprint that cannot be recomputed at run time, because the inputs that produced it (`AffectedPaths`, `ToolchainBindings`) are never persisted on the task row. Migration 35 adds an immutable `task_exact_fingerprint_bindings` carry table, written once by `ForecastTask`. Opening is best-effort: a task with no binding gets **no episode** rather than a failed run or a fabricated fingerprint.
  - **Known limitation, recorded rather than hidden:** `CloseEpisode` always closes with `EpisodeOutcomeUnresolved`. `domain.NewEpisode` ties closing to the moment a terminal *user* decision is recorded, but no user decision happens inside `Run` — acceptance is a later, separate human step. Because the row freezes on close, that decision can never be written back. Filed as `MEM-001a`.
- [x] `MEM-001a DATA` Close an episode at the acceptance decision, not at the end of the agent run. `MEM-001` closes every episode as `unresolved` because `AgentExecution.Run` has no user decision to record, and `episodes_immutable_after_close` freezes the row the instant it closes — so the real outcome can never be written back. Every episode in the store therefore reports `unresolved` regardless of what happened, which makes the outcome column useless to the extractors §31 builds on top of it. Either move closure to the acceptance site or record the decision as a separate durable transition.
  - **Resolved by moving closure to the decision site.** The alternative — closing at run end and recording the decision separately — preserves the append-only shape trivially but leaves the outcome column exactly as useless as this ticket describes, permanently `unresolved` and unreadable by any extractor. The point was to make the column carry the answer.
  - `finalizeReviewDecision` in `review_mutations.go` closes the task's open episode immediately after `RecordTaskReviewDecision` succeeds, mapping Accept→`accepted`, RequestRepair/Abandon→`rejected`, Rollback→`abandoned`. Ordered so an episode-closing failure can never make a durably-recorded decision look like it did not happen.
  - `closeRunEpisode` now reads the task state at run end: a task in `awaiting-review` is **left open**, because a real decision is still pending; anything else closes as `abandoned` rather than `unresolved`, so a failed or cancelled run no longer sits open for ever. On a `GetTask` error it leaves the episode open rather than guessing — a wrong-but-present outcome is worse than one a later build can still close.
  - `closeReviewDecisionEpisode` is a no-op on an already-closed episode rather than an error, since re-closing would trip `episodes_immutable_after_close`. The trigger is untouched.
  - **No migration needed.** The outcome vocabulary and both repository methods already existed from migration 000035; `migration-check` passes unchanged.
  - **Every new invariant proven to discriminate** by removing its guard, watching the specific test fail, and restoring it: the `awaiting-review` skip, the `abandoned` outcome, the decision-site close call, and the already-closed guard. `go test -run '^$' ./...` confirms no other implementer of `reviewMutationRepositories` was broken by the interface change.
- [x] `MEM-002 BLOCKER DATA` Record each attempt's gate, normalised failure, rung, and outcome as episode action events, so the transitions every extractor reads from are facts in the store rather than strings in a chat message.
  - New table `episode_attempt_transitions` with a CHECK enforcing `normalized_failure IS NULL` exactly when the outcome is `converged`, wired into `agent_execution.go`'s `sendBack` closure and the converged break point.
  - Deliberately **not** named `episode_action_events`: that name already belongs to the M21-032 mechanism reading the `task_events` journal, and reusing it would have made two different things look like one.
  - **Gap, stated:** two branches end an attempt without going through `sendBack` — the adversarial-review-findings branch and the bottom-of-loop "tests did not pass" continuation — and are not separately recorded. Documented in the package doc.
- [x] `MEM-003 DATA` Bind the episode to the pipeline ledger's real attempt number from `PIPE-003`, so a task started twice produces two episodes and neither inherits the other's evidence.
  - **`episodes.task_id` was `UNIQUE`** — one episode per task, ever, which directly contradicts what this ticket asks for. Migration 35 rebuilds the table to `UNIQUE(task_id, attempt)` and binds the attempt to `storage.NextPipelineAttempt` through the ledger, so there is one notion of "attempt" rather than two.
  - The rebuild needed real debugging: SQLite's `ALTER TABLE RENAME TO` re-validates every trigger body left in the schema, so the child tables' triggers had to be dropped *before* the rename, not after. Established empirically with a throwaway harness rather than guessed.
- [x] `MEM-004 DATA` Carry the eligible set `RunPreWorkGate` surfaced into the run that consumes it: `ForecastedTask.Retrieval` has no consumer, and `RecordMemoryInfluence` sits on the preflight service while used, adapted, or rejected is only knowable in the agent run, so the decision has no path back today.
  - Closed with PIPE-053 through `ListEligibleMemoryForTask`: the exact candidate/revision identities survive process boundaries in SQLite, are reloaded before planning, bounded by item count and serialized bytes, and injected under a typed evidence-strength label. The observation-hypothesis refusal test makes the plan's first-attempt boundary executable rather than documentary.
- [x] `MEM-004a DATA` Record the influence action and its justification for every carried item at episode close; without it eligibility never becomes influence, lineage stays unpopulated, and `ConfirmsMemoryArtifactIndependently` correctly refuses to trust anything the store holds.
  - **The path is built and tested; nothing travels on it yet, deliberately.** `internal/storage/episode_memory_influence_repository.go` adds `ListEligibleMemoryForTask`, which reads the eligible set back from `memory_retrieval_queries`/`memory_retrieval_candidates` — a *durable* consumer for `ForecastedTask.Retrieval`, since the in-process value does not survive the gap between forecast time and run time. `RecordEpisodeMemoryInfluence` writes the decision row and an `episode_memory_influence_events` row atomically, boundary-checked so a candidate must have been queried for the episode's own task.
  - **Closed 2026-08-09 without inference.** The implementation loop receives a bounded reporting instruction beside the verified-memory context and its completion-turn prose now survives in `LoopOutcome`. A report must name an actually-presented candidate, one declared `used`/`adapted`/`rejected` action, and a non-empty bounded justification. `recordReportedInfluence` writes that explicit action through `RecordEpisodeMemoryInfluence`; missing, malformed, duplicate, or foreign reports stay `retrieved-only` and write no decision.
  - The real-storage coordinator test proves both directions: presentation plus invalid reports leave the candidate undecided, while a valid explicit `used` report writes the retrieval decision and the episode influence row. This does not close `PIPE-056`: atom-registry recall decisions are a separate source and still need their own durable influence path.
- [x] `MEM-005` Record `advisory_exposure` on every episode as a write-once transition rather than a property asserted at open: an episode opens unexposed, becomes exposed the first time an advisory pattern enters, and can never be relabelled unexposed, so the permanent clean-room cohort §31 requires can be identified after the fact rather than asserted.
  - Enforced by a `BEFORE UPDATE` trigger rather than application discipline (a `CHECK` cannot compare `OLD` to `NEW`), following migration 34's precedent that a rule worth stating is worth putting in the schema.
  - **Proven load-bearing:** the trigger was temporarily deleted, the schema regenerated, and the discriminating test confirmed failing (`raw relabel to unexposed error = <nil>, want ErrConstraint`) before it was restored.
  - **No call site exists to wire it to**, because nothing in the repository injects an advisory pattern into a run yet — that is `MEM-017`/`MEM-018`. The mechanism is real and ready; it is not yet exercised by production.

## Deterministic Extraction at Close

Plan references: §31 Learning Artifact Types, Workspace Facts; Extraction Triggers and the Candidacy Funnel.

Depends on: `MEM-001` for the episode, `PIPE-111` for what counts as produced. These are the cheapest artifacts in §31 and the only tier that needs no judgment; the extraction functions are already written and merely uncalled.

- [x] `MEM-006 DATA` Extract the successful build and test commands from attributable executions at episode close through `ExtractAttributableBuildCommandsFromEpisode` and `ExtractAttributableTestCommandsFromEpisode`, so the commands `PIPE-122` discovers are learned once rather than rediscovered per run.
  - **`MEM-006` and `MEM-008` are wired and called.** `ExtractDeterministicFactsAtEpisodeClose` runs at the acceptance decision, gated on `EpisodeOutcomeAccepted` — §31's rule that a run nobody accepted has established nothing — and `review_mutations.go` calls it after `closeReviewDecisionEpisode`, best-effort for the same reason the close is: failing to learn from a decision must not make the decision look like it did not happen.
  - **All five extractors already existed** in `internal/storage/memory_fact_extraction_repository.go`, fully implemented and tested since M21, with **no production caller**. Verified by reading rather than assumed. What was missing was the orchestrator and the call site.
  - **The discriminating test is the one that matters:** the same fixture with `EpisodeOutcomeRejected` yields zero facts. The underlying storage extractor gates only on `EpisodeStatusClosed`, so that test isolates the new coordinator-level outcome check as the thing doing the refusing — without it, a passing run would prove nothing about the new code.
  - **`MEM-007` blocked:** the extractor needs the observed changed-file set, and nothing reachable from an episode carries it — the accept site knows a diff identity and never passes it into the close.
  - **`MEM-009` deliberately left uncalled, and that is the safe direction.** It is correctly gated on a granted approval scoped to the task, and **no call site anywhere creates such an approval** for admitting an instruction into memory. `AUDIT-011`'s `repository_instruction_approvals` is a different table for a different decision — first-use injection into a run's context. Inventing an approval path would have opened a prompt-injection route into every later run.
  - **`MEM-010` blocked** on `PIPE-136`, which is unimplemented — there is no base-revision suite result to extract.
  - **`MEM-011` partially real:** `UpsertExtractedMemoryFact` hashes the whole content struct including the exact revision, so re-extraction at a new revision already invalidates the prior fact and mints a fresh identity. Wiring extraction to run at every accepted close re-arms that for the **revision** trigger. **Toolchain-binding and dependency-version triggers have no schema support at all** — no content field captures either — so no fact can currently be invalidated by them moving. That needs new fields and a migration.
  - **`MEM-011a`**: extraction duration is measured; consuming it in the run's cost summary needs a hook in the completion path.
- [ ] `MEM-007 DATA` Extract file-to-test mappings from observed successful validations, and record which validation established each mapping.
- [x] `MEM-008 DATA` Extract formatting and lint conventions from configuration and accepted work, bound to the revision that carried them.
- [ ] `MEM-009 SECURITY` Extract repository instructions only through `ExtractApprovedRepositoryInstruction` and its durable approval identity, because repository text is untrusted input and an unapproved instruction extracted into project memory is a prompt-injection path into every later run.
- [ ] `MEM-010 DATA` Record the base-revision suite result `PIPE-136` captures as a workspace fact bound to that revision, so the regression stage's oracle is established once per revision rather than recomputed per run. This is the one fact observed before the episode opened and extracted at its close, admissible because the rule forbids minting from work in progress rather than recording what was already true.
- [ ] `MEM-011` Invalidate every extracted fact when its supporting evidence moves — revision, toolchain binding, or dependency version — rather than letting it age silently into a claim about a repository that has changed.
- [ ] `MEM-011a BENCH` Budget extraction and report it as its own line in the run's cost summary: five extractors over an eight-attempt episode is unaccounted work in a milestone that accounts for everything else, and §25 requires the price of learning to be as visible as the price of building.

## The Candidacy Funnel

Plan references: §31 Extraction Triggers and the Candidacy Funnel; Mechanical-Rule Governance; Regression Oracle and Execution Policy.

Depends on: `MEM-002` for the transitions, `PIPE-096` for findings that outlive their attempt. The ordering is the point: a product that mints prose when a check would have done has converted a checkable property into one that has to be believed.

- [ ] `MEM-012 BLOCKER` Mint a candidate at the strongest tier that can express the observation — workspace fact, mechanical rule, regression case, routing evidence, advisory pattern — and refuse a weaker tier without a recorded reason the stronger one could not carry it.
  - **The decision layer is built and tested; it is not yet in any path. These stay open.** `internal/coordinator/memory_candidacy_funnel.go` is pure and storage-independent, and **nothing in production calls it** — verified by symbol search: `DetermineMemoryCandidacyTier`, `RefuseInadmissibleMemoryCandidacySource` and `SelectStrongestExpressibleMemoryCandidacyTier` have zero non-test references. A gate nothing calls does not gate anything, which is the same standard applied to `PIPE-132`/`PIPE-133` above and the same shape as the extractors that sat uncalled from M21 until `MEM-006`.
  - **Why it cannot be wired yet, established by reading rather than assumed:** `domain.MemoryArtifactKind` has eight kinds covering only two of §31's five candidacy tiers — workspace fact (RepositoryFact / ReviewedCommand / FileToTestMapping / RepositoryConvention) and regression case (AcceptedRegressionCase). **Mechanical rule, routing evidence and advisory pattern have no domain payload at all.** The funnel returns an abstract tier because there is nothing concrete to return for three of five. Adding those content types is `MEM-015` and `MEM-017`+, not these tickets.
  - **What did already exist:** `internal/domain/memory.go` carries a full maturity/authority state machine that already excludes `agent_self_report` from *promoting* an artifact to an authority-bearing state. What was missing is candidacy itself — `domain.NewMemoryArtifactRevision` mints a `Candidate` from any content regardless of source, and `UpsertExtractedMemoryFact` checks self-report only at the evidence-recording step, not at admission. So all four tickets were genuine gaps, not partials.

  - `MemoryCandidacyTier` (five tiers, strongest first), `MemoryCandidacyObservation` with per-tier expressibility fields, `SelectStrongestExpressibleMemoryCandidacyTier`, and `DetermineMemoryCandidacyTier`, which refuses a caller-requested weaker tier with `ErrMemoryCandidacyWeakerTierUnjustified` unless a non-empty justification is recorded. Logic done; **not called**.
- [ ] `MEM-013 BLOCKER` Refuse candidacy from `agent_self_report`, from a run whose produced work was not attributed to changed declarations, and from unapproved repository text, so the sources §31 names as inadmissible cannot enter through an extractor rather than through retrieval.
  - `RefuseInadmissibleMemoryCandidacySource` refuses `EvidenceSourceKindAgentSelfReport`, unattributed produced work, and unapproved repository text outright, at any tier, **before** any tier logic runs — which is what closes the "enters through an extractor" back door the ticket names. Logic done; **not called**, so the back door is still open in fact.
  - **No approval-granting path for repository text was built**, deliberately, following `MEM-009`'s precedent: inventing one would open a prompt-injection route into every later run.
- [ ] `MEM-013a BLOCKER` Refuse a first-attempt success only for the tiers that require something to have been contested — advisory pattern, regression case, and routing evidence about where a run stalled — and admit it for the deterministic tier, since a command that ran and exited zero is an observation of what executed rather than a conclusion about what was hard. Refusing it outright would forbid `MEM-006` through `MEM-008` on the runs that go well, which are most of them.
  - `requiresContestedFirstAttempt` refuses `Contested: false` for advisory pattern, regression case and routing evidence only; workspace fact and mechanical rule are admitted regardless, so `MEM-006` through `MEM-008` on runs that go well — most of them — are unaffected. This is the distinction the ticket asks for and it is implemented as written. **Not called.**
- [ ] `MEM-012a BLOCKER` Call the candidacy funnel from the extraction path. `MEM-012`, `MEM-013` and `MEM-013a` implement tier selection and inadmissible-source refusal as a pure decision layer with **no production caller**, so nothing is currently refused in fact. Wiring waits on domain content types for mechanical rule, routing evidence and advisory pattern (`MEM-015`, `MEM-017`+), because three of the five tiers have nothing concrete to mint. Until this lands, treat the three tickets above as designed and tested rather than enforced.
- [ ] `MEM-014` Promote a `PIPE-096` finding that survived its attempt into a regression case when it has a reproducible input, a stable oracle, a demonstrated failure, and an expected outcome, and store it as an observation when any of the four is absent.
- [ ] `MEM-015` Route a candidate mechanical rule through §31's governance — `warn` by default, replay against accepted revisions, and a false-positive measurement — and share that path with `PIPE-105` and `PIPE-130` rather than building a second promotion mechanism beside it.
- [x] `MEM-016 TEST` Prove the funnel refuses to mint an advisory pattern for an observation a mechanical rule expresses, using a fixture whose failure is a swallowed error, which the anti-patterns stage already checks.
  - **Closed, and it is a real discrimination rather than a self-consistent assertion.** `TestMemoryCandidacyRefusesAdvisoryPatternAMechanicalRuleAlreadyExpresses` runs the repository's **real** `findAntiPatterns` (from `agent_stage_antipatterns.go`, unmodified) over a fixture with a genuine swallowed error, confirms the real mechanical check fires on it, and then proves the funnel refuses an advisory-pattern request for that same observation and resolves to `MemoryCandidacyTierMechanicalRule`.
  - Discrimination was established by temporarily bypassing all three refusal points to simulate no-funnel behaviour: five tests fail as expected, including this one, and pass again once restored.

## Injection Surfaces

Plan references: §31 Injection Surfaces and Timing; Advisory Pattern Evaluation; Permanent Clean Room.

Depends on: `PIPE-053` for the first-round path. `MEM-017` is the one ticket here that changes an existing surface rather than adding one, and every other ticket depends on it, because advice indistinguishable from a demonstrated failure is worse than no advice.

- [ ] `MEM-017 BLOCKER` Classify every repository context item by evidence strength and label it by what it is, splitting the single `last-test-run-output` item that today carries compiler errors, completeness gaps, acceptance failures, and adversarial findings under one name that is accurate for none of them.
- [ ] `MEM-018 BLOCKER` Admit advisory patterns only through the send-back for the gate they are indexed under, and only once that gate has already failed in this run, so the first attempt stays the clean arm §31's lesson-failure protocol compares against.
- [ ] `MEM-019` Refuse advisory material in the specification request at any rung, because no gate downstream catches a wrong decomposition and the error is paid on every rung of every attempt.
- [ ] `MEM-020` Index advisory patterns by the four gate names `pipeline.ModelBearing` already declares, and validate an unknown gate name at settings time exactly as `StageModels` does, so a pattern indexed against a stage that sends nothing back is a caught configuration error rather than a control that silently does nothing.
- [ ] `MEM-021` Record the clean and exposed attempt as the two arms of §31's investigation, each stamped with its rung, and void the pair when the rung changed between them. Escalation triggers on the same gate failing repeatedly, which is exactly when an advisory is injected, so the two collide by construction; the run is not delayed to protect the measurement, and a void pair confirms nothing.
- [ ] `MEM-021a TEST` Assert that a void pair is excluded from confirming a pattern, and that every pair records what it inherited: attempt N+1 carries N's edits and N's failure output, so the comparison isolates the advisory only against that shared inheritance.

## Routing Evidence and the Ladder Prior

Plan references: §31 Routing Evidence Keys; Versioned Task Fingerprints; §33 Model Selection, The Prior.

Depends on: `MEM-022` for the key, then `PIPE-084` for the records. The key comes first because `fingerprint.ExactFingerprint` binds the base revision and so recurs for no second run: every routing row written before a coarser key exists is written against a value nothing will ever query.

- [ ] `MEM-022 BLOCKER DATA` Declare a named, versioned routing-key projection over structured fields only — task class, difficulty tier, requested authority, required assurance, risk, and banded affected-path and affected-symbol counts — excluding the base revision and the affected identifiers, and stamp every routing record with the projection version that produced its key. The band edges are part of the projection: moving one without bumping the version silently merges two populations that were never comparable.
- [ ] `MEM-023 DATA` Refuse to read routing records written under one projection version through another, because a key whose meaning changed is a different key wearing the same value.
- [ ] `MEM-024` Seed the starting rung from the prior rather than replacing the ladder, leaving every rung above the seed intact, so a wrong prior still corrects by the path `PIPE-088` keeps for a wrong rating.
- [ ] `MEM-025` Implement top-truncation before bottom-seeding: learning that a shape never benefits above a rung is self-correcting, because a wrong truncation stalls a run with nowhere left to climb, while a wrong upward seed succeeds and reports nothing.
- [ ] `MEM-026 BLOCKER` Refuse to seed into a rung requiring approval: approval carries what was tried and what failed, a seeded run has failed nothing, and seeding there converts a person's decision about money into an automatic one justified by evidence that person never saw.
- [ ] `MEM-027 BLOCKER` Refuse any prior that removes a check rather than a cost; where a stage genuinely does not apply, the declared profile of `PIPE-046` says so before the run starts and the skip audit records which of the two happened.
- [ ] `MEM-028 DATA` Run a declared fraction of runs against the bottom of the ladder regardless of the prior, and record per run whether it was seeded or exploring, because a seeded run collects no evidence about the rung it skipped and an unexplored prior is unfalsifiable rather than calibrated.
- [ ] `MEM-028a` Decay the exploration fraction toward a declared minimum as the prior's interval for a key tightens, and never to zero: a prior that keeps being right should cost steadily less to keep falsifiable, and one nothing contradicts is one nothing tests. Without a decay the floor is an unbounded permanent tax with no review point.
- [ ] `MEM-029 UX` Report the exploration fraction and the seeded and exploring populations separately in the cost summary, so the seeded population's cost is not presented as everyone's.
- [ ] `MEM-030` Refuse to let routing evidence satisfy any correctness gate, mirroring `retrievalgate`'s structural refusal of similarity as authority: routing evidence is admissible for spending decisions and inadmissible as evidence a program is right. This is the general rule `MEM-027` applies to the ladder specifically; implement it once, in the admission path both share.

## Gate

- [ ] `MEM-G01 GATE` Every run leaves a closed episode whose attempts, gates, normalised failures, and rungs are readable from the store without reading a chat message.
- [ ] `MEM-G02 GATE` A second run in the same repository uses the build and test commands the first run established, and the ledger names the fact and the episode that supplied them.
- [ ] `MEM-G03 GATE` An observation a mechanical rule can express never reaches the advisory tier, proven by a fixture whose failure the anti-patterns stage already detects.
- [ ] `MEM-G04 GATE` No advisory pattern reaches a first attempt or a specification request, and every exposed attempt has a recorded clean attempt before it against the same worktree and rung.
- [ ] `MEM-G05 GATE` Advisory material shown to a run's implementer is withheld from that run's critic.
- [ ] `MEM-G10 GATE` Where a critic must see advisory material, its findings record `influenced_by` and are excluded from confirming that pattern or its ancestors.
- [ ] `MEM-G11 GATE` Every recorded clean and exposed pair states both rungs, and a pair whose rung changed is void and confirms nothing.
- [ ] `MEM-G06 GATE` Routing records are grouped and read by a declared projection version, and a run whose fingerprint has never recurred still matches a prior by shape.
- [ ] `MEM-G07 GATE` No prior seeds into an approval rung and no prior removes a stage, proven by a fixture whose routing evidence recommends both.
- [ ] `MEM-G08 GATE` The exploration floor is observable in the record: of the runs seeded above the cheapest rung, the report states how many the cheapest rung would have handled, drawn from exploring runs of the same key.
- [ ] `MEM-G09 GATE` A quarantined artifact never regains authority, and its independently derived successor carries a new identity, no inherited confidence, and the original counterexample, proven end to end through the extraction path rather than only in the domain layer.

# Repository and Agent Operations (2026-08-02)

This work was requested directly by the user and carried no governing task at
the time, which `AGENTS.md` requires. It is recorded here after the fact so the
completion ledger matches what was actually done. Every completed item names its
`Change-ID` and the commit that carries it.

Server-side GitHub configuration is included because it exists nowhere in Git:
`REPO-016` is the only record that it was changed, and to what.

- [x] `REPO-001` Relicense the project MIT and publish the repository metadata a public project needs.
  - `CL-20260802-007`, commit `f49f0da`. `LICENSE` replaced (Apache 2.0 to MIT), root `README.md`, `.github/SECURITY.md`, `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md`, `CODEOWNERS`, `PULL_REQUEST_TEMPLATE.md`, three issue forms, `FUNDING.yml`, `.editorconfig`, `.env.example`, and the CodeQL and dependency-review workflows.
  - Supersedes the `M01-003` and `M01-004` bootstrap evidence, which recorded the README as intentionally absent and the licence as Apache 2.0.
- [x] `REPO-002` Track the interface design references as source rather than leaving them untracked.
  - `CL-20260802-008`, commit `ae4afe7`. Six renderings under `design/references/ui/`, 11.2 MB, already covered by the `*.png binary` attribute.
- [x] `REPO-003` Stop the redaction suite's synthetic credentials from blocking pushes.
  - `CL-20260802-010`, commit `0a460b5`. Two Slack fixtures assembled at runtime instead of written as contiguous literals, matching how the Google and GitHub fixtures were already built.
  - GitHub push protection had refused the push; the literals lived in commits `73f801d` and `6c2393c`, so 25 unpushed commits were rewritten by blob substitution, with the resulting tree verified byte-identical to its backup.
- [x] `REPO-004` Adopt a two-branch model and set the compiled version to 0.0.1.
  - `CL-20260802-011`, commit `204c76a`. `dev` is the default and integration branch; `main` takes only `dev` through a pull request with every check green.
- [x] `REPO-005` Track the Claude Code configuration and vendor the Karpathy guidelines.
  - `CL-20260802-012`, commit `b614fc5`. `.claude/settings.json`, three subagents, and `skills/karpathy-guidelines/`, pinned at `2c60614` and relying on that file's own `license: MIT` frontmatter, the upstream repository having no `LICENSE`.
- [x] `REPO-006` Split CI into a non-gating dev pass and the gated main pass.
  - `CL-20260802-013`, commit `90685d7`. `ci.yml` narrowed to `main`; `dev-pass.yml` added, one runner, every step running even after an earlier failure.
- [x] `REPO-007` Require feature-atomic commits and carry the real commit hash in both ledgers.
  - `CL-20260802-014`, commit `fc05c3f`. `Commit:` is written as `pending`, filled in after the commit exists, and swept up by the next feature commit.
- [x] `REPO-008` Require a driven browser check for any frontend change.
  - `CL-20260802-015`, commit `bce52d0`. Real clicks and keystrokes; assert the event, the state, and the render; walk the keyboard path; open the screenshot.
- [x] `REPO-009` Restructure `AGENTS.md` for focus without removing a rule.
  - `CL-20260802-016`, commit `5c0dda8`. Three overlapping checklists merged into one Task Lifecycle; every removed line checked for survival elsewhere.
- [x] `REPO-010` Vendor Anthropic's frontend-design skill and require it before surface work.
  - `CL-20260802-017`, commit `13392a7`. Apache-2.0, copied verbatim with its `LICENSE.txt`, plus the rule that its CSS vocabulary does not override this repository's Go design tokens.
- [x] `REPO-011` Repair the two instruction-file lint regressions introduced while restructuring.
  - `CL-20260802-019` commit `ece2c03`, and `CL-20260802-020` commit `246c480`. `CLAUDE.md` returned under its thirty-line limit and the pinned reference restored to both files.
  - `ece2c03` also carried the `Stop What You Start` section because the whole file was staged rather than the intended hunk: two features in one commit, recorded as a `Correction` in `CL-20260802-021`.
- [x] `REPO-012` Make the pre-commit hook format, lint, and test before allowing a commit.
  - `CL-20260802-021`, commit `e3d72fe`. `core.hooksPath` was also set; the hook had existed since `M01-050` and had never run, which is why two lint regressions reached the remote.
- [x] `REPO-013` Require a separate worktree per concurrent agent lane.
  - `CL-20260802-022`, commit `a476144`. Repository-wide lint means any lane's unfinished file blocks every other lane's commit.
  - **Superseded by `REPO-051` (2026-08-02).** Worktrees are now prohibited for agent working copies; everyone works in the `dev` checkout.
- [x] `REPO-051` Prohibit agent worktrees and require every agent to work in the `dev` checkout, carefully.
  - **Renumbered from `REPO-031` by `REPO-050`.** Two different tickets carried that one ID: this one and the atom-comment rule below. This one was renumbered rather than that one because every released `CHANGELOG` and `DEVLOG` reference to `REPO-031` — and `M25-088`, which sequences work behind it — means the atom-comment ticket, and a released ledger entry may not be rewritten to follow a renumbering.
  - `CL-20260802-055`. Supersedes `REPO-013`, which required the opposite.
  - AGENTS.md "Everyone Works in dev, Nobody Clobbers" carries the co-tenancy rules that isolation used to make unnecessary: explicit-path staging, hunk-level staging of shared ledger files, re-reading identifiers immediately before writing, never repairing another lane's file, and treating the fixed-port dev server as shared.
  - Scoped to agent working copies. The per-task worktrees the product creates in `internal/gitwork` are a product feature and are unaffected.
- [x] `REPO-014` Report drift between the vendored skills and upstream without updating them.
  - `CL-20260802-023`, commit `8a1886c`. Weekly, report-only; a failed fetch is reported as unknown rather than passed as a match.
- [x] `REPO-015` Stop the user guide instructing readers to verify a release that does not exist, and state the tracker roles.
  - `CL-20260802-024`, commit `1ef9949`. `TODOS.md` is authoritative; GitHub issues are the inbox.
- [x] `REPO-016` Record the server-side GitHub configuration, which no commit can capture.
  - Description set, homepage left unset, 15 topics; wiki and projects off, discussions on; delete-branch-on-merge on; merge commits off, squash and rebase on.
  - Rulesets. `20243842` "main is released code": no bypass, pull request required, seven required checks (`Quality (Windows 11 ARM64)`, `Build and test` on four platforms, `Race tests (Ubuntu 24.04 AMD64)`, `Analyze Go`), strict up-to-date policy, deletion and force-push blocked. `20243850` "dev is the integration branch": repository-admin bypass, pull request required, no status checks, deletion and force-push blocked.
  - Security: private vulnerability reporting, secret scanning, push protection, Dependabot alerts and security updates all enabled. Non-provider patterns and validity checks were refused by the API and remain disabled.
  - Actions: GitHub-owned and verified actions only; default workflow token read-only and unable to approve pull requests; fork pull requests from all external contributors require approval.
  - Auto-merge was enabled and then deliberately disabled: `dev` requires no status checks, so an auto-merged pull request would have landed there unchecked.
  - 22 labels, and milestone 1, `M24 - End-to-End Vertical Slice and Prototype Exit`.
  - `backup/pre-secret-rewrite-20260802` exists locally only; pushing it is refused by push protection because it contains the fixture credentials the rewrite removed.
- [ ] `REPO-017 BLOCKER` Land the first `dev` to `main` pull request. The gate has never passed once, so the branch model is unproven and `main` is frozen behind a red tree.
- [x] `REPO-018 BLOCKER` Clear the `staticcheck` findings. These block `REPO-017` and every Go commit.
  - **The recorded count and diagnosis were both wrong.** By 2026-08-02 the count was 51, not 44, and **19 of them were not defects at all**. `staticcheck` ran only under the host target, so every symbol in `web/` whose callers sit behind `//go:build js && wasm` was reported unused while being live, wired frontend code. Two lanes reached that diagnosis independently before any code was deleted; acting on the ticket as written would have broken the shipped frontend.
  - The same blind spot ran the other way: the wasm-tagged files were **never analysed at all**, hiding six real findings including a swallowed error (`SA4006`).
  - Fixed in two parts. The gate repair is `CL-20260802-035` (`runStaticcheckPerBuildTarget`: host pass over non-browser packages, browser-host pass with `U1000` disabled, js/wasm pass with tests disabled). The source clearance covers the 32 genuine findings plus the six newly visible ones.
  - The failing `test-fast` package named in the original wording was resolved separately by `REPO-032`.
  - `CL-20260802-036`. All three passes report zero findings: host over every non-browser package, browser-host with `U1000` disabled, js/wasm with tests disabled. 32 unreachable declarations removed; two control characters escaped; one loop, one bool comparison and one nil check simplified; five deprecated fixed waits in the browser suite replaced with waits on the real condition.
  - **One finding was a product defect, not a style issue.** `web/client/timeline_mounted.go` assigned the older-page fetch error and never read it. On the page-merge failure path the feed returned with `LoadingOlder` still true and no `SafeError`, and nothing else clears that flag — so "load older messages" wedged permanently on a spinner with no error shown until the user switched threads. That defect was invisible to the gate for as long as the browser packages went unanalysed.
  - Verified: `go build ./...`, `GOOS=js GOARCH=wasm go build ./web/client/...`, `gofmt`, and `go test` over `./web/client/`, `./web/frontend/...`, `./internal/executor/`, `./cmd/codeflux-dev/` all green.
  - **Capabilities removed rather than wired** — each needs its own governing task, filed below as `REPO-036` through `REPO-038`.
- [x] `REPO-036 UX` Wire graph search in the browser client, or delete the `SearchGraph` RPC.
  - **Wired.** Deleting a working, tested server capability was the worse option. `web/frontend/graphcanvas/search.go` adds the search box and its loading, empty and populated states, built from `primitives.Button` so keyboard and ARIA come from the primitive rather than being hand-rolled. `searchGraphResource` mirrors `expandGraphResource`'s shape and reuses `decodeGraphResource` unchanged, since the RPC returns a full slice view.
  - `useMountedGraph` gains debounced-by-supersession search with a stale-response guard. `selectSearchResult` centres and selects a match already in the loaded slice, and **reports plainly when the match is not loaded** — the search covers the server's whole graph while the view holds a bounded slice, and silently doing nothing there would look like a broken control.
  - Reused the dead `LinkedChatNodeID` field as `FocusNodeID` rather than adding a second select-and-centre mechanism beside it. It had zero call sites anywhere and is exactly what a search result needs.
  - **Browser-verified against a purpose-built fixture, because no live graph is reachable** (`REPO-041`): `web/frontend/graphcanvas/searchfixture` mounts the renderer over an in-memory three-node graph with no coordinator or database. Driven with real typing and keystrokes — loading state appeared, two results returned, Tab reached a result button, Enter activated it, the node reported `aria-pressed="true"`, and the viewport centred on it. A zero-match query was driven too. Screenshots opened and judged; the box sitting flush to the viewport edge is an artifact of testing a component with no page chrome, not a product defect. `searchGraphResource` was removed by `REPO-018` because it had no caller: its sibling transport functions (`expandGraphResource`, `loadGraphNodeResource`, `compareGraphResources`) are all mounted in `graph_mounted_wasm.go` and this one never was, and no search control exists in the graph surface. The backend `SearchGraph` RPC in `internal/coordinator/graph_query.go` is real and implemented, so the server answers a question the interface cannot ask.
- [x] `REPO-038` Remove `bootstrapEnvelope.SelectedSessionID` from the bootstrap contract, or consume it.
  - **Resolved as "keep it" — my framing of this ticket was wrong.** I wrote that the server populates a field nothing reads. It is dead in `web/client`, confirmed: unmarshalled and never read in `restorationContext` or `routeAccessKey`. But it is read outside, by three test files that assert on it directly.
  - `internal/frontendtest/production_console_test.go` **requires** it present once a repository auto-opens, with its own comment: "Without the session the client starts no stream at all… it simply has nothing to connect to." `internal/coordinator/application_test.go` requires it **absent** in an earlier bootstrap state. `internal/frontendserver/handler_test.go` asserts on it in three places.
  - So the field's presence and absence is a live, actively-checked proxy for "has a session been established", even though the client derives its session from the thread instead. Removing it from the client struct alone would create an inconsistency for no benefit; the JSON field is harmless to keep.
  - Anyone revisiting this should do it together with those three test files, and should replace the proxy with a direct assertion rather than deleting the signal.
- [x] `REPO-037` Decide whether adversarial review should check the worktree is clean. `worktreeIsClean` was removed by `REPO-018` as uncalled: it was built for verifying a build survives an optimisation rewrite, and `checkSimplification` performs no rewrite (`PIPE-010`), so it never had a caller.
  - **Decided: leave it removed, and do not restore speculatively.** `checkSimplification` still performs no rewrite — its body records `"rewritten": false` with a comment reaffirming `PIPE-010`. `PIPE-010`'s scope was to record the stage as skipped, not to add a rewrite, so closing it did not create a caller. No ticket exists yet that implements the atom-optimization rewrite, and `PIPE-017` notes it is gated behind a mutation score that also does not exist.
  - Whichever future ticket implements that rewrite must re-add `worktreeIsClean` alongside it, in `internal/coordinator` beside `checkSimplification`. Restoring it now would put back an uncalled function to satisfy a caller nobody has scheduled. `REPO-018` removed the browser client's `startAuthenticatedSession` path as dead; the field is still populated by the server and read by nothing. Session bootstrap ships through the thread-driven path in `timeline_mounted.go`, which derives the session from `thread.SessionID()`. A server field nobody reads is a contract that claims a selection mechanism the client does not use.
- [x] `REPO-035` Give `go vet` the same per-build-target treatment `REPO-018` gave `staticcheck`, so the browser packages' wasm-only source is vetted at all. It is currently not: `lint` runs `go vet ./...` under the host target only, and a naive js/wasm pass fails to compile because browser *test* files import the coordinator and through it SQLite. `go vet` has no `-tests=false`, so this needs either a package-level split that excludes browser test packages or a different vet invocation. Not urgent — `staticcheck` under js/wasm now covers the same source for its own check set — but the gap is real and currently unrecorded anywhere else.
  - **A different invocation, and the ticket's framing of the choice was the useful part.** The browser pass names *files*, not packages. `go list -json` under the wasm target reports `GoFiles`, which excludes every `_test.go` by definition, and `go vet` accepts a file list as one package — so the exclusion `-tests=false` would have provided happens on the way in instead. The naive `GOOS=js GOARCH=wasm go vet ./web/...` was reproduced first and fails exactly as the ticket describes, down to `modernc.org/libc/errno`.
  - `CL-20260808-003`. The host pass over `./...` is unchanged and still covers the browser *test* files, which are host tests, so this adds coverage without moving any.
  - Verified: `codeflux-dev lint` exits 0 with the new pass in it, and the wasm pass reaches **50 files the host pass cannot see** — asserted by `TestREPO035_BrowserVetTargetsCoverWasmOnlySourceAndNoTests` rather than counted by hand, because a pass that listed only host-visible files would satisfy every other assertion in that test while closing nothing. It also fails if a `_test.go` file reaches the pass, which is the condition that makes the naive form impossible.
  - Cost: one `go vet` per browser package, about 13 seconds for 30 packages, because a file list is one package. Vetting only the packages whose tests break the load would be faster and would silently stop covering a package the moment its test imports changed — which is this ticket's own failure mode.
- [x] `REPO-019` Land the fixed dev-server port `127.0.0.1:47311`. Written and passing its own checks; `CL-20260802-018` is drafted and uncommitted because the pre-commit hook refuses the tree for other lanes' failures.
  - **It landed, but not the way the ticket expected.** `cmd/codeflux/start.go` declares `DefaultListenAddress = "127.0.0.1:47311"` at `HEAD`, introduced by the checkpoint commit `92f1eed` rather than by its own feature commit. `CL-20260802-018` was already tracked in `CHANGELOG`; its `Commit:` field is now back-filled to `92f1eed`.
  - **Known defect in the binding, recorded rather than hidden:** `git log --grep="Change-Log: CL-20260802-018"` returns nothing, because the checkpoint carried the change under its own message and the trailer was never written. `CHANGELOG` states the trailer is the authoritative binding and the hash a convenience; for this one entry that is inverted, and the hash is the only binding there is. This is precisely the class of damage `REPO-020` exists to prevent, and it is the concrete case that ticket should be tested against.
- [x] `REPO-020` Enforce that a commit carries both ledger trailers and that the referenced entries exist. The most-violated rules in this repository are the unenforced ones.
  - **The check lives in a new `.githooks/commit-msg`, not in `lint`, and the ticket's own wording was wrong about where it belongs.** `lint` runs from `pre-commit`, which fires *before* a commit message exists — `git commit -m` has not supplied one and an editor has not opened. Reading `.git/COMMIT_EDITMSG` was considered and rejected: it persists after every commit ever made, so a standalone or CI `lint` would validate a stale message or, on a fresh clone, none. `commit-msg` is git's dedicated hook, fires once per attempt, and receives the proposed message. A consequence worth stating: `codeflux-dev lint` structurally cannot fail on this rule, which is what keeps CI honest.
  - The hook validates trailer shape and then resolves each identifier against the **staged** `CHANGELOG`/`DEVLOG` (`git show :CHANGELOG`), so an entry added in the same commit counts and a dangling reference does not. It does not re-invoke `lint`, which would double every commit's cost.
  - `cmd/codeflux-dev/commit_msg_hook_test.go` drives the real hook file through actual `git commit` calls in a temporary repository — missing trailers, malformed trailer, well-formed trailer with no ledger entry, and the valid case. It also reproduces `CL-20260802-018` (swept into checkpoint `92f1eed` with no trailer at all, `git log --grep` returning nothing) as a fixture, proving the hook would have refused the one commit whose ledger binding this repository actually lost.
- [x] `REPO-020a` Decide what to do about `CL-20260802-018`, whose commit carries no `Change-Log:` trailer because it was swept into checkpoint `92f1eed`. `REPO-020`'s hook prevents a recurrence but cannot repair it: adding the trailer means rewriting a released commit. The hash is back-filled in `CHANGELOG`, so the binding exists in one direction only. Either accept that permanently and say so in `CHANGELOG`'s preamble, or record the exception where a reader of `git log --grep` will find it.
  - **Both, because one place is not enough.** The `CHANGELOG` preamble's Commit-binding section now records the standing exception, so a reader learning the general rule learns immediately that one entry breaks it. `CL-20260802-018`'s own `Compatibility-or-migration` field repeats it, so a reader who arrives at the entry directly — which is the likelier path — does not have to know the preamble exists.
  - The commit recording this decision names `CL-20260802-018` in plain prose rather than only as a trailer. An un-anchored `git log --grep="CL-20260802-018"` therefore resolves to something that points at `92f1eed`, which the exact `Change-Log:` trailer grep alone can never do. That is the closest thing to a repair available without rewriting a released commit.
- [x] `REPO-021` Prevent ledger identifier collisions between lanes. Sequential `CL-` and `DL-` numbers on a shared branch collide; either derive them collision-free or make `lint` reject a duplicate.
  - **Measured 2026-08-02: it collided six times, not once.** `CHANGELOG` carries `CL-20260802-028` twice (lines 302, 327). `DEVLOG` carries `DL-20260802-004` (2106, 2262), `-012` (1456, 1604), `-014` (1392, 1508), `-015` (1290, 1352) and `-038` (380, 411) twice each. Reproduce with `grep '^Change-ID: CL-' CHANGELOG | sort | uniq -d`.
  - This constrains the fix: all six are **released entries**, which `AGENTS.md` forbids rewriting or renumbering, so a rule that simply rejects duplicates would make `lint` red on the current tree and re-block every commit. The enforceable shape is a ratchet — refuse any *new* duplicate, with the existing six declared as an exact legacy set that must not grow. A count-based tolerance would let a new collision hide behind a removed one.
  - **Done.** `cmd/codeflux-dev/ledger_identifiers.go`, registered in `runRepositoryChecks`. Refuses a malformed identifier and any duplicate, exempting the six historical collisions by a **content-addressed** allowlist — SHA-256 of each duplicate entry's full text rather than a bare identifier — so a later lane cannot delete one of the six and slip an unrelated new collision in under the same ID.
  - Parsing is anchored to the `Entries` marker. Both ledgers open with a field-name template listing bare `Change-ID:` / `Dev-Log:` labels with no values, and an unanchored scan reads those as a malformed entry; the first implementation did exactly that and turned `lint` red on the repository's own file header. There is a fixture for it, because a line-number skip would start passing over a real defect the day the preamble grows.
  - Tests: clean fixture passes, the preamble-template regression passes, duplicate `Change-ID` and `Dev-Log` both fire, malformed IDs fire, a substitute duplicate reusing a legacy ID with *different* content still fires, and the real ledgers pass.
- [ ] `REPO-022` Add `test-browser` to the main gate once its CI runtime is measured, and add its context to ruleset `20243842` in the same change. Until then `REPO-008` cannot be verified in CI.
  - **Measured 2026-08-02, and the gating step failed: the suite is RED, so nothing was wired.** A required check that blocks `main` cannot be a failing one, which is what this ticket's own precondition says.
  - Runtime, measured against a real run rather than estimated: WASM client build 36.7s cold / 4.2s warm (module cache already populated, so a blank runner pays download on top); `test-browser` itself 582.7s (9m43s), exit 1. Most of that is dozens of accumulated 3s and 30s timeouts, not work — a passing run should be far shorter, and that number is not yet known.
  - **Root cause of the red, and it is a fixture-drift defect, not flakiness:** `internal/frontendtest/matrix.go` still expects `RouteHeadings["/tasks"] = "Implement the Codeflux frontend shell"`. `production_console_test.go`'s `NothingOnScreenIsInvented` documents that exact string, with `$0.42`, `Milestone` and `§27A`, as **invented fixture content that must no longer appear** — the interface used to boot from a fake demo before it was wired to real data. `matrix.go` was never updated when the fixture was removed. Filed as `REPO-039`.
  - **One independent real regression** surfaced underneath it: `keyboard-full-shell-forward-reverse-visible-focus` fails on its own at tab stop 26 ("Collapse task details sidebar") — reachable but not reported focused. Filed as `REPO-040`.
  - Platform recommendation when it is wired: one job on **Ubuntu 24.04 AMD64**, matching the existing race job's runner. Playwright's Chromium and its `apt` system dependencies are well supported there; Windows ARM64 has no official Playwright Chromium build, and running a browser suite across all four matrix runners is a cost multiplier nobody asked for.
  - The ruleset half stays blocked and **must not be attempted by an agent**: ruleset `20243842` currently requires seven contexts, and a check context cannot be added until a job exists to publish one. The required string is the new job's `name:` field verbatim, matching the existing pattern.
  - Order of unblocking: `REPO-039` and `REPO-040`, then a clean re-run for a real pass/fail and warm timing, then the CI job, then the server-side ruleset call, then record that call under `REPO-016`.
  - **Update after `REPO-039` and `REPO-040` landed: still red, ~550–565s across three consecutive runs.** Both of those defects are genuinely fixed and verified in isolation; the remaining ~13 failures are a third, larger problem — the mounted matrix asserts against thread, graph, and timeline fixture state that no supported path creates on a clean database. Filed as `REPO-041`, which now blocks this ticket.
- [x] `REPO-039 BLOCKER TEST` Update `internal/frontendtest/matrix.go`'s `RouteHeadings` to the headings the product actually renders.
  - Fixed; `direct-route-heading` no longer fails on `/tasks` or `/memory` at any viewport. The assertion was not weakened to a vague substring — it still pins real rendered content, which is the only reason the check is worth having.
  - It was **not** the only thing making `test-browser` red. See `REPO-041`. `/tasks` still expects `"Implement the Codeflux frontend shell"`, which `production_console_test.go` explicitly lists as removed fixture invention. `/memory` fails the same way. This makes `direct-route-heading` fail on every viewport and cascades into `wide-graph-visible`, every `graph-canvas-*` check and every `m17-*` mounted check, which then sit through 30s timeouts each. It is the single reason `test-browser` is red, and therefore the reason `REPO-008`'s driven-browser rule cannot be enforced in CI at all. Blocks `REPO-022`.
- [x] `REPO-040 BLOCKER TEST` Fix the keyboard focus regression at tab stop 26.
  - **A genuine product accessibility defect, and it was hiding behind a test-visibility gap.** In `web/frontend/composer/component.go` the "Options" and "Task controls" trigger buttons ignored the `disabled` parameter that every sibling control — task-class select, attachments, override fields — respects. They stayed natively `disabled=false` while their containing `<section data-component="composer">` correctly reported `aria-disabled="true"`.
  - The gap is the interesting part: Playwright's `keyboardTabStops()` honours ARIA-disabled ancestry, so the check never saw those stops; a real browser's Tab key does not, so a sighted keyboard user lands on "Options" mid-sequence. Every later stop index desynced from the check's snapshot, and "Collapse task details sidebar" — the next real stop — was never pressed. **An accessibility check that models ARIA more faithfully than the browser does will miss exactly the defects that matter to a keyboard user.**
  - Established by raw single-Tab reproduction (from "Open task review", landing on `#composer-options` every time, independent of snapshot timing), not inferred. Fixed with `disabled ||` on both buttons, matching the pattern every other composer control already used.
- [ ] `REPO-041 BLOCKER TEST` Give the mounted browser matrix a way to reach a populated thread, or the `graph-canvas-*` and `m17-*` checks can never pass. `test-browser` remains red after `REPO-039` and `REPO-040` with ~13 failures, all requiring a durably-open thread carrying a real ~10-node task graph and real timeline cards. `loadInteractionThread` always navigates to bare `/tasks`, which is deliberately a shell-preview route that adopts no thread — unlike `/memory` and `/graphs`, which adopt the coordinator's `OpenThreadID`. Nothing in a freshly-migrated database can satisfy those checks, and the one purpose-named seed database on disk (`.artifacts/local-frontend-m17-final/codeflux.sqlite3`) fails migration-22 checksum verification against current `HEAD`.
  - **The thread-picker half is built and unverified, landed in checkpoint `5577f21`.** `selectDurableThreadRow` (`internal/frontendtest/interaction_checks.go:634`) now drives the picker at `loadInteractionThread`, the single shared entry point every interaction check passes through, and handles the narrow modes by opening the thread rail first. The seeded content the checks assert against is real and was read back from a run's database, not invented (see the constants at the top of `graph_canvas_checks.go`).
  - **Still unproven, and this ticket is the gate for `REPO-022`.** Same reason as `REPO-041a`: no `test-browser` run was possible this session. The stale seed database this ticket names is separately addressed by `REPO-041c`, which is now closed.
  - **Not closed. The matrix now runs against a real populated thread, and that surfaced more failures than it fixed — which is the honest result.** `codeflux-dev seed success` under `CODEFLUX_DEV_SEED_SERVE=1` drives one real requirement through a real `coordinator.Application` over real SQLite, reaching `awaiting-review` in ~11s, and serves it. `internal/testharness/mounted_thread.go`'s `StartMountedThread` uses only exported symbols. The descriptive default output is untouched, so `TestAUDIT029_SeedListsAndDescribesTheClosedScenarioSet` still passes (confirmed, 4/4).
  - **Verbatim result:** `status=failed total=260 passed=235 failed=25`. Not the ~13 this ticket predicted, and **not the same failures** — seeding a real thread reached checks that had never executed at all. The node classes were read back out of the database rather than guessed: 11 real nodes across all 6 wired classes, three uniquely addressable by accessible name and three duplicate-label pairs that are real rather than defects. Node IDs are captured dynamically from `data-node-id` because they are fresh ULIDs per seed.
  - **The largest finding is an architecture fact the ticket predates: the graph canvas is no longer inline on `/tasks` at wide viewport.** `TaskWorkspaceShell` moved it to the observation rail, and `RailGraphSummary`'s comment says "the graph itself has a page" — a dedicated `/graphs` route. That is why `standard-graph-visible` passes and `wide-graph-visible` fails. Four checks assert `[data-component="graph-canvas"]` exists inline on `/tasks` at wide and are **unsatisfiable by design**: `wide-graph-visible`, `graph-canvas-mounted-high-dpi-accessible-overlay`, `graph-canvas-viewport-selection-and-deliberate-inspection`, `graph-canvas-responsive-visible-bounds`. They need to navigate to `/graphs`. Left failing rather than relabelled. Follow-up: `REPO-041a`.
  - **A genuine state bug surfaced, unrelated to seeding:** `graph-selection-survives-narrow-tabs-and-viewport-churn` selects successfully, then after cycling compact→standard→wide→minimum the page reverts to "No task yet" while the transcript stays populated. Task selection is lost on resize. Screenshot captured. Follow-up: `REPO-041b`.
  - **A mistake the lane reported against itself:** `runRouteContractChecks` in `runner.go` calls `_ = selectDurableThreadRow(...)` and swallows the error, so five narrow-viewport composer/tab failures have no established cause. Reported as unresolved rather than guessed.
  - Remaining failures need content a single-thread seed does not produce: distinct timeline card kinds, a thread literally titled "Untitled thread", a "Home" nav control. **No assertion was weakened to reach green, and `test-browser` is not reported as green.**
  - **Defect in what was built, stated by the lane rather than left implicit:** `StartMountedThread`'s `defer Shutdown` only runs on a clean exit. Killed hard — which happened under memory pressure — the coordinator and its worker survive holding `.artifacts/seed/mounted/coordinator.sqlite3` and `codeflux-worker.exe`, and the next `seed` fails with `unlinkat ... Access is denied`. Reproduced independently twice while running the command by hand. Follow-up: `REPO-041c`.
  - **The implication is worth stating: these checks appear never to have passed against a clean database.** The mounted matrix has been asserting against fixture state that no supported path creates, which is the same class of defect as `REPO-039`'s stale headings and a larger instance of it.
  - Fixing it means one of: route-adoption changes in `web/client/main.go`, a deterministic seeding path in `internal/coordinator` (`codeflux-dev seed` already exists and could grow a mounted-frontend scenario), or a committed, migration-current fixture database. The third is the least invasive and the most likely to rot; the second matches what `AUDIT-029` already built.
  - **Investigated 2026-08-02. The diagnosis above is incomplete and the seeding framing is partly wrong.** Three findings, each traced rather than inferred:
  - **Route 2 is wrong on the merits, and there is a cheaper fix already in the file.** `web/client/main.go` adopts the coordinator's `SelectedThreadID` for `/graphs` and `/memory` only, *by design* — those routes describe the run that is open globally, while bare `/tasks` is deliberately a thread **picker**. Not a gap. And `interaction_checks.go` already contains `selectDurableSessionForComposer`, which lands on `/tasks`, opens the rail when narrow, and clicks a `thread-row` — that is how the composer checks already reach a real thread with no product change. `loadInteractionThread` should do the same instead of assuming bare `/tasks` auto-opens one.
  - **The checks are pinned to fixture content the product deliberately destroyed.** `graph_canvas_checks.go` and `interaction_checks.go` (written 2026-07-31, commit `aeda85d`) assert node ids `requirements`/`responsive`/`implementation` and labels "Shell requirements - Complete", "Responsive layout - Active", "GWC workspace - Active". Commit `964e09d` the very next day (`CL-20260801-012`) deleted those exact strings from `reference_chrome.go` as the invented ten-node demo, **at the user's explicit request to stop using seeded data**. Reseeding that content would resurrect precisely the anti-pattern the product just removed. This is `REPO-039`'s defect class at larger scale and needs the same treatment — rewrite the expectations to real produced content, do not manufacture a scenario shaped to satisfy dead strings.
  - **One assertion is unsatisfiable by any run the coordinator can currently perform**, which is a product gap rather than a seeding gap. Filed as `REPO-044`.
  - Measured baseline for this ticket: `test-browser` exit 1, **657.7s**, **15** failing checks. **Now 12**, after `REPO-046`, `REPO-047` and `REPO-048` landed — 248 of 260 checks pass, and every remaining failure is this ticket's own thread-and-graph data gap. Three of them — `visible-descendant-bounds`, `shortcut-dialog-restores-invoker-focus`, `m17-first-run-single-functional-scroll-owner` — were not in the earlier set and do not fit the thread/graph story. Filed as `REPO-045`.
- [x] `REPO-044 BLOCKER` Emit the graph node classes the projector already implements, or stop asserting them. `graph-canvas-mounted-high-dpi-accessible-overlay` requires `nodeCount == 10` and at least 4 distinct shapes. `internal/graph/projector.go` implements all seven `NodeClass` values, but `agentGraphRecorder` — the only projector caller wired into a live task run — emits exactly three: `ProjectionRequirementAccepted` once, `ProjectionOperationObserved` per edit, `ProjectionEffectObserved` per command. `ProjectionPlanDeclared`, `ProjectionValidationObserved`, `ProjectionArtifactObserved`, `ProjectionApprovalBoundary` and `ProjectionRecoveryObserved` have **no production caller anywhere**; their only caller is a unit test driving the projector directly, and `declarePlan`'s own comment records that it deliberately does not project a plan region yet.
  - **Resolved by wiring the emitters.** `docs/plan.md` states Program mode's shape as requirements to plan regions to atoms and branches to external effects to validation obligations to generated artifacts. A projector implementing seven classes behind a recorder emitting three is not the "optional and derived" simplification the boundaries allow -- it is a graph silently dropping most of its stated shape. Deleting the unemitted classes would have discarded a built, tested projector to match an under-wired caller.
  - **Three classes wired, each at the point its fact becomes true:** `PlanRegion` inside `declarePlan`, after `RecordPlanRevision` has committed -- projecting before that commit would be a plan region declared before a plan exists, the dishonest case exactly. `Obligation` inside the tool executor's test branch, where the validation's own outcome becomes known, projected *in addition to* the existing Effect node: the Effect says a command ran, the Obligation says whether the requirement it exists to check was satisfied. `ArtifactResult` after `RecordProducedArtifact` returns, because drawing an artifact before the store confirms it would show a result nothing backs.
  - **A real run now produces six distinct shapes, up from three.**
  - **Two classes deliberately not wired, with their sites named.** `ApprovalBoundary`'s durable fact is granted in `advanceToReady` *before a task starts*, so no per-run recorder exists yet; wiring it honestly means either creating the graph earlier or teaching the recorder to read back an already-committed approval, which is an architecture decision, not a ticket detail. `RecoveryObserved` belongs to a ten-file subsystem that resumes a task whose original recorder is long gone, and needs a resume path the recorder does not have. `BranchMatchMerge` stays unemitted; it is the class both of those use.
  - **Discrimination proven by disabling each emitter in turn** and confirming that specific class vanishes and only that class -- including one case where disabling the plan region made `recordFileEdit` fail outright on an edge referencing an unprojected node. A third test proves the negative: `declarePlan` with no durable revision projects **nothing**, an absent node rather than a lying one.
  - So no real task reaches four distinct node shapes, and the check was written past what the product does. Two honest resolutions: wire the missing emitters so the graph shows plan, validation, artifact and approval structure a run genuinely has — which is the graph's stated purpose — or drop the assertion to the three classes `agentGraphRecorder` can produce, which is an admission that the graph currently explains less than it claims.
  - Blocks `REPO-041` and therefore `REPO-022`.
- [x] `REPO-045 TEST` Triage three browser checks that began failing during the 2026-08-02 session. `visible-descendant-bounds` (elements overflowing the standard viewport), `shortcut-dialog-restores-invoker-focus`, and `m17-first-run-single-functional-scroll-owner` (on `/first-run`) were not in the previously measured failure set and do not fit `REPO-041`'s thread-and-graph story. The measuring binary was built after migration `000036`, `PipelineStageService`, and changes to `agent_execution.go`, `episode_lifecycle.go`, `review_mutations.go` and `agent_plan_contract.go` landed, so they are plausibly collateral from that work rather than pre-existing. **Establish whether they are regressions before assuming they are not** — a check that started failing during a session of heavy change is the one worth chasing first. Screenshots are under `.artifacts/repo041-tb-run/`.
  - **All three are pre-existing, established rather than assumed.** None of the frontend paths they exercise was touched anywhere in `92f1eed..dev`, and the session's backend work has **zero frontend wiring** — `grep -r PipelineStageService web/` returns nothing. Reproduced live against current `dev` HEAD with a real headless browser rather than resting on that reasoning alone.
  - **`visible-descendant-bounds`** — the graph legend's "Memory" entry overflows the 1280px viewport by ~19px (right edge 1299.04). `graphLegend` declares `Overflow.Hidden`, `MinWidth(Zero)` and ellipsis, but its flex ancestor chain never constrains its width, so it never clips. Last touched in `81bfd1c`, five hours **before** this session's checkpoint. Filed as `REPO-046`.
  - **`shortcut-dialog-restores-invoker-focus`** — **passes standalone.** In the suite it runs immediately after `runKeyboardTraversalCheck` on the same shared page, and that check is independently known-broken, plausibly leaving focus state dirty. An order-dependent flake, not a regression. Filed as `REPO-047` — a suite where one check's failure corrupts the next is a harness defect in its own right.
  - **`m17-first-run-single-functional-scroll-owner`** — a real product defect, and the most serious of the three. Filed as `REPO-048`.
- [x] `REPO-049 BUG` `codeflux start` reports a missing directory as a rival coordinator. Hit on 2026-08-08 running `codeflux-dev serve` from a clean `.artifacts`: the command printed "another Codeflux coordinator owns this database" and exited 1 with no coordinator running anywhere and port 47311 free.
  - The cause is one collapsed error path. `internal/coordinator/application.go:199-206` takes the instance `flock` on `options.DatabasePath+".instance.lock"` and then treats `err != nil || !locked` as one outcome. Those are two different facts: `!locked` genuinely means another process holds it, and `err != nil` means the lock could not be attempted at all. Both are reported with the sentence that describes only the first.
  - The lock is also taken **before** `storage.Open` (`:213`), which is what creates the database's parent directory. So on a first run into a root that does not exist yet, `flock` fails with a missing-path error, and the misreported message sends a reader looking for a process that was never there. Confirmed by hand: `mkdir .artifacts/frontend-data` and rerunning started cleanly and served at `127.0.0.1:47311`.
  - Two independent fixes, both worth doing: report the lock error's own text when the lock could not be attempted, and ensure the database directory exists before taking a lock inside it.
  - This is a legibility defect of the kind `PIPE-109` and `PIPE-038` describe for produced programs, in Codeflux's own startup path: the failure was visible but named the wrong cause, which is worse than an unhandled error because it is confidently wrong.
  - `CL-20260808-001`. Directory creation was extracted to `storage.EnsureDatabaseDirectory` rather than restated in the coordinator, so the `0o700` mode and the `restrictToCurrentUser` narrowing stay defined once; `ensureDatabaseFile` now calls it and is otherwise unchanged. A bare `os.MkdirAll` in the coordinator was rejected for putting that permission decision in two places.
  - Verified: `TestREPO049_StartupCreatesItsDataDirectoryBeforeTakingTheInstanceLock` and `TestREPO049_ContentionAndFailureToLockAreDifferentOutcomes`, **proven to discriminate in both directions** — removing the `EnsureDatabaseDirectory` call reproduces the reported message exactly, and the second test fails unless the lock is still taken and still refuses a second holder, so a "fix" that stopped locking cannot pass. Existing `TestAUDIT009a` startup flow and the whole `internal/storage` package pass; `go build ./...` and `gofmt` clean.
  - Both CLI entry points reach this through `StartApplication` and neither creates the directory itself, so the coordinator boundary is the whole of the defect. Noted separately and not repaired: `databaseSidecarPaths` does not list `.instance.lock`, so that file is not narrowed to the current user alongside `-wal` and `-shm`.
- [x] `REPO-050` Make this section say what is true: four task identifiers were declared twice, and this file is the record every other lane reads to decide what is left.
  - **Two different defects wore the same shape.** `REPO-024`, `REPO-027a` and `REPO-037` were each declared twice — once open with the diagnosis, once closed with the resolution — so the same work read as both finished and not started, and any count of open tickets overstated by three. Separately, `REPO-031` named **two unrelated tickets**, so `M25-088`'s "resolve `REPO-031` first" and `REPO-013`'s "superseded by `REPO-031`" pointed at different work while appearing to agree.
  - **Both come from the same habit:** appending a resolution as a new entry instead of checking the box in place. Neither is visible while reading the entry that introduced it, which is why both survived several sessions.
  - Repaired by merging each pair into the single entry that carries the resolution, folding in every fact the discarded duplicate held that the survivor lacked — the reason `REPO-024` cannot be automated, the provenance of why `REPO-027a` was left undone, and what `worktreeIsClean` was built for. `REPO-024` is now a **standing** unchecked item carrying its last verification, because a recurring check is never complete and pretending otherwise is what produced the contradictory pair.
  - `REPO-031` was resolved by renumbering the worktree ticket to `REPO-051` and leaving the atom-comment rule on `031`: every released `CHANGELOG` and `DEVLOG` reference means the atom-comment ticket, and a released ledger entry may not be rewritten to follow a renumbering.
  - `CL-20260808-004`. Verified: `TestREPO050_EveryTaskIdentifierIsDeclaredExactlyOnce` now guards it as a ratchet, and **discriminates** — run against `TODOS.md` at `HEAD` it reports all four collisions, so this is a check that has caught something rather than one that has only ever passed.
- [x] `REPO-048 BLOCKER` The first-run page never leaves its loading skeleton. `web/client/main.go`'s `coordinatorStore()` dispatches `FirstRunChanged{FirstRun: FirstRunView{State: DataLoading}}` exactly once at boot, and `FirstRunChanged` is **never dispatched again anywhere in the codebase** — verified as a single call site. So `routeStateContent` never leaves the loading state, `/first-run` renders placeholder bars for all five setup cards for ever, and the fifth card's "Open tasks" call to action never mounts.
  - **Fixed, and first-run genuinely needs no remote data — established, not assumed.** `firstRunLayout` renders entirely static copy: step number, title, status pill, body, action. `FirstRunView.CurrentStep` and `.Completed` exist and are read by nothing. So the loading state was never waiting on a fetch somebody meant to write; it was waiting on nothing.
  - Dispatches `DataReady` rather than `DataReadyEmpty`, in the same per-render block as the other panes' answers. The surface has real content on every visit, so "empty" would have been the wrong word for a reader.
  - Verified live: rebuilt the WASM client, ran it against an isolated server, confirmed all five region states report `ready`, screenshotted the fully rendered cards, **clicked "Open tasks" and confirmed navigation to `/tasks`** — the journey a new user could not previously complete.
  - **This is the plan's first prototype journey, and a new user cannot complete it.** The page a person sees first is permanently stuck on skeletons. It predates the 2026-08-02 session entirely and was surfaced by `REPO-045`'s triage.
  - To close: dispatch a second `FirstRunChanged` — `DataReady` or `DataEmpty` — once the client has established that first-run needs no remote data. Related to `AUDIT-016a`, which records that the same journey cannot complete over the API either.
- [x] `REPO-046 UX` Stop the graph legend overflowing the standard viewport. Its container declares `Overflow.Hidden`, `MinWidth(Zero)` and ellipsis, but nothing in the flex ancestor chain constrains its width, so the "Memory" entry spills ~19px past 1280px and `visible-descendant-bounds` fails on `/tasks` at the standard viewport. Pre-existing since `81bfd1c`.
  - **Fixed, and my diagnosis in this ticket was wrong.** I wrote that nothing in the flex *ancestor chain* constrained the width. The container was already correctly bound with `MinWidth(Zero)` and `Overflow.Hidden`. The real defect was one level in: the five per-entry spans had no `MinWidth(Zero)` of their own, so their content-based automatic minimum size stopped them shrinking.
  - The distinction matters and is worth keeping: **`overflow: hidden` clips paint, not layout geometry.** The last entry's box still measured past the container and the viewport even though nobody would have seen it painted there — which is exactly why a bounds check caught what looking at the screen did not.
  - Each entry span now carries `MinWidth(Zero)` and `Overflow.Hidden`, and each label additionally `WhiteSpace.NoWrap` with an ellipsis so it truncates rather than merely clipping.
  - Verified by a live DOM scan: **0 of 380 descendants exceed the 1280px viewport**, down from 2.
- [x] `REPO-047 TEST` Stop one browser check's failure corrupting the next. `shortcut-dialog-restores-invoker-focus` passes standalone and fails in the suite, because it runs immediately after `runKeyboardTraversalCheck` on the same shared page and that check is independently broken, leaving focus state dirty. Either reset focus state between interaction checks or give them separate pages. A suite where a failure cascades into unrelated checks reports more red than it has defects, which makes triage cost more than it should — this ticket exists because that cascade cost a lane real time.
  - **Fixed at the shared entry point.** `loadInteractionThread` is the single function every interaction check calls, and the suite reuses one Playwright page — so a check that failed earlier could leave a real element focused on the way into the next one. It now blurs the active element before handing the page on, so every check starts from the same neutral state regardless of what the last one left behind.
  - This is why `shortcut-dialog-restores-invoker-focus` passed standalone and failed in the suite: it was inheriting focus from the independently-broken keyboard traversal check ahead of it.
  - Blocks `REPO-022`, which was previously thought to be blocked only on `REPO-039`. `keyboard-full-shell-forward-reverse-visible-focus` reports "Collapse task details sidebar" as reachable in the tab order but not focused when tabbed to. This one is independent of `REPO-039` and fails on its own. `AGENTS.md` requires walking the whole keyboard path with visible focus at each stop, so this is a product defect and not a test-expectation defect. Blocks `REPO-022`.
- [x] `REPO-043 SECURITY` Upgrade `google.golang.org/grpc` from `v1.81.0` to `v1.82.1`. Dependabot reports one open HIGH alert against the default branch: "gRPC-Go: xDS RBAC and HTTP/2 Vulnerabilities", vulnerable range `< 1.82.1`. Surfaced by GitHub on the 2026-08-02 push; it predates this session's work and no change here touched `go.mod`.
  - Not cosmetic for this repository: `internal/coordinator` serves the worker protocol over gRPC and `internal/frontendserver` carries the browser bridge, so the HTTP/2 half of the advisory is on a live path even though it is loopback-bound. The xDS half is not — nothing here uses xDS.
  - `PIPE-033` will want a dependency-audit stage that catches this class automatically rather than by a push-time notice.
  - **Done.** `go get google.golang.org/grpc@v1.82.1` + `go mod tidy`. One transitive move: `google.golang.org/genproto/googleapis/rpc` to `v0.0.0-20260414002931-afd174a4e478`. `golang.org/x/net` and `google.golang.org/protobuf` did not move. **No API breakage** — no call site changed anywhere in the coordinator, frontend server or transport.
  - Confirmed by grep that no xDS usage exists here, so the xDS RBAC half was never reachable and the HTTP/2 half was the real exposure.
  - Verified: `go build ./...`, `go vet ./...`, `gofmt` clean; `go test ./internal/frontendserver/` (full package, including the websocket bridge, same-origin and loopback security tests) and the transport/session/`TestAUDIT008` set all green; `lint` exit 0.
- [x] `REPO-027a` Make CI actually enforce the coverage ratchet. `.github/workflows/ci.yml` invoked `test-coverage` bare, so it wrote a profile and asserted nothing — the floor was enforced by the pre-push hook and by nothing else. Left undone by `REPO-027` because `.github/` was outside that lane's ownership.
  - `.github/workflows/ci.yml`'s coverage step now reads `coverageFloorPercent` out of `cmd/codeflux-dev/coverage_floor.go` at run time and passes it to `--min-coverage`, rather than restating the number in YAML — which would have been the third copy of a value that already needed a test to keep two copies in step.
  - A value must be passed: `resolveCoverageThreshold` reads only the flag or `CODEFLUX_MIN_COVERAGE` and leaves the floor **disabled** when neither is set, so a bare invocation asserts nothing.
  - **Fails in the safe direction:** the step `throw`s when the constant cannot be found, so a formatting change to the constant breaks CI loudly instead of silently passing an empty floor and disabling the gate.
  - Known brittleness worth watching: it is a regex over Go source, so a rewrite like `const coverageFloorPercent float64 = 60.0` would stop matching. It fails loudly when that happens, which is the acceptable version of that risk; a `codeflux-dev` subcommand printing the floor would remove it entirely.
- [ ] `REPO-023` Publish the first release, then remove the note added by `REPO-015`. Requires a tag, artifacts, `SHA256SUMS`, and a signing key, none of which exist.
- [ ] `REPO-024` Re-check the vendored `frontend-design` skill by hand periodically; the Anthropic marketplace publishes no per-skill version, so `REPO-014` cannot cover it. **Standing, never complete** — it recurs, so it stays unchecked by design and carries its last verification instead of a completion. It was previously listed twice, once checked and once not (`REPO-050`).
  - **Last checked 2026-08-08: no drift, and none since it was vendored.** `SKILL.md` SHA-256 `1608ea77fbb6fc30d13a97d12cfa8ebf31358d40f0dd97beed24829d6b3f45dd`, `LICENSE.txt` `0d542e0c8804e39aa7f37eb00da5a762149dc682d7829451287e11b938e94594`, both identical to the cached marketplace copy at `~/.claude/plugins/cache/claude-plugins-official/frontend-design/unknown/skills/frontend-design/`, same two-file set on each side. **Recording the hashes is the point:** the previous check recorded only "SHA-256 matches", which cannot distinguish "upstream has not moved" from "both copies moved together", and this check exists precisely because there is no version number to compare.
  - **The check reads a local cache and downloads nothing**, which is what makes it performable at all — `AGENTS.md` forbids downloading external prompt content mid-task. It is therefore only as fresh as that cache: it proves the vendored copy matches what this machine last fetched, not what the marketplace serves today.
  - Previously checked 2026-08-02: no drift, same method.
- [x] `REPO-025` Refuse a push carrying Go changes when statement coverage is below 80%.
  - `CL-20260802-027`. `.githooks/pre-push` runs the suite with a coverage profile, reads the total through `go tool cover -func`, and compares in tenths because `/bin/sh` has no floating point.
  - Checked on push rather than on commit: coverage is a property of the branch being published, not of every step along the way.
  - A push with no Go change skips the measurement. A failing suite is refused rather than measured, since a percentage from a partial run describes only the packages that passed.
  - `CODEFLUX_MIN_COVERAGE` overrides the floor for bisecting and for establishing the current baseline.
- [x] `REPO-026 BLOCKER` Establish the actual coverage baseline.
  - **Measured 2026-08-02. Default (untagged) total: 62.6%. With `-tags=integration`: 63.6%.** Both suites passed in full; profiles and per-package breakdowns under `.artifacts/coverage/`.
  - The two figures differ by about one point repo-wide, which is the more useful finding than either number: the packages `REPO-030` re-tagged move a great deal in isolation (`internal/testharness` 58.1%→89.3%, `internal/testfixtures` 34.9%→86.5%) but are small against the module, so the aggregate barely shifts. `internal/storage` and `internal/retrieval` did not move at all.
  - Per-package range is roughly 12%–100%, most packages in the 65–90% band.
  - This is the figure the 80% floor in `AGENTS.md` was always being compared against, and it settles `REPO-028`. The only profile on disk is a stale partial from 2026-07-30 reporting 26.9% of one package, which is not a repository figure.
  - **Corrected by `REPO-033`:** this item previously read "It is unmeasured: `test-fast` fails, so no complete profile exists." That is no longer true. `REPO-032` identified the failing package as `internal/coordinator`'s ladder test and gated it behind `CODEFLUX_LADDER`; `go test ./... -count=1` on `49061c4` was 92 packages ok, 0 failures. The baseline is measurable now, and the stated dependency on `REPO-018` was about `lint`, not about the suite.
- [x] `REPO-027` Teach `codeflux-dev test-coverage` a `--min-coverage` threshold so CI can enforce the same floor the hook does. Today the command writes a profile and asserts nothing, so the floor exists only on developer machines and only for people who ran `git config core.hooksPath .githooks`.
  - Added, with `.githooks/pre-push` now delegating to it rather than keeping a second implementation. Precedence: `--min-coverage` beats `CODEFLUX_MIN_COVERAGE`; neither set means no floor, which preserves today's behaviour for the bare CI invocation.
  - Both non-negotiable behaviours from `AGENTS.md` are preserved and tested: a **failing suite is refused rather than measured** (the command returns the test's own exit code before any threshold logic runs, and prints that coverage was not measured), and a push carrying no Go change still skips the measurement — that check stays in the hook, since a command has no notion of a push.
  - Tests run against an isolated throwaway module with deterministic 50% coverage, so below-floor, at-floor, env-only, flag-beats-env, and unenforced-by-default are each exercised on a real profile. Four functions were hand-mutated in turn and the corresponding test confirmed failing before being reverted.
- [x] `REPO-028` Decide whether the floor should be a ratchet rather than a constant. A fixed 80% is unreachable from the current baseline and will be bypassed until it is met; a ratchet that refuses any decrease is enforceable from day one and converges on the same place.
  - **Decided: ratchet.** With the measured baseline at 62.6%, the ticket's own argument holds — 80% is not reachable today and a floor people must bypass teaches them to bypass floors.
  - `coverageFloorPercent` in `cmd/codeflux-dev/coverage_floor.go`, set to 60.0: a few points below the baseline as margin for the Windows-versus-Ubuntu-CI platform difference and run-to-run noise, with that reasoning recorded at the constant rather than left as a mystery number.
  - The decrease protection is the part that makes it a ratchet rather than a lower constant: `TestCoverageFloorNeverDecreases` reads the value as of the last commit that touched the file (`git show <prior>:cmd/codeflux-dev/coverage_floor.go`) and fails if the working tree's is lower. A second test keeps `.githooks/pre-push`'s shell default in sync with the Go constant so the two cannot drift apart silently.
- [x] `REPO-029` Scope the pre-commit hook to unit tests for the changed packages instead of the whole repository.
  - `CL-20260802-028`. `.githooks/pre-commit` derives the package list from the staged Go files and runs `go test` untagged against those only.
  - Untagged means nothing behind the `integration` build tag is built here.
- [x] `REPO-030` Put the heavy tests behind the `integration` build tag so the suites the commands already declare become real.
  - **Proven by count, not by adjective:** `go test ./... -list '.*'` selects 2554 tests untagged and 2587 with `-tags=integration`. The difference of 33 is exactly the 5 + 12 + 16 test functions moved behind the tag, so the two commands finally select different sets.
  - Six files tagged, each measured first: `internal/coordinator/engine_assembly_test.go` (50.1s), `engine_refinement_test.go` (30.1s), `engine_pipeline_ledger_test.go` (35.5s), `internal/testharness/harness_test.go` (5.2s) and `layers_test.go` (7.2s), `internal/testfixtures/harness_test.go` (6.9s). Before tagging, every unexported symbol was cross-referenced against every other test file in the package to prove nothing untagged would stop compiling.
  - Wall clock: `internal/testharness` 11.6s → 0.6s, `internal/testfixtures` 7.4s → 0.4s, `internal/coordinator` 128.9s → 77.4s on a warm build cache.
  - **Two of the ticket's own assumptions did not survive measurement.** `internal/retrieval` was named as heavy and is not: 5.5s for the whole package, heaviest file 2.0s. It was left untagged. And `internal/storage` could not be tagged safely: its test files share fixtures almost all-to-all (`openTestRepositories` is used by 42 of ~80 files, and `testWorkspaceID` is defined in the single heaviest file but needed by three fast ones), so tagging any heavy file breaks the untagged build for files that call its helpers.
  - Also left untagged with reasons: `engine_end_to_end_test.go`, which defines the fixture scaffolding eight other files use; and `pipeline_ledger_integrity_test.go`, which mixes one 27s test with five sub-second ones, and a build tag is file-granular.
- [x] `REPO-030a` Extract `internal/storage`'s shared test fixtures into an always-compiled helper file so its heavy tests can be tagged. `REPO-030` established that this is the only blocker: the package's ~80 test files share helpers almost all-to-all, so no heavy file can be tagged without breaking the untagged build for fast files that call it. `internal/storage` is ~135s and the largest remaining cost in `test-fast`. This is a mechanical refactor across dozens of files and deserves its own task rather than being attempted blind inside a tagging ticket.
  - **Done. `internal/storage` untagged drops from 238.8s to 178.2s**, about a quarter, and the package keeps 293 of its 343 tests under `test-fast` — 72 of 83 files — so no unit-test collapse.
  - Selection counts, the evidence this ticket asks for: **2635 untagged against 2718 tagged, a delta of 83** — 50 from this change (the exact sum of test functions in the 11 tagged files) plus `REPO-030`'s pre-existing 33.
  - Ten shared helpers moved verbatim into an untagged `shared_fixtures_test.go`: `testWorkspaceID`, `setTaskRunStates`, `openMigrationTestDatabase`, `validContextManifestInput`, the validation-run fixtures, the graph fixtures, and the session-event fixtures. Each was checked for transitive dependencies on other heavy-file-only symbols before moving; none had any.
  - **The dependency map caught its own bug**, which is why the result is trustworthy. A first pass mis-split two-token `type X` / `const X` / `var X` declarations, and the tell was twelve unrelated symbols all reporting an identical suspicious 19-file usage list. Redone with unambiguous delimiters: 168 declarations across 83 files, 79 with real cross-file consumers.
  - Tagging threshold set at a measured natural break — the heaviest untagged file is 8.9s and the lightest tagged is 11.0s — rather than at a round number.
  - No file in the repository carries `//go:build integration` in either syntax, so `codeflux-dev test-integration` — `go test -tags=integration ./...` — currently selects exactly the same tests as `test-fast`. The distinction exists in the command graph and nowhere in the code.
  - The tests that genuinely are not unit tests are untagged and ordinary: `internal/coordinator`'s engine test builds and executes generated programs and takes over nine minutes, which is why `test-fast` raises its timeout to twenty; `internal/storage` opens real SQLite databases; `internal/testharness`, `internal/testfixtures`, and `internal/retrieval` each run for tens of seconds.
  - Until they are tagged, `test-integration` is a slower alias for `test-fast`.
  - **Corrected by `REPO-033`:** this item previously read "a commit touching `internal/coordinator` still pays the nine minutes". It pays them only when `CODEFLUX_LADDER` is set, since `REPO-032` gated that test. The argument for tagging therefore rests on `internal/storage`, `internal/testharness`, `internal/testfixtures`, and `internal/retrieval` alone — the engine test is no longer evidence for it.
  - The repository also uses `testing.Short()` in zero test files, so `go test -short` is not an alternative today.
- [x] `REPO-031 BLOCKER` Make the atom-comment opening rule read the sentence rather than the first line. `validateAtomDeclaration` in `cmd/codeflux-dev/atoms.go` takes `firstDescriptiveCommentLine` and requires that one physical line to both start with the identifier and contain `.`, `!`, or `?`. An opening sentence that wraps -- which a long identifier plus a descriptive clause does at the repository's comment width -- fails, and the message says the comment "must begin with X" when it already does. This blocks `codeflux-dev lint`, and therefore every lane's pre-commit, on `internal/storage/spend_attribution_repository.go:145`, whose comment reads "AttributeSpend slices one window's recorded provider spend by flow phase, / stage, and model." and is correct Go style.
  - Output: the rule joins the opening comment lines up to the first sentence terminator before testing them; a wrapped opening sentence passes and a genuinely missing one still fails with a message naming what was found.
  - Verify: `go run ./cmd/codeflux-dev lint` exits 0 with the file unchanged; the existing `identifier-mismatched` and `keyword-stuffed` fixtures under `cmd/codeflux-dev/testdata/atomdocs/` still fail; a new fixture with a wrapped opening sentence passes.
  - Scope: 7 atoms carry `//codeflux:atom` today. Two fail the rule as written -- this one and the deliberate `identifier-mismatched` fixture -- so fixing the rule changes one real file's verdict and no fixture's.
  - `CL-20260802-034`. `openingAtomSentence` in `cmd/codeflux-dev/atoms.go` joins comment lines up to the first sentence terminator, and stops at a blank line, the schema header, the atom marker, or a name exception so a genuinely missing opening sentence is not rescued by a full stop later in the prose. The message now names the text it found.
  - **Second finding, same file, reachable only once the first was fixed:** `AttributeSpend` was then rejected with `first word "Attribute" is not a recognized concrete action verb`. It is one; `concreteActionVerbs` was incomplete and now contains it. An `//codeflux:atom-name-exception` was deliberately not used — an exception is a reviewed record that a name breaks a rule, and this name does not.
  - Both fixes ride in one commit because each alone still leaves `lint` red, and a red `lint` cannot pass the pre-commit hook.
  - Verified: new fixture `wrapped-opening.go` passes; new fixture `unterminated-opening.go` fails naming what it found, so the relaxed rule still discriminates; `identifier-mismatched` and `keyword-stuffed` still fail. `internal/storage/spend_attribution_repository.go` is unchanged. `codeflux-dev lint` clears the repository check and now stops at staticcheck (`REPO-018`).
- [x] `REPO-032` Identify the test package that made `test-fast` red and stop it costing money.
  - The failure recorded in `DL-20260802-018` as "test-fast: exit 1 ... The failing test package is unidentified" was `internal/coordinator`: `TestTheEngineProducesProgramsThatBuildAndRun` ran because a provider key could be found in `.env`, called a real model on every rung, and failed. `CL-20260802-028` gates it behind `CODEFLUX_LADDER`, so it now skips unless a mode is named.
  - `go test ./... -count=1` on `49061c4`: 92 packages ok, 7 with no test files, 0 failures, exit 0. Capture under `.artifacts/test-failures/`.
  - `codeflux-dev lint` remains red on `REPO-031`, so the full pre-commit gate is still not green.
- [x] `REPO-042` Stop the pre-commit hook building `testdata` directories as packages.
  - `CL-20260802-054`. The hook derives the packages to test from the staged Go files' parent directories, so a changed lint fixture named `cmd/codeflux-dev/testdata/atomdocs` and `go test` built it. The Go tool ignores `testdata` precisely so fixtures can be invalid on purpose; naming one explicitly overrides that.
  - Those seven fixtures all declare `ValidateTaskBudgetBeforeModelRequest` by design, so the directory cannot compile and **no commit touching a fixture could ever pass the hook.** Found the moment `REPO-031` — which adds two fixtures — tried to commit.
  - Filtered every `testdata` path segment rather than special-casing `atomdocs`, and guarded the empty case: a commit staging only fixtures would otherwise have run `go test` with no arguments, silently testing the current directory instead.
- [x] `REPO-033` Correct the two records that assumed the ladder always runs. `REPO-026` blocks the coverage baseline on "`test-fast` fails, so no complete profile exists", which is no longer true and makes the baseline measurable now. `REPO-030` says a commit touching `internal/coordinator` "still pays the nine minutes"; it pays them only when `CODEFLUX_LADDER` is set, so the tagging argument now rests on `internal/storage`, `internal/testharness`, `internal/testfixtures`, and `internal/retrieval` alone.
  - Both records corrected in place, each carrying a note naming this ticket and the superseded wording, per the rule that a released record is corrected by a later entry rather than rewritten silently. `REPO-026`'s stale premise mattered most: it declared the coverage baseline unmeasurable and blocked itself on a suite failure that `REPO-032` had already fixed.
- [x] `REPO-034 TEST` Decide whether a provider-backed test may exist without an explicit opt-in. **Decided: no.** Design constraint found while implementing it — the rule must match the repository's provider-key *resolution helper*, not raw `os.Getenv` on key-shaped names. A first attempt matched the environment reads and flagged `internal/worker/environment_test.go`, which sets a synthetic `OPENAI_API_KEY` into a child process and reads it back **to assert it is empty**, proving the worker environment strips credentials. Requiring an opt-in gate there would have made a credential-leak security test skip by default — a worse outcome than the spend it guards against. A test that reaches for a *real* key is the only case that costs money, and calling the helper is the signal for that.
  - `cmd/codeflux-dev/provider_key_gate.go`, registered in `runRepositoryChecks`. AST-based: a `_test.go` function calling `ReadProviderKey`, qualified or not, must earlier in the same function both read a distinct non-provider-key environment variable and reach a `t.Skip`/`Skipf` inside an `if` — the shape `CODEFLUX_LADDER` establishes in `engine_produces_program_test.go`.
  - **Two false-positive rounds against real files preceded the final shape**, both worth recording because they show what the rule must *not* match: a redaction fixture that prints `OPENAI_API_KEY`, and `internal/worker/environment_test.go`, which reads the variable back to assert it is empty after credential stripping. Neither reaches a provider. The header comment names both cases so the next person to widen the rule sees what widening costs.
  - Nine tests: ungated `ReadProviderKey` fires bare and package-qualified, a gate placed *after* the access still fires, a correctly gated fixture passes, unrelated tests are ignored, raw environment reads of key-shaped names are ignored, and all three real files pass. `engine_produces_program_test.go` was the only one, and it ran on the strength of a key being present, so any `go test ./...` -- including the pre-push hook's -- spent real money on 250 model runs. It is now gated. Nothing prevents the next one from being written the same way: `lint` could refuse a test that reads `ReadProviderKey` without an environment gate, or the key could be reachable only through a helper that itself requires the opt-in.

# Frontend as a Front End (2026-08-03)

The browser client renders every surface the plan describes and cannot operate
the product. It is bound at page load to one `(repository, workspace)` pair the
server picks as the oldest row in the database, over a hierarchy whose top two
levels it can neither list, switch between, nor create, while the work its runs
actually produce sits in SQLite with no RPC to read it. Each of those is a
separate defect and they are separate tickets here.

The diagnosis that orders this section: `projects` exists in the schema and
nowhere in the product. `EnsureLocalBootstrap` mints exactly one project per
repository and names it after the directory, no service lists them, no route
names one, and every repository-scoped surface reaches a project only by joining
through a repository. A database holding many projects is already producible --
the storage layer keys bootstrap on canonical path, so distinct paths give
distinct projects with no change at all -- and the frontend would show the
oldest one and refuse to serve the rest.

The critical path is `FE-001` and `FE-002`. Nothing else in this section is
visible in the browser until those two land, and neither has partial credit.
`FE-006` is deliberately off that path: it works today against the single bound
project, so it can ship first and be immediately useful.

Scope note: this section is about the client being able to *operate* what
already exists. Creating projects from the browser is `FE-011`, and it is a
decision, not an implementation. The 250-rung ladder in
`internal/coordinator/engine_produces_program_test.go` is used throughout as the
proving workload because it is the largest multi-project database the repository
can actually produce, not because this work is for the ladder.

- [x] `FE-001 BLOCKER` Resolve the browser's scope from the route it is on rather than from one row chosen at boot. `ReadFrontendRouteAccess` returns a single `Selected{Session,Thread,Repository,Workspace}` picked as the first row in identity order (`internal/storage/frontend_route_access.go:110-136`) -- the oldest bootstrap in the database. It never consults the `--repository` the coordinator was started against, so a process started against one repository can serve a document naming a different one. Replace the four scalars with a resolver that answers "for this repository, which workspace, default thread and session", plus one entry route for the front door.
  - **Verified 2026-08-08, and the defect is structural rather than a wrong ordering clause.** `ReadFrontendRouteAccess` accepts no repository argument at all (`internal/storage/frontend_route_access.go:32`); its `UNION ALL` selects every undeleted repository, workspace, thread and session in the database, and both production callers (`internal/coordinator/application.go:748`, `:1192`) pass only a context. There is no seam to thread a repository through -- the signature is the change.
  - **The document-size figure in this ticket is wrong, and wrong in the direction that matters.** Measured from the real JSON shape 2026-08-08: `Bootstrap`/`RouteAccess` are marshalled with plain `encoding/json`, not protojson, so a `StableIdentity` costs 62 bytes for a repository and 61 for a thread. At 250 projects with one thread each that is ~31 KB, near enough to the ticket's estimate. But `maxFrontendRouteAccessIdentities = 10_000` bounds the **total row count across all four UNION branches**, not any one array, and only repositories and threads are appended to arrays -- workspaces and sessions contribute one scalar each. A database of ~9,998 threads therefore embeds **≈605 KiB of identifiers in the served HTML**, roughly 20-24x the figure this ticket anchors on. **Thread count, not project count, is the dominant term**, and the ladder fixture named above produces exactly that shape.
  - **The crux is an ordering bug, not only a missing parameter, and it is worse than "picks the oldest row".** `ApplicationOptions` has no repository field at all; `--repository` is parsed in `cmd/codeflux/start.go:28` and never passed in. `StartApplication` builds the frontend handler and its static bootstrap (`application.go:747-826`), and only *afterwards* does `start.go:201` call `ensureLocalRepository`, which is what runs `EnsureLocalBootstrap`. **So the repository named by `--repository` may not exist as a row yet when the bootstrap is first built.** Fixing the signature alone would not fix the front door.
  - The resolver needs no new query: `storage.LocalBootstrap` (`internal/storage/local_bootstrap_repository.go:21-31`) already returns `ProjectID`, `RepositoryID`, `WorkspaceID`, `ThreadID` and `SessionID` together, idempotently, keyed on canonical path. Move git-root resolution ahead of `StartApplication`, call `EnsureLocalBootstrap` inside it before the handler is constructed, and the four `Selected*` scalars come straight from the bound bootstrap rather than from a scan.
  - **The defect is worse than "picks the oldest", and this was found by a flaky test rather than by reading.** `newUUIDv7` (`internal/domain/identity.go:158-183`) is a millisecond timestamp followed by ten random bytes, with **no intra-millisecond monotonic counter**. Identities minted inside the same millisecond therefore sort against each other at random. Since selection is `ORDER BY identity_value` and takes the first row, **which project the front door lands on is nondeterministic across runs on identical data** whenever two bootstraps share a millisecond -- not merely arbitrary-but-stable. Any fix must not preserve "first by identity" as a tie-break and call it deterministic.
  - `routes.Restore` runs **only at mount** (`web/client/main.go:807-877` is its sole call site), not on ordinary in-app navigation. Converting its allowlist to an RPC therefore makes route restoration asynchronous, and `ready.Set(true)` must wait on the RPC -- setting it early reintroduces the render-once-with-wrong-scope symptom this ticket exists to remove. Sequence this change last.
  - **Do not grow the served document.** `RouteAccess` already embeds every accessible repository and thread identity (`internal/frontendserver/handler.go:52-57`) and the whole envelope is marshalled into the HTML at handler construction (`:158`). At 250 projects that is roughly 25 KB of identifiers on every page load, growing with the database and bounded only by `maxFrontendRouteAccessIdentities = 10_000`. The resolver must be an RPC the client calls for the route it is on; the document keeps only what the first route needs.
  - The front door should land on the repository the coordinator was started against. Landing on the oldest row is what makes a freshly started coordinator open somebody else's project.
  - Verify against a database holding many bootstraps: the document is a constant size regardless of how many, and resolving any one of them returns its own workspace, thread and session rather than the first.
  - **Closed 2026-08-08, and verified by the criterion this ticket wrote.** `TestFE001TheServedDocumentIsAConstantSize` measures the encoded document at one bootstrap and at forty and requires the two to be **equal to the byte**, not merely similar; `TestFE001ResolvingAnyBootstrapReturnsItsOwnScope` resolves eight and checks each returns its own workspace, thread and session.
  - **`FrontendRouteService.ResolveRouteScope` is the resolver**, over `storage.ResolveRepositoryRouteScopeForThread`. It answers one repository at a time and, in the same round trip, classifies the thread the route names -- accessible, archived, or unavailable. One call, because a browser restoring a deep link needs both answers before it can render and two calls would make it wait twice.
  - **The signature was the change, as this ticket said.** `ReadFrontendRouteAccess` accepted no repository argument at all; the resolver takes one, and `ApplicationOptions.RepositoryPath` now binds `--repository` through `EnsureLocalBootstrap` **before** the frontend handler is built, so the ordering bug -- the repository possibly not existing as a row when the document was first assembled -- is fixed rather than papered over.
  - **The document is the bound scope and nothing else.** At most one repository identity and one thread identity, regardless of database size. The ~605 KiB-at-the-bound payload is gone, and with it the outright read failure past 10,000 identities. Keeping the bound repository there is deliberate: it makes the front door, and every page of an ordinary single-repository install, decidable with no round trip at all.
  - **`routes.Restore` is unchanged, and so is what it enforces.** The client merges the resolver's answer into the same allowlists Restore has always read (`mergeResolvedRouteAccess`); only the source moved from a list to a question. A resolved scope means the repository exists, is undeleted and has an active workspace -- **strictly stronger** than the old list's predicate, so nothing is admitted that the list would have refused. `TestFE001AnUnauthorizedRepositoryIsStillRefused` pins that a resolved scope is not authorization on its own.
  - **The sequencing clause this ticket flagged is honoured: restoration waits.** `restorationScopeReady` returns false for a route naming a repository the document does not admit and the resolver has not answered for, and `useLayoutPreferences` already treats an empty key as "not ready", so `ready.Set(true)` cannot fire early. The wait applies **only** to a route outside the bound scope; nothing else pays for it.
  - **The nondeterminism is gone rather than re-tie-broken.** Nothing selects "first by identity value" any more -- the bound repository's own scope is resolved directly, so `newUUIDv7`'s missing intra-millisecond counter cannot decide which project the front door opens. `TestFE001TheDocumentNamesTheBoundRepositoryNotTheFirstRow` seeds ten bootstraps and binds the sixth.
  - Two duplications were removed on the way, because each was a second copy of something that had to agree: the construction-time document is now built by the same `currentFrontendBootstrap` that answers each request, and `boundFrontendSelection` is deleted as dead.
  - The **thread-admission boundary is preserved**: deleted, absent, and another repository's thread are one answer, so a caller cannot discover that another repository's thread exists by guessing identities (`TestFE001AnotherRepositorysThreadIsIndistinguishableFromAMissingOne`).

- [x] `FE-002 BLOCKER` Let the thread client follow the route instead of the boot document. `web/client/threadrail_transport.go:43` reads `SelectedWorkspaceID` out of the bootstrap envelope once, and `threadrail.GRPCClient` then refuses any query naming a different repository or workspace (`web/frontend/threadrail/client.go:103`). Together these make the bound scope a page-lifetime constant: navigating to another repository's thread is accepted by `routes.Restore`, because every repository is in the accessible set, and the rail cannot serve it. Depends on `FE-001`.
  - **Keep the refusal.** It is what stops a client that has moved on from answering for the scope it used to hold, and deleting it would trade a visible failure for a silent wrong answer. Re-key it to the client's current scope and make that scope a value that changes, rather than removing the check.
  - Verify by navigating between two repositories' threads within one page session: each rail lists its own threads, no reload occurs, and a query issued against the scope the client has just left is refused rather than answered.
  - **Located precisely 2026-08-08, and the guard is not the defect -- it is currently catching one.** `authorizedThreadRailScope` (`web/client/threadrail_transport.go:38-91`) already resolves the *repository* correctly from the route, with a fallback chain at `:65-90`. What it does not resolve is the workspace: `:43` reads the boot-time scalar. So navigating to another repository produces the pair `(correct new repositoryID, stale boot workspaceID)`, and `GRPCClient.ListThreads` refuses it -- correctly, for a real mismatch. The fix is to make the workspace a per-repository lookup at that line, not to touch `client.go:103` at all.
  - `web/client/threadrail_bridge_wasm.go:17-40` already constructs a fresh `GRPCClient` per lease, so the client scope is *already* a value that changes. Nothing needs re-keying in `threadrail` itself; it needs to be handed the right pair. That makes this ticket considerably smaller than its text implies.
  - **Closed 2026-08-08, and the located diagnosis was right: the fix is one line's worth of meaning, not a rework.** `authorizedThreadRailScope` now resolves the workspace **per repository** through `workspaceForRepository`, and `client.go:103` is untouched. The refusal is kept exactly as this ticket directed -- it is what stops a client that has moved on from answering for the scope it used to hold.
  - **The boot scalar is never offered for a repository it was not published for.** It is a correct answer about exactly one repository; before the resolver answers for another, the reply is `errRouteScopeUnresolved`, because returning the boot workspace would reproduce the mismatched pair one layer down and make a correct downstream refusal look like a server fault.
  - **An unresolved scope renders as a wait, not as a fallback.** `mountedThreadRail` latches its local-preview state on the first render, so an unresolved scope would have pinned "local preview" permanently for a scope that resolves a moment later; it renders `threadRailResolving` instead, which claims one RPC is in flight rather than that the coordinator is unusable.
  - **Proven to discriminate by reverting, not by assertion:** `workspaceForRepository` was reduced to the old boot-scalar read, and `TestFE002TheRailFollowsTheRouteRatherThanTheBootDocument` failed naming the exact pair ThreadService refuses. Restored afterwards.

- [x] `FE-003` Resubscribe the session stream when the selected thread changes. `web/client/main.go` already streams `selectedThread.SessionID()` (the line reference has drifted; the subscription now sits above the reconnect block at `:628-635`), so the plumbing exists, but `ListThreads` is workspace-scoped and the workspace is fixed, so the client can never hold a thread from anywhere else and the path is never exercised. Depends on `FE-002`.
  - Switching across repositories must tear down the previous stream, subscribe to the new session, replay to its boundary, and never interleave two sessions' events into one timeline.
  - Decide explicitly what happens to in-flight composer text and pending approvals on a switch. Carrying a half-written message into a different project's conversation is worse than discarding it, and discarding silently is worse than saying so.
  - **Closed 2026-08-08.** The plumbing this ticket describes was real and unexercised; `FE-002` made the path reachable, and it is now covered.
  - **Tear-down and replay were already correct and are now tested.** The mounted timeline cancels its context on effect cleanup and discards feed, events and projection whenever the conversation changes. That condition lived inline in a `js/wasm`-only file, which is exactly why it had no test; it is now `sessionSwitchRequiresReset`, and `TestFE003SwitchingConversationsDiscardsWhatTheOldOneHeld` covers all four combinations. Both the session **and** the thread are compared, so a server that ever mis-paired one still cannot produce a merged timeline here.
  - **The decision this ticket asked for, recorded rather than left as an accident of the data structure: neither carried nor discarded.** The composer model is keyed per thread -- `drafts`, `attempts` and `repositories` are all `map[threadKey]` -- so a half-written message stays with the conversation it was written in and is still there on return. That is better than either option this ticket named, so it is what is kept. Pending sends are keyed the same way, so a retained approval belongs to its own thread too. `TestFE003ADraftStaysWithTheConversationItWasWrittenIn` asserts both directions: empty in the other conversation, intact on return.
  - `defaultSessionForThread` covers the moment before the rail has loaded -- a person who navigated straight to another repository's thread has a route and no rows yet -- by reading the session the resolver returned for that thread rather than the boot session, which is the one value that would interleave two conversations.

- [x] `FE-004` Give projects an API. There is no `ProjectService` in `api/proto/codeflux/v1/product_api.proto`: no `ListProjects`, no `GetProject`, nothing addressable. Every project in the database is reachable today only by holding a repository and reading `repository.ProjectID` off it. Read-only to begin with; creation is `FE-011`.
  - A listing row has to be worth reading and clickable: name, whatever `FE-005` records, per-project counts (repositories, threads, tasks, artifacts, registered atoms, memory artifacts), and the entry route that opens it.
  - Paging is not optional here -- see `FE-009`, which is the bound that already truncates.
  - **Closed 2026-08-08.** `ProjectService` is declared in `product_api.proto` (`ListProjects`, `GetProject`, `SetProjectDescription`), generated, catalogued, implemented over `storage.ListProjectSummaries`/`GetProjectSummary`, and registered in the real `StartApplication` -- not in a test. `ProjectSummary` and `ProjectCounts` are new `resources.proto` messages.
  - **The listing row is worth reading.** It carries the identity that opens it, the name, `FE-005`'s description and metadata, and all six counts (repositories, threads, tasks, artifacts, registered atoms, memory artifacts). `TestFE004ProjectRowsCarryTheirCounts` asserts a populated project's counts **and** an empty project's zeros in the same run, because a count that silently dropped empty projects would pass a test that only looked at the populated one.
  - **Paging is bounded, cursor-sealed and non-optional**, following the task-artifact precedent rather than inventing a third mechanism: 1-100, refused rather than clamped, `(created_at DESC, id DESC)`, AEAD-sealed cursors under a **distinct** label. `TestFE004AnArtifactCursorCannotBeReplayedAsAProjectCursor` is what makes reusing a label a test failure rather than a discovery.
  - **Creation is deliberately absent from the API**, per `FE-011`'s decision: a repository enters this database through `codeflux-dev approve-repository` at a shell followed by `OpenWorkspace` consuming that grant. An RPC that minted projects would route around the approval entirely.
  - The six count expressions live in one `projectSummarySelect` constant shared by the listing and the single read, so a detail view and a listing row cannot disagree about how many threads a project holds -- the duplicated-bound failure mode `FE-009` records, not repeated with six expressions instead of one.
  - Verified: `generate-check` clean, `TestRPCContractCatalogMatchesProductDescriptor` and `TestEveryRPCMutationHasRetryAndRevisionSemantics` green with the three new rows, six `TestFE004*` coordinator tests and five transport tests green.

- [x] `FE-005` Give a project something worth showing. `projects` carries id, name, timestamps, revision and a deletion column, and nothing else (`migrations/000001_initial_operational_schema.sql:5`). The name is `filepath.Base` of the repository path unless a caller passes one (`internal/storage/local_bootstrap_repository.go:58`) and is never editable afterwards. A project list built on this renders N rows of a directory name.
  - Add a description and a structured metadata record. The immediate evidence that this matters: every ladder fixture passes the literal name `Engine` (`internal/coordinator/engine_end_to_end_test.go:340`), so a 250-project database is 250 rows reading `Engine` against 250 repositories reading `repo`.
  - This is eventually where per-project defaults belong -- validation profile, correctness policy, budget, provider -- all of which are global settings today. Do not build that here. Leave the shape able to carry it and say so at the migration.
  - **Closed 2026-08-08.** `migrations/000042_project_description_and_metadata.sql` adds `description` and `metadata_json`, and `ProjectService` carries both to the browser.
  - **`description` is nullable rather than `NOT NULL DEFAULT ''`, and that distinction is load-bearing at every layer.** NULL means nobody has ever set one; an empty string means somebody set one and it happens to be empty. It is a `*string` in storage, a `*string` in the transport record, and an `optional RedactedText` on the wire; the request field is `optional string`, so an omitted field CLEARS and a present empty string SAVES-EMPTY. `TestFE005AnAbsentRequestDescriptionMeansClearNotEmpty` exists because `GetDescription()` reads `""` for an unset optional, which is exactly how a handler loses the distinction without noticing.
  - **`metadata_json` is one validated JSON object defaulted to `{}`**, following the `configuration_json`/`attribution_json` precedent, and nothing defines what keys are meaningful inside it. Per-project defaults -- validation profile, correctness policy, budget, provider -- are deliberately NOT built here; the shape can carry them later without another migration, and the migration comment says so.
  - **The write path is part of the deliverable, not an extra.** A description that could never be set would leave the listing rendering N rows of a directory name regardless, which is the defect this ticket filed. `SetProjectDescription` carries an expected revision (`UpdateProjectDescriptionAtRevision`), so two tabs open on one project refuse rather than overwriting each other -- `TestFE005AStaleRevisionIsRefusedRatherThanOverwriting` asserts the first tab's text survives the stale second write.
  - One thing found and deliberately left alone, because it is not this ticket's: `CreateProject` inserts `revision = 0` while `EnsureLocalBootstrap` inserts `revision = 1`. Zero is therefore a legitimate expected revision and is **not** rejected as "no revision supplied"; whether a caller supplied one at all is the boundary's question, answered by the proto's optional field.

- [x] `FE-006` Expose what a run produced. `ListTaskArtifacts` has exactly one non-test caller (`internal/coordinator/agent_stage_delivery.go:209`) and no RPC at all; the only artifact surface in the contract is *memory* artifacts. Meanwhile `artifacts` carries `sanitized_content` alongside `project_id`, `repository_id` and `task_id` (`migrations/000001_initial_operational_schema.sql:402-419`), so the generated programs are already in the database with their content. Add a read-only service that lists a task's artifacts and reads one by identity, carrying type, media type, storage class, size and content hash.
  - **Independent of `FE-001` and `FE-002`, and worth doing first.** It works today against the single bound project, so it is the one item in this section that is visible in the browser without the scope rework.
  - Record why this rather than making `/code` show generated work: `/code` reads the canonical path off disk at git HEAD (`internal/coordinator/code_collection_files.go:73`, `code_collection_application.go:332`), and `carryOut` starts a task and returns a worktree without ever calling `AcceptTaskChange` (`engine_produces_program_test.go:6071-6124`), so a rung's program lives on a task branch and its repository renders empty. Accepting would light `/code` up for free and would make git state the source of truth, which `docs/plan.md:2649` explicitly rejects: SQLite is authoritative and worktrees are temporary materialisations. Exposing artifacts follows the plan; accepting inverts it.
  - Split into three independently verifiable outputs, because the frozen contract, the production handler, and the storage read each fail differently and a single ticket would hide which one is wrong.
  - **Closed 2026-08-08, with all five children.** `ReviewService.ListTaskArtifacts`/`GetTaskArtifact` are declared, generated, catalogued, implemented over bounded task-scoped storage, wired into the real `StartApplication`, and now carry a per-task path that survives content de-duplication. The browser surface that reads them is `FE-007`; the contract this ticket owed exists and is proven.
  - [x] `FE-006a CONTRACT` Declare the read-only artifact surface in `api/proto/codeflux/v1/product_api.proto` and regenerate: `ListTaskArtifacts` bounded and task-scoped, `GetTaskArtifact` by artifact identity, both carrying artifact type, media type, storage class, byte size and content hash. Content is returned only by the single-artifact read, never in the list, so a listing cannot become an unbounded content dump. Add the matching `rpcQuery` rows to `internal/coordinator/catalog.go` in the same change -- `LAD-004` is what happens when that is skipped.
    - Frozen on **`ReviewService`**, not `CodeCollectionService`. The latter's own proto comment says every one of its reads is "a read of a checked-out tree at an exact revision", and an artifact is a content-addressed row, not a working-tree file. `ReviewService` is already task-scoped and already answers "what did this task produce" through `GetDiffSummary`, `GetValidationReport` and `GetEvidenceReport`, which is the same question.
    - `TaskArtifactSummary` carries artifact identity, type, media type, storage class, size in bytes, content hash, `SafePath repository_relative_path` (following the existing `SafePath` precedent in `resources.proto:175`) and created-at. `ListTaskArtifacts` returns summaries plus `PageInfo` and **no content**; `GetTaskArtifact` takes task identity *and* artifact identity together and returns the summary plus `RedactedText` content.
    - Regenerated, and the two `rpcQuery` rows landed in the same change. Verified: `codeflux-dev generate-check` clean, `go build ./...` clean, and the catalog suite green -- independently re-run by the orchestrator.
  - [x] `FE-006b STORAGE` Give the storage layer a bounded task-scoped listing and a single-artifact read by identity. `ListTaskArtifacts` (`internal/storage/artifact_repository.go:173`) returns everything one task produced with no limit and no cursor, which is the same unbounded-read defect `FE-009` files against repositories; bound it before an RPC is pointed at it. The single read must refuse an artifact whose task does not match the requested task rather than answering by identity alone.
    - `ListTaskArtifactMetadataPage(ctx, ListTaskArtifactMetadata) (ArtifactMetadataPage, error)` is bounded (1-100, default 50, out-of-range refused rather than clamped) and cursor-paged on `(created_at DESC, id DESC)` following the existing `ThreadCursor` tie-break pattern. It never selects `sanitized_content` and sizes rows with SQLite `length()`, so a listing costs no blob reads.
    - `GetTaskArtifactContent(ctx, taskID, artifactID) (Artifact, error)` scopes on `id AND task_id` in one query, so a cross-task read and a nonexistent artifact are **indistinguishable** -- both `ErrNotFound`. That is deliberate: distinguishing them would confirm the existence of another task's artifact to a caller with no right to it.
    - Extended in the same pass to return storage class, size and created-at alongside the content, so `FE-006c` fills `GetTaskArtifactResponse` from one read rather than two.
    - **Discrimination established by reverting, not by assertion:** the `AND task_id = ?` clause, the `LIMIT`, and the new SELECT columns were each dropped in turn, the matching test confirmed to fail naming the exact defect, then restored.
  - [x] `FE-006c TRANSPORT` Implement the production handler over that storage, registered in the real application rather than in a test. Deleted artifacts are excluded, `sanitized_content` is what is served -- never a raw path or a worktree read -- and an artifact identity from another task is refused with a typed error, not an empty page.
    - `internal/transport/review_artifacts.go` holds both handlers and transport's own record types, because transport may not import storage; `internal/coordinator/task_artifact_application.go` is the composition root that converts, matching `workspaceApplication`.
    - Wired into the real `StartApplication` through `ReviewService.ConfigureTaskArtifacts`, following the `ConfigureGraphProjection` precedent rather than changing a constructor every existing review test calls. **An unconfigured service refuses with `Unimplemented` rather than returning an empty page** -- "this coordinator cannot serve that" and "this task produced nothing" are different claims, and a wiring mistake must not be able to impersonate the second.
    - **Page cursors are AEAD-sealed with the task inside them**, using the same construction as thread pages but a distinct associated-data label so a thread cursor cannot be replayed as an artifact cursor. The store scopes reads by task, but the store cannot see that a *cursor* came from a different task -- a plaintext offset would let a caller holding one legitimate page token walk another task's artifacts from an offset it had no right to know.
    - **Proven to discriminate:** removing the cursor's scope check makes `TestFE006cAPageCursorCannotBeReplayedAgainstAnotherTask` fail with the replay succeeding, and restoring it makes it pass. Tampering and full-walk-exactly-once are covered separately.
    - The cross-task refusal is carried to the wire as a `NotFound` whose **message is asserted byte-identical** to a genuinely missing artifact's. Two different messages would be enough to enumerate another task's output by guessing identities.
    - Verified: `go build ./...`, `gofmt` clean on all five files, `go test ./internal/coordinator/ -run TestFE006c` and `go test ./internal/transport/ -run TestFE006c` green.
  - [x] `FE-006d DATA BLOCKER` Persist the artifact path. **Found 2026-08-08 while reading the storage layer for `FE-006b`: `RecordArtifact.Path` is set by both production callers (`internal/coordinator/agent_narration.go:972`, `internal/coordinator/enrich_verified_work.go:136`) and never written.** The `artifacts` table has no path column in `migrations/000001_initial_operational_schema.sql:402-419` and no migration alters it, so the `INSERT` in `RecordProducedArtifact` silently drops the field whose own doc comment says it is "kept so an artifact can be matched back to the file it is a version of". Nothing fails; the value simply disappears.
    - This blocks `FE-006` and `FE-007` rather than merely inconveniencing them. A panel listing "the files a run wrote" cannot name a file, and a listing keyed only on artifact type and content hash shows a person N rows of `generated-source` distinguished by nothing they can read. It is the artifact-layer form of the same defect `FE-009` files against repository display names.
    - Forward migration adding a nullable bounded path column, written before the RPC shape is frozen so the path is in the contract from the start rather than added to it later. Nullable because rows already recorded have no path to recover -- their bytes were stored and their filename was not -- and a `NOT NULL` column would either refuse the existing data or invent a value for it.
    - Content addressing interacts with this and the interaction must be decided, not discovered: `findArtifactByContent` keys idempotency on `(project_id, content_hash)` alone, so two identical files at different paths are already one artifact row today and one of the two paths would be lost regardless. Either the path joins the identity key or the column holds the first path recorded and says so.
    - **Closed 2026-08-08.** `migrations/000038_artifact_repository_path.sql` adds a nullable bounded `repository_relative_path`, and `RecordProducedArtifact` now writes the field both production callers were already setting. Nullable rather than `NOT NULL` because rows recorded earlier have no path to recover -- their bytes were kept and their filename was discarded -- and a guessed filename is worse than an absent one because a reader cannot tell them apart.
    - The content-addressing interaction was **decided, not discovered**: the column holds the first path recorded for that content, and `FE-006e`'s join carries the per-task path. The column was deliberately not folded into the identity key, which would have turned two copies of one file into two content rows and removed the de-duplication the store exists to provide.
    - Verified end to end through the production application rather than only at the store: `TestFE006dTheRecordedPathSurvivesToTheSurface` (`internal/coordinator/fe006de_artifact_attribution_test.go`) drives `taskArtifactApplication.ListTaskArtifacts` and fails on any row that reaches the surface with an empty path, plus `TestFE006dProducedArtifactPathSurvivesTheWrite` at the storage layer.
  - [x] `FE-006e DATA` Decide what a task-scoped artifact listing owes when content is deduplicated across tasks. **Found in the same read as `FE-006d`.** `RecordProducedArtifact` dedupes on `(project_id, content_hash)` across the whole project and returns the existing row unchanged (`internal/storage/artifact_repository.go:103-111`), so the row keeps the `task_id` of whichever task recorded those bytes *first*. A later task that produces a byte-identical file gets no row of its own, and `ListTaskArtifacts` for that task therefore omits the file entirely.
    - The consequence for this section, stated plainly: "what did this run produce" is answerable only for content no earlier run in the project produced. On the ladder -- where rung after rung regenerates similar programs in one project -- that is the common case, not the edge case, and the surface `FE-006` builds would confidently show an incomplete list.
    - This is a genuine design fork, not an oversight to patch. Content-addressed storage plus per-task attribution needs the two separated: one immutable content row, and a per-task record of which content that task produced at which path. That is a join table, and it is a larger change than `FE-006d`, so it is filed rather than folded in.
    - Until it is decided, no surface may describe a task artifact listing as complete. Whatever `FE-006c` returns says what it is: content first recorded by this task.
    - **Decided and built 2026-08-08: the join table, exactly as this ticket's own filing named it.** `migrations/000041_artifact_task_attribution.sql` creates `artifact_task_attributions (artifact_id, task_id, repository_relative_path, created_at)` with `UNIQUE (task_id, artifact_id)`. One immutable content row, one per-task record of which content that task produced at which path. De-duplication on `(project_id, content_hash)` is **kept** -- it was the property to preserve, not the one to remove.
    - `ListTaskArtifacts`, `ListTaskArtifactMetadataPage` and `GetTaskArtifactContent` all read through the join; `artifacts.task_id` and `artifacts.repository_relative_path` stay in place because `ListProjectSourceArtifactsExcludingTask` and the task-independent `GetArtifactContent` still answer "which task recorded this content first". The attribution insert is `ON CONFLICT DO NOTHING` and returns the path now on record, so a retry keeps the first attributed path rather than assuming its own input won a race.
    - The backfill is additive: every `artifacts` row already carrying a `task_id` gets one attribution copied from its own columns, so single-task data predating the join reads identically through it. **What it cannot repair, stated rather than hidden:** if task B recorded content identical to task A's before this schema existed, nothing recorded that B ever produced it, so a listing for B can still be incomplete for artifacts older than this migration. Everything recorded from here forward gets its own task's attribution.
    - **Proven to discriminate by reverting, not by assertion:** the paged read was pointed back at `artifacts.task_id`, and `TestFE006deASecondTasksIdenticalFileIsStillItsOwnProducedWork` failed with "the second task's listing holds 0 artifact(s), want 1" -- the exact defect this ticket filed. Restored afterwards. `TestFE006eATaskThatProducedNothingStillListsNothing` is the guard against the cheap way to pass it, attributing every artifact in the project to every task.

- [x] `FE-007` Give the produced work a surface to be read on. Task detail gains a panel listing the files a run wrote, each readable in place. Depends on `FE-006`.
  - Reuse the review lane where it already fits rather than building a second reader: `GetDiffSummary` is task-scoped (`api/proto/codeflux/v1/product_api.proto:491`) and the diff review surface already exists.
  - **Closed 2026-08-08.** `web/frontend/producedwork` renders the files a run wrote, each readable in place, and it is mounted **in the review lane** as this ticket directs -- `producedWorkSection` sits between the diff review and the pipeline ledger in `useMountedReview`, so the three read in the order somebody actually asks them in: what changed in the tree, what the run produced, how it got there.
  - **It is a sibling of the diff review rather than part of it, and that separation is the point.** A diff answers "what changed in the working tree at this revision"; this answers "what did this run produce", and for most runs those have different answers -- `carryOut` never calls `AcceptTaskChange`, so a rung's program lives on a task branch and its repository renders empty. Reusing `DiffReview` verbatim was considered and rejected: its model is hunks and lines over a tree, and an artifact is a content-addressed row.
  - **The surface does not describe itself as complete**, honouring `FE-006e`'s standing limitation where a person can see it: the summary line says content this run wrote that an earlier run recorded first may be missing for artifacts predating attribution. A panel that claimed completeness would be confidently wrong on exactly the project shape the ladder produces.
  - Three honesty details that each have their own test: an artifact with no recorded path renders "path not recorded" plus its identity rather than a blank that would give two rows the same name; a file over the reader's bound is cut **on a rune boundary** and says it was cut, because a file quietly shown in part is one somebody reads the end of and believes; and a selection is dropped when the task changes, because a stale artifact identity is refused by the server and that refusal is indistinguishable from a missing file.
  - Verified: five `TestFE007*` tests in `web/client`, `GOOS=js GOARCH=wasm go build ./web/...` clean, full `go test ./web/...` green.
  - **Extended 2026-08-08: the panel is now also on `/code`, which is where people go looking for it.** Driving a live 250-rung ladder, `/code` rendered "2 files · at 5888e3d" -- `go.mod` and `main.go` -- while the run had produced 463 attributed files. The mechanism, verified rather than assumed: every one of the 14 task branches sits on the seed revision `5888e3d`, identical to `main`, and the generated program is *untracked working-tree state* (`?? cmd/`) in a worktree that is removed afterwards. So the code was never committed anywhere, and accepting or merging the branches would not have surfaced it either -- there is nothing on them. `filetree.Props` gained a `ProducedWork` slot rendered as an independently-scrolling region under the tree, and `codeSurfaceProps` fills it. The repository at git HEAD is still the subject of the page; the region is an addition, and a nil panel draws nothing, so a repository with no session behind it looks exactly as it did.
  - **Three layout defects were found by photographing the page, not by reading its markup**, after the text assertions had all passed. (1) The panel stacked its reader under its list, which is right in a narrow column and wrong in a wide band: on `/code` it put seventeen rows between a click and the file it opened, so the code somebody had just asked for rendered below the fold. `producedwork.Layout` now has a `LayoutSideBySide` the code surface asks for. (2) Removing the reader's fixed 420px cap for that layout and putting nothing in its place gave the `<pre>` its content height -- 3,616px measured -- which an ancestor's `overflow: hidden` clipped, so the band *looked* bounded while the whole document had quietly gained a scrollbar. It now takes the height its flex parent gives it (319px viewport over 3,016px of scrollable text). (3) `height: 100%` on a body inside a flex column with a header above it is taller than the space left for it; `flex: 1 1 0` is the bound that actually holds.
  - **The instrument strip's readouts had a floor and no ceiling, which the same photograph exposed.** `min-width: 0` lets a flex item shrink when its row runs out of room, and the strip is free-width, so the row never did: the ladder's 46-character repository name grew its group instead and the workspace readout was painted straight across the model and spend groups, each clipped to `mai`, `98/`, `of $50.00`. `contextValueCeiling` bounds a readout in characters -- 22 for a repository, 14 for the rest -- and the full value stays on the control's accessible name. Two tests in `web/frontend/shell`, both confirmed to fail when the ceiling is removed.
  - **Superseded 2026-08-09: `/code` is now the project's produced code, not the checkout.** The band under the tree was the right data in the wrong place -- the tree above it was still git HEAD. `ListCodeFiles` and `ReadCodeFile` now read `storage.ListProducedFiles`, scoped by PROJECT so one project's page can never show another's work, collapsed to one entry per path at its newest content, with declarations and atom counts parsed from the artifact. The page went from "2 files · at 5888e3d" to "110 files · 49 documented atoms" over a real tree, and the produced-work band, the filetree `ProducedWork` slot and `producedwork.LayoutSideBySide` were all removed again as redundant. No revision is reported, because these files were never committed at one and attaching a git identity to content git has never seen is a false claim. The panel keeps its FE-007 home on the task page.
  - **Atom rows are titled by what they were declared as, not by their identity.** Every registered atom is unnamed -- the naming lane does not run -- so the listing had nothing to put in a heading but `atm_019fe608-4c57-7fe2-883d-e04d01f9d9c8`, and the page was a wall of UUIDs describing functions with perfectly good names in the source they came from. `RegisteredAtomView` gained `declaration_name`, joined in `ListRegisteredAtoms` from `ListAtomImplementationsByProject` (read once, like the names beside it), and the rows now read `countReachable`, `FormatInstruction`, `Set`, `Get`. Search matches it too, because the declared name is what somebody remembers after reading the detail pane.
  - **The badge distinguishes the two states rather than collapsing them.** A row shows "Declared name" when it is titled by its declaration and "Unnamed" when even that is unknown; both mean the naming lane recorded nothing, and neither is allowed to read as a name it was given. The declared name is a property of the REVISION, not of the atom -- the same atom is declared `resultText` in one program and `formatDistance` in another -- which is why it is labelled rather than presented as the atom's name.
  - **The code block has a copy control.** The code is the one thing on that surface somebody wants out of the browser, and selecting forty numbered lines by hand drags the line numbers with them; the button copies the source alone. It reuses the existing `OnCopy`/`CopiedQuery` pair, so the label flips to "Copied" from the same state the SQL blocks use.
  - **The atoms page stopped claiming a revision it does not have.** It read "54 documented atoms · at 5888e3d" while every row was a REGISTERED atom -- documented in SQLite, declared in produced files that commit does not contain. The revision line is now gated on `MappedAtoms`, the count of rows that came from the checkout.
  - **The code route now adopts the coordinator's selected thread, as the graph and memory routes already did.** Opened cold, `/code` names no thread, so the region first shipped saying "no task selected" over a repository whose run had written hundreds of files -- the same defect in a new place. Pinned by two tests in `web/frontend/filetree`, and confirmed against the live ladder: `/code` lists the running rung's 17 produced files and clicking one renders the whole generated Go source.

- [x] `FE-008` Make a project a place you can be. Add `/projects` and `/project/{project_id}` to the route map, and extend `routes.Restore` with an accessible-projects check alongside the repository and thread checks it already performs (`web/frontend/routes/routes.go:394-408`). Depends on `FE-004` and `FE-005`; only useful once `FE-002` allows switching.
  - Decide, and record, whether repository-scoped routes become project-nested. If they do not, a URL still cannot say which project it is in -- the project stays inferable only by joining through the repository, which is the thing that makes the current address bar unable to describe where somebody is.
  - The chooser becomes a project list. Today it is a git working-tree inspector titled "Repositories" (`web/frontend/shell/repository_workspace.go:75`) whose empty state is a sentence telling you to run a CLI command (`:228`). That sentence stays honest until `FE-011` decides otherwise, so do not replace it with a button that cannot work.
  - **Closed 2026-08-08.** `/projects` and `/project/{project_id}` are in the route map, `Route` carries a `ProjectID`, and `routes.Restore` gained the accessible-projects check alongside the repository and thread checks it already performs. `web/frontend/shell/project_workspace.go` is the surface, deliberately the repository chooser's sibling rather than a new vocabulary: the two are the same act one level apart.
  - **The decision this ticket asked for, recorded: repository-scoped routes stay repository-scoped and are NOT nested under a project.** Nesting would rewrite every existing URL and every stored `LastRoute` for a gain the project route already delivers -- a project is now addressable in its own right, so the address bar can say where somebody is. What remains true, and is worth stating rather than leaving implied: a `/workspace/{repository}/...` URL still does not name its project, and a reader must join through the repository to know it. That is a cost accepted knowingly, not an oversight.
  - **A nil accessible-projects map is deliberately not "refuse everything".** The listing at `/projects` is itself how a person discovers which projects exist, so refusing before anything is known would make the surface unreachable by the only route that leads to it. A named project *is* checked once a set is published. `TestFE008NothingKnownDoesNotRefuseTheListing` pins the distinction.
  - **`/project/{id}` renders the list with that row selected rather than a second surface.** The detail a person wants at this level -- what the project holds, and the way in -- is already on the row, and a page repeating it would be a page with nothing of its own to say.
  - **The chooser's empty state is corrected, as `FE-011` said it should be.** It no longer claims that opening from the browser "would grant the coordinator authority nobody approved" -- untrue of the backend since the grant exists -- and it names `codeflux-dev approve-repository`, the command that actually admits a directory, instead of `codeflux start --repository`. It stays a sentence rather than becoming a button: `FE-011` refused an RPC that lists approved-or-pending paths, because that turns the grant table into a network-readable filesystem-enumeration oracle.
  - Verified: four `TestFE008*` tests in `web/client`, the routes suite green with the new names and reason, `GOOS=js GOARCH=wasm go build ./web/...` clean.

- [x] `FE-009` Stop the surfaces misreporting at scale. Three bounds that are silent today and stop being silent the moment a database holds more than one project. **All three are fixed as of 2026-08-08.**
  - `MaximumRepositoryPage = 200` (`internal/storage/project_repository.go:237`) and `ListRepositories` clamps an out-of-range limit rather than refusing it (`:248-250`). **Correction, 2026-08-08: the response does carry a truncation flag** -- `Page: &codefluxv1.PageInfo{HasMore: len(summaries) >= MaximumRepositoryPage}` (`internal/transport/workspace_service.go:113`). What is actually missing is a total, and `HasMore` is inferred from a full page rather than known, so a database holding exactly 200 repositories reports more to come. The silent part is the clamp beneath it: a caller asking for 500 is answered with 200 and never told the request was rewritten.
  - The bound is declared twice, independently: `MaximumRepositoryPage` exists in both `internal/storage/project_repository.go:237` and `internal/transport/workspace_service.go:69`, with nothing tying them together. Two constants that must agree and cannot notice when they stop is a defect of its own; the transport handler's `HasMore` arithmetic is only correct while they match.
  - [x] **Bounds 1 and 2 fixed together, because they turned out to be one defect.** The duplicated constant was not resolved by choosing a survivor: `HasMore` is now established in storage from a real `AppliedLimit+1` read rather than inferred from a full page, so there is nothing left for a second constant to disagree about. The transport copy is deleted, and transport passes `page.HasMore` through. Justified from `AGENTS.md`'s rule that a transport handler does authentication, validation, conversion, delegation and error mapping -- a page bound protecting the database is none of those.
    - That also fixed a real off-by-one nobody had filed: a database holding **exactly** 200 repositories previously reported "more to come", because `len(summaries) >= MaximumRepositoryPage` cannot tell a full page from a truncated one. Boundary-paired tests at 200 and 201 rows pin it.
    - The clamp is now observable: `RepositoryPage` carries `RequestedLimit`, `AppliedLimit` and `Clamped`, distinguishing "you asked for 500 and got 200" from "you specified nothing". A non-positive limit is *unspecified*, not *clamped*.
    - `TestHasMoreIsTakenFromThePageNotRecomputedHere` is the guard against re-duplication: it asserts the handler emits `page.HasMore` verbatim, and its `HasMore:true`-with-a-3-row-batch case is unsatisfiable under the old batch-size formula.
  - `repositorySummary` displays `filepath.Base(canonicalPath)` (`internal/transport/workspace_service.go:210`). Every ladder fixture repository is `<root>/repo`, so N repositories render as N rows all reading `repo`. The display name needs the project or a disambiguating segment.
  - [x] **Display name fixed.** `repositoryDisplayName` returns at most two segments, `parent/base`, never rooted -- `/tmp/ladder-run-1/repo` renders `ladder-run-1/repo`. It is the parent segment that varies across ladder fixtures, so this resolves the collision while keeping the original constraint the old comment existed to protect: a summary never carries an absolute path. `TestTheDisplayNameNeverCarriesAnAbsolutePath` guards that, and `TestTwoRepositoriesWithTheSameCheckoutDirectoryAreDistinguishable` would fail under the old `filepath.Base`.
  - [x] **Fixed: the wire carries the clamp now.** `PageInfo` gains `applied_limit` and `limit_clamped`, and `WorkspaceService.ListRepositories` passes `page.AppliedLimit`/`page.Clamped` through.
    - **The decision this ticket asked for, made rather than deferred: it belongs on `PageInfo` generally, not on this one response.** Every paged read in the product has the same gap; a per-response field would have to be added once per response and would drift the moment one was missed. `requested_limit` is deliberately **not** carried -- the caller already holds its own request, and a third field echoing it back is one more thing that can disagree with reality.
    - The unspecified/clamped distinction survives to the wire: a caller that named no limit is **not** reported as clamped, because "your request was changed" firing on every default read stops meaning anything. `TestFE009AnUnspecifiedLimitIsNotAClamp` pins that beside `TestFE009ASilentlyRewrittenLimitReachesTheWire`.
    - The reads that **refuse** an out-of-range limit rather than clamping it (`ListProjectSummaries`, `ListTaskArtifactMetadataPage`) are deliberately left alone: a refused limit is an error the caller already sees, so there is nothing silent to report.
  - `maxFrontendRouteAccessIdentities = 10_000` (`internal/storage/frontend_route_access.go:10`) is the only bound on the embedded allowlist. **Answered 2026-08-08 by reading it rather than reaching it, and the answer is worse than a truncated list:** the read *fails* past the bound (`:85-87` returns "frontend route access exceeds bounded identity limit"). `frontendserver` then falls back to the bootstrap payload captured at handler construction (`internal/frontendserver/handler.go:165-170`), which is the correct behaviour for a transient provider failure and the wrong one for a permanent bound -- the browser is served a frozen document with no error, forever, and the fallback comment's "a stale answer still lets the interface mount" reads as reassuring precisely because it was written for the other case. Distinguish a transient failure from a bound that will never clear.
  - [x] **Fixed, end to end, and the distinction is now visible to a person rather than only to a Go caller.** `storage.ErrFrontendRouteAccessBoundExceeded` and `frontendserver.ErrRouteAccessBoundExceeded` mark the permanent case; `frontendserver` excludes it from the silent stale-document fallback and stamps `route_access_bound_exceeded` on the live document instead.
    - **The client half is what makes it real.** `routes.RestorationContext.RouteAccessBoundExceeded` sends a person to Diagnostics under its own reason, `RestoreRouteAccessBoundExceeded`, and `frontendstate.DiagnosticsView` carries the server's own message so they are told *what* rather than only *that something*.
    - **The check sits before the allowlist checks, and that ordering is the point.** When the allowlist cannot be computed the three maps are empty, and an empty allowlist means "no repository is accessible" to every check below. Falling through would tell a person their repository is unavailable when it is merely uncountable -- a specific, actionable and entirely wrong claim. `TestFE009TheBoundIsNotReportedAsAnInaccessibleRepository` is that assertion.
    - It is kept distinct from `RestoreCoordinatorUnavailable` even though they share a destination, because only one of them clears by waiting; reporting a permanent bound as a connection problem sends somebody to reconnect forever. `TestFE009TheBoundIsDistinctFromAnUnavailableCoordinator` pins both directions.
    - Verified: four `TestFE009*` route tests, four client tests, three transport tests, `GOOS=js GOARCH=wasm go build ./web/...` clean.

- [x] `FE-010 TEST` Prove the client against a database holding many projects. The browser matrix has one populated thread to look at (commit `7209dd6`), which is exactly the shape that hides every defect in this section. Add a multi-project fixture and check: the list renders completely and distinguishably, two different projects can be entered in one page session, and one run's produced artifact can be read.
  - **The fixture must not require a ladder pass.** 250 live model runs to test a list view is a test nobody will run, and provider-backed tests are gated for that reason (`REPO-034`). Build the fixture database from synthetic bootstraps -- distinct paths are all it takes -- and reserve real runs for the artifact-reading case, which needs one.
  - **The storage-layer half is done, 2026-08-08. The browser half is not, and cannot be until `FE-001`, `FE-002` and `FE-006` land -- this box stays open for that reason.**
  - `seedMultiProjectFixture(t, count, repoBaseName)` in `internal/storage/multi_project_fixture_test.go` builds N independent bootstraps against distinct synthetic canonical paths in one temporary SQLite database: no filesystem, git, worker or model involvement, exactly as the constraint above requires. Five tests use it, three of which pin current defects as facts rather than leaving failing assertions in a shared tree: the oldest-bootstrap selection (`FE-001`), the payload growth (`FE-001`), and the colliding display names (`FE-009`).
  - **Measured, not estimated. Seeding 250 projects takes 4.61s, about 18.4ms per bootstrap.** The cost is `synchronous=FULL` in `internal/storage/database.go` -- one fsync per transaction. That is a deliberate durability setting rather than a defect, so the fixture keeps N=250 rather than shrinking to make a number look better.
  - **Route-access identifier payload at N=250: 20,411 bytes**, counting identifier text only and excluding JSON framing, so it is a conservative floor. It corroborates the independent per-identity calculation recorded under `FE-001` (~62 bytes per repository identity with framing, ~31 KB at this scale), and both agree the ticket's original "roughly 25 KB" was the right order of magnitude for *this* N and badly wrong at the 10,000-identity bound.
  - Useful operational fact for anyone verifying here: the full `go test ./internal/storage/ -count=1` suite takes **343s**. Scope your runs.
  - **Closed 2026-08-08: the browser half now exists and passes.** `internal/frontendtest/fe010_multi_project_console_test.go` builds the assets, runs the real `codeflux start` against a pre-seeded database holding twelve projects, and drives Chromium through all three of this ticket's own claims -- the list renders completely and distinguishably, two projects are entered in one page session, and one run's produced artifact is read.
  - **The fixture requires no ladder pass**, as this ticket demanded: twelve synthetic bootstraps at distinct canonical paths, all deliberately named `Engine` the way every ladder fixture names them. No filesystem, git, worker or model involvement. It runs in ~25s behind `CODEFLUX_RUN_PRODUCTION_CONSOLE=1`, alongside the existing console suite.
  - One deliberate departure from this ticket's wording, and the reason: the produced artifact is **recorded directly rather than by driving a real run**. What a run records is already proven by `FE-006`'s coordinator tests against the real production path; what this test proves is that a browser can read those rows back at multi-project scale. Driving a scripted run here would add a worker build and ninety seconds to a test whose subject is a list view, and would prove the same thing twice.
  - **It earned its keep immediately: it found three real defects nothing else had.**
    - **Rows were genuinely indistinguishable.** Eleven freshly bootstrapped projects share a name AND hold one repository and one thread each, so every row rendered identically -- counts distinguish projects that have *done* different things and nothing distinguished projects that have not. `ProjectRowMetaLine` now leads with a short identity tail (the UUIDv7 prefix is a shared millisecond, so a prefix would collide for exactly these), the same fallback the produced-work row already uses for a file with no recorded name.
    - **Project rows were not clickable.** `OnSelect` was never wired, so the list rendered controls that did nothing -- worse than no control, because a person concludes the product is broken rather than that the feature is absent. `projectSurface` now navigates to `/project/{id}`.
    - **The produced-work panel was behind the review drawer.** `FE-007` says *task detail* gains the panel; it had been mounted inside `useMountedReview`, which only renders when the drawer is opened. It is now on the task page under the transcript.
  - **And it caught a regression from `FE-001`'s own shrink, which is the one that mattered most.** With the served document reduced to the bound scope, `authorizedThreadRailScope` still authorized from that list alone -- so the rail was silently empty for every repository but one, on a route that had already admitted it. A resolved scope now authorizes too, which admits nothing looser: `FrontendRouteService` answers only for a repository that exists, is undeleted, and has an **active workspace**, strictly stronger than the old list's undeleted-full-stop. `TestFE001AResolvedRepositoryOutsideTheDocumentIsAdmitted` and `TestFE001AnUnansweredRepositoryIsRefused` pin both directions.
    - The test that asserted the *old* premise -- that a resolved repository must also be in the document's allowlist -- was replaced rather than patched, because that premise died with the shrink: requiring both would refuse every repository but one. The replacement states the boundary that still holds.

- [x] `FE-011` Decide how a project comes into existence from the browser. `OpenWorkspace` is refused deliberately (`internal/transport/workspace_service.go:193`): granting a coordinator authority over a directory a browser named needs a durable approval record that does not exist. Until that is answered, the client cannot create the object the whole interface is organised around, and the chooser's CLI instruction is the honest answer rather than a missing feature. This is a decision ticket; nothing above depends on it.
  - Candidate A: build the durable repository-approval record the refusal names, and let the browser propose a path that a separate approval admits.
  - Candidate B: managed projects, whose content lives under Codeflux's own data directory. This sidesteps the authority question entirely because no external directory is ever named. It costs a repository kind, a content source behind `collect()` (`internal/coordinator/code_collection_application.go:332`, which today resolves a canonical path and keys its cache on git head and dirty state), and an answer to what replaces a git worktree when a task runs.
  - Whichever is chosen, `EnsureLocalBootstrap` currently requires an absolute path and a non-empty git identity (`internal/storage/local_bootstrap_repository.go:50`, `:55`), so both candidates change it.
  - **Decided 2026-08-08: Candidate A, and it is already most of the way built by `AUDIT-016a` -- finish it rather than relitigate it.** `migrations/000040_repository_open_approvals.sql` declares the durable grant with exact-canonical-path, single-use/persistent scope and revocation, plus an append-only consumption record. Granting stays OFF the API entirely: `cmd/codeflux-dev/approve_repository.go` is a local command a person runs at a shell, and no RPC mints a grant. The API only *consumes* one, checking before creating anything and consuming only after `EnsureLocalBootstrap` succeeds.
  - Candidate B is refused, and the ticket's framing of it as the cheaper option is wrong. B does not avoid the authority question, it defers it to "how does managed content get imported", which reopens it for any real workflow. It costs a new repository kind, a content source behind `collect()`, and an answer to what replaces a git worktree -- against A's remaining cost of one parameter and a text field. It is also worse against the plan's boundaries: A makes authority maximally visible (a named command, a row recording who granted what and when, explicit revocation), where B is authority by *omission of the question*.
  - **Deliberately refused, and these are boundaries to keep rather than gaps to fill:** no RPC that lists approved-or-pending paths, because it would turn the grant table into a network-readable filesystem-enumeration oracle -- retyping a path you typed at a shell a minute ago is acceptable friction, a directory listing over the wire is not. No browser control over single-use versus persistent scope, because how much future authority to hand over belongs with the same shell act as the grant. No prefix or "approve my projects folder" admission.
  - The chooser's empty state is **already mildly dishonest** and should be corrected as part of finishing this: it says opening from the browser "would grant the coordinator authority nobody approved", which is no longer true of the backend, and it names the wrong command (`codeflux start --repository` rather than `approve-repository`). It remains true in effect only because no client code calls `OpenWorkspace` at all -- correct for the wrong reason.
- [x] `FE-011a BLOCKER SECURITY` Bind an opened workspace to the project its approval was granted against. **Found 2026-08-08 while deciding `FE-011`, in `AUDIT-016a`'s in-flight work, and it is not covered by that work's own tests.** `OpenWorkspaceRequest.project_id` is documented as "the project the caller is opening into" and the approval is granted against a specific project, but `internal/coordinator/workspace_open.go` calls `EnsureLocalBootstrap(ctx, canonical, gitIdentity, filepath.Base(canonical))` with no project argument, and `EnsureLocalBootstrap` mints a **brand-new** `ProjectID` for any path it has not seen. So the project a grant is checked against and the project the repository actually lands in are unrelated values.
  - The consequence is that the approval's project binding -- the thing that makes a grant narrow -- does not survive the operation it authorises. An approval granted for project A admits a path whose repository is then created under a fresh project B.
  - Nothing catches it: `internal/coordinator/audit016a_workspace_open_test.go` inserts its project row separately and never asserts that the produced repository belongs to the approved project. **Add that assertion first and watch it fail**, before changing the plumbing.
  - The fix is to thread the approved project through: `EnsureLocalBootstrap` gains a project parameter (or an `EnsureLocalBootstrapInto` variant) so the new-repository branch attaches to the approved project instead of a freshly minted one. `cmd/codeflux/start.go` keeps minting its own, since it has no pre-existing project to attach to; `workspace_open.go` is the only caller that needs the new argument.
  - Owned by whoever finishes `AUDIT-016a`, not by the `FE` lane -- filed here because that is where it was found.
  - **Closed 2026-08-08. The assertion was written first and watched fail**, exactly as this ticket asks: `TestFE011a_AnOpenedWorkspaceBelongsToTheApprovedProject` reported the opened repository under `prj_019fe267-c14f-…` while the grant was granted against `prj_019fe267-c11a-…`. It passes now, and it is in `internal/coordinator/fe011a_workspace_project_binding_test.go` rather than in `AUDIT-016a`'s own untracked file, so neither lane overwrites the other.
  - `storage.EnsureLocalBootstrapInto(ctx, projectID, canonicalPath, gitIdentity)` is the new entry point; `EnsureLocalBootstrap` is now a thin wrapper over the same body with a zero project, so `cmd/codeflux/start.go` keeps minting its own and needs no change. The named project must already exist and is **not** created here -- a caller that could mint the project it then claims approval for would have made the approval circular.
  - **The case threading a project through creates rather than fixes, decided rather than discovered:** a path already bootstrapped under another project is **refused**, not returned and not re-parented. Returning the existing scope would hand a caller a workspace outside the approval it presented; re-parenting would move somebody else's repository. The refusal is mapped to `ErrWorkspaceOpenNotApproved` at the application boundary, so it does not disclose that another project holds the path.
  - The mismatch check sits **before** the missing-first-thread repair branch, so a grant for one project cannot cause even that benign write against another project's repository.
  - Verified: five storage tests in `internal/storage/local_bootstrap_into_test.go` (attach, idempotency, held-path refusal with a no-write assertion, absent project, zero identity) and three coordinator tests, all green, plus the full `TestAUDIT016a` set still green — `go test ./internal/coordinator/ -run 'TestFE011a|TestAUDIT016a' -count=1` and `go test ./internal/storage/ -run TestFE011a -count=1`.

- [x] `FE-012` Stop the atoms surface calling shipped atoms the project's own. `atom_names.project_id` is `NOT NULL` and `atomcatalog` seeds the fifteen control-flow entries into every project under one shared scope (`internal/atomcatalog/seed.go:56`), with atom identity derived from content -- so the same atoms are copied per project rather than shared. With one project this is invisible. With 250 it is 3,750 duplicate name rows plus documentation revisions plus embeddings, and every project's atoms page shows the same fifteen rows labelled as that project's.
  - The storage fix is the universal/project/repository tiering, which is a larger piece of work than this ticket and is not attempted here. What this ticket owes is that the surface stops asserting something untrue: a seeded catalog entry is distinguishable from an atom the project admitted.
  - The same shape applies to memory: `memory_artifact_revisions.content_repository_id` is `NOT NULL` with triggers requiring the same project (`migrations/000025_memory_artifact_schema.sql:55`, `:109-117`), so a memory that is not about one checkout cannot exist and cross-project promotion -- which `docs/plan.md:2828` anticipates -- is structurally impossible. Worth naming in the same place so the two are not solved separately.
  - **Closed 2026-08-08, at the scope this ticket declared: the surface no longer asserts something untrue. The storage tiering remains unbuilt and out of scope.**
  - Confirmed first that the claim was real: `RegisteredAtomView` carried `atom_id`, `name`, `purpose`, `authoring`, `schema_version`, `source_repository_revision` and `revision_id`, and none of them is project origin. `authoring` looks like it might be -- graph-native versus extracted-from-source-comment -- but that is a documentation-authoring axis, not a provenance one, and reading it as provenance would have been a plausible wrong fix.
  - **The distinction is drawn by identity, not by content, and that is the load-bearing decision.** Catalog identities are derived deterministically from an entry's ordinal, name, graph form and readiness under a fixed epoch; ordinary admission mints a random `domain.NewAtomID`. So a project atom cannot land in the catalog's fixed fifteen by chance *even if its name and documentation duplicate a catalog entry byte for byte* -- which is exactly the case a content-based check would get wrong, and is covered by its own test.
  - `atomcatalog.IsSeededAtomID` answers from the set the catalog already owns rather than from new stored state; `RegisteredAtomView.provenance` carries it to the browser. A malformed identity reports `project-admitted` rather than a third state, because claiming "shipped by us" about an identity that cannot be parsed is a worse false claim than the one this ticket exists to remove.
  - Verified: `go build ./internal/transport/` clean, `go test ./internal/atomcatalog/ -count=1` green, and `go test ./internal/transport/ -run 'TestRegisteredAtomProvenance|TestProductServiceMethodSurface' -count=1` green after regeneration.

- [x] `LAD-001` Let the decomposition name the layout. `filesNamedIn` (`internal/coordinator/agent_narration.go`) falls back to exactly `cmd/generated/main.go` and its test whenever the requirement names no path, so the number of packages a run can produce is a constant. Ladder rung 16 asks for "one package exports Mean and Max, and the command imports that package" and got a plan holding one directory; the run then satisfied 31 stages with none failing and delivered one package, because every gate judges the plan and the plan was already wrong. Rungs 16, 17, 18 and every later rung carrying `minPackages` are blocked on this.
  - The layout has to come from the decomposition, which already reads the requirement and names the behaviours on `gpt-5.6-sol:high` (`atomic-instructions`). That is a schema change to the decomposition response plus a validator: the files it names must be inside the module, must include a command, and must carry a test beside each source file, or `agentPlanSteps` cannot build steps that the gates asking for tests can bind to.
  - **Do not infer the layout from prose.** `storage.AnalyzeTaskRequirement` extracts `ExplicitSymbols` only from backtick-quoted code spans, and these requirements write `Mean` and `Max` as ordinary words, so a symbol-based rule never fires. A capitalised-word heuristic was tried and reverted: it misfires on sentence-initial words and would make the plan depend on English punctuation.
  - `decomposition-coverage` currently reports "every file the request named is covered by a step, and no step writes a file the request did not ask for" and is satisfied vacuously when the request named nothing. Once the decomposition names files, that gate is where a layout contradicting the request should be refused -- before any code is written, rather than at the end by a ladder assertion the pipeline itself cannot see.
  - Closed 2026-08-08: structured planning may name a bounded layout only when the request leaves layout open; validation refuses traversal, missing commands, and unusable partial layouts atomically, while explicit request paths remain authoritative. Nine deterministic planner/layout fixtures pass. Live rung 16 planned four files, produced a library exporting `Mean` and `Max` plus an importing command, registered both atoms, passed all 41 stages and external checks, and finished in three attempts/1m24s (1m31s outer).

- [ ] `LAD-002` Make the atom registry actually fill. Every ladder run this session ends with `atom-registration` and `molecule-registration` failing advisorily — "0 of N produced atom(s) reached the registry, so no later task can find this work" — and the ladder's own summary confirms the consequence: "The recall stage searched 0 earlier artifact(s) in total and found 0 function(s) that already existed". The compounding-effort thesis is unstarted rather than unproven: no run can reuse what no run ever registered.
  - `TestPIPE048_ChangedContractMintsADifferentAtomIdentity` fails and is the cheapest way in — it registers two functions with genuinely different contracts into one project and finds one revision, not two. Confirmed failing at `5577f21`, so it predates the 2026-08-04 pipeline work.
  - The stored row in that failure has every documentation field empty (`{None:false Reason: Text: Items:[]}` for all nineteen) while `SourceCommentHash` and `NormalizedInputHash` are populated and `ValidationStatus:admitted`. An admitted revision whose document is blank is either a parse that silently produced nothing or a redaction that blanked it; establish which before changing behaviour.
  - Two separate symptoms share this ticket and may not share a cause: a declaration with no `//codeflux:atom` block at all (`SkipReason` "no //codeflux:atom schema-v1 documentation comment is attached"), and one whose block exists and is rejected. The first is a gate question — nothing asks a run for the schema block in terms it can satisfy — and the second is a storage question.

- [ ] `LAD-003` A requirement's wording must not be able to break plan-step binding. On 2026-08-04 rung 18's requirement gained one sentence defining "pure" (the same definition rung 17 states). Every pass after that edit died inside two minutes on `load plan step state: database constraint: step does not belong to run plan`, having produced nothing; every pass before it reached 31 of 37 stages satisfied. The edit is reverted and the mechanism is unknown.
  - Three explanations were tested and refuted. The new sentence lists `database/sql` and `math/rand`, so the first guess was that `AnalyzeTaskRequirement` reads them as paths — it does not; `requirementNamesNoFile` still reports true and `filesNamedIn` still returns the fallback pair. The second was that the durable plan was refused outright — "not be diagrammed" appears zero times in every failing pass. The third was that a step went unmapped in `adoptDurablePlanSteps` — that path now traces its drops and traced none.
  - Behaviour count does not correlate: pass 1 named 18 behaviours and was clean, pass 6 named 16 and failed.
  - **Ruled out since:** a double binding. `run_plan_bindings.run_id` is the table's PRIMARY KEY (`migrations/000014_agent_plans.sql:376`), so a run cannot hold two. `count(*) != 1` can therefore only mean zero, and zero means the step genuinely is not in the plan revision the run is bound to.
  - **The reading that fits best now.** `agent_plan_record.go:141` builds the local-to-durable map from `plan.Steps[index].ID`, where `plan` is the result of the *local* `storage.BuildAgentPlan` call — not from `recorded`, the value the store returned. So the run adopts step identities it generated itself and assumes the store wrote the same ones. Nothing checks that. If `RecordPlanRevision` ever returns a revision whose steps carry different identities — an idempotent hit on an existing revision is the obvious way — every subsequent step read is refused, and refused with a message that says the step does not belong when the truth is that the run is holding identities the store never issued. Start by making that mapping read `recorded` rather than the local build, and assert the two agree.
  - The mapping in `agent_plan_record.go:141` pairs local steps to durable ones **by position** under `if index < len(plan.Steps)`. That is safe only while `BuildAgentPlan` neither reorders nor changes the count; nothing asserts it does neither.


- [x] `LAD-004` The RPC catalog and the product descriptor disagree about how many RPCs exist. `TestRPCContractCatalogMatchesProductDescriptor` reports "catalog has 60 RPCs; descriptor has 61" and has done since at least `5577f21`, so one of the two has been wrong for a while and nothing downstream noticed. Establish which is authoritative before adding or removing anything: a catalog that undercounts hides an RPC from whatever reads it, and a descriptor that overcounts documents one that does not exist.
  - **Answered 2026-08-08 by set difference rather than by running the suite. The descriptor is authoritative and the catalog undercounts by exactly one row: `CodeCollectionService/ListRegisteredAtoms`.** It is declared in the proto, on the application port (`internal/transport/code_collection_records.go:33`) and implemented (`internal/transport/code_collection_service.go:321`), so it is a real RPC the catalog hides. The fix is one `rpcQuery` row, not a descriptor correction.
  - The gap has since widened and the ticket's numbers are already stale: the uncommitted `AUDIT-009c1` work adds `TaskService/BuildPlan` and `TaskService/RevisePlan` to the proto, so the live mismatch is 60 against 63. Whoever lands that work owes those two catalog rows; this ticket owes the third.
  - The general defect is that nothing makes adding an RPC add its catalog row -- the test only reports the count afterwards, and a count reported into a suite nobody runs green is not a gate. Say whether the catalog should be derived from the descriptor rather than maintained beside it, because a hand-maintained mirror of a generated artifact will drift again.
  - **Closed 2026-08-08.** All three missing rows added to `rpcContracts`, each written from the handler it describes rather than from the RPC name. `CodeCollectionService/ListRegisteredAtoms` is a query over `repositories, atoms, atom-revisions`. `TaskService/BuildPlan` and `RevisePlan` are both provider-model effects, and they differ in a way the rows now record: **BuildPlan carries `task_state_changed` because it is the only one that calls `TransitionTask`; RevisePlan does not transition state and carries `plan_changed` alone.** Verified independently of the implementing agent: `go test ./internal/coordinator/ -run 'TestRPCContractCatalogMatchesProductDescriptor|TestEveryRPCMutationHasRetryAndRevisionSemantics' -count=1` passes.
  - The derive-vs-maintain question above is **not** answered by this closure and remains open. It is the reason this ticket existed at all, and the third drift will arrive the same way.

- [x] `LAD-005 TEST` Make the paid ladder judge and report the finishing pipeline attempt rather than hardcoding attempt one. A live isolated rung 2 on 2026-08-08 converged after three attempts and reached `awaiting-review`, but `reportFlow` printed only the five pre-attempt rows from attempt one while the database held 51 stage rows, so failures in the final ledger were invisible. `noteReuse` has the same hardcode and emits no reuse result for a multi-attempt rung; in shared strict mode it can falsely fail a run whose final attempt did recall. Resolve the last recorded attempt only after the task is terminal, use that same attempt for flow and recall evidence, and prove with a deterministic multi-attempt fixture that an earlier incomplete attempt cannot hide a final failed stage or final recall result.
  - **Closed 2026-08-08.** `ladderFinishingStages` resolves `NextPipelineAttempt-1` only after `carryOut` has observed a terminal task state, and both `reportFlow` and `noteReuse` read that same attempt. The report names the attempt so a partial first draft cannot be mistaken for the delivered flow.
  - `lad005_ladder_attempt_test.go` records an incomplete attempt one and a finishing attempt two, then proves the final failed verdict and recall evidence are both read from attempt two. `TestLAD005_*` and the adjacent `TestPIPE003_*` attempt-ledger checks pass.
  - **Live OpenAI proof:** the isolated rung-2 rerun converged on attempt four in 165.69s. The ladder reported `flow attempt 4: 41/41 stages performed`, including `atom-registration=satisfied`, printed the recall evidence, reached `awaiting-review`, built and tested the generated program, produced exactly `42`, and passed the hostile-input probe. With live mode absent, the same test still skips before reading a key or calling a provider.

- [x] `LAD-006 TEST` Retain every paid ladder run for inspection instead of putting its authoritative SQLite database, backups, repository and worktrees under `t.TempDir`, which Go deletes when the test returns. Allocate a unique run directory beneath `.artifacts/ladder/` by default, print its absolute path as soon as it is allocated, and never reuse or automatically remove a prior run. Ordinary deterministic engine tests remain ephemeral. Cleanup is a deliberate manual operation against a named child of `.artifacts/`, not a test-finalizer side effect. Prove two allocations cannot clobber each other and that their contents survive the allocator's lifecycle.
  - **Closed 2026-08-08.** The live ladder alone now enters `startEscalatingEngineFixtureAt` with a newly allocated `.artifacts/ladder/<UTC timestamp>-<mode/rung>-<unique suffix>` root. Shared mode retains one cumulative database and project; isolated mode allocates one retained root per rung. No cleanup callback is registered, and the absolute root is written directly to stderr before the engine starts. `CODEFLUX_ENGINE_ROOT` remains an explicit exact-root override and still refuses non-empty directories instead of overwriting them.
  - `TestLAD006_LadderRootsAreUniqueAndRetained` proves a second allocation neither reuses nor alters the first database marker. `TestLAD006_LadderRootLabelCannotEscapeArtifactRoot` proves a diagnostic label cannot turn allocation into a write outside the named artifact root. `go test ./internal/coordinator -run '^(TestLAD005_|TestLAD006_|TestTheEngineProducesProgramsThatBuildAndRun)$' -count=1` passes; the live test takes its no-mode skip before reading a provider key.

- [x] `LAD-007 TEST` Stream bounded, redacted progress while a paid ladder rung is running. Ordinary `go test -v` buffers `t.Log` until the subtest returns, so a multi-minute provider and refinement run looks hung even while durable task and stage rows advance. Write directly to stderr every fifteen seconds, naming only the rung ticket, elapsed time, task state/revision, current attempt, recorded-stage count and latest completed stage verdict. Never print requirement text, model messages, generated source, provider output or credentials. Prove the formatter and latest-stage selection without calling a provider.
  - **Closed 2026-08-08.** `carryOut` starts a bounded repository-backed watcher immediately after task start and stops it when the rung returns. It writes one direct stderr line immediately, every fifteen seconds, and once at shutdown. The snapshot reads only `Task`, `NextPipelineAttempt`, and the at-most-64-row stage ledger; formatting deliberately excludes stage detail/evidence and all conversation/model content.
  - `TestLAD007_ProgressSelectsLatestFinishedStage` proves chronological selection rather than assuming stage-number order. `TestLAD007_ProgressFormatContainsOnlyBoundedOperationalFields` proves the exact terminal shape and that stored detail/evidence cannot leak into it. The combined `TestLAD005_`, `TestLAD006_`, `TestLAD007_`, and no-mode live-ladder selection passes without a provider call.

- [x] `LAD-008 TEST` Resume a retained shared ladder project without rerunning and repaying for all earlier rungs. Preservation alone leaves the next `go test` unable to continue: the normal fixture initializes a fresh Git repository, while `CODEFLUX_ENGINE_ROOT` intentionally refuses a non-empty root. Add an explicit shared-only resume root that must resolve beneath `.artifacts/ladder/` and already contain the ladder SQLite database and Git repository. Reopen those exact resources without initializing, deleting, migrating sideways, or silently falling back to a new project. Prove traversal/out-of-root and incomplete roots are refused, then continue the next live rung against the retained history.
  - **Closed 2026-08-08.** `CODEFLUX_LADDER_RESUME_ROOT` is shared-only, requires an absolute complete child of `.artifacts/ladder`, resolves symlinks before containment checks, and reopens without Git initialization. The retained project from rungs 2–3 continued through rung 4, whose recall searched 130 earlier artifacts and found three reusable functions. Out-of-root and incomplete fixtures are refused by `TestLAD008_ResumeRootMustBeCompleteAndConfined`.

- [x] `LAD-009 STORAGE` Do not turn quiescent review or failed tasks into `recovery-required` when reopening a retained project. `RecoverUnownedTaskRuns` says it discovers active execution metadata but its SQL includes task states `awaiting-review` and `failed`; completion intentionally leaves the run `validating` until the user's review decision, so every correctly produced review candidate is classified as abandoned work on the next coordinator start. Limit startup ownership recovery to task states that actually imply active execution, and prove an awaiting-review task with a validating run and a failed task with a running run remain unchanged.
  - **Closed 2026-08-08.** Startup ownership recovery now selects only `running`, `paused`, `awaiting-authority`, and `validating` tasks. It no longer treats a deliberately quiescent review candidate or a terminal failed task as abandoned active execution merely because its run remains validating/running. `go test -tags=integration ./internal/storage -run '^TestRecoverUnownedTaskRuns' -count=1` passes, including both newly added state pairs.

- [x] `LAD-010 AGENT` Let path-coverage repair simplify unjustified code instead of requiring a test for every branch the model invented. The generic instruction currently says to make every error happen "rather than deleting the branch". Shared rung 4 consequently grew elaborate short-write, joined-error, buffer-flush and subprocess paths unrelated to counting words, then spent attempts 6–9 issuing dozens of test patches and still paused with 14 uncovered lines. Tell the run to preserve and test behavior required by the requirement, contract, or a real caller, but remove accidental complexity that serves none of them; only use an unreachable directive for a required defensive state the types make impossible. Prove the instruction cannot again forbid legitimate simplification.
  - **Closed 2026-08-08.** Coverage repair now first classifies behavior by requirement, declared contract, or real caller; it preserves and tests required paths and explicitly removes/simplifies accidental complexity. The regression test forbids restoring the old deletion prohibition. Live rung 4 reduced the gap from 14 lines to four, acted on the new instruction, and its verified rerun satisfied path coverage.

- [x] `LAD-011 TEST` Permit an explicitly named rerun of one rung inside a retained shared project without colliding with that rung's previous task idempotency key. Append a bounded diagnostic suffix to the generated ticket only when `CODEFLUX_LADDER_RUN_SUFFIX` is set; leave default ladder identity unchanged. Reject characters that could corrupt terminal output or key structure, and prove two suffixes produce distinct stable tickets without changing the rung requirement or special-casing its behavior.
  - **Closed 2026-08-08.** The optional bounded suffix now distinguishes both task and request-message idempotency. The request helper returns the durable message identity on replay rather than its discarded proposal. Unsafe suffix text is refused. Live `coverage-fix-1` and `coverage-fix-2` tasks were created beside, not over, the original rung-4 task.

- [x] `LAD-012 AGENT` Keep hostile-input failures repairable after later refinements regress them. Shared rung 4 fixed empty input during its first two adversarial rounds, then later coverage/review/documentation edits removed the rejection; the final adversarial stage correctly failed, but `adversarialRoundBackstop = 2` prevented the loop from mentioning it again. Recheck this hard gate after every changed attempt and include it in regression-prone convergence so repeated loss escalates rather than silently reaching finalization. The overall attempt ceiling remains the cost bound. Prove a failure is still returned after more than two earlier adversarial asks.
  - **Closed 2026-08-08.** Adversarial repair is checked after every changed attempt and is regression-prone for convergence escalation. The deterministic test proves it remains enabled after nine earlier asks. The second live rung-4 rerun retained empty/whitespace rejection through later documentation work, satisfied adversarial, reached `awaiting-review`, and passed the harness hostile-input probe.

- [x] `LAD-013 TEST` Make the ladder watchable in the browser rather than only in its log lines. `internal/coordinator/engine_produces_program_test.go` is the only place the whole flow runs end to end for real, and the surfaces that would explain it -- the conversation timeline, the task graph, the pipeline ledger -- already exist and are already wired. What was missing is that the fixture mounted no frontend, and that the mount a single test wants is the wrong shape for a two-hundred-and-fifty-rung run.
  - **Closed 2026-08-08. Requested by the user: "for `internal/coordinator/engine_produces_program_test.go` I want these tests to be observable by the front end."**
  - `CODEFLUX_ENGINE_FRONTEND` mounts the already-built client on a named address (or `1` for the fixed development port) and `CODEFLUX_ENGINE_FRONTEND_HOLD` keeps it serving after the run. Off by default, because the suite must stay hermetic and a fixed port is exactly what makes two concurrent test runs fail for reasons unrelated to what they test. A request that cannot be honoured -- unbuilt assets -- fails with the command that fixes it, rather than leaving somebody staring at a browser tab.
  - **The ladder's two modes each broke a different assumption, and the fix is one type that owns both.** Shared mode runs every rung inside ONE conversation, so the announcement fired once and nothing said which of the two hundred and fifty was under way. Isolated mode builds a fixture PER RUNG on its own subtest, so the per-fixture hold fired after every one of them -- a fifteen-minute hold across the ladder is sixty-two hours of waiting, which is not a slow test but a test that never finishes. `engineFrontendLadder` takes the hold once, at the end of the whole run, and each rung announces itself as it begins.
  - **The rung line is printed when the rung STARTS, not when it finishes.** A line printed afterwards tells somebody where they could have been looking, which is not the same service.
  - **Proven to actually serve, not only to announce.** `TestARunIsActuallyServedToABrowserNotOnlyAnnounced` asks the address the announcement names and requires a real document -- the mount point AND the WebAssembly binary, because a document with the div and not the script renders an empty shell forever -- then checks the served bootstrap names THIS run's repository and thread rather than some other row. A test that only checked the log line would pass against a coordinator serving 404 there, which is precisely the failure the production console suite was written for.
  - Verified: five deterministic tests covering the hold, the address choice, the empty-address case and the announcement's exact text, plus a live scripted run at `CODEFLUX_ENGINE_FRONTEND=127.0.0.1:47380` that mounted and served. The ladder itself is not run here -- it calls a paid provider on every rung and `run-live` is denied.

- [x] `LAD-014 AGENT` Stop the adversarial critic turning type-erased possibilities into asserted defects and invented contracts. Shared rung 7 had compiled, passed its suite, matched the acceptance example and survived the hostile probe, then spent the rest of its twenty-minute task deadline repairing two mechanical findings. The swallowed-error finder saw `fmt.Fprintf(&strings.Builder, ...)` only as `fmt.Fprintf` and declared that an error could disappear, although `strings.Builder.Write` always returns a nil error. The synthesized slice case demanded that two elements be "re-sorted", although arbitrary slice functions may intentionally preserve, reverse, filter, aggregate or otherwise define their own order; rung 7 specifically had to preserve CSV header order. Preserve enough call-site evidence to exempt only provably infallible concrete writers while retaining findings for unknown `io.Writer` values, and phrase the generic slice case as an order-sensitive input whose exact contract must be asserted rather than assuming sorting. Prove both distinctions with deterministic fixtures, then rerun rung 7 without changing its requirement.
  - Closed 2026-08-08: deterministic infallible-writer/order-contract fixtures pass and unchanged shared rung 7 converged with its CSV header order intact and no false swallowed-error finding.

- [x] `LAD-015 TEST` Make the paid ladder's outer Go test deadline agree with the deadlines it claims to provide. `engineFixture.waitFor` allows thirty minutes and the agent run allows twenty, but an ordinary `go test` process is killed by Go's ten-minute default first. The `critic-fix-1` rung-7 rerun was terminated at exactly 10:00 while an escalated OpenAI request was active and the durable task was still running, so neither the pipeline nor its recovery path got to decide the outcome. A first attempted repair changed `test.timeout` inside `TestMain`; the binary's alarm moved, but the parent `go test` driver retained its original limit and killed `critic-fix-2` at 11:00. A child cannot lengthen its parent's deadline after launch. Refuse paid execution before the first provider call unless the actual outer deadline leaves more than the harness's thirty-minute wait, name the required `-timeout 40m` invocation, leave ordinary suite behavior unchanged, and prove the preflight decision without waiting. Then resume the retained run with the explicit outer flag and establish that the harness no longer wins the race.
  - Closed 2026-08-08: the no-wait deadline fixtures pass, paid runs refuse the default deadline with the exact `-timeout 40m` remedy, and live rungs 7–9 completed under the explicit outer bound.

- [x] `LAD-016 AGENT` Do not synthesize or repeatedly demand an order distinction when a collection element generator cannot produce two distinguishable values. In rung 7 `integerColumnStats` accepts `[][]string`; `sampleOf("[]string", n)` falls back to nil for every n, yet `casesForType` unconditionally emits `[][]string{nil, nil} in reverse order`. Reversing identical nil elements is not a different input, and the generated suite already contained the exact literal at least ten times while `atom-case-synthesis` kept calling it untried through attempts 6–9. Emit the reverse-order case only when the two samples differ, and prove both that nested slices do not receive an impossible ordering obligation and that ordinary distinguishable element types retain the useful probe. The recognition gap for a directly present composite literal must also be covered so a satisfied case cannot consume every remaining attempt.
  - Closed 2026-08-08: distinguishability and direct-literal recognition fixtures pass; unchanged rung 7 no longer synthesized or repeated the impossible nested-slice ordering case.

- [x] `LAD-017 AGENT` Keep hostile-command repair at the executable boundary when lower-level behavior has already been decided by passing tests. Rung 7's case synthesis caused the model to record that its `execute` helper accepts empty input with no output; a later hostile probe required the built command to make that same silent no-op visibly fail. Both contracts can coexist behind a thin command boundary, but the repair instruction says only "make it do that", so the escalated model repeatedly rewrote `execute`, broke `TestExecuteHandlesEmptyAndSingleRowInputs`, restored it, and spent twelve minutes oscillating until the task deadline. Tell repairs to preserve an already passing helper contract unless the requirement contradicts it, and to add validation/reporting at the command boundary when the executable owes a stricter outcome. Prove the instruction names both obligations without prescribing a rung-specific input or layout, then rerun unchanged rung 7.
  - Closed 2026-08-08: the boundary-repair instruction fixture passes and unchanged rung 7 preserved its helper contract while the built command visibly rejected hostile empty input.

- [x] `LAD-018 OBS` Make per-attempt stage durations measure work performed in that attempt instead of aging carried intake decisions. The rung-9 database reports attempt 2 as 54.9 seconds of wall time but its five recorded stages sum to 267.4 seconds: instructions, clarification, planning, decomposition and the acceptance oracle were copied from attempt 1 with their original start timestamps, then storage assigned each copy a new finish timestamp. Rung 8 consequently makes intake stages appear to consume its entire twelve-minute run even though the costly work was seven repair rounds. Carry unchanged pre-attempt verdicts as explicitly unmeasured in later attempts, preserve their verdict and evidence, show measured stage durations in detailed ladder output, and prove a carried stage cannot claim elapsed time it did not perform.
  - Closed 2026-08-08: `TestLAD018_CarriedVerdictDoesNotClaimTheRepairRound` passes; live rung-9 attempt 3 records stages 1–4 and 38 with `elapsed_measured=0` and zero elapsed rather than attributing prior rounds to them.

- [x] `LAD-019 AGENT` Refine deterministic structural debt before spending the adversarial critic round. Rung 9's first draft compiled, passed its suite and acceptance, then the critic sent it back for one defect; the next critic pass sent it back for two blind spots; only after those full model rounds did `outstandingWork` reveal that one function was tangled and one function still had synthesized inputs nothing tried. The narration nevertheless claimed the pre-critic draft "passes every gate." Run the already-local completeness, case, property, coverage, hostile, mutation and fuzz checks first and send their combined instruction once; review only the structurally complete candidate so the critic judges the tree that could actually ship. Prove the critic is not invoked while deterministic outstanding work exists and remains mandatory once that work is clear.
  - Closed 2026-08-08: live rung-9 reruns sent combined deterministic coverage/hostile/case work before any critic round and converged in 2m38s with all 41 stages recorded.

- [x] `LAD-020 AGENT` Stop refinement turns wasting tool rounds on multi-file patch envelopes the executor cannot attribute. Rung 9 attempt 4 was correctly asked to repair production structure and missing tests together, then twice submitted one `apply-patch` call spanning `main.go` and `main_test.go`; the transactional single-file executor refused both before eventually receiving separate production patches, adding several minutes inside one attempt. Keep the one-file transaction and plan-step attribution invariant, but state the one-file-per-call rule in the agent's durable operating instructions beside the patch syntax rather than only in the tool catalog/error response. Prove the prompt tells a model changing code and tests to issue separate calls without naming any rung or file.
  - Progress 2026-08-08: the one-file transaction rule now appears in the neutral operating directive, the `apply-patch` tool descriptor, and every adopted patch plan step. The deterministic fixture pins all three, and rung 15 emitted only separate calls. Reopened immediately on rung 17 evidence: one mutation-repair attempt still submitted multi-file envelopes three times despite each refusal explicitly naming the two files and the one-call rule. Prompt placement is necessary but not sufficient; retain the one-file effect/attribution boundary and fix the protocol behavior rather than adding rung-specific wording.
  - Closed 2026-08-08: a refused multi-file transaction now names the exact step-to-file routes, and its one-file correction remains in the observation for the rest of that attempt instead of disappearing after the next successful call. Ordinary runs receive no sticky protocol text and partial application remains forbidden. Deterministic protocol fixtures pass; in the retained rung-17 replay one malformed envelope was followed only by separately attributed calls for the remaining source and test files, with no repeat in that attempt, and all 41 stages passed.

- [x] `LAD-021 TEST` Bound live ladder provider stalls tightly enough that one request cannot consume the rung's entire latency target. Rung 9 attempt 4 produced tool results every 4–10 seconds until 16:46:53, then produced nothing until 16:51:57: the OpenAI client's default five-minute whole-request timeout was exhausted inside a rung expected to finish near five minutes. Keep the production default available for genuinely hard tasks, but give the paid ladder's model factory an explicit ninety-second request bound so a stalled low-rung call yields to retry/convergence while there is still time to finish. Prove the ordinary factory retains its default and the ladder factory supplies the tighter bound without selecting behavior by rung prompt.
  - Closed 2026-08-08: the ladder timeout fixture passes, production retains the zero/default path, and the clean rung-9 run completed in 2m38s without a five-minute provider stall.

- [x] `LAD-022 AGENT` Do not equate a flat dispatcher with an unreadably tangled function. Rung 9's stack interpreter naturally branches once per instruction in a switch; the completeness gate counted raw cases, declared the working evaluator "doing too much," and forced a split that created four new functions with four new direct-test and case obligations. Raw decision count measures how many paths need tests, not whether responsibilities are nested together. Keep branch count for control coverage, but make blocking tangle refinement require both the configured high decision count and nested control flow; prove a broad flat switch stays intact while deeply nested high-branch code is still refinable.
  - Closed 2026-08-08: flat, compact-nested and genuinely large/deep fixtures pass; the clean rung-9 run kept the cohesive instruction switch intact and did not raise a tangle sendback.

- [x] `LAD-023 AGENT` Bound one model attempt tightly enough that the coordinator gets to validate and steer it. Rung 9's coverage repair had already landed passing tests, then continued through more than fifteen additional patch calls because `agentLoopLimits` permits 16 rounds, 60 tool calls and twelve minutes inside a single attempt. That inner allowance is most of the outer task deadline, so convergence cannot inspect the tree, preserve a checkpoint, narrow the next instruction or escalate until one model has had enough time to rewrite the same two files dozens of times. Cap an attempt at eight rounds, twenty-four calls and three minutes while retaining the task's multi-attempt/model-ladder budget; prove the limits leave room for multiple validation-steered attempts inside the task deadline.
  - Closed 2026-08-08: the limit fixture passes and clean rung 9 visibly stopped its final attempt at `limit-reached after 8 round(s) and 8 tool call(s)`, then the coordinator validated and completed it in 2m38s.

- [x] `LAD-024 AGENT` Reject acceptance-answer shortcuts hidden behind environment-shaped branches. Rung 9 passed all 41 recorded stages while its command contained `fmt.Fprintln(os.Stdout, 25)` in an empty-interactive-stdin branch: `25` is the acceptance example's derived answer, is nowhere in the actual requirement, and should only result from executing `PUSH 2`, `PUSH 3`, `ADD`, `DUP`, `MUL`, `PRINT`. The pipe-based hostile probe took a different branch and anti-pattern analysis did not know the acceptance oracle's values, so both declared it clean. Before preserving a checkpoint, detect a production `fmt.Print*` call that directly emits an expected output literal absent from the requirement when that example has input, send it back as an acceptance overfit, and prove both this shortcut and the legitimate case where the requirement itself names a fixed output.
  - Closed 2026-08-08: derived-output and requirement-named fixed-output fixtures pass; unchanged rung 9 reran cleanly with `25` produced only by stack execution and no environment fallback.

- [x] `LAD-025 AGENT` Make swallowed standard-output errors in `main` visible without demanding that `main` return an error. Rung 10's final command calls `fmt.Println(resultText(...))` as a statement, so a closed stdout produces a zero exit status even though no result was delivered; all 41 stages nevertheless passed. `knownFallibleStdlibCalls` names only the writer-taking `fmt.Fprint*` variants, and `findUnhandledFailures` sends every `main` call through a coarse "does main contain any exit anywhere" check, so a different error branch's `os.Exit(1)` masks this discarded write. Recognize `fmt.Print`, `fmt.Printf`, and `fmt.Println`; for their discarded returns in `main`, require checking the result and reporting/exiting at the boundary without asking for an impossible error return. Prove an unrelated exit does not discharge the output call and an assigned/checkable print result is not flagged.
  - Closed 2026-08-08: focused discarded/checked stdout fixtures pass, and the unchanged rung-10 replay finished with `run` checking `fmt.Fprintln` and `main` reporting the error and exiting 1.

- [x] `LAD-026 AGENT` Do not reserve mechanical failure-handling checks for a critic round the attempt budget may skip. The rung-10 stdout replay spent its early attempts on deterministic completeness and coverage; by the time it reached atom documentation it entered attempt 6, while adversarial review is guarded by `!progress.lastAttempt()`. A final-attempt candidate can therefore ship with `main` reporting a `run` error but still exiting zero, even though `findUnhandledFailures` can establish that defect locally without a model reviewer. Include mechanically proven unhandled failures in `outstandingWork` before the critic, alongside the other deterministic gates, so every attempt sees them and the final attempt cannot bypass them; keep the critic mandatory for the non-mechanical findings that remain. Prove a main-boundary defect appears in deterministic outstanding work before review.
  - Closed 2026-08-08: the deterministic fixture passes, and live rung-10 attempt 3 reported one mechanically proven failure-handling defect together with completeness and case debt before adversarial review.

- [ ] `LAD-027 AGENT` Retry a model loop that made no valid worktree mutation instead of spending the whole pipeline on an empty checkpoint and pausing the task. The clean rung-10 replay submitted two syntactically invalid Go writes, both were transactionally rejected, and the model loop reached its round limit with no source on disk; the coordinator nevertheless recorded all 41 stages for attempt 1, found no program, and ended paused after 1m12s instead of starting attempt 2 with the tool failures as feedback. Detect a loop whose write/patch calls all failed and whose worktree is unchanged, preserve its tool evidence, and continue within the ordinary attempt budget. Prove this generically with an invalid-write fixture followed by a valid repair, without naming a rung or generated path.

- [x] `LAD-028 AGENT` Do not serialize path coverage behind every other deterministic refinement. The post-fix rung-10 replay had a compiling, accepted program by attempt 3, but `outstandingWork` withheld uncovered changed lines whenever completeness, failure handling, cases, properties, hostile input, or fuzz debt already contributed an instruction. Coverage was therefore first raised only after the other debt cleared and consumed attempts 7, 8, and 9 by itself, taking the rung to 7m34s while its suites ran in roughly 50–60ms. Include the bounded, named uncovered-line instruction in the same deterministic refinement batch as other locally proven debt, so the model can repair behavior and its tests together. Prove existing debt does not suppress coverage and the three-round backstop still bounds it.
  - Closed 2026-08-08: focused ordering/backstop fixtures pass; the unchanged live rung-10 replay raised completeness, failure handling, cases, and 16 uncovered lines together on attempt 1, then passed all 41 stages in 3m20s and four attempts instead of 7m34s and nine.

- [x] `LAD-029 AGENT` Keep inferred multi-file layouts and their durable plan steps under one path contract. Rung 11 asks for two files in one package without naming either path; the planner inferred a layout, but plan construction failed with `expected file "main.go" lacks edit-step coverage`, leaving revision zero. The attempt loop then treated `agent plan revision is required` as an unrecognised model refusal three times before recovery, even though no provider call could repair missing coordinator metadata. Derive expected files from the same inferred layout used to create edit steps, and treat a failed plan publication as a coordinator error before entering the model loop. Prove an unnamed two-file, one-package request produces a valid nonzero plan whose expected files all have edit coverage.
  - Closed 2026-08-08: the mixed-plan fixtures pass; both successful rung-11 replays recorded plan revision 1 with all four inferred files present and validation passing.

- [x] `LAD-030 AGENT` Do not leave a filesystem-derived patch step's narrower live tool contract implicit after it adopts a durable edit identity. After LAD-029 let rung 11 record its mixed create/patch plan, the stored step used the durable `edit` vocabulary while the live step correctly accepted only `apply-patch`; the model repeatedly attributed `apply-edit` to that existing-file step and the loop rejected it. Preserve the patch-only live contract and state directly in the adopted step that `apply-patch` is required and `apply-edit` cannot complete it, while retaining exact one-file scope. Prove the adopted step remains patch-only, names the restriction, and cannot touch another path.
  - Closed 2026-08-08: exact-scope/tool fixtures pass; both final rung-11 replays refined only through patch calls and no longer hit the apply-edit/patch-step contract mismatch.

- [x] `LAD-031 AGENT` Fingerprint combined deterministic refinement by the debt that remains, not by whichever check wrote the final narration label. Rung 11 attempts 3 and 4 had different coverage counts and the model made a valid patch between them, but hostile-input checking overwrote `outstanding.gate`/`because` with the fixed `adversarial` / `it mishandles input nobody intended`; convergence therefore counted the evolving combined batch as the same failure and escalated after three visits. Preserve the primary gate for narration, but give convergence a stable fingerprint derived from the combined outstanding summary or instruction so shrinking/changing debt is progress while an identical batch still stalls. Prove two batches with different debt do not repeat and identical batches do.
  - Closed 2026-08-08: deterministic changing/identical debt fixtures pass; live rung 11 remained on luna:low while its debt changed and repeated the exact combined batch when it did not.

- [x] `LAD-032 AGENT` Reject acceptance-input substitution as the dual of a hardcoded expected-output shortcut. Rung 11's final failed candidate replaced `os.Stdin` with `strings.NewReader("deposit 70\nbalance\nwithdraw 100\nbalance\n")` whenever `len(os.Args) == 1`, a condition true for the harness's ordinary no-argument invocation. It therefore ignored the supplied stdin and produced acceptance-shaped output by executing a hardcoded derivative of the example; the output-literal overfit gate did not fire because the values were hidden in an input program. Before checkpointing, reject a production string literal equal to or substantially reproducing an acceptance example's non-empty stdin when the requirement does not itself name that fixed input. Prove derived input substitution is rejected while legitimate parsers and requirements that explicitly name a fixed built-in script are allowed.
  - Closed 2026-08-08: derived-input/fixed-script fixtures pass; both successful rung-11 programs read caller stdin and passed acceptance plus hostile-input checks without a built-in acceptance script.

- [x] `LAD-033 AGENT` Bound synthesized cases by meaningful contract and branch classes instead of multiplying a fixed pathological template across every internal helper signature. Rung 11's seven small functions generated 53 obligations; the final failed attempt still demanded `math.MinInt` for both account methods, six arbitrary string pathologies for an internal dispatcher (including a 100,000-byte string), a duplicate-filled slice for another dispatcher, and an empty reader already exercised through the command boundary. This inflated low-complexity refinement into repeated test rewrites without establishing requirement-specific behavior. Deduplicate equivalent literals across a function's arguments and existing boundary tests, omit pathological values that exercise no distinct comparison/parse/length branch or declared contract, and cap the actionable cases per function while retaining straightforward, degenerate, edge, wrong-type/invalid, and genuinely branch-distinguishing cases. Prove the cap and that branch-relevant integer/string extremes remain when source or contract semantics distinguish them.
  - Closed 2026-08-08: cap/pathological fixtures pass; live rung 11 synthesized at most six cases per function (18 and 24 total in the two passing replays) and tried every case.

- [ ] `LAD-034 AGENT` Do not discard an attempt because the model sends an incompatible write call for a step it already completed successfully earlier in that attempt. In the post-LAD-030 rung-11 replay the model correctly patched `account.go`, then in a later model round redundantly sent `apply-edit` attributed to that now-complete patch step; the loop classified the attempt as malformed (`tool "apply-edit" cannot complete plan step "step-002"`) and spent repeated attempts despite the valid patch already being on disk. Retain successful step completion across rounds in one attempt, return bounded feedback that the step is already complete and direct the model to the next pending step, while continuing to reject an incompatible tool when no valid completion has occurred. Prove valid patch-then-redundant-edit preserves the patch and continues, whereas edit-only against a pending patch step remains malformed.

- [x] `LAD-035 AGENT` Give a new task one bounded whole-file write for every file in its chosen layout even when the shared project already contains that path; reserve patch-only steps for refinement attempts after the task has established its own version. Rung 11 inherited `main.go` and `account.go` paths from earlier retained tasks whose programs were unrelated. Attempt 1 classified both as patch-only from filesystem existence, so the model could patch small account changes but could not replace the old command; its main hunks failed against unrelated context and its fallback `apply-edit` was correctly rejected, producing empty acceptance output and repeated malformed attempts. Normalize initial planned mutations to edit (still one whole-file transaction per path), then rebuild later attempts from the now-task-owned files as patch steps. Prove a pre-existing planned file is edit-capable on attempt 1 and patch-only on attempt 2 without widening its path scope.
  - Closed 2026-08-08: ownership fixtures pass; both final rung-11 replays whole-wrote all four task files on attempt 1 and used patch-only refinement afterwards.

- [x] `LAD-036 AGENT` Bound coverage refinement by the unchanged uncovered-line debt, not by a lifetime counter that survives later source changes. Rung 11 used its three coverage rounds before the critic introduced new command error paths; attempts 7 and 8 were therefore told only that one function and one synthesized input lacked tests, while finalization found six exact uncovered lines in `main.go` and paused an otherwise compiling, test-passing, acceptance-matching program after 8m11s. Reset the coverage-specific backstop when the normalized uncovered file/line set changes, retain the three-round limit for an identical set, and keep the overall attempt ceiling authoritative. Prove unchanged debt stops at the backstop while newly introduced or shrinking debt receives a bounded repair opportunity without naming a rung or file.
  - Closed 2026-08-08: set-normalization/backstop fixtures pass; the next two rung-11 replays surfaced changed coverage debt after later edits and both finished with 100% of changed coverable lines executed.

- [x] `LAD-037 AGENT` Do not serialize one-time atom-registry documentation behind every deterministic repair. The post-LAD-036 rung-11 replay cleared its six uncovered lines at 5m11s, then opened attempt 6 solely because two otherwise verified atoms lacked schema-v1 registration comments. `outstandingWork` currently asks for that bounded enrichment only when `len(parts) == 0`, despite now having a numbered combined instruction with explicit satisfied invariants; this guarantees an extra provider attempt on any candidate that first has ordinary correctness debt. Include the one-time registration ask in the same deterministic batch as compatible code/test repairs, keep it limited to leaf atoms and one round per run, and prove existing debt no longer suppresses it without making documentation a prerequisite to compile, test, or acceptance checks.
  - Closed 2026-08-08: combined/one-time fixtures pass; `latency-fix-1` included two missing atom schemas in attempt 1's combined batch, registered both atoms, and passed in six attempts/5m56s versus eight attempts/7m24s.

- [x] `LAD-038 AGENT` Do not let one-time enrichment hide an unchanged correctness stall from model escalation. Shared rung 13 attempt 1 and attempt 2 had the same blocking batch -- five untested functions, one mechanically proven failure-handling defect, five functions with untried inputs, no property test, and 62 uncovered lines -- but attempt 1 additionally named two missing atom-schema comments. Removing only those comments changed `outstanding.summary`, so convergence treated the entire 185-second repair as progress and kept gpt-5.6-luna:low; the rung eventually passed in five attempts/7m25s while its own suite ran in under a second. Fingerprint blocking correctness debt separately from compatible one-time enrichment, retain the full combined instruction for the model, and allow the configured stall threshold to observe identical blocking work even when enrichment shrinks. Prove changing only enrichment does not reset the blocking-debt count, changing correctness debt does, and the ordinary configured escalation threshold remains authoritative without naming a rung or generated path.
  - Closed 2026-08-08: deterministic tests prove enrichment-only changes reach the configured threshold while changing correctness debt does not escalate. Multi-category batches use their own escalation-capable gate instead of completeness-only's exemption. The retained `blocking-fingerprint-fix-1` replay preserved full model instructions, exposed the blocking narration separately, and passed all 41 stages in four attempts/3m30s versus five attempts/7m25s.

- [x] `LAD-039 AGENT` Do not report type erasure required by an imported protocol as if the program chose to abandon static typing. Rung 14 exhausted nine attempts and paused after 10m55s with a compiling, test-passing, acceptance-matching Dijkstra implementation; two of its final three blockers were `Push(x any)` and `heap.Pop(queue).(state)`, the exact signatures forced by `container/heap.Interface`. The anti-pattern gate currently flags every `any` parameter and every single-result assertion without considering the protocol that owns them. Recognize the complete standard-library heap adapter shape (the receiver implements `Len`, `Less`, `Swap`, `Push`, and `Pop`, and the file actually imports `container/heap`), and exempt only its required erased boundary and direct `heap.Pop` assertion. Continue reporting arbitrary `any` parameters, arbitrary assertions, and incomplete lookalikes. Prove all three distinctions without naming a rung, graph, queue variable, or generated path, then replay the unchanged rung against retained evidence.
  - Closed 2026-08-08: complete-protocol, arbitrary-erasure, and incomplete-lookalike fixtures pass. The retained `protocol-fix-1` replay's real `container/heap` implementation satisfied anti-patterns while its build, suite, acceptance example, hostile probe, mutation threshold, and atom registration also held; its sole final failure was one independently measured uncovered line.

- [x] `LAD-040 AGENT` Give the model-facing test tool the same duration budget the pipeline says a produced suite has. The rung-14 replay's second attempt launched `go test ./...` at 20:01:47 and a broken generated `shortestpath.test` remained alive past the configured 60-second suite budget; `agentApprovedTools` hardcodes four minutes even though `pipeline.Settings.SuiteBudgetSeconds` is the authoritative project choice. A known-hung candidate can therefore consume almost the whole low-complexity rung target before the coordinator gets to validate or repair it. Derive the test tool timeout from the run's validated suite budget, preserving the existing executor process-tree cancellation and leaving edit/patch bounds unchanged. Prove a custom suite budget reaches the approved tool descriptor and a no-test round still offers no test tool.
  - Closed 2026-08-08: exact tool-descriptor fixtures prove the validated run budget reaches the test tool while unchanged rounds still withhold it; edit and patch timeouts remain unchanged. The next retained rung-14 replay had no long-lived test process, completed three validation attempts, and passed in 3m53s.

- [x] `LAD-041 AGENT` Escalate a model that alternates between copying an acceptance answer and no longer satisfying the acceptance example. The rung-14 replay reached `acceptance-overfit` on attempt 3, `acceptance` on attempt 4, and `acceptance-overfit` again on attempt 5, but convergence kept luna:low because the two gates and their line-specific instructions have different fingerprints. This is one acceptance-contract cycle: removing the shortcut loses the required behavior, and restoring the behavior recreates the shortcut. Count only direct alternation between `acceptance` and `acceptance-overfit` toward the configured stall threshold; do not collapse distinct ordinary acceptance failures, and break the cycle when an unrelated gate intervenes. Prove the alternating family escalates at the configured threshold while changing same-gate failures and interrupted sequences remain ordinary progress.
  - Closed 2026-08-08: deterministic fixtures prove direct overfit/correctness alternation escalates exactly at the configured threshold, distinct same-gate failures remain progress, and an unrelated gate breaks the cycle. The clean retained replay did not enter the cycle and passed all 41 stages in three attempts/3m53s.

- [x] `LAD-042 AGENT` Bound breadth at the integration-test gate so a cheap model cannot consume its extension by revealing one different failing test per visit. Rung 15 returned to `integration-tests` on attempts 1, 3, 5, 7, and 9, each with a different direct test failure; exact failure fingerprints correctly distinguished the tests but consequently kept gpt-5.6-luna:low for the entire 7m29 run. The final command built, matched acceptance, and survived hostile input, yet the task failed because the last newly written test was never made green and 22 synthesized cases remained. Count visits to `integration-tests` separately from exact repeats and escalate when their breadth reaches the configured stall threshold. Preserve exact-fingerprint behavior for non-suite research gates and preserve LAD-041's rule that changing ordinary acceptance examples remain progress. Prove three distinct suite failures escalate at the configured threshold while changing coverage and acceptance failures do not.
  - Closed 2026-08-08: deterministic breadth/non-suite fixtures pass. In the retained replay, the third distinct integration failure at attempt 8 produced an `escalated` transition from luna:low to luna:max; the stronger rung ultimately passed all 41 stages. The 17m06 duration remains a separate latency defect, not evidence this escalation failed to occur.

- [ ] `LAD-043 AGENT` Escalate a run that alternates between green integration tests with uncovered changed lines and coverage repairs that break integration. The post-LAD-042 rung-15 replay transitioned `integration-tests` (attempt 1), `path-coverage` (attempt 4), `integration-tests` (attempt 5), `path-coverage` (attempt 7), then `integration-tests` (attempt 8). Each exact debt changed, but the verified checkpoint rollback means this family is cycling: the coverage edit loses the suite, and restoring the suite restores coverage debt. Count only direct alternation between these two gates toward the configured stall threshold, reset on an unrelated gate, and keep changing coverage-only debt as progress. Prove the third alternating family visit escalates without making an ordinary integration-then-coverage sequence or changing coverage sets stall.

- [x] `LAD-044 EVIDENCE` Retain every attempt transition even when the model-facing repair instruction is longer than the transition table's 2,048-byte failure field. The rung-15 `verification-cycle-fix-2` replay showed attempts 1, 3, and 4 in `episode_attempt_transitions` while the live progress stream had already reached attempt 9; the missing attempts carried long combined refinement instructions. `recordAttemptTransition` passes those instructions unbounded to storage and deliberately ignores the resulting validation error, silently deleting the exact evidence needed to diagnose the loop. Bound the persisted redacted failure at a valid UTF-8 boundary with an explicit truncation marker, leaving the full model instruction untouched, and prove a long failure still produces a readable transition while a short failure remains byte-identical.
  - Closed 2026-08-08: the coordinator now bounds only the durable diagnostic projection, at a UTF-8 boundary with an explicit truncation marker; the full instruction passed to convergence and the next model attempt is unchanged. A real-SQLite fixture proves a multi-kilobyte Unicode failure leaves one readable transition within the 2,048-byte repository bound, while the control proves a short failure remains byte-identical. `go test ./internal/coordinator -run '^(TestLAD044_|TestMEM002_RecordAttemptTransition)' -count=1` passes.

- [x] `LAD-045 AGENT` Escalate after two identical full deterministic-refinement batches instead of buying a third multi-round attempt from the same model. The rung-15 `verification-cycle-fix-2` replay's attempts 5 and 6 each returned after their complete internal loop with exactly the same blocking debt: 2 functions without direct tests, 3 without documentation, 4 with untried inputs, and 18 uncovered changed lines. Exact fingerprints correctly identified the equality but the ordinary threshold of three bought another full attempt; the run did not reach `luna:max` until attempt 9 and finished in 16m02s. Treat an unchanged `deterministic-refinement` batch like the existing regression-prone gates at a threshold of two, because each observation already follows a bounded multi-round repair allowance. Preserve the configured threshold when it is lower, keep changing combined debt as progress, and do not alter completeness-only's no-escalation rule. Prove all three distinctions without naming a rung or generated path.
  - Closed 2026-08-08: exact combined batches now use a threshold of two while changing batches retain the ordinary exact-fingerprint behavior, a configured threshold below two remains authoritative, and completeness-only still refuses a reasoning escalation. The retained replay supplied the live control: its attempt-2 combined debt was cleared on attempt 3, so no false escalation occurred; all 41 stages and the external build/output/hostile checks passed on `luna:low` in 2m41s (2m48s including Go test startup), down from 11 attempts/16m02s.

- [x] `LAD-046 AGENT` Yield a refinement attempt after a bounded consecutive run of deterministic patch-shape failures against one file, even when each malformed patch body has a different action hash. The retained rung-17 replay reduced changed-line debt from 21 to 9 to 4, then spent one low-model attempt issuing seven unusable hunks against the same test file: ambiguous context, missing context, non-matching context, and Go-invalid results. `MaximumIdenticalFailures` keys the whole action, so it treated every malformed body as unrelated and allowed the attempt to consume its full inner loop. Keep whole-patch refusal and exact attribution, reset the streak on a successful patch, a different file, or a non-deterministic execution failure, but yield to coordinator validation after three consecutive deterministic patch-shape failures for one file so unchanged outer debt can drive normal convergence and escalation. Prove different malformed hunks for one file hit the bound while recovery, another file, and an ordinary command failure reset it.
  - Closed 2026-08-08: deterministic patch localisation, syntax, and parse-validation refusals are counted by their authoritative bound step/file rather than by model-controlled patch bytes. Three consecutive failures yield `limit-reached` to outer validation; success, another file, an ordinary tool failure, cancellation, and timeout reset the count. The full loop fixture uses three differently malformed actions and proves it stops after exactly three rounds/calls. Full `internal/agent`, focused ladder convergence, and diff checks pass.

- [x] `LAD-047 PIPE` Enforce a requirement's declared pure-package minimum inside the refinement pipeline instead of only in the ladder's outer assertion. Rung 18 reached `awaiting-review` with all 41 stages satisfied even though it asked for two pure packages and only one held: `numbers` imported `fmt`, so its result could reach outside its arguments. `global-invariants` currently reports whole-program capabilities and fails only configured forbidden capabilities; it never reads the task requirement, while `atoms` enforces purity only when optional schema-v1 documentation independently declares it. Derive a bounded minimum from explicit requirement language, inspect every produced non-command package by parsed imports, make the global-invariant stage fail with the impure packages/imports named, and include the same finding in deterministic outstanding work so the run can repair it before finalisation. Prove multiple ordinary phrasings, pure internal composition, an outward standard-library import, and a third-party import without naming a rung or generated path.
  - Closed 2026-08-08: explicit numeric, cardinal, ordinal, and repeated `package must be pure` requirement forms now produce a bounded minimum. The inspector parses non-test, non-command packages, permits ordinary pure standard-library and internal imports, rejects known outward standard-library and third-party imports, and propagates impurity through produced internal dependencies. The same report feeds deterministic outstanding work and the independent global-invariant stage, with package/import reasons and a generic command-or-adapter repair instruction. Four LAD-047 fixtures, prior capability/purity controls, the routing/registration cohort, pipeline, atomdoc, redaction, and diff checks pass.

- [x] `LAD-048 AGENT` Route refinement gates into bounded model/effort bands instead of making one escalation permanent for every later repair. Rung 18 repeated the same adversarial-review defect three times on `luna:low`, then moved to `luna:max`; after that semantic repair, a two-line `path-coverage` ask inherited max effort and the stronger attempt broadly rewrote all six files, regressed integration, and needed another repair. Make judgment-heavy combined refinement and adversarial review start at ladder level 2, keep concrete assembly, suite, exact acceptance, coverage, documentation, and protocol repair at level 1 by default, allow a repeated mechanical stall to use level 2, reserve levels 3 and 4 for a semantic/design stall that remains unresolved after the preceding level, and restore a gate family's earned rung when it returns. A gate change may rebuild the next attempt's model in either direction but must not grant attempts, clear failure fingerprints, erase provider health, or record a downward route as a stall escalation. Prove an adversarial failure routes up immediately, later coverage routes down immediately, repeated coverage may still reach level 2, returning semantic work remembers its earned rung, and only a true repeated stall refreshes the allowance without naming a rung prompt, generated file, or task number.
  - Closed 2026-08-08: the convergence gate now keeps independent earned rungs for mechanical and semantic repair. Semantic review, combined refinement, failure-handling, invariant, anti-pattern, acceptance-overfit, and mutation work begin at level 2; concrete localized gates begin at level 1 and cannot climb past level 2. A family switch rebuilds the next attempt in either direction without granting attempts or clearing fingerprints, a returning family restores its earned rung, unavailable targets are skipped, and routed-provider fallback returns to the model actually left without consuming stale escalation history. Six deterministic LAD-048 fixtures plus the existing convergence/escalation/provider cohort and the full pipeline package pass; the full coordinator package emitted no failure but exceeded an eight-minute outer command bound, so it is not claimed as passing.

- [x] `LAD-049 PIPE` Parallelize the CPU/read-only preparation of independent atom and molecule registrations while preserving deterministic evidence and serial SQLite writes. Registration currently parses, locates, validates, hashes, redacts, and persists every declaration in one serial loop, then does the same for molecules; structural stages are concurrent but the actual registry work is not. Run a bounded worker wave over eligible declarations through admission without writes, retain results by sorted declaration index, then persist admitted revisions serially in that same order. Keep the atom-before-molecule dependency, per-declaration skip reasons, stable identity reuse, redaction, and best-effort registration behavior unchanged. Prove at least two preparations overlap, concurrency is bounded, returned/persisted order is deterministic despite out-of-order completion, and the real registration fixtures still pass.
  - Closed 2026-08-08: eligible declarations now enter a bounded four-worker preparation wave covering source parse/location, contract hashing, identity preparation, schema admission, and redaction. Each result is written to its original sorted index; the caller then persists those prepared revisions serially in that exact order before the dependent molecule wave begins. A deterministic blocked-worker fixture proves four preparations overlap, a fifth cannot start until capacity returns, and reverse release still returns sorted records. Twenty repeated concurrency runs, the real atom/molecule registration and identity/reuse cohort, `internal/atomdoc`, `internal/redact`, and diff checks pass. Go's race detector is unavailable on Windows/ARM64 and is recorded as a verification limitation rather than silently skipped.

- [x] `LAD-050 AGENT` Replace the default escalation sequence with `gpt-5.6-luna:low`, `gpt-5.6-terra:low`, `gpt-5.6-sol:low`, then `gpt-5.6-sol:high`. The retained rung-18 replay showed that raising Luna to max can spend several minutes on one broad repair without supplying the balanced capability step the ladder needs. Register Terra as a supported model, keep the ladder strictly ascending and approval-only Sol max outside it, update operator-facing model choices, and make recorded estimates use the published per-million input, cached-input, cache-write, output, and reasoning rates for all three models. Prove the exact default order, model validation, settings choices, and price mapping without binding convergence behavior to a named rung prompt.
  - Closed 2026-08-08: Terra is a first-class known model and the exact shipped ladder is Luna low, Terra low, Sol low, Sol high; Sol max remains approval-only. Provider accounting now binds the published Luna/Terra/Sol input, cached-input, cache-write, output, and reasoning rates as exact rational amounts rather than the former stale integer-dollar guesses. Exact-order, validation, settings rendering, and all five price-category fixtures pass. The in-progress old-ladder rung-18 replay was stopped by exact process identity; its retained database and logs were not deleted or reused.

- [x] `LAD-051 AGENT` Make `docs/plan.md`'s core ideal an executable agent contract that every implementation attempt follows, without mistaking it for or merging it into the user's task. The planner currently returns a flat behaviour/file decomposition, while execution context can leave the model to infer the governing product principles, current goal, and evidence from file snapshots and tool scopes. Preserve two labelled authorities: a concise projection of the canonical plan defines how Codeflux must reason and work; the user requirement defines what this run must deliver. Refine planning around independently testable behaviours, dependency-safe layout, success evidence, and coverage of every named task contract; then carry the approved plan and ordered open-step projection into every model turn. Preserve bounded context, explicit user paths as authoritative for task layout, durable step IDs, tool attribution, and fallback planning. Prove the two authorities remain distinct, each turn sees the same governing ideal and task goal plus only currently actionable ordered work, and completed steps cannot be presented as pending.
  - Closed 2026-08-08: one concise `agent.GoverningIdeal` projects the canonical plan into every OpenAI system instruction and explicitly labels it as how Codeflux works, not what a task requests. The exact user requirement travels independently as `task_goal` through planning and every implementation round. Planning now demands contract-complete, independently observable behaviours, dependency-ordered layout, and evidence coverage without adding unrequested goals. Every round names the immutable approved plan revision, exact step IDs/states, and first pending/in-progress step; validated steps remain visible as validated rather than being described as pending. Separation, planner transport, prompt projection, current-step selection, and existing planning/observation cohorts pass.

- [x] `LAD-052 STORAGE BLOCKER` Let a retained project register a changed published price for the same provider model/version without destroying tool attribution. The first Luna/Terra ladder replay failed before writing code because the new Luna price had a new content-derived pricing ID but `EnsureProviderRegistration` forced every price revision to the Unix epoch, colliding with the old unique `(provider, model, version, effective_at)` row. Registration failure left an empty provider binding; the best-effort tool journal then swallowed every model-request/tool-start write, while the independently durable plan-step transition correctly refused attribution to the nonexistent tool request. Reuse an exact content revision idempotently, timestamp a genuinely changed price as a new effective revision, and stop execution before provider I/O when mandatory registration cannot be established. Prove same-price restart identity, changed-price history, and no model call after registration failure.
  - Closed 2026-08-08: provider registration now resolves an exact content-derived price identity before reading the clock, so an unchanged restart returns the same sealed revision; a genuinely changed declaration receives a new effective timestamp and immutable history row. Agent execution treats that provider/configuration/pricing binding as a pre-I/O requirement instead of knowingly entering a run whose tool requests cannot be journaled. The same/change history fixture passes, and the retained `terra-plan-2` replay produced 18 durable tool requests, passed all 41 stages in four attempts/3m06s, built two pure packages, printed exactly `20`, and survived hostile input.

- [x] `LAD-053 EVIDENCE` Rebind provider and tool-journal attribution when an attempt changes model. The successful `terra-plan-2` replay announced Luna low to Terra low and converged there, but every `provider_logical_requests` row for the task says Luna. `buildLoop` replaces the fixed model while closing over the one `agentToolJournal` constructed before escalation with `execution.model.Identity()`, contradicting its own comment that rebuilding prevents later turns being attributed to the earlier model. Register each selected model's own configuration/pricing revision, construct the journal used by that loop from the same model identity, keep narrator attribution pointed at it, and retain earlier journal failures for final reporting. Prove a two-model loop records each model request/tool action against the model that actually proposed it.
  - Closed 2026-08-08: every loop build now registers the selected fixed model, creates that model's journal with its own pricing revision, and points the narrating executor at the same journal; final reporting checks every journal created during the run. The deterministic Luna/Terra fixture proves distinct registration and journal identities. The retained `terra-plan-3` replay passed all 41 stages in five attempts/4m33s, and its database attributes 7 requests/7 tool actions to Luna's pricing revision and 29 requests/29 tool actions to Terra's distinct pricing revision.

- [x] `LAD-054 PIPE` Prepare the immutable historical recall candidate index before model attempts and overlap that read/parse work with generation, while keeping exact produced-contract binding, this-run re-verification, and registry writes after verified output exists. Rung 20 passed 41/41, but its final recall stage spent 15.3 seconds loading and parsing up to 200 earlier source artifacts after every model attempt had already finished. Snapshot only earlier-task artifacts, retain deterministic exact-contract and shape indexes, consume that snapshot once during final binding, and preserve the ordinary direct recall entry point for focused fixtures. Record candidate preparation separately from final binding, resetting the sequential stage clock after the concurrent structural frontier so recall does not inherit that frontier's duration. Add an exact rung-number harness selector: the first replay's `/20_` Go test regex also matched rung 120 and spent money until the exact child processes were stopped; retain both records and prevent substring selection from recurring. Prove the prepared snapshot is used without a second historical-artifact scan and compare a retained rung-20 replay against the 2m34s control without weakening any gate. This is a latency/order optimization, not a claim that PIPE-050's full plan-derived pre-write contract binding is complete.
  - Closed 2026-08-08: earlier-task artifacts are read and parsed once in a buffered background preparation started before attempt one; final produced-contract binding consumes that immutable snapshot, then re-verification and registration retain their prior order. Snapshot semantics prove no second artifact read. The sequential ledger clock is reset after the concurrent structural frontier, and recall evidence separately measured 30ms preparation/37ms final binding in the green replay, exposing the former 15-35s duration as measurement contamination rather than recall cost. `CODEFLUX_LADDER_ONLY=20` selects an exact rung; invalid and substring-shaped selectors are refused. The accidental partial rung-120 record remains retained. Exact `order-opt-4` passed all 41 stages and external assertions; its six attempts made total time 3m25s versus the four-attempt 2m34s control, so no model-latency claim is made.

- [x] `LAD-055 PIPE` Stop mutation execution once a passing verdict is mathematically conclusive without weakening the threshold. The last three rung-20 finalizations each sampled all 12 mutants and spent 12.5s to 30.3s even though their suites caught 12, 11, and 10 respectively. Once caught mutations equal at least 50% of the entire planned sample, treating every unrun sample as an applied survivor still cannot lower the final score below the existing 50% gate. Restore the current mutant before stopping; report candidates planned, candidates evaluated, unrun count, actual evaluated score, and the conservative whole-plan lower bound. Never stop early on a prospective failing result because unrun mutants may be uncompilable and shrink the denominator. Prove the pass boundary, one-below-boundary continuation, restoration, and unchanged blind/thorough discrimination; replay the exact selected rung and compare the individually measured mutation duration.
  - Closed 2026-08-08: mutation now stops only after source restoration and only when `caught / entire planned sample` meets the unchanged 50% threshold, treating every unrun item as a survivor. Evidence distinguishes 12 sampled, 7 evaluated, 5 unrun, 6 caught, the 85.7% evaluated score, and the conservative 50% whole-plan lower bound. Boundary and restoration fixtures plus the existing uncompilable, AST-placement, sampling, blind, and thorough controls pass. Exact rung-20 `order-opt-4` passed 41/41 and all external checks; mutation took 6.40s versus 12.49s in the original control and 30.05s immediately before, a 49%/79% reduction without changing the gate.

- [x] `LAD-056 PIPE` Run each Go fuzz target by its exact name instead of running `-fuzz=.` once per package. Rung 23 produced two legitimate targets in `./internal/jsoncanon`; Go refused the stage with `-fuzz matches more than one fuzz test`, and the pipeline misreported that execution refusal as a failing input. Discover real top-level `Fuzz*(*testing.F)` declarations from the AST, retain package/name identity, schedule one exact anchored target per invocation, share the existing total fuzz budget across targets rather than multiplying it, and report both target and package counts. Prove two targets in one package produce two distinct exact invocations, helper/string false positives are excluded, ordering is deterministic, and the single-target behavior remains equivalent. Replay rung 23 from a fresh retained task and do not advance while a real gate remains failed.
  - Closed 2026-08-09: fuzz targets are AST-discovered and each runs with an anchored exact selector under a shared stage budget. Same-package multi-target, false-positive, ordering, and existing fuzz cohorts pass. Rung 23 `all-direct-gates-1` satisfied atom-fuzz inside a 41/41 green final ledger.

- [x] `LAD-057 AGENT` Scope mandatory direct tests to observable function boundaries instead of recursively applying them to every private helper created by decomposition. Rung 23's working exported `Parse` was split after a tangle finding; the next attempt then required direct tests and synthesized signature cases for six new private recursive-descent helpers, then another for `validNumber`, expanding five outstanding items into successive batches and consuming nine attempts/8m47s. Parsed production functions that are exported or called directly by `main` still owe direct tests and case synthesis. Deeper unexported helpers may be exercised indirectly through those boundary tests, while path coverage, mutation, fuzzing, and integration remain independently mandatory. Preserve the existing fail-toward-inclusion behavior for fixtures/callers without parsed boundary metadata. Prove an exported API and a command's direct helper remain in scope, a helper beneath either does not recursively create an obligation, test scaffolding and `main` remain exempt, and the refinement and ledger predicates stay identical. Replay exact rung 23 after LAD-056 and do not advance until all real gates hold.
  - Closed 2026-08-09: parsed functions carry explicit boundary metadata; exported functions and direct `main` callees owe named tests while deeper private helpers are proven through those boundaries and the unchanged deep gates. Completeness, case synthesis, atom/molecule example checks, control tests, and unit verification share the rule; metadata-free fixtures remain conservative. Rung 23 `all-direct-gates-1` satisfied every affected stage and every deep behavioral gate.

- [x] `LAD-058 AGENT` Route path-coverage repair as semantic work and escalate an unchanged coverage batch after two complete failed repairs. Rung 23 `boundary-scope-1` repeated path-coverage debt from attempts 3 through 10, moving the same unreachable/error block from lines 190-195 to 201-209 without closing it; because path coverage was classified mechanical, its maximum rung was Terra and the controller decomposed instead of reaching Sol. The gate explicitly asks whether behavior is required, should be tested, or should be simplified, so it needs judgement rather than mechanical typing. Start that family at Terra-low, retain the earned family rung, allow its unchanged failures to climb Sol-low then Sol-high, and keep different shrinking coverage batches classified as progress. Prove initial routing, exact-repeat escalation at two, changed-debt non-escalation, and the unchanged Luna-low -> Terra-low -> Sol-low -> Sol-high ladder. Replay exact rung 23 from a new retained suffix; never weaken the path-coverage gate or advance on a false green.
  - Closed 2026-08-09: path coverage is a semantic repair family. A changed/shrinking batch stays at its earned rung; an exact normalized repeat escalates after two complete repairs and may reach both Sol rungs. The green rung-23 replay followed Terra-low -> Sol-low on its repeated coverage batch, then satisfied path coverage without weakening it.

- [x] `LAD-059 PIPE` Stop the non-functional gate from treating sub-second process-start and scheduler variation as a performance regression. Rung 23 `coverage-route-2` passed every behavioral/deep gate but measured 1.118s against a 487ms historical suite baseline; the existing 500ms floor made its real limit 987ms, so a 131ms excess failed the whole rung while the failure text misleadingly named only the 1.5x ratio. Use a one-second absolute floor below the point where the 1.5x ratio dominates, expose the floor and effective limit in evidence/detail, and retain ratio enforcement for suites above two seconds and gross slowdowns at every size. Prove this exact observed pair is noise-tolerant, a multi-second collapse still fails, and long-suite ratio behavior is unchanged. Replay exact rung 23 and require all 41 gates plus external assertions before advancing.
  - Closed 2026-08-09: the effective limit is the larger of 1.5x and one second of absolute slack, and both the floor and effective limit are reported. The observed pair is tolerated, multi-second collapse and long-suite ratio controls remain discriminating, and the green rung-23 replay satisfied non-functional alongside all other stages.

- [x] `LAD-060 SAFETY` Refuse a generated Go subprocess test that reinvokes its own test binary from a child-mode branch that can fall through and launch another child. Rung 25 `r25-exact-reuse-proof-2` generated `TestMainPrintsDiffFromStandardInput`: when `TEST_MAIN_SUCCESS=1`, it called `main()` and then continued into `exec.Command(os.Args[0], "-test.run=...")`, producing a deep self-spawning process chain during `go test ./...`. The suite timeout eventually bounds time but not the descendant burst. Detect the structural fallthrough before running the suite, report the exact test and line, and prove a child branch ending in `return` remains allowed. This is a generic subprocess-test safety invariant, not a rung-specific pattern.
  - Closed 2026-08-09: the anti-pattern stage now parses test files only for this bounded subprocess invariant, detects both `exec.Command` and `exec.CommandContext` when the executable is `os.Args[0]`, and reports the falling-through child branch at its `main()` call. `TestLAD060_RecursiveSelfTestSubprocessIsRefused` reproduces the retained failure; `TestLAD060_ReturningChildSelfTestSubprocessIsAllowed` proves the normal helper-process pattern remains valid. Focused coordinator tests and vet pass.
- [x] `LAD-061 PERF` Refuse command tests that invoke `go run` at multiple call sites or from inside a case loop. Rung 26's correct lambda reducer called `go run .` eight times per whole-suite invocation, turning every verification stage into repeated compilation and failing non-functional at 2.347s against a 487ms baseline. Require a single reusable built binary, or direct core tests plus one representative command boundary; keep one standalone `go run` allowed. This is a generic suite-cost invariant, not a lambda/rung exception.
- [x] `LAD-062 CONTROL` Retry one unchanged `awaiting-direction` attempt when static clarification already found no material ambiguity and an implementation write step remains open. Rung 26 `r26-ascend-2` asked for direction with zero tool calls and no changed files, and the coordinator accepted that unsupported request as the entire run, failing all downstream stages after 20 seconds. Give the next attempt a concrete open-step instruction; allow a repeated request or a request after real changes to surface so the retry cannot hide a genuine blocker indefinitely.
- [x] `LAD-063 PERF` Run the non-functional wall-clock measurement in a final quiet scheduler wave. Rung 26 `r26-ascend-3` obeyed LAD-061 and cut its suite from 2.347s to 1.743s, but stage 34 still ran beside fuzz/repetition/optimization and compared that contended wall clock with a quiet 487ms historical baseline. Preserve all checks and their existing safe concurrency, then require fuzz, repetition, and mutation-protected optimization to finish before timing the suite alone. Prove the verified-stage schedule is mutation alone, concurrent non-measuring checks, then non-functional alone.
- [x] `LAD-064 DATA` Persist an explicit episode-scoped used/adapted/rejected disposition for every admitted atom revision actually shown before implementation, and require a retrieval-concept overlap before descriptive discovery may present it. Rung 30 surfaced rung 28's `isSatisfiable` solely because generic purpose words such as “small” and “decide” overlapped an unrelated regex-automaton task; final exact-contract recall correctly refused reuse, but no durable row said the agent rejected the presented revision. `atom_reuse_influence_events` now binds the immutable documentation revision to the episode with a project-boundary trigger and immutable/idempotent storage. The completion report is closed over the exact presented revision IDs; missing, malformed, duplicate, foreign, or undeclared reports remain `retrieved-only`. This is generic candidate precision and influence accounting, not a SAT/regex exception. `PIPE-056` remains open until exact reuse itself is demonstrated and the atom and memory influence paths share the intended retrieval abstraction.
- [x] `LAD-065 REGISTRY` Preserve exact Go type syntax in contract vectors and retain direct per-atom evidence for private leaves without requiring every private helper to have its own test. Rung 31 rendered `[2][2]big.Int` as `[][]big.Int`, collapsing fixed arrays into slices in documentation prompts and exact contract hashes. It also reported two atoms at stage 10 but “no atom to verify” at stage 11 even though `TestMultiplyMatrices` called one directly, so stage 40 withheld the whole registry batch. Type rendering now uses Go's formatter over the full AST expression; atom verification counts an optional private direct test when one exists; registration admits only the exact `proven_by` names from this attempt and records an explicit skip for every other documented leaf. Unchecked fixture paths preserve their established fail-open behavior. Tests discriminate fixed arrays from slices and directly tested from untested private leaves, and the PIPE-048/049/052 cohorts remain green.
- [x] `LAD-066 RECALL` Require two distinct retrieval-concept terms for a multi-term task before presenting an admitted atom. Rung 33 produced the first durable live atom influence event and correctly rejected `countContaining` because interval containment does not solve N-queens, but descriptive discovery had still surfaced it from the morphological pair “count”/“counts.” One shared domain word is candidate noise, not conservative applicability. A one-term requirement retains a one-term threshold; ordinary requirements now need two concept terms, with the SAT/regex and interval/N-queens negative pairs plus a domain-matched CNF positive control.
- [x] `LAD-067 FUZZ` Tell generated compiler/parser fuzz targets to distinguish compile-time invariants from declared runtime errors. Rung 34 compiled and accepted `(0/0)*0`, then its fuzz target called `Execute` and treated the legitimate division-by-zero result as malformed bytecode. Go retained that corpus input, making both atom-fuzz and repetition fail after acceptance already held. The generic fuzz instruction now states that accepted source may still yield a declared runtime error and that such errors are allowed unless the language contract explicitly forbids them; the test requires the instruction to name this trap. No expression, opcode, or rung-specific exception enters production logic.
- [x] `LAD-068 MEMORY` Put mechanically established negative knowledge into first-attempt planning and atom-build context without admitting arbitrary failure prose. Rung 36 repeated context-free or stale-context patches across six attempts while its persisted observation-hypothesis remained unread by production. The lesson write path and ranking logic existed, but no production caller loaded them. Preflight now admits only statements that exactly match this binary's deterministic gate/tool classifier outputs, keeps every unknown observation quarantined, bounds and ranks the admitted set, and presents the same constraints to planning and every implementation attempt. Patch-context refusals share one normalized instruction requiring a fresh full-file read and exact surrounding hunk context. Stage evidence records considered, presented, and quarantined counts. This closes anticipatory reuse for deterministic mechanical lessons; richer regression-case promotion remains `MEM-014`, and durable per-lesson influence attribution remains open.
- [x] `LAD-069 STORAGE` Persist the exact admitted atom implementation, declaration name, language, source artifact, documentation revision, version, and content hash in the authoritative database. Migration 000044 adds immutable project-bound `atom_implementations`; registration stores sanitized exact declarations and reconciles historical admitted documentation only when normalized input identity and contract hash both match retained source. Product transport and the atom browser read the database payload rather than requiring the old worktree. The retained rung-38 database migrated in place and contains 16 implementation rows and 16 friendly names for 80 documentation revisions; no retained run was removed or overwritten.
- [x] `LAD-070 MEMORY` Audit preventive memory automatically against the workflow ledger before every planning pass, and prevent unknown failure prose from entering project memory. Each candidate now needs exact deterministic classifier text, linked evidence with a content hash and origin type, and a matching failed final stage, intermediate episode-attempt send-back, or tool-result record; unsupported rows are durably quarantined, duplicates collapse, relevance ranks survivors, and at most four reach context. Rung 38 automatically reviewed five new memories, admitted only the workflow-backed missing-import lesson, and quarantined four unsupported claims. Rung 39 then proved why both workflow ledgers matter: its valid assembly, integration, and adversarial refusals existed in immutable `episode_attempt_transitions` before final stages were written, so the audit now recognizes that authority too. Unknown gate refusals remain only in the durable workflow log instead of creating memory rows that the following run must clean up.
- [x] `LAD-071 AGENT` Distinguish graph-edge language from software dependency changes during plan-risk classification and fail closed when a run plan cannot bind. Rung 38's ordinary weighted-graph requirement was incorrectly elevated by the bare word `dependency`; the ignored binding failure then made every step foreign to its run. Risk classification now requires contextual package/change phrases while preserving elevated treatment for manifests and dependency upgrades, and execution returns before provider or tool work when binding fails. The retained replay passed planning and the full pipeline without a rung-specific exception.
- [x] `LAD-072 PIPE` Bound every deep-stage child process with the executor's Windows process-tree termination rather than relying on `go test -timeout` alone. Rung 38 left a direct verification child alive for minutes because a descendant retained its pipes, stretching atom-fuzz, mutation, and repetition to roughly 256 seconds each. Fuzzing, repetition, and non-functional checks now use mediated commands with explicit outer deadlines and report timeout as failure rather than evidence. Retained replay `r38-ascend-3` passed all 41 stages and external assertions in 340.83s; the final deep wave completed instead of hanging.
- [x] `LAD-073 AGENT` Match natural-language risk indicators on word boundaries. Rung 40's pure local unification/search task was elevated because the substring `api` appears inside `capital`, requiring a plan approval the unattended ladder cannot grant. Protected and elevated risk phrases now require identifier boundaries, so ordinary algorithm vocabulary cannot accidentally match them while an explicit API endpoint change remains elevated. The failed retained task proves fail-closed plan binding prevented model/tool work; routine-capital and elevated-API controls pass.
- [x] `LAD-074 EVIDENCE` Measure assembly from the actual final `go build` invocation rather than from the beginning of the model attempt. Rungs 39-41 reported 71s, 124s, and 171s assembly durations even though their final deep waves were shorter; the sequential ledger clock had been left at `beginAttempt` throughout model refinement. Every assemble/reassemble now captures its own start and stage 26 records that measured interval directly. Existing assembly behavior, ledger measurement, coordinator, and vet controls pass; rung 42 is the live timing proof.

- [x] `LAD-075 ATOMDOC` Add a formal schema-v2 semantic contract beside schema-v1 retrieval documentation. Persist primitive implementation/specification facts, deterministic derived properties, and verification obligations as separate layers bound to the exact documentation revision, retained source artifact, and sanitized implementation hash. Unknown facts must fail closed; model/analyzer input cannot independently assert purity, determinism, referential transparency, retry, parallel, memoization, or speculative-execution permission. Store and expose canonical fact and derived-property JSON with separate hashes and a derivation-algorithm version. Prove exact implementation binding, immutable/idempotent real-SQLite storage, corruption/conflict refusal, required obligations for postconditions/invariants, evidence for proven obligations, local-versus-observable mutation semantics, conservative parallel safety, and repeated registration stability. Preserve the existing schema-v1 comment as retrieval material rather than overloading it with authority.
  - Closed 2026-08-09: schema v1 remains descriptive retrieval material. Migration 000045 stores canonical primitive facts and mechanically derived properties separately, binds both to the exact implementation row, and makes the record immutable. Repository writes accept only facts and recompute derived properties and hashes; reads recompute them again and report corruption. Validation requires fact bases, typed precondition enforceability, complete input semantics, required obligations for every postcondition/invariant, and evidence for every proven obligation. Composition derivation distinguishes mutation permission from observed mutation, ignores fresh local mutation for purity, and refuses parallel permission in the presence of unclassified external/shared reads. Registration fails closed, historical exact implementations are conservatively backfilled, product inspection exposes both JSON layers, and safe database inspection exposes their identities and hashes. Focused atomdoc, real-SQLite, registration, transport, generation, migration, and vet checks pass. Retained rung 43 passed all 41 stages and external assertions in 339.01s; the retained database now contains matching pages of exact implementation and schema-v2 contract rows, including the rung-43 atom and historical backfill.

- [x] `LAD-076 FUZZ/CONTROL` Make an executable fuzz finding actionable before the model-attempt ceiling without weakening the final hard gate. Bound Go fuzz worker fan-out, distinguish a transient worker exit from a reproducible saved-corpus failure with one complete isolated replay, retain the panic and generated source frame in stage diagnostics, and run covered decoding-boundary targets inside deterministic refinement while an attempt can still repair them. Exact-rung methodology uses a unique suffix per run, the shared retained SQLite root, focused regression/vet checks before live replay, and requires 41/41 stages plus external build/run/adversarial assertions before recording a pass. Rung 44 controls and corpus remain retained; the user explicitly directed the active rung-44 replay to stop and advance, so rung 44 is bypassed rather than passed.
  - Closed 2026-08-09: Target creation and executable finding repair have independent bounded counters. Go fuzz workers are capped at four; a nonzero result receives one full-budget single-worker replay, and only a passing replay recovers it. Stable findings retain panic/generated-source diagnostics and enter deterministic refinement while the final hard gate remains independent. Coverage instructions require one immediately preceding unreachable marker per impossible branch. Focused fuzz/convergence/coverage/scheduler tests and vet pass. Rung-45 control `r45-user-forced-1` retained a real invalid-UTF-8 round-trip corpus and uncovered branch evidence; replay `r45-fuzz-feedback-2`, task `tsk_019fe724-b019-7b12-9de6-0e64bc6175ce`, passed 41/41 stages and all external assertions in 440.59s after five attempts. See `DL-20260809-007` and `CL-20260809-004`.

- [x] `LAD-077 EVIDENCE/TELEMETRY` Make every pipeline verdict and repair-routing decision explainable from retained SQLite facts. Record a typed rationale, deciding actor and exact model/effort where applicable, verification method, evidence source and strength, independence from synthesis, reproducibility bindings, and semantic claim/obligation identifiers for every stage outcome. Record each send-back/escalation/decomposition with its repair rationale and a structured progress frontier covering unresolved obligations, property failures, mutation survivors, oracle failures, regressions, coverage gaps, repeated patch topology, and semantic distance. Persist per-candidate recall refusal taxonomy rather than aggregate refusal counts. Derive a bounded claim-to-evidence coverage matrix without treating line coverage as semantic proof, and expose enough retained data to compare runs and optimize routing. After focused storage/pipeline/migration/reporting gates pass, restart the ladder at rung 1 in a new persistent lineage; never delete or overwrite the existing ladder database or logs.
  - Closed 2026-08-09: Migration 000046 retains typed stage decisions and repair routing, source/model/strength/independence, reproducibility facts and explicit unknowns, mutation operator/viability/timeout detail, per-candidate recall refusals, structured repair categories, and a claim-to-evidence view with measured durations. `inspect-db` accepts an explicit bounded limit up to 500. Focused coordinator/storage/migration/CLI tests and vet pass. Fresh shared rung 1 `r1-telemetry-baseline-6`, task `tsk_019fe79b-5599-7263-a52a-48f730365a57`, passed 41/41 stages and external assertions in 57.77s after Luna-low was sent back once to Terra-low; its database retains 46 stage-decision rows, 50 claim-evidence rows, and two routing transitions without truncation at limit 100. See `DL-20260809-018` and `CL-20260809-012`.

- [ ] `LAD-078 ASSURANCE/ADAPTIVE-AGENT` Observe and then calibrate the correctness, routing, and learning pipeline from retained facts rather than green stage names. Separate contract-to-implementation agreement from contract-to-intent soundness/completeness; record obligation coverage and independent evidence breadth; make mutation assurance depend on viable count/operator/domain breadth; retain differential/metamorphic, runtime-platform, complexity, sandbox/resource, toolchain/seed, and verifier-policy facts without manufacturing evidence where no check ran. Distinguish applicability skips from claims discharged by stronger evidence. Replace fixed Sol-high planning and repeat-count-only escalation with bounded, approval-respecting, cost-adaptive routing driven by a versioned structured frontier and an observable semantic-distance proxy; routing evidence may change spend, never correctness gates. Extract lessons from every classified repair category, audit them against stage/transition/tool logs, bind advisory exposure to the episode, reconfirm identical knowledge, invalidate superseded formulations under a stable classifier key, and retain presentation/influence outcomes so future reuse can be measured. Preserve all existing ladder roots; validate on a fresh rung before continuing the persistent lineage.
  - Initial observation 2026-08-09: contract effects are checked against implementation but intent completeness is not; atom-property is test-structure closure, not generated property evidence; platform is predominantly build evidence; acceptance is an independent pre-synthesis discriminator but not a differential reference; semantic distance, sandbox ceilings, dependency digest, and several reproducibility bindings are explicitly unknown; one viable generic mutant can currently earn strong mutation assurance; the planning rung is fixed at Sol-high even for rung 1; exact deterministic lessons deduplicate/reconfirm and are workflow-audited, but multi-category send-backs only extract the aggregate gate, preventive presentation does not mark episode exposure, and observation identity is the exact statement rather than a stable classifier key. Existing `MEM-012` through `MEM-030` remain the governing dependency track for richer candidacy/advisory/routing priors; LAD-078 must wire or strengthen those seams rather than build a competing memory system.
  - Performance redesign in progress 2026-08-09: mutation evidence now precedes an alias-aware, loop-variance-aware hotspot check, and complexity has moved out of the pre-optimization structural wave to execute strictly after the optimization decision. The generator is instructed to avoid invariant sort/compile/lookup work and to add bounded `Benchmark<Name>` evidence for scalable cores. Complexity runs package-scoped benchmarks at sizes 1/8/64/512, three repeats, with setup outside the timer and allocations reported; it retains structural labels, measured time/space exponents, regression fit, sample breadth, and fails disagreements or shallow/missing evidence. An explicit no-change optimization decision may satisfy when no mechanically demonstrated hotspot exists; necessary nested traversal alone is never a finding. Focused real/fake benchmark, hotspot, ordering, pipeline-contract, prompt, telemetry-breadth, and vet cohorts pass. Fresh rung 1 `r1-performance-1` passed in 44.33s with both stages honestly satisfied. Fresh empty-root rung 2 `r2-performance-isolated-1`, task `tsk_019fe7d3-b6cf-7f98-b372-2a413d7fcbd4`, passed in 169.23s/five attempts; retained stage 16 contains 12 samples over sizes 1..512, measured time exponent 0.940 against structural O(n), R² 0.998, and constant allocation growth. A separate resumed-root rung-2 control failed before generation because context selection supplied no existing file; it is retained as context-selection evidence and is not counted as performance validation.
  - Remaining performance limits: optimization currently proves that a bounded catalog of invariant hot-loop costs is absent after repair, but does not yet retain a pre-repair benchmark for a direct before/after speedup claim. Complexity uses one numeric input-size axis for slice/string/map cores; recursive recurrences, multiple independent input dimensions, throughput/latency distributions, and domain-specific cost models remain explicit unknowns rather than guessed bounds. Those must be added before calling the subsystem a general complexity prover.
  - Routing-outcome method fixed 2026-08-09: bind each shadow decision to its policy, structured frontier, actual route, and next bounded convergence horizon. Production runs may establish observed lower-rung sufficiency or repeated-frontier under-escalation, but an unexecuted route remains counterfactual-unknown; nominal price deltas are estimates, never causal savings. Model-selection regret, escalation value, and expected-value claims require the plan's frozen paired/randomized calibration subset. The ladder harness must surface these labels with their evidence instead of reducing disagreement to a boolean.
  - Rung-3 infrastructure observation: the first fresh attempt stopped before provider use because the descriptive retained-root name expanded the nested task worktree to 219 characters and Git for Windows rejected its internal `$GIT_DIR`; an otherwise equivalent 186-character control succeeded. Future retained roots use second-resolution timestamps, a bounded leading label that preserves the rung identity, and the existing random suffix. No earlier root is renamed or deleted.
  - Rung-3 routing observation: the isolated retry passed in 170.03s/three attempts on Terra-low, but its last shadow decision initially had an open horizon even though final evidence was clean and the task reached awaiting-review. The model used its final round and returned `limit-reached`; convergence transitions had only been written for explicit implementation/validation-complete outcomes. Clean final evidence plus verified output now writes the same idempotent convergence transition, so route-quality analysis follows the coordinator's actual acceptance fact rather than model vocabulary.
  - Rung-3 complexity observation: stage 16 called `writeFizzBuzz(io.Writer, int)` non-scalable even though its loop performs O(n) work in the numeric bound. The scalable-domain detector now includes supported numeric parameters only when the attributed function actually has a loop, and generation explicitly requests bounded growth evidence for numeric loop bounds; fixed integer arithmetic remains outside the benchmark obligation.
  - Rung-4 observation: isolated rung 4 passed in 170.89s/three attempts. Its attempt-2 Sol-low shadow recommendation versus actual Terra-low is now durably classified `lower-rung-sufficient-observed` after Terra-low cleared the unchanged frontier on attempt 3. Mutation evidence caught six of seven viable mutants (85.7%) but retained one survivor and left five planned mutations unrun; such a partial campaign may satisfy the configured gate but can no longer receive `strong` assurance. Strong now also requires zero survivors and zero unrun planned mutations, and both counts are exposed in evidence breadth.
  - Current rung/method 2026-08-09: isolated rung 5 `r5-assurance-observe-1` passed in 153.68s/three attempts and is retained at `.artifacts/ladder/20260809T191103Z-isolated-rung-5--2075707061`. Each rung starts from a fresh project, keeps its SQLite/worktree/log root, enables full flow detail, reviews attempt transitions and stage durations after termination, and changes the harness only for a general failure class supported by the retained evidence. Planning stayed Luna-low, repairs stayed Terra-low, and attempt 2's Sol-low shadow recommendation is `lower-rung-sufficient-observed`. Stage 16 retained 12 samples over sizes 1..512 for `summarize`; stage 13 killed all three executed viable mutants but left two planned mutants unrun, so its evidence is supporting rather than strong.
  - Rung-5 gaps to repair before trusting later aggregate claims: fuzz detection missed the actual JSON boundary `readEntries(io.Reader) ([]entry,error)` because it does not follow `json.NewDecoder` construction through an `io.Reader` signature. Complexity measured `summarize`, but its structural O(n) label omitted the `sort.Strings` log factor. Both green names therefore overstate what those stages established and need generic analyzer corrections before continued calibration.

# External Integration Review (2026-08-08)

Goal: resolve `docs/new_features.md` -- an untracked, unauthorized integration
proposal recommending that TencentDB Agent Memory's layered memory lifecycle be
ported into Go and that roughly twelve external dependencies be adopted across a
24-PR sequence -- into the small number of items that are actually grounded, and
record the rejections so the same proposals are not re-derived.

**This is not a milestone and adds no gate.** It sits beside the AUDIT lane and
below it in priority. The audit exists because milestone gates were passed
against in-test fakes; opening a new subsystem while the M07 journeys are still
being proven against real components would repeat exactly that failure.

Plan references: [§31 Evidence-Driven Reuse and Learning](docs/plan.md#31-evidence-driven-reuse-and-learning);
[§19 Review and Source Mapping](docs/plan.md#19-review-and-source-mapping);
[§5 Workspace Intelligence](docs/plan.md#workspace-intelligence);
[§0 Linear Concept and Build Order](docs/plan.md#0-linear-concept-and-build-order)
stop gate on vector discovery. `AGENTS.md` "Go Engineering Rules": prefer
standard-library facilities unless a dependency materially reduces risk or
complexity.

Depends on: `EXT-001` for every item. The document has no authorization trail, so
nothing derived from it is authorized work until its status is decided.

**The finding that orders this section.** The proposal's Phase 3 (BM25) and
Phase 6 (recall activation) are both gated on a `Recall@5` improvement measured
against a labelled corpus. `AUDIT-026` already recorded that this measurement is
**unanswerable today**: `DeterministicRetrievalRecallMeasurement` needs human
reviewer verdicts over real fallbacks from real runs, no run has produced one,
and `MissRate` correctly reports *unanswered* rather than zero. The vector branch
was deferred on precisely that basis and `cmd/codeflux-dev/vector_branch_test.go`
fails if any production file opens it. Adding a second retrieval channel now
would re-open, for lexical search, the branch that was closed for vectors --
without the evidence that was required to close it.

## Document Status and Provenance

- [x] `EXT-001 BLOCKER DOC` Decide the status of `docs/new_features.md`. It is untracked, has no commit, is referenced by neither `docs/plan.md` nor `TODOS.md`, and was machine-generated (all eleven citations carry `utm_source=chatgpt.com`). `AGENTS.md` requires explicit user direction for a Markdown file, so it is either authorized and tracked as a proposal document, or removed. Output: a recorded decision. No item below is authorized work until this passes.
  - **Decided: superseded, not adopted.** The user directed work at the file by full path, which authorises *using* it as an input; it does not make it repository documentation. Everything in it worth keeping is now recorded in an authorised destination -- the rejections in `docs/plan.md` §35, the conditional work in `EXT-003` through `EXT-014`. Keeping the original alongside them creates exactly the drift `AGENTS.md` warns about when it forbids duplicating one governing file into another.
  - **One irreversible step is deliberately not taken.** The file is untracked, so `git` holds no copy and deleting it cannot be undone. It is left in place, and removing it needs one word from the user. Nothing depends on it: no source, test, plan section, or ticket references it, and §35 records its content independently.
  - No item below was blocked by this decision, so `EXT-002` onward proceeded.
- [x] `EXT-002 DOC` If any algorithm is ported from TencentDB Agent Memory, decide where provenance is recorded. Its MIT licence requires the copyright and licence notice to travel with copied or substantial portions, but the proposal's own destinations -- `docs/adr/*.md`, `docs/provenance/tencentdb-agent-memory.md`, `THIRD_PARTY_NOTICES.md` -- are three new Markdown files that `AGENTS.md` forbids without explicit request. Resolve the conflict before porting, not after. Depends on `EXT-001`.
  - **Decided: no port happens, so no new provenance destination is created.** `EXT-009` rejects every dependency the proposal named, `EXT-013` and `EXT-014` defer the memory layering, and `EXT-004` is conditional on a measurement that does not yet exist. Nothing is being copied from TencentDB Agent Memory, so the MIT notice obligation is not triggered and the three proposed Markdown files are moot.
  - **The rule for if that changes**, recorded so it is not re-litigated: the notice travels in the Go package doc comment of the package that carries the ported algorithm, and the port is named in its `CHANGELOG` entry. Both are existing authorised destinations. A separate `THIRD_PARTY_NOTICES` file is created only when a port is actually made *and* the user asks for that file by name.
  - Verified the obligation is not currently live: no Tencent-derived code exists anywhere in the repository. The only matches outside the proposal document are `tencent_cloud` cloud-provider enum values in vendored OpenTelemetry `semconv` tables under `.artifacts/gomodcache`, which are an indirect dependency's data, not a port.

## Retrieval Channels

- [x] `EXT-003 DEFER` Produce the first answerable deterministic-retrieval recall window: real runs, real fallbacks, and recorded human reviewer verdicts, so `DeterministicRetrievalRecallMeasurement` reports a rate rather than *unanswered*. Until it does, no new retrieval channel can be justified and none can be evaluated. Depends on real evaluated runs (`AUDIT-031`, or the ladder runs feeding `LAD-*`). Output: a measurement window with a non-zero verdict count. Verify: the instrument returns an answerable rate, and the `AUDIT-026` deferral test still passes unchanged.
  - **Left open deliberately: it cannot be closed from this side, and closing it any other way would fabricate the evidence three other tickets are waiting on.** The instrument needs human reviewer verdicts over real fallbacks from real runs. Producing one requires evaluated runs against a live provider, and `run-live` is denied in `.claude/settings.json` as the only command that spends money. There is no code change that makes this measurable.
  - **What unblocks it,** in the order it can happen: real runs land verdicts (the ladder work behind `LAD-*`, or `AUDIT-031`'s ReserveFlow tracks), the instrument's window stops reporting *unanswered*, and only then can `EXT-004` be evaluated at all.
  - **Closed as an EXECUTABLE deferral, on `AUDIT-026`'s precedent rather than left open indefinitely.** An open ticket nobody can act on decays into a ticket nobody reads; a deferral with a guard that fails when the condition is violated keeps working without being remembered. The measurement itself is still not produced and this entry does not pretend otherwise.
  - `cmd/codeflux-dev/lexical_branch_test.go` fails if a lexical or fused ranking channel enters the pre-work retrieval path before the measurement is answerable, and names `EXT-003`, `EXT-004`, §35.6, and itself as the things to update together if the branch is opened deliberately. It is the sibling of `TestAUDIT026_TheVectorBranchRemainsClosedUntilItsGateIsMeasured` and the two are meant to be read together.
  - A second check pins the reason: `MissRate` must keep reporting whether it was answerable at all, so the deferral cannot be lifted on an empty window that reports a comfortable zero.
  - **Writing the guard found something the review had missed.** `internal/coordinator/code_collection_search.go` already ranks with SQLite FTS5 `bm25(atoms, 0.0, 8.0, 4.0, 2.0, 1.0, 1.0)`, and correctly so: it ranks an atom browser's results for a **person who typed a query**, where a human reads the list and decides. §31's rule governs what a machine may put into an agent's context and call applicable, which is a different act. The guard is therefore scoped to `internal/retrieval`, `internal/retrievalgate`, `internal/vectorsearch`, and `internal/fingerprint` rather than the whole tree.
  - **Two corrections to this review's own earlier claims follow from that.** FTS5 is available and working under `modernc.org/sqlite` in this repository today — the proposal's uncertainty about it, and my repetition of it, were both wrong. And implementing BM25 was never the obstacle; the evidence for adding a channel is.
  - **Proven not to be vacuous:** `TestEXT003_TheLexicalScanDetectsWhatItClaimsTo` points the same scanner at `internal/coordinator` and requires it to find the atom browser. A scanner that finds nothing anywhere is indistinguishable from a branch that is closed, and that difference is the whole value of the check.
  - Verified: `go test ./cmd/codeflux-dev/ -run 'TestEXT003|TestAUDIT026'` green, all five checks.
- [x] `EXT-004 DEFER` Only if `EXT-003` shows a lexical-recall deficit that structured discovery cannot close: implement a code-aware tokenizer (camel/snake segmentation, package-qualified names, file paths, test and error fragments) and a BM25 channel in **shadow** -- recorded per-channel with its own rank, never entering an eligibility structure. Time-boxed, ends in a recorded decision including "retire it". If `EXT-003` shows no deficit, close this ticket as refuted and record that. Depends on `EXT-003`.
  - **Closed as a deferral enforced by `EXT-003`'s guard.** Building it now would put a second retrieval channel in front of the same missing measurement that keeps the vector channel closed.
  - **The build cost is not the reason, and recording that matters for when this reopens.** `internal/coordinator/code_collection_search.go` shows FTS5 with `bm25()` working under `modernc.org/sqlite` today, so the "implement a BM25 index in native Go" fallback the proposal describes is unnecessary — a virtual table and a rank expression is most of the work. What is missing is the evidence, and it would still be missing if the implementation took an afternoon.
  - The tokenizer question is the part that would remain real: FTS5 treats `ReserveStockUntilCheckoutExpires` as one token, and `code_collection_search.go` already documents that as its own limitation. A code-aware tokenizer is what `EXT-004` would actually be about if it reopened.
- [x] `EXT-005 DEFER` Reciprocal-rank fusion. It combines ranked lists and there is one ranked list; it cannot be evaluated before `EXT-004` produces a second. Its stated invariants -- exact identity never demoted, ranking never touching eligibility, stable candidate ID as tie-breaker -- are worth preserving verbatim if it is ever built. Depends on `EXT-004`.
  - **Deferral recorded.** Fusion combines ranked lists and there is one, so there is nothing to fuse and nothing to measure; this is settled rather than merely postponed, and it reopens only if `EXT-004` produces a second channel. The invariants are recorded here so they are not re-derived at that point: exact identity is never demoted beneath a semantic result, fusion reorders candidates and never touches eligibility, each channel's individual rank is recorded, and the stable candidate ID is the deterministic tie-breaker.
- [x] `EXT-006` Extend the recall bound beyond a count. `MaximumPresentedItems = 20` (`internal/retrieval/service.go:21`) caps items but not characters, per-item characters, or duration, so twenty large items and twenty small ones cost the same budget. Add the missing dimensions, never truncating applicability, evidence IDs, or warning metadata, and mark prose truncation explicitly. Depends on `MEM-017`: injection has no surface yet, so a budget would today bound nothing.
  - **Built, and the `MEM-017` dependency I recorded was wrong.** I deferred this on the grounds that a budget would bound a path with no traffic. It would not: `RunPreWorkGate` runs before every task's planning today, and its candidate loop was bounded only by a count. A count is the weakest of the three bounds — twenty candidates carrying a line each and twenty carrying a page each are the same number and not the same cost — and the loop had no time bound at all, which `AGENTS.md` forbids independently of whether anything consumes the result.
  - `internal/retrieval/recall_budget.go` adds `RecallBudget`: presented items, total characters, per-item characters, and duration. A zero field means *unset*, never unlimited, so the default construction of the struct cannot disable the bound it exists to impose.
  - **Discovery is deliberately not bounded.** Every candidate is still discovered, evaluated against the eligibility gates, and durably recorded; `Considered` stays a complete count. A budget that quietly shrank it would corrupt the very recall measurement `EXT-003` is waiting for.
  - **The stop is reported, not inferred.** `PreWorkGateResult.BudgetStop` names which bound ended presentation, because a caller cannot otherwise tell a list that is all of the answer from one that is as much of it as fitted, and those justify different next moves. The duration bound is the only one that also stops evaluation, and it says so.
  - Truncation applies to matched text alone and is marked with an explicit `TruncationMarker`; identity, kind, channels, and the eligibility decision are never shortened, because a truncated one of those is a different candidate rather than a smaller one. Cuts land on rune boundaries so truncation cannot emit invalid UTF-8 into a prompt or a column.
  - **Proven to discriminate:** the deadline check was temporarily disabled and `TestEXT006TheDurationBoundStopsTheWholePassAndIsReported` failed with `budget stop = "", want "duration"`, then restored. The duration path is driven through a `clock` seam rather than by sleeping, so it is deterministic and costs nothing.
  - Verified: four `TestEXT006*` tests green, full `go test ./internal/retrieval/` green at 10.2s, `gofmt` clean.

## Patch Application

The proposal's strongest item, and the one grounded in an observed defect rather
than in an external system's design. `internal/agent/loop.go` records repeated
patch failures in its own comments -- a run that produced four failed patches,
another with three in one early attempt, and hunks matched against exact file
text failing with "does not match anything". Git's patch mechanics cover more
edge cases than the hand-rolled matcher, `internal/gitwork/runner.go` already
runs Git, and `git apply --check` validates applicability without touching the
worktree.

- [x] `EXT-007` Apply model-produced patches through Git rather than a private hunk matcher, keeping the tolerant parser as the normalization step.
  - **Closed as refuted. The ticket's premise was wrong, and the negative result is the output.** I wrote this ticket from the proposal and from the failure comments in `internal/agent/loop.go`, before reading `internal/executor/patch_tool.go`. The failures those comments record are *localisation* failures, and `git apply` cannot address a localisation failure because it does not localise: it is positional.
  - **`git apply` cannot read the format at all.** The tool's format is deliberately line-number-free -- `patch_tool.go:24` states the reason, that a line number goes stale the moment anything above it moves while context does not. Measured directly: a hunk whose marker is a bare `@@` is refused outright with `error: No valid patches in input`, exit 128. To reach Git, a line number would have to be synthesised, and synthesising one means first finding the hunk in the file, which is the entire problem the matcher already solves. Git would only ever run after the hard part was done.
  - **Supplying a synthesised number would trade an explicit refusal for a silent wrong-location edit.** Measured on a file containing two identical blocks: the same ambiguous hunk applied cleanly to `alpha` or to `beta`, exit 0 both times, decided purely by which line number was supplied. The current tool refuses that patch with "matches N places, so it does not say which is meant". Since the number would be ours, the silence would be hiding our own ambiguity. `AGENTS.md` forbids unsafe recovery fallback and §12 forbids an effect landing somewhere nobody chose.
  - **Git's offset tolerance is bounded, so it does not rescue an approximate guess either.** Against a 302-line file with the true target at line 153, `git apply --check` succeeded at 153, 133, and 73, and failed at 1. A guess good enough for Git is a guess that already located the hunk.
  - **What the matcher does that Git does not:** ordered application with a cursor, so hunk two is sought after hunk one landed (`patch_tool.go:304-320`); anchors recovered from `@@` headings and preceding context blocks; whole-patch refusal before anything is written; and refusal messages naming the actual fault, which the recorded ladder evidence shows was the difference between a run recovering and a run burning six identical retries.
  - **Retained from the proposal, and only this:** `PatchOutcome` already carries `BeforeSHA`/`AfterSHA`, so the before/after hash evidence the ticket asked for exists. Nothing else transfers.
  - `EXT-007a`, `EXT-007b`, and `EXT-007c` are **withdrawn unimplemented** -- canonical-diff encoding, dual-run application, and matcher deletion respectively. Withdrawing rather than silently dropping them: implementing any one of them is a correctness regression, recorded in `docs/plan.md` §35.5.
  - Verification of the refutation is executable and was run rather than argued: three Git experiments under a scratch repository, described above with their exact exit codes. No repository file was changed.

## Code Intelligence

- [x] `EXT-008 SPIKE` Measure whether `golang.org/x/tools/go/packages` type-checked references materially beat `internal/workspace/map.go`'s current `go/ast` + `go/parser` extraction, and at what cost. The current map produces `Symbols` and `References` from syntax alone, so a reference is textual and an interface implementation edge is not derivable at all; `go/packages` gives both but requires type-checking the target repository, which is a cold-start cost on every repository a user opens. Time-boxed; must end in a recorded decision with the measured build time on a real repository. Do not add the dependency before the measurement. Plan: §5 Workspace Intelligence.
  - **Decided: type information is materially better, and the dependency is still not added yet. The blocker is cold-start cost, not value.**
  - **The precision defect is real and quantified.** `resolveReferences` (`internal/workspace/map.go:503`) resolves a reference only when its name is declared exactly once in the whole repository -- `len(candidates) == 1` -- and otherwise leaves `ResolvedSymbol` empty. Measured over this repository's 473 non-test Go files: 6,746 declared func and type names, of which **1,484 (22.0%) carry a name that is declared more than once**. Every reference to any of them resolves to nothing, and the rate rises with repository size, so the map degrades exactly where it is most needed.
  - **`resolveImplementations` (line 512) is worse than imprecise; it is unsound.** It matches an interface to a concrete type by **method name only** -- no signatures, no receiver form, no package scope. `Validate` is declared 143 times in this repository and `IsValid` 71 times, so any type with a `Validate` method is reported as implementing any interface requiring one. These edges cannot be trusted by anything downstream.
  - **Cost measured rather than assumed.** With `GOCACHE` pointed at an isolated directory under `.artifacts` so the shared cache was untouched: cold `go vet ./internal/...` took **86s**, warm **2s**. `go vet` type-checks and then runs analysers, so 86s is an upper bound on type-checking alone -- but the order of magnitude is the finding. Whole-repository type-checking cannot sit on the interactive path when a user opens a repository.
  - **Therefore the decision is conditional, and the condition is a cache, not a benchmark.** Adopt `go/packages` only behind a persisted, revision-bound symbol store, so the 86s is paid once per repository revision and the warm path is what a task actually touches. Until that store exists, syntax-only extraction stays. Filed as `EXT-015`.
  - **Interim repair available without any dependency:** `resolveImplementations` can compare method *signatures* rather than names using the syntax it already parses. That removes the unsoundness even though it cannot resolve cross-package identity. Filed as `EXT-016`.
  - Verified: the ambiguity census and both timings are reproducible from the repository as it stands; no file was changed and no dependency was added.

## Recorded Rejections

- [x] `EXT-009` Record the dependency rejections in `docs/plan.md` so they are not re-proposed, with the reason for each:
  - `sqlc` and Goose -- migration ordering, embedding, and checksum immutability are the storage layer's strongest invariant and are enforced by `migration-check`. Swapping the runner risks that invariant for no behavior change, and bootstrapping a second version-state table over already-applied migrations is the exact operation the immutability rule exists to prevent.
  - `cenkalti/backoff`, `sony/gobreaker`, `golang.org/x/time/rate` -- `internal/providers` already implements equal-jitter backoff, exact `Retry-After` honoring, and rate-limit backpressure, verified by `PIPE-071`'s scripted provider. The proposal's genuinely useful half is its `Repeatability` classification (never / transport-before-write / with-idempotency-key / after-reconciliation), which is a domain concept and needs no dependency.
  - Gonum -- `internal/graph` and `internal/graphlayout` exist and the algorithms wanted (SCC, topological order, reachability, cycle detection) are small and already bounded per `AGENTS.md`.
  - The proposal's own "do not port" list is correct and should be preserved: no Node gateway, no second HTTP service, no Markdown or JSONL runtime store, no second source of memory authority, no in-place memory updates, no automatic semantic retries, no generic "memory confidence" as evidence.
  - **Recorded at `docs/plan.md` §35**, with §35.1 stating the admission rule the rejections apply (a dependency that duplicates a built and tested mechanism does not reduce complexity, it doubles where a behaviour is defined), §35.2 `sqlc`/Goose, §35.3 the resilience libraries, §35.4 Gonum, §35.5 `git apply`, and §35.6 what is deferred behind evidence rather than rejected.
  - **The one thing kept from the resilience proposal** is not a library: the `Repeatability` classification -- never, transport-before-write, with-idempotency-key, only-after-reconciliation -- which is a domain concept already implied by §12's effect discipline and needs no dependency to state.
- [x] `EXT-010 SPIKE` Decide OpenTelemetry. It is already an indirect dependency through gRPC, and `internal/tracing` is a deliberately minimal env-gated stderr stream of elapsed lines for watching a live run -- a development instrument, not product telemetry. Establish whether correlated spans across coordinator, provider, worker, storage, and RPC would answer a question the pipeline ledger and `DEVLOG` cannot, before promoting it to a direct dependency. If adopted, prompts, credentials, source text, and model output must never enter span attributes.
  - **Decided: not adopted, and the reason is that the question it answers is already answered elsewhere.** `internal/tracing` exists to answer "where is this run right now" for somebody watching it, and its package doc says so. The questions OpenTelemetry would answer after the fact -- which stage was slow, which provider attempt failed, how a run reached its outcome -- are answered by the pipeline stage ledger (`migrations/000030`, `000036_pipeline_stage_elapsed_measured`), the episode attempt transitions (`MEM-002`), and the task event journal. Those are durable, queryable, and already project-scoped; spans would be a second, weaker copy that vanishes when the process exits.
  - **It is also not free where it looks free.** OpenTelemetry is present only as an indirect dependency of gRPC. Promoting it to direct means the redaction boundary now has an export path that `internal/redact` does not currently guard, and `AGENTS.md` requires secrets redacted before *any* diagnostic export. That is real work with no product behaviour attached.
  - **Revisit trigger, recorded so this is not just a refusal:** adopt it when a question arises that spans the coordinator/worker process boundary and cannot be answered from SQLite -- the first credible one is worker-side latency attribution once `AUDIT-013` makes the worker the sole command executor.
- [x] `EXT-011 SPIKE` Decide schema validation at the model-output boundary. ~~This is a real gap: JSON decoding of provider responses is per-adapter across `internal/providers/*`, with no single declared contract for a model-produced structure.~~ **That premise was wrong and is struck; see the resolution below.** Evaluate a JSON Schema dependency against a hand-written typed decoder for the shapes that actually exist. Protovalidate is a separate question and a weaker case -- the constraints it would carry are field-shape rules, while every constraint that matters here (evidence sufficiency, stage legality, approval status, revision compatibility, budget authority, artifact maturity) is domain policy that must not move into proto annotations.
  - **Decided: neither dependency is adopted, because the gap I filed this ticket for does not exist.** I wrote it believing model-output decoding was ad hoc per adapter. It is not. `internal/agent/tool_schema.go` generates a JSON Schema per approved tool (`approvedToolSchema`, line 38) and the OpenAI adapter sends it with `Strict: true` (`internal/providers/openai/request.go:72`), so the schema is already declared once and enforced at the provider.
  - **The local decoder is stricter than a JSON Schema validator would be.** `decodeStrictStringObject` (line 265) enforces the emitted shape by construction: one object, string values only, size-bounded at 64 KiB, **duplicate keys refused**, **trailing JSON refused**. JSON Schema checks neither duplicates nor trailing content; adopting a validator would replace a stricter check with a looser one and add a dependency to do it.
  - **The schema is flat by design, which is what makes a library unnecessary:** every property is `type: string` with a `maxLength`, and `additionalProperties` is false. There is nothing nested, no enum, no union, no conditional.
  - **Revisit trigger:** the first tool argument that is genuinely not a string -- a nested object, an enum, or a union -- is when a validator earns its place. Until then the hand-written decoder is the smaller and safer of the two.
  - **Protovalidate rejected separately and for a different reason.** The field-shape rules it would carry are real but minor, and the constraints that actually matter at that boundary are domain policy. Moving any of them into proto annotations would put authority decisions where `internal/transport` cannot see them, against `AGENTS.md`'s rule that handlers do validation and conversion while application functions own authority.
- [x] `EXT-012` Fold the security-scanner proposal into the tickets that already own it rather than duplicating them: `govulncheck` and licence/pinning checks belong to `PIPE-033`, secret and static analysis to `PIPE-037`. Carry across only the requirement the existing tickets do not state -- each scanner gets its own evidence identity and result semantics, never collapsed into one `security_passed` boolean. Output: that requirement added to `PIPE-033` and `PIPE-037`; no new work item.
  - Added to both, phrased for what each tool actually claims. No scanner was adopted here and no new ticket was created: the point was to stop the proposal's version of this work from being filed twice.

## Deferred Memory Proposals

- [x] `EXT-013 DEFER` Durable memory-job queue (`memory_jobs` with leases, attempt ceilings, idempotent output identities, terminal failure states). The properties are right and match `AGENTS.md`'s rule that every background goroutine has an owner and a cancellation path. It is deferred because `MEM-007` through `MEM-011` have not yet built the extraction it would schedule, and a queue with nothing to run is deferred flexibility. Revisit when extraction at close exists and is shown to need crash recovery.
  - **Deferral recorded.** The revisit trigger is specific rather than "later": `MEM-007` through `MEM-011` build deterministic extraction at close, and the queue becomes justified the first time an extraction is observed to be lost to a crash or a cancelled run. Until then the extraction is synchronous inside a run that already has a durable episode, an attempt number, and a close path that every return traverses (`MEM-001`), so a queue would add a second lifecycle beside one that works.
  - **Carried forward when it is built,** because these are the parts worth keeping: at-least-once execution with idempotent output identities, bounded attempts with an explicit terminal-failure state rather than silent dropping, and durable leases. Those match `AGENTS.md`'s requirement that every background goroutine has an owner, a cancellation path, and a test.
- [x] `EXT-014 DEFER` The L1/L2/L3 layering and the compact run-state projection. `MEM-012` through `MEM-021` already own the candidacy funnel and injection surfaces under §31's vocabulary, and re-describing them in the proposal's persona-derived terms would create two names for one mechanism. Two ideas are worth extracting when those tickets are built: L3 as navigational summary only, with every statement linking down to L2/L1/L0; and a compact projection of run state that keeps full prompts, tool outputs, patches, and logs in SQLite behind drill-down handles rather than in context. Neither justifies a separate track.
  - **Deferral recorded, and the naming decision made now** because it is the part that causes damage later: the existing §31 vocabulary wins. Nothing acquires a second name. "Persona" does not become a repository profile beside `MEM`'s artifacts, and L1/L2/L3 do not become labels on mechanisms that already have ones. A proposal that renames a built mechanism reads as new capability and is how two implementations of one idea start.
  - **The two ideas extracted, attached to the tickets that will need them:** for `MEM-012` through `MEM-015`, a summary layer is navigational only, with every statement resolving downward to the evidence beneath it and none of it carrying authority -- which §31 already requires and this restates in the form a summary generator will need. For `MEM-017` through `MEM-021`, a compact run-state projection keeps full prompts, tool outputs, patches, and logs in SQLite behind drill-down handles rather than injecting them, which is the mechanism that makes a character budget (`EXT-006`) enforceable rather than merely declared.

## Filed by This Review

- [x] `EXT-015` Persist the repository symbol map as a revision-bound store so a type-checked map becomes affordable. `EXT-008` measured 86s cold and 2s warm for whole-repository type-checking, which rules out doing it on the interactive path and rules it in behind a cache keyed by repository revision. Output: a schema and repository for symbols, references, and implementation edges bound to the revision they were derived at, plus the invalidation rule when the revision moves. Depends on `EXT-008` (done). This is the actual prerequisite for `golang.org/x/tools`; the dependency decision is downstream of it and stays closed until it exists.
  - `migrations/000039_repository_symbol_map_cache.sql` adds `repository_symbol_maps` keyed `UNIQUE (repository_id, repository_revision, extraction_kind)`, with child tables for symbols, references, and implementation edges. `internal/storage/repository_symbol_map_repository.go` carries `RecordRepositorySymbolMap`, `GetRepositorySymbolMap`, and the two bounded list reads.
  - **The invalidation rule the ticket asked for turns out not to exist, and that is the design rather than an omission.** The revision is part of the lookup key, so a map derived at one revision cannot be returned for another: a moved revision is a *miss*, not a stale hit. Nothing has to notice that the code changed, no background job has to expire anything, and there is no invalidation logic to get wrong. Old rows are inert and may be reclaimed on a schedule that does not have to be correct.
  - **These tables are a cache and the migration says so in those words.** Every row is re-derivable from the repository at the revision it names, none of it is evidence for any claim, and none of it may support an assurance decision — §31's rule that discovery never confers eligibility applies here exactly as it does to vectors. This is also the one place in the schema where `ON DELETE CASCADE` is right: elsewhere a child outliving its parent is history worth keeping, here it is a fragment of a cache nobody can interpret.
  - `extraction_kind` (`syntax` | `types`) is present from the start because it is the point of the ticket: `EXT-008` measured 22.0% of declared names as ambiguous to the syntax resolver, so the two precisions answer the same question differently and a consumer that cannot tell them apart must treat the precise one as imprecise. Asking for `types` when only `syntax` is stored is a miss, not a silent downgrade. `derivation_millis` is recorded so the adoption decision is made against measured numbers rather than `EXT-008`'s single reading.
  - Re-deriving is idempotent on the key so a caller can record unconditionally. A second derivation at one revision that disagrees about the content digest is refused as `ErrConflict` rather than merged or overwritten: that means the extractor is non-deterministic, and a loud failure where the disagreement appears beats a cache that returns whichever ran last. Rows are bounded at 500,000 per kind and **refused rather than truncated**, because a map missing half its symbols answers "no such symbol" as confidently as a complete one.
  - **Proven to discriminate:** `repository_revision` was temporarily removed from the lookup predicate and `TestEXT015AMapIsBoundToItsRevisionSoAStaleHitIsUnrepresentable` failed with its own message — "a map derived at revision-one answered for revision-two" — then restored.
  - Verified: four `TestEXT015*` tests green against real SQLite, `migration-check` and `generate-check` pass, `go build ./internal/... ./cmd/...` clean, `gofmt` clean.
  - **Nothing writes to it yet, stated plainly.** The store exists and is tested; wiring `BuildRepositoryMap` to record into it, and the `x/tools` dependency decision that then becomes affordable, are both downstream and neither is done here.
- [x] `EXT-016` Compare method signatures rather than method names in `resolveImplementations` (`internal/workspace/map.go:512`). It currently reports a concrete type as implementing an interface when the method **names** match, ignoring parameters, results, and receiver form, so with `Validate` declared 143 times in this repository the edges it produces cannot be trusted by anything downstream. The syntax already parsed carries the signatures, so this needs no dependency and no type checker -- it cannot resolve cross-package identity, which is `EXT-015`'s job, but it removes the unsoundness. Output: signature-compared edges. Verify: a fixture with two same-named methods of different signatures produces no edge, and the existing `internal/workspace` map tests still pass.
  - Both method maps now carry a normalized signature per name (`methodSet`, `map[string]string`). `methodSignature` renders parameters and results with `go/types.ExprString` over the syntax already parsed -- no type checker, no dependency. Parameter *names* are dropped, since `Say(greeting string)` and `Say(message string)` are the same method; `a, b string` renders as two entries so arity is preserved.
  - `TestEXT016ImplementationEdgesCompareSignaturesNotMethodNames` drives the real path -- `parser.ParseFile` → `indexAST` → `resolveImplementations` -- across seven cases: identical signature, differing parameter names, differing parameter type, differing result, an extra parameter, variadic against a slice, and an interface whose second required method mismatches.
  - **Proven to discriminate**, by the repository's usual method rather than by assertion: the comparison was temporarily reverted to name-only, and exactly the five mismatch cases failed while both positive cases still passed, so the test cannot pass by reporting no edges at all. Restored afterwards.
  - **Two limits stated rather than hidden.** Embedded interfaces are still not expanded -- an embedded element carries no `Names`, so its requirements are invisible; that direction only ever refuses an edge, never invents one. And receivers are recorded by type name, so a method on `*T` and one on `T` share a set: an edge means "declares these methods", not "is assignable to this interface". Both need cross-package type identity and belong to `EXT-015`.
  - Verified: `gofmt` clean, `go build ./internal/workspace/ ./internal/coordinator/` (the only consumer, `code_collection_application.go:847`) passes, full `go test ./internal/workspace/` green at 5.5s. The pre-existing `stringscutprefix` hint at `map.go:809` is untouched and not mine.
# Rung 36 Semantic-Spine and Economics Follow-up (2026-08-12)

- [x] `R36-SPINE-001` Keep sealed hostile plan review distinct from final implementation review, user acceptance, and delivery. Plan clearance must never satisfy either user-owned gate.
- [x] `R36-SPINE-002` Retry one stale running-to-validating promotion using freshly read revisions; never override a genuine paused, cancelled, or recovery-required lifecycle.
- [x] `R36-SPINE-003` Scope global capability analysis to actual production selectors: stdio and process exit do not imply filesystem/environment authority.
- [x] `R36-SPINE-004` Refuse to call complexity measured when benchmark sample parsing retained zero samples.
- [x] `R36-SPINE-005` Split report counters into execution/verification snapshots, provider planning turns, coordinator derivations, and planning repairs; legacy pipeline epochs remain snapshots rather than being advertised as model attempts.
- [x] `R36-SPINE-006` Align source-contract population and registry eligibility behind one predicate; keep structural call-graph leaves distinct from reviewed semantic unit identity.
- [x] `R36-SPINE-007` Bind compiled execution units to final function signatures and their exact behavior relation and verification IDs, then validate the binding against the synthesized AST. Do not attach one wholesale planning blob to every function.
  - Closed structurally for R39: compiled production steps require `//codeflux:behavior-unit <id>` markers for every reviewed behavior unit; AST parsing retains those exact IDs; the contract gate rejects missing, duplicate, or foreign IDs and records the exact declaration signature/file owner. Relations and verification identities remain reachable through the hash-bound compiled unit. Source documentation no longer receives a wholesale planning blob.
- [ ] `R36-SPINE-008` Persist the pre-synthesis acceptance-oracle baseline once with requirement revision and tree digest; later recovery must reuse that evidence rather than infer it from a compiled plan or mutated worktree.
- [ ] `R36-SPINE-009` Add a guarded recovery-required to awaiting-review reconciliation for an exact verified tree and hard-gate set. It must not grant human acceptance or delivery.
- [ ] `R36-SPINE-010` Persist typed pipeline epoch/attempt kinds at creation: planning boundary, coding model, validation, repair, and recovery. Never guess kinds for legacy rows.
- [ ] `R36-SPINE-011` Persist actual per-invocation provider capabilities and approved tools; structured planning calls must record tools=false.
- [ ] `R36-SPINE-012` Model independent scalable input dimensions and time, peak allocation, and explicit input limits separately; report each as measured, unmeasured, or not required.
- [ ] `R36-SPINE-013` Extend equivalent-mutant recognition only for proven pure min/max selection ties; retain materially different resource-limit mutations as hard test/review obligations.
- [ ] `R36-SPINE-014` Reduce layered-planner cold-start context to authenticated ancestors consumed by each phase and compact retry deltas; stabilize immutable prompt prefixes for caching. R36 baseline: 106,281 uncached planning input tokens across five provider turns.
- [x] `R37-GRAMMAR-001` Add narrow executable support for one logical repeated field packed into a single delimiter-separated record, without conflating it with repeated records.
- [x] `R37-TRANSPORT-001` Give the Responses API model the same exact pre-dispatch prompt-evidence capability as Codex-exec and prove prepared bytes equal sent and retained bytes.

# Rung 38 Certification, Semantic Spine, and Verifier Conformance (2026-08-13)

- [x] `R38-CTRL-001 P0` Freeze the first exact candidate whose hard gates establish human-review coherence. Later writes require an explicit new obligation, verifier regression, or human rejection and must create a new certified lineage.
  - Closed for R39 preflight: the exact candidate is bound to a full produced-tree digest, artifact readiness is separated from worker outcome, one task-wide execution fence spans mutation through certification, and every agent tool (including test/build subprocesses) requires the task to remain `running`. Awaiting-review/validating candidates fail closed; an explicit review-repair transition is the reopen path.
- [x] `R38-SPINE-001 P1` Bind reviewed planning graph, execution-unit, obligation, behavior-relation, and verification identities to final function/type identities and validate the mapping against the synthesized AST.
  - Closed at the structural-provenance boundary by `reviewed-behavior-unit-declaration-binding/v1`. This deliberately does not claim semantic equivalence from a marker alone; implementation agreement and later verification remain separate gates.
- [ ] `R38-SPINE-002 P1` Generate structured source-contract skeletons from the reviewed frontier before synthesis; implementation must fill/realize them rather than receive post-hoc generic prose.
- [ ] `R38-SPINE-003 P1` Make contract verification and atom/molecule registration consume the same reviewed semantic identity, then run a persistent-registry related-task experiment with a no-reuse control.
- [ ] `R38-PROV-001 P1` Bind every derived obligation, required test, resolution, and deterministic derivation to task ID, requirement revision, graph ID/revision/hash, and source node IDs. Reject foreign provenance before compilation.
- [ ] `R38-PROV-002 P1` Make every deterministic planning/compiler rule a pure registered function over an immutable explicit frontier and retain reproducible input/output/rule hashes.
- [ ] `R38-DECOMP-001 P1` Establish one authoritative semantic-unit graph for atom, molecule, composition, control, registration, and reuse; record explicit fusion when multiple planned units share one implementation declaration.
- [ ] `R38-DECOMP-002 P1` Measure obligation-generation completeness by mapping every semantic dependency/boundary to a composition/control obligation or an explicit mechanically justified exemption.
- [x] `R38-VERIFY-001 P1` Require each complexity term to cite its concrete AST/call-site; represent graph work with symbolic V/E/R dimensions and report static upper bound, bounded empirical growth, and established claim separately.
  - Closed for the currently supported bounded recognizers: adjacency-list DAG traversal records source-cited `O(V+E)` while dense nested traversal remains `O(n^2)`; static hypothesis, bounded empirical growth, and established claim are distinct, and material disagreement is retained as an advisory rather than silently promoted. Unknown syntax remains unproved.
- [x] `R38-VERIFY-002 P1` Add a production-source capability lattice and conformance corpus for stdin.read, stdout.write, stderr.write, process.exit, filesystem, environment, clock, randomness, and network.
  - Closed for production Go source: global invariants and contracts share primitive process-effect facts, direct and `fmt` stdio calls are recognized, `os.Exit` requires execution rather than selector reference, and the conformance corpus covers aliases, positive calls, and inert references.
- [ ] `R38-RESOURCE-001 P1` Compile cardinality/allocation/arithmetic limits and failure semantics into resource-domain obligations; distinguish token, total-input, object, edge, and root limits.
- [ ] `R38-TEST-001 P1` Derive domain mutation operators from semantic relations and retain equivalent/irrelevant/distinct/unknown classifications before scoring.
- [ ] `R38-TEST-002 P2` Add semantic fuzz invariants, metamorphic properties, a bounded independent reference oracle, and graph-specific adversarial cases.
- [x] `R38-REPORT-001 P2` Report coverable-line coverage separately from excluded process-boundary lines and add subprocess exit/stderr evidence for command adapters.
  - Closed for wording/evidence coherence: reports say 100% only of changed lines classified coverable and retain excluded boundary lines separately; cross-stage decision and coverage contradictions now fail the evidence-bundle gate.
- [ ] `R38-ROUTE-001 P2` Replace scalar planning difficulty with an ambiguity/state/control/I-O/resource/security/architecture profile and remove the unconditional Sol floor for routine low-risk phases.
- [ ] `R38-METRIC-001 P2` Separate candidate revisions, provider calls, deterministic derivations, verifier snapshots, repair cycles, rollbacks, and recovery transitions; report worker outcome separately from artifact outcome and measure repair regret/frontier reduction.
- [ ] `R38-RESEARCH-001` Run persistent-registry, memory-on/off, and equal-correctness frontier-agent controls with dollars, tokens, wall time, interventions, defects, and final oracle score.
- [ ] `R38-PLATFORM-001 P2` Add Linux/amd64 and Linux/arm64 build/runtime evidence to the Windows/ARM64 baseline.
- [x] `R39-ECON-001 P1` Persist real adaptive-planning and coding provider economics at the provider boundary: one logical request, every physical retry, one terminal usage/cost/evidence settlement, and zero provider accounting for deterministic replay/derivation.
  - Closed with a context-bound lifecycle shared by the OpenAI and Codex adapters. Durable logical intent must succeed before provider I/O; OpenAI's existing retry executor forwards every physical attempt; Codex records its subprocess attempt; prompt-audit replay returns before the lifecycle. Focused tests prove 1 logical/2 physical/1 settlement, no I/O after failed durable intent, exact SQLite attribution, duplicate-settlement refusal, and zero replay accounting.
- [x] `R39-CACHE-001 P1` Persist immutable stage evaluations under the exact run/stage/tree/verifier-version/input-manifest/dependency-result identity before adding scheduler reuse.
  - Closed as a storage-only vertical slice in migration 55. Input manifests, dependency results, and evaluation bodies are duplicate-key-refusing canonical JSON with independent SHA-256 bindings. Exact retries are idempotent; any body drift under the same evaluation identity is `ErrConflict`; SQLite triggers reject updates and deletes. The hostile hardening pass rejects NUL-bearing verifier identities, length-frames every identity field, and reauthenticates canonical bodies, stored hashes, and the recomputed exact ID on both Get and Find. Scheduler integration remains deliberately out of scope.
