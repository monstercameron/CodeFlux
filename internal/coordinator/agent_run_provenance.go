package coordinator

// Durable run provenance (the CL-20260827-016 follow-through): the effective
// configuration and tool schema a run executes under, recorded AT RUN START.
//
// Both writers existed with no production caller -- the repository's own
// completion wiring says so out loud -- and everything downstream degraded
// around the gap: checkpoint capture failed on "get run configuration"
// before it could snapshot anything (so LatestCheckpoint has never found a
// row for an engine-driven run, which is what AUDIT-009f1/f4 pin), and every
// sealed final evidence report carried four honestly-unknown version
// bindings. Recording the two rows here is what turns that stated absence
// into real model/provider/tool/policy provenance.

import (
	"context"
	"encoding/json"
	"fmt"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/events"
	"codeflux.dev/codeflux/internal/executor"
	"codeflux.dev/codeflux/internal/storage"
)

// recordRunProvenance writes the run's configuration snapshot and tool
// schema binding. Failure is said and does not stop the run: a run without
// provenance was every run until today, the capture and report layers
// already degrade honestly around the absence (the PIPE-166 stability rule),
// and refusing to start over a provenance row would convert a missing record
// into a stuck task.
func (execution *AgentExecution) recordRunProvenance(
	ctx context.Context,
	scope agentScope,
	runID domain.RunID,
) {
	revision, err := execution.repositories.GetTaskSettingsRevision(ctx, scope.taskID)
	if err != nil {
		execution.say(ctx, scope, events.KindMessageFinal,
			"This run's configuration provenance was not recorded: "+err.Error())
		return
	}
	effective, err := json.Marshal(execution.settings)
	if err != nil {
		execution.say(ctx, scope, events.KindMessageFinal,
			"This run's configuration provenance was not recorded: "+err.Error())
		return
	}
	sources := fmt.Sprintf(
		`{"settings_revision":%d,"source":"task settings binding at run start"}`,
		revision)
	if _, err := execution.repositories.RecordRunConfiguration(ctx,
		storage.RecordRunConfiguration{
			RunID: runID, SettingsRevision: revision,
			EffectiveJSON: string(effective), SourcesJSON: sources,
		}); err != nil {
		execution.say(ctx, scope, events.KindMessageFinal,
			"This run's configuration provenance was not recorded: "+err.Error())
		return
	}
	if _, err := execution.repositories.RecordRunToolSchema(
		ctx, runID, executor.ToolSchemaVersion); err != nil {
		execution.say(ctx, scope, events.KindMessageFinal,
			"This run's tool schema binding was not recorded: "+err.Error())
	}
}
