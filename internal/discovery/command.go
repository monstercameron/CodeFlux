package discovery

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Verb is the one Go subcommand a discovered [Command] may name.
type Verb string

const (
	VerbBuild Verb = "build"
	VerbTest  Verb = "test"
)

// packagePattern is the sole package selector a discovered command may use.
// It is a Go constant, never a value read from repository content, so the
// package selector cannot be widened into an "extra flag" or repointed at a
// different binary by anything discovery reads.
const packagePattern = "./..."

// goExecutable is the sole executable a discovered command may name.
const goExecutable = "go"

// ErrRefusedCommand classifies every reason a candidate [Command] does not
// fit the declared allow-shape. Use errors.Is against this sentinel; use
// the concrete [*RefusedCommandError] for the specific reason and field.
var ErrRefusedCommand = errors.New("discovered command refused: does not fit the allowed shape")

// RefusalReason names one specific way a candidate command failed
// validation. Keeping this a closed enum, rather than a free-form string,
// is what lets a caller and a test assert exactly which adversarial vector
// was caught.
type RefusalReason string

const (
	ReasonDisallowedBinary     RefusalReason = "disallowed-binary"
	ReasonDisallowedVerb       RefusalReason = "disallowed-verb"
	ReasonAbsoluteModulePath   RefusalReason = "absolute-module-path"
	ReasonPathEscapesWorktree  RefusalReason = "path-escapes-worktree"
	ReasonShellMetacharacter   RefusalReason = "shell-metacharacter"
	ReasonEnvironmentExpansion RefusalReason = "environment-variable-expansion"
	ReasonDisallowedFlag       RefusalReason = "disallowed-flag"
	ReasonInvalidBuildTag      RefusalReason = "invalid-build-tag"
)

// RefusedCommandError is the typed refusal every rejected candidate
// produces. Field and Value name exactly what was rejected, so the refusal
// can be recorded rather than reported as an opaque failure.
type RefusedCommandError struct {
	Reason RefusalReason
	Field  string
	Value  string
}

func (err *RefusedCommandError) Error() string {
	return fmt.Sprintf("discovered command refused: %s: field %s has disallowed value %q",
		err.Reason, err.Field, err.Value)
}

func (err *RefusedCommandError) Is(target error) bool {
	return target == ErrRefusedCommand
}

func refuse(reason RefusalReason, field, value string) error {
	return &RefusedCommandError{Reason: reason, Field: field, Value: value}
}

// Command is the strict, typed shape a discovered Go build or test
// invocation is allowed to take.
//
// There is deliberately no field that can carry a shell string, an
// arbitrary flag list, or a free-form executable path: Tool must be "go",
// Verb must be "build" or "test", ModuleDir must resolve inside the
// worktree, and Tags must each be a bare Go build-tag identifier. Anything
// a hostile repository might try to smuggle in — a shell metacharacter, an
// absolute path, an extra flag, a different binary, an
// environment-variable reference — has no field to occupy, and
// [Command.Validate] rejects it explicitly wherever it could still appear
// inside a string field.
type Command struct {
	Tool      string
	Verb      Verb
	ModuleDir string
	Tags      []string
}

// buildTagPattern is the exact shape of a Go build-tag identifier: a
// letter or underscore, then letters, digits, underscores, or dots (Go
// permits dots in tags such as "go1.21", though discovery never emits
// those itself).
var buildTagPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]*$`)

// shellMetacharacters are bytes that mean something to a shell or to a
// path/argument parser and never belong in a validated module directory or
// build tag. Argv values are never handed to a shell in this codebase
// (exec.Command takes an argument array), but refusing these anyway is
// cheap defense in depth against any future caller that does shell out,
// and it is exactly the vector the adversarial tests exercise.
const shellMetacharacters = ";&|<>`\n\r\t\x00'\"(){}*?~#!"

// Validate confirms a Command fits the declared allow-shape. It is called
// by both Argv and Dir, so a Command built by any path — discovery,
// deserialization, or a test constructing one directly — is re-checked at
// the point it turns into something executable, not trusted because it
// arrived from a trusted-looking constructor.
func (command Command) Validate() error {
	if command.Tool != goExecutable {
		return refuse(ReasonDisallowedBinary, "Tool", command.Tool)
	}
	if command.Verb != VerbBuild && command.Verb != VerbTest {
		return refuse(ReasonDisallowedVerb, "Verb", string(command.Verb))
	}
	if err := validateModuleDir(command.ModuleDir); err != nil {
		return err
	}
	for _, tag := range command.Tags {
		if err := validateBuildTag(tag); err != nil {
			return err
		}
	}
	return nil
}

func validateModuleDir(moduleDir string) error {
	if moduleDir == "" {
		return refuse(ReasonPathEscapesWorktree, "ModuleDir", moduleDir)
	}
	if strings.ContainsAny(moduleDir, "$%") {
		return refuse(ReasonEnvironmentExpansion, "ModuleDir", moduleDir)
	}
	if strings.ContainsAny(moduleDir, shellMetacharacters) {
		return refuse(ReasonShellMetacharacter, "ModuleDir", moduleDir)
	}
	if moduleDir == "." {
		return nil
	}
	if filepath.IsAbs(moduleDir) || isDriveOrUNCPath(moduleDir) ||
		strings.HasPrefix(moduleDir, "/") {
		return refuse(ReasonAbsoluteModulePath, "ModuleDir", moduleDir)
	}
	if !filepath.IsLocal(moduleDir) {
		return refuse(ReasonPathEscapesWorktree, "ModuleDir", moduleDir)
	}
	return nil
}

// isDriveOrUNCPath catches Windows-style absolute forms ("C:\x",
// "C:/x", "\\server\share") that filepath.IsAbs on a non-Windows build
// host would not recognize, since discovery's validation must refuse them
// regardless of the platform running the check.
func isDriveOrUNCPath(path string) bool {
	if strings.HasPrefix(path, `\\`) || strings.HasPrefix(path, "//") {
		return true
	}
	if len(path) >= 2 && path[1] == ':' &&
		((path[0] >= 'a' && path[0] <= 'z') || (path[0] >= 'A' && path[0] <= 'Z')) {
		return true
	}
	return false
}

func validateBuildTag(tag string) error {
	if tag == "" {
		return refuse(ReasonInvalidBuildTag, "Tags", tag)
	}
	if strings.ContainsAny(tag, "$%") {
		return refuse(ReasonEnvironmentExpansion, "Tags", tag)
	}
	if strings.HasPrefix(tag, "-") {
		return refuse(ReasonDisallowedFlag, "Tags", tag)
	}
	if strings.ContainsAny(tag, shellMetacharacters) || strings.ContainsRune(tag, ',') ||
		strings.ContainsRune(tag, ' ') || strings.ContainsRune(tag, '=') {
		return refuse(ReasonShellMetacharacter, "Tags", tag)
	}
	if !buildTagPattern.MatchString(tag) {
		return refuse(ReasonInvalidBuildTag, "Tags", tag)
	}
	return nil
}

// Argv renders the exact, ordered argument array a validated Command
// produces. It never returns a value built from anything outside the
// closed vocabulary Validate checks: the executable and verb are literal
// constants once validated, the package selector is the package constant
// [packagePattern], and tags are the validated, sorted, deduplicated set.
func (command Command) Argv() ([]string, error) {
	if err := command.Validate(); err != nil {
		return nil, err
	}
	argv := []string{command.Tool, string(command.Verb)}
	if len(command.Tags) > 0 {
		argv = append(argv, "-tags", strings.Join(sortedUniqueTags(command.Tags), ","))
	}
	argv = append(argv, packagePattern)
	return argv, nil
}

// Dir resolves the validated, worktree-relative module directory this
// command must run in. It re-confirms the resolved path stays inside
// worktreeRoot even though ModuleDir was already validated local, because
// a caller passing a worktreeRoot that is itself unresolved (a symlink) is
// cheap to defend against here too.
func (command Command) Dir(worktreeRoot string) (string, error) {
	if err := command.Validate(); err != nil {
		return "", err
	}
	cleanRoot := filepath.Clean(worktreeRoot)
	if command.ModuleDir == "." {
		return cleanRoot, nil
	}
	joined := filepath.Join(cleanRoot, command.ModuleDir)
	relative, err := filepath.Rel(cleanRoot, joined)
	if err != nil || !filepath.IsLocal(relative) {
		return "", refuse(ReasonPathEscapesWorktree, "ModuleDir", command.ModuleDir)
	}
	return joined, nil
}

func sortedUniqueTags(tags []string) []string {
	seen := make(map[string]bool, len(tags))
	unique := make([]string, 0, len(tags))
	for _, tag := range tags {
		if seen[tag] {
			continue
		}
		seen[tag] = true
		unique = append(unique, tag)
	}
	sort.Strings(unique)
	return unique
}
