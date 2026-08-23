package coordinator

import (
	"fmt"
	"strings"

	"codeflux.dev/codeflux/internal/planning"
)

// The unreviewed plan digest (PIPE-149ae).
//
// THE MIDDLE PATH THIS ADDS. The cascade used to be all-or-nothing: either its
// plan cleared hostile review and the repair machinery end to end -- which the
// retained corpus shows has never once happened on rung 151 -- or the whole
// thing was abandoned and coding received nothing but bare file paths
// (PIPE-149j). Everything else the accepted phases had established -- the
// routes and their statuses, the deferred semantics, the per-file obligations
// -- was thrown away with the frontier.
//
// The operator's direction is the design here verbatim: make the planner
// USEFUL without holding its output to the correctness gate, so the pipeline
// passes with a decent plan. So on degradation the accepted phases are
// rendered into a compact digest and handed to the coding loop as repository
// context. It is guidance, not authority: the header says no reviewer cleared
// it, the acceptance example remains the judge of the work, and nothing about
// the digest is validated beyond having come from ACCEPTED phase nodes.
//
// Deliberately bounded: a digest that crowds out the file contents it is
// meant to inform would cost more than it gives.
const planningDigestByteBound = 6 * 1024

// unreviewedPlanningDigest renders the retained graph's accepted knowledge.
// It returns "" when the graph holds nothing worth carrying.
func unreviewedPlanningDigest(graph planning.Graph) string {
	var builder strings.Builder
	write := func(line string) {
		if builder.Len()+len(line)+1 <= planningDigestByteBound {
			builder.WriteString(line)
			builder.WriteByte('\n')
		}
	}
	write("UNREVIEWED PLAN DIGEST — the planning cascade was abandoned before " +
		"independent review cleared it. Use this as guidance for structure and " +
		"intent; the acceptance example remains the sole authority on behavior.")
	sections := 0
	for _, node := range graph.Nodes {
		if node.State != planning.NodeAccepted || node.Interface == nil {
			continue
		}
		for _, surface := range node.Interface.Surfaces {
			write(fmt.Sprintf("interface %s (%s):", surface.ID, surface.Kind))
			for _, input := range surface.Inputs {
				if strings.TrimSpace(input.Key) == "" {
					continue
				}
				write(fmt.Sprintf("  in  %s via %s", input.Key, input.Transport))
			}
			for _, status := range surface.Statuses {
				write(fmt.Sprintf("  status %s when %s", status.Policy, status.Condition))
			}
			sections++
		}
		for _, deferred := range node.Interface.DeferredSemantics {
			if strings.TrimSpace(deferred.Statement) == "" {
				continue
			}
			write("  rule: " + deferred.Statement)
		}
	}
	for _, node := range graph.Nodes {
		if node.State != planning.NodeAccepted || node.Execution == nil ||
			strings.TrimSpace(node.Execution.Path) == "" {
			continue
		}
		line := fmt.Sprintf("file %s (%s)", node.Execution.Path, node.Execution.Role)
		if len(node.Execution.RequiredTests) > 0 {
			line += " tests: " + strings.Join(node.Execution.RequiredTests, ", ")
		}
		write(line)
		sections++
	}
	if sections == 0 {
		return ""
	}
	return strings.TrimRight(builder.String(), "\n")
}
