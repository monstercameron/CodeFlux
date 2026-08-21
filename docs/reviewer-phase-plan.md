# Reviewer Phase Plan: Transactional Repair Epochs

Status: design proposal; not yet implemented.

This plan treats repair as a transactional compilation pipeline for
probabilistic patch proposals, not as another whole-artifact generation
attempt. Probabilistic agents propose findings, dependencies, and bounded
deltas. The deterministic host owns scope enforcement, state transitions,
validation, staging, and promotion.

## Target architecture

```text
                         PROMOTED FRONTIER F
                                  |
                                  v
                    +---------------------------+
                    | ADVERSARIAL REVIEW        |
                    | non-short-circuiting pass |
                    +-------------+-------------+
                                  |
                         normalized findings
                                  |
                                  v
                    +---------------------------+
                    | REPAIR PLANNER            |
                    | deterministic-first graph |
                    +-------------+-------------+
                                  |
                          patch groups/stages
                                  |
                    +-------------+-------------+
                    |             |             |
                    v             v             v
                 PATCH A       PATCH B       PATCH C
                  scoped        scoped        scoped
                    |             |             |
                    v             v             v
                validate      validate      validate
                    |             |             |
                    +-------------+-------------+
                                  |
                                  v
                         STAGED CANDIDATE S(n)
                                  |
                       full deterministic gate
                                  |
                                  v
                         ADVERSARIAL REVIEW
                           |             |
                          BAD          CLEAR
                           |             |
                       next epoch        v
                                  ATOMIC PROMOTION
                                          |
                                          v
                                    FRONTIER F+1
```

Patches are staged rather than exposed as frontier revisions. Promotion occurs
only after the integrated candidate clears deterministic and adversarial
barriers.

## Core durable model

Build the deterministic repair kernel before refining prompts. It has four
primary durable objects:

```text
Invariant
Finding
PatchProposal
RepairEpoch
```

Two smaller records describe staged state and its publication:

```text
StagedRevision
Promotion
```

The host owns every state transition:

```text
FRONTIER
   | review
   v
EPOCH_OPEN
   | normalize findings
   v
PATCHING
   | resolve all groups
   v
INTEGRATING
   | deterministic suite passes
   v
REVIEWING
   | findings                      | clear
   +----------------> PATCHING     +--------> PROMOTABLE
                                                | compare-and-swap
                                                v
                                             FRONTIER
```

An agent may propose a finding, patch, dependency, or explanation. It never
decides that applicability, validation, integration, or promotion succeeded.
The host determines:

```text
applicability
write set
test result
regression result
candidate hash
promotion
```

This makes orchestration testable and allows deterministic failures to stop
before another model invocation.

## Typed authority ledger

Repair prompting separates authority into:

```text
MUST   immutable requirements
GOOD   observed behavior that must be preserved
BAD    confirmed behavior that must change
PREF   non-binding architectural guidance
SHAPE  mechanically observed current program structure
```

Persist authority, not large narrative context:

```text
AuthorityItem {
    id
    kind                 MUST | GOOD | BAD | PREF
    source
    sourceRevision
    affectedSurfaces[]
    oracle?
    authorityHash
    status
}
```

`GOOD` records have lifecycle states so changed requirements do not turn the
ledger into an eternal, contradictory pile:

```text
PROVISIONAL
COMMITTED
SUPERSEDED
INVALID
```

`SHAPE` is generated from the active staged revision rather than persisted as
prose. It includes packages, files, exported APIs, changed symbols, relevant
dependency edges, and hashes.

Within one request context, immutable authority already seen by a model may be
referenced by ID and hash. Otherwise the host materializes only entries
relevant to the requested repair.

## Reviewer contract

Adversarial review is batched, structured, and non-short-circuiting. The
reviewer cannot prove that a pass is exhaustive, so `complete` is not a
correctness property. The enforceable instruction is:

> Continue across every review dimension after discovering blockers, and
> return every independently justified finding discovered during this pass.

The finding records are the review product:

```text
Finding {
    id
    authorityIDs[]
    affectedSurfaces[]
    violatedInvariant
    observed
    expected
    counterexample
    reproducer?
    regressionOracle
    dependencies[]
    confidence
}
```

The reviewer may add a short explanation, but must not substitute a long essay
for normalized findings. The expensive reviewer runs once at epoch start and
once after the integrated candidate, not after every patch.

On re-review, the adversary receives `MUST`, committed `GOOD`, the integrated
candidate, previously found `BAD` IDs, and relevant requirement provenance. It
independently evaluates the candidate state. It verifies old findings but does
not anchor the pass solely on whether named patches fixed named findings.

Closed finding IDs are immutable. A recurring defect gets a new identity and
links back to the original:

```text
id: BAD-44
recurrenceOf: BAD-17
```

This makes closed-finding recurrence measurable.

## Deterministic context slicing

Patch workers do not receive the whole repository or entire `GOOD` ledger. The
host derives context outward from the assigned `BAD` group:

```text
BAD finding
    |
directly affected symbols
    |
static dependency neighborhood
    |
relevant public APIs / state / schema
    |
overlapping MUST
    |
overlapping GOOD
    |
required tests
```

The resulting contract is:

```text
PatchContext {
    BAD[]
    MUSTRelevant[]
    GOODRelevant[]
    PREFRelevant[]
    codeSlices[]
    dependencyFacts[]
    allowedScope
    forbiddenScope
    baseHash
}
```

The prompt verification set and host verification set are intentionally
different. A worker sees only relevant `GOOD` entries; the host runs every
applicable `GOOD` oracle before promotion.

## Repair graph and scheduling

Findings become graph nodes. The host adds dependency edges for:

```text
explicit finding dependency
write/write overlap
write/read invalidation
shared API contract
shared persistent state or schema
shared invariant or oracle
semantic dependency established by static analysis
```

Dependencies have two strengths:

```text
HARD   deterministic evidence requires ordering or combination
SOFT   a model or heuristic indicates likely semantic coupling
```

Scheduling rules:

```text
hard edge       never parallelize
uncertain edge  preferably combine
no edge         parallelize within the concurrency budget
```

The scheduler minimizes critical-path latency, not merely maximizes worker
count. For dependencies `A -> B -> C`, `D`, `E -> F`, and `G`, it starts
`A`, `D`, `E`, and `G`; then releases `B` after `A` and `F` after `E`.

Concurrency is capped by provider limits, token budget, expected patch
complexity, and critical-path value.

## Hierarchical read and write sets

File-only scope is insufficient:

```text
SurfaceSet {
    files[]
    packages[]
    symbols[]
    APIs[]
    schemas[]
    stateKeys[]
    configKeys[]
    invariants[]
}
```

The planner proposes predicted sets. After generation, the host derives the
observed set from the patch using text, AST, schema, and configuration diffs.

```text
observedWrites subset-of predictedWrites
observedWrites subset-of allowedWrites
```

A claim such as "I only modified login" is never evidence. The derived diff is
the evidence.

## Patch proposal contract

Workers generate bounded deltas, not replacement phase artifacts:

```text
PatchProposal {
    baseHash
    findingIDs[]
    predictedReads[]
    predictedWrites[]
    patch
    testsAddedOrModified[]
    assumptions[]
}
```

The response does not restate requirements, rewrite inventories, or emit whole
files unless mechanically unavoidable. Explanation is normally limited to
roughly 100-300 tokens; the code delta is as large as correctness requires.

Each patch group also receives an escalation budget:

```text
PatchBudget {
    maxFiles
    maxPackages
    maxSymbols
    maxChangedLines
    allowPublicAPIChange
    allowSchemaChange
    allowDependencyChange
}
```

Budgets detect opportunistic refactors; they are not arbitrary correctness
limits. A worker that cannot repair within scope returns:

```text
PATCH_SCOPE_INSUFFICIENT
requiredScope: [...]
reason: ...
```

Only the host may explicitly widen scope.

## Validation pyramid

Every individual patch passes:

```text
Level 0  parse and apply patch
Level 1  scope and base-hash checks
Level 2  compile affected package
Level 3  focused tests
Level 4  directly affected GOOD oracles
```

After each parallel stage:

```text
Level 5  integration compile
Level 6  dependency-neighborhood regressions
```

At the epoch barrier:

```text
Level 7  complete deterministic suite
Level 8  entire applicable GOOD ledger
Level 9  adversarial review
```

This retains a full correctness barrier without multiplying full-repository
tests by every small repair.

## Content-addressed caching

Cache deterministic results by the candidate and dependency content hashes:

```text
compile(package hash)
test(test hash + dependency hash)
GOOD oracle(candidate dependency hash)
static analysis(symbol graph hash)
repository SHAPE(hash)
context slice(hash)
```

If a patch does not change an oracle's dependency closure, the previous result
is reusable. The full `GOOD` ledger remains logically checked without
re-executing unaffected checks. This depends on sound dependency tracking;
uncertain dependencies invalidate the cache conservatively.

## Staging and atomic promotion

Internal revision history remains durable:

```text
F37
 |
E18-S0
 | P1
E18-S1
 | P2
E18-S2
 | P3
E18-S3
 | clearance
F38
```

Every staged revision receives a content hash. Downstream program phases see
only promoted frontiers (`F37`, `F38`), never partial repair states.

Promotion is deliberately simple:

```text
promote(
    expectedFrontierHash,
    clearedCandidateHash,
    clearedReviewID
)
```

Preconditions:

```text
frontier == expectedFrontierHash
all patch groups resolved
no unresolved BAD
deterministic barrier valid for candidateHash
GOOD ledger valid for candidateHash
final review(candidateHash) == clear
```

The host then performs one compare-and-swap. No model participates in the
promotion path.

## Typed failure handling

Blind retry is replaced with explicit outcomes:

| Failure | Host response |
| --- | --- |
| `PATCH_INVALID` | Retry the same group cheaply. |
| `PATCH_SCOPE_VIOLATION` | Reject and sharpen the scope contract. |
| `PATCH_STALE` | Regenerate from the latest staged hash. |
| `PATCH_INCOMPLETE` | Retry with the failed oracle. |
| `PATCH_REGRESSION` | Retry with the exact failed `GOOD` evidence. |
| `PATCH_CONFLICT` | Merge groups or sequence them. |
| `CONTEXT_MISSING` | Widen the deterministic context slice. |
| `SCOPE_INSUFFICIENT` | Let the planner expand the budget explicitly. |
| `REQUIREMENT_CONFLICT` | Escalate to a stronger reasoning planner. |
| `REVIEW_GROUNDING_FAILURE` | Retry the reviewer, not the patcher. |

Retries preserve work and carry the original `BAD`, previous patch delta,
exact deterministic rejection, and unchanged context IDs/hashes. A stronger
model sees why the cheaper model failed instead of regenerating blindly.

Model routing follows failure complexity rather than raw attempt count:

```text
deterministic fixer
    | not applicable
cheap coding model
    | semantic failure
strong coding/reasoning model
    | genuine ambiguity or authority conflict
highest reasoning model
```

The optimization target is minimum expected cost to an accepted patch, not the
cheapest individual request.

## Predecessor and reconciliation context

Sequential workers receive host-generated predecessor facts:

```text
PredecessorPatch {
    id
    beforeHash
    afterHash
    findingsResolved[]
    symbolsChanged[]
    APIsChanged[]
    GOODAffected[]
}
```

The previous model does not summarize itself. Host summaries are smaller,
deterministic, and trustworthy.

Disjoint patches reconcile mechanically when observed writes do not overlap,
no read/write invalidation exists, and integration gates pass. An LLM
reconciler is an exception used only for a textual conflict, likely semantic
conflict, or invalidated assumption.

## Cost-aware scheduling

Patch groups may carry estimates:

```text
estimatedInputTokens
estimatedOutputTokens
estimatedModelCost
estimatedLatency
estimatedFailureRisk
criticalPathWeight
```

Scheduling minimizes:

```text
expected repair cost
  = generation cost
  + probability(retry) * retry cost
  + latency penalty
```

A cheap model that fails four times is not cheaper. Selection optimizes total
cost to an accepted, cleared patch.

## Removed from the successful hot path

| Expensive behavior | Replacement |
| --- | --- |
| Whole-artifact regeneration | Bounded delta |
| Full repository context per patch | Dependency-sliced context |
| Full `GOOD` ledger in prompts | Relevant `GOOD` subset |
| Full tests after every patch | Validation pyramid |
| Adversary after every patch | Adversary per epoch |
| Model-generated patch summaries | Host-generated summaries |
| LLM merge by default | Deterministic reconciliation first |
| Highest-tier model from attempt one | Failure-aware escalation |
| New frontier per repair | Internal staged hashes |
| Repeated static analysis | Content-hash cache |
| Re-running unaffected regressions | Dependency-aware cache |

## Ideal repair epoch

```text
one adversarial pass
        |
        +-- seven normalized findings
        |
        v
deterministic normalization and grouping
        |
        +-- Group A: F1,F2
        +-- Group B: F3
        +-- Group C: F4,F5
        +-- Group D: F6,F7
        |
        v
A + B + C + D generated concurrently
        |
        +-- A valid
        +-- B valid
        +-- C fails GOOD-19
        +-- D valid
                 |
                 v
       retry only C with exact regression
                 |
                 v
            C succeeds
                 |
                 v
      deterministic integration
                 |
                 v
         full epoch barrier
                 |
                 v
       one adversarial re-review
              |             |
            CLEAR        one new BAD
              |             |
              v             v
           promote       epoch 2
```

## Implementation order

The architecture should be introduced incrementally:

| Order | Capability | Purpose |
| ---: | --- | --- |
| 1 | Repair epoch and staged-revision state machine | Establish correctness boundary. |
| 2 | Typed `MUST/GOOD/BAD/PREF` authority | Remove prompt-authority ambiguity. |
| 3 | Structured findings | Enable deterministic downstream work. |
| 4 | Delta-only patch proposals | Remove the major clobber risk. |
| 5 | Mechanical scope/write-set enforcement | Make delta safety enforceable. |
| 6 | Focused `GOOD` selection and validation pyramid | Reduce latency and tokens. |
| 7 | Deterministic grouping/dependency graph | Enable safe concurrency. |
| 8 | Parallel patch scheduling | Shorten the critical path. |
| 9 | Hash/result caching | Reduce steady-state deterministic cost. |
| 10 | Failure taxonomy and adaptive escalation | Optimize model cost and retries. |
| 11 | Rich semantic read/write graph | Improve safe parallel utilization. |
| 12 | Cost-aware critical-path scheduling | Optimize the mature system. |

The first six deliver most of the correctness improvement. The first ten
deliver most of the economic improvement. The last two are optimizations, not
prerequisites.

## Release-blocking metrics

| Metric | Desired direction |
| --- | ---: |
| Closed-finding recurrence | toward `0%` |
| Undeclared-write acceptance | `0%` |
| Promotions with failed `GOOD` | `0` |
| Patches per adversarial review | up |
| Adversarial reviews per phase | down |
| Whole-artifact repair generations | `0` |
| Average patch prompt tokens | sharply down |
| Average repair output tokens | sharply down |
| Cached deterministic checks | up |
| Patch retry rate | down |
| Parallelizable groups run concurrently | up |
| Time to cleared epoch | down |
| Provider cost per accepted frontier | down |
| Frontier revisions per phase | down |
| Internal staged revisions | unrestricted |

The primary economic metric is:

```text
provider cost / accepted, adversarially-cleared frontier
```

It captures model price, retries, reviewer cost, prompt overhead, and success
rate in one number.

## Design invariant

CodeFlux repair should become:

> A content-addressed, invariant-preserving transactional repair engine in
> which probabilistic agents generate bounded candidate deltas while a
> deterministic host controls scope, dependencies, regression preservation,
> staging, validation, and atomic promotion.

The optimization hierarchy is:

```text
1. Never violate MUST.
2. Never silently regress GOOD.
3. Repair every known BAD.
4. Never expose partial repair state.
5. Avoid unnecessary model calls.
6. Avoid unnecessary model context.
7. Avoid unnecessary deterministic work.
8. Parallelize only when dependency-safe.
9. Use the model with the lowest expected total cost to success.
10. Promote exactly once.
```

Correctness derives from deterministic enforcement. Speed comes from batching,
caching, focused validation, and safe concurrency. Token and provider-cost
efficiency come from scoped context, delta outputs, selective invariants,
failure-aware retries, and model routing.
