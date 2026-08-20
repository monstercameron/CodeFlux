package planning

// The coordinator-owned prompt registry (MEM-071, Part V, §4.10 guard 5).
//
// Seven model-gate insertion points and every derivation transform need "a
// coordinator-owned, versioned prompt whose output is structurally
// constrained", and no such thing existed. Without it a verdict cannot be
// attributed to an exact prompt, so it cannot be replayed, and the guard that
// says every model verdict must be replayable is unenforceable -- not violated,
// UNENFORCEABLE, which is worse, because nothing fails when it is broken.
//
// The pattern is the one `trustedPromotionRules` already sets in this package:
// a declared map of id → version → contract, coordinator-side, NEVER supplied
// by a provider. A template a provider could name is a template a provider
// could choose, and choosing the prompt is choosing the question.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// PromptOutputShape names the structural constraint a template's output must
// satisfy.
//
// Structural rather than free text, because §4.10's whole safety argument is
// that a model gate cannot say anything the caller has to interpret. A gate
// that returned prose would need a parser, and a parser is where a closed
// choice quietly becomes an open one.
type PromptOutputShape string

const (
	// PromptOutputClosedChoice: the answer is one id from an enumerated set
	// supplied by the caller. An invented id simply does not resolve.
	PromptOutputClosedChoice PromptOutputShape = "closed-choice"
	// PromptOutputSubset: the answer is a subset of the ids supplied. This is
	// the shape that makes a subtractive gate monotone by construction.
	PromptOutputSubset PromptOutputShape = "subset"
	// PromptOutputBoolean: yes, no, or abstain.
	PromptOutputBoolean PromptOutputShape = "boolean"
)

// IsValid reports whether the shape is declared.
func (shape PromptOutputShape) IsValid() bool {
	switch shape {
	case PromptOutputClosedChoice, PromptOutputSubset, PromptOutputBoolean:
		return true
	default:
		return false
	}
}

// PromptTemplate is one coordinator-owned prompt at one version.
type PromptTemplate struct {
	// Body is the exact text. Stored rather than assembled at call time: a
	// template built from fragments cannot be replayed, because replaying it
	// would rebuild it from whatever the fragments say now.
	Body string
	// OutputShape is the structural constraint the caller enforces on the
	// answer.
	OutputShape PromptOutputShape
	// Purpose states what this gate is for, in one sentence, so a reader of a
	// recorded verdict knows what question produced it.
	Purpose string
}

// Digest is the template's identity for replay.
//
// A verdict records this alongside the id and version, so a reader can tell
// whether the template under that id and version is still the one the verdict
// was produced by -- which is the case a version number alone silently misses,
// because nothing stops somebody editing a template without bumping it.
func (template PromptTemplate) Digest() string {
	sum := sha256.Sum256([]byte(template.Body))
	return hex.EncodeToString(sum[:])
}

// memoryGatePrompts is the registry: id → version → template.
//
// Declared here, coordinator-side. Every entry is a prompt this codebase can
// point at, and there is deliberately no registration function: a registry
// something can add to at runtime is one a provider can eventually reach.
var memoryGatePrompts = map[string]map[string]PromptTemplate{
	"memory-discovery-proposal": {
		"v1": {
			OutputShape: PromptOutputSubset,
			Purpose:     "propose additional memory candidates from a supplied set, never from outside it",
			Body: "You are given a task description and a list of candidate memory ids. " +
				"Reply with the subset of those ids that plausibly relate to the task. " +
				"Reply with an empty list if none do. Never reply with an id that is not in the list.",
		},
	},
	"memory-ranking-tiebreak": {
		"v1": {
			OutputShape: PromptOutputSubset,
			Purpose:     "order candidates that the deterministic ranker has already tied",
			Body: "You are given memory items the deterministic ranker scored identically. " +
				"Reply with the same ids, ordered most useful first. " +
				"Reply with the list unchanged if you cannot tell them apart.",
		},
	},
	"memory-descent-target": {
		"v1": {
			OutputShape: PromptOutputClosedChoice,
			Purpose:     "choose which single artifact to descend into, from those already presented",
			Body: "You are given memory items this run was shown and the gate that failed. " +
				"Reply with the id of the one item whose more explicit form would most likely " +
				"resolve the failure, or abstain.",
		},
	},
	"memory-applicability-veto": {
		"v1": {
			OutputShape: PromptOutputSubset,
			Purpose:     "remove candidates that clearly do not apply, never add any",
			Body: "You are given memory items and a task description. " +
				"Reply with the subset that plausibly applies to this task. " +
				"Removing an item is a judgement about applicability only, never about correctness.",
		},
	},
}

// PromptTemplateFor resolves one registered template.
//
// An unregistered id or version is an ERROR, and the same error a settings-time
// check reports: a template resolved at call time would fail inside a run, when
// the cheapest response is to carry on without the gate and the most likely one
// is a run that silently lost a check.
func PromptTemplateFor(id, version string) (PromptTemplate, error) {
	versions, known := memoryGatePrompts[id]
	if !known {
		return PromptTemplate{}, fmt.Errorf("prompt template %q is not registered; the registered ids are %s",
			id, strings.Join(RegisteredPromptTemplateIDs(), ", "))
	}
	template, versioned := versions[version]
	if !versioned {
		return PromptTemplate{}, fmt.Errorf("prompt template %q has no version %q", id, version)
	}
	return template, nil
}

// RegisteredPromptTemplateIDs lists what exists, sorted.
func RegisteredPromptTemplateIDs() []string {
	ids := make([]string, 0, len(memoryGatePrompts))
	for id := range memoryGatePrompts {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// ValidatePromptTemplateReference is the SETTINGS-TIME check.
//
// The same resolution, exposed under a name that says when to call it. A gate
// configured against a template nobody registered is a control that does
// nothing, and finding that out during a run means finding out when it is too
// late to fix and too cheap to notice.
func ValidatePromptTemplateReference(id, version string) error {
	_, err := PromptTemplateFor(id, version)
	return err
}

// ValidateRegisteredPromptTemplates checks the registry itself.
//
// Run at startup: a template with no body, no purpose, or an undeclared output
// shape is a configuration error in THIS codebase, and the only honest time to
// discover it is before anything depends on it.
func ValidateRegisteredPromptTemplates() error {
	for _, id := range RegisteredPromptTemplateIDs() {
		for version, template := range memoryGatePrompts[id] {
			switch {
			case strings.TrimSpace(template.Body) == "":
				return fmt.Errorf("prompt template %s/%s has no body", id, version)
			case strings.TrimSpace(template.Purpose) == "":
				return fmt.Errorf("prompt template %s/%s does not say what it is for", id, version)
			case !template.OutputShape.IsValid():
				return fmt.Errorf("prompt template %s/%s declares undeclared output shape %q",
					id, version, template.OutputShape)
			}
		}
		if len(memoryGatePrompts[id]) == 0 {
			return errors.New("prompt template " + id + " has no versions")
		}
	}
	return nil
}
