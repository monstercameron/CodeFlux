package coordinator

import "codeflux.dev/codeflux/internal/planning"

// planningReviewDemotedGateScope tells the hostile reviewer what the host
// stopped refusing, and therefore what is now theirs to reject (PIPE-147c).
//
// Two interface gates no longer block. One is applied host-side because its own
// diagnostic named the exact corrected value; the other enforced prose shape,
// which the retained runs show is not where real defects were found -- the
// 403/401 overlap, the account-existence oracle, and four false dependency
// edges all came from review, while the shape gates' refusals were satisfied by
// reformatting an answer that was already right.
//
// Demoting a gate is only defensible if its enforcement MOVES. If the reviewer
// is not told, it does not move, it disappears, and a fabricated literal
// reaches the program with nothing left to catch it. That is the difference
// between demoting a check and deleting one, and this text is where the
// difference is made.
//
// THE DISTINCTION BELOW IS THE ONE RUNG 151 GOT WRONG, IN THE OTHER DIRECTION.
// The reviewer must not DEMAND a byte-level policy the requirement never
// stated: that is the finding planningReviewPhaseAuthority forbids, and it cost
// that run repeated rejections. The reviewer must reject a proposal that
// ASSERTS one without authority. Same subject, opposite direction, and the
// wording has to hold them apart or this clause reintroduces the failure it is
// appended after.
//
// COVERAGE (PIPE-148y). Demoting a gate moves its enforcement to whoever is
// told -- which is every phase reviewer whose candidate can carry the defect,
// not only the interface reviewer. Only the interface schema has dedicated
// literal and terminator-policy fields, but a fabricated token or an invented
// byte policy can be asserted in any phase's candidate text: a semantics
// relation naming a sentinel, an architecture component naming a route, a
// behaviour obligation quoting separator bytes. Each of the six cascade
// reviewers therefore receives the clause. Interface keeps the original
// field-specific wording; the other five receive the same substance phrased
// against candidate text rather than interface fields.
func planningReviewDemotedGateScope(phase planning.PhaseKind) string {
	switch phase {
	case planning.PhaseInterface:
		return interfaceDemotedGateScope()
	case planning.PhaseSemantics, planning.PhaseArchitecture,
		planning.PhaseBehavior, planning.PhaseVerification,
		planning.PhaseExecution:
		return laterPhaseDemotedGateScope(phase)
	default:
		// Depth and intent are routing turns, not candidate frontiers; there
		// is nothing here for them to own.
		return ""
	}
}

func interfaceDemotedGateScope() string {
	return "WHAT THE HOST NO LONGER REFUSES, AND YOU NOW OWN.\n" +
		"Two checks that used to reject a candidate outright now only record a " +
		"note, because refusing on them spent provider turns without finding " +
		"defects. Their substance did not stop mattering; it became yours.\n" +
		"1. UNGROUNDED LITERALS. An input may declare an exact literal token -- " +
		"a separator, a sentinel, a delimiter. The requirement must actually " +
		"state that token. A literal the requirement never names is fabricated, " +
		"and a program built on it reads input the user never agreed to send. " +
		"Check every declared literal against the requirement text and reject " +
		"the ones that are not there, using the literal as the artifact span and " +
		"the input it would misread as the counterexample.\n" +
		"2. INVENTED BYTE-LEVEL POLICY. A candidate may assert a terminator, " +
		"line-ending, or final-terminator policy the requirement never granted. " +
		"Asserting one without authority is a defect and is yours to reject.\n" +
		"KEEP THE DIRECTION STRAIGHT, because the two errors look alike and only " +
		"one is a defect. Asserting a byte policy without authority is the " +
		"defect. DEMANDING one the requirement never stated is NOT a finding -- " +
		"it is the host-authority violation described above, and confirming it " +
		"blocks work that no repair can unblock. When a candidate leaves such a " +
		"policy unspecified because the requirement is silent, that is correct: " +
		"attack a different provable defect or clear the frontier.\n\n"
}

func laterPhaseDemotedGateScope(phase planning.PhaseKind) string {
	return "WHAT THE HOST NO LONGER REFUSES, AND YOU NOW OWN.\n" +
		"Two interface checks that used to reject a candidate outright now only " +
		"record a note, because refusing on them spent provider turns without " +
		"finding defects. Their substance did not stop mattering, and it did not " +
		"stay in the interface phase: a " + string(phase) + " candidate still " +
		"names exact tokens and still asserts byte-level policies, so both " +
		"defect classes are yours to reject here too.\n" +
		"1. UNGROUNDED LITERALS. A candidate at this phase may carry an exact " +
		"literal token -- a route, a separator, a sentinel, a delimiter -- in " +
		"its own fields or prose, whether inherited from the accepted interfaces " +
		"or introduced here. The requirement must actually state that token. A " +
		"literal the requirement never names is fabricated, and a program built " +
		"on it reads input the user never agreed to send. Check every literal " +
		"this candidate asserts against the requirement text and reject the ones " +
		"that are not there, naming the literal as the artifact span and the " +
		"reading it would fabricate as the counterexample.\n" +
		"2. INVENTED BYTE-LEVEL POLICY. A candidate may assert a terminator, " +
		"line-ending, or final-terminator policy the requirement never granted, " +
		"inherited or introduced. Asserting one without authority is a defect " +
		"and is yours to reject.\n" +
		"KEEP THE DIRECTION STRAIGHT, because the two errors look alike and only " +
		"one is a defect. Asserting a byte policy without authority is the " +
		"defect. DEMANDING one the requirement never stated is NOT a finding -- " +
		"it is the host-authority violation, and confirming it blocks work that " +
		"no repair can unblock. When a candidate leaves such a policy " +
		"unspecified because the requirement is silent, that is correct: attack " +
		"a different provable defect or clear the frontier.\n\n"
}
