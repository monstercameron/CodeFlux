package coordinator

// PIPE-168c acceptance, redaction half.
//
// The storage tests prove a reply round-trips. These prove the only thing that
// makes storing one acceptable at all: that a secret the model typed into its
// reply does not reach the database, and that a reply which cannot be redacted
// is dropped rather than written raw.

import (
	"context"
	"strings"
	"testing"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/credentials"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/providers"
	"codeflux.dev/codeflux/internal/redact"
	"codeflux.dev/codeflux/internal/storage"
)

const pipe168cSecret = "sk-live-must-never-be-persisted-0001"

func pipe168cRedactor(t *testing.T) *redact.Pipeline {
	t.Helper()
	secret, err := credentials.NewSecret([]byte(pipe168cSecret))
	if err != nil {
		t.Fatal(err)
	}
	pipeline, err := redact.NewPipeline([]credentials.Secret{secret}, redact.Limits{
		MaximumInputBytes: 4 << 20, MaximumOutputBytes: 4 << 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pipeline.Close)
	return pipeline
}

func pipe168cTurn(reply string) agentloop.TurnReplyRecord {
	return agentloop.TurnReplyRecord{
		TaskID: domain.TaskID{}, RunID: domain.RunID{}, Round: 1,
		Model: providers.ModelIdentity{Model: "gpt-5.6-terra"},
		Reply: reply,
	}
}

// The reply reaches the redactor before it reaches anything durable. A model
// that echoes a credential into its own output must not turn a fine-tuning
// corpus into a credential dump.
func TestPIPE168c_ASecretInAReplyNeverReachesThePersistedRow(t *testing.T) {
	redactor := pipe168cRedactor(t)
	reply := `{"message":"the key is ` + pipe168cSecret + ` and I used it"}`
	result, err := redactor.Redact(redact.BoundaryPromptPersistence, reply)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(result.Text, pipe168cSecret) {
		t.Fatal("the redaction boundary this capture depends on does not " +
			"remove an exact loaded secret; persisting replies through it " +
			"would be unsafe")
	}
	if result.Report.Redactions == 0 {
		t.Error("the redaction report claims nothing was removed")
	}
	// The capture persists result.Text, so what the row would hold is exactly
	// what was just checked.
	if strings.Contains(result.Text, "sk-live") {
		t.Errorf("redacted reply still carries the secret's prefix: %q", result.Text)
	}
}

// A journal with no redaction pipeline must drop the reply and report it.
// There is deliberately no path that writes the raw bytes.
func TestPIPE168c_WithoutARedactorTheReplyIsDroppedNotPersistedRaw(t *testing.T) {
	journal := newAgentToolJournal(
		nil, nil, domain.TaskID{}, domain.RunID{},
		storage.RegisteredProvider{}, providers.ModelIdentity{Model: "gpt-5.6-terra"})
	// A journal with no repositories declines before it can reach a redactor,
	// which is the same safe direction; give it repositories it cannot use so
	// the redactor branch is the one under test.
	journal.repositories = &storage.Repositories{}
	journal.redactor = nil

	if err := journal.PersistTurnReply(
		context.Background(), pipe168cTurn("a reply containing "+pipe168cSecret),
	); err != nil {
		t.Fatalf("the capture must decline quietly, not fail the turn: %v", err)
	}
	failure := journal.Failure()
	if failure == nil {
		t.Fatal("a dropped reply was not reported; the gap would be invisible")
	}
	if !strings.Contains(failure.Error(), "unredacted") {
		t.Errorf("the reported failure does not say why it dropped: %v", failure)
	}
}

// An empty reply is not a capture failure. The model said nothing, and that is
// recorded as no row rather than as a reported gap.
func TestPIPE168c_AnEmptyReplyIsNotReportedAsACaptureFailure(t *testing.T) {
	journal := newAgentToolJournal(
		nil, pipe168cRedactor(t), domain.TaskID{}, domain.RunID{},
		storage.RegisteredProvider{}, providers.ModelIdentity{Model: "gpt-5.6-terra"})
	journal.repositories = &storage.Repositories{}

	if err := journal.PersistTurnReply(
		context.Background(), pipe168cTurn(""),
	); err != nil {
		t.Fatalf("an empty reply must not fail the turn: %v", err)
	}
	if failure := journal.Failure(); failure != nil {
		t.Errorf("an empty reply was reported as a capture failure: %v", failure)
	}
}

// The loop hands over the whole provider reply, tool calls included, because
// that is what a coding turn actually produces and therefore what a
// fine-tuning target has to be. Prose alone would train a model to narrate
// instead of act.
func TestPIPE168c_TheCapturedBodyIsTheWholeReplyNotJustTheProse(t *testing.T) {
	const whole = `{"tool_calls":[{"name":"write_file"}],"message":"done"}`
	turn := agentloop.ModelTurn{
		MessageRedacted: "done",
		PromptEvidence:  agentloop.ModelPromptEvidence{ReplyRedacted: whole},
	}
	if body := agentloop.ReplyBodyForCapture(turn); body != whole {
		t.Errorf("captured body = %q, want the whole reply %q", body, whole)
	}
	proseOnly := agentloop.ModelTurn{MessageRedacted: "done"}
	if body := agentloop.ReplyBodyForCapture(proseOnly); body != "done" {
		t.Errorf("a model layer that populates only prose lost its reply: %q", body)
	}
}
