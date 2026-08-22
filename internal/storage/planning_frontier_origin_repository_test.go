package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"testing"

	"codeflux.dev/codeflux/internal/planning"
)

// planningOriginRevisionFixture provisions one real planning graph through
// seed -> accepted interface turn -> sealed cleared review, so
// PIPE-139dq tests have real (graph_id, revision) rows, a real accepted
// turn ID, and a real sealed review ID to bind origin rows to.
type planningOriginRevisionFixture struct {
	graphID           string
	turnID            string
	reviewID          string
	seedRevision      uint64
	screeningRevision uint64
	acceptedRevision  uint64
}

func provisionPlanningOriginRevisions(
	t *testing.T, fixture boundAgentRunFixture, graphID string, base int,
) planningOriginRevisionFixture {
	t.Helper()
	if err := fixture.repositories.CreatePlanningGraph(t.Context(), CreatePlanningGraph{
		TaskID: fixture.task.ID, RunID: fixture.runID, GraphID: graphID,
		RepositoryRevision: "repo-rev", RequirementRevision: fixture.requirement.Revision,
	}); err != nil {
		t.Fatal(err)
	}
	seed, err := planning.NewSeed(planning.SeedInput{
		GraphID: graphID, RepositoryRevision: "repo-rev",
		RequirementRevision: fixture.requirement.Revision, RequirementBody: fixture.message.BodyRedacted,
		RequirementSHA256: fixture.requirement.OriginalBodySHA256,
	})
	if err != nil {
		t.Fatal(err)
	}
	// CreatePlanningGraph itself inserts frontier revision 1 -- the true
	// seed -- before this function ever runs. clearSeedScreenings advances
	// that to revision 2 (the trusted-screening mutation), so seed.Revision
	// after this call names the SCREENING revision, not the seed revision.
	const trueSeedRevision = 1
	seed = clearSeedScreenings(t, fixture.repositories, seed)
	screeningRevision := seed.Revision
	turn := planningDispatch()
	turn.ID = fmt.Sprintf("turn-origin-%d", base)
	turn.GraphID, turn.DispatchKey = graphID, fmt.Sprintf("origin-dispatch-%d", base)
	turn.PredecessorRevision = seed.Revision
	if err := fixture.repositories.RecordPlanningPhaseDispatch(t.Context(), turn); err != nil {
		t.Fatal(err)
	}
	reply, event := `{}`, `{"type":"turn.completed"}`
	if err := fixture.repositories.RecordPlanningPhaseResponse(t.Context(), RecordPlanningPhaseResponse{
		ID: turn.ID, ReplySHA256: planningBodySHA(reply), ReplyRedacted: reply,
		EventSHA256: planningBodySHA(event), EventRedacted: event,
		UsageRedactedJSON: `{}`, DecodeAccepted: true, SemanticAccepted: true,
	}); err != nil {
		t.Fatal(err)
	}
	interfaceGraph := planningInterfaceFromSeed(seed)
	if err := fixture.repositories.AcceptPlanningPhase(t.Context(), turn.ID, seed.Revision, interfaceGraph, nil); err != nil {
		t.Fatal(err)
	}
	reviewID := fmt.Sprintf("review-origin-%d", base)
	report := "independent review cleared for origin fixture"
	if err := fixture.repositories.RecordSealedPlanningPhaseReview(t.Context(), RecordSealedPlanningPhaseReview{
		Review: RecordPlanningPhaseReview{
			ID: reviewID, GraphID: graphID, FrontierRevision: interfaceGraph.Revision, PhaseTurnID: turn.ID,
			ReviewerIdentifier: "carson", ReviewerProvider: "independent", ReviewerLineage: "audit",
			ReviewerRank: 3, Status: "cleared", ReportSHA256: planningBodySHA(report), ReportRedacted: report,
		},
	}); err != nil {
		t.Fatal(err)
	}
	return planningOriginRevisionFixture{
		graphID: graphID, turnID: turn.ID, reviewID: reviewID,
		seedRevision: trueSeedRevision, screeningRevision: screeningRevision,
		acceptedRevision: interfaceGraph.Revision,
	}
}

func TestPIPE139dq_ValidationRejectsUnknownMutationKindAndActorAuthority(t *testing.T) {
	base := RecordPlanningFrontierRevisionOrigin{
		GraphID: "g", Revision: 1, MutationKind: PlanningFrontierMutationSeed,
		ActorIdentifier: "codeflux-coordinator", ActorAuthority: PlanningOriginAuthorityCoordinator,
		SourceEvidenceRedacted: "requirement revision 1",
	}
	if err := validatePlanningFrontierRevisionOrigin(base); err != nil {
		t.Fatalf("valid seed origin rejected: %v", err)
	}
	unknownKind := base
	unknownKind.MutationKind = "invented-kind"
	if err := validatePlanningFrontierRevisionOrigin(unknownKind); err == nil {
		t.Fatal("an undeclared mutation kind was accepted")
	}
	unknownAuthority := base
	unknownAuthority.ActorAuthority = "omniscient"
	if err := validatePlanningFrontierRevisionOrigin(unknownAuthority); err == nil {
		t.Fatal("an undeclared actor authority was accepted")
	}
}

func TestPIPE139dq_MutationShapePerKindIsEnforced(t *testing.T) {
	for _, test := range []struct {
		name   string
		valid  RecordPlanningFrontierRevisionOrigin
		break_ func(*RecordPlanningFrontierRevisionOrigin)
	}{
		{
			name: "seed",
			valid: RecordPlanningFrontierRevisionOrigin{
				GraphID: "g", Revision: 1, MutationKind: PlanningFrontierMutationSeed,
				ActorIdentifier: "codeflux-coordinator", ActorAuthority: PlanningOriginAuthorityCoordinator,
				SourceEvidenceRedacted: "requirement identity",
			},
			break_: func(input *RecordPlanningFrontierRevisionOrigin) { input.SourceTurnID = "turn-x" },
		},
		{
			name: "phase-acceptance",
			valid: RecordPlanningFrontierRevisionOrigin{
				GraphID: "g", Revision: 2, MutationKind: PlanningFrontierMutationPhaseAcceptance,
				ActorIdentifier: "gpt-5.6-sol", ActorAuthority: PlanningOriginAuthorityModelProposal,
				SourceTurnID: "turn-x",
			},
			break_: func(input *RecordPlanningFrontierRevisionOrigin) { input.SourceTurnID = "" },
		},
		{
			name: "trusted-screening",
			valid: RecordPlanningFrontierRevisionOrigin{
				GraphID: "g", Revision: 1, MutationKind: PlanningFrontierMutationTrustedScreening,
				ActorIdentifier: "codeflux-coordinator", ActorAuthority: PlanningOriginAuthorityRepository,
				SourceEvidenceRedacted: "feature absence proof",
			},
			break_: func(input *RecordPlanningFrontierRevisionOrigin) { input.SourceEvidenceRedacted = "" },
		},
		{
			name: "review-seal",
			valid: RecordPlanningFrontierRevisionOrigin{
				GraphID: "g", Revision: 2, MutationKind: PlanningFrontierMutationReviewSeal,
				ActorIdentifier: "carson", ActorAuthority: PlanningOriginAuthorityCoordinator,
				SourceTurnID: "turn-x", SourceReviewID: "review-x",
			},
			break_: func(input *RecordPlanningFrontierRevisionOrigin) { input.SourceReviewID = "" },
		},
		{
			name: "verification-promotion",
			valid: RecordPlanningFrontierRevisionOrigin{
				GraphID: "g", Revision: 3, MutationKind: PlanningFrontierMutationVerificationPromotion,
				ActorIdentifier: "codeflux-coordinator", ActorAuthority: PlanningOriginAuthorityCoordinator,
				SourceEvidenceRedacted: "acceptance oracle promoted",
			},
			break_: func(input *RecordPlanningFrontierRevisionOrigin) { input.SourceEvidenceRedacted = "" },
		},
		{
			name: "compilation",
			valid: RecordPlanningFrontierRevisionOrigin{
				GraphID: "g", Revision: 4, MutationKind: PlanningFrontierMutationCompilation,
				ActorIdentifier: "codeflux-coordinator", ActorAuthority: PlanningOriginAuthorityCoordinator,
				SourceReviewID: "review-final",
			},
			break_: func(input *RecordPlanningFrontierRevisionOrigin) { input.SourceReviewID = "" },
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := validatePlanningFrontierRevisionOrigin(test.valid); err != nil {
				t.Fatalf("valid %s origin rejected: %v", test.name, err)
			}
			broken := test.valid
			test.break_(&broken)
			if err := validatePlanningFrontierRevisionOrigin(broken); err == nil {
				t.Fatalf("%s origin missing its required field was accepted", test.name)
			}
		})
	}
}

func TestPIPE139dq_OriginAndFrontierRevisionCommitAtomically(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 900_001)
	provisioned := provisionPlanningOriginRevisions(t, fixture, "planning-origin-atomic", 900_001)

	// The frontier revision this origin names (acceptedRevision) was minted
	// by AcceptPlanningPhase in ITS OWN transaction, before this test ever
	// runs. To prove same-transaction atomicity of the NEW seam this ticket
	// adds, mint one more frontier revision here -- via a direct insert
	// matching planning_frontier_revisions' real schema -- inside the SAME
	// transaction as the origin row that names it, and confirm both commit
	// together.
	nextRevision := provisioned.acceptedRevision + 1
	graphSHA := sha256.Sum256([]byte(fmt.Sprintf("atomic-fixture-%d", nextRevision)))
	origin := RecordPlanningFrontierRevisionOrigin{
		GraphID: provisioned.graphID, Revision: nextRevision,
		MutationKind: PlanningFrontierMutationCompilation, ActorIdentifier: "codeflux-coordinator",
		ActorAuthority: PlanningOriginAuthorityCoordinator, SourceReviewID: provisioned.reviewID,
	}
	_, micros := fixture.repositories.timestamp()
	if err := fixture.repositories.database.RunInTransaction(t.Context(), func(transaction *Transaction) error {
		if _, err := transaction.sql.ExecContext(t.Context(),
			`INSERT INTO planning_frontier_revisions (
				graph_id, revision, predecessor_revision, graph_sha256, graph_redacted_json,
				created_at_unix_micros
			) VALUES (?, ?, ?, ?, ?, ?)`,
			provisioned.graphID, nextRevision, provisioned.acceptedRevision,
			hex.EncodeToString(graphSHA[:]), `{}`, micros,
		); err != nil {
			t.Fatalf("insert fixture frontier revision: %v", err)
		}
		return recordPlanningFrontierRevisionOriginTx(t.Context(), transaction, origin, micros)
	}); err != nil {
		t.Fatalf("atomic commit of revision + origin failed: %v", err)
	}

	var revisionCount int
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(),
		`SELECT count(*) FROM planning_frontier_revisions WHERE graph_id = ? AND revision = ?`,
		provisioned.graphID, nextRevision).Scan(&revisionCount); err != nil {
		t.Fatal(err)
	}
	loadedOrigin, found, err := fixture.repositories.PlanningFrontierRevisionOrigin(t.Context(), provisioned.graphID, nextRevision)
	if err != nil {
		t.Fatal(err)
	}
	if revisionCount != 1 || !found || loadedOrigin.MutationKind != PlanningFrontierMutationCompilation {
		t.Fatalf("atomic commit left revisionCount=%d found=%v origin=%#v", revisionCount, found, loadedOrigin)
	}
}

func TestPIPE139dq_FailedOriginInsertRollsBackTheFrontierRevisionToo(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 900_101)
	provisioned := provisionPlanningOriginRevisions(t, fixture, "planning-origin-rollback", 900_101)

	nextRevision := provisioned.acceptedRevision + 1
	graphSHA := sha256.Sum256([]byte(fmt.Sprintf("rollback-fixture-%d", nextRevision)))
	// A compilation origin with no source review is invalid shape -- it must
	// fail, and its failure must take the frontier revision insert made in
	// the SAME transaction down with it. A crash between "insert the
	// revision" and "insert its origin" must leave NEITHER row, not an
	// orphan revision with an unknown origin.
	invalidOrigin := RecordPlanningFrontierRevisionOrigin{
		GraphID: provisioned.graphID, Revision: nextRevision,
		MutationKind: PlanningFrontierMutationCompilation, ActorIdentifier: "codeflux-coordinator",
		ActorAuthority: PlanningOriginAuthorityCoordinator, // SourceReviewID deliberately omitted
	}
	_, micros := fixture.repositories.timestamp()
	err := fixture.repositories.database.RunInTransaction(t.Context(), func(transaction *Transaction) error {
		if _, execErr := transaction.sql.ExecContext(t.Context(),
			`INSERT INTO planning_frontier_revisions (
				graph_id, revision, predecessor_revision, graph_sha256, graph_redacted_json,
				created_at_unix_micros
			) VALUES (?, ?, ?, ?, ?, ?)`,
			provisioned.graphID, nextRevision, provisioned.acceptedRevision,
			hex.EncodeToString(graphSHA[:]), `{}`, micros,
		); execErr != nil {
			t.Fatalf("insert fixture frontier revision: %v", execErr)
		}
		return recordPlanningFrontierRevisionOriginTx(t.Context(), transaction, invalidOrigin, micros)
	})
	if err == nil {
		t.Fatal("an invalid-shape origin was accepted")
	}

	var revisionCount int
	if scanErr := fixture.repositories.database.sql.QueryRowContext(t.Context(),
		`SELECT count(*) FROM planning_frontier_revisions WHERE graph_id = ? AND revision = ?`,
		provisioned.graphID, nextRevision).Scan(&revisionCount); scanErr != nil {
		t.Fatal(scanErr)
	}
	_, found, lookupErr := fixture.repositories.PlanningFrontierRevisionOrigin(t.Context(), provisioned.graphID, nextRevision)
	if lookupErr != nil {
		t.Fatal(lookupErr)
	}
	if revisionCount != 0 || found {
		t.Fatalf("rollback left orphan state: revisionCount=%d originFound=%v", revisionCount, found)
	}
}

func TestPIPE139dq_EveryMutationKindRoundTrips(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 900_201)
	seedProvisioned := provisionPlanningOriginRevisions(t, fixture, "planning-origin-seed", 900_201)
	acceptProvisioned := provisionPlanningOriginRevisions(t, fixture, "planning-origin-accept", 900_211)
	screenProvisioned := provisionPlanningOriginRevisions(t, fixture, "planning-origin-screen", 900_221)
	sealProvisioned := provisionPlanningOriginRevisions(t, fixture, "planning-origin-seal", 900_231)
	verifyProvisioned := provisionPlanningOriginRevisions(t, fixture, "planning-origin-verify", 900_241)
	compileProvisioned := provisionPlanningOriginRevisions(t, fixture, "planning-origin-compile", 900_251)

	for _, test := range []struct {
		name  string
		input RecordPlanningFrontierRevisionOrigin
	}{
		{"seed", RecordPlanningFrontierRevisionOrigin{
			GraphID: seedProvisioned.graphID, Revision: seedProvisioned.seedRevision,
			MutationKind: PlanningFrontierMutationSeed, ActorIdentifier: "codeflux-coordinator",
			ActorAuthority: PlanningOriginAuthorityCoordinator, SourceEvidenceRedacted: "requirement revision 1",
		}},
		{"phase-acceptance", RecordPlanningFrontierRevisionOrigin{
			GraphID: acceptProvisioned.graphID, Revision: acceptProvisioned.acceptedRevision,
			MutationKind: PlanningFrontierMutationPhaseAcceptance, ActorIdentifier: "gpt-5.6-luna",
			ActorAuthority: PlanningOriginAuthorityModelProposal, SourceTurnID: acceptProvisioned.turnID,
		}},
		{"trusted-screening", RecordPlanningFrontierRevisionOrigin{
			GraphID: screenProvisioned.graphID, Revision: screenProvisioned.screeningRevision,
			MutationKind: PlanningFrontierMutationTrustedScreening, ActorIdentifier: "codeflux-coordinator",
			ActorAuthority: PlanningOriginAuthorityRepository, SourceEvidenceRedacted: "repository scan establishes absence",
		}},
		{"review-seal", RecordPlanningFrontierRevisionOrigin{
			GraphID: sealProvisioned.graphID, Revision: sealProvisioned.acceptedRevision,
			MutationKind: PlanningFrontierMutationReviewSeal, ActorIdentifier: "carson",
			ActorAuthority: PlanningOriginAuthorityCoordinator,
			SourceTurnID:   sealProvisioned.turnID, SourceReviewID: sealProvisioned.reviewID,
		}},
		{"verification-promotion", RecordPlanningFrontierRevisionOrigin{
			GraphID: verifyProvisioned.graphID, Revision: verifyProvisioned.acceptedRevision,
			MutationKind: PlanningFrontierMutationVerificationPromotion, ActorIdentifier: "codeflux-coordinator",
			ActorAuthority: PlanningOriginAuthorityCoordinator, SourceEvidenceRedacted: "acceptance oracle promoted",
		}},
		{"compilation", RecordPlanningFrontierRevisionOrigin{
			GraphID: compileProvisioned.graphID, Revision: compileProvisioned.acceptedRevision,
			MutationKind: PlanningFrontierMutationCompilation, ActorIdentifier: "codeflux-coordinator",
			ActorAuthority: PlanningOriginAuthorityCoordinator, SourceReviewID: compileProvisioned.reviewID,
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := fixture.repositories.RecordPlanningFrontierRevisionOrigin(t.Context(), test.input); err != nil {
				t.Fatalf("record %s origin: %v", test.name, err)
			}
			loaded, found, err := fixture.repositories.PlanningFrontierRevisionOrigin(t.Context(), test.input.GraphID, test.input.Revision)
			if err != nil {
				t.Fatal(err)
			}
			if !found || loaded.MutationKind != test.input.MutationKind ||
				loaded.ActorIdentifier != test.input.ActorIdentifier ||
				loaded.ActorAuthority != test.input.ActorAuthority ||
				loaded.SourceTurnID != test.input.SourceTurnID ||
				loaded.SourceReviewID != test.input.SourceReviewID ||
				loaded.SourceEvidenceRedacted != test.input.SourceEvidenceRedacted {
				t.Fatalf("%s origin round-trip = %#v, want %#v", test.name, loaded, test.input)
			}
		})
	}
}

func TestPIPE139dq_SchemaRefusesAnUndeclaredMutationKindDirectly(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 900_301)
	provisioned := provisionPlanningOriginRevisions(t, fixture, "planning-origin-schema-kind", 900_301)
	_, err := fixture.repositories.database.sql.ExecContext(t.Context(),
		`INSERT INTO planning_frontier_revision_origins (
			graph_id, revision, mutation_kind, actor_identifier, actor_authority,
			source_evidence_redacted, recorded_at_unix_micros
		) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		provisioned.graphID, provisioned.seedRevision, "invented-kind", "someone", "coordinator", "evidence", 1)
	if err == nil {
		t.Fatal("the schema accepted an undeclared mutation kind")
	}
}

func TestPIPE139dq_OriginRowsAreImmutable(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 900_401)
	provisioned := provisionPlanningOriginRevisions(t, fixture, "planning-origin-immutable", 900_401)
	if err := fixture.repositories.RecordPlanningFrontierRevisionOrigin(t.Context(), RecordPlanningFrontierRevisionOrigin{
		GraphID: provisioned.graphID, Revision: provisioned.seedRevision,
		MutationKind: PlanningFrontierMutationSeed, ActorIdentifier: "codeflux-coordinator",
		ActorAuthority: PlanningOriginAuthorityCoordinator, SourceEvidenceRedacted: "requirement identity",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.database.sql.ExecContext(t.Context(),
		`UPDATE planning_frontier_revision_origins SET actor_identifier = 'someone-else'
		 WHERE graph_id = ? AND revision = ?`, provisioned.graphID, provisioned.seedRevision); err == nil {
		t.Fatal("an origin row accepted an update")
	}
	if _, err := fixture.repositories.database.sql.ExecContext(t.Context(),
		`DELETE FROM planning_frontier_revision_origins WHERE graph_id = ? AND revision = ?`,
		provisioned.graphID, provisioned.seedRevision); err == nil {
		t.Fatal("an origin row accepted a delete")
	}
}

func TestPIPE139dq_MissingOriginRendersUnrecordedNeverInferred(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 900_501)
	provisioned := provisionPlanningOriginRevisions(t, fixture, "planning-origin-legacy", 900_501)
	// The accepted revision is real and its graph JSON differs meaningfully
	// from its predecessor -- if this function inferred an origin by diffing
	// graph content, it would have plenty of signal to guess "phase
	// acceptance" from. It must not: no origin row was ever recorded for
	// this revision, so the lookup must say so plainly.
	_, found, err := fixture.repositories.PlanningFrontierRevisionOrigin(t.Context(), provisioned.graphID, provisioned.acceptedRevision)
	if err != nil {
		t.Fatal(err)
	}
	if found {
		t.Fatal("a revision with no recorded origin was reported as found")
	}
}

func TestPIPE139dq_DuplicateOriginForTheSameRevisionIsRefused(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 900_601)
	provisioned := provisionPlanningOriginRevisions(t, fixture, "planning-origin-duplicate", 900_601)
	first := RecordPlanningFrontierRevisionOrigin{
		GraphID: provisioned.graphID, Revision: provisioned.seedRevision,
		MutationKind: PlanningFrontierMutationSeed, ActorIdentifier: "codeflux-coordinator",
		ActorAuthority: PlanningOriginAuthorityCoordinator, SourceEvidenceRedacted: "requirement identity",
	}
	if err := fixture.repositories.RecordPlanningFrontierRevisionOrigin(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	// A CAS-retry-shaped second attempt at the same (graph, revision), even
	// with different content, must not create a duplicate or silently
	// replace the first record.
	second := first
	second.ActorIdentifier = "a-different-actor"
	err := fixture.repositories.RecordPlanningFrontierRevisionOrigin(t.Context(), second)
	if err == nil {
		t.Fatal("a duplicate origin for an already-recorded revision was accepted")
	}
	if !errors.Is(err, ErrConflict) && !errors.Is(err, ErrConstraint) {
		t.Fatalf("duplicate origin error = %v, want ErrConflict or ErrConstraint", err)
	}
	loaded, found, loadErr := fixture.repositories.PlanningFrontierRevisionOrigin(t.Context(), provisioned.graphID, provisioned.seedRevision)
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	if !found || loaded.ActorIdentifier != "codeflux-coordinator" {
		t.Fatalf("duplicate attempt corrupted the original row: %#v", loaded)
	}
	var count int
	if scanErr := fixture.repositories.database.sql.QueryRowContext(t.Context(),
		`SELECT count(*) FROM planning_frontier_revision_origins WHERE graph_id = ? AND revision = ?`,
		provisioned.graphID, provisioned.seedRevision).Scan(&count); scanErr != nil {
		t.Fatal(scanErr)
	}
	if count != 1 {
		t.Fatalf("duplicate attempt left %d rows, want 1", count)
	}
}
