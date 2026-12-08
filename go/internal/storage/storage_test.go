package storage_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/autoflow/autoflow-go/internal/core"
	"github.com/autoflow/autoflow-go/internal/storage"
	"github.com/google/uuid"
	_ "modernc.org/sqlite"
)

func openMemoryStorage(t *testing.T) *storage.SqliteStorage {
	t.Helper()
	store, err := storage.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("open memory sqlite storage: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close memory storage: %v", err)
		}
	})
	return store
}

func sampleWorkflow(name string) core.Workflow {
	return core.NewWorkflow(
		name,
		"test description",
		[]core.WorkflowNode{
			core.NewWorkflowNode("t1", core.ManualTriggerType, "Start", json.RawMessage(`{}`)),
			core.NewWorkflowNode("l1", "log", "Log", json.RawMessage(`{"level":"info","message":"hi"}`)),
		},
		[]core.WorkflowEdge{
			core.NewWorkflowEdge("e1", "t1", "l1"),
		},
	)
}

func TestWorkflowCRUDUpdateAndCascadeDelete(t *testing.T) {
	ctx := context.Background()
	store := openMemoryStorage(t)
	repo := store.Workflows()

	wf := sampleWorkflow("Flow 1")
	originalCreatedAt := wf.CreatedAt
	if _, err := repo.Create(ctx, wf); err != nil {
		t.Fatalf("create workflow: %v", err)
	}

	list, err := repo.List(ctx)
	if err != nil {
		t.Fatalf("list workflows: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("list len = %d, want 1", len(list))
	}
	if list[0].NodeCount != 2 {
		t.Fatalf("node_count = %d, want 2", list[0].NodeCount)
	}
	if list[0].ID != wf.ID || list[0].Name != "Flow 1" {
		t.Fatalf("unexpected summary: %+v", list[0])
	}

	loaded, err := repo.GetByID(ctx, wf.ID)
	if err != nil {
		t.Fatalf("get workflow: %v", err)
	}
	if len(loaded.Nodes) != 2 || len(loaded.Edges) != 1 {
		t.Fatalf("loaded nodes=%d edges=%d, want 2 and 1", len(loaded.Nodes), len(loaded.Edges))
	}

	// Update workflow with 3 nodes and 2 edges, verifying created_at is preserved
	// even if the caller passes a different CreatedAt value.
	updated := loaded
	updated.Name = "Flow 1 Updated"
	updated.CreatedAt = originalCreatedAt.Add(-24 * time.Hour)
	updated.UpdatedAt = originalCreatedAt.Add(time.Minute)
	updated.Nodes = append(updated.Nodes, core.NewWorkflowNode("d1", "delay", "Wait", json.RawMessage(`{"duration_ms":10}`)))
	updated.Edges = []core.WorkflowEdge{
		core.NewWorkflowEdge("e1", "t1", "d1"),
		core.NewWorkflowEdge("e2", "d1", "l1"),
	}

	saved, err := repo.Update(ctx, updated)
	if err != nil {
		t.Fatalf("update workflow: %v", err)
	}
	if !saved.CreatedAt.Equal(originalCreatedAt) {
		t.Fatalf("saved created_at = %v, want preserved %v", saved.CreatedAt, originalCreatedAt)
	}

	reloaded, err := repo.GetByID(ctx, wf.ID)
	if err != nil {
		t.Fatalf("reload updated workflow: %v", err)
	}
	if reloaded.Name != "Flow 1 Updated" {
		t.Fatalf("reloaded name = %q, want %q", reloaded.Name, "Flow 1 Updated")
	}
	if len(reloaded.Nodes) != 3 || len(reloaded.Edges) != 2 {
		t.Fatalf("reloaded nodes=%d edges=%d, want 3 and 2", len(reloaded.Nodes), len(reloaded.Edges))
	}
	if !reloaded.CreatedAt.Equal(originalCreatedAt) {
		t.Fatalf("reloaded created_at = %v, want %v", reloaded.CreatedAt, originalCreatedAt)
	}

	if err := repo.Delete(ctx, wf.ID); err != nil {
		t.Fatalf("delete workflow: %v", err)
	}
	if _, err := repo.GetByID(ctx, wf.ID); !errors.Is(err, storage.ErrNotFound) || !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

func TestWorkflowCreateRollsBackOnInvalidForeignKeyEdge(t *testing.T) {
	ctx := context.Background()
	store := openMemoryStorage(t)
	repo := store.Workflows()

	broken := core.NewWorkflow(
		"Broken",
		"",
		[]core.WorkflowNode{
			core.NewWorkflowNode("t1", core.ManualTriggerType, "Start", json.RawMessage(`{}`)),
		},
		[]core.WorkflowEdge{
			core.NewWorkflowEdge("e1", "t1", "missing_node"),
		},
	)

	_, err := repo.Create(ctx, broken)
	if err == nil {
		t.Fatal("expected foreign key error on broken edge, got nil")
	}
	if !errors.Is(err, storage.ErrDatabase) {
		t.Fatalf("expected ErrDatabase, got %v", err)
	}

	// Transaction rolled back: no partial workflow header remains.
	list, err := repo.List(ctx)
	if err != nil {
		t.Fatalf("list workflows after failed create: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("expected empty workflow list after rollback, got %d items", len(list))
	}
}

func TestExecutionLifecycleEventsDetailAndDeleteConflict(t *testing.T) {
	ctx := context.Background()
	store := openMemoryStorage(t)
	wf := sampleWorkflow("Exec Flow")
	if _, err := store.Workflows().Create(ctx, wf); err != nil {
		t.Fatalf("create workflow: %v", err)
	}

	exec := core.NewExecution(wf.ID, json.RawMessage(`{"user":"an"}`))
	execRepo := store.Executions()
	if err := execRepo.CreatePending(ctx, wf, exec); err != nil {
		t.Fatalf("create pending execution: %v", err)
	}

	// Deleting a workflow with a pending/running execution must return ErrConflict.
	delErr := store.Workflows().Delete(ctx, wf.ID)
	if !errors.Is(delErr, storage.ErrConflict) {
		t.Fatalf("expected ErrConflict deleting workflow with active execution, got %v", delErr)
	}

	t1 := "t1"
	l1 := "l1"
	events := []core.ExecutionEvent{
		core.NewExecutionEvent(exec.ID, 1, core.EventExecutionStarted, nil, json.RawMessage(`{"workflow_id":"`+wf.ID.String()+`"}`)),
		core.NewExecutionEvent(exec.ID, 2, core.EventNodeStarted, &t1, json.RawMessage(`{"input":{"user":"an"}}`)),
		core.NewExecutionEvent(exec.ID, 3, core.EventNodeCompleted, &t1, json.RawMessage(`{"output":{"payload":{"user":"an"}},"active_port":"default"}`)),
		core.NewExecutionEvent(exec.ID, 4, core.EventNodeSkipped, &l1, json.RawMessage(`{"reason":"skipped"}`)),
		core.NewExecutionEvent(exec.ID, 5, core.EventExecutionCompleted, nil, json.RawMessage(`{}`)),
	}

	for _, ev := range events {
		if err := execRepo.ApplyEvent(ctx, ev); err != nil {
			t.Fatalf("apply event seq %d (%s): %v", ev.EventSeq, ev.EventType, err)
		}
	}

	detail, err := execRepo.GetDetail(ctx, exec.ID)
	if err != nil {
		t.Fatalf("get execution detail: %v", err)
	}
	if detail.Status != core.ExecutionStatusCompleted {
		t.Fatalf("execution status = %q, want %q", detail.Status, core.ExecutionStatusCompleted)
	}
	if detail.StartedAt == nil || detail.FinishedAt == nil {
		t.Fatalf("expected started_at and finished_at to be populated, got started=%v finished=%v", detail.StartedAt, detail.FinishedAt)
	}
	if len(detail.NodeExecutions) != 2 {
		t.Fatalf("node_executions len = %d, want 2", len(detail.NodeExecutions))
	}
	if detail.NodeExecutions[0].Status != core.NodeExecutionStatusCompleted {
		t.Fatalf("node[0] status = %q, want completed", detail.NodeExecutions[0].Status)
	}
	var gotOut, wantOut any
	if err := json.Unmarshal(detail.NodeExecutions[0].Output, &gotOut); err != nil {
		t.Fatalf("unmarshal node[0] output: %v", err)
	}
	_ = json.Unmarshal([]byte(`{"payload":{"user":"an"}}`), &wantOut)
	if !reflect.DeepEqual(gotOut, wantOut) {
		t.Fatalf("node[0] output = %v, want %v", gotOut, wantOut)
	}
	if detail.NodeExecutions[1].Status != core.NodeExecutionStatusSkipped {
		t.Fatalf("node[1] status = %q, want skipped", detail.NodeExecutions[1].Status)
	}

	// Verify ExecutionDetail serializes flat fields matching API-SPEC.md GET /api/executions/{id}.
	detailJSON, err := json.Marshal(detail)
	if err != nil {
		t.Fatalf("marshal ExecutionDetail: %v", err)
	}
	var detailMap map[string]any
	if err := json.Unmarshal(detailJSON, &detailMap); err != nil {
		t.Fatalf("unmarshal ExecutionDetail JSON: %v", err)
	}
	for _, key := range []string{"id", "workflow_id", "status", "trigger_payload", "node_executions", "created_at"} {
		if _, ok := detailMap[key]; !ok {
			t.Fatalf("ExecutionDetail JSON missing expected top-level key %q: %s", key, string(detailJSON))
		}
	}

	persistedEvents, err := execRepo.ListEvents(ctx, exec.ID)
	if err != nil {
		t.Fatalf("list events: %v", err)
	}
	if len(persistedEvents) != 5 {
		t.Fatalf("persisted events len = %d, want 5", len(persistedEvents))
	}
	if persistedEvents[0].EventSeq != 1 || persistedEvents[4].EventSeq != 5 {
		t.Fatalf("unexpected event_seq bounds: first=%d last=%d", persistedEvents[0].EventSeq, persistedEvents[4].EventSeq)
	}

	// Once completed, deleting workflow succeeds and cascades execution records.
	if err := store.Workflows().Delete(ctx, wf.ID); err != nil {
		t.Fatalf("delete completed workflow: %v", err)
	}
	if _, err := execRepo.GetDetail(ctx, exec.ID); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after cascade delete, got %v", err)
	}
}

func TestCleanupStaleExecutionsMarksRunningAsFailed(t *testing.T) {
	ctx := context.Background()
	store := openMemoryStorage(t)
	wf := sampleWorkflow("Stale Flow")
	if _, err := store.Workflows().Create(ctx, wf); err != nil {
		t.Fatalf("create workflow: %v", err)
	}

	exec := core.NewExecution(wf.ID, nil)
	execRepo := store.Executions()
	if err := execRepo.CreatePending(ctx, wf, exec); err != nil {
		t.Fatalf("create pending execution: %v", err)
	}
	if err := execRepo.ApplyEvent(ctx, core.NewExecutionEvent(
		exec.ID,
		1,
		core.EventExecutionStarted,
		nil,
		json.RawMessage(`{}`),
	)); err != nil {
		t.Fatalf("apply execution_started: %v", err)
	}

	affected, err := execRepo.CleanupStaleExecutions(ctx)
	if err != nil {
		t.Fatalf("cleanup stale executions: %v", err)
	}
	if affected != 1 {
		t.Fatalf("affected = %d, want 1", affected)
	}

	detail, err := execRepo.GetDetail(ctx, exec.ID)
	if err != nil {
		t.Fatalf("get detail: %v", err)
	}
	if detail.Status != core.ExecutionStatusFailed {
		t.Fatalf("status = %q, want %q", detail.Status, core.ExecutionStatusFailed)
	}
	if detail.ErrorMessage == nil || !strings.Contains(*detail.ErrorMessage, "server restart") {
		t.Fatalf("expected server restart error message, got %v", detail.ErrorMessage)
	}
	for i, ne := range detail.NodeExecutions {
		if ne.Status != core.NodeExecutionStatusCancelled {
			t.Fatalf("node[%d] status = %q, want %q", i, ne.Status, core.NodeExecutionStatusCancelled)
		}
	}

	list, err := execRepo.ListByWorkflow(ctx, wf.ID, 10, 0)
	if err != nil {
		t.Fatalf("list by workflow: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("list len = %d, want 1", len(list))
	}

	if _, err := execRepo.GetExecution(ctx, uuid.New()); !errors.Is(err, storage.ErrNotFound) || !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing execution, got %v", err)
	}
}

func TestOpenFileDatabaseWALModeAndIdempotentMigrations(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "autoflow.db")

	store1, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open file sqlite storage (1st): %v", err)
	}
	wf := sampleWorkflow("Persisted Flow")
	if _, err := store1.Workflows().Create(ctx, wf); err != nil {
		t.Fatalf("create workflow: %v", err)
	}
	if err := store1.Close(); err != nil {
		t.Fatalf("close storage (1st): %v", err)
	}

	// Reopening the same file must run migrations idempotently and preserve data.
	store2, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open file sqlite storage (2nd): %v", err)
	}
	defer store2.Close()

	loaded, err := store2.Workflows().GetByID(ctx, wf.ID)
	if err != nil {
		t.Fatalf("get workflow after reopen: %v", err)
	}
	if loaded.Name != "Persisted Flow" || len(loaded.Nodes) != 2 {
		t.Fatalf("unexpected reloaded workflow: %+v", loaded)
	}

	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open raw sqlite for pragma check: %v", err)
	}
	defer rawDB.Close()

	var journalMode string
	if err := rawDB.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journalMode); err != nil {
		t.Fatalf("query PRAGMA journal_mode: %v", err)
	}
	if !strings.EqualFold(journalMode, "wal") {
		t.Fatalf("journal_mode = %q, want wal", journalMode)
	}

	var migrationCount int
	if err := rawDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM schema_migrations").Scan(&migrationCount); err != nil {
		t.Fatalf("count schema_migrations: %v", err)
	}
	if migrationCount != 1 {
		t.Fatalf("schema_migrations count = %d, want 1", migrationCount)
	}
}

func TestApplyFailureAndCancellationEventsAndNotFoundErrors(t *testing.T) {
	ctx := context.Background()
	store := openMemoryStorage(t)
	wf := sampleWorkflow("Failure & Cancel Flow")
	if _, err := store.Workflows().Create(ctx, wf); err != nil {
		t.Fatalf("create workflow: %v", err)
	}

	missingID := uuid.New()
	if _, err := store.Workflows().Update(ctx, core.Workflow{ID: missingID, Name: "missing"}); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("expected ErrNotFound on missing Update, got %v", err)
	}
	if err := store.Workflows().Delete(ctx, missingID); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("expected ErrNotFound on missing Delete, got %v", err)
	}

	// Case 1: NodeFailed + NodeCancelled + ExecutionFailed
	execFail := core.NewExecution(wf.ID, nil)
	execRepo := store.Executions()
	if err := execRepo.CreatePending(ctx, wf, execFail); err != nil {
		t.Fatalf("create pending fail exec: %v", err)
	}
	t1, l1 := "t1", "l1"
	failEvents := []core.ExecutionEvent{
		core.NewExecutionEvent(execFail.ID, 1, core.EventExecutionStarted, nil, json.RawMessage(`{}`)),
		core.NewExecutionEvent(execFail.ID, 2, core.EventNodeFailed, &t1, json.RawMessage(`{"error":"boom"}`)),
		core.NewExecutionEvent(execFail.ID, 3, core.EventNodeCancelled, &l1, json.RawMessage(`{}`)),
		core.NewExecutionEvent(execFail.ID, 4, core.EventExecutionFailed, nil, json.RawMessage(`{"error":"boom"}`)),
	}
	for _, ev := range failEvents {
		if err := execRepo.ApplyEvent(ctx, ev); err != nil {
			t.Fatalf("apply fail event %d: %v", ev.EventSeq, err)
		}
	}

	failDetail, err := execRepo.GetDetail(ctx, execFail.ID)
	if err != nil {
		t.Fatalf("get fail detail: %v", err)
	}
	if failDetail.Status != core.ExecutionStatusFailed {
		t.Fatalf("status = %q, want failed", failDetail.Status)
	}
	if failDetail.ErrorMessage == nil || *failDetail.ErrorMessage != "boom" {
		t.Fatalf("error_message = %v, want 'boom'", failDetail.ErrorMessage)
	}
	if failDetail.NodeExecutions[0].Status != core.NodeExecutionStatusFailed ||
		failDetail.NodeExecutions[0].ErrorMessage == nil ||
		*failDetail.NodeExecutions[0].ErrorMessage != "boom" {
		t.Fatalf("unexpected failed node execution: %+v", failDetail.NodeExecutions[0])
	}
	if failDetail.NodeExecutions[1].Status != core.NodeExecutionStatusCancelled {
		t.Fatalf("node[1] status = %q, want cancelled", failDetail.NodeExecutions[1].Status)
	}

	// Case 2: ExecutionCancelled
	execCancel := core.NewExecution(wf.ID, nil)
	if err := execRepo.CreatePending(ctx, wf, execCancel); err != nil {
		t.Fatalf("create pending cancel exec: %v", err)
	}
	if err := execRepo.ApplyEvent(ctx, core.NewExecutionEvent(execCancel.ID, 1, core.EventExecutionCancelled, nil, json.RawMessage(`{}`))); err != nil {
		t.Fatalf("apply execution_cancelled: %v", err)
	}
	cancelled, err := execRepo.GetExecution(ctx, execCancel.ID)
	if err != nil {
		t.Fatalf("get cancelled execution: %v", err)
	}
	if cancelled.Status != core.ExecutionStatusCancelled || cancelled.FinishedAt == nil {
		t.Fatalf("unexpected cancelled execution: %+v", cancelled)
	}
}

func TestListByWorkflowPaginationAndOrdering(t *testing.T) {
	ctx := context.Background()
	store := openMemoryStorage(t)
	wf := sampleWorkflow("Pagination Flow")
	if _, err := store.Workflows().Create(ctx, wf); err != nil {
		t.Fatalf("create workflow: %v", err)
	}

	base := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	var ids [3]uuid.UUID
	for i := range 3 {
		exec := core.NewExecution(wf.ID, nil)
		exec.CreatedAt = base.Add(time.Duration(i) * time.Minute)
		ids[i] = exec.ID
		if err := store.Executions().CreatePending(ctx, wf, exec); err != nil {
			t.Fatalf("create exec %d: %v", i, err)
		}
	}

	page1, err := store.Executions().ListByWorkflow(ctx, wf.ID, 2, 0)
	if err != nil {
		t.Fatalf("list page 1: %v", err)
	}
	if len(page1) != 2 || page1[0].ID != ids[2] || page1[1].ID != ids[1] {
		t.Fatalf("unexpected page 1 order/items: %+v", page1)
	}

	page2, err := store.Executions().ListByWorkflow(ctx, wf.ID, 2, 2)
	if err != nil {
		t.Fatalf("list page 2: %v", err)
	}
	if len(page2) != 1 || page2[0].ID != ids[0] {
		t.Fatalf("unexpected page 2 items: %+v", page2)
	}
}

func TestCorruptedStoredDataReturnsErrInvalidStoredData(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "corrupt.db")

	store, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open storage: %v", err)
	}
	defer store.Close()

	wf := sampleWorkflow("Corrupt Test")
	if _, err := store.Workflows().Create(ctx, wf); err != nil {
		t.Fatalf("create workflow: %v", err)
	}

	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open raw sqlite: %v", err)
	}
	defer rawDB.Close()

	if _, err := rawDB.ExecContext(ctx, "UPDATE workflow_nodes SET config_json = '{bad json' WHERE workflow_id = ?", wf.ID.String()); err != nil {
		t.Fatalf("corrupt config_json: %v", err)
	}

	if _, err := store.Workflows().GetByID(ctx, wf.ID); !errors.Is(err, storage.ErrInvalidStoredData) {
		t.Fatalf("expected ErrInvalidStoredData for corrupted config_json, got %v", err)
	}
}

func TestConcurrentFileDatabaseAccessRaceFree(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "concurrent.db")

	store, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open file storage: %v", err)
	}
	defer store.Close()

	const workers = 6
	var wg sync.WaitGroup
	errs := make(chan error, workers*3)

	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			wf := sampleWorkflow("Concurrent Flow")
			if _, err := store.Workflows().Create(ctx, wf); err != nil {
				errs <- err
				return
			}
			exec := core.NewExecution(wf.ID, nil)
			if err := store.Executions().CreatePending(ctx, wf, exec); err != nil {
				errs <- err
				return
			}
			if err := store.Executions().ApplyEvent(ctx, core.NewExecutionEvent(exec.ID, 1, core.EventExecutionStarted, nil, json.RawMessage(`{}`))); err != nil {
				errs <- err
				return
			}
			if _, err := store.Workflows().List(ctx); err != nil {
				errs <- err
				return
			}
		}(i)
	}

	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent storage operation failed: %v", err)
	}
}
