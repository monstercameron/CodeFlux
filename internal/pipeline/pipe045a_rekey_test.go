package pipeline

import "testing"

// TestPIPE045a_ClassifyDeclineReadsAStaleNumberedRowCorrectlyByName is the
// renumber simulation: it reproduces, without actually renumbering Flow, the
// exact hazard PIPE-045's own retro traced -- "a row recorded as stage 38
// keeps its correct stage_name ... while its classification silently
// describes whatever stage 38 means in the NEW table" -- and proves
// ClassifyDecline no longer has that failure mode because it no longer
// consults the row's persisted number at all.
//
// The simulation: atom-optimization is stage sixteen (StageAtomOptimization)
// under the flow's CURRENT numbering, and skipping it classifies as a
// principled decline governed by PIPE-010 (Section33Resolved). Imagine a row
// written under some earlier numbering where atom-optimization was stage
// number sixteen too, then imagine the flow was renumbered and stage number
// sixteen was reassigned to a different stage entirely -- atom-case-synthesis,
// which carries no Section33Resolved entry and no Unestablished ticket of its
// own. The row itself never changes: RecordPipelineStageResult baked
// stage_name = "atom-optimization" onto it once, at write time, and nothing
// ever rewrites an immutable row. Only what a NUMBER-keyed reader would
// resolve that row to changes.
//
// Before PIPE-045a, ClassifyDecline took the row's persisted Number and
// looked it up against CheckFor -- exactly what a reader would do if handed
// this row after the renumber this test imagines. That is reproduced here
// directly, via CheckFor(StageAtomCaseSynthesis) standing in for "the row's
// stale persisted number, resolved against today's table" -- and it disagrees
// with what the row's own name says it should be. ClassifyDecline, called
// with the row's NAME the way every production caller now calls it
// (classifySkipAuditEntry, classifyDecline), is immune: it never looks at the
// stale number at all, so it returns the answer atom-optimization has always
// had, regardless of what a renumber does to stage sixteen.
func TestPIPE045a_ClassifyDeclineReadsAStaleNumberedRowCorrectlyByName(t *testing.T) {
	const rowName = "atom-optimization" // baked onto the row when it was written
	const staleNumber = StageAtomOptimization

	// What the row's real stage says, resolved by name -- the fix.
	class, ticket := ClassifyDecline(rowName, StateSkipped)
	if class != DeclinePrincipled {
		t.Fatalf("ClassifyDecline(%q, skipped) = %q, want %q",
			rowName, class, DeclinePrincipled)
	}
	if ticket != "PIPE-010" {
		t.Fatalf("ClassifyDecline(%q, skipped) ticket = %q, want %q",
			rowName, ticket, "PIPE-010")
	}

	// What a number-keyed reader would have resolved the SAME persisted
	// number to, after a renumber reassigns it to a different stage --
	// reproducing the pre-PIPE-045a hazard directly against the real Checks
	// table rather than a mock, by resolving staleNumber against a stage
	// that is not the row's own.
	imposter, imposterFound := CheckFor(StageAtomCaseSynthesis)
	if !imposterFound {
		t.Fatal("StageAtomCaseSynthesis is not bound in Checks; fixture assumption broke")
	}
	if _, resolved := Section33Resolved[StageAtomCaseSynthesis]; resolved {
		t.Fatal("StageAtomCaseSynthesis unexpectedly appears in Section33Resolved; " +
			"this test needs a stage that carries no principled-decline ticket " +
			"of its own to demonstrate the disagreement")
	}
	if imposter.Unestablished == ticket {
		t.Fatalf("the imposter stage happens to carry the same ticket (%q); "+
			"this fixture no longer demonstrates a disagreement", ticket)
	}

	// The two numbers must genuinely differ for this to simulate a renumber
	// at all -- otherwise "the same number means something else" is vacuous.
	if StageAtomCaseSynthesis == staleNumber {
		t.Fatal("fixture assumption broke: the imposter and the real stage " +
			"share a number, so nothing was renumbered in this simulation")
	}

	// The point of the rekey: the name-keyed answer this test asserted above
	// does not depend on staleNumber at all, and a number-keyed lookup against
	// the SAME persisted number would have named the wrong stage's ticket
	// (or none) instead of atom-optimization's PIPE-010. That mismatch is
	// exactly "old rows' names and reasons disagree," and ClassifyDecline
	// never produces it because it is never given the number to disagree
	// with.
	if imposter.Unestablished != "" {
		t.Fatalf("expected the imposter stage to carry no Unestablished ticket "+
			"so the two answers visibly differ; got %q", imposter.Unestablished)
	}
}

// TestPIPE045a_ClassifyDeclineForProfileReadsAStaleNumberedRowByName is the
// same simulation applied to the profile-aware entry point (PIPE-046a): a
// row's profile decline must be decided from what its NAME means today, not
// from whatever its persisted number happens to resolve to after a renumber.
func TestPIPE045a_ClassifyDeclineForProfileReadsAStaleNumberedRowByName(t *testing.T) {
	// adversarial is declined by ProfileLibrary under its current number
	// (StageAdversarial). A row recorded under an earlier numbering still
	// carries stage_name = "adversarial"; the profile decline must still
	// apply when read by that name, regardless of what number the row was
	// originally written under.
	class, reason := ClassifyDeclineForProfile("adversarial", StateNotImplemented, ProfileLibrary)
	if class != DeclineByProfile {
		t.Fatalf("ClassifyDeclineForProfile(%q, ...) = %q, want %q",
			"adversarial", class, DeclineByProfile)
	}
	if reason == "" {
		t.Fatal("a profile decline resolved by name carries no reason")
	}

	// A name the flow does not declare at all -- standing in for a stage a
	// row names that no longer exists under any number -- must not panic and
	// must not be silently treated as declined by a profile that never named
	// it.
	class, _ = ClassifyDeclineForProfile("no-such-stage", StateNotImplemented, ProfileLibrary)
	if class != DeclineUnimplemented {
		t.Fatalf("an unbound stage name classified %q under a profile, want %q",
			class, DeclineUnimplemented)
	}
}
