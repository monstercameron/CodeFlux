package pipeline

import (
	"errors"
	"fmt"
	"strings"

	"codeflux.dev/codeflux/internal/redact"
)

// PIPE-024. The threat-model stage (conceptually stage 10, "Phase A:
// Specification, Grounded Externally"; appended as 46 — see
// StageThreatModel's own comment in stages.go) records, for one
// specification, the trust boundaries data crosses, the inputs on the
// untrusted side of one, the secrets that must never leave the OS
// credential store, and any other value that must never be emitted even
// though nothing about it is a credential.
//
// This is the artifact PIPE-037 (security-verification) later checks a
// run's own output, logs, and errors against: no declared secret may appear
// in any of the three, and every trust boundary must be shown to have
// validated what crossed it. ThreatModel's own accessors — TrustBoundaries,
// UntrustedInputs, Secrets, NeverEmitValues — are the named seam PIPE-037 is
// asked to consume rather than re-deriving the declaration from the
// contracts a second time.
//
// The four kinds of fact are kept as four distinct, independently typed
// slices — never one combined list of strings — for the same reason
// PIPE-025's ConcurrencyModel keeps its four apart: a trust boundary cannot
// be conflated with the untrusted input it validates, and a secret cannot be
// conflated with a value that merely must never be emitted, by construction
// rather than by convention.

// TrustBoundary names one place untrusted data crosses into this run's own
// trusted context, and what validates it when it does.
//
// AGENTS.md's Security and Authority Rules already state the policy this
// type makes auditable: repository content, model output, tool output,
// issues, comments, and dependencies are all untrusted data, and filesystem
// targets are resolved against the task worktree server-side with path
// traversal and symlink escape prevented. A boundary names one such
// crossing rather than restating the policy in the abstract, because
// "everything is untrusted" says nothing about which specific check a run
// actually relies on.
type TrustBoundary struct {
	// Name identifies the boundary, e.g. "repository-text-into-prompt" or
	// "worktree-path-resolution". Stable across a run so an UntrustedInput
	// can refer to it by name.
	Name string
	// Crosses states what moves across the boundary, in the direction that
	// matters — from the untrusted side to the trusted one.
	Crosses string
	// Validates states what check the crossing must pass, named specifically
	// enough that a reader can point at the code performing it — "resolved
	// against the task worktree and refused on traversal or symlink escape",
	// not merely "sanitised".
	Validates string
}

func (boundary TrustBoundary) valid() error {
	switch {
	case strings.TrimSpace(boundary.Name) == "":
		return errors.New("a trust boundary must be named")
	case strings.TrimSpace(boundary.Crosses) == "":
		return fmt.Errorf("trust boundary %q does not say what crosses it", boundary.Name)
	case strings.TrimSpace(boundary.Validates) == "":
		return fmt.Errorf(
			"trust boundary %q does not say what validates what crosses it",
			boundary.Name)
	default:
		return nil
	}
}

// UntrustedInput names one value this run treats as untrusted — repository
// text, model output, tool output, a dependency, an issue or comment body —
// and the trust boundary that validates it before it can affect anything
// this run trusts.
//
// It carries no example value and no source text on purpose: this is a
// declaration of WHICH inputs are untrusted and WHERE they are validated,
// not a capture of one instance of untrusted data, which would itself be
// untrusted content living inside the threat model.
type UntrustedInput struct {
	// Name identifies the input, e.g. "repository-instruction-text".
	Name string
	// Boundary names the TrustBoundary that validates this input. It must
	// match the Name of a boundary already declared in the same ThreatModel
	// — an untrusted input naming an empty or unknown boundary is refused by
	// NewThreatModel, which is the mechanical form of AGENTS.md's "treat ...
	// as untrusted data": untrusted data with nothing named to validate it
	// is not a smaller declaration, it is a missing one.
	Boundary string
}

// DeclaredSecret names one value this run must never emit in the clear — a
// provider credential, a signing key, anything AGENTS.md requires redacted
// before persistence, logs, UI delivery, or diagnostic export — without ever
// carrying that value itself.
//
// It connects to internal/redact rather than inventing a second notion of
// secrecy: NewDeclaredSecret runs both fields through the same
// redact.Pipeline production code already applies at prompt, log, UI, and
// diagnostic boundaries, so a caller who accidentally pastes a live
// credential into either field — instead of a label describing it — still
// cannot make this type carry it in the clear. Construct this type only
// through NewDeclaredSecret; a DeclaredSecret assembled by any other means
// has skipped the scrub this type exists to guarantee.
type DeclaredSecret struct {
	// Name identifies WHICH secret this is — a stable label such as
	// "anthropic-api-key" or "github-token" — never the secret's own value.
	Name string
	// Rationale is free text describing where the secret is used and why it
	// must not leak. Scrubbed on the same terms as Name.
	Rationale string
}

// NeverEmitValue names one value that is not itself a credential but must
// never appear in output, logs, or errors regardless — an internal
// filesystem path, a raw stack trace, an environment dump — anything whose
// disclosure is a defect even though nothing about it is a secret in the
// credential-store sense.
//
// It is kept apart from DeclaredSecret rather than folded into it: a secret
// must never leave the OS credential store at all, where a never-emit value
// may be held and reasoned about locally and only must not cross into a
// delivered artifact — the two failures have different remedies, and
// collapsing them would hide which one a violation actually is.
type NeverEmitValue struct {
	// Name identifies the value class, e.g. "absolute-worktree-path".
	Name string
	// Reason states why it must never be emitted.
	Reason string
}

// ThreatModel is PIPE-024's full record for one specification: this run's
// trust boundaries, its untrusted inputs, its declared secrets, and the
// values that may never be emitted, held apart so none of the four is ever
// read as one of the others.
//
// Construct it only with NewThreatModel. Every field is unexported so an
// UntrustedInput naming an unknown boundary, or a DeclaredSecret built by
// any route other than NewDeclaredSecret, cannot reach a caller through this
// type — the same discipline ConcurrencyModel's own package comment (see
// pipe025_concurrency_model.go) describes for its four kinds of fact, except
// enforced by construction here rather than left to a separate validation
// pass, because one of the four kinds this stage records is exactly the
// thing that must never leak.
type ThreatModel struct {
	trustBoundaries []TrustBoundary
	untrustedInputs []UntrustedInput
	secrets         []DeclaredSecret
	neverEmit       []NeverEmitValue
}

// TrustBoundaries returns this model's declared trust boundaries, in the
// order they were recorded.
//
// This is the clean, named accessor PIPE-037's security-verification stage
// reads to check that every trust boundary actually validated what crossed
// it, rather than re-deriving the declaration from the contracts a second
// time. It returns a copy, so a caller mutating the returned slice cannot
// reach back into the model's own state.
func (model ThreatModel) TrustBoundaries() []TrustBoundary {
	copied := make([]TrustBoundary, len(model.trustBoundaries))
	copy(copied, model.trustBoundaries)
	return copied
}

// UntrustedInputs returns this model's declared untrusted inputs, each
// already proven at construction to name a real trust boundary.
func (model ThreatModel) UntrustedInputs() []UntrustedInput {
	copied := make([]UntrustedInput, len(model.untrustedInputs))
	copy(copied, model.untrustedInputs)
	return copied
}

// Secrets returns this model's declared secrets, each already scrubbed by
// NewDeclaredSecret so this accessor cannot become the leak PIPE-037 checks
// for. An empty result means this run genuinely declared none — see
// HasDeclaredSecrets, which is what a caller should test rather than
// treating a zero-length result as evidence the stage never ran.
func (model ThreatModel) Secrets() []DeclaredSecret {
	copied := make([]DeclaredSecret, len(model.secrets))
	copy(copied, model.secrets)
	return copied
}

// NeverEmitValues returns the values this model declares must never be
// emitted, distinct from Secrets: a value here need not be a credential, and
// a value's presence here carries no implication about Secrets, or the
// reverse.
func (model ThreatModel) NeverEmitValues() []NeverEmitValue {
	copied := make([]NeverEmitValue, len(model.neverEmit))
	copy(copied, model.neverEmit)
	return copied
}

// HasDeclaredSecrets reports whether this model declares at least one
// secret.
//
// A run that legitimately touches no credential — most of them — declares
// zero secrets, and that is the honest answer, not a sign the stage was
// skipped: NewThreatModel accepts a nil or empty secrets argument exactly
// as readily as a populated one, the same distinction
// DeclareResourcesAndEffects (PIPE-023) and NewDependencyBudget (PIPE-026)
// draw for their own empty declarations. Callers that need to tell "checked,
// none found" apart from "never checked" hold that fact where the stage's
// own record lives (the ledger row PIPE-045's wiring writes), not on this
// type — a ThreatModel that exists at all already answers "checked".
func (model ThreatModel) HasDeclaredSecrets() bool {
	return len(model.secrets) > 0
}

// NewThreatModel builds one specification's threat model.
//
// Every untrusted input must name a trust boundary already present among
// boundaries — an input naming an empty or unknown boundary is refused,
// rather than admitted as untrusted data nothing validates. A trust
// boundary that itself carries no Crosses or Validates fact is refused for
// the same reason: a boundary that does not say what it validates is not a
// smaller declaration than no boundary at all, it reads as one while
// guaranteeing nothing.
//
// secrets and neverEmit may both be nil or empty: a run that touches no
// credential and has no value it must specifically suppress beyond the
// declared trust boundaries is a real, honest state, not a sign the stage
// was skipped — see HasDeclaredSecrets.
func NewThreatModel(
	boundaries []TrustBoundary,
	inputs []UntrustedInput,
	secrets []DeclaredSecret,
	neverEmit []NeverEmitValue,
) (ThreatModel, error) {
	known := make(map[string]bool, len(boundaries))
	validBoundaries := make([]TrustBoundary, 0, len(boundaries))
	for _, boundary := range boundaries {
		if err := boundary.valid(); err != nil {
			return ThreatModel{}, err
		}
		name := strings.TrimSpace(boundary.Name)
		if known[name] {
			return ThreatModel{}, fmt.Errorf(
				"trust boundary %q is declared more than once", name)
		}
		known[name] = true
		validBoundaries = append(validBoundaries, boundary)
	}

	validInputs := make([]UntrustedInput, 0, len(inputs))
	for _, input := range inputs {
		name := strings.TrimSpace(input.Name)
		if name == "" {
			return ThreatModel{}, errors.New("an untrusted input must be named")
		}
		boundaryName := strings.TrimSpace(input.Boundary)
		if boundaryName == "" || !known[boundaryName] {
			return ThreatModel{}, &UntrustedInputWithoutTrustBoundaryError{
				Input: name, Boundary: input.Boundary,
			}
		}
		validInputs = append(validInputs, UntrustedInput{Name: name, Boundary: boundaryName})
	}

	validSecrets := make([]DeclaredSecret, 0, len(secrets))
	for _, secret := range secrets {
		declared, err := NewDeclaredSecret(secret.Name, secret.Rationale)
		if err != nil {
			return ThreatModel{}, err
		}
		validSecrets = append(validSecrets, declared)
	}

	validNeverEmit := make([]NeverEmitValue, 0, len(neverEmit))
	for _, value := range neverEmit {
		name := strings.TrimSpace(value.Name)
		if name == "" {
			return ThreatModel{}, errors.New("a never-emit value must be named")
		}
		reason := strings.TrimSpace(value.Reason)
		if reason == "" {
			return ThreatModel{}, fmt.Errorf(
				"never-emit value %q states no reason", name)
		}
		validNeverEmit = append(validNeverEmit, NeverEmitValue{Name: name, Reason: reason})
	}

	return ThreatModel{
		trustBoundaries: validBoundaries,
		untrustedInputs: validInputs,
		secrets:         validSecrets,
		neverEmit:       validNeverEmit,
	}, nil
}

// UntrustedInputWithoutTrustBoundaryError is returned when an UntrustedInput
// names an empty Boundary, or a Boundary no TrustBoundary in the same call
// declared.
//
// Its own type, distinguishable with errors.As, for the same reason
// PIPE-025's UnclaimedSharedItemError and PIPE-023's
// ResourceDeclaredWithoutReleasePathError are: "you named an untrusted input
// and validated it against nothing" is a distinct, always-wrong shape from
// any other refusal this stage could report, and this is the specific
// defect the stage exists to catch — an untrusted input with no named trust
// boundary is refused outright rather than admitted as though it were safe
// by omission.
type UntrustedInputWithoutTrustBoundaryError struct {
	// Input is the UntrustedInput.Name that was refused, unmodified.
	Input string
	// Boundary is exactly what was offered as the boundary name — possibly
	// empty, possibly a name nothing declared — so the message can show the
	// caller what was missing.
	Boundary string
}

func (err *UntrustedInputWithoutTrustBoundaryError) Error() string {
	if strings.TrimSpace(err.Boundary) == "" {
		return fmt.Sprintf(
			"untrusted input %q names no trust boundary at all: declare the "+
				"boundary that validates it before declaring the input",
			err.Input)
	}
	return fmt.Sprintf(
		"untrusted input %q names trust boundary %q, which this call does "+
			"not declare: declare the boundary that validates it before "+
			"declaring the input", err.Input, err.Boundary)
}

// declaredSecretRedactionLimits bounds NewDeclaredSecret's scrub pass. Both
// fields are short, human-written labels and rationale, never raw payloads,
// so generous headroom over any real use costs nothing while still bounding
// pathological input the same way every other redact.Pipeline caller does.
const (
	declaredSecretMaxInputBytes  = 16384
	declaredSecretMaxOutputBytes = 8192
)

// NewDeclaredSecret builds one DeclaredSecret, scrubbing both Name and
// Rationale through internal/redact's own pattern set before either is
// stored.
//
// This is the load-bearing property PIPE-037's security-verification stage
// relies on: the threat model itself must not become a channel a secret
// leaks through. Running both fields through the SAME redact.Pipeline
// production code applies at BoundaryDiagnosticExport — rather than a
// second, hand-rolled pattern set — means a caller who carelessly types the
// credential's own value into either field, instead of a label describing
// it, still cannot make this type carry it in the clear: whatever
// redact.Pipeline would strip from a diagnostic export is stripped here on
// the way in, not merely on the way back out. A caller wanting to name a
// secret with no example value present, which is the intended and ordinary
// use, sees no difference at all — the scrub only ever fires on text that
// already looks like a credential.
func NewDeclaredSecret(name, rationale string) (DeclaredSecret, error) {
	trimmedName := strings.TrimSpace(name)
	if trimmedName == "" {
		return DeclaredSecret{}, errors.New("a declared secret must be named")
	}
	scrubbedName, err := scrubThreatModelText(trimmedName)
	if err != nil {
		return DeclaredSecret{}, err
	}
	scrubbedRationale, err := scrubThreatModelText(strings.TrimSpace(rationale))
	if err != nil {
		return DeclaredSecret{}, err
	}
	return DeclaredSecret{Name: scrubbedName, Rationale: scrubbedRationale}, nil
}

// scrubThreatModelText runs one short string through a fresh, secret-free
// redact.Pipeline. A fresh pipeline is deliberate and cheap here: the
// pipeline carries no loaded credential material of its own (nil), only the
// pattern-shaped rules (bearer tokens, provider key prefixes, labelled
// passwords, JWTs, and the rest of internal/redact's own closed set) that
// exist independently of any credential this process happens to have
// loaded, so there is nothing to keep alive between calls and nothing this
// function could leak by constructing a new one per secret.
func scrubThreatModelText(text string) (string, error) {
	if text == "" {
		return "", nil
	}
	pipeline, err := redact.NewPipeline(nil, redact.Limits{
		MaximumInputBytes:  declaredSecretMaxInputBytes,
		MaximumOutputBytes: declaredSecretMaxOutputBytes,
	})
	if err != nil {
		return "", err
	}
	defer pipeline.Close()
	result, err := pipeline.Redact(redact.BoundaryDiagnosticExport, text)
	if err != nil {
		return "", err
	}
	return result.Text, nil
}
