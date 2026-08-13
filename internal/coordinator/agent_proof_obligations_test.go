package coordinator

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

func TestEntrypointScaffoldingDoesNotCreateCompositionObligation(t *testing.T) {
	worktree := t.TempDir()
	if err := os.WriteFile(filepath.Join(worktree, "main.go"), []byte("package main\nfunc run() {}\nfunc main() { run() }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command("git", "init", "-q")
	command.Dir = worktree
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, output)
	}
	outcome := composeCompositionObligations(context.Background(), worktree, obligationScope{})
	if !outcome.Skipped || outcome.Held {
		t.Fatalf("entrypoint scaffolding manufactured a composition obligation: %+v", outcome)
	}
}

func TestEntrypointScaffoldingDoesNotCreateControlObligation(t *testing.T) {
	worktree := t.TempDir()
	source := "package main\nfunc main() { if true {} }\n"
	if err := os.WriteFile(filepath.Join(worktree, "main.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command("git", "init", "-q")
	command.Dir = worktree
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, output)
	}
	outcome := composeControlObligations(context.Background(), worktree, obligationScope{})
	if !outcome.Skipped || outcome.Held {
		t.Fatalf("entrypoint scaffolding manufactured a control obligation: %+v", outcome)
	}
}

type proofEdgeStore struct {
	obligations []storage.ProofObligation
	discharged  []string
}

func (store *proofEdgeStore) RaiseProofObligation(_ context.Context, input storage.RaiseProofObligation) (storage.ProofObligation, error) {
	obligation := storage.ProofObligation{TaskID: input.TaskID, Attempt: input.Attempt, Kind: input.Kind, Subject: input.Subject, StatementRedacted: input.StatementRedacted, State: storage.ObligationOpen}
	store.obligations = append(store.obligations, obligation)
	return obligation, nil
}

func (store *proofEdgeStore) DischargeProofObligation(_ context.Context, _ domain.TaskID, _ uint64, _ storage.ObligationKind, subject string, _ pipeline.Number, _ string) error {
	store.discharged = append(store.discharged, subject)
	return nil
}

func (store *proofEdgeStore) ListProofObligations(context.Context, domain.TaskID, uint64) ([]storage.ProofObligation, error) {
	return store.obligations, nil
}

func TestSkippedVerifierCannotVacuouslyDischargeAComposition(t *testing.T) {
	taskID, err := domain.NewTaskID()
	if err != nil {
		t.Fatal(err)
	}
	store := &proofEdgeStore{obligations: []storage.ProofObligation{{
		TaskID: taskID, Attempt: 1, Kind: storage.ObligationComposition,
		Subject: "run", State: storage.ObligationOpen,
	}}}
	outcome := dischargeStage(context.Background(), obligationScope{Store: store, TaskID: taskID, Attempt: 1},
		storage.ObligationComposition, pipeline.StageMoleculeVerification,
		map[string]string{}, map[string]any{"verification_detail": "no molecule to verify"},
		func(int) string { return "discharged" })
	if outcome.Held || outcome.Skipped {
		t.Fatalf("empty proof set closed an open composition: %+v", outcome)
	}
	if len(store.discharged) != 0 {
		t.Fatalf("unproved subjects were discharged: %v", store.discharged)
	}
}

func TestOnlyNamedProofSubjectsCanDischarge(t *testing.T) {
	taskID, err := domain.NewTaskID()
	if err != nil {
		t.Fatal(err)
	}
	store := &proofEdgeStore{obligations: []storage.ProofObligation{
		{TaskID: taskID, Attempt: 1, Kind: storage.ObligationComposition, Subject: "verified", State: storage.ObligationOpen},
		{TaskID: taskID, Attempt: 1, Kind: storage.ObligationComposition, Subject: "unverified", State: storage.ObligationOpen},
	}}
	outcome := dischargeStage(context.Background(), obligationScope{Store: store, TaskID: taskID, Attempt: 1},
		storage.ObligationComposition, pipeline.StageMoleculeVerification,
		map[string]string{"verified": "direct test passed"}, nil,
		func(int) string { return "discharged" })
	if outcome.Held || outcome.Skipped {
		t.Fatalf("partial proof set closed all compositions: %+v", outcome)
	}
	if len(store.discharged) != 1 || store.discharged[0] != "verified" {
		t.Fatalf("discharged subjects = %v", store.discharged)
	}
}
