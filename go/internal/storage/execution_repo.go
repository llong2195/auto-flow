package storage

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/autoflow/autoflow-go/internal/core"
	"github.com/google/uuid"
)

const serverRestartInterruptReason = "Execution interrupted due to server restart"

// ExecutionDetail combines an Execution record with its per-node Execution records.
// Embedding core.Execution exposes its fields directly and matches the flat JSON
// shape specified for GET /api/executions/{id}.
type ExecutionDetail struct {
	core.Execution
	NodeExecutions []core.NodeExecution `json:"node_executions"`
}

// ExecutionRepository provides SQLite-backed persistence for executions, node
// execution snapshots, and ordered execution event logs.
type ExecutionRepository struct {
	db *sql.DB
}

// CreatePending inserts a pending Execution and initial pending NodeExecution
// snapshots for every node in the workflow inside one transaction.
func (r *ExecutionRepository) CreatePending(
	ctx context.Context,
	wf core.Workflow,
	exec core.Execution,
) error {
	if ctx == nil {
		ctx = context.Background()
	}

	triggerPayloadJSON, err := nullableJSONString(exec.TriggerPayload, "executions.trigger_payload_json")
	if err != nil {
		return err
	}

	return withTx(ctx, r.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			ctx,
			`INSERT INTO executions (id, workflow_id, status, trigger_payload_json, error_message, started_at, finished_at, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			exec.ID.String(),
			exec.WorkflowID.String(),
			exec.Status.String(),
			triggerPayloadJSON,
			nullStringFromPtr(exec.ErrorMessage),
			nullTimeFromPtr(exec.StartedAt),
			nullTimeFromPtr(exec.FinishedAt),
			formatTimestamp(exec.CreatedAt),
		)
		if err != nil {
			return wrapDBErr("insert execution", err)
		}

		for _, node := range wf.Nodes {
			nodeExec := core.NewNodeExecutionFromWorkflowNode(exec.ID, node)
			_, err := tx.ExecContext(
				ctx,
				`INSERT INTO node_executions (id, execution_id, node_id, node_type, node_label, status)
				 VALUES (?, ?, ?, ?, ?, ?)`,
				nodeExec.ID.String(),
				nodeExec.ExecutionID.String(),
				nodeExec.NodeID,
				nodeExec.NodeType,
				nodeExec.NodeLabel,
				nodeExec.Status.String(),
			)
			if err != nil {
				return wrapDBErr("insert node execution", err)
			}
		}

		return nil
	})
}

// ApplyEvent appends an ExecutionEvent and atomically projects the resulting state
// transition onto executions and node_executions within the same transaction.
func (r *ExecutionRepository) ApplyEvent(ctx context.Context, event core.ExecutionEvent) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if event.EventSeq > math.MaxInt64 {
		return newInvalidStoredDataError("event_seq exceeds SQLite int64 range")
	}

	payloadJSON, err := validateJSONOrDefault(event.Payload, "{}", "execution_events.payload_json")
	if err != nil {
		return err
	}
	execID := event.ExecutionID.String()
	ts := formatTimestamp(event.CreatedAt)

	return withTx(ctx, r.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			ctx,
			`INSERT INTO execution_events (execution_id, event_seq, event_type, node_id, payload_json, created_at)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			execID,
			int64(event.EventSeq),
			event.EventType.String(),
			nullStringFromPtr(event.NodeID),
			payloadJSON,
			ts,
		)
		if err != nil {
			return wrapDBErr("insert execution event", err)
		}

		return applyStateProjection(ctx, tx, event, execID, ts)
	})
}

// ListByWorkflow lists executions for a workflow ordered newest-first.
func (r *ExecutionRepository) ListByWorkflow(
	ctx context.Context,
	workflowID uuid.UUID,
	limit, offset int,
) ([]core.Execution, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	rows, err := r.db.QueryContext(
		ctx,
		`SELECT id, workflow_id, status, trigger_payload_json, error_message, started_at, finished_at, created_at
		 FROM executions
		 WHERE workflow_id = ?
		 ORDER BY created_at DESC
		 LIMIT ? OFFSET ?`,
		workflowID.String(),
		limit,
		offset,
	)
	if err != nil {
		return nil, wrapDBErr("list executions by workflow", err)
	}
	defer rows.Close()

	executions := make([]core.Execution, 0)
	for rows.Next() {
		exec, err := scanExecutionRow(rows)
		if err != nil {
			return nil, err
		}
		executions = append(executions, exec)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapDBErr("iterate executions", err)
	}
	return executions, nil
}

// GetExecution fetches an execution header without its node details, returning ErrNotFound when absent.
func (r *ExecutionRepository) GetExecution(ctx context.Context, id uuid.UUID) (core.Execution, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	idStr := id.String()
	row := r.db.QueryRowContext(
		ctx,
		`SELECT id, workflow_id, status, trigger_payload_json, error_message, started_at, finished_at, created_at
		 FROM executions
		 WHERE id = ?`,
		idStr,
	)
	exec, err := scanExecutionRow(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return core.Execution{}, newNotFoundError("execution", idStr)
		}
		return core.Execution{}, err
	}
	return exec, nil
}

// GetDetail fetches full execution metadata along with all NodeExecution snapshots,
// returning ErrNotFound when the execution does not exist.
func (r *ExecutionRepository) GetDetail(ctx context.Context, id uuid.UUID) (ExecutionDetail, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	exec, err := r.GetExecution(ctx, id)
	if err != nil {
		return ExecutionDetail{}, err
	}

	rows, err := r.db.QueryContext(
		ctx,
		`SELECT id, execution_id, node_id, node_type, node_label, status, input_json, output_json, error_message, started_at, finished_at
		 FROM node_executions
		 WHERE execution_id = ?
		 ORDER BY rowid ASC`,
		id.String(),
	)
	if err != nil {
		return ExecutionDetail{}, wrapDBErr("list node executions", err)
	}
	defer rows.Close()

	nodeExecs := make([]core.NodeExecution, 0)
	for rows.Next() {
		ne, err := scanNodeExecutionRow(rows)
		if err != nil {
			return ExecutionDetail{}, err
		}
		nodeExecs = append(nodeExecs, ne)
	}
	if err := rows.Err(); err != nil {
		return ExecutionDetail{}, wrapDBErr("iterate node executions", err)
	}

	return ExecutionDetail{
		Execution:      exec,
		NodeExecutions: nodeExecs,
	}, nil
}

// ListEvents returns all persisted ExecutionEvents for an execution ordered by event_seq ASC.
func (r *ExecutionRepository) ListEvents(ctx context.Context, executionID uuid.UUID) ([]core.ExecutionEvent, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	rows, err := r.db.QueryContext(
		ctx,
		`SELECT execution_id, event_seq, event_type, node_id, payload_json, created_at
		 FROM execution_events
		 WHERE execution_id = ?
		 ORDER BY event_seq ASC`,
		executionID.String(),
	)
	if err != nil {
		return nil, wrapDBErr("list execution events", err)
	}
	defer rows.Close()

	events := make([]core.ExecutionEvent, 0)
	for rows.Next() {
		var (
			execIDStr    string
			seq          int64
			eventTypeStr string
			nodeID       sql.NullString
			payloadJSON  string
			createdAtStr string
		)
		if err := rows.Scan(&execIDStr, &seq, &eventTypeStr, &nodeID, &payloadJSON, &createdAtStr); err != nil {
			return nil, wrapDBErr("scan execution event", err)
		}
		if seq < 0 {
			return nil, newInvalidStoredDataError("negative event_seq in DB")
		}

		execID, err := parseUUID(execIDStr, "execution_events.execution_id")
		if err != nil {
			return nil, err
		}
		eventType, err := core.ParseExecutionEventType(eventTypeStr)
		if err != nil {
			return nil, newInvalidStoredDataError(err.Error())
		}
		payload, err := parseRequiredJSON(payloadJSON, "execution_events.payload_json")
		if err != nil {
			return nil, err
		}
		createdAt, err := parseTimestamp(createdAtStr, "execution_events.created_at")
		if err != nil {
			return nil, err
		}

		events = append(events, core.ExecutionEvent{
			ExecutionID: execID,
			EventSeq:    uint64(seq),
			EventType:   eventType,
			NodeID:      ptrFromNullString(nodeID),
			Payload:     payload,
			CreatedAt:   createdAt,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, wrapDBErr("iterate execution events", err)
	}
	return events, nil
}

// CleanupStaleExecutions marks executions left in pending or running after an ungraceful
// restart as failed and marks their non-terminal node executions as cancelled.
func (r *ExecutionRepository) CleanupStaleExecutions(ctx context.Context) (int64, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	var affected int64
	now := formatTimestamp(time.Now())

	err := withTx(ctx, r.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(
			ctx,
			`UPDATE executions
			 SET status = ?, error_message = COALESCE(error_message, ?), finished_at = COALESCE(finished_at, ?)
			 WHERE status IN ('pending', 'running')`,
			core.ExecutionStatusFailed.String(),
			serverRestartInterruptReason,
			now,
		)
		if err != nil {
			return wrapDBErr("mark stale executions failed", err)
		}

		affected, err = res.RowsAffected()
		if err != nil {
			return wrapDBErr("count stale executions", err)
		}

		if _, err := tx.ExecContext(
			ctx,
			`UPDATE node_executions
			 SET status = ?, finished_at = COALESCE(finished_at, ?)
			 WHERE status IN ('pending', 'running')
			   AND execution_id IN (SELECT id FROM executions WHERE status = ? AND error_message = ?)`,
			core.NodeExecutionStatusCancelled.String(),
			now,
			core.ExecutionStatusFailed.String(),
			serverRestartInterruptReason,
		); err != nil {
			return wrapDBErr("cancel stale node executions", err)
		}

		return nil
	})
	if err != nil {
		return 0, err
	}
	return affected, nil
}

func applyStateProjection(
	ctx context.Context,
	tx *sql.Tx,
	event core.ExecutionEvent,
	execID, ts string,
) error {
	switch event.EventType {
	case core.EventExecutionStarted:
		_, err := tx.ExecContext(
			ctx,
			"UPDATE executions SET status = ?, started_at = ? WHERE id = ?",
			core.ExecutionStatusRunning.String(),
			ts,
			execID,
		)
		return wrapDBErr("project execution_started", err)

	case core.EventExecutionCompleted:
		_, err := tx.ExecContext(
			ctx,
			"UPDATE executions SET status = ?, finished_at = ? WHERE id = ?",
			core.ExecutionStatusCompleted.String(),
			ts,
			execID,
		)
		return wrapDBErr("project execution_completed", err)

	case core.EventExecutionFailed:
		errMsg := extractPayloadString(event.Payload, "error", "execution failed")
		_, err := tx.ExecContext(
			ctx,
			"UPDATE executions SET status = ?, error_message = ?, finished_at = ? WHERE id = ?",
			core.ExecutionStatusFailed.String(),
			errMsg,
			ts,
			execID,
		)
		return wrapDBErr("project execution_failed", err)

	case core.EventExecutionCancelled:
		_, err := tx.ExecContext(
			ctx,
			"UPDATE executions SET status = ?, finished_at = ? WHERE id = ?",
			core.ExecutionStatusCancelled.String(),
			ts,
			execID,
		)
		return wrapDBErr("project execution_cancelled", err)

	case core.EventNodeStarted:
		if event.NodeID == nil {
			return nil
		}
		inputJSON := extractPayloadFieldNullString(event.Payload, "input")
		_, err := tx.ExecContext(
			ctx,
			`UPDATE node_executions SET status = ?, input_json = ?, started_at = ?
			 WHERE execution_id = ? AND node_id = ?`,
			core.NodeExecutionStatusRunning.String(),
			inputJSON,
			ts,
			execID,
			*event.NodeID,
		)
		return wrapDBErr("project node_started", err)

	case core.EventNodeCompleted:
		if event.NodeID == nil {
			return nil
		}
		outputJSON := extractPayloadFieldNullString(event.Payload, "output")
		_, err := tx.ExecContext(
			ctx,
			`UPDATE node_executions SET status = ?, output_json = ?, finished_at = ?
			 WHERE execution_id = ? AND node_id = ?`,
			core.NodeExecutionStatusCompleted.String(),
			outputJSON,
			ts,
			execID,
			*event.NodeID,
		)
		return wrapDBErr("project node_completed", err)

	case core.EventNodeSkipped:
		if event.NodeID == nil {
			return nil
		}
		_, err := tx.ExecContext(
			ctx,
			`UPDATE node_executions SET status = ?, finished_at = ?
			 WHERE execution_id = ? AND node_id = ?`,
			core.NodeExecutionStatusSkipped.String(),
			ts,
			execID,
			*event.NodeID,
		)
		return wrapDBErr("project node_skipped", err)

	case core.EventNodeFailed:
		if event.NodeID == nil {
			return nil
		}
		errMsg := extractPayloadString(event.Payload, "error", "node execution failed")
		_, err := tx.ExecContext(
			ctx,
			`UPDATE node_executions SET status = ?, error_message = ?, finished_at = ?
			 WHERE execution_id = ? AND node_id = ?`,
			core.NodeExecutionStatusFailed.String(),
			errMsg,
			ts,
			execID,
			*event.NodeID,
		)
		return wrapDBErr("project node_failed", err)

	case core.EventNodeCancelled:
		if event.NodeID == nil {
			return nil
		}
		_, err := tx.ExecContext(
			ctx,
			`UPDATE node_executions SET status = ?, finished_at = ?
			 WHERE execution_id = ? AND node_id = ?`,
			core.NodeExecutionStatusCancelled.String(),
			ts,
			execID,
			*event.NodeID,
		)
		return wrapDBErr("project node_cancelled", err)

	default:
		return newInvalidStoredDataError(fmt.Sprintf("unknown execution event type %q", event.EventType))
	}
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanExecutionRow(row rowScanner) (core.Execution, error) {
	var (
		idStr          string
		wfIDStr        string
		statusStr      string
		triggerPayload sql.NullString
		errMsg         sql.NullString
		startedAtStr   sql.NullString
		finishedAtStr  sql.NullString
		createdAtStr   string
	)
	if err := row.Scan(
		&idStr,
		&wfIDStr,
		&statusStr,
		&triggerPayload,
		&errMsg,
		&startedAtStr,
		&finishedAtStr,
		&createdAtStr,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return core.Execution{}, err
		}
		return core.Execution{}, wrapDBErr("scan execution", err)
	}

	id, err := parseUUID(idStr, "executions.id")
	if err != nil {
		return core.Execution{}, err
	}
	wfID, err := parseUUID(wfIDStr, "executions.workflow_id")
	if err != nil {
		return core.Execution{}, err
	}
	status, err := core.ParseExecutionStatus(statusStr)
	if err != nil {
		return core.Execution{}, newInvalidStoredDataError(err.Error())
	}
	payload, err := parseOptionalJSON(triggerPayload, "executions.trigger_payload_json")
	if err != nil {
		return core.Execution{}, err
	}
	startedAt, err := parseOptionalTimestamp(startedAtStr, "executions.started_at")
	if err != nil {
		return core.Execution{}, err
	}
	finishedAt, err := parseOptionalTimestamp(finishedAtStr, "executions.finished_at")
	if err != nil {
		return core.Execution{}, err
	}
	createdAt, err := parseTimestamp(createdAtStr, "executions.created_at")
	if err != nil {
		return core.Execution{}, err
	}

	return core.Execution{
		ID:             id,
		WorkflowID:     wfID,
		Status:         status,
		TriggerPayload: payload,
		ErrorMessage:   ptrFromNullString(errMsg),
		StartedAt:      startedAt,
		FinishedAt:     finishedAt,
		CreatedAt:      createdAt,
	}, nil
}

func scanNodeExecutionRow(row rowScanner) (core.NodeExecution, error) {
	var (
		idStr         string
		execIDStr     string
		nodeID        string
		nodeType      string
		nodeLabel     string
		statusStr     string
		inputJSON     sql.NullString
		outputJSON    sql.NullString
		errMsg        sql.NullString
		startedAtStr  sql.NullString
		finishedAtStr sql.NullString
	)
	if err := row.Scan(
		&idStr,
		&execIDStr,
		&nodeID,
		&nodeType,
		&nodeLabel,
		&statusStr,
		&inputJSON,
		&outputJSON,
		&errMsg,
		&startedAtStr,
		&finishedAtStr,
	); err != nil {
		return core.NodeExecution{}, wrapDBErr("scan node execution", err)
	}

	id, err := parseUUID(idStr, "node_executions.id")
	if err != nil {
		return core.NodeExecution{}, err
	}
	execID, err := parseUUID(execIDStr, "node_executions.execution_id")
	if err != nil {
		return core.NodeExecution{}, err
	}
	status, err := core.ParseNodeExecutionStatus(statusStr)
	if err != nil {
		return core.NodeExecution{}, newInvalidStoredDataError(err.Error())
	}
	input, err := parseOptionalJSON(inputJSON, "node_executions.input_json")
	if err != nil {
		return core.NodeExecution{}, err
	}
	output, err := parseOptionalJSON(outputJSON, "node_executions.output_json")
	if err != nil {
		return core.NodeExecution{}, err
	}
	startedAt, err := parseOptionalTimestamp(startedAtStr, "node_executions.started_at")
	if err != nil {
		return core.NodeExecution{}, err
	}
	finishedAt, err := parseOptionalTimestamp(finishedAtStr, "node_executions.finished_at")
	if err != nil {
		return core.NodeExecution{}, err
	}

	return core.NodeExecution{
		ID:           id,
		ExecutionID:  execID,
		NodeID:       nodeID,
		NodeType:     nodeType,
		NodeLabel:    nodeLabel,
		Status:       status,
		Input:        input,
		Output:       output,
		ErrorMessage: ptrFromNullString(errMsg),
		StartedAt:    startedAt,
		FinishedAt:   finishedAt,
	}, nil
}

func extractPayloadFieldNullString(payload json.RawMessage, key string) sql.NullString {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(payload, &fields); err != nil || fields == nil {
		return sql.NullString{}
	}
	raw, ok := fields[key]
	if !ok {
		return sql.NullString{}
	}
	return sql.NullString{String: string(raw), Valid: true}
}

func extractPayloadString(payload json.RawMessage, key, fallback string) string {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(payload, &fields); err != nil || fields == nil {
		return fallback
	}
	raw, ok := fields[key]
	if !ok {
		return fallback
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '"' {
		return fallback
	}
	var val string
	if err := json.Unmarshal(trimmed, &val); err != nil {
		return fallback
	}
	return val
}
