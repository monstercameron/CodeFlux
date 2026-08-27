package redact

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// PIPE-171-V2 fuzz pass over the two directions the PIPE-151cm fix has to hold
// in at once:
//
//   - FuzzPIPE171V2GoSourceSurvivesRedaction generates realistic Go that puts
//     credential-named identifiers in every syntactic position a produced file
//     reaches — loop variables, receivers, parameters, results, struct field
//     declarations, backtick tags, raw strings, comments, channel receives,
//     multi-assignment — and requires the redacted text to be byte-identical
//     and still parse. This is the invariant rung 6 violated.
//
//   - FuzzPIPE171V2LabelledSecretNeverSurvives generates genuine labelled
//     secrets in configuration, environment, YAML, and command-line shapes and
//     requires that the secret never appears in the output. This is the
//     invariant the `:=` carve-out must not have widened a hole in.
//
// The two are deliberately fuzzed together: any narrowing that satisfies the
// first at the cost of the second fails here.

// goCredentialStatements each use credential-named identifiers but contain no
// credential and no credential label inside a string literal. Every one must
// survive redaction unchanged.
var goCredentialStatements = []string{
	"\tfor index, token := range tokens {\n\t\t_ = index\n\t\t_ = token\n\t}",
	"\tsecret, err := load()\n\t_ = secret\n\t_ = err",
	"\tif password == confirmation {\n\t\treturn\n\t}",
	"\tvar token string\n\tfor token = range tokens {\n\t\t_ = token\n\t}",
	"\tvar secret []byte\n\tdefer func() { secret = nil }()",
	"\ttokens = append(tokens, token)",
	"\ttokenLength := len(token)\n\t_ = tokenLength",
	"\tapiKey, ok := headers[\"X-Api-Key\"]\n\t_ = apiKey\n\t_ = ok",
	"\tif !equal(secret, expected) {\n\t\treturn\n\t}",
	"\tselect {\n\tcase token := <-updates:\n\t\t_ = token\n\t}",
	"\tgo func(token string) { _ = token }(current)",
	"\tvalues := []string{token, secret, password}\n\t_ = values",
	"\tlookup[token] = secret",
	"\tprefix := `raw-token-prefix`\n\t_ = prefix",
	"\t// token holds the caller supplied value, secret does not\n\t_ = token",
	"\t/* the api key and the password travel separately */\n\t_ = password",
	"\tswitch token {\n\tcase \"first\":\n\t\treturn\n\t}",
	"\tindex, token := 0, current\n\t_ = index\n\t_ = token",
	"\tif err := check(token); err != nil {\n\t\treturn\n\t}",
	"\tif password != confirmation && token != current {\n\t\treturn\n\t}",
}

// goCredentialLiteralStatements mention a credential label inside a string
// literal. Redaction is entitled to rewrite these — a pasted secret lands in
// exactly that position — but the result must still parse.
var goCredentialLiteralStatements = []string{
	"\tresult := fmt.Errorf(\"load token: %w\", errFailed)\n\t_ = result",
	"\tfmt.Println(\"password: \" + password)",
	"\tfmt.Println(\"token=%s\", current)",
	"\tnote := \"api_key = unset\"\n\t_ = note",
	"\tfmt.Println(`secret: none`)",
}

// goCredentialDeclarations are file-level forms carrying the same names.
var goCredentialDeclarations = []string{
	"type Secret = string",
	"type credentialStore struct {\n\tToken  string `json:\"token\"`\n\tSecret []byte `yaml:\"secret\"`\n}",
	"func (store *credentialStore) Token() string { return store.name }",
	"func rotate(token string, secret []byte) (apiKey string, err error) { return \"\", nil }",
	"const tokenPrefix = 12",
	"var passwordAttempts int",
}

// pickIndex advances a small xorshift so one fuzz input drives several
// independent, deterministic choices.
func pickIndex(seed *uint64, length int) int {
	*seed ^= *seed << 13
	*seed ^= *seed >> 7
	*seed ^= *seed << 17
	if *seed == 0 {
		*seed = 0x9e3779b97f4a7c15
	}
	return int(*seed % uint64(length))
}

const composedSignature = "func evaluate(tokens []string, headers map[string]string, " +
	"updates chan string, current string, confirmation string, password string, " +
	"expected []byte, lookup map[string]string, errFailed error) {\n"

func composeGoSource(seed uint64, statementCount, declarationCount, literalCount int) string {
	var builder strings.Builder
	builder.WriteString("package main\n\nimport \"fmt\"\n\n")
	for range declarationCount {
		builder.WriteString(goCredentialDeclarations[pickIndex(&seed, len(goCredentialDeclarations))])
		builder.WriteString("\n\n")
	}
	builder.WriteString(composedSignature)
	for range statementCount {
		builder.WriteString(goCredentialStatements[pickIndex(&seed, len(goCredentialStatements))])
		builder.WriteString("\n")
	}
	for range literalCount {
		builder.WriteString(goCredentialLiteralStatements[pickIndex(&seed, len(goCredentialLiteralStatements))])
		builder.WriteString("\n")
	}
	builder.WriteString("}\n")
	return builder.String()
}

func fuzzPipeline(t *testing.T) *Pipeline {
	t.Helper()
	pipeline, err := NewPipeline(nil, Limits{
		MaximumInputBytes:  1 << 20,
		MaximumOutputBytes: 1 << 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pipeline.Close)
	return pipeline
}

func FuzzPIPE171V2GoSourceSurvivesRedaction(f *testing.F) {
	f.Add(uint64(1), uint8(1), uint8(0))
	f.Add(uint64(0x9e3779b9), uint8(6), uint8(3))
	f.Add(uint64(0xdeadbeefcafe), uint8(20), uint8(6))
	f.Add(uint64(7), uint8(3), uint8(2))
	f.Add(uint64(0xfeedfacefeedface), uint8(23), uint8(5))

	f.Fuzz(func(t *testing.T, seed uint64, statementPicks uint8, declarationPicks uint8) {
		if seed == 0 {
			seed = 1
		}
		statements := 1 + int(statementPicks)%24

		declarations := int(declarationPicks) % 7
		source := composeGoSource(seed, statements, declarations, 0)
		withLiterals := composeGoSource(seed, statements, declarations, 1+int(declarationPicks)%5)

		files := token.NewFileSet()
		if _, err := parser.ParseFile(files, "", []byte(source), parser.SkipObjectResolution); err != nil {
			t.Fatalf("generated corpus is not valid Go, fix the generator: %v\n%s", err, source)
		}
		if _, err := parser.ParseFile(files, "", []byte(withLiterals), parser.SkipObjectResolution); err != nil {
			t.Fatalf("generated literal corpus is not valid Go, fix the generator: %v\n%s", err, withLiterals)
		}

		pipeline := fuzzPipeline(t)

		result, err := pipeline.Redact(BoundaryPromptPersistence, source)
		if err != nil {
			t.Fatal(err)
		}
		if result.Text != source {
			t.Fatalf("credential-named Go was rewritten with no secret present:\nwant:\n%s\ngot:\n%s", source, result.Text)
		}
		if result.Report.Redactions != 0 {
			t.Fatalf("redaction count %d on secret-free Go source", result.Report.Redactions)
		}

		literalResult, err := pipeline.Redact(BoundaryPromptPersistence, withLiterals)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := parser.ParseFile(files, "", []byte(literalResult.Text), parser.SkipObjectResolution); err != nil {
			t.Fatalf("redacting a credential label inside a string literal broke the source: %v\n%s", err, literalResult.Text)
		}
	})
}

var (
	fuzzSecretLabels = []string{
		"password", "passwd", "pwd", "secret", "token",
		"api_key", "api-key", "apikey", "API_KEY", "x-api-key",
		"authorization", "aws_secret_access_key", "Password", "SECRET",
	}
	fuzzSecretSeparators = []string{
		":", ": ", ":  ", " : ", "=", " = ", "\t= ", "=\t", " =",
	}
	fuzzSecretQuotes = []string{"", "\"", "'"}
	// A leading `#`, `;`, or whitespace keeps the label on a word boundary
	// without turning the fixture into a different construct.
	fuzzSecretFramingAlphabet = " \t\n#;"
	fuzzSecretAlphabet        = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_.+-/"
)

func keepOnly(value string, alphabet string) string {
	var builder strings.Builder
	for _, character := range value {
		if strings.ContainsRune(alphabet, character) {
			builder.WriteRune(character)
		}
	}
	return builder.String()
}

func FuzzPIPE171V2LabelledSecretNeverSurvives(f *testing.F) {
	f.Add(uint8(0), uint8(0), uint8(0), "hunter2-fixture-value", "", "")
	f.Add(uint8(4), uint8(4), uint8(1), "0123456789abcdefghij", "# ", "\n")
	f.Add(uint8(9), uint8(3), uint8(2), "AAAABBBBCCCCDDDD", "\t", " ; trailing")
	f.Add(uint8(11), uint8(1), uint8(0), "fixture.value+with/symbols", "\n", "\n\n")
	f.Add(uint8(13), uint8(8), uint8(0), "value-with-trailing-slash/", "#", "")

	f.Fuzz(func(t *testing.T, labelPick, separatorPick, quotePick uint8, secret, before, after string) {
		secret = keepOnly(secret, fuzzSecretAlphabet)
		secret = strings.TrimLeft(secret, "=")
		if len(secret) < 12 || goReservedValues[secret] {
			t.Skip()
		}
		before = keepOnly(before, fuzzSecretFramingAlphabet)
		after = keepOnly(after, fuzzSecretFramingAlphabet)

		label := fuzzSecretLabels[int(labelPick)%len(fuzzSecretLabels)]
		separator := fuzzSecretSeparators[int(separatorPick)%len(fuzzSecretSeparators)]
		quote := fuzzSecretQuotes[int(quotePick)%len(fuzzSecretQuotes)]
		input := before + label + separator + quote + secret + quote + after

		pipeline := fuzzPipeline(t)
		for _, boundary := range []Boundary{
			BoundaryPromptPersistence,
			BoundaryLogPersistence,
			BoundaryUIDelivery,
			BoundaryDiagnosticExport,
		} {
			result, err := pipeline.Redact(boundary, input)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(result.Text, secret) {
				t.Fatalf("labelled secret survived %s redaction: %q -> %q", boundary, input, result.Text)
			}
			if result.Report.Redactions == 0 {
				t.Fatalf("labelled secret redacted with a zero count: %q -> %q", input, result.Text)
			}
			// Redaction must be a fixed point: a second pass over already
			// sanitized text must not keep rewriting it.
			second, err := pipeline.Redact(boundary, result.Text)
			if err != nil {
				t.Fatal(err)
			}
			if second.Text != result.Text {
				t.Fatalf("redaction is not idempotent: %q -> %q -> %q", input, result.Text, second.Text)
			}
		}
	})
}
