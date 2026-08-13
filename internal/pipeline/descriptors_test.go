package pipeline

import (
	"strings"
	"testing"
)

func cloneDescriptors() []StageDescriptor {
	return append([]StageDescriptor(nil), Descriptors...)
}

func TestStageDescriptorCatalogCoversEveryPerformedStageExactlyOnce(t *testing.T) {
	if findings := ValidateDescriptors(); len(findings) > 0 {
		t.Fatalf("shipped descriptor catalog has findings:\n  %s",
			strings.Join(findings, "\n  "))
	}
	if len(Descriptors) != len(Checks) {
		t.Fatalf("descriptors=%d, performed checks=%d", len(Descriptors), len(Checks))
	}
	for _, check := range Checks {
		descriptor, found := DescriptorFor(check.Stage)
		if !found || descriptor.VerifierID != check.Performer {
			t.Fatalf("stage %d descriptor = %#v, found=%t",
				check.Stage, descriptor, found)
		}
	}
}

func TestStageDescriptorValidationRejectsMissingAndDuplicateEntries(t *testing.T) {
	missing := cloneDescriptors()[1:]
	if findings := ValidateDescriptorTable(missing); !findingsContain(findings,
		"has no descriptor") {
		t.Fatalf("missing descriptor findings = %#v", findings)
	}

	duplicate := append(cloneDescriptors(), Descriptors[0])
	if findings := ValidateDescriptorTable(duplicate); !findingsContain(findings,
		"has 2 descriptors") {
		t.Fatalf("duplicate descriptor findings = %#v", findings)
	}
}

func TestStageDescriptorValidationRejectsPolicyAndBindingDrift(t *testing.T) {
	broken := cloneDescriptors()
	broken[0].VerifierID = "differentVerifier"
	broken[0].VerifierVersion = ""
	broken[0].CachePolicy = CachePolicy("cross-run-forever")
	broken[0].ApplicabilityPolicyVersion = ""
	broken[0].ResourceClass = ResourceClassSuiteRead
	findings := ValidateDescriptorTable(broken)
	for _, want := range []string{
		"disagrees with performer", "no verifier version",
		"invalid cache policy", "no applicability policy version",
		"resource class",
	} {
		if !findingsContain(findings, want) {
			t.Errorf("findings %#v do not contain %q", findings, want)
		}
	}
}

func TestStageDescriptorCachePolicySeparatesTreeLocalFromVolatile(t *testing.T) {
	contracts, _ := DescriptorFor(StageContracts)
	if contracts.CachePolicy != CacheDeterministicTreeLocal {
		t.Fatalf("contracts cache policy = %q", contracts.CachePolicy)
	}
	for _, stage := range []Number{
		StageIntegrationTests, StageEvidenceBundle, StageRecall,
		StageHumanAcceptance,
	} {
		descriptor, _ := DescriptorFor(stage)
		if descriptor.CachePolicy != CacheVolatileFinalOnly {
			t.Errorf("stage %d cache policy = %q, want final-only",
				stage, descriptor.CachePolicy)
		}
	}
}

func findingsContain(findings []string, wanted string) bool {
	for _, finding := range findings {
		if strings.Contains(finding, wanted) {
			return true
		}
	}
	return false
}
