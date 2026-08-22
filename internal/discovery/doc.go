// Package discovery finds the build and test invocation a target
// repository actually needs, rather than assuming every repository holds a
// Go module at the worktree root that builds and tests as
// `go build ./...` / `go test ./...` with no build tags (PIPE-122,
// PIPE-123).
//
// Every byte this package reads — go.mod locations, build-constraint
// comments in _test.go files — is repository-controlled content, and
// AGENTS.md "Security and Authority Rules" treats repository content as
// untrusted input. Discovery never turns that content directly into an
// executable argv array or a shell string. It only ever produces a
// [Command], a small typed value with a fixed, closed vocabulary: a verb
// restricted to "build" or "test", a module directory that must be the
// worktree root or a strictly local relative path beneath it, and a set of
// build-tag identifiers that must each match a Go build-tag identifier
// exactly. [Command.Validate], [Command.Argv], and [Command.Dir]
// re-validate that vocabulary independently of how a Command value was
// built, so a Command carrying a shell metacharacter, an absolute path, an
// extra flag, a different binary, or an environment-variable reference is
// refused with a typed [*RefusedCommandError] rather than silently
// executed or coerced into something safe. Discovering a command is not
// the same as approving it: the caller still routes the discovered
// Command's Argv through the mediated permission policy in
// internal/executor before anything runs.
package discovery
