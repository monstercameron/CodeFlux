package storage

import (
	"errors"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

func TestAUDIT005b_ProjectDeletionTombstonesThenPurgesTheOwnedLineage(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 8800)
	repositoryID := testRepositoryID(t, 8801)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)

	threadID := testThreadID(t, 8802)
	if _, err := repositories.CreateThread(ctx, CreateThread{
		ID: threadID, ProjectID: projectID, RepositoryID: repositoryID, Title: "Erase me",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.database.sql.ExecContext(ctx,
		`INSERT INTO messages
		 (id, thread_id, sequence, role, body_redacted, idempotency_key, created_at_unix_micros)
		 VALUES (?, ?, 1, 'user', 'redacted', 'audit-005b-message', 1)`,
		testMessageID(t, 8803), threadID); err != nil {
		t.Fatal(err)
	}
	const graphID = "audit005b-graph-000000000000000000000000000"
	if _, err := repositories.database.sql.ExecContext(ctx,
		`INSERT INTO graphs (id, project_id, repository_id, created_at_unix_micros)
		 VALUES (?, ?, ?, 1)`, graphID, projectID, repositoryID); err != nil {
		t.Fatal(err)
	}
	const revisionID = "audit005b-revision-0000000000000000000000000"
	if _, err := repositories.database.sql.ExecContext(ctx,
		`INSERT INTO graph_revisions
		 (id, graph_id, revision, graph_schema_version, metadata_policy, created_at_unix_micros)
		 VALUES (?, ?, 1, 1, 'typed-fields-only', 1)`, revisionID, graphID); err != nil {
		t.Fatal(err)
	}
	atomID := testAtomID(t, 8804)
	documentation := mustAdmittedAtomDocumentationRevision(t, atomID, 1, testAtomContractHash(t, '8'))
	if _, err := repositories.CreateAtomDocumentationRevision(ctx, CreateAtomDocumentationRevision{
		ProjectID: projectID, Revision: documentation,
	}); err != nil {
		t.Fatal(err)
	}

	authority := deletionAuthority("audit-005b-project", domain.UserDataDeletionProject, projectID.String())
	if _, err := repositories.TombstoneUserData(ctx, RequestUserDataDeletion{
		Authority: authority, ReasonRedacted: "user requested complete project erasure",
	}); err != nil {
		t.Fatalf("tombstone project: %v", err)
	}
	if _, err := repositories.GetProject(ctx, projectID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("tombstoned project remained visible: %v", err)
	}
	if _, err := repositories.GetThread(ctx, threadID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("thread below a tombstoned project remained visible: %v", err)
	}

	deletion, err := repositories.PurgeUserData(ctx, authority)
	if err != nil {
		t.Fatalf("purge project: %v", err)
	}
	if deletion.PurgedAt == nil {
		t.Fatal("purge did not retain its completion evidence")
	}
	assertNoOrphans(t, repositories, "after project lineage purge")
	for _, check := range []struct {
		table     string
		predicate string
		argument  any
	}{
		{"projects", "id = ?", projectID},
		{"repositories", "project_id = ?", projectID},
		{"threads", "project_id = ?", projectID},
		{"graphs", "project_id = ?", projectID},
		{"atom_documentation_revisions", "project_id = ?", projectID},
	} {
		var count int
		if err := repositories.database.sql.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM `+check.table+` WHERE `+check.predicate, check.argument).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Errorf("%s retains %d project-owned row(s)", check.table, count)
		}
	}
	var evidence int
	if err := repositories.database.sql.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM user_data_deletions WHERE id = ? AND purged_at_unix_micros IS NOT NULL`,
		authority.ID).Scan(&evidence); err != nil {
		t.Fatal(err)
	}
	if evidence != 1 {
		t.Fatalf("durable deletion evidence rows = %d, want 1", evidence)
	}
}

func TestAUDIT005b_ThreadAuthorityCannotEraseAnotherThread(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 8810)
	repositoryID := testRepositoryID(t, 8811)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	first := testThreadID(t, 8812)
	second := testThreadID(t, 8813)
	for _, thread := range []domain.ThreadID{first, second} {
		if _, err := repositories.CreateThread(ctx, CreateThread{
			ID: thread, ProjectID: projectID, RepositoryID: repositoryID, Title: thread.String(),
		}); err != nil {
			t.Fatal(err)
		}
	}
	authority := deletionAuthority("audit-005b-thread", domain.UserDataDeletionThread, first.String())
	if _, err := repositories.TombstoneUserData(ctx, RequestUserDataDeletion{
		Authority: authority, ReasonRedacted: "remove one conversation",
	}); err != nil {
		t.Fatal(err)
	}
	forged := authority
	forged.Target = domain.ThreadUserDataDeletionTarget(second)
	forged.Confirmation = forged.Target.ConfirmationText()
	if _, err := repositories.PurgeUserData(ctx, forged); err == nil {
		t.Fatal("authority for the first thread erased a different target")
	}
	if _, err := repositories.GetThread(ctx, second); err != nil {
		t.Fatalf("forged purge changed the other thread: %v", err)
	}
	if _, err := repositories.PurgeUserData(ctx, authority); err != nil {
		t.Fatalf("purge authorized thread: %v", err)
	}
	if _, err := repositories.GetThread(ctx, second); err != nil {
		t.Fatalf("authorized purge removed a sibling thread: %v", err)
	}
	assertNoOrphans(t, repositories, "after scoped thread purge")
}

func TestAUDIT005b_DeletionRefusesActiveWork(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 8820)
	repositoryID := testRepositoryID(t, 8821)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	threadID := testThreadID(t, 8822)
	if _, err := repositories.CreateThread(ctx, CreateThread{
		ID: threadID, ProjectID: projectID, RepositoryID: repositoryID, Title: "Active",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.database.sql.ExecContext(ctx,
		`INSERT INTO tasks (
		 id, thread_id, repository_id, state, policy_preset, reasoning_effort,
		 risk_level, required_assurance, idempotency_key,
		 created_at_unix_micros, updated_at_unix_micros, revision
		) VALUES (?, ?, ?, 'running', 'balanced', 'standard', 'routine',
		 'runtime-only', 'audit-005b-active', 1, 1, 0)`,
		testTaskID(t, 8823), threadID, repositoryID); err != nil {
		t.Fatal(err)
	}
	authority := deletionAuthority("audit-005b-active", domain.UserDataDeletionThread, threadID.String())
	if _, err := repositories.TombstoneUserData(ctx, RequestUserDataDeletion{
		Authority: authority, ReasonRedacted: "must wait for active work",
	}); err == nil {
		t.Fatal("active task did not block deletion")
	}
	if _, err := repositories.GetThread(ctx, threadID); err != nil {
		t.Fatalf("refused tombstone still hid the thread: %v", err)
	}
}

func deletionAuthority(id string, kind domain.UserDataDeletionTargetKind, targetID string) domain.UserDataDeletionAuthority {
	var target domain.UserDataDeletionTarget
	switch kind {
	case domain.UserDataDeletionProject:
		projectID, err := domain.ParseProjectID(targetID)
		if err != nil {
			panic(err)
		}
		target = domain.ProjectUserDataDeletionTarget(projectID)
	case domain.UserDataDeletionThread:
		threadID, err := domain.ParseThreadID(targetID)
		if err != nil {
			panic(err)
		}
		target = domain.ThreadUserDataDeletionTarget(threadID)
	default:
		panic("unsupported test deletion target")
	}
	return domain.UserDataDeletionAuthority{ID: id, Target: target, Confirmation: target.ConfirmationText()}
}
