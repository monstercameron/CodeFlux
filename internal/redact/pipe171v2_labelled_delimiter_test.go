package redact

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// PIPE-171-V2: the labelled-credential rules take an unquoted value with the
// class `[^\s,;]*`, which happily swallows the closing delimiter that ends the
// construct the label sits inside. A Go format string mentioning `token=%s`
// lost its closing quote, and a composite literal field named Token lost its
// closing brace, so the sanitized source could not be re-parsed or even
// bracket-matched. Nothing of the secret is re-emitted: only a trailing run of
// delimiters that have no opener inside the matched value.

func TestPIPE171V2RedactionKeepsUnmatchedClosingDelimiters(t *testing.T) {
	pipeline := pipe151cmPipeline(t)
	for _, testCase := range []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "format string keeps its closing quote",
			input: `log.Printf("token=%s", tok)`,
			want:  `log.Printf("token: ` + Marker + `", tok)`,
		},
		{
			name:  "string concatenation keeps its closing quote",
			input: `errors.New("password: " + supplied)`,
			want:  `errors.New("password: ` + Marker + `" + supplied)`,
		},
		{
			name:  "composite literal keeps its closing brace",
			input: `cfg := Config{Token: userToken}`,
			want:  `cfg := Config{Token: ` + Marker + `}`,
		},
		{
			name:  "shell value keeps its closing paren and loses the secret",
			input: `run(password=hunter2-fixture-value)`,
			want:  `run(password: ` + Marker + `)`,
		},
		{
			name:  "a balanced call on the value side is left alone",
			input: `opts.Token = os.Getenv("TOK")`,
			want:  `opts.Token: ` + Marker,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			result, err := pipeline.Redact(BoundaryLogPersistence, testCase.input)
			if err != nil {
				t.Fatal(err)
			}
			if result.Text != testCase.want {
				t.Fatalf("redaction of %q\n got: %q\nwant: %q", testCase.input, result.Text, testCase.want)
			}
		})
	}
}

// TestPIPE171V2FormatStringMentioningACredentialStillParses is the
// consequence that matters: a produced Go file that merely logs a credential
// label survives redaction as parseable Go.
func TestPIPE171V2FormatStringMentioningACredentialStillParses(t *testing.T) {
	pipeline := pipe151cmPipeline(t)
	source := `package main

import "log"

func report(tok string, supplied string) {
	log.Printf("token=%s", tok)
	log.Printf("password: %s", supplied)
}
`
	result, err := pipeline.Redact(BoundaryLogPersistence, source)
	if err != nil {
		t.Fatal(err)
	}
	files := token.NewFileSet()
	if _, err := parser.ParseFile(files, "", []byte(result.Text), parser.SkipObjectResolution); err != nil {
		t.Fatalf("sanitized Go source no longer parses: %v\n%s", err, result.Text)
	}
	if strings.Contains(result.Text, `token=%s`) {
		t.Fatalf("labelled shape was not redacted at all: %q", result.Text)
	}
}
