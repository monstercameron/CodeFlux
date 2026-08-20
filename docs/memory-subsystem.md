# Memory Subsystem — State, Defects, and Cascade Design

**Status:** design pass. Not governance. `docs/plan.md` §31 remains authoritative for
vocabulary and policy; where this document and §31 disagree, §31 wins.

**Naming constraint (binding).** `TODOS.md:6295` (`EXT-014 DEFER`) already ruled on this
exact shape: *"L1/L2/L3 do not become labels on mechanisms that already have ones. A
proposal that renames a built mechanism reads as new capability and is how two
implementations of one idea start."* The `Ln` notation in Part IV is **working shorthand
for this document only**. Anything built from it lands under `MEM-012`..`MEM-021` in §31's
existing vocabulary and acquires no second name. See §3.1.

**Date:** 2026-08-18.

---

## Contents

- [Part I — What exists today](#part-i--what-exists-today)
- [Part II — Verified defects](#part-ii--verified-defects)
- [Part II-B — What the development log establishes](#part-ii-b--what-the-development-log-establishes)
- [Part III — Prior decisions this design must respect](#part-iii--prior-decisions-this-design-must-respect)
- [Part IV — The cascade design](#part-iv--the-cascade-design)
- [Part V — Undefined terms and open questions](#part-v--undefined-terms-and-open-questions)
- [Part VI — Sequenced plan of work](#part-vi--sequenced-plan-of-work)
- [Part VII — The existing plumbing](#part-vii--the-existing-plumbing)
- [Part VIII — Where the enhanced engine inserts](#part-viii--where-the-enhanced-engine-inserts)
- [Part IX — The unified workflow](#part-ix--the-unified-workflow)
- [Part X — Cross-cutting designs and deliberate exclusions](#part-x--cross-cutting-designs-and-deliberate-exclusions)
- [Appendix A — Schema deltas required](#appendix-a--schema-deltas-required)
- [Appendix B — File map](#appendix-b--file-map)

---

# Part I — What exists today

## 1.1 The governing bet

Raw task history is fact: an `EpisodeID` names an immutable chronological record of what
happened and is never revoked. Project-memory **authority** — the right of a stored claim
to influence future work — is a separate, governed, revocable thing.

Almost every design decision in the subsystem falls out of that split:

- Authority is minted only through an unexported `authorityProof` capability token
  (`internal/domain/memory.go:182`), bound to one exact artifact revision. No package
  outside `internal/domain` can construct one.
- A proof earned for revision A can never promote revision B (`ErrAuthorityProofMismatch`).
- Agent self-report is pinned to `EvidenceStrengthNone` by
  `SupportingEvidenceRecord.Validate` (`memory.go:150`). It can coexist with real evidence
  but can never unlock a grant on its own.
- Quarantine is terminal. `CanReachAuthority()` (`memory.go:332`) is derived from the
  transition table rather than hard-coded, so the rule cannot drift from the table that
  implements it. A failed lesson gets a new identity, never a repair in place.

## 1.2 Layer map

| Layer | Package | Job |
| --- | --- | --- |
| Governance | `internal/domain/memory.go` (1,664 lines) | 8 content kinds, 6 maturity states, evidence grading, lineage, deletion preview |
| Gates | `internal/retrievalgate` | Pure, storage-free eligibility: project → toolchain → dependency → applicability → invalidated-evidence → assurance |
| Orchestration | `internal/retrieval`, `internal/coordinator` | Pre-work gate, preflights, influence recording, extraction |
| Persistence | `internal/storage/memory_*.go` (15 files, ~5,000 lines) | Artifacts, revisions, evidence, lineage, maturity, cascade, vectors, retrieval logs |
| Surface | `internal/transport/memory_service.go`, `web/frontend/memoryinspector` | gRPC read model and inspector UI |

The rule the whole thing is built around: **discovery ≠ eligibility ≠ influence.** Vector
similarity is wired as a typed seam but produces nothing in production and structurally
cannot feed an eligibility decision. Presentation of an item is never logged as influence —
only an explicit `codeflux-memory-influence {candidate_id, action, justification}` line
from the completion turn is.

## 1.3 Live vs inert inventory

One narrow lane is wired end to end: deterministic workspace facts (build commands, test
commands, repository conventions) written at accepted-episode close, read back through the
pre-work gate on the next run.

| Component | Lines | State | Note |
| --- | --- | --- | --- |
| Deterministic fact extraction | ~1,064 | **LIVE** | Called from `review_mutations.go:237` |
| Pre-work retrieval gate | ~600 | **LIVE** | `RunPreWorkGate`, called from `task_preflight.go:200` |
| Eligibility gates | ~400 | **LIVE** | But see defect D1 |
| Influence recording | ~280 | **LIVE** | Completion-turn report only |
| Candidacy funnel | 448 | **INERT** | Zero production callers. `MEM-012a` says so explicitly |
| `derived_from` / `influenced_by` edges | — | **INERT** | Never written. The lineage graph is empty; every artifact is its own root |
| Invalidation cascade | 314 | **INERT** | Nothing to cascade over — no edges exist |
| Applicability predicates | 179 | **INERT** | Never written, so the applicability gate iterates an empty slice and auto-passes |
| Vector repository | 249 | **INERT** | Behind the `docs/plan.md` §0 branch gate |
| Recall-review measurement | 464 | **INERT** | The instrument meant to justify opening the vector gate |

Supporting episodes **are** recorded, from the extraction path
(`memory_fact_extraction_repository.go:823`).

## 1.4 As-built flow

```
 ┌──────────────────── FORECAST TIME (before anything is planned) ─────────────────────┐
 │  ExactFingerprint ─► retrieval.Service.RunPreWorkGate                               │
 │      │                                                                              │
 │      ├─ DISCOVERY  (deterministic only — never similarity)                          │
 │      │    • exact identity: prior closed episode w/ same fingerprint hash           │
 │      │    • structured fields: kind × repository × project                          │
 │      │    • atom name / atom documentation match                                    │
 │      │       └─► every candidate logged  ▸ memory_retrieval_candidates              │
 │      │                                                                              │
 │      └─ ELIGIBILITY  retrievalgate.EvaluateEligibility                              │
 │           project ─► toolchain ─► dependency ─► applicability                       │
 │                   ─► invalidated-evidence ─► assurance                              │
 │           (all gates always run; first failure in order names the reason)           │
 │              ├─ rejected ─► decision row written now (a rejection is a final fact)  │
 │              ├─ eligible ─► NO decision row (eligibility ≠ influence)               │
 │              └─ zero eligible ─► retrieval_fallbacks row, FellBack=true, not error  │
 └───────────────────────────────────────┬─────────────────────────────────────────────┘
                                         │ durable — survives the forecast→run gap
 ┌───────────────────────── RUN TIME ────▼─────────────────────────────────────────────┐
 │  ListEligibleMemoryForTask ─► eligibleMemoryPreflight   ≤8 items / ≤16 KB           │
 │  runMemoryPreflight        ─► reusable atoms + source   ≤4 atoms / ≤12 KB           │
 │  loadPreventiveLessons     ─► only byte-exact gate/classifier text (advisory lane)  │
 │        └─► RepositoryContextItems ─► planner + implementer                          │
 │            (judge/critic deliberately excluded from the advisory lane)              │
 │                                                                                     │
 │  completion turn ─► codeflux-memory-influence {…} ─► RecordInfluence                │
 │            nothing inferred from a green build, matching source, or planner intent  │
 └───────────────────────────────────────┬─────────────────────────────────────────────┘
                                         │ episode closed AND outcome == accepted
 ┌────────────────── EPISODE CLOSE (what the run is allowed to learn) ─────────────────┐
 │  ExtractDeterministicFactsAtEpisodeClose  ◂ called from review_mutations.go         │
 │     build commands ▸ test commands ▸ repository conventions                         │
 │     source = real validation_run_intents/results rows, TaskID-attributed, Passed    │
 │        │                                                                            │
 │        ├╌ [candidacy funnel MEM-012/013 — built, tested, NO CALLER] ╌╌╌╌╌ inert     │
 │        │                                                                            │
 │        └─► UpsertExtractedMemoryFact                                                │
 │              normalized-identity dedupe (bounded 2000-row scan, fails loud)         │
 │              ├─ new  ─► mint artifact + revision @ candidate                        │
 │              └─ dup  ─► reconfirm the live successor                                │
 │                   └─► synth validation + evidence (runtime-only, corroborated)      │
 │                        └─► candidate ──► VALIDATED                                  │
 └───────────────────────────────────────┬─────────────────────────────────────────────┘
                                         └──► feeds DISCOVERY on the next run

 maturity lattice
        candidate ──┬──────────► validated ◄────► preferred-for-experiment
                    │                │                      │
                    │                └───────┬──────────────┘
                    └────────────────────────┤
                                             ▼
                                       quarantined ──► invalidated / retired
                                       (CanReachAuthority() == false, forever)
```

## 1.5 Three observations about the as-built system

1. **Auto-promotion is decorative ceremony.** Extraction mints a synthetic
   `deterministic-fact-extraction` validation, attaches `AssuranceLevelRuntimeOnly`
   evidence, marks it corroborated, and transitions candidate → validated in the same call
   (`memory_fact_extraction_repository.go:875`). Every guarantee in the domain layer about
   earned authority is satisfied by a token the writer manufactures for itself. Defensible
   for "this command exited zero", but it is the one path where the proof machinery adds
   nothing.
2. **Three read lanes, no shared budget.** `runMemoryPreflight` (atoms),
   `eligibleMemoryPreflight` (artifacts), and `loadPreventiveLessons` (lessons) each cap
   themselves independently and all concatenate into the same context. Nothing arbitrates
   between them.
3. **Doc drift.** `internal/coordinator/episode_lifecycle.go:337-357` carries a long
   comment explaining that `ExtractDeterministicFactsAtEpisodeClose` is deliberately left
   uncalled by production. It has been called from `review_mutations.go:237` since. The
   comment is load-bearing-looking and wrong.

---

# Part II — Verified defects

Found by an adversarial review pass and confirmed by direct reading. These block the
cascade design; several block the *current* system independently of it.

## D1 — CRITICAL — The retrieval gate never checks authority-bearing maturity

`EvaluateInvalidatedEvidence` (`internal/retrievalgate/gates.go:114`) rejects only
`quarantined` and `invalidated`. `MaturityState.IsAuthorityBearing()` is called in the
domain layer, the storage layer, and the frontend — **never on the retrieval path**.
Discovery does not filter either: `memory_retrieval_discovery.go:35` selects on kind,
content repository, latest revision number, project, and not-deleted, with no maturity
predicate.

**Failure scenario.** An artifact in `candidate` maturity — or in `retired`, which is
terminal and explicitly non-authority-bearing — is discovered, passes all six gates, and is
injected into a run's context.

**Fix.** Add the authority-bearing check to `EvaluateEligibility`, and a maturity predicate
to the discovery queries. Small, and it is a prerequisite for everything else in this
document.

## D2 — CRITICAL — Self-confirmation loop is open

Follows from D1. A `candidate`-maturity item is injected at the implementation surface. The
primed attempt passes. That pass is captured as `EvidenceSourceKindAutomatedValidationRun`
evidence, and `AuthorizeMemoryArtifactMaturityGrant` (`memory.go:220`) requires only one
corroborated non-self-report record. The memory validates itself through a run it shaped.

The domain layer already has the tool to prevent this —
`ConfirmsMemoryArtifactIndependently` and `EvidenceFamily` (`memory.go:1283`, `1309`),
which refuse independent confirmation from any episode exposed to the candidate's own
evidence family — but the mint path never routes evidence through it.

**Fix.** Every automated grant's evidence must pass `ConfirmsMemoryArtifactIndependently`
against the candidate's own forming evidence family. Additionally, supporting-episode
exposure rows must be written **at injection time**, not only at extraction — otherwise the
family is incomplete and the check silently passes.

## D3 — CRITICAL — Recall has never fired, so efficacy metrics are unmeasurable

`README.md:676`: *"No run has recalled an atom another run wrote (`LAD-002`). Registration
works at least sometimes; recall has never fired."* And `README.md:678`: *"Neither has been
measured against a control arm yet… The number that would settle it… does not exist."*

Every efficacy metric in Part IV needs sample counts across a (surface × level × polarity ×
family × gate) grid. The single-level predecessor mechanism has produced zero successful
retrievals in this repository's history.

**And an agent session cannot fix this by running more (L4).**
`.claude/settings.json` denies `Bash(go run ./cmd/codeflux-dev run-live:*)` — recorded as
*"the only command that spends money."* `EXT-003` is blocked on precisely this: it needs
reviewer verdicts over real fallbacks from real runs, and *"no code change makes it
measurable."* So volume is gated on a human decision to spend, not on time.

**Fix.** No efficacy machinery gates anything until basic recall is observed working at all.
Build only the two measurements that need no control arm — drill-through rate and shadow
disagreement — because they are the only ones this design can produce unaided. See Part VI.

## D4 — CRITICAL — First-attempt injection contradicts §31

`docs/plan.md:7708`: *"Advisory patterns may not enter the specification request at all,
and may not enter the first attempt of a run. An advisory pattern enters only through the
send-back for the gate it is indexed under, and only once that gate has already failed in
that run."* Echoed by `TODOS.md:5421` (`MEM-019`) and `TODOS.md:4828` (`PIPE-053`).

The surface policy in §4.9 injects at `planning` and `implementation` before any gate has
failed. Any derived-layer material that has not cleared the mechanical-rule bar is advisory
by §31's own classification, and injecting it on attempt 1 destroys the clean arm the
lesson-failure protocol compares against.

**Fix.** Derived material may enter `planning` or first-attempt `implementation` only if it
clears §31's mechanical-rule governance bar (replay against accepted revisions plus
false-positive measurement). Everything else is gate-send-back only. §4.9 is amended
accordingly.

## D5 — CRITICAL — The proposed holdout contradicts the Permanent Clean Room

`docs/plan.md:7778`: *"At least fifteen percent of eligible tasks, or one entire project,
remains permanently unexposed to advisory retrieval"* — permanent, and explicitly
non-relabelable. The earlier draft of this design specified a holdout fraction that
*decays toward a minimum as the efficacy interval tightens*. Those cannot both hold.

Two control-arm mechanisms already exist in spec, both unbuilt: `MEM-021`/`MEM-021a`
(clean attempt N vs exposed N+1, void on rung change) and `MEM-028`/`MEM-028a` (a decaying
exploration fraction, for *rung* seeding, not memory).

**Fix.** Cut the new holdout. Extend the existing Permanent Clean Room cohort and the
`MEM-021` pairing. §4.13 is amended accordingly.

## D6 — CRITICAL — "Verbatim" capture violates the redaction mandate

`AGENTS.md:535`: *"Redact secrets before persistence, logs, UI delivery, prompts, or
diagnostic export."* `AGENTS.md:555`: *"Keep raw tool output collapsed and redacted by
default."* Every free-text field in the memory schema is suffixed `_redacted`:
`deletion_reason_redacted`, `detail_redacted`, `justification_redacted`,
`reason_detail_redacted`.

**Fix.** Redact at L0 capture like every other free-text field in this schema. "Reproducible
input" in the negative lifecycle means reproducible *modulo redaction*, and the negative
lifecycle's promotion test (§4.4) is what proves reproducibility survived it.

## D7 — MAJOR — No schema support exists for the new fields

No `level`, `polarity`, `derivation_rule_id`, or `projection_version` column exists
anywhere in `migrations/`. `content_sha256` and `idempotency_key` do exist and are
reusable.

Further, `memory_artifacts.kind` and `memory_artifact_revisions.kind` are both
`CHECK (kind IN (...))` over exactly 8 literal strings
(`migrations/000025_memory_artifact_schema.sql:20,48`) on `STRICT` tables, mirrored by an
exhaustive `switch` in `MemoryArtifactContent.Validate` (`memory.go:905`), and enforced
cross-table by the `memory_artifact_revisions_kind_matches_artifact` trigger
(`migrations/000025:99`).

**Consequence the design must state plainly:** kind is immutable per artifact. Therefore

- an L2 rollup that compresses several L1 `reviewed-command` rows into an L2
  `repository-convention` **cannot** be a new revision of the L1 artifact; and
- "retiring" a negative memory into an `accepted-regression-case` **cannot** be a
  transition.

Both are **mint-new-artifact + link via `derived_from` + quarantine-or-retire the old**.
Three operations, not one. See Appendix A.

## D8 — MAJOR — Mid-run iterative retrieval is a new subsystem, not a policy-map edit

`RunPreWorkGate` runs once, at forecast time, long before a run exists to consume its
result (`internal/storage/episode_memory_influence_repository.go` header).
`episode_memory_influence_events` carries `UNIQUE(episode_id, candidate_id)` —
*"eligibility becomes influence at most once, not once per re-evaluation"*
(`migrations/000035`). No table anywhere carries an attempt number or a descent-depth
column.

The attempt loop in §4.10 requires injecting mid-run, repeatedly, per gate failure. That is
new schema and a new in-run retrieval path, and this document scopes it as such rather than
as an extension of `llmMemoryPolicies`.

## D9 — MAJOR — Lazy materialisation turns a pure read path into a racy write path

`internal/retrievalgate/doc.go` states the package is pure and storage-independent.
Materialising a projection on read pressure means a read-time event triggers a synchronous
write inside a gate that runs before every task's planning. Two concurrent tasks crossing
the same threshold can both mint the same logical projection.

**Fix.** Materialisation is strictly asynchronous and best-effort, never on the read path,
and the write uses the existing `UNIQUE(artifact_id, idempotency_key)` constraint
(`migrations/000025:72`) with a deterministic key to resolve the race.

## D10 — MAJOR — Capture-step idempotency is unspecified

Every mutating memory write in this schema requires a deterministic idempotency key. The
existing pattern derives it structurally, e.g.
`"attempt-transition:" + episodeID + ":" + attempt + ":" + outcome`
(`internal/coordinator/episode_lifecycle.go`). The capture triggers in §4.3 must define
theirs before implementation, or a retried episode-close either double-writes or hits an
unhandled constraint error. Proposed keys are in Appendix A.

## D11 — MAJOR — Positive and negative capture have an unjustified asymmetry

Negatives, in §4.4, require k-recurrence plus four conditions before promotion. Positives
reach `validated` — and under the earlier draft could climb to the planning surface — off a
single corroborated record, with no recurrence requirement anywhere in `domain/memory.go`.
A single flaky-but-passing run can canonise a positive that reaches the
highest-blast-radius surface with zero repeat confirmation.

**Fix.** Apply a recurrence bar to positives before any promotion above L1. §4.3 is amended.

## D12 — MAJOR — Entry-depth formula double-counts one signal

`RouteRiskFloor` reaches 3 when `unknown >= len(allRiskDimensions)/2`, i.e. `unknown >= 9`
(`internal/planning/depth.go:120`). Separately `Uncertainty = unknown*100/18`
(`depth.go:115`). Whenever `RouteRiskFloor = 3` is reached via the unknown-count branch,
`Uncertainty >= 50` is already true, so the design's two "independent" `-1` terms are one
signal counted twice.

**Fix.** Make the two contributions mutually exclusive. §4.8 is amended.

## D13 — MINOR — The "descend before climb" cost argument is asserted, not computed

`rungCost` in `internal/pipeline/escalation.go` is an ordinal ranking, not a price.
`RecallBudget` (`internal/retrieval/recall_budget.go`) bounds item count, characters, and
duration — not tokens or money. The "~2.5 K tokens versus a rung climb" figure in earlier
drafts was an illustrative estimate with no basis in the code. Real per-token pricing does
exist (`provider_pricing_revisions`, `provider_price_components`, `migrations/000009`) and
the ordering rule must derive from it or drop the number.

## D14 — MINOR — Core glue terms are undefined

"Family", "routing key", "read pressure", "top_level", and "k times" gate multiple steps
and have no definitions. The nearest existing candidate for *family* —
`MemoryArtifactLineage.EvidenceFamily` (`memory.go:1283`) — is a transitive closure
computed by graph walk, so it is emergent rather than stable: a later artifact citing an old
one retroactively enlarges that old artifact's family mid-experiment, breaking any bucket
or counter keyed on it. See Part V.

## D15 — CRITICAL — Memory is read-only at the transport, so a wrong fact cannot be removed

`MemoryService` (`api/proto/codeflux/v1/product_api.proto:923`) declares exactly two RPCs,
`ListMemoryArtifacts` and `GetMemoryArtifact`. There is no correction, deletion,
quarantine, or retirement RPC, and `web/frontend/memoryinspector` is read-only.
`ReviseMemoryArtifactWithUserCorrection`, `PreviewMemoryArtifactDeletion`, and
`ValidateMemoryArtifactDeletion` exist in the domain layer with zero production callers;
`DeleteMemoryArtifact` is a storage method
(`internal/storage/memory_artifact_repository.go:307`) and is likewise uncalled.

**Failure scenario.** Auto-promotion (§1.5.1) validates a fact extracted from a single
passing run. The fact is wrong — a build command that worked once under a stale toolchain.
It is now `validated`, it is discovered on every subsequent run in that repository, and the
only way to remove it is to edit SQLite by hand.

**Fix.** §4.12. Mostly wiring; the domain functions and their guards already exist.

## D16 — MAJOR — Ranking does not exist; the run sees an arbitrary prefix

`eligibleMemoryPreflight` (`internal/coordinator/eligible_memory_preflight.go:60-72`)
iterates the eligible set in query order and stops at 8 items or 16 KB. There is no
ordering step anywhere between eligibility and presentation.

**Failure scenario.** Thirty artifacts pass every gate. The run sees the eight the database
returned first — which correlates with insertion order, not usefulness — and the exact
fingerprint match that would have resolved the task sits at position twelve, never shown.
The `RecallBudgetStop` reason says `items`, which is true and useless.

Worse for the experimental design: without a total order, the artifact-set hash in the
exposure vector (§4.8) is not reproducible, so two A/B arms that saw the same items can
record different hashes.

**Fix.** §4.19. No schema, no model, no measurement required.

## Two findings recorded as overstated

- **"The cascade reinvents the invalidation machinery."** Half right.
  `CascadeMemoryArtifactInvalidationTransitively` (314 lines) already implements transitive
  `derived_from` auto-quarantine, `influenced_by` flag-only exclusion, and the 5 % bulk
  threshold. This design's §4.6 gives it a caller rather than replacing it — but the
  warning stands: do not re-specify behaviour that exists, because that is how a second
  drifting implementation begins.
- **"`EXT-014` already rejected this architecture."** The framing is wrong; see §3.1. What
  was rejected is a separate track with a second vocabulary. The mechanism was extracted
  and pre-assigned to existing tickets.

---

# Part II-B — What the development log establishes

`DEVLOG` (436 entries, 17k lines) carries `Failures-or-discarded-approaches` and
`Known-limitations` on every entry. Six things in it change this design, and the first two
change it substantially.

## L1 — A mislabelled context item cost six attempts. This is the whole case for §4.20

`internal/coordinator/agent_execution.go:1146-1166` records it in full. A context item was
labelled `last-test-run-output`, accurate when it only ever held the last failure. Then
`sendBack` began assigning *every gate's instruction* to the same variable:

> *"a gate's demand reached the model under the name of a test log — informational,
> already-happened, nothing to act on… the one thing in the prompt telling the run to do
> something new was the one thing labelled as output."*
>
> *"Rung 2 on 2026-08-03, twice: told across six attempts that addValues, printSum and
> readArguments have no test that calls them directly, it patched main_test.go four times
> and added only more end-to-end tests that shell out to the built binary… the gate was
> right each time and the run never once did the thing being asked."*

The content was correct and actionable every time. **The label was the defect.** It was
renamed to `work-this-attempt-must-do`.

This is empirical proof, from this repository's own runs, of the argument §4.20 makes on
first principles: how a memory is framed determines whether it is acted on. It also settles
the priority question — presentation is not a token optimisation, it is the difference
between six wasted attempts and one.

## L2 — `MEM-017` is the keystone, and this document had it filed as a nicety

`TODOS.md:5417`: *"`MEM-017` is the one ticket here that changes an existing surface rather
than adding one, and **every other ticket depends on it**, because advice indistinguishable
from a demonstrated failure is worse than no advice."*

`DEVLOG:6005`: `MEM-004` and `MEM-004a` are blocked on it, *"and the block is real rather
than clerical. Carrying the eligible set into a run that has no injection surface would add
a value nothing reads — exactly the 'implemented, zero callers' pattern this audit exists to
remove."*

**§4.20 of this document is `MEM-017`.** Classifying every repository context item by
evidence strength and labelling it by what it is *is* the polarity-sets-the-verb,
domain-sets-the-hedge design, arrived at independently. Two consequences:

- The section adopts the ticket's name and scope rather than standing beside it (`EXT-014`'s
  rule).
- **Its remaining deliverable is concrete and this document had missed it:** the `sendBack`
  split is half done — one item was renamed — and the classification of *every* repository
  context item by evidence strength is not.

## L3 — The real LAD-002 diagnosis is the matcher, not the registry

The chronology matters and this document had it wrong:

| Date | State |
| --- | --- |
| 2026-08-03 | Registry empty all session. Root cause: *"produced atoms, registered none"* was recorded as a **skip**. Fixed by making it a **failure** — *"a skip is what a reader scrolls past"* (`DEVLOG:8951`) |
| 2026-08-09 | *"Recall searched the capped 200 retained artifacts but found no reusable function"* (`DEVLOG:4706`) |

So recall runs, the registry has content, and **200 candidates yield zero matches.** The
bottleneck is not capture and not discovery volume — it is that matching is exact normalised
documentation identity, which almost never fires against a new task.

That still points at the model discovery channel (§4.10 ①), but for a sharper reason than
"discovery is narrow", and with a sharper success criterion: **the channel must produce a
match where exact identity produced none, over the 200 artifacts already sitting there.**
That is testable in shadow mode against retained data, without a single live run.

## L4 — Live runs are denied by settings, which is why nothing is measurable

`.claude/settings.json` deny list: `Bash(go run ./cmd/codeflux-dev run-live:*)` — recorded in
`DEVLOG:6507` as *"the only command that spends money."* `EXT-003` is blocked on exactly
this: *"It needs reviewer verdicts over real fallbacks from real runs… and no code change
makes it measurable."*

D3 understated this. The efficacy problem is not slow accumulation at one developer's
volume; it is that **an agent session cannot generate volume at all.** Only the user can,
deliberately, by spending money. Every metric in §4.11a that needs a control arm is
therefore gated on a human decision to fund it, and the two that need no control group —
drill-through rate and shadow disagreement — are not merely preferable but the only ones
this design can produce on its own.

## L5 — The dominant failure mode is uncalled code, not wrong code

`DEVLOG:9733`: *"this session has already found three subsystems that were fully implemented
and never invoked. Marking them closed would add a fourth and make it harder to find."* The
log declines to close `MEM-012`/`013`/`013a` for that reason, and separately declines to
invent an approval path so a gate could be called: *"the safe answer was to leave a gate
uncalled rather than invent the approval it is gated on."*

Part I's inventory finds six more. This is the organising fact of the whole plan: **the
value here is in wiring, not building.** Phase 1 contains no new subsystem for that reason,
and any future item that adds a component without a caller should be refused on this
precedent rather than argued about.

## L6 — Two caps, two lanes, one context window

`internal/retrieval/service.go:22` sets `MaximumPresentedItems = 20`;
`eligible_memory_preflight.go:18` caps at 8 items and 16 KB. Different lanes, different
bounds, same prompt. `EXT-006` (closed) added character, per-item, and duration bounds to
the retrieval side and recorded a correction worth keeping: it had been deferred on a
`MEM-017` dependency that turned out to be wrong, because *"a count is the weakest of the
three bounds… and the loop had no time bound at all, which `AGENTS.md` forbids independently
of whether anything consumes the result."*

Bound things because they are unbounded, not because something reads them yet. §4.19's
budget work inherits both the rule and the reconciliation of the two caps.

## L7 — Registration still runs before human acceptance

`DEVLOG:8961`: *"Registration still runs at the end of the run rather than after human
acceptance, so a merely-compiling implementation can still reach it."*

The atom lane and the memory lane disagree on when capture is allowed. §4.3 requires
`outcome = accepted`; the atom registry does not wait for it. Either the atom lane is too
permissive or the memory lane is too strict, but they should not silently differ — and the
LAD-002 evidence above means the registry's contents were produced under the looser rule,
which bears on how much to trust a match against them.

# Part III — Prior decisions this design must respect

## 3.1 `EXT-014` — what was rejected and what was kept

`TODOS.md:6295-6297` defers "the L1/L2/L3 layering and the compact run-state projection",
on the grounds that `MEM-012`..`MEM-021` already own the candidacy funnel and injection
surfaces under §31's vocabulary. But read what it explicitly keeps:

> **For `MEM-012` through `MEM-015`:** a summary layer is navigational only, with every
> statement resolving downward to the evidence beneath it and none of it carrying
> authority.
>
> **For `MEM-017` through `MEM-021`:** a compact run-state projection keeps full prompts,
> tool outputs, patches, and logs in SQLite behind drill-down handles rather than injecting
> them, which is the mechanism that makes a character budget (`EXT-006`) enforceable rather
> than merely declared.

Those two extractions **are** this design's core mechanism, endorsed and pre-assigned. What
`EXT-014` forbids is the separate track and the second name. Therefore:

- No `Ln` vocabulary reaches source, schema, or tickets. Levels are an implementation
  detail of the summary layer `MEM-012`..`MEM-015` already owns.
- No new milestone. Work lands under existing `MEM` ticket IDs.
- The summary layer carries **no authority** — which §31 already requires and which
  §4.1's inheritance rule restates in enforceable form.

## 3.2 Binding constraints checklist

| Constraint | Source | Effect on this design |
| --- | --- | --- |
| Advisory material never enters attempt 1 or the specification request | `docs/plan.md:7708`, `MEM-018`, `MEM-019`, `PIPE-053` | §4.9 surface table; D4 |
| ≥15 % of eligible tasks permanently unexposed, never relabelled | `docs/plan.md:7778` | §4.13; D5 |
| Redact before persistence, logs, prompts, export | `AGENTS.md:535`, `:555` | §4.3; D6 |
| Only independent replay evidence promotes a mechanical rule | `docs/plan.md:867` | §4.12 shadow governance |
| Vector similarity confers no authority | `AGENTS.md` | §4.12 model gates inherit the same rule |
| Avoid unbounded reads and graph queries | `AGENTS.md` | §4.1 level stamping; Part V "family" |
| Deterministic idempotency key on every mutating write | `migrations/000025:72,232` | D10, Appendix A |
| Project-boundary predicate on every memory-reaching query | `AGENTS.md` | Appendix A triggers |
| No new Markdown file without an explicit request | `AGENTS.md:103` | This file was explicitly requested |

---

# Part IV — The cascade design

## 4.1 The level model

Levels are not named stages. They are defined by derivation distance from evidence:

```
L0  = an evidence row itself (validation run, attempt, diff, tool output)
Ln  = a projection whose entire base is a set of L(n−1) artifacts
```

**Level is stamped at write time**, `derived.level = max(base.level) + 1`, enforced as an
invariant on the `derived_from` edge. It is never computed by walking the graph at read
time — `memory_lineage_repository.go` already refuses unbounded ancestor walks on a read
path, for the reason `AGENTS.md` gives.

Two consequences worth having:

- **Different families reach different heights naturally.** A build command extracted from
  one validation run is L1 and stops there; there is nothing to compress. A convention
  distilled across hundreds of episodes might reach L4. Nothing decides this; the chain's
  own shape does.
- **Mixed-level bases are illegal.** A projection over `{L1, L3}` has no meaningful level
  and no coherent descent target. Force a lift (promote the L1 to L2 by identity
  projection) or split the projection.

### Write-time invariants

| Invariant | Rule | Enforcement |
| --- | --- | --- |
| Level monotonicity | `level = max(base.level) + 1` | Column + trigger on the lineage edge |
| Level uniformity | All bases share one level | Trigger on the lineage edge |
| Compression | `cost(Ln) ≤ cost(L(n−1)) / K`, `K = 4` | **Application code only** — token count against a pinned tokenizer is not expressible in a SQLite CHECK or trigger. Materially weaker than its neighbours: a write path bypassing the Go service layer can mint a non-compressing level silently, where a level-monotonicity violation the database itself refuses |
| Authority | Inherited from the base and capped by it; never independent | Grant path resolves to L0 evidence, never to the projection |
| Replayability | The chain ends at the first unreplayable transform | §4.12 transform admission |

`cost` is **token count against a pinned tokenizer version**, not bytes. Byte length would
permanently starve already-terse families from ever compressing 4× again, silently blocking
their promotion in a way indistinguishable from "genuinely nothing to say". The tokenizer
identity is itself schema-tracked.

## 4.2 Memory taxonomy — four axes

The repository currently has two overlapping taxonomies (8 `MemoryArtifactKind` values and
5 candidacy tiers) plus the separate lessons lane, with no stated relationship. Replace with
four orthogonal axes. Every artifact is a point; retrieval selects on all four.

```
  KIND                    LEVEL              POLARITY            DOMAIN
  (what it's about)       (how compressed)   (which way it cuts) (what it may decide)
                                             positive / negative
                                             constraint / descriptive
  ─────────────────────   ────────────────   ─────────────────   ────────────────────
  repository-fact         L1 checks          positive            correctness
  reviewed-command        L2 rollup          negative            spend
  file-to-test-mapping    L3 convention      constraint          navigation
  repository-convention   L4 rule
  accepted-regression-case
  execution-recipe        (L0 archival,
  executable-atom-reference  never injected,
  observation-hypothesis     always citable)
  routing-evidence  ◂ content type specified in §4.5 (MEM-022)
  mechanical-rule   ◂ content type specified in §4.5 (MEM-015)
  advisory-pattern  ◂ content type specified in §4.5 (MEM-017+)
```

### The fourth axis: admissibility domain

This is the load-bearing addition. `MEM-030` requires: *"Refuse to let routing evidence
satisfy any correctness gate… routing evidence is admissible for spending decisions and
inadmissible as evidence a program is right. This is the general rule `MEM-027` applies to
the ladder specifically; implement it once, in the admission path both share."*

Making that a per-callsite rule guarantees a future callsite forgets it. Making it an axis
makes it structural:

| Domain | May inform | May never inform | Examples |
| --- | --- | --- | --- |
| `correctness` | gates, contracts, acceptance, whether a program is right | — | repository-fact, reviewed-command, file-to-test-mapping, repository-convention, accepted-regression-case, execution-recipe, executable-atom-reference, mechanical-rule |
| `spend` | rung selection, budget, profile recommendation, effort forecast | any correctness gate | routing-evidence |
| `navigation` | what to look at next, drill-down handles, ranking | any gate, and any spend decision | every derived projection above L1; observation-hypothesis |

Enforced the same way authority is: the admission path takes a domain-typed value, and a
`spend`-domain artifact has no constructor that produces a `correctness` claim. A gate that
accepts only `correctness` cannot be handed a routing record, in the same way
`EvaluateAssurance` cannot be handed a document.

Note the third row. Every derived projection is `navigation`, which is `EXT-014`'s
extraction — *"a summary layer is navigational only… none of it carrying authority"* —
restated as a type rather than a promise.

### The other three axes

**Tier stops being a declared axis.** Evidence strength becomes a *computed* property of
the evidence set plus the weakest transform grade in the chain. It is already derivable from
`AchievedAssuranceFromEvidence` plus the chain's replayability record. A declared tier is a
field that can lie; a computed one cannot.

**`constraint` earns its own polarity.** Statements like "migrations in this repository
carry a project-boundary trigger" are neither advice nor prohibition. They are invariants,
they are mechanically checkable, and violating one is a defect rather than a missed
optimisation. Collapsing them into "positive" loses that.

**Three of the five candidacy tiers still have no domain content type.**
`memory_candidacy_funnel.go`'s package doc says so directly: mechanical rule, routing
evidence, and advisory pattern have no `MemoryArtifactContent` payload at all, so the funnel
can classify observations it cannot store — which is the real reason `MEM-012a` has no
caller. **§4.5 specifies all three**, which is what unblocks the funnel. Adding them widens
the `kind` CHECK on two tables and the exhaustive switch in
`MemoryArtifactContent.Validate` (`memory.go:905`); see Appendix A.11 for the blast radius.

## 4.3 Ascent — the write path

```
════════════════════════════════════════════════════════════════════════════════
 ① CAPTURE — two points, not one
════════════════════════════════════════════════════════════════════════════════

   ┌─ DURING THE RUN ──────────────────┐   ┌─ AT EPISODE CLOSE ────────────────┐
   │ a named gate fails                │   │ status = closed                   │
   │  assembly · atom-verification ·   │   │ AND outcome = accepted            │
   │  end-to-end · adversarial ·       │   │   └─ else NO-OP: mint nothing.    │
   │  any of the 35 checks             │   │      A rejected or abandoned      │
   │                                   │   │      episode established nothing. │
   │ yields ▸ NEGATIVE                 │   │ yields ▸ POSITIVE                 │
   │        ▸ CONSTRAINT               │   │        ▸ CONSTRAINT               │
   └──────────────┬────────────────────┘   └────────────────┬──────────────────┘
                  └──────────────────┬──────────────────────┘
                                     ▼

════════════════════════════════════════════════════════════════════════════════
 ② L0 · EVIDENCE OF RECORD          durable · addressable · citable
════════════════════════════════════════════════════════════════════════════════

   validation_run_intents / validation_run_results · attempt records ·
   normalised failures · diffs · counterexample inputs · redacted tool output

   ▸ authority lives here and ONLY here
   ▸ never enters a context window — the floor is L1
   ▸ every layer above cites back to these rows by id
   ▸ REDACTED at capture, per AGENTS.md:535 (defect D6)
                                     │
                                     ▼

════════════════════════════════════════════════════════════════════════════════
 ③ ADMISSION — four checks in order; a refusal is logged, never silent
════════════════════════════════════════════════════════════════════════════════

   1 ▸ SOURCE ADMISSIBLE?
         agent-self-report ─► strength = none, can never authorise
         unapproved repository text ─► refuse (prompt-injection path)
   2 ▸ ATTRIBUTED?
         produced work tied to the declarations THIS run changed
         tri-state: attributed / not-attributed / not-applicable
   3 ▸ CONTESTED, WHERE REQUIRED?
         required for ▸ advisory pattern ▸ regression case ▸ routing evidence
         NOT required  ▸ workspace fact  ▸ mechanical rule
   4 ▸ STRONGEST EXPRESSIBLE TIER?
         mint at the strongest tier the observation supports;
         a weaker tier needs a recorded reason the stronger one couldn't carry it

         ── this is memory_candidacy_funnel.go · 448 lines · MEM-012a: no caller ──

         admitted ──┐                     refused ──► reason code, stop
                    ▼

════════════════════════════════════════════════════════════════════════════════
 ④ L1 · EAGER — deterministic transform · replay grade: mechanical
════════════════════════════════════════════════════════════════════════════════

   POSITIVE    attributable passed checks — build cmd, test cmd, file→test map
   NEGATIVE    the redacted counterexample + failing assertion + exact cmdline
               (L1 is terminal for descent, so it must be complete enough to
                end one)
   CONSTRAINT  the predicate a validator / lint / compiler can already name

   STAMP ▸ level = 1
         ▸ derived_from → the L0 rows
         ▸ base SHA-256
         ▸ derivation-rule id + version
         ▸ polarity · kind · projection version
         ▸ deterministic idempotency key (Appendix A)
                                     │
                                     ▼
   DEDUPE — normalised identity, bounded scan, fails loud rather than truncating
         ├─ no match ─► mint new artifact + revision @ candidate
         └─ match    ─► reconfirm the live successor
                                     │
                                     ▼
   EVIDENCE + PROOF
         record supporting evidence (source, strength)
         ── D2 GUARD: evidence must pass ConfirmsMemoryArtifactIndependently
            against the candidate's own forming evidence family ──
         AuthorizeMemoryArtifactMaturityGrant(revision, evidence)
           ├─ ≥1 corroborated, non-self-report, independent ─► proof BOUND to
           │                                                   this revision
           └─ otherwise ──────────────────────────────────► stays candidate
                                     │
                                     ▼
                          candidate ──► VALIDATED
                                     │
                    ── D11 GUARD: promotion ABOVE L1 additionally
                       requires k-recurrence, same as negatives ──
                                     ▼

════════════════════════════════════════════════════════════════════════════════
 ⑤ Ln · LAZY, ASYNCHRONOUS — never on the read path (defect D9)
════════════════════════════════════════════════════════════════════════════════

   TRIGGER TO MATERIALISE
     family retrieved ≥ k times   OR   descent traffic through it > threshold
     evaluated OFF the read path; enqueued, not executed inline
                                     │
                                     ▼
   PROJECTION over a UNIFORM L(n−1) base        (mixed-level bases are illegal)

   TRANSFORM ADMISSION — the ladder is only as tall as replayability allows
     deterministic rollup ................. mechanical-rule-check ......... ✓
     model transform + citation check ..... §4.12 ② ...................... ✓
     model transform, unchecked ........... agent-self-report ............. ✗
                                            └─ chain ENDS. Descent-only
                                               material. Never authority.

   KIND IMMUTABILITY (defect D7): a projection whose kind differs from its base
   is a NEW artifact id linked by derived_from, never a new revision.

   POLARITY CEILINGS
     positive   ─────────────────────────────► climbs to L4
     constraint ─────────────────────────────► climbs to L4
     negative   ──► STOPS AT L2               a counterexample compressed is a
                                              counterexample destroyed
```

## 4.4 Negative lifecycle — the only memory type with a designed exit

```
   negative @ L1
        │  recurs k times · reproducible input · stable oracle ·
        │  demonstrated failure · expected outcome
        ▼
   PROMOTION TEST — propose-and-execute, never propose-and-judge (§4.12 ③)
        run the proposed test at the OLD revision ──► must FAIL
        run it at the NEW revision ────────────────► must PASS
        run it twice at each ──────────────────────► must AGREE
        the test is a file ────────────────────────► exists
        └─ all four §31 conditions proven mechanically; no model judgment trusted
        ▼
   MINT accepted-regression-case  (new artifact id; kind is immutable — D7)
        │  link derived_from → the negative
        ▼
   executable test in the suite
        │
        ▼
   RETIRE the negative ── the suite now enforces it at zero context cost
```

A negative still sitting in memory after k recurrences is a failure to mechanise it, and
should be reported as one. This is what bounds negative-memory growth; without it, negatives
accumulate until they consume the whole injection budget.

## 4.5 Learning from the agent — hypothesis capture and the promotion ladder

### The requirement, and the collision

The system should learn everything the agent experiences and reuse it. The architecture
pins `agent-self-report` to `EvidenceStrengthNone` and refuses to let it authorise anything
(`memory.go:150`, `:220`). Both are right, and they are not actually in conflict once the
two roles are separated:

> **The agent's narrative is the richest source of candidate lessons in the system. It is
> never the thing that validates one.**

So nothing the agent produces is discarded. Everything it produces enters as a
**hypothesis**, and the system then tries to *earn* each hypothesis mechanically. What was
missing was not the capture — `ObservationHypothesisContent` already exists with `Strength`
structurally pinned to none (`memory.go:854-886`) — it was the ladder out.

### What is currently thrown away

Extraction fires only when `status = closed AND outcome = accepted`
(`episode_lifecycle.go:407`). `EpisodeOutcome` has four values —
`accepted`, `rejected`, `abandoned`, `unresolved` (`episode.go:79-82`). Three of the four
produce nothing at all. And even in an accepted episode, only the accepted work is read:
the failed attempts inside it are discarded.

| Source | Today | Should yield |
| --- | --- | --- |
| Accepted episode, accepted attempt | facts | facts (unchanged) |
| **Failed attempts inside an accepted episode** | **discarded** | negatives, hypotheses |
| **Rejected episode** | **discarded** | negatives, hypotheses — never positives |
| **Abandoned / unresolved episode** | **discarded** | hypotheses; routing evidence about where it stalled |
| **Gate failures** | discarded | negatives (§4.4, Phase 4) |
| **The agent's own narrative** | discarded | hypotheses |
| **Tool-call trace: what it read, what it tried, dead ends** | discarded | routing evidence (`spend`) |
| **Clarification questions asked** | discarded | hypotheses about recurring ambiguity |

The rule that makes this safe is the one already in the code: a non-accepted episode
established nothing worth minting a **positive** from. It says nothing about negatives or
hypotheses, and treating "no positives" as "nothing" is why three-quarters of the outcome
space currently teaches nothing.

### Capture

Everything above lands as `observation-hypothesis`, at `candidate` maturity,
`navigation` domain, `EvidenceStrengthNone`, L1, with the episode and attempt it came from.
No admission argument is needed because a hypothesis claims nothing — which is exactly why
capture can be cheap and total.

Three guards at capture — note the middle one, which the earlier draft omitted:

- **Redacted**, like every other free-text field (D6).
- **The §4.11b form gates still apply.** "No admission argument" means the *source* gate
  (§4.3) is waived, because a hypothesis claims nothing. It does not waive Q1, Q3, or Q5: a
  hypothesis naming a temp path is as unmatchable as a fact naming one, and total capture
  without a form gate is how the store fills with things that can never fire.
- **Deduped by normalised statement** — an agent that says the same thing in forty episodes
  produces one hypothesis with forty supporting episodes, not forty hypotheses. This is the
  existing `NormalizedMemoryFactIdentity` path, and it is what makes route ③ below work.

### The promotion ladder — four ways out, ranked by cost

A hypothesis is inert: never injected on a first attempt, never authority, `navigation`
domain. It leaves that state by earning it, through exactly four routes. They are tried in
cost order, and each one is mechanical.

```
   observation-hypothesis  (agent said it · strength none · inert)
        │
        ├─① MECHANISE ─────────────────────────────────────────────────────
        │    Can it be expressed as a checkable predicate?
        │    → mint mechanical-rule, run in WARN mode against accepted
        │      revisions, measure false positives (MEM-015's governance)
        │    → clears the bar ⇒ correctness domain, injectable anywhere
        │    Cheapest, strongest, and the preferred outcome.
        │
        ├─② REPRODUCE ─────────────────────────────────────────────────────
        │    Can it be turned into a failing test?
        │    → §4.4's propose-and-execute: FAIL at old rev, PASS at new,
        │      agree on repeat
        │    → becomes accepted-regression-case, then a suite test,
        │      then the memory retires
        │
        ├─③ CORROBORATE ───────────────────────────────────────────────────
        │    Has the same normalised statement recurred across k episodes
        │    that did NOT see each other?
        │    → independence checked by ConfirmsMemoryArtifactIndependently
        │      against the evidence family (memory.go:1309)
        │    → independent recurrence is real evidence even for a
        │      self-reported claim: one agent's narrative cannot explain a
        │      correlation across episodes with disjoint exposure
        │    → promotes to advisory-pattern, still send-back-only
        │
        ├─④ EXPERIMENT ────────────────────────────────────────────────────
        │    Nothing above applies. The only remaining evidence is a test.
        │    → inject via the send-back for its indexed gate, after that
        │      gate has already failed (MEM-018)
        │    → record the clean/exposed arm pair (MEM-021), void on rung
        │      change (MEM-G11)
        │    → survives the comparison ⇒ advisory-pattern stays; fails it
        │      ⇒ quarantine, which is terminal
        │
        └─⑤ EXPIRE ────────────────────────────────────────────────────────
             None of the four after N exposures, or M episodes with no
             recurrence ⇒ retire. Not a failure — an honest "this never
             became knowledge."
```

**Route ③ is the one that makes "learn from the agent" real.** A single agent saying "this
codebase wants narrow interfaces" is narrative. The *same normalised statement* arising in
twelve episodes whose evidence families are disjoint is a signal about the repository, and
the correlation is not explained by any one agent's account of itself. The independence
check already exists and already refuses when exposure is unknown
(`ErrMemoryArtifactExposureUnknown`) — which is precisely the guard that stops a hypothesis
the agent saw injected from "recurring" in the next run and confirming itself.

**Expiry is not optional.** Without ⑤ the hypothesis store grows without bound and every
retrieval pays for it. It is the same bound §4.4 puts on negatives, for the same reason.

### The three missing content types

`memory_candidacy_funnel.go`'s package doc records that three of the five §31 tiers have no
`MemoryArtifactContent` payload, which is the real reason `MEM-012a` has no caller: the
funnel can classify observations it cannot store. Specified here.

**`MechanicalRuleContent`** (`MEM-015`) — `correctness` domain, climbs to L4:

```go
type MechanicalRuleContent struct {
    Repository      RepositoryID
    PredicateKind   string   // reuses the applicability-predicate vocabulary
    PredicateJSON   string   // the machine-checkable form
    StatementRedacted string // human rendering; never the checked artefact
    Mode            string   // "warn" | "enforce" — warn by default, MEM-015
    ReplayAcceptedRevisions int  // how many accepted revisions it replayed clean against
    FalsePositiveCount      int
}
```

The two counters are the promotion bar, stored on the artifact rather than recomputed, so
`Mode` can never move to `enforce` without the evidence sitting beside it.

**`RoutingEvidenceContent`** (`MEM-022`) — `spend` domain, and structurally barred from any
correctness gate by the domain axis:

```go
type RoutingEvidenceContent struct {
    RoutingKey        string  // MEM-022's versioned projection
    ProjectionVersion string  // MEM-023 refuses cross-version reads
    RungObserved      string
    ReachedBy         string  // "seeded" | "climbed"  — §4.18's loop break
    Attempts          int
    Accepted          bool
}
```

**`AdvisoryPatternContent`** (`MEM-017`+) — `navigation` domain, send-back only, never L4:

```go
type AdvisoryPatternContent struct {
    Repository       RepositoryID
    IndexedGate      string  // MUST be one of pipeline.ModelBearingStages()
    StatementRedacted string
    OriginHypothesis MemoryArtifactID  // which hypothesis it was promoted from
    PromotedVia      string  // "corroborate" | "experiment" — route ③ or ④
    CleanExposedPairs int    // MEM-021 arms recorded
}
```

`IndexedGate` is validated against `pipeline.ModelBearingStages()` **at settings time**, per
`MEM-020`, so a pattern indexed against a stage that sends nothing back is a caught
configuration error rather than a control that silently does nothing.

### Reuse rules for the new tiers

| Kind | Domain | Planning | Implementation attempt 1 | Repair / send-back | Critic |
| --- | --- | --- | --- | --- | --- |
| `observation-hypothesis` | navigation | no | no | no — inert until promoted | no |
| `mechanical-rule` (warn) | correctness | no | no | yes | no |
| `mechanical-rule` (enforce) | correctness | **yes** | **yes** | yes | no |
| `advisory-pattern` | navigation | no | no | **only via the send-back for its indexed gate, after that gate failed** | no (`MEM-G05`) |
| `routing-evidence` | spend | rung/profile only | — | — | never |

`MEM-G10`'s exception stands: where a critic must see advisory material, its findings record
`influenced_by` and are excluded from confirming that pattern or its ancestors.

### What this does and does not deliver

It delivers total capture: nothing the agent experiences is thrown away, including the three
episode outcomes and the failed attempts that currently teach nothing. It delivers four
mechanical routes by which a self-reported observation can become reusable knowledge, and a
fifth by which it dies.

It does not deliver a shortcut. An agent's claim still cannot become authority by being
stated confidently, or by being stated often within one exposure family. That is the
constraint that makes the other 95 % of this document worth building, and buying total
capture by relaxing it would trade a system that learns slowly for one that accumulates
plausible errors quickly.

## 4.6 Invalidation

Reuses `CascadeMemoryArtifactInvalidationTransitively` as-is. This design supplies the
callers and the triggers; it specifies no new cascade behaviour.

```
   TRIGGERS   base SHA mismatch · supporting evidence moved (revision, toolchain
              binding, dependency version — MEM-011) · counterexample recorded
                                     │
                                     ▼
   QUARANTINE the artifact
        ├─► cascade over derived_from ── semantic dependants QUARANTINED
        ├─► flag over influenced_by ──── contextual descendants FLAGGED,
        │                                excluded from independent confirmation,
        │                                NOT auto-invalidated
        └─► past 5% of active artifacts ─► STOP. Assurance-owner review.

   quarantine is terminal · CanReachAuthority() = false, permanently
   a successor gets a NEW identity, no inherited confidence, the original
   counterexample, and fresh admission requirements
```

Base-hash mismatch is the mechanism `MEM-011` needs ("invalidate every extracted fact when
its supporting evidence moves"). It is not speculative machinery; it is what stops memory
ageing into claims about a repository that has changed.

## 4.7 Descent — the read path

```
════════════════════════════════════════════════════════════════════════════════
 ① FORECAST TIME — discovery and eligibility
════════════════════════════════════════════════════════════════════════════════

   ExactFingerprint ──► RunPreWorkGate

   DISCOVERY   deterministic channels, plus the guarded model channel (§4.12 ①)
        exact identity ▸ structured fields ▸ atom name ▸ atom documentation
        ▸ [MODEL: propose more]  ── proposal-only, closed output, abstainable
        └─► EVERY candidate logged, eligible or not

   ELIGIBILITY   all gates always run; first failure in order names the reason
        project ▸ toolchain ▸ dependency ▸ applicability
                ▸ invalidated-evidence ▸ assurance
                ▸ AUTHORITY-BEARING  ◂── NEW, defect D1
        ├─ rejected ─► decision row written NOW (a rejection is a final fact)
        ├─ eligible ─► NO decision row (eligibility ≠ influence)
        └─ zero eligible ─► fallback row · FellBack = true · not an error
                                     │
                                     ▼

════════════════════════════════════════════════════════════════════════════════
 ② ENTRY DEPTH — coordinator-computed, never model-proposed
════════════════════════════════════════════════════════════════════════════════

   from planning.BuildPlanningProfile  — D12: these two are MUTUALLY EXCLUSIVE
        RouteRiskFloor = 3 ............................. −1
        else if Uncertainty ≥ 40 ....................... −1
   also from the profile
        Complexity ≥ 6 ................................. −1
   from the run
        fingerprint has never recurred ................. −1
        model rung above the bottom .................... −1 per rung
   from history
        drill-through rate < 10% for this family ....... +1  ◂ CAPPED, see below

        entry_level = clamp(top_level + Σ, 1, top_level)

   THE RATCHET, AND THE BRAKE
     The drill-through term is a feedback loop with a bias. A higher entry level
     means a more compressed artifact, which gives the run less visibility into
     what it is missing, which SUPPRESSES the opportunity to trigger a descent —
     not because the family is sufficient, but because the run cannot see the
     gap. Low observed drill-through then pushes entry level higher again. This
     is D2's self-confirmation shape applied to calibration, and Part V's
     cold-start abstain rule does nothing once n is non-zero and the ratchet is
     already turning.

     Two brakes, both required:
       ▸ the drill-through term contributes at most +1 in total, ever — it can
         offset one risk signal, never compound into a climb;
       ▸ a declared PROBE FRACTION of runs per family enters at entry_level − 2
         regardless of history, so the compressed state is periodically checked
         against the explicit one. This is MEM-028's exploring-fraction idea
         applied to depth rather than rungs, and like MEM-028a it decays toward
         a floor and never to zero.
     A family whose probes keep descending is a family whose compression is
     lossy, and that is only observable if the probes happen.

   ▸ harder / less certain / higher blast radius ─► start MORE explicit
   ▸ routine and recurring ─► start at the top and pay nothing
   ▸ lives in internal/planning beside BuildPlanningProfile, as a pure function
     over the profile plus a routing-key statistics struct — testable without
     storage, and unreachable by a model
                                     │
                                     ▼

════════════════════════════════════════════════════════════════════════════════
 ③ CLEAN-ROOM COHORT — reuse, do not reinvent (defect D5)
════════════════════════════════════════════════════════════════════════════════

   ≥15% of eligible tasks, or one whole project, PERMANENTLY unexposed.
   Never relabelled. Not a decaying fraction.
   Clean-room tasks may still use mechanically verified atoms, rules, and
   regressions; they never receive advisory patterns or their descendants.
                                     │
                                     ▼

════════════════════════════════════════════════════════════════════════════════
 ④ SURFACE POLICY — one model entry point; five surfaces decide what it sees
════════════════════════════════════════════════════════════════════════════════
```

`internal/pipeline/stages.go:222` declares 41 stages (`StageMoleculeRegistration Number = 41`), but
`internal/pipeline/escalation.go:32` is explicit: *"There is exactly one model entry point
in the run — the implementation loop."* Four gates can send work back —
`assembly`, `atom-verification`, `end-to-end-tests`, `adversarial`. So "which pipeline
layer to inject at" is not a question about stages; it is a question about the five
surfaces already declared in `llmMemoryPolicies` (`internal/coordinator/run_lessons.go:93`).

| Surface | Inject | Entry | Floor | Polarity admitted | Budget |
| --- | --- | --- | --- | --- | --- |
| `planning` | yes | L4 | L3 | positive + constraint, **and only if it clears the mechanical-rule bar** (D4) | 1 K |
| `implementation` | yes | L3 | L1 | same bar on attempt 1; all polarities from attempt 2 | 4 K |
| `repair` | yes | **L2** | L1 | all, reranked against the live gate | 12 K |
| `routing` | no | — | — | consumes *statistics* about memory, never its content | — |
| `independent-verification` | no | — | — | `PreserveIndependence`. Escape hatch (`MEM-G10`) needs an explicit reason code and marks the finding contaminated | — |
| `descent-response` *(new)* | on request | requested | L1 | all | from `TraversalBudget` |

Notes on the non-obvious rows:

- **The filter at `planning` is replayability, not polarity.** A mechanically checkable
  negative belongs there — a wrong decomposition is paid on every rung of every attempt,
  which is `MEM-019`'s own reasoning. A narrative negative never does.
- **`repair` enters at L2, not L3.** By definition a gate already failed, so the top-level
  rule has been shown not to hold for this case. Starting repair at L4 spends a turn
  re-learning what the run just disproved.
- **`descent-response` is its own surface** because material arriving through an explicit,
  priced, justified request has different provenance from material pushed at a run.
  Conflating them makes the drill-through statistics uninterpretable.

## 4.8 The attempt loop

```
   inject at the surface's entry level ──► ATTEMPT N
        │
        │  record EXPOSURE VECTOR ─ (surface, level, polarity,
        │  artifact-set hash, projection version). Presentation only.
        │  Exposure is not influence and is never claimed as such.
        │  ── requires a new per-injection table; the existing
        │     episodes.advisory_exposure boolean cannot carry it (Appendix A)
        ▼
   41 gates run · 4 of them can send work back
        │
        ├── all pass ─────────────────────────────────► ACCEPT
        │                                               record: 0 descents
        │
        └── a named gate fails
              │
              ▼
        DESCENT TRIGGER — mechanical, each with a reason code
              gate-failure    the failing gate indexes this artifact
              agent-request   explicit · names artifact + gate + expectation
              staleness       base content hash moved
              ─────────────── deferred until multi-item retrieval is observed:
              contradiction   two presented items disagree ─► descend BOTH to
                              the level where their bases diverge
              underspecified  the predicate evaluates UNKNOWN for this
                              fingerprint
              │
              ▼
        SKIP-DESCENT CHECK
              historical drill-through→accept rate for (gate × family)
              below threshold?  ── yes ──► don't spend it. Go climb.
              │ no
              ▼
        TraversalBudget.spend(ONE artifact, ONE level)
              bounds  cost derived from provider_price_components (D13) ·
                      per-step cost · descent count · max depth per gate ·
                      FloorLevel = 1
              stops   cost · descents · depth · floor · already-at-floor ·
                      base-quarantined · refused
              │
              ├─ GRANTED ─► inject L(n−1) for THAT ARTIFACT ONLY,
              │             on the SAME rung ──────────────► retry ─┐
              │                                                     │
              └─ REFUSED or EXHAUSTED ───┐                          │
                                         ▼                          │
                            MODEL LADDER CLIMB                      │
                              Luna ──► Terra ──► Sol                │
                              ▸ CARRY descended context up          │
                              ▸ VOID the efficacy pair (rung        │
                                changed ⇒ confirms nothing,         │
                                MEM-G11) — void the measurement,    │
                                never the tokens                    │
                              ▸ reset the per-rung descent allowance│
                                         │                          │
                                         └──────────► retry ────────┤
                                                                    │
        top rung AND floor reached ──► ESCALATE TO A PERSON,        │
                                       descent path as the ledger   │
              ◄───────────────────────────────────────────────────── ┘
```

**Ordering rule.** Descend before climbing. A descent buys explicitness at the current
rung's price; a rung climb multiplies the price of the whole remaining attempt. The exact
crossover must be computed from `provider_price_components` (D13), not asserted.

Descent is **per-artifact, per-level, per-gate** — never a whole-context drop. Dropping the
entire context a level multiplies cost by `K` across items that were fine, and destroys the
attribution of what helped.

## 4.9 Completion turn

```
   codeflux-memory-influence {candidate_id, action: used|adapted|rejected,
                              justification}

   ▸ structurally refused for any candidate that was never eligible
     (retrievalgate.RecordAgentInfluence)
   ▸ nothing inferred from a green build, matching source, or planner intent
   ▸ EXPOSURE ≠ INFLUENCE ≠ EFFICACY — three facts, three records
   ▸ every exposed artifact gets a supporting-episode row AT INJECTION TIME,
     or independent confirmation silently breaks later (defect D2)
```

## 4.10 Guarded model gates

### The one rule

**A model may narrow, order, or propose. It may never admit, authorize, or finally reject.**

The reason is failure asymmetry. A model that wrongly *drops* a candidate costs reuse —
measurable, recoverable, visible as a miss. A model that wrongly *admits* one manufactures
authority out of narrative, which is what every structural barrier in
`internal/domain/memory.go` exists to prevent.

### Five guards, all mandatory

1. **Monotone direction.** Every gate is declared *subtractive-only*, *ordering-only*, or
   *proposal-only*, enforced by the signature rather than by convention — a subtractive
   gate returns `keep []ID` whose result must be a subset of its input, checked by the
   caller. This is the technique `EvaluateAssurance` already uses: the parameter list makes
   the wrong answer unrepresentable.
2. **Closed choice.** The model selects from an enumerated set it was handed. No free-text
   identifiers. An invented id does not resolve and is a caller error, not a decision.
3. **Abstain is first class and fails closed.** `unknown` is a valid, expected output with
   a required reason string — the Known/UnknownReason pattern used throughout this
   codebase. `unknown` always resolves to the deterministic default, never to "allow".
4. **The verdict is never evidence.** Every model gate output is recorded as
   `EvidenceSourceKindAgentSelfReport` at `EvidenceStrengthNone`, which
   `SupportingEvidenceRecord.Validate` already enforces structurally. A model verdict
   physically cannot accumulate into a maturity grant. This is what makes the scheme safe:
   the gates can be wrong without corrupting authority.
5. **Stamped and replayable.** Temperature clamped to greedy; model id, model version,
   prompt-template version, and input hash stored with every verdict. A verdict that cannot
   be attributed to an exact model and prompt is unauditable, and this codebase versions
   everything else.

Operationally: a model gate **never blocks the run**. Timeout, unavailability, or malformed
output → abstain → deterministic default. A gate error is never a rejection.

### The reusable contract

```
ModelGate
  direction     subtractive | ordering | proposal        ← enforced by signature
  input         a closed, enumerated, already-eligible set
  output        subset | permutation | proposal + abstain-with-reason
  oracle        what mechanically checks the output, or "advisory-only"
  evidence      always agent-self-report / strength none
  rung          cheapest (Luna). A gate needing Sol is a gate that shouldn't exist.
  mode          shadow → advisory → live, governed (below)
  measured      disagreement rate · false-veto rate · abstain rate · cost
```

### Where they go, ranked by value over risk

| # | Insertion point | Direction | Mechanical oracle | Why it pays |
| --- | --- | --- | --- | --- |
| 1 | Discovery channel | proposal | all six eligibility gates run unchanged | Slots into an existing typed seam; zero new trust |
| 2 | Derivation L(n−1) → Ln | proposal | **citation check** | The compression the whole cascade needs |
| 3 | Presentation ranking | ordering | none needed — cannot change the set | Replaces an arbitrary prefix with a reasoned one |
| 4 | Descent target selection | subtractive | choice is from the presented set only | Gate→artifact indexing is currently coarse |
| 5 | Negative → regression case | proposal | **write the test and run it** | Turns judgment into execution |
| 6 | Contradiction detection | proposal | triggers a descent, invalidates nothing | Deterministically near-impossible |
| 7 | Applicability veto | subtractive | veto rate measured, auto-demoted | The predicate table is empty today |

**Never:** entry depth (the planning profile computes it deterministically), maturity
transitions, evidence grading, redaction (a missed secret has no oracle), project-boundary
checks, and anything on a `PreserveIndependence` surface.

### ① Model as a discovery channel

`AGENTS.md` already draws the line this needs: *"Vector similarity may discover candidates;
it never establishes compatibility, validity, assurance, or permission."* A model is a
better discovery channel than similarity search and lands in the same typed slot — add
`DiscoveryChannelModelProposed` beside `DiscoveryChannelExactIdentity` and
`DiscoveryChannelStructuredFields` (`internal/retrievalgate/reasons.go:45`).

Every proposed candidate runs the full deterministic gate sequence unchanged. The model can
be wrong constantly and the worst outcome is wasted gate evaluations, which are cheap and
already logged. This is also the most plausible unblock for `LAD-002`: recall has never
fired partly because deterministic discovery is narrow, and this widens discovery without
widening trust.

### ② Citation-checked derivation

"Model transform plus replay comparison" is not implementable as stated. Replace with a
mechanical check:

> Every statement in a derived layer must carry the id of the L(n−1) row it comes from. A
> deterministic checker verifies, per citation: the id exists; it belongs to the same
> project and repository; it is not deleted or quarantined; and the statement's
> **structured fields** match the cited row's fields exactly. Any uncited statement, or any
> citation that fails a check, **fails the whole derivation**. No partial acceptance.

This converts "trust the summary" into "the summary is a lossy index over rows, and the
index is verified". It also gives the derived layer its descent path for free: every
statement already knows what it resolves to. And it satisfies `EXT-014`'s extraction
verbatim — *"a summary layer is navigational only, with every statement resolving downward
to the evidence beneath it and none of it carrying authority."*

### ③ Propose-and-execute, never propose-and-judge

`MEM-014` asks whether a failure has a reproducible input, a stable oracle, a demonstrated
failure, and an expected outcome. Do not ask a model to assess those four. Ask it to write
the test, then run it — see §4.4. All four conditions are proven mechanically, the model's
judgment is trusted nowhere, and the artifact produced is an executable test rather than a
memory.

This pattern generalises: **wherever a model gate would judge, check whether it can instead
propose something executable.**

### Shadow governance

`MEM-015` already defines the promotion path for a new rule-like check: *warn by default,
replay against accepted revisions, and a false-positive measurement*, explicitly shared
rather than rebuilt. A model gate is one of those.

```
  SHADOW          runs on every eligible decision · verdict logged · outcome unaffected
     │            measured against the deterministic path it would replace
     ▼
  ADVISORY        verdict shown in the ledger · still does not change the outcome
     │            promotion bar: disagreement rate stable, false-veto rate under
     │            threshold, abstain rate not degenerate (a gate abstaining 90% of
     │            the time is a gate that is not working)
     ▼
  LIVE            affects the outcome, in its declared direction only
     │
     └─ auto-demote to ADVISORY when false-veto rate crosses back over threshold
```

Shadow mode is also the one measurement in this design that is **not** blocked on run
volume (D3): it produces data on runs that are happening anyway, with no holdout arm and no
control group.

## 4.11 Truth, effectiveness, and the feedback ledger

### Truth and effectiveness are orthogonal, and conflating them is the trap

```
                     EFFECTIVE                      INEFFECTIVE
                ┌──────────────────────────┬──────────────────────────┐
                │ the goal                 │ true but useless         │
        TRUE    │ "run go test ./..."      │ "this repo uses tabs"    │
                │ keep, rank high          │ keep, rank down, cheap   │
                ├──────────────────────────┼──────────────────────────┤
                │ ◆ THE DANGEROUS QUADRANT │ harmless                 │
       FALSE    │ wrong claim that         │ wrong and never          │
                │ correlates with success  │ retrieved                │
                │ QUARANTINE               │ expire                   │
                └──────────────────────────┴──────────────────────────┘
```

The bottom-left quadrant is why **effectiveness can never be the truth test**. A memory
saying "always add a mutex here" can be wrong about why and still sit in every run that
passes. Measure the two separately, respond to them differently:

> **Truth failures act immediately and harshly — quarantine. Effectiveness failures act
> slowly and gently — demote in ranking.** A false memory is a correctness risk; an
> ineffective one is only a cost.

### Verifying truth — five oracles, strongest first

| # | Oracle | Applies to | Cost | Verdict strength |
| --- | --- | --- | --- | --- |
| ① | **Re-execution** — run the claim again at the current revision | reviewed-command, execution-recipe, file-to-test-mapping | one command | decisive |
| ② | **Replay** — run the predicate against accepted revisions, count false positives | mechanical-rule, repository-convention, applicability predicates | bounded batch | decisive |
| ③ | **Passive falsification** — a run produces evidence that contradicts the claim | anything with a checkable claim | **free** | decisive |
| ④ | **Staleness** — base content hash moved | any projection | free | not truth; truth *risk* |
| ⑤ | **Curator verdict** — a person marks it wrong | anything | human time | authoritative, low volume |
| ⑥ | **Mutual contradiction** — another memory cannot both be true (§4.11c) | anything with a collision key | **free** | proves one is false, not which — opens a contradiction, never quarantines alone |
| — | *no oracle exists* | advisory-pattern, observation-hypothesis | — | — |

**③ is the one that changes the design.** A run that executes `go test ./...` and gets a
failure has just produced evidence bearing on the reviewed-command memory that claims it
passes. That evidence is already being generated, already durable in
`validation_run_results`, and currently thrown away. A **falsification watch** matches new
validation results against the claims of live memory artifacts and files a contradiction
when they disagree. No new runs, no scheduled sweeps, no model — just reading what already
happened and noticing that memory disagrees with it.

**And the row with no oracle is the load-bearing one.** It gives the domain axis its
justification rather than leaving it a taxonomy choice:

> **Authority requires falsifiability.** A claim that cannot in principle be shown false
> can never exceed `navigation` domain, and therefore can never inform a correctness gate.

That is why advisory patterns are permanently weaker than mechanical rules, stated as a
property of the claim rather than a policy about the tier.

### Capturing feedback — most of it already exists and nothing reads it

`RecordEpisodeMemoryInfluence` writes an `InfluenceDisposition` for every candidate —
`influenced`, `retrieved-only`, or **`rejected` with a justification**
(`internal/retrieval/influence_report.go:17-32`). Two read functions exist,
`ListTaskMemoryInfluence` and `ListEpisodeMemoryInfluence`, and **neither has a production
consumer**. The system asks the agent what it thought of every memory it was shown, stores
the answer durably, and then acts on none of it.

That is the cheapest feedback in the whole subsystem and it is already paid for.

| Signal | Source | Already stored? | Read today? | Bears on |
| --- | --- | --- | --- | --- |
| used / adapted | influence report | yes | no | effectiveness |
| **rejected + justification** | influence report | yes | **no** | both — a consistent rejection reason is often a truth claim |
| gate outcome after injection | attempt records | yes | no | effectiveness |
| drill-through | `memory_descent_events` (A.4) | new | — | effectiveness |
| contradicting validation result | `validation_run_results` | yes | **no** | **truth** |
| base-hash movement | revision column (A.1) | new | — | truth risk |
| curator verdict | `memory_curation_events` (A.7) | new | — | truth |
| clean/exposed arm pair | `MEM-021` | no | — | effectiveness |

Five of the eight signals are either already stored or free to derive. The feedback problem
is not a capture problem; it is a **consumption** problem.

### The scorecard

A per-artifact **derived view**, computed from the event tables — never stored mutable
state, which would drift from the events it summarises:

```
  TRUTH           verifications passed / failed        (oracles ① ② ③)
                  open contradictions                  (③, unresolved)
                  staleness distance                   (④)
                  curator verdict                      (⑤)

  EFFECTIVENESS   exposures
                  used / adapted / rejected            (influence report)
                  drill-through rate
                  attempts-to-accept Δ vs clean room   (needs volume, D3)
```

And the response table, which is where the asymmetry becomes mechanical:

| Condition | Action | Why this severity |
| --- | --- | --- |
| Any verified falsification | **quarantine immediately**, cascade per §4.6 | Terminal. One counterexample settles a universal claim |
| Curator marks wrong | **quarantine**, counterexample = the curator's reason | Human verdict outranks accumulated statistics |
| Base hash moved, re-derivation differs | quarantine the projection, mint successor | §4.13 |
| Rejected k times with a **consistent** justification | **open a contradiction** for a person, and demote meanwhile | Consistency is the signal. Varied reasons are noise; the same reason repeatedly is a claim about the memory |
| Rejected k times with varied justifications | demote in ranking only | Probably wrong *for these tasks*, not wrong |
| High drill-through | demote; flag the level as lossy | The compression lost something, not the fact |
| Never used, never rejected, k exposures | demote, then expire | True-but-useless. Cheapest failure mode; treat it cheaply |

Note the fourth row. An agent that rejects a memory with the same justification five times
is telling you something a statistic cannot: not "this did not help" but "this is wrong, and
here is why." That is a truth signal arriving through an effectiveness channel, and it is
the reason the justification text must be stored and read rather than just the enum.

### What counts as an exposure — resolving the descent/response ambiguity

The design has two things that both look like "the agent asked for a memory", with opposite
feedback treatment. The discriminating rule, stated explicitly because it was previously
only implied:

| | In-run descent | Out-of-band traversal |
| --- | --- | --- |
| Trigger | a gate failed in an active attempt (§4.8) | agent research outside the gate loop; a person in the inspector |
| Injected into a live attempt? | **yes** | no |
| Exposure vector recorded? | **yes** | no |
| Counts toward clean/exposed cohorts? | **yes** | no |
| Logged as | exposure event + `memory_descent_events` | `memory_traversal_events` only (A.9) |

**The test is whether the material entered an attempt's context, not who asked for it.** A
descent granted through the `descent-response` surface during an attempt is an injection and
is exposure-tracked like any other. A person browsing lineage in the inspector is not, and
recording it as one would contaminate the clean-room cohort with material somebody pulled up
while debugging.

## 4.11a A/B and efficacy

Amended per D3 and D5. The Permanent Clean Room is the control arm; there is no new
randomisation axis.

### What can and cannot be compared

| Comparison | Valid? | Why |
| --- | --- | --- |
| Attempt N (clean) vs N+1 (exposed) | Paired only | N+1 inherits N's edits and failure output (`MEM-021a`). Shows an advisory helped *given* a failure; never whether it should have been injected at attempt 1 |
| Clean-room cohort vs exposed population | Yes | The only real control, and it already exists in spec |
| Shadow-mode model gate vs deterministic path | Yes | No control group needed; the comparison is internal to one run |

### Metrics

| Metric | Definition | What it decides | Blocked on volume? |
| --- | --- | --- | --- |
| Drill-through rate | descents ÷ exposures, per artifact | Which rules are hollow | **No** |
| Shadow disagreement rate | model gate vs deterministic path | Whether a gate may go live | **No** |
| Per-level yield | P(gate passes ∣ descended to level n) | Whether a level earns its slot | Yes |
| Attempts-to-accept Δ | clean-room vs exposed, same routing key | Whether memory helps at all | Yes |
| Cost Δ | tokens × rung price, descent spend included | Whether it helps *net* | Yes |
| Negative block rate | a negative refused X; a later attempt did X and was accepted | False-positive negatives — the dangerous failure | Yes |
| Staleness half-life | validations → first base-hash mismatch, per family | Re-derivation cadence | Partially |
| Retirement rate | negatives promoted to regression cases | Whether mechanisation is flowing | Yes |

**Void a pair when:** the rung changed (`MEM-G11`); the fingerprint changed; the artifact
was revised between arms; the base hash moved; the projection version was bumped. A void
pair confirms nothing and is excluded, not down-weighted.

**Key everything by projection version** (`MEM-023`), or two populations that were never
comparable get blended.

**Report intervals, and refuse to act on a wide one.** At one developer's run volume,
per-key significance is slow. The design must degrade honestly: no auto-pruning of a level
and no auto-shift of entry depth on small `n`. Drill-through rate and shadow disagreement —
the two that need no control group — carry the load until volume exists.

## 4.11b Quality gates — refusing and retiring a badly-learned memory

### The third failure mode

§4.11 covers two. This is the third, and it is orthogonal to both: a memory can be
**perfectly true, potentially useful, and still malformed as a memory.**

| Mode | Question | Response | Section |
| --- | --- | --- | --- |
| False | Is the claim wrong? | quarantine, immediately | §4.11 |
| Ineffective | True, but does it help? | demote, then expire | §4.11a |
| **Badly learned** | **Is it usable as a memory at all?** | **refuse at mint; retire if it slipped through** | here |

"The build command in `/tmp/run-8f3a2/repo` is `go build ./...`" is true. It is also
worthless: bound to a path that will never exist again, it can never match, and it occupies
a retrieval slot forever. Nothing in §4.11 catches it, because there is nothing to falsify
and nothing to measure — it simply never fires.

### The asymmetry that sets the bar

Refusing to mint is **cheap and reversible**: the evidence stays in L0, addressable and
citable, and the memory can be minted later when better-formed. Minting a bad one is
**expensive and near-permanent**: it consumes ranking slots on every future retrieval, it
pollutes the corroboration counter for route ③, and the only exit is quarantine, which is
terminal.

§31 already states the principle for the acceptance signal — *"extract nothing is the
correct default whenever the acceptance signal is absent or ambiguous, not merely the cheap
one."* This extends it to form:

> **Minting is not the safe default.** When a candidate is malformed, refusing costs one
> re-derivable memory. Admitting costs a permanent slot and a corrupted counter.

### Admission gates — all mechanical, all at mint

Run after the §4.3 admission funnel (which decides *whether the source may teach*) and
before dedupe (which decides *whether it is new*). This decides *whether it is well-formed*.

| # | Gate | Refuses | How it is checked |
| --- | --- | --- | --- |
| Q1 | **Volatile binding** | content contains a temp path, run id, episode id, PID, timestamp, or worktree path | token scan against the known-volatile set; the same list redaction already maintains |
| Q2 | **Vacuous predicate** | an applicability predicate that matches everything, or none at all | evaluate against a fixed sample of retained fingerprints; a predicate matching 100 % or 0 % discriminates nothing |
| Q3 | **Unrenderable** | the §4.20 template cannot produce a lead sentence from the structured fields | run the renderer at mint |
| Q4 | **Unfalsifiable at claimed domain** | `correctness` domain with no applicable truth oracle (§4.11) | oracle lookup by kind; demote to `navigation` rather than refuse |
| Q5 | **Stale on arrival** | bound to a repository revision already superseded when minted | compare binding revision to head |
| Q6 | **Self-derived** | its citation set reaches itself, or reaches an artifact whose evidence family contains this episode | `ConfirmsMemoryArtifactIndependently` |
| Q7 | **Near-duplicate** | not identical enough to dedupe, not different enough to be worth a slot | normalised-identity distance below threshold |

**Q3 is the cheapest and the most revealing.** The §4.20 renderer is a pure function of the
structured fields; if it cannot produce an imperative lead sentence, the fields do not
describe an actionable claim. *If you cannot say what was learned in one imperative
sentence, you have not learned it.* That turns the presentation format from a display
concern into an admission test, and it costs one function call.

**Q4 demotes rather than refuses**, because an unfalsifiable claim is still legitimate
navigation material. This is invariant 51 enforced at mint rather than discovered later.

### Every refusal is recorded

A refused candidate writes a row with its gate and reason — never a silent drop. Part II-B
L3 is the precedent: *"produced atoms, registered none"* was recorded as a **skip** and that
is what kept the registry empty for a session, because *"a skip is what a reader scrolls
past."* A quality refusal that leaves no trace is indistinguishable from a capture path that
never ran, and the two need completely different fixes.

The refusal rate per gate is also the calibration signal: Q7 refusing 60 % of candidates
means the threshold is wrong, not that the extractor is bad.

### Post-mint quality failure — when to just fail it

For memories that slipped through, or degraded. Thresholds are starting values, recorded as
versioned settings so a later measurement has one place to argue with:

| Condition | Threshold | Action | Rationale |
| --- | --- | --- | --- |
| Never retrieved | 90 days **and** k comparable tasks ran | **retire** | Two conditions, because time alone punishes a quiet repository |
| Retrieved, never eligible | 20 retrievals, always gate-rejected for the same reason | **retire** | The gate is right and the memory is permanently inapplicable |
| Eligible, never presented | 50 evaluations, ranked out every time | demote to descent-only | It loses to better material every time; stop paying to evaluate it |
| Presented, never acted on | 20 exposures, 0 used/adapted | **retire** | True-but-useless, confirmed |
| Rejected with a consistent reason | 5 rejections, same justification | **open a contradiction**, demote meanwhile | Truth signal in an effectiveness channel (§4.11) |
| Drill-through every time | 10 exposures, ≥ 90 % descended | demote the level, keep the base | The compression is lossy — the *projection* failed, not the fact |
| Mechanical rule false positives | > 5 % of replays | **cannot leave warn mode**; at 20 % **retire** | `MEM-015` governance |
| Hypothesis, no route succeeded | N exposures, 4 `not-applicable` rows | **expire** (route ⑤, §4.5) | Honest "this never became knowledge" |

Two rules that keep this from becoming a purge:

- **Retirement is not quarantine.** Retiring says *this never earned its slot*; quarantine
  says *this was wrong*. Retirement carries no counterexample, does not cascade, and the
  same claim may be minted again later from better evidence under a new identity.
- **Quality failures never cascade.** A badly-learned projection retires alone; its base is
  untouched. Only truth failures propagate (§4.6).

### What must never auto-fail

Three cases stay with a person, because a mechanical rule would be confidently wrong:

1. **A memory with an open contradiction.** The contradiction is the question; auto-retiring
   answers it by deletion.
2. **Anything a curator has explicitly affirmed.** Human affirmation outranks accumulated
   statistics in both directions, not just for condemnation.
3. **The last surviving memory of its kind for a repository.** Retiring it means that
   repository knows nothing about that dimension, which is a bigger decision than any single
   threshold should make. Surface it; let a person decide.

### Why this is cheap to build

Q1, Q3, Q5, and Q6 are pure functions over data already at hand at mint. Q2 needs a sample
of retained fingerprints, which exists. Q7 needs the normalised-identity computation the
dedupe path already performs. The post-mint table reads the scorecard (§4.11) and needs no
new counters. **No new subsystem** — this is a predicate list in the admission path and a
query over the event tables, which is the shape Part II-B L5 says to prefer.

## 4.11c Collisions — when two memories disagree

### Two of the six cases are not collisions at all

Before the hard ones, dissolve the easy ones, because treating them as contradictions is how
a resolver becomes a mess:

- **Cross-domain** — `correctness` says "do X", `spend` says "X is expensive". Not a
  disagreement. The domain axis (§4.2) already forbids spend from informing a correctness
  decision, so correctness decides *what* and spend decides *how much to pay for it*.
  Resolution is structural and needs no rule.
- **Cross-level** — an L3 rule says "always X"; an L1 fact records X failing here. The
  specific beats the general because the general is a lossy projection *of* the specific.
  But this is not a contradiction to resolve — it is exactly the **descent trigger**
  (§4.8), and the durable answer is **narrowing** the L3 rule (§4.13), not choosing between
  them.

That leaves four real cases.

### The collision key, and why detection is deliberately incomplete

Two memories can only collide if they are about the same thing. Detecting that needs a
**collision key**: coarser than the normalised identity used for dedupe, which must be exact,
but fine enough to group claims about one subject — for a reviewed command, `(repository,
purpose)`; for a convention, its rule target; for a recipe, its applicability class.

Declared and versioned, exactly like `MEM-022`'s routing key, and for the same reason: a key
whose grouping changed is a different key wearing the same value.

**Detection happens at two points and nowhere else:**

| Point | Scope | Cost |
| --- | --- | --- |
| At mint | new candidate vs live artifacts sharing its collision key | one indexed lookup |
| At co-retrieval | pairwise within one presented set (≤ 8 items ⇒ ≤ 28 pairs) | trivial |

**There is no global collision scan.** All-pairs comparison is O(n²) in store size, which
`AGENTS.md` forbids and which would grow precisely as memory succeeds. The honest
consequence: **two contradictory memories that never co-occur stay undetected indefinitely.**
That is a real limitation and it is preferable to an unbounded sweep — but it must be
recorded as a limitation rather than presented as coverage.

### The four real cases

| Collision | Meaning | Usually | Response |
| --- | --- | --- | --- |
| **pos vs pos** | two ways to do one thing | **not a contradiction** — alternatives, or one is stale | Present both, ranked. File a contradiction only if their applicability predicates overlap *and* one has a falsification |
| **pos vs neg** | "use X" and "do not use X" | a genuine contradiction: at least one is false, or neither carries the predicate that separates them | Negative wins for the run; contradiction filed; **narrowing** is the usual repair |
| **neg vs neg** | two prohibitions | usually independent and harmless | Harmless unless jointly exhaustive — see the deadlock below |
| **anything vs constraint** | a claim violates an invariant | the constraint outranks | Constraint wins; the other is narrowed or falsified |

**pos vs pos is the most common and the least dangerous**, which is why it must not be
treated as an error. "Build with `go build ./...`" and "build with `make build`" can both be
true. Flagging that as a contradiction would fill the ledger with noise and train everyone to
ignore it.

### The precedence ladder — and what it is *not* for

When a run must proceed, precedence decides what it sees:

```
  1  constraint outranks negative outranks positive     ◂ fail-safe: a wrongly
                                                          blocked run is recoverable,
                                                          a wrongly permitted one
                                                          may not be
  2  more specific applicability beats less specific
  3  lower level beats higher level                     ◂ closer to evidence
  4  higher achieved assurance beats lower
  5  more recently confirmed beats staler
  6  artifact id ascending                              ◂ deterministic, as always
```

> **Precedence unblocks the run. It never settles the question.**

This is the rule that keeps a resolver from becoming a liar. Ranking one memory above
another silently hides that the system holds contradictory beliefs, and a system that
resolves contradictions by ordering them will happily carry a false memory forever as long
as something outranks it. So every real collision does both: resolves for *this run* by
precedence, **and** files a contradiction that stays open until settled by an oracle
(§4.11), a narrowing (§4.13), or a curator.

### A collision is a truth oracle

§4.11 lists five oracles. This is the sixth, and it is free:

> **⑥ Mutual contradiction** — two memories that cannot both be true prove at least one is
> false, without running anything.

With one honest limit: it identifies **that** one is wrong, not **which**. So it cannot
quarantine on its own — it opens a contradiction and hands it to an oracle that can
discriminate. Re-execution (①) usually can, and cheaply: run the command, see which claim
survives.

That is a good trade. Detection is free, discrimination is one command, and the alternative
is two contradictory memories both sitting at `validated` indefinitely.

### The neg-vs-neg deadlock

The one collision that is not a memory problem. If every available action is prohibited by
some applicable negative, the run has no legal move, and precedence cannot help — there is
nothing to rank above.

Detecting joint exhaustiveness in general is not possible. Two mechanical proxies are:

- k consecutive attempts on the same subject, each rejected by a *different* negative;
- an explicit agent report that every considered option is prohibited (a hypothesis, per
  §4.5 — never authority, but a fine trigger).

**Response: escalate, do not resolve.** Suspend the *newest* negatives on that collision key
for the run, record the suspension and its reason, and surface the set to a person. Never
silently drop a prohibition to make progress — that is the failure mode where a safety
memory quietly stops applying and nobody notices. The suspension is per-run and expires with
it.

### What auto-resolves and what escalates

| | Auto | Escalates |
| --- | --- | --- |
| pos vs pos, non-overlapping predicates | ✓ present both | |
| pos vs neg, one has a falsification | ✓ the falsified one quarantines | |
| pos vs neg, neither falsified | precedence for the run | ✓ contradiction filed |
| anything vs constraint | ✓ constraint wins | ✓ if the constraint itself is contested |
| neg-neg deadlock | | ✓ always |
| two artifacts, identical collision key **and** identical normalised identity | ✓ merge — this is a dedupe failure (Q7), not a disagreement | |

### Cost

The collision key is one indexed column and a versioned projection. Mint-time detection is
one lookup on a path that already performs a dedupe lookup. Co-retrieval detection is 28
comparisons on a set already in memory. Oracle ⑥ needs no new mechanism — it files into the
contradiction path §4.11 already defines.

## 4.12 CRUD and the curation surface

### The gap

`MemoryService` (`api/proto/codeflux/v1/product_api.proto:923`) exposes exactly two RPCs:
`ListMemoryArtifacts` and `GetMemoryArtifact`. There is no create, correct, delete,
quarantine, or retire anywhere on the transport, and `web/frontend/memoryinspector` is
read-only by construction.

Combine that with the auto-promotion path in §1.5.1 — extraction manufactures its own
validation and transitions candidate → validated in one call — and the result is a system
where **a wrong fact promotes itself and no person can remove it** short of editing SQLite
by hand. Four functions exist to fix exactly this and have zero production callers — three in the
domain layer (`ReviseMemoryArtifactWithUserCorrection` `:1120`,
`PreviewMemoryArtifactDeletion` `:1425`, `ValidateMemoryArtifactDeletion` `:1508`) and one
in storage (`(*Repositories).DeleteMemoryArtifact`,
`internal/storage/memory_artifact_repository.go:307`).

This is the highest-value gap in the subsystem and it is almost entirely wiring.

### The operation set

"CRUD" understates it: memory has two mutation classes that a CRUD framing would wrongly
merge. **Content changes** produce a new revision. **Authority changes** produce a maturity
transition. They have different guards and must stay separate.

| Operation | Class | Domain function | Guard |
| --- | --- | --- | --- |
| `Create` | content | admission path only (§4.3) | Never direct. A person may *propose*; the funnel still admits |
| `Read` | — | `ListMemoryArtifacts`, `GetMemoryArtifact` | Project boundary; exists today |
| `ReadLineage` | — | `GetMemoryArtifactLineage` | Known/UnknownReason honoured in the UI, never rendered as empty |
| `Traverse` | — | §4.15 | Budgeted, logged as a retrieval query |
| `Correct` | content | `ReviseMemoryArtifactWithUserCorrection` | New revision id; resets maturity to `candidate`; refuses when the prior cannot reach authority |
| `Rederive` | content | §4.13 | Automatic, on base-hash mismatch; never in place |
| `Quarantine` | authority | `TransitionMemoryArtifactMaturity` | Requires a `CounterexampleEvidenceID` in the same project |
| `Retire` | authority | `TransitionMemoryArtifactMaturity` | Terminal; the routine, non-failure exit (§4.4) |
| `PreviewDelete` | — | `PreviewMemoryArtifactDeletion` | **Mandatory before delete.** Shows the `derived_from` closure that goes with it |
| `Delete` | content | `ValidateMemoryArtifactDeletion` → `DeleteMemoryArtifact` | The request must carry the exact id set the preview returned |

The preview-then-delete pairing is already designed for this: `ValidateMemoryArtifactDeletion`
compares the caller's declared cascade set against the computed one and refuses on mismatch
(`sameMemoryArtifactIDSet`, `memory.go:1534`). It is a confirm-what-you-saw contract, and it
is currently unreachable from any UI.

### Guards on the curation surface

1. **Every mutation is user-authored.** A model may never call a curation RPC. This is the
   §4.10 rule applied to the write side: propose, never mutate.
2. **Every mutation carries an approval identity** and a deterministic idempotency key, per
   the schema's existing pattern.
3. **Correction never restores authority.** `ReviseMemoryArtifactWithUserCorrection` resets
   `Maturity` to `candidate` and stamps `SupersedesRevision` and `CreatedFromCorrection`
   (`memory.go:1145-1151`). A corrected fact re-earns validation through the normal path.
4. **Correction of a terminal-for-authority revision is refused**, with
   `ErrMemoryArtifactCorrectionRequiresNewIdentity`. §31: *"An independently derived
   successor receives a new identity, no inherited confidence, the original counterexample,
   and fresh admission requirements."* The UI must offer "create successor", not "edit".
5. **Delete ≠ retire.** Retire is an authority transition that keeps the record for audit.
   Delete is a logical removal that cascades over `derived_from`. Presenting them as one
   control loses the distinction that makes the audit trail worth having.
6. **Consumption re-validates.** See below — curation races the forecast→run gap.

### Curation races the forecast→run gap

D8 establishes that `RunPreWorkGate` runs once at forecast time and its eligible set is
carried to run time durably, through `memory_retrieval_candidates` rather than an in-process
value. Curation opens a window that gate never had to consider:

```
   t0  forecast: artifact A passes all gates, logged as an eligible candidate
   t1  a curator quarantines or deletes A  ◂ the new window
   t2  the run starts, reads its stored eligible set, and injects A
```

Nothing in the stored candidate set knows about t1. `ListEligibleMemoryForTask` reads
candidates that carry no rejection decision — and a curation at t1 writes no retrieval
decision, because curation is not retrieval.

**The fix is one predicate, not a redesign.** Consumption of the stored eligible set
re-checks `deleted_at_unix_micros IS NULL` and the maturity predicate immediately before
injection. D1's fix already adds that predicate to fresh discovery; this applies the same
one to the *stored* set. An artifact curated away between forecast and run is dropped with
a typed reason, and the drop is recorded — so "the curator was right and the run never saw
it" is a visible fact rather than a silent difference between two runs of the same task.

The same window exists in the other direction, and is deliberately left open: an artifact
*promoted* between t0 and t2 is not picked up, because the eligible set is the record of
what the gate decided, and re-running discovery at t2 would make the forecast's own record
meaningless. Missing a newly-valid item costs one run's reuse; injecting a quarantined one
costs correctness. Asymmetric risk, asymmetric handling.

### Why this is worth building first among the feature work

It is the only lane that lets a person repair the system's mistakes. Every other feature in
this document increases the volume of memory; this one bounds the damage when memory is
wrong. Given auto-promotion, it is also the only thing standing between a single flaky
passing run and a permanently canonised false fact.

## 4.13 Refinement — correction and re-derivation

Two distinct mechanisms, often conflated.

**Correction** is human, content-level, and covered in §4.12. It produces a new revision at
`candidate`, or — when the prior is terminal for authority — a new artifact identity.

**Re-derivation** is automatic and applies only to projections. A projection stores
`base_content_sha256`. When the base moves:

```
   base hash mismatch detected (staleness scan, off the read path)
        │
        ▼
   re-run the derivation rule at its recorded version against the new base
        │
        ├─ output identical ─────────► update base_content_sha256 only.
        │                              No new revision. No authority change.
        │
        └─ output differs ───────────► QUARANTINE the stale projection
                                       (it made a claim about a base that
                                        no longer exists)
                                        │
                                        ▼
                                  mint the new projection as a NEW revision
                                  at candidate, derived_from the new base
```

Three properties this gets right:

- **Authority never survives a content change.** The re-derived projection starts at
  `candidate` like everything else.
- **The derivation rule version is pinned**, so re-derivation reproduces the original
  transform rather than silently applying a newer one. A rule-version bump is a separate,
  deliberate re-derivation sweep.
- **A no-op re-derivation is cheap and common** — most base movements do not change the
  projection, and detecting that costs one transform, not a quarantine cascade.

This is the mechanism `MEM-011` needs: *"Invalidate every extracted fact when its supporting
evidence moves — revision, toolchain binding, or dependency version — rather than letting it
age silently into a claim about a repository that has changed."*

### What the extraction path already does, and the edge it drops

`UpsertExtractedMemoryFact` (`memory_fact_extraction_repository.go:741`) already implements
three of the lifecycle transitions:

| Case | Behaviour | Revision chain |
| --- | --- | --- |
| Same normalised identity, same content | **Reconfirm** — adds a supporting episode | unchanged, no new revision |
| Same identity, **changed** content (M21-048) | Invalidate the prior, **mint a fresh identity** | new artifact, old one terminal |
| No match | Mint | new artifact |

Reconfirmation not minting a revision is the right call and it means the chain does not grow
under repetition. But the second row **loses the link**: the function returns
`InvalidatedPriorArtifactID` to its caller and **nothing persists an edge between the
successor and the fact it replaced**. Verified — no `RecordMemoryArtifactDerivedFrom` on
that path.

Three consequences: supersession history is unanswerable (*what did this fact used to
say?*); the lineage graph stays empty on the one path that naturally produces an edge; and
nothing at mint knows an identity has been tried and invalidated before, which is the churn
loop below.

**Fix:** record `derived_from(successor → invalidated prior)` in the same transaction. It is
one call on a path that already has the id in hand, and it is the cheapest lineage writer in
the system (Phase 2 item 13).

### Narrowing — refine the scope instead of killing the fact

The design's only response to "this memory was wrong here" is quarantine, which is terminal.
That is right when the claim is wrong, and wrong when the claim is merely **over-scoped**.

> A recipe that works for `internal/storage` and fails for `web/frontend` is not false. It
> is true with a missing predicate.

Killing it loses a correct fact; keeping it unchanged repeats the failure. **Narrowing** is
the third option, and the machinery exists:
`memory_artifact_applicability_predicates` is a real table with zero writers, and a
predicate is exactly the shape of "true, but not here."

```
   negative block-rate signal, or a gate rejection with a consistent reason
        │
        ▼
   propose a narrowing predicate  ── model-gated (§4.10, proposal-only)
        │
        ▼
   REPLAY it against the artifact's recorded supporting episodes
        ├─ still admits every episode that historically succeeded  ─► accept
        └─ excludes an episode it previously helped ──────────────► REFUSE
                                                        (the predicate is wrong,
                                                         not the scope)
        ▼
   new revision, maturity reset to candidate, prior superseded
```

The replay is the guard, and it is mechanical: a narrowing that would have excluded a case
the memory demonstrably helped is over-correction, and the supporting-episode set is exactly
the record needed to detect it. Narrowing is therefore *cheaper and safer* than quarantine —
it is testable against history, and quarantine is not.

### Strengthening — nothing currently drives the top of the lattice

`preferred-for-experiment` sits in the maturity lattice above `validated`
(`memory.go:262`), reachable by a declared transition, and **nothing in the system ever
makes it.** Every promotion path stops at `validated`.

Give it a meaning consistent with the rest of the design: `validated` means *earned
authority*; `preferred-for-experiment` means *earned authority and outperformed the
alternatives*. So the transition is driven by effectiveness, not by more truth evidence —
k independent confirmations, a used/adapted rate above threshold, and drill-through below
it. That makes the lattice's top rung the only place effectiveness *promotes* rather than
merely demotes, and it gives ranking tier T3 something to order by that is not just
assurance.

Until §4.11a's measurements exist, this stays unimplemented — but the transition should be
documented as effectiveness-driven now, so nobody later wires it to evidence count and
quietly makes "confirmed often" mean "better."

### Statement-level repair

§4.13's re-derivation is all-or-nothing: output differs → quarantine the projection, mint a
successor. Appendix A.8 stores `cited_field_sha256` per statement, which supports something
cheaper and the two should agree:

- **One statement's citation hash moved, the rest hold** → repair that statement. New
  revision, same artifact, `derived_from` unchanged because the citation *set* did not
  change.
- **The citation set itself changed** → full re-derivation, new artifact (kind may differ,
  and per §4.14 the edge table cannot shrink anyway).

The distinction is exactly "did the *content* of a cited row move" versus "did this
projection start depending on different rows", and only the second is a change of identity.

### Expiry, tombstones, and the churn loop

Retirement without memory of retirement is a loop. The same conditions that produced a
memory produce it again; it retires again; forever.

**Tombstone:** when an artifact retires or is invalidated, keep its normalised identity, its
retirement reason, and its exposure counts. At mint, check the incoming normalised identity
against tombstones:

| Tombstone says | Action at mint |
| --- | --- |
| Retired as never-used | Mint, but start ranked-down and with a shortened expiry clock. It failed to earn a slot once |
| Retired as never-eligible | **Refuse**, unless the fingerprint class differs from the one it kept failing against |
| Invalidated with a counterexample | **Refuse.** §31: a successor needs a new identity *and* fresh admission requirements — it carries the original counterexample, so a re-mint from the same evidence is the repair-in-place §31 forbids |
| Expired hypothesis, all four routes tried | Mint only if a *new* route is now viable — e.g. a content type now exists that did not before |

This is the same idea as the negative lifecycle's exit: a system that cannot remember
deciding against something will keep deciding it.

### Compaction — what actually shrinks

Everything above retains. Without a compaction rule the store only grows, and
"retired but retained" is still rows in the retrieval path's tables.

Three tiers, and only the first is automatic:

1. **Retired artifacts drop out of retrieval immediately** — the maturity predicate from D1
   handles this with no deletion at all. This is the one that matters for cost, because
   retrieval cost is what the run pays.
2. **Tombstones compact to identity + reason + counts** after the full artifact is no longer
   needed for audit. Small, bounded, and they must survive — they are what stops the churn
   loop.
3. **Deletion is human-only** (§4.12), preview-then-confirm, and never automatic. Nothing in
   this design deletes a memory on a timer; the L0 evidence it cites is the system's record
   of what happened and outlives every claim derived from it.

### What triggers the staleness scan

Stated because §4.13 said "off the read path" and never said what puts it on. **Event-driven,
never scheduled:**

| Event | Scan scope |
| --- | --- |
| Repository revision advances | artifacts bound to the prior revision |
| Toolchain or dependency binding changes | artifacts whose predicates name it (`MEM-011`) |
| An artifact is invalidated | projections citing it, one hop, via the existing reverse index |
| A derivation rule version is bumped | projections written under the old version — a deliberate sweep, not background work |

A periodic sweep over everything would be unbounded work proportional to store size, which
`AGENTS.md` forbids and which would grow exactly as the store succeeds.

## 4.14 Storage model and the link graph

### What is already on disk

`migrations/000025_memory_artifact_schema.sql` and `000027`/`000035` already carry the
whole node-and-edge model. Nothing below invents a graph store; it names what exists and
adds three columns and one table.

| Table | Grain | Role |
| --- | --- | --- |
| `memory_artifacts` | identity | id, kind, project, logical deletion. **Kind is fixed here for the artifact's life** |
| `memory_artifact_revisions` | content | immutable, numbered, `content_json` + `content_sha256`, maturity, repository binding |
| `memory_artifact_derived_from` | **artifact → artifact** | semantic dependency |
| `memory_artifact_influenced_by` | **artifact → artifact** | contextual exposure |
| `memory_artifact_supporting_episode` | artifact → episode | which runs exposed it |
| `memory_artifact_supporting_evidence` | **revision → evidence** | what authorises it |
| `memory_artifact_maturity_transitions` | revision | governed authority changes, counterexample binding |
| `memory_artifact_applicability_predicates` | revision | machine-checkable applicability |

### The grain mismatch, and how it resolves

The lineage edges are keyed **artifact-to-artifact**
(`migrations/000025:322,330`: `PRIMARY KEY (artifact_id, ancestor_artifact_id)`), while
supporting evidence is keyed **revision-to-evidence** (`:165`). That is not an accident —
it matches the semantics: *what this fact was derived from* is a property of the fact's
identity, while *what authorises this particular wording of it* is a property of the
revision.

**Therefore level, polarity, and admissibility domain belong on `memory_artifacts`, not on
`memory_artifact_revisions`.** Appendix A.1's earlier placement was wrong: level is defined
by the `derived_from` edge, the edge is artifact-grained, so a revision-grained level could
disagree with its own defining edge. Corrected in Appendix A.1.

What stays revision-grained: `base_content_sha256`, `derivation_rule_id`,
`derivation_rule_version`, `projection_version`. Those describe *this content*, and
re-derivation (§4.13) produces new content without changing what the artifact is.

### The node and edge model

```
                    ┌──────────────────────────────────────┐
                    │  memory_artifacts (identity)         │
                    │  id · kind · project                 │
                    │  + level · polarity · domain  (new)  │
                    └───┬──────────────────────────────┬───┘
       derived_from     │                              │  1..n revisions
       influenced_by    │                              ▼
       (artifact grain) │              ┌───────────────────────────────┐
                        │              │ memory_artifact_revisions     │
                        │              │ content_json · content_sha256 │
                        │              │ maturity · binding            │
                        │              │ + base_sha · rule id/version  │
                        │              └───┬───────────────────────┬───┘
                        │                  │ supporting_evidence   │ cites (new)
                        │                  ▼                       ▼
                        │            ┌───────────┐        ┌──────────────────┐
                        │            │ evidence  │        │ statement → row  │
                        │            │   (L0)    │        │ (per-statement)  │
                        │            └───────────┘        └──────────────────┘
                        │
                        ▼
              ┌───────────────────┐        ┌─────────────────────────────┐
              │ ancestor artifact │◂───────│ supporting_episode → episode│
              └───────────────────┘        └─────────────────────────────┘
```

### Citations are the primitive; `derived_from` is their projection

§4.10 ② requires every statement in a derived layer to carry the id of the row it came
from. That citation set is finer-grained than `derived_from`, and it fully determines it:
the set of distinct artifacts cited by a revision's statements **is** that artifact's
`derived_from` set.

Storing both independently creates two writers for one truth, which is how they drift. So:

- `memory_artifact_statement_citations` is the written record (Appendix A.8);
- `memory_artifact_derived_from` is **appended from it** on projection commit, in the same
  transaction, and never written by hand for a projection.

`derived_from` stays hand-written only for the one case with no statements — a corrected
successor artifact linking to the terminal predecessor it replaces (§4.12 guard 4).

### `derived_from` is a lifetime union, not a live dependency set

This is the trap, and it is not optional to handle. `migrations/000025:371-382` declares
`memory_artifact_derived_from_immutable_update` and `..._immutable_delete`, both of which
`RAISE(ABORT, 'derived_from lineage is immutable')`. **The edge table is insert-only.**
Combined with its artifact-to-artifact grain, an artifact's edge set is the *monotonic union
of every citation set any revision of it has ever had*, not the dependency set of its
current revision.

```
   rev 1 of X cites {A, B}   ─►  derived_from(X) = {A, B}
   re-derivation (§4.13)
   rev 2 of X cites {A, C}   ─►  derived_from(X) = {A, B, C}   ◂ B can never be removed
   later: B is invalidated
   cascade walks derived_from ─► X is auto-quarantined
   …but the live revision of X does not depend on B at all.
```

A silent false-positive quarantine, propagating transitively, with nothing in the design to
detect it.

**The resolution uses a distinction §31 already draws** rather than changing the schema.
The immutable edge is correct — it is the audit record of what was *ever* derived from
what, and that is worth keeping. It is simply not the same question as *what does this
depend on now*:

| Question | Answer from | Cascade action |
| --- | --- | --- |
| Does the current revision depend on the failed claim? | join `memory_artifact_statement_citations` on the **latest** revision | **auto-quarantine** — the strong action |
| Was this artifact ever derived from it? | `memory_artifact_derived_from` (lifetime union) | **flag only** — excluded from independent confirmation, required to verify its own claims, not auto-invalidated |

That second row is exactly the treatment §31 already specifies for `influenced_by`
descendants: *"Contextually influenced descendants are flagged, excluded from independent
confirmation, and required to verify their own claims, but are not automatically
invalidated."* An artifact that once derived from a now-failed claim and no longer cites it
is, precisely, contextually exposed without a current mechanical dependency. The existing
semantics already have a slot for it.

So `CascadeMemoryArtifactInvalidationTransitively` gains one join and keeps its two-tier
behaviour; the edge table keeps its immutability; and the "citations are the primitive"
claim narrows honestly to: citations determine what is *appended*, and the current citation
set — not the accumulated edge set — determines what is *auto-quarantined*.

### Cycles

`derived_from` is **acyclic by construction**, and not by convention: the level invariant
says `child.level = max(parent.level) + 1`, so a cycle would require some artifact to
satisfy `level = level + 1`. The level stamp is the cycle check. Traversal down
`derived_from` needs no visited set and terminates in at most `level` hops.

`influenced_by` carries **no such guarantee**. It is contextual exposure, it is not
level-constrained, and two artifacts can legitimately influence each other across time.
Any traversal over `influenced_by` therefore requires an explicit visited set and a depth
bound. This asymmetry is the single most important thing to get right in the traversal
implementation, and it is why §4.15's operations traverse `derived_from` by default and
name `influenced_by` explicitly when they include it.

### Indexes — ascent is already free

| Direction | Index | Status |
| --- | --- | --- |
| Descend (child → parents) | `PRIMARY KEY (artifact_id, ancestor_artifact_id)` | **Exists** — the PK's leading column |
| Ascend (parent → children) | `memory_artifact_derived_from_by_ancestor` (`:338`) | **Exists** |
| Lateral (siblings) | two hops on the two above | **Exists** |
| Episode → artifacts | `memory_artifact_supporting_episode_by_episode` | **Exists** |
| Retrieval filter | needs `(project_id, kind, level, domain)` on `memory_artifacts` | **New**, one composite index |

Ascent costs nothing to add because the reverse index was built with the edge table. That
is worth stating plainly: the traversal design in §4.15 is not new infrastructure, it is
five queries over indexes that already exist.

### Project boundary on every hop

Each edge table carries a project-boundary trigger, following the pattern at
`migrations/000027:230`. Traversal re-checks the boundary at **every hop anyway**, not only
at write. A boundary enforced at write only holds while every write path remembers it;
re-checking on read means a future write path that forgets cannot leak, it can only fail.
This is cheap — the artifact row is already being read.

## 4.15 Traversal — descent, ascent, lateral, cite

Descent is specified in §4.8. It is one of four traversal operations, and the other three
are cheap once the lineage edges exist.

### Traversal must start from anywhere

A run does not always arrive holding a tidy L4 rule. It may be holding a specific evidence
row from a failing test, an episode id from the ledger, a single statement inside a summary
it was shown, or an artifact it found by name. Traversal has to work from all of those, or
callers will grow their own one-off lookups and the budget stops meaning anything.

So the operations are total functions over a **typed address space**, not over one node
type:

| Address | Names | Level |
| --- | --- | --- |
| `evidence:<id>` | one evidence row | L0 |
| `episode:<id>` | a run, and everything it exposed or produced | L0 container |
| `artifact:<id>` | a fact's identity | the artifact's stamped level |
| `revision:<id>` | one immutable wording of it | its artifact's level |
| `statement:<revision-id>#<ordinal>` | one cited claim inside a projection | its revision's level |

The three artifact-grained addresses resolve to `(project, level, domain)` in one indexed
read. `evidence:` and `episode:` resolve to a **constant** level — L0 and L0-container — and
carry no domain at all, because domain is a `memory_artifacts` concept (Appendix A.1) and
neither table has the column. That is the whole difference: the operations never branch on
where you started, only on the level and the edges available from it, and for the two
evidence-grain addresses the level is known without reading anything.

### Resolution rules at the edges of the space

The awkward cases are the ones worth pinning down, because each is where an implementation
would otherwise guess:

- **`statement:` descends to its citation, not to its revision's base set.** That is the
  whole point of statement-grained citations — a reader who disagrees with one line drills
  into that line's row, not into everything the summary was built from.
- **`statement:` ascends to its containing revision** first, then follows the normal
  artifact ascent.
- **`evidence:` cannot descend.** L0 is the floor of the graph as well as of the budget;
  the operation returns the typed "already at floor" stop, never an empty success.
- **`evidence:` ascends** through `memory_artifact_supporting_evidence` to the revisions it
  authorises — which is the "what did this test result end up justifying?" query, and it
  has an index (`memory_artifact_supporting_evidence_by_evidence`, `migrations/000025:178`).
- **`episode:` ascends** through `memory_artifact_supporting_episode` to the artifacts it
  exposed or produced, using `..._by_episode`. This is the one traversal a person in the
  inspector will reach for most: *this run went badly — what did it teach the system?*
- **`episode:` has no descent and no lateral.** It is a container, not a node in the
  derivation graph. Say so with a typed refusal rather than returning nothing.
- **`artifact:` lateral** means "other children of my parents", two hops on indexes that
  exist. From an artifact with no parents it is empty-and-known, not unknown.

### The uniform contract

```
  Traverse(from Address, op Operation, budget TraversalBudget)
      → (results []Address, stop TraversalStop, err error)

  op       ∈ { Descend, Ascend, Lateral, Cite }
  stop     ∈ { none, already-at-floor, not-applicable-for-this-address,
               fan-out-limit, budget-cost, budget-count, base-quarantined,
               cross-project-refused }
```

Three properties the contract must hold and the earlier draft did not state:

1. **Results are addresses, not content.** The caller pays separately to materialise any of
   them. This is what stops a fan-out from becoming a context flood: a lateral that returns
   forty siblings costs forty ids, and the budget is spent only on the ones actually read.
2. **`Cite` returns evidence addresses, never evidence content** — enforceable precisely
   because the return type is `[]Address`. It is useful because an evidence bundle wants
   provenance links, and a person wants a clickable row in the inspector; neither wants the
   bytes in the run's context.
3. **Fan-out is bounded before the query runs**, not discovered by running it. Every
   operation takes a limit and reports `fan-out-limit` when it binds. `AGENTS.md` forbids
   unbounded graph reads, and an `Ascend` from a widely-cited L1 fact is exactly the shape
   that would violate it.

### Cycles, again, because it decides the implementation

Per §4.14: `Descend`/`Ascend` over `derived_from` are acyclic by the level invariant and
need no visited set. Anything that includes `influenced_by` needs both a visited set and a
depth bound. The default for all four operations is `derived_from` only; including
`influenced_by` is an explicit flag with its own stop reason, because the two edges mean
different things and a caller that conflates them is asking a question it cannot interpret.

| Operation | Direction | Returns | Cost | Domain of the result |
| --- | --- | --- | --- | --- |
| `Descend(artifact, gate)` | down one level | the L(n−1) base of this artifact | one level's tokens | inherits the base's domain |
| `Ascend(artifact)` | up one level | the projections that cite this artifact | small | always `navigation` |
| `Lateral(artifact)` | sideways | siblings sharing a base | bounded by base fan-out | inherits |
| `Cite(artifact)` | to the floor | the L0 row ids, **ids only, never content** | negligible | — |

### Read-time ascent

The case: a run has a specific L1 fact — "the build command is `go build ./...`" — and wants
to know whether a general convention covers the situation. Ascent answers it in one hop
instead of a fresh retrieval query.

Ascent has one guard that matters, and it follows from §4.2's fourth axis: **an ascent
result is always `navigation` domain.** Going up must never be a way to launder a specific,
well-evidenced fact into a general claim that inherits its evidence. The projection above a
fact is a signpost to other facts, not a stronger version of the one you started from. If a
run wants the general rule as authority, it retrieves that rule through the normal gate
sequence and the rule stands on its own evidence.

### Lateral

Siblings sharing a base answers "what else came out of this episode?" — useful when a run
has found one artifact from a prior episode and the rest of that episode's output is
probably relevant too. Bounded by the base's fan-out, which is stamped, so the bound is
known before the query runs rather than discovered by executing it.

### Cite

Returns ids, never content. This is what keeps the L1 floor honest: a run can always name
the exact evidence row behind a claim, put that id in an evidence bundle, and let a person
open it in the inspector — without the row ever entering the context window.

### Ascent needs a hard fan-in cap, and this codebase has already been burned by it

Descend is bounded by one level of one artifact. Lateral is bounded by its base's stamped
fan-out. **Ascend is a fan-in query and has no natural bound at all** — the set of
projections citing an artifact only grows, and §4.13's re-derivation mints new projections
over popular L1 bases repeatedly.

`internal/storage/memory_lineage_repository.go:358-367` records a real prior defect of
exactly this shape: `DeleteMemoryArtifact` used to call `loadMemoryArtifactLineageIndex`
over an entire project's edges *"with no LIMIT and no relationship to whether those
artifacts were reachable from target at all"*, and was capped at
`maximumMemoryArtifactLineageDeletionTraversal = 2000` after the fact, with
`ErrMemoryArtifactLineageTooLarge` to fail loudly rather than truncate.

Ascent takes the same treatment: an explicit numeric cap, and a typed `fan-out-limit` stop
rather than a silently short list. "Small" is an assumption, not a bound.

### One budget for all four

`TraversalBudget` (named `DescentBudget` in earlier drafts) covers every operation. Ascent and cite are
near-free but still counted, because "free" operations in a loop are how a budget gets
defeated.

**Traversals cannot be logged to `memory_retrieval_queries` as it stands.** That table's
`query_kind` is a closed three-value CHECK — `'exact-identity'`, `'applicability-filter'`,
`'vector-similarity'` (`migrations/000025:513`) — and it carries no reason-code column. A
traversal row would violate the constraint. Appendix A.9 adds the migration; until it
lands, traversal is unloggable, which means it is also unmeasurable, which means it must
not ship first.

## 4.16 Stage index — where memory attaches to the pipeline

`internal/pipeline/stages.go:222` declares 41 stages. `ModelBearing`
(`escalation.go:32`) is explicit that only four can send work back and only one model entry
point exists. Memory therefore attaches at two different places, and conflating them is a
design error:

- the **capture index** maps *any* stage's failure to the memory kind a negative from it
  would take — all 41 stages participate;
- the **injection index** maps the *four send-back gates* to the memory kinds worth
  presenting on retry — this is what `MEM-020` requires be validated at settings time, with
  an unknown gate name a caught configuration error rather than a control that silently
  does nothing.

### Injection index — the four send-back gates

| Gate | Relevant kinds on retry | Polarity emphasis | Entry level |
| --- | --- | --- | --- |
| `assembly` | repository-convention, executable-atom-reference, execution-recipe | constraint | L2 |
| `atom-verification` | reviewed-command, file-to-test-mapping, accepted-regression-case | negative | L2 |
| `end-to-end-tests` | execution-recipe, reviewed-command, accepted-regression-case | negative | L1 |
| `adversarial` | accepted-regression-case, repository-convention | negative | L1 |

`end-to-end-tests` and `adversarial` enter at L1 because both fail with a concrete
reproduction, and a rollup is the wrong shape of answer to a concrete reproduction.

### Capture index — selected stages

The full 41-row table belongs in code beside `Flow`, not in prose. The shape:

| Stage | Failure yields | Kind | Notes |
| --- | --- | --- | --- |
| `clarification` | ambiguity that recurred | observation-hypothesis | Never authority; navigation domain |
| `contracts` | a contract shape the repo rejects | repository-convention | constraint polarity |
| `recall` | a reuse that was attempted and did not fit | routing-evidence | **spend** domain; feeds §4.18 |
| `atom-verification` | a failing assertion + input | accepted-regression-case candidate | The §4.4 promotion path |
| `anti-patterns` | a produced shape the repo forbids | repository-convention | Feeds the per-repo anti-pattern set |
| `atom-mutation` | tests that do not detect defects | file-to-test-mapping | negative |
| `path-coverage` | an unreached branch class | file-to-test-mapping | negative |
| `end-to-end-tests` | an acceptance example that did not reproduce | accepted-regression-case candidate | Strongest negative source |
| `adversarial` | a hostile input that violated | accepted-regression-case candidate | Strongest negative source |
| `repetition` | a flake | routing-evidence | **spend** domain — a flake is a cost fact, not a correctness fact |
| `non-functional` | a duration regression vs baseline | routing-evidence | **spend** |
| `skip-audit` | an unimplemented gap | observation-hypothesis | navigation |

Two rules readable off that table:

1. **The strongest negatives come from the last third of the flow.** `end-to-end-tests`,
   `adversarial`, and `atom-verification` fail with a reproducible input and a stable
   oracle — three of §4.4's four promotion conditions already satisfied at capture. Those
   three stages should be built first in Phase 4.
2. **Flakes and duration regressions are `spend`, not `correctness`.** A flaky test is a
   fact about cost and confidence, not about whether the program is right. Routing them to
   the `correctness` domain would let a timing artefact block a valid solution.

## 4.17 Profile-selection memory — not stage skipping

The requested feature is memory-driven stage skipping. The honest form of it is narrower and
already has a governed home.

**What is forbidden.** `MEM-027`: *"Refuse any prior that removes a check rather than a
cost; where a stage genuinely does not apply, the declared profile of `PIPE-046` says so
before the run starts and the skip audit records which of the two happened."* Memory may
never cause a stage to be skipped.

**What exists — more than `TODOS.md` suggests.** `internal/pipeline/profiles.go` declares
`RunProfile` with `Declines`, each carrying a per-stage reason, chosen *before* the attempt
starts. `ProfileLibrary` declines `adversarial` and `platform-matrix`, each with a stated
justification. `skip-audit` classifies every recorded skip and reports the ratio as the
run's headline figure — and it already has a **fourth** classification,
`SkipDeclinedByProfile` (`internal/coordinator/skip_audit.go:59`), which *"takes priority
over the other three"* and is wired into the live scheduler via a
`profile pipeline.RunProfile` parameter on `agent_stage_runner.go`, with its own
`agent_stage_runner_pipe046a_test.go`.

`PIPE-046` and `PIPE-046a` are still unchecked in `TODOS.md`. The source disagrees with the
ticket ledger, and the source is right. This is the same doc-drift failure §1.5.3 records
for `ExtractDeterministicFactsAtEpisodeClose`, in the opposite direction — there a comment
claimed something was unwired that was wired; here a checkbox claims something is unbuilt
that is built. **Verify against source, not the checkbox**, including when this document
tells you to consult the ledger.

What that changes for this section: profile-based declining is not the part that needs
building. Only the recommendation lane below is net-new.

**What memory may do.** Recommend a profile.

```
   routing key ──► profile-recommendation memory  (spend domain)
        │
        ▼
   "38 accepted runs on this key ran ProfileLibrary; 0 ran ProfileDefault"
        │
        ▼
   coordinator PROPOSES the profile ──► settings or a person CHOOSES it
        │
        ▼
   the chosen profile's declines apply, each with its own pre-declared reason
        │
        ▼
   skip-audit attributes the skip to the profile, and records that the
   profile was memory-recommended
```

Three guards:

1. **Memory recommends a whole declared profile, never an individual decline.** A profile is
   reviewed as a unit and every decline in it carries a justification written by a person.
   Recommending a single skip would be exactly the check-removal `MEM-027` forbids.
2. **A new profile is a settings change requiring approval.** Memory may surface the
   evidence for one ("38 runs on this key declined `adversarial` for the same stated
   reason"), never create one.
3. **The recommendation is recorded as such**, so `skip-audit`'s headline ratio can be split
   by memory-recommended versus explicitly chosen. Without that split, memory could degrade
   the ratio and nobody could attribute it.

This is not a weaker version of the requested feature. Stage skipping is where a learning
system does the most damage fastest — a wrongly skipped check is silent, and the run that
would have caught the defect never happens. Routing it through a reviewed profile costs one
approval and makes every skip attributable.

## 4.18 Model-rung and routing memory

The `MEM-022`..`MEM-030` block, integrated with this design. All of it is `spend` domain and
therefore structurally barred from any correctness gate (§4.2).

### The routing key

`MEM-022` specifies it exactly: a *named, versioned projection over structured fields only* —
task class, difficulty tier, requested authority, required assurance, risk, and **banded**
affected-path and affected-symbol counts — excluding the base revision and the affected
identifiers. Band edges are part of the projection; moving one without bumping the version
silently merges two populations that were never comparable. `MEM-023` refuses cross-version
reads.

This is the same "routing key" §4.8 and Part V refer to. There is exactly one, it is
`MEM-022`'s, and nothing else invents a second.

### What is recorded

```
memory_routing_records  (spend domain)
   routing_key · projection_version · rung_predicted · rung_seeded ·
   rung_finishing · seeded_or_exploring · attempts · accepted · cost_micros
```

`PIPE-084` already asks for predicted, seeded, and finishing rung on every run, plus the
`MEM-022` projection version and the `MEM-028` seeded/exploring flag — *"without the first
the rows cannot be grouped, and without the second the seeded population's cost is reported
as everyone's."*

### How the prior is used

| Rule | Source | Effect |
| --- | --- | --- |
| Seed the starting rung; leave every rung above intact | `MEM-024` | A wrong prior still corrects by climbing |
| Top-truncate before bottom-seeding | `MEM-025` | A wrong truncation stalls loudly; a wrong upward seed succeeds and reports nothing |
| Never seed into a rung requiring approval | `MEM-026` | Approval carries what was tried and failed; a seeded run has failed nothing |
| Never remove a stage | `MEM-027`, §4.17 | Cost, not checks |
| Never satisfy a correctness gate | `MEM-030` | Structural, via the domain axis |
| Run a declared exploring fraction at the bottom rung | `MEM-028` | An unexplored prior is unfalsifiable |
| Decay the exploring fraction as the interval tightens, never to zero | `MEM-028a` | No unbounded permanent tax, and no unfalsifiable prior |
| Report seeded and exploring populations separately | `MEM-029` | The seeded population's cost is not everyone's |

Note that `MEM-028`'s decaying exploration fraction is legitimate here and was *not*
legitimate for the memory holdout in D5 — because §31's Permanent Clean Room governs
*advisory exposure*, not rung seeding. Two different cohorts, two different rules, and this
document keeps them apart.

### The feedback loop that must be broken

§4.7 feeds the model rung into entry depth (`−1` per rung above the bottom). §4.18 seeds the
rung from routing memory. Left alone that is a self-reinforcing loop: memory seeds a high
rung → high rung deepens memory injection → the run succeeds → the record confirms the high
rung.

**Break it at the read — in two places, not one.** The earlier draft named only the first
and that is not sufficient:

1. **Entry depth** reads the rung the run is *actually executing on* after seeding and any
   climbs, and the routing record separately stores `reached_by ∈ {seeded, climbed}`.
2. **`MEM-024`'s `rung_predicted` computation reads only `reached_by = 'climbed'` rows**,
   plus the `MEM-028` exploring population. This is the half that actually breaks the loop.
   Correct labelling alone does not: if the next prediction is computed over all accepted
   runs regardless of how they reached their rung, a seeded-and-succeeded run still joins
   the population that justifies seeding that rung again. The bookkeeping would be honest
   and the loop would still turn.

A climbed rung is evidence — the run demonstrably needed it. A seeded rung is a
*prediction that was not tested*, because the cheaper rungs below it were never attempted.
Feeding predictions back in as evidence for themselves is precisely the self-confirmation
§4.10 forbids for memory, and the ladder gets the same rule.

The cost is real and should be stated: restricting the training population to climbed and
exploring runs makes the prior converge more slowly, which is why `MEM-028a`'s decay has a
floor rather than reaching zero. A prior that costs nothing to maintain is a prior nothing
tests.

## 4.19 Retrieval and ranking — deciding what is actually shown

Eligibility is binary and says nothing about order. Today, when more items pass the gates
than the budget admits, `eligibleMemoryPreflight` takes them in whatever order the query
returned and stops when it hits 8 items or 16 KB
(`internal/coordinator/eligible_memory_preflight.go:60-72`). The run therefore sees an
arbitrary prefix of what it was entitled to, and the items it never sees are not the least
useful ones — they are the ones the database happened to return last.

Ranking is what turns a gated set into a decision. It is also the **safest place in the
whole subsystem for a model**, because a ranker cannot change what is admissible: the worst
outcome is a worse-ordered but still-valid set.

### Two consumers, two different objectives

| | Injection (pushed into a run) | Response (explicitly requested) |
| --- | --- | --- |
| Consumer | planner, implementer, repair loop | the agent's traversal request; a person in the inspector |
| Objective | **precision** | **recall** |
| Cost of a wrong item | context spent, and possibly a misled run | one line the requester skims past |
| Set size | tight (8 items / 16 KB today) | wide |
| Bar | high | low |
| Rejected candidates | never shown | **shown, with the rejection reason** |

That last row matters more than it looks. Every rejection already carries a typed reason
(`retrievalgate.RejectionReason`) and a durable decision row, and none of it is ever
surfaced. "Nothing was eligible" and "five recipes exist and all failed the toolchain gate"
are completely different answers to a person debugging why memory is not helping, and the
system currently gives the same one.

### Ranking signals available today

All deterministic, all already stored:

| Signal | Source | Direction |
| --- | --- | --- |
| Discovery channel | `DiscoveryChannel` on the candidate row | exact-identity ≫ structured-fields ≫ model-proposed |
| Achieved assurance | `AchievedAssuranceFromEvidence` | fully-evaluated > model-verified > contract-checked > runtime-only |
| Maturity | revision record | preferred-for-experiment > validated (candidate is absent once D1 lands) |
| Confirmation count | distinct supporting episodes | more is better; this is the §4.3 k-recurrence counter |
| Last confirmation | `MAX(recorded_at_unix_micros)` on supporting episodes — already read by `GetMemoryArtifactFactObservationSummary` | recent is better |
| Staleness distance | revisions elapsed since base confirmation | nearer is better |
| Influence history | used/adapted vs rejected in `episode_memory_influence_events` | a memory the agent keeps rejecting ranks down |
| Drill-through rate | `memory_descent_events` (Appendix A.4) | high rate ranks down — a rule that always gets drilled through is hollow |
| Gate affinity | §4.16 injection index | on the repair surface, kinds indexed under the failing gate rank up |
| Token cost | pinned tokenizer | denominator, not a term |

### Lexicographic tiers, not a weighted score

A weighted sum needs tuned weights, and D3 says there is no data to tune them with. Untuned
weights produce an unfalsifiable ranker whose behaviour nobody can predict or argue with.
Use a **total lexicographic order over hard keys**, which is defensible at n = 0 and can be
replaced by a learned scorer later without changing any caller:

**This order is the injection consumer's, and only the injection consumer's.** The response
consumer is specified separately below.

```
  T1  exact-identity channel hit                       (a prior episode with this
                                                        exact fingerprint hash)
  T2  gate affinity                                    (repair surface only)
  T3  (maturity class, achieved assurance)
  T4  confirmation-count band                          (banded, not raw — raw counts
                                                        make the order twitch on
                                                        every reconfirmation)
  T5  artifact id ascending                            (the deterministic tiebreak)
```

**There is deliberately no value-density tier in the first version.** The earlier draft had
one — score ÷ tokens, to make selection a knapsack rather than a sort — and it was the one
place a tuned weight crept back in. Part V's "resolution" for it restated the problem
instead of solving it, and an undefined tier sitting mid-chain means the order this section
claims is total and reproducible *cannot actually be computed*. So: ship T1–T5, accept that
a large item can crowd out two small ones, and add density only once the descent records
say what a slot is actually worth. An imprecise order that exists beats an optimal one that
does not.

**T5 is not decoration.** Without a total order ending in a stable key, the ranking depends
on map iteration or row order, the artifact-set hash in the exposure vector (§4.8) becomes
meaningless, and two A/B arms that saw the same items record different hashes. Ranking must
be reproducible: same inputs, same order, every time.

### Diversity cap

Eight slots must not go to eight near-identical build-command facts. Apply a per-kind cap:
no kind may take more than half the slots.

**The cap is enforced while walking the already-sorted T1–T5 list, never as a pre-filter.**
A pre-filter grouped by kind can exclude a T1 exact-fingerprint match because lower-ranked
items of that kind consumed the quota first — which is the opposite of what the cap is for.
Walk in rank order, skip an item whose kind is full, record the skip, continue. When the cap
binds it is reported as a `RecallBudgetStop`-style reason like any other bound.

### The response consumer

Explicit requests — a traversal, or a person in the inspector — want recall, not precision,
so they do not use T1–T5 at all:

| | Injection | Response |
| --- | --- | --- |
| Order | T1–T5, total and reproducible | recency of confirmation, then artifact id |
| Set | capped at the budget | the full eligible set, paged |
| Rejected candidates | never shown | **shown, grouped by rejection reason** |
| Diversity cap | applied | not applied — the requester asked for everything |
| Exposure vector | recorded | **not recorded** |

That last row matters. The exposure vector and its artifact-set hash exist to make A/B arms
comparable, and a response is not an injection: nobody was exposed to anything they did not
ask for. Recording responses as exposures would contaminate the clean-room cohort with
material a person pulled up while debugging. Responses are logged as traversal events
(Appendix A.9) instead.

### Where the model reranker sits

§4.10 ③ is an **ordering-only** gate, and it operates as a **bounded permutation within a
tier** — it may reorder items inside T3, T4, or T5, and may never move an item across a
tier boundary. So a model can express "of these four equally-assured conventions, this one
fits the task best", and cannot express "this runtime-only candidate beats the exact
fingerprint match". The guard is checked mechanically after the call: any permutation that
crosses a tier boundary is rejected and the deterministic order stands.

### Truncation is always reported

Whatever the order, the stop reason is recorded — items, characters, per-kind cap, or
duration — matching `RecallBudget`'s existing rule that *"twenty items" and "as many as
fitted" are different facts about a run*. A ranked, truncated list that does not say it was
truncated is a list the reader will mistake for the whole answer.

## 4.20 Presentation format — `MEM-017`

This section is `MEM-017`, not a companion to it. `TODOS.md:5417`: *"the one ticket here
that changes an existing surface rather than adding one, and every other ticket depends on
it, because advice indistinguishable from a demonstrated failure is worse than no advice."*
`MEM-004`/`MEM-004a` are blocked on it; so is the whole `MEM-018`..`MEM-021` block.

### The evidence: a label cost six attempts (L1)

Before any argument from principle, the observed case
(`internal/coordinator/agent_execution.go:1146-1166`). A context item labelled
`last-test-run-output` was accurate while it held only the last failure. Then `sendBack`
began assigning every gate's instruction to it, so *"a gate's demand reached the model under
the name of a test log — informational, already-happened, nothing to act on."*

Rung 2, 2026-08-03, twice: told across **six attempts** that three functions had no direct
test, the run patched the test file four times and added only end-to-end tests that shell
out to the binary — which cannot reach the cases the gate named, because nil and empty
slices do not exist on a command line. The gate was right every time. The content was
correct every time. The run never once did the thing being asked.

The label was the defect. It is now `work-this-attempt-must-do`.

**So the remaining deliverable is the other half:** one item was renamed; every repository
context item still needs classifying by evidence strength and labelling by what it is. The
grammar below is that classification.

### The storage question is already settled

Three existing constraints force canonical structured storage, so the format question is
only about the **surface form**:

- the citation checker (§4.10 ②) compares *structured fields* against the cited row;
- `content_sha256` requires a canonical serialisation, and prose is not stable under
  regeneration;
- `NormalizedMemoryFactIdentity` dedupes over typed fields, not text.

`content_json` stays exactly as it is. Everything below is about rendering.

### Current state: three renderings that disagree

| Path | Form | Where |
| --- | --- | --- |
| Atoms lane | labelled English lines — `Purpose:`, `Applicability:`, `Do not use when:` | `internal/coordinator/memory_preflight.go:346-370` |
| Memory-artifact lane | **raw `json.Marshal` of the content union** | `internal/coordinator/eligible_memory_preflight.go` |
| Inspector / gRPC | per-kind English summary and labelled field pairs | `internal/transport/memory_service.go:284`, `:319` |

The third one already exists and its own doc comment says the labels are *"written for a
reader, not derived from field names."* The prompt path ignores it and dumps JSON, and the
two prompt paths render into the same context window in two different formats.

### Measured comparison

One reviewed-command fact, four renderings, actual character counts (tokens ≈ chars ÷ 4 for
this kind of text):

**Short kind** — one reviewed-command fact:

| Form | Chars | ~Tokens | Notes |
| --- | --- | --- | --- |
| Raw JSON *(today)* | 232 | ~58 | Kind appears twice — once as discriminator, once as wrapper key |
| Labelled lines | 158 | ~39 | −32 % vs JSON |
| Imperative sentence | 127 | ~31 | **−45 % vs JSON** |
| Coded DSL | 81 | ~20 | −65 %, but the grammar must be taught in-context |

**Long kind** — one execution recipe, the hardest payload in the union
(`ExecutionRecipeContent`, `memory.go:797`: two string arrays, a nested `ForecastRange`, and
three free-text fields):

| Form | Chars | ~Tokens |
| --- | --- | --- |
| Raw JSON | 486 | ~121 |
| Rendered | 342 | **~85 (−30 %)** |

The saving is proportionally smaller on long content, because JSON's fixed key names are a
smaller fraction of a large payload. **30–45 % is the honest range**, and the earlier
single-figure "45 %" was measured on the best case. The token saving is the second reason
to move, not the first.

### Why JSON is the wrong surface form

1. **It reads as data to transform, not knowledge to apply.** A model handed a JSON object
   is being invited to parse, echo, or restructure it. A model handed "Use `X` to run
   tests" is being told something.
2. **The relation between fields is implicit.** `{"applicable":"go files"}` — applicable to
   what, and does it mean *only* go files? A rendered sentence carries the relation the
   field names only imply.
3. **Polarity is a field the model has to interpret.** In a sentence, polarity is the
   verb — and a verb is far more reliably obeyed than a `"polarity":"negative"` key.
4. **It wastes the budget on syntax** at the exact point where the budget is tightest.

### Why pure prose is also wrong

No stable anchor for the influence report, no machine-checkable relationship to the stored
fields, no per-field truncation boundary, and — decisively — if the surface form is
model-generated, identical content produces different bytes on different runs. That breaks
the artifact-set hash in the exposure vector (§4.8), so two A/B arms that saw the same items
record different hashes, and it reintroduces an unreplayable transform at the last mile
after §4.10 spent the whole design removing them.

### The pick

**Canonical JSON at rest. At the surface, a deterministic per-(kind × polarity) template
producing: a compact machine header, one imperative lead sentence, and labelled
continuation lines only for fields the sentence cannot carry.**

```
[<candidate-id> L<level> <±> ev:<n>]  ◂ machine header: quotable, fixed width,
                                        never reasoned over — just cited
<Imperative lead sentence.>           ◂ the claim, in the mood its polarity implies
  <Label>: <value>                    ◂ only fields the sentence cannot carry
  <Label>: <value>
```

The lead verb is a pure function of polarity, which is why polarity is worth being an axis:

| Polarity | Lead form | Example |
| --- | --- | --- |
| `positive` | **Use / Run / Prefer** | "Use `go test ./internal/storage/...` to run tests in this repository." |
| `negative` | **Do not / Never** | "Do not call `Get-Content` to edit files here; it corrupts UTF-8." |
| `constraint` | **Must / Every** | "Every migration must carry a project-boundary trigger." |

And the domain axis sets the hedge, so a run can tell what a statement is entitled to
decide:

| Domain | Hedge | Example tail |
| --- | --- | --- |
| `correctness` | none — stated flatly | "…; verified in 4 episodes." |
| `spend` | explicit cost framing | "…; this shape has needed the middle rung in 12 of 14 runs. Cost guidance only — not evidence of correctness." |
| `navigation` | explicit non-authority | "…; summary only — drill down before relying on it." |

### Worked examples

```
[cand_7f3a L1 + ev:3]
Use `go test ./internal/storage/...` to run tests in repo_01HQ2; it has passed
in 3 recorded episodes.

[cand_2b91 L1 − ev:1]
Do not use PowerShell Get-Content to read files for editing in this repository;
it produced mojibake on UTF-8 content.
  Counterexample: evd_01HR4
  Observed at: rev 9c1f2a

[cand_55de L3 ! ev:11 nav]
Every new memory-reaching table must carry a project-boundary trigger.
  Summary only — drill down before relying on it.
  Derived from: 11 statements, all cited.

[cand_91aa L2 ~ ev:6 spend]
This task shape has needed the middle rung in 12 of 14 recorded runs.
  Cost guidance only; not evidence that a program is right.
  Routing key: rk_v3_a91f  (projection v3)
```

The hard case, rendered — an execution recipe, five fields plus a nested range:

```
[cand_4c02 L2 ! ev:7]
Use this recipe for Go packages under internal/storage that add a table: add the
migration, repository method, and boundary trigger together.
  Run: go build ./... ; go test ./internal/storage/...
  Watch for: "no such table"; "FOREIGN KEY constraint failed"
  Validation profile: default
  Observed: p50 210s, p90 540s
```

The grammar holds: the lead sentence carries applicability plus plan summary, and the two
arrays and the forecast range fall to continuation lines, which is exactly what continuation
lines are for. Both array fields render as semicolon-joined single lines rather than nested
bullets — nesting is where a template turns into a layout engine.

### Rules

1. **The renderer is a pure function of the stored fields.** Same content, same bytes,
   every time. No model in the rendering path — that is what keeps the exposure hash
   reproducible.
2. **One renderer, three consumers.** Extend `DescribeMemoryArtifactContent` rather than
   writing a fourth rendering. The inspector and the prompt should show a person the same
   sentence, or a person debugging a bad injection is reading something the run never saw.
3. **The header is the citation anchor.** The influence report and every traversal address
   quote the candidate id from it, so it must be present even when everything else is
   truncated.
4. **Truncate the tail, never the lead.** A lead sentence clipped mid-clause can invert its
   own meaning — especially a negative. Continuation lines drop first, with the existing
   `TruncationMarker`.
5. **The atoms lane converges on this too.** It is already 80 % of the way there; the
   remaining gap is the imperative lead and the machine header.

### What this rejects, and why

- **A coded DSL**, despite winning on tokens: the grammar has to be taught in-context,
  which spends the saving back, and it trades comprehension for compression at the point
  where precision matters most. The one place a compact code is right is the header line,
  which is quoted rather than reasoned over — and that is where the design uses it.
- **Model-generated prose at injection time**, for the determinism reason above.
- **Per-kind bespoke formats.** Eight kinds × three polarities is 24 templates; that is a
  table, not a codebase. One grammar, parameterised.

## 4.21 Failure, timeouts, retries, and operational guards

Everything above specifies what the system decides. This specifies what happens when the
machinery decides nothing because it broke, hung, raced, or ran out of money.

### The governing rule

> **Memory never fails a run.** A task that would have succeeded without memory must never
> fail because of memory. Memory is an optimisation over a system that already works.

But the inverse rule is equally load-bearing, and the codebase learned it the hard way (L3 —
"produced atoms, registered none" recorded as a skip is what kept the registry empty for a
session):

> **Fail soft on the run. Fail loud in the ledger.** Never block; always record. A
> best-effort path that swallows its own errors is indistinguishable from a path that never
> ran, and the two need opposite fixes.

Every guard below is one of those two sentences applied somewhere.

### Timeouts — every operation is bounded, and the bound is stated

`RecallBudget` already sets the precedent with `MaximumDuration` (30s default) and the rule
that *"a zero field means 'unset', never 'unlimited': an unlimited budget is what this type
exists to prevent."* Extend it to everything:

| Operation | Bound | On expiry | On-path? |
| --- | --- | --- | --- |
| `RunPreWorkGate` total | 30 s (existing) | return what was gathered, `FellBack` if none | **yes** — before planning |
| One eligibility evaluation | 1 s | candidate is `rejected` with reason `evaluation-timeout` | yes |
| Rendering one item | 250 ms | drop that item, keep the rest (poison-pill isolation below) | yes |
| One model gate call | 10 s | **abstain** → deterministic default | yes |
| One traversal operation | 2 s | typed `duration` stop | yes |
| Whole descent within an attempt | inherits `TraversalBudget` | typed stop, run continues | yes |
| Mint pipeline, one candidate | 5 s | refuse with `mint-timeout`, evidence stays in L0 | no — at close |
| Cascade | bounded at 2000 artifacts (existing) | `ErrMemoryArtifactLineageTooLarge`, **fails loud** | no |
| Staleness scan, one batch | 60 s | checkpoint and resume | no |
| Promotion ladder, one route | 30 s | record `inconclusive` in A.11, try next route | no |

Two rules that make the table cheap to honour:

- **A zero field means unset, never unlimited.** Inherited verbatim from `RecallBudget`.
- **On-path operations degrade; off-path operations checkpoint.** A run cannot wait, so an
  on-path timeout produces a partial answer with a reason. A background sweep can afford to
  resume, so it must, rather than restarting and never finishing on a large store.

### Retry classification

The idempotency keys throughout Appendix A exist for correctness. Operationally they are
what makes retry *safe*, which is the more common reason to need them.

| Class | Operations | Policy |
| --- | --- | --- |
| **Retryable** — idempotent, keyed | every memory write, cascade, materialisation | 3 attempts, exponential backoff, then record failure and continue |
| **Retry once** — expensive, keyed | re-derivation, promotion-route execution | one retry; a second failure records `inconclusive`, not an error |
| **Never retry** — abstention is the answer | model gates | a timeout *is* the verdict (`unknown`). Retrying converts a fast abstain into a slow one |
| **Never retry** — the failure is the signal | falsification replay, promotion test | a test that failed to run is not a test that passed. Record and stop |
| **No retry possible** | migrations | one transaction; failure rolls back |

**Never retry a model gate.** Guard 3 of §4.10 says `unknown` fails closed to the
deterministic default; a retry loop turns a 10-second degradation into a 30-second one and
reaches the same answer. This is the guard most likely to be "improved" into a bug.

### Transaction boundaries

Which groups must be atomic, and the one that cannot be:

| Must be one transaction | Why |
| --- | --- |
| mint + evidence + supporting episode + `derived_from` | a partial artifact is an artifact with unknown provenance, which the Known/UnknownReason rule forbids representing as absence |
| statement citations + `derived_from` materialisation | two writers for one truth otherwise (§4.14) |
| invalidate prior + mint successor + supersession edge | the churn-loop fix depends on the edge existing whenever the successor does |
| quarantine + cascade | a half-cascaded invalidation leaves authority-bearing descendants of a failed claim standing — the exact §31 violation the cascade exists to prevent |
| retire + tombstone | a retirement without its tombstone reopens the loop |

**The one that cannot be atomic: exposure and injection.** The exposure row is a database
write; the injection is a prompt sent to a provider. There is no transaction spanning both.
So: **write the exposure row before the model call, never after.** A crash between them then
over-records exposure, which makes a memory look slightly less effective than it was — a
conservative error. Writing after would under-record, silently inflating measured
effectiveness and contaminating the clean-room cohort, which is the error that corrupts the
experiment.

### The degradation ladder

What the run sees as each layer fails, in order of severity:

```
  everything works        ─► ranked, rendered, budgeted memory in context
  one item fails to render─► that item dropped with a reason; others unaffected
  ranking unavailable     ─► deterministic id order; truncation reason recorded
  model gate down         ─► abstain → deterministic discovery only
  eligibility errors      ─► that candidate rejected with reason; others proceed
  retrieval times out     ─► partial set + FellBack-style reason
  memory store unreachable─► zero items, fallback recorded, PLANNING PROCEEDS
  ─────────────────────────────────────────────────────────────────────────────
  at no point does the run stop
```

The bottom row is the contract. A completely unavailable memory subsystem produces a run
identical to one from before any of this existed, plus one recorded fallback.

### Poison-pill isolation

One malformed artifact must not cost the other seven. Every per-item operation —
rendering, eligibility, ranking, traversal resolution — is isolated **per item**, and a
failure drops that item with a typed reason rather than aborting the batch.

This matters more here than in most systems because memory is *user-influenced data*: a
curator's correction, a model-proposed candidate, or a widened-capture hypothesis can all
put content into the store that the renderer has never seen. Batch-abort semantics would let
one such item silently disable memory for every run in the project.

### Concurrency

| Race | Resolution |
| --- | --- |
| Two runs mint the same fact | `UNIQUE(artifact_id, idempotency_key)`; loser reconfirms |
| Two runs materialise the same projection | deterministic key on `(base set SHA, rule id, rule version)` — A.14 |
| Curator vs extraction on one artifact | last write wins on content; **maturity transitions are ordered by the existing transition validation**, which refuses an illegal from-state, so a concurrent quarantine cannot be overwritten by a concurrent promotion |
| Curator deletes mid-run | the consumption re-check (§4.12) drops it before injection |
| `UpsertExtractedMemoryFact` find-then-mint | **a genuine read-modify-write race.** Two concurrent extractions of the same new fact both find nothing and both mint. Resolution: the deterministic seed already in the key makes the second a no-op — but only if both derive the same seed, which holds for same-episode extraction and **not** across episodes. Cross-episode duplicates are caught by the next dedupe pass, not prevented |
| Clock moves backward | **no idempotency key may include a timestamp.** Every key in A.14 is derived from ids and content hashes; keep it that way |

That last row is a rule rather than a resolution: time-derived keys break retry safety
exactly when the clock is least trustworthy.

### Cost and cardinality guards

Model gates spend money, and `run-live` sits in the deny list precisely because spend is
governed (L4). So:

| Guard | Bound | On breach |
| --- | --- | --- |
| Model-gate spend per run | derived from the run's own budget snapshot | disable model gates for the run, deterministic only, recorded |
| Model-gate spend per day, per project | declared setting | gates drop to shadow mode |
| Mints per episode | 50 | refuse further mints with `episode-mint-cap`, record the count |
| Hypotheses per episode | 20 | same |
| Contradictions open per project | 200 | stop opening new ones, raise one meta-contradiction — a system with 200 open questions has an unattended queue, not a memory problem |
| Async materialisation queue depth | 100 | drop lowest read-pressure, record |

The mint cap is the one that prevents the widened capture in Phase 4 from turning a
500-declaration run into 500 memories. Capture is total by design; **cardinality is not**.

### What must fail loud

Fail-soft is the default and these are the exceptions. Each is a case where continuing
silently produces a wrong belief rather than a missing one:

1. **A bounded scan exceeding its bound** — the existing precedent
   (`ErrMemoryFactExtractionScopeTooLarge`, `ErrMemoryArtifactLineageTooLarge`). Truncating
   risks a false "no match", which mints a duplicate.
2. **A partial cascade** — descendants of a failed claim left authority-bearing.
3. **A citation check failure** — the projection is refused entirely, never partially
   accepted.
4. **A migration failure** — no partial schema.
5. **An idempotency-key collision with different content** — two different facts claiming
   one key means a key derivation is wrong, and every retry after it is unsafe.

Everything else records and continues.

## 4.22 Consolidated invariants

```
 1  Authority lives at L0 and is inherited downward-capped, never generated
    by a projection.
 2  level = max(base.level) + 1, stamped at write, never walked at read.
 3  A projection's base must be level-uniform.
 4  cost(Ln) ≤ cost(L(n−1)) / K in tokens against a pinned tokenizer, or the
    write is refused.
 5  A chain ends at the first unreplayable transform.
 6  Negatives stop at L2. Positives and constraints climb to L4.
 7  Floor is L1. L0 is cited, never injected.
 8  Kind is immutable per artifact: a kind change is mint-new + link + retire.
 9  Descent is per-artifact, per-level, per-gate — never a whole-context drop.
10  Descend before climbing the model ladder; carry context up, void the pair.
11  Exposure, influence, and efficacy are three separate records.
12  A model gate may narrow, order, or propose — never admit, authorize, or
    finally reject.
13  Every model verdict is agent-self-report at strength none.
14  Every refusal, truncation, void, and stop carries a reason code.
15  Quarantine is terminal; successors get new identities.
16  Nothing here acquires a name that a §31 mechanism already has.
17  Every artifact declares an admissibility domain. A spend-domain artifact
    can never inform a correctness gate, and a navigation-domain artifact can
    inform neither.
18  Every curation mutation is user-authored, approval-bound, and idempotent-
    keyed. A model may propose; it may never mutate.
19  Correction never restores authority: a corrected revision returns to
    candidate and re-earns validation.
20  Delete is preceded by a preview, and the delete request must carry the
    exact cascade set the preview returned.
21  Re-derivation never edits in place: an output that differs quarantines the
    stale projection and mints a new revision at candidate.
22  Ascent results are always navigation domain. Going up never launders a
    specific fact into a general claim.
23  Cite returns evidence ids, never evidence content.
24  Memory never causes a stage to be skipped. It may recommend a declared
    profile, which a person or settings still chooses, and skip-audit records
    that the profile was memory-recommended.
25  Ranking never changes eligibility. The order is a total lexicographic
    order ending in artifact id, so it is reproducible; a model reranker may
    permute within a tier and never across one.
26  A seeded rung is never evidence for itself. Entry depth reads the rung
    actually executing; efficacy groups on seeded-versus-climbed; and rung
    prediction trains only on climbed and exploring runs, because a seeded
    rung is a prediction that was never tested.
27  Level, polarity, and domain live at artifact grain, because the edge that
    defines level is artifact-grained. Derivation rule, base hash, and
    projection version live at revision grain.
28  Statement citations are the written primitive; derived_from is materialised
    from them in the same transaction and never hand-written for a projection.
29  derived_from is acyclic by the level invariant and needs no visited set.
    influenced_by is not, and every traversal that includes it carries a
    visited set and a depth bound.
30  Traversal returns addresses, never content, and every operation is bounded
    before it runs and reports the stop reason when the bound binds.
31  The project boundary is re-checked on every traversal hop, not only at
    write.
32  Storage is canonical structured JSON; the surface form is a deterministic
    template render of it. No model sits in the rendering path.
33  Polarity sets the lead verb and domain sets the hedge, so what a statement
    is entitled to decide is readable without interpreting a field.
34  One renderer serves the prompt and the inspector, so a person debugging an
    injection reads what the run read.
35  Truncation drops continuation lines, never the lead sentence.
36  Ascent is fan-in and carries an explicit numeric cap with a typed stop, not
    an assumption that the set is small.
37  Consumption of a stored eligible set re-checks deletion and maturity
    immediately before injection, because curation races the forecast-to-run
    gap.
39  The drill-through term in entry depth contributes at most +1 in total, and
    a declared probe fraction enters two levels lower regardless of history.
40  T1-T5 is the injection order only. Responses order by recency, show
    rejected candidates with reasons, and are never recorded as exposures.
41  The diversity cap is enforced while walking the sorted list, never as a
    pre-filter.
42  Everything the agent produces is captured as a hypothesis: inert,
    navigation domain, strength none, never injected on a first attempt.
43  A hypothesis leaves that state only by mechanising, reproducing,
    corroborating across episodes with disjoint exposure, or surviving a
    clean/exposed experiment. Failing all four, it expires.
44  Corroboration counts only across episodes that did not see each other.
    Recurrence inside one exposure family is the memory confirming itself.
45  A non-accepted episode mints no positives, and still mints negatives,
    hypotheses, and routing evidence. "No positives" is not "nothing".
46  Failed attempts inside an accepted episode are captured, not discarded.
47  An advisory pattern's indexed gate is validated against
    pipeline.ModelBearingStages() at settings time.
48  A mechanical rule cannot move from warn to enforce without its replay and
    false-positive counts stored beside it.
49  Truth and effectiveness are measured separately. Effectiveness is never
    evidence of truth: a false claim can correlate with success.
50  Truth failures quarantine immediately. Effectiveness failures demote in
    ranking. A false memory is a correctness risk; an ineffective one is a cost.
51  Authority requires falsifiability. A claim with no possible oracle can
    never exceed navigation domain.
52  A rejection justification is stored and read, not just its enum. The same
    reason repeated is a truth signal arriving through an effectiveness channel.
53  Exposure is decided by whether material entered an attempt's context, not
    by who requested it.
54  The scorecard is derived from the event tables, never stored as mutable
    state that could drift from the events it summarises.
55  A condition that should have produced something and produced nothing is a
    FAILURE, not a skip. A skip is what a reader scrolls past — this is what
    kept the atom registry empty for a session (L3).
56  Bound a loop because it is unbounded, not because something reads it yet
    (L6, EXT-006).
57  Never add a component without a caller. The dominant failure mode in this
    subsystem is implemented-and-never-invoked, not wrong (L5).
58  A context item's label is part of its correctness. Correct content under a
    label that misstates what it is has already cost six attempts (L1).
59  Minting is not the safe default. Refusing costs one re-derivable memory;
    admitting a malformed one costs a permanent slot and a corrupted counter.
60  Malformation is a third failure mode, orthogonal to truth and to
    effectiveness, and it is caught at mint, not discovered later.
61  If the renderer cannot produce an imperative lead sentence from the stored
    fields, the memory is malformed and is refused.
62  Retirement is not quarantine. Retiring says the memory never earned its
    slot; it carries no counterexample, never cascades, and the same claim may
    be minted again later under a new identity.
63  Quality failures never cascade. Only truth failures propagate.
64  Every quality refusal is recorded with its gate and reason. A silent drop
    is indistinguishable from a capture path that never ran.
65  Three cases never auto-fail: a memory with an open contradiction, one a
    curator has affirmed, and the last surviving memory of its kind for a
    repository.
66  A successor records a derived_from edge to the fact it replaced. Losing
    that edge loses supersession history and reopens the churn loop.
67  Over-scope is not falsehood. A memory true in some contexts is narrowed by
    a predicate, not quarantined — and the narrowing is replayed against the
    artifact's own supporting episodes before it is accepted.
68  preferred-for-experiment is earned by effectiveness, never by more evidence
    of truth. "Confirmed often" must never come to mean "better".
69  Retirement leaves a tombstone: normalised identity, reason, and counts. A
    system that cannot remember deciding against something decides it again.
70  Nothing deletes a memory on a timer. Retirement removes it from retrieval;
    deletion is human-only, preview-first.
71  Staleness scanning is event-driven, never a periodic sweep. A sweep is work
    proportional to store size, growing exactly as the store succeeds.
72  Precedence unblocks a run; it never settles a contradiction. Every real
    collision resolves for the run AND files a contradiction that stays open.
73  Two positives are alternatives, not a contradiction, unless their
    applicability overlaps and one is falsified.
74  Mutual contradiction proves one memory is false without proving which, so
    it opens a contradiction and never quarantines on its own.
75  Collision detection is bounded to mint-time and co-retrieval. There is no
    global scan, and contradictory memories that never co-occur stay
    undetected — a stated limitation, not coverage.
76  A neg-neg deadlock escalates. Prohibitions are suspended per-run, visibly
    and with a reason, never silently dropped to make progress.
77  Every defect the design records has a scheduled owner. A defect fixed in
    prose and unscheduled in the plan is not fixed.
78  Four grouping keys exist and none is the others: normalised identity,
    collision key, family, routing key. Containment runs one way only.
79  A hypothesis waives the SOURCE gate, never the FORM gates.
80  The tombstone check runs before dedupe, so a retired identity cannot be
    reconfirmed back into life.
81  Every design section, schema object, and hook has an owning plan item.
    Anything unowned is unbuilt, whatever the prose says.
82  A schema object ships with the code that writes it, never ahead of it.
83  Memory never fails a run. A task that would have succeeded without memory
    must not fail because of it.
84  Fail soft on the run, loud in the ledger. A best-effort path that swallows
    its errors is indistinguishable from one that never ran.
85  Every operation is time-bounded, and a zero bound means unset, never
    unlimited. On-path operations degrade; off-path operations checkpoint.
86  Never retry a model gate. A timeout IS the verdict; retrying converts a
    fast abstain into a slow one and reaches the same answer.
87  Write the exposure row BEFORE the model call. Over-recording exposure is
    conservative; under-recording silently inflates measured effectiveness.
88  Quarantine and its cascade are one transaction. A half-cascade leaves
    authority-bearing descendants of a failed claim standing.
89  No idempotency key contains a timestamp. Time-derived keys break retry
    safety exactly when the clock is least trustworthy.
90  Every per-item operation is isolated per item. One malformed artifact must
    never disable memory for the whole project.
91  Capture is total; cardinality is not. Per-episode mint caps are what stop
    widened capture from turning one run into hundreds of memories.
92  Every history-derived term is absent, not zero, until its sample threshold
    is met. A rate of 0/0 read as 0% inverts entry depth on new projects.
93  Capability is gated on the project's own evidence. COLD projects run
    deterministic capture only, which is exactly the pre-memory system.
94  Pre-gate artifacts are grandfathered and stamped, never silently blended.
    A cohort you can name is a cohort you can retire gradually.
95  Extraction happens at acceptance; retrieval scope widens at merge. Until a
    binding commit reaches the default branch, the fact describes a world only
    that branch is in.
96  Memory has one budget and a fixed shed order. It degrades toward its
    deterministic core, never toward nothing.
97  Never surface a zero. A line that is usually empty is a line nobody reads,
    and the moment it matters it is skipped with all the empty ones.
98  A collision at mint files a contradiction and mints anyway. Refusing the
    newcomer would assume the incumbent is right, which is the one thing a
    collision proves nobody knows.
```

---

# Part V — Undefined terms and open questions

These gate implementation. Each entry states what breaks if the obvious default is chosen.

| Term | Where it is used | Problem with the obvious default | Proposed resolution |
| --- | --- | --- | --- |
| **family** | Read pressure, holdout bucketing, drill-through statistics | `EvidenceFamily` (`memory.go:1283`) is a transitive closure computed by graph walk. It is emergent, not stable: a later artifact citing an old one retroactively enlarges that old artifact's family mid-experiment, breaking any counter keyed on it | Define as a **stable, versioned projection** over (project, content repository, kind, polarity). Stamp the version on every record keyed by it |
| **routing key** | Entry depth, efficacy grouping, skip-descent | No prior art in `retrievalgate`, `retrieval`, or `coordinator` | Use `MEM-022`'s declared, versioned routing-key projection over structured fields only. Do not invent a second one |
| **read pressure** | Lazy materialisation trigger | A raw retrieval counter makes popular families grow levels regardless of whether anyone descends into them | Count **descents through** the family, not retrievals of it. A family nobody drills into needs no summary |
| **top_level** | `entry_level` clamp | If it is a global constant, terse families that legitimately stop at L1 get an entry level pointing at a level that does not exist | Per-family: the highest level actually materialised for that family, read from the stamp |
| **k** (recurrence bar) | Negative promotion, positive promotion above L1 | No cold-start value exists, and `k=1` collapses the bar entirely | Start at `k=3`; record it as a settings value with a version, so a later measurement has one place to argue with |
| **cost** for the compression invariant | §4.1 | Bytes permanently starve terse families | Tokens against a pinned, schema-tracked tokenizer version |
| **prompt-template versioning** | All seven model gates | There is no existing home for "a coordinator-owned, versioned prompt whose output is structurally constrained" | Needs a small piece of infrastructure this design assumes and does not specify. **Open.** |
| **Escalation interaction** | An episode in the clean-room cohort that also hits a `MEM-028` exploration draw | Two independent cohort assignments with no stated precedence | **Open.** Clean room should almost certainly win, but state it |
| **confirmation-count bands** | Ranking tier T4 | Raw counts make the order twitch on every reconfirmation, so the exposure-set hash changes without the set changing | Band them; band edges are part of the projection version, exactly as `MEM-022` treats its own |
| **per-kind diversity cap** | Ranking | An uncapped ranker fills all 8 slots with near-identical facts of one kind | Start at half the slots; record as a stop reason when it binds |
| **drill-through threshold** | Skip-descent check, ranking demotion | No cold-start value; at n = 0 every rate is 0/0 | Abstain until a minimum sample exists, and rank neutrally in the meantime — never treat unknown as good |
| **value density** | Ranking | It was the one place a tuned weight crept back in, and it was never actually defined | **Cut from v1** (§4.19). Add only when the descent records say what a slot is worth |
| **rejection-reason read path** | The response consumer showing rejected candidates with reasons | `memory_retrieval_candidates` carries `candidate_source` and `similarity_score`, and decisions carry a typed reason — but the read path into `memoryinspector` has not been traced end to end. It may need no new columns, or it may need a join the UI cannot currently express | **Open.** Trace it before scoping the inspector work in Phase 1 |

### Resolved by this pass

The earlier draft left **family**, **routing key**, and **cost units** open. They now
resolve: *routing key* is `MEM-022`'s versioned projection and nothing invents a second;
*cost* is tokens against a pinned tokenizer; *family* is a stable versioned projection over
(project, content repository, kind, polarity) rather than the emergent `EvidenceFamily`
closure.

---

# Part VI — Sequenced plan of work

The original ordering was wrong. D1, D2, and D3 together say the gate does not check
authority, self-confirmation is open, and retrieval has never once succeeded. A leveled
cascade on top of that is a second floor over an unbuilt first.

### Phase 0 — Correctness, before anything else

1. **Fix the eligibility gate (D1).** Add the authority-bearing check to
   `EvaluateEligibility`; add a maturity predicate to the discovery queries in
   `memory_retrieval_discovery.go`. Small, self-contained, no schema change.
2. **Close the self-confirmation hole (D2).** Route mint-time evidence through
   `ConfirmsMemoryArtifactIndependently`. Write supporting-episode exposure rows at
   injection time, not only at extraction.
3. **Fix the stale comment** at `episode_lifecycle.go:337-357`.

### Phase 1 — Curation, and make recall fire once

These two are independent and can run in parallel. Both are high value and neither needs
the cascade.

4. **The curation surface (§4.12).** Extend `MemoryService` with correct, preview-delete,
   delete, quarantine, and retire; wire the four unreachable domain functions; add the
   actions to `memoryinspector`. This is mostly wiring, and it is the only lane that lets a
   person repair a wrong fact that auto-promotion has already canonised.
5. **Deterministic ranking (§4.19).** Replace the arbitrary prefix with the lexicographic
   order. No schema, no model, no measurement required — and until it lands, every
   experiment downstream is confounded by which items the database happened to return
   first.
6. **Aggregate `classifyReuseRegret` (§7.5).** It already computes `recall-miss` vs
   `registry-gap` per produced declaration on every run, and nothing reads the
   distribution. It is the direct empirical answer to `LAD-002` and it decides whether the
   next item is worth building at all: `recall-miss` means the search surface is the
   defect, `registry-gap` means capture is. **Gates item 7.**
7. **Model discovery channel (§4.10 ①), shadow then live.** No new schema —
   `DiscoveryChannel` and the candidate log already exist. Per L3, the target is sharper
   than "widen discovery": recall already runs and already searched **200 retained
   artifacts and matched none**, because matching is exact normalised documentation
   identity. **Success criterion: produce a match where exact identity produced none, over
   the 200 artifacts already on disk.** Testable in shadow mode against retained data, with
   no live run and no spend.
8. **Show rejection reasons in the inspector.** The reasons are already durable and never
   surfaced. One read path; it turns "memory isn't helping" from a mystery into a
   diagnosis. **Contingent on Part V's open item** — the read path into `memoryinspector`
   has not been traced end to end, so trace it before committing this to the phase. If it
   needs a join the UI cannot currently express, it moves to Phase 2.
9. **`MEM-017` — presentation and context-item classification (§4.20), degraded header.**
   Per L2 this is the keystone: `MEM-004`, `MEM-004a`, and all of `MEM-018`..`MEM-021`
   depend on it, and per L1 a mislabelled item has already cost six attempts on a trivial
   task. Half of it is done — `last-test-run-output` became `work-this-attempt-must-do`;
   the classification of every remaining context item by evidence strength is not. Stop injecting `json.Marshal`
   output; extend `DescribeMemoryArtifactContent` into the shared renderer and use it on
   both prompt paths. **Ships with `[<candidate-id> ev:<n>]` only** — `L<level>` and the
   polarity glyph read columns that Phase 2 item 11 adds, and
   `DescribeMemoryArtifactContent(content)` (`transport/memory_service.go:319`) takes
   content alone today. The full header lands with Phase 2; the renderer's *signature*
   grows across the two phases, not just its callers. 30–45 % fewer tokens per item
   (§4.20), one format instead of three.

### Phase 2 — The prerequisite for any derived layer

10. **Consume the influence feedback that already exists (§4.11, §4.9).** `rejected` +
   justification is written on every rejection and read by nothing. Wire it into ranking
   demotion and contradiction-opening. No schema, no model, no measurement — the data has
   been accumulating this whole time.
11. **The falsification watch (§4.11 oracle ③).** Match new `validation_run_results`
    against the claims of live memory artifacts; file a contradiction on disagreement. Free
    truth verification from evidence the system already produces.
12. **Citation checker (§4.10 ②).** Deterministic, small, and the thing that makes a summary
   layer safe. Build it before any summary generator exists to need it.
13. **Write the lineage edges (§4.14),** starting with the free one: the extraction path
    already holds `InvalidatedPriorArtifactID` when it re-mints on a content change and
    drops it. One `RecordMemoryArtifactDerivedFrom` call on a path that already ran gives
    the graph its first real writer. `derived_from` and `influenced_by` have zero
   production writers today, so the graph is empty and every traversal returns nothing.
   Nothing in Phase 2 or later works until something writes an edge.
14. **The artifact-grained columns and their backfill (§X.2)** — `level`, `polarity`,
    `admissibility_domain`, `collision_key`, `admitted_under`, `binding_scope` — plus the two
    indexes. The backfill ships in the same migration because three columns are `NOT NULL`,
    and the per-kind polarity mapping is reviewed once before it is written: it cannot be
    corrected in bulk afterwards.
14a. **Branch scoping (§X.3).** The retrieval predicate, and the merge event that flips a
    branch's facts to `default`. One indexed comparison on the read path, one update on an
    event that already happens.
15. **Traversal API (§4.15)** — the address space and the four operations under one
    `TraversalBudget`. Every index it needs already exists (§4.14), so this is five bounded
    queries and a typed stop enum, not new infrastructure. Carries three fixes that had no
    home of their own:
    - **D13** — `TraversalBudget` bounds derive from `provider_pricing_revisions` /
      `provider_price_components` (`migrations/000009`). Until they do, §4.8's
      descend-before-climb ordering rule is asserted rather than computed.
    - **Entry depth (§4.7)** was specified and never scheduled. It lands here as a pure
      function in `internal/planning` beside `BuildPlanningProfile`, over the profile plus a
      routing-key statistics struct — testable without storage, unreachable by a model.
    - **D12** — inside it, `RouteRiskFloor = 3` and `Uncertainty ≥ 40` are mutually
      exclusive. They fire together in the common case today and silently over-suppress
      entry depth by one level.

16. **Wire the invalidation cascade (§4.6).**
    `CascadeMemoryArtifactInvalidationTransitively` is 314 lines, tested, and unreachable.
    Once item 13 writes edges it has a graph, and once item 11 files falsifications it has a
    trigger. This item is the connection between them, plus §4.14's correction: auto-quarantine
    joins the **current** citation set; the lifetime edge union only ever flags.

### Phase 3 — The summary layer, under existing tickets

17. **`MEM-012a`** — call the candidacy funnel from the extraction path. It has been
    designed and tested with no production caller; nothing is currently refused in fact.
18. **`MEM-012`..`MEM-015`** — the navigational summary layer, no authority, every statement
    resolving downward. Levels are an internal detail; no `Ln` names reach source or schema.
    **D9** lands here: materialisation is enqueued and asynchronous, never on the read path,
    and the write is idempotency-keyed on `(base set SHA, rule id, rule version)` so two
    tasks crossing the threshold together resolve on the existing
    `UNIQUE(artifact_id, idempotency_key)` rather than double-minting.
19. **`MEM-017`..`MEM-021`** — the drill-down projection and the descent path, keeping full
    prompts, tool outputs, patches, and logs behind handles rather than in context.

### Phase 4 — Total capture and the promotion ladder

Renamed from "negative capture": negatives are one of five things currently discarded.

20. **Capture idempotency keys (D10) and gate-failure capture.** The keys come first and are
    a precondition for everything else in this phase: A.14 specifies them, nothing builds
    them, and a retried episode-close currently either double-writes or hits an unhandled
    UNIQUE violation. Then gate-failure capture at `end-to-end-tests`, `adversarial`, and
    `atom-verification`
    first (§4.16: those three fail with a reproducible input and a stable oracle, so three
    of the four promotion conditions are satisfied at capture). Redacted, minting negatives
    at L1. Gate failures are currently discarded entirely — the largest untapped signal in
    the system.
21. **The mint pipeline (§9.2) — admission (§4.3), quality gates (§4.11b Q1–Q7), plus D11.**
    The canonical ordered sequence, not the gates alone: §4.3's source admission, the form
    gates, the tombstone check before dedupe, and collision after it. D11: positives take the same
    k-recurrence bar as negatives before any promotion above L1. Today a single
    flaky-but-passing run can canonise a positive that reaches the highest-blast-radius
    surface with zero repeat confirmation, while the symmetric risk on the negative side is
    heavily gated. Pure predicates over data already at
    hand at mint, plus one query. They must land *with* capture widening, not after: the
    point of total capture is volume, and volume without a form gate is how the store fills
    with unmatchable memories.
22. **Hypothesis capture (§4.5).** Everything the agent produces — narrative, tool trace,
    clarification questions — into `observation-hypothesis`, redacted, deduped by
    normalised statement. Cheap: the content type and its strength pin already exist, and a
    hypothesis claims nothing, so there is no admission argument to win.
23. **Capture from the other three episode outcomes and from failed attempts inside
    accepted ones.** Rejected, abandoned, and unresolved episodes currently teach nothing;
    so do the failed attempts inside a success. Negatives and hypotheses only — never
    positives.
24. **The three new content types (§4.5)** and the `kind` widening. Its own migration and
    its own test pass; see Appendix A.10 for why it must not be bundled.
25. **The promotion ladder**, routes ① mechanise and ② reproduce first — both are
    mechanical and neither needs a control arm. ③ corroborate next, once enough episodes
    exist to have disjoint exposure families. ④ experiment last, since it needs the
    clean/exposed machinery.
26. **Propose-and-execute promotion** to `accepted-regression-case`, then retirement —
    §4.4's full lap, the only memory type with a designed exit.
27. **Capture index for the remaining stages**, as a table beside `Flow`.

28. **Collision detection (§4.11c).** The `collision_key` column and its version (A.1), the
    mint-time lookup (§9.2 step 6), the co-retrieval pairwise check over the presented set,
    and truth oracle ⑥ filing into the contradiction table (A.12). Explicitly **not** a
    global scan — detection is bounded to those two points and the limitation is recorded
    rather than disguised as coverage.
29. **Contradictions and tombstones as real records (A.12, A.13).** Both are referenced
    throughout the design and neither existed as a table until this pass. Tombstones are a
    precondition for the mint pipeline's step 3, so they land with item 21, not after it:
    without them, retirement is a loop.
30. **The neg-neg deadlock escalation (§4.11c).** The two mechanical proxies — k consecutive
    attempts rejected by different negatives on one collision key, and an agent report that
    every option is prohibited — plus per-run suspension of the newest negatives, recorded
    with its reason. Never a silent drop.

### Phase 5 — Spend-domain memory

Independent of the correctness lane and gated only by the domain axis landing.

31. **`MEM-022`/`MEM-023` (§4.18)** — the versioned routing-key projection and the cross-version
    read refusal. Nothing else in this document may invent a second routing key.
32. **`MEM-024`..`MEM-029`** — rung seeding with top-truncation, the approval-rung refusal,
    the exploring fraction, and separate population reporting.
33. **Profile recommendation (§4.17)** — memory surfaces the evidence, a person approves
    the profile, `skip-audit` records that the profile was memory-recommended.

### Defect coverage — the gap this plan had

D1, D2, and D3 are scheduled above. **D4 through D16 were fixed in the design text and never
scheduled as work.** Some genuinely need no item; several do. Stated so nothing is carried
by a paragraph alone:

| Defect | Where the work lives | Item |
| --- | --- | --- |
| D4 first-attempt injection | absorbed into the surface table; the mechanical-rule bar is enforced by §4.5's ladder | 25 |
| D5 holdout vs clean room | design-only — the new holdout was cut | — |
| D6 redaction | step 0 of the mint pipeline (§9.2) | 21 |
| D7 schema/kind immutability | columns and kind widening | 14, 24 |
| D8 mid-run schema | exposure and descent tables | 15, 19 |
| D9 async materialisation | idempotency-keyed async materialisation | 19 |
| D10 capture idempotency keys | precondition for Phase 4, ahead of capture | 20 |
| D11 positive recurrence bar | same k-recurrence bar as negatives | 21 |
| D12 entry-depth mutual exclusion | inside entry depth, which was itself unscheduled | 15 |
| D13 cost from the pricing tables | `TraversalBudget` bounds | 15 |
| D14 glue terms | Part V resolutions | — |
| D15 CRUD | curation surface | 4 |
| D16 ranking | deterministic order | 5 |

**All sixteen now have a home.** The five that did not were the kind of thing that stays
undone forever once a design says "fixed" and a plan never says "by whom" — and one of them
(D12) had no home because **entry depth itself was specified and never scheduled**, which is
the gap that found the gap.

### Migration schedule — every schema object has an owning item

Ships with its feature, never ahead of it. A table landing before the code that writes it is
a component with no caller, which Part II-B L5 says is this subsystem's dominant failure
mode.

| Object | What needs it | Item |
| --- | --- | --- |
| A.1 artifact columns + index | level, polarity, domain, collision key | 14, 28 |
| A.2 triggers (level monotone / uniform / negative ceiling) | the level invariants | 14 |
| A.3 per-injection exposure | exposure vectors, clean/exposed cohorts | 19 |
| A.4 descent records | drill-through, budget accounting | 19 |
| A.5 model gate verdicts | shadow-mode comparison | 7 |
| A.6 routing records | spend-domain memory | 31 |
| A.7 curation audit | the curation surface | 4 |
| A.8 statement citations | citation checker, `derived_from` materialisation | 12 |
| A.9 `memory_traversal_events` | traversal logging — **traversal is unloggable until it lands** | 15 |
| A.10 kind widening | the three new content types — **ships alone** | 24 |
| A.11 hypothesis promotion attempts | route ⑤ auditability | 25 |
| A.12 contradictions | every oracle, every collision | 29 |
| A.13 tombstones | mint pipeline step 3 | 29 |
| A.14 idempotency keys | all capture triggers | 20 |

### Hook coverage — all 22 owned

| Hook | Item | Hook | Item |
| --- | --- | --- | --- |
| H1 discovery + model channel | 7 | H12 influence consumption | 10 |
| H2 eligibility + authority gate | 1 | H13 regret aggregation | 6 |
| H3 consumption re-validation | 2 | H14 capture: accepted facts | exists |
| H4 unified pre-work assembly | 5 | H15 capture: negatives | 20 |
| H5 collision on presented set | 28 | H16 capture: hypotheses | 22 |
| H6 rank + diversity cap | 5 | H17 mint pipeline | 21 |
| H7 render (`MEM-017`) | 9 | H18 falsification watch | 11 |
| H8 exposure vector | 19 | H19 staleness scan | 36 |
| H9 supporting-episode write | 2 | H20 promotion ladder | 25 |
| H10 descent trigger + budget | 15, 19 | H21 retirement sweep | 29, 36 |
| H11 influence report parse | exists | H22 curation surface | 4 |

Six more, added by the collision, lifecycle, and operational passes:

| Hook | Fires at | Writes | Item |
| --- | --- | --- | --- |
| H23 collision check at mint | mint pipeline step 6 | contradictions (A.12) | 28 |
| H24 tombstone write / lookup | retirement; mint step 3 | tombstones (A.13) | 29 |
| H25 cascade on quarantine | falsification or staleness | quarantines, flags | 16 |
| H26 narrowing proposal + replay | block-rate or rejection signal | predicates, new revision | 35 |
| H27 deadlock escalation | k attempts, differing negatives | per-run suspensions | 30 |
| H28 guard enforcement | every operation | timeouts, caps, stop reasons | 34 |

H28 is cross-cutting rather than a point in the flow: it is the budget, timeout, and
cardinality enforcement that every other hook runs inside.

### Exit criteria — how each phase knows it worked

The plan had none, which for a repository with 41 gates and eight memory exit checks is the
omission most likely to let a phase be declared done while achieving nothing.

| Phase | Passes when |
| --- | --- |
| 0 | A `candidate`- or `retired`-maturity artifact is provably unreachable from injection, shown by a test that admits one today and refuses it after |
| 1 | The regret distribution is readable per project; a rejected memory demonstrably ranks lower on the next run; a run's memory items render in the §4.20 grammar with no `json.Marshal` output in any prompt path |
| 1 (stretch) | **Recall fires once.** `LAD-002` closes. Everything downstream is speculative until this is true |
| 2 | A citation that does not resolve fails its derivation, proven by a fixture; `Cite` returns a real L0 address from a real artifact |
| 3 | The funnel refuses a real inadmissible source **in production**, not in a test — `MEM-012a`'s whole point |
| 4 | A gate failure mints a negative; that negative promotes to a regression case; the suite runs it; the memory retires. One full lap |
| 5 | A rung prediction is computed from climbed-only rows, and `skip-audit` attributes a decline to a memory-recommended profile |
| 6 | An interval, not an anecdote |

The Phase 1 stretch criterion is the real one. If items 1–11 all ship and recall still never
fires, the diagnosis is somewhere this document has not looked, and Phases 2–6 should not
start.

### Verification approach

Absent entirely, and this repository has strong existing conventions to inherit rather than
invent:

- **Every new gate gets a bypass-and-restore test.** The precedent is
  `memory_candidacy_funnel`'s own validation (`DEVLOG:9738`): *"a bypass-and-restore pass
  over all three refusal points."* A gate nobody has tried to get around is a gate nobody
  has tested.
- **Every migration in Appendix A gets a real-SQLite fixture**, not a mock. The extraction
  work was tested *"end to end against a real SQLite fixture"* while deliberately left
  uncalled; the fixture is why that was safe.
- **Every refusal path asserts the row it writes**, per invariant 64. A refusal that leaves
  no trace is indistinguishable from a path that never ran, which is the exact defect that
  kept the registry empty for a session (L3).
- **The eight `MemoryCheckID` exit checks** (`internal/exitrun/evaluation.go:331`) are the
  acceptance surface. Anything here that cannot eventually be expressed as one of them, or
  as a new one, is not finished.

### Rollback

Two of the migrations are table rebuilds on `STRICT` tables carrying foreign keys —
A.10's `kind` widening and A.9 option 1. SQLite cannot alter a `CHECK`, so both are
create-copy-drop-rename, and both are irreversible once dependent rows exist under the new
values. Consequence, stated once: **A.10 ships alone, in its own migration, behind its own
test pass**, and the three new kinds are not written by any code path until the following
release. A rebuild that fails halfway with new-kind rows already present has no clean
backward path.

34. **The memory budget and shed order (§X.4).** One cost line with five components, a
    declared fraction of the run's budget, and the fixed degradation order. The cost side is
    measurable now; the payback line reads *unmeasured* until Phase 6 rather than zero.
34a. **The curation trigger (§X.5).** One query against `memory_contradictions` in a summary
    the user already reads — and never surfaced when the count is zero.
34b. **Project maturity gating (§X.1).** COLD / WARM / HOT as versioned thresholds, so no
    capability can fire before the project's own evidence exists.
35. **Operational guards (§4.21).** Timeouts on every operation, the retry classification,
    the five transaction boundaries, poison-pill isolation, and the cardinality caps. Lands
    **with Phase 4**, not after: widened capture without a mint cap is how one run becomes
    five hundred memories, and per-item isolation is what stops one malformed hypothesis
    from disabling memory for the project.
35. **Narrowing (§4.13).** The applicability-predicate write path, which has zero writers
    today, plus the replay guard: a proposed narrowing that would have excluded an episode
    the memory demonstrably helped is over-correction and is refused. This is what turns
    "wrong here" into a scope fix instead of a terminal quarantine.
36. **Event-driven staleness scanning and compaction (§4.13).** The four triggers — revision
    advance, binding change, artifact invalidation, rule-version bump — and the three
    compaction tiers. Never a periodic sweep: that is work proportional to store size,
    growing exactly as the store succeeds.
37. **Statement-level repair (§4.13).** One citation's hash moved and the rest hold ⇒ repair
    that statement, same artifact. The citation set itself changed ⇒ full re-derivation, new
    identity. Cheap, and it stops a single moved row from quarantining a whole projection.

### Phase 6 — Deferred until there is volume

- **The efficacy apparatus (§4.11a)** in full: per-level yield, attempts-to-accept Δ, cost Δ,
  negative block rate. Gated on the Permanent Clean Room cohort having runs in it, which is
  gated on `run-live` being authorised (L4).
- Contradiction and underspecified descent triggers.
- Learned ranking to replace the lexicographic order.
- Any auto-pruning or auto-tuning behaviour.

Keep only drill-through rate and shadow disagreement running before this phase; they need no
control group.

---

# Part VII — The existing plumbing

Traced from source. Line numbers are `internal/coordinator/agent_execution.go` unless
stated.

## 7.1 The spine

`AgentExecution.Run` is one function, lines 140–2163. Every memory touchpoint in a run is a
call inside it, in this order:

```
  Run(ctx, …)
   │
   ├─ :207  openRunEpisode                      episode opens
   ├─ :208  defer closeRunEpisode               ◂ closes ONLY if no human ever looked
   │
   │  ── PRE-PLANNING ─────────────────────────────────────────────────────────
   ├─ :301  runMemoryPreflight(ctx, scope)      atom lane · reads the ATOM REGISTRY
   │          └─ ListAtomDocumentationDiscoveryTextByProject
   │          └─ ListProjectSourceArtifactsExcludingTask
   ├─ :302  loadEligibleMemoryPreflight(taskID) artifact lane · reads the DURABLE
   │          └─ ListEligibleMemoryForTask        eligible set from forecast time
   ├─ :304  loadPreventiveLessons(scope)        lessons lane · gate-emitted text only
   ├─ :305  recordPreventiveLessonExposure      → episodes.advisory_exposure
   ├─ :312  prepareRecallCandidatesAsync        starts the post-loop recall snapshot
   │
   ├─ :318  preworkContext = preflight ⧺ verifiedMemory ⧺ lessons(planning)
   ├─ :368  planFromRequirement(…, preworkContext)     ◂ PLANNING INJECTION POINT
   │
   │  ── ATTEMPT LOOP ──────────────────────────────────────────────────────────
   ├─ :576  RefreshContext callback             re-reads the worktree between rounds
   ├─ :1119 context ⧺ preflight.contextItems()
   ├─ :1120 context ⧺ verifiedMemory.contextItems()
   ├─ :1121 memorySurface = implementation | repair   (repair when a gate sent back)
   ├─ :1127 context ⧺ lessons.contextItemsForSurface(surface, focus)
   ├─ :1164 context ⧺ "work-this-attempt-must-do"     ◂ the L1 rename
   ├─ :1178 loop.Run(RepositoryContext: context)      ◂ ATTEMPT INJECTION POINT
   │
   │  ── COMPLETION ────────────────────────────────────────────────────────────
   ├─ :1972 recordReportedAtomInfluence         parses the completion turn
   ├─ :1981 recallKnownAtomsWithCandidates      ◂ recall runs HERE, after the loop
   ├─ :2026 recordReportedInfluence             parses the completion turn
   └─ return
```

## 7.2 Three lanes, three stores, one context window

| Lane | Pre-work reader | Store it reads | Writer | Format |
| --- | --- | --- | --- | --- |
| Atoms | `runMemoryPreflight` :301 | atom registry (documentation identity) | `registerAndRecordProducedDeclarations`, post-loop | labelled English |
| Memory artifacts | `loadEligibleMemoryPreflight` :302 | `memory_retrieval_candidates` from forecast time | `ExtractDeterministicFactsAtEpisodeClose`, at review | **raw JSON** |
| Lessons | `loadPreventiveLessons` :304 | gate/classifier text, byte-exact | the gates themselves | labelled English |

They have independent caps (8 items/16 KB, 4 atoms/12 KB, `MaximumPresentedItems = 20`
elsewhere), no shared budget, and no arbitration. All three concatenate at :318 and :1119.

## 7.3 Episode close has two paths, and they do different things

```
  closeRunEpisode  (:208, deferred)          closeReviewDecisionEpisode
   │                                          (episode_lifecycle.go:166)
   │  fires when the run ends WITHOUT           │  fires from review_mutations.go:229,
   │  a human decision                          │  after RecordTaskReviewDecision
   │                                            │
   ├─ task is AwaitingReview → RETURN,          ├─ outcome = the real human decision
   │  leave the episode OPEN                    ├─ :237 ExtractDeterministicFacts…
   └─ otherwise → close as ABANDONED            └─ facts minted here, and only here
```

`episodes_immutable_after_close` freezes the row on close, which is why `MEM-001a` moved
closure to the decision site: closing early would permanently stamp `unresolved` on every
episode. **Consequence for this design:** the accepted path is the only one that mints
anything, and the three other outcomes never reach an extractor at all (Part II-B L-series,
§4.5).

## 7.4 The narrow-interface problem, and how it was already solved

`ReviewMutationService` carries **two fields for one value**
(`review_mutations.go:17-29`): `repositories reviewMutationRepositories` (a narrow
interface, implemented by test fakes) and `store *storage.Repositories` (the concrete
value). The comment says why: extraction *"needs more of the repository surface than this
file's narrow interface declares, and widening that interface would break every test
fixture implementing it for reasons unrelated to extraction."*

This is the established pattern for reaching new repository methods from a file that owns a
narrow interface, and it means `episode_lifecycle.go:337-357`'s long comment about
extraction being deliberately uncalled is **doubly stale**: the call exists at
`review_mutations.go:237`, and the interface obstacle it describes was solved by the second
field.

## 7.5 The two atom lanes, and the diagnostic nobody has read

There are two, and they search different stores:

| | `runMemoryPreflight` (:301) | `recallKnownAtoms` (:1981) |
| --- | --- | --- |
| When | before planning | **after the attempt loop** |
| Searches | atom registry, by normalised documentation identity | `ListProjectSourceArtifactsExcludingTask` — **stored source artifacts** |
| Can the run act on it? | yes | no — the code is already written |

`agent_stage_recall.go:63-89` states both plainly: the stage *"still runs after the attempt
loop has already written the code… not before the loop's first attempt as PIPE-050's 'before
anything is built' asks for"*, and its binding search *"only ever names a matching function,
its stored artifact, and its contract hash from `ListProjectSourceArtifactsExcludingTask`"*
rather than the registry that `PIPE-048` populates.

**And it already classifies its own misses.** `classifyReuseRegret`
(`agent_stage_recall.go:704`) computes, per produced declaration that was written rather
than reused:

- **`recall-miss`** — the registry contained a matching contract hash and the
  artifact-based search did not find it. *The search surface is the defect.*
- **`registry-gap`** — the registry did not contain it. *Capture is the defect.*

That distribution is the direct empirical answer to `LAD-002`, it is computed on every run,
and nothing reads it in aggregate. Reading it is free and it decides which fix is real.

## 7.6 Extension points that already exist

Ranked by how little they cost to use:

| Seam | Where | Shape | Currently |
| --- | --- | --- | --- |
| `RepositoryContextItem` | `:1178`, `:368` | `{name, body}` list | the injection surface for everything |
| `RefreshContext` callback | `:576` | `func(ctx) []RepositoryContextItem` | returns patch context only |
| `llmMemoryPolicies` | `run_lessons.go:93` | map surface → policy | 5 surfaces, `Inject`/`PreserveIndependence` |
| `DiscoveryChannel` | `retrievalgate/reasons.go:45` | typed enum + candidate log | 4 channels, vector wired but dark |
| `store` second field | `review_mutations.go:24` | concrete repositories | the pattern for reaching new methods |
| `classifyReuseRegret` | `agent_stage_recall.go:704` | per-declaration reason map | written, never aggregated |
| `SkipAuditClassification` | `skip_audit.go:59` | 4 values incl. profile decline | live in the scheduler |

# Part VIII — Where the enhanced engine inserts

One rule governs all of it, from Part II-B L5: **no component without a caller.** Every
insertion below names the exact seam and the existing call it attaches to.

## 8.1 The seam map

```
  Run
   │
   ├─ :301/:302  ┌─────────────────────────────────────────────────────────┐
   │             │ ① MERGE THE THREE PRE-WORK LANES behind one budget      │
   │             │   new: memoryPreflight → unifiedPreflight               │
   │             │   keeps all three readers; adds ranking (§4.19) and     │
   │             │   one TraversalBudget across them                       │
   │             └─────────────────────────────────────────────────────────┘
   │
   ├─ :318/:368  ┌─────────────────────────────────────────────────────────┐
   │             │ ② RENDERER at the contextItems() boundary  (MEM-017)    │
   │             │   replaces json.Marshal in eligible_memory_preflight    │
   │             │   one renderer, all three lanes, §4.20 grammar          │
   │             └─────────────────────────────────────────────────────────┘
   │
   ├─ :576      ┌─────────────────────────────────────────────────────────┐
   │            │ ③ DESCENT rides RefreshContext                          │
   │            │   the callback already returns []RepositoryContextItem  │
   │            │   between rounds — the only existing mid-run injection  │
   │            │   point. Descent appends to what it returns.            │
   │            └─────────────────────────────────────────────────────────┘
   │
   ├─ :1121     ┌─────────────────────────────────────────────────────────┐
   │            │ ④ SURFACE POLICY already branches here                  │
   │            │   implementation | repair is chosen at :1121-:1124.     │
   │            │   §4.7's table extends llmMemoryPolicies; no new switch │
   │            └─────────────────────────────────────────────────────────┘
   │
   ├─ :1972     ┌─────────────────────────────────────────────────────────┐
   │  :2026     │ ⑤ FEEDBACK CONSUMPTION at the influence recorders       │
   │            │   both already parse the completion turn and write      │
   │            │   dispositions. Add the read side: demote on rejection, │
   │            │   open a contradiction on a repeated justification.     │
   │            └─────────────────────────────────────────────────────────┘
   │
   └─ :1981     ┌─────────────────────────────────────────────────────────┐
                │ ⑥ AGGREGATE classifyReuseRegret                         │
                │   already computed per declaration; nothing reads the   │
                │   distribution. This is the LAD-002 answer.             │
                └─────────────────────────────────────────────────────────┘

  review_mutations.go:237  ┌──────────────────────────────────────────────┐
                           │ ⑦ CAPTURE widens at the existing call        │
                           │   ExtractDeterministicFactsAtEpisodeClose    │
                           │   already runs here with the concrete store. │
                           │   Add: negatives, hypotheses, the other      │
                           │   three outcomes. Same call site, same       │
                           │   best-effort contract.                      │
                           └──────────────────────────────────────────────┘

  retrieval/service.go     ┌──────────────────────────────────────────────┐
   RunPreWorkGate          │ ⑧ MODEL DISCOVERY CHANNEL                    │
                           │   new DiscoveryChannelModelProposed beside   │
                           │   the four; every candidate still runs the   │
                           │   full gate sequence unchanged.              │
                           └──────────────────────────────────────────────┘

  retrievalgate/           ┌──────────────────────────────────────────────┐
   eligibility.go:100      │ ⑨ AUTHORITY GATE — D1                        │
                           │   one more record(...) call in the existing  │
                           │   fixed gate order. Smallest change in the   │
                           │   document, largest correctness effect.      │
                           └──────────────────────────────────────────────┘
```

## 8.2 Insertion detail, in build order

**⑨ Authority gate (D1).** `EvaluateEligibility` (`retrievalgate/eligibility.go:100`) already
runs six gates through a `record(name, outcome)` closure. Add a seventh calling
`maturity.IsAuthorityBearing()`, and add the predicate to the three discovery queries in
`memory_retrieval_discovery.go`. No schema, no new file, no interface change.

**⑥ Regret aggregation.** `classifyReuseRegret` returns `map[string]string` per run. Add a
storage write of the counts and a read that sums them by project. If `recall-miss`
dominates, ⑧ is the right fix; if `registry-gap` dominates, capture is, and ⑧ would have
been wasted work. **This gates ⑧ and costs almost nothing.**

**⑤ Feedback consumption.** `recordReportedInfluence` (:2026) and
`recordReportedAtomInfluence` (:1972) already write dispositions. The read side attaches to
ranking (§4.19 signals) and to §4.11's contradiction path. No schema; the rows exist.

**② Renderer / `MEM-017`.** Replace `json.Marshal` in
`eligible_memory_preflight.go:contextItems()` with the shared renderer built by extending
`transport.DescribeMemoryArtifactContent`. The atom lane's `writeIfPresent` block
(`memory_preflight.go:358-368`) converges on the same grammar. Ships with the degraded
header until ⑩ lands.

**① Unified pre-work.** The three `contextItems()` calls at :318 and :1119-:1128 become one
ranked, budgeted assembly. This is where `MaximumPresentedItems = 20` and the 8/16 KB cap
get reconciled (L6). Behaviour-preserving if ranking is identity-ordered first, which makes
it safe to land before ranking is tuned.

**⑦ Capture widening.** `ExtractDeterministicFactsAtEpisodeClose(ctx, service.store, closed)`
already receives the concrete `*storage.Repositories` and the closed episode carrying its
outcome. Widening it to mint negatives and hypotheses for the non-accepted outcomes is a
change *inside* the existing function — no new call site, no interface widening, and the
best-effort error contract already documented at `review_mutations.go:230-236` still holds.

**⑧ Model discovery channel.** Gated on ⑥. New `DiscoveryChannel` value, a proposal step in
`discoverCandidates`, shadow mode first. Every proposed candidate runs the unchanged gate
sequence, so the blast radius is bounded to "more candidates evaluated".

**③ Descent.** `RefreshContext` (:576) is the only existing mid-run injection point and its
signature is already `func(ctx) []RepositoryContextItem`. Descent results append to what it
returns. **This is also where D8's schema gap bites** — it needs the per-attempt tables
(A.3, A.4) before it can be logged, so it is genuinely later than it looks.

**⑩ Artifact-grained columns.** Migration only; unblocks the full header in ②.

## 8.3 What deliberately does not get a new home

- **No new coordinator file for memory.** Every insertion above attaches to an existing call.
  `Run` is already 2,000 lines and the answer to that is not a parallel 2,000-line memory
  orchestrator.
- **No second retrieval entry point.** `RunPreWorkGate` stays the only one; descent extends
  it rather than paralleling it.
- **No widening of `reviewMutationRepositories`.** The `store` second-field pattern already
  solved this once (§7.4) and is the precedent to follow.
- **No move of `recallKnownAtoms` before the loop.** `PIPE-050` asks for it and
  `agent_stage_recall.go:66-70` says it requires restructuring `Run`. `runMemoryPreflight`
  at :301 is already the pre-loop reader; the post-loop stage should shrink to registration
  and regret classification rather than being relocated.

# Part IX — The unified workflow

This Part exists because Part IV grew section by section. Each addition was individually
grounded, and together they left three things scattered that a builder needs in one place:
the vocabulary of grouping keys, the order of checks at mint, and the complete hook list.
Where this Part and an earlier section disagree, **this Part is the reconciliation** and the
earlier text is the rationale.

## 9.1 Four grouping keys, and none of them is the others

Four distinct projections exist, all coarser or finer than each other, and conflating any
two silently breaks a counter.

| Key | Grain | Answers | Used by | Versioned? |
| --- | --- | --- | --- | --- |
| **Normalised identity** | finest — exact | "is this the same fact?" | dedupe, tombstones | no — exactness *is* the definition |
| **Collision key** | same subject | "are these about the same thing?" | §4.11c collision detection | **yes** |
| **Family** | project × repository × kind × polarity | "which population does this belong to?" | read pressure, drill-through, retirement counters | **yes** |
| **Routing key** | `MEM-022`'s banded structured-field projection | "which task shape is this?" | spend domain only | **yes** |

Containment runs one way: identical normalised identity ⇒ same collision key ⇒ same family.
The converse fails at every step, which is the whole point.

Three rules that fall out:

1. **Never key a counter on `EvidenceFamily`.** The lineage closure is emergent — a later
   artifact citing an old one retroactively enlarges that old artifact's family, so any
   bucket or threshold built on it moves under its own feet mid-experiment (D14).
2. **Every versioned key stamps its version on every row it writes** (`MEM-023`), and a
   read under a different version is refused rather than blended.
3. **The routing key never touches correctness.** It is the `spend` domain's key and the
   domain axis enforces it structurally (§4.2).

## 9.2 The canonical mint pipeline

Mint-time checks are currently specified across §4.3, §4.5, §4.11b, §4.11c, and §4.13. This
is their canonical order. It is ordered by **cost ascending and blast radius descending** —
cheap structural refusals first, so nothing expensive runs for a candidate that a token scan
would have rejected.

```
  candidate (from any capture point)
   │
   ├─ 0  REDACT                          always, before anything is persisted (D6)
   │
   ├─ 1  SOURCE ADMISSION        §4.3    self-report? unapproved repo text?
   │                                     attributed? contested where required?
   │        └─ waived for hypotheses (§4.5): a hypothesis claims nothing
   │
   ├─ 2  FORM GATES              §4.11b  Q1 volatile · Q3 unrenderable · Q5 stale
   │                                     ── pure functions, no I/O ──
   │        └─ NEVER waived, including for hypotheses
   │
   ├─ 3  TOMBSTONE CHECK         §4.13   has this normalised identity been retired
   │                                     or invalidated before?
   │        └─ invalidated-with-counterexample ⇒ REFUSE
   │
   ├─ 4  DEDUPE                  §4.3    normalised identity, bounded scan
   │        ├─ exact match, same content ─► RECONFIRM, stop
   │        └─ exact match, changed content ─► invalidate prior,
   │                                           mint successor,
   │                                           RECORD derived_from  ◂ §4.13
   │
   ├─ 5  REMAINING FORM GATES    §4.11b  Q2 vacuous predicate · Q6 self-derived ·
   │                                     Q7 near-duplicate
   │                                     ── these need a query or a sample ──
   │
   ├─ 6  COLLISION CHECK         §4.11c  one indexed lookup on the collision key
   │        └─ real collision ─► mint anyway, FILE A CONTRADICTION
   │                             (a collision is not a refusal: one of them is
   │                              wrong and refusing the new one assumes it is)
   │
   ├─ 7  DOMAIN ASSIGNMENT       §4.2    Q4: correctness with no oracle ⇒ demote
   │                                     to navigation rather than refuse
   │
   ├─ 8  MINT @ candidate        §4.3    stamp level, polarity, domain, keys
   │
   └─ 9  EVIDENCE + PROOF        §4.3    independence-checked (D2), then
                                         candidate ─► validated if it clears

  every refusal at any step writes a row with its gate and reason (invariant 64)
```

**Operational layer on the same pipeline** (§4.21), because a mint pipeline that hangs or
half-writes is worse than one that refuses:

| Aspect | Rule |
| --- | --- |
| Total bound | 5 s per candidate. On expiry: refuse with `mint-timeout` — the evidence stays in L0 and is re-mintable |
| Atomic group | steps 8 and 9 are **one transaction**: mint + evidence + supporting episode + `derived_from`. A partial artifact has unknown provenance, which the Known/UnknownReason rule forbids representing as absence |
| Retry | the whole pipeline is retryable because step 8 is idempotency-keyed (A.14). Three attempts, then record and continue |
| Cardinality | 50 mints and 20 hypotheses per episode. On breach: refuse with `episode-mint-cap` and **record the count**, so a capped run is distinguishable from a quiet one |
| Isolation | per candidate. One malformed candidate never aborts the batch |
| Fails loud | a bounded scan exceeding its bound (step 4), and an idempotency-key collision carrying different content |

Steps 3 and 6 now have real tables behind them — tombstones (A.13) and contradictions
(A.12) — which they did not when this pipeline was first written.

Two orderings that matter and are easy to get backwards:

- **Tombstone before dedupe.** A retired identity must be caught before the dedupe path
  reconfirms it back into life.
- **Collision after dedupe.** A collision between two artifacts that are actually the same
  fact is a dedupe failure, not a disagreement (§4.11c), and dedupe must have had its chance
  first.

## 9.3 The canonical read pipeline, with its guards

Every box carries its bound and its failure edge. The right-hand column is what the run gets
when that box fails — and it is never "the run stops."

```
  FORECAST TIME ─────────────────────────────────────────  bound ──── on failure ─────
   RunPreWorkGate                                           30 s      partial + FellBack
    ├ discover: exact identity · structured fields ·
    │           atom name · atom docs · MODEL (shadowed)    10 s/gate abstain → determ.
    ├ eligibility, fixed order, per candidate:              1 s/cand  reject w/ reason
    │   project ▸ toolchain ▸ dependency ▸ applicability
    │   ▸ invalidated-evidence ▸ assurance ▸ AUTHORITY ◂ D1
    ├ log EVERY candidate, eligible or not                  —         must not fail loud
    └ zero eligible ⇒ fallback row, FellBack = true                   normal outcome
                            │
                            ▼  durable; survives the forecast→run gap
  RUN TIME ──────────────────────────────────────────────────────────────────────────
   unified preflight (§4.4 lanes merged, one budget)
    ├ read the durable eligible set
    ├ RE-VALIDATE deletion + maturity        ◂ D8 / §4.12   —         drop w/ reason
    │   (curation races this gap; over-dropping is the safe error)
    ├ collision check across the presented set  ◂ §4.11c    28 pairs  skip check, proceed
    │   └ real collision ⇒ file contradiction (A.12), rank by precedence
    ├ rank T1–T5, then diversity cap            ◂ §4.19     —         id order fallback
    ├ render, PER ITEM, isolated                ◂ §4.20     250 ms/it drop that item only
    └ WRITE THE EXPOSURE ROW                    ◂ §4.21     —         over-record is safe
         │                                        (before the model call, never after)
         ▼
   loop.Run(RepositoryContext)
                            │
  PER ATTEMPT ─────────────────────────────────────────────────────────────────────────
   a named gate fails
    ├ descent trigger: gate-failure · agent-request · staleness      typed reason code
    ├ skip-descent check (drill-through history for gate × family)   abstain ⇒ don't spend
    ├ TraversalBudget.spend(one artifact, one level)        2 s/op   typed stop
    │   ├ granted ⇒ inject L(n−1), SAME rung, retry
    │   └ refused/exhausted ⇒ climb the rung, carry context up,
    │                          VOID the efficacy pair
    └ top rung AND floor ⇒ escalate to a person, descent path as the ledger
                            │
  COMPLETION ──────────────────────────────────────────────────────────────────────────
   influence report parsed ⇒ used | adapted | rejected + justification
    ├ consumed by ranking demotion            ◂ H12
    └ consistent rejection reason ⇒ contradiction (A.12)
```

**The degradation contract**, read bottom-up from the failure column: a completely
unreachable memory store produces a run identical to one from before any of this existed,
plus one recorded fallback. Nothing above that line can stop a run.

## 9.4 The lifecycle, as one state machine

```
                       ┌──────────────┐
      capture ────────►│  hypothesis  │  navigation · strength none · inert
                       └──────┬───────┘
                              │ promotion ladder §4.5
              ┌───────────────┼───────────────┬──────────────┐
              ▼               ▼               ▼              ▼
         ① mechanise    ② reproduce    ③ corroborate   ④ experiment
              │               │               │              │
              └───────┬───────┴───────┬───────┴──────────────┘
                      ▼               ▼                    ⑤ none worked
                ┌───────────┐   ┌──────────────┐                │
                │ candidate │   │ regression   │                ▼
                └─────┬─────┘   │ case → test  │            ┌────────┐
                      │         │ → RETIRE     │            │ expire │
     evidence + proof │         └──────────────┘            └───┬────┘
     (independent)    ▼                                         │
                ┌───────────┐   effectiveness    ┌────────────────────────┐
                │ validated │◄─────────────────► │ preferred-for-experiment│
                └─────┬─────┘   §4.13            └────────────────────────┘
                      │
        ┌─────────────┼──────────────┬─────────────────┐
        ▼             ▼              ▼                 ▼
   narrowing    re-derivation   correction        retirement
   (over-scope) (base moved)    (human)           (never earned a slot)
   §4.13        §4.13           §4.12             §4.11b
        │             │              │                 │
        └─────────────┴──────────────┘                 ▼
                      │                          ┌───────────┐
                      │ all reset to candidate   │ tombstone │
                      ▼                          └───────────┘
              ┌──────────────┐                         ▲
              │ quarantined  │─────────────────────────┘
              └──────┬───────┘   truth failure only
                     │           cascades §4.6
                     ▼
            invalidated / retired      CanReachAuthority() = false, forever
```

Two things this makes visible that prose did not:

- **Four different operations all reset to `candidate`** — narrowing, re-derivation,
  correction, and re-mint. Authority is never carried across a content change by any path.
- **Only quarantine cascades.** Retirement, expiry, and narrowing terminate locally
  (invariant 63).

## 9.5 Every hook, in one table

Ordered by when it fires in a run. "New" counts only genuinely new code; everything else
attaches to an existing call (Part VIII).

| # | Hook | Fires at | Reads | Writes | New? |
| --- | --- | --- | --- | --- | --- |
| H1 | Discovery + model channel | `RunPreWorkGate` | registry, artifacts | candidate rows | channel only |
| H2 | Eligibility incl. authority gate | `EvaluateEligibility` | candidate + maturity | decision rows | one gate |
| H3 | Consumption re-validation | preflight :302 | deletion + maturity | drop reasons | one predicate |
| H4 | Unified pre-work assembly | :301/:302/:304 | all three lanes | — | merge |
| H5 | Collision check on presented set | preflight | collision keys | contradictions | small |
| H6 | Rank + diversity cap | preflight | scorecard signals | stop reasons | yes |
| H7 | Render (`MEM-017`) | `contextItems()` | structured fields | context items | yes |
| H8 | Exposure vector | injection | — | exposure rows | table |
| H9 | Supporting-episode write | injection | — | lineage row | one call |
| H10 | Descent trigger + budget | `RefreshContext` :576 | gate failure | descent events | yes |
| H11 | Influence report parse | :1972 / :2026 | completion turn | influence rows | exists |
| H12 | **Influence consumption** | after :2026 | influence rows | demotions, contradictions | **read side only** |
| H13 | Regret aggregation | :1981 | `classifyReuseRegret` | counts | **read side only** |
| H14 | Capture: accepted facts | `review_mutations.go:237` | validation rows | artifacts | exists |
| H15 | Capture: negatives | same call | gate failures | artifacts | widen |
| H16 | Capture: hypotheses | same call | narrative, trace | artifacts | widen |
| H17 | Mint pipeline (§9.2) | inside capture | all of the above | artifacts + refusals | gates |
| H18 | Falsification watch | new validation result | claims | contradictions | yes |
| H19 | Staleness scan | revision/binding change | base hashes | quarantines | event-driven |
| H20 | Promotion ladder | scheduled off-path | hypotheses | promotions, expiries | yes |
| H21 | Retirement sweep | off-path | scorecard | retirements, tombstones | query |
| H22 | Curation surface | user action | — | corrections, deletions | RPCs + UI |

**H12 and H13 are the two highest-value-per-line items in the document.** Both are pure read
sides over data that is already being written and has never been read.

## 9.6 The failure overlay, in one view

The happy path is above. This is what each layer does when it breaks — the same picture,
read for its edges.

```
   LAYER              FAILS BY              RUN SEES                    LEDGER GETS
   ─────────────────  ────────────────────  ──────────────────────────  ─────────────────
   model gate         timeout / malformed   deterministic result        abstain + reason
   one item render    panic / bad content   the other seven items       item drop + reason
   ranking            error                 id-ordered set              fallback reason
   eligibility        error on a candidate  that candidate absent       rejection + reason
   collision check    error                 unchecked set, proceeds     check-skipped
   retrieval          timeout               partial set                 duration stop
   memory store       unreachable           NOTHING — plans from        fallback row
                                            scratch, as before memory
   ─────────────────────────────────────────────────────────────────────────────────────
   mint pipeline      timeout               nothing minted; L0 intact   mint-timeout
   cascade            partial               ✗ FAILS LOUD                error, no partial
   citation check     any citation bad      projection refused whole    refusal + reason
   migration          any error             rolled back                 error
   bounded scan       exceeds bound         ✗ FAILS LOUD                ErrScopeTooLarge
```

The line divides them: **above it, degradation; below it, refusal.** Above the line a
partial answer is still useful and the run continues. Below it a partial result is a *wrong
belief* — a half-cascade leaves authority-bearing descendants of a failed claim standing, a
truncated scan mints a duplicate — so those stop rather than continue.

## 9.7 What this reconciliation changed

- `DescentBudget` is `TraversalBudget` everywhere; the old name survives only as a note.
- Hypotheses waive the **source** gate, never the **form** gates — §4.5 said "no admission
  argument" and §4.11b said the gates are universal.
- Tombstone check is ordered **before** dedupe, which neither section stated.
- Collision at mint **does not refuse** — refusing the newcomer assumes the incumbent is
  right, and the whole point of a collision is that nobody knows yet.
- Q4 is a demotion, not a refusal, and now sits at step 7 with domain assignment rather than
  in the middle of the form gates.

Added by the collision, lifecycle, and operational passes:

- **Contradictions and tombstones became tables** (A.12, A.13). Mint steps 3 and 6 referred
  to records that did not exist when the pipeline was first written.
- **Every read-path box carries a bound and a failure edge** (§9.3). The pipeline previously
  showed only what happens when everything works.
- **The exposure write moved before the model call**, which is a correctness change, not a
  reordering: writing after under-records exposure and silently inflates measured
  effectiveness.
- **Six hooks were missing** — collision-at-mint, tombstones, cascade, narrowing, deadlock
  escalation, and guard enforcement — because each was specified in a section written after
  §9.5's table.
- **The degradation/refusal line is now explicit** (§9.6). Every failure is on one side of it
  and the side is chosen by whether a partial result is a missing belief or a wrong one.

# Part X — Cross-cutting designs and deliberate exclusions

Five designs and two exclusions. These were the four unresolved items and one risk the gap search surfaced; each is now
specified. The two exclusions are recorded so nobody "fixes" them later.

## X.1 Cold start — the project's own maturity

**Resolved.** Every history-derived term is **absent, not zero**, until its sample threshold
is met — the Known/UnknownReason pattern applied to statistics. A rate of 0/0 read as 0 %
would push entry depth toward the compressed end on exactly the projects that have learned
nothing, which is backwards.

But the deeper answer is that **cold start is the current system**, and it falls out of the
design rather than needing special-casing:

| Reader | Day-one behaviour | Why it needs no special case |
| --- | --- | --- |
| Entry depth | `top_level` for a family **is 1**, so `entry_level = 1` | L2+ is lazily materialised; nothing above L1 exists yet |
| Skip-descent | never skip | absent history must not authorise not-spending |
| Ranking T4 | uninformative; order falls to T1/T3 | discovery channel and assurance still discriminate |
| Tombstones | empty, check passes | correct — nothing has been tried |
| Routing priors | absent, so no seeding | `MEM-024` seeds *from* a prior; no prior, no seed |

A new project therefore runs deterministic extraction into L1 facts and reads them back
through the existing gate. That is exactly today's system, which is the right floor to
degrade to.

### The project maturity ladder

Give the *project* the treatment the design gives an artifact: named states, mechanical
thresholds, and no capability before its evidence exists.

```
  COLD    0 accepted episodes … first facts
          deterministic capture · L1 only · no projections · no priors
          no model gates — nothing to compare a shadow against
                 │  ≥ 20 accepted episodes AND ≥ 1 recall
                 ▼
  WARM    projections materialise on read pressure · drill-through
          accumulates · model gates enter shadow · tombstones begin
                 │  ≥ 100 accepted episodes AND a routing key with ≥ 30 runs
                 ▼
  HOT     routing priors seed rungs · advisory tier admissible via send-back
          · efficacy intervals narrow enough to act on
```

The thresholds are versioned settings. The point is not the numbers — it is that
**capability is gated on the project's own evidence**, so a two-day-old project cannot seed
a rung from three runs and nobody has to remember not to let it.

## X.2 Backfill — and the authority question inside it

**Resolved.** The column defaults:

| Column | Backfill |
| --- | --- |
| `level` | `1` — every existing artifact came from deterministic extraction over evidence |
| `polarity` | by kind: `positive` for repository-fact / reviewed-command / file-to-test-mapping / execution-recipe; `constraint` for repository-convention / accepted-regression-case; `descriptive` for executable-atom-reference / observation-hypothesis |
| `admissibility_domain` | `correctness` for the six correctness kinds; `navigation` for observation-hypothesis |
| `collision_key` | computed in a one-time pass over content, never defaulted |

The polarity mapping is a judgement per kind, reviewed once before it is written, because it
is unfixable in bulk afterwards without a second content pass.

### The harder question the migration hides

Existing `validated` artifacts were validated by the auto-promotion path §1.5.1 calls
decorative: a synthetic validation, runtime-only evidence, no independence check, no quality
gates. **Do they keep their authority?**

Three options, and the middle one is wrong in an instructive way:

- *Grandfather silently* — the new gates then measure a population that never passed them,
  and every efficacy number blends two incomparable cohorts.
- *Demote everything to `candidate`* — principled, and it would destroy the only memory the
  system has while `LAD-002` is still open. Correctness theatre at the cost of the thing
  being fixed.
- **Grandfather and stamp.** Add `admitted_under TEXT NOT NULL` with values `pre-gates` and
  `gated`. Existing rows keep their maturity and carry `pre-gates`.

The stamp earns its column three ways: efficacy analysis groups on it, so the two cohorts
never blend; the falsification watch (§4.11 oracle ③) clears `pre-gates` rows out naturally
as evidence contradicts them, with no purge; and ranking can tie-break against them once
there is enough gated material to prefer. **A cohort you can name is a cohort you can retire
gradually.**

## X.3 Branch semantics — extract at acceptance, scope until merge

**Resolved.** `RevisionBinding` names commits and has no branch concept, so a fact extracted
on a feature branch is bound to a commit that may never reach the default branch.

The rule:

> **Extraction happens at acceptance. Retrieval scope is the ancestry of the binding commit.**

Acceptance is the human decision and the right capture trigger; merge may never happen. But
until the binding commit is an ancestor of the default branch, the fact describes a world
only that branch is in.

Implemented without a git call on the retrieval path:

| Field | Set at | Meaning |
| --- | --- | --- |
| `binding_revision` | extraction | the commit, as today |
| `binding_scope` | extraction | `branch` or `default` — was the commit on the default branch when extracted? |
| `binding_branch` | extraction | the branch name, when scope is `branch` |

Retrieval adds one predicate: `binding_scope = 'default' OR binding_branch = <this run's
branch>`. An indexed string comparison, not an ancestry walk.

**Promotion on merge** widens scope, using the same event-driven pattern as the staleness
scan (§4.13): when a branch merges, flip its facts to `default`. One update, triggered by
something that already happens.

Three consequences worth stating:

- **An abandoned branch's facts never widen.** They stay branch-scoped, nothing retrieves
  them, and the retirement sweep collects them as never-used. No special case.
- **A rebased or squashed branch orphans its facts.** The binding commit no longer exists in
  any history, the staleness check sees the base move, and the fact quarantines. Correct —
  the work was rewritten.
- **Base-hash staleness does not fire on an abandoned branch**, because the commit still
  exists. That is exactly why the retirement sweep, not staleness, is the collector.

## X.4 The memory budget — one number, and a shed order

**Resolved.** `MEM-011a` asks for extraction as a cost line, which was right when extraction
was three functions. With 28 hooks and seven model-gate insertion points, the question is
the subsystem's total.

**Memory is allocated a declared fraction of the run's own budget snapshot** — proposed 5 %
— and reports as one line with five components:

```
  memory                             4.1 % of run budget
    retrieval + eligibility          0.3 %   deterministic, always on
    rendering                        0.2 %   deterministic, always on
    descents                         1.4 %   demand-driven
    model gates                      1.9 %   speculative
    capture + mint                   0.3 %   at close, off the critical path
```

### The shed order

When memory spend crosses its fraction, degrade in a **fixed, stated order** — cheapest and
most valuable last:

```
  1  model gates        ─► shadow, then off      most expensive, least proven
  2  descents           ─► floor at entry level  demand-driven, so it self-limits
  3  projections        ─► serve L1 only         lazily built anyway
  4  rendering          ─► never shed            cheap, and L1 proved it load-bearing
  5  retrieval          ─► never shed            the whole point, and the cheapest thing here
```

Memory degrades toward its deterministic core rather than toward nothing, and the two layers
that survive are the two the DEVLOG gives direct evidence for: retrieval, and correct
labelling.

### Payback

The cost side is measurable immediately; the benefit side needs the clean-room cohort and is
therefore Phase 6. Stated as a target, not a claim: **memory pays back when the attempts it
saves cost more than the fraction it spends.** Until that comparison exists the cost line is
reported and the payback line reads *unmeasured* — never zero, never estimated.

## X.5 The curation trigger — contradictions are the queue

**Resolved.** The curation surface is a UI, and this subsystem's dominant failure mode is
components with no caller. A curation surface nobody opens is that failure one level up: the
code has a caller and the caller has no user.

It needs a trigger, and the design already produces the right one. **An open contradiction
is, by construction, a question the system cannot answer alone.** That is the definition of
work for a person.

| Surfaced | Where | When |
| --- | --- | --- |
| open contradictions | run completion output, cost summary | count > 0 |
| neg-neg deadlocks suspended this run | run completion output | any |
| memories awaiting first-use review | cost summary | count > 0 |

One rule decides whether this works: **never surface a zero.** A line that is usually empty
is a line nobody reads, and the moment it matters it gets skipped along with all the empty
ones. The count appears only when there is something to do, which makes its presence the
signal.

That turns the curation surface from a page into a workflow, and it costs one query against
`memory_contradictions` in a summary the user already reads.

## X.6 Cross-project memory — a deliberate exclusion

**Not a gap.** The project boundary is enforced by trigger, by predicate, by domain type, and
by `ErrCrossProjectMemoryAccess`, and this design adds a per-hop re-check on traversal.
Nothing crosses.

Recorded here because there is a real temptation to relax it: a fact like "PowerShell
`Get-Content` corrupts UTF-8 on this platform" is true in every Go repository on the machine,
and re-learning it per project looks wasteful. The exclusion stands anyway — a
toolchain-level fact that is actually universal belongs in a tool, a lint rule, or the
repository's own instructions, all of which are already available and none of which require
weakening the one boundary the whole authority model rests on.

If it is ever revisited, the only defensible shape is a separate, explicitly global store
with its own admission bar, never a relaxation of the existing predicate.

## X.7 Age-based decay — a deliberate exclusion

**Not a gap.** No memory loses confidence merely by getting old. Staleness is detected by
**base-hash movement** (§4.13), not by a clock, and the difference matters: a fact about a
file nobody has touched in two years is exactly as true as it was, while a fact about a file
changed yesterday is suspect regardless of when it was learned. Age is a bad proxy for the
thing that actually invalidates a memory, and the good proxy is already cheap.

# Appendix A — Schema deltas required

All on `STRICT` tables with existing `CHECK` constraints and project-boundary triggers;
each new table needs its own boundary trigger to match the pattern in
`migrations/000025_memory_artifact_schema.sql`.

### A.1 New columns — placed by grain (§4.14)

**On `memory_artifacts`** (identity grain — these are properties of the fact, and the
`derived_from` edge that defines `level` is artifact-grained):

| Column | Type | Notes |
| --- | --- | --- |
| `level` | `INTEGER NOT NULL` | `CHECK (level >= 1)`. L0 is evidence, not an artifact |
| `polarity` | `TEXT NOT NULL` | `CHECK (polarity IN ('positive','negative','constraint','descriptive'))`. `descriptive` is the honest value for kinds that assert no direction — `executable-atom-reference` (a pointer), `observation-hypothesis` (a claim nothing yet supports), `routing-evidence` (a cost observation). Forcing those into one of the other three would be the bare-empty-value failure the Known/UnknownReason pattern exists to prevent. **`accepted-regression-case` is `constraint`, not `negative`** — it asserts an input must produce an outcome. Marking it negative would trip the L2 ceiling on the artifact the whole §4.4 lifecycle exists to produce |
| `admissibility_domain` | `TEXT NOT NULL` | `CHECK (admissibility_domain IN ('correctness','spend','navigation'))`. §4.2, and the structural form of `MEM-030` |
| `collision_key` | `TEXT NOT NULL` | §4.11c's coarse subject projection — the grouping mint-time and co-retrieval collision detection look up |
| `collision_key_version` | `TEXT NOT NULL` | Versioned like every other projection (`MEM-023`); a read under a different version is refused, not blended |
| `admitted_under` | `TEXT NOT NULL` | `CHECK (admitted_under IN ('pre-gates','gated'))`. §X.2 — the cohort stamp that keeps two incomparable populations from blending in every efficacy number |
| `binding_scope` | `TEXT NOT NULL` | `CHECK (binding_scope IN ('branch','default'))`. §X.3 |
| `binding_branch` | `TEXT` | Null iff `binding_scope = 'default'`. §X.3 |

**Indexes:** `memory_artifacts(project_id, collision_key, collision_key_version)` — the
one-lookup requirement §4.11c's cost argument depends on — and
`memory_artifacts(project_id, binding_scope, binding_branch)` for §X.3's retrieval predicate.

**Backfill for every existing row is specified in §X.2** and is part of this migration, not
a follow-up: three of these columns are `NOT NULL`.

**On `memory_artifact_revisions`** (content grain — these describe *this wording*, and
re-derivation changes them without changing what the artifact is):

| Column | Type | Notes |
| --- | --- | --- |
| `derivation_rule_id` | `TEXT` | Null for L1 (deterministic extraction) |
| `derivation_rule_version` | `TEXT` | Null iff `derivation_rule_id` is null |
| `base_content_sha256` | `TEXT` | Null for L1; the §4.13 staleness scan reads this |
| `projection_version` | `TEXT NOT NULL` | Stamped per `MEM-023` |

`content_sha256` and `idempotency_key` already exist and are reused. Both `kind` columns
stay as they are; the existing `memory_artifact_revisions_kind_matches_artifact` trigger is
the pattern the new artifact-grained columns need no equivalent of, because they live in
one place only.

**New index:** `memory_artifacts(project_id, kind, level, admissibility_domain)` — the
composite the §4.19 retrieval filter reads. Every other direction the traversal needs is
already indexed (§4.14).

### A.2 New triggers

- `memory_artifact_level_monotone` — a `derived_from` edge insert must satisfy
  `child.level = max(parent.level) + 1`.
- `memory_artifact_level_uniform` — all parents of one child share a level.
- `memory_artifact_negative_level_ceiling` — `polarity = 'negative'` implies `level <= 2`.

### A.3 New table — per-injection exposure

The existing `episodes.advisory_exposure` column
(`migrations/000035_episode_lifecycle_wiring.sql`) is a single write-once boolean, enforced
by `episodes_advisory_exposure_write_once`, and cannot carry a vector. It stays, and the
exit checks that read it are unchanged. Add alongside:

```
memory_injection_exposure_events
  episode_id            TEXT NOT NULL
  attempt_number        INTEGER NOT NULL
  surface               TEXT NOT NULL
  artifact_revision_id  TEXT NOT NULL
  level                 INTEGER NOT NULL
  polarity              TEXT NOT NULL
  artifact_set_sha256   TEXT NOT NULL
  projection_version    TEXT NOT NULL
  recorded_at_unix_micros INTEGER NOT NULL
  UNIQUE(episode_id, attempt_number, surface, artifact_revision_id)
```

### A.4 New table — descent records

```
memory_descent_events
  episode_id            TEXT NOT NULL
  attempt_number        INTEGER NOT NULL
  gate_name             TEXT NOT NULL
  artifact_revision_id  TEXT NOT NULL
  from_level            INTEGER NOT NULL
  to_level              INTEGER NOT NULL
  reason_code           TEXT NOT NULL
  granted               INTEGER NOT NULL      -- 0/1
  stop_reason           TEXT                  -- null when granted
  cost_micros           INTEGER NOT NULL
  routing_key           TEXT NOT NULL
  projection_version    TEXT NOT NULL
  UNIQUE(episode_id, attempt_number, artifact_revision_id, from_level)
```

This table is the calibration data for entry depth **and** the drill-through metric. It is
the highest-value new table in the design and the only one Phase 3 strictly requires.

### A.5 New table — model gate verdicts

```
memory_model_gate_verdicts
  gate_name             TEXT NOT NULL
  direction             TEXT NOT NULL   -- subtractive|ordering|proposal
  mode                  TEXT NOT NULL   -- shadow|advisory|live
  model_id              TEXT NOT NULL
  model_version         TEXT NOT NULL
  prompt_template_version TEXT NOT NULL
  input_sha256          TEXT NOT NULL
  verdict_json          TEXT NOT NULL
  abstained             INTEGER NOT NULL
  abstain_reason        TEXT
  deterministic_result_sha256 TEXT        -- for shadow-mode comparison
  cost_micros           INTEGER NOT NULL
```

### A.6 New table — routing records (spend domain)

`PIPE-084` already specifies the columns; this names the table.

```
memory_routing_records
  routing_key           TEXT NOT NULL
  projection_version    TEXT NOT NULL      -- MEM-022; cross-version reads refused
  rung_predicted        TEXT NOT NULL
  rung_seeded           TEXT               -- null when not seeded
  rung_finishing        TEXT NOT NULL
  seeded_or_exploring   TEXT NOT NULL      -- MEM-028
  reached_by            TEXT NOT NULL      -- 'seeded' | 'climbed'  ◂ §4.18 loop break
  attempts              INTEGER NOT NULL
  accepted              INTEGER NOT NULL
  cost_micros           INTEGER NOT NULL
  task_id               TEXT NOT NULL
  UNIQUE(task_id, projection_version)
```

`reached_by` is the field that stops a seeded rung from counting as evidence for itself.

### A.7 New table — curation audit

Every mutation through the §4.12 surface, so a wrong curation is as traceable as a wrong
extraction.

```
memory_curation_events
  artifact_id           TEXT NOT NULL
  revision_id           TEXT
  operation             TEXT NOT NULL      -- correct|quarantine|retire|delete|propose
  approval_id           TEXT NOT NULL      -- the person; never a model
  reason_redacted       TEXT NOT NULL
  cascade_set_sha256    TEXT               -- delete only: what the preview showed
  idempotency_key       TEXT NOT NULL
  recorded_at_unix_micros INTEGER NOT NULL
  UNIQUE(artifact_id, idempotency_key)
```

### A.8 New table — statement citations (§4.14, §4.10 ②)

The written primitive. `memory_artifact_derived_from` is materialised from this in the same
transaction and is never hand-written for a projection.

```
memory_artifact_statement_citations
  revision_id           TEXT NOT NULL REFERENCES memory_artifact_revisions(id)
  statement_ordinal     INTEGER NOT NULL CHECK (statement_ordinal >= 0)
  cited_artifact_id     TEXT NOT NULL REFERENCES memory_artifacts(id)
  cited_revision_id     TEXT NOT NULL REFERENCES memory_artifact_revisions(id)
  cited_field_sha256    TEXT NOT NULL   -- what the checker compared and matched
  PRIMARY KEY (revision_id, statement_ordinal)
) STRICT, WITHOUT ROWID;

CREATE INDEX memory_artifact_statement_citations_by_cited
    ON memory_artifact_statement_citations(cited_artifact_id);
```

`cited_field_sha256` is what makes the citation check auditable after the fact: a reader can
tell whether the cited row's fields still hash to what the checker matched, without re-running
the checker. It is also the staleness signal for a single statement, which is finer than the
revision-level `base_content_sha256` and lets a projection be repaired statement-wise rather
than wholesale.

Needs a project-boundary trigger on `cited_artifact_id`, following `migrations/000027:230`.

### A.9 Migration — make traversal loggable

`memory_retrieval_queries.query_kind` is a closed three-value CHECK
(`migrations/000025:513`) and the table has no reason-code column, so no traversal can be
recorded against it today. Two options; the second is preferred.

**Option 1 — widen in place.** Rebuild `memory_retrieval_queries` (SQLite cannot alter a
CHECK) with `query_kind` extended by `'descend'`, `'ascend'`, `'lateral'`, `'cite'`, plus a
`reason_code TEXT NOT NULL` column. Cheap, but it conflates two different things in one
table: a *retrieval* answers "what is eligible", a *traversal* answers "show me the
neighbourhood of this node", and they have different keys, different budgets, and
different consumers.

**Option 2 — a separate table (preferred).** Leave `memory_retrieval_queries` untouched:

```
memory_traversal_events
  id                    TEXT PRIMARY KEY
  project_id            TEXT NOT NULL REFERENCES projects(id)
  task_id               TEXT REFERENCES tasks(id)
  episode_id            TEXT REFERENCES episodes(id)
  from_address          TEXT NOT NULL   -- the typed address, §4.15
  operation             TEXT NOT NULL
      CHECK (operation IN ('descend','ascend','lateral','cite'))
  include_influenced_by INTEGER NOT NULL CHECK (include_influenced_by IN (0,1))
  result_count          INTEGER NOT NULL CHECK (result_count >= 0)
  stop_reason           TEXT            -- null when the bound did not bind
  cost_micros           INTEGER NOT NULL
  requested_at_unix_micros INTEGER NOT NULL
) STRICT;
```

`memory_descent_events` (A.4) stays separate from this: it records a *budgeted descent
decision inside an attempt loop* — trigger, grant/refuse, gate, routing key — whereas this
records the traversal that a granted decision then performs. Merging them would make
"a descent was refused" and "a descent was performed" the same row shape, which is exactly
the distinction the drill-through metric depends on.

Needs a project-boundary trigger, following `migrations/000027:230`.

### A.10 Migration — the three new kinds (§4.5)

Adding `mechanical-rule`, `routing-evidence`, and `advisory-pattern` is the largest
mechanical change in this document, because `kind` is a closed `CHECK` in three places and
an exhaustive `switch` in two more. The blast radius, counted:

| Site | File | Change |
| --- | --- | --- |
| `memory_artifacts.kind` CHECK | `migrations/000025:20` | table rebuild — SQLite cannot alter a CHECK |
| `memory_artifact_revisions.kind` CHECK | `migrations/000025:48` | table rebuild |
| `memory_artifact_revisions_kind_matches_artifact` | `migrations/000025:99` | trigger recreated against the rebuilt tables |
| `MemoryArtifactKind.IsValid` | `memory.go:556` | three cases |
| `MemoryArtifactContent` union + `Validate` | `memory.go:891`, `:905` | three pointer fields, three switch arms, three constructors |
| `SummarizeMemoryArtifactContent` | `transport/memory_service.go:284` | three arms |
| `DescribeMemoryArtifactContent` | `transport/memory_service.go:319` | three arms |
| §4.20 renderer templates | new | three kinds × three polarities |

Two table rebuilds on `STRICT` tables that other tables reference by foreign key. This is
the one item in the plan that genuinely wants its own migration and its own test pass, and
it should not be bundled with anything else.

### A.11 New table — hypothesis promotion attempts (§4.5)

The ladder needs to record what was tried, or route ⑤ cannot tell "expired after four
honest attempts" from "nobody ever ran the ladder".

```
memory_hypothesis_promotion_attempts
  artifact_id           TEXT NOT NULL REFERENCES memory_artifacts(id)
  route                 TEXT NOT NULL
      CHECK (route IN ('mechanise','reproduce','corroborate','experiment'))
  attempted_at_unix_micros INTEGER NOT NULL
  outcome               TEXT NOT NULL
      CHECK (outcome IN ('promoted','refused','inconclusive','not-applicable'))
  reason_redacted       TEXT NOT NULL
  promoted_to_artifact_id TEXT REFERENCES memory_artifacts(id)
  exposure_count_at_attempt INTEGER NOT NULL
  idempotency_key       TEXT NOT NULL
  UNIQUE(artifact_id, idempotency_key)
) STRICT;
```

`exposure_count_at_attempt` is what makes expiry auditable: a hypothesis retired at N
exposures with four `not-applicable` rows is a different fact from one retired at N
exposures with no rows at all, and only the second is a bug in the ladder.

### A.12 New table — contradictions

Referenced 35 times across §4.11, §4.11b, §4.11c, and §4.13 and specified nowhere. A
contradiction is a first-class, *owned, resolvable* record, not a log line: things are
blocked on it (invariant: a memory with an open contradiction never auto-fails), so it needs
a state machine and a settling path.

```
memory_contradictions
  id                    TEXT PRIMARY KEY
  project_id            TEXT NOT NULL REFERENCES projects(id)
  kind                  TEXT NOT NULL
      CHECK (kind IN ('falsification','collision','rejection-pattern','staleness'))
  subject_artifact_id   TEXT NOT NULL REFERENCES memory_artifacts(id)
  counterpart_artifact_id TEXT REFERENCES memory_artifacts(id)  -- collisions only
  evidence_id           TEXT REFERENCES evidence(id)            -- falsifications only
  detail_redacted       TEXT NOT NULL
  opened_at_unix_micros INTEGER NOT NULL
  state                 TEXT NOT NULL
      CHECK (state IN ('open','resolved-quarantined','resolved-narrowed',
                       'resolved-not-a-defect','superseded'))
  resolved_by           TEXT     -- oracle id, or the approval id of a curator
  resolved_at_unix_micros INTEGER
  idempotency_key       TEXT NOT NULL
  UNIQUE(subject_artifact_id, idempotency_key)
) STRICT;
```

Four rules the states encode:

- `open` **blocks auto-retirement** of its subject (§4.11b). Auto-retiring a memory whose
  correctness is under question answers the question by deletion.
- `resolved-not-a-defect` is a real outcome, not an escape hatch — two positives whose
  predicates turned out not to overlap resolve here, and the row is the record that the
  pair was examined.
- `superseded` covers a contradiction whose subject was re-minted under a new identity
  before anyone settled it. Without this state those rows stay open forever and the
  open-count metric decays into noise.
- The same contradiction re-detected is idempotent. Collisions re-detect on **every**
  co-retrieval, so without the key one disagreement would file a row per run.

### A.13 New table — tombstones

§4.13's churn-loop fix depends entirely on these and Appendix A had no table for them.
Deliberately narrow: a tombstone must outlive the artifact it describes, so it stores the
minimum needed to answer "have we tried this before, and how did it go?"

```
memory_tombstones
  project_id            TEXT NOT NULL REFERENCES projects(id)
  normalised_identity   TEXT NOT NULL      -- the mint-time lookup key
  kind                  TEXT NOT NULL
  retired_artifact_id   TEXT NOT NULL      -- historical; the artifact may be gone
  reason                TEXT NOT NULL
      CHECK (reason IN ('never-used','never-eligible','never-presented',
                        'invalidated-with-counterexample','expired-hypothesis'))
  counterexample_evidence_id TEXT           -- set iff reason is the invalidated one
  exposures_at_retirement    INTEGER NOT NULL
  retired_at_unix_micros     INTEGER NOT NULL
  PRIMARY KEY (project_id, normalised_identity, retired_at_unix_micros)
) STRICT;
```

`reason` is the column the §4.13 mint-time table switches on, and
`invalidated-with-counterexample` is the one that refuses outright. Tombstones survive
compaction tier 2 — they are what stops a system from re-deciding what it already decided.

### A.14 Idempotency keys for the capture triggers (D10)

| Trigger | Key |
| --- | --- |
| Episode close, positive | `"extract:close:" + episodeID + ":" + kind + ":" + normalizedIdentitySHA` |
| Gate failure, negative | `"extract:gate:" + episodeID + ":" + attempt + ":" + gateName + ":" + failureSHA` |
| Projection materialisation | `"project:" + baseSetSHA + ":" + derivationRuleID + ":" + derivationRuleVersion` |

The projection key is what resolves the D9 materialisation race: two concurrent writers
derive the same key from the same base set and the `UNIQUE` constraint settles it.

---

# Appendix B — File map

### Read paths

| File | Role |
| --- | --- |
| `internal/retrieval/service.go` | `RunPreWorkGate`, discovery, `RecordInfluence` |
| `internal/retrieval/recall_budget.go` | The budget shape `TraversalBudget` copies |
| `internal/retrievalgate/eligibility.go` | Gate sequence — **D1 lands here** |
| `internal/retrievalgate/gates.go` | Individual gates — **D1 also here** |
| `internal/retrievalgate/reasons.go` | `DiscoveryChannel`, `RejectionReason` — model channel lands here |
| `internal/retrievalgate/provenance.go` | `RecordAgentInfluence`, the structural-refusal pattern to copy |
| `internal/storage/memory_retrieval_discovery.go` | Discovery queries — **D1 maturity predicate** |
| `internal/storage/episode_memory_influence_repository.go` | Carries the eligible set across the forecast→run gap |
| `internal/coordinator/eligible_memory_preflight.go` | Injection into the run, 8 items / 16 KB |
| `internal/coordinator/run_lessons.go:93` | `llmMemoryPolicies` — the surface table extends this |

### Write paths

| File | Role |
| --- | --- |
| `internal/coordinator/episode_lifecycle.go` | `ExtractDeterministicFactsAtEpisodeClose` — stale comment at :337 |
| `internal/coordinator/review_mutations.go:237` | The live caller |
| `internal/coordinator/memory_candidacy_funnel.go` | The funnel — `MEM-012a`, no caller |
| `internal/storage/memory_fact_extraction_repository.go` | Extraction, dedupe, auto-promotion — **D2 lands at :875** |
| `internal/storage/memory_artifact_repository.go` | Identity, revisions, cascade deletion |
| `internal/storage/memory_lineage_repository.go` | `derived_from` / `influenced_by` — no production writers |
| `internal/storage/memory_maturity_repository.go` | Governed transitions, counterexample binding |
| `internal/storage/memory_cascade_repository.go` | Transitive invalidation — reuse as-is |

### Governance and policy

| File | Role |
| --- | --- |
| `internal/domain/memory.go` | The whole authority model |
| `internal/domain/episode.go:171` | `EpisodeAdvisoryExposure` |
| `internal/planning/depth.go` | `BuildPlanningProfile` — entry depth reads from here |
| `internal/planning/promotion.go` | `trustedPromotionRules` — the versioned-rule pattern to copy |
| `internal/pipeline/stages.go:222` | `Flow` — the 41 stages |
| `internal/pipeline/escalation.go:32` | `ModelBearing`, the four send-back gates, the rung ladder |
| `internal/exitrun/evaluation.go:331` | The eight `MemoryCheckID` exit checks |
| `docs/plan.md` §31 | Authoritative policy |
| `TODOS.md` `MEM-*`, `M21-*`, `EXT-014` | Ticket ledger and the naming ruling |
