package executor

import (
	"runtime"
	"strings"
	"testing"
)

// PIPE-148s and PIPE-148t, both at the worker environment boundary. One is a
// credential that could reach a worker; the other is a variable that silently
// arrived under a different name. They share a file because they share the
// function, and because the second must not be allowed to weaken the first.

// TestPIPE148s_EveryTokenSpellingIsSensitive is the gap.
//
// The denylist matched three exact names and three long suffixes, so
// GITHUB_TOKEN was refused and NPM_TOKEN passed. An enumerated denylist meets
// the "workers must not receive raw credentials" boundary only for the names
// somebody happened to enumerate.
func TestPIPE148s_EveryTokenSpellingIsSensitive(t *testing.T) {
	for _, name := range []string{
		"NPM_TOKEN", "HF_TOKEN", "SLACK_TOKEN", "DIGITALOCEAN_TOKEN",
		"VERCEL_TOKEN", "CLOUDFLARE_TOKEN", "PYPI_TOKEN", "CRATES_TOKEN",
		// The previously covered spellings must stay covered.
		"GITHUB_TOKEN", "GITLAB_TOKEN", "BITBUCKET_TOKEN",
		"SOMETHING_ACCESS_TOKEN", "SOMETHING_AUTH_TOKEN", "SOMETHING_BEARER_TOKEN",
		"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "X_SECRET", "X_PASSWORD",
		"CODEFLUX_CREDENTIAL_ANYTHING",
	} {
		if !sensitiveEnvironmentName(name) {
			t.Fatalf("%s is not treated as sensitive; it can reach a worker's environment", name)
		}
	}
}

// TestPIPE148s_OrdinaryNamesAreStillAdmissible. A denylist that refuses
// everything is a denylist people route around.
func TestPIPE148s_OrdinaryNamesAreStillAdmissible(t *testing.T) {
	for _, name := range []string{
		"PATH", "HOME", "TMPDIR", "GOCACHE", "GOFLAGS", "LANG",
		"CI", "TOKENIZER", "TOKEN_BUCKET_SIZE", "http_proxy",
	} {
		if sensitiveEnvironmentName(strings.ToUpper(name)) {
			t.Fatalf("%s was refused as sensitive; it carries no credential", name)
		}
	}
}

// TestPIPE148s_ATokenCannotBeAllowlistedIntoAWorker drives the real boundary:
// the allowlist constructor and the requested-value path both refuse.
func TestPIPE148s_ATokenCannotBeAllowlistedIntoAWorker(t *testing.T) {
	for _, name := range []string{"NPM_TOKEN", "HF_TOKEN", "SLACK_TOKEN"} {
		if _, err := minimalEnvironment(nil, nil, []string{name}); err == nil {
			t.Fatalf("%s was accepted into the allowlist", name)
		}
		// And it cannot arrive as a requested value either, even if something
		// had managed to allowlist it.
		if _, err := minimalEnvironment(
			nil, map[string]string{name: "secret-value"}, []string{"PATH"},
		); err == nil {
			t.Fatalf("%s was accepted as a requested value", name)
		}
	}
	// A parent that already holds one never passes it through.
	result, err := minimalEnvironment(
		[]string{"NPM_TOKEN=secret-value", "PATH=/usr/bin"}, nil, []string{"NPM_TOKEN"},
	)
	if err == nil {
		t.Fatal("allowlisting a token from the parent was accepted")
	}
	if result != nil {
		t.Fatalf("a refused environment returned %v", result)
	}
}

// TestPIPE148t_ThePlatformKeyMatchesEachPlatformsSemantics is the whole of the
// case decision, exercised for both platforms from either host.
func TestPIPE148t_ThePlatformKeyMatchesEachPlatformsSemantics(t *testing.T) {
	// Windows resolves names case-insensitively, so these are one variable.
	if environmentNameKey("Path", true) != environmentNameKey("PATH", true) {
		t.Fatal("Windows treats Path and PATH as different variables")
	}
	// POSIX resolves them case-sensitively, so these are two.
	if environmentNameKey("http_proxy", false) == environmentNameKey("HTTP_PROXY", false) {
		t.Fatal("POSIX folds http_proxy and HTTP_PROXY together, which loses one of them")
	}
	// And the POSIX key is the name itself, so nothing is renamed on the way
	// through.
	if got := environmentNameKey("http_proxy", false); got != "http_proxy" {
		t.Fatalf("the POSIX key rewrote the name to %q", got)
	}
}

// TestPIPE148t_ALowercaseVariableReachesTheChildUnchanged is the ticket's
// Linux-targeted assertion. On Windows the same lookup is case-insensitive, so
// the assertion is made where it means something.
func TestPIPE148t_ALowercaseVariableReachesTheChildUnchanged(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows resolves environment names case-insensitively, so there is " +
			"no rename to observe; the platform key is covered directly above")
	}
	environment, err := minimalEnvironment(
		[]string{"http_proxy=http://127.0.0.1:8080"},
		nil,
		[]string{"http_proxy"},
	)
	if err != nil {
		t.Fatalf("allowlisting a lowercase name failed: %v", err)
	}
	found := false
	for _, entry := range environment {
		if entry == "http_proxy=http://127.0.0.1:8080" {
			found = true
		}
		if strings.HasPrefix(entry, "HTTP_PROXY=") {
			t.Fatalf("the variable was renamed to its uppercase twin: %q", entry)
		}
	}
	if !found {
		t.Fatalf("the lowercase variable did not reach the child: %v", environment)
	}
}

// TestPIPE148t_TheHostPlatformStillPassesTheOrdinaryCase. Whatever the host,
// an uppercase allowlisted variable still arrives, which is the behaviour every
// existing caller depends on.
func TestPIPE148t_TheHostPlatformStillPassesTheOrdinaryCase(t *testing.T) {
	environment, err := minimalEnvironment(
		[]string{"PATH=/usr/bin", "GOFLAGS=-mod=readonly"},
		map[string]string{"GOFLAGS": "-count=1"},
		[]string{"GOFLAGS"},
	)
	if err != nil {
		t.Fatalf("ordinary environment failed: %v", err)
	}
	joined := strings.Join(environment, " ")
	if !strings.Contains(joined, "PATH=/usr/bin") {
		t.Fatalf("the default allowlist lost PATH: %v", environment)
	}
	if !strings.Contains(joined, "GOFLAGS=-count=1") {
		t.Fatalf("the requested value did not override the parent's: %v", environment)
	}
	// One variable, once: a requested value must not arrive alongside the
	// parent's under a second spelling.
	if strings.Count(joined, "GOFLAGS=") != 1 {
		t.Fatalf("GOFLAGS arrived more than once: %v", environment)
	}
}

// TestPIPE148t_SensitivityRemainsCaseInsensitiveEverywhere is the guard on the
// guard. Making the allowlist case-sensitive on POSIX must not make the
// DENYLIST case-sensitive too, or a lowercase credential name would sail
// through on exactly the platforms the matrix runs.
func TestPIPE148t_SensitivityRemainsCaseInsensitiveEverywhere(t *testing.T) {
	for _, name := range []string{"npm_token", "Npm_Token", "openai_api_key", "x_secret"} {
		if _, err := minimalEnvironment(nil, nil, []string{name}); err == nil {
			t.Fatalf("%s was allowlisted; the sensitivity check became case-sensitive", name)
		}
		if _, err := minimalEnvironment(
			nil, map[string]string{name: "value"}, []string{"PATH"},
		); err == nil {
			t.Fatalf("%s was accepted as a requested value", name)
		}
	}
	// And a lowercase credential in the parent is never passed through.
	environment, err := minimalEnvironment(
		[]string{"npm_token=secret", "PATH=/usr/bin"}, nil, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range environment {
		if strings.HasPrefix(strings.ToLower(entry), "npm_token=") {
			t.Fatalf("a lowercase credential reached the child: %q", entry)
		}
	}
}
