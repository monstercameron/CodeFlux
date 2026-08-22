package pipeline

import (
	"fmt"
	"strings"
)

// CachePolicy declares whether a verifier result can be reused for the same
// immutable produced-tree identity or must be recomputed on the final
// candidate. There is deliberately no unspecified/default value.
type CachePolicy string

const (
	CacheDeterministicTreeLocal CachePolicy = "deterministic-tree-local"
	CacheVolatileFinalOnly      CachePolicy = "volatile-final-only"
)

func (policy CachePolicy) Valid() bool {
	return policy == CacheDeterministicTreeLocal ||
		policy == CacheVolatileFinalOnly
}

// StageDescriptor is the execution contract for one performed pipeline stage.
// It binds the stage's verifier identity/version to its cache, applicability,
// and scheduler resource policies so those properties cannot drift across
// independent tables without validation noticing.
type StageDescriptor struct {
	Stage                      Number
	VerifierID                 string
	VerifierVersion            string
	CachePolicy                CachePolicy
	ApplicabilityPolicyVersion string
	ResourceClass              ResourceClass
}

const (
	stageVerifierVersion      = "v1"
	stageApplicabilityVersion = "applicability-v1"
)

// deterministicTreeLocalStages is the closed set whose verdict is a pure
// function of immutable produced-tree bytes. Anything involving a subprocess,
// durable registry/obligation state, user state, timing, or final aggregation
// is volatile and may be evaluated only for the final candidate.
var deterministicTreeLocalStages = map[Number]bool{
	StageDecompositionCover:           true,
	StageContracts:                    true,
	StageAtomCaseSynthesis:            true,
	StageAtomExampleTests:             true,
	StageAtomPropertyTests:            true,
	StageAtoms:                        true,
	StageAntiPatterns:                 true,
	StageAtomOptimization:             true,
	StageAtomDocumentation:            true,
	StageMoleculeTests:                true,
	StageMolecules:                    true,
	StageControlTests:                 true,
	StageGlobalInvariants:             true,
	StageDifficultyRating:             true,
	StageDataModel:                    true,
	StageThreatModel:                  true,
	StageDependencyBudget:             true,
	StageResourceAndEffectDeclaration: true,
	StageConcurrencyModel:             true,
	StageMoleculePropertyTests:        true,
	// StageAPISurface (PIPE-040): ComputeUnusedExports is a pure function of
	// the produced tree's own bytes, and JudgeAPISurfaceUnbroken is a pure
	// function of two already-captured ExportedSymbol slices -- neither
	// calls exec.Command or reads a worktree file directly, unlike
	// StageRegression and StageChangedLineCoverage, which is exactly why
	// neither of those two is in this table.
	StageAPISurface: true,
}

// StageProgramFuzz (PIPE-032) is deliberately absent from
// deterministicTreeLocalStages above: it runs a subprocess -- the produced
// program itself, under a randomized, time-bounded driver -- so its
// verdict is not a pure function of the tree's bytes even at a fixed seed,
// the same reason StageAtomFuzz and StageAdversarial are absent too. It
// falls through buildStageDescriptors below to CacheVolatileFinalOnly, the
// correct default for an unlisted stage, with nothing further to add here.

// StageCompatibility (PIPE-041) is also deliberately absent from
// deterministicTreeLocalStages above, for a narrower reason than
// StageProgramFuzz's: ValidateCompatibility itself is a pure function of the
// FieldSurfaceEntry, LegacyReadEntry, and MigrationDirectionEvidence values
// its caller supplies -- the same pure-decision shape StageAPISurface's
// entry above has. What is not tree-bytes-deterministic is where those
// LegacyReadEntry values come from: a legacy row's Resolved value is read
// from durable database state (a stored column's actual bytes), not from
// the produced tree's own source -- exactly the "durable registry ...
// state" this table's own top comment names as volatile. Marking the stage
// deterministic-tree-local would let a cached verdict from one produced
// tree be reused for a different database, which is the wrong cache key for
// half of what this stage checks.

// Descriptors is the authoritative performed-stage descriptor catalog.
// Checks remains the source of which stages have performers; constructing the
// catalog from it prevents a new performer from silently lacking policy, while
// ValidateDescriptors still checks the resulting one-to-one relation and all
// cross-table bindings.
var Descriptors = buildStageDescriptors()

func buildStageDescriptors() []StageDescriptor {
	descriptors := make([]StageDescriptor, 0, len(Checks))
	for _, check := range Checks {
		class, _ := ResourceClassFor(check.Stage)
		cache := CacheVolatileFinalOnly
		if deterministicTreeLocalStages[check.Stage] {
			cache = CacheDeterministicTreeLocal
		}
		descriptors = append(descriptors, StageDescriptor{
			Stage: check.Stage, VerifierID: check.Performer,
			VerifierVersion: stageVerifierVersion, CachePolicy: cache,
			ApplicabilityPolicyVersion: stageApplicabilityVersion,
			ResourceClass:              class,
		})
	}
	return descriptors
}

// DescriptorFor returns the unique descriptor for a performed stage.
func DescriptorFor(stage Number) (StageDescriptor, bool) {
	for _, descriptor := range Descriptors {
		if descriptor.Stage == stage {
			return descriptor, true
		}
	}
	return StageDescriptor{}, false
}

func ValidateDescriptors() []string {
	return ValidateDescriptorTable(Descriptors)
}

// ValidateDescriptorTable validates an arbitrary catalog for regression tests
// and startup checks without mutating the shipped authority.
func ValidateDescriptorTable(descriptors []StageDescriptor) []string {
	var findings []string
	performed := make(map[Number]StageCheck, len(Checks))
	for _, check := range Checks {
		if strings.TrimSpace(check.Performer) != "" {
			performed[check.Stage] = check
		}
	}
	counts := make(map[Number]int, len(descriptors))
	for _, descriptor := range descriptors {
		counts[descriptor.Stage]++
		check, exists := performed[descriptor.Stage]
		if !exists {
			findings = append(findings, fmt.Sprintf(
				"descriptor binds stage %d, which has no performer", descriptor.Stage))
			continue
		}
		if strings.TrimSpace(descriptor.VerifierID) == "" {
			findings = append(findings, fmt.Sprintf(
				"stage %d has no verifier id", descriptor.Stage))
		} else if descriptor.VerifierID != check.Performer {
			findings = append(findings, fmt.Sprintf(
				"stage %d verifier %q disagrees with performer %q",
				descriptor.Stage, descriptor.VerifierID, check.Performer))
		}
		if strings.TrimSpace(descriptor.VerifierVersion) == "" {
			findings = append(findings, fmt.Sprintf(
				"stage %d has no verifier version", descriptor.Stage))
		}
		if !descriptor.CachePolicy.Valid() {
			findings = append(findings, fmt.Sprintf(
				"stage %d has invalid cache policy %q",
				descriptor.Stage, descriptor.CachePolicy))
		}
		if strings.TrimSpace(descriptor.ApplicabilityPolicyVersion) == "" {
			findings = append(findings, fmt.Sprintf(
				"stage %d has no applicability policy version", descriptor.Stage))
		}
		class, found := ResourceClassFor(descriptor.Stage)
		if !found || descriptor.ResourceClass != class {
			findings = append(findings, fmt.Sprintf(
				"stage %d resource class %q disagrees with declared class %q",
				descriptor.Stage, descriptor.ResourceClass, class))
		}
	}
	for stage, check := range performed {
		switch counts[stage] {
		case 1:
		case 0:
			findings = append(findings, fmt.Sprintf(
				"performed stage %d (%s) has no descriptor", stage, check.Performer))
		default:
			findings = append(findings, fmt.Sprintf(
				"performed stage %d (%s) has %d descriptors",
				stage, check.Performer, counts[stage]))
		}
	}
	return findings
}
