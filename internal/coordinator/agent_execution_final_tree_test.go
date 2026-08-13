package coordinator

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
)

func TestAssembleStableProducedTreeRejectsDigestDrift(t *testing.T) {
	worktree := t.TempDir()
	path := filepath.Join(worktree, "main.go")
	if err := os.WriteFile(path, []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := assembleStableProducedTree(worktree, func() error {
		return os.WriteFile(path, []byte("package main\n\nfunc main() {}\n"), 0o600)
	})
	if err == nil || !strings.Contains(err.Error(), "changed during final assembly") {
		t.Fatalf("digest-changing assembly error = %v, want fail-closed drift", err)
	}
}

func TestAssembleStableProducedTreeReturnsFreshAssemblyResult(t *testing.T) {
	worktree := t.TempDir()
	if err := os.WriteFile(filepath.Join(worktree, "main.go"), []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	want := errors.New("fresh final compiler result")
	if got := assembleStableProducedTree(worktree, func() error { return want }); !errors.Is(got, want) {
		t.Fatalf("assembly result = %v, want %v", got, want)
	}
}

func TestExactValidatedStepSetRequiresEveryExactStep(t *testing.T) {
	runID, err := domain.NewRunID()
	if err != nil {
		t.Fatal(err)
	}
	otherRunID, err := domain.NewRunID()
	if err != nil {
		t.Fatal(err)
	}
	steps := []agentloop.PlanStep{{ID: "step-1"}, {ID: "step-2"}}
	valid := []storage.PlanStepStatus{
		{RunID: runID, PlanStepID: "step-1", State: storage.PlanStepValidated},
		{RunID: runID, PlanStepID: "step-2", State: storage.PlanStepValidated},
	}
	if !exactValidatedStepSet(runID, steps, valid) {
		t.Fatal("exact validated plan was not eligible for finalize-only resume")
	}
	cases := map[string][]storage.PlanStepStatus{
		"missing": valid[:1],
		"weaker state": {
			{RunID: runID, PlanStepID: "step-1", State: storage.PlanStepValidated},
			{RunID: runID, PlanStepID: "step-2", State: storage.PlanStepImplemented},
		},
		"wrong run": {
			{RunID: runID, PlanStepID: "step-1", State: storage.PlanStepValidated},
			{RunID: otherRunID, PlanStepID: "step-2", State: storage.PlanStepValidated},
		},
		"foreign step": {
			{RunID: runID, PlanStepID: "step-1", State: storage.PlanStepValidated},
			{RunID: runID, PlanStepID: "step-foreign", State: storage.PlanStepValidated},
		},
	}
	for name, statuses := range cases {
		t.Run(name, func(t *testing.T) {
			if exactValidatedStepSet(runID, steps, statuses) {
				t.Fatal("inexact durable state was eligible for finalize-only resume")
			}
		})
	}
}
