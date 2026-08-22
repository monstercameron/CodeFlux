package coordinator

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/gitwork"
)

// criticPacket is the packet-based critic's whole input (PIPE-093; plan.md
// §21): the contracts, data model, threat model, acceptance examples, and
// diff, bound to the one revision they all describe.
//
// Today's adversarial review (agent_adversarial_review.go's
// reviewAdversariallyWithPlan) never assembles anything like this — its five
// finders each read the worktree directly and answer only what the source
// looks like. This type exists so a critic can instead be handed one thing
// bound to one revision and asked whether that revision is the thing that
// was asked for, which is the question a syntax-tree read cannot pose.
type criticPacket struct {
	// Revision names the exact repository state every field below was read
	// from — a git revision, or a gitwork.TaskDiff's own HeadRevision or
	// Identity. Every other field is a projection of that one revision, and
	// Binding is what proves it (see verifyCriticPacketBinding): a packet
	// reused across two runs with only Revision updated, or with any part
	// edited after assembly, fails verification rather than reviewing the
	// wrong material under the newer label.
	Revision string
	// Contracts is what the produced functions promise: preconditions,
	// postconditions, declared effects — the same declared half
	// describeContracts reads, rendered to text.
	Contracts string
	// DataModel is what the produced functions operate on: signatures,
	// parameter and result shapes. Nothing in this repository represents a
	// task's data model more richly than that today (a repository-wide
	// search for a dedicated type found none), so this is the honest
	// approximation available rather than a schema this codebase does not
	// yet compute.
	DataModel string
	// ThreatModel has no mechanical source anywhere in this repository —
	// nothing under internal/ computes or stores one. It is supplied by the
	// caller as a stated judgement, not derived here, and is refused exactly
	// like every other part when empty: a critic silently reviewing without
	// one is worse than a critic told there is none to state.
	ThreatModel string
	// AcceptanceExamples is what a person will judge the work against — the
	// one part of a review grounded outside the run's own reasoning (see
	// acceptanceExample's own doc comment). A packet with none is refused
	// rather than reviewed against nothing but the author's account of the
	// requirement.
	AcceptanceExamples string
	// Diff is what actually changed, at Revision.
	Diff string
	// Binding is the content digest tying Revision to the five parts above.
	// Set by assembleCriticPacket; a packet built by any other means (a
	// literal struct in a test, a future caller that skips the constructor)
	// has Binding == "" and is refused by verifyCriticPacketBinding exactly
	// as a tampered one is — both are "the revision does not match the
	// packet's contents".
	Binding string
}

// criticPacketPart names one of the packet's six required fields, so a
// missing-part refusal can say which one rather than that the packet is
// merely incomplete.
type criticPacketPart string

const (
	criticPacketPartRevision           criticPacketPart = "revision"
	criticPacketPartContracts          criticPacketPart = "contracts"
	criticPacketPartDataModel          criticPacketPart = "data_model"
	criticPacketPartThreatModel        criticPacketPart = "threat_model"
	criticPacketPartAcceptanceExamples criticPacketPart = "acceptance_examples"
	criticPacketPartDiff               criticPacketPart = "diff"
)

// assembleCriticPacket binds the critic's six required inputs together
// (PIPE-093). Every part is required: a critic missing the diff cannot see
// what changed and reviews the whole tree; missing acceptance examples, it
// has no ground truth to check requirement interpretation against beyond
// the author's own reasoning, which is exactly the failure plan.md §21
// exists to catch. A missing part is therefore refused here, at assembly,
// with a typed error naming which one — never passed through as an empty
// string for the prompt renderer or the model to silently paper over.
func assembleCriticPacket(
	revision, contracts, dataModel, threatModel, acceptanceExamples, diff string,
) (criticPacket, error) {
	candidates := []struct {
		part  criticPacketPart
		value string
	}{
		{criticPacketPartRevision, revision},
		{criticPacketPartContracts, contracts},
		{criticPacketPartDataModel, dataModel},
		{criticPacketPartThreatModel, threatModel},
		{criticPacketPartAcceptanceExamples, acceptanceExamples},
		{criticPacketPartDiff, diff},
	}
	for _, candidate := range candidates {
		if strings.TrimSpace(candidate.value) == "" {
			return criticPacket{}, &domain.ValueError{
				Field: "critic_packet." + string(candidate.part),
				Reason: "is required and was empty; the packet is refused " +
					"rather than assembled with a silent gap",
			}
		}
	}
	packet := criticPacket{
		Revision:           revision,
		Contracts:          contracts,
		DataModel:          dataModel,
		ThreatModel:        threatModel,
		AcceptanceExamples: acceptanceExamples,
		Diff:               diff,
	}
	packet.Binding = criticPacketBinding(packet)
	return packet, nil
}

// criticPacketBinding computes the digest that ties a packet's Revision to
// its five content parts (PIPE-093), the same sha256-truncated-hex pattern
// findingObligationID uses elsewhere in this review subsystem. Fields are
// joined with a NUL separator so that no concatenation of two fields'
// boundaries can collide with a different split of the same bytes.
func criticPacketBinding(packet criticPacket) string {
	digest := sha256.Sum256([]byte(strings.Join([]string{
		packet.Revision,
		packet.Contracts,
		packet.DataModel,
		packet.ThreatModel,
		packet.AcceptanceExamples,
		packet.Diff,
	}, "\x00")))
	return "CRITIC-" + hex.EncodeToString(digest[:])[:16]
}

// verifyCriticPacketBinding refuses a packet whose revision does not match
// its own contents (PIPE-093's stated requirement). This is the one gate
// reviewPacketWithModel (critic_findings.go, PIPE-093a) checks before ever
// spending a model request: a packet edited after assembly — including one
// whose Revision alone was changed and reused against material read at a
// different point — fails here with a typed error instead of being sent to
// a model as if it still described what its Revision claims.
func verifyCriticPacketBinding(packet criticPacket) error {
	expected := criticPacketBinding(packet)
	if packet.Binding != expected {
		return &domain.ValueError{
			Field: "critic_packet.binding",
			Reason: fmt.Sprintf(
				"revision %q does not match the packet's contents: "+
					"expected binding %s, packet declares %s",
				packet.Revision, expected, packet.Binding),
		}
	}
	return nil
}

// renderContractsForCritic turns describeContracts' own evidence into the
// packet's Contracts text, so the critic reads the same declared
// preconditions, postconditions, and effects the flow's own contracts stage
// already established rather than a second, divergent description of the
// same functions.
func renderContractsForCritic(worktree string) (string, error) {
	outcome := describeContracts(worktree)
	if !outcome.Held && !outcome.Skipped {
		return "", fmt.Errorf("describe contracts for critic packet: %s",
			outcome.Detail)
	}
	encoded, err := json.MarshalIndent(outcome.Evidence["contracts"], "", "  ")
	if err != nil {
		return "", fmt.Errorf("encode contracts for critic packet: %w", err)
	}
	return string(encoded), nil
}

// renderDataModelForCritic renders the signatures and parameter/result
// shapes of every produced, non-scaffolding function — the closest thing
// this repository computes to a task's data model (see criticPacket's
// DataModel doc comment).
func renderDataModelForCritic(worktree string) (string, error) {
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		return "", fmt.Errorf("read produced functions for critic packet: %w", err)
	}
	shapes := make([]map[string]any, 0, len(functions))
	for _, function := range functions {
		if isTestScaffolding(function) {
			continue
		}
		shapes = append(shapes, map[string]any{
			"name":          function.Name,
			"signature":     function.Signature,
			"parameters":    function.Parameters,
			"results":       function.Results,
			"returns_error": function.ReturnsError,
		})
	}
	encoded, err := json.MarshalIndent(shapes, "", "  ")
	if err != nil {
		return "", fmt.Errorf("encode data model for critic packet: %w", err)
	}
	return string(encoded), nil
}

// renderAcceptanceExamplesForCritic renders the requirement's own acceptance
// examples to text, or "" when the requirement states none — which
// assembleCriticPacket then refuses on exactly like any other missing part,
// rather than sending the critic a packet with nothing to check requirement
// interpretation against.
func renderAcceptanceExamplesForCritic(requirement string) (string, error) {
	examples := parseAcceptanceExamples(requirement)
	if len(examples) == 0 {
		return "", nil
	}
	encoded, err := json.MarshalIndent(examples, "", "  ")
	if err != nil {
		return "", fmt.Errorf(
			"encode acceptance examples for critic packet: %w", err)
	}
	return string(encoded), nil
}

// assembleCriticPacketFromWorktree gathers a packet's five content parts
// from what this run's own stages already establish and binds them to
// diff's revision (PIPE-093).
//
// diff is the caller's already-computed gitwork.TaskDiff rather than
// something this function fetches for itself: AgentExecution holds no
// gitwork.Service reference today (only a worktreeBindingReader for base-
// revision lookups), and giving it one is a change to agent_execution.go's
// own struct, which is this session's hard exclusion and another lane's
// file. A caller that owns a gitwork.Service (review_evidence.go and
// review_mutations.go already do, via their own diffs field) can call
// GetTaskDiff itself and pass the result straight through.
//
// threatModel is likewise the caller's own judgement — see criticPacket's
// doc comment for why nothing here can derive one.
func assembleCriticPacketFromWorktree(
	worktree, requirement, threatModel string, diff gitwork.TaskDiff,
) (criticPacket, error) {
	contracts, err := renderContractsForCritic(worktree)
	if err != nil {
		return criticPacket{}, err
	}
	dataModel, err := renderDataModelForCritic(worktree)
	if err != nil {
		return criticPacket{}, err
	}
	examples, err := renderAcceptanceExamplesForCritic(requirement)
	if err != nil {
		return criticPacket{}, err
	}
	revision := strings.TrimSpace(diff.HeadRevision)
	if revision == "" {
		revision = strings.TrimSpace(diff.Identity)
	}
	return assembleCriticPacket(
		revision, contracts, dataModel, threatModel, examples, diff.UnifiedDiff)
}
