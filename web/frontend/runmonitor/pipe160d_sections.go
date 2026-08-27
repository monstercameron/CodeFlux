package runmonitor

import (
	"fmt"
	"strings"

	"codeflux.dev/codeflux/web/frontend/design"
	"codeflux.dev/codeflux/web/frontend/primitives"
	"github.com/monstercameron/GoWebComponents/v5/css"
	"github.com/monstercameron/GoWebComponents/v5/css/u"
	"github.com/monstercameron/GoWebComponents/v5/html"
	"github.com/monstercameron/GoWebComponents/v5/ui"
)

// PIPE-160d. Four structures the campaign made durable and the monitor could
// not see, rendered as one band beneath the run context.
//
// Each obeys the same two rules. First, an unread structure renders nothing
// rather than rendering zero: "0 undischarged" for a watch that has not
// looked yet is a false all-clear, and a false all-clear about unproven gates
// is the exact failure this ticket opens with. Second, none of them carries
// content -- an obligation's detail, a rejection's text, and an output's bytes
// all stay in the database behind a ref, because this surface repaints every
// 750ms and unbounded prose on that path is a different bug.

// campaignStructuresSection is the band itself. It renders only the
// structures that have been read, and disappears entirely when none have.
func campaignStructuresSection(props Props) ui.Node {
	tokens := props.Mode.Tokens()
	panels := make([]ui.Node, 0, 3)
	if node := obligationsPanel(props); node != nil {
		panels = append(panels, node)
	}
	if node := planningRejectionsPanel(props); node != nil {
		panels = append(panels, node)
	}
	if node := virtualOutputsPanel(props); node != nil {
		panels = append(panels, node)
	}
	if len(panels) == 0 {
		return nil
	}
	return html.Div(html.Props{
		Aria: map[string]string{"label": "Run structures"},
		Data: map[string]string{"component": "run-monitor-structures"},
		Class: css.New(
			u.Flex, u.FlexCol, css.Gap(css.Px(tokens.Spacing.SM)),
		).String(),
	}, panels...)
}

// obligationsPanel is the headline of this ticket.
//
// A gate-failure obligation is the run recording that a gate accepted
// something it could not prove. Rung 6 finished with eighteen of them
// outstanding and nothing said so until somebody read the run report
// afterwards -- by which point the attempts that could have discharged them
// were spent. The backlog belongs on screen while there is still an attempt
// left.
//
// The count is rendered in words as well as tone: "18 undischarged" reads the
// same in a screenshot, in high contrast, and to a screen reader, and the
// repository forbids conveying status by colour alone.
func obligationsPanel(props Props) ui.Node {
	ledger := props.Monitor.Obligations
	if !ledger.Read {
		return nil
	}
	tokens := props.Mode.Tokens()
	outstanding := ledger.Undischarged()
	tone := design.StatusSuccess
	if outstanding > 0 {
		tone = design.StatusWarning
	}
	summary := fmt.Sprintf("%s raised · %s discharged · %s undischarged",
		countOf(ledger.Raised), countOf(ledger.Discharged), countOf(outstanding))

	children := []ui.Node{
		html.Div(html.Props{
			Class: css.New(
				u.Flex, u.ItemsCenter, u.FlexWrap.Wrap,
				css.Gap(css.Px(tokens.Spacing.XS)),
			).String(),
		},
			html.Strong(html.Props{
				Class: css.New(css.TextColor(css.Hex(string(tokens.Colors.TextPrimary)))).String(),
				Text:  "Gate obligations",
			}),
			primitives.Badge(primitives.BadgeProps{
				Label: summary, Status: tone, Mode: props.Mode,
			}),
		),
	}
	if outstanding == 0 && ledger.Raised == 0 {
		children = append(children, mutedLine(tokens,
			"This run has raised no gate obligations."))
	}
	if len(ledger.Outstanding) > 0 {
		rows := make([]ui.Node, 0, len(ledger.Outstanding))
		for _, obligation := range ledger.Outstanding {
			rows = append(rows, obligationRow(props, obligation))
		}
		children = append(children, html.Ul(html.Props{
			Data: map[string]string{"component": "run-monitor-obligation-list"},
			Class: css.New(
				u.Flex, u.FlexCol, css.Gap(css.Px(tokens.Spacing.XS)),
				css.Margin(css.Zero), css.Raw("padding-left", "0"),
				css.Raw("list-style", "none"),
			).String(),
		}, rows...))
	} else if outstanding > 0 {
		// The counts and the listing come from two queries, and the listing
		// is bounded. Saying so is better than implying the backlog is empty.
		children = append(children, mutedLine(tokens,
			"The outstanding obligations were counted but not listed."))
	}
	return panelShell(props, "run-monitor-obligations", "Gate obligations", children)
}

func obligationRow(props Props, obligation ObligationView) ui.Node {
	tokens := props.Mode.Tokens()
	parts := make([]string, 0, 4)
	if obligation.Identity != "" {
		parts = append(parts, obligation.Identity)
	}
	if obligation.Stage > 0 {
		parts = append(parts, fmt.Sprintf("stage %02d", int(obligation.Stage)))
	}
	if obligation.Attempt > 0 {
		parts = append(parts, fmt.Sprintf("attempt %d", obligation.Attempt))
	}
	if obligation.Cause != "" {
		parts = append(parts, obligation.Cause)
	}
	line := strings.Join(parts, " · ")
	if obligation.Ref != "" {
		line += "  " + obligation.Ref
	}
	return html.Li(html.Props{
		Data: map[string]string{"component": "run-monitor-obligation"},
		Class: css.New(
			css.Font(css.FontStack(tokens.Fonts.Code)),
			css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
			css.TextColor(css.Hex(string(tokens.Colors.TextSecondary))),
			css.OverflowWrap.Anywhere,
		).String(),
		Text: line,
	})
}

// planningRejectionsPanel surfaces the identical-rejection breaker's counts.
//
// The breaker normalizes each rejection report by removing digits -- attempt
// counters are the only part of an unchanged rejection that changes -- and
// trips when the same normalized text repeats. That count is the difference
// between a planner failing in varied ways and a planner stuck saying one
// thing, and only the second is worth interrupting.
//
// The rejection text itself is deliberately absent from this panel and from
// the type behind it.
func planningRejectionsPanel(props Props) ui.Node {
	streak := props.Monitor.Planning
	if !streak.Read {
		return nil
	}
	tokens := props.Mode.Tokens()
	if streak.Rejections == 0 {
		return panelShell(props, "run-monitor-planning-rejections", "Planning rejections",
			[]ui.Node{mutedLine(tokens, "No planning turn has been rejected in this run.")})
	}
	tone := design.StatusNeutral
	if streak.Repeating() {
		tone = design.StatusWarning
	}
	noun := "rejections"
	if streak.Rejections == 1 {
		noun = "rejection"
	}
	summary := fmt.Sprintf("%d %s · %d identical in a row · %d distinct",
		streak.Rejections, noun, streak.Streak, streak.Distinct)
	children := []ui.Node{
		html.Div(html.Props{
			Class: css.New(
				u.Flex, u.ItemsCenter, u.FlexWrap.Wrap,
				css.Gap(css.Px(tokens.Spacing.XS)),
			).String(),
		},
			html.Strong(html.Props{
				Class: css.New(css.TextColor(css.Hex(string(tokens.Colors.TextPrimary)))).String(),
				Text:  "Planning rejections",
			}),
			primitives.Badge(primitives.BadgeProps{
				Label: summary, Status: tone, Mode: props.Mode,
			}),
		),
	}
	if streak.Repeating() {
		children = append(children, mutedLine(tokens,
			"The planner is repeating one rejection. The identical-rejection "+
				"breaker counts toward escalation from here."))
	}
	return panelShell(props, "run-monitor-planning-rejections", "Planning rejections", children)
}

// virtualOutputsPanel lists what the run produced as rows rather than files.
//
// PIPE-169's premise is that generated content stays a row until somebody
// asks for it, so this panel lists and offers; it never writes. The
// materialize control is present for every listed output and is inert unless
// the host supplied a handler, because a button that silently does nothing is
// worse than one that says it cannot.
func virtualOutputsPanel(props Props) ui.Node {
	if !props.Monitor.VirtualOutputsRead {
		return nil
	}
	tokens := props.Mode.Tokens()
	outputs := props.Monitor.VirtualOutputs
	if len(outputs) == 0 {
		return panelShell(props, "run-monitor-virtual-outputs", "Virtual outputs",
			[]ui.Node{mutedLine(tokens, "This run has produced no virtual outputs.")})
	}
	rows := make([]ui.Node, 0, len(outputs)+1)
	rows = append(rows, html.Div(html.Props{
		Class: css.New(
			u.Flex, u.ItemsCenter, css.Gap(css.Px(tokens.Spacing.XS)),
		).String(),
	},
		html.Strong(html.Props{
			Class: css.New(css.TextColor(css.Hex(string(tokens.Colors.TextPrimary)))).String(),
			Text:  "Virtual outputs",
		}),
		primitives.Badge(primitives.BadgeProps{
			Label:  fmt.Sprintf("%d listed · 0 written unless asked", len(outputs)),
			Status: design.StatusNeutral,
			Mode:   props.Mode,
		}),
	))
	for _, output := range outputs {
		rows = append(rows, virtualOutputRow(props, output))
	}
	return panelShell(props, "run-monitor-virtual-outputs", "Virtual outputs", rows)
}

func virtualOutputRow(props Props, output VirtualOutputView) ui.Node {
	tokens := props.Mode.Tokens()
	facts := []string{output.Name}
	if output.Kind != "" {
		facts = append(facts, output.Kind)
	}
	facts = append(facts, humanBytes(output.SizeBytes))
	if output.Materialized {
		written := "written"
		if output.MaterializedPath != "" {
			written += " to " + output.MaterializedPath
		}
		facts = append(facts, written)
	}
	return html.Div(html.Props{
		Data: map[string]string{
			"component": "run-monitor-virtual-output",
			"ref":       output.Ref,
		},
		Class: css.New(
			u.Flex, u.ItemsCenter, u.JustifyBetween, u.FlexWrap.Wrap,
			css.Gap(css.Px(tokens.Spacing.XS)),
			css.MinWidth(css.Zero),
		).String(),
	},
		html.Span(html.Props{
			Class: css.New(
				css.Font(css.FontStack(tokens.Fonts.Code)),
				css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
				css.TextColor(css.Hex(string(tokens.Colors.TextSecondary))),
				css.OverflowWrap.Anywhere, css.MinWidth(css.Zero),
			).String(),
			Text: strings.Join(facts, " · "),
		}),
		materializeControl(props, output),
	)
}

// materializeControl is the one explicit action on this surface.
//
// Disabled is the honest default. This view is rendered by a watcher holding
// a read-only connection, and materialization writes a file; a host that has
// not supplied a handler cannot perform it, and a control that looks live and
// is not teaches a reader to distrust the whole panel.
func materializeControl(props Props, output VirtualOutputView) ui.Node {
	tokens := props.Mode.Tokens()
	enabled := props.OnMaterialize != nil && !output.Materialized
	label := "Materialize"
	title := "Write this output to a file. Nothing is written until you ask."
	switch {
	case output.Materialized:
		label = "Materialized"
		title = "This output has already been written to a file."
	case props.OnMaterialize == nil:
		title = "Materializing is unavailable from this view: it holds a read-only connection."
	}
	colour := tokens.Colors.TextMuted
	if enabled {
		colour = tokens.Colors.Active
	}
	properties := html.Props{
		Title: title,
		Aria: map[string]string{
			"label": label + " " + output.Name,
		},
		Data: map[string]string{
			"component": "run-monitor-virtual-output-materialize",
			"ref":       output.Ref,
			"enabled":   fmt.Sprintf("%t", enabled),
		},
		Class: css.New(
			css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
			css.FontWeight.Medium,
			css.TextColor(css.Hex(string(colour))),
			css.Bg(css.Hex(string(tokens.Colors.Surface1))),
			css.Border(css.Px(tokens.Geometry.BorderWidth), css.Hex(string(tokens.Colors.BorderSubtle))),
			css.Rounded(css.Px(tokens.Geometry.RadiusSmall)),
			css.Padding(css.RawLength("2px 8px")),
			css.FlexShrink(css.Num(0)),
		).String(),
		Text: label,
	}
	if !enabled {
		properties.Disabled = true
		return html.Button(properties)
	}
	ref := output.Ref
	handler := props.OnMaterialize
	properties.OnClick = ui.WrapHandler(func() { handler(ref) })
	return html.Button(properties)
}

// panelShell gives every structure the same bordered card so the band reads
// as one thing rather than three unrelated boxes.
func panelShell(props Props, component, label string, children []ui.Node) ui.Node {
	tokens := props.Mode.Tokens()
	return html.Section(html.Props{
		Aria: map[string]string{"label": label},
		Data: map[string]string{"component": component},
		Class: css.New(
			u.Flex, u.FlexCol, css.Gap(css.Px(tokens.Spacing.XS)),
			css.Bg(css.Hex(string(tokens.Colors.Surface1))),
			css.Border(css.Px(tokens.Geometry.BorderWidth), css.Hex(string(tokens.Colors.BorderSubtle))),
			css.Rounded(css.Px(tokens.Geometry.ControlRadius)),
			css.Padding(css.Px(tokens.Spacing.SM)),
		).String(),
	}, children...)
}

func mutedLine(tokens design.Tokens, text string) ui.Node {
	return html.P(html.Props{
		Class: css.New(
			css.Margin(css.Zero),
			css.FontSize(css.Px(tokens.Typography.Metadata.Size)),
			css.TextColor(css.Hex(string(tokens.Colors.TextMuted))),
		).String(),
		Text: text,
	})
}

// countOf keeps singular and plural honest in the summary badges, which are
// read as prose.
func countOf(n int) string {
	if n == 1 {
		return "1"
	}
	return fmt.Sprintf("%d", n)
}

// humanBytes renders a size a reader can judge without counting digits.
func humanBytes(size int64) string {
	switch {
	case size < 1024:
		return fmt.Sprintf("%d B", size)
	case size < 1024*1024:
		return fmt.Sprintf("%.1f KiB", float64(size)/1024)
	default:
		return fmt.Sprintf("%.1f MiB", float64(size)/(1024*1024))
	}
}

// stageEnvelopeText is the typed evidence envelope on the stage's own scan
// line: what population the stage examined, on whose authority it skipped,
// and how many of its claims are measured rather than asserted.
//
// It renders counts, not claim text. The claims are already on the row's
// title, and a 65-stage spine that inlined every claim would be a wall.
func stageEnvelopeText(tokens design.Tokens, evidence StageEvidenceView) ui.Node {
	if !evidence.Parsed {
		return nil
	}
	parts := make([]string, 0, 5)
	if evidence.PopulationPresent {
		if evidence.PopulationSubject != "" {
			parts = append(parts, evidence.PopulationSubject)
		}
		parts = append(parts, fmt.Sprintf("examined %d", evidence.PopulationExamined))
		if evidence.PopulationDerivation != "" {
			parts = append(parts, string(evidence.PopulationDerivation))
		}
	}
	if evidence.SkipAuthority != "" {
		parts = append(parts, "skipped on "+evidence.SkipAuthority)
	}
	if len(evidence.Measured) > 0 {
		parts = append(parts, fmt.Sprintf("%d measured", len(evidence.Measured)))
	}
	if len(evidence.Unmeasured) > 0 {
		parts = append(parts, fmt.Sprintf("%d unmeasured", len(evidence.Unmeasured)))
	}
	if evidence.Violations > 0 {
		noun := "vocabulary violations"
		if evidence.Violations == 1 {
			noun = "vocabulary violation"
		}
		parts = append(parts, fmt.Sprintf("%d %s", evidence.Violations, noun))
	}
	if len(parts) == 0 {
		return nil
	}
	return html.Span(html.Props{
		Data: map[string]string{"component": "run-monitor-stage-evidence"},
		Class: css.New(
			css.TextColor(css.Hex(string(tokens.Colors.TextMuted))),
			css.OverflowWrap.Anywhere, css.MinWidth(css.Zero),
		).String(),
		Text: "· " + strings.Join(parts, " · "),
	})
}

// stageDisclosureText says which per-stage records can be opened. It carries
// no rationale prose and no log bytes -- only whether there is anything
// there, and the handle to reach it with.
func stageDisclosureText(tokens design.Tokens, disclosure StageDisclosure) ui.Node {
	parts := make([]string, 0, 3)
	if disclosure.RationaleAvailable {
		rationale := "rationale"
		if disclosure.RationaleCode != "" {
			rationale += " " + disclosure.RationaleCode
		}
		if disclosure.RationaleActor != "" {
			rationale += " (" + disclosure.RationaleActor + ")"
		}
		parts = append(parts, rationale)
	}
	if disclosure.LogAvailable {
		parts = append(parts, "log")
	}
	if len(parts) == 0 {
		return nil
	}
	text := "· " + strings.Join(parts, " · ") + " available"
	if disclosure.Ref != "" {
		text += " " + disclosure.Ref
	}
	return html.Span(html.Props{
		Data: map[string]string{"component": "run-monitor-stage-disclosure"},
		Class: css.New(
			css.TextColor(css.Hex(string(tokens.Colors.TextMuted))),
			css.OverflowWrap.Anywhere, css.MinWidth(css.Zero),
		).String(),
		Text: text,
	})
}

// PIPE-160c router panel.
//
// Escalation is the most consequential thing a ladder run does and it was the
// last thing to become visible: until now the monitor could show that an
// attempt died but not that the harness had answered by moving to a stronger
// model. The panel states where the run is now, how it got there, and -- when
// the shadow router was actually consulted -- whether an independent policy
// would have made the same call.
func routerPanel(props Props) ui.Node {
	monitor := props.Monitor
	if monitor.CurrentRung == "" {
		return nil
	}
	tokens := props.Mode.Tokens()
	tone := design.StatusNeutral
	if monitor.Escalations > 0 {
		tone = design.StatusWarning
	}
	noun := "escalations"
	if monitor.Escalations == 1 {
		noun = "escalation"
	}
	children := []ui.Node{
		html.Div(html.Props{
			Class: css.New(
				u.Flex, u.ItemsCenter, u.FlexWrap.Wrap,
				css.Gap(css.Px(tokens.Spacing.XS)),
			).String(),
		},
			html.Strong(html.Props{
				Class: css.New(css.TextColor(css.Hex(string(tokens.Colors.TextPrimary)))).String(),
				Text:  "Router",
			}),
			primitives.Badge(primitives.BadgeProps{
				Label:  fmt.Sprintf("on %s", monitor.CurrentRung),
				Status: design.StatusNeutral,
				Mode:   props.Mode,
			}),
			primitives.Badge(primitives.BadgeProps{
				Label:  fmt.Sprintf("%d %s", monitor.Escalations, noun),
				Status: tone,
				Mode:   props.Mode,
			}),
		),
	}
	if latest, ok := latestRungTransition(monitor); ok {
		children = append(children, mutedLine(tokens, rungTransitionSentence(latest)))
	}
	return panelShell(props, "run-monitor-router", "Router", children)
}

// latestRungTransition finds the newest rung movement in the append-only log.
func latestRungTransition(monitor Monitor) (RungTransition, bool) {
	for i := len(monitor.Transitions) - 1; i >= 0; i-- {
		if monitor.Transitions[i].Kind == TransitionRung {
			return monitor.Transitions[i].Rung, true
		}
	}
	return RungTransition{}, false
}

// rungTransitionSentence renders one movement as prose an operator can read
// without a legend.
//
// The shadow-router clause appears only when the shadow router was actually
// consulted. Rendering an absent observation as agreement would manufacture
// evidence that the live routing policy had been independently confirmed,
// which is the kind of claim this repository forbids making from a zero value.
func rungTransitionSentence(transition RungTransition) string {
	parts := make([]string, 0, 6)
	outcome := transition.Outcome
	if outcome == "" {
		outcome = "moved"
	}
	if transition.Escalated() {
		parts = append(parts, fmt.Sprintf("%s %s to %s", outcome, transition.From, transition.To))
	} else {
		parts = append(parts, fmt.Sprintf("%s on %s", outcome, transition.From))
	}
	if transition.Gate != "" {
		parts = append(parts, "gate "+transition.Gate)
	}
	if transition.Attempt > 0 {
		parts = append(parts, fmt.Sprintf("attempt %d", transition.Attempt))
	}
	if transition.RepeatCount > 0 {
		if transition.EscalationThreshold > 0 {
			parts = append(parts, fmt.Sprintf("repeat %d of %d",
				transition.RepeatCount, transition.EscalationThreshold))
		} else {
			parts = append(parts, fmt.Sprintf("repeat %d", transition.RepeatCount))
		}
	}
	if transition.RoutingActor != "" {
		parts = append(parts, "routed by "+transition.RoutingActor)
	}
	if transition.ShadowKnown {
		if transition.ShadowAgreed {
			parts = append(parts, "shadow router agreed")
		} else if transition.ShadowRecommendation != "" {
			parts = append(parts, "shadow router disagreed, recommended "+transition.ShadowRecommendation)
		} else {
			parts = append(parts, "shadow router disagreed")
		}
	}
	sentence := strings.Join(parts, " · ")
	if transition.Ref != "" {
		sentence += "  " + transition.Ref
	}
	return sentence
}
