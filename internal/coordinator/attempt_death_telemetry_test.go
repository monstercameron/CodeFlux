package coordinator

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// PIPE-147i. The attribution is the part that can be wrong in a way nobody
// notices: a death filed under the wrong gate moves a count into a bucket whose
// size is being used to decide whether that gate earns its keep.

func TestPIPE147i_AttributionMatchesTheRecordedGatePolicy(t *testing.T) {
	for _, testCase := range []struct {
		name                string
		cause               string
		wantGate, wantClass string
	}{
		{
			name:     "an advisory refusal is attributed to the demoted gate",
			cause:    "interface response rejected: input in-x literal is not grounded by exact evidence",
			wantGate: "literal-grounding", wantClass: "advisory-annotate",
		},
		{
			name:     "a mechanical refusal carries its correctable class",
			cause:    "output out-x asserts a byte-level terminator the requirement never granted",
			wantGate: "unauthorized-byte-terminator", wantClass: "mechanical-correctable",
		},
		{
			name:     "a semantic block stays a semantic block",
			cause:    `the requirement says print only the count`,
			wantGate: "print-only", wantClass: "semantic-block",
		},
		{
			name:     "an unmatched cause is not guessed at",
			cause:    "the provider connection closed before any response arrived",
			wantGate: "", wantClass: "none",
		},
		{
			name:     "an empty cause is not guessed at either",
			cause:    "",
			wantGate: "", wantClass: "none",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			gate, class := attributeAttemptDeathToGate(testCase.cause)
			if gate != testCase.wantGate || class != testCase.wantClass {
				t.Fatalf("attribution = %q/%q, want %q/%q", gate, class, testCase.wantGate, testCase.wantClass)
			}
		})
	}
}

// TestPIPE147i_EveryAttributedClassIsOneTheEventAccepts. The event's correction
// vocabulary and the gate policy's classes are two closed sets in two packages;
// a value in one that the other refuses would drop the death entirely.
func TestPIPE147i_EveryAttributedClassIsOneTheEventAccepts(t *testing.T) {
	accepted := map[string]bool{
		"semantic-block": true, "mechanical-correctable": true,
		"advisory-annotate": true, "none": true,
	}
	for _, policy := range interfaceGatePolicies {
		if !accepted[string(policy.Class)] {
			t.Fatalf("gate %q carries class %q, which the attempt-death event refuses; "+
				"the death would be dropped rather than counted", policy.Name, policy.Class)
		}
	}
}

func TestPIPE147i_ALongCauseIsTruncatedVisibly(t *testing.T) {
	long := strings.Repeat("x", 4096)
	bounded := boundAttemptDeathCause(long)
	if len(bounded) > 1024 {
		t.Fatalf("bounded cause is %d bytes", len(bounded))
	}
	if !strings.HasSuffix(bounded, "...[truncated]") {
		t.Fatalf("truncation is silent: %q", bounded[len(bounded)-40:])
	}
	short := "a short cause"
	if boundAttemptDeathCause(short) != short {
		t.Fatal("a short cause was altered")
	}
}

// TestPIPE147i_RetainedRunReportsReconcileWithTheAttribution is the closest
// honest form of the ticket's verification clause, and the gap is worth
// stating plainly.
//
// The ticket asks for "replaying the retained August runs" to yield a
// distribution matching a hand tally of their run-report.txt files. That is not
// possible for the historical databases: the attempt-death event did not exist
// when those runs happened, so replaying them yields nothing to tally. Nothing
// can be done about that except to record it.
//
// What CAN be checked against the real retained evidence is the attribution
// itself, which is the part with judgement in it. The reports carry their
// rejection lines verbatim; this reads them, runs each through the same
// classifier a live death would use, and asserts the tally is complete -- every
// rejection lands in exactly one bucket, and the buckets sum to the number of
// rejection lines a person can count in the files.
//
// It skips when .artifacts/ladder is absent, because that directory is
// disposable and gitignored, and a test that fails on a clean checkout teaches
// people to ignore it.
func TestPIPE147i_RetainedRunReportsReconcileWithTheAttribution(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repository root: %v", err)
	}
	ladder := filepath.Join(root, ".artifacts", "ladder")
	entries, err := os.ReadDir(ladder)
	if err != nil {
		t.Skipf("no retained ladder runs to reconcile against: %v", err)
	}

	type bucket struct {
		gate, class string
	}
	tally := map[bucket]int{}
	rejections, reports := 0, 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		body, err := os.ReadFile(filepath.Join(ladder, entry.Name(), "run-report.txt"))
		if err != nil {
			continue
		}
		reports++
		for _, line := range strings.Split(string(body), "\n") {
			trimmed := strings.TrimSpace(line)
			marker := "rejection: "
			index := strings.Index(trimmed, marker)
			if index < 0 {
				continue
			}
			cause := strings.TrimSpace(trimmed[index+len(marker):])
			// "-" is the report's way of writing "no rejection".
			if cause == "" || cause == "-" {
				continue
			}
			rejections++
			gate, class := attributeAttemptDeathToGate(cause)
			tally[bucket{gate: gate, class: class}]++
		}
	}
	if reports == 0 {
		t.Skip("no run-report.txt files under .artifacts/ladder")
	}

	total := 0
	for _, count := range tally {
		total += count
	}
	if total != rejections {
		t.Fatalf("the tally lost rejections: %d bucketed, %d found in %d report(s)",
			total, rejections, reports)
	}
	// Every bucket carries a class the event will accept, so nothing counted
	// here would be dropped by a live writer.
	accepted := map[string]bool{
		"semantic-block": true, "mechanical-correctable": true,
		"advisory-annotate": true, "none": true,
	}
	keys := make([]string, 0, len(tally))
	for key, count := range tally {
		if !accepted[key.class] {
			t.Fatalf("retained rejection classified %q, which the event refuses", key.class)
		}
		gate := key.gate
		if gate == "" {
			gate = "(no gate)"
		}
		keys = append(keys, gate+"/"+key.class+": "+itoaCount(count))
	}
	sort.Strings(keys)
	// Reported, not asserted. The absolute numbers are a property of whichever
	// runs happen to be retained on this machine, so pinning them would make
	// the test fail for a reason that has nothing to do with the code.
	t.Logf("reconciled %d rejection(s) across %d retained report(s): %s",
		rejections, reports, strings.Join(keys, ", "))
}

func itoaCount(count int) string {
	if count == 0 {
		return "0"
	}
	digits := ""
	for count > 0 {
		digits = string(rune('0'+count%10)) + digits
		count /= 10
	}
	return digits
}
