package runtranscript

import (
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// TestPIPE168bPlanningVerdictNamesTheCheckThatRefusedTheTurn asserts a planning
// verdict is read off the turn's own row, including which check refused it.
//
// "rejected" alone is not a usable label for a preference corpus: a decode
// failure and a semantic failure are different defects, and a corpus that
// conflates them teaches one lesson from two.
func TestPIPE168bPlanningVerdictNamesTheCheckThatRefusedTheTurn(t *testing.T) {
	for _, testCase := range []struct {
		name      string
		fields    map[string]string
		wantLabel string
		wantBasis VerdictBasis
	}{
		{
			name:      "accepted",
			fields:    map[string]string{"state": "accepted"},
			wantLabel: LabelAccepted,
			wantBasis: BasisTurnRecord,
		},
		{
			name: "decode rejection",
			fields: map[string]string{
				"state": "rejected", "decode_result": "rejected",
				"rejection_redacted": "malformed structured output",
			},
			wantLabel: "rejected:decode",
			wantBasis: BasisTurnRecord,
		},
		{
			name: "semantic rejection",
			fields: map[string]string{
				"state": "rejected", "decode_result": "accepted",
				"semantic_result": "rejected", "rejection_redacted": "contract violation",
			},
			wantLabel: "rejected:semantic",
			wantBasis: BasisTurnRecord,
		},
		{
			name:      "dispatched and never returned",
			fields:    map[string]string{"state": "dispatched"},
			wantLabel: LabelUnknown,
			wantBasis: BasisTurnRecord,
		},
		{
			name:      "unrecognised state claims nothing",
			fields:    map[string]string{"state": "invented"},
			wantLabel: LabelUnknown,
			wantBasis: BasisNone,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			verdict := planningVerdict(testCase.fields)
			if verdict.Label != testCase.wantLabel {
				t.Fatalf("label = %q, want %q", verdict.Label, testCase.wantLabel)
			}
			if verdict.Basis != testCase.wantBasis {
				t.Fatalf("basis = %q, want %q", verdict.Basis, testCase.wantBasis)
			}
		})
	}
}

// TestPIPE168bCodingVerdictNeverClaimsARoundWasAccepted is the load-bearing
// honesty test for the coding half.
//
// Every gate of the containing attempt passing is the strongest signal a
// coding round can carry, and it still is not the claim that this round's
// output was accepted. If this ever starts returning LabelAccepted, unearned
// examples enter the supervised corpus.
func TestPIPE168bCodingVerdictNeverClaimsARoundWasAccepted(t *testing.T) {
	allSatisfied := []GateOutcome{
		{Stage: 1, Name: "instructions", State: pipeline.StateSatisfied},
		{Stage: 2, Name: "checks", State: pipeline.StateSatisfied},
	}
	verdict := codingVerdict(allSatisfied)
	if verdict.Accepted() {
		t.Fatalf("a coding round was labelled accepted: %q", verdict.Label)
	}
	if !strings.HasPrefix(verdict.Label, LabelProducedWorkPrefix) {
		t.Fatalf("label = %q, want the produced-work prefix", verdict.Label)
	}
	if !strings.Contains(verdict.Label, "satisfied=2") {
		t.Fatalf("label = %q, want the satisfied count", verdict.Label)
	}
	if verdict.Basis != BasisAttemptAdjacency {
		t.Fatalf("basis = %q, want attempt adjacency", verdict.Basis)
	}

	withFailure := codingVerdict([]GateOutcome{
		{Stage: 1, Name: "instructions", State: pipeline.StateSatisfied},
		{Stage: 2, Name: "checks", State: pipeline.StateFailed, DetailRedacted: "two tests failed"},
	})
	if !strings.Contains(withFailure.Label, "failed=1") {
		t.Fatalf("label = %q, want the failed count", withFailure.Label)
	}
	if !strings.Contains(withFailure.Reason, "two tests failed") {
		t.Fatalf("reason = %q, want the first failure detail", withFailure.Reason)
	}

	empty := codingVerdict(nil)
	if empty.Label != LabelUnknown {
		t.Fatalf("label = %q, want unknown when no stage was recorded", empty.Label)
	}
}

// TestPIPE168bReplyLinkingRefusesToReuseOneReplyAcrossRounds is the other
// honesty test.
//
// Rung 6 has 380 coding rounds and 87 captured luna responses. A
// nearest-preceding search with no injectivity rule would attach the same
// response to round after round and present each as that round's answer.
func TestPIPE168bReplyLinkingRefusesToReuseOneReplyAcrossRounds(t *testing.T) {
	base := time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)
	projections := []storage.PromptProjectionRecord{
		{ID: "projection-1", ModelIdentifier: "luna", CreatedAt: base.Add(1 * time.Second)},
		{ID: "projection-2", ModelIdentifier: "luna", CreatedAt: base.Add(2 * time.Second)},
		{ID: "projection-3", ModelIdentifier: "luna", CreatedAt: base.Add(3 * time.Second)},
	}
	evidence := []storage.ModelResponseEvidenceRecord{
		{EvidenceID: "evidence-1", ModelIdentifier: "luna", CreatedAt: base},
	}
	links := linkCodingReplies(projections, evidence)
	if len(links) != 1 {
		t.Fatalf("links = %d, want exactly one; a reply was reused", len(links))
	}
	if _, ok := links["projection-1"]; !ok {
		t.Fatalf("the nearest projection did not claim the reply: %v", links)
	}

	t.Run("a different model never claims the reply", func(t *testing.T) {
		crossModel := linkCodingReplies(
			[]storage.PromptProjectionRecord{
				{ID: "projection-sol", ModelIdentifier: "sol", CreatedAt: base.Add(time.Second)},
			},
			evidence,
		)
		if len(crossModel) != 0 {
			t.Fatalf("links = %v, want none across models", crossModel)
		}
	})

	t.Run("a reply outside the window is not claimed", func(t *testing.T) {
		distant := linkCodingReplies(
			[]storage.PromptProjectionRecord{
				{ID: "projection-late", ModelIdentifier: "luna", CreatedAt: base.Add(time.Hour)},
			},
			evidence,
		)
		if len(distant) != 0 {
			t.Fatalf("links = %v, want none beyond the window", distant)
		}
	})

	t.Run("a reply recorded after the projection is not claimed", func(t *testing.T) {
		future := linkCodingReplies(
			[]storage.PromptProjectionRecord{
				{ID: "projection-early", ModelIdentifier: "luna", CreatedAt: base.Add(-time.Second)},
			},
			evidence,
		)
		if len(future) != 0 {
			t.Fatalf("links = %v, want none for a later reply", future)
		}
	})
}

// TestPIPE168bAttemptAttributionIsBoundedByTheAttemptThatWasOpen checks the
// partition a coding verdict rests on, including its refusal case.
func TestPIPE168bAttemptAttributionIsBoundedByTheAttemptThatWasOpen(t *testing.T) {
	base := time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)
	spans := []attemptSpan{
		{Attempt: 1, StartsAt: base},
		{Attempt: 2, StartsAt: base.Add(10 * time.Minute)},
	}
	if span := attemptAt(spans, base.Add(-time.Second)); span != nil {
		t.Fatalf("attempt %d claimed a round that preceded every attempt", span.Attempt)
	}
	if span := attemptAt(spans, base.Add(time.Minute)); span == nil || span.Attempt != 1 {
		t.Fatalf("span = %v, want attempt 1", span)
	}
	if span := attemptAt(spans, base.Add(time.Hour)); span == nil || span.Attempt != 2 {
		t.Fatalf("span = %v, want attempt 2", span)
	}
}

// TestPIPE168bRenderElidesLongBodiesUntilFullBodiesIsAsked covers both the
// line and the width bound, because a prompt projection is one enormous line
// and only the width bound shortens it.
func TestPIPE168bRenderElidesLongBodiesUntilFullBodiesIsAsked(t *testing.T) {
	longLine := strings.Repeat("x", ElidedLineWidth*3)
	body := Body{Kind: BodyFull, Text: longLine + "\n" + strings.Repeat("line\n", 40)}

	elided := strings.Join(renderBody("PROMPT", body, DefaultBodyLineLimit), "\n")
	if !strings.Contains(elided, "more lines elided") {
		t.Fatalf("elided render kept every line:\n%s", elided)
	}
	if !strings.Contains(elided, "more characters on this line") {
		t.Fatalf("elided render kept the full long line:\n%s", elided)
	}
	if strings.Contains(elided, longLine) {
		t.Fatal("the elided render contained the whole long line")
	}

	full := strings.Join(renderBody("PROMPT", body, -1), "\n")
	if !strings.Contains(full, longLine) {
		t.Fatal("--full-bodies did not restore the whole long line")
	}
	if strings.Contains(full, "more lines elided") {
		t.Fatalf("--full-bodies still elided:\n%s", full)
	}
}

// TestPIPE168bRenderStatesWhenAReplyIsOnlyASummary guards the property that
// keeps a reader from mistaking evidence for text.
func TestPIPE168bRenderStatesWhenAReplyIsOnlyASummary(t *testing.T) {
	rendered := strings.Join(renderBody("REPLY", Body{
		Kind:   BodySummary,
		Text:   "redacted terminal model response observed",
		SHA256: strings.Repeat("a", 64),
		Bytes:  2273,
		Note:   "summary and content hash only",
	}, DefaultBodyLineLimit), "\n")
	if !strings.Contains(rendered, "summary") {
		t.Fatalf("render did not name the body kind:\n%s", rendered)
	}
	if !strings.Contains(rendered, "summary and content hash only") {
		t.Fatalf("render dropped the caveat:\n%s", rendered)
	}
}

// TestPIPE168bUnknownTokenCostIsNeverShownAsZero keeps the frontend rule that
// an unrecorded cost and a zero cost are different facts.
func TestPIPE168bUnknownTokenCostIsNeverShownAsZero(t *testing.T) {
	for _, usage := range []string{"", "   ", "null", "{}"} {
		if got := renderUsage(usage); got != "unknown" {
			t.Fatalf("renderUsage(%q) = %q, want unknown", usage, got)
		}
	}
	// A document that says outright it is not known must not have its zeros
	// rendered as a cost.
	notKnown := `{"Known":false,"InputTokens":0,"OutputTokens":0}`
	if got := renderUsage(notKnown); !strings.HasPrefix(got, "unknown") {
		t.Fatalf("renderUsage(%q) = %q, want unknown", notKnown, got)
	}

	reported := `{"Known":true,"Source":"provider","InputTokens":21945,` +
		`"OutputTokens":1122,"ReasoningTokens":280}`
	got := renderUsage(reported)
	for _, want := range []string{"in 21945", "out 1122", "reasoning 280", "provider"} {
		if !strings.Contains(got, want) {
			t.Fatalf("renderUsage = %q, want it to contain %q", got, want)
		}
	}
	if strings.Contains(got, "{") {
		t.Fatalf("renderUsage = %q, want the parsed form rather than raw JSON", got)
	}

	// An unrecognised document is shown rather than dropped: a shape this code
	// does not know is still evidence, and hiding it would lose it.
	if got := renderUsage(`{"tokens":"unexpected shape"}`); !strings.Contains(got, "unexpected shape") {
		t.Fatalf("renderUsage = %q, want the unrecognised document preserved", got)
	}
}
