// Package coordinator: minting reusable commands from the ones this run
// actually executed.
//
// WHY THIS EXISTS, and it is the end of a chain that took four live rung-144
// runs to walk. Memory's command extractors read `validation_run_intents` (no
// production writer) and `plan_validation_operations` (zero rows on the coding
// path). The `validations` table has 197 passed rows and carries no command at
// all, because the runner that writes it says so itself: "it never spawns a
// process", and it leaves `CommandExecutionID` empty rather than name a row it
// did not create.
//
// Meanwhile `assemble` really does run `go build ./...` in the worktree, and
// `revalidateAfterWrite` really does run `go test ./...`. Those are the only
// commands this pipeline genuinely executes, and nothing recorded them
// anywhere. So memory was not starved by a missing extractor; it was starved
// because the one real observation the run makes was thrown away.
//
// This records THAT observation and nothing more. It does not synthesise a
// command_executions row (that table's semantics are tied to tool authority and
// approvals, and inventing one would be manufacturing evidence for a mediated
// execution that never happened) and it does not claim a validation ran. It
// mints exactly what is true: this argv, in this repository, at this revision,
// exited zero.
package coordinator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/events"
	"codeflux.dev/codeflux/internal/storage"
)

// recordObservedCommand mints a reviewed-command memory fact for a command this
// run executed and observed succeed.
//
// Best-effort and silent on failure, like every other memory write on the run
// path: memory must never be the reason a task that would otherwise succeed
// does not. Called only from a success path -- a failing command establishes
// nothing about how the repository builds, and recording it would put a broken
// command into the one memory kind runs are meant to reuse.
func (execution *AgentExecution) recordObservedCommand(
	ctx context.Context,
	scope agentScope,
	episode storage.Episode,
	purpose domain.CommandPurpose,
	argv []string,
) {
	if execution == nil || execution.repositories == nil {
		return
	}
	if scope.projectID.IsZero() || scope.repositoryID.IsZero() || len(argv) == 0 {
		return
	}

	// MEM-012a: every candidate this function would mint is routed through
	// the §31 candidacy funnel (MEM-012/MEM-013/MEM-013a) before it becomes a
	// domain.MemoryArtifactContent -- this is the funnel's first production
	// caller. observedCommandCandidacyObservation is a named, independently
	// testable function precisely so a test can prove this exact
	// observation-construction discriminates admissible from inadmissible
	// runtime input, rather than trusting an inline literal that a later edit
	// could silently weaken.
	if _, err := DetermineMemoryCandidacyTier(MemoryCandidacyProposal{
		Observation:   observedCommandCandidacyObservation(scope),
		RequestedTier: MemoryCandidacyTierWorkspaceFact,
	}); err != nil {
		// Refused before anything is minted. An unbound revision is the only
		// refusal reachable from this call site today (ticket-checked at
		// MEM-012a: the other MEM-013 refusal reasons have no runtime path
		// through this function's construction above, since Source and the two
		// tri-state fields are invariants of this call site rather than
		// caller-supplied) -- silent, matching every other memory write on
		// this path: memory must never be the reason a task that would
		// otherwise succeed does not.
		return
	}

	content, err := domain.NewReviewedCommandMemoryContent(domain.ReviewedCommandContent{
		Repository:       scope.repositoryID,
		Purpose:          purpose,
		Argv:             argv,
		WorkingDirectory: ".",
		Binding: domain.RevisionBinding{
			Known: true, ExactRevision: scope.revision,
		},
	})
	if err != nil {
		return
	}
	upsert := storage.UpsertExtractedMemoryFact{
		ProjectID: scope.projectID,
		Content:   content,
		// Keyed by purpose and repository rather than by revision: this is the
		// command that builds THIS repository, and a per-revision seed would
		// mint a new artifact on every commit and never accumulate the
		// confirmations that make it authoritative.
		DeterministicSeed: "observed-command:" + scope.repositoryID.String() +
			":" + string(purpose),
	}
	if !episode.ID.IsZero() {
		upsert.SupportingEpisode = &episode.ID
	}
	// EVIDENCE IS WHAT PROMOTES IT, and without this the whole exercise stops
	// one step short. UpsertExtractedMemoryFact mints at `candidate` when no
	// evidence justifies more, and MEM-G12 filters `candidate` out of retrieval
	// at the source -- so the first version of this recorded both commands and
	// left them permanently undiscoverable. Measured: two reviewed-commands
	// minted, both at candidate, retrieval candidates still zero.
	//
	// The evidence is genuine rather than a formality: an automated validation
	// run is exactly what happened. The process ran in this worktree, at this
	// revision, and exited zero. The content hash is the revision it ran
	// against, which is what a later staleness check needs to know.
	upsert.Evidence = &storage.UpsertExtractedMemoryFactEvidence{
		Source: domain.EvidenceSourceKindAutomatedValidationRun,
		TaskID: scope.taskID,
		// A REAL SHA-256, not the revision. `evidence.content_hash` is
		// CHECK(length = 64), and a 40-character git revision fails it -- so the
		// first version of this recorded no evidence at all and both commands
		// stayed at `candidate`, which MEM-G12 filters out of retrieval. The
		// failure was silent because the upsert error was discarded.
		ContentHash:  observedCommandContentHash(argv, scope.revision),
		EvidenceType: "observed-command-execution",
		SummaryRedacted: "the command was executed in this run's worktree and " +
			"exited zero",
	}
	if _, err := execution.repositories.UpsertExtractedMemoryFact(ctx, upsert); err != nil {
		// Said out loud rather than swallowed. Still best-effort -- memory must
		// not fail a run -- but a silent discard here is exactly what hid the
		// content-hash defect above through two live runs.
		execution.say(ctx, scope, events.KindMessageFinal,
			"Memory could not record the observed "+string(purpose)+
				" command, so a later run will not inherit it: "+err.Error())
	}
}

// observedCommandCandidacyObservation builds the MEM-012a candidacy
// observation for one recordObservedCommand call, from what this call site
// actually knows rather than an asserted default:
//
//   - Source is always EvidenceSourceKindAutomatedValidationRun: every
//     caller of recordObservedCommand (agent_execution.go) reaches it only
//     after a real subprocess it ran exited zero, never from a model's own
//     narrative about what happened.
//   - ProducedWorkAttributed is NotApplicable: a build/test command is a
//     fact about how the repository is invoked, not a claim about produced
//     declarations.
//   - RepositoryTextApproval is NotSourced, for the same reason.
//   - WorkspaceFactExpressible is the one field genuine runtime data
//     decides: an unbound revision (scope.revision == "") is not a
//     deterministic, attributable observation -- nothing could ever check
//     it for staleness -- so it is not workspace-fact-expressible.
//
// Extracted to its own function, rather than inlined, so a test can call the
// exact construction production uses and assert on the resulting
// observation directly: that assertion fails the moment this function's
// WorkspaceFactExpressible line stops tracking scope.revision, which an
// end-to-end mint/no-mint assertion alone cannot discriminate (domain-level
// RevisionBinding validation independently refuses an empty ExactRevision
// downstream, so an end-to-end "was a row written" check alone would still
// pass even if this function's own logic silently regressed).
func observedCommandCandidacyObservation(scope agentScope) MemoryCandidacyObservation {
	return MemoryCandidacyObservation{
		Source:                   domain.EvidenceSourceKindAutomatedValidationRun,
		ProducedWorkAttributed:   MemoryCandidacyProducedWorkNotApplicable,
		RepositoryTextApproval:   MemoryCandidacyRepositoryTextNotSourced,
		Contested:                false,
		WorkspaceFactExpressible: scope.revision != "",
	}
}

// observedCommandContentHash identifies the exact command-at-revision the
// evidence attests to.
//
// Over the argv AND the revision: the same command at two revisions is two
// observations, and a hash that ignored the revision would let one run's
// evidence appear to attest to another's.
func observedCommandContentHash(argv []string, revision string) string {
	sum := sha256.Sum256([]byte(strings.Join(argv, " ") + "@" + revision))
	return hex.EncodeToString(sum[:])
}
