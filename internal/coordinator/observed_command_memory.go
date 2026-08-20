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
	if scope.revision == "" {
		// An unbound reviewed command is one nothing can ever check for
		// staleness, so it is worse than no fact at all.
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
