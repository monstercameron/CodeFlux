// Package redact removes credential material before persistence or delivery.
package redact

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"codeflux.dev/codeflux/internal/credentials"
)

const (
	Marker          = "[REDACTED]"
	truncatedMarker = "[TRUNCATED]"
	maxSecretBytes  = 2560
)

// Boundary identifies one mandatory redaction destination.
type Boundary string

const (
	BoundaryPromptPersistence Boundary = "prompt-persistence"
	BoundaryLogPersistence    Boundary = "log-persistence"
	BoundaryUIDelivery        Boundary = "ui-delivery"
	BoundaryDiagnosticExport  Boundary = "diagnostic-export"
)

// Limits bounds raw input before processing and redacted output afterward.
type Limits struct {
	MaximumInputBytes  int
	MaximumOutputBytes int
}

// Report is safe redaction metadata with no source content or span lengths.
type Report struct {
	Boundary        Boundary `json:"boundary"`
	Redactions      uint64   `json:"redactions"`
	InputTruncated  bool     `json:"input_truncated"`
	OutputTruncated bool     `json:"output_truncated"`
	EntropyEnabled  bool     `json:"entropy_enabled"`
}

// Result is one bounded redacted value.
type Result struct {
	Text   string
	Report Report
}

// Pipeline owns exact loaded values and common secret patterns.
type Pipeline struct {
	mu     sync.RWMutex
	exact  [][]byte
	limits Limits
	closed bool
}

// NewPipeline copies currently loaded credentials into the exact-match set.
func NewPipeline(loaded []credentials.Secret, limits Limits) (*Pipeline, error) {
	if limits.MaximumInputBytes < 4096 ||
		limits.MaximumOutputBytes < 1024 ||
		limits.MaximumOutputBytes > limits.MaximumInputBytes {
		return nil, errors.New("redaction limits are invalid")
	}
	pipeline := &Pipeline{limits: limits}
	for _, secret := range loaded {
		if err := secret.Use(func(value []byte) error {
			if len(value) > 0 {
				pipeline.exact = append(pipeline.exact, append([]byte(nil), value...))
			}
			return nil
		}); err != nil {
			pipeline.Close()
			return nil, err
		}
	}
	sort.Slice(pipeline.exact, func(left, right int) bool {
		return len(pipeline.exact[left]) > len(pipeline.exact[right])
	})
	return pipeline, nil
}

// Close clears the pipeline's owned exact-match material.
func (pipeline *Pipeline) Close() {
	if pipeline == nil {
		return
	}
	pipeline.mu.Lock()
	defer pipeline.mu.Unlock()
	for _, value := range pipeline.exact {
		clear(value)
	}
	pipeline.exact = nil
	pipeline.closed = true
}

// Redact applies the same pipeline at every supported boundary.
func (pipeline *Pipeline) Redact(boundary Boundary, input string) (Result, error) {
	if !boundary.valid() {
		return Result{}, errors.New("redaction boundary is invalid")
	}
	pipeline.mu.RLock()
	defer pipeline.mu.RUnlock()
	if pipeline.closed {
		return Result{}, errors.New("redaction pipeline is closed")
	}
	bounded, inputTruncated := boundInput([]byte(input), pipeline.limits.MaximumInputBytes)
	text := strings.ToValidUTF8(string(bounded), "\uFFFD")
	var count uint64
	for _, exact := range pipeline.exact {
		replacementCount := bytes.Count([]byte(text), exact)
		if replacementCount == 0 {
			continue
		}
		text = strings.ReplaceAll(text, string(exact), Marker)
		count += uint64(replacementCount)
	}
	for _, pattern := range patterns {
		var replacements int
		text = pattern.expression.ReplaceAllStringFunc(text, func(match string) string {
			// A replace function declines by returning the match unchanged;
			// a declined match is not a redaction and must not be counted.
			replaced := pattern.replace(match)
			if replaced != match {
				replacements++
			}
			return replaced
		})
		count += uint64(replacements)
	}
	text, outputTruncated := boundOutput(text, pipeline.limits.MaximumOutputBytes)
	return Result{
		Text: text,
		Report: Report{
			Boundary:        boundary,
			Redactions:      count,
			InputTruncated:  inputTruncated,
			OutputTruncated: outputTruncated,
			EntropyEnabled:  false,
		},
	}, nil
}

// Stream buffers a bounded sequence of raw chunks and redacts them together so
// a secret split at any chunk boundary is still matched.
type Stream struct {
	pipeline  *Pipeline
	boundary  Boundary
	buffer    []byte
	truncated bool
	finalized bool
}

// NewStream constructs a bounded chunk accumulator.
func (pipeline *Pipeline) NewStream(boundary Boundary) (*Stream, error) {
	if !boundary.valid() {
		return nil, errors.New("redaction boundary is invalid")
	}
	return &Stream{pipeline: pipeline, boundary: boundary}, nil
}

// Write adds raw bytes up to the pre-redaction input bound.
func (stream *Stream) Write(chunk []byte) (int, error) {
	if stream.finalized {
		return 0, errors.New("redaction stream is finalized")
	}
	accepted := len(chunk)
	remaining := stream.pipeline.limits.MaximumInputBytes - len(stream.buffer)
	if remaining <= 0 {
		stream.truncated = true
		return accepted, nil
	}
	if len(chunk) > remaining {
		stream.buffer = append(stream.buffer, chunk[:remaining]...)
		stream.truncated = true
		return accepted, nil
	}
	stream.buffer = append(stream.buffer, chunk...)
	return accepted, nil
}

// Finalize returns the single bounded redacted result.
func (stream *Stream) Finalize() (Result, error) {
	if stream.finalized {
		return Result{}, errors.New("redaction stream is finalized")
	}
	stream.finalized = true
	input := stream.buffer
	if stream.truncated {
		input, _ = boundInput(append(input, 0), stream.pipeline.limits.MaximumInputBytes)
	}
	result, err := stream.pipeline.Redact(stream.boundary, string(input))
	if err != nil {
		return Result{}, err
	}
	result.Report.InputTruncated = result.Report.InputTruncated || stream.truncated
	return result, nil
}

// RedactFields copies and redacts structured values before JSON serialization.
func (pipeline *Pipeline) RedactFields(
	boundary Boundary,
	fields map[string]any,
) ([]byte, Report, error) {
	if !boundary.valid() {
		return nil, Report{}, errors.New("redaction boundary is invalid")
	}
	report := Report{Boundary: boundary}
	redacted, err := pipeline.redactStructured(boundary, fields, &report)
	if err != nil {
		return nil, Report{}, err
	}
	encoded, err := json.Marshal(redacted)
	if err != nil {
		return nil, Report{}, fmt.Errorf("serialize redacted fields: %w", err)
	}
	if len(encoded) > pipeline.limits.MaximumOutputBytes {
		encoded = []byte(`{"redacted":true,"truncated":true}`)
		report.OutputTruncated = true
	}
	report.EntropyEnabled = false
	return encoded, report, nil
}

func (pipeline *Pipeline) redactStructured(
	boundary Boundary,
	value any,
	report *Report,
) (any, error) {
	switch typed := value.(type) {
	case map[string]any:
		result := make(map[string]any, len(typed))
		for key, child := range typed {
			if sensitiveFieldName(key) {
				result[key] = Marker
				report.Redactions++
				continue
			}
			redacted, err := pipeline.redactStructured(boundary, child, report)
			if err != nil {
				return nil, err
			}
			result[key] = redacted
		}
		return result, nil
	case []any:
		result := make([]any, len(typed))
		for index, child := range typed {
			redacted, err := pipeline.redactStructured(boundary, child, report)
			if err != nil {
				return nil, err
			}
			result[index] = redacted
		}
		return result, nil
	case []string:
		result := make([]any, len(typed))
		for index, child := range typed {
			redacted, err := pipeline.redactStructured(boundary, child, report)
			if err != nil {
				return nil, err
			}
			result[index] = redacted
		}
		return result, nil
	case string:
		redacted, err := pipeline.Redact(boundary, typed)
		if err != nil {
			return nil, err
		}
		report.Redactions += redacted.Report.Redactions
		report.InputTruncated = report.InputTruncated || redacted.Report.InputTruncated
		report.OutputTruncated = report.OutputTruncated || redacted.Report.OutputTruncated
		return redacted.Text, nil
	case nil, bool,
		int, int8, int16, int32, int64,
		uint, uint8, uint16, uint32, uint64,
		float32, float64,
		json.Number:
		return typed, nil
	default:
		return nil, fmt.Errorf("unsupported structured field type %T", value)
	}
}

func (boundary Boundary) valid() bool {
	switch boundary {
	case BoundaryPromptPersistence,
		BoundaryLogPersistence,
		BoundaryUIDelivery,
		BoundaryDiagnosticExport:
		return true
	default:
		return false
	}
}

type secretPattern struct {
	expression *regexp.Regexp
	replace    func(string) string
}

var patterns = []secretPattern{
	{
		expression: regexp.MustCompile(`(?s)-----BEGIN [^-]{0,64}PRIVATE KEY-----.*?-----END [^-]{0,64}PRIVATE KEY-----`),
		replace:    func(string) string { return Marker },
	},
	{
		expression: regexp.MustCompile(`(?i)\bBearer\s+(?:"[^"\r\n]{8,}"|'[^'\r\n]{8,}'|[A-Za-z0-9._~+/=-]{8,})`),
		replace: func(match string) string {
			index := strings.IndexAny(match, " \t")
			if index < 0 {
				return Marker
			}
			return match[:index] + " " + Marker
		},
	},
	// PIPE-151cm: `:=` is a short-declaration operator in produced Go, not a
	// key-value separator, so after `:=` only a quoted literal is a secret (a
	// literal credential assigned in code), and a bare value never starts
	// with `=` — otherwise `token := range tokens` reads as label `token`,
	// separator `:`, value `=`, and the sanitized source no longer parses.
	// Rung 6 lost 2 of 3 atom registrations to exactly that corruption.
	{
		expression: regexp.MustCompile(`(?i)\b(authorization|x-api-key|api[-_ ]?key)\s*(?::=\s*(?:"[^"\r\n]{8,}"|'[^'\r\n]{8,}')|[:=]\s*(?:"[^"\r\n]{8,}"|'[^'\r\n]{8,}'|[^\s,;=][^\s,;]{7,}))`),
		replace:    labelledSecretReplacement,
	},
	{
		expression: regexp.MustCompile(`\bsk-(?:proj-|ant-)?[A-Za-z0-9_-]{16,}\b`),
		replace:    func(string) string { return Marker },
	},
	{
		expression: regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{20,}\b`),
		replace:    func(string) string { return Marker },
	},
	// GitHub fine-grained personal access tokens, which do not match the
	// classic gh*_ shape above.
	{
		expression: regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}\b`),
		replace:    func(string) string { return Marker },
	},
	// AWS access key IDs. The prefix set is AWS's own documented list of
	// unique identifier prefixes for long- and short-lived keys.
	{
		expression: regexp.MustCompile(`\b(?:AKIA|ASIA|AGPA|AIDA|AROA|AIPA|ANPA|ANVA|ABIA)[0-9A-Z]{16}\b`),
		replace:    func(string) string { return Marker },
	},
	// AWS secret access keys are 40 characters of unlabelled base64, which
	// is far too generic to match on shape alone without redacting ordinary
	// hashes and identifiers. Match the labelled form instead, which is how
	// they appear in configuration, environment dumps, and pasted output.
	{
		expression: regexp.MustCompile(`(?i)\baws_?secret_?access_?key\s*[:=]\s*(?:"[^"\r\n]+"|'[^'\r\n]+'|[^\s,;]+)`),
		replace:    labelledSecretReplacement,
	},
	// Google API keys.
	{
		expression: regexp.MustCompile(`\bAIza[0-9A-Za-z_\-]{35}\b`),
		replace:    func(string) string { return Marker },
	},
	// Slack bot, user, app, refresh, and legacy tokens.
	{
		expression: regexp.MustCompile(`\bxox[baprse]-[0-9A-Za-z\-]{10,}\b`),
		replace:    func(string) string { return Marker },
	},
	// JSON Web Tokens. Three base64url segments with the standard
	// `{"alg"` / `{"typ"` header prefix, so ordinary dotted identifiers are
	// not swept up.
	{
		expression: regexp.MustCompile(`\beyJ[A-Za-z0-9_\-]{8,}\.eyJ[A-Za-z0-9_\-]{8,}\.[A-Za-z0-9_\-]{8,}\b`),
		replace:    func(string) string { return Marker },
	},
	// Credentials embedded in a URI authority, e.g. a database connection
	// string. Only the password segment is replaced so the scheme, user, and
	// host stay legible for diagnostics.
	{
		expression: regexp.MustCompile(`\b([a-zA-Z][a-zA-Z0-9+.\-]*://[^\s:@/]+):[^\s@/]+@`),
		replace: func(match string) string {
			separator := strings.LastIndex(match, ":")
			if separator < 0 {
				return Marker
			}
			return match[:separator] + ":" + Marker + "@"
		},
	},
	// Labelled passwords in configuration, environment output, and pasted
	// command lines. Deliberately broad: over-redacting a non-secret value
	// costs legibility, under-redacting one leaks a credential.
	//
	// PIPE-151cm: the same `:=`/`=`-start carve-out as the api-key rule
	// above. A Go loop or declaration whose variable is named token, secret,
	// or password (`for _, token := range tokens`, `if token == expected`)
	// is code, not a credential, and redacting the `=` corrupted every
	// sanitized source that used those names. A quoted literal after `:=`
	// stays redacted — that IS a credential written into code.
	{
		expression: regexp.MustCompile(`(?i)\b(password|passwd|pwd|secret|token)\s*(?::=\s*(?:"[^"\r\n]+"|'[^'\r\n]+')|[:=]\s*(?:"[^"\r\n]+"|'[^'\r\n]+'|[^\s,;=][^\s,;]*))`),
		replace:    labelledSecretReplacement,
	},
}

// labelledSecretReplacement keeps a `label: ` prefix and replaces only the
// value, so redacted output still says which setting was present.
func labelledSecretReplacement(match string) string {
	index := strings.IndexAny(match, ":=")
	if index < 0 {
		return Marker
	}
	trailing := unmatchedTrailingDelimiters(match[index:])
	value := labelledValueOf(match[index:], trailing)
	if goReservedValues[value] || alreadyRedactedValue(value) {
		return match
	}
	return strings.TrimSpace(match[:index]) + ": " + Marker + trailing
}

// goReservedValues are Go keywords and predeclared identifiers that can stand
// alone as the whole right-hand side of an assignment.
//
// PIPE-171-V2: PIPE-151cm carved `:=` out of the labelled rules, but plain `=`
// still read as a key-value separator, so `for token = range tokens`,
// `type Secret = string`, and `secret = nil` were rewritten into text that no
// longer parsed — the identical rung-6 corruption reached through `=`. A value
// that is exactly one of these is Go syntax, never credential material, so
// declining the redaction cannot hide a secret. The carve-out is deliberately
// exact-match: `password: nilhunter2` is still redacted in full.
var goReservedValues = map[string]bool{
	"break": true, "case": true, "chan": true, "const": true, "continue": true,
	"default": true, "defer": true, "else": true, "fallthrough": true,
	"for": true, "func": true, "go": true, "goto": true, "if": true,
	"import": true, "interface": true, "map": true, "package": true,
	"range": true, "return": true, "select": true, "struct": true,
	"switch": true, "type": true, "var": true,
	"nil": true, "true": true, "false": true, "iota": true,
	"any": true, "bool": true, "byte": true, "comparable": true,
	"complex64": true, "complex128": true, "error": true, "float32": true,
	"float64": true, "int": true, "int8": true, "int16": true, "int32": true,
	"int64": true, "rune": true, "string": true, "uint": true, "uint8": true,
	"uint16": true, "uint32": true, "uint64": true, "uintptr": true,
}

// alreadyRedactedValue reports whether a labelled value has already been
// through this pipeline and carries nothing further to remove.
//
// PIPE-171-V2: found by FuzzPIPE171V2LabelledSecretNeverSurvives. The quoted
// branch stops at the closing quote, so `token="…"#` redacts to
// `token: [REDACTED]#`; the unquoted branch stops only at whitespace, so a
// second pass over that same text matched `[REDACTED]#` and dropped the `#`.
// Redaction runs at more than one boundary over the same text, so a value that
// keeps losing a character per pass is a defect.
//
// The remainder must carry no letter or digit. Refusing to re-redact anything
// after a marker would hand untrusted model output an evasion — emitting
// `password: [REDACTED]realsecret` would preserve the secret — so only
// punctuation, which is surrounding structure rather than credential material,
// makes the value a fixed point.
func alreadyRedactedValue(value string) bool {
	remainder, found := strings.CutPrefix(value, Marker)
	if !found {
		return false
	}
	for _, character := range remainder {
		if unicode.IsLetter(character) || unicode.IsDigit(character) {
			return false
		}
	}
	return true
}

// labelledValueOf returns the matched value with its separator, surrounding
// whitespace, and unmatched trailing delimiters removed.
func labelledValueOf(separatorAndValue string, trailing string) string {
	value := strings.TrimSuffix(separatorAndValue, trailing)
	value = strings.TrimSpace(value)
	value = strings.TrimLeft(value, ":=")
	return strings.TrimSpace(value)
}

// closingDelimiters and openingDelimiters are index-aligned: the opener that
// balances closingDelimiters[i] is openingDelimiters[i].
const (
	closingDelimiters = ")]}\"'`"
	openingDelimiters = "([{\"'`"
)

// unmatchedTrailingDelimiters returns the trailing run of closing delimiters in
// the matched separator-and-value text that has no opener inside that text.
//
// PIPE-171-V2: the unquoted-value class stops only at whitespace, a comma, or a
// semicolon, so it absorbs whatever delimiter closes the construct the label
// sits inside — the quote ending a "token=%s" format string, the brace ending a
// Config{Token: userToken} literal, the paren ending a shell invocation. The
// sanitized text was then unbalanced, and produced Go carrying such a format
// string no longer parsed. Re-emitting those delimiters cannot re-emit secret
// material: a delimiter whose own opener lies inside the value belongs to the
// value and stops the scan, so only punctuation closing something opened before
// the label is restored.
func unmatchedTrailingDelimiters(value string) string {
	end := len(value)
	for end > 0 {
		last := value[end-1]
		position := strings.IndexByte(closingDelimiters, last)
		if position < 0 {
			return value[end:]
		}
		opener := openingDelimiters[position]
		body := value[:end-1]
		if opener == last {
			if strings.Count(body, string(last))%2 == 1 {
				return value[end:]
			}
		} else if strings.Count(body, string(opener)) > strings.Count(body, string(last)) {
			return value[end:]
		}
		end--
	}
	return value
}

func sensitiveFieldName(name string) bool {
	normalized := strings.ToLower(strings.ReplaceAll(name, "-", "_"))
	for _, fragment := range []string{
		"credential",
		"secret",
		"api_key",
		"access_token",
		"refresh_token",
		"password",
		"private_key",
		"authorization",
	} {
		if strings.Contains(normalized, fragment) {
			return true
		}
	}
	return false
}

func boundInput(input []byte, maximum int) ([]byte, bool) {
	if len(input) <= maximum {
		return input, false
	}
	keep := maximum - maxSecretBytes - len(truncatedMarker)
	if keep < 0 {
		keep = 0
	}
	keep = validUTF8Prefix(input, keep)
	result := append([]byte(nil), input[:keep]...)
	result = append(result, truncatedMarker...)
	return result, true
}

func boundOutput(output string, maximum int) (string, bool) {
	if len(output) <= maximum {
		return output, false
	}
	keep := maximum - len(truncatedMarker)
	if keep < 0 {
		keep = 0
	}
	keep = validUTF8Prefix([]byte(output), keep)
	return output[:keep] + truncatedMarker, true
}

func validUTF8Prefix(value []byte, maximum int) int {
	if maximum > len(value) {
		maximum = len(value)
	}
	for maximum > 0 && !utf8.Valid(value[:maximum]) {
		maximum--
	}
	return maximum
}
