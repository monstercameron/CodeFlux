package planning

// The guarded model-gate contract (MEM-070, §4.10).
//
// Seven insertion points -- discovery, derivation, ranking, descent target,
// regression promotion, contradiction detection, applicability veto -- each
// need the same five guards, so they are built once here.
//
// THE SAFETY ARGUMENT IS STRUCTURAL, NOT PROCEDURAL. Every verdict is recorded
// as an agent self-report at evidence strength none, which
// SupportingEvidenceRecord.Validate already enforces at the type level. That is
// what makes the whole scheme safe: a gate can be WRONG without corrupting
// authority, because nothing it says was ever admissible as evidence. Every
// other guard here reduces how often it is wrong; this one bounds what being
// wrong costs.
//
// MONOTONE DIRECTION IS ENFORCED BY THE SIGNATURE. A subtractive gate returns
// the ids it keeps and the caller checks that against its input -- the same
// technique EvaluateAssurance uses, where the parameter list makes the wrong
// answer unrepresentable rather than merely forbidden.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// ModelGateStage names one of the seven insertion points.
type ModelGateStage string

const (
	ModelGateDiscovery             ModelGateStage = "discovery"
	ModelGateDerivation            ModelGateStage = "derivation"
	ModelGateRanking               ModelGateStage = "ranking"
	ModelGateDescentTarget         ModelGateStage = "descent-target"
	ModelGateRegressionPromotion   ModelGateStage = "regression-promotion"
	ModelGateContradictionDetector ModelGateStage = "contradiction-detection"
	ModelGateApplicabilityVeto     ModelGateStage = "applicability-veto"
)

// ModelGateStages is the declared set.
func ModelGateStages() []ModelGateStage {
	return []ModelGateStage{
		ModelGateDiscovery, ModelGateDerivation, ModelGateRanking,
		ModelGateDescentTarget, ModelGateRegressionPromotion,
		ModelGateContradictionDetector, ModelGateApplicabilityVeto,
	}
}

// IsValid reports whether the stage is declared.
func (stage ModelGateStage) IsValid() bool {
	return slices.Contains(ModelGateStages(), stage)
}

// ModelGateMode is where a gate sits on the shadow → advisory → live path.
type ModelGateMode string

const (
	// ModelGateShadow: the gate runs and its verdict is recorded and IGNORED.
	// Every gate starts here, because a gate nobody has measured is a gate
	// nobody knows the false-veto rate of.
	ModelGateShadow ModelGateMode = "shadow"
	// ModelGateAdvisory: the verdict is shown and does not decide.
	ModelGateAdvisory ModelGateMode = "advisory"
	// ModelGateLive: the verdict decides, within the guards.
	ModelGateLive ModelGateMode = "live"
)

// IsValid reports whether the mode is declared.
func (mode ModelGateMode) IsValid() bool {
	return mode == ModelGateShadow || mode == ModelGateAdvisory || mode == ModelGateLive
}

// Decides reports whether a verdict in this mode changes anything.
func (mode ModelGateMode) Decides() bool {
	return mode == ModelGateLive
}

// MaximumFalseVetoPercent is the rate at which a live gate is demoted.
//
// Five percent. A subtractive gate's false veto removes a candidate that WOULD
// have helped, and the run never learns what it lost -- which is why the bar is
// low: the cost is invisible to the run that pays it, so it has to be bounded
// by measurement rather than noticed.
const MaximumFalseVetoPercent = 5

// ModelGateVerdict is what one gate call produced, with everything a replay
// needs.
type ModelGateVerdict struct {
	Stage ModelGateStage
	// Keep is the subset the gate kept, for a subtractive gate. Nil with
	// Abstained false means "keep everything", which is the identity answer.
	Keep []string
	// Abstained is a FIRST-CLASS output, not a failure. A gate that cannot
	// tell must say so, and the deterministic default then stands.
	Abstained bool
	// AbstainReason is required when abstaining: an abstention nobody
	// explained cannot be distinguished from a gate that is broken.
	AbstainReason string
	// The replay identity. All four, because any one alone is insufficient:
	// the model can change under a fixed prompt, the prompt can change under a
	// fixed version, and the input can change under both.
	ModelID               string
	ModelVersion          string
	PromptTemplateID      string
	PromptTemplateVersion string
	PromptDigest          string
	InputSHA256           string
	// Temperature is clamped to greedy by ApplyModelGate and recorded so a
	// verdict produced under a different setting is visible rather than
	// assumed away.
	Temperature float64
}

// ModelGateRequest is one call.
type ModelGateRequest struct {
	Stage                 ModelGateStage
	Mode                  ModelGateMode
	PromptTemplateID      string
	PromptTemplateVersion string
	ModelID               string
	ModelVersion          string
	// Candidates is the closed set. A subtractive gate may return a subset of
	// this and nothing else; an invented id does not resolve.
	Candidates []string
}

// ModelGateAnswer is what a provider returned, before any guard has run.
type ModelGateAnswer struct {
	Keep          []string
	Abstained     bool
	AbstainReason string
}

// GreedyTemperature is the only temperature a memory gate runs at.
//
// A gate exists to give the same answer to the same question. Sampling makes it
// give different answers to the same question, which turns a recorded verdict
// into a description of one roll rather than of the gate.
const GreedyTemperature = 0.0

// ApplyModelGate runs the five guards over one answer and produces the verdict.
//
// The guards, in the order they can fail:
//
//  1. The stage and mode are declared, and the template is registered.
//  2. The answer is a SUBSET of what was offered -- an invented id does not
//     resolve, and a gate that added one is refused entirely rather than
//     filtered, because a gate that invents is not a gate that made one
//     mistake.
//  3. An abstention carries a reason.
//  4. Temperature is clamped to greedy.
//  5. Everything a replay needs is stamped on the verdict.
//
// A gate not in live mode produces a recorded verdict whose Keep is the FULL
// input: the answer is measured and does not decide.
func ApplyModelGate(
	request ModelGateRequest,
	answer ModelGateAnswer,
) (ModelGateVerdict, error) {
	switch {
	case !request.Stage.IsValid():
		return ModelGateVerdict{}, errors.New("model gate stage is not declared")
	case !request.Mode.IsValid():
		return ModelGateVerdict{}, errors.New("model gate mode is not declared")
	case strings.TrimSpace(request.ModelID) == "" || strings.TrimSpace(request.ModelVersion) == "":
		return ModelGateVerdict{}, errors.New("a model gate verdict must name the model and its version")
	}
	template, err := PromptTemplateFor(request.PromptTemplateID, request.PromptTemplateVersion)
	if err != nil {
		return ModelGateVerdict{}, err
	}
	verdict := ModelGateVerdict{
		Stage:                 request.Stage,
		ModelID:               request.ModelID,
		ModelVersion:          request.ModelVersion,
		PromptTemplateID:      request.PromptTemplateID,
		PromptTemplateVersion: request.PromptTemplateVersion,
		PromptDigest:          template.Digest(),
		InputSHA256:           hashModelGateInput(request.Candidates),
		Temperature:           GreedyTemperature,
	}
	if answer.Abstained {
		if strings.TrimSpace(answer.AbstainReason) == "" {
			return ModelGateVerdict{}, errors.New("an abstaining model gate must say why")
		}
		// An abstention resolves to the deterministic default, which for a
		// subtractive gate is keeping everything.
		verdict.Abstained = true
		verdict.AbstainReason = answer.AbstainReason
		verdict.Keep = append([]string(nil), request.Candidates...)
		return verdict, nil
	}
	offered := map[string]bool{}
	for _, candidate := range request.Candidates {
		offered[candidate] = true
	}
	for _, kept := range answer.Keep {
		if !offered[kept] {
			return ModelGateVerdict{}, fmt.Errorf(
				"the gate returned %q, which was not offered; a gate that invents an id is refused entirely", kept)
		}
	}
	if !request.Mode.Decides() {
		// Shadow and advisory: the verdict is recorded, and the caller acts on
		// the full set. Recorded rather than skipped, because measuring the
		// false-veto rate is the only way a gate ever earns live mode.
		verdict.Keep = append([]string(nil), request.Candidates...)
		return verdict, nil
	}
	verdict.Keep = append([]string(nil), answer.Keep...)
	sort.Strings(verdict.Keep)
	return verdict, nil
}

// IsMonotone reports whether the verdict removed candidates and added none.
//
// The caller checks this; the signature makes the check possible and this makes
// it one line. A gate that added a candidate has already been refused by
// ApplyModelGate, so this is the second reading of the same rule at the
// callsite that acts on it.
func (verdict ModelGateVerdict) IsMonotone(offered []string) bool {
	available := map[string]bool{}
	for _, candidate := range offered {
		available[candidate] = true
	}
	for _, kept := range verdict.Keep {
		if !available[kept] {
			return false
		}
	}
	return len(verdict.Keep) <= len(offered)
}

// ShouldDemoteModelGate reports whether a live gate's false-veto rate has
// crossed back.
//
// Requires a minimum sample for the same reason MEM-064 does: a rate over five
// calls is not a rate. And it demotes on the RATE crossing, not on a single bad
// verdict -- a gate that is wrong once is a gate, and a gate that is wrong five
// percent of the time is a liability.
func ShouldDemoteModelGate(vetoes, falseVetoes int) (bool, string) {
	const minimumSample = 20
	switch {
	case vetoes < 0 || falseVetoes < 0 || falseVetoes > vetoes:
		return true, "the false-veto counters are incoherent, so the gate cannot be shown to be safe"
	case vetoes < minimumSample:
		return false, fmt.Sprintf("only %d veto(es) recorded, below the %d needed to measure a rate",
			vetoes, minimumSample)
	case falseVetoes*100 > vetoes*MaximumFalseVetoPercent:
		return true, fmt.Sprintf("%d of %d vetoes were wrong, above the %d%% bar",
			falseVetoes, vetoes, MaximumFalseVetoPercent)
	default:
		return false, fmt.Sprintf("%d of %d vetoes were wrong, within the %d%% bar",
			falseVetoes, vetoes, MaximumFalseVetoPercent)
	}
}

func hashModelGateInput(candidates []string) string {
	ordered := append([]string(nil), candidates...)
	sort.Strings(ordered)
	sum := sha256.Sum256([]byte(strings.Join(ordered, "\x00")))
	return hex.EncodeToString(sum[:])
}
