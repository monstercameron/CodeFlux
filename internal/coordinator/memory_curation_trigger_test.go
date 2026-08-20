package coordinator

import (
	"context"
	"errors"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
)

// MEM-062. A curation surface nobody opens is a component with no caller one
// level up, and a line that is usually empty is a line nobody reads.

// TestMemoryCurationBacklog_ZeroRendersNoLineAtAll is the ticket's own Verify.
//
// The whole value of this line is that its presence means something. A line
// that appears every run stops carrying information after the second one, and
// the moment it matters it gets skipped along with all the empty ones.
func TestMemoryCurationBacklog_ZeroRendersNoLineAtAll(t *testing.T) {
	empty := MemoryCurationBacklog{}
	if !empty.Empty() {
		t.Fatal("a backlog with nothing in it does not report itself empty")
	}
	if line := empty.Line(); line != "" {
		t.Fatalf("line = %q, want nothing at all", line)
	}
}

// TestMemoryCurationBacklog_SaysWhatNeedsAPerson.
func TestMemoryCurationBacklog_SaysWhatNeedsAPerson(t *testing.T) {
	for name, testCase := range map[string]struct {
		backlog MemoryCurationBacklog
		want    []string
	}{
		"one contradiction": {
			MemoryCurationBacklog{OpenContradictions: 1},
			[]string{"1 contradiction", "open"},
		},
		"several contradictions": {
			MemoryCurationBacklog{OpenContradictions: 3},
			[]string{"3 contradictions"},
		},
		"a suspended prohibition alone": {
			MemoryCurationBacklog{SuspendedNegatives: 1},
			[]string{"1 prohibition", "suspended"},
		},
		"both": {
			MemoryCurationBacklog{OpenContradictions: 2, SuspendedNegatives: 1},
			[]string{"2 contradictions", "1 prohibition"},
		},
	} {
		line := testCase.backlog.Line()
		for _, want := range testCase.want {
			if !strings.Contains(line, want) {
				t.Errorf("%s: line = %q, want it to contain %q", name, line, want)
			}
		}
	}
}

var errStubRead = errors.New("the store could not be read")

type curationBacklogStub struct {
	open      int
	openErr   error
	suspended []storage.MemoryNegativeSuspension
}

func (stub curationBacklogStub) CountOpenContradictions(_ context.Context, _ domain.ProjectID) (int, error) {
	return stub.open, stub.openErr
}

func (stub curationBacklogStub) ListSuspendedNegativesForEpisode(
	_ context.Context, _ domain.EpisodeID,
) ([]storage.MemoryNegativeSuspension, error) {
	return stub.suspended, nil
}

// TestReadMemoryCurationBacklog_AFailedReadCostsALineAndNotTheRun.
//
// This decorates a summary the run already produces, so a memory read must
// never be the reason a run cannot report its own result -- and the cost of the
// failure mode is one missing line, which is what the common case looks like
// anyway.
func TestReadMemoryCurationBacklog_AFailedReadCostsALineAndNotTheRun(t *testing.T) {
	projectID, err := domain.NewProjectID()
	if err != nil {
		t.Fatal(err)
	}
	episodeID, err := domain.NewEpisodeID()
	if err != nil {
		t.Fatal(err)
	}
	backlog := ReadMemoryCurationBacklog(t.Context(),
		curationBacklogStub{openErr: errStubRead}, projectID, episodeID)
	if !backlog.Empty() {
		t.Fatalf("backlog = %#v, want empty after a failed read", backlog)
	}

	// A nil reader is the same: the line is decoration, not a dependency.
	if !ReadMemoryCurationBacklog(t.Context(), nil, projectID, episodeID).Empty() {
		t.Fatal("a nil reader produced a backlog")
	}
}

// TestReadMemoryCurationBacklog_CountsBothKindsOfQuestion.
func TestReadMemoryCurationBacklog_CountsBothKindsOfQuestion(t *testing.T) {
	projectID, err := domain.NewProjectID()
	if err != nil {
		t.Fatal(err)
	}
	episodeID, err := domain.NewEpisodeID()
	if err != nil {
		t.Fatal(err)
	}
	backlog := ReadMemoryCurationBacklog(t.Context(), curationBacklogStub{
		open: 2,
		suspended: []storage.MemoryNegativeSuspension{
			{CollisionKey: "build"}, {CollisionKey: "test"},
		},
	}, projectID, episodeID)
	if backlog.OpenContradictions != 2 || backlog.SuspendedNegatives != 2 {
		t.Fatalf("backlog = %#v, want both counted", backlog)
	}
	if backlog.Line() == "" {
		t.Fatal("a non-empty backlog rendered no line")
	}
}
