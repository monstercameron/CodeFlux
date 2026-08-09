// Package producedwork renders the files a run actually wrote (FE-007).
//
// It sits beside the diff review rather than inside it, and that separation is
// the point. A diff answers "what changed in the working tree at this
// revision"; this answers "what did this run produce", and for most runs those
// are different questions with different answers. `carryOut` starts a task and
// returns a worktree without ever calling AcceptTaskChange, so a run's program
// lives on a task branch and its repository renders empty -- the produced work
// is in SQLite as content-addressed artifacts, which docs/plan.md makes the
// authoritative record, and this is the surface that reads them.
package producedwork

import (
	"strconv"
	"strings"

	"codeflux.dev/codeflux/web/frontend/design"
	"codeflux.dev/codeflux/web/frontend/primitives"
	"github.com/monstercameron/GoWebComponents/v5/css"
	"github.com/monstercameron/GoWebComponents/v5/css/u"
	"github.com/monstercameron/GoWebComponents/v5/html"
	"github.com/monstercameron/GoWebComponents/v5/ui"
)

// LoadState is what the surface knows about its own data.
type LoadState string

const (
	StateLoading     LoadState = "loading"
	StateReady       LoadState = "ready"
	StateFailed      LoadState = "failed"
	StateUnavailable LoadState = "unavailable"
)

// File is one artifact a run produced.
type File struct {
	ArtifactID string
	// Path is repository-relative and is EMPTY for an artifact recorded before
	// the path column existed. Empty is rendered as "path not recorded" rather
	// than as a blank cell, because a reader cannot tell a blank from a file
	// named nothing.
	Path         string
	ArtifactType string
	MediaType    string
	SizeBytes    int64
	ContentHash  string
}

// Content is one artifact read whole.
type Content struct {
	ArtifactID string
	Text       string
	// Truncated reports that the reader is showing part of a larger artifact.
	// A silently cut file is a file somebody will read the end of and believe.
	Truncated bool
}

// Props is the whole surface.
type Props struct {
	Mode  primitives.Mode
	State LoadState
	Error string
	Files []File
	// HasMore reports that the listing is bounded and the task produced more.
	// It is shown, not swallowed: "3 files" about a run that wrote 60 is a
	// number somebody will act on.
	HasMore bool
	// Incomplete records the limitation FE-006e could not repair: for artifacts
	// recorded before migration 000041, content a second task produced that an
	// earlier task had already stored was never attributed to it. A listing
	// that might be missing those says so rather than describing itself as
	// complete.
	Incomplete bool

	SelectedArtifactID string
	Content            *Content
	ContentState       LoadState
	ContentError       string

	OnSelect func(string)
	OnRetry  func()
}

// Panel renders the files a run wrote, each readable in place.
func Panel(props Props) ui.Node {
	tokens := props.Mode.Tokens()
	return html.Section(html.Props{
		Aria: map[string]string{"label": "Files this run produced"},
		Data: map[string]string{
			"component": "produced-work", "state": string(stateOrUnavailable(props.State)),
			"file-count": strconv.Itoa(len(props.Files)),
			"has-more":   strconv.FormatBool(props.HasMore),
			"incomplete": strconv.FormatBool(props.Incomplete),
		},
		Class: css.New(
			u.Flex, u.FlexCol, css.Gap(css.Px(tokens.Spacing.MD)),
			css.MinWidth(css.Zero),
		).String(),
	}, append([]ui.Node{header(props)}, body(props)...)...)
}

func header(props Props) ui.Node {
	tokens := props.Mode.Tokens()
	return html.Header(html.Props{
		Class: css.New(u.Flex, u.FlexCol, css.Gap(css.Px(2))).String(),
	},
		html.H2(html.Props{
			Class: css.New(
				css.Margin(css.Zero),
				css.Font(css.FontStack(tokens.Fonts.Display)),
				css.FontSize(css.Px(tokens.Typography.SectionTitle.Size)),
				css.FontWeight.Normal,
				css.TextColor(css.Hex(string(tokens.Colors.TextPrimary))),
			).String(),
			Text: "Produced work",
		}),
		html.P(html.Props{
			Class: css.New(
				css.Margin(css.Zero),
				css.Font(css.FontStack(tokens.Fonts.Code)),
				css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
				css.TextColor(css.Hex(string(tokens.Colors.TextMuted))),
			).String(),
			Text: SummaryLine(props),
		}),
	)
}

// SummaryLine states what the listing is and what it is not.
//
// It is exported so the claim can be tested without rendering: "what did this
// run produce" is answerable only for content no earlier run in the project
// recorded first, for artifacts predating the attribution join, and a surface
// that described itself as complete would be confidently wrong on exactly the
// project shape the ladder produces.
func SummaryLine(props Props) string {
	switch stateOrUnavailable(props.State) {
	case StateLoading:
		return "Reading what this run wrote…"
	case StateFailed:
		return "Produced work could not be read"
	case StateUnavailable:
		return "No task selected"
	}
	if len(props.Files) == 0 {
		return "This run recorded no files"
	}
	line := strconv.Itoa(len(props.Files)) + " files"
	if len(props.Files) == 1 {
		line = "1 file"
	}
	if props.HasMore {
		line += " shown, more to come"
	}
	if props.Incomplete {
		line += " · content this run wrote that an earlier run recorded first " +
			"may be missing for artifacts predating attribution"
	}
	return line
}

func body(props Props) []ui.Node {
	mode := props.Mode
	switch stateOrUnavailable(props.State) {
	case StateLoading:
		return []ui.Node{primitives.InlineAlert(primitives.InlineAlertProps{
			Title: "Reading produced work", Tone: design.StatusNeutral, Mode: mode,
			Message: "Asking the coordinator which files this run recorded.",
		})}
	case StateFailed:
		message := strings.TrimSpace(props.Error)
		if message == "" {
			message = "The coordinator did not answer."
		}
		return []ui.Node{primitives.ErrorState(primitives.ErrorStateProps{
			Title: "Produced work unavailable", Body: message, Mode: mode,
			ActionLabel: retryLabel(props.OnRetry), OnAction: props.OnRetry,
		})}
	case StateUnavailable:
		return []ui.Node{primitives.EmptyState(primitives.EmptyStateProps{
			Title: "No task selected", Mode: mode,
			Body: "Select a task to see the files its run wrote.",
		})}
	}
	if len(props.Files) == 0 {
		return []ui.Node{primitives.EmptyState(primitives.EmptyStateProps{
			Title: "Nothing recorded", Mode: mode,
			Body: "This run wrote no files that reached the durable record. A run " +
				"that produced work in a worktree without recording it looks the " +
				"same here as one that produced nothing.",
		})}
	}
	return []ui.Node{fileList(props), reader(props)}
}

func fileList(props Props) ui.Node {
	tokens := props.Mode.Tokens()
	rows := make([]ui.Node, 0, len(props.Files))
	for _, file := range props.Files {
		rows = append(rows, fileRow(props, file))
	}
	return html.Div(html.Props{
		Role: "list",
		Data: map[string]string{"component": "produced-work-list"},
		Class: css.New(
			u.Flex, u.FlexCol, css.Gap(css.Px(tokens.Spacing.XS)),
			css.MaxHeight(css.Px(260)), css.OverflowY.Auto,
		).String(),
	}, rows...)
}

func fileRow(props Props, file File) ui.Node {
	tokens := props.Mode.Tokens()
	selected := file.ArtifactID == props.SelectedArtifactID
	background := tokens.Colors.Surface1
	border := tokens.Colors.BorderSubtle
	if selected {
		background = tokens.Colors.Surface2
		border = tokens.Colors.Active
	}
	rules := []css.Rule{
		u.Flex, u.FlexCol, css.Gap(css.Px(4)),
		css.W(css.Full), css.TextAlign.Left,
		css.Padding(css.RawLength("8px 10px")),
		css.Bg(css.Hex(string(background))),
		css.Border(css.Px(1), css.Hex(string(border))),
		css.Rounded(css.Px(tokens.Geometry.ControlRadius)),
		css.Cursor.Pointer,
	}
	rules = append(rules, css.Hover(
		css.Bg(css.Hex(string(tokens.Colors.Surface2))),
		css.BorderColor(css.Hex(string(tokens.Colors.BorderStrong))),
	)...)
	rules = append(rules, css.FocusVisible(
		css.Outline(css.Px(tokens.Geometry.FocusRingWidth), css.Hex(string(tokens.Colors.FocusRing))),
		css.OutlineOffset(css.Px(2)),
	)...)
	buttonProps := html.PropsOf(html.OnClick(func() {
		if props.OnSelect != nil {
			props.OnSelect(file.ArtifactID)
		}
	}))
	buttonProps.Type = "button"
	buttonProps.Aria = map[string]string{"pressed": strconv.FormatBool(selected)}
	buttonProps.Data = map[string]string{
		"component": "produced-work-file", "artifact-id": file.ArtifactID,
		"selected": strconv.FormatBool(selected),
		"named":    strconv.FormatBool(strings.TrimSpace(file.Path) != ""),
	}
	buttonProps.Class = css.New(rules...).String()
	return html.Div(html.Props{Role: "listitem"},
		html.Button(buttonProps,
			html.Span(html.Props{
				Class: css.New(
					css.Font(css.FontStack(tokens.Fonts.Code)),
					css.FontSize(css.Px(tokens.Typography.Body.Size)),
					css.TextColor(css.Hex(string(tokens.Colors.TextPrimary))),
				).String(),
				Text: FileLabel(file),
			}),
			html.Span(html.Props{
				Class: css.New(
					css.Font(css.FontStack(tokens.Fonts.Code)),
					css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
					css.TextColor(css.Hex(string(tokens.Colors.TextMuted))),
				).String(),
				Text: FileMetaLine(file),
			}),
		),
	)
}

// FileLabel names a produced file.
//
// An artifact recorded before the path column existed has no filename to show,
// and its own identity is the only thing that distinguishes it from the next
// row. Saying so is the point: a listing of "generated-source" rows
// distinguished by nothing a person can read is the defect FE-006d filed.
func FileLabel(file File) string {
	if path := strings.TrimSpace(file.Path); path != "" {
		return path
	}
	return "path not recorded · " + file.ArtifactID
}

// FileMetaLine is what the row says beneath the name.
func FileMetaLine(file File) string {
	parts := make([]string, 0, 3)
	if kind := strings.TrimSpace(file.ArtifactType); kind != "" {
		parts = append(parts, kind)
	}
	parts = append(parts, formatBytes(file.SizeBytes))
	if hash := strings.TrimSpace(file.ContentHash); len(hash) >= 12 {
		parts = append(parts, hash[:12])
	}
	return strings.Join(parts, " · ")
}

// formatBytes states a size a person can compare at a glance.
func formatBytes(size int64) string {
	switch {
	case size < 0:
		return "size unknown"
	case size < 1024:
		return strconv.FormatInt(size, 10) + " B"
	case size < 1024*1024:
		return strconv.FormatInt(size/1024, 10) + " KiB"
	default:
		return strconv.FormatInt(size/(1024*1024), 10) + " MiB"
	}
}

// reader shows the selected file in place, which is what FE-007 asks for:
// a person should not have to leave the task to read what it wrote.
func reader(props Props) ui.Node {
	tokens := props.Mode.Tokens()
	var inner ui.Node
	switch {
	case props.SelectedArtifactID == "":
		inner = primitives.EmptyState(primitives.EmptyStateProps{
			Title: "Nothing open", Mode: props.Mode,
			Body: "Choose a file above to read it here.",
		})
	case stateOrUnavailable(props.ContentState) == StateLoading:
		inner = primitives.InlineAlert(primitives.InlineAlertProps{
			Title: "Reading file", Tone: design.StatusNeutral, Mode: props.Mode,
			Message: "Loading the recorded content.",
		})
	case stateOrUnavailable(props.ContentState) == StateFailed || props.Content == nil:
		message := strings.TrimSpace(props.ContentError)
		if message == "" {
			message = "The recorded content could not be read."
		}
		inner = primitives.InlineAlert(primitives.InlineAlertProps{
			Title: "File unavailable", Tone: design.StatusFailure,
			Mode: props.Mode, Message: message,
		})
	default:
		children := []ui.Node{html.Pre(html.Props{
			Data: map[string]string{"component": "produced-work-content"},
			Class: css.New(
				css.Margin(css.Zero), css.Padding(css.Px(tokens.Spacing.SM)),
				css.Font(css.FontStack(tokens.Fonts.Code)),
				css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
				css.TextColor(css.Hex(string(tokens.Colors.TextPrimary))),
				css.Bg(css.Hex(string(tokens.Colors.Surface1))),
				css.Border(css.Px(1), css.Hex(string(tokens.Colors.BorderSubtle))),
				css.Rounded(css.Px(tokens.Geometry.ControlRadius)),
				css.MaxHeight(css.Px(420)), css.OverflowY.Auto,
			).String(),
			Text: props.Content.Text,
		})}
		if props.Content.Truncated {
			children = append(children, primitives.InlineAlert(primitives.InlineAlertProps{
				Title: "Shown in part", Tone: design.StatusWarning, Mode: props.Mode,
				Message: "This file is longer than the reader shows. What is above " +
					"is the beginning of it, not the whole.",
			}))
		}
		inner = html.Div(html.Props{
			Class: css.New(u.Flex, u.FlexCol, css.Gap(css.Px(tokens.Spacing.SM))).String(),
		}, children...)
	}
	return html.Div(html.Props{
		Data:  map[string]string{"component": "produced-work-reader"},
		Class: css.New(u.Flex, u.FlexCol, css.MinWidth(css.Zero)).String(),
	}, inner)
}

func stateOrUnavailable(state LoadState) LoadState {
	if state == "" {
		return StateUnavailable
	}
	return state
}

func retryLabel(action func()) string {
	if action == nil {
		return ""
	}
	return "Retry"
}
