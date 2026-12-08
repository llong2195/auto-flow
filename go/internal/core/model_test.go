package core_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/autoflow/autoflow-go/internal/core"
	"github.com/google/uuid"
)

func TestWorkflowJSONRoundtrip(t *testing.T) {
	trigger := core.NewWorkflowNode("n1", core.ManualTriggerType, "Start", json.RawMessage(`{}`))
	logNode := core.NewWorkflowNode(
		"n2",
		"log",
		"Log Output",
		json.RawMessage(`{"level":"info","message":"done"}`),
	)
	edge := core.NewWorkflowEdge("e1", "n1", "n2")
	wf := core.NewWorkflow("Test Flow", "Demo workflow", []core.WorkflowNode{trigger, logNode}, []core.WorkflowEdge{edge})

	raw, err := json.Marshal(wf)
	if err != nil {
		t.Fatalf("marshal workflow: %v", err)
	}

	var decoded core.Workflow
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal workflow: %v", err)
	}

	if !reflect.DeepEqual(wf, decoded) {
		t.Fatalf("workflow mismatch after JSON roundtrip:\ngot:  %+v\nwant: %+v", decoded, wf)
	}
}

func TestWorkflowJSONDefaultsOmittedFields(t *testing.T) {
	input := `{
		"id": "550e8400-e29b-41d4-a716-446655440000",
		"name": "Defaults",
		"nodes": [
			{"id": "n1", "node_type": "manual_trigger", "label": "Start"}
		],
		"edges": [
			{"id": "e1", "source_node_id": "n1", "target_node_id": "n1"}
		],
		"created_at": "2026-12-02T10:00:00Z",
		"updated_at": "2026-12-02T10:00:00Z"
	}`

	var wf core.Workflow
	if err := json.Unmarshal([]byte(input), &wf); err != nil {
		t.Fatalf("unmarshal workflow: %v", err)
	}

	if string(wf.Nodes[0].Config) != "{}" {
		t.Fatalf("expected default config '{}', got %s", wf.Nodes[0].Config)
	}
	if wf.Edges[0].SourceHandle != core.DefaultHandle {
		t.Fatalf("expected default source_handle %q, got %q", core.DefaultHandle, wf.Edges[0].SourceHandle)
	}
	if wf.Edges[0].TargetHandle != core.DefaultHandle {
		t.Fatalf("expected default target_handle %q, got %q", core.DefaultHandle, wf.Edges[0].TargetHandle)
	}
}

func TestExecutionAndNodeStatusSerializeAsSnakeCase(t *testing.T) {
	b, err := json.Marshal(core.ExecutionStatusPending)
	if err != nil || string(b) != `"pending"` {
		t.Fatalf("ExecutionStatusPending = %s, err=%v", b, err)
	}
	b, err = json.Marshal(core.ExecutionStatusCancelled)
	if err != nil || string(b) != `"cancelled"` {
		t.Fatalf("ExecutionStatusCancelled = %s, err=%v", b, err)
	}
	b, err = json.Marshal(core.NodeExecutionStatusSkipped)
	if err != nil || string(b) != `"skipped"` {
		t.Fatalf("NodeExecutionStatusSkipped = %s, err=%v", b, err)
	}

	parsedExec, err := core.ParseExecutionStatus("running")
	if err != nil || parsedExec != core.ExecutionStatusRunning {
		t.Fatalf("ParseExecutionStatus(running) = %q, err=%v", parsedExec, err)
	}
	parsedNode, err := core.ParseNodeExecutionStatus("failed")
	if err != nil || parsedNode != core.NodeExecutionStatusFailed {
		t.Fatalf("ParseNodeExecutionStatus(failed) = %q, err=%v", parsedNode, err)
	}

	if !core.ExecutionStatusCompleted.IsTerminal() {
		t.Fatal("expected ExecutionStatusCompleted to be terminal")
	}
	if core.ExecutionStatusRunning.IsTerminal() {
		t.Fatal("expected ExecutionStatusRunning not to be terminal")
	}
	if !core.NodeExecutionStatusSkipped.IsTerminal() {
		t.Fatal("expected NodeExecutionStatusSkipped to be terminal")
	}

	var badStatus core.ExecutionStatus
	if err := json.Unmarshal([]byte(`"bogus"`), &badStatus); err == nil {
		t.Fatal("expected error decoding invalid execution status")
	}
}

func TestExecutionEventJSONRoundtrip(t *testing.T) {
	execID := uuid.New()
	nodeID := "n1"
	event := core.NewExecutionEvent(
		execID,
		1,
		core.EventNodeCompleted,
		&nodeID,
		json.RawMessage(`{"active_port":"default"}`),
	)

	rawBytes, err := json.Marshal(event)
	if err != nil {
		t.Fatalf("marshal event: %v", err)
	}

	var rawMap map[string]any
	if err := json.Unmarshal(rawBytes, &rawMap); err != nil {
		t.Fatalf("unmarshal event map: %v", err)
	}
	if rawMap["event_type"] != "node_completed" {
		t.Fatalf("event_type = %v, want node_completed", rawMap["event_type"])
	}
	if rawMap["event_seq"] != float64(1) {
		t.Fatalf("event_seq = %v, want 1", rawMap["event_seq"])
	}

	var decoded core.ExecutionEvent
	if err := json.Unmarshal(rawBytes, &decoded); err != nil {
		t.Fatalf("unmarshal event: %v", err)
	}
	if !reflect.DeepEqual(event, decoded) {
		t.Fatalf("event mismatch:\ngot:  %+v\nwant: %+v", decoded, event)
	}
	if !core.EventExecutionCompleted.IsTerminalExecutionEvent() {
		t.Fatal("expected EventExecutionCompleted to be terminal")
	}
	if core.EventNodeStarted.IsTerminalExecutionEvent() {
		t.Fatal("expected EventNodeStarted not to be terminal")
	}
}

func TestErrorSentinelsAndWrapping(t *testing.T) {
	nf := core.NewNotFoundError("workflow", "abc")
	if !errors.Is(nf, core.ErrNotFound) {
		t.Fatal("expected NotFoundError to match ErrNotFound")
	}

	enf := core.NewExecutorNotFoundError("custom")
	if !errors.Is(enf, core.ErrExecutorNotFound) {
		t.Fatal("expected ExecutorNotFoundError to match ErrExecutorNotFound")
	}

	ic := core.NewInvalidConfigError("missing url")
	if !errors.Is(ic, core.ErrInvalidConfig) {
		t.Fatal("expected NewInvalidConfigError to match ErrInvalidConfig")
	}

	ef := core.NewExecutionFailedError("boom")
	if !errors.Is(ef, core.ErrExecutionFailed) {
		t.Fatal("expected NewExecutionFailedError to match ErrExecutionFailed")
	}
	var nodeErr *core.NodeError
	if !errors.As(ef, &nodeErr) || nodeErr.Message != "boom" {
		t.Fatalf("expected errors.As(*core.NodeError) with message 'boom', got %+v", nodeErr)
	}
}
