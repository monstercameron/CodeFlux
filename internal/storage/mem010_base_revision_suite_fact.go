// Package storage: MEM-010 -- the base-revision whole-suite result as a
// workspace fact.
//
// docs/plan.md §31's "Extraction Triggers and the Candidacy Funnel" names
// this fact explicitly as the one exception to "extraction runs at episode
// close and never during a run": the base revision's suite result and the
// toolchain in force are observed BEFORE the episode opens, so recording them
// at close is recording something that was already true, not minting a
// candidate from work still in progress.
//
// internal/pipeline.PreChangeSuiteResult{Revision, BuildFailed, Failing} is
// the seam a sibling ticket (PIPE-136) fills on the capture side: this file
// consumes exactly that shape and never builds a rival one, and it does not
// implement PIPE-136 -- there is still no production caller that HAS a
// PreChangeSuiteResult to hand this function, because nothing in this
// repository executes the base-revision suite and captures its outcome yet.
// This is the same "built and tested, not yet wired" position MEM-006 sat in
// from Milestone 21 until a caller existed: the extraction function is
// complete and heavily tested against a hand-built PreChangeSuiteResult, and
// the coordinator-level call site (recording it at episode close, the way
// ExtractDeterministicFactsAtEpisodeClose calls the other MEM-006/007/008
// extractors) is left for whichever ticket first has a real result to pass
// it.
package storage

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
)

// ExtractBaseRevisionSuiteResult is one MEM-010 extraction input: a real,
// already-observed base-revision suite result and the project/repository it
// belongs to.
type ExtractBaseRevisionSuiteResult struct {
	ProjectID  domain.ProjectID
	Repository domain.RepositoryID
	Result     pipeline.PreChangeSuiteResult
	// SupportingEpisode, when known, is the episode whose close is recording
	// this observation (§31: extracted at close, observed before the episode
	// opened). Optional, because PIPE-136 -- which produces the
	// PreChangeSuiteResult itself -- has no production caller yet; a future
	// caller with a real episode should supply it so
	// GetMemoryArtifactFactObservationSummary's producing-episode count stays
	// accurate, exactly like every other extractor in this package.
	SupportingEpisode *domain.EpisodeID
}

// ExtractBaseRevisionSuiteResultWorkspaceFact records result as a
// domain.MemoryArtifactKindRepositoryFact workspace fact under
// domain.RepositoryFactCategoryRegressionOracle, bound to result.Revision,
// through the same M21-046..049 reconciliation (UpsertExtractedMemoryFact)
// every other extractor in this package funnels through.
//
// domain.NormalizedMemoryFactIdentity keys a repository-fact by
// (repository, category) alone -- not by statement -- so there is exactly
// ONE regression-oracle identity slot per repository: the regression
// stage's oracle is established once per revision, and a later revision
// whose suite result differs invalidates the prior one and mints a fresh
// identity through the SAME mechanism TestChangedTestRunnerInvalidatesItsStoredCommand
// already proves for a changed test runner. This is MEM-011's revision
// trigger, already real for every extractor that reaches this function.
//
// Admitted at MaturityStateCandidate: a bare PreChangeSuiteResult carries no
// EvidenceSourceKind of its own (PIPE-136 has not yet defined what
// corroborates it -- a validation run, a durable pipeline stage record, or
// something else), so this mirrors ExtractRepositoryConventionsFromWorkspaceMap's
// config-scan half, which never attempts promotion to Validated for the same
// reason: mere observation, while deterministic and non-model, is not itself
// corroborated non-self-report evidence under any declared kind.
func (repositories *Repositories) ExtractBaseRevisionSuiteResultWorkspaceFact(
	ctx context.Context,
	input ExtractBaseRevisionSuiteResult,
) (ExtractedMemoryFact, error) {
	switch {
	case input.ProjectID.IsZero():
		return ExtractedMemoryFact{}, errors.New("project ID must not be empty")
	case input.Repository.IsZero():
		return ExtractedMemoryFact{}, errors.New("repository ID must not be empty")
	}
	if err := input.Result.Validate(); err != nil {
		return ExtractedMemoryFact{}, fmt.Errorf("base revision suite result: %w", err)
	}
	content, err := domain.NewRepositoryFactMemoryContent(domain.RepositoryFactContent{
		Repository: input.Repository,
		Category:   domain.RepositoryFactCategoryRegressionOracle,
		Statement:  regressionOracleStatement(input.Result),
		Binding:    domain.RevisionBinding{Known: true, ExactRevision: input.Result.Revision},
	})
	if err != nil {
		return ExtractedMemoryFact{}, err
	}
	outcome, err := repositories.UpsertExtractedMemoryFact(ctx, UpsertExtractedMemoryFact{
		ProjectID: input.ProjectID,
		Content:   content,
		DeterministicSeed: "base-revision-suite-result:" + input.Repository.String() +
			":" + input.Result.Revision,
		SupportingEpisode: input.SupportingEpisode,
	})
	if err != nil {
		return ExtractedMemoryFact{}, err
	}
	return ExtractedMemoryFact{Content: content, Upsert: outcome}, nil
}

// regressionOracleStatement renders result as the stable, human-readable
// Statement text domain.RepositoryFactContent.Validate requires non-empty.
// Failing is sorted and deduplicated before rendering, so a caller supplying
// the exact same observed set in a different order or with an accidental
// repeat produces byte-identical content -- and therefore a reconfirmation,
// not a spurious new fact -- exactly like pipeline.PreChangeSuiteResult's own
// unexported normalizedFailing() does for JudgePreChangeSuiteUnchanged's
// comparison, restated here because that method is unexported outside its
// package.
func regressionOracleStatement(result pipeline.PreChangeSuiteResult) string {
	if result.BuildFailed {
		return fmt.Sprintf("Base revision %s: the whole suite did not build.", result.Revision)
	}
	failing := slices.Clone(result.Failing)
	slices.Sort(failing)
	failing = slices.Compact(failing)
	if len(failing) == 0 {
		return fmt.Sprintf("Base revision %s: the whole suite built and passed with no failing tests.", result.Revision)
	}
	return fmt.Sprintf("Base revision %s: the whole suite built with %d failing test(s): %s.",
		result.Revision, len(failing), strings.Join(failing, ", "))
}
