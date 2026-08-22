// Package domain: the lead sentence of a memory artifact (MEM-040, MEM-055).
//
// The renderer that turns an artifact into readable text lives in
// internal/transport, but its FIRST SENTENCE lives here, for one reason: the
// mint pipeline's Q3 gate refuses a candidate the renderer cannot render, and
// internal/storage cannot import internal/transport without a cycle.
//
// Duplicating it there instead would give the prompt and the gate two different
// answers to "is this renderable", which is precisely the drift invariant 34
// exists to prevent. So the shared half moved down to the type it is a pure
// function of, and transport calls it.

package domain

import (
	"fmt"
	"strings"
)

// MemoryLeadSentence builds the one imperative sentence carrying the claim.
//
// Every branch produces a sentence whose VERB states what to do with the claim.
// A kind whose fields cannot form one is a malformed memory, and the EMPTY
// STRING is how a caller detects that: if the renderer cannot produce a lead
// sentence, the fields do not describe an actionable claim.

func MemoryLeadSentence(content MemoryArtifactContent) string {
	switch {
	case content.ReviewedCommand != nil:
		command := content.ReviewedCommand
		return fmt.Sprintf("Use `%s` to %s in this repository.",
			strings.Join(command.Argv, " "), commandPurposePhrase(command.Purpose))

	case content.RepositoryFact != nil:
		return ensureSentence(content.RepositoryFact.Statement)

	case content.RepositoryConvention != nil:
		// A convention is an invariant, so it leads with "must" rather than
		// "use": violating it is a defect, not a missed optimisation.
		return mustPhrase(content.RepositoryConvention.Statement)

	case content.FileToTestMapping != nil:
		mapping := content.FileToTestMapping
		return fmt.Sprintf("Run %s when changing %s.",
			memoryCountPhrase(len(mapping.TestPaths), "covering test"), mapping.SourcePath)

	case content.AcceptedRegressionCase != nil:
		return mustPhrase(content.AcceptedRegressionCase.ExpectedOutcome)

	case content.ExecutionRecipe != nil:
		recipe := content.ExecutionRecipe
		return fmt.Sprintf("Use this recipe for %s: %s",
			trimSentence(recipe.ApplicabilityStatement), ensureSentence(recipe.PlanSummary))

	case content.AtomReference != nil:
		// Descriptive: a pointer asserts nothing to obey, so it is stated
		// rather than commanded.
		return fmt.Sprintf("Reusable atom `%s` is already verified in this project.",
			content.AtomReference.CanonicalName)

	case content.ObservationHypothesis != nil:
		return ensureSentence(content.ObservationHypothesis.Statement)

	case content.MechanicalRule != nil:
		// MEM-015: a mechanical rule is a prohibition (§31 Mechanical-Rule
		// Governance -- "A mechanical rule is a prohibition and can block
		// correct programs"), so it leads with "must" like a repository
		// convention or an accepted regression case's expected outcome,
		// never with "use": this is what it forbids, not a suggestion.
		return mustPhrase(content.MechanicalRule.StatementRedacted)

	default:
		// A content value populating no payload is a malformed memory. The
		// empty lead is how a caller detects that -- see Q3.
		return ""
	}
}

func commandPurposePhrase(purpose CommandPurpose) string {
	switch purpose {
	case CommandPurposeBuild:
		return "build"
	case CommandPurposeTest:
		return "run tests"
	case CommandPurposeLint:
		return "lint"
	case CommandPurposeGenerate:
		return "generate code"
	default:
		return string(purpose)
	}
}

// mustPhrase states a claim as an invariant without doubling an existing modal.
func mustPhrase(statement string) string {
	trimmed := trimSentence(statement)
	if trimmed == "" {
		return ""
	}
	// A statement already reads as an invariant if it OPENS with a modal, or
	// carries one mid-sentence ("every migration MUST carry ...").
	//
	// "every" alone is deliberately not in the opening set: "every migration
	// carries a boundary trigger" is a description of what happens to be true,
	// and turning a description into an invariant is exactly the overstatement
	// this function exists to make deliberate rather than accidental.
	lowered := strings.ToLower(trimmed)
	for _, opening := range []string{"must ", "never ", "always ", "do not ", "don't "} {
		if strings.HasPrefix(lowered, opening) {
			return ensureSentence(trimmed)
		}
	}
	for _, embedded := range []string{" must ", " must not ", " never ", " always "} {
		if strings.Contains(lowered, embedded) {
			return ensureSentence(trimmed)
		}
	}
	return ensureSentence("Must hold: " + trimmed)
}

// ensureSentence gives a statement terminal punctuation without adding a second.
func ensureSentence(statement string) string {
	trimmed := trimSentence(statement)
	if trimmed == "" {
		return ""
	}
	if strings.HasSuffix(trimmed, ".") || strings.HasSuffix(trimmed, "!") || strings.HasSuffix(trimmed, "?") {
		return trimmed
	}
	return trimmed + "."
}

func trimSentence(statement string) string {
	return strings.TrimSpace(strings.Join(strings.Fields(statement), " "))
}

// memoryCountPhrase pluralises a count without a second helper.
//
// Copied down rather than imported: transport keeps its own for the view types
// it renders, and one three-line pluraliser in each package is cheaper than a
// dependency edge between them.
func memoryCountPhrase(count int, noun string) string {
	if count == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", count, noun)
}
