package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"

	"github.com/autoflow/autoflow-go/internal/core"
)

// SpawnExecution persists a pending Execution and launches both the ExecutionEngine
// goroutine and an ordered SQLite/SSE event consumer goroutine in the background.
//
// The passed ctx bounds the synchronous CreatePending database call only; the
// background run uses an independent cancellable context managed in AppState so
// returning 202 Accepted from the HTTP handler does not cancel execution.
func SpawnExecution(
	ctx context.Context,
	state *AppState,
	wf core.Workflow,
	triggerPayload json.RawMessage,
) (core.Execution, error) {
	if state == nil || state.Storage == nil || state.Engine == nil {
		return core.Execution{}, errors.New("server state is not initialized")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	var storedPayload json.RawMessage
	trimmed := bytes.TrimSpace(triggerPayload)
	if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		storedPayload = bytes.Clone(trimmed)
	}

	exec := core.NewExecution(wf.ID, storedPayload)
	if err := state.Storage.Executions().CreatePending(ctx, wf, exec); err != nil {
		return core.Execution{}, err
	}

	execCtx, cancel := context.WithCancel(context.Background())
	hub := newEventHub()
	eventCh := make(chan core.ExecutionEvent, eventChannelCapacity)

	// Register cancel func and event hub BEFORE spawning so fast cancel/SSE calls see them.
	state.insertActive(exec.ID, cancel, hub)

	enginePayload := bytes.Clone(storedPayload)
	if len(enginePayload) == 0 {
		enginePayload = json.RawMessage("null")
	}

	state.wg.Add(2)

	// Event consumer goroutine: persists events sequentially to SQLite before fanning out to SSE.
	go func() {
		defer state.wg.Done()
		for ev := range eventCh {
			if err := state.Storage.Executions().ApplyEvent(context.Background(), ev); err != nil {
				slog.Error("failed to persist execution event",
					"execution_id", exec.ID.String(),
					"event_seq", ev.EventSeq,
					"event_type", ev.EventType.String(),
					"error", err,
				)
			}
			hub.publish(ev)
		}
		hub.close()
		state.removeActive(exec.ID)
	}()

	// Engine runner goroutine: executes the workflow DAG and closes eventCh when finished.
	go func() {
		defer state.wg.Done()
		defer cancel()
		defer close(eventCh)

		summary, err := state.Engine.Execute(execCtx, exec.ID, wf, enginePayload, eventCh)
		if err != nil {
			slog.Error("execution engine aborted",
				"execution_id", exec.ID.String(),
				"error", err,
			)
			return
		}
		slog.Info("workflow execution finished",
			"execution_id", summary.ExecutionID.String(),
			"status", summary.Status.String(),
		)
	}()

	return exec, nil
}
