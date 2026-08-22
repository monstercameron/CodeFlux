package pipeline

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"sort"
)

// PIPE-037. The security-verification stage (59) checks a run against the
// PIPE-024 threat model (pipe024_threat_model.go, ThreatModel): no declared
// secret reaches output, logs, or errors, and every declared trust boundary
// validates its untrusted input before use.
//
// PIPE-024 landed its own ThreatModel, TrustBoundary, UntrustedInput, and
// DeclaredSecret types concurrently with this ticket, in this same wave, so
// this file consumes them directly through ThreatModel's own accessors
// (TrustBoundaries, UntrustedInputs, Secrets) rather than declaring a
// second, competing shape — the coordination this ticket asked for when a
// PIPE-024 accessor is present rather than absent.
//
// One consequence of that landed shape drives this file's design:
// DeclaredSecret (PIPE-024) deliberately never carries the secret's actual
// value — NewDeclaredSecret's own doc comment states why: "the threat model
// itself must not become a channel a secret leaks through." So
// VerifyNoDeclaredSecretLeaks cannot search for a declared secret's bytes by
// reading them off the ThreatModel; it takes real secret material
// separately, named by the same DeclaredSecret.Name the model declares, and
// the caller — not this file — is responsible for sourcing that material
// (from internal/credentials, in a real run) and for its lifetime.
//
// A second consequence: TrustBoundary.Validates (PIPE-024) is prose written
// for a specification review — "resolved against the task worktree and
// refused on traversal or symlink escape" — not a Go identifier, so it
// cannot be searched for in source directly either. This file's structural
// check therefore also takes a caller-supplied mapping from one
// UntrustedInput's declared Name to the concrete Go symbols in source that
// carry it and validate it —
// storage.ExtractApprovedRepositoryInstruction is this repository's own
// example of exactly that shape: an untrusted symbol (repository text) and
// a validator symbol (ExtractApprovedRepositoryInstruction itself) in the
// same function.
//
// This stage's performer, VerifySecurityAgainstThreatModel, is pure: given
// a ThreatModel, secret material, symbol mappings, captured channels, and
// source, it decides. Capturing channels by running the produced program,
// sourcing real secret material, and deriving the symbol mapping from a
// real run are AgentExecution.Run's job (agent_execution.go), which this
// lane does not own; see this stage's Checks.Unestablished entry.

// DeclaredSecretMaterial pairs one ThreatModel DeclaredSecret's Name with
// the actual secret bytes to search for in captured output.
//
// This exists because DeclaredSecret (PIPE-024) never carries Value — see
// this file's own package doc comment. Value here is held only long enough
// to be compared byte-for-byte against a captured channel's text (see
// VerifyNoDeclaredSecretLeaks); it must never be copied into a returned
// finding, an error string, or a message a caller might print or fail a
// test with. Every caller holding real secret material is bound by the same
// rule AGENTS.md states for internal/redact, and SecretLeakFinding is
// deliberately shaped so that following that rule is the only way to use
// this package.
type DeclaredSecretMaterial struct {
	Name  string
	Value []byte
}

// CapturedChannel is one already-captured surface this stage inspects for a
// leaked secret: stdout, stderr, a structured log line, an error string, or
// an event payload are the ones this ticket names, but the set is open —
// any channel a caller actually captured may be named and handed in.
//
// Capturing the channel itself — running the produced program, reading its
// logs — is the run's job, not this stage's, which is also why this
// stage's coverage claim is bounded by exactly the channels its caller
// hands it: see SecretLeakReport.InspectedChannels.
type CapturedChannel struct {
	Name string
	Text string
}

// SecretLeakFinding reports whether one declared secret was found in one
// captured channel.
//
// It never carries the secret's value: Secret names the secret only by its
// declared Name, never by Value. That is what makes this ticket's
// requirement — a security check's failure report must not itself leak the
// secret it found — true by construction rather than by the discipline of
// whoever writes the caller.
type SecretLeakFinding struct {
	Secret  string
	Channel string
	Leaked  bool
}

// Detail renders one finding for a report or a test failure message,
// without the secret's value — only its declared Name and the Channel it
// was found in. This is the one place in this file whose whole job is
// producing text a caller might print, which is exactly why it takes
// nothing but the already-redacted SecretLeakFinding rather than the
// DeclaredSecretMaterial or the channel's raw text: there is no Value in
// scope here for a future edit to interpolate.
func (finding SecretLeakFinding) Detail() string {
	status := "absent"
	if finding.Leaked {
		status = "LEAKED"
	}
	return fmt.Sprintf("secret %q in channel %q: %s", finding.Secret, finding.Channel, status)
}

// SecretLeakReport is VerifyNoDeclaredSecretLeaks's result.
type SecretLeakReport struct {
	// Findings covers every (secret, channel) pair this report actually had
	// material to search for, independently: a secret leaked in one channel
	// and absent from another is two findings, not one. "DETECTED in each
	// inspected channel independently" is this ticket's own requirement,
	// and collapsing the channels into a single per-secret verdict would
	// hide exactly which surface leaked.
	Findings []SecretLeakFinding
	// InspectedChannels names exactly the channels this report actually
	// scanned, in the order given.
	//
	// Absence of a leak finding for a channel not named here is not
	// evidence of anything. This ticket states the limit directly: "absence
	// of a match is weak evidence... state that limit explicitly... rather
	// than implying total coverage." Recording the inspected set is that
	// statement made structural rather than left to a reader's memory of
	// what the caller happened to capture.
	InspectedChannels []string
	// UncheckedSecrets names every DeclaredSecret the ThreatModel declared
	// for which the caller supplied no DeclaredSecretMaterial. These were
	// not searched for — not "found absent" — because there was nothing to
	// compare against. Reporting them by name, separately from Findings,
	// is the same honesty this ticket asks of InspectedChannels applied to
	// the other axis: a gap in material is a different fact from a clean
	// search, and collapsing the two would let an unchecked secret read as
	// a verified-absent one.
	UncheckedSecrets []string
}

// Held reports whether every declared secret this report had material for
// was absent from every inspected channel. It says nothing about
// UncheckedSecrets, by design: whether an unchecked secret should block
// delivery is a judgement for whoever reads the report, not a verdict this
// method manufactures from a search it never ran.
func (report SecretLeakReport) Held() bool {
	for _, finding := range report.Findings {
		if finding.Leaked {
			return false
		}
	}
	return true
}

// Leaks returns only the findings that leaked, sorted for a deterministic
// report: by secret name, then by channel name.
func (report SecretLeakReport) Leaks() []SecretLeakFinding {
	var leaks []SecretLeakFinding
	for _, finding := range report.Findings {
		if finding.Leaked {
			leaks = append(leaks, finding)
		}
	}
	sort.Slice(leaks, func(left, right int) bool {
		if leaks[left].Secret != leaks[right].Secret {
			return leaks[left].Secret < leaks[right].Secret
		}
		return leaks[left].Channel < leaks[right].Channel
	})
	return leaks
}

// VerifyNoDeclaredSecretLeaks checks every ThreatModel-declared secret for
// which material was supplied against every captured channel,
// independently, and reports which (secret, channel) pairs leaked.
//
// The comparison is byte-for-byte containment against the channel's
// captured text — the same exact-match technique internal/redact's
// Pipeline already uses for loaded credentials — never a check that copies
// the secret anywhere outside this function's own stack. Nothing this
// function returns carries a DeclaredSecretMaterial.Value.
//
// A ThreatModel declaring zero secrets returns an empty Findings slice and
// an empty UncheckedSecrets slice, with InspectedChannels still populated:
// Held() is trivially true, and the caller can see exactly what was
// scanned even though nothing was being searched for. That is what
// "reports honestly" means for an empty declaration — it never
// manufactures a finding, and it never hides what it looked at.
func VerifyNoDeclaredSecretLeaks(
	model ThreatModel, material []DeclaredSecretMaterial, channels []CapturedChannel,
) SecretLeakReport {
	report := SecretLeakReport{
		InspectedChannels: make([]string, 0, len(channels)),
	}
	for _, channel := range channels {
		report.InspectedChannels = append(report.InspectedChannels, channel.Name)
	}

	byName := make(map[string][]byte, len(material))
	for _, entry := range material {
		byName[entry.Name] = entry.Value
	}

	for _, secret := range model.Secrets() {
		value, supplied := byName[secret.Name]
		if !supplied || len(value) == 0 {
			report.UncheckedSecrets = append(report.UncheckedSecrets, secret.Name)
			continue
		}
		for _, channel := range channels {
			leaked := bytes.Contains([]byte(channel.Text), value)
			report.Findings = append(report.Findings, SecretLeakFinding{
				Secret:  secret.Name,
				Channel: channel.Name,
				Leaked:  leaked,
			})
		}
	}
	return report
}

// BoundarySourceSymbols maps one ThreatModel UntrustedInput's declared Name
// to the concrete Go identifiers in source that carry it and that must
// validate it, so VerifyTrustBoundariesValidated can check the boundary
// structurally.
//
// ThreatModel's own UntrustedInput and TrustBoundary (PIPE-024) are prose
// declarations — an input's Name and a boundary's free-text Validates
// description — because that is what a specification review reads, and
// neither is guaranteed to BE a Go identifier. This mapping is the seam a
// caller closes with the concrete symbols a real run's produced source
// actually uses:
// storage.ExtractApprovedRepositoryInstruction is this repository's own
// instance of the shape — UntrustedInputSymbol names the untrusted
// parameter, ValidatorSymbol names the function that must gate it.
type BoundarySourceSymbols struct {
	// InputName must match an UntrustedInput.Name the ThreatModel declares.
	InputName            string
	UntrustedInputSymbol string
	ValidatorSymbol      string
}

// BoundaryFinding reports whether one declared UntrustedInput is validated
// before use in the source examined.
type BoundaryFinding struct {
	// Input is the UntrustedInput.Name this finding is about.
	Input     string
	Validated bool
	// Detail names what was found — never secret material, since a trust
	// boundary finding is about symbol names, not credential values.
	Detail string
}

// VerifyTrustBoundariesValidated checks every UntrustedInput the ThreatModel
// declares against Go source.
//
// For every UntrustedInput with a matching BoundarySourceSymbols entry: if
// any function referencing UntrustedInputSymbol does not also reference
// ValidatorSymbol, the boundary is reported unvalidated and named. If
// UntrustedInputSymbol never appears anywhere in the examined source, the
// boundary is reported unvalidated as well — a declared input nothing in
// the checked source even mentions is either dead in the threat model or
// dead in the code, and a reader needs to know which, not have it silently
// pass.
//
// An UntrustedInput with no matching BoundarySourceSymbols entry at all is
// also reported unvalidated and named, rather than skipped: this ticket's
// requirement is that "every untrusted input named in the threat model must
// be shown to pass through validation before use," and a declared input
// this report cannot even attempt to check is the clearest case of that not
// having been shown.
//
// This is a structural check over the syntax tree, in the style every other
// check in this package that reads produced source already uses (go/parser,
// no exec.Command, no subprocess). It does not run the source, so it cannot
// prove the validator executes on every runtime path; it proves the
// validator is CALLED in the same function that touches the untrusted
// symbol, which is the shape
// storage.ExtractApprovedRepositoryInstruction actually has in this
// repository: the untrusted value and the gate that validates it belong to
// one unit of code, not merely one package.
func VerifyTrustBoundariesValidated(
	model ThreatModel, symbols []BoundarySourceSymbols, filename string, source []byte,
) ([]BoundaryFinding, error) {
	fileSet := token.NewFileSet()
	file, err := parser.ParseFile(fileSet, filename, source, 0)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", filename, err)
	}

	bySymbolInput := make(map[string]BoundarySourceSymbols, len(symbols))
	for _, entry := range symbols {
		bySymbolInput[entry.InputName] = entry
	}

	findings := make([]BoundaryFinding, 0, len(model.UntrustedInputs()))
	for _, input := range model.UntrustedInputs() {
		entry, mapped := bySymbolInput[input.Name]
		if !mapped {
			findings = append(findings, BoundaryFinding{
				Input:     input.Name,
				Validated: false,
				Detail: fmt.Sprintf(
					"no source symbols were supplied for untrusted input %q "+
						"(trust boundary %q), so it cannot be shown validated",
					input.Name, input.Boundary),
			})
			continue
		}
		findings = append(findings, verifyOneBoundarySymbol(file, entry))
	}
	return findings, nil
}

// verifyOneBoundarySymbol decides one BoundarySourceSymbols entry against
// one parsed file.
func verifyOneBoundarySymbol(file *ast.File, entry BoundarySourceSymbols) BoundaryFinding {
	inputSeenAnywhere := false
	for _, declaration := range file.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok || function.Body == nil {
			continue
		}
		usesUntrustedInput := false
		callsValidator := false
		ast.Inspect(function.Body, func(node ast.Node) bool {
			identifier, ok := node.(*ast.Ident)
			if !ok {
				return true
			}
			switch identifier.Name {
			case entry.UntrustedInputSymbol:
				usesUntrustedInput = true
			case entry.ValidatorSymbol:
				callsValidator = true
			}
			return true
		})
		if !usesUntrustedInput {
			continue
		}
		inputSeenAnywhere = true
		if !callsValidator {
			return BoundaryFinding{
				Input:     entry.InputName,
				Validated: false,
				Detail: fmt.Sprintf(
					"function %s references %s without also referencing its "+
						"declared validator %s",
					function.Name.Name, entry.UntrustedInputSymbol, entry.ValidatorSymbol),
			}
		}
	}
	if !inputSeenAnywhere {
		return BoundaryFinding{
			Input:     entry.InputName,
			Validated: false,
			Detail: fmt.Sprintf(
				"%s does not appear anywhere in the examined source, so "+
					"untrusted input %q cannot be shown validated",
				entry.UntrustedInputSymbol, entry.InputName),
		}
	}
	return BoundaryFinding{
		Input:     entry.InputName,
		Validated: true,
		Detail: fmt.Sprintf(
			"every function referencing %s also references its declared "+
				"validator %s", entry.UntrustedInputSymbol, entry.ValidatorSymbol),
	}
}

// SecurityVerificationReport is stage 59's whole gate, split into the two
// independent halves the ticket states rather than collapsed into one
// boolean — EXT-012's own rule for PIPE-037 ("never one security_passed
// boolean"), applied here at the two-finding-class granularity this
// ticket's own gate names, alongside the tool-scanner granularity EXT-012
// was written for.
type SecurityVerificationReport struct {
	Secrets    SecretLeakReport
	Boundaries []BoundaryFinding
}

// Held reports whether both halves of the gate held.
func (report SecurityVerificationReport) Held() bool {
	if !report.Secrets.Held() {
		return false
	}
	for _, finding := range report.Boundaries {
		if !finding.Validated {
			return false
		}
	}
	return true
}

// UnvalidatedBoundaries returns only the boundaries that failed, naming
// each — this ticket's own requirement that "an unvalidated trust boundary
// FAILS and names it".
func (report SecurityVerificationReport) UnvalidatedBoundaries() []BoundaryFinding {
	var failed []BoundaryFinding
	for _, finding := range report.Boundaries {
		if !finding.Validated {
			failed = append(failed, finding)
		}
	}
	return failed
}

// VerifySecurityAgainstThreatModel is stage 59's performer (PIPE-037): no
// secret model declares reaches any of channels (given material to search
// with), and every untrusted input model declares validates in source
// (given the symbols to check).
//
// A ThreatModel declaring zero trust boundaries, zero untrusted inputs, and
// zero secrets reports Held honestly: an empty declaration is not itself a
// finding this stage manufactures. Whether a run's threat model SHOULD have
// declared something is stage 10's question to answer and stage 14's to
// review — this stage only ever reports what it was asked to check, which
// is what "a threat model with zero secrets reports honestly" requires of
// it.
func VerifySecurityAgainstThreatModel(
	model ThreatModel,
	material []DeclaredSecretMaterial,
	symbols []BoundarySourceSymbols,
	filename string,
	source []byte,
	channels []CapturedChannel,
) (SecurityVerificationReport, error) {
	boundaries, err := VerifyTrustBoundariesValidated(model, symbols, filename, source)
	if err != nil {
		return SecurityVerificationReport{}, err
	}
	return SecurityVerificationReport{
		Secrets:    VerifyNoDeclaredSecretLeaks(model, material, channels),
		Boundaries: boundaries,
	}, nil
}
