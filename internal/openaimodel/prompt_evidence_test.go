package openaimodel

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/providers"
)

func TestPreparedPromptIsExactObserveThinkEvidence(t *testing.T) {
	var sent []byte
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var err error
		sent, err = io.ReadAll(request.Body)
		if err != nil {
			t.Fatalf("read request: %v", err)
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"id":"resp-structured","output":[{"type":"message","content":[{"type":"output_text","text":"{\"answer\":\"ok\"}"}]}],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}`))
	}))
	defer server.Close()

	options := testPricedOptions(server)
	options.Effort = "high"
	model, err := New(options)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	input := agent.ModelInput{
		TaskGoal:          "preserve exact evidence",
		RepositoryContext: []agent.RepositoryContextItem{{Path: "planning/source", ContentRedacted: "typed context"}},
		StructuredOutput: &providers.StructuredOutputRequirement{Name: "answer", Strict: true,
			Schema: []byte(`{"type":"object","properties":{"answer":{"type":"string"}},"required":["answer"],"additionalProperties":false}`)},
	}
	prepared, err := model.PreparePrompt(input)
	if err != nil {
		t.Fatalf("PreparePrompt: %v", err)
	}
	turn, err := model.ObserveThink(t.Context(), input)
	if err != nil {
		t.Fatalf("ObserveThink: %v", err)
	}
	if string(sent) != prepared.ProviderPromptRedacted {
		t.Fatal("prepared provider bytes differ from bytes sent")
	}
	if turn.PromptEvidence.ProviderPromptRedacted != prepared.ProviderPromptRedacted ||
		turn.PromptEvidence.ReplayPromptRedacted != prepared.ReplayPromptRedacted ||
		turn.PromptEvidence.SchemaRedactedJSON != prepared.SchemaRedactedJSON {
		t.Fatal("retained prompt evidence differs from prepared dispatch evidence")
	}
	if turn.PromptEvidence.ReplyRedacted != turn.MessageRedacted || turn.PromptEvidence.ProviderEventRedacted == "" {
		t.Fatal("response evidence was not retained")
	}
}
