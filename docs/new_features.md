# Go-only integration plan for CodeFlux

## Architectural decision

Use three integration modes:

1. **Port algorithms into native Go** when the useful implementation is TypeScript/Node, primarily TencentDB Agent Memory.
2. **Import mature Go libraries directly** when they already provide the mechanism.
3. **Wrap canonical Go-compatible executables** such as Git and security scanners when the executable itself is the authoritative implementation.

Do **not** port or copy mature Go libraries such as `golang.org/x/tools`, OpenTelemetry, Rapid, or `sqlc`. That would replace a maintained dependency with a private fork you must test, secure, and update indefinitely.

CodeFlux should remain:

* One Go executable
* SQLite-authoritative
* Infrastructure-free in `internal/domain`
* Deterministic about authority and eligibility
* Go/WASM with no Node or TypeScript runtime

Those constraints are already explicit in the current architecture. ([GitHub][1])

---

# 1. Integration classification

| System                           | Integration method                | CodeFlux ownership                       |
| -------------------------------- | --------------------------------- | ---------------------------------------- |
| TencentDB Agent Memory           | Port selected algorithms to Go    | Memory semantics, evidence, authority    |
| `golang.org/x/tools`             | Direct Go dependency              | Repository model, effects, impact policy |
| `sqlc`                           | Build-time Go generator           | Repository interfaces, transactions      |
| Goose                            | Direct Go library                 | Migration immutability policy            |
| OpenTelemetry                    | Direct Go dependency              | Span taxonomy and redaction              |
| Protovalidate                    | Direct Go dependency              | Cross-artifact/domain validation         |
| JSON Schema                      | Direct Go dependency              | Semantic model-output validation         |
| Backoff/Gobreaker/`x/time/rate`  | Direct Go dependencies            | Repeatability and retry classification   |
| Rapid and `go-cmp`               | Test-only dependencies            | Properties and state models              |
| Gonum                            | Internal graph adapter            | Domain graph semantics                   |
| `x/sync`                         | Direct Go dependency              | Durable workflow semantics               |
| Git apply                        | Process adapter                   | Path scope, attribution, approval        |
| `govulncheck`, `gosec`, Gitleaks | Process adapters                  | Evidence interpretation                  |
| OS keyring library               | Adapter behind existing interface | Secret ownership and zeroization         |

---

# 2. Target architecture

```text
Committed CodeFlux events and evidence
                  │
                  ▼
        Durable memory-job queue
                  │
         ┌────────┴────────┐
         ▼                 ▼
  L0 episode capture   Short-term run compaction
         │                 │
         ▼                 ▼
  L1 atomic extraction  Compact run canvas
         │
         ▼
  Conflict/dedup proposals
         │
         ▼
  Immutable artifact revisions
         │
         ▼
  L2 engineering scenarios
         │
         ▼
  L3 repository profile
         │
         ▼
┌───────────────────────────────────┐
│ Candidate retrieval              │
│ exact → structured → BM25        │
│ → vector → RRF → graph expansion │
└─────────────────┬─────────────────┘
                  ▼
       Existing CodeFlux eligibility gate
                  ▼
         Budgeted context composer
                  ▼
      Planner / implementer / reviewer
                  ▼
  Used / adapted / rejected outcome loop
```

The critical boundary is:

> **The memory subsystem proposes candidates. The existing CodeFlux eligibility system decides whether those candidates are usable.**

That matches CodeFlux’s current rule that similarity may discover an item but cannot make it applicable, valid, trusted, or authorized. 

---

# 3. Tencent memory algorithms to port

Tencent’s useful contribution is not its Node gateway or its storage layout. It is its **layered formation and recall lifecycle**: L0 raw history, L1 atomic memories, L2 scenarios, L3 profiles, progressive disclosure, hybrid retrieval, bounded recall, and traceability back to source evidence. ([GitHub][2])

## 3.1 Adapt the memory layers to coding

Do not reproduce Tencent’s persona-oriented terminology literally.

### L0: Episode evidence

Already largely exists in CodeFlux:

* Requirements
* Plans
* Model requests and responses
* Tool calls
* Command results
* Patches
* Validation results
* Human decisions
* Final outcomes

L0 remains immutable and authoritative as historical evidence.

### L1: Atomic engineering memories

Create or extend typed artifacts for:

* Repository facts
* Architectural decisions
* Repository conventions
* Reviewed commands
* File-to-test mappings
* Failure signatures
* Accepted regression cases
* Effect-boundary observations
* Dependency compatibility
* Execution recipes
* Reusable atom references
* Rejected approaches

Each L1 item must point to its source episodes and evidence.

### L2: Engineering scenarios

L2 represents recurring situations rather than individual facts:

```text
Scenario: Provider streaming terminates after usage is reported

Conditions:
- HTTP stream has started.
- Usage frame was received.
- Terminal completion frame was not received.

Known ambiguity:
- Provider may have completed generation.
- Local process cannot prove whether the response was complete.

Previously rejected response:
- Automatically replay the request.

Validated behavior:
- Record ambiguous completion.
- Preserve partial accounting.
- Require reconciliation before retrying.

Regression oracle:
- TestAmbiguousStreamDoesNotRetryAutomatically
```

Useful scenario categories:

* Provider failure handling
* Partial batch execution
* Patch conflicts
* Database migrations
* Worktree recovery
* Test-selection failures
* Interface refactors
* Dependency upgrades
* Model noncompliance
* Retry stalls
* Side-effect ambiguity

### L3: Repository profile

Replace Tencent’s “Persona” with a stable repository profile:

* Architecture
* Critical invariants
* Package boundaries
* Generated-code rules
* Approved commands
* Toolchain constraints
* Testing philosophy
* High-risk subsystems
* Side-effect boundaries
* Model escalation history
* Known fragile integrations

L3 must be a navigational summary, not authority. Every statement must link downward to L2/L1/L0.

---

## 3.2 Port the extraction scheduler

Tencent supports:

* Warm-up extraction at approximately `1 → 2 → 4 → … → N`
* Periodic extraction every N interactions
* Idle-triggered extraction
* Delayed L2 consolidation
* Less-frequent L3 generation ([GitHub][2])

Adapt this to CodeFlux events:

```text
L1 triggers:
- Run reaches a terminal state
- Repair attempt terminates
- New failure classification appears
- Human rejects or modifies a plan
- New evidence invalidates an artifact

L2 triggers:
- N new related L1 artifacts
- A subsystem accumulates multiple failures
- A run completes with a reusable procedural pattern

L3 triggers:
- N accepted L2 changes
- Repository revision materially changes architecture
- Existing profile is invalidated
```

Do not run this as an untracked goroutine. Use a durable job table:

```text
memory_jobs
- id
- project_id
- repository_id
- source_checkpoint
- job_kind
- status
- attempt
- lease_owner
- lease_expires_at
- created_at
- completed_at
- output_revision_ids
- terminal_error
```

Required properties:

* At-least-once execution
* Idempotent output identities
* Restart recovery
* No duplicate authoritative artifacts
* Explicit terminal failures
* Bounded attempts
* No silent dropping

---

## 3.3 Port L1 extraction

### Input construction

For a completed episode:

1. Select the newly committed event range.
2. Include a bounded amount of preceding context.
3. Include relevant current repository facts.
4. Include existing related memories only for conflict analysis.
5. Exclude secrets and oversized raw outputs.
6. Ask the model for typed proposals.

Example proposal:

```go
type MemoryProposal struct {
    Kind             domain.MemoryArtifactKind
    Summary          string
    Applicability    []ApplicabilityPredicate
    SourceEpisodeIDs []domain.EpisodeID
    SourceEvidence   []domain.EvidenceID
    Confidence       ProposalConfidence
}
```

The model must not choose maturity, assurance, authority, or eligibility.

Every extracted item begins as:

```text
maturity: candidate
authority: none
evidence status: unverified
```

### Deterministic postprocessing

Before storage:

* Reject unknown kinds.
* Reject missing source references.
* Canonicalize paths, symbols, commands, and revisions.
* Verify every episode and evidence reference exists.
* Enforce project and repository scope.
* Enforce size limits.
* Calculate deterministic content fingerprints.
* Reject self-contradictory predicates.

---

## 3.4 Port conflict resolution, but change its semantics

Tencent’s memory pipeline uses candidate retrieval followed by decisions equivalent to:

* Store
* Update
* Merge
* Skip

In CodeFlux these should become **proposals**, not direct mutations.

### CodeFlux semantics

| Tencent-style action | CodeFlux implementation                                           |
| -------------------- | ----------------------------------------------------------------- |
| Store                | Create a new candidate artifact                                   |
| Update               | Create a new immutable revision superseding the previous revision |
| Merge                | Create a new derived artifact referencing all inputs              |
| Skip                 | Record a rejected extraction proposal and reason                  |
| Contradiction        | Create a conflict record requiring evidence evaluation            |
| Invalidate           | Quarantine dependents according to existing lineage rules         |

Never modify a validated memory in place.

The consolidation model may recommend a relationship, but deterministic CodeFlux code must verify:

* Same artifact kind
* Compatible repository scope
* Compatible applicability
* Noncontradictory evidence
* Valid revision lineage
* No maturity escalation

---

## 3.5 Port BM25 lexical retrieval

CodeFlux-specific tokenization should precede BM25.

Tokenize:

```text
ProviderRetryPolicy
→ providerretrypolicy
→ provider
→ retry
→ policy

internal/providers/openai_stream.go
→ full path
→ internal
→ providers
→ openai
→ stream
→ go

(*Service).RunPreWorkGate
→ service
→ run
→ pre
→ work
→ gate
→ runpreworkgate
```

Preserve:

* Full symbols
* Camel-case segments
* Snake-case segments
* Package-qualified names
* File paths
* Error fragments
* Command names
* Test names

Use standard BM25:

```text
IDF(q) = ln(1 + (N - df(q) + 0.5) / (df(q) + 0.5))

score(D, Q) =
Σ IDF(q) *
  tf(q,D) * (k1 + 1)
  ---------------------------------------
  tf(q,D) + k1 * (1 - b + b * |D| / avgdl)
```

Initial parameters:

```text
k1 = 1.2
b  = 0.75
```

Make these internal configuration values, not user-facing knobs initially.

### Storage choice

Preferred order:

1. Use SQLite FTS5 if the active `modernc.org/sqlite` build supports the required configuration.
2. Otherwise implement the small BM25 index in native Go.
3. Do not add a Node search process.
4. Do not introduce Elasticsearch or another service.

---

## 3.6 Port reciprocal-rank fusion

Use RRF to combine independent ranked candidate lists:

```text
exact identity
structured fields
atom name and aliases
BM25
vector similarity
code-graph expansion
historical reuse outcome
```

Algorithm:

```go
score(candidate) += 1 / float64(k+rank+1)
```

Start with Tencent’s conventional `k = 60`, but benchmark it against CodeFlux’s corpus rather than treating it as permanent.

Important rules:

* Exact identity is never demoted below semantic results.
* RRF affects candidate ordering only.
* Ineligible candidates remain ineligible.
* Retrieval channels and their individual ranks must be recorded.
* Stable candidate ID is the deterministic tie-breaker.

CodeFlux’s current retrieval already ensures exact and structured discovery precedes any future vector channel. Preserve that ordering structurally. 

---

## 3.7 Reuse the existing vector implementation first

Do not immediately port `sqlite-vec`.

CodeFlux already has vector-search infrastructure and deliberately keeps similarity out of production until measured recall justifies it. 

Rollout:

1. BM25 only.
2. Label missed-retrieval cases.
3. Measure Recall@K.
4. Run vector retrieval in shadow mode.
5. Enable hybrid retrieval only when it materially improves recall.
6. Keep vector retrieval bounded by project before scoring.
7. Consider HNSW only when brute-force latency actually becomes a problem.

This avoids optimizing for a scale CodeFlux may not yet have.

---

## 3.8 Port bounded recall and progressive disclosure

Tencent limits recall by item count, timeout, per-memory characters, and total context characters. ([GitHub][2])

CodeFlux should add:

```go
type RecallBudget struct {
    MaximumCandidates       int
    MaximumEligible         int
    MaximumPresented        int
    MaximumCharacters       int
    MaximumCharactersPerItem int
    MaximumDuration         time.Duration
}
```

Suggested policy:

1. Always include exact eligible matches first.
2. Include compact L3 profile fragments.
3. Include relevant L2 scenario summaries.
4. Include highest-ranked L1 items.
5. Expose L0 evidence through a tool rather than injecting it.
6. Drop lower-ranked items when the budget is exhausted.
7. Never truncate applicability, evidence IDs, or warning metadata.
8. Mark prose truncation explicitly.

The current retrieval system already caps presented candidates at 20; retain that hard outer bound while adding character and token budgets. 

---

## 3.9 Adapt symbolic short-term memory

Tencent stores a compact Mermaid canvas while offloading large tool outputs and allowing drill-down through node IDs. ([GitHub][2])

CodeFlux should adopt the **algorithm**, not Mermaid as a new source of truth.

CodeFlux already has a typed task graph and event journal. Generate a compact projection:

```text
RUN R123 rev=8
✓ requirement     E991
✓ plan            P118
✓ approval        A44
✓ atom:parse      T301
! atom:normalize  V882 failed malformed UTF-8
→ repair          RP19 pending approval
○ integration     blocked by normalize
$ committed       18432 minor units
$ reserved        5200 minor units
```

Each compact node contains:

* Stable node ID
* State
* Evidence reference
* Current attempt
* Dependencies
* Failure classification
* Drill-down handle

Full prompts, tool outputs, patches, and test logs remain in SQLite. This preserves CodeFlux’s rule against runtime Markdown or JSON sidecars. ([GitHub][1])

---

# 4. Go package structure

```text
internal/
  memorycapture/
    service.go
    checkpoints.go
    jobs.go

  memoryextract/
    l1.go
    prompts.go
    normalize.go
    proposals.go

  memoryconsolidate/
    conflicts.go
    scenarios.go
    profile.go
    lineage.go

  memoryrank/
    tokenizer.go
    bm25.go
    rrf.go
    ranking.go

  memorycontext/
    budget.go
    compact.go
    loadouts.go
    drilldown.go

  memoryoutcome/
    usage.go
    adaptation.go
    rejection.go
    promotion.go

  codeintel/
    loader.go
    symbols.go
    calls.go
    effects.go
    tests.go
    persistence.go

  observability/
    tracing.go
    metrics.go
    exporters.go
```

Keep these outside `internal/domain`. Domain should define only stable concepts and invariants.

---

# 5. Integration phases

## Phase 0: Guardrails and provenance

Before changing behavior:

### Add design records

```text
docs/adr/
  00xx-native-go-memory-pipeline.md
  00xx-memory-candidates-never-confer-authority.md
  00xx-hybrid-retrieval-shadow-rollout.md
  00xx-compiler-derived-code-graph.md
```

### Add source provenance

```text
docs/provenance/tencentdb-agent-memory.md
THIRD_PARTY_NOTICES.md
```

Record:

* Tencent source commit
* Original source paths
* Algorithm being ported
* Whether code was translated or independently implemented
* Modifications
* Test vectors
* Applicable license

TencentDB Agent Memory is MIT-licensed and permits copying and modification, but its copyright and license notice must remain with copied or substantial portions. 

Prefer clean Go implementations from documented behavior for small algorithms such as RRF and budgets. Use explicit adapted-code notices when translating substantial source.

### Add feature flags

```text
memory_v2_capture
memory_v2_extract
memory_v2_bm25
memory_v2_vector_shadow
memory_v2_recall_shadow
memory_v2_recall_active
memory_v2_compaction
codeintel_graph
```

Flags should be stored in typed configuration, not scattered environment checks.

---

## Phase 1: Observability and property tests

### OpenTelemetry

Replace the current isolated elapsed-time tracing mechanism with OpenTelemetry spans while keeping the stderr renderer as a local exporter. The existing tracer is an environment-controlled stream of elapsed lines; OpenTelemetry adds correlated traces and metrics across coordinator, provider, worker, storage, and RPC activity. 

Instrument:

```text
run
├─ retrieval
│  ├─ exact
│  ├─ structured
│  ├─ bm25
│  ├─ vector
│  ├─ rrf
│  └─ eligibility
├─ planning
├─ atom
│  ├─ model
│  ├─ patch
│  └─ validation
├─ consolidation
│  ├─ l1
│  ├─ conflicts
│  ├─ l2
│  └─ l3
└─ acceptance
```

Do not place prompts, credentials, source text, or model output in span attributes.

### Rapid

Add state-machine and property tests before modifying memory behavior. Rapid supports generated tests, shrinking, persistent regressions, and state-machine testing. ([Go Packages][3])

Initial properties:

```text
restart(job execution) never duplicates a revision

merge(A, B) retains provenance to A and B

quarantine(X) prevents X from becoming eligible

same inputs produce deterministic BM25 and RRF order

recall budget is never exceeded

cross-project candidates are never returned

replay(committed events) equals recovered state

failed consolidation leaves prior artifacts unchanged
```

This phase changes no production decision.

---

## Phase 2: Durable memory foundation

Add migrations for:

```text
memory_jobs
memory_extraction_proposals
memory_conflicts
memory_scenarios
memory_profiles
memory_recall_channels
memory_recall_outcomes
memory_context_compactions
memory_compaction_nodes
```

Where possible, extend the existing artifact/revision/evidence tables instead of creating a second memory authority model.

Implement:

* L0 checkpointing
* Terminal-run job creation
* Durable leases
* Idempotency keys
* Retry ceilings
* Failure states
* Job inspection UI
* Crash/restart tests

No model calls yet.

---

## Phase 3: Lexical retrieval and RRF

Implement:

* Code-aware tokenizer
* BM25 index
* RRF
* Stable ranking
* Per-channel observability
* Retrieval benchmark corpus

Run BM25 and RRF in shadow mode.

For every real task, record:

```text
current deterministic candidates
BM25 candidates
RRF order
eligibility decisions
would-have-presented set
```

Do not inject new results into model context.

---

## Phase 4: L1 extraction and conflict proposals

Implement the extraction pipeline:

```text
terminal episode
→ bounded source selection
→ model extraction
→ schema validation
→ deterministic normalization
→ conflict candidate retrieval
→ model conflict proposal
→ deterministic persistence
```

Use JSON Schema for model response shape and normal Go code for semantic validation.

Required outcome:

* No extraction can grant authority.
* No update mutates an existing revision.
* Every proposal is traceable to source.
* Invalid model output produces a failed job, not partial memory.
* Retrying the same extraction is idempotent.

---

## Phase 5: L2 scenarios and L3 repository profile

Build L2 only from accepted L1 candidates with valid provenance.

Build L3 only from changed L2 scenarios since the previous profile checkpoint.

Consolidation should use compare-and-swap semantics:

```text
read base profile revision R
generate candidate R+1
commit only if current revision still equals R
otherwise rerun against the new base
```

This prevents concurrent consolidation from overwriting newer knowledge.

Add a hard scenario limit per subsystem, but treat Tencent’s value of 15 as an initial experiment rather than an invariant. Near the limit, the consolidator must merge or retire scenarios rather than continuously append.

---

## Phase 6: Recall activation

Activation sequence:

1. Shadow retrieval
2. Human-visible “memory suggestions”
3. Planner-only advisory injection
4. Implementer advisory injection
5. Skills and recipes
6. Model-routing influence
7. Never reviewer contamination by default

### Separate loadouts

**Planner**

* Repository profile
* Relevant scenarios
* Architecture decisions
* Code-impact summary

**Implementer**

* Local facts
* Contracts
* Recipes
* Failure signatures
* Relevant tests

**Test designer**

* Regression cases
* Failure taxonomy
* Test mappings
* Effect boundaries

**Reviewer**

* Requirement
* Patch
* Evidence
* Known accepted regressions

The reviewer should not receive unvalidated extraction proposals or implementer rationale.

---

## Phase 7: Compiler-derived code intelligence

Import `golang.org/x/tools` directly. It provides Go program loading, static analysis, SSA, CFGs, and multiple call-graph algorithms. ([Go Packages][4])

Implement `internal/codeintel`:

```text
go/packages
→ AST and types
→ SSA
→ symbol index
→ interface implementation edges
→ call graph
→ effect classification
→ test-reference edges
→ revision-bound persisted graph
```

Start with whole-repository rebuilds. Add incremental indexing only after measuring whole-build cost.

Persist:

```text
code_graph_revisions
code_packages
code_symbols
code_references
code_edges
code_effects
code_test_links
```

Feed it into:

* Retrieval queries
* Applicability evaluation
* Memory invalidation
* Impact analysis
* Atom decomposition
* Test selection

Do not replace CodeFlux’s task graph. The code graph describes repository structure; the task graph describes obligations and execution.

---

## Phase 8: Storage modernization

### `sqlc`

Use `sqlc` for new repositories first. It generates typed Go methods from authored SQL. ([sqlc Documentation][5])

Migration strategy:

1. Select one low-risk repository.
2. Generate a parallel `sqlc` implementation.
3. Run old and new implementations against the same test database.
4. Compare returned domain values with `go-cmp`.
5. Switch the repository interface.
6. Remove handwritten implementation.
7. Repeat by bounded vertical slice.

Do not generate domain objects directly. Generated storage structs must be mapped into domain types.

### Goose

Use Goose as the migration runner because it supports embedded incremental SQL migrations and SQLite. ([GitHub][6])

Preserve CodeFlux’s existing rule that merged migrations are immutable. Do not rename or reorder historical migrations merely to satisfy a new runner. Bootstrap Goose’s version state from the already-applied CodeFlux schema and then use it for subsequent migrations.

---

## Phase 9: Protocol and model-output validation

### Protovalidate

Use Protovalidate for local Protobuf invariants:

* Required IDs
* Length limits
* Numeric ranges
* Enum constraints
* Mutually dependent fields
* URI and path shape
* Request-size restrictions

Protovalidate provides semantic Protobuf validation with CEL-backed rules. ([Buf][7])

Do not encode these in Protovalidate:

* Evidence sufficiency
* Stage legality
* Approval status
* Revision compatibility
* Budget authorization
* Artifact maturity

Those remain CodeFlux domain policy.

### JSON Schema

Use JSON Schema for model-produced structures before domain parsing:

```text
raw model output
→ strict JSON decode
→ schema validation
→ semantic validation
→ domain construction
→ evidence and authority evaluation
```

The selected Go JSON Schema implementation is Apache-2.0 licensed and directly usable as a Go dependency. ([Go Packages][8])

---

## Phase 10: Provider resilience

Import:

* `cenkalti/backoff`
* `sony/gobreaker/v2`
* `golang.org/x/time/rate`

These provide maintained exponential backoff, circuit-breaker state, and token-bucket rate limiting. ([GitHub][9])

CodeFlux must classify operations before these mechanisms are invoked:

```go
type Repeatability uint8

const (
    RepeatNever Repeatability = iota
    RepeatTransportBeforeWrite
    RepeatWithIdempotencyKey
    RepeatAfterReconciliation
)
```

Library responsibilities:

* Sleep calculations
* Jitter
* Attempt counts
* Circuit state
* Rate reservations
* Context cancellation

CodeFlux responsibilities:

* Whether repetition is legal
* Whether an effect may have occurred
* Whether an idempotency key exists
* Whether reconciliation is required
* Whether a semantic retry or replan is needed

Never place ambiguous external effects into a generic retry wrapper. That would violate CodeFlux’s current recovery model. ([GitHub][1])

---

## Phase 11: Patch, graph, security, and credentials

### Git patch application

Keep the model-tolerant parser, but translate accepted output into canonical unified diff:

```text
model patch
→ CodeFlux normalization
→ path/scope validation
→ canonical unified diff
→ git apply --check
→ git apply
→ before/after hash verification
→ evidence record
```

`git apply --check` validates applicability without modifying the worktree, and Git’s patch mechanics cover more edge cases than a private implementation. ([Git SCM][10])

Do not automatically invoke fuzzy three-way merging.

### Gonum

Use Gonum through an adapter for generic graph operations. Gonum exposes graph interfaces and graph contract testing. ([Go Packages][11])

Use it for:

* Strongly connected components
* Topological ordering
* Reachability
* Shortest dependency paths
* Cycle detection
* Graph consistency testing

Keep CodeFlux IDs and node semantics outside Gonum.

### Security tools

Invoke as validation evidence producers:

```text
govulncheck
gosec
gitleaks
```

Each receives its own evidence identity and result semantics. Do not collapse them into one `security_passed` boolean.

### Keyring

Keep CodeFlux’s existing `Secret` and credential-store interfaces. Place any third-party keyring implementation behind an adapter so it cannot introduce strings or serialized credentials into domain or storage layers.

---

# 6. Ordered PR sequence

| PR | Scope                                 | Production behavior                  |
| -: | ------------------------------------- | ------------------------------------ |
|  1 | ADRs, provenance, feature flags       | None                                 |
|  2 | OpenTelemetry foundation              | Observation only                     |
|  3 | Rapid state-machine test harness      | Tests only                           |
|  4 | Memory job and checkpoint schema      | Inactive                             |
|  5 | L0 capture and durable scheduling     | Capture only                         |
|  6 | Code-aware tokenizer and BM25         | Shadow                               |
|  7 | RRF and ranking telemetry             | Shadow                               |
|  8 | L1 extraction proposals               | Candidate storage only               |
|  9 | Conflict and immutable revision logic | Candidate storage only               |
| 10 | L2 engineering scenarios              | Advisory UI only                     |
| 11 | L3 repository profiles                | Advisory UI only                     |
| 12 | Recall context budgets                | Shadow                               |
| 13 | Planner-only recall                   | Limited active use                   |
| 14 | Memory outcome tracking               | Active measurement                   |
| 15 | Run compaction canvas                 | Active, non-authoritative            |
| 16 | `x/tools` code intelligence           | Shadow graph                         |
| 17 | Graph-assisted retrieval              | Planner advisory                     |
| 18 | Graph-assisted test selection         | Evidence comparison                  |
| 19 | `sqlc` first repository slice         | Dual implementation                  |
| 20 | Goose migration runner                | New migrations only                  |
| 21 | Protovalidate and JSON Schema         | Boundary enforcement                 |
| 22 | Provider resilience primitives        | Transport-only                       |
| 23 | Git-backed patch verification         | Dual-run verification                |
| 24 | Security and keyring adapters         | Additional evidence/platform support |

Each PR should leave the repository buildable and independently reversible.

---

# 7. Activation gates

## Memory correctness

Before active recall:

* Zero cross-project leakage in property tests.
* Every memory resolves to source episode or evidence.
* No similarity score enters an eligibility structure.
* Invalidating a source quarantines all derived artifacts.
* Retrying extraction produces no duplicate revision.
* Consolidation failures leave previous layers unchanged.
* Reviewer loadout excludes advisory memories.
* Context budgets are deterministic.

## Retrieval quality

Suggested initial release gates:

* Label a real task corpus with expected relevant memories.
* BM25 must improve Recall@5 over current text channels.
* Hybrid retrieval must improve Recall@5 over BM25 alone before vectors are activated.
* Eligibility precision must remain 100%; retrieved-but-ineligible items are acceptable, presented-ineligible items are not.
* Warm-task token consumption should decline without increasing accepted-patch regression rate.
* Track useful, adapted, ignored, and harmful retrievals separately.

## Code intelligence

* Symbol references match compiler/type information.
* Interface implementation edges are deterministic.
* Graph revisions bind to a repository revision.
* A changed symbol invalidates affected graph-derived memories.
* Test selection never silently removes the existing conservative fallback.

## Storage migration

* Old and generated repositories return semantically identical values.
* Migration replay produces the same schema from an empty database.
* Existing user databases migrate without rewriting historical migration records.
* Backup and integrity-check behavior remains unchanged.

---

# 8. Algorithms worth copying versus dependencies worth importing

## Port into CodeFlux

* L0–L3 memory lifecycle
* Warm-up and idle extraction scheduling
* Bounded context selection
* Atomic memory extraction workflow
* Conflict proposal flow
* Immutable merge/update adaptation
* L2 scenario consolidation
* Incremental L3 profile generation
* Code-aware BM25
* Reciprocal-rank fusion
* Recall character and timeout budgets
* Progressive disclosure
* Compact run-state projection
* Recall outcome learning

## Import directly

* Go parsing, typing, SSA, CFG, and call graphs
* OpenTelemetry APIs and SDK
* SQL generation
* Migration execution
* Protobuf validation
* JSON Schema validation
* Exponential backoff calculations
* Circuit-breaker state machine
* Token-bucket limiting
* Property-based testing
* Graph algorithms
* Structured goroutine coordination
* Platform keyring access

## Invoke as tools

* Git patch checking/application
* Vulnerability scanning
* Static security analysis
* Secret scanning

---

# 9. Things specifically not to port

Do not port:

* Tencent’s Node gateway
* npm plugin machinery
* `sqlite-vec` merely to copy Tencent’s deployment
* Markdown and JSONL runtime stores
* Persona-specific prompts
* OpenClaw integration hooks
* Hermes supervision
* A second HTTP service
* A second source of memory authority
* In-place updates to memory
* Automatic semantic retries
* Mermaid as an authoritative graph
* Generic “memory confidence” as evidence

The strongest result is not TencentDB Agent Memory running beside CodeFlux. It is:

> **Tencent’s layered consolidation and recall algorithms rebuilt as native Go mechanisms, constrained by CodeFlux’s immutable evidence, applicability, revision, and authority model.**

That preserves the one-language architecture while making memory formation, repository understanding, persistence, validation, resilience, tracing, and testing substantially more mature.

[1]: https://github.com/monstercameron/CodeFlux "GitHub - monstercameron/CodeFlux: Experimental coding agent that builds programs out of verified, reusable atoms. Betting on functional decomposition and atomicity to raise correctness first, and lower cost through reuse. · GitHub"
[2]: https://github.com/TencentCloud/TencentDB-Agent-Memory/blob/main/README.md "TencentDB-Agent-Memory/README.md at main · TencentCloud/TencentDB-Agent-Memory · GitHub"
[3]: https://pkg.go.dev/pgregory.net/rapid?utm_source=chatgpt.com "rapid package - pgregory.net/rapid"
[4]: https://pkg.go.dev/golang.org/x/tools?utm_source=chatgpt.com "tools module - golang.org/x/tools - Go Packages"
[5]: https://docs.sqlc.dev/?utm_source=chatgpt.com "sqlc Documentation — sqlc 1.31.1 documentation"
[6]: https://github.com/pressly/goose?utm_source=chatgpt.com "GitHub - pressly/goose: A database migration tool. Supports SQL migrations and Go functions. · GitHub"
[7]: https://buf.build/blog/protovalidate-v1?utm_source=chatgpt.com "Protovalidate is now v1.0"
[8]: https://pkg.go.dev/github.com/santhosh-tekuri/jsonschema/v6?utm_source=chatgpt.com "jsonschema package - github.com/santhosh-tekuri/jsonschema/v6 - Go Packages"
[9]: https://github.com/cenkalti/backoff?utm_source=chatgpt.com "The exponential backoff algorithm in Go"
[10]: https://git-scm.com/docs/git-apply?utm_source=chatgpt.com "Git - git-apply Documentation"
[11]: https://pkg.go.dev/gonum.org/v1/gonum/graph?utm_source=chatgpt.com "graph package - gonum.org/v1/gonum/graph - Go Packages"
