package coordinator

import (
	"reflect"
	"testing"
)

func TestProposedGoSyntaxRejectsASecondCompilationUnit(t *testing.T) {
	invalid := "package regex\nfunc Compile() {}\npackage regex\nfunc TestCompile() {}\n"
	if got := proposedGoSyntaxError("internal/regex/regex.go", invalid); got == "" {
		t.Fatal("a second package clause was accepted at the write boundary")
	}
	valid := "package regex\nfunc Compile() {}\n"
	if got := proposedGoSyntaxError("internal/regex/regex.go", valid); got != "" {
		t.Fatalf("valid Go was refused: %s", got)
	}
	if got := proposedGoSyntaxError("notes.txt", "not Go"); got != "" {
		t.Fatalf("non-Go content was syntax checked: %s", got)
	}
}

func TestRemovedGoTestEntrypointsReportsOnlyLostEntrypoints(t *testing.T) {
	before := `package sample
func TestKept(t *testing.T) {}
func TestLost(t *testing.T) {}
func BenchmarkLost(b *testing.B) {}
func helper() {}
`
	after := `package sample
func TestKept(t *testing.T) {}
func helper() {}
`
	want := []string{"BenchmarkLost", "TestLost"}
	if got := removedGoTestEntrypoints(before, after); !reflect.DeepEqual(got, want) {
		t.Fatalf("removed entrypoints = %v, want %v", got, want)
	}
}

func TestMalformedProposalCannotTunnelThroughTestPreservation(t *testing.T) {
	if got := removedGoTestEntrypoints(
		"package sample\nfunc TestOld(t *testing.T) {}\n",
		"package sample\nfunc helper(",
	); !reflect.DeepEqual(got, []string{"TestOld"}) {
		t.Fatalf("malformed proposal reported removals %v, want TestOld preserved", got)
	}
}

func TestRemovedAtomContractEntrypointsReportsContractLoss(t *testing.T) {
	before := `package sample
// Kept does work.
//codeflux:atom
// Codeflux atom documentation (schema v1):
func Kept() {}

// Lost does work.
//codeflux:atom
// Codeflux atom documentation (schema v1):
func Lost() {}
`
	after := `package sample
// Kept does work.
//codeflux:atom
// Codeflux atom documentation (schema v1):
func Kept() {}

func Lost() {}
`
	want := []string{"Lost"}
	if got := removedAtomContractEntrypoints(before, after); !reflect.DeepEqual(got, want) {
		t.Fatalf("removed contract entrypoints = %v, want %v", got, want)
	}
}

func TestMalformedProposalCannotTunnelThroughContractPreservation(t *testing.T) {
	before := `package sample
// Contracted does work.
//codeflux:atom
func Contracted() {}
`
	if got := removedAtomContractEntrypoints(before, "package sample\nfunc helper("); !reflect.DeepEqual(got, []string{"Contracted"}) {
		t.Fatalf("malformed proposal reported contract removals %v, want Contracted preserved", got)
	}
}
