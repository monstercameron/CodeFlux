package coordinator

import (
	"context"
	"strings"

	"codeflux.dev/codeflux/internal/transport"
)

// maximumFileLines bounds one file read.
//
// A directory of code that cannot show a file is a directory nobody can act
// on, but a read with no ceiling is a way to hand a browser a generated file
// the size of a dictionary. The bound is reported rather than hidden, so a
// reader knows the file continues past what they were shown.
const maximumFileLines = 4000

// ListCodeFiles returns every file THIS PROJECT has produced.
//
// It reads the artifacts and not the checkout, and the change of subject is the
// point. The checkout at git HEAD is the seed a project started from: carryOut
// starts a task and returns a worktree without ever calling AcceptTaskChange,
// so no generated file is committed to any branch, every task branch sits on
// the seed revision, and the working tree that held the program is deleted when
// the run ends. Listing that told somebody their project contained two files
// while it had produced thousands -- not an imprecision but the wrong answer.
//
// The listing is scoped to the project that produced the files, so one
// project's page can never show another's work.
func (application *codeCollectionApplication) ListCodeFiles(
	ctx context.Context,
	query transport.CodeCollectionQuery,
) (transport.CodeFilePage, error) {
	produced, err := application.producedCode(ctx, query.RepositoryID)
	if err != nil {
		return transport.CodeFilePage{}, err
	}
	limit := boundedCodeFileLimit(query.Limit)
	search := strings.ToLower(strings.TrimSpace(query.Search))
	page := transport.CodeFilePage{
		// The revision is the produced set's own content digest, not a git
		// ref: these files were never committed at one, and reporting the
		// checkout's revision would attach a git identity to content git has
		// never seen. An empty revision described nothing in particular, so
		// the set names itself instead.
		Revision:   transport.CodeCollectionRevision{Revision: produced.revision},
		TotalFiles: uint32(len(produced.files)),
	}
	for _, file := range produced.files {
		if search != "" && !strings.Contains(strings.ToLower(file.Path), search) {
			continue
		}
		if len(page.Files) == limit {
			page.Truncated = true
			break
		}
		page.Files = append(page.Files, file)
	}
	return page, nil
}

// boundedCodeFileLimit bounds a file listing.
func boundedCodeFileLimit(limit int) int {
	if limit <= 0 || limit > transport.MaximumCodeFilePage {
		return transport.MaximumCodeFilePage
	}
	return limit
}

// ReadCodeFile returns one produced file's text and what it declares.
//
// The content comes from the artifact rather than from disk, because there is
// no disk to read: the worktree the file was written in is removed when its run
// ends, and nothing was ever committed. The artifact is the file.
func (application *codeCollectionApplication) ReadCodeFile(
	ctx context.Context,
	read transport.CodeFileRead,
) (transport.CodeFileContent, error) {
	produced, err := application.producedCode(ctx, read.RepositoryID)
	if err != nil {
		return transport.CodeFileContent{}, err
	}
	relative := strings.TrimSpace(read.Path)
	file, present := produced.fileByPath[relative]
	if !present {
		// Only a path the project actually produced can be read. Resolving an
		// arbitrary path would turn a listing into a way to read anything the
		// coordinator can reach.
		return transport.CodeFileContent{}, transport.ErrCodeSymbolNotFound
	}
	normalized := strings.ReplaceAll(string(file.content), "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	content := transport.CodeFileContent{
		Revision: transport.CodeCollectionRevision{Revision: produced.revision},
		File:     file.record,
		Lines:    uint32(len(lines)),
	}
	if len(lines) > maximumFileLines {
		lines = lines[:maximumFileLines]
		content.Truncated = true
	}
	content.Text = strings.Join(lines, "\n")
	content.Declarations = producedDeclarations(relative, file.content)
	return content, nil
}
