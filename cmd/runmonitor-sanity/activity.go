package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"codeflux.dev/codeflux/internal/events"
)

// activitySummary extracts only fields that the session event contract has
// already redacted for display. Unknown and high-volume binary event payloads
// get a structural description rather than being copied into the browser.
func activitySummary(kind, payload string) string {
	var envelope struct {
		MessageFinal *struct {
			Role         string `json:"role"`
			RedactedBody string `json:"redacted_body"`
		} `json:"message_final"`
		Tool *struct {
			CommandName     string `json:"command_name"`
			State           string `json:"state"`
			RedactedSummary string `json:"redacted_summary"`
		} `json:"tool"`
		Plan *struct {
			Revision        uint64 `json:"revision"`
			RedactedSummary string `json:"redacted_summary"`
		} `json:"plan"`
		ThreadCreated *struct {
			Title string `json:"title"`
		} `json:"thread_created"`
		AttemptDeath     *events.AttemptDeath `json:"attempt_death"`
		TaskStateChanged *struct {
			From string `json:"from"`
			To   string `json:"to"`
		} `json:"task_state_changed"`
	}
	_ = json.Unmarshal([]byte(payload), &envelope)

	var summary string
	switch kind {
	case "message-final":
		if envelope.MessageFinal != nil {
			summary = envelope.MessageFinal.Role + ": " + envelope.MessageFinal.RedactedBody
		}
	case "tool-started", "tool-completed":
		if envelope.Tool != nil {
			summary = strings.TrimSpace(envelope.Tool.CommandName + " " + envelope.Tool.State)
			if envelope.Tool.RedactedSummary != "" {
				summary += " -- " + envelope.Tool.RedactedSummary
			}
		}
	case "plan-created":
		if envelope.Plan != nil {
			summary = fmt.Sprintf("plan revision %d", envelope.Plan.Revision)
			if envelope.Plan.RedactedSummary != "" {
				summary += " -- " + envelope.Plan.RedactedSummary
			}
		}
	case "thread-created":
		if envelope.ThreadCreated != nil {
			summary = "thread created: " + envelope.ThreadCreated.Title
		}
	case "graph-patch":
		summary = "graph revision updated"
	case "graph-snapshot":
		summary = "initial graph snapshot recorded"
	case "attempt-death":
		if envelope.AttemptDeath != nil {
			death := envelope.AttemptDeath
			summary = strings.TrimSpace(fmt.Sprintf("attempt %d stopped at %s / %s: %s", death.Attempt, death.Phase, death.Gate, death.Cause))
		}
	case "task-state-changed":
		if envelope.TaskStateChanged != nil {
			summary = fmt.Sprintf("task state %s -> %s", envelope.TaskStateChanged.From, envelope.TaskStateChanged.To)
		}
	}
	if strings.TrimSpace(summary) == "" {
		summary = "event recorded"
	}
	return truncateActivitySummary(summary, 240)
}

func truncateActivitySummary(value string, maximumRunes int) string {
	value = strings.Join(strings.Fields(value), " ")
	if utf8.RuneCountInString(value) <= maximumRunes {
		return value
	}
	runes := []rune(value)
	return strings.TrimSpace(string(runes[:maximumRunes-3])) + "..."
}
