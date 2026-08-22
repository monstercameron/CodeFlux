package pipeline

import "fmt"

// PIPE-035. The fault-injection stage (57) covers a full disk, a timeout, a
// partition, and a failing dependency, each required to produce a REPORTED
// failure -- not merely a non-nil error, but an explicit post-condition
// showing the surrounding state is intact -- rather than corruption.
//
// AUDIT-027 found the declared fault vocabulary consulted by no production
// boundary at all, so a passing fault test proved nothing about the system
// it described. Two of AUDIT-027's six named boundaries are real: the
// SQLite transaction/event-append boundary (internal/storage) and the
// mediated command boundary (internal/executor). This stage's evidence is
// built against exactly those two rather than a third fake seam invented
// where a real one already exists:
//
//   - full disk runs at internal/storage's FaultPointDiskFullOnEventAppend,
//     proven in internal/storage/pipe035_fault_injection_test.go, with the
//     post-condition that the idempotency key the faulted attempt used
//     resolves to no row (no half-written event) and that a subsequent
//     append under a fresh key still succeeds (no lost prior state).
//   - timeout runs at internal/storage's FaultPointDatabaseBusyTimeout,
//     proven in the same file, with the post-condition that a transaction
//     started immediately afterward succeeds normally (no orphaned lock
//     left on the connection the faulted attempt touched).
//   - failing dependency runs at internal/executor's
//     FaultPointBeforeCommandStart, proven in
//     internal/executor/pipe035_fault_injection_test.go, with the
//     post-condition that the file the dependency would have written was
//     never created (no torn file, because the fault fires before the
//     process exists to write one). The same file also proves, at
//     FaultPointAfterCommandStart, the corruption case this ticket's
//     design notes call out by name: a dependency that writes directly to
//     the worktree and is killed mid-write CAN leave a torn file, and that
//     scenario's own assertions fail loudly and name the file, rather than
//     silently agreeing the fault was "reported" and stopping there.
//   - partition has no wired production boundary at all: provider
//     streaming and browser transport remain unwired per AUDIT-027, and
//     this host has no honest way to sever a real socket from inside a
//     test process (platform note: Windows ARM64). It is recorded as
//     Simulated in its own FaultScenarioResult rather than silently
//     counted as the same kind of evidence as the other three.
//
// EvaluateFaultInjection itself is pure, mirroring VerifySecurityAgainstThreatModel
// (pipe037_security_verification.go): it takes an already-assembled
// FaultInjectionReport and decides satisfied/failed from it, touching no
// worktree file and calling no exec.Command. Assembling that report against
// a real run -- running the four scenarios above and recording their
// results -- is AgentExecution.Run's job (agent_execution.go), which this
// lane does not own; see this stage's Checks.Unestablished entry.

// FaultScenarioName identifies one of the four faults this stage covers.
type FaultScenarioName string

const (
	FaultScenarioFullDisk          FaultScenarioName = "full-disk"
	FaultScenarioTimeout           FaultScenarioName = "timeout"
	FaultScenarioPartition         FaultScenarioName = "partition"
	FaultScenarioFailingDependency FaultScenarioName = "failing-dependency"
)

// faultScenarioOrder is the order EvaluateFaultInjection reports scenarios
// in and the order MissingFaultScenarios reports a gap in, so two calls
// over the same set of names produce byte-identical output.
var faultScenarioOrder = []FaultScenarioName{
	FaultScenarioFullDisk, FaultScenarioTimeout,
	FaultScenarioPartition, FaultScenarioFailingDependency,
}

// FaultScenarioResult is what one fault scenario established.
type FaultScenarioResult struct {
	Scenario FaultScenarioName
	// Reported is true when the injected fault surfaced as a returned
	// error, or an equivalent explicit failure outcome, on the real call
	// path -- rather than being swallowed or silently treated as success.
	Reported bool
	// StateIntact is true when the explicit post-condition this scenario
	// names held: no torn file, no half-written row, no orphaned lock, no
	// lost prior state. This is the assertion the ticket's design notes
	// call "the whole assertion" -- a reported error alone never sets it.
	StateIntact bool
	// PostCondition names, in a sentence, exactly what "not corrupted"
	// meant for this scenario and what was checked to establish it.
	PostCondition string
	// Simulated is true when the fault could only be armed against a fake
	// seam because no production boundary reaches this scenario yet. A
	// simulated result never counts as production coverage.
	Simulated bool
	// Detail carries the underlying error or explanation for a reader.
	Detail string
}

// Sound reports whether this scenario satisfies PIPE-035's gate: reported,
// and not corrupted. A scenario that reported but left state torn FAILS
// this even though an error came back, which is exactly the case this
// ticket's design notes warn is easiest to skip.
func (result FaultScenarioResult) Sound() bool {
	return result.Reported && result.StateIntact
}

// FaultInjectionReport is every scenario PIPE-035 ran, assembled by a
// caller against real boundaries (or, for partition, a documented fake
// seam) and handed to EvaluateFaultInjection to decide.
type FaultInjectionReport struct {
	Scenarios []FaultScenarioResult
}

// MissingFaultScenarios names every one of the four required scenarios this
// report does not carry, so an incomplete report is distinguishable from a
// report whose scenarios all happen to be unsound.
func (report FaultInjectionReport) MissingFaultScenarios() []FaultScenarioName {
	present := make(map[FaultScenarioName]bool, len(report.Scenarios))
	for _, scenario := range report.Scenarios {
		present[scenario.Scenario] = true
	}
	var missing []FaultScenarioName
	for _, name := range faultScenarioOrder {
		if !present[name] {
			missing = append(missing, name)
		}
	}
	return missing
}

// AllSound reports whether every one of the four required scenarios is
// present and each reported its fault without corruption.
func (report FaultInjectionReport) AllSound() bool {
	if len(report.MissingFaultScenarios()) > 0 {
		return false
	}
	for _, scenario := range report.Scenarios {
		if !scenario.Sound() {
			return false
		}
	}
	return true
}

// CorruptionFindings names every scenario that produced corruption instead
// of a clean reported failure, and what was corrupted, so a failed stage
// names the defect rather than only reporting "failed".
func (report FaultInjectionReport) CorruptionFindings() []string {
	var findings []string
	for _, scenario := range report.Scenarios {
		switch {
		case scenario.Reported && !scenario.StateIntact:
			findings = append(findings, fmt.Sprintf(
				"%s: fault was reported but state was not intact -- %s",
				scenario.Scenario, scenario.PostCondition))
		case !scenario.Reported:
			findings = append(findings, fmt.Sprintf(
				"%s: no reported failure -- %s", scenario.Scenario, scenario.Detail))
		}
	}
	return findings
}

// SimulatedScenarios names every scenario whose fault could only be armed
// against a fake seam, so a reader of the report does not mistake it for
// production coverage.
func (report FaultInjectionReport) SimulatedScenarios() []string {
	var names []string
	for _, scenario := range report.Scenarios {
		if scenario.Simulated {
			names = append(names, string(scenario.Scenario))
		}
	}
	return names
}

// EvaluateFaultInjection decides StageFaultInjection's outcome from an
// already-assembled report (PIPE-035's real performer; see this file's own
// doc comment for what assembling that report still requires).
//
// It never records StateSatisfied for a report missing one of the four
// required scenarios, and it never records StateSatisfied for a scenario
// that reported without holding its own post-condition -- an injected fault
// that returns a clean error while leaving a torn file behind is exactly
// the failure this stage exists to catch, not to paper over.
func EvaluateFaultInjection(report FaultInjectionReport) (State, string) {
	if missing := report.MissingFaultScenarios(); len(missing) > 0 {
		return StateFailed, fmt.Sprintf(
			"fault-injection is missing required scenarios: %v", missing)
	}
	if findings := report.CorruptionFindings(); len(findings) > 0 {
		return StateFailed, fmt.Sprintf(
			"fault-injection found unsound scenarios: %v", findings)
	}
	if simulated := report.SimulatedScenarios(); len(simulated) > 0 {
		return StateSatisfied, fmt.Sprintf(
			"every scenario reported its fault without corruption; %v "+
				"reached only a simulated seam, not a production boundary",
			simulated)
	}
	return StateSatisfied,
		"every scenario reported its fault without corruption, against a real production boundary"
}
