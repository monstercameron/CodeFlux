package shell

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

// ProjectCounts is what one project holds.
//
// A zero is rendered rather than hidden: a project with no threads is a normal
// state and often the interesting one, where an omitted count reads as "not
// measured".
type ProjectCounts struct {
	Repositories    int64
	Threads         int64
	Tasks           int64
	Artifacts       int64
	RegisteredAtoms int64
	MemoryArtifacts int64
}

// ProjectRow is one entry in the project list (FE-004, FE-008).
type ProjectRow struct {
	ProjectID string
	Name      string
	// Description is what somebody wrote about the project. Described
	// distinguishes "nobody has ever set one" from "somebody saved an empty
	// one", which is the distinction migration 000042 exists to keep and would
	// be lost by testing Description == "".
	Description string
	Described   bool
	Counts      ProjectCounts
	// Current marks the project this session's repository belongs to.
	Current bool
	// EntryPath opens the project. It is empty when the project holds no
	// repository to enter through, which is a real state on a project recorded
	// but never worked in.
	EntryPath string
}

// ProjectWorkspaceProps renders the projects this coordinator knows.
type ProjectWorkspaceProps struct {
	Tokens       design.Tokens
	State        SurfaceLoadState
	ErrorMessage string
	Rows         []ProjectRow
	SelectedID   string
	// HasMore reports that the listing was bounded and more projects exist.
	// It is shown rather than swallowed: a list that silently stops is a list
	// that quietly lies about what the database holds (FE-009).
	HasMore bool
	// OpenInstruction states how a project comes to exist. FE-011 decided this
	// is a shell command and deliberately not a button, because granting a
	// coordinator authority over a directory belongs with the same act as
	// naming it.
	OpenInstruction string
	OnSelect        func(string)
	OnRetry         func()
	OnNavigatePath  func(string)
}

// ProjectWorkspaceShell renders the top of the hierarchy.
//
// `projects` existed in the schema and nowhere in the product: nothing listed
// them, no route named one, and a database holding many served whichever one
// sorted first. This is the surface that makes them addressable, and it is
// deliberately the repository chooser's sibling rather than a new vocabulary --
// the two are the same act one level apart, and a person moving between them
// should not have to learn a second layout.
func ProjectWorkspaceShell(props ProjectWorkspaceProps) ui.Node {
	tokens := props.Tokens
	mode := primitiveMode(tokens)
	return html.Main(html.Props{
		ID: "main-content", TabIndex: -1,
		Data: map[string]string{
			"component":    "project-chooser-shell",
			"state":        string(surfaceStateOrUnavailable(props.State)),
			"focus-region": "conversation", "focus-order": "2",
			"project-count": strconv.Itoa(len(props.Rows)),
			"has-more":      memoryPressedValue(props.HasMore),
		},
		Class: css.New(
			u.Grid,
			css.GridRows(css.TrackAuto, css.MinMax(css.TrackLen(css.Zero), css.Fr(1))),
			css.Gap(css.Px(tokens.Spacing.MD)),
			css.W(css.Full), css.H(css.Full),
			css.MinWidth(css.Zero), css.MinHeight(css.Zero),
			css.Padding(css.RawLength("12px 20px 20px")),
			css.Bg(css.Hex(string(tokens.Colors.Canvas))),
			css.Overflow.Hidden,
		).String(),
	},
		projectHeader(props, tokens),
		projectListRegion(props, mode),
	)
}

func projectHeader(props ProjectWorkspaceProps, tokens design.Tokens) ui.Node {
	return html.Header(html.Props{
		Aria:  map[string]string{"label": "Projects"},
		Class: css.New(u.Flex, u.ItemsCenter, css.Gap(css.Px(tokens.Spacing.MD))).String(),
	},
		html.Div(html.Props{Class: css.New(u.Flex, u.FlexCol, css.Gap(css.Px(2))).String()},
			html.H1(html.Props{
				Class: css.New(
					css.Margin(css.Zero),
					css.Font(css.FontStack(tokens.Fonts.Display)),
					css.FontSize(css.Px(tokens.Typography.TaskTitle.Size)),
					css.LineHeightLen(css.Px(tokens.Typography.TaskTitle.LineHeight)),
					css.FontWeight.Normal,
					css.TextColor(css.Hex(string(tokens.Colors.TextPrimary))),
				).String(),
				Text: "Projects",
			}),
			html.P(html.Props{
				Class: css.New(
					css.Margin(css.Zero),
					css.Font(css.FontStack(tokens.Fonts.Code)),
					css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
					css.TextColor(css.Hex(string(tokens.Colors.TextMuted))),
				).String(),
				Text: projectSummaryLine(props),
			}),
		),
	)
}

// projectSummaryLine counts what exists and says which one this session is in.
//
// The "and more" is stated rather than implied. A bounded listing that reads
// "12 projects" when the database holds 300 is a number somebody will act on.
func projectSummaryLine(props ProjectWorkspaceProps) string {
	switch surfaceStateOrUnavailable(props.State) {
	case SurfaceLoading:
		return "Asking the coordinator which projects it holds…"
	case SurfaceFailed:
		return "Projects could not be listed"
	case SurfaceUnavailable:
		return "Not connected to a coordinator"
	}
	line := strconv.Itoa(len(props.Rows)) + " projects"
	if len(props.Rows) == 1 {
		line = "1 project"
	}
	if props.HasMore {
		line += " shown, more to come"
	}
	for _, row := range props.Rows {
		if row.Current {
			return line + " · " + row.Name + " is open"
		}
	}
	return line + " · none open"
}

func projectListRegion(props ProjectWorkspaceProps, mode primitives.Mode) ui.Node {
	tokens := props.Tokens
	return html.Section(html.Props{
		Aria:     map[string]string{"label": "Recorded projects"},
		DataAttr: html.DataAttribute{Name: "region", Value: "project-list"},
		Data: map[string]string{
			"component": "project-list", "row-count": strconv.Itoa(len(props.Rows)),
		},
		Class: css.New(
			u.Flex, u.FlexCol, css.Gap(css.Px(tokens.Spacing.SM)),
			css.MinWidth(css.Zero), css.MinHeight(css.Zero),
			css.MaxWidth(css.Px(820)),
			css.H(css.Full), css.OverflowY.Auto,
		).String(),
	}, projectListContent(props, mode)...)
}

func projectListContent(props ProjectWorkspaceProps, mode primitives.Mode) []ui.Node {
	switch surfaceStateOrUnavailable(props.State) {
	case SurfaceLoading:
		return []ui.Node{primitives.InlineAlert(primitives.InlineAlertProps{
			Title: "Reading projects", Tone: design.StatusNeutral, Mode: mode,
			Message: "Asking the coordinator which projects it has recorded.",
		})}
	case SurfaceFailed:
		return []ui.Node{primitives.ErrorState(primitives.ErrorStateProps{
			Title: "Projects unavailable", Body: memoryFailureBody(props.ErrorMessage),
			Mode: mode, ActionLabel: memoryRetryLabel(props.OnRetry), OnAction: props.OnRetry,
		})}
	case SurfaceUnavailable:
		return []ui.Node{primitives.EmptyState(primitives.EmptyStateProps{
			Title: "Not connected", Mode: mode,
			Body: "The console lists projects from the running coordinator. Reconnect to see them.",
		})}
	}
	if len(props.Rows) == 0 {
		return []ui.Node{primitives.EmptyState(primitives.EmptyStateProps{
			Title: "No project recorded", Mode: mode,
			Body: projectOpenInstruction(props),
		})}
	}
	items := make([]ui.Node, 0, len(props.Rows))
	for _, row := range props.Rows {
		items = append(items, projectRow(props, row, mode))
	}
	return []ui.Node{html.Div(html.Props{
		Role: "list",
		Class: css.New(
			u.Flex, u.FlexCol, css.Gap(css.Px(props.Tokens.Spacing.XS)),
		).String(),
	}, items...)}
}

// projectOpenInstruction says how a project comes to exist.
//
// FE-011 decided the answer -- a durable approval granted at a shell, then
// consumed by the API -- so this names the command that actually grants it. It
// is a sentence rather than a button on purpose: deciding how much authority to
// hand a coordinator belongs with the same act as naming the directory, and a
// browser control could only ask somebody else to do it.
func projectOpenInstruction(props ProjectWorkspaceProps) string {
	if instruction := strings.TrimSpace(props.OpenInstruction); instruction != "" {
		return instruction
	}
	return "Start the coordinator against a repository to record a project: " +
		"codeflux start --repository <path>. To let this coordinator open a " +
		"directory it was not started against, approve it first at a shell: " +
		"codeflux-dev approve-repository <path>."
}

func projectRow(props ProjectWorkspaceProps, row ProjectRow, mode primitives.Mode) ui.Node {
	tokens := props.Tokens
	selected := row.ProjectID == props.SelectedID
	background := tokens.Colors.Surface1
	border := tokens.Colors.BorderSubtle
	if selected {
		background = tokens.Colors.Surface2
		border = tokens.Colors.Active
	}
	rules := []css.Rule{
		u.Flex, u.FlexCol, css.Gap(css.Px(6)),
		css.W(css.Full), css.TextAlign.Left,
		css.Padding(css.RawLength("10px 12px")),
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
			props.OnSelect(row.ProjectID)
		}
	}))
	buttonProps.Type = "button"
	buttonProps.Aria = map[string]string{"pressed": memoryPressedValue(selected)}
	buttonProps.Data = map[string]string{
		"component": "project-row", "project-id": row.ProjectID,
		"current": memoryPressedValue(row.Current), "selected": memoryPressedValue(selected),
		"described": memoryPressedValue(row.Described),
	}
	buttonProps.Class = css.New(rules...).String()
	marks := []ui.Node{
		primitives.IconChip(primitives.IconChipProps{
			Label: "Project", Kind: design.KindCode, Mode: mode,
		}),
	}
	if row.Current {
		marks = append(marks, primitives.Badge(primitives.BadgeProps{
			Label: "In this session", Status: design.StatusAccent, Mode: mode,
		}))
	}
	if row.EntryPath == "" {
		// A project with no repository has nothing to open into. Saying so is
		// better than a row that silently does nothing when clicked.
		marks = append(marks, primitives.Badge(primitives.BadgeProps{
			Label: "No repository", Status: design.StatusNeutral, Mode: mode,
		}))
	}
	children := []ui.Node{
		html.Span(html.Props{
			Class: css.New(u.Flex, u.ItemsCenter, css.Gap(css.Px(tokens.Spacing.XS)), css.FlexWrap.Wrap).String(),
		}, marks...),
		html.Span(html.Props{
			Class: css.New(
				css.Font(css.FontStack(tokens.Fonts.Reading)),
				css.FontSize(css.Px(tokens.Typography.Body.Size)),
				css.LineHeightLen(css.Px(tokens.Typography.Body.LineHeight)),
				css.TextColor(css.Hex(string(tokens.Colors.TextPrimary))),
			).String(),
			Text: row.Name,
		}),
	}
	if description := strings.TrimSpace(row.Description); description != "" {
		children = append(children, html.Span(html.Props{
			Class: css.New(
				css.Font(css.FontStack(tokens.Fonts.Reading)),
				css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
				css.TextColor(css.Hex(string(tokens.Colors.TextSecondary))),
			).String(),
			Text: description,
		}))
	}
	children = append(children, html.Span(html.Props{
		Class: css.New(
			u.Flex, u.ItemsCenter, css.Gap(css.Px(tokens.Spacing.XS)), css.FlexWrap.Wrap,
			css.Font(css.FontStack(tokens.Fonts.Code)),
			css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
			css.TextColor(css.Hex(string(tokens.Colors.TextMuted))),
		).String(),
		Text: ProjectRowMetaLine(row),
	}))
	return html.Div(html.Props{Role: "listitem"},
		html.Button(buttonProps, children...),
	)
}

// ProjectRowMetaLine is what distinguishes 250 rows all reading "Engine".
//
// It is exported so a test can assert the counted line without rendering the
// whole surface, and every count is stated including zero: an omitted zero
// reads as "not measured", which is a different claim.
//
// **It leads with a short identity, and that is not decoration.** A browser
// test at scale found the counts alone insufficient: eleven freshly
// bootstrapped projects share a name AND hold exactly one repository and one
// thread each, so every row rendered identically and a person genuinely could
// not tell which was which. Counts distinguish projects that have DONE
// different things; nothing else in the row distinguishes projects that have
// not. The identity always does, and it is the same fallback the produced-work
// row already uses when a file has no recorded name.
func ProjectRowMetaLine(row ProjectRow) string {
	parts := []string{ShortProjectIdentity(row.ProjectID)}
	parts = append(parts,
		countPhrase(row.Counts.Repositories, "repository", "repositories"),
		countPhrase(row.Counts.Threads, "thread", "threads"),
		countPhrase(row.Counts.Tasks, "task", "tasks"),
		countPhrase(row.Counts.Artifacts, "artifact", "artifacts"),
		countPhrase(row.Counts.RegisteredAtoms, "atom", "atoms"),
		countPhrase(row.Counts.MemoryArtifacts, "memory", "memories"),
	)
	return strings.Join(parts, " · ")
}

// ShortProjectIdentity is enough of an identity to tell two rows apart without
// filling the row with one.
//
// The identities are UUIDv7 behind a `prj_` prefix: the leading characters are
// a millisecond timestamp shared by anything bootstrapped together, so a prefix
// would collide for exactly the projects this needs to separate. The tail is
// random, so it is the tail that is shown.
func ShortProjectIdentity(identity string) string {
	trimmed := strings.TrimSpace(identity)
	if trimmed == "" {
		return "no identity"
	}
	const shown = 8
	if len(trimmed) <= shown {
		return trimmed
	}
	return "…" + trimmed[len(trimmed)-shown:]
}

func countPhrase(count int64, singular, plural string) string {
	if count == 1 {
		return "1 " + singular
	}
	return strconv.FormatInt(count, 10) + " " + plural
}
