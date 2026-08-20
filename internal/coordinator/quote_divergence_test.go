package coordinator

import (
	"strings"
	"testing"
)

const routingRequirement = "The routing layer serves POST /signup, POST /verify, " +
	"POST /login, GET /me and POST /logout. The acceptance criteria are: an " +
	"address that already has an account is refused with 409."

// TestTheDivergencePointIsNamed is the rung-151 case: the model paraphrases
// across a list, citing "serves POST /verify" where the requirement reads
// "serves POST /signup, POST /verify". Told only that the quote is not exact,
// its next attempt is another guess.
func TestTheDivergencePointIsNamed(t *testing.T) {
	rendered := whereTheQuoteDiverged(routingRequirement, "serves POST /verify")
	if !strings.Contains(rendered, "diverges") {
		t.Fatalf("rendered = %q, want it to say where the quote stopped matching", rendered)
	}
	// The continuation must be the requirement's own text from the divergence
	// point, so the next attempt is a transcription rather than a guess.
	if !strings.Contains(rendered, "serves POST /signup") {
		t.Fatalf("rendered = %q, want the requirement's actual continuation", rendered)
	}
}

// TestAQuoteThatMatchesNothingGetsTheRuleInstead. Pointing at a position when
// nothing recognisable matched would invent a divergence point and send the
// model to the wrong part of the requirement.
func TestAQuoteThatMatchesNothingGetsTheRuleInstead(t *testing.T) {
	rendered := whereTheQuoteDiverged(routingRequirement, "zzz qqq vvv")
	if strings.Contains(rendered, "diverges") {
		t.Fatalf("rendered = %q, want no false divergence point", rendered)
	}
	if !strings.Contains(rendered, "Copy a span") {
		t.Fatalf("rendered = %q, want the rule stated", rendered)
	}
}

// TestAnEmptyQuoteIsItsOwnMessage.
func TestAnEmptyQuoteIsItsOwnMessage(t *testing.T) {
	if rendered := whereTheQuoteDiverged(routingRequirement, "   "); !strings.Contains(rendered, "empty") {
		t.Fatalf("rendered = %q, want the empty quote named", rendered)
	}
}

// TestAShortAccidentalMatchIsNotADivergencePoint.
//
// Almost any short string shares a few characters with English prose. Treating
// "an" as a matched prefix would report a divergence at a position that means
// nothing, which is worse than saying the quote is unrecognisable.
func TestAShortAccidentalMatchIsNotADivergencePoint(t *testing.T) {
	rendered := whereTheQuoteDiverged(routingRequirement, "an qqqq")
	if strings.Contains(rendered, "diverges") {
		t.Fatalf("rendered = %q, want a short incidental match rejected", rendered)
	}
}

// TestTheContinuationIsBounded. The requirement can be long and this text goes
// into a rejection the model reads; an unbounded slice would paste the rest of
// the document into every diagnostic.
func TestTheContinuationIsBounded(t *testing.T) {
	long := routingRequirement + strings.Repeat(" and more requirement text", 200)
	rendered := whereTheQuoteDiverged(long, "serves POST /verify")
	if len(rendered) > 600 {
		t.Fatalf("rendered is %d characters, want the continuation bounded", len(rendered))
	}
	if !strings.Contains(rendered, "...") {
		t.Fatalf("rendered = %q, want truncation marked", rendered)
	}
}

// TestAnExactQuoteNeverReachesThisPath, but if it did it must not claim a
// divergence: the whole fragment matches, so the reported prefix is its full
// length.
func TestAnExactQuoteNeverReachesThisPath(t *testing.T) {
	rendered := whereTheQuoteDiverged(routingRequirement, "POST /verify")
	if !strings.Contains(rendered, "12 character(s)") {
		t.Fatalf("rendered = %q, want the full fragment reported as matching", rendered)
	}
}
