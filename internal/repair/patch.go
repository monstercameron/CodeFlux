package repair

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

const PatchInstruction = `Return one bounded unified diff against the exact base hash. Name only assigned findings, predicted reads and writes, changed tests, and assumptions. Do not return replacement inventories, whole artifacts, or pathless narrative.`

type PatchContract struct {
	EpochRootHash         string
	GroupID               string
	BaseHash              string
	AuthorityManifestHash string
	OracleManifestHash    string
	FindingIDs            []string
	ScheduledWrites       SurfaceSet
	BudgetRevision        string
}

func (contract PatchContract) Validate() error {
	if validateHash("epoch root", contract.EpochRootHash) != nil ||
		validateHash("patch base", contract.BaseHash) != nil ||
		validateHash("authority manifest", contract.AuthorityManifestHash) != nil ||
		validateHash("oracle manifest", contract.OracleManifestHash) != nil ||
		validateID("patch group", contract.GroupID) != nil ||
		validateID("budget revision", contract.BudgetRevision) != nil || contract.ScheduledWrites.Len() == 0 {
		return fmt.Errorf("%w: incomplete patch contract", ErrInvalid)
	}
	ids, err := canonicalStrings(contract.FindingIDs)
	if err != nil || len(ids) == 0 {
		return fmt.Errorf("%w: patch contract owns no findings", ErrInvalid)
	}
	return nil
}

type PatchProposal struct {
	EpochRootHash   string
	GroupID         string
	BaseHash        string
	FindingIDs      []string
	PredictedReads  SurfaceSet
	PredictedWrites SurfaceSet
	Patch           string
	TestsChanged    []string
	Assumptions     []string
}
type ProposalRules struct {
	ExpectedEpochRootHash string
	ExpectedGroupID       string
	ExpectedBaseHash      string
	AssignedFindingIDs    map[string]struct{}
	MaxPatchBytes         int
}

type patchProposalWire struct {
	EpochRootHash   string    `json:"epoch_root_hash"`
	GroupID         string    `json:"group_id"`
	BaseHash        string    `json:"base_hash"`
	FindingIDs      []string  `json:"finding_ids"`
	PredictedReads  []Surface `json:"predicted_reads"`
	PredictedWrites []Surface `json:"predicted_writes"`
	Patch           string    `json:"patch"`
	TestsChanged    []string  `json:"tests_added_or_modified"`
	Assumptions     []string  `json:"assumptions"`
}

func DecodePatchProposal(data []byte, rules ProposalRules) (PatchProposal, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var wire patchProposalWire
	if err := decoder.Decode(&wire); err != nil {
		return PatchProposal{}, fmt.Errorf("decode patch proposal: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return PatchProposal{}, fmt.Errorf("%w: trailing patch proposal content", ErrInvalid)
	}
	reads, err := NewSurfaceSet(wire.PredictedReads...)
	if err != nil {
		return PatchProposal{}, err
	}
	writes, err := NewSurfaceSet(wire.PredictedWrites...)
	if err != nil {
		return PatchProposal{}, err
	}
	proposal := PatchProposal{wire.EpochRootHash, wire.GroupID, wire.BaseHash, wire.FindingIDs, reads, writes, wire.Patch, wire.TestsChanged, wire.Assumptions}
	if err := proposal.Validate(rules); err != nil {
		return PatchProposal{}, err
	}
	return proposal, nil
}

func (proposal PatchProposal) Validate(rules ProposalRules) error {
	if rules.ExpectedEpochRootHash != "" && (validateHash("epoch root", proposal.EpochRootHash) != nil || proposal.EpochRootHash != rules.ExpectedEpochRootHash) {
		return fmt.Errorf("%w: stale repair epoch root", ErrInvalid)
	}
	if rules.ExpectedGroupID != "" && (validateID("patch group", proposal.GroupID) != nil || proposal.GroupID != rules.ExpectedGroupID) {
		return fmt.Errorf("%w: patch escaped assigned group", ErrInvalid)
	}
	if validateHash("patch base", proposal.BaseHash) != nil || proposal.BaseHash != rules.ExpectedBaseHash {
		return fmt.Errorf("%w: stale patch base", ErrInvalid)
	}
	ids, err := canonicalStrings(proposal.FindingIDs)
	if err != nil || len(ids) == 0 {
		return fmt.Errorf("%w: patch must name assigned findings", ErrInvalid)
	}
	for _, id := range ids {
		if _, ok := rules.AssignedFindingIDs[id]; !ok {
			return fmt.Errorf("%w: unassigned finding %s", ErrInvalid, id)
		}
	}
	if strings.TrimSpace(proposal.Patch) == "" || !strings.Contains(proposal.Patch, "@@") || strings.Contains(proposal.Patch, "*** Begin File") || strings.Contains(proposal.Patch, "whole artifact") {
		return fmt.Errorf("%w: patch must be a bounded unified delta", ErrInvalid)
	}
	if rules.MaxPatchBytes > 0 && len(proposal.Patch) > rules.MaxPatchBytes {
		return fmt.Errorf("%w: patch exceeds byte limit", ErrInvalid)
	}
	if proposal.PredictedWrites.Len() == 0 {
		return fmt.Errorf("%w: no-op proposal", ErrInvalid)
	}
	_, err = canonicalStrings(proposal.TestsChanged)
	if err != nil {
		return err
	}
	_, err = canonicalStrings(proposal.Assumptions)
	return err
}

type PatchBudget struct {
	Revision                                                       string
	MaxFiles, MaxPackages, MaxSymbols, MaxChangedLines             int
	AllowPublicAPIChange, AllowSchemaChange, AllowDependencyChange bool
	AllowOracleMutation                                            bool
}
type PatchEffects struct {
	Writes                                             SurfaceSet
	ChangedLines                                       int
	PublicAPIChanged, SchemaChanged, DependencyChanged bool
	OracleMutated                                      bool
}
type ScopeInsufficient struct {
	Required SurfaceSet
	Reason   string
}

func (failure ScopeInsufficient) Error() string { return "SCOPE_INSUFFICIENT: " + failure.Reason }

func EvaluateBudget(budget PatchBudget, effects PatchEffects) error {
	if validateID("budget revision", budget.Revision) != nil || budget.MaxFiles < 0 || budget.MaxPackages < 0 || budget.MaxSymbols < 0 || budget.MaxChangedLines < 0 {
		return fmt.Errorf("%w: malformed patch budget", ErrInvalid)
	}
	counts := map[SurfaceKind]int{}
	for _, surface := range effects.Writes.items {
		counts[surface.Kind]++
	}
	reason := ""
	switch {
	case counts[SurfaceFile] > budget.MaxFiles:
		reason = "file limit"
	case counts[SurfacePackage] > budget.MaxPackages:
		reason = "package limit"
	case counts[SurfaceSymbol] > budget.MaxSymbols:
		reason = "symbol limit"
	case effects.ChangedLines > budget.MaxChangedLines:
		reason = "changed-line limit"
	case effects.PublicAPIChanged && !budget.AllowPublicAPIChange:
		reason = "public API change"
	case effects.SchemaChanged && !budget.AllowSchemaChange:
		reason = "schema change"
	case effects.DependencyChanged && !budget.AllowDependencyChange:
		reason = "dependency change"
	case effects.OracleMutated && !budget.AllowOracleMutation:
		reason = "authoritative oracle mutation"
	}
	if reason != "" {
		return ScopeInsufficient{Required: effects.Writes, Reason: reason}
	}
	return nil
}

func WidenBudget(prior PatchBudget, newRevision string, required PatchBudget) (PatchBudget, error) {
	if validateID("new budget revision", newRevision) != nil || newRevision == prior.Revision {
		return PatchBudget{}, fmt.Errorf("%w: widening requires new host revision", ErrInvalid)
	}
	if required.MaxFiles < prior.MaxFiles || required.MaxPackages < prior.MaxPackages || required.MaxSymbols < prior.MaxSymbols || required.MaxChangedLines < prior.MaxChangedLines || (!required.AllowPublicAPIChange && prior.AllowPublicAPIChange) || (!required.AllowSchemaChange && prior.AllowSchemaChange) || (!required.AllowDependencyChange && prior.AllowDependencyChange) || (!required.AllowOracleMutation && prior.AllowOracleMutation) {
		return PatchBudget{}, fmt.Errorf("%w: widening cannot narrow", ErrInvalid)
	}
	required.Revision = newRevision
	return required, nil
}

type ScopeRefusalKind string

const (
	ScopeUndeclared ScopeRefusalKind = "UNDECLARED_WRITE"
	ScopeForbidden  ScopeRefusalKind = "FORBIDDEN_WRITE"
	ScopeStale      ScopeRefusalKind = "STALE_BASE"
	ScopeTopology   ScopeRefusalKind = "TOPOLOGY_MISPREDICTION"
)

type ScopeRefusal struct {
	Kind     ScopeRefusalKind
	Observed SurfaceSet
	Detail   string
}

func (refusal ScopeRefusal) Error() string { return string(refusal.Kind) + ": " + refusal.Detail }

func CheckPatchScope(expectedBase, proposalBase string, observed, predicted, scheduled SurfaceSet) error {
	if validateHash("expected base", expectedBase) != nil || proposalBase != expectedBase {
		return ScopeRefusal{Kind: ScopeStale, Observed: observed, Detail: "proposal base does not match staged base"}
	}
	ok, err := observed.SubsetOf(scheduled)
	if err != nil {
		return ScopeRefusal{Kind: ScopeForbidden, Observed: observed, Detail: err.Error()}
	}
	if !ok {
		return ScopeRefusal{Kind: ScopeForbidden, Observed: observed, Detail: "observed writes exceed scheduled scope"}
	}
	ok, err = observed.SubsetOf(predicted)
	if err != nil {
		return ScopeRefusal{Kind: ScopeTopology, Observed: observed, Detail: err.Error()}
	}
	if !ok {
		return ScopeRefusal{Kind: ScopeTopology, Observed: observed, Detail: "observed writes exceed predicted scope inside scheduled allowance"}
	}
	return nil
}

func CheckOracleMutation(observedWrites, authoritativeOracles SurfaceSet) error {
	overlap, err := observedWrites.Intersects(authoritativeOracles)
	if err != nil {
		return ScopeRefusal{Kind: ScopeForbidden, Observed: observedWrites, Detail: err.Error()}
	}
	if overlap {
		return ScopeRefusal{Kind: ScopeForbidden, Observed: observedWrites, Detail: "ORACLE_MUTATION_ATTEMPT"}
	}
	return nil
}
