// Package core defines AutoFlow's domain models, error types, node contracts,
// DAG structural validator, and asynchronous execution engine.
//
// It is intentionally independent of databases, HTTP frameworks, and concrete
// node implementations.
package core

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
)

const (
	// DefaultHandle is the default port/handle name used by single-output and single-input nodes.
	DefaultHandle = "default"
	// ManualTriggerType is the node_type identifier for the MVP manual entry point node.
	ManualTriggerType = "manual_trigger"
)

// Workflow represents a workflow definition modeled as a Directed Acyclic Graph (DAG).
type Workflow struct {
	ID          uuid.UUID      `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Nodes       []WorkflowNode `json:"nodes"`
	Edges       []WorkflowEdge `json:"edges"`
	CreatedAt   time.Time      `json:"created_at"`
	UpdatedAt   time.Time      `json:"updated_at"`
}

// NewWorkflow creates a new Workflow with a generated UUID and current UTC timestamps.
func NewWorkflow(name, description string, nodes []WorkflowNode, edges []WorkflowEdge) Workflow {
	if nodes == nil {
		nodes = []WorkflowNode{}
	}
	if edges == nil {
		edges = []WorkflowEdge{}
	}
	// Strip monotonic clock via Round(0) so JSON round-trips match with DeepEqual.
	now := time.Now().UTC().Round(0)
	return Workflow{
		ID:          uuid.New(),
		Name:        name,
		Description: description,
		Nodes:       nodes,
		Edges:       edges,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
}

// UnmarshalJSON ensures omitted or null node/edge slices decode as non-nil empty slices.
func (w *Workflow) UnmarshalJSON(data []byte) error {
	type rawWorkflow struct {
		ID          uuid.UUID      `json:"id"`
		Name        string         `json:"name"`
		Description string         `json:"description"`
		Nodes       []WorkflowNode `json:"nodes"`
		Edges       []WorkflowEdge `json:"edges"`
		CreatedAt   time.Time      `json:"created_at"`
		UpdatedAt   time.Time      `json:"updated_at"`
	}
	var raw rawWorkflow
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if raw.Nodes == nil {
		raw.Nodes = []WorkflowNode{}
	}
	if raw.Edges == nil {
		raw.Edges = []WorkflowEdge{}
	}
	*w = Workflow(raw)
	return nil
}

// WorkflowNode is a single processing step (vertex) inside a Workflow.
type WorkflowNode struct {
	ID        string          `json:"id"`
	NodeType  string          `json:"node_type"`
	Label     string          `json:"label"`
	PositionX float64         `json:"position_x"`
	PositionY float64         `json:"position_y"`
	Config    json.RawMessage `json:"config"`
}

// NewWorkflowNode creates a WorkflowNode at position (0.0, 0.0), defaulting empty config to `{}`.
func NewWorkflowNode(id, nodeType, label string, config json.RawMessage) WorkflowNode {
	if len(config) == 0 {
		config = json.RawMessage("{}")
	}
	return WorkflowNode{
		ID:        id,
		NodeType:  nodeType,
		Label:     label,
		PositionX: 0,
		PositionY: 0,
		Config:    config,
	}
}

// UnmarshalJSON defaults an omitted config field to `{}` while preserving explicit JSON values.
func (n *WorkflowNode) UnmarshalJSON(data []byte) error {
	type rawWorkflowNode struct {
		ID        string          `json:"id"`
		NodeType  string          `json:"node_type"`
		Label     string          `json:"label"`
		PositionX float64         `json:"position_x"`
		PositionY float64         `json:"position_y"`
		Config    json.RawMessage `json:"config"`
	}
	var raw rawWorkflowNode
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if len(raw.Config) == 0 {
		raw.Config = json.RawMessage("{}")
	}
	*n = WorkflowNode(raw)
	return nil
}

// WorkflowEdge is a directed connection from a source node's output handle to a target node's input handle.
type WorkflowEdge struct {
	ID           string `json:"id"`
	SourceNodeID string `json:"source_node_id"`
	SourceHandle string `json:"source_handle"`
	TargetNodeID string `json:"target_node_id"`
	TargetHandle string `json:"target_handle"`
}

// NewWorkflowEdge creates a directed edge using "default" handles on both ends.
func NewWorkflowEdge(id, sourceNodeID, targetNodeID string) WorkflowEdge {
	return WorkflowEdge{
		ID:           id,
		SourceNodeID: sourceNodeID,
		SourceHandle: DefaultHandle,
		TargetNodeID: targetNodeID,
		TargetHandle: DefaultHandle,
	}
}

// WithSourceHandle returns a copy of the edge with SourceHandle overridden.
func (e WorkflowEdge) WithSourceHandle(handle string) WorkflowEdge {
	e.SourceHandle = handle
	return e
}

// UnmarshalJSON defaults omitted source_handle and target_handle fields to "default".
func (e *WorkflowEdge) UnmarshalJSON(data []byte) error {
	type rawWorkflowEdge struct {
		ID           string  `json:"id"`
		SourceNodeID string  `json:"source_node_id"`
		SourceHandle *string `json:"source_handle"`
		TargetNodeID string  `json:"target_node_id"`
		TargetHandle *string `json:"target_handle"`
	}
	var raw rawWorkflowEdge
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	srcHandle := DefaultHandle
	if raw.SourceHandle != nil {
		srcHandle = *raw.SourceHandle
	}
	dstHandle := DefaultHandle
	if raw.TargetHandle != nil {
		dstHandle = *raw.TargetHandle
	}
	*e = WorkflowEdge{
		ID:           raw.ID,
		SourceNodeID: raw.SourceNodeID,
		SourceHandle: srcHandle,
		TargetNodeID: raw.TargetNodeID,
		TargetHandle: dstHandle,
	}
	return nil
}

// ExecutionStatus represents the lifecycle status of a workflow Execution.
type ExecutionStatus string

const (
	ExecutionStatusPending   ExecutionStatus = "pending"
	ExecutionStatusRunning   ExecutionStatus = "running"
	ExecutionStatusCompleted ExecutionStatus = "completed"
	ExecutionStatusFailed    ExecutionStatus = "failed"
	ExecutionStatusCancelled ExecutionStatus = "cancelled"
)

// String returns the canonical snake_case representation.
func (s ExecutionStatus) String() string {
	return string(s)
}

// IsTerminal reports whether the execution has reached a final state.
func (s ExecutionStatus) IsTerminal() bool {
	switch s {
	case ExecutionStatusCompleted, ExecutionStatusFailed, ExecutionStatusCancelled:
		return true
	default:
		return false
	}
}

// IsValid reports whether s is a recognized ExecutionStatus value.
func (s ExecutionStatus) IsValid() bool {
	switch s {
	case ExecutionStatusPending, ExecutionStatusRunning, ExecutionStatusCompleted, ExecutionStatusFailed, ExecutionStatusCancelled:
		return true
	default:
		return false
	}
}

// ParseExecutionStatus converts a string into an ExecutionStatus.
func ParseExecutionStatus(raw string) (ExecutionStatus, error) {
	s := ExecutionStatus(raw)
	if !s.IsValid() {
		return "", fmt.Errorf("unknown execution status: %s", raw)
	}
	return s, nil
}

// UnmarshalJSON validates that the decoded string is a known ExecutionStatus.
func (s *ExecutionStatus) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	parsed, err := ParseExecutionStatus(raw)
	if err != nil {
		return err
	}
	*s = parsed
	return nil
}

// NodeExecutionStatus represents the lifecycle status of a single NodeExecution.
type NodeExecutionStatus string

const (
	NodeExecutionStatusPending   NodeExecutionStatus = "pending"
	NodeExecutionStatusRunning   NodeExecutionStatus = "running"
	NodeExecutionStatusCompleted NodeExecutionStatus = "completed"
	NodeExecutionStatusFailed    NodeExecutionStatus = "failed"
	NodeExecutionStatusSkipped   NodeExecutionStatus = "skipped"
	NodeExecutionStatusCancelled NodeExecutionStatus = "cancelled"
)

// String returns the canonical snake_case representation.
func (s NodeExecutionStatus) String() string {
	return string(s)
}

// IsTerminal reports whether the node execution will not transition further.
func (s NodeExecutionStatus) IsTerminal() bool {
	switch s {
	case NodeExecutionStatusCompleted, NodeExecutionStatusFailed, NodeExecutionStatusSkipped, NodeExecutionStatusCancelled:
		return true
	default:
		return false
	}
}

// IsValid reports whether s is a recognized NodeExecutionStatus value.
func (s NodeExecutionStatus) IsValid() bool {
	switch s {
	case NodeExecutionStatusPending, NodeExecutionStatusRunning, NodeExecutionStatusCompleted, NodeExecutionStatusFailed, NodeExecutionStatusSkipped, NodeExecutionStatusCancelled:
		return true
	default:
		return false
	}
}

// ParseNodeExecutionStatus converts a string into a NodeExecutionStatus.
func ParseNodeExecutionStatus(raw string) (NodeExecutionStatus, error) {
	s := NodeExecutionStatus(raw)
	if !s.IsValid() {
		return "", fmt.Errorf("unknown node execution status: %s", raw)
	}
	return s, nil
}

// UnmarshalJSON validates that the decoded string is a known NodeExecutionStatus.
func (s *NodeExecutionStatus) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	parsed, err := ParseNodeExecutionStatus(raw)
	if err != nil {
		return err
	}
	*s = parsed
	return nil
}

// Execution represents a single run of a Workflow.
type Execution struct {
	ID             uuid.UUID       `json:"id"`
	WorkflowID     uuid.UUID       `json:"workflow_id"`
	Status         ExecutionStatus `json:"status"`
	TriggerPayload json.RawMessage `json:"trigger_payload"`
	ErrorMessage   *string         `json:"error_message"`
	StartedAt      *time.Time      `json:"started_at"`
	FinishedAt     *time.Time      `json:"finished_at"`
	CreatedAt      time.Time       `json:"created_at"`
}

// NewExecution initializes a new Execution in the pending state.
func NewExecution(workflowID uuid.UUID, triggerPayload json.RawMessage) Execution {
	return Execution{
		ID:             uuid.New(),
		WorkflowID:     workflowID,
		Status:         ExecutionStatusPending,
		TriggerPayload: triggerPayload,
		CreatedAt:      time.Now().UTC().Round(0),
	}
}

// NodeExecution records the runtime state, input, output, and error for one node within an Execution.
//
// It stores a snapshot of NodeType and NodeLabel so historical runs remain readable
// even if the parent workflow definition is edited or nodes are removed later.
type NodeExecution struct {
	ID           uuid.UUID           `json:"id"`
	ExecutionID  uuid.UUID           `json:"execution_id"`
	NodeID       string              `json:"node_id"`
	NodeType     string              `json:"node_type"`
	NodeLabel    string              `json:"node_label"`
	Status       NodeExecutionStatus `json:"status"`
	Input        json.RawMessage     `json:"input"`
	Output       json.RawMessage     `json:"output"`
	ErrorMessage *string             `json:"error_message"`
	StartedAt    *time.Time          `json:"started_at"`
	FinishedAt   *time.Time          `json:"finished_at"`
}

// NewNodeExecutionFromWorkflowNode creates an initial pending NodeExecution snapshot from a WorkflowNode.
func NewNodeExecutionFromWorkflowNode(executionID uuid.UUID, node WorkflowNode) NodeExecution {
	return NodeExecution{
		ID:          uuid.New(),
		ExecutionID: executionID,
		NodeID:      node.ID,
		NodeType:    node.NodeType,
		NodeLabel:   node.Label,
		Status:      NodeExecutionStatusPending,
	}
}

// ExecutionEventType discriminates lifecycle events emitted by ExecutionEngine.
type ExecutionEventType string

const (
	EventExecutionStarted   ExecutionEventType = "execution_started"
	EventNodeStarted        ExecutionEventType = "node_started"
	EventNodeCompleted      ExecutionEventType = "node_completed"
	EventNodeSkipped        ExecutionEventType = "node_skipped"
	EventNodeFailed         ExecutionEventType = "node_failed"
	EventNodeCancelled      ExecutionEventType = "node_cancelled"
	EventExecutionCompleted ExecutionEventType = "execution_completed"
	EventExecutionFailed    ExecutionEventType = "execution_failed"
	EventExecutionCancelled ExecutionEventType = "execution_cancelled"
)

// String returns the canonical snake_case event name.
func (t ExecutionEventType) String() string {
	return string(t)
}

// IsTerminalExecutionEvent reports whether this event concludes the execution event stream.
func (t ExecutionEventType) IsTerminalExecutionEvent() bool {
	switch t {
	case EventExecutionCompleted, EventExecutionFailed, EventExecutionCancelled:
		return true
	default:
		return false
	}
}

// IsValid reports whether t is a recognized ExecutionEventType value.
func (t ExecutionEventType) IsValid() bool {
	switch t {
	case EventExecutionStarted,
		EventNodeStarted,
		EventNodeCompleted,
		EventNodeSkipped,
		EventNodeFailed,
		EventNodeCancelled,
		EventExecutionCompleted,
		EventExecutionFailed,
		EventExecutionCancelled:
		return true
	default:
		return false
	}
}

// ParseExecutionEventType converts a string into an ExecutionEventType.
func ParseExecutionEventType(raw string) (ExecutionEventType, error) {
	t := ExecutionEventType(raw)
	if !t.IsValid() {
		return "", fmt.Errorf("unknown execution event type: %s", raw)
	}
	return t, nil
}

// UnmarshalJSON validates that the decoded string is a known ExecutionEventType.
func (t *ExecutionEventType) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	parsed, err := ParseExecutionEventType(raw)
	if err != nil {
		return err
	}
	*t = parsed
	return nil
}

// ExecutionEvent is an ordered event emitted during workflow execution for persistence and SSE streaming.
type ExecutionEvent struct {
	ExecutionID uuid.UUID          `json:"execution_id"`
	EventSeq    uint64             `json:"event_seq"`
	EventType   ExecutionEventType `json:"event_type"`
	NodeID      *string            `json:"node_id"`
	Payload     json.RawMessage    `json:"payload"`
	CreatedAt   time.Time          `json:"created_at"`
}

// NewExecutionEvent creates an ExecutionEvent stamped with the current UTC time.
func NewExecutionEvent(
	executionID uuid.UUID,
	eventSeq uint64,
	eventType ExecutionEventType,
	nodeID *string,
	payload json.RawMessage,
) ExecutionEvent {
	if len(payload) == 0 {
		payload = json.RawMessage("{}")
	}
	return ExecutionEvent{
		ExecutionID: executionID,
		EventSeq:    eventSeq,
		EventType:   eventType,
		NodeID:      nodeID,
		Payload:     payload,
		CreatedAt:   time.Now().UTC().Round(0),
	}
}
