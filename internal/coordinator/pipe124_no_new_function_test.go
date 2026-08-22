package coordinator

import (
	"strings"
	"testing"
)

// PIPE-124: checkAtoms used to fail the atoms stage whenever len(atoms) == 0,
// with a fixed detail claiming "every piece of work is entangled with
// another". That claim is true when the run produced only molecules calling
// one another and nothing standing alone, but false when the run produced no
// function at all — a refactor, a configuration change, or a dependency bump
// each legitimately touch no function, and none of those is "entangled";
// they simply have nothing of this kind to attribute atomicity to. These
// tests pin the corrected behaviour: no function at all passes the stage
// with an honest, non-accusatory reason; entangled work still fails; and a
// normal run that produces atomic functions is unaffected.

// TestPIPE124_NoNewFunctionPassesTheAtomsStage is the discrimination proof
// for the false-positive case PIPE-124 names. A fixture that changes only a
// declaration with no function body — the shape of a refactor limited to
// constants, or a configuration change — produces zero atoms and zero
// molecules.
//
// Proven to discriminate: with the len(atoms) == 0 && len(molecules) == 0
// branch removed (reverting to the old len(atoms) == 0 check alone), this
// exact fixture reports broke with the "entangled" detail, because the old
// check never looked at molecules at all. Verified by temporarily removing
// the branch and re-running this test, which failed as described, before
// restoring the fix.
func TestPIPE124_NoNewFunctionPassesTheAtomsStage(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/nonewfunction\n\ngo 1.26.0\n",
		"lib.go": "package lib\n\n" +
			"// Version is bumped by a dependency or configuration change that\n" +
			"// introduces no new or changed function.\n" +
			"const Version = \"2.0.0\"\n",
	})

	outcome := checkAtoms(worktree, newProducedFunctionCache(worktree))

	if outcome.Held {
		t.Fatalf("a run producing no function at all was reported held, not skipped: %+v", outcome)
	}
	if !outcome.Skipped {
		t.Fatalf("a run producing no function at all was reported failed rather than skipped: %+v", outcome)
	}
	if strings.Contains(outcome.Detail, "entangled") {
		t.Errorf("a run that produced no function at all was accused of entanglement: %q", outcome.Detail)
	}
	atoms, _ := outcome.Evidence["atoms"].(int)
	molecules, _ := outcome.Evidence["molecules"].(int)
	if atoms != 0 || molecules != 0 {
		t.Errorf("evidence atoms=%d molecules=%d, want both zero", atoms, molecules)
	}
}

// TestPIPE124_EntangledWorkStillFailsTheAtomsStage is the control case: when
// the run produced only molecules — functions that compose others — and no
// atom stands alone, the entangled-work claim is actually true, and the
// stage must still fail rather than being swallowed by PIPE-124's new
// no-function branch.
func TestPIPE124_EntangledWorkStillFailsTheAtomsStage(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/entangled\n\ngo 1.26.0\n",
		"lib.go": "package lib\n\n" +
			"func Outer() int {\n" +
			"\treturn Inner() + 1\n" +
			"}\n\n" +
			"func Inner() int {\n" +
			"\treturn Outer2()\n" +
			"}\n\n" +
			"func Outer2() int {\n" +
			"\treturn Inner() * 2\n" +
			"}\n",
	})

	outcome := checkAtoms(worktree, newProducedFunctionCache(worktree))

	if outcome.Held || outcome.Skipped {
		t.Fatalf("work that is actually entangled did not fail the stage: %+v", outcome)
	}
	if !strings.Contains(outcome.Detail, "entangled") {
		t.Errorf("genuinely entangled work does not carry the entangled-work claim: %q", outcome.Detail)
	}
	molecules, _ := outcome.Evidence["molecules"].(int)
	if molecules == 0 {
		t.Fatalf("the entangled-work fixture produced no molecule; the fixture itself is wrong")
	}
}

// TestPIPE124_NewAtomicFunctionsStillPassAndAreRecorded is the ordinary case:
// a run that produced a real, standalone atomic function still holds the
// stage and its count is still recorded, unaffected by the new no-function
// branch.
func TestPIPE124_NewAtomicFunctionsStillPassAndAreRecorded(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/normal\n\ngo 1.26.0\n",
		"lib.go": "package lib\n\n" +
			"func Square(value int) int { return value * value }\n",
	})

	outcome := checkAtoms(worktree, newProducedFunctionCache(worktree))

	if !outcome.Held {
		t.Fatalf("a run producing a real atomic function did not hold: %+v", outcome)
	}
	if outcome.Skipped {
		t.Fatalf("a run producing a real atomic function was reported skipped: %+v", outcome)
	}
	atoms, _ := outcome.Evidence["atoms"].(int)
	if atoms != 1 {
		t.Errorf("evidence atoms=%d, want 1 recorded", atoms)
	}
}
