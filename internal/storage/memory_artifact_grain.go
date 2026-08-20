// Package storage: the artifact-grained properties (MEM-044).
//
// level, polarity, and admissibility_domain describe the FACT rather than one
// wording of it, so they live on memory_artifacts. The closed value sets are
// enforced here rather than by a CHECK constraint, because adding a CHECK to
// memory_artifacts requires a table rebuild and that rebuild would have to drop
// and recreate ten triggers verbatim, seven of them project-boundary triggers.
// See migration 000060 for the full reasoning.
//
// That trade puts the burden here: these types are the only thing standing
// between a typo and a row the retrieval filter reads.
package storage

import (
	"context"
	"database/sql"
	"errors"

	"codeflux.dev/codeflux/internal/domain"
)

// MemoryPolarity is the direction a memory cuts.
type MemoryPolarity string

const (
	// MemoryPolarityPositive: prescriptive, "this works".
	MemoryPolarityPositive MemoryPolarity = "positive"
	// MemoryPolarityNegative: proscriptive, "this failed, here is the
	// counterexample". Capped at level 2 by trigger: a counterexample
	// compressed is a counterexample destroyed.
	MemoryPolarityNegative MemoryPolarity = "negative"
	// MemoryPolarityConstraint: an invariant that holds either way. Violating
	// one is a defect rather than a missed optimisation.
	MemoryPolarityConstraint MemoryPolarity = "constraint"
	// MemoryPolarityDescriptive: a pointer or an unproven claim, asserting no
	// direction at all. Forcing these into positive or negative would be the
	// bare-empty-value failure the Known/UnknownReason pattern exists to avoid.
	MemoryPolarityDescriptive MemoryPolarity = "descriptive"
)

// IsValid reports whether the polarity is declared.
func (value MemoryPolarity) IsValid() bool {
	switch value {
	case MemoryPolarityPositive, MemoryPolarityNegative,
		MemoryPolarityConstraint, MemoryPolarityDescriptive:
		return true
	default:
		return false
	}
}

// MaximumLevel is the highest level this polarity may reach.
//
// A negative stops at 2 and everything else may climb. The ceiling is also a
// trigger, so this is the readable half of a rule the database enforces rather
// than the only thing enforcing it.
func (value MemoryPolarity) MaximumLevel() int {
	if value == MemoryPolarityNegative {
		return 2
	}
	return maximumMemoryArtifactLevel
}

// maximumMemoryArtifactLevel bounds how far a projection chain may climb.
//
// Four, matching the design's ceiling. Bounded at all because each level is a
// lossy compression of the one below and an unbounded chain would let a claim
// drift arbitrarily far from the evidence it cites.
const maximumMemoryArtifactLevel = 4

// MemoryAdmissibilityDomain lives in internal/domain (memory.go) because
// internal/retrievalgate applies it as a gate and cannot import storage. The
// alias keeps every existing storage callsite reading naturally; there is one
// type, not two.
type MemoryAdmissibilityDomain = domain.MemoryAdmissibilityDomain

const (
	MemoryDomainCorrectness = domain.MemoryDomainCorrectness
	MemoryDomainSpend       = domain.MemoryDomainSpend
	MemoryDomainNavigation  = domain.MemoryDomainNavigation
)

// MemoryAdmissionCohort distinguishes artifacts admitted before the quality
// gates existed from those admitted through them (MEM-044, §X.2).
type MemoryAdmissionCohort string

const (
	// MemoryAdmittedPreGates: validated by the auto-promotion path that mints
	// its own synthetic validation, with no independence check and no quality
	// gates. Kept and named rather than purged, so efficacy analysis can group
	// on it and the two populations never blend.
	MemoryAdmittedPreGates MemoryAdmissionCohort = "pre-gates"
	// MemoryAdmittedGated: passed the real admission path.
	MemoryAdmittedGated MemoryAdmissionCohort = "gated"
)

// IsValid reports whether the cohort is declared.
func (value MemoryAdmissionCohort) IsValid() bool {
	return value == MemoryAdmittedPreGates || value == MemoryAdmittedGated
}

// MemoryArtifactGrain is the artifact-grained property set.
type MemoryArtifactGrain struct {
	Level         int
	Polarity      MemoryPolarity
	Domain        MemoryAdmissibilityDomain
	AdmittedUnder MemoryAdmissionCohort
}

// Validate checks the set is internally consistent.
//
// The polarity/level pair is checked together rather than field by field
// because the ceiling is a relationship between them, and a validator that
// checked each alone would accept a level-4 negative.
func (value MemoryArtifactGrain) Validate() error {
	switch {
	case !value.Polarity.IsValid():
		return errors.New("memory artifact polarity is not declared")
	case !value.Domain.IsValid():
		return errors.New("memory artifact admissibility domain is not declared")
	case !value.AdmittedUnder.IsValid():
		return errors.New("memory artifact admission cohort is not declared")
	case value.Level < 1:
		return errors.New("memory artifact level must be at least 1")
	case value.Level > value.Polarity.MaximumLevel():
		return errors.New("memory artifact level exceeds the ceiling for its polarity")
	default:
		return nil
	}
}

// MemoryGrainForKind is the derived grain for a freshly extracted fact.
//
// It is the same mapping migration 000060 backfills with and
// internal/transport/memory_rendering.go renders with, kept in one place so the
// schema, the renderer, and new writes cannot disagree.
func MemoryGrainForKind(kind domain.MemoryArtifactKind) MemoryArtifactGrain {
	grain := MemoryArtifactGrain{
		Level:         1,
		Polarity:      MemoryPolarityDescriptive,
		Domain:        MemoryDomainCorrectness,
		AdmittedUnder: MemoryAdmittedGated,
	}
	switch kind {
	case domain.MemoryArtifactKindRepositoryFact,
		domain.MemoryArtifactKindReviewedCommand,
		domain.MemoryArtifactKindFileToTestMapping,
		domain.MemoryArtifactKindExecutionRecipe:
		grain.Polarity = MemoryPolarityPositive
	case domain.MemoryArtifactKindRepositoryConvention,
		domain.MemoryArtifactKindAcceptedRegressionCase:
		grain.Polarity = MemoryPolarityConstraint
	case domain.MemoryArtifactKindObservationHypothesis:
		// A hypothesis claims nothing yet, so it may inform what to look at and
		// nothing else.
		grain.Domain = MemoryDomainNavigation
	case domain.MemoryArtifactKindMechanicalRule:
		// A checkable predicate that asserts something must hold, so a
		// constraint in the correctness domain -- the only new kind that may
		// ever climb to L4.
		grain.Polarity = MemoryPolarityConstraint
	case domain.MemoryArtifactKindRoutingEvidence:
		// A cost observation. Descriptive, and in the spend domain, which is
		// what structurally bars it from every correctness gate.
		grain.Domain = MemoryDomainSpend
	case domain.MemoryArtifactKindAdvisoryPattern:
		// Negative and navigation: it says what tends to go wrong, it reaches an
		// agent only through a send-back, and its negative polarity is what caps
		// it at L2 so it can never be compressed into an authority it has not
		// earned.
		grain.Polarity = MemoryPolarityNegative
		grain.Domain = MemoryDomainNavigation
	}
	return grain
}

// GetMemoryArtifactGrain reads one artifact's grain.
func (repositories *Repositories) GetMemoryArtifactGrain(
	ctx context.Context,
	artifactID domain.MemoryArtifactID,
) (MemoryArtifactGrain, bool, error) {
	if artifactID.IsZero() {
		return MemoryArtifactGrain{}, false, errors.New("memory artifact ID must not be empty")
	}
	var (
		grain                         MemoryArtifactGrain
		polarity, domainValue, cohort string
	)
	err := repositories.database.sql.QueryRowContext(
		ctx,
		`SELECT level, polarity, admissibility_domain, admitted_under
		 FROM memory_artifacts WHERE id = ?`,
		artifactID,
	).Scan(&grain.Level, &polarity, &domainValue, &cohort)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return MemoryArtifactGrain{}, false, nil
		}
		return MemoryArtifactGrain{}, false, classify("get memory artifact grain", err)
	}
	grain.Polarity = MemoryPolarity(polarity)
	grain.Domain = MemoryAdmissibilityDomain(domainValue)
	grain.AdmittedUnder = MemoryAdmissionCohort(cohort)
	return grain, true, nil
}

// SetMemoryArtifactGrain records the grain for one artifact.
//
// Validated before it is written, because the schema carries NOT NULL and the
// negative ceiling but not the closed value sets (see migration 000060), so an
// undeclared value would otherwise reach a row the retrieval filter reads.
func (repositories *Repositories) SetMemoryArtifactGrain(
	ctx context.Context,
	artifactID domain.MemoryArtifactID,
	grain MemoryArtifactGrain,
) error {
	if artifactID.IsZero() {
		return errors.New("memory artifact ID must not be empty")
	}
	if err := grain.Validate(); err != nil {
		return err
	}
	return repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		_, err := transaction.sql.ExecContext(
			ctx,
			`UPDATE memory_artifacts
			 SET level = ?, polarity = ?, admissibility_domain = ?, admitted_under = ?
			 WHERE id = ?`,
			grain.Level, string(grain.Polarity), string(grain.Domain),
			string(grain.AdmittedUnder), artifactID,
		)
		return repositoryWriteError("set memory artifact grain", err)
	})
}

// -----------------------------------------------------------------------
// Branch scope (MEM-050)
// -----------------------------------------------------------------------

// MemoryBranchScope says which runs may see an artifact.
//
// The rule is extract at acceptance, scope until merge. Acceptance is the human
// decision and the right capture trigger -- merge may never happen -- but until
// the binding commit reaches the default branch, the fact describes a world
// only that branch is in.
type MemoryBranchScope string

const (
	// MemoryScopeBranch: visible only to runs on the branch that produced it.
	MemoryScopeBranch MemoryBranchScope = "branch"
	// MemoryScopeDefault: the binding commit reached the default branch, so
	// the fact describes the world every run is in.
	MemoryScopeDefault MemoryBranchScope = "default"
)

// IsValid reports whether the scope is declared.
func (value MemoryBranchScope) IsValid() bool {
	return value == MemoryScopeBranch || value == MemoryScopeDefault
}

// SetMemoryArtifactBranchScope records which branch produced an artifact.
//
// WIDENING ONLY. Scope is set at creation (CreateMemoryArtifact.BindingBranch)
// and this call exists to widen a branch-scoped artifact to default once its
// branch merges. Narrowing is refused by trigger: nothing un-merges a commit,
// so no event would justify it, and it would hide a fact from runs that can
// legitimately use it.
//
// branch must be empty for default scope and non-empty for branch scope: a
// default-scoped row carrying a branch name is ambiguous about which of the two
// facts it asserts, and the schema refuses it either way.
func (repositories *Repositories) SetMemoryArtifactBranchScope(
	ctx context.Context,
	artifactID domain.MemoryArtifactID,
	scope MemoryBranchScope,
	branch string,
) error {
	switch {
	case artifactID.IsZero():
		return errors.New("memory artifact ID must not be empty")
	case !scope.IsValid():
		return errors.New("memory artifact branch scope is not declared")
	case scope == MemoryScopeBranch && branch == "":
		return errors.New("a branch-scoped memory artifact must name its branch")
	case scope == MemoryScopeDefault && branch != "":
		return errors.New("a default-scoped memory artifact must not name a branch")
	}
	if err := validateBounded("memory artifact binding branch", branch, 255); err != nil {
		return err
	}
	return repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		_, err := transaction.sql.ExecContext(
			ctx,
			`UPDATE memory_artifacts SET binding_scope = ?, binding_branch = ? WHERE id = ?`,
			string(scope), nullableBranch(branch), artifactID,
		)
		return repositoryWriteError("set memory artifact branch scope", err)
	})
}

// PromoteMemoryArtifactsOnMerge widens every artifact produced on branch to
// default scope (MEM-050).
//
// Merge is the event that changes the answer, and it is something the system
// already observes, which is what makes the recorded-scope design cheaper than
// an ancestry walk on the retrieval path.
//
// Returns how many artifacts widened, because "the merge promoted nothing" and
// "the merge was never observed" are different facts and a caller that cannot
// tell them apart will believe the wrong one.
func (repositories *Repositories) PromoteMemoryArtifactsOnMerge(
	ctx context.Context,
	projectID domain.ProjectID,
	branch string,
) (int, error) {
	switch {
	case projectID.IsZero():
		return 0, errors.New("project ID must not be empty")
	case branch == "":
		return 0, errors.New("branch must not be empty")
	}
	var widened int
	err := repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		result, err := transaction.sql.ExecContext(
			ctx,
			`UPDATE memory_artifacts
			 SET binding_scope = 'default', binding_branch = NULL
			 WHERE project_id = ? AND binding_scope = 'branch' AND binding_branch = ?`,
			projectID, branch,
		)
		if err != nil {
			return repositoryWriteError("promote memory artifacts on merge", err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return repositoryWriteError("promote memory artifacts on merge", err)
		}
		widened = int(affected)
		return nil
	})
	return widened, err
}

// GetMemoryArtifactBranchScope reads one artifact's scope.
func (repositories *Repositories) GetMemoryArtifactBranchScope(
	ctx context.Context,
	artifactID domain.MemoryArtifactID,
) (MemoryBranchScope, string, error) {
	if artifactID.IsZero() {
		return "", "", errors.New("memory artifact ID must not be empty")
	}
	var (
		scope  string
		branch *string
	)
	if err := repositories.database.sql.QueryRowContext(
		ctx,
		`SELECT binding_scope, binding_branch FROM memory_artifacts WHERE id = ?`,
		artifactID,
	).Scan(&scope, &branch); err != nil {
		return "", "", classify("get memory artifact branch scope", err)
	}
	if branch == nil {
		return MemoryBranchScope(scope), "", nil
	}
	return MemoryBranchScope(scope), *branch, nil
}

// MemoryArtifactVisibleOnBranch reports whether a run on branch may see this
// artifact.
//
// The predicate the retrieval path applies, expressed once so a callsite cannot
// compare against a literal and get it subtly wrong: default-scoped memory is
// visible everywhere, branch-scoped memory only to its own branch.
func MemoryArtifactVisibleOnBranch(scope MemoryBranchScope, artifactBranch, runBranch string) bool {
	if scope == MemoryScopeDefault {
		return true
	}
	return artifactBranch != "" && artifactBranch == runBranch
}

// MemoryArtifactSupersededOnBranch reports whether some branch-scoped artifact
// on runBranch was minted to replace artifactID (MEM-050).
//
// This exists because a branch observation is refused the power to invalidate a
// project-wide fact: the project-wide fact survives, and without this predicate
// the branch that disagrees with it would be shown BOTH -- the stale claim it
// just measured to be wrong, and its replacement. Hiding it on that branch
// alone leaves it standing everywhere else, which is the whole point of
// refusing the invalidation.
//
// The edge is derived_from, written by the supersession arm of
// UpsertExtractedMemoryFact. Reading it back here means a hand-recorded
// derived_from edge from a branch-scoped artifact also hides its ancestor on
// that branch, which is the same claim ("this replaces that") made by hand.
func (repositories *Repositories) MemoryArtifactSupersededOnBranch(
	ctx context.Context,
	artifactID domain.MemoryArtifactID,
	runBranch string,
) (bool, error) {
	if artifactID.IsZero() {
		return false, errors.New("memory artifact ID must not be empty")
	}
	if runBranch == "" {
		return false, nil
	}
	var superseded int
	err := repositories.database.sql.QueryRowContext(
		ctx,
		`SELECT EXISTS (
		     SELECT 1 FROM memory_artifact_derived_from AS edge
		     JOIN memory_artifacts AS successor ON successor.id = edge.artifact_id
		     WHERE edge.ancestor_artifact_id = ?
		       AND successor.binding_scope = 'branch'
		       AND successor.binding_branch = ?
		       AND successor.deleted_at_unix_micros IS NULL
		 )`,
		artifactID, runBranch,
	).Scan(&superseded)
	if err != nil {
		return false, classify("check memory artifact superseded on branch", err)
	}
	return superseded == 1, nil
}

func nullableBranch(branch string) any {
	if branch == "" {
		return nil
	}
	return branch
}
