package coordinator

import (
	"sort"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// Protected assurance coverage (PIPE-151bb, from the operator's rung-155
// audit).
//
// Rung 155 ended with 24 protected stages unestablished, and the only place
// that fact lived was prose: the evidence bundle counted satisfied and failed
// stages without ever saying what fraction of the PROTECTED profile — the
// assurance the task's own risk class demands — actually exists. Two
// protected runs could not be compared quantitatively, and "the run looks
// mostly green" could sit beside an assurance surface that was mostly absent.
//
// The score is a property of the ledger, so it is computed for every run and
// the reader filters by the task's risk (printed at the top of every report):
// for an unprotected task it is context, for a protected one it is the
// number the run should be judged by.

// protectedAssuranceCriticalStages is the minimum protected assurance spine
// the rung-155 audit names: specification review, threat model,
// resource/effect declaration, the concurrency pair, security verification,
// and independent review. Coverage over all protected stages says how much
// assurance exists; completeness over these says whether the part that can
// never be traded away exists.
func protectedAssuranceCriticalStages() []pipeline.Number {
	return []pipeline.Number{
		pipeline.StageSpecificationReview,
		pipeline.StageThreatModel,
		pipeline.StageResourceAndEffectDeclaration,
		pipeline.StageConcurrencyModel,
		pipeline.StageConcurrencyVerification,
		pipeline.StageSecurityVerification,
		pipeline.StageIndependentReview,
	}
}

// protectedAssuranceCoverage measures the protected profile over one
// attempt's recorded stages. A stage is established only by a satisfied
// record or an authorized profile skip — the same rule protectedProfileGap
// applies — and a stage with no row at all is unrecorded, which is a gap and
// not a pass: absence of evidence is what the rung-151 audit found being
// silently accepted.
//
// It is pure over its argument so a test can drive every count without a
// database.
func protectedAssuranceCoverage(records []storage.PipelineStageRecord) map[string]any {
	recorded := map[pipeline.Number]storage.PipelineStageRecord{}
	for _, record := range records {
		if record.Stage >= protectedProfileFloor {
			recorded[record.Stage] = record
		}
	}
	established := map[pipeline.Number]bool{}
	requiredTotal, establishedRequired, unrecorded := 0, 0, 0
	for _, stage := range protectedProfileStages() {
		requiredTotal++
		record, present := recorded[stage.Number]
		if !present {
			unrecorded++
			continue
		}
		if record.State == pipeline.StateSatisfied ||
			(record.State == pipeline.StateSkipped && authorizedProfileSkip(record)) {
			established[stage.Number] = true
			establishedRequired++
		}
	}
	coverage := 0.0
	if requiredTotal > 0 {
		coverage = float64(establishedRequired) / float64(requiredTotal)
	}
	names := map[pipeline.Number]string{}
	for _, stage := range pipeline.Flow {
		names[stage.Number] = stage.Name
	}
	var criticalMissing []string
	criticalEstablished := 0
	for _, number := range protectedAssuranceCriticalStages() {
		if established[number] {
			criticalEstablished++
			continue
		}
		criticalMissing = append(criticalMissing, names[number])
	}
	sort.Strings(criticalMissing)
	return map[string]any{
		"required_total":        requiredTotal,
		"established_required":  establishedRequired,
		"unrecorded":            unrecorded,
		"coverage":              coverage,
		"critical_total":        len(protectedAssuranceCriticalStages()),
		"critical_established":  criticalEstablished,
		"critical_missing":      criticalMissing,
		"critical_gate_summary": "specification-review, threat-model, resource-and-effect-declaration, concurrency-model, concurrency-verification, security-verification, independent-review",
	}
}
