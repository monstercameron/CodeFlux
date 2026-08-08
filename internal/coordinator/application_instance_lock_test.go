package coordinator

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestREPO049_StartupCreatesItsDataDirectoryBeforeTakingTheInstanceLock proves
// the reported defect is gone: a first run into a root that does not exist yet
// starts, rather than reporting a rival coordinator that was never there.
//
// The lock lives beside the database, so before this fix it was taken before
// anything created the directory holding it. flock reported the missing parent
// as an error, StartApplication collapsed that error into the contention case,
// and the operator was told to find a process that did not exist.
func TestREPO049_StartupCreatesItsDataDirectoryBeforeTakingTheInstanceLock(t *testing.T) {
	root := filepath.Join(t.TempDir(), "never-created", "codeflux")
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("fixture root already exists: %v", err)
	}

	application, err := StartApplication(t.Context(), repo049ApplicationOptions(root))
	if err != nil {
		t.Fatalf("start into a fresh root: %v", err)
	}
	if err := application.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// TestREPO049_ContentionAndFailureToLockAreDifferentOutcomes is the
// discrimination the fix above needs. Creating the directory would also make a
// coordinator that had simply stopped locking pass the first test; this one
// fails unless the lock is still taken and still refuses a second holder, and
// it names the two outcomes separately so a future collapse is caught here.
func TestREPO049_ContentionAndFailureToLockAreDifferentOutcomes(t *testing.T) {
	root := t.TempDir()
	first, err := StartApplication(t.Context(), repo049ApplicationOptions(root))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := first.Shutdown(context.Background()); err != nil {
			t.Errorf("shutdown first coordinator: %v", err)
		}
	}()

	second, err := StartApplication(t.Context(), repo049ApplicationOptions(root))
	if err == nil {
		_ = second.Shutdown(context.Background())
		t.Fatal("second coordinator acquired the same database instance lock")
	}
	if !strings.Contains(err.Error(), "another Codeflux coordinator owns this database") {
		t.Fatalf("contention error = %v, want the rival-coordinator refusal", err)
	}

	// A path that cannot carry a lock file at all must not borrow the rival's
	// wording. The database path is placed beneath a regular file, so creating
	// the directory fails and no lock is ever attempted.
	blocker := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(blocker, []byte("occupied"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = StartApplication(t.Context(), repo049ApplicationOptions(filepath.Join(blocker, "root")))
	if err == nil {
		t.Fatal("startup beneath a regular file reported success")
	}
	if strings.Contains(err.Error(), "another Codeflux coordinator") {
		t.Fatalf("unlockable path reported as contention: %v", err)
	}
}

func repo049ApplicationOptions(root string) ApplicationOptions {
	return ApplicationOptions{
		DatabasePath:      filepath.Join(root, "codeflux.db"),
		BackupDirectory:   filepath.Join(root, "backups"),
		ListenAddress:     "127.0.0.1:0",
		TaskListenAddress: "127.0.0.1:0",
		Random: func(destination []byte) (int, error) {
			for index := range destination {
				destination[index] = byte(index + 1)
			}
			return len(destination), nil
		},
	}
}
