package coordinator

import (
	"testing"

	"codeflux.dev/codeflux/internal/storage"
)

// The 2026-08-23 pack additions exist to be RECALLED, not merely stored:
// planning presents the top-4 lessons by word overlap with the requirement
// (rankLessonsForRequirement, maximumLessonsInContext). These tests pin
// that the security/flow lessons actually reach the planning window for
// the requirement classes they were written from — rung 157's artifact
// carried a lookup-before-compare credential check and an unbounded
// ReadAll while the pack said nothing about either.

func packAsProjectLessons() []storage.ProjectLesson {
	lessons := make([]storage.ProjectLesson, 0, len(preseededPreventiveLessons))
	for _, lesson := range preseededPreventiveLessons {
		lessons = append(lessons, storage.ProjectLesson{Statement: lesson.statement})
	}
	return lessons
}

func TestCredentialRequirementRecallsTheTimingLesson(t *testing.T) {
	requirement := "Package apikey mints a key and stores only the hash of " +
		"its secret; authenticate compares the presented secret against the " +
		"stored hash and records last use; rotate keeps the old secret " +
		"valid for a grace period; revoke ends it immediately."
	ranked := rankLessonsForRequirement(packAsProjectLessons(), requirement)
	for index, lesson := range ranked[:maximumLessonsInContext] {
		if lesson.Statement == "" {
			t.Fatalf("empty statement at rank %d", index)
		}
		for _, candidate := range preseededPreventiveLessons {
			if candidate.key == "credential-comparison-timing" &&
				candidate.statement == lesson.Statement {
				return
			}
		}
	}
	t.Fatalf("a secret/hash/authenticate requirement did not recall the "+
		"credential-comparison-timing lesson into the top %d; the lesson is "+
		"stored but unreachable exactly where it matters", maximumLessonsInContext)
}

func TestHTTPDemonstrationRequirementRecallsTheFlowAbortLesson(t *testing.T) {
	requirement := "The program starts the server, performs each request in " +
		"order printing one line per response, reads each response body, " +
		"and exits nonzero writing the failure to stderr when any step fails."
	ranked := rankLessonsForRequirement(packAsProjectLessons(), requirement)
	for _, lesson := range ranked[:maximumLessonsInContext] {
		for _, candidate := range preseededPreventiveLessons {
			if candidate.key == "bounded-external-reads-and-flow-abort" &&
				candidate.statement == lesson.Statement {
				return
			}
		}
	}
	t.Fatalf("an HTTP-demonstration requirement did not recall the "+
		"bounded-external-reads-and-flow-abort lesson into the top %d",
		maximumLessonsInContext)
}
