package main

import (
	"strings"
	"unicode/utf8"

	codefluxv1 "codeflux.dev/codeflux/api/gen/codeflux/v1"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/web/frontend/producedwork"
)

// producedWorkReaderLimit bounds what the in-place reader renders.
//
// A generated file is usually small, but nothing in the contract says it must
// be, and a megabyte of text in one <pre> makes the whole page unresponsive.
// The cut is REPORTED rather than silent: a file quietly shown in part is a
// file somebody reads the end of and believes.
const producedWorkReaderLimit = 200 * 1024

// producedWorkFiles shapes one listing response into rows (FE-007).
//
// Pure, so what a row claims about a produced file can be tested without a
// browser or a coordinator.
func producedWorkFiles(response *codefluxv1.ListTaskArtifactsResponse) []producedwork.File {
	summaries := response.GetArtifacts()
	files := make([]producedwork.File, 0, len(summaries))
	for _, summary := range summaries {
		artifactID, err := domain.ParseArtifactID(summary.GetArtifactId().GetValue())
		if err != nil {
			// An identity this client cannot parse is one it cannot read back,
			// so offering the row would offer a control that always fails.
			continue
		}
		files = append(files, producedwork.File{
			ArtifactID:   artifactID.String(),
			Path:         summary.GetRepositoryRelativePath().GetWorkspaceRelativeSlashPath(),
			ArtifactType: summary.GetArtifactType(),
			MediaType:    summary.GetMediaType(),
			SizeBytes:    summary.GetSizeBytes(),
			ContentHash:  summary.GetContentHash(),
		})
	}
	return files
}

// producedWorkContent shapes one single-artifact read.
func producedWorkContent(
	response *codefluxv1.GetTaskArtifactResponse,
	artifactID string,
) *producedwork.Content {
	text := response.GetContent().GetValue()
	content := &producedwork.Content{ArtifactID: artifactID, Text: text}
	if len(text) > producedWorkReaderLimit {
		// Cut on a rune boundary, so the reader never renders a broken
		// character at the edge and never claims a file is malformed when it
		// is merely long.
		cut := producedWorkReaderLimit
		for cut > 0 && !utf8.RuneStart(text[cut]) {
			cut--
		}
		content.Text = text[:cut]
		content.Truncated = true
	}
	return content
}

// producedWorkHasArtifact reports whether the listing still holds a selection.
//
// A selection is dropped rather than carried across tasks: an artifact identity
// from a previous task is refused by the server, and that refusal is
// indistinguishable from a missing file to somebody reading the surface.
func producedWorkHasArtifact(files []producedwork.File, artifactID string) bool {
	if strings.TrimSpace(artifactID) == "" {
		return false
	}
	for _, file := range files {
		if file.ArtifactID == artifactID {
			return true
		}
	}
	return false
}
