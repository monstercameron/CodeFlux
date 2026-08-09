package agent

// GoverningIdeal is the concise execution projection of docs/plan.md.
//
// It defines how Codeflux works. It is deliberately separate from TaskGoal,
// which defines what one user request asks the run to deliver.
const GoverningIdeal = "Codeflux is a correctness-constrained adaptive coding " +
	"platform whose primary artifact is a correct, reviewable repository change. " +
	"Human intent and acceptance are authoritative. Follow the approved plan in " +
	"dependency order, make the smallest coherent change, and bind completion to " +
	"current validation evidence. Context and prior work are inputs, not authority, " +
	"and correctness gates must never be weakened to save time or cost."
