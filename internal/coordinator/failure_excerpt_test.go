package coordinator

import (
	"strings"
	"testing"
)

func TestFailureExcerptKeepsActionableLinesAfterGoHeaders(t *testing.T) {
	compiler := "? codeflux.test/empty [no test files]\n" +
		"# codeflux.test/workspace [codeflux.test/workspace.test]\n" +
		"cmd/lru/main_test.go:42:13: undefined: failingWriter\nFAIL\n"
	got := meaningfulFailureExcerpt(compiler)
	for _, wanted := range []string{"# codeflux.test/workspace", "main_test.go:42", "undefined: failingWriter"} {
		if !strings.Contains(got, wanted) {
			t.Fatalf("failure excerpt omitted %q: %q", wanted, got)
		}
	}

	testFailure := "--- FAIL: TestWrite (0.00s)\n" +
		"    main_test.go:88: process returned nil\nFAIL\n"
	got = meaningfulFailureExcerpt(testFailure)
	if !strings.Contains(got, "TestWrite") || !strings.Contains(got, "process returned nil") {
		t.Fatalf("test assertion was not retained: %q", got)
	}
}
