package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/autoflow/autoflow-go/internal/core"
	"github.com/autoflow/autoflow-go/internal/storage"
)

func TestNormalizeDatabaseDSN(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{in: "", want: "autoflow-go.db"},
		{in: "   ", want: "autoflow-go.db"},
		{in: "autoflow.db", want: "autoflow.db"},
		{in: "sqlite://autoflow.db?mode=rwc", want: "autoflow.db"},
		{in: "sqlite:///tmp/test.db?mode=rwc", want: "/tmp/test.db"},
		{in: "sqlite://autoflow.db", want: "autoflow.db"},
		{in: "sqlite::memory:", want: ":memory:"},
		{in: ":memory:", want: ":memory:"},
	}

	for _, tc := range cases {
		if got := normalizeDatabaseDSN(tc.in); got != tc.want {
			t.Errorf("normalizeDatabaseDSN(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestRunCleansUpStaleExecutionsAndShutsDownGracefully(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "server-test.db")

	// Seed a stale running execution before starting the server.
	store, err := storage.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	wf := core.NewWorkflow(
		"Stale Check",
		"",
		[]core.WorkflowNode{core.NewWorkflowNode("t1", core.ManualTriggerType, "Start", json.RawMessage(`{}`))},
		nil,
	)
	if _, err := store.Workflows().Create(context.Background(), wf); err != nil {
		t.Fatalf("create workflow: %v", err)
	}
	exec := core.NewExecution(wf.ID, nil)
	if err := store.Executions().CreatePending(context.Background(), wf, exec); err != nil {
		t.Fatalf("create pending execution: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close seeded db: %v", err)
	}

	t.Setenv("DATABASE_URL", "sqlite://"+dbPath+"?mode=rwc")
	t.Setenv("AUTOFLOW_ADDR", "127.0.0.1:0")

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		errCh <- run(ctx)
	}()

	time.Sleep(80 * time.Millisecond)
	cancel()

	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("run() returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("run() did not exit cleanly after context cancel")
	}

	verifyStore, err := storage.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("reopen sqlite: %v", err)
	}
	defer verifyStore.Close()

	gotExec, err := verifyStore.Executions().GetExecution(context.Background(), exec.ID)
	if err != nil {
		t.Fatalf("get cleaned execution: %v", err)
	}
	if gotExec.Status != core.ExecutionStatusFailed {
		t.Fatalf("stale execution status = %s, want failed", gotExec.Status)
	}

	if _, err := os.Stat(dbPath); err != nil {
		t.Fatalf("expected db file %s to exist: %v", dbPath, err)
	}
}
