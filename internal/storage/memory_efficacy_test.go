package storage

import (
	"math"
	"testing"
)

// MEM-066. The measurement machinery, tested against synthetic pairs where the
// right answer is known by construction -- which is the only way to test a
// measurement harness at all, and the reason building it before there are real
// numbers is the right order.

func comparableArm() MemoryEfficacyArm {
	return MemoryEfficacyArm{
		Rung: "rung-2", TaskFingerprint: "fp-1", ArtifactRevision: "rev-1",
		BaseHash: "base-1", ProjectionVersion: "v1", ArtifactSetSHA256: "set-clean",
		Accepted: true, AttemptsToAccept: 3, CostMicros: 1000,
	}
}

func comparablePair() MemoryEfficacyPair {
	exposed := comparableArm()
	exposed.ArtifactSetSHA256 = "set-exposed"
	return MemoryEfficacyPair{
		Clean: comparableArm(), Exposed: exposed,
		AdmittedUnder: MemoryAdmittedGated, Level: 2,
	}
}

// TestClassifyMemoryEfficacyPair_EveryWayTwoArmsStopBeingComparable.
//
// Each of these is a way to manufacture an effect by keeping a pair that should
// have been discarded, so each is asserted individually rather than through one
// representative case.
func TestClassifyMemoryEfficacyPair_EveryWayTwoArmsStopBeingComparable(t *testing.T) {
	for name, testCase := range map[string]struct {
		mutate func(*MemoryEfficacyPair)
		want   MemoryEfficacyVoidReason
	}{
		"a different task": {
			func(pair *MemoryEfficacyPair) { pair.Exposed.TaskFingerprint = "fp-2" },
			EfficacyVoidFingerprintChanged,
		},
		"a bumped projection": {
			func(pair *MemoryEfficacyPair) { pair.Exposed.ProjectionVersion = "v2" },
			EfficacyVoidProjectionVersionBumped,
		},
		"the base moved": {
			func(pair *MemoryEfficacyPair) { pair.Exposed.BaseHash = "base-2" },
			EfficacyVoidBaseMoved,
		},
		"a different rung": {
			func(pair *MemoryEfficacyPair) { pair.Exposed.Rung = "rung-3" },
			EfficacyVoidRungChanged,
		},
		"the artifact was revised between arms": {
			func(pair *MemoryEfficacyPair) { pair.Exposed.ArtifactRevision = "rev-2" },
			EfficacyVoidArtifactRevised,
		},
		"there was no treatment at all": {
			func(pair *MemoryEfficacyPair) { pair.Exposed.ArtifactSetSHA256 = "set-clean" },
			EfficacyVoidArtifactSetDiffered,
		},
	} {
		pair := comparablePair()
		testCase.mutate(&pair)
		reason, ok := ClassifyMemoryEfficacyPair(pair)
		if ok {
			t.Errorf("%s: the pair was accepted as comparable", name)
			continue
		}
		if reason != testCase.want {
			t.Errorf("%s: reason = %q, want %q", name, reason, testCase.want)
		}
		if !reason.IsValid() {
			t.Errorf("%s: reason %q is not declared", name, reason)
		}
	}

	if reason, ok := ClassifyMemoryEfficacyPair(comparablePair()); !ok {
		t.Fatalf("a comparable pair was voided as %q, so nothing would ever be measured", reason)
	}
}

// TestMeasureProportion_AnUnmeasuredRateIsNotZero.
//
// MEM-064's rule at the point where it costs the most: a level that has never
// run reading as 0.0 yield is a level that gets pruned for never helping.
func TestMeasureProportion_AnUnmeasuredRateIsNotZero(t *testing.T) {
	if reading := MeasureProportion(0, 0); reading.Measured {
		t.Fatal("a proportion over no trials reported itself measured")
	}
	if reading := MeasureProportion(3, 2); reading.Measured {
		t.Fatal("more successes than trials was accepted")
	}
	measured := MeasureProportion(0, 40)
	if !measured.Measured || measured.Value != 0 {
		t.Fatalf("reading = %+v, want a genuine measured zero", measured)
	}
	// A genuine zero over 40 trials still carries an interval that does not
	// claim certainty.
	if measured.UpperBound <= 0 {
		t.Fatal("forty clean trials claimed the rate is exactly zero")
	}
}

// TestMeasureProportion_TheIntervalStaysOnTheScale.
//
// This is why Wilson rather than the normal approximation: the readings that
// matter here live near the ends, and an interval running past 0 or 1 reads as
// precision it does not have.
func TestMeasureProportion_TheIntervalStaysOnTheScale(t *testing.T) {
	for _, testCase := range []struct{ successes, trials int }{
		{0, 20}, {1, 20}, {19, 20}, {20, 20}, {1, 1000}, {999, 1000},
	} {
		reading := MeasureProportion(testCase.successes, testCase.trials)
		if reading.LowerBound < 0 || reading.UpperBound > 1 {
			t.Errorf("%d/%d: interval [%f, %f] leaves the scale",
				testCase.successes, testCase.trials, reading.LowerBound, reading.UpperBound)
		}
		if reading.LowerBound > reading.UpperBound {
			t.Errorf("%d/%d: inverted interval", testCase.successes, testCase.trials)
		}
	}
}

// TestMeasureMeanDifference_OneObservationIsAnAnecdote.
//
// MEM-066's Verify in one test: "an interval, not an anecdote". A single
// difference has no spread, so it has no interval, so it cannot be a result --
// and returning a zero-width interval for it would be the most confident
// possible statement of the least supported claim.
func TestMeasureMeanDifference_OneObservationIsAnAnecdote(t *testing.T) {
	if reading := MeasureMeanDifference([]float64{-4}); reading.Measured {
		t.Fatal("one observation produced a measurement")
	}
	if reading := MeasureMeanDifference(nil); reading.Measured {
		t.Fatal("no observations produced a measurement")
	}
	reading := MeasureMeanDifference([]float64{-1, -2, -1, -2})
	if !reading.Measured || math.Abs(reading.Value-(-1.5)) > 0.0001 {
		t.Fatalf("reading = %+v, want a mean of -1.5", reading)
	}
	if reading.LowerBound >= reading.UpperBound {
		t.Fatal("a real spread produced no interval")
	}
}

// TestIsActionable_RefusesToActOnAWideInterval.
//
// The whole point of MEM-066's "refuse to act on a wide one": the guard has to
// bite on a reading whose POINT ESTIMATE looks decisive, because that is the
// only situation in which anybody wants to overrule it.
func TestIsActionable_RefusesToActOnAWideInterval(t *testing.T) {
	// THE SAMPLE FLOOR IS NOT THE BINDING CONSTRAINT, and finding that out is
	// worth keeping: a 90 % yield measured over the twenty pairs that clear
	// MinimumEfficacyPairsForAReading still spans 27 points, so it is refused.
	// The floor only stops the interval machinery being asked to speak about
	// three runs; the interval is what actually decides.
	atTheFloor := MeasureProportion(18, 20)
	if atTheFloor.IsActionable() {
		t.Fatalf("twenty pairs was enough to act on a 90%% yield: %+v (width %f)",
			atTheFloor, atTheFloor.IntervalWidth())
	}
	if !atTheFloor.Measured {
		t.Fatal("twenty pairs measured nothing at all -- the floor should permit a READING, just not an action")
	}

	// It takes roughly a hundred to resolve the same rate tightly enough.
	tight := MeasureProportion(90, 100)
	if !tight.IsActionable() {
		t.Fatalf("a 90%% yield over a hundred pairs was refused: %+v (width %f)",
			tight, tight.IntervalWidth())
	}
	wide := MemoryEfficacyReading{
		Scale: ProportionScale, Measured: true, Pairs: 40,
		Value: 0.9, LowerBound: 0.55, UpperBound: 0.99,
	}
	if wide.IsActionable() {
		t.Fatal("a reading spanning 44 points was allowed to drive a change")
	}

	small := MeasureProportion(9, 10)
	if small.IsActionable() {
		t.Fatal("ten pairs cleared the sample floor")
	}
	if (MemoryEfficacyReading{}).IsActionable() {
		t.Fatal("an unmeasured reading was actionable")
	}
	if (MemoryEfficacyReading{}).IntervalWidth() >= 0 {
		t.Fatal("an unmeasured reading reported a width")
	}
}

// TestIsActionable_AnUnboundedDeltaIsJudgedOnItsOwnScale.
//
// The bug this pins: the first version applied the 0.20 proportion bar to every
// reading, so a cost delta measured in micros -- interval hundreds of thousands
// wide by construction -- could never be actionable, and the cost half of
// MEM-066 would have silently reported nothing forever.
func TestIsActionable_AnUnboundedDeltaIsJudgedOnItsOwnScale(t *testing.T) {
	differences := make([]float64, 40)
	for index := range differences {
		differences[index] = -120000
		if index%2 == 0 {
			differences[index] = -80000
		}
	}
	saving := MeasureMeanDifference(differences)
	if saving.IntervalWidth() <= MaximumActionableIntervalWidth {
		t.Fatal("this fixture is not testing what it claims: the interval is narrow in absolute terms")
	}
	if !saving.IsActionable() {
		t.Fatalf("a consistent 100k-micro saving over forty pairs was refused: %+v", saving)
	}

	// A delta whose interval spans zero is not actionable however many pairs
	// support it: the sign of its point estimate is a rounding artefact.
	straddling := make([]float64, 40)
	for index := range straddling {
		straddling[index] = float64(index%2)*200000 - 100000
	}
	reading := MeasureMeanDifference(straddling)
	if reading.IsActionable() {
		t.Fatalf("a delta straddling zero was actionable: %+v", reading)
	}
	if reading.ExcludesNoEffect(0) {
		t.Fatal("a straddling interval claimed to exclude no-effect")
	}
}

// TestExcludesNoEffect_APreciseMeasurementOfNothingIsNotAResult.
func TestExcludesNoEffect_APreciseMeasurementOfNothingIsNotAResult(t *testing.T) {
	// A yield of exactly 50 % measured tightly: actionable as a reading, and it
	// excludes nothing if the question was "is it better than a coin".
	tight := MemoryEfficacyReading{
		Scale: ProportionScale, Measured: true, Pairs: 400,
		Value: 0.5, LowerBound: 0.45, UpperBound: 0.55,
	}
	if !tight.IsActionable() {
		t.Fatal("a tight reading over 400 pairs was refused")
	}
	if tight.ExcludesNoEffect(0.5) {
		t.Fatal("an interval containing the no-effect value claimed to exclude it")
	}
	if !tight.ExcludesNoEffect(0.9) {
		t.Fatal("an interval well below 0.9 did not exclude it")
	}
}

// TestMeasureMemoryEfficacyCohort_RefusesAMixedSlice.
//
// The caller that mixed two cohorts is the bug. Quietly regrouping here would
// let it keep believing it had one population, which is exactly the blending
// MEM-066's keying exists to prevent.
func TestMeasureMemoryEfficacyCohort_RefusesAMixedSlice(t *testing.T) {
	key := MemoryEfficacyCohortKey{ProjectionVersion: "v1", AdmittedUnder: MemoryAdmittedGated, Level: 2}
	foreign := comparablePair()
	foreign.AdmittedUnder = MemoryAdmittedPreGates
	if _, err := MeasureMemoryEfficacyCohort(key,
		[]MemoryEfficacyPair{comparablePair(), foreign}, 0, 0, nil); err == nil {
		t.Fatal("a pre-gates pair was measured inside the gated cohort")
	}

	otherLevel := comparablePair()
	otherLevel.Level = 3
	if _, err := MeasureMemoryEfficacyCohort(key,
		[]MemoryEfficacyPair{otherLevel}, 0, 0, nil); err == nil {
		t.Fatal("an L3 pair was measured inside the L2 cohort")
	}
}

// TestMeasureMemoryEfficacyCohort_VoidedPairsAreAccountedForAndNotCounted.
//
// A cohort whose pairs were nearly all voided must not be indistinguishable
// from a cohort that simply has few pairs: the first is a broken experiment and
// the second is a young one, and only the first needs somebody to look at it.
func TestMeasureMemoryEfficacyCohort_VoidedPairsAreAccountedForAndNotCounted(t *testing.T) {
	key := MemoryEfficacyCohortKey{ProjectionVersion: "v1", AdmittedUnder: MemoryAdmittedGated, Level: 2}
	pairs := make([]MemoryEfficacyPair, 0, 30)
	for index := 0; index < 30; index++ {
		pair := comparablePair()
		if index%3 == 0 {
			pair.Exposed.Rung = "rung-9"
		}
		pairs = append(pairs, pair)
	}
	report, err := MeasureMemoryEfficacyCohort(key, pairs, 0, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if report.Considered != 30 {
		t.Fatalf("considered = %d, want every pair accounted for", report.Considered)
	}
	if report.Voided != 10 || report.VoidedBy[EfficacyVoidRungChanged] != 10 {
		t.Fatalf("voided = %d by %v, want ten rung changes", report.Voided, report.VoidedBy)
	}
	if report.Yield.Pairs != 20 {
		t.Fatalf("yield measured over %d pairs, want the twenty comparable ones", report.Yield.Pairs)
	}
}

// TestMeasureMemoryEfficacyCohort_ARunThatNeverAcceptedHasNoAttemptsToAccept.
//
// Counting its zero would report the worst possible outcome as the best
// possible number, and it would do so in the direction that flatters memory.
func TestMeasureMemoryEfficacyCohort_ARunThatNeverAcceptedHasNoAttemptsToAccept(t *testing.T) {
	key := MemoryEfficacyCohortKey{ProjectionVersion: "v1", AdmittedUnder: MemoryAdmittedGated, Level: 2}
	pairs := make([]MemoryEfficacyPair, 0, 25)
	for index := 0; index < 25; index++ {
		pair := comparablePair()
		pair.Clean.AttemptsToAccept = 4
		pair.Exposed.AttemptsToAccept = 3
		if index < 5 {
			// Five exposed arms never accepted at all.
			pair.Exposed.Accepted = false
			pair.Exposed.AttemptsToAccept = 0
		}
		pairs = append(pairs, pair)
	}
	report, err := MeasureMemoryEfficacyCohort(key, pairs, 0, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if report.AttemptsToAcceptDelta.Pairs != 20 {
		t.Fatalf("the delta was measured over %d pairs, want the twenty where both arms accepted",
			report.AttemptsToAcceptDelta.Pairs)
	}
	if math.Abs(report.AttemptsToAcceptDelta.Value-(-1)) > 0.0001 {
		t.Fatalf("delta = %f, want exactly -1", report.AttemptsToAcceptDelta.Value)
	}
	// And the failures are still visible, in the yield.
	if report.Yield.Value >= 1 {
		t.Fatal("five non-accepting arms vanished from the yield")
	}
}

// TestMeasureHalfLife_TheMedianOfTheDeadIsNotTheHalfLifeOfTheCohort.
//
// If three of a hundred artifacts have gone stale, the median of those three
// is the half-life of the ones that died. Reporting it as the cohort's would
// describe a population that mostly survives as one that mostly rots.
func TestMeasureHalfLife_TheMedianOfTheDeadIsNotTheHalfLifeOfTheCohort(t *testing.T) {
	key := MemoryEfficacyCohortKey{ProjectionVersion: "v1", AdmittedUnder: MemoryAdmittedGated, Level: 2}
	report, err := MeasureMemoryEfficacyCohort(key, nil, 0, 100, []int64{10, 20, 30})
	if err != nil {
		t.Fatal(err)
	}
	if report.StalenessHalfLifeMicros.Measured {
		t.Fatal("three stale artifacts out of a hundred produced a half-life")
	}

	ages := make([]int64, 60)
	for index := range ages {
		ages[index] = int64(index) * 100
	}
	report, err = MeasureMemoryEfficacyCohort(key, nil, 0, 100, ages)
	if err != nil {
		t.Fatal(err)
	}
	if !report.StalenessHalfLifeMicros.Measured {
		t.Fatal("sixty of a hundred gone stale produced no half-life")
	}
	if report.StalenessHalfLifeMicros.Value != 5000 {
		t.Fatalf("half-life = %f, want the 50th of a hundred", report.StalenessHalfLifeMicros.Value)
	}
}

// TestMemoryEfficacyCohortReport_AYoungCohortActionsNothing.
//
// The correct early answer, and it has to be reachable: a report where nothing
// is actionable is a complete result, not a failure to produce one.
func TestMemoryEfficacyCohortReport_AYoungCohortActionsNothing(t *testing.T) {
	key := MemoryEfficacyCohortKey{ProjectionVersion: "v1", AdmittedUnder: MemoryAdmittedGated, Level: 2}
	report, err := MeasureMemoryEfficacyCohort(key,
		[]MemoryEfficacyPair{comparablePair(), comparablePair()}, 0, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if report.AnyActionable() {
		t.Fatal("two pairs justified acting on something")
	}
	if key.String() != "v1/gated/L2" {
		t.Fatalf("key rendered as %q", key.String())
	}
}
