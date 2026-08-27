package runmonitor

import (
	"fmt"
	"math/big"
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/web/frontend/design"
	"codeflux.dev/codeflux/web/frontend/primitives"

	"github.com/monstercameron/GoWebComponents/v5/css"
	"github.com/monstercameron/GoWebComponents/v5/css/u"
	"github.com/monstercameron/GoWebComponents/v5/html"
	"github.com/monstercameron/GoWebComponents/v5/ui"
)

// LoadState is what this surface currently knows about the run it monitors.
// It carries the same four values and the same reasoning as
// pipelineledger.LoadState -- "unavailable" is distinct from "empty", and a
// failed read must never render as a quiet zero -- but it is declared here
// rather than imported so this package stays buildable beside, not through,
// another lane's shell wiring.
type LoadState string

const (
	Unavailable LoadState = "unavailable"
	Loading     LoadState = "loading"
	Ready       LoadState = "ready"
	Failed      LoadState = "failed"
)

// RunRef names one observable run for the picker strip. Where the list
// comes from is the caller's business (a filesystem scan, a service call);
// the component only renders what it is told and marks exactly one run
// selected -- two selected runs would be a caller bug this package refuses
// to paper over by picking one itself.
type RunRef struct {
	// ID is the opaque retained-artifact identity sent back to the local
	// watcher. It is never a filesystem path.
	ID       string
	Label    string
	Selected bool
	// Live marks a run whose harness is still writing. The strip surfaces
	// live runs individually because they are what a reader acts on; ended
	// runs collapse into a count.
	Live bool
}

// Props drives RunMonitorCard.
type Props struct {
	Mode         primitives.Mode
	State        LoadState
	ErrorMessage string
	// Note replaces the generic loading sentence when the caller knows
	// something more specific about what is being waited for -- a monitor
	// launched beside a rung knows which rung it is attaching to, and saying
	// so is the difference between a page that looks stuck and one that
	// explains itself.
	Note    string
	Monitor Monitor
	OnRetry func()
	// OnMaterialize is the host's handler for an explicit materialize
	// request on one virtual output, keyed by ref. Nil means the host cannot
	// materialize -- a read-only watcher, for instance -- and the control
	// renders disabled and says why rather than pretending.
	OnMaterialize func(ref string)
	// Runs, when non-empty, renders a picker strip above the summary: every
	// observable run with exactly one marked selected. Empty means the
	// caller shows no picker, and the strip is omitted entirely.
	Runs []RunRef
	// FollowLatest is the watcher policy currently in force. When enabled, an
	// ended selected rung hands off to the newest retained rung; explicit
	// historical review remains pinned while it is disabled.
	FollowLatest bool
	// Activity is the bounded, redacted event feed for the selected run,
	// oldest first. ActivityDropped reports older entries omitted upstream.
	Activity        []ActivityEntry
	ActivityDropped int
	// Artifacts exposes the selected rung's persisted plan and the source
	// currently present at only that plan's declared worktree paths.
	Artifacts ReviewArtifacts
}

// RunMonitorCard renders the whole monitor: header (attempt + task state +
// outcome counts), the spine (every phase with its stage chips), and the
// transition log. The three regions answer the reader's questions in order:
// where is the run, where in the flow is it, why did it last move.
func RunMonitorCard(props Props) ui.Node {
	children := []ui.Node{header(props)}
	if len(props.Runs) > 0 {
		children = append(children, runsStrip(props))
	}
	switch stateOrReady(props.State) {
	case Loading:
		children = append(children, html.P(html.Props{
			Data: map[string]string{"component": "run-monitor-loading-note"},
			Text: loadingText(props.Note),
			Aria: map[string]string{"live": "polite"},
			Class: css.New(
				css.TextColor(css.Hex(colorTextMuted(props.Mode))),
			).String(),
		}))
	case Failed:
		children = append(children,
			primitives.InlineAlert(primitives.InlineAlertProps{
				Tone:    design.StatusFailure,
				Title:   "The run monitor could not be refreshed.",
				Message: alertBody(props.ErrorMessage),
			}),
			retryRow(props),
		)
	case Unavailable:
		children = append(children, html.P(html.Props{
			Text: "No task attempt is running. Start one from the workspace and this view follows it.",
		}))
	default:
		children = append(children, runContextSection(props))
		if router := routerPanel(props); router != nil {
			children = append(children, router)
		}
		if structures := campaignStructuresSection(props); structures != nil {
			children = append(children, structures)
		}
		children = append(children, reviewArtifactsSection(props), activityLog(props))
		children = append(children, pipelineTracker(props))
		children = append(children, transitionsLog(props))
	}
	return html.Div(html.Props{
		Data:  map[string]string{"component": "run-monitor"},
		Class: css.New(u.Flex, u.FlexCol, css.Gap(css.Px(props.Mode.Tokens().Spacing.MD))).String(),
	}, children...)
}

// pipelineTracker groups the entire phase spine under one persisted native
// disclosure. The server renders it open for a first visit; the browser client
// restores the reader's local preference before subsequent snapshots settle.
func pipelineTracker(props Props) ui.Node {
	tokens := props.Mode.Tokens()
	groups, unphased := Spine(props.Monitor)
	rows := make([]ui.Node, 0, len(groups)+1)
	total, reached := 0, 0
	for _, group := range groups {
		rows = append(rows, phaseSection(props, group))
		for _, stage := range group.Stages {
			total++
			if stage.State != "" {
				reached++
			}
		}
	}
	if len(unphased) > 0 {
		rows = append(rows, unphasedNote(props, unphased))
		for _, stage := range unphased {
			total++
			if stage.State != "" {
				reached++
			}
		}
	}
	return html.Details(html.Props{
		Open: true,
		Aria: map[string]string{"label": "Pipeline tracker"},
		Data: map[string]string{
			"component": "run-monitor-pipeline-tracker", "persist-key": "pipeline",
		},
		Class: css.New(
			css.Bg(css.Hex(string(tokens.Colors.Surface1))),
			css.Border(css.Px(tokens.Geometry.BorderWidth), css.Hex(string(tokens.Colors.BorderSubtle))),
			css.Rounded(css.Px(tokens.Geometry.ControlRadius)),
			css.Overflow.Hidden,
		).String(),
	},
		html.Summary(html.Props{
			Class: css.New(
				css.Padding(css.Px(tokens.Spacing.SM)), css.Cursor.Pointer,
				css.FontWeight.Semibold,
				css.TextColor(css.Hex(string(tokens.Colors.TextPrimary))),
			).String(),
			Text: fmt.Sprintf("Pipeline tracker · %d of %d reached", reached, total),
		}),
		html.Div(html.Props{
			Data: map[string]string{"component": "run-monitor-pipeline-body"},
			Class: css.New(
				u.Flex, u.FlexCol, css.Gap(css.Px(tokens.Spacing.MD)),
				css.Padding(css.RawLength(fmt.Sprintf("0 %dpx %dpx", tokens.Spacing.SM, tokens.Spacing.SM))),
			).String(),
		}, rows...),
	)
}

// reviewArtifactsSection keeps the live implementation legible without
// widening the pipeline spine. Native disclosures make the full plan and
// every declared source file available on demand; each body is independently
// bounded so a large plan or file cannot take over the page.
func reviewArtifactsSection(props Props) ui.Node {
	tokens := props.Mode.Tokens()
	artifacts := props.Artifacts
	return html.Div(html.Props{
		Role: "region",
		Aria: map[string]string{"label": "Plan and source review"},
		Data: map[string]string{"component": "run-monitor-review-artifacts"},
		Class: css.New(
			u.Flex, u.FlexCol, css.Gap(css.Px(tokens.Spacing.SM)),
			css.Padding(css.Px(tokens.Spacing.SM)),
			css.Bg(css.Hex(string(tokens.Colors.Surface1))),
			css.Border(css.Px(tokens.Geometry.BorderWidth), css.Hex(string(tokens.Colors.BorderSubtle))),
			css.Rounded(css.Px(tokens.Geometry.ControlRadius)),
		).String(),
	},
		html.P(html.Props{
			Class: css.New(
				css.Margin(css.Zero), css.FontWeight.Semibold,
				css.TextColor(css.Hex(string(tokens.Colors.TextSecondary))),
			).String(),
			Text: "Plan & source",
		}),
		planDisclosure(props, artifacts.Plan),
		sourceDisclosure(props, artifacts.Sources),
	)
}

func planDisclosure(props Props, plan PlanReview) ui.Node {
	tokens := props.Mode.Tokens()
	label := "Plan · not recorded"
	if plan.Present {
		label = fmt.Sprintf("Plan · revision %d · %s", plan.Revision, countedLabel(len(plan.Steps), "step", "steps"))
	}
	content := []ui.Node{}
	if !plan.Present {
		content = append(content, artifactEmptyText(tokens, "This retained rung has no readable structured plan."))
	} else {
		if strings.TrimSpace(plan.Overview) != "" {
			content = append(content, artifactPre(tokens, plan.Overview, "run-monitor-plan-overview"))
		}
		for _, step := range plan.Steps {
			stepLabel := fmt.Sprintf("%02d · %s", step.Ordinal, step.Title)
			content = append(content, html.Details(html.Props{
				Data: map[string]string{
					"component": "run-monitor-plan-step", "ordinal": fmt.Sprintf("%d", step.Ordinal),
				},
				Class: artifactInnerDisclosureClass(tokens),
			},
				html.Summary(html.Props{
					Title: stepLabel,
					Class: artifactSummaryClass(tokens),
					Text:  stepLabel,
				}),
				artifactPre(tokens, step.Detail, "run-monitor-plan-step-detail"),
			))
		}
	}
	return html.Details(html.Props{
		Data:  map[string]string{"component": "run-monitor-plan"},
		Class: artifactDisclosureClass(tokens),
	},
		html.Summary(html.Props{Class: artifactSummaryClass(tokens), Text: label}),
		html.Div(html.Props{
			Class: css.New(
				u.Flex, u.FlexCol, css.Gap(css.Px(tokens.Spacing.XS)),
				css.MaxHeight(css.Vh(50)), css.OverflowY.Auto,
				css.Padding(css.RawLength("0 8px 8px")),
			).String(),
		}, content...),
	)
}

func sourceDisclosure(props Props, sources []SourceReview) ui.Node {
	tokens := props.Mode.Tokens()
	written, active, pending, unavailable := 0, 0, 0, 0
	for _, source := range sources {
		switch source.State {
		case "in progress":
			active++
		case "written":
			written++
		case "pending":
			pending++
		default:
			unavailable++
		}
	}
	label := "Source · no planned files"
	if len(sources) > 0 {
		parts := []string{fmt.Sprintf("%d written", written)}
		if active > 0 {
			parts = append(parts, fmt.Sprintf("%d in progress", active))
		}
		if pending > 0 {
			parts = append(parts, fmt.Sprintf("%d pending", pending))
		}
		if unavailable > 0 {
			parts = append(parts, fmt.Sprintf("%d unavailable", unavailable))
		}
		label = "Source · " + strings.Join(parts, " · ")
	}
	rows := make([]ui.Node, 0, len(sources))
	openedOne := false
	for _, source := range sources {
		open := source.State == "in progress"
		if !openedOne && source.State == "written" && active == 0 {
			open = true
		}
		if open {
			openedOne = true
		}
		status := source.State
		if source.Truncated {
			status += " · preview truncated"
		}
		body := artifactEmptyText(tokens, sourceStateExplanation(source.State))
		if source.Content != "" {
			body = artifactPre(tokens, source.Content, "run-monitor-source-code")
		}
		rows = append(rows, html.Details(html.Props{
			Open: open,
			Data: map[string]string{
				"component": "run-monitor-source-file", "path": source.Path, "state": source.State,
			},
			Class: artifactInnerDisclosureClass(tokens),
		},
			html.Summary(html.Props{
				Title: source.Path + " · " + status,
				Class: artifactSummaryClass(tokens),
				Text:  source.Path + " · " + status,
			}),
			body,
		))
	}
	if len(rows) == 0 {
		rows = append(rows, artifactEmptyText(tokens, "No source paths were declared by this rung's plan."))
	}
	return html.Details(html.Props{
		Open:  true,
		Data:  map[string]string{"component": "run-monitor-source"},
		Class: artifactDisclosureClass(tokens),
	},
		html.Summary(html.Props{Class: artifactSummaryClass(tokens), Text: label}),
		html.Div(html.Props{
			Class: css.New(
				u.Flex, u.FlexCol, css.Gap(css.Px(tokens.Spacing.XS)),
				css.MaxHeight(css.Vh(50)), css.OverflowY.Auto,
				css.Padding(css.RawLength("0 8px 8px")),
			).String(),
		}, rows...),
	)
}

func artifactDisclosureClass(tokens design.Tokens) string {
	return css.New(
		css.Bg(css.Hex(string(tokens.Colors.Surface2))),
		css.Border(css.Px(tokens.Geometry.BorderWidth), css.Hex(string(tokens.Colors.BorderSubtle))),
		css.Rounded(css.Px(tokens.Geometry.RadiusSmall)),
	).String()
}

func artifactInnerDisclosureClass(tokens design.Tokens) string {
	return css.New(
		css.Bg(css.Hex(string(tokens.Colors.SurfaceInset))),
		css.Border(css.Px(tokens.Geometry.BorderWidth), css.Hex(string(tokens.Colors.BorderSubtle))),
		css.Rounded(css.Px(tokens.Geometry.RadiusSmall)),
	).String()
}

func artifactSummaryClass(tokens design.Tokens) string {
	return css.New(
		css.Padding(css.RawLength("6px 8px")), css.Cursor.Pointer,
		css.Font(css.FontStack(tokens.Fonts.Code)),
		css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
		css.FontWeight.Semibold,
		css.TextColor(css.Hex(string(tokens.Colors.TextSecondary))),
	).String()
}

func artifactPre(tokens design.Tokens, content, component string) ui.Node {
	return html.Pre(html.Props{
		Data: map[string]string{"component": component},
		Class: css.New(
			css.Margin(css.Zero), css.Padding(css.RawLength("8px")),
			css.MaxHeight(css.Vh(45)), css.OverflowY.Auto, css.OverflowX.Auto,
			css.Raw("white-space", "pre-wrap"), css.OverflowWrap.Anywhere,
			css.Font(css.FontStack(tokens.Fonts.Code)),
			css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
			css.LineHeightLen(css.Px(tokens.Typography.Metadata.LineHeight)),
			css.TextColor(css.Hex(string(tokens.Colors.TextPrimary))),
		).String(),
		Text: content,
	})
}

func artifactEmptyText(tokens design.Tokens, message string) ui.Node {
	return html.P(html.Props{
		Class: css.New(
			css.Margin(css.Zero), css.Padding(css.RawLength("8px")),
			css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
			css.TextColor(css.Hex(string(tokens.Colors.TextMuted))),
		).String(),
		Text: message,
	})
}

func sourceStateExplanation(state string) string {
	switch state {
	case "pending":
		return "This planned file has not been written yet."
	case "unreadable":
		return "The planned file exists but is not readable as source text."
	case "unavailable":
		return "The retained task worktree is unavailable, so this planned file cannot be read."
	case "in progress":
		return "The edit is in progress; readable source will appear here as soon as the file exists."
	default:
		return "No readable source content is available yet."
	}
}

// activityLog renders redacted rung events in chronological order in a
// bounded self-scrolling region. New entries append at the bottom, where the
// persistent browser client keeps this inner viewport pinned after each
// revision update.
func activityLog(props Props) ui.Node {
	tokens := props.Mode.Tokens()
	rows := make([]ui.Node, 0, len(props.Activity))
	for _, entry := range props.Activity {
		rowRules := []css.Rule{
			u.Grid, u.ItemsStart,
			css.GridAreas("sequence stamp kind", "summary summary summary"),
			css.GridCols(
				css.TrackLen(css.Px(44)),
				css.TrackLen(css.Px(62)),
				css.MinMax(css.TrackLen(css.Zero), css.Fr(1)),
			),
			css.Gap(css.Px(tokens.Spacing.SM)),
			css.PaddingY(css.Px(3)),
			css.BorderBottom(css.Px(tokens.Geometry.BorderWidth), css.Hex(string(tokens.Colors.BorderSubtle))),
			css.MinWidth(css.Zero),
		}
		rowRules = append(rowRules, css.Media(
			css.MinW(640),
			css.GridAreas("sequence stamp kind summary"),
			css.GridCols(
				css.TrackLen(css.Px(44)),
				css.TrackLen(css.Px(62)),
				css.TrackLen(css.Px(108)),
				css.MinMax(css.TrackLen(css.Zero), css.Fr(1)),
			),
		)...)
		rows = append(rows, html.Div(html.Props{
			Data: map[string]string{
				"component": "run-monitor-activity-row",
				"kind":      entry.Kind,
			},
			Class: css.New(rowRules...).String(),
		},
			html.Span(html.Props{
				Class: css.New(
					css.GridArea("sequence"),
					css.Font(css.FontStack(tokens.Fonts.Code)),
					css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
					css.TextColor(css.Hex(string(tokens.Colors.TextMuted))),
				).String(),
				Text: fmt.Sprintf("#%d", entry.Sequence),
			}),
			html.Span(html.Props{
				Class: css.New(
					css.GridArea("stamp"),
					css.Font(css.FontStack(tokens.Fonts.Code)),
					css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
					css.TextColor(css.Hex(string(tokens.Colors.TextMuted))),
				).String(),
				Text: stamp(entry.At),
			}),
			html.Span(html.Props{
				Class: css.New(
					css.GridArea("kind"),
					css.Font(css.FontStack(tokens.Fonts.Code)),
					css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
					css.TextColor(css.Hex(string(activityKindColor(entry.Kind, tokens)))),
					css.OverflowWrap.Anywhere,
				).String(),
				Text: entry.Kind,
			}),
			html.Span(html.Props{
				Class: css.New(
					css.GridArea("summary"), css.MinWidth(css.Zero),
					css.Font(css.FontStack(tokens.Fonts.Code)),
					css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
					css.TextColor(css.Hex(string(tokens.Colors.TextPrimary))),
					css.OverflowWrap.Anywhere,
				).String(),
				Text: entry.Summary,
			}),
		))
	}
	if len(rows) == 0 {
		rows = append(rows, html.P(html.Props{
			Class: css.New(
				css.Margin(css.Zero),
				css.PaddingY(css.Px(tokens.Spacing.SM)),
				css.TextColor(css.Hex(string(tokens.Colors.TextMuted))),
				css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
			).String(),
			Text: "Waiting for the rung's first durable session event.",
		}))
	}

	countLabel := fmt.Sprintf("%d events", len(props.Activity))
	if props.ActivityDropped > 0 {
		countLabel += fmt.Sprintf(" | %d older omitted", props.ActivityDropped)
	}
	return html.Details(html.Props{
		Open: true,
		Aria: map[string]string{"label": "Rung activity"},
		Data: map[string]string{
			"component":   "run-monitor-activity-log",
			"persist-key": "activity",
			"position":    "sticky-top",
			"max-height":  "50vh",
		},
		Class: css.New(
			css.Position.Sticky, css.Top(css.Zero), css.ZIndex(5),
			u.Flex, u.FlexCol, css.MaxHeight(css.Vh(50)),
			css.Bg(css.Hex(string(tokens.Colors.Surface2))),
			css.Border(css.Px(tokens.Geometry.BorderWidth), css.Hex(string(tokens.Colors.BorderSubtle))),
			css.Rounded(css.Px(tokens.Geometry.ControlRadius)),
			css.Overflow.Hidden,
		).String(),
	},
		html.Summary(html.Props{
			Class: css.New(
				u.Flex, u.ItemsCenter, u.JustifyBetween, u.FlexWrap.Wrap, css.FlexShrink(css.Num(0)),
				css.Gap(css.Px(tokens.Spacing.SM)),
				css.Padding(css.Px(tokens.Spacing.SM)),
				css.Cursor.Pointer,
				css.BorderBottom(css.Px(tokens.Geometry.BorderWidth), css.Hex(string(tokens.Colors.BorderSubtle))),
			).String(),
		},
			html.Strong(html.Props{
				Class: css.New(css.TextColor(css.Hex(string(tokens.Colors.TextPrimary)))).String(),
				Text:  "Rung activity",
			}),
			html.Span(html.Props{
				Class: css.New(
					css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
					css.TextColor(css.Hex(string(tokens.Colors.TextMuted))),
				).String(),
				Text: countLabel + " | live tail | redacted",
			}),
		),
		html.Div(html.Props{
			Role:     "log",
			TabIndex: html.TabIndexZero,
			Aria:     map[string]string{"live": "polite", "label": "Live rung event log"},
			Data:     map[string]string{"follow": "tail"},
			Class: css.New(
				css.FlexGrow(css.Num(1)), css.FlexShrink(css.Num(1)), css.MinHeight(css.Zero),
				css.OverflowY.Auto, css.OverflowX.Hidden,
				css.PaddingX(css.Px(tokens.Spacing.SM)),
				css.Bg(css.Hex(string(tokens.Colors.SurfaceInset))),
			).String(),
		}, rows...),
	)
}

func activityKindColor(kind string, tokens design.Tokens) design.Color {
	switch kind {
	case "tool-started":
		return tokens.Colors.Active
	case "tool-completed":
		return tokens.Colors.Success
	case "attempt-death":
		return tokens.Colors.Failure
	case "plan-created":
		return tokens.Colors.Plan
	case "graph-patch", "graph-snapshot":
		return tokens.Colors.Evidence
	default:
		return tokens.Colors.TextSecondary
	}
}

// runsStrip renders the observable-runs picker. Rendering all runs as badges
// produced an unreadable wall once the filesystem held dozens of them -- 67
// equal-looking chips told the reader nothing about which run matters. The
// strip therefore shows only what a reader can act on: the selected run, the
// still-running runs, and one muted line counting the rest.
func runsStrip(props Props) ui.Node {
	tokens := props.Mode.Tokens()
	var selected *RunRef
	var live []RunRef
	ended := 0
	options := make([]ui.Node, 0, len(props.Runs))
	for i := range props.Runs {
		run := props.Runs[i]
		if run.ID != "" {
			label := run.Label + " · retained"
			if run.Live {
				label = run.Label + " · live"
			}
			options = append(options, html.Option(html.Props{
				Value: run.ID, Text: label, Selected: run.Selected,
			}))
		}
		if run.Selected {
			if selected != nil {
				break // two selected is a caller bug; reported below
			}
			selected = &props.Runs[i]
			continue
		}
		if run.Live {
			live = append(live, run)
		} else {
			ended++
		}
	}

	chips := make([]ui.Node, 0, len(live)+3)
	if selected != nil {
		verb := "reviewing"
		if selected.Live {
			verb = "watching"
		}
		chips = append(chips, primitives.Badge(primitives.BadgeProps{
			Label:  selected.Label + " · " + verb,
			Status: design.StatusActive,
			Mode:   props.Mode,
		}))
	}
	for _, run := range live {
		chips = append(chips, primitives.Badge(primitives.BadgeProps{
			Label:  run.Label + " · live",
			Status: design.StatusWarning,
			Mode:   props.Mode,
		}))
	}
	if ended > 0 {
		chips = append(chips, primitives.Badge(primitives.BadgeProps{
			Label:  fmt.Sprintf("%d earlier runs", ended),
			Status: design.StatusNeutral,
			Mode:   props.Mode,
		}))
	}
	if selected == nil && len(props.Runs) > 0 {
		chips = append(chips, primitives.Badge(primitives.BadgeProps{
			Label:  "no run selected",
			Status: design.StatusFailure,
			Mode:   props.Mode,
		}))
	}
	children := make([]ui.Node, 0, len(chips)+1)
	if len(options) > 0 {
		children = append(children, html.Label(html.Props{
			For: "run-monitor-artifact",
			Class: css.New(
				u.Flex, u.ItemsCenter, css.Gap(css.Px(tokens.Spacing.XS)),
				css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
				css.TextColor(css.Hex(string(tokens.Colors.TextSecondary))),
			).String(),
		},
			html.Span(html.Props{Text: "Review rung artifact"}),
			html.Select(html.Props{
				ID:   "run-monitor-artifact",
				Data: map[string]string{"component": "run-monitor-artifact-selector"},
				Aria: map[string]string{"label": "Load a retained rung artifact for review"},
				Class: css.New(
					css.MinWidth(css.Px(260)),
					css.Padding(css.RawLength("5px 28px 5px 8px")),
					css.Bg(css.Hex(string(tokens.Colors.SurfaceInset))),
					css.TextColor(css.Hex(string(tokens.Colors.TextPrimary))),
					css.Border(css.Px(tokens.Geometry.BorderWidth), css.Hex(string(tokens.Colors.BorderSubtle))),
					css.Rounded(css.Px(tokens.Geometry.ControlRadius)),
				).String(),
			}, options...),
		))
		children = append(children, html.Label(html.Props{
			For:   "run-monitor-follow-latest",
			Title: "Advance to the newest retained rung after the selected run ends",
			Class: css.New(
				u.InlineFlex, u.ItemsCenter, css.Gap(css.Px(tokens.Spacing.XS)),
				css.Padding(css.RawLength("5px 8px")),
				css.Bg(css.Hex(string(tokens.Colors.SurfaceInset))),
				css.Border(css.Px(tokens.Geometry.BorderWidth), css.Hex(string(tokens.Colors.BorderSubtle))),
				css.Rounded(css.Px(tokens.Geometry.ControlRadius)),
				css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
				css.TextColor(css.Hex(string(tokens.Colors.TextSecondary))),
				css.Cursor.Pointer,
			).String(),
		},
			html.Input(html.Props{
				ID:      "run-monitor-follow-latest",
				Type:    "checkbox",
				Checked: props.FollowLatest,
				Data: map[string]string{
					"component": "run-monitor-follow-latest",
					"state":     map[bool]string{true: "on", false: "off"}[props.FollowLatest],
				},
				Aria: map[string]string{"label": "Follow latest run after this run ends"},
				Class: css.New(
					css.W(css.Px(16)), css.H(css.Px(16)), css.Cursor.Pointer,
					css.Custom("accent-color", string(tokens.Colors.Active)),
				).String(),
			}),
			html.Span(html.Props{Text: "Follow latest"}),
		))
	}
	children = append(children, chips...)
	return html.Div(html.Props{
		Role: "group",
		Aria: map[string]string{"label": fmt.Sprintf("Observable runs: %d total, %d live", len(props.Runs), len(live)+boolCount(selected != nil && selected.Live))},
		Data: map[string]string{"component": "run-monitor-runs"},
		Class: css.New(
			u.Flex, u.FlexWrap.Wrap,
			css.Gap(css.Px(tokens.Spacing.XS)),
		).String(),
	}, children...)
}

func boolCount(b bool) int {
	if b {
		return 1
	}
	return 0
}

// header puts the run's identity and its outcome totals on one line each,
// so the first glance answers "where is this run" before any phase detail.
// Counts come from Monitor.Counts, whose arithmetic reads only recorded row
// states, so this headline cannot disagree with the spine below it.
func header(props Props) ui.Node {
	tokens := props.Mode.Tokens()
	satisfied, failed, blocked, declined, unrecorded := props.Monitor.Counts()

	count := func(label string, n int, status design.Status) ui.Node {
		return primitives.Badge(primitives.BadgeProps{
			Label:  fmt.Sprintf("%d %s", n, label),
			Status: status,
			Mode:   props.Mode,
		})
	}

	attempt := "no attempt yet"
	if props.Monitor.Attempt > 0 {
		attempt = fmt.Sprintf("attempt %d", props.Monitor.Attempt)
	}
	taskState := props.Monitor.TaskState
	if taskState == "" {
		taskState = "state unknown"
	}

	children := []ui.Node{
		html.Strong(html.Props{
			Class: css.New(
				css.TextColor(css.Hex(string(tokens.Colors.TextPrimary))),
			).String(),
			Text: attempt,
		}),
		html.Span(html.Props{
			Class: css.New(
				css.TextColor(css.Hex(string(tokens.Colors.TextMuted))),
			).String(),
			Text: taskState,
		}),
		count("satisfied", satisfied, design.StatusSuccess),
		count("failed", failed, design.StatusFailure),
		count("blocked", blocked, design.StatusBlocked),
		count("declined", declined, design.StatusWarning),
		count("not reached", unrecorded, design.StatusPending),
	}
	children = append(children, runMetricBadges(props)...)
	return html.Div(html.Props{
		Role: "group",
		Aria: map[string]string{"label": "Run summary"},
		Data: map[string]string{"component": "run-monitor-summary"},
		Class: css.New(
			u.Flex, u.FlexWrap.Wrap, u.ItemsCenter,
			css.Gap(css.Px(tokens.Spacing.SM)),
			css.Padding(css.Px(tokens.Spacing.SM)),
			css.Bg(css.Hex(string(tokens.Colors.Surface1))),
			css.Border(css.Px(tokens.Geometry.BorderWidth), css.Hex(string(tokens.Colors.BorderSubtle))),
			css.Rounded(css.Px(tokens.Geometry.ControlRadius)),
		).String(),
	}, children...)
}

func runMetricBadges(props Props) []ui.Node {
	metrics := props.Monitor.Metrics
	badges := make([]ui.Node, 0, 4)
	add := func(label string, status design.Status) {
		badges = append(badges, primitives.Badge(primitives.BadgeProps{Label: label, Status: status, Mode: props.Mode}))
	}
	if metrics.Attempts > 0 {
		add(countedLabel(metrics.Attempts, "attempt", "attempts"), design.StatusNeutral)
	}
	if metrics.Rejections > 0 {
		add(countedLabel(metrics.Rejections, "rejection", "rejections"), design.StatusFailure)
	}
	if metrics.RecordedSpanMeasured {
		add("rung span "+compactDuration(metrics.RecordedSpan), design.StatusEvidence)
	}
	if metrics.Cost.Calls > 0 {
		status := design.StatusNeutral
		if !metrics.Cost.Known || metrics.Cost.UnknownCalls > 0 {
			status = design.StatusWarning
		}
		add(formatCost(metrics.Cost), status)
	}
	return badges
}

// phaseSection renders one phase as a compact vertical rail. A stage with no
// ledger row says "not reached"; it never disappears and never borrows a
// recorded outcome's visual status.
func phaseSection(props Props, group SpineGroup) ui.Node {
	tokens := props.Mode.Tokens()
	rows := make([]ui.Node, 0, len(group.Stages))
	for _, stage := range group.Stages {
		rows = append(rows, stageRow(props, stage))
	}
	rollup := rollupText(group.Stages)
	rail := html.Div(html.Props{
		Class: css.New(
			u.Flex, u.FlexCol,
			css.Gap(css.Px(2)),
			css.Margin(css.RawLength(fmt.Sprintf("%dpx 0 %dpx 5px", tokens.Spacing.XS, tokens.Spacing.XS))),
			css.Padding(css.RawLength("0 0 0 12px")),
			css.BorderLeft(css.Px(tokens.Geometry.BorderWidth), css.Hex(string(tokens.Colors.BorderSubtle))),
		).String(),
	}, rows...)
	body := html.Div(html.Props{},
		html.P(html.Props{
			Class: css.New(
				css.Margin(css.Zero),
				css.TextColor(css.Hex(string(tokens.Colors.TextSecondary))),
				css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
			).String(),
			Text: rollup,
		}),
		rail,
	)
	return html.Section(html.Props{
		Aria: map[string]string{"label": "Phase " + string(group.Phase)},
		Data: map[string]string{"component": "run-monitor-phase", "phase": string(group.Phase)},
		Class: css.New(
			css.Padding(css.Px(tokens.Spacing.SM)),
			css.Bg(css.Hex(string(tokens.Colors.Surface2))),
			css.Border(css.Px(tokens.Geometry.BorderWidth), css.Hex(string(tokens.Colors.BorderSubtle))),
			css.Rounded(css.Px(tokens.Geometry.ControlRadius)),
		).String(),
	},
		html.H3(html.Props{
			Class: css.New(
				css.Margin(css.Zero),
				css.FontSize(css.Px(tokens.Typography.Body.Size)),
				css.TextColor(css.Hex(string(tokens.Colors.TextPrimary))),
			).String(),
			Text: phaseTitle(group),
		}),
		body,
	)
}

// stageRow keeps the machine address, stable stage name, compact state glyph,
// and optional measurement on one scan line. The glyph's native tooltip and
// accessible name preserve the full status text. Current is also encoded with
// a border and live light; the pulse is enhancement only and is removed for
// reduced-motion users.
func stageRow(props Props, stage StageView) ui.Node {
	tokens := props.Mode.Tokens()
	presentation, err := design.StatusPresentationFor(stageStatus(stage.State), tokens)
	if err != nil {
		presentation, _ = design.StatusPresentationFor(design.StatusNeutral, tokens)
	}
	border := tokens.Colors.BorderSubtle
	background := tokens.Colors.Surface1
	stateColor := presentation.Background
	stateLabel := stageStateLabel(stage.State)
	if stage.Current {
		border = tokens.Colors.Active
		background = tokens.Colors.Surface3
		stateColor = tokens.Colors.Active
		stateLabel = "current · " + stateLabel
	}

	lightRules := []css.Rule{
		css.W(css.Px(9)), css.H(css.Px(9)),
		css.FlexShrink(css.Num(0)),
		css.Raw("margin-left", "-17px"),
		css.Bg(css.Hex(string(stateColor))),
		css.Border(css.Px(2), css.Hex(string(background))),
		css.Rounded(css.Px(tokens.Geometry.PillRadius)),
	}
	if stage.Current {
		lightRules = append(lightRules, css.Shadow(css.ShadowOf(
			css.Zero, css.Zero, css.Px(9), css.Zero, css.Hex(string(tokens.Colors.Active)),
		)))
		if !tokens.ReducedMotion {
			lightRules = append(lightRules,
				css.Keyframes("run-monitor-current-stage",
					css.At("0%", css.OpacityNum(css.Num(1))),
					css.At("50%", css.OpacityNum(css.Num(0.32))),
					css.At("100%", css.OpacityNum(css.Num(1))),
				),
				css.Animation(css.Ms(1600), css.EaseInOut),
				css.Raw("animation-iteration-count", "infinite"),
			)
		}
	}

	elapsed := ""
	if stage.ElapsedMeasured && stage.Elapsed > 0 {
		elapsed = stage.Elapsed.String()
	}
	return html.Div(html.Props{
		Title: stageChipLabel(stage),
		Data: map[string]string{
			"component": "run-monitor-stage",
			"state":     stageStateLabel(stage.State),
			"current":   fmt.Sprintf("%t", stage.Current),
		},
		Class: css.New(
			u.Flex, u.ItemsCenter,
			css.Gap(css.Px(tokens.Spacing.SM)),
			css.MinWidth(css.Zero),
			css.Padding(css.RawLength("4px 8px")),
			css.Bg(css.Hex(string(background))),
			css.Border(css.Px(tokens.Geometry.BorderWidth), css.Hex(string(border))),
			css.Rounded(css.Px(tokens.Geometry.RadiusSmall)),
		).String(),
	},
		html.Span(html.Props{
			Aria:  map[string]string{"hidden": "true"},
			Data:  map[string]string{"component": "run-monitor-stage-light"},
			Class: css.New(lightRules...).String(),
		}),
		html.Span(html.Props{
			Class: css.New(
				css.W(css.Px(24)), css.FlexShrink(css.Num(0)),
				css.Font(css.FontStack(tokens.Fonts.Code)),
				css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
				css.TextColor(css.Hex(string(tokens.Colors.TextMuted))),
			).String(),
			Text: fmt.Sprintf("%02d", int(stage.Number)),
		}),
		html.Span(html.Props{
			Class: css.New(
				u.Flex, u.ItemsCenter, u.JustifyBetween, u.FlexWrap.Wrap,
				css.Gap(css.Px(tokens.Spacing.XS)),
				css.FlexGrow(css.Num(1)), css.MinWidth(css.Zero),
			).String(),
		},
			html.Span(html.Props{
				Class: css.New(
					css.Font(css.FontStack(tokens.Fonts.Code)),
					css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
					css.TextColor(css.Hex(string(tokens.Colors.TextPrimary))),
					css.OverflowWrap.Anywhere,
				).String(),
				Text: stage.Name,
			}),
			html.Span(html.Props{
				Class: css.New(
					u.InlineFlex, u.ItemsCenter, u.FlexWrap.Wrap, u.JustifyEnd,
					css.Gap(css.Px(tokens.Spacing.XS)), css.MinWidth(css.Zero),
					css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
					css.FontWeight.Medium,
					css.TextColor(css.Hex(string(stateColor))),
				).String(),
			},
				currentStageMarker(tokens, stage.Current),
				html.Span(html.Props{
					Title: "Status: " + stateLabel,
					Aria:  map[string]string{"label": "Status: " + stateLabel},
					Data: map[string]string{
						"component": "run-monitor-stage-status",
						"state":     stageStateLabel(stage.State),
					},
					Class: css.New(
						u.InlineFlex, u.ItemsCenter, u.JustifyCenter,
						css.W(css.Px(18)), css.H(css.Px(18)), css.FlexShrink(css.Num(0)),
						css.FontSize(css.Px(tokens.Typography.Body.Size)),
						css.FontWeight.Bold,
						css.Raw("cursor", "help"),
					).String(),
					Text: presentation.Icon,
				}),
				elapsedText(tokens, elapsed),
				stageEvidenceText(tokens, stage.History),
				stageEnvelopeText(tokens, stage.Evidence),
				stageDisclosureText(tokens, stage.Disclosure),
			),
		),
	)
}

func stageEvidenceText(tokens design.Tokens, history StageHistory) ui.Node {
	if history.Visits == 0 {
		return nil
	}
	parts := []string{
		fmt.Sprintf("visits %d", history.Visits),
		fmt.Sprintf("loops %d", max(history.Visits-1, 0)),
		fmt.Sprintf("rejected %d", history.Failed),
	}
	if history.Satisfied > 0 {
		parts = append(parts, fmt.Sprintf("passed %d", history.Satisfied))
	}
	if history.Blocked > 0 {
		parts = append(parts, fmt.Sprintf("blocked %d", history.Blocked))
	}
	if history.Skipped > 0 {
		parts = append(parts, fmt.Sprintf("skipped %d", history.Skipped))
	}
	if history.NotImplemented > 0 {
		parts = append(parts, fmt.Sprintf("not implemented %d", history.NotImplemented))
	}
	if history.ElapsedMeasured {
		parts = append(parts, "total "+compactDuration(history.Elapsed))
	}
	if history.Cost.Calls > 0 {
		parts = append(parts, formatCost(history.Cost))
	}
	return html.Span(html.Props{
		Data: map[string]string{"component": "run-monitor-stage-history"},
		Class: css.New(
			css.TextColor(css.Hex(string(tokens.Colors.TextMuted))),
			css.Font(css.FontStack(tokens.Fonts.Code)),
			css.FontWeight.Normal,
		).String(),
		Text: "· " + strings.Join(parts, " · "),
	})
}

func compactDuration(value time.Duration) string {
	if value < 0 {
		value = 0
	}
	return value.Round(time.Millisecond).String()
}

func formatCost(cost CostSummary) string {
	parts := make([]string, 0, 2)
	if cost.Known && cost.Denominator > 0 && cost.Currency != "" {
		denominator := new(big.Int).Mul(big.NewInt(cost.Denominator), big.NewInt(100))
		major := new(big.Rat).SetFrac(big.NewInt(cost.Numerator), denominator)
		decimal := strings.TrimRight(strings.TrimRight(major.FloatString(6), "0"), ".")
		if decimal == "" {
			decimal = "0"
		}
		if cost.Numerator != 0 && decimal == "0" {
			decimal = "<0.000001"
		}
		known := cost.Currency + " " + decimal
		if cost.UnknownCalls > 0 {
			known += " known"
		}
		parts = append(parts, known)
	}
	if cost.UnknownCalls > 0 {
		parts = append(parts, fmt.Sprintf("%d unpriced", cost.UnknownCalls))
	}
	if len(parts) == 0 {
		return "cost unavailable"
	}
	return strings.Join(parts, " + ")
}

func countedLabel(count int, singular, plural string) string {
	label := plural
	if count == 1 {
		label = singular
	}
	return fmt.Sprintf("%d %s", count, label)
}

// currentStageMarker names the spine's frontier in words on the one row that
// has it. Everything else distinguishing the current stage -- accent border,
// accent light, pulse -- is colour or motion, and the pulse is removed for
// reduced-motion users, so without this label that setting leaves the
// frontier of a 65-stage flow encoded in colour alone.
//
// It is aria-hidden deliberately: the status glyph beside it already carries
// "current" inside its accessible name, and announcing the word twice on one
// row is a regression for a screen-reader user, not an improvement. This
// element exists to close the *visible* gap.
func currentStageMarker(tokens design.Tokens, current bool) ui.Node {
	if !current {
		return nil
	}
	return html.Span(html.Props{
		Aria: map[string]string{"hidden": "true"},
		Data: map[string]string{"component": "run-monitor-stage-current"},
		Class: css.New(
			css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
			css.FontWeight.Medium,
			css.TextColor(css.Hex(string(tokens.Colors.Active))),
			css.Raw("text-transform", "uppercase"),
			css.Raw("letter-spacing", "0.06em"),
			css.FlexShrink(css.Num(0)),
		).String(),
		Text: "current",
	})
}

func elapsedText(tokens design.Tokens, elapsed string) ui.Node {
	if elapsed == "" {
		return nil
	}
	return html.Span(html.Props{
		Class: css.New(css.TextColor(css.Hex(string(tokens.Colors.TextMuted)))).String(),
		Text:  "· " + elapsed,
	})
}

// transitionsLog renders the movement log newest-first inside a bounded,
// self-scrolling code-font panel -- the same shape the telemetry settings
// log uses, for the same reason: an append-only list rendered flat ran the
// page to thousands of pixels and buried everything under it. Role log with
// aria-live polite so screen readers hear movements as they land without
// the whole history being re-read.
func transitionsLog(props Props) ui.Node {
	tokens := props.Mode.Tokens()
	rows := make([]ui.Node, 0, len(props.Monitor.Transitions))
	for i := len(props.Monitor.Transitions) - 1; i >= 0; i-- {
		rows = append(rows, html.Div(html.Props{
			Class: css.New(
				u.Flex, css.Gap(css.Px(tokens.Spacing.SM)),
				css.PaddingY(css.Px(2)),
				css.WhiteSpace.NoWrap,
			).String(),
		},
			html.Span(html.Props{
				Class: css.New(
					css.FlexShrink(css.Num(0)),
					css.TextColor(css.Hex(string(tokens.Colors.TextMuted))),
				).String(),
				Text: stamp(props.Monitor.Transitions[i].At),
			}),
			html.Span(html.Props{
				Class: css.New(
					css.TextColor(css.Hex(string(tokens.Colors.TextPrimary))),
				).String(),
				Text: transitionText(props.Monitor.Transitions[i]),
			}),
		))
	}
	log := html.Div(html.Props{}, rows...)
	if len(rows) == 0 {
		log = html.P(html.Props{
			Class: css.New(
				css.Margin(css.Zero),
				css.TextColor(css.Hex(string(tokens.Colors.TextMuted))),
				css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
			).String(),
			Text: "No movements recorded yet this session.",
		})
	}
	return html.Div(html.Props{
		Role: "log",
		Aria: map[string]string{"label": "Run transitions"},
		Data: map[string]string{"component": "run-monitor-transitions"},
		Class: css.New(
			css.MaxHeight(css.Px(220)), css.OverflowY.Auto, css.OverflowX.Auto,
			css.Padding(css.RawLength("6px 8px")),
			css.Bg(css.Hex(string(tokens.Colors.Surface1))),
			css.Border(css.Px(1), css.Hex(string(tokens.Colors.BorderSubtle))),
			css.Rounded(css.Px(tokens.Geometry.ControlRadius)),
			css.Font(css.FontStack(tokens.Fonts.Code)),
			css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
			css.LineHeightLen(css.Px(tokens.Typography.Metadata.LineHeight)),
		).String(),
	},
		html.P(html.Props{
			Class: css.New(
				css.Margin(css.Zero),
				css.FontWeight.Semibold,
				css.TextColor(css.Hex(string(tokens.Colors.TextSecondary))),
			).String(),
			Text: "Transitions",
		}),
		log,
	)
}

// runContextSection promotes the newer rung databases' self-description into
// the primary review flow. A compact identity/configuration line stays visible
// while the full key/value record remains available in a native disclosure.
func runContextSection(props Props) ui.Node {
	tokens := props.Mode.Tokens()
	metadata := props.Monitor.Metadata
	if len(metadata) == 0 {
		return preMigrationMetadataSection(props)
	}
	children := []ui.Node{
		html.P(html.Props{
			Class: css.New(
				css.Margin(css.Zero), css.FontWeight.Semibold,
				css.TextColor(css.Hex(string(tokens.Colors.TextSecondary))),
			).String(),
			Text: "Run context",
		}),
	}
	if len(metadata) == 0 {
		children = append(children, html.P(html.Props{
			Class: css.New(
				css.Margin(css.Zero),
				css.TextColor(css.Hex(string(tokens.Colors.TextMuted))),
			).String(),
			Text: "This run recorded no metadata â€” its database predates migration 103.",
		}))
	} else {
		children = append(children,
			metadataHeadline(props),
			html.Details(html.Props{
				Data: map[string]string{
					"component": "run-monitor-metadata-details", "default-state": "collapsed",
				},
				Class: css.New(
					css.Bg(css.Hex(string(tokens.Colors.Surface2))),
					css.Border(css.Px(tokens.Geometry.BorderWidth), css.Hex(string(tokens.Colors.BorderSubtle))),
					css.Rounded(css.Px(tokens.Geometry.RadiusSmall)),
				).String(),
			},
				html.Summary(html.Props{
					Class: css.New(
						css.Padding(css.RawLength("6px 8px")), css.FontWeight.Semibold,
						css.TextColor(css.Hex(string(tokens.Colors.TextSecondary))),
					).String(),
					Text: fmt.Sprintf("All recorded metadata (%d facts)", len(metadata)),
				}),
				html.Div(html.Props{
					Class: css.New(
						css.MaxHeight(css.Px(360)), css.OverflowY.Auto,
						css.Padding(css.RawLength("2px 8px 8px")),
					).String(),
				}, metadataGroupNodes(props)...),
			),
		)
	}
	return html.Div(html.Props{
		Role: "region",
		Aria: map[string]string{"label": "Run context"},
		Data: map[string]string{"component": "run-monitor-metadata"},
		Class: css.New(
			u.Flex, u.FlexCol, css.Gap(css.Px(tokens.Spacing.SM)),
			css.Padding(css.Px(tokens.Spacing.SM)),
			css.Bg(css.Hex(string(tokens.Colors.Surface1))),
			css.Border(css.Px(tokens.Geometry.BorderWidth), css.Hex(string(tokens.Colors.BorderSubtle))),
			css.Rounded(css.Px(tokens.Geometry.ControlRadius)),
			css.Font(css.FontStack(tokens.Fonts.Code)),
			css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
			css.LineHeightLen(css.Px(tokens.Typography.Metadata.LineHeight)),
		).String(),
	}, children...)
}

func metadataHeadline(props Props) ui.Node {
	tokens := props.Mode.Tokens()
	byKey := make(map[string]string, len(props.Monitor.Metadata))
	for _, fact := range props.Monitor.Metadata {
		byKey[fact.Key] = metadataValue(fact.Value)
	}
	name := byKey["friendly_name"]
	if name == "" {
		name = "Recorded run"
	}
	badges := make([]ui.Node, 0, 7)
	for _, key := range []string{
		"ladder_ticket", "launched_at_utc", "model_transport", "refinement_mode",
		"planner_stage_audit", "harness_git_revision", "operator_name",
	} {
		if value := byKey[key]; value != "" {
			badges = append(badges, primitives.Badge(primitives.BadgeProps{
				Label:  metadataLabel(key) + ": " + value,
				Status: design.StatusNeutral,
				Mode:   props.Mode,
			}))
		}
	}
	return html.Div(html.Props{
		Class: css.New(u.Flex, u.FlexCol, css.Gap(css.Px(tokens.Spacing.XS))).String(),
	},
		html.Strong(html.Props{
			Class: css.New(css.TextColor(css.Hex(string(tokens.Colors.TextPrimary)))).String(),
			Text:  name,
		}),
		html.Div(html.Props{
			Class: css.New(u.Flex, u.FlexWrap.Wrap, css.Gap(css.Px(tokens.Spacing.XS))).String(),
		}, badges...),
	)
}

func metadataGroupNodes(props Props) []ui.Node {
	tokens := props.Mode.Tokens()
	order := []string{"Identity", "Execution", "Operator", "Specification", "Additional"}
	grouped := make(map[string][]MetadataFact, len(order))
	for _, fact := range props.Monitor.Metadata {
		name := metadataGroupName(fact.Key)
		grouped[name] = append(grouped[name], fact)
	}
	nodes := make([]ui.Node, 0, len(order))
	for _, name := range order {
		facts := grouped[name]
		if len(facts) == 0 {
			continue
		}
		rows := make([]ui.Node, 0, len(facts))
		for _, fact := range facts {
			rows = append(rows, metadataRow(tokens, fact))
		}
		nodes = append(nodes, html.Section(html.Props{
			Aria: map[string]string{"label": name + " metadata"},
			Data: map[string]string{
				"component": "run-monitor-metadata-group", "group": strings.ToLower(name),
			},
			Class: css.New(css.PaddingY(css.Px(tokens.Spacing.XS))).String(),
		},
			html.H3(html.Props{
				Class: css.New(
					css.Margin(css.RawLength("0 0 4px")),
					css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
					css.TextColor(css.Hex(string(tokens.Colors.TextSecondary))),
				).String(),
				Text: name,
			}),
			html.Div(html.Props{}, rows...),
		))
	}
	return nodes
}

func metadataRow(tokens design.Tokens, fact MetadataFact) ui.Node {
	return html.Div(html.Props{
		Class: css.New(
			u.Flex, u.FlexWrap.Wrap, css.Gap(css.Px(tokens.Spacing.SM)),
			css.PaddingY(css.Px(2)),
		).String(),
	},
		html.Span(html.Props{
			Class: css.New(
				css.FlexShrink(css.Num(0)), css.MinWidth(css.Px(170)),
				css.TextColor(css.Hex(string(tokens.Colors.TextMuted))),
			).String(),
			Text: metadataLabel(fact.Key),
		}),
		html.Span(html.Props{
			Class: css.New(
				css.TextColor(css.Hex(string(tokens.Colors.TextPrimary))),
				css.OverflowWrap.Anywhere, css.WhiteSpace.PreWrap,
				css.MinWidth(css.Zero), css.FlexGrow(css.Num(1)),
			).String(),
			Text: metadataValue(fact.Value),
		}),
	)
}

func metadataValue(value string) string {
	if strings.TrimSpace(value) == "" {
		return "(unset)"
	}
	return value
}

func metadataLabel(key string) string {
	switch key {
	case "launched_at_utc":
		return "Launched at UTC"
	case "harness_git_branch":
		return "Harness Git branch"
	case "harness_git_revision":
		return "Harness Git revision"
	}
	words := strings.ReplaceAll(strings.TrimSpace(key), "_", " ")
	if words == "" {
		return "Unknown fact"
	}
	runes := []rune(words)
	return strings.ToUpper(string(runes[0])) + string(runes[1:])
}

func metadataGroupName(key string) string {
	switch key {
	case "friendly_name", "ladder_ticket", "launched_at_utc", "harness_git_branch", "harness_git_revision":
		return "Identity"
	case "ladder_mode", "model_transport", "planner_stage_audit", "planning_frontier_import", "planning_wall_clock", "refinement_mode":
		return "Execution"
	case "host", "operator_email", "operator_name":
		return "Operator"
	case "expected_transcript", "requirement_prompt":
		return "Specification"
	default:
		return "Additional"
	}
}

// metadataSection renders the run's self-description: what was asked for,
// who asked, on which harness revision, under which launch configuration.
//
// It sits at the bottom rather than the top on purpose. A person opens this
// page to see where the run IS; the facts here answer "which run am I even
// looking at", which matters when reviewing a retained root days later and
// is noise while watching one move.
//
// A run whose database predates migration 103 records none of this, and that
// says so in words. An absent section would be indistinguishable from a page
// that had not finished loading — the same "skipped looks like done" failure
// the ledger beside it exists to prevent.
func preMigrationMetadataSection(props Props) ui.Node {
	tokens := props.Mode.Tokens()
	rows := make([]ui.Node, 0, len(props.Monitor.Metadata))
	for _, fact := range props.Monitor.Metadata {
		value := fact.Value
		if strings.TrimSpace(value) == "" {
			// The producer stores an unset launch variable as an empty
			// string. Rendering nothing would read as a missing key rather
			// than a key whose value was never set, so the distinction is
			// kept visible.
			value = "(unset)"
		}
		rows = append(rows, html.Div(html.Props{
			Class: css.New(
				u.Flex, css.Gap(css.Px(tokens.Spacing.SM)),
				css.PaddingY(css.Px(2)),
			).String(),
		},
			html.Span(html.Props{
				Class: css.New(
					css.FlexShrink(css.Num(0)),
					css.MinWidth(css.Px(190)),
					css.TextColor(css.Hex(string(tokens.Colors.TextMuted))),
				).String(),
				Text: fact.Key,
			}),
			html.Span(html.Props{
				Class: css.New(
					// A requirement prompt is a paragraph, not a token: it
					// must wrap and break rather than force the panel to
					// scroll sideways.
					css.TextColor(css.Hex(string(tokens.Colors.TextPrimary))),
					css.OverflowWrap.Anywhere,
					css.WhiteSpace.PreWrap,
				).String(),
				Text: value,
			}),
		))
	}
	body := html.Div(html.Props{}, rows...)
	if len(rows) == 0 {
		body = html.P(html.Props{
			Class: css.New(
				css.Margin(css.Zero),
				css.TextColor(css.Hex(string(tokens.Colors.TextMuted))),
				css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
			).String(),
			Text: "This run recorded no metadata — its database predates migration 103.",
		})
	}
	return html.Div(html.Props{
		Role: "region",
		Aria: map[string]string{"label": "Run context"},
		Data: map[string]string{"component": "run-monitor-metadata"},
		Class: css.New(
			css.MaxHeight(css.Px(260)), css.OverflowY.Auto,
			css.Padding(css.RawLength("6px 8px")),
			css.Bg(css.Hex(string(tokens.Colors.Surface1))),
			css.Border(css.Px(1), css.Hex(string(tokens.Colors.BorderSubtle))),
			css.Rounded(css.Px(tokens.Geometry.ControlRadius)),
			css.Font(css.FontStack(tokens.Fonts.Code)),
			css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
			css.LineHeightLen(css.Px(tokens.Typography.Metadata.LineHeight)),
		).String(),
	},
		html.P(html.Props{
			Class: css.New(
				css.Margin(css.Zero),
				css.FontWeight.Semibold,
				css.TextColor(css.Hex(string(tokens.Colors.TextSecondary))),
			).String(),
			Text: "Run context",
		}),
		body,
	)
}

// unphasedNote reports stages this binary's flow cannot place. Dropping
// them would repeat exactly the invisibility this product exists to prevent.
func unphasedNote(props Props, stages []StageView) ui.Node {
	names := make([]string, 0, len(stages))
	for _, stage := range stages {
		names = append(names, fmt.Sprintf("%d %s", stage.Number, stage.Name))
	}
	return html.Div(html.Props{Data: map[string]string{"component": "run-monitor-unphased"}},
		primitives.InlineAlert(primitives.InlineAlertProps{
			Tone:    design.StatusWarning,
			Title:   "Stages outside every known phase:",
			Message: strings.Join(names, ", ") + ". This ledger was written by a different flow revision than this build declares.",
		}),
	)
}

func retryRow(props Props) ui.Node {
	return html.Div(html.Props{
		Class: css.New(u.Flex, u.JustifyEnd).String(),
	},
		primitives.Button(primitives.ButtonProps{
			Label:    "Retry the run monitor",
			Mode:     props.Mode,
			Disabled: props.OnRetry == nil,
			OnClick:  props.OnRetry,
		}),
	)
}

// ---- vocabulary helpers ----

func stateOrReady(state LoadState) LoadState {
	if state == "" {
		return Ready
	}
	return state
}

// loadingText prefers the caller's specific note and falls back to the
// generic sentence, so a caller that knows nothing more still renders a
// complete state rather than an empty paragraph.
func loadingText(note string) string {
	if trimmed := strings.TrimSpace(note); trimmed != "" {
		return trimmed
	}
	return "Loading the flow ledger…"
}

func alertBody(message string) string {
	if strings.TrimSpace(message) == "" {
		return "Existing data was not changed."
	}
	return message
}

func colorTextMuted(mode primitives.Mode) string {
	return string(mode.Tokens().Colors.TextMuted)
}

// phaseTitle names the phase and its reach: how many of the phase's stages
// any attempt has recorded, so the heading itself answers "did we get here".
func phaseTitle(group SpineGroup) string {
	return fmt.Sprintf("%s — %d of %d reached", phaseDisplay(group.Phase), len(group.Stages)-group.Unrecorded, len(group.Stages))
}

func phaseDisplay(phase pipeline.Phase) string {
	switch phase {
	case pipeline.PhaseSpecification:
		return "Specification"
	case pipeline.PhaseAtoms:
		return "Atoms"
	case pipeline.PhaseMolecules:
		return "Molecules"
	case pipeline.PhaseControlFlow:
		return "Control flow"
	case pipeline.PhaseProgram:
		return "Program"
	case pipeline.PhaseVerification:
		return "Verification depth"
	case pipeline.PhaseDelivery:
		return "Delivery"
	default:
		return string(phase)
	}
}

// rollupText summarizes one phase's recorded outcomes in one line, using
// the same four-way vocabulary as the header badges so a phase's shape can
// be skimmed without parsing its chips.
func rollupText(stages []StageView) string {
	var satisfied, failed, blocked, declined, unrecorded int
	for _, stage := range stages {
		switch stage.State {
		case pipeline.StateSatisfied:
			satisfied++
		case pipeline.StateFailed:
			failed++
		case pipeline.StateBlocked:
			blocked++
		case pipeline.StateSkipped, pipeline.StateNotImplemented:
			declined++
		case "":
			unrecorded++
		}
	}
	parts := make([]string, 0, 5)
	add := func(n int, word string) {
		if n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, word))
		}
	}
	add(satisfied, "satisfied")
	add(failed, "failed")
	add(blocked, "blocked")
	add(declined, "declined")
	add(unrecorded, "not reached")
	return strings.Join(parts, " · ")
}

func stageChipLabel(stage StageView) string {
	number := fmt.Sprintf("%02d", int(stage.Number))
	label := number + " " + stage.Name + " · " + stageStateLabel(stage.State)
	if !stage.ElapsedMeasured || stage.Elapsed <= 0 {
		return label
	}
	return label + " · " + stage.Elapsed.String()
}

func stageStateLabel(state pipeline.State) string {
	switch state {
	case pipeline.StateSatisfied:
		return "satisfied"
	case pipeline.StateFailed:
		return "failed"
	case pipeline.StateBlocked:
		return "blocked"
	case pipeline.StateSkipped:
		return "skipped"
	case pipeline.StateNotImplemented:
		return "not implemented"
	case "":
		return "not reached"
	default:
		return string(state)
	}
}

// stageStatus maps a pipeline outcome onto the design system's closed status
// set, using the same mapping the pipeline ledger established so one outcome
// never renders two colors on two screens. An empty state means the current
// attempt has not reached the stage, which is pending -- not neutral, and
// never success.
func stageStatus(state pipeline.State) design.Status {
	switch state {
	case pipeline.StateSatisfied:
		return design.StatusSuccess
	case pipeline.StateFailed:
		return design.StatusFailure
	case pipeline.StateBlocked:
		return design.StatusBlocked
	case pipeline.StateSkipped:
		return design.StatusWarning
	case pipeline.StateNotImplemented:
		return design.StatusPending
	case "":
		return design.StatusPending
	default:
		return design.StatusNeutral
	}
}

func transitionText(t Transition) string {
	switch t.Kind {
	case TransitionAttemptDeath:
		gate := t.Gate
		if gate == "" {
			gate = "(no gate)"
		}
		return fmt.Sprintf("attempt %d stopped at %s / gate %s: %s", t.Attempt, t.Phase, gate, t.Cause)
	case TransitionTaskState:
		return fmt.Sprintf("task state %s -> %s", t.FromTo[0], t.FromTo[1])
	case TransitionRung:
		return "rung " + rungTransitionSentence(t.Rung)
	default:
		return ""
	}
}

func stamp(at time.Time) string {
	if at.IsZero() {
		return "--:--:--"
	}
	return at.UTC().Format("15:04:05")
}
