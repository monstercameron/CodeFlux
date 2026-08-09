package coordinator

import (
	"reflect"
	"testing"
)

func TestLAD056_MultipleTargetsInOnePackageGetExactDistinctInvocations(t *testing.T) {
	worktree := t.TempDir()
	writeEchoFixture(t, worktree, "parser/parser_test.go", `package parser

import "testing"

// func FuzzMention(f *testing.F) is only a comment.
func FuzzParse(f *testing.F) {}
func FuzzCanonicalize(f *testing.F) {}
func FuzzWrongSignature(t *testing.T) {}
func helperFuzz(f *testing.F) {}
`)
	targets := fuzzTargetsInFiles(worktree, []string{"parser/parser_test.go"})
	want := []fuzzTarget{
		{Package: "./parser", Name: "FuzzCanonicalize"},
		{Package: "./parser", Name: "FuzzParse"},
	}
	if !reflect.DeepEqual(targets, want) {
		t.Fatalf("targets = %#v, want %#v", targets, want)
	}
	first := fuzzArguments(targets[0], 10)
	second := fuzzArguments(targets[1], 10)
	if first[2] != "-fuzz=^FuzzCanonicalize$" ||
		second[2] != "-fuzz=^FuzzParse$" {
		t.Fatalf("fuzz selectors are not exact and distinct: %v / %v", first, second)
	}
	if first[4] != "-parallel=4" || second[4] != "-parallel=4" {
		t.Fatalf("fuzz worker fan-out is not bounded: %v / %v", first, second)
	}
	if first[5] != "./parser" || second[5] != "./parser" {
		t.Fatalf("targets left their declaring package: %v / %v", first, second)
	}
}
