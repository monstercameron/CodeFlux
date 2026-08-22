package coordinator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// PIPE-065 (cross-run half): PIPE-057 shares one parsed tree across the
// checks in a single examineStructure pass, and PIPE-065a/R39-CACHE-002
// share one immutable stage-evaluation store across attempts within one run
// (identity includes RunID by design -- R39-CACHE-001 rejected a weaker key
// as an aliasing risk). This file adds the piece PIPE-065a deliberately left
// out: reusing an immutable evaluation from a *different* run, for an atom
// recalled from memory. It composes with the existing store
// (storage.Repositories.GetPipelineStageEvaluation) rather than adding a
// second cache -- there is no new table and no new identity hash here, only
// a stricter read of the one that already exists.
//
// Cross-run reuse is a memory read, not a lookup: the caller supplies a
// specific evaluation ID it remembers producing a satisfied verdict, and
// this function decides whether that memory is still trustworthy. It is
// trustworthy only when the binding actually recorded on the evaluation --
// revision, toolchain, dependency versions, re-read from the authenticated
// stored manifest rather than trusted from the caller's memory of it --
// still agrees with the current run's binding. A caller cannot claim a
// binding was intact; it can only be checked.

// ErrStageEvaluationBindingStale reports that a recalled atom's remembered
// evaluation was produced under a revision, toolchain, or dependency-version
// binding that has since moved. A stale binding is refused outright: never
// silently recomputed (which would hide the staleness from the caller, who
// may have other decisions resting on "this atom is unchanged") and never
// silently served (which would carry forward a claim about a program nobody
// checked). The caller decides what happens next -- ordinarily, re-verify.
var ErrStageEvaluationBindingStale = errors.New("recalled stage evaluation binding is stale")

// ErrStageEvaluationNotReusable reports that the recalled evaluation exists,
// is correctly authenticated, and its binding is intact, but its verdict is
// not one PIPE-065 permits to carry across runs. A failed verdict exists to
// be corrected by a repair round in the run that produced it; carrying it
// forward as though it still describes the recalled atom's current state is
// exactly the "unquarantinable claim" the ticket warns against. Blocked and
// not-implemented verdicts are not, on their own terms, answers about the
// program at all.
var ErrStageEvaluationNotReusable = errors.New("recalled stage evaluation is not a reusable verdict")

// pipelineStageEvaluationGetter is the one read the cross-run recall path
// needs from storage. It is deliberately narrower than stageEvaluationStore
// (which is scoped to finding/recording within one run's own identity): a
// recalled atom's evaluation belongs to whatever run originally produced it,
// so the read here is always by immutable evaluation ID, never by the
// recalling run's own RunID.
type pipelineStageEvaluationGetter interface {
	GetPipelineStageEvaluation(ctx context.Context, id string) (storage.PipelineStageEvaluation, error)
}

// recalledStageEvaluation is what a memory-recall layer carries forward
// about a previously verified atom: which exact immutable evaluation
// verified it, and the stage/tree identity it was recorded against. It
// deliberately does not carry a remembered binding -- see reuseRecalledStageEvaluation.
type recalledStageEvaluation struct {
	EvaluationID       string
	Stage              pipeline.Number
	ProducedTreeSHA256 string
}

// reuseRecalledStageEvaluation is the cross-run half of PIPE-065: given an
// atom recalled from memory and the current run's binding, it returns the
// atom's previously computed stage verdict for reuse, or a typed error. It
// never falls back to silently recomputing (that decision belongs to the
// caller, which still has the verifier available) and never serves a
// verdict whose binding has moved or whose state is not a reusable answer.
func reuseRecalledStageEvaluation(
	ctx context.Context,
	store pipelineStageEvaluationGetter,
	recalled recalledStageEvaluation,
	current stageEvaluationBinding,
) (storage.PipelineStageEvaluation, error) {
	if store == nil {
		return storage.PipelineStageEvaluation{}, errors.New("recalled stage evaluation reuse requires a store")
	}
	if strings.TrimSpace(recalled.EvaluationID) == "" {
		return storage.PipelineStageEvaluation{}, errors.New("recalled stage evaluation requires an evaluation id")
	}
	if _, ok := pipeline.StageByNumber(recalled.Stage); !ok {
		return storage.PipelineStageEvaluation{}, errors.New("recalled stage evaluation requires a valid stage")
	}
	if len(recalled.ProducedTreeSHA256) != 64 {
		return storage.PipelineStageEvaluation{}, errors.New("recalled stage evaluation requires a produced tree digest")
	}
	if err := current.validate(); err != nil {
		return storage.PipelineStageEvaluation{}, fmt.Errorf("current stage evaluation binding: %w", err)
	}

	// GetPipelineStageEvaluation re-authenticates every stored field
	// (canonical body/hash agreement and the recomputed exact ID) before
	// returning it, so what follows reads a verified record, not a raw row.
	evaluation, err := store.GetPipelineStageEvaluation(ctx, recalled.EvaluationID)
	if err != nil {
		return storage.PipelineStageEvaluation{}, fmt.Errorf("load recalled stage evaluation: %w", err)
	}
	// A caller confusing one atom's remembered evaluation ID for another's
	// stage or tree is exactly the aliasing risk R39-CACHE-001 named; refuse
	// rather than answer for a different question than the one recalled.
	if evaluation.Stage != recalled.Stage || evaluation.ProducedTreeSHA256 != recalled.ProducedTreeSHA256 {
		return storage.PipelineStageEvaluation{}, fmt.Errorf(
			"recalled stage evaluation %s does not match the recalled atom's stage/tree identity", recalled.EvaluationID)
	}

	stored, bindingErr := stageEvaluationBindingOf(evaluation)
	if bindingErr != nil {
		// An evaluation recorded before PIPE-065's binding fields existed is
		// indistinguishable, on purpose, from one whose binding has moved:
		// both are refused rather than either recomputed or reused.
		return storage.PipelineStageEvaluation{}, fmt.Errorf(
			"%w: recalled stage evaluation carries no intact binding (%v)", ErrStageEvaluationBindingStale, bindingErr)
	}
	if !stored.equal(current) {
		return storage.PipelineStageEvaluation{}, fmt.Errorf(
			"%w: revision/toolchain/dependency versions moved since evaluation %s was recorded",
			ErrStageEvaluationBindingStale, evaluation.ID)
	}

	body, decodeErr := decodeStageEvaluation(evaluation)
	if decodeErr != nil {
		return storage.PipelineStageEvaluation{}, fmt.Errorf("decode recalled stage evaluation: %w", decodeErr)
	}
	switch body.State {
	case pipeline.StateSatisfied:
		if body.FailureClass != repairFailureNone {
			return storage.PipelineStageEvaluation{}, fmt.Errorf(
				"%w: satisfied evaluation carries failure class %q", ErrStageEvaluationNotReusable, body.FailureClass)
		}
	case pipeline.StateSkipped:
		if body.FailureClass != repairFailureNotApplicable {
			return storage.PipelineStageEvaluation{}, fmt.Errorf(
				"%w: skipped evaluation carries failure class %q", ErrStageEvaluationNotReusable, body.FailureClass)
		}
	default:
		// StateFailed, StateBlocked, StateNotImplemented, and anything else are
		// deliberately never reused across runs -- failed verdicts exist to be
		// corrected by a repair round, and blocked/not-implemented are not
		// answers about the program.
		return storage.PipelineStageEvaluation{}, fmt.Errorf(
			"%w: state %q", ErrStageEvaluationNotReusable, body.State)
	}

	return evaluation, nil
}

// stageEvaluationBindingOf extracts the binding an evaluation's own
// canonical input manifest was recorded with (the "revision_sha256",
// "toolchain_sha256", and "dependency_versions_sha256" keys correctionManifest
// writes). It is the only source of truth reuseRecalledStageEvaluation
// trusts for what an evaluation was actually bound to -- never a value
// supplied alongside the recall reference.
func stageEvaluationBindingOf(evaluation storage.PipelineStageEvaluation) (stageEvaluationBinding, error) {
	var manifest struct {
		RevisionSHA256           string `json:"revision_sha256"`
		ToolchainSHA256          string `json:"toolchain_sha256"`
		DependencyVersionsSHA256 string `json:"dependency_versions_sha256"`
	}
	if err := json.Unmarshal([]byte(evaluation.InputManifestJSON), &manifest); err != nil {
		return stageEvaluationBinding{}, fmt.Errorf("decode input manifest: %w", err)
	}
	binding := stageEvaluationBinding{
		RevisionSHA256:           manifest.RevisionSHA256,
		ToolchainSHA256:          manifest.ToolchainSHA256,
		DependencyVersionsSHA256: manifest.DependencyVersionsSHA256,
	}
	if err := binding.validate(); err != nil {
		return stageEvaluationBinding{}, err
	}
	return binding, nil
}
