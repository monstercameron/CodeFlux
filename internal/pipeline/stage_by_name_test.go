package pipeline

import "testing"

// TestPIPE045a_StageByNameFindsEveryDeclaredStage proves StageByName agrees
// with StageByNumber for every stage Flow declares -- the two must never
// disagree about which Stage a name or number identifies, or a caller
// resolving one via the other could silently land on the wrong entry.
func TestPIPE045a_StageByNameFindsEveryDeclaredStage(t *testing.T) {
	for _, want := range Flow {
		got, ok := StageByName(want.Name)
		if !ok {
			t.Fatalf("StageByName(%q) = not found, want %+v", want.Name, want)
		}
		if got.Number != want.Number || got.Name != want.Name {
			t.Errorf("StageByName(%q) = %+v, want %+v", want.Name, got, want)
		}
	}
}

// TestPIPE045a_StageByNameRejectsAnUndeclaredName proves an unknown name is
// reported as not found rather than as a zero-valued Stage indistinguishable
// from stage number zero.
func TestPIPE045a_StageByNameRejectsAnUndeclaredName(t *testing.T) {
	if stage, ok := StageByName("no-such-stage"); ok {
		t.Fatalf("StageByName(%q) = %+v, true; want not found", "no-such-stage", stage)
	}
	if stage, ok := StageByName(""); ok {
		t.Fatalf("StageByName(\"\") = %+v, true; want not found", stage)
	}
}

// TestPIPE045a_CheckForNameAgreesWithCheckForByNumber proves the two lookups
// into Checks -- one by number, the new one by name -- name the same
// performer and the same MaySatisfy/Unestablished facts for every bound
// stage, so a caller choosing one over the other for PIPE-045a's rekey gets
// an answer that could equally have come from the other.
func TestPIPE045a_CheckForNameAgreesWithCheckForByNumber(t *testing.T) {
	for _, check := range Checks {
		stage, ok := StageByNumber(check.Stage)
		if !ok {
			t.Fatalf("Checks binds stage %d, which StageByNumber cannot find", check.Stage)
		}
		byNumber, found := CheckFor(check.Stage)
		if !found {
			t.Fatalf("CheckFor(%d) = not found, want %+v", check.Stage, check)
		}
		byName, found := CheckForName(stage.Name)
		if !found {
			t.Fatalf("CheckForName(%q) = not found, want %+v", stage.Name, check)
		}
		if byName != byNumber {
			t.Errorf("CheckForName(%q) = %+v, CheckFor(%d) = %+v; want equal",
				stage.Name, byName, check.Stage, byNumber)
		}
	}
}

// TestPIPE045a_CheckForNameRejectsAnUndeclaredName mirrors
// TestPIPE045a_StageByNameRejectsAnUndeclaredName for the Checks table.
func TestPIPE045a_CheckForNameRejectsAnUndeclaredName(t *testing.T) {
	if check, ok := CheckForName("no-such-stage"); ok {
		t.Fatalf("CheckForName(%q) = %+v, true; want not found", "no-such-stage", check)
	}
}
