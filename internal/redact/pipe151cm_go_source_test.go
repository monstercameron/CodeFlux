package redact

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// PIPE-151cm: the labelled-credential rules read Go's `:=` short-declaration
// operator as a key-value separator, so `for _, token := range tokens` became
// `for _, token: [REDACTED] range tokens` and the sanitized source no longer
// parsed — rung 6 lost 2 of its 3 atom registrations to exactly that
// corruption ("parse sanitized source: 77:6: expected 1 expression"). `:=` is
// code: only a quoted literal after it is a credential, and a bare value
// never starts with `=`.

func pipe151cmPipeline(t *testing.T) *Pipeline {
	t.Helper()
	pipeline, err := NewPipeline(nil, Limits{
		MaximumInputBytes:  32 * 1024,
		MaximumOutputBytes: 16 * 1024,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pipeline.Close)
	return pipeline
}

func TestPIPE151cmGoSourceUsingCredentialNamedVariablesSurvivesRedaction(t *testing.T) {
	pipeline := pipe151cmPipeline(t)
	source := `package main

import "strings"

func evaluate(tokens []string) (string, bool) {
	for index, token := range tokens {
		lowerToken := strings.ToLower(token)
		if token == "expected" || index == 0 {
			return lowerToken, true
		}
	}
	secret := deriveLabel()
	password, ok := lookup(secret)
	if password == secret {
		return password, ok
	}
	return secret, false
}
`
	result, err := pipeline.Redact(BoundaryLogPersistence, source)
	if err != nil {
		t.Fatal(err)
	}
	if result.Text != source {
		t.Fatalf("credential-named Go variables were rewritten:\n%s", result.Text)
	}
	files := token.NewFileSet()
	if _, err := parser.ParseFile(files, "", []byte(result.Text), parser.SkipObjectResolution); err != nil {
		t.Fatalf("sanitized Go source no longer parses: %v", err)
	}
}

func TestPIPE151cmLiteralSecretsStayRedacted(t *testing.T) {
	pipeline := pipe151cmPipeline(t)
	for _, fixture := range []string{
		`token := "hunter2-fixture-value"`, // a literal credential written into code
		`password: hunter2-fixture-value`,
		`token=hunter2-fixture-value`,
		`secret = 'hunter2-fixture-value'`,
		`api_key = 0123456789abcdef`,
		`x-api-key: abcdefghijklmnop`,
	} {
		result, err := pipeline.Redact(BoundaryLogPersistence, fixture)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(result.Text, "hunter2-fixture-value") ||
			strings.Contains(result.Text, "0123456789abcdef") ||
			strings.Contains(result.Text, "abcdefghijklmnop") {
			t.Fatalf("labelled credential survived redaction: %q -> %q", fixture, result.Text)
		}
		if !strings.Contains(result.Text, Marker) {
			t.Fatalf("no redaction marker in %q -> %q", fixture, result.Text)
		}
	}
}
