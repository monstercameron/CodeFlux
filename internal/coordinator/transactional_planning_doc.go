// Package coordinator: THE CANONICAL PLANNER-ONLY PATH.
//
// This file is the modeled path for the adaptive planning flow — the map a
// change is designed against BEFORE editing (operator directive 2026-08-29:
// model the proper path first; no discontiguous point-fixes). When a change
// touches any stage below, identify every copy and consumer of the rule from
// the tables here, then land one coherent change updating all of them.
//
// # The phase cascade
//
// A planner-only run advances one frontier through the phases
// intent → interface → semantics → architecture → behavior → verification →
// execution. Each model-driven phase turn passes through, in order:
//
//  1. decode (strict schema, bounded shape);
//  2. host normalizers/canonicalizers — evidence binding
//     (normalizeSynthesizedInterfaceEvidence), the whole-stream stdin
//     grammar lattice (normalizeWholeStreamStdinGrammar), canonical
//     unresolved leaves (normalizeInterfaceUncertainty), requirement-fact
//     restoration; canonicalization is authoritative: a model tuple the
//     host re-derives must be declared in the review contract, never
//     re-litigated by the reviewer;
//  3. apply (applyXPhaseAnswer / applyXPhaseRepair) — deterministic host
//     compilation joins here (compileSemanticHostInvariants, degenerate
//     architecture, deriveBehaviorSpecification,
//     injectHostConformanceRequiredTests);
//  4. planning.ValidateTransition against the current frontier, then accept;
//  5. hostile review (planningReviewInstruction — shared by phase review and
//     the epoch L9); cleared advances the cascade, blocked opens repair.
//
// Mint discipline everywhere in 3: FRESH MEANS COLLISION-FREE
// (planningNodeIDsTaken / collisionFreeNodeID) — resumed history may already
// hold any "-rN" identity.
//
// # The canonical repair epoch
//
// blocked review → plan batch → dispatch groups → fold → gates → fresh L9 →
// promote (or re-batch). The load-bearing rules per stage:
//
//   - PLAN (ensureCanonicalEpoch / ensureCanonicalRepairPlan): the chain's
//     findings dedupe to each id's LATEST occurrence
//     (dedupePlanningChainFindings); an open epoch is reused only for the
//     committed frontier it was opened at — stale epochs are not current
//     (LoadCurrentCanonicalRepairEpochByGraph filters), and a batchless open
//     epoch replans rather than dying (resumeCanonicalPlanningRepair
//     fallthrough).
//   - DISPATCH (StagePatch → observePlanningRepairScope): the lease is the
//     write boundary. Creation authority for NEW relations is the union of:
//     subject original-id/surface scheduled; subject equal to a scheduled
//     relation's subject; any CITED source scheduled. Host-derived writes are
//     never charged to the model: host-recompiled wiring
//     (hostRecompiledSemanticWiringIDs), assert-relation-*,
//     boundary-semantic-*, evidence envelopes, removed/added child envelopes.
//   - FOLD (PrepareFinalCandidate): chain-tip shortcut for sequential
//     batches, document merge for parallel ones; then
//     compactPlanningEpochComposite — prune intra-epoch invalidated nodes no
//     obligation names, shell-strip every other invalidated non-interface
//     node (payloads live on in the staged-revision chain; interface nodes
//     keep payloads because evidence typing anchors on them); then
//     graph.Validate() gates the composite standalone (per-turn transition
//     legality was proven link-by-link at staging).
//   - REPLAY DOCTRINE (AppendOrLoadRepairBatch /
//     recordOrLoadCanonicalFindingsTx): a canonical record's IDENTITY —
//     evidence hashes, stable keys, review bindings, sealed report and
//     context text — is verified strictly forever. Everything DERIVED from
//     the live frontier — finding surface routing, group scheduling hashes,
//     group surface membership — is first-write-wins: the stored value is
//     what leases and attempts were issued against, and a replan against a
//     moved frontier legitimately re-derives differently.
//   - EPOCH STATES: open → patching → integrating → reviewing →
//     {patching, promotable}; promotable → {promoted, stale-frontier,
//     reviewing} — the demotion exists for a promotable epoch whose sealed
//     candidate was superseded by a re-fold. The legality table exists in
//     THREE layers (domain.ValidateRepairEpochTransition, the storage UPDATE
//     guard, migration 000110's SQL trigger); changing one means changing
//     all three.
//   - PROMOTE: the compacted candidate earns its own L9 (reviews key on the
//     candidate hash), then the frontier revision inserts under the 1MiB
//     snapshot/row bound.
//
// # Single authorities (change these, update every consumer listed)
//
//   - planning.ArchitectureQuotientEdges — quotient edges and same-class
//     cut legality. Consumers: deriveArchitectureSpecification, the
//     architecture validator, the behavior validator. KNOWN RESIDUAL
//     DUPLICATION: planning.compileUnitPorts MIRRORS the citation-dataflow
//     rule (state-flow citing a typed value owner, plus the owner's
//     output-binding) rather than sharing code; keep them in step or unify.
//   - planning.UnresolvedPolicyIdentity — the unresolved leaf's question
//     identity (field-scoped for "other"). Consumers: the typed validator
//     and the coordinator normalizer (delegating helper).
//   - stateFlowDirectSourcesSatisfied — the four-rung state-flow source
//     ladder (same-surface input anchor; inputless deferred; starved
//     cross-surface deferred; additional typed cross-surface value
//     citations).
//   - normalizeWholeStreamStdinGrammar — the stdin lattice theorem:
//     ungrounded tuples canonicalize to the variadic line stream; grounded
//     tuples keep shape but align the input's cardinality; groundedness is
//     void when the tuple cannot parse a multi-record acceptance stdin.
//   - The review contract (planningReviewInstruction) owns every
//     host-canonical encoding declaration: stderr prohibition boundary,
//     free-form stdin tuple, Go module scaffolding, and the
//     enumeration-as-choices routing for validation rejection classes.
//     KNOWN RESIDUAL DUPLICATION: interfaceSpecificationDefect's diagnostic
//     walk is a separate implementation from validInterfaceSpecification's
//     boolean walk and can disagree (the generic fallback fires when they
//     do); treat the boolean walk as the authority.
//
// # Size and history invariants
//
// The committed frontier and every staged composite must stay under the 1MiB
// snapshot bound and the MaxPhaseNodes*32 node ceiling. History policy: full
// payloads are durable ONLY in repair_planning_candidate_payloads and the
// staged-revision chain; the frontier carries accepted payloads, interface
// history payloads, and shells for everything else invalidated.
package coordinator
