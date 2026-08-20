// Package transport: the one renderer that turns a memory artifact into text a
// person or a run can read (MEM-040, and the remaining half of MEM-017).
//
// # Why this is not a token optimisation
//
// `agent_execution.go:1146-1166` records what a bad label costs. A context item
// was called `last-test-run-output`, which was accurate while it held only the
// last failure. Then sendBack began assigning every gate's INSTRUCTION to the
// same variable, so a gate's demand reached the model under the name of a test
// log -- informational, already-happened, nothing to act on.
//
// Rung 2, 2026-08-03, twice: told across SIX attempts that three functions had
// no test calling them directly, the run patched the test file four times and
// added only end-to-end tests that shell out to the binary, which cannot reach
// the named cases because nil and empty slices do not exist on a command line.
// The gate was right every time. The content was correct every time. The label
// was the defect.
//
// TODOS.md:5417 states the consequence: MEM-017 "is the one ticket here that
// changes an existing surface rather than adding one, and every other ticket
// depends on it, because advice indistinguishable from a demonstrated failure
// is worse than no advice."
//
// # The grammar
//
//	[<candidate-id> ev:<n>]        machine header: quotable, never reasoned over
//	<Imperative lead sentence.>    the claim, in the mood its polarity implies
//	  <Label>: <value>             only fields the sentence cannot carry
//
// The lead VERB is a function of polarity, which is the point: a verb is obeyed
// far more reliably than a `polarity` field a reader has to interpret.
//
// # Determinism
//
// The renderer is a pure function of the stored fields. No model sits in this
// path, and that is load-bearing rather than tidy: if the surface form came
// from a model, identical content would produce different bytes across runs,
// the artifact-set hash identifying "what this run saw" would stop identifying
// anything, and two experiment arms that saw the same items would record
// different hashes.
package transport

import (
	"fmt"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
)

// MemoryPolarity is the direction a memory cuts, which decides its lead verb.
type MemoryPolarity string

const (
	// MemoryPolarityPositive: "this works". Prescriptive.
	MemoryPolarityPositive MemoryPolarity = "positive"
	// MemoryPolarityConstraint: an invariant that must hold either way.
	// Violating one is a defect rather than a missed optimisation.
	MemoryPolarityConstraint MemoryPolarity = "constraint"
	// MemoryPolarityDescriptive: a pointer or an unproven claim, which asserts
	// no direction at all. Forcing these into positive or negative would be the
	// bare-empty-value failure the Known/UnknownReason pattern exists to
	// prevent.
	MemoryPolarityDescriptive MemoryPolarity = "descriptive"
)

// MemoryPolarityForKind derives polarity from the artifact kind.
//
// Derived rather than read from a column because the column arrives with
// MEM-044 and the renderer is useful before then. The mapping is the one
// docs/memory-subsystem.md §X.2 specifies for that migration's backfill, so the
// two cannot disagree when the column lands.
//
// accepted-regression-case is CONSTRAINT, not negative: it asserts that an
// input must produce an outcome. Calling it negative would also trip the
// negative level ceiling on the artifact the whole negative lifecycle exists to
// produce.
func MemoryPolarityForKind(kind domain.MemoryArtifactKind) MemoryPolarity {
	switch kind {
	case domain.MemoryArtifactKindRepositoryFact,
		domain.MemoryArtifactKindReviewedCommand,
		domain.MemoryArtifactKindFileToTestMapping,
		domain.MemoryArtifactKindExecutionRecipe:
		return MemoryPolarityPositive
	case domain.MemoryArtifactKindRepositoryConvention,
		domain.MemoryArtifactKindAcceptedRegressionCase:
		return MemoryPolarityConstraint
	default:
		// executable-atom-reference (a pointer) and observation-hypothesis (a
		// claim nothing yet supports).
		return MemoryPolarityDescriptive
	}
}

// RenderedMemoryItem is one memory artifact in the form a run reads.
type RenderedMemoryItem struct {
	// Header is the machine anchor. It is quoted by the influence report and by
	// every traversal address, so it must survive truncation even when nothing
	// else does.
	Header string
	// Lead is the imperative sentence carrying the claim.
	Lead string
	// Continuation holds only the fields the sentence could not carry.
	Continuation []MemoryArtifactField
}

// String renders the item in the §4.20 grammar.
func (item RenderedMemoryItem) String() string {
	var body strings.Builder
	body.WriteString(item.Header)
	body.WriteString("\n")
	body.WriteString(item.Lead)
	for _, field := range item.Continuation {
		fmt.Fprintf(&body, "\n  %s: %s", field.Label, field.Value)
	}
	return body.String()
}

// RenderMemoryItem turns one artifact into the grammar (MEM-040).
//
// candidateID and confirmations come from the retrieval record rather than the
// content, because they are facts about how this memory reached this run, not
// about what it says.
func RenderMemoryItem(
	candidateID string,
	confirmations int,
	kind domain.MemoryArtifactKind,
	content domain.MemoryArtifactContent,
) RenderedMemoryItem {
	polarity := MemoryPolarityForKind(kind)
	item := RenderedMemoryItem{
		Header: fmt.Sprintf("[%s ev:%d]", candidateID, confirmations),
		Lead:   memoryLeadSentence(polarity, kind, content),
	}
	item.Continuation = memoryContinuationFields(kind, content)
	return item
}

// memoryLeadSentence builds the one imperative sentence carrying the claim.
//
// Every branch produces a sentence whose VERB states what to do with the claim.
// A kind whose fields cannot form one is a malformed memory, and returning a
// bare description here rather than an imperative is how the caller detects
// that (docs/memory-subsystem.md §4.11b Q3: if the renderer cannot produce a
// lead sentence, the fields do not describe an actionable claim).
func memoryLeadSentence(
	polarity MemoryPolarity,
	kind domain.MemoryArtifactKind,
	content domain.MemoryArtifactContent,
) string {
	// MEM-055: the sentence itself moved to internal/domain so the mint
	// pipeline's Q3 gate can ask the same question this renderer answers.
	// storage cannot import transport, and two implementations would give the
	// prompt and the gate different answers about what is renderable.
	_ = polarity
	_ = kind
	return domain.MemoryLeadSentence(content)
}

// memoryContinuationFields returns only what the lead sentence could not carry.
//
// Arrays render as one semicolon-joined line rather than nested bullets:
// nesting is where a template stops being a template and becomes a layout
// engine.
func memoryContinuationFields(
	kind domain.MemoryArtifactKind,
	content domain.MemoryArtifactContent,
) []MemoryArtifactField {
	switch {
	case content.FileToTestMapping != nil:
		return appendMemoryFields(nil, "Tests", strings.Join(content.FileToTestMapping.TestPaths, "; "))

	case content.AcceptedRegressionCase != nil:
		value := content.AcceptedRegressionCase
		return appendMemoryFields(nil,
			"Reproduce with", value.ReproducibleInput,
			"Oracle", value.Oracle,
			"Classification", string(value.Classification),
		)

	case content.ExecutionRecipe != nil:
		recipe := content.ExecutionRecipe
		return appendMemoryFields(nil,
			"Run", strings.Join(recipe.RequiredCommands, "; "),
			"Watch for", strings.Join(recipe.ExpectedFailureSignals, "; "),
			"Validation profile", recipe.RequiredValidationProfile,
		)

	case content.AtomReference != nil:
		return appendMemoryFields(nil, "Atom", content.AtomReference.Atom.String())

	case content.ObservationHypothesis != nil:
		// The hedge is the field, and it is not decoration: an observation
		// carries evidence strength none by construction, and a reader must be
		// able to see that without looking it up.
		return appendMemoryFields(nil, "Unproven", "observation only; not evidence")

	default:
		_ = kind
		return nil
	}
}

// commandPurposePhrase turns a purpose into the verb phrase a sentence needs.
