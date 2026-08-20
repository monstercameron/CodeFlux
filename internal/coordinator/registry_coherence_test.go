package coordinator

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// P1: prove every atom registered during the run matches the final candidate.
//
// An `atom_implementations` row carries a hash of the declaration as it stood
// when it was registered, and nothing tying it to the tree that was actually
// delivered. Registration is per attempt; the candidate is what survives. A
// checkpoint rollback between the two leaves the registry describing code that
// is not in the delivered work — which matters because the reuse bet depends on
// a later run trusting the registry to mean "this is in the code".

func writeCandidate(t *testing.T, directory, name, source string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(directory, name), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
}

func hashOf(t *testing.T, source, name string) string {
	t.Helper()
	fileSet := token.NewFileSet()
	tree, err := parser.ParseFile(fileSet, "main.go", source, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	for _, declaration := range tree.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if ok && function.Name.Name == name {
			return hashDeclaration(fileSet, function)
		}
	}
	t.Fatalf("no declaration %q", name)
	return ""
}

// TestAnUnchangedRegistrationIsCoherent.
func TestAnUnchangedRegistrationIsCoherent(t *testing.T) {
	source := "package main\n\nfunc total(values []int) int {\n\tsum := 0\n\tfor _, v := range values {\n\t\tsum += v\n\t}\n\treturn sum\n}\n"
	worktree := t.TempDir()
	writeCandidate(t, worktree, "main.go", source)

	coherence := verifyRegistryCoherence(worktree, []registeredDeclaration{
		{Name: "total", File: "main.go", Hash: hashOf(t, source, "total")},
	})
	if !coherence.Coherent() {
		t.Fatalf("an unchanged declaration was reported incoherent: %s", coherence.Detail())
	}
}

// TestADeclarationThatChangedAfterRegistrationIsDrift.
//
// This is the rollback case: the atom was registered from one attempt's source
// and the candidate that shipped has different code under the same name.
func TestADeclarationThatChangedAfterRegistrationIsDrift(t *testing.T) {
	registered := "package main\n\nfunc total(values []int) int {\n\treturn 0\n}\n"
	delivered := "package main\n\nfunc total(values []int) int {\n\tsum := 0\n\tfor _, v := range values {\n\t\tsum += v\n\t}\n\treturn sum\n}\n"
	worktree := t.TempDir()
	writeCandidate(t, worktree, "main.go", delivered)

	coherence := verifyRegistryCoherence(worktree, []registeredDeclaration{
		{Name: "total", File: "main.go", Hash: hashOf(t, registered, "total")},
	})
	if coherence.Coherent() {
		t.Fatal("a declaration whose body changed after registration was reported coherent")
	}
	if coherence.Entries[0].Verdict != registryEntryDrifted {
		t.Fatalf("verdict = %q, want drifted", coherence.Entries[0].Verdict)
	}
	detail := coherence.Detail()
	if !strings.Contains(detail, "total") {
		t.Fatalf("detail = %q, want it to name the declaration", detail)
	}
	// Both hashes, because the pair is what makes the finding checkable.
	if coherence.Entries[0].FinalHash == "" ||
		coherence.Entries[0].FinalHash == coherence.Entries[0].RegisteredHash {
		t.Fatalf("entry = %+v, want both hashes and them differing", coherence.Entries[0])
	}
}

// TestADeclarationRolledOutOfTheCandidateIsAbsent.
//
// The worst case for the reuse bet: the registry offers a later run an atom
// that is not in the code at all.
func TestADeclarationRolledOutOfTheCandidateIsAbsent(t *testing.T) {
	worktree := t.TempDir()
	writeCandidate(t, worktree, "main.go", "package main\n\nfunc other() {}\n")

	coherence := verifyRegistryCoherence(worktree, []registeredDeclaration{
		{Name: "total", File: "main.go", Hash: strings.Repeat("a", 64)},
	})
	if coherence.Coherent() {
		t.Fatal("an atom missing from the candidate was reported coherent")
	}
	if coherence.Entries[0].Verdict != registryEntryAbsent {
		t.Fatalf("verdict = %q, want absent", coherence.Entries[0].Verdict)
	}
	if !strings.Contains(coherence.Detail(), "not in the final candidate") {
		t.Fatalf("detail = %q, want it to say the code is missing", coherence.Detail())
	}
}

// TestRegisteringNothingIsCoherentAndSaysSo.
//
// Distinct from "everything matched": a run that registered nothing has proven
// nothing, and reporting it as a clean reconciliation would read as evidence
// the reuse bet is working.
func TestRegisteringNothingIsCoherentAndSaysSo(t *testing.T) {
	coherence := verifyRegistryCoherence(t.TempDir(), nil)
	if !coherence.Coherent() {
		t.Fatal("an empty registration set was reported incoherent")
	}
	if !strings.Contains(coherence.Detail(), "registered nothing") {
		t.Fatalf("detail = %q, want it to distinguish nothing-registered from all-matched",
			coherence.Detail())
	}
}
