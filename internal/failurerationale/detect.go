package failurerationale

import (
	"sort"
	"strconv"
	"strings"
)

// PIPE-170b: the pattern detector. ANALYSIS, NEVER INTERVENTION.
//
// Nothing in this file decides anything about a run. It reads rationale
// records and reports the shapes it finds, because the breaker machinery that
// might one day consume a finding is a separate, deliberate decision and
// wiring it here would make every future tuning of these thresholds a change
// to how runs behave.

const (
	// CycleDetectionWindow bounds how many of the most recent signatures the
	// alternation pass examines.
	//
	// BOUNDED BECAUSE AGENTS.MD FORBIDS AN UNBOUNDED PASS, and sized from the
	// evidence: the longest loop this campaign recorded is rung 6's, whose
	// obligations span attempts 29 to 213, and whose repeating unit is two to
	// three signatures. Sixty-four holds twenty repeats of the widest cycle
	// this detector looks for, which is far past the point where a reader has
	// already been convinced.
	//
	// NOT REGISTERED IN THE PIPE-167a TABLE, and that is a judgement rather
	// than an omission. That registry governs RETRY bounds -- counts of how
	// often an operation may be repeated -- and it has already ruled on this
	// exact shape: maximumRetrievalMeasurementWindow is carried in
	// retryBoundScanExemptions with the reason "the size of the measurement
	// window recall statistics are computed over, not a count of attempts",
	// and maximumFindingsPerRound with "a batch size, not a count of rounds".
	// This is the same shape again: it bounds how much history one analysis
	// reads, and nothing retries when it is reached. Registering it beside a
	// table of ceilings on repetition would invite precisely the misreading
	// that registry's own floor-versus-ceiling note exists to prevent. The
	// mechanical half of the same conclusion: the 167a scan covers only
	// internal/{agent,coordinator,providers,storage,codexmodel}, so a
	// constant declared here cannot be registered at all without widening
	// that scan -- see the handoff note for the operator's decision.
	CycleDetectionWindow = 64

	// MaximumCyclePeriod is the widest repeating unit the alternation pass
	// looks for. PIPE-151br's observed evasion was period 2 -- an
	// alternating pair, deliberately chosen to defeat a consecutive-streak
	// breaker. Eight leaves room for a wider evasion without turning the
	// pass into a search for coincidences: at period eight a "cycle" over a
	// window of sixty-four is three repeats, which is near the point where
	// repetition and noise stop being distinguishable.
	MaximumCyclePeriod = 8

	// MinimumCycleRepeats is how many times a unit must repeat before it is
	// a cycle rather than a coincidence. Three, matching the identical-
	// rejection breaker's own threshold: two occurrences is a pair, and the
	// campaign already settled that the third is what makes it a pattern.
	MinimumCycleRepeats = 3

	// MinimumIdenticalRecurrence is how many occurrences of one signature
	// make a recurrence. Three, the same settled threshold, and the reason
	// rung 6's eight identical planning rejections are reported rather than
	// tolerated.
	MinimumIdenticalRecurrence = 3

	// MinimumChurnAttempts is how many distinct attempts one failure class
	// must dominate before it is churn rather than a bad patch.
	//
	// Five, from the catalogued signature this detection exists to name: the
	// AUDIT009f2 and AUDIT020 transcripts both loop past fifteen attempts on
	// one class. Five is well inside that and well outside the two or three
	// attempts a genuinely converging run spends on a single obstacle.
	MinimumChurnAttempts = 5

	// ChurnDominanceNumerator and ChurnDominanceDenominator express the
	// share of an attempt span one class must hold to count as dominating.
	// Two thirds, kept as integer arithmetic so the threshold cannot drift
	// with floating point and so a reader can check the comparison by eye.
	ChurnDominanceNumerator   = 2
	ChurnDominanceDenominator = 3
)

// PatternKind names one detection. Closed.
type PatternKind string

const (
	// PatternIdenticalRecurrence is one signature repeating within a scope.
	PatternIdenticalRecurrence PatternKind = "identical-recurrence"
	// PatternAlternation is a small cycle of signatures repeating -- the
	// PIPE-151br evasion, detected rather than remembered.
	PatternAlternation PatternKind = "alternation"
	// PatternCategoryChurn is one failure class dominating an attempt span.
	PatternCategoryChurn PatternKind = "category-churn"
	// PatternSilenceAfterCap is a hard gate still failing while the ask that
	// should be teaching it has gone quiet -- the K7 shape, as a runtime
	// detection rather than a registry note.
	PatternSilenceAfterCap PatternKind = "silence-after-cap"
)

// Scope names where a recurrence was counted. A signature repeating inside
// one attempt and the same signature repeating across a whole run are
// different facts, and collapsing them would hide the difference between a
// model that cannot answer once and a run that cannot move.
type Scope string

const (
	// ScopeAttempt counts within a single attempt.
	ScopeAttempt Scope = "attempt"
	// ScopeRun counts across the whole run.
	ScopeRun Scope = "run"
)

// Finding is one detected pattern. Typed, never prose.
type Finding struct {
	Kind PatternKind `json:"kind"`
	// Signatures are the normalized signatures the pattern is made of: one
	// for a recurrence, the repeating unit in order for an alternation.
	Signatures []string `json:"signatures,omitempty"`
	// Class is the dominating failure class, for the detections that have
	// one.
	Class FailureClass `json:"failure_class,omitempty"`
	Scope Scope        `json:"scope,omitempty"`
	// Judge is the gate or phase the pattern belongs to, when it belongs to
	// one.
	Judge string `json:"judge,omitempty"`
	// FirstAttempt and LastAttempt bound the span the pattern occupies.
	FirstAttempt uint64 `json:"first_attempt"`
	LastAttempt  uint64 `json:"last_attempt"`
	// Count is the occurrence count for a recurrence, the number of repeats
	// for a cycle, or the number of attempts for churn and silence.
	Count int `json:"count"`
	// Refs are row handles into the evidence, bounded so one finding cannot
	// carry a whole run.
	Refs []string `json:"refs,omitempty"`
	// Detail states in one sentence what was found, for a reader who has not
	// memorised the kinds.
	Detail string `json:"detail,omitempty"`
}

// maximumFindingRefs bounds how many row handles one finding carries. Eight
// is enough to reach the evidence from several points in the span without a
// finding over two hundred attempts rendering as a wall of handles.
const maximumFindingRefs = 8

// Detect runs every detection over one run's rationale records.
//
// Records are expected in the order the run produced them; the alternation
// pass depends on that order and the others do not.
func Detect(records []Record) []Finding {
	var findings []Finding
	findings = append(findings, detectIdenticalRecurrence(records)...)
	findings = append(findings, detectAlternation(records)...)
	findings = append(findings, detectCategoryChurn(records)...)
	sort.SliceStable(findings, func(i, j int) bool {
		if findings[i].Kind != findings[j].Kind {
			return findings[i].Kind < findings[j].Kind
		}
		return findings[i].Count > findings[j].Count
	})
	return findings
}

// detectIdenticalRecurrence finds one signature repeating.
//
// Counted per normalized text rather than per consecutive streak, which is
// the PIPE-151bo correction: a streak counter is defeated by anything that
// interleaves, and the whole reason 151br's alternating pair went unnoticed
// for ten provider turns.
func detectIdenticalRecurrence(records []Record) []Finding {
	type bucket struct {
		count        int
		first, last  uint64
		refs         []string
		judge        string
		class        FailureClass
		sawTwoJudges bool
	}
	buckets := map[string]*bucket{}
	order := []string{}
	for _, record := range records {
		if record.Signature == "" {
			continue
		}
		existing, present := buckets[record.Signature]
		if !present {
			existing = &bucket{first: record.Attempt, judge: record.Judge, class: record.FailureClass}
			buckets[record.Signature] = existing
			order = append(order, record.Signature)
		}
		if existing.judge != record.Judge {
			existing.sawTwoJudges = true
		}
		existing.count++
		existing.last = record.Attempt
		if record.Attempt < existing.first {
			existing.first = record.Attempt
		}
		if len(existing.refs) < maximumFindingRefs {
			existing.refs = append(existing.refs, record.SubjectRef)
		}
	}
	var findings []Finding
	for _, signature := range order {
		found := buckets[signature]
		if found.count < MinimumIdenticalRecurrence {
			continue
		}
		judge := found.judge
		if found.sawTwoJudges {
			judge = ""
		}
		findings = append(findings, Finding{
			Kind:         PatternIdenticalRecurrence,
			Signatures:   []string{signature},
			Class:        found.class,
			Scope:        ScopeRun,
			Judge:        judge,
			FirstAttempt: found.first,
			LastAttempt:  found.last,
			Count:        found.count,
			Refs:         found.refs,
			Detail: "the same failure was judged " + strconv.Itoa(found.count) +
				" times without its text changing",
		})
	}
	return findings
}

// detectAlternation finds a small cycle of signatures repeating.
//
// NEW MACHINERY, NOT A REDISCOVERY. The existing answer to PIPE-151br was to
// stop counting streaks and count per normalized text instead, which defeats
// an alternating pair by ignoring order entirely. That fixed the breaker and
// left the shape itself invisible: a run cycling A,B,A,B and a run producing
// A and B in equal numbers for unrelated reasons look identical to a tally.
// Detecting the cycle says which one happened.
//
// The pass is bounded twice over: it reads at most CycleDetectionWindow of
// the most recent signatures, and looks for units no wider than
// MaximumCyclePeriod.
func detectAlternation(records []Record) []Finding {
	signatures := make([]string, 0, len(records))
	attempts := make([]uint64, 0, len(records))
	refs := make([]string, 0, len(records))
	for _, record := range records {
		if record.Signature == "" {
			continue
		}
		signatures = append(signatures, record.Signature)
		attempts = append(attempts, record.Attempt)
		refs = append(refs, record.SubjectRef)
	}
	if len(signatures) > CycleDetectionWindow {
		cut := len(signatures) - CycleDetectionWindow
		signatures = signatures[cut:]
		attempts = attempts[cut:]
		refs = refs[cut:]
	}
	// The shortest period is preferred: A,B,A,B is a period-2 cycle, and
	// reporting it as period 4 would be true and useless.
	for period := 2; period <= MaximumCyclePeriod; period++ {
		need := period * MinimumCycleRepeats
		if need > len(signatures) {
			break
		}
		unit := signatures[len(signatures)-period:]
		if distinctCount(unit) < 2 {
			// Every element the same is identical recurrence, which the
			// other pass already reports. Naming it alternation as well
			// would double-count one fact.
			continue
		}
		repeats := countTrailingRepeats(signatures, unit)
		if repeats < MinimumCycleRepeats {
			continue
		}
		span := repeats * period
		start := len(signatures) - span
		return []Finding{{
			Kind:         PatternAlternation,
			Signatures:   append([]string(nil), unit...),
			Scope:        ScopeRun,
			FirstAttempt: attempts[start],
			LastAttempt:  attempts[len(attempts)-1],
			Count:        repeats,
			Refs:         boundRefs(refs[start:]),
			Detail: "a cycle of " + strconv.Itoa(period) + " distinct failures repeated " +
				strconv.Itoa(repeats) + " times; a consecutive-streak breaker cannot see this",
		}}
	}
	return nil
}

// countTrailingRepeats reports how many times unit repeats at the end of the
// sequence, the unit itself counting as the first repeat.
func countTrailingRepeats(sequence, unit []string) int {
	period := len(unit)
	if period == 0 {
		return 0
	}
	repeats := 0
	for offset := len(sequence); offset-period >= 0; offset -= period {
		if !equalStrings(sequence[offset-period:offset], unit) {
			break
		}
		repeats++
	}
	return repeats
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func distinctCount(values []string) int {
	seen := map[string]struct{}{}
	for _, value := range values {
		seen[value] = struct{}{}
	}
	return len(seen)
}

func boundRefs(refs []string) []string {
	if len(refs) <= maximumFindingRefs {
		return append([]string(nil), refs...)
	}
	return append([]string(nil), refs[:maximumFindingRefs]...)
}

// detectCategoryChurn finds one failure class dominating an attempt span.
//
// This is the AUDIT009f2 and AUDIT020 signature: a run that keeps working,
// keeps failing the same KIND of check, and never converges. It is
// deliberately measured over distinct attempts rather than over records,
// because a stage that reports the same class three times inside one attempt
// is one obstacle, not a loop.
func detectCategoryChurn(records []Record) []Finding {
	attemptsByClass := map[FailureClass]map[uint64]struct{}{}
	refsByClass := map[FailureClass][]string{}
	allAttempts := map[uint64]struct{}{}
	for _, record := range records {
		if record.FailureClass == "" {
			continue
		}
		allAttempts[record.Attempt] = struct{}{}
		if attemptsByClass[record.FailureClass] == nil {
			attemptsByClass[record.FailureClass] = map[uint64]struct{}{}
		}
		attemptsByClass[record.FailureClass][record.Attempt] = struct{}{}
		if len(refsByClass[record.FailureClass]) < maximumFindingRefs {
			refsByClass[record.FailureClass] = append(refsByClass[record.FailureClass], record.SubjectRef)
		}
	}
	if len(allAttempts) == 0 {
		return nil
	}
	classes := make([]FailureClass, 0, len(attemptsByClass))
	for class := range attemptsByClass {
		classes = append(classes, class)
	}
	sort.Slice(classes, func(i, j int) bool { return classes[i] < classes[j] })

	var findings []Finding
	for _, class := range classes {
		touched := attemptsByClass[class]
		if len(touched) < MinimumChurnAttempts {
			continue
		}
		if len(touched)*ChurnDominanceDenominator < len(allAttempts)*ChurnDominanceNumerator {
			continue
		}
		first, last := spanOf(touched)
		findings = append(findings, Finding{
			Kind:         PatternCategoryChurn,
			Class:        class,
			Scope:        ScopeRun,
			FirstAttempt: first,
			LastAttempt:  last,
			Count:        len(touched),
			Refs:         refsByClass[class],
			Detail: string(class) + " failed in " + strconv.Itoa(len(touched)) + " of " +
				strconv.Itoa(len(allAttempts)) + " attempts that judged anything",
		})
	}
	return findings
}

func spanOf(attempts map[uint64]struct{}) (uint64, uint64) {
	first, last := ^uint64(0), uint64(0)
	for attempt := range attempts {
		if attempt < first {
			first = attempt
		}
		if attempt > last {
			last = attempt
		}
	}
	if first == ^uint64(0) {
		first = 0
	}
	return first, last
}

// AskSilence is one gate that kept failing after its ask stopped speaking.
type AskSilence struct {
	// Judge is the stage that kept failing.
	Judge string `json:"judge"`
	// Category is the ask family the stage belongs to, matched by name.
	Category string `json:"category"`
	// Pattern is the PIPE-167a AskCapPattern for that family: a teaching-cap
	// may legally stop teaching, a debt-cap going quiet IS the K7 defect.
	Pattern string `json:"ask_cap_pattern"`
	// LastAskAttempt is the last attempt that raised an obligation.
	LastAskAttempt uint64 `json:"last_ask_attempt"`
	// SilentFailures counts attempts where the gate failed and nothing asked.
	SilentFailures int      `json:"silent_failures"`
	FirstSilent    uint64   `json:"first_silent_attempt"`
	LastSilent     uint64   `json:"last_silent_attempt"`
	Refs           []string `json:"refs,omitempty"`
}

// askCategories maps a stage name to its ask family and the PIPE-167a
// AskCapPattern of that family.
//
// MATCHED BY NAME, NOT BY STAGE NUMBER, because stage numbers have been
// renumbered at least once (migration 000082 widened the column for exactly
// that) and a detector keyed on them would silently stop matching. The
// Pattern values mirror internal/pipeline/retry_bounds_table.go, where lane
// B's K7 cross-check established that only case and coverage are teaching-
// caps; property, fuzz and mutation remain debt-caps, and a debt-cap going
// quiet in front of a still-failing hard gate is the defect itself.
var askCategories = []struct {
	NameContains string
	Category     string
	Pattern      string
}{
	{"case", "case", "teaching-cap"},
	{"coverage", "coverage", "teaching-cap"},
	{"property", "property", "debt-cap"},
	{"fuzz", "fuzz", "debt-cap"},
	{"mutation", "mutation", "debt-cap"},
}

// AskCategoryFor reports the ask family a stage belongs to, if any.
func AskCategoryFor(stageName string) (category, pattern string, found bool) {
	lowered := strings.ToLower(stageName)
	for _, candidate := range askCategories {
		if strings.Contains(lowered, candidate.NameContains) {
			return candidate.Category, candidate.Pattern, true
		}
	}
	return "", "", false
}
