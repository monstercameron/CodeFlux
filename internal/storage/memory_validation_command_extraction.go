// Package storage: minting reusable commands from the validation ledger the
// pipeline actually writes.
//
// WHY THIS EXISTS, measured rather than argued. The memory subsystem's original
// command extractor reads `validation_run_intents` / `validation_run_results`
// and requires an `episode_fact_references` row of kind `validation-result` to
// tie them to an episode. Nothing in the running system writes any of those:
// `RecordEpisodeFactReference` has no production caller, and three consecutive
// live runs of rung 144 ended with all three tables at zero rows.
//
// What the coding pipeline DOES write is `plan_validation_operations` joined to
// `validations`, with `command_execution_id` pointing at the real
// `command_executions` row that carries the argv as executed. Two parallel
// ledgers, and memory was reading the one nobody fills.
//
// So this reads the written one. It is not a second source of truth: both
// ledgers describe the same event, and this one is the record that exists.
package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
)

// ExtractPassedValidationCommandsFromEpisode mints reviewed-command facts from
// the validation operations this episode's run actually performed.
//
// Only PASSED operations, and only ones that name a real command execution: a
// command that failed establishes nothing about how the repository builds, and
// an operation with no execution row has no argv to preserve. Both are skipped
// rather than guessed at.
//
// The argv is taken byte-for-byte from the execution record for the same reason
// the original extractor preserves it: the path scope ("./..." versus
// "./internal/foo/...") is carried in the arguments, and a summarised command
// is a different command.
func (repositories *Repositories) ExtractPassedValidationCommandsFromEpisode(
	ctx context.Context,
	episodeID domain.EpisodeID,
) ([]ExtractedMemoryFact, error) {
	if episodeID.IsZero() {
		return nil, errors.New("episode ID must not be empty")
	}
	episode, err := repositories.GetEpisode(ctx, episodeID)
	if err != nil {
		return nil, err
	}
	if episode.Status != domain.EpisodeStatusClosed {
		return nil, fmt.Errorf("%w: episode %s", ErrMemoryFactExtractionEpisodeNotClosed, episodeID)
	}
	// Scoped by TASK rather than run: an Episode carries no run identity, and
	// the operations of a task's other attempts are not a contamination problem
	// here -- the deterministic seed is the command's own fingerprint, so the
	// same command observed in two attempts reconfirms one fact rather than
	// minting two.
	if episode.EndingRevision == nil || strings.TrimSpace(*episode.EndingRevision) == "" {
		// Without the revision these commands passed against there is nothing to
		// bind the fact to, and an unbound reviewed command is one nothing can
		// ever check for staleness.
		return nil, nil
	}
	rows, err := repositories.database.sql.QueryContext(
		ctx,
		`SELECT execution.command_name, execution.arguments_redacted_json,
		        execution.working_directory_scope, operation.command_fingerprint
		 FROM plan_validation_operations AS operation
		 JOIN validations AS validation ON validation.id = operation.validation_id
		 JOIN command_executions AS execution ON execution.id = operation.command_execution_id
		 WHERE operation.task_id = ?
		   AND operation.validation_passed = 1
		   AND validation.state = 'passed'
		 ORDER BY operation.created_at_unix_micros`,
		episode.TaskID,
	)
	if err != nil {
		return nil, classify("list passed validation commands", err)
	}
	defer rows.Close()

	type observedCommand struct {
		argv        []string
		directory   string
		fingerprint string
	}
	var observed []observedCommand
	for rows.Next() {
		var name, argumentsJSON, directory, fingerprint string
		if err := rows.Scan(&name, &argumentsJSON, &directory, &fingerprint); err != nil {
			return nil, classify("scan passed validation command", err)
		}
		var arguments []string
		if err := json.Unmarshal([]byte(argumentsJSON), &arguments); err != nil {
			// An argv nobody can decode is not a command anybody can reuse.
			continue
		}
		observed = append(observed, observedCommand{
			argv:        append([]string{name}, arguments...),
			directory:   directory,
			fingerprint: fingerprint,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, classify("list passed validation commands", err)
	}

	extracted := make([]ExtractedMemoryFact, 0, len(observed))
	for _, command := range observed {
		purpose, ok := commandPurposeForArgv(command.argv)
		if !ok {
			continue
		}
		content, err := domain.NewReviewedCommandMemoryContent(domain.ReviewedCommandContent{
			Repository:       episode.RepositoryID,
			Purpose:          purpose,
			Argv:             command.argv,
			WorkingDirectory: workingDirectoryOrDot(command.directory),
			// The episode's ending revision is what these commands passed
			// against; it is the same binding the original extractor takes from
			// the validation intent's worktree revision.
			Binding: domain.RevisionBinding{
				Known: true, ExactRevision: *episode.EndingRevision,
			},
		})
		if err != nil {
			continue
		}
		// The fingerprint is the command's own identity in the pipeline ledger,
		// so a retried episode re-mints the same seed rather than a new fact.
		fact, err := repositories.UpsertExtractedMemoryFact(ctx, UpsertExtractedMemoryFact{
			ProjectID:         episode.ProjectID,
			Content:           content,
			DeterministicSeed: "passed-validation-command:" + command.fingerprint,
			SupportingEpisode: &episodeID,
		})
		if err != nil {
			return nil, err
		}
		extracted = append(extracted, ExtractedMemoryFact{Content: content, Upsert: fact})
	}
	return extracted, nil
}

// commandPurposeForArgv classifies an executed command.
//
// Deliberately narrow: build and test only, and only on an unambiguous leading
// subcommand. A command this cannot place is skipped, because a misfiled
// purpose is worse than an absent fact -- two commands sharing a purpose share
// one normalized identity slot, so a mislabelled one would invalidate the real
// command for that purpose (M21-048).
func commandPurposeForArgv(argv []string) (domain.CommandPurpose, bool) {
	if len(argv) < 2 {
		return "", false
	}
	switch strings.ToLower(strings.TrimSpace(argv[1])) {
	case "build":
		return domain.CommandPurposeBuild, true
	case "test":
		return domain.CommandPurposeTest, true
	case "vet", "lint":
		return domain.CommandPurposeLint, true
	case "generate":
		return domain.CommandPurposeGenerate, true
	default:
		return "", false
	}
}

func workingDirectoryOrDot(directory string) string {
	if trimmed := strings.TrimSpace(directory); trimmed != "" {
		return trimmed
	}
	return "."
}
