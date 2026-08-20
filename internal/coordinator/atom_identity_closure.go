// Package coordinator: proving the four notions of "atom" are one notion.
//
// THREE OF THE FOUR ARE NOW ONE CALL. classifyDeclaration (atom_identity.go)
// answers the classifier, schema, and registry questions with a single
// predicate, so those three cannot disagree by construction. What used to be
// the common divergence -- a function that calls something and returns only an
// error being a registry candidate and not a classifier atom -- is gone
// because there is no longer a second opinion to hold.
//
// THE FOURTH IS NOT A PREDICATE AND CANNOT BE MERGED. "Verified" is something
// the run either established or did not: a test named the function and passed.
// A predicate cannot decide that, so the verifier set is passed in and
// COMPARED. That comparison is the whole remaining value of this file, and it
// is a real one -- a declaration the registry admits but no test proved is
// exactly the row that poisons a later run's reuse.
//
// It still does not silently pick a winner. It reports every disagreement,
// because which way to close one is a design decision, and a divergence
// resolved quietly is how the ledger came to report "0 of 3 produced atom(s)
// reached the registry" for a run in which nothing had gone wrong at all.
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
	functions map[string]producedFunction,
	verified map[string]bool,
	documented map[string]bool,
) atomIdentityClosure {
	closure := atomIdentityClosure{}
	for _, function := range functions {
		if !classifyDeclaration(function).InScope() {
			// Excluded by every notion, so not a disagreement. Asked through
			// the same classification the notions use, so "out of scope" cannot
			// mean one thing here and another at the registry.
			continue
		}
		closure.Considered++
		// One call, three notions. Separate map entries so a divergence message
		// still names which notion is which, and so anyone who later splits
		// them apart fails the closure test rather than drifting quietly.
		classifier, schema, registry := atomIdentityMembership(function)
		membership := map[string]bool{
			"classifier": classifier,
			"registry":   registry,
		}
		// The schema notion is only meaningful when the run established what
		// carries documentation; when it did not, the predicate answer is what
		// the ask WOULD demand, which is the same call again.
		if documented == nil {
			membership["schema"] = schema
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
