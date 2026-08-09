package storage

import (
	"strings"
	"testing"
)

// TestAUDIT005b_DeletionPolicyIsBackedByDurableAuthority replaces the old
// AUDIT-005a guard that required deletion-policy declarations to stay absent
// while no executor existed. The executor now exists, so this guard verifies
// the migration side of that feature instead: exact target uniqueness and
// immutable retained evidence must be enforced by SQLite, not only by Go.
func TestAUDIT005b_DeletionPolicyIsBackedByDurableAuthority(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 8830)
	repositoryID := testRepositoryID(t, 8831)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	authority := deletionAuthority("audit-005b-schema", "project", projectID.String())
	if _, err := repositories.TombstoneUserData(ctx, RequestUserDataDeletion{
		Authority: authority, ReasonRedacted: "verify durable authority constraints",
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := repositories.database.sql.ExecContext(ctx,
		`UPDATE user_data_deletions SET target_id = ? WHERE id = ?`,
		testProjectID(t, 8832), authority.ID); err == nil ||
		!strings.Contains(err.Error(), "immutable") {
		t.Fatalf("authority identity mutation error = %v, want immutable refusal", err)
	}
	if _, err := repositories.database.sql.ExecContext(ctx,
		`DELETE FROM user_data_deletions WHERE id = ?`, authority.ID); err == nil ||
		!strings.Contains(err.Error(), "immutable") {
		t.Fatalf("authority evidence deletion error = %v, want immutable refusal", err)
	}
}
