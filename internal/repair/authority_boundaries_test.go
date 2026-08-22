package repair

import (
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/domain"
)

// PIPE-145bh ("Add exhaustive unit and property tests for authority
// hashing, canonical resolution, topology compilation, scope partitions,
// oracle immutability, lifecycle transitions, leases, lineage, barrier
// freshness, recurrence, and retry classification").
//
// Every function this file exercises already has its own focused test
// elsewhere -- this file adds nothing to what is individually proven.
// What it adds is the thing PIPE-145bh actually asks for: ONE table, in
// ONE place, that names every authority boundary in the repair path
// (Verify's own eleven categories) and asserts each one refuses what it
// must. A reader who wants to know "does this system actually enforce X"
// can answer it here without reconstructing the answer across a dozen
// files.
//
// Two categories this table does not cover -- recurrence and the
// lease/lineage/barrier CAS mechanics that only exist once real SQLite is
// involved -- are covered by
// internal/storage/repair_authority_boundaries_test.go instead, for the
// same reason PIPE-145l's own tests live in storage: those boundaries are
// enforced by a live database transaction and a schema trigger, not by a
// pure function this package can call. What THIS file covers for leases
// and lineage is the shape-level refusal domain.NewRepairMutationLease and
// domain.NewCanonicalRepairRevision/NewRepairIntegration already enforce
// before a record is even eligible to reach storage.
//
// Each row's Act runs the real function under real (mostly hand-built,
// deliberately minimal) input and either wants nil (a compliant case is
// admitted -- proving the boundary discriminates rather than blanket
// refuses) or wants an error containing WantSubstring.
type authorityBoundaryCase struct {
	Boundary      string
	Name          string
	Act           func() error
	WantSubstring string // "" means Act must return nil
}

func hex64(character byte) string {
	return strings.Repeat(string(character), 64)
}

func TestPIPE145bh_AuthorityBoundarySuite(t *testing.T) {
	must, good := hex64('1'), hex64('2')
	preference, memory, shape := hex64('4'), hex64('5'), hex64('6')
	candidate := hex64('7')

	freshManifest, err := NewAuthorityManifest(must, good, preference, memory, shape, candidate)
	if err != nil {
		t.Fatalf("build fixture authority manifest: %v", err)
	}

	catalogFile := Surface{Kind: SurfaceFile, Name: "main.go"}
	catalogPackage := Surface{Kind: SurfacePackage, Name: "main"}
	catalogSymbol := Surface{Kind: SurfaceSymbol, Name: "Handler", Parent: catalogFile.Key()}
	catalog, err := NewSurfaceSet(catalogFile, catalogPackage, catalogSymbol)
	if err != nil {
		t.Fatalf("build fixture surface catalog: %v", err)
	}
	oracleSurface := Surface{Kind: SurfaceOracle, Name: "invariant-1"}
	oracleCatalog, err := NewSurfaceSet(oracleSurface)
	if err != nil {
		t.Fatalf("build fixture oracle catalog: %v", err)
	}
	writeOutsideOracle, _ := NewSurfaceSet(catalogFile)
	writeIntoOracle, _ := NewSurfaceSet(oracleSurface)

	scheduled, _ := NewSurfaceSet(catalogFile, catalogPackage, catalogSymbol)
	predicted, _ := NewSurfaceSet(catalogFile, catalogSymbol)
	compliantObserved, _ := NewSurfaceSet(catalogSymbol)
	unscheduledObserved, _ := NewSurfaceSet(Surface{Kind: SurfaceFile, Name: "other.go"})
	unpredictedObserved, _ := NewSurfaceSet(catalogPackage)

	cases := []authorityBoundaryCase{
		// --- authority hashing ---
		{
			Boundary: "authority-hashing", Name: "domain manifest whose AuthorityHash does not match its MUST/GOOD/oracle components is refused",
			Act: func() error {
				manifestID, _ := domain.NewAuthorityManifestID()
				projectID, _ := domain.ParseProjectID("prj_018f0c12-3456-7abc-8def-0123456789ab")
				h := func(c byte) domain.ContentHash { v, _ := domain.ParseContentHash(hex64(c)); return v }
				_, err := domain.NewAuthorityManifest(domain.AuthorityManifest{
					ID: manifestID, ProjectID: projectID,
					MustHash: h('1'), GoodHash: h('2'), PreferenceHash: h('4'), MemoryHash: h('5'), ShapeHash: h('6'),
					OracleHash: h('3'), AuthorityHash: h('9'), // wrong: not derived from must/good/oracle
					SourceRevisionHash: h('a'), ProvenanceHash: h('b'),
				})
				return err
			},
			WantSubstring: "authority manifest hash does not match",
		},
		{
			Boundary: "authority-hashing", Name: "domain manifest whose AuthorityHash correctly derives from its components is accepted",
			Act: func() error {
				manifestID, _ := domain.NewAuthorityManifestID()
				projectID, _ := domain.ParseProjectID("prj_018f0c12-3456-7abc-8def-0123456789ab")
				h := func(c byte) domain.ContentHash { v, _ := domain.ParseContentHash(hex64(c)); return v }
				derived, err := domain.DeriveAuthorityManifestHash(h('1'), h('2'), h('3'))
				if err != nil {
					return err
				}
				_, err = domain.NewAuthorityManifest(domain.AuthorityManifest{
					ID: manifestID, ProjectID: projectID,
					MustHash: h('1'), GoodHash: h('2'), PreferenceHash: h('4'), MemoryHash: h('5'), ShapeHash: h('6'),
					OracleHash: h('3'), AuthorityHash: derived,
					SourceRevisionHash: h('a'), ProvenanceHash: h('b'),
				})
				return err
			},
		},
		{
			Boundary: "authority-hashing", Name: "epoch authority carrying a candidate hash other than the frontier's own is STALE_FRONTIER",
			Act: func() error {
				return freshManifest.ValidateCurrent(hex64('9'), freshManifest.Hash)
			},
			WantSubstring: "STALE_FRONTIER",
		},
		{
			Boundary: "authority-hashing", Name: "epoch authority carrying an authority-manifest hash other than the one actually bound is STALE_AUTHORITY",
			Act: func() error {
				return freshManifest.ValidateCurrent(freshManifest.CandidateHash, hex64('9'))
			},
			WantSubstring: "STALE_AUTHORITY",
		},
		{
			Boundary: "authority-hashing", Name: "a manifest tampered after hashing fails its own integrity check",
			Act: func() error {
				tampered := freshManifest
				tampered.MustHash = hex64('8')
				return tampered.ValidateCurrent(tampered.CandidateHash, tampered.Hash)
			},
			WantSubstring: "integrity failure",
		},
		{
			Boundary: "authority-hashing", Name: "current candidate and authority hash together are accepted",
			Act: func() error {
				return freshManifest.ValidateCurrent(freshManifest.CandidateHash, freshManifest.Hash)
			},
		},

		// --- canonical resolution ---
		{
			Boundary: "canonical-resolution", Name: "a proposal naming a surface absent from the host catalog is UNRESOLVED_SURFACE",
			Act: func() error {
				_, err := ResolveSurfaceProposals([]SurfaceProposal{{Kind: SurfaceFile, Name: "nonexistent.go"}}, catalog)
				return err
			},
			WantSubstring: "UNRESOLVED_SURFACE",
		},
		{
			Boundary: "canonical-resolution", Name: "a proposal claiming a parent the canonical catalog does not agree with is UNRESOLVED_SURFACE",
			Act: func() error {
				_, err := ResolveSurfaceProposals([]SurfaceProposal{{Kind: SurfaceSymbol, Name: "Handler", Parent: "file:other.go"}}, catalog)
				return err
			},
			WantSubstring: "UNRESOLVED_SURFACE",
		},
		{
			Boundary: "canonical-resolution", Name: "a proposal that exactly narrows to a real catalog item is accepted",
			Act: func() error {
				resolved, err := ResolveSurfaceProposals([]SurfaceProposal{{Kind: SurfaceSymbol, Name: "Handler"}}, catalog)
				if err == nil && resolved.Len() != 1 {
					return &ScopeInsufficient{Reason: "resolution did not narrow to exactly one surface"}
				}
				return err
			},
		},

		// --- topology compilation ---
		{
			Boundary: "topology-compilation", Name: "an explicit dependency on an unknown finding is refused",
			Act: func() error {
				_, err := BuildDependencyGraph([]FindingWork{{ID: "BAD-1", ExplicitDependencies: []string{"BAD-missing"}}}, nil)
				return err
			},
			WantSubstring: "unknown explicit dependency",
		},
		{
			Boundary: "topology-compilation", Name: "a duplicate finding node ID is refused",
			Act: func() error {
				_, err := BuildDependencyGraph([]FindingWork{{ID: "BAD-1"}, {ID: "BAD-1"}}, nil)
				return err
			},
			WantSubstring: "malformed or duplicate graph node",
		},
		{
			Boundary: "topology-compilation", Name: "a self-referencing semantic edge is refused",
			Act: func() error {
				_, err := BuildDependencyGraph([]FindingWork{{ID: "BAD-1"}}, []SemanticEdge{{From: "BAD-1", To: "BAD-1", Strength: DependencyHard}})
				return err
			},
			WantSubstring: "malformed semantic edge",
		},
		{
			Boundary: "topology-compilation", Name: "two independent findings with no overlap compile without error",
			Act: func() error {
				_, err := BuildDependencyGraph([]FindingWork{{ID: "BAD-1"}, {ID: "BAD-2"}}, nil)
				return err
			},
		},

		// --- scope partitions ---
		{
			Boundary: "scope-partitions", Name: "a patch proposal against a base other than the staged base is STALE_BASE",
			Act: func() error {
				return CheckPatchScope(hex64('1'), hex64('2'), compliantObserved, predicted, scheduled)
			},
			WantSubstring: "STALE_BASE",
		},
		{
			Boundary: "scope-partitions", Name: "an observed write outside the scheduled surface set is FORBIDDEN_WRITE",
			Act: func() error {
				return CheckPatchScope(hex64('1'), hex64('1'), unscheduledObserved, predicted, scheduled)
			},
			WantSubstring: "FORBIDDEN_WRITE",
		},
		{
			Boundary: "scope-partitions", Name: "an observed write inside scheduled but outside predicted scope is TOPOLOGY_MISPREDICTION",
			Act: func() error {
				return CheckPatchScope(hex64('1'), hex64('1'), unpredictedObserved, predicted, scheduled)
			},
			WantSubstring: "TOPOLOGY_MISPREDICTION",
		},
		{
			Boundary: "scope-partitions", Name: "an observed write inside both predicted and scheduled scope is accepted",
			Act: func() error {
				return CheckPatchScope(hex64('1'), hex64('1'), compliantObserved, predicted, scheduled)
			},
		},
		{
			Boundary: "scope-partitions", Name: "a patch exceeding its file budget is refused",
			Act: func() error {
				writes, _ := NewSurfaceSet(Surface{Kind: SurfaceFile, Name: "a.go"}, Surface{Kind: SurfaceFile, Name: "b.go"})
				return EvaluateBudget(PatchBudget{Revision: "budget-1", MaxFiles: 1}, PatchEffects{Writes: writes})
			},
			WantSubstring: "SCOPE_INSUFFICIENT",
		},
		{
			Boundary: "scope-partitions", Name: "widening a budget without raising any limit is refused",
			Act: func() error {
				prior := PatchBudget{Revision: "budget-1", MaxFiles: 2}
				_, err := WidenBudget(prior, "budget-2", PatchBudget{Revision: "ignored", MaxFiles: 1})
				return err
			},
			WantSubstring: "widening cannot narrow",
		},

		// --- oracle immutability ---
		{
			Boundary: "oracle-immutability", Name: "an observed write overlapping an authoritative oracle surface is refused",
			Act: func() error {
				return CheckOracleMutation(writeIntoOracle, oracleCatalog)
			},
			WantSubstring: "ORACLE_MUTATION_ATTEMPT",
		},
		{
			Boundary: "oracle-immutability", Name: "an observed write disjoint from every oracle surface is accepted",
			Act: func() error {
				return CheckOracleMutation(writeOutsideOracle, oracleCatalog)
			},
		},

		// --- lifecycle transitions ---
		{
			Boundary: "lifecycle-transitions", Name: "a repair epoch cannot jump straight from open to promotable",
			Act: func() error {
				return domain.ValidateRepairEpochTransition(domain.RepairEpochStateOpen, domain.RepairEpochStatePromotable)
			},
			WantSubstring: "repair epoch",
		},
		{
			Boundary: "lifecycle-transitions", Name: "a repair epoch may move from reviewing to promotable",
			Act: func() error {
				return domain.ValidateRepairEpochTransition(domain.RepairEpochStateReviewing, domain.RepairEpochStatePromotable)
			},
		},
		{
			Boundary: "lifecycle-transitions", Name: "a repair group cannot jump straight from pending to complete",
			Act: func() error {
				return domain.ValidateRepairGroupTransition(domain.RepairGroupPending, domain.RepairGroupComplete)
			},
			WantSubstring: "repair group",
		},
		{
			Boundary: "lifecycle-transitions", Name: "a repair group may move from validating to complete",
			Act: func() error {
				return domain.ValidateRepairGroupTransition(domain.RepairGroupValidating, domain.RepairGroupComplete)
			},
		},
		{
			Boundary: "lifecycle-transitions", Name: "a repair attempt cannot jump straight from running to consumed",
			Act: func() error {
				return domain.ValidateRepairAttemptTransition(domain.RepairAttemptRunning, domain.RepairAttemptConsumed)
			},
			WantSubstring: "repair attempt",
		},
		{
			Boundary: "lifecycle-transitions", Name: "a repair attempt may move from result-persisted to consumed",
			Act: func() error {
				return domain.ValidateRepairAttemptTransition(domain.RepairAttemptResultPersisted, domain.RepairAttemptConsumed)
			},
		},

		// --- leases ---
		{
			Boundary: "leases", Name: "a mutation lease with a zero expiry is refused",
			Act: func() error {
				leaseID, _ := domain.NewRepairLeaseID()
				epochID, _ := domain.ParseRepairEpochID("rep_018f0c12-3456-7abc-8def-0123456789ab")
				groupID, _ := domain.NewRepairGroupID()
				attemptID, _ := domain.NewRepairAttemptID()
				h := func(c byte) domain.ContentHash { v, _ := domain.ParseContentHash(hex64(c)); return v }
				_, err := domain.NewRepairMutationLease(domain.RepairMutationLease{
					ID: leaseID, EpochID: epochID, GroupID: groupID, AttemptID: attemptID,
					SurfaceManifestHash: h('1'), ProvenanceHash: h('2'),
				})
				return err
			},
			WantSubstring: "mutation lease",
		},
		{
			Boundary: "leases", Name: "a fully specified mutation lease is accepted",
			Act: func() error {
				leaseID, _ := domain.NewRepairLeaseID()
				epochID, _ := domain.ParseRepairEpochID("rep_018f0c12-3456-7abc-8def-0123456789ab")
				groupID, _ := domain.NewRepairGroupID()
				attemptID, _ := domain.NewRepairAttemptID()
				h := func(c byte) domain.ContentHash { v, _ := domain.ParseContentHash(hex64(c)); return v }
				_, err := domain.NewRepairMutationLease(domain.RepairMutationLease{
					ID: leaseID, EpochID: epochID, GroupID: groupID, AttemptID: attemptID,
					SurfaceManifestHash: h('1'), ProvenanceHash: h('2'), ExpiresAt: time.Now().Add(time.Minute),
				})
				return err
			},
		},

		// --- lineage ---
		{
			Boundary: "lineage", Name: "a non-root revision with no parent is refused as an orphan",
			Act: func() error {
				revisionID, _ := domain.NewStagedRevisionID()
				epochID, _ := domain.ParseRepairEpochID("rep_018f0c12-3456-7abc-8def-0123456789ab")
				h := func(c byte) domain.ContentHash { v, _ := domain.ParseContentHash(hex64(c)); return v }
				_, err := domain.NewCanonicalRepairRevision(domain.CanonicalRepairRevision{
					ID: revisionID, EpochID: epochID, Kind: domain.StagedRevisionPatch,
					RootHash: h('1'), ParentHash: h('2'), CandidateHash: h('3'), ProvenanceHash: h('4'),
				})
				return err
			},
			WantSubstring: "requires a parent",
		},
		{
			Boundary: "lineage", Name: "an integration cycle (output listed as its own input) is refused",
			Act: func() error {
				integrationID, _ := domain.NewRepairIntegrationID()
				epochID, _ := domain.ParseRepairEpochID("rep_018f0c12-3456-7abc-8def-0123456789ab")
				outputID, _ := domain.NewStagedRevisionID()
				h := func(c byte) domain.ContentHash { v, _ := domain.ParseContentHash(hex64(c)); return v }
				_, err := domain.NewRepairIntegration(domain.RepairIntegration{
					ID: integrationID, EpochID: epochID, OutputRevisionID: outputID,
					InputRevisionIDs: []domain.StagedRevisionID{outputID},
					OrderingHash:     h('1'), ProvenanceHash: h('2'),
				})
				return err
			},
			WantSubstring: "integration revision references are invalid",
		},
		{
			Boundary: "lineage", Name: "a root revision is refused if it claims an origin group or attempt",
			Act: func() error {
				revisionID, _ := domain.NewStagedRevisionID()
				epochID, _ := domain.ParseRepairEpochID("rep_018f0c12-3456-7abc-8def-0123456789ab")
				groupID, _ := domain.NewRepairGroupID()
				h := func(c byte) domain.ContentHash { v, _ := domain.ParseContentHash(hex64(c)); return v }
				_, err := domain.NewCanonicalRepairRevision(domain.CanonicalRepairRevision{
					ID: revisionID, EpochID: epochID, Kind: domain.StagedRevisionRoot,
					RootHash: h('1'), ParentHash: h('1'), CandidateHash: h('3'), ProvenanceHash: h('4'),
					OriginGroupID: &groupID,
				})
				return err
			},
			WantSubstring: "root revision cannot claim an origin",
		},

		// --- barrier freshness ---
		{
			Boundary: "barrier-freshness", Name: "a gate binding missing any freshness dimension's hash is refused",
			Act: func() error {
				h := func(c byte) domain.ContentHash { v, _ := domain.ParseContentHash(hex64(c)); return v }
				_, err := domain.NewRepairGateBinding(domain.RepairGateBinding{
					CandidateHash: h('1'), AuthorityManifestHash: h('2'), OracleManifestHash: h('3'), ResultHash: h('5'),
					// EnvironmentHash deliberately omitted.
				})
				return err
			},
			WantSubstring: "gate",
		},
		{
			Boundary: "barrier-freshness", Name: "a gate binding carrying every freshness dimension is accepted",
			Act: func() error {
				h := func(c byte) domain.ContentHash { v, _ := domain.ParseContentHash(hex64(c)); return v }
				_, err := domain.NewRepairGateBinding(domain.RepairGateBinding{
					CandidateHash: h('1'), AuthorityManifestHash: h('2'), OracleManifestHash: h('3'), EnvironmentHash: h('4'), ResultHash: h('5'),
				})
				return err
			},
		},

		// --- retry classification ---
		{
			Boundary: "retry-classification", Name: "two simultaneous failure signals are refused as ambiguous",
			Act: func() error {
				_, err := ClassifyFailure(FailureSignal{ScopeViolation: true, StaleBase: true})
				return err
			},
			WantSubstring: "ambiguous failure signals",
		},
		{
			Boundary: "retry-classification", Name: "no failure signal at all is refused rather than defaulted",
			Act: func() error {
				_, err := ClassifyFailure(FailureSignal{})
				return err
			},
			WantSubstring: "unknown failure",
		},
		{
			Boundary: "retry-classification", Name: "a scope violation classifies to the patcher with scope sharpened",
			Act: func() error {
				kind, err := ClassifyFailure(FailureSignal{ScopeViolation: true})
				if err != nil {
					return err
				}
				policy, err := PolicyFor(kind)
				if err != nil {
					return err
				}
				if policy.Target != RetryPatcher || !policy.SharpenScope {
					return &ScopeInsufficient{Reason: "scope violation routed to " + string(policy.Target)}
				}
				return nil
			},
		},
		{
			Boundary: "retry-classification", Name: "stale authority classifies to the planner with a rebase, never to the patcher",
			Act: func() error {
				kind, err := ClassifyFailure(FailureSignal{StaleAuthority: true})
				if err != nil {
					return err
				}
				policy, err := PolicyFor(kind)
				if err != nil {
					return err
				}
				if policy.Target != RetryPlanner || !policy.Rebase {
					return &ScopeInsufficient{Reason: "stale authority routed to " + string(policy.Target)}
				}
				return nil
			},
		},
	}

	seenBoundaries := map[string]bool{}
	for _, testCase := range cases {
		t.Run(testCase.Boundary+"/"+testCase.Name, func(t *testing.T) {
			err := testCase.Act()
			if testCase.WantSubstring == "" {
				if err != nil {
					t.Fatalf("compliant case refused: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("boundary %q did not refuse; want error containing %q", testCase.Boundary, testCase.WantSubstring)
			}
			if !strings.Contains(err.Error(), testCase.WantSubstring) {
				t.Fatalf("error = %q, want it to contain %q", err.Error(), testCase.WantSubstring)
			}
		})
		seenBoundaries[testCase.Boundary] = true
	}

	// The Verify clause names eleven categories; recurrence and the
	// database-only halves of leases/lineage/barrier-freshness live in
	// internal/storage/repair_authority_boundaries_test.go instead (see this
	// file's package comment). This assertion is the map key: every category
	// this file claims to cover must actually have appeared above, so a row
	// deleted by a future edit fails loudly rather than silently shrinking
	// coverage.
	required := []string{
		"authority-hashing", "canonical-resolution", "topology-compilation", "scope-partitions",
		"oracle-immutability", "lifecycle-transitions", "leases", "lineage", "barrier-freshness",
		"retry-classification",
	}
	for _, boundary := range required {
		if !seenBoundaries[boundary] {
			t.Fatalf("required authority boundary %q has no case in this suite", boundary)
		}
	}
}
