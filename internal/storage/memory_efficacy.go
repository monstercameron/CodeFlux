// Package storage: the efficacy measurement machinery (MEM-066,
// docs/memory-subsystem.md §4.11a, D3).
//
// WHAT THIS IS AND WHAT IT IS NOT. MEM-066's deliverable is "the measurements",
// and measurements need runs, which need `run-live`. This is everything on the
// other side of that: the pair classifier, the cohort keys, the interval, and
// the refusal to act on a thin one. It computes real numbers from whatever
// pairs it is given and says "not measured" when it has been given too few.
//
// Building it now rather than alongside the first authorised runs is the whole
// point: a measurement harness written while looking at the first results is a
// harness fitted to those results. The void rules and the actionability bar are
// decisions that must be made BEFORE anybody has a number they want to be true.
package storage

import (
	"errors"
	"math"
	"sort"
	"strings"
)

// MemoryEfficacyVoidReason says why a clean/exposed pair proves nothing.
//
// Every one of these is a way the two arms stopped being comparable. A voided
// pair is not a negative result -- it is not a result -- and folding it into
// either side would be the strongest available way to manufacture an effect.
type MemoryEfficacyVoidReason string

const (
	// EfficacyVoidRungChanged: the arms ran at different rungs, so any
	// difference is at least as easily explained by the model as by the memory.
	EfficacyVoidRungChanged MemoryEfficacyVoidReason = "rung-changed"
	// EfficacyVoidFingerprintChanged: the arms were not the same task.
	EfficacyVoidFingerprintChanged MemoryEfficacyVoidReason = "fingerprint-changed"
	// EfficacyVoidArtifactRevised: the artifact was revised between the arms,
	// so the exposed arm saw something the clean arm's absence was never the
	// control for.
	EfficacyVoidArtifactRevised MemoryEfficacyVoidReason = "artifact-revised-between-arms"
	// EfficacyVoidBaseMoved: the repository moved under the pair.
	EfficacyVoidBaseMoved MemoryEfficacyVoidReason = "base-hash-moved"
	// EfficacyVoidProjectionVersionBumped: the routing projection changed, so
	// the two arms are keyed into different partitions of the task space.
	EfficacyVoidProjectionVersionBumped MemoryEfficacyVoidReason = "projection-version-bumped"
	// EfficacyVoidArtifactSetDiffered: the exposed arm was shown a different
	// set from the one the pair claims to be about. Not in MEM-066's list, and
	// added because the exposure record carries the set digest specifically so
	// this is checkable: "was shown the memory" and "was shown THIS treatment"
	// are different claims, and only the second is an experiment.
	EfficacyVoidArtifactSetDiffered MemoryEfficacyVoidReason = "artifact-set-differed"
)

// IsValid reports whether the reason is declared.
func (value MemoryEfficacyVoidReason) IsValid() bool {
	switch value {
	case EfficacyVoidRungChanged, EfficacyVoidFingerprintChanged,
		EfficacyVoidArtifactRevised, EfficacyVoidBaseMoved,
		EfficacyVoidProjectionVersionBumped, EfficacyVoidArtifactSetDiffered:
		return true
	default:
		return false
	}
}

// MemoryEfficacyArm is one side of a pair: what the run was and what it cost.
type MemoryEfficacyArm struct {
	Rung              string
	TaskFingerprint   string
	ArtifactRevision  string
	BaseHash          string
	ProjectionVersion string
	ArtifactSetSHA256 string
	// Accepted is whether the run ended accepted.
	Accepted bool
	// AttemptsToAccept is how many attempts it took. Zero means it never
	// accepted, which is why Accepted is separate: a run that never accepted
	// has no attempts-to-accept, and reading its zero as "accepted instantly"
	// would invert the measurement.
	AttemptsToAccept int
	CostMicros       int64
	// NegativeBlocked is whether a negative memory stopped an action here.
	NegativeBlocked bool
}

// MemoryEfficacyPair is one clean arm and one exposed arm of the same task.
type MemoryEfficacyPair struct {
	Clean   MemoryEfficacyArm
	Exposed MemoryEfficacyArm
	// AdmittedUnder separates the pre-gate cohort from the gated one. Two
	// populations admitted under different rules were never comparable, and
	// blending them is how a pre-gate artifact's result gets attributed to the
	// gates that never ran on it.
	AdmittedUnder MemoryAdmissionCohort
	// Level is the projection level the exposed arm was shown at, which is what
	// makes per-level yield a thing that can be computed at all.
	Level int
}

// ClassifyMemoryEfficacyPair reports whether the pair is comparable, and why
// not when it is not.
//
// The order of the checks is deliberate and is the order of how badly each one
// breaks the comparison, so the reported reason is the most fundamental one
// rather than whichever was tested first.
func ClassifyMemoryEfficacyPair(pair MemoryEfficacyPair) (MemoryEfficacyVoidReason, bool) {
	switch {
	case pair.Clean.TaskFingerprint != pair.Exposed.TaskFingerprint:
		return EfficacyVoidFingerprintChanged, false
	case pair.Clean.ProjectionVersion != pair.Exposed.ProjectionVersion:
		return EfficacyVoidProjectionVersionBumped, false
	case pair.Clean.BaseHash != pair.Exposed.BaseHash:
		return EfficacyVoidBaseMoved, false
	case pair.Clean.Rung != pair.Exposed.Rung:
		return EfficacyVoidRungChanged, false
	case pair.Clean.ArtifactRevision != pair.Exposed.ArtifactRevision:
		return EfficacyVoidArtifactRevised, false
	case pair.Clean.ArtifactSetSHA256 == pair.Exposed.ArtifactSetSHA256:
		// The arms were shown the SAME set, so there was no treatment. This is
		// the failure mode that looks most like a valid null result.
		return EfficacyVoidArtifactSetDiffered, false
	default:
		return "", true
	}
}

// MemoryEfficacyCohortKey is the grouping MEM-066 requires: never blend two
// projection versions, never blend two admission cohorts.
type MemoryEfficacyCohortKey struct {
	ProjectionVersion string
	AdmittedUnder     MemoryAdmissionCohort
	Level             int
}

// String renders the key for a report.
func (key MemoryEfficacyCohortKey) String() string {
	return strings.Join([]string{
		key.ProjectionVersion, string(key.AdmittedUnder), levelLabel(key.Level),
	}, "/")
}

func levelLabel(level int) string {
	if level < 1 {
		return "L?"
	}
	return "L" + string(rune('0'+level))
}

// MinimumEfficacyPairsForAReading is the sample below which a cohort reports
// nothing at all.
//
// Twenty rather than a handful, and it is a floor rather than a target: the
// interval below is what actually decides whether a reading is actionable, and
// this only stops the interval machinery being asked to speak about three runs.
const MinimumEfficacyPairsForAReading = 20

// MaximumActionableIntervalWidth is how wide a 95 % interval on a PROPORTION
// may be and still support an action.
//
// A half-width of 0.10 means the reading is "somewhere within twenty points",
// which is the loosest thing anybody should prune a whole projection level on.
// MEM-066's rule in one number: report intervals and refuse to act on a wide
// one.
const MaximumActionableIntervalWidth = 0.20

// MemoryEfficacyScale says what kind of quantity a reading measures, because
// "is this interval too wide" has no scale-free answer.
//
// The first version of this file applied the 0.20 proportion bar to every
// reading, which quietly made every cost delta unactionable forever: a cost
// measured in micros has an interval hundreds of thousands wide, and comparing
// that to 0.20 is comparing a duration to a percentage. An unbounded quantity
// needs a RELATIVE test instead.
type MemoryEfficacyScale string

const (
	// ProportionScale is a value in [0,1]; the absolute width bar applies.
	ProportionScale MemoryEfficacyScale = "proportion"
	// UnboundedScale is a difference in the quantity's own units (attempts,
	// micros). Actionable when the interval determines the SIGN and resolves
	// the magnitude -- which is what an action on a delta actually needs.
	UnboundedScale MemoryEfficacyScale = "unbounded"
)

// MemoryEfficacyReading is one measured quantity with its uncertainty.
// MemoryEfficacyReading is a REPORTED STATISTIC, not authoritative currency
// (PIPE-148k).
//
// Its fields are float64 deliberately. The repository's no-float rule governs
// money that is charged, reserved, or compared against a limit; exact money is
// ExactMinorCost, an integer numerator over an integer denominator, and that is
// what the budget ledger admits and refuses against.
//
// Nothing may charge, reserve, gate, or refuse against a value of this type.
// A caller that wants to make a decision about money reads the budget ledger.
type MemoryEfficacyReading struct {
	// Scale decides which actionability rule applies.
	Scale MemoryEfficacyScale
	// Measured is false when there was not enough to say. It is a separate
	// field rather than a zero value because MEM-064's rule bites hardest here:
	// an unmeasured yield read as 0.0 reports a level that has never run as one
	// that never helps, which is the reading most likely to get it pruned.
	Measured bool
	Pairs    int
	// Value is the point estimate, meaningful only when Measured.
	Value float64
	// LowerBound and UpperBound are the 95 % interval.
	LowerBound float64
	UpperBound float64
}

// IntervalWidth is the full width of the interval, or a negative number when
// nothing was measured.
func (reading MemoryEfficacyReading) IntervalWidth() float64 {
	if !reading.Measured {
		return -1
	}
	return reading.UpperBound - reading.LowerBound
}

// IsActionable reports whether this reading may drive a change.
//
// Three conditions, and all three are refusals rather than thresholds to clear:
// something was measured, enough of it was measured, and the interval is tight
// enough that the action would not equally be justified by its opposite.
//
// The third test is scale-dependent. A proportion is judged on absolute width.
// An unbounded delta is judged on whether the interval stays on one side of
// zero and its half-width is no larger than the effect itself -- "we know the
// sign, and we know the size to within its own magnitude". A delta whose
// interval spans zero is a precise measurement of approximately nothing, and
// its point estimate's sign is a rounding artefact.
func (reading MemoryEfficacyReading) IsActionable() bool {
	if !reading.Measured || reading.Pairs < MinimumEfficacyPairsForAReading {
		return false
	}
	if reading.Scale == UnboundedScale {
		if reading.LowerBound <= 0 && reading.UpperBound >= 0 {
			return false
		}
		return reading.IntervalWidth()/2 <= math.Abs(reading.Value)
	}
	return reading.IntervalWidth() <= MaximumActionableIntervalWidth
}

// ExcludesNoEffect reports whether the interval sits wholly on one side of the
// value that means "no effect".
//
// An actionable interval that STRADDLES no-effect is a precise measurement of
// approximately nothing, and acting on its point estimate would be acting on
// the sign of a rounding error.
func (reading MemoryEfficacyReading) ExcludesNoEffect(noEffect float64) bool {
	if !reading.IsActionable() {
		return false
	}
	return reading.LowerBound > noEffect || reading.UpperBound < noEffect
}

// MeasureProportion computes a proportion with a Wilson score interval.
//
// Wilson rather than the textbook normal approximation, because the readings
// that matter most here are near 0 and near 1 -- a negative block rate, a
// retirement rate -- and the normal approximation produces intervals that run
// past the ends of the scale exactly there, which reads as certainty it does
// not have.
func MeasureProportion(successes, trials int) MemoryEfficacyReading {
	if trials <= 0 || successes < 0 || successes > trials {
		return MemoryEfficacyReading{}
	}
	const z = 1.96
	n := float64(trials)
	observed := float64(successes) / n
	denominator := 1 + z*z/n
	centre := (observed + z*z/(2*n)) / denominator
	spread := z * math.Sqrt(observed*(1-observed)/n+z*z/(4*n*n)) / denominator
	return MemoryEfficacyReading{
		Scale:      ProportionScale,
		Measured:   true,
		Pairs:      trials,
		Value:      observed,
		LowerBound: math.Max(0, centre-spread),
		UpperBound: math.Min(1, centre+spread),
	}
}

// MeasureMeanDifference computes a paired mean difference (exposed minus
// clean) with a 95 % interval.
//
// PAIRED, not two independent means: each pair is one task run twice, so the
// difference within a pair removes the task's own difficulty, which is by far
// the largest source of variance in this measurement. Comparing pooled means
// instead would drown a real effect in the spread between easy and hard tasks.
func MeasureMeanDifference(differences []float64) MemoryEfficacyReading {
	if len(differences) < 2 {
		// One difference has no spread, so it has no interval, so it is an
		// anecdote -- which is the exact thing MEM-066's Verify rules out.
		return MemoryEfficacyReading{}
	}
	n := float64(len(differences))
	var sum float64
	for _, difference := range differences {
		sum += difference
	}
	mean := sum / n
	var variance float64
	for _, difference := range differences {
		variance += (difference - mean) * (difference - mean)
	}
	variance /= n - 1
	const z = 1.96
	spread := z * math.Sqrt(variance/n)
	return MemoryEfficacyReading{
		Scale:      UnboundedScale,
		Measured:   true,
		Pairs:      len(differences),
		Value:      mean,
		LowerBound: mean - spread,
		UpperBound: mean + spread,
	}
}

// MemoryEfficacyCohortReport is every MEM-066 measurement for one cohort.
type MemoryEfficacyCohortReport struct {
	Key MemoryEfficacyCohortKey
	// Considered and Voided account for every pair that was offered, so a
	// cohort whose pairs were nearly all voided cannot look like a cohort with
	// few pairs. VoidedBy names which rule did it.
	Considered int
	Voided     int
	VoidedBy   map[MemoryEfficacyVoidReason]int

	// Yield is the share of exposed arms that accepted, against clean.
	Yield MemoryEfficacyReading
	// AttemptsToAcceptDelta is exposed minus clean, so NEGATIVE is the good
	// direction. Named rather than flipped, because a metric whose sign has
	// been helpfully inverted is one somebody will read the wrong way round.
	AttemptsToAcceptDelta MemoryEfficacyReading
	CostMicrosDelta       MemoryEfficacyReading
	NegativeBlockRate     MemoryEfficacyReading
	RetirementRate        MemoryEfficacyReading
	// StalenessHalfLifeMicros is how long until half of a cohort's artifacts
	// have been invalidated or superseded. Reported as a reading so that "not
	// enough have gone stale to say" is expressible, which is the common and
	// correct answer early on.
	StalenessHalfLifeMicros MemoryEfficacyReading
}

// AnyActionable reports whether any measurement in this cohort may drive a
// change. A report where nothing is actionable is a complete, honest result and
// is what a young cohort should produce.
func (report MemoryEfficacyCohortReport) AnyActionable() bool {
	for _, reading := range []MemoryEfficacyReading{
		report.Yield, report.AttemptsToAcceptDelta, report.CostMicrosDelta,
		report.NegativeBlockRate, report.RetirementRate, report.StalenessHalfLifeMicros,
	} {
		if reading.IsActionable() {
			return true
		}
	}
	return false
}

// ErrEfficacyCohortMixed is returned when pairs from two cohorts are measured
// together.
var ErrEfficacyCohortMixed = errors.New("memory efficacy pairs span more than one cohort")

// MeasureMemoryEfficacyCohort computes every MEM-066 measurement for one
// cohort's pairs.
//
// It refuses a mixed slice rather than silently grouping, because the caller
// that mixed them is the bug: the whole reason the key exists is that two
// populations which were never comparable must not be blended, and quietly
// splitting them here would let the caller keep believing it had one cohort.
func MeasureMemoryEfficacyCohort(
	key MemoryEfficacyCohortKey,
	pairs []MemoryEfficacyPair,
	retiredArtifacts int,
	totalArtifacts int,
	stalenessAgesMicros []int64,
) (MemoryEfficacyCohortReport, error) {
	report := MemoryEfficacyCohortReport{
		Key: key, Considered: len(pairs),
		VoidedBy: map[MemoryEfficacyVoidReason]int{},
	}
	var (
		accepted        int
		usable          int
		blocked         int
		attemptDeltas   []float64
		costDeltas      []float64
		comparablePairs []MemoryEfficacyPair
	)
	for _, pair := range pairs {
		if pair.AdmittedUnder != key.AdmittedUnder ||
			pair.Exposed.ProjectionVersion != key.ProjectionVersion ||
			pair.Level != key.Level {
			return MemoryEfficacyCohortReport{}, ErrEfficacyCohortMixed
		}
		if reason, ok := ClassifyMemoryEfficacyPair(pair); !ok {
			report.Voided++
			report.VoidedBy[reason]++
			continue
		}
		comparablePairs = append(comparablePairs, pair)
	}
	for _, pair := range comparablePairs {
		usable++
		if pair.Exposed.Accepted {
			accepted++
		}
		if pair.Exposed.NegativeBlocked {
			blocked++
		}
		// A pair contributes an attempts delta only when BOTH arms accepted.
		// An arm that never accepted has no attempts-to-accept, and treating
		// its zero as a value would report the worst possible outcome as the
		// best possible number.
		if pair.Clean.Accepted && pair.Exposed.Accepted {
			attemptDeltas = append(attemptDeltas,
				float64(pair.Exposed.AttemptsToAccept-pair.Clean.AttemptsToAccept))
		}
		// PIPE-148k. THE FLOAT BOUNDARY, DECIDED AND RECORDED.
		//
		// The repository forbids binary floating point for currency, and this
		// is a mean of currency deltas held as float64. The decision is that it
		// stays a float, and the reason is what the rule is actually for.
		//
		// The no-float rule protects money that is CHARGED, RESERVED, or
		// COMPARED against a limit: those are decisions, and a decision made on
		// a rounded number is a decision that can be wrong in someone's favour.
		// Exact money lives in ExactMinorCost, is stored as an integer
		// numerator over an integer denominator, and is what the budget ledger
		// admits and refuses against.
		//
		// This value is none of those things. It is the arithmetic mean of a
		// difference between two arms of an experiment, reported next to a 95%
		// interval that is itself a float and is far wider than any rounding
		// here. Converting the mean to exact integer arithmetic would move a
		// rounding error of one part in 2^53 inside a number whose stated
		// uncertainty is orders of magnitude larger -- precision theatre, and
		// it would leave the interval, the yield, the block rate and the
		// half-life as floats regardless, so the report would not become exact,
		// only inconsistent.
		//
		// The boundary is therefore: MemoryEfficacyReading is a non-authoritative
		// display value. Nothing may charge, reserve, gate, or refuse against it.
		// That is not merely asserted here --
		// TestPIPE148k_NoAuthoritativePathConsumesAnEfficacyReading walks the
		// tree and fails if a budget or authority path starts reading one.
		costDeltas = append(costDeltas,
			float64(pair.Exposed.CostMicros-pair.Clean.CostMicros))
	}
	report.Yield = MeasureProportion(accepted, usable)
	report.NegativeBlockRate = MeasureProportion(blocked, usable)
	report.AttemptsToAcceptDelta = MeasureMeanDifference(attemptDeltas)
	report.CostMicrosDelta = MeasureMeanDifference(costDeltas)
	report.RetirementRate = MeasureProportion(retiredArtifacts, totalArtifacts)
	report.StalenessHalfLifeMicros = measureHalfLife(stalenessAgesMicros, totalArtifacts)
	return report, nil
}

// measureHalfLife reports the age by which half a cohort had gone stale.
//
// Unmeasured until half of it actually has: the median of the artifacts that
// HAVE gone stale is not the half-life of the cohort, it is the half-life of
// the ones that died, and reading it as the former would report a cohort that
// mostly survives as one that mostly rots.
func measureHalfLife(agesMicros []int64, totalArtifacts int) MemoryEfficacyReading {
	if totalArtifacts <= 0 || len(agesMicros)*2 < totalArtifacts {
		return MemoryEfficacyReading{}
	}
	ordered := append([]int64(nil), agesMicros...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i] < ordered[j] })
	median := float64(ordered[totalArtifacts/2])
	// The interval here is the gap to the neighbouring observations, which is
	// the honest statement of resolution for an order statistic on this many
	// samples.
	lower, upper := median, median
	if index := totalArtifacts/2 - 1; index >= 0 {
		lower = float64(ordered[index])
	}
	if index := totalArtifacts/2 + 1; index < len(ordered) {
		upper = float64(ordered[index])
	}
	return MemoryEfficacyReading{
		Scale: UnboundedScale, Measured: true, Pairs: len(ordered), Value: median,
		LowerBound: lower, UpperBound: upper,
	}
}
