// Package coordinator: proving the four notions of "atom" are one notion.
//
// FOUR PLACES DECIDE WHAT AN ATOM IS and they do not agree:
//
//	classifier  worthAdmitting -- has parameters, has results, not error-only,
//	                              and PURE
//	registry    needsRegistrableSemanticContract -- anything that makes a call,
//	                              unconditionally; otherwise worthAdmitting
//	verifier    the set unit verification actually proved
//	schema      the declarations carrying a //codeflux:atom contract
//
// A function that calls something and is impure, result-less, or parameter-less
// is a registry candidate and not a classifier atom. The registration code's own
// comment records where that led -- "0 of 3 produced atom(s) reached the
// registry" when one had been asked for and two had never been mentioned, and it
// names the cause exactly: "Two places deciding one fact, disagreeing, and the
// ledger reporting the stricter one as the truth."
//
// This does not silently pick a winner. It computes the four sets and reports
// every disagreement, because which way to close the gap is a design decision
// about what an atom IS, and a divergence resolved quietly is how the ledger
// came to report a number nobody could act on.
package coordinator

import (
	"sort"
	"strings"
)

// atomIdentityDivergence is one function the four notions disagree about.
type atomIdentityDivergence struct {
	Name string
	// In names the notions that include this function.
	In []string
	// Out names the notions that exclude it.
	Out []string
}

// atomIdentityClosure is the result of comparing the four notions.
type atomIdentityClosure struct {
	Considered  int
	Divergences []atomIdentityDivergence
}

// Closed reports whether all four notions agree about every function.
func (closure atomIdentityClosure) Closed() bool { return len(closure.Divergences) == 0 }

// Detail renders the disagreement for a ledger row.
func (closure atomIdentityClosure) Detail() string {
	if closure.Closed() {
		return "every produced declaration is classified, documented, verified, " +
			"and registrable as the same atom"
	}
	rendered := make([]string, 0, len(closure.Divergences))
	for _, divergence := range closure.Divergences {
		rendered = append(rendered, divergence.Name+" is "+
			strings.Join(divergence.In, "+")+" but not "+
			strings.Join(divergence.Out, "+"))
	}
	return "the run's notions of an atom disagree about " +
		itoaClosure(len(closure.Divergences)) + " declaration(s): " +
		strings.Join(rendered, "; ")
}

// computeAtomIdentityClosure compares what each notion admits.
//
// verified and schema are passed in rather than recomputed because both are
// facts the run established: which atoms unit verification actually proved, and
// which declarations carry a contract. Recomputing either here would create a
// fifth notion, which is the defect this exists to detect.
func computeAtomIdentityClosure(
	functions []producedFunction,
	verified map[string]bool,
	documented map[string]bool,
) atomIdentityClosure {
	closure := atomIdentityClosure{}
	for _, function := range functions {
		if isTestScaffolding(function) || function.Name == "main" || function.Name == "init" {
			// Excluded by every notion, so not a disagreement.
			continue
		}
		closure.Considered++
		membership := map[string]bool{
			"classifier": worthAdmitting(function),
			"registry":   needsRegistrableSemanticContract(function),
		}
		// A nil set means the run did not establish it, which is not the same
		// as the function being excluded -- so an unestablished notion is left
		// out of the comparison rather than counted as a disagreement.
		if verified != nil {
			membership["verifier"] = verified[function.Name]
		}
		if documented != nil {
			membership["schema"] = documented[function.Name]
		}
		var in, out []string
		for notion, included := range membership {
			if included {
				in = append(in, notion)
				continue
			}
			out = append(out, notion)
		}
		if len(in) == 0 || len(out) == 0 {
			continue
		}
		sort.Strings(in)
		sort.Strings(out)
		closure.Divergences = append(closure.Divergences, atomIdentityDivergence{
			Name: function.Name, In: in, Out: out,
		})
	}
	sort.Slice(closure.Divergences, func(i, j int) bool {
		return closure.Divergences[i].Name < closure.Divergences[j].Name
	})
	return closure
}

func itoaClosure(value int) string {
	if value == 0 {
		return "0"
	}
	var digits []byte
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}
