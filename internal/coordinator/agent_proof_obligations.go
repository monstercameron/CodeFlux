package coordinator

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// obligationStore is the durable half of §9's unit of assurance (PIPE-016).
//
// It is an interface so a run with nothing attached still works: the stages
// record that no obligation could be made durable, rather than claiming one.
type obligationStore interface {
	RaiseProofObligation(
		context.Context, storage.RaiseProofObligation,
	) (storage.ProofObligation, error)
	DischargeProofObligation(
		context.Context, domain.TaskID, uint64, storage.ObligationKind,
		string, pipeline.Number, string,
	) error
	ListProofObligations(
		context.Context, domain.TaskID, uint64,
	) ([]storage.ProofObligation, error)
}

// obligationScope binds the run an obligation belongs to.
type obligationScope struct {
	Store   obligationStore
	TaskID  domain.TaskID
	Attempt uint64
}

// available reports whether obligations can be made durable at all.
func (scope obligationScope) available() bool {
	return scope.Store != nil && !scope.TaskID.IsZero() && scope.Attempt != 0
}

// raiseObligations records one claim per subject and reports what was raised.
//
// A stage that states obligations and cannot store them records skipped: the
// gate is that an obligation exists to be discharged later, and prose in a
// detail string is not one.
func raiseObligations(
	ctx context.Context,
	scope obligationScope,
	kind storage.ObligationKind,
	statements map[string]string,
) (raised []string, err error) {
	if !scope.available() {
		return nil, fmt.Errorf("no durable obligation store is attached")
	}
	subjects := make([]string, 0, len(statements))
	for subject := range statements {
		subjects = append(subjects, subject)
	}
	sort.Strings(subjects)
	for _, subject := range subjects {
		if _, raiseErr := scope.Store.RaiseProofObligation(
			ctx, storage.RaiseProofObligation{
				TaskID: scope.TaskID, Attempt: scope.Attempt,
				Kind: kind, Subject: subject,
				StatementRedacted: statements[subject],
			},
		); raiseErr != nil {
			return raised, raiseErr
		}
		raised = append(raised, subject)
	}
	return raised, nil
}

// dischargeObligations settles the claims a verifying stage established.
//
// Every subject it could not settle is returned rather than swallowed: an
// obligation left open is the finding, and a verifying stage that reported
// satisfied while leaving one open is what §9 exists to prevent.
func dischargeObligations(
	ctx context.Context,
	scope obligationScope,
	kind storage.ObligationKind,
	stage pipeline.Number,
	settled map[string]string,
) (discharged []string, unsettled []string, err error) {
	if !scope.available() {
		return nil, nil, fmt.Errorf("no durable obligation store is attached")
	}
	existing, err := scope.Store.ListProofObligations(
		ctx, scope.TaskID, scope.Attempt)
	if err != nil {
		return nil, nil, err
	}
	for _, obligation := range existing {
		if obligation.Kind != kind {
			continue
		}
		detail, established := settled[obligation.Subject]
		if !established {
			unsettled = append(unsettled, obligation.Subject)
			continue
		}
		if dischargeErr := scope.Store.DischargeProofObligation(
			ctx, scope.TaskID, scope.Attempt, kind,
			obligation.Subject, stage, detail,
		); dischargeErr != nil {
			return discharged, unsettled, dischargeErr
		}
		discharged = append(discharged, obligation.Subject)
	}
	sort.Strings(discharged)
	sort.Strings(unsettled)
	return discharged, unsettled, nil
}

// composeCompositionObligations raises one durable obligation per composition
// and reports what a later stage will have to discharge (PIPE-016).
//
// It replaces a stage that stated obligations in a detail string and reported
// satisfied for having stated them. An obligation nobody can discharge by name
// is a sentence, not §9's unit of assurance.
// Interface (PIPE-163l).
//
// Population: the compositions that owe a direct test -- molecules filtered
// by needsOwnTest, the same predicate stages 19, 20 and 49 apply, so an
// obligation raised here is always one a later stage can discharge.
// Outputs: held with one durable obligation per composition, a typed
// empty-population skip when the run composed nothing, or a skip naming the
// absent obligation store. Evidence: compositions, durable,
// obligation_generation_completeness.
//
// WHAT THIS CANNOT ESTABLISH: that the generated obligation set is complete.
// Each obligation states that a named test executes one composition and its
// parts; nothing here measures whether the generator omitted a relationship
// worth stating, and an omitted obligation is indistinguishable in the ledger
// from a discharged one. obligation_generation_completeness records that as
// unknown-not-measured on every path, and stage 21 carries the same
// disclaimer into its discharge verdict, so a satisfied molecule-verification
// row can never be read as "the composition does the whole job". Pinned in
// pipe163f_interface_test.go.
func composeCompositionObligations(
	ctx context.Context,
	worktree string,
	scope obligationScope,
) stageOutcome {
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		return broke("the produced source could not be parsed: "+err.Error(), nil)
	}
	_, molecules := atomsAndMolecules(functions)
	statements := map[string]string{}
	for _, molecule := range molecules {
		if !needsOwnTest(molecule) {
			continue
		}
		statements[molecule.Name] = fmt.Sprintf(
			"a direct named test executes %s and its %d composed part(s); semantic "+
				"whole-answer completeness remains independently unmeasured",
			molecule.Name, len(molecule.Calls))
	}
	// PIPE-164d: the population and the completeness disclaimer are typed.
	// obligation_generation_completeness keeps its exact spelling -- it is an
	// ADOPTED key, graded by agent_decision_telemetry -- and rides in Extra
	// beside the Claims that now carry the same fact in joinable form.
	population := &pipeline.StagePopulation{
		Subject:       "composition",
		Examined:      len(statements),
		Derivation:    pipeline.DerivationDerived,
		EstablishedBy: "atom/molecule classification of the parsed produced source",
	}
	claims := &pipeline.StageClaims{
		Measured: []string{"a direct named test executes each composition"},
		Unmeasured: []string{
			"whether the generated obligation set names every relationship " +
				"worth stating: an omitted obligation is indistinguishable " +
				"in the ledger from a discharged one",
		},
	}
	extra := map[string]any{
		"durable":                            scope.available(),
		"obligation_generation_completeness": "unknown-not-measured",
	}
	envelope := pipeline.StageEvidence{
		Population: population, Claims: claims, Extra: extra,
	}
	evidence := envelope.Flatten()
	if len(statements) == 0 {
		return skippedEnvelope(
			"the run produced no composition, so there is nothing to guarantee",
			pipeline.StageEvidence{
				Population: population, Claims: claims, Extra: extra,
				Skip: &pipeline.StageSkip{
					Authority:     pipeline.SkipAuthorityEmptyPopulation,
					Population:    "compositions among the produced functions",
					EstablishedBy: "atom/molecule classification of the parsed produced source",
				},
			})
	}
	if !scope.available() {
		return skippedWith(
			"no durable obligation store is attached, so these compositions "+
				"cannot be stated as obligations anything is able to discharge",
			evidence)
	}
	raised, err := raiseObligations(
		ctx, scope, storage.ObligationComposition, statements)
	evidence["raised"] = raised
	if err != nil {
		return broke("the composition obligations could not be recorded: "+
			err.Error(), evidence)
	}
	return held(fmt.Sprintf(
		"%d composition obligation(s) recorded for molecule-verification to "+
			"discharge by name", len(raised)), evidence)
}

// composeControlObligations raises one durable obligation per branching
// function.
//
// The unit is the function that declares the paths, matching PIPE-015: an
// obligation per individual path needs the path itself to have an identity,
// which nothing yet derives.
// Interface (PIPE-163l).
//
// Population: produced declarations that owe a direct test and take at least
// one decision -- needsOwnTest with a non-zero branch count, the identical
// predicate checkControlTests judges and dischargeControlFlow settles, so an
// obligation raised here is always one a later stage can discharge. Upstream
// facts: readProducedFunctions. Outputs: held (one durable obligation per
// branching function), a typed empty-population skip when the program takes
// no decision, or a skip naming the absent obligation store. Evidence:
// branching_functions, decision_points, durable,
// obligation_generation_completeness (unknown-not-measured, because nothing
// derives a per-path identity yet), and the unit rule the count means.
//
// Shared invariant: this count, checkControlTests' branching_functions list,
// and dischargeControlFlow's eligible decision_points describe one
// population; the aggregate checkControlFlow analyses may be larger, never
// smaller. Pinned in pipe163b_interface_test.go.
func composeControlObligations(
	ctx context.Context,
	worktree string,
	scope obligationScope,
) stageOutcome {
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		return broke("the produced source could not be parsed: "+err.Error(), nil)
	}
	statements := map[string]string{}
	paths := 0
	for _, function := range functions {
		if !needsOwnTest(function) || function.Branches == 0 {
			continue
		}
		paths += function.Branches
		statements[function.Name] = fmt.Sprintf(
			"aggregate analysis recognizes %d decision point(s) in %s and a direct "+
				"named test executes the function; branch completeness remains unmeasured",
			function.Branches, function.Name)
	}
	// PIPE-164d. branching_functions and decision_points are ADOPTED --
	// evidence_consistency reconciles them by name across stages 22 and 24 --
	// so both keep their exact spellings in Extra rather than folding into
	// the population subject.
	claims := &pipeline.StageClaims{
		Measured: []string{"every branching function is reached by a direct named test"},
		Unmeasured: []string{
			"branch completeness: a function a test reaches may still have a " +
				"path nothing provokes",
		},
	}
	extra := map[string]any{
		"branching_functions":                len(statements),
		"decision_points":                    paths,
		"durable":                            scope.available(),
		"obligation_generation_completeness": "unknown-not-measured",
		"unit": "one branching function, not one individual path: a path has " +
			"no identity of its own until something derives one",
	}
	evidence := pipeline.StageEvidence{Claims: claims, Extra: extra}.Flatten()
	if len(statements) == 0 {
		return skippedEnvelope(
			"the program takes no decision, so every run follows one path",
			pipeline.StageEvidence{
				Claims: claims, Extra: extra,
				Skip: &pipeline.StageSkip{
					Authority:     pipeline.SkipAuthorityEmptyPopulation,
					Population:    "decision-taking functions in the produced source",
					EstablishedBy: "go/ast control-flow scan of every produced function",
				},
			})
	}
	if !scope.available() {
		return skippedWith(
			"no durable obligation store is attached, so these paths cannot be "+
				"stated as obligations anything is able to discharge", evidence)
	}
	raised, err := raiseObligations(
		ctx, scope, storage.ObligationControlPath, statements)
	evidence["raised"] = raised
	if err != nil {
		return broke("the control obligations could not be recorded: "+
			err.Error(), evidence)
	}
	return held(fmt.Sprintf(
		"%d control obligation(s) recorded for control-flow to discharge by name",
		len(raised)), evidence)
}

// dischargeStage settles obligations of one kind and turns what is left open
// into the stage's verdict.
func dischargeStage(
	ctx context.Context,
	scope obligationScope,
	kind storage.ObligationKind,
	stage pipeline.Number,
	settled map[string]string,
	evidence map[string]any,
	holdDetail func(discharged int) string,
) stageOutcome {
	if evidence == nil {
		evidence = map[string]any{}
	}
	evidence["durable"] = scope.available()
	if !scope.available() {
		return skippedWith(
			"no durable obligation store is attached, so nothing can be "+
				"discharged by name", evidence)
	}
	discharged, unsettled, err := dischargeObligations(
		ctx, scope, kind, stage, settled)
	evidence["discharged"] = discharged
	evidence["left_open"] = unsettled
	if err != nil {
		return broke("the obligations could not be settled: "+err.Error(), evidence)
	}
	if len(discharged) == 0 && len(unsettled) == 0 {
		return skippedEnvelope(
			"no obligation of this kind was raised, so there is nothing to "+
				"discharge",
			pipeline.StageEvidence{
				Skip: &pipeline.StageSkip{
					Authority:     pipeline.SkipAuthorityEmptyPopulation,
					Population:    "raised obligations of this kind",
					EstablishedBy: "the run's own durable obligation ledger, which raised none",
				},
				Extra: evidence,
			})
	}
	if len(unsettled) > 0 {
		return broke(fmt.Sprintf(
			"%d obligation(s) were left open: %s",
			len(unsettled), strings.Join(unsettled, ", ")), evidence)
	}
	return held(holdDetail(len(discharged)), evidence)
}

// dischargeControlFlow settles the control obligations this run established.
//
// A branching function is settled when its own check holds for it: the
// existing control-flow analysis decides, and its verdict is what discharges
// the obligation rather than a separate assertion.
// Interface (PIPE-163l).
//
// Population: the control obligations this run raised, settled against the
// same needsOwnTest/branching predicate that raised them, with testedNames
// deciding which are reached. Upstream facts: checkControlFlow's aggregate
// verdict, which is passed through unchanged when it did not hold -- an
// analysis that could not run settles nothing, and replacing its reason with
// an obligation count would lose why. Outputs: held (every obligation
// discharged), broke naming what stayed open, or a skip when no obligation
// was raised or no durable store is attached. Evidence: control_flow_detail,
// branch_completeness (unmeasured), decision_points,
// total_program_decision_points, discharged, left_open.
//
// Shared invariant: eligible decision points never exceed the whole-program
// count the analysis saw. Pinned in pipe163b_interface_test.go.
func dischargeControlFlow(
	ctx context.Context,
	worktree string,
	scope obligationScope,
) stageOutcome {
	outcome := checkControlFlow(worktree)
	// A control-flow analysis that could not run settles nothing. Passing its
	// own failure through keeps the reason rather than replacing it with an
	// obligation count.
	if !outcome.Held && !outcome.Skipped {
		return outcome
	}

	functions, err := readProducedFunctions(worktree)
	if err != nil {
		return broke("the produced source could not be parsed: "+err.Error(), nil)
	}
	settled := map[string]string{}
	eligibleDecisions := 0
	tested, testErr := testedNames(worktree)
	if testErr != nil {
		return broke("the tests could not be attributed to control obligations: "+testErr.Error(), nil)
	}
	for _, function := range functions {
		if !needsOwnTest(function) || function.Branches == 0 {
			continue
		}
		eligibleDecisions += function.Branches
		if !tested[function.Name] {
			continue
		}
		settled[function.Name] = fmt.Sprintf(
			"aggregate control-flow analysis held and a direct test names %s",
			function.Name)
	}
	evidence := map[string]any{
		"control_flow_detail": outcome.Detail,
		"branch_completeness": "unmeasured",
		"decision_points":     eligibleDecisions,
	}
	if decisions, ok := outcome.Evidence["branches"]; ok {
		evidence["total_program_decision_points"] = decisions
	}
	return dischargeStage(ctx, scope, storage.ObligationControlPath,
		pipeline.StageControlFlow, settled,
		evidence,
		func(discharged int) string {
			return fmt.Sprintf(
				"%d control obligation(s) discharged by control-flow analysis",
				discharged)
		})
}
