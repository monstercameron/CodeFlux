package coordinator

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

type stageEvaluationStore interface {
	FindPipelineStageEvaluation(context.Context, storage.RecordPipelineStageEvaluation) (storage.PipelineStageEvaluation, error)
	RecordPipelineStageEvaluation(context.Context, storage.RecordPipelineStageEvaluation) (storage.PipelineStageEvaluation, error)
}

type stageCorrectionRunner func(context.Context, pipeline.Number) (pipeline.Decision, repairFailureClass, error)

type stageCorrectionRequest struct {
	RunID              domain.RunID
	ProducedTreeSHA256 string
	InputManifest      map[string]any
	Roots              []pipeline.Number
	Prior              map[pipeline.Number]storage.PipelineStageEvaluation
	Profile            pipeline.RunProfile
	// Requirements is injectable only for bounded conformance tests. Production
	// leaves it nil and therefore always uses pipeline.Requirements.
	Requirements []pipeline.Requirement
	// CausalRequirements authenticates retained prerequisite ancestry. It is
	// always the complete pipeline graph in production, even when Requirements
	// deliberately narrows which evaluators this correction may execute.
	CausalRequirements []pipeline.Requirement
	// SeedMissingPrerequisites lets the production no-write path evaluate and
	// retain prerequisites that have no immutable evaluation yet. Ordinary
	// callers remain fail-closed unless they opt into this explicit seeding
	// transaction.
	SeedMissingPrerequisites bool
}

type stageCorrectionResult struct {
	Evaluations map[pipeline.Number]storage.PipelineStageEvaluation
	Decisions   map[pipeline.Number]pipeline.Decision
	Reused      []pipeline.Number
	Executed    []pipeline.Number
}

type stageEvaluationBody struct {
	State        pipeline.State     `json:"state"`
	Detail       string             `json:"detail"`
	Evidence     map[string]any     `json:"evidence"`
	FailureClass repairFailureClass `json:"failure_class"`
}

type stageDependencyResult struct {
	Stage        pipeline.Number `json:"stage"`
	State        pipeline.State  `json:"state"`
	EvaluationID string          `json:"evaluation_id"`
	BodySHA256   string          `json:"body_sha256"`
}

// evaluateStageCorrection evaluates only failed roots and their transitive
// dependents. Every external prerequisite must be supplied as an immutable
// exact evaluation; absent authority fails closed. Deterministic exact hits
// reuse their body without invoking the verifier. Volatile stages always run.
func evaluateStageCorrection(
	ctx context.Context,
	store stageEvaluationStore,
	request stageCorrectionRequest,
	run stageCorrectionRunner,
) (stageCorrectionResult, error) {
	result := stageCorrectionResult{
		Evaluations: map[pipeline.Number]storage.PipelineStageEvaluation{},
		Decisions:   map[pipeline.Number]pipeline.Decision{},
	}
	if store == nil || run == nil || request.RunID.IsZero() ||
		len(request.ProducedTreeSHA256) != 64 || len(request.Roots) == 0 {
		return result, errors.New("stage correction requires store, runner, run, tree, and roots")
	}
	for _, character := range request.ProducedTreeSHA256 {
		if !((character >= '0' && character <= '9') || (character >= 'a' && character <= 'f')) {
			return result, errors.New("stage correction tree identity is not lowercase SHA-256")
		}
	}
	for _, root := range request.Roots {
		check, found := pipeline.CheckFor(root)
		if !found || !check.MaySatisfy {
			return result, fmt.Errorf("stage %d is not an automatic correction root", root)
		}
	}
	if err := validateStageCorrectionManifest(request.InputManifest, request.Profile); err != nil {
		return result, err
	}
	manifest, err := json.Marshal(request.InputManifest)
	if err != nil {
		return result, fmt.Errorf("encode stage correction input manifest: %w", err)
	}
	table := request.Requirements
	if table == nil {
		table = pipeline.Requirements
	}
	declaredStages := make(map[pipeline.Number]bool, len(table))
	for _, requirement := range table {
		declaredStages[requirement.Stage] = true
	}
	for _, root := range request.Roots {
		if !declaredStages[root] {
			return result, fmt.Errorf("stage %d correction root is absent from its declared requirements graph", root)
		}
	}
	causalTable := request.CausalRequirements
	if causalTable == nil {
		causalTable = table
	}
	frontier := automaticCorrectionFrontier(table, request.Roots)
	if len(frontier) == 0 {
		return result, errors.New("stage correction has no executable frontier")
	}
	if request.SeedMissingPrerequisites {
		frontier = correctionFrontierWithPrerequisites(table, frontier)
	}
	requirements := make(map[pipeline.Number][]pipeline.Number, len(table))
	for _, requirement := range table {
		requirements[requirement.Stage] = requirement.Requires
	}
	causalRequirements := make(map[pipeline.Number][]pipeline.Number, len(causalTable))
	for _, requirement := range causalTable {
		causalRequirements[requirement.Stage] = requirement.Requires
	}
	authenticatedPrior := map[pipeline.Number]storage.PipelineStageEvaluation{}

	for _, stage := range frontier {
		descriptor, ok := pipeline.DescriptorFor(stage)
		if !ok {
			return result, fmt.Errorf("stage %d has no verifier descriptor", stage)
		}
		dependencies := make([]stageDependencyResult, 0, len(requirements[stage]))
		blocked := false
		for _, dependency := range requirements[stage] {
			evaluation, found := result.Evaluations[dependency]
			if !found {
				_, found = request.Prior[dependency]
				if found {
					var authErr error
					evaluation, authErr = authenticatePriorStageEvaluation(
						ctx, store, request, manifest, causalRequirements, dependency,
						authenticatedPrior, map[pipeline.Number]bool{})
					if authErr != nil {
						return result, authErr
					}
				}
			}
			if !found {
				return result, fmt.Errorf("stage %d lacks authenticated prerequisite %d", stage, dependency)
			}
			body, decodeErr := decodeStageEvaluation(evaluation)
			if decodeErr != nil {
				return result, fmt.Errorf("stage %d prerequisite %d: %w", stage, dependency, decodeErr)
			}
			dependencies = append(dependencies, stageDependencyResult{
				Stage: dependency, State: body.State, EvaluationID: evaluation.ID,
				BodySHA256: evaluation.BodySHA256,
			})
			if !stageDependencyHeld(dependency, body, request.Profile) {
				blocked = true
			}
		}
		sort.Slice(dependencies, func(i, j int) bool { return dependencies[i].Stage < dependencies[j].Stage })
		dependencyJSON, _ := json.Marshal(dependencies)
		lookup := storage.RecordPipelineStageEvaluation{
			RunID: request.RunID, Stage: stage,
			ProducedTreeSHA256: request.ProducedTreeSHA256,
			VerifierID:         descriptor.VerifierID, VerifierVersion: descriptor.VerifierVersion,
			InputManifestJSON: manifest, DependencyResultsJSON: dependencyJSON,
		}
		if descriptor.CachePolicy == pipeline.CacheDeterministicTreeLocal {
			cached, findErr := store.FindPipelineStageEvaluation(ctx, lookup)
			if findErr == nil {
				body, decodeErr := decodeStageEvaluation(cached)
				if decodeErr != nil {
					return result, decodeErr
				}
				if body.FailureClass == repairFailureInfrastructure {
					return result, errors.New("reusable stage cache contains infrastructure evidence")
				}
				if body.State == pipeline.StateSkipped && !stageDependencyHeld(stage, body, request.Profile) {
					return result, errors.New("reusable stage cache contains an unauthorized skip")
				}
				result.Evaluations[stage] = cached
				result.Decisions[stage] = decisionFromEvaluation(stage, body)
				result.Reused = append(result.Reused, stage)
				continue
			}
			if !errors.Is(findErr, storage.ErrNotFound) {
				return result, findErr
			}
		}

		body := stageEvaluationBody{Evidence: map[string]any{}}
		var runErr error
		if blocked {
			body.State = pipeline.StateBlocked
			body.Detail = "blocked by a failed authenticated prerequisite"
			body.FailureClass = repairFailureBlocked
		} else {
			decision, class, evaluatorErr := run(ctx, stage)
			if evaluatorErr == nil {
				evaluatorErr = validateStageCorrectionDecision(stage, decision, class, request.Profile)
			}
			body.State, body.Detail, body.Evidence = decision.State, decision.Detail, decision.Evidence
			body.FailureClass, runErr = class, evaluatorErr
			if body.Evidence == nil {
				body.Evidence = map[string]any{}
			}
			if evaluatorErr != nil {
				body.State = pipeline.StateFailed
				body.FailureClass = repairFailureInfrastructure
			}
			result.Executed = append(result.Executed, stage)
		}
		// Infrastructure is an execution incident, not a semantic answer about
		// this tree. Persisting it under the reusable identity would poison that
		// identity and make a healthy retry conflict forever.
		if runErr != nil || body.FailureClass == repairFailureInfrastructure {
			if runErr == nil {
				runErr = errors.New("verifier reported an infrastructure failure")
			}
			return result, fmt.Errorf("stage %d infrastructure failure: %w", stage, runErr)
		}
		bodyJSON, _ := json.Marshal(body)
		lookup.BodyJSON = bodyJSON
		recorded, recordErr := store.RecordPipelineStageEvaluation(ctx, lookup)
		if recordErr != nil {
			return result, recordErr
		}
		result.Evaluations[stage] = recorded
		result.Decisions[stage] = decisionFromEvaluation(stage, body)
	}
	return result, nil
}

func correctionFrontierWithPrerequisites(
	requirements []pipeline.Requirement,
	frontier []pipeline.Number,
) []pipeline.Number {
	requires := map[pipeline.Number][]pipeline.Number{}
	for _, requirement := range requirements {
		requires[requirement.Stage] = requirement.Requires
	}
	selected := map[pipeline.Number]bool{}
	queue := append([]pipeline.Number(nil), frontier...)
	for len(queue) > 0 {
		stage := queue[0]
		queue = queue[1:]
		if selected[stage] {
			continue
		}
		selected[stage] = true
		queue = append(queue, requires[stage]...)
	}
	result := make([]pipeline.Number, 0, len(selected))
	for stage := range selected {
		result = append(result, stage)
	}
	sort.Slice(result, func(i, j int) bool { return result[i] < result[j] })
	return result
}

func automaticCorrectionFrontier(requirements []pipeline.Requirement, roots []pipeline.Number) []pipeline.Number {
	dependents := map[pipeline.Number][]pipeline.Number{}
	requires := map[pipeline.Number][]pipeline.Number{}
	for _, requirement := range requirements {
		requires[requirement.Stage] = requirement.Requires
		for _, dependency := range requirement.Requires {
			dependents[dependency] = append(dependents[dependency], requirement.Stage)
		}
	}
	selected := map[pipeline.Number]bool{}
	queue := append([]pipeline.Number(nil), roots...)
	for len(queue) > 0 {
		stage := queue[0]
		queue = queue[1:]
		if selected[stage] {
			continue
		}
		check, found := pipeline.CheckFor(stage)
		if !found || !check.MaySatisfy {
			continue
		}
		selected[stage] = true
		queue = append(queue, dependents[stage]...)
	}
	// Volatile prerequisites cannot be imported as prior cache authority. Add
	// them to this correction so they are freshly evaluated on the exact tree.
	changed := true
	for changed {
		changed = false
		for stage := range selected {
			for _, dependency := range requires[stage] {
				descriptor, found := pipeline.DescriptorFor(dependency)
				check, checkFound := pipeline.CheckFor(dependency)
				if !found || !checkFound || !check.MaySatisfy ||
					descriptor.CachePolicy != pipeline.CacheVolatileFinalOnly || selected[dependency] {
					continue
				}
				selected[dependency] = true
				changed = true
			}
		}
	}
	frontier := make([]pipeline.Number, 0, len(selected))
	for stage := range selected {
		frontier = append(frontier, stage)
	}
	sort.Slice(frontier, func(i, j int) bool { return frontier[i] < frontier[j] })
	return frontier
}

func authenticatePriorStageEvaluation(
	ctx context.Context,
	store stageEvaluationStore,
	request stageCorrectionRequest,
	manifest []byte,
	requirements map[pipeline.Number][]pipeline.Number,
	stage pipeline.Number,
	memo map[pipeline.Number]storage.PipelineStageEvaluation,
	visiting map[pipeline.Number]bool,
) (storage.PipelineStageEvaluation, error) {
	if prior, found := memo[stage]; found {
		return prior, nil
	}
	if visiting[stage] {
		return storage.PipelineStageEvaluation{}, fmt.Errorf("stage %d prior dependency cycle", stage)
	}
	visiting[stage] = true
	defer delete(visiting, stage)
	prior, supplied := request.Prior[stage]
	if !supplied {
		return prior, fmt.Errorf("stage %d prior evaluation is missing", stage)
	}
	descriptor, found := pipeline.DescriptorFor(stage)
	if !found || descriptor.CachePolicy != pipeline.CacheDeterministicTreeLocal ||
		prior.RunID != request.RunID || prior.Stage != stage ||
		prior.ProducedTreeSHA256 != request.ProducedTreeSHA256 ||
		prior.VerifierID != descriptor.VerifierID ||
		prior.VerifierVersion != descriptor.VerifierVersion ||
		prior.InputManifestJSON != string(manifest) {
		return prior, fmt.Errorf("stage %d prior evaluation does not match exact correction identity", stage)
	}
	bodySum := sha256.Sum256([]byte(prior.BodyJSON))
	if fmt.Sprintf("%x", bodySum) != prior.BodySHA256 {
		return prior, fmt.Errorf("stage %d prior evaluation body hash is invalid", stage)
	}
	authenticated, err := store.FindPipelineStageEvaluation(ctx, storage.RecordPipelineStageEvaluation{
		RunID: prior.RunID, Stage: prior.Stage,
		ProducedTreeSHA256: prior.ProducedTreeSHA256,
		VerifierID:         prior.VerifierID, VerifierVersion: prior.VerifierVersion,
		InputManifestJSON:     []byte(prior.InputManifestJSON),
		DependencyResultsJSON: []byte(prior.DependencyResultsJSON),
	})
	if err != nil || authenticated.ID != prior.ID || authenticated.BodySHA256 != prior.BodySHA256 {
		return prior, fmt.Errorf("stage %d prior evaluation is not authenticated by storage", stage)
	}
	var retained []stageDependencyResult
	if err := json.Unmarshal([]byte(authenticated.DependencyResultsJSON), &retained); err != nil {
		return prior, fmt.Errorf("stage %d prior dependency results are invalid", stage)
	}
	declared := append([]pipeline.Number(nil), requirements[stage]...)
	sort.Slice(declared, func(i, j int) bool { return declared[i] < declared[j] })
	if len(retained) != len(declared) {
		return prior, fmt.Errorf("stage %d prior dependency set is incomplete", stage)
	}
	for index, dependency := range declared {
		dependencyEvaluation, dependencyErr := authenticatePriorStageEvaluation(
			ctx, store, request, manifest, requirements, dependency, memo, visiting)
		if dependencyErr != nil || retained[index].Stage != dependency ||
			retained[index].EvaluationID != dependencyEvaluation.ID ||
			retained[index].BodySHA256 != dependencyEvaluation.BodySHA256 {
			return prior, fmt.Errorf("stage %d prior dependency %d is not causally authenticated", stage, dependency)
		}
		dependencyBody, decodeErr := decodeStageEvaluation(dependencyEvaluation)
		if decodeErr != nil || retained[index].State != dependencyBody.State {
			return prior, fmt.Errorf("stage %d prior dependency %d state is invalid", stage, dependency)
		}
	}
	memo[stage] = authenticated
	return authenticated, nil
}

func stageDependencyHeld(stage pipeline.Number, body stageEvaluationBody, profile pipeline.RunProfile) bool {
	if body.State == pipeline.StateSatisfied && body.FailureClass == repairFailureNone {
		return true
	}
	if body.State != pipeline.StateSkipped || body.FailureClass != repairFailureNotApplicable {
		return false
	}
	evidence, err := json.Marshal(body.Evidence)
	if err != nil {
		return false
	}
	var authority struct {
		Profile string `json:"profile"`
	}
	if json.Unmarshal(evidence, &authority) != nil || authority.Profile != profile.Name {
		return false
	}
	return authorizedProfileSkip(storage.PipelineStageRecord{
		Stage: stage, State: pipeline.StateSkipped, EvidenceJSON: string(evidence),
	})
}

func validateStageCorrectionDecision(stage pipeline.Number, decision pipeline.Decision, class repairFailureClass, profile pipeline.RunProfile) error {
	if decision.Stage != stage || !decision.State.Valid() {
		return errors.New("verifier returned the wrong stage or invalid state")
	}
	switch decision.State {
	case pipeline.StateSatisfied:
		if class != repairFailureNone {
			return errors.New("satisfied verifier result must have failure class none")
		}
	case pipeline.StateFailed:
		if class != repairFailureCandidateDefect && class != repairFailureInfrastructure {
			return errors.New("failed verifier result has invalid failure class")
		}
	case pipeline.StateBlocked:
		if class != repairFailureBlocked {
			return errors.New("blocked verifier result has invalid failure class")
		}
	case pipeline.StateSkipped:
		if class != repairFailureNotApplicable || !stageDependencyHeld(stage, stageEvaluationBody{
			State: decision.State, Evidence: decision.Evidence, FailureClass: class,
		}, profile) {
			return errors.New("skipped verifier result lacks exact profile authority")
		}
	case pipeline.StateNotImplemented:
		if class != repairFailureInfrastructure {
			return errors.New("not-implemented verifier result must be infrastructure-class")
		}
	}
	return nil
}

func validateStageCorrectionManifest(manifest map[string]any, profile pipeline.RunProfile) error {
	revision, ok := manifest["requirement_revision"].(uint64)
	if !ok || revision == 0 {
		return errors.New("stage correction manifest requires a positive requirement_revision")
	}
	declared, found := pipeline.ProfileFor(profile.Name)
	declaredJSON, declaredErr := json.Marshal(declared)
	profileJSON, profileErr := json.Marshal(profile)
	if !found || declaredErr != nil || profileErr != nil ||
		string(declaredJSON) != string(profileJSON) {
		return errors.New("stage correction requires an exact declared run profile")
	}
	if name, _ := manifest["run_profile_name"].(string); name != profile.Name {
		return errors.New("stage correction manifest profile does not match the request")
	}
	profileSum := sha256.Sum256(declaredJSON)
	if value, _ := manifest["run_profile_sha256"].(string); value != fmt.Sprintf("%x", profileSum) {
		return errors.New("stage correction manifest profile hash does not match the request")
	}
	for _, key := range []string{
		"requirement_sha256", "bound_plan_sha256", "run_profile_sha256",
		"verification_policy_sha256", "toolchain_sha256", "platform_sha256",
		"config_sha256",
	} {
		value, present := manifest[key].(string)
		if !present || len(value) != 64 {
			return fmt.Errorf("stage correction manifest requires 64-hex %s", key)
		}
		for _, character := range value {
			if !((character >= '0' && character <= '9') ||
				(character >= 'a' && character <= 'f')) {
				return fmt.Errorf("stage correction manifest requires 64-hex %s", key)
			}
		}
	}
	return nil
}

func decodeStageEvaluation(value storage.PipelineStageEvaluation) (stageEvaluationBody, error) {
	var body stageEvaluationBody
	if err := json.Unmarshal([]byte(value.BodyJSON), &body); err != nil {
		return body, fmt.Errorf("decode cached stage evaluation: %w", err)
	}
	if !body.State.Valid() || body.FailureClass == "" ||
		validateCachedStageCorrectionBody(value.Stage, body) != nil {
		return body, errors.New("cached stage evaluation has invalid state or failure class")
	}
	return body, nil
}

func validateCachedStageCorrectionBody(stage pipeline.Number, body stageEvaluationBody) error {
	if body.State == pipeline.StateSkipped {
		// Request-bound profile authority is checked by stageDependencyHeld.
		return nil
	}
	return validateStageCorrectionDecision(stage, pipeline.Decision{
		Stage: stage, State: body.State, Detail: body.Detail, Evidence: body.Evidence,
	}, body.FailureClass, pipeline.ProfileDefault)
}

func decisionFromEvaluation(stage pipeline.Number, body stageEvaluationBody) pipeline.Decision {
	return pipeline.Decision{Stage: stage, State: body.State, Detail: body.Detail, Evidence: body.Evidence}
}
