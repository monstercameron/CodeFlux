package coordinator

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// P1: prove every declaration registered during the run matches the final
// candidate.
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

// registrationHashOf hashes a declaration the way registration hashes it, by
// calling the same function registration calls.
//
// This is the point of the test as much as the subject of it. An earlier
// version of the check normalised through go/printer while registration stored
// a raw source slice, so identical source produced two different digests and
// every entry would have been reported as drift. Deriving the expectation from
// the production path is what makes a passing test mean anything here.
func registrationHashOf(t *testing.T, source, name string) string {
	t.Helper()
	text, err := declarationImplementation([]byte(source), name)
	if err != nil {
		t.Fatalf("no declaration %q: %v", name, err)
	}
	digest := sha256.Sum256([]byte(text))
	return hex.EncodeToString(digest[:])
}

// TestAnUnchangedRegistrationIsCoherent.
func TestAnUnchangedRegistrationIsCoherent(t *testing.T) {
	source := "package main\n\nfunc total(values []int) int {\n\tsum := 0\n\tfor _, v := range values {\n\t\tsum += v\n\t}\n\treturn sum\n}\n"
	worktree := t.TempDir()
	writeCandidate(t, worktree, "main.go", source)

	coherence := verifyRegistryCoherence(worktree, []registeredDeclaration{
		{Name: "total", File: "main.go", Hash: registrationHashOf(t, source, "total")},
	}, nil)
	if !coherence.Coherent() {
		t.Fatalf("an unchanged declaration was reported incoherent: %s", coherence.Detail())
	}
	if coherence.Entries[0].Verdict != registryEntryMatches {
		t.Fatalf("verdict = %q, want matches", coherence.Entries[0].Verdict)
	}
}

// TestADeclarationThatChangedAfterRegistrationIsDrift.
//
// This is the rollback case: the declaration was registered from one attempt's
// source and the candidate that shipped has different code under the same name.
func TestADeclarationThatChangedAfterRegistrationIsDrift(t *testing.T) {
	registered := "package main\n\nfunc total(values []int) int {\n\treturn 0\n}\n"
	delivered := "package main\n\nfunc total(values []int) int {\n\tsum := 0\n\tfor _, v := range values {\n\t\tsum += v\n\t}\n\treturn sum\n}\n"
	worktree := t.TempDir()
	writeCandidate(t, worktree, "main.go", delivered)

	coherence := verifyRegistryCoherence(worktree, []registeredDeclaration{
		{Name: "total", File: "main.go", Hash: registrationHashOf(t, registered, "total")},
	}, nil)
	if coherence.Coherent() {
		t.Fatal("a declaration whose body changed after registration was reported coherent")
	}
	if coherence.Entries[0].Verdict != registryEntryDrifted {
		t.Fatalf("verdict = %q, want drifted", coherence.Entries[0].Verdict)
	}
	if !strings.Contains(coherence.Detail(), "total") {
		t.Fatalf("detail = %q, want it to name the declaration", coherence.Detail())
	}
	// Both hashes, because the pair is what makes the finding checkable.
	if coherence.Entries[0].FinalHash == "" ||
		coherence.Entries[0].FinalHash == coherence.Entries[0].RegisteredHash {
		t.Fatalf("entry = %+v, want both hashes and them differing", coherence.Entries[0])
	}
}

// TestFormattingIsNotDrift guards the failure this check is most likely to
// regress into: a normalisation that disagrees with registration's, which
// would report every run's registry as incoherent and quickly be muted.
func TestFormattingIsNotDrift(t *testing.T) {
	source := "package main\n\nfunc total(values []int) int {\n\tsum := 0\n\tfor _, v := range values {\n\t\tsum += v\n\t}\n\treturn sum\n}\n"
	worktree := t.TempDir()
	// Same declaration, different surrounding file: another function added
	// above it, shifting every offset.
	writeCandidate(t, worktree, "main.go",
		"package main\n\nfunc unrelated() {}\n\nfunc total(values []int) int {\n\tsum := 0\n\tfor _, v := range values {\n\t\tsum += v\n\t}\n\treturn sum\n}\n")

	coherence := verifyRegistryCoherence(worktree, []registeredDeclaration{
		{Name: "total", File: "main.go", Hash: registrationHashOf(t, source, "total")},
	}, nil)
	if !coherence.Coherent() {
		t.Fatalf("a declaration that only moved was reported as drift: %s", coherence.Detail())
	}
}

// TestADeclarationRolledOutOfTheCandidateIsAbsent.
//
// The worst case for the reuse bet: the registry offers a later run a
// declaration that is not in the code at all.
func TestADeclarationRolledOutOfTheCandidateIsAbsent(t *testing.T) {
	worktree := t.TempDir()
	writeCandidate(t, worktree, "main.go", "package main\n\nfunc other() {}\n")

	coherence := verifyRegistryCoherence(worktree, []registeredDeclaration{
		{Name: "total", File: "main.go", Hash: strings.Repeat("a", 64)},
	}, nil)
	if coherence.Coherent() {
		t.Fatal("a declaration missing from the candidate was reported coherent")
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
	coherence := verifyRegistryCoherence(t.TempDir(), nil, nil)
	if !coherence.Coherent() {
		t.Fatal("an empty registration set was reported incoherent")
	}
	if !strings.Contains(coherence.Detail(), "registered nothing") {
		t.Fatalf("detail = %q, want it to distinguish nothing-registered from all-matched",
			coherence.Detail())
	}
}

// TestOnlyRegisteredRecordsAreReconciled. A refused declaration has nothing to
// be coherent with, and counting it would turn every legitimate refusal into a
// registry defect.
func TestOnlyRegisteredRecordsAreReconciled(t *testing.T) {
	registrations := registeredDeclarationsFrom([]registrationRecord{
		{Name: "kept", Registered: true, File: "main.go", ImplementationHash: "abc"},
		{Name: "refused", Registered: false, SkipReason: "no schema documentation"},
		{Name: "noProvenance", Registered: true},
	})
	if len(registrations) != 1 || registrations[0].Name != "kept" {
		t.Fatalf("registrations = %+v, want only the registered, provenance-carrying record",
			registrations)
	}
}
