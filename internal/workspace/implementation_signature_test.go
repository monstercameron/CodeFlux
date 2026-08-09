package workspace

import (
	"go/parser"
	"go/token"
	"testing"
)

// TestEXT016ImplementationEdgesCompareSignaturesNotMethodNames is the check that
// EXT-016 exists for.
//
// resolveImplementations used to match an interface to a concrete type whenever
// the two declared a method of the same NAME, ignoring parameters and results.
// In this repository `Validate` is declared 143 times, so that rule reported
// edges that are coincidences of vocabulary. This drives the real path -- parse,
// indexAST, resolveImplementations -- rather than building method sets by hand,
// because the signature has to survive AST extraction to be worth comparing.
//
// It is written to fail if the comparison is weakened back to names: the
// mismatched cases must produce no edge, AND the matching cases must produce one,
// so it cannot pass by reporting nothing at all.
func TestEXT016ImplementationEdgesCompareSignaturesNotMethodNames(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name   string
		source string
		want   bool
	}{
		{
			name: "identical signature implements",
			source: `package p
type Greeter interface{ Say(message string) error }
type service struct{}
func (s service) Say(message string) error { return nil }`,
			want: true,
		},
		{
			name: "parameter names differ but types match",
			source: `package p
type Greeter interface{ Say(message string) error }
type service struct{}
func (s service) Say(greeting string) error { return nil }`,
			want: true,
		},
		{
			name: "same name different parameter type",
			source: `package p
type Greeter interface{ Say(message string) error }
type service struct{}
func (s service) Say(message int) error { return nil }`,
			want: false,
		},
		{
			name: "same name different result",
			source: `package p
type Greeter interface{ Say(message string) error }
type service struct{}
func (s service) Say(message string) (string, error) { return "", nil }`,
			want: false,
		},
		{
			name: "same name extra parameter",
			source: `package p
type Greeter interface{ Say(message string) error }
type service struct{}
func (s service) Say(message string, loud bool) error { return nil }`,
			want: false,
		},
		{
			name: "variadic is not the same as a slice",
			source: `package p
type Greeter interface{ Say(parts ...string) error }
type service struct{}
func (s service) Say(parts []string) error { return nil }`,
			want: false,
		},
		{
			name: "every required method must match, not merely one",
			source: `package p
type Greeter interface{
	Say(message string) error
	Close() error
}
type service struct{}
func (s service) Say(message string) error { return nil }
func (s service) Close(force bool) error { return nil }`,
			want: false,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			got := implementationEdgesFor(t, testCase.source)
			if got != testCase.want {
				t.Fatalf(
					"service implements Greeter = %t, want %t, for:\n%s",
					got, testCase.want, testCase.source)
			}
		})
	}
}

// implementationEdgesFor reports whether `service` is recorded as implementing
// `Greeter` in the source, through the production indexing path.
func implementationEdgesFor(t *testing.T, source string) bool {
	t.Helper()

	fileSet := token.NewFileSet()
	parsed, err := parser.ParseFile(fileSet, "p.go", source, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	var result RepositoryMap
	definitions := make(map[string][]GoSymbol)
	typeMethods := make(map[string]methodSet)
	interfaceMethods := make(map[string]methodSet)
	indexAST(fileSet, "p.go", parsed, &result, definitions, typeMethods, interfaceMethods)

	return hasImplementation(
		resolveImplementations(interfaceMethods, typeMethods), "Greeter", "service")
}
