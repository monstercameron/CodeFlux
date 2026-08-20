package coordinator

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// P0: a comment cannot suppress coverage or turn mutations equivalent.
//
// The directive used to exempt a statement from the coverage obligation AND
// mark every mutant inside it equivalent, on the strength of free text the
// model wrote about its own code. Rung 145 shipped one above main's error
// branch and the obligation vanished. The claim must now be proven
// independently; where it cannot be, the obligation stands.

func claimsIn(t *testing.T, source string) []unreachableClaim {
	t.Helper()
	fileSet := token.NewFileSet()
	tree, err := parser.ParseFile(fileSet, "main.go", source, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	return collectUnreachableClaims("main.go", fileSet, tree)
}

// TestAnAssertedUnreachableClaimDoesNotExemptAnything is rung 145's own shape:
// a defensive branch the model declares impossible, with nothing establishing
// it. The reason is kept for a reviewer; the obligation is kept too.
func TestAnAssertedUnreachableClaimDoesNotExemptAnything(t *testing.T) {
	claims := claimsIn(t, `package main

import "os"

func run(w interface{ Write([]byte) (int, error) }) error { return nil }

func main() {
	//codeflux:unreachable The prescribed demonstration uses an operational stream.
	if err := run(os.Stdout); err != nil {
		os.Exit(1)
	}
}
`)
	if len(claims) != 1 {
		t.Fatalf("claims = %#v, want the one directive", claims)
	}
	if claims[0].Proven() {
		t.Fatalf("an asserted claim exempted itself with proof %q", claims[0].Proof)
	}
	if claims[0].Reason == "" {
		t.Fatal("the reason was dropped; a reviewer can no longer disagree with it")
	}
	report := describeUnprovenUnreachableClaims(claims)
	if !strings.Contains(report, "the obligation stands") {
		t.Fatalf("report = %q, want it to say the obligation is retained", report)
	}
}

// TestALanguageProvenUnreachableClaimIsHonoured: code after os.Exit in the same
// block genuinely cannot run, and no test could drive it however written.
func TestALanguageProvenUnreachableClaimIsHonoured(t *testing.T) {
	claims := claimsIn(t, `package main

import "os"

func fail() {
	os.Exit(1)
	//codeflux:unreachable os.Exit above never returns.
	println("never")
}
`)
	if len(claims) != 1 {
		t.Fatalf("claims = %#v, want one", claims)
	}
	if !claims[0].Proven() {
		t.Fatal("a statement after os.Exit was not recognised as unreachable")
	}
	if !strings.Contains(claims[0].Proof, "os.Exit") {
		t.Fatalf("proof = %q, want it to name the terminator", claims[0].Proof)
	}
	if describeUnprovenUnreachableClaims(claims) != "" {
		t.Fatal("a proven claim was reported as an outstanding obligation")
	}
}

// TestPanicAndFatalAlsoProve covers the other terminators, since a run that
// used log.Fatal would otherwise be told its genuinely dead code is live.
func TestPanicAndFatalAlsoProve(t *testing.T) {
	for name, terminator := range map[string]string{
		"panic":     `panic("x")`,
		"log.Fatal": `log.Fatal("x")`,
	} {
		claims := claimsIn(t, `package main

import "log"

var _ = log.Fatal

func fail() {
	`+terminator+`
	//codeflux:unreachable nothing after this runs.
	println("never")
}
`)
		if len(claims) != 1 || !claims[0].Proven() {
			t.Errorf("%s: claims = %#v, want one proven", name, claims)
		}
	}
}

// TestAReasonlessMarkerStillExemptsNothing preserves the older rule.
func TestAReasonlessMarkerStillExemptsNothing(t *testing.T) {
	claims := claimsIn(t, `package main

func f() {
	//codeflux:unreachable
	println("x")
}
`)
	if len(claims) != 0 {
		t.Fatalf("claims = %#v, want none: a marker with no reason is not reviewable", claims)
	}
}
