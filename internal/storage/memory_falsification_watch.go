// Package storage: the falsification watch (MEM-042).
//
// A run that executes a command and gets a result has produced evidence about
// any memory that makes a claim about that command. The evidence is already
// durable in validation_run_intents/validation_run_results, and nothing reads
// it back against memory. This file does, and files a contradiction when the
// two disagree.
//
// # What does NOT falsify a command memory
//
// The obvious implementation -- "a reviewed-command memory whose command just
// failed is contradicted" -- is wrong, and wrong in the direction that destroys
// the feature. `go test ./...` exiting non-zero means the TESTS failed. That is
// the normal, expected, overwhelmingly common outcome of a run in progress, and
// it says nothing whatsoever about whether `go test ./...` is the right command
// for this repository. A watch built that way would file a contradiction on
// almost every run, and the curation queue would be noise inside a day.
//
// A reviewed-command memory claims the command is the right one to invoke. It
// is falsified when the command CANNOT BE INVOKED -- not when the thing it
// invoked reported a problem.
//
// # The one predicate that is safe today
//
// The validation layer records an exit code and does not distinguish "the
// executable could not be found" from "the executable ran and returned
// non-zero". The only mechanically unambiguous signal available is the POSIX
// convention that 127 means command-not-found and 126 means found-but-not-
// executable. Both are the shell reporting on the invocation itself rather than
// the program reporting on the work.
//
// Everything else needs a signal validation does not yet record, and inventing
// one here would mean guessing. So this watch is deliberately narrow, and its
// narrowness is the reason it can be trusted: a contradiction it files is one a
// person should look at.
package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/validation"
)

// Exit codes that report on the INVOCATION rather than on the work.
const (
	exitCodeCommandNotFound    = 127
	exitCodeCommandNotRunnable = 126
)

// CommandInvocationFailed reports whether a result says the command itself
// could not be run.
//
// Exported so the reason this watch fires is inspectable rather than buried,
// and so a caller can see that a plain non-zero exit -- a failing test, a
// failing build -- is deliberately not included.
func CommandInvocationFailed(result validation.RunResult) bool {
	return result.ExitCode == exitCodeCommandNotFound ||
		result.ExitCode == exitCodeCommandNotRunnable
}

// FalsificationWatchOutcome reports what one pass over a validation result
// found.
type FalsificationWatchOutcome struct {
	// Examined is how many live reviewed-command memories made a claim about
	// the command this result ran. Reported even when nothing was contradicted,
	// because "checked and found nothing" and "nothing to check" are different
	// facts about a run.
	Examined int
	// ContradictionIDs names every contradiction filed or already open.
	ContradictionIDs []string
}

// WatchForFalsifiedCommandMemory matches one validation result against live
// reviewed-command memory for its repository and files a falsification
// contradiction for every memory the result refutes (MEM-042).
//
// It is a no-op unless CommandInvocationFailed -- see this file's doc comment
// for why a failing test is not a falsification.
//
// Idempotent: the same result re-examined files nothing new, because the
// contradiction key is derived from the evidence and the subject rather than
// from the moment of noticing.
func (repositories *Repositories) WatchForFalsifiedCommandMemory(
	ctx context.Context,
	projectID domain.ProjectID,
	repositoryID domain.RepositoryID,
	intent validation.RunIntent,
	result validation.RunResult,
	evidenceID domain.EvidenceID,
) (FalsificationWatchOutcome, error) {
	var outcome FalsificationWatchOutcome
	switch {
	case projectID.IsZero():
		return outcome, errors.New("project ID must not be empty")
	case repositoryID.IsZero():
		return outcome, errors.New("repository ID must not be empty")
	case evidenceID.IsZero():
		return outcome, errors.New("falsification evidence ID must not be empty")
	}
	if !CommandInvocationFailed(result) {
		return outcome, nil
	}
	argv, err := decodeCommandDefinitionArguments(intent.CommandDefinitionJSON)
	if err != nil || len(argv) == 0 {
		// A command nobody can decode makes no claim comparable to a memory's,
		// and guessing at it would be worse than not looking.
		return outcome, nil
	}

	revisions, err := repositories.ListMemoryArtifactRevisionsByRepositoryAndKind(
		ctx, projectID, repositoryID, domain.MemoryArtifactKindReviewedCommand)
	if err != nil {
		return outcome, err
	}
	for _, revision := range revisions {
		command := revision.Content.ReviewedCommand
		if command == nil || !slices.Equal(command.Argv, argv) {
			continue
		}
		if !revision.Maturity.IsAuthorityBearing() {
			// Already lost authority. Filing a question about a memory nothing
			// can act on adds a queue entry with no decision behind it.
			continue
		}
		outcome.Examined++

		key := "falsification:" + evidenceID.String()
		contradiction, err := repositories.OpenMemoryContradiction(ctx, OpenMemoryContradiction{
			ID:                falsificationContradictionID(revision.ArtifactID, evidenceID),
			ProjectID:         projectID,
			Kind:              ContradictionFalsification,
			SubjectArtifactID: revision.ArtifactID,
			EvidenceID:        &evidenceID,
			DetailRedacted: fmt.Sprintf(
				"the command this memory names could not be invoked (exit %d): %s",
				result.ExitCode, strings.Join(argv, " "),
			),
			IdempotencyKey: key,
		})
		if err != nil {
			return outcome, err
		}
		outcome.ContradictionIDs = append(outcome.ContradictionIDs, contradiction.ID)
	}
	return outcome, nil
}

// falsificationContradictionID derives the row identity from the subject and
// the evidence, so re-examining one result files nothing new.
//
// The ID and the idempotency key must agree about what makes this the same
// finding, or a retry inserts a second row that UNIQUE(subject, key) then
// refuses -- turning an idempotent no-op into an error.
func falsificationContradictionID(
	artifactID domain.MemoryArtifactID,
	evidenceID domain.EvidenceID,
) string {
	digest := sha256.Sum256([]byte(artifactID.String() + "|" + evidenceID.String()))
	return "falsification-" + hex.EncodeToString(digest[:16])
}
