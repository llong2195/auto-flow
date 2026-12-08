package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/google/uuid"
)

// cancelGracePeriod limits how long the engine waits for in-flight goroutines to observe
// cancellation before marking remaining active/pending nodes as cancelled.
const cancelGracePeriod = 2 * time.Second

// ExecutionSummary holds the terminal status, per-node statuses, node outputs,
// and optional root failure message produced by ExecutionEngine.Execute.
type ExecutionSummary struct {
	ExecutionID  uuid.UUID                      `json:"execution_id"`
	WorkflowID   uuid.UUID                      `json:"workflow_id"`
	Status       ExecutionStatus                `json:"status"`
	NodeStatuses map[string]NodeExecutionStatus `json:"node_statuses"`
	Outputs      map[string]json.RawMessage     `json:"outputs"`
	ErrorMessage *string                        `json:"error_message"`
}

type edgeState uint8

const (
	edgeUnresolved edgeState = iota
	edgeActivated
	edgeDeactivated
)

// ExecutionEngine orchestrates concurrent DAG workflow runs using a NodeResolver.
//
// All state transitions are emitted sequentially as ExecutionEvent messages over
// an event channel; the engine itself performs no database or HTTP I/O.
type ExecutionEngine struct {
	resolver NodeResolver
}

// NewExecutionEngine creates an ExecutionEngine backed by resolver.
func NewExecutionEngine(resolver NodeResolver) *ExecutionEngine {
	return &ExecutionEngine{resolver: resolver}
}

type nodeTaskResult struct {
	nodeID string
	output NodeOutput
	err    error
}

// Execute validates wf and runs its DAG to completion, fail-fast failure, or cancellation.
func (e *ExecutionEngine) Execute(
	ctx context.Context,
	executionID uuid.UUID,
	wf Workflow,
	triggerPayload json.RawMessage,
	eventCh chan<- ExecutionEvent,
) (ExecutionSummary, error) {
	if err := ValidateWorkflowWithResolver(wf, e.resolver); err != nil {
		return ExecutionSummary{}, err
	}
	if eventCh == nil {
		return ExecutionSummary{}, ErrEventChannelClosed
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if len(triggerPayload) == 0 {
		triggerPayload = json.RawMessage("null")
	}

	rt := newExecutionRuntime(executionID, wf, triggerPayload, e.resolver, eventCh)
	return rt.run(ctx)
}

// executionRuntime is exclusively owned and mutated by the Execute coordinator goroutine.
// Worker goroutines receive cloned inputs and report results solely over resCh, avoiding
// shared mutable state across goroutines.
type executionRuntime struct {
	executionID    uuid.UUID
	workflow       Workflow
	triggerPayload json.RawMessage
	resolver       NodeResolver
	eventCh        chan<- ExecutionEvent
	eventSeq       uint64

	nodesByID     map[string]WorkflowNode
	incomingEdges map[string][]int
	outgoingEdges map[string][]int
	edgeStates    []edgeState

	nodeStatuses map[string]NodeExecutionStatus
	outputs      map[string]json.RawMessage
	firstError   *string
	inFlight     int
}

func newExecutionRuntime(
	executionID uuid.UUID,
	wf Workflow,
	triggerPayload json.RawMessage,
	resolver NodeResolver,
	eventCh chan<- ExecutionEvent,
) *executionRuntime {
	nodesByID := make(map[string]WorkflowNode, len(wf.Nodes))
	incomingEdges := make(map[string][]int, len(wf.Nodes))
	outgoingEdges := make(map[string][]int, len(wf.Nodes))
	nodeStatuses := make(map[string]NodeExecutionStatus, len(wf.Nodes))

	for _, node := range wf.Nodes {
		nodesByID[node.ID] = node
		incomingEdges[node.ID] = nil
		outgoingEdges[node.ID] = nil
		nodeStatuses[node.ID] = NodeExecutionStatusPending
	}

	for idx, edge := range wf.Edges {
		outgoingEdges[edge.SourceNodeID] = append(outgoingEdges[edge.SourceNodeID], idx)
		incomingEdges[edge.TargetNodeID] = append(incomingEdges[edge.TargetNodeID], idx)
	}

	return &executionRuntime{
		executionID:    executionID,
		workflow:       wf,
		triggerPayload: bytes.Clone(triggerPayload),
		resolver:       resolver,
		eventCh:        eventCh,
		nodesByID:      nodesByID,
		incomingEdges:  incomingEdges,
		outgoingEdges:  outgoingEdges,
		edgeStates:     make([]edgeState, len(wf.Edges)),
		nodeStatuses:   nodeStatuses,
		outputs:        make(map[string]json.RawMessage),
	}
}

func (r *executionRuntime) emit(
	eventType ExecutionEventType,
	nodeID *string,
	payload any,
) (err error) {
	r.eventSeq++
	rawPayload, marshalErr := json.Marshal(payload)
	if marshalErr != nil {
		rawPayload = json.RawMessage("{}")
	}
	ev := NewExecutionEvent(r.executionID, r.eventSeq, eventType, nodeID, rawPayload)

	// Guard against unexpected consumer-side channel close without panicking the server process.
	defer func() {
		if rec := recover(); rec != nil {
			err = ErrEventChannelClosed
		}
	}()
	r.eventCh <- ev
	return nil
}

func (r *executionRuntime) run(parentCtx context.Context) (ExecutionSummary, error) {
	if parentCtx.Err() != nil {
		if err := r.cancelRemainingNodes(); err != nil {
			return ExecutionSummary{}, err
		}
		return r.finishCancelled()
	}

	if err := r.emit(EventExecutionStarted, nil, map[string]any{
		"workflow_id": r.workflow.ID,
		"started_at":  time.Now().UTC().Format(time.RFC3339Nano),
	}); err != nil {
		return ExecutionSummary{}, err
	}

	// activeCtx inherits external cancellation from parentCtx and also lets fail-fast
	// cancel sibling running branches without mutating parentCtx.
	activeCtx, activeCancel := context.WithCancel(parentCtx)
	defer activeCancel()

	// Buffer sized to node count guarantees worker goroutines never block on send even if
	// the grace period expires during drain.
	resCh := make(chan nodeTaskResult, len(r.workflow.Nodes))

	for _, node := range r.workflow.Nodes {
		if len(r.incomingEdges[node.ID]) == 0 {
			if err := r.spawnNode(activeCtx, node.ID, resCh); err != nil {
				return ExecutionSummary{}, err
			}
		}
	}

	for r.inFlight > 0 {
		// Prioritize external cancellation when both parentCtx.Done() and resCh are ready.
		if parentCtx.Err() != nil {
			activeCancel()
			break
		}

		select {
		case <-parentCtx.Done():
			activeCancel()
		case res := <-resCh:
			r.inFlight--
			if err := r.handleTaskResult(activeCtx, activeCancel, res, resCh); err != nil {
				return ExecutionSummary{}, err
			}
		}

		if activeCtx.Err() != nil {
			break
		}
	}

	if r.inFlight > 0 {
		if err := r.drainInflightTasks(activeCtx, resCh); err != nil {
			return ExecutionSummary{}, err
		}
	}

	if r.firstError != nil {
		if err := r.cancelRemainingNodes(); err != nil {
			return ExecutionSummary{}, err
		}
		errMsg := *r.firstError
		if err := r.emit(EventExecutionFailed, nil, map[string]any{
			"error":       errMsg,
			"finished_at": time.Now().UTC().Format(time.RFC3339Nano),
		}); err != nil {
			return ExecutionSummary{}, err
		}
		return r.buildSummary(ExecutionStatusFailed, &errMsg), nil
	}

	if parentCtx.Err() != nil {
		if err := r.cancelRemainingNodes(); err != nil {
			return ExecutionSummary{}, err
		}
		return r.finishCancelled()
	}

	if err := r.emit(EventExecutionCompleted, nil, map[string]any{
		"finished_at": time.Now().UTC().Format(time.RFC3339Nano),
	}); err != nil {
		return ExecutionSummary{}, err
	}
	return r.buildSummary(ExecutionStatusCompleted, nil), nil
}

func (r *executionRuntime) handleTaskResult(
	activeCtx context.Context,
	activeCancel context.CancelFunc,
	res nodeTaskResult,
	resCh chan<- nodeTaskResult,
) error {
	if res.err == nil {
		return r.onNodeCompleted(activeCtx, res.nodeID, res.output, resCh)
	}
	if isNodeCancelledErr(res.err, activeCtx) {
		return r.markNodeCancelled(res.nodeID)
	}

	errMsg := res.err.Error()
	r.nodeStatuses[res.nodeID] = NodeExecutionStatusFailed
	nodeID := res.nodeID
	if err := r.emit(EventNodeFailed, &nodeID, map[string]any{
		"error":       errMsg,
		"finished_at": time.Now().UTC().Format(time.RFC3339Nano),
	}); err != nil {
		return err
	}

	// Fail-fast: record only the root error and cancel sibling running branches.
	if r.firstError == nil {
		r.firstError = &errMsg
		activeCancel()
	}
	return nil
}

func (r *executionRuntime) onNodeCompleted(
	activeCtx context.Context,
	nodeID string,
	output NodeOutput,
	resCh chan<- nodeTaskResult,
) error {
	if err := r.recordNodeCompleted(nodeID, output); err != nil {
		return err
	}

	// Resolve outgoing edges based on whether their source_handle matches output.ActivePort.
	outIndices := r.outgoingEdges[nodeID]
	candidates := make([]string, 0, len(outIndices))
	for _, edgeIdx := range outIndices {
		edge := r.workflow.Edges[edgeIdx]
		if edge.SourceHandle == output.ActivePort {
			r.edgeStates[edgeIdx] = edgeActivated
		} else {
			r.edgeStates[edgeIdx] = edgeDeactivated
		}
		candidates = append(candidates, edge.TargetNodeID)
	}

	readyNodes, err := r.propagateSkipsAndFindReady(candidates)
	if err != nil {
		return err
	}

	if activeCtx.Err() == nil {
		for _, targetID := range readyNodes {
			if err := r.spawnNode(activeCtx, targetID, resCh); err != nil {
				return err
			}
		}
	}
	return nil
}

// propagateSkipsAndFindReady evaluates downstream nodes after edge resolution:
//   - Nodes whose incoming edges are all deactivated become Skipped and cascade downstream.
//   - Nodes with all incoming edges resolved and >= 1 activated edge are returned as ready.
func (r *executionRuntime) propagateSkipsAndFindReady(initialCandidates []string) ([]string, error) {
	queue := make([]string, 0, len(initialCandidates))
	queued := make(map[string]struct{}, len(initialCandidates))
	for _, target := range initialCandidates {
		if _, seen := queued[target]; !seen {
			queued[target] = struct{}{}
			queue = append(queue, target)
		}
	}

	var readyNodes []string

	for len(queue) > 0 {
		nodeID := queue[0]
		queue = queue[1:]

		if r.nodeStatuses[nodeID] != NodeExecutionStatusPending {
			continue
		}

		inIndices := r.incomingEdges[nodeID]
		anyUnresolved := false
		anyActivated := false
		for _, idx := range inIndices {
			switch r.edgeStates[idx] {
			case edgeUnresolved:
				anyUnresolved = true
			case edgeActivated:
				anyActivated = true
			}
		}

		if anyUnresolved {
			continue
		}
		if anyActivated {
			readyNodes = append(readyNodes, nodeID)
			continue
		}

		// Every incoming branch was deactivated -> mark Skipped and cascade to outgoing edges.
		r.nodeStatuses[nodeID] = NodeExecutionStatusSkipped
		idCopy := nodeID
		if err := r.emit(EventNodeSkipped, &idCopy, map[string]any{
			"reason": "all incoming branches deactivated",
		}); err != nil {
			return nil, err
		}

		for _, outIdx := range r.outgoingEdges[nodeID] {
			r.edgeStates[outIdx] = edgeDeactivated
			nextTarget := r.workflow.Edges[outIdx].TargetNodeID
			if _, seen := queued[nextTarget]; !seen {
				queued[nextTarget] = struct{}{}
				queue = append(queue, nextTarget)
			}
		}
	}

	return readyNodes, nil
}

func (r *executionRuntime) spawnNode(
	activeCtx context.Context,
	nodeID string,
	resCh chan<- nodeTaskResult,
) error {
	node, ok := r.nodesByID[nodeID]
	if !ok {
		return nil
	}

	var exec NodeExecutor
	if r.resolver != nil {
		exec, ok = r.resolver.Get(node.NodeType)
	}
	if !ok {
		return NewExecutorNotFoundError(node.NodeType)
	}

	input := r.buildNodeInput(nodeID)
	r.nodeStatuses[node.ID] = NodeExecutionStatusRunning

	idCopy := node.ID
	if err := r.emit(EventNodeStarted, &idCopy, map[string]any{
		"node_type":  node.NodeType,
		"input":      input.Data,
		"started_at": time.Now().UTC().Format(time.RFC3339Nano),
	}); err != nil {
		return err
	}

	cfg := cloneRawJSON(node.Config, "{}")
	nodeCtx := NodeContext{
		ExecutionID: r.executionID,
		NodeID:      node.ID,
		Config:      cfg,
	}

	r.inFlight++
	go func(executor NodeExecutor, nc NodeContext, in NodeInput) {
		var (
			out NodeOutput
			err error
		)
		defer func() {
			if rec := recover(); rec != nil {
				err = fmt.Errorf("node task panicked: %v", rec)
			}
			resCh <- nodeTaskResult{
				nodeID: nc.NodeID,
				output: out,
				err:    err,
			}
		}()
		out, err = executor.Execute(activeCtx, nc, in)
	}(exec, nodeCtx, input)

	return nil
}

func (r *executionRuntime) buildNodeInput(nodeID string) NodeInput {
	inIndices := r.incomingEdges[nodeID]
	var activeParents []WorkflowEdge
	for _, idx := range inIndices {
		if r.edgeStates[idx] == edgeActivated {
			activeParents = append(activeParents, r.workflow.Edges[idx])
		}
	}

	var data json.RawMessage
	switch len(activeParents) {
	case 0:
		data = bytes.Clone(r.triggerPayload)
	case 1:
		if val, ok := r.outputs[activeParents[0].SourceNodeID]; ok && len(val) > 0 {
			data = bytes.Clone(val)
		} else {
			data = json.RawMessage("null")
		}
	default:
		merged := make(map[string]json.RawMessage, len(activeParents))
		for _, edge := range activeParents {
			if val, ok := r.outputs[edge.SourceNodeID]; ok && len(val) > 0 {
				merged[edge.SourceNodeID] = bytes.Clone(val)
			}
		}
		raw, err := json.Marshal(merged)
		if err != nil {
			data = json.RawMessage("{}")
		} else {
			data = raw
		}
	}

	if len(data) == 0 {
		data = json.RawMessage("null")
	}

	upstream := make(map[string]json.RawMessage, len(r.outputs))
	for k, v := range r.outputs {
		upstream[k] = bytes.Clone(v)
	}

	return NodeInput{
		Data:            data,
		UpstreamOutputs: upstream,
	}
}

func (r *executionRuntime) drainInflightTasks(
	activeCtx context.Context,
	resCh <-chan nodeTaskResult,
) error {
	timer := time.NewTimer(cancelGracePeriod)
	defer timer.Stop()

	for r.inFlight > 0 {
		select {
		case res := <-resCh:
			r.inFlight--
			if res.err == nil {
				// A sibling node completed just before observing cancellation.
				if err := r.recordNodeCompleted(res.nodeID, res.output); err != nil {
					return err
				}
			} else if isNodeCancelledErr(res.err, activeCtx) {
				if err := r.markNodeCancelled(res.nodeID); err != nil {
					return err
				}
			} else {
				errMsg := res.err.Error()
				r.nodeStatuses[res.nodeID] = NodeExecutionStatusFailed
				idCopy := res.nodeID
				if err := r.emit(EventNodeFailed, &idCopy, map[string]any{
					"error":       errMsg,
					"finished_at": time.Now().UTC().Format(time.RFC3339Nano),
				}); err != nil {
					return err
				}
			}
		case <-timer.C:
			return nil
		}
	}

	return nil
}

func (r *executionRuntime) cancelRemainingNodes() error {
	// Iterate in workflow slice order so emitted cancellation events are deterministic.
	for _, node := range r.workflow.Nodes {
		if status := r.nodeStatuses[node.ID]; !status.IsTerminal() {
			if err := r.markNodeCancelled(node.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *executionRuntime) markNodeCancelled(nodeID string) error {
	r.nodeStatuses[nodeID] = NodeExecutionStatusCancelled
	idCopy := nodeID
	return r.emit(EventNodeCancelled, &idCopy, map[string]any{
		"finished_at": time.Now().UTC().Format(time.RFC3339Nano),
	})
}

func (r *executionRuntime) finishCancelled() (ExecutionSummary, error) {
	if err := r.emit(EventExecutionCancelled, nil, map[string]any{
		"finished_at": time.Now().UTC().Format(time.RFC3339Nano),
	}); err != nil {
		return ExecutionSummary{}, err
	}
	return r.buildSummary(ExecutionStatusCancelled, nil), nil
}

func (r *executionRuntime) buildSummary(status ExecutionStatus, errMsg *string) ExecutionSummary {
	statuses := maps.Clone(r.nodeStatuses)
	outputs := make(map[string]json.RawMessage, len(r.outputs))
	for k, v := range r.outputs {
		outputs[k] = bytes.Clone(v)
	}
	var errCopy *string
	if errMsg != nil {
		s := *errMsg
		errCopy = &s
	}
	return ExecutionSummary{
		ExecutionID:  r.executionID,
		WorkflowID:   r.workflow.ID,
		Status:       status,
		NodeStatuses: statuses,
		Outputs:      outputs,
		ErrorMessage: errCopy,
	}
}

func (r *executionRuntime) recordNodeCompleted(nodeID string, output NodeOutput) error {
	outData := cloneRawJSON(output.Data, "null")
	r.nodeStatuses[nodeID] = NodeExecutionStatusCompleted
	r.outputs[nodeID] = outData

	idCopy := nodeID
	return r.emit(EventNodeCompleted, &idCopy, map[string]any{
		"output":      outData,
		"active_port": output.ActivePort,
		"finished_at": time.Now().UTC().Format(time.RFC3339Nano),
	})
}

func cloneRawJSON(raw json.RawMessage, fallback string) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage(fallback)
	}
	return json.RawMessage(bytes.Clone(raw))
}

func isNodeCancelledErr(err error, activeCtx context.Context) bool {
	if errors.Is(err, ErrCancelled) {
		return true
	}
	// Treat context.Canceled as node cancellation only when the execution's own context
	// was cancelled, so an internal per-node timeout (DeadlineExceeded) still triggers fail-fast.
	return activeCtx.Err() != nil && errors.Is(err, context.Canceled)
}
