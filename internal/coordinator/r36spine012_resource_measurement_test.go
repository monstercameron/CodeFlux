package coordinator

import (
	"context"
	"testing"
	"time"
)

// TestR36SPINE012_ClassificationIsAlwaysThreeValuedNeverBlankOrZero is the
// ticket's own core requirement, driven table-driven over every combination
// of swept/not-swept and constant/scalable structural growth: every one of
// the four resource facts (input dimensions, time, peak allocation, input
// limit) always carries a valid, non-blank status, and Value is populated
// only when Status is ResourceMeasured -- never a zero standing in for "we
// did not look".
func TestR36SPINE012_ClassificationIsAlwaysThreeValuedNeverBlankOrZero(t *testing.T) {
	cases := []struct {
		name                                          string
		sampleCount, completeSizes, requiredSizeCount int
		minimumSize                                   int
		expectedTimeExponent                          float64
		wantInputDimensionStatus                      ResourceMeasurementStatus
		wantTimeStatus                                ResourceMeasurementStatus
		wantPeakAllocationStatus                      ResourceMeasurementStatus
		wantInputLimitStatus                          ResourceMeasurementStatus
	}{
		{
			name:        "fully swept scalable core has everything measured except an undeclared limit",
			sampleCount: 12, completeSizes: 4, requiredSizeCount: 4, minimumSize: 1,
			expectedTimeExponent:     1,
			wantInputDimensionStatus: ResourceMeasured, wantTimeStatus: ResourceMeasured,
			wantPeakAllocationStatus: ResourceMeasured, wantInputLimitStatus: ResourceUnmeasured,
		},
		{
			name:        "no samples at all leaves input/time/allocation honestly unmeasured",
			sampleCount: 0, completeSizes: 0, requiredSizeCount: 4, minimumSize: 0,
			expectedTimeExponent:     1,
			wantInputDimensionStatus: ResourceUnmeasured, wantTimeStatus: ResourceUnmeasured,
			wantPeakAllocationStatus: ResourceUnmeasured, wantInputLimitStatus: ResourceUnmeasured,
		},
		{
			name:        "partial size coverage is still unmeasured, not a partial measurement",
			sampleCount: 6, completeSizes: 2, requiredSizeCount: 4, minimumSize: 1,
			expectedTimeExponent:     1,
			wantInputDimensionStatus: ResourceUnmeasured, wantTimeStatus: ResourceUnmeasured,
			wantPeakAllocationStatus: ResourceUnmeasured, wantInputLimitStatus: ResourceUnmeasured,
		},
		{
			name:        "constant structural growth makes the input limit not required regardless of sweep",
			sampleCount: 12, completeSizes: 4, requiredSizeCount: 4, minimumSize: 1,
			expectedTimeExponent:     0,
			wantInputDimensionStatus: ResourceMeasured, wantTimeStatus: ResourceMeasured,
			wantPeakAllocationStatus: ResourceMeasured, wantInputLimitStatus: ResourceNotRequired,
		},
		{
			name:        "constant structural growth with no sweep is still not-required for the limit, unmeasured elsewhere",
			sampleCount: 0, completeSizes: 0, requiredSizeCount: 4, minimumSize: 0,
			expectedTimeExponent:     0,
			wantInputDimensionStatus: ResourceUnmeasured, wantTimeStatus: ResourceUnmeasured,
			wantPeakAllocationStatus: ResourceUnmeasured, wantInputLimitStatus: ResourceNotRequired,
		},
	}
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/r36spine012\n\ngo 1.26.0\n",
		"lib.go": `package lib
func Sum(values []int) int {
	total := 0
	for _, value := range values {
		total += value
	}
	return total
}
`,
	})
	atom := producedFunction{
		Name: "Sum", File: "lib.go", Parameters: []string{"[]int"},
		LoopDepth: 1,
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			atom.ExpectedTimeExponent = testCase.expectedTimeExponent
			report := classifyAtomResourceMeasurement(
				worktree, atom, testCase.sampleCount, testCase.completeSizes,
				testCase.requiredSizeCount, testCase.minimumSize, 1.0, 0.5)
			if err := report.Validate(); err != nil {
				t.Fatalf("report failed its own validation: %v (%#v)", err, report)
			}
			if len(report.InputDimensions) != 1 {
				t.Fatalf("input dimensions = %#v, want exactly 1 for a single-parameter atom", report.InputDimensions)
			}
			for label, dimension := range report.InputDimensions {
				if dimension.Status != testCase.wantInputDimensionStatus {
					t.Errorf("input dimension %q status = %q, want %q", label, dimension.Status, testCase.wantInputDimensionStatus)
				}
			}
			if report.Time.Status != testCase.wantTimeStatus {
				t.Errorf("time status = %q, want %q", report.Time.Status, testCase.wantTimeStatus)
			}
			if report.PeakAllocation.Status != testCase.wantPeakAllocationStatus {
				t.Errorf("peak allocation status = %q, want %q", report.PeakAllocation.Status, testCase.wantPeakAllocationStatus)
			}
			if report.InputLimit.Status != testCase.wantInputLimitStatus {
				t.Errorf("input limit status = %q, want %q", report.InputLimit.Status, testCase.wantInputLimitStatus)
			}
		})
	}
}

// TestR36SPINE012_SecondIndependentScalableDimensionIsHonestlyUnmeasured
// proves the "independent scalable input dimensions... separately" half of
// the ticket: a function with TWO independently scalable parameters gets two
// separate dimension entries, and this run's single-Size-axis benchmark
// tooling can only ever measure the first -- the second must read as
// unmeasured, never silently folded into the first's measured status.
func TestR36SPINE012_SecondIndependentScalableDimensionIsHonestlyUnmeasured(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/r36spine012-dims\n\ngo 1.26.0\n",
		"lib.go": `package lib
func Cross(left, right []int) int {
	total := 0
	for _, a := range left {
		for _, b := range right {
			total += a * b
		}
	}
	return total
}
`,
	})
	atom := producedFunction{
		Name: "Cross", File: "lib.go", Parameters: []string{"[]int", "[]int"},
		LoopDepth: 2, ExpectedTimeExponent: 2,
	}
	report := classifyAtomResourceMeasurement(worktree, atom, 12, 4, 4, 1, 2.0, 1.0)
	if err := report.Validate(); err != nil {
		t.Fatalf("report failed its own validation: %v", err)
	}
	if len(report.InputDimensions) != 2 {
		t.Fatalf("input dimensions = %#v, want exactly 2 for a two-parameter scalable atom", report.InputDimensions)
	}
	measured, unmeasured := 0, 0
	for _, dimension := range report.InputDimensions {
		switch dimension.Status {
		case ResourceMeasured:
			measured++
		case ResourceUnmeasured:
			unmeasured++
		}
	}
	if measured != 1 || unmeasured != 1 {
		t.Fatalf("input dimensions measured=%d unmeasured=%d, want exactly one of each: %#v", measured, unmeasured, report.InputDimensions)
	}
}

// TestR36SPINE012_ExplicitBoundGuardIsDetectedAsAMeasuredInputLimit proves
// the positive detection case: a function that actually enforces a bound on
// its scalable input, with an early exit, is reported as a measured input
// limit rather than unmeasured.
func TestR36SPINE012_ExplicitBoundGuardIsDetectedAsAMeasuredInputLimit(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/r36spine012-limit\n\ngo 1.26.0\n",
		"lib.go": `package lib
import "errors"
func Bounded(values []int) (int, error) {
	if len(values) > 1024 {
		return 0, errors.New("too many values")
	}
	total := 0
	for _, value := range values {
		total += value
	}
	return total, nil
}
`,
	})
	atom := producedFunction{
		Name: "Bounded", File: "lib.go", Parameters: []string{"[]int"},
		LoopDepth: 1, ExpectedTimeExponent: 1,
	}
	report := classifyAtomResourceMeasurement(worktree, atom, 12, 4, 4, 1, 1.0, 0.0)
	if err := report.Validate(); err != nil {
		t.Fatalf("report failed its own validation: %v", err)
	}
	if report.InputLimit.Status != ResourceMeasured {
		t.Fatalf("input limit status = %q, want %q for a function with an enforced bound: %#v",
			report.InputLimit.Status, ResourceMeasured, report.InputLimit)
	}
}

// TestR36SPINE012_ResourceReportsSurviveIntoEvidenceEvenWhenBenchmarksAreMissing
// is the end-to-end wiring proof: checkComplexityWithRunner attaches a
// resource_measurement_reports entry for a scalable atom even in the branch
// where its benchmark sweep is incomplete and the overall gate fails -- the
// report itself must never simply be absent from the evidence bundle.
func TestR36SPINE012_ResourceReportsSurviveIntoEvidenceEvenWhenBenchmarksAreMissing(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/r36spine012-missing\n\ngo 1.26.0\n",
		"sum.go": `package main
func Sum(values []int) int { total := 0; for _, value := range values { total += value }; return total }
func BenchmarkSum() {}
`,
	})
	runner := func(context.Context, string, string, []string, time.Duration) (string, bool, bool, error) {
		return "", true, false, nil // no benchmark lines at all
	}
	outcome := checkComplexityWithRunner(t.Context(), worktree, changeAttribution{}, runner)
	if outcome.Held {
		t.Fatalf("a function with no benchmark samples held the complexity gate: %+v", outcome)
	}
	reports, ok := outcome.Evidence["resource_measurement_reports"].(map[string]any)
	if !ok || len(reports) == 0 {
		t.Fatalf("resource_measurement_reports missing or empty for a scalable core with no samples: %+v", outcome.Evidence)
	}
	report, ok := reports["Sum"].(ResourceMeasurementReport)
	if !ok {
		t.Fatalf("resource_measurement_reports[Sum] = %#v, want a ResourceMeasurementReport", reports["Sum"])
	}
	if report.Time.Status != ResourceUnmeasured || report.PeakAllocation.Status != ResourceUnmeasured {
		t.Fatalf("missing-benchmark report = %#v, want time and peak allocation both unmeasured", report)
	}
	if err := report.Validate(); err != nil {
		t.Fatalf("missing-benchmark report failed its own validation: %v", err)
	}
}

// TestR36SPINE012_ResourceDimensionValidateRefusesAZeroStandingInForUnlooked
// is the direct unit proof of the anti-pattern this ticket names explicitly:
// a non-measured status must never carry a nonzero value, and any status
// must never carry a blank detail -- both are the "zero/blank standing in
// for we did not look" shapes the ticket forbids.
func TestR36SPINE012_ResourceDimensionValidateRefusesAZeroStandingInForUnlooked(t *testing.T) {
	cases := map[string]ResourceDimensionReport{
		"unmeasured with a nonzero value":   {Status: ResourceUnmeasured, Value: 1.5, Detail: "x"},
		"not-required with a nonzero value": {Status: ResourceNotRequired, Value: 2, Detail: "x"},
		"invalid status string":             {Status: "", Detail: "x"},
		"blank detail":                      {Status: ResourceMeasured, Detail: ""},
	}
	for name, report := range cases {
		t.Run(name, func(t *testing.T) {
			if err := report.Validate(); err == nil {
				t.Fatalf("Validate() accepted %#v, want a refusal", report)
			}
		})
	}
	if err := (ResourceDimensionReport{Status: ResourceMeasured, Value: 1.5, Detail: "x"}).Validate(); err != nil {
		t.Fatalf("a genuine measured value was refused: %v", err)
	}
	if err := (ResourceDimensionReport{Status: ResourceUnmeasured, Detail: "x"}).Validate(); err != nil {
		t.Fatalf("a genuine unmeasured report with no value was refused: %v", err)
	}
}

// TestR36SPINE012_ResourceMeasurementReportValidateRequiresAtLeastOneDimension
// proves the report-level guard: a report naming no input dimension at all
// -- the shape an implementation bug producing a genuinely empty map would
// take -- is refused rather than silently accepted as valid.
func TestR36SPINE012_ResourceMeasurementReportValidateRequiresAtLeastOneDimension(t *testing.T) {
	report := ResourceMeasurementReport{
		Function:        "Empty",
		InputDimensions: map[string]ResourceDimensionReport{},
		Time:            ResourceDimensionReport{Status: ResourceUnmeasured, Detail: "x"},
		PeakAllocation:  ResourceDimensionReport{Status: ResourceUnmeasured, Detail: "x"},
		InputLimit:      ResourceDimensionReport{Status: ResourceUnmeasured, Detail: "x"},
	}
	if err := report.Validate(); err == nil {
		t.Fatal("a report with no input dimension was accepted, want a refusal")
	}
}
