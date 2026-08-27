package coordinator

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// PIPE-147u. The decision is only worth consuming if the numbers behind it are
// recomputable. These tests recompute them from the same retained artifacts the
// measurement was taken from, and hand-check three named reports so the
// automated tally is anchored to something a person read.

// retainedRejection is one `rejection:` line and the planning phase it came
// from, as the run report records them.
type retainedRejection struct {
	report string
	phase  string
	cause  string
}

// readRetainedRejections parses every retained run report under
// .artifacts/ladder.
//
// The parser is deliberately literal about the report's own shape: a TURN line
// carries `phase=<kind>`, and a rejection belongs to the most recent TURN above
// it. That is how a person reads the file, and a smarter parser would be able
// to disagree with the hand tally for reasons nobody could see.
func readRetainedRejections(t *testing.T) ([]retainedRejection, int) {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repository root: %v", err)
	}
	entries, err := os.ReadDir(filepath.Join(root, ".artifacts", "ladder"))
	if err != nil {
		return nil, 0
	}
	var rejections []retainedRejection
	reports := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(root, ".artifacts", "ladder", entry.Name(), "run-report.txt")
		body, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		reports++
		phase := ""
		for _, line := range strings.Split(string(body), "\n") {
			trimmed := strings.TrimSpace(line)
			if index := strings.Index(trimmed, "phase="); index >= 0 && strings.Contains(trimmed, "TURN ") {
				phase = trimmed[index+len("phase="):]
				if space := strings.IndexAny(phase, " \t"); space >= 0 {
					phase = phase[:space]
				}
			}
			marker := "rejection: "
			index := strings.Index(trimmed, marker)
			if index < 0 {
				continue
			}
			cause := strings.TrimSpace(trimmed[index+len(marker):])
			if cause == "" || cause == "-" {
				continue
			}
			rejections = append(rejections, retainedRejection{
				report: entry.Name(), phase: phase, cause: cause,
			})
		}
	}
	return rejections, reports
}

// TestPIPE147u_TheRecordedMeasurementStillMatchesTheRetainedReports recomputes
// every number in the decision table.
//
// It skips when the artifacts are absent, because .artifacts is disposable and
// gitignored; a test that fails on a clean checkout is a test people learn to
// ignore. When the artifacts ARE present -- which is the machine the
// measurement was taken on, and any machine that retains a ladder run -- an
// edited decision table that nobody re-measured fails here.
func TestPIPE147u_TheRecordedMeasurementStillMatchesTheRetainedReports(t *testing.T) {
	rejections, reports := readRetainedRejections(t)
	if reports == 0 {
		t.Skip("no retained run reports under .artifacts/ladder to re-measure against")
	}

	counts := map[string]int{}
	measuredWindow := false
	for _, rejection := range rejections {
		phase, class := classifyRetainedRejection(rejection.phase, rejection.cause)
		counts[phase+"/"+class]++
		if rejection.report == "20260820T202623Z-isolated-rung-15-1939434639" {
			measuredWindow = true
		}
	}
	if !measuredWindow {
		// The measurement is defined over the exact window it was taken on,
		// anchored by its own pathological run. Once that run rotates out of
		// retention the window on this machine is provably a different one,
		// and re-tallying it checks nothing about the recorded decision --
		// the same fact as reports == 0, arriving one run at a time.
		t.Skip("the measured window's anchor run is no longer retained, so the recorded measurement cannot be re-tallied")
	}

	if len(rejections) != retainedRejectionsMeasured {
		t.Fatalf("the retained window now holds %d rejection(s) across %d report(s), "+
			"but the recorded measurement is %d; re-run PIPE-147u rather than editing the constant",
			len(rejections), reports, retainedRejectionsMeasured)
	}

	total := 0
	for _, measurement := range validatorCostDecisions {
		key := measurement.Phase + "/" + measurement.Class
		if counts[key] != measurement.RetainedRejections {
			t.Fatalf("%s: recorded %d rejection(s), retained reports hold %d",
				key, measurement.RetainedRejections, counts[key])
		}
		total += measurement.RetainedRejections
	}
	if total != retainedRejectionsMeasured {
		t.Fatalf("the decision table sums to %d but the measurement is %d; a class is unaccounted for",
			total, retainedRejectionsMeasured)
	}
	// Nothing measured falls outside the table. A class that appeared and was
	// never given a decision would be a silent gap in the very audit that is
	// supposed to close gaps.
	for key, count := range counts {
		found := false
		for _, measurement := range validatorCostDecisions {
			if measurement.Phase+"/"+measurement.Class == key {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("%d retained rejection(s) classify as %q, which has no recorded decision", count, key)
		}
	}
}

// TestPIPE147u_ThreeReportsReconcileWithAHandRead is the anchor the ticket
// asks for: at least three run reports read by hand, with the exact counts
// written out here, so the automated tally cannot drift away from what the
// files actually say without failing.
func TestPIPE147u_ThreeReportsReconcileWithAHandRead(t *testing.T) {
	rejections, reports := readRetainedRejections(t)
	if reports == 0 {
		t.Skip("no retained run reports under .artifacts/ladder to reconcile against")
	}
	byReport := map[string][]retainedRejection{}
	for _, rejection := range rejections {
		byReport[rejection.report] = append(byReport[rejection.report], rejection)
	}

	// Hand-read on 2026-08-21 by grepping each file for its rejection lines and
	// counting them, which is the same thing a person does.
	//
	// The three are chosen to span the range rather than to be convenient: the
	// pathological run that carries half the window, an ordinary run with one
	// rejection, and a semantics rejection, which is the only phase other than
	// interface that produced any.
	for _, handRead := range []struct {
		report string
		count  int
		note   string
	}{
		{
			report: "20260820T202623Z-isolated-rung-15-1939434639", count: 18,
			note: "14 atomic repair target + 1 atomic repair field + 1 byte terminator + " +
				"1 literal grounding + 1 structural; nearly half the whole window, from one run",
		},
		{
			report: "20260813T172024Z-isolated-rung-14-1798574365", count: 1,
			note: "one interface rejection: an output invented an unspecified newline policy",
		},
		{
			report: "20260819T-mem-experiment-rung144", count: 1,
			note: "one semantics rejection: relation-listener-address role composition",
		},
	} {
		found, present := byReport[handRead.report]
		if !present && handRead.count != 0 {
			// The same fact as reports == 0, arriving one run at a time: the
			// retention window rotates, and a hand read over a run that has
			// left it proves nothing either way. The recorded decision
			// stands as history; only the cross-check is unavailable.
			t.Skipf("%s is no longer retained, so the hand read cannot be checked", handRead.report)
		}
		if len(found) != handRead.count {
			t.Fatalf("%s holds %d rejection(s), the hand read recorded %d (%s)",
				handRead.report, len(found), handRead.count, handRead.note)
		}
	}
}

// TestPIPE147u_TheConcentrationInOneRunIsRecorded is the finding that changes
// the answer, so it is asserted rather than left in a comment.
//
// Read as a raw total the window says prose-shape gates are a quarter of the
// cost. Read with the single pathological run set aside -- which is the read a
// person planning the NEXT run needs -- it says they are more than a third. A later
// edit that quietly drops the concentration would leave the weaker conclusion
// standing with no sign that a stronger one was ever measured.
func TestPIPE147u_TheConcentrationInOneRunIsRecorded(t *testing.T) {
	rejections, reports := readRetainedRejections(t)
	if reports == 0 {
		t.Skip("no retained run reports under .artifacts/ladder")
	}
	const pathological = "20260820T202623Z-isolated-rung-15-1939434639"

	outsideTotal, outsideProseShape := 0, 0
	insidePathological := 0
	for _, rejection := range rejections {
		if rejection.report == pathological {
			insidePathological++
			continue
		}
		outsideTotal++
		if _, class := classifyRetainedRejection(rejection.phase, rejection.cause); class == "prose-shape" {
			outsideProseShape++
		}
	}
	if insidePathological == 0 {
		// The pathological run has rotated out of retention, so the window
		// this tally is defined over no longer exists on this machine.
		t.Skipf("%s is no longer retained, so the concentration cannot be re-tallied", pathological)
	}
	if insidePathological != 18 {
		t.Fatalf("the pathological run holds %d rejection(s), the measurement recorded 18", insidePathological)
	}
	if outsideTotal != 19 || outsideProseShape != 7 {
		t.Fatalf("outside that run: %d rejection(s) of which %d prose-shape; the measurement recorded 19 and 8",
			outsideTotal, outsideProseShape)
	}
	// The recorded evidence has to state the concentration, or a reader of the
	// table alone draws the weaker conclusion.
	proseShape, found := validatorDecisionFor("interface", "prose-shape")
	if !found {
		t.Fatal("no prose-shape decision is recorded")
	}
	if !strings.Contains(proseShape.Evidence, "37%") {
		t.Fatalf("the prose-shape evidence does not state the rate outside the pathological run: %q",
			proseShape.Evidence)
	}
	repair, found := validatorDecisionFor("interface", "atomic-repair-target")
	if !found {
		t.Fatal("no atomic-repair-target decision is recorded")
	}
	if !strings.Contains(repair.Evidence, "ONE run") {
		t.Fatalf("the repair-target evidence does not state that it is one run's pathology: %q",
			repair.Evidence)
	}
}

// TestPIPE147u_ADecisionIsRecordedForEveryValidatorPhase. The ticket requires a
// decision even when the honest one is "insufficient data", because an absent
// row and a row saying "we did not measure this" are read very differently by
// whoever picks up PIPE-147v.
func TestPIPE147u_ADecisionIsRecordedForEveryValidatorPhase(t *testing.T) {
	for _, phase := range []string{"interface", "semantics", "architecture", "behavior", "verification"} {
		decisions := validatorDecisionsForPhase(phase)
		if len(decisions) == 0 {
			t.Fatalf("no decision recorded for the %s validator; PIPE-147u requires one even "+
				"when the honest answer is insufficient data", phase)
		}
		for _, decision := range decisions {
			if strings.TrimSpace(decision.Evidence) == "" {
				t.Fatalf("%s/%s carries a decision with no evidence", decision.Phase, decision.Class)
			}
			switch decision.Decision {
			case validatorKeep, validatorDemote, validatorAutoFix,
				validatorInsufficientData, validatorNotAValidator:
			default:
				t.Fatalf("%s/%s carries unknown decision %q", decision.Phase, decision.Class, decision.Decision)
			}
		}
	}
}

// TestPIPE147u_AnUnmeasuredPhaseIsNotDemotedByAnalogy is the guard the whole
// spike exists to provide. Extending the interface finding to a validator
// nobody measured is precisely the reasoning the ticket was written to
// prevent, and it is the reasoning that is easiest to slip into.
func TestPIPE147u_AnUnmeasuredPhaseIsNotDemotedByAnalogy(t *testing.T) {
	for _, phase := range []string{"architecture", "behavior", "verification"} {
		for _, decision := range validatorDecisionsForPhase(phase) {
			if decision.RetainedRejections != 0 {
				t.Fatalf("%s now has %d measured rejection(s); re-run the audit rather than "+
					"leaving it recorded as unmeasured", phase, decision.RetainedRejections)
			}
			if decision.Decision == validatorDemote || decision.Decision == validatorAutoFix {
				t.Fatalf("%s/%s was demoted with zero measured rejections; that is the analogy "+
					"PIPE-147u exists to refuse", decision.Phase, decision.Class)
			}
		}
	}
}

// TestPIPE147u_TheLargestMeasuredCostIsNotSilentlyDropped. The biggest single
// cost in the retained window is not a validator at all, and a table that only
// listed validators would report a comfortable result by omission.
func TestPIPE147u_TheLargestMeasuredCostIsNotSilentlyDropped(t *testing.T) {
	largest := validatorClassMeasurement{}
	for _, measurement := range validatorCostDecisions {
		if measurement.RetainedRejections > largest.RetainedRejections {
			largest = measurement
		}
	}
	if largest.Decision != validatorNotAValidator {
		t.Fatalf("the largest measured cost is %s/%s (%d) with decision %q; the audit's own "+
			"finding was that it is a repair-routing defect, not a validator",
			largest.Phase, largest.Class, largest.RetainedRejections, largest.Decision)
	}
	if !strings.Contains(largest.Evidence, "PIPE-145") && !strings.Contains(largest.Evidence, "PIPE-146") {
		t.Fatal("the largest measured cost does not name the lane that owns it, so nobody is routed to it")
	}
	summary := summarizeValidatorCostDecisions()
	if len(summary) != len(validatorCostDecisions) {
		t.Fatalf("summary lost rows: %d of %d", len(summary), len(validatorCostDecisions))
	}
	if !strings.Contains(summary[0], "atomic-repair-target") {
		t.Fatalf("the summary does not lead with the largest cost: %q", summary[0])
	}
}
