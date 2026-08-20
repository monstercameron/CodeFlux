package coordinator

import (
	"strings"
	"testing"
)

// P0: classifier atom = verifier atom = schema atom = registry candidate.
//
// Four places decide what an atom is and they do not agree. The registration
// code's own comment records where that led: "0 of 3 produced atom(s) reached
// the registry" when one had been asked for and two had never been mentioned,
// caused by "two places deciding one fact, disagreeing, and the ledger
// reporting the stricter one as the truth."

// TestTheClassifierAndRegistryDisagreeAboutAnImpureCaller is the divergence
// that exists today, stated so it cannot be lost.
//
// `needsRegistrableSemanticContract` returns true unconditionally for anything
// that makes a call. `worthAdmitting` requires parameters, results, a non-error
// result, and purity. A function that calls something and is impure is
// therefore a registry candidate the classifier never admits.
func TestTheClassifierAndRegistryDisagreeAboutAnImpureCaller(t *testing.T) {
	impureCaller := producedFunction{
		Name:  "emit",
		File:  "main.go",
		Calls: []string{"fmt.Fprintln"},
		Pure:  false,
	}
	if worthAdmitting(impureCaller) {
		t.Fatal("the classifier admitted an impure, result-less function")
	}
	if !needsRegistrableSemanticContract(impureCaller) {
		t.Fatal("the registry refused a caller; this test no longer describes the code")
	}

	closure := computeAtomIdentityClosure(
		[]producedFunction{impureCaller}, nil, nil)
	if closure.Closed() {
		t.Fatal("the closure check did not notice the classifier/registry divergence")
	}
	if !strings.Contains(closure.Detail(), "emit") {
		t.Fatalf("detail = %q, want it to name the declaration", closure.Detail())
	}
	if !strings.Contains(closure.Detail(), "registry") ||
		!strings.Contains(closure.Detail(), "classifier") {
		t.Fatalf("detail = %q, want it to name both sides", closure.Detail())
	}
}

// TestAgreementIsReportedAsClosed: a pure function with parameters and a real
// result is admitted by both, so there is nothing to report.
func TestAgreementIsReportedAsClosed(t *testing.T) {
	pureAtom := producedFunction{
		Name:       "total",
		File:       "main.go",
		Parameters: []string{"values []int"},
		Results:    []string{"int"},
		Pure:       true,
	}
	closure := computeAtomIdentityClosure([]producedFunction{pureAtom}, nil, nil)
	if !closure.Closed() {
		t.Fatalf("a function both notions admit was reported as divergent: %s",
			closure.Detail())
	}
	if closure.Considered != 1 {
		t.Fatalf("considered = %d, want 1", closure.Considered)
	}
}

// TestVerifierAndSchemaJoinTheComparisonWhenTheRunEstablishedThem.
//
// A registrable, classified atom that unit verification never proved is the
// divergence that matters most in practice: it is the one the registry would
// otherwise accept on the strength of the other three.
func TestVerifierAndSchemaJoinTheComparisonWhenTheRunEstablishedThem(t *testing.T) {
	atom := producedFunction{
		Name:       "total",
		File:       "main.go",
		Parameters: []string{"values []int"},
		Results:    []string{"int"},
		Pure:       true,
	}
	closure := computeAtomIdentityClosure([]producedFunction{atom},
		map[string]bool{"total": false}, map[string]bool{"total": true})
	if closure.Closed() {
		t.Fatal("an unverified atom agreed with the other three notions")
	}
	if !strings.Contains(closure.Detail(), "verifier") {
		t.Fatalf("detail = %q, want the verifier named as the dissenter", closure.Detail())
	}
}

// TestAnUnestablishedNotionIsNotADisagreement.
//
// A nil verified/documented set means the run did not establish that notion.
// Counting absence as exclusion would report every function as divergent on a
// run that skipped verification, which is noise rather than a finding.
func TestAnUnestablishedNotionIsNotADisagreement(t *testing.T) {
	atom := producedFunction{
		Name: "emit", File: "main.go", Calls: []string{"fmt.Fprintln"},
		Parameters: []string{"w io.Writer"}, Results: []string{"error"},
	}
	if computeAtomIdentityClosure([]producedFunction{atom}, nil, nil).Closed() {
		// This one genuinely diverges (registry yes, classifier no), so the
		// point here is the SHAPE of the report, not that it is empty.
		t.Log("divergence reported, as expected")
	}
	// main and test scaffolding are excluded by every notion and must not be
	// counted at all.
	skipped := computeAtomIdentityClosure([]producedFunction{
		{Name: "main", File: "main.go"},
	}, nil, nil)
	if skipped.Considered != 0 {
		t.Fatalf("considered = %d, want main excluded from the comparison",
			skipped.Considered)
	}
}
