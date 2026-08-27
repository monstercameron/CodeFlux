package redact

import (
	"go/parser"
	"go/token"
	"testing"
)

// PIPE-171-V2: the PIPE-151cm fix carved `:=` out of the labelled rules but
// left plain `=`, so Go that assigns a Go keyword or predeclared identifier to
// a credential-named target was still rewritten into unparseable text:
//
//	for token = range tokens {   ->  for token: [REDACTED] tokens {
//	type Secret = string         ->  type Secret: [REDACTED]
//	secret = nil                 ->  secret: [REDACTED]
//
// That is the same corruption that cost rung 6 two of its three atom
// registrations, reached through `=` instead of `:=`. A value that is exactly
// a Go keyword or predeclared identifier is never credential material, so
// declining those redactions cannot hide a secret.

func TestPIPE171V2GoKeywordValuesAreNotCredentials(t *testing.T) {
	pipeline := pipe151cmPipeline(t)
	source := `package main

// Secret is an alias, not a credential.
type Secret = string

func drain(tokens []string) {
	var token string
	for token = range tokens {
		_ = token
	}
	var secret []byte
	defer func() { secret = nil }()
	password := len(tokens) > 0
	if password == true {
		return
	}
}
`
	result, err := pipeline.Redact(BoundaryLogPersistence, source)
	if err != nil {
		t.Fatal(err)
	}
	if result.Text != source {
		t.Fatalf("Go keyword values were redacted as credentials:\n%s", result.Text)
	}
	if result.Report.Redactions != 0 {
		t.Fatalf("declined redactions were still counted: %d", result.Report.Redactions)
	}
	files := token.NewFileSet()
	if _, err := parser.ParseFile(files, "", []byte(result.Text), parser.SkipObjectResolution); err != nil {
		t.Fatalf("sanitized Go source no longer parses: %v", err)
	}
}

// TestPIPE171V2KeywordCarveOutDoesNotReachRealValues keeps the carve-out
// narrow: only a value that is exactly a keyword is spared.
func TestPIPE171V2KeywordCarveOutDoesNotReachRealValues(t *testing.T) {
	pipeline := pipe151cmPipeline(t)
	for _, fixture := range []string{
		`password: nilhunter2-fixture-value`,
		`token=range-hunter2-fixture-value`,
		`secret = stringhunter2-fixture-value`,
	} {
		result, err := pipeline.Redact(BoundaryLogPersistence, fixture)
		if err != nil {
			t.Fatal(err)
		}
		if result.Text == fixture {
			t.Fatalf("keyword-prefixed credential was spared: %q", fixture)
		}
	}
}
