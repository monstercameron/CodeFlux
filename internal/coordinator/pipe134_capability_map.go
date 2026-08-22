// Package coordinator: PIPE-134 completes the capability map
// checkGlobalInvariants (agent_stage_checks.go) uses to report what a
// produced program can reach.
//
// Five standard-library packages that plainly reach outside the process were
// simply absent from capabilityOfImport: io/fs, net/rpc, database/sql,
// os/user, and runtime/debug. checkGlobalInvariants's per-import loop only
// records a capability for a path present in that map, so a program built
// entirely around, say, net/rpc reported the same "reaches for nothing"
// verdict as one that only prints -- under-reporting, which hides the
// defect a review is supposed to see, rather than over-reporting, which is
// merely a nuisance. That is the wrong direction for a report whose whole
// job is to tell a reviewer what a program can reach.
//
// The additions are made here, in a new file, rather than by editing
// capabilityOfImport's and capabilityMeaning's literals in
// agent_stage_checks.go directly: that file is also PIPE-093/PIPE-093a/
// PIPE-094/PIPE-095's home and is worked concurrently, and a shared map
// literal is exactly the kind of region a second writer collides with. Go
// does not allow a package-level var to be split across files, so the merge
// happens in init() below, which is safe: package-level variable
// initializers run before any init function in the package, in every file,
// so capabilityOfImport and capabilityMeaning are always fully built by the
// time this runs, regardless of file compile order.
package coordinator

import (
	"go/ast"

	"codeflux.dev/codeflux/internal/pipeline"
)

func init() {
	for path, capability := range extendedCapabilityOfImport {
		capabilityOfImport[path] = capability
	}
	for capability, meaning := range extendedCapabilityMeaning {
		capabilityMeaning[capability] = meaning
	}
}

// extendedCapabilityOfImport is PIPE-134's completion of capabilityOfImport.
// Each entry states why that capability and not another, the same
// discipline capabilityOfImport already uses to explain net/url and
// path/filepath's deliberate absence.
var extendedCapabilityOfImport = map[string]string{
	// io/fs is the standard filesystem-tree abstraction (fs.FS, fs.WalkDir,
	// fs.ReadFile). It can be satisfied by an in-memory embed.FS, so
	// importing it alone does not guarantee a real file is ever touched --
	// but the package exists specifically to be handed a real directory
	// (os.DirFS) as often as an in-memory one, and this report's stated bias
	// is to over-report a reachable capability rather than miss one.
	"io/fs": pipeline.CapabilityFilesystem,
	// net/rpc dispatches procedure calls over a net.Conn (or an
	// io.ReadWriteCloser that is one in every real use in the standard
	// library's own client/server helpers); it is network reach with extra
	// ceremony, not a new kind of capability.
	"net/rpc": pipeline.CapabilityNetwork,
	// database/sql is a driver-agnostic API: the import alone says nothing
	// about which driver is registered via sql.Register, and a driver
	// reaches either the filesystem (an embedded engine such as this
	// project's own modernc.org/sqlite) or the network (almost everything
	// else). This import-based check cannot see the driver import, so it
	// cannot know which; filesystem is recorded as the representative
	// capability, and that is a named limit, not a silent guess -- a program
	// using a network-only driver is under-reported here.
	"database/sql": pipeline.CapabilityFilesystem,
	// os/user reads the operating system's user and group database --
	// /etc/passwd, an LSA call, a directory service. capabilityMeaning
	// already defines filesystem as "reads its environment and the
	// filesystem" for exactly this reason: os/user is an environment read,
	// the same bucket os.Getenv and os.Environ already occupy below.
	"os/user": pipeline.CapabilityFilesystem,
	// runtime/debug controls the running process itself -- GC percent,
	// memory limit, max OS threads, stack traces, a heap dump -- rather than
	// a file, a socket, or another process. Syscalls ("calls the operating
	// system directly") is the closest existing bucket for operating-
	// system-level control of the process's own runtime; this vocabulary has
	// no dedicated "process introspection" bucket to add one for.
	"runtime/debug": pipeline.CapabilitySyscalls,
}

// extendedCapabilityMeaning supplies capabilityMeaning's entry for the one
// capability PIPE-134 adds outright rather than reuses: CapabilityArguments,
// for the os.Args split below.
var extendedCapabilityMeaning = map[string]string{
	pipeline.CapabilityArguments: "reads its own command-line arguments",
}

// fileUsesOSArguments reports whether the file reads os.Args, kept as its
// own scan rather than folded into fileUsesOSFilesystem's selector list
// (PIPE-134).
//
// Before this, os.Args was invisible to both: not in fileUsesOSFilesystem's
// filesystem-function list, so never reported as filesystem access, but also
// never reported as anything else, so a program built entirely around
// reading its own arguments produced the same "reaches for nothing" verdict
// as one that only prints. The fix is not to add "Args" to
// fileUsesOSFilesystem's map -- that would conflate an argument read with
// touching the filesystem, exactly the mistake PIPE-134 was filed to name --
// but to give it a capability of its own (CapabilityArguments) so a program
// that only reads os.Args is reported honestly as reading its arguments, and
// a program that only touches the filesystem is never reported as though it
// merely read its arguments.
func fileUsesOSArguments(file *ast.File) bool {
	used := false
	ast.Inspect(file, func(node ast.Node) bool {
		selector, ok := node.(*ast.SelectorExpr)
		if !ok {
			return !used
		}
		identifier, ok := selector.X.(*ast.Ident)
		if ok && identifier.Name == "os" && selector.Sel.Name == "Args" {
			used = true
			return false
		}
		return true
	})
	return used
}

// mostCapableCapability is what capabilityForStdlibImportOrMostCapable
// reports for an import capabilityOfImport has no opinion about: the
// broadest-reaching capability in this vocabulary ("calls the operating
// system directly"), so an unrecognised import is never silently treated as
// though it were known to be harmless.
const mostCapableCapability = pipeline.CapabilitySyscalls

// capabilityForStdlibImport looks up capabilityOfImport (as completed by
// this file) and says, honestly, whether it has an opinion at all --
// distinct from checkGlobalInvariants's own per-import loop, which treats
// "not present" as "harmless" for the large, deliberate set of stdlib
// packages that touch nothing (net/url, path/filepath, strings, and the rest
// of the language's utility surface, documented at capabilityOfImport
// itself). That silent-harmless default is correct for THAT loop, which is
// scoped to a curated, known-safe majority of the standard library by
// design; it would be the wrong default for a caller that instead needs the
// conservative answer to "I don't recognise this import; what do I do."
// capabilityForStdlibImportOrMostCapable below is that caller's function.
func capabilityForStdlibImport(path string) (capability string, ok bool) {
	capability, ok = capabilityOfImport[path]
	return capability, ok
}

// capabilityForStdlibImportOrMostCapable is PIPE-134's fail-closed lookup:
// an import this table does not recognise is reported as the most capable
// thing in this vocabulary rather than as nothing. It is deliberately not
// wired into checkGlobalInvariants's own per-import sweep -- doing so would
// flag the entire unmapped remainder of the standard library (fmt, strings,
// context, sort, testing, and everything else deliberately left off
// capabilityOfImport) as maximally capable on every single produced
// program, which is exactly the "report a capability on almost every
// program" outcome capabilityOfImport's own doc comment says would make the
// report worthless. This exists as the tested, documented primitive a
// future caller that genuinely needs the conservative reading -- for
// example, classifying a third-party or unrecognised import rather than a
// vetted stdlib one -- can build on without inheriting that regression.
func capabilityForStdlibImportOrMostCapable(path string) string {
	if capability, ok := capabilityForStdlibImport(path); ok {
		return capability
	}
	return mostCapableCapability
}
