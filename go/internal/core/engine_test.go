package core_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/autoflow/autoflow-go/internal/core"
	"github.com/google/uuid"
)

type fakeTriggerNode struct{}

func (fakeTriggerNode) Metadata() core.NodeMetadata {
	return testMeta(core.ManualTriggerType, []string{core.DefaultHandle})
}

func (fakeTriggerNode) ValidateConfig(_ json.RawMessage) error { return nil }

func (fakeTriggerNode) Execute(_ context.Context, _ core.NodeContext, input core.NodeInput) (core.NodeOutput, error) {
	payload := map[string]any{"started_with": json.RawMessage(input.Data)}
	raw, err := json.Marshal(payload)
	if err != nil {
		return core.NodeOutput{}, err
	}
	return core.NewDefaultNodeOutput(raw), nil
}

type appendNode struct{}

func (appendNode) Metadata() core.NodeMetadata {
	return testMeta("append", []string{core.DefaultHandle})
}

func (appendNode) ValidateConfig(_ json.RawMessage) error { return nil }

func (appendNode) Execute(_ context.Context, nodeCtx core.NodeContext, input core.NodeInput) (core.NodeOutput, error) {
	var cfg struct {
		Tag string `json:"tag"`
	}
	_ = json.Unmarshal(nodeCtx.Config, &cfg)
	if cfg.Tag == "" {
		cfg.Tag = nodeCtx.NodeID
	}

	out := map[string]any{
		"tag":        cfg.Tag,
		"prev":       json.RawMessage(input.Data),
		"seen_nodes": len(input.UpstreamOutputs),
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return core.NodeOutput{}, err
	}
	return core.NewDefaultNodeOutput(raw), nil
}

type barrierNode struct {
	mu      sync.Mutex
	count   int
	target  int
	readyCh chan struct{}
}

func newBarrierNode(target int) *barrierNode {
	return &barrierNode{
		target:  target,
		readyCh: make(chan struct{}),
	}
}

func (b *barrierNode) Metadata() core.NodeMetadata {
	return testMeta("barrier", []string{core.DefaultHandle})
}

func (b *barrierNode) ValidateConfig(_ json.RawMessage) error { return nil }

func (b *barrierNode) Execute(ctx context.Context, nodeCtx core.NodeContext, _ core.NodeInput) (core.NodeOutput, error) {
	b.mu.Lock()
	b.count++
	if b.count >= b.target {
		select {
		case <-b.readyCh:
		default:
			close(b.readyCh)
		}
	}
	b.mu.Unlock()

	// Both parallel branches must reach this barrier simultaneously or the test times out.
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()

	select {
	case <-b.readyCh:
		raw, _ := json.Marshal(map[string]any{"from": nodeCtx.NodeID})
		return core.NewDefaultNodeOutput(raw), nil
	case <-ctx.Done():
		return core.NodeOutput{}, core.ErrCancelled
	case <-timer.C:
		return core.NodeOutput{}, core.NewExecutionFailedError("parallel barrier timed out")
	}
}

type branchNode struct{}

func (branchNode) Metadata() core.NodeMetadata {
	return testMeta("branch", []string{"true", "false"})
}

func (branchNode) ValidateConfig(_ json.RawMessage) error { return nil }

func (branchNode) Execute(_ context.Context, nodeCtx core.NodeContext, input core.NodeInput) (core.NodeOutput, error) {
	var cfg struct {
		Port string `json:"port"`
	}
	_ = json.Unmarshal(nodeCtx.Config, &cfg)
	if cfg.Port == "" {
		cfg.Port = "true"
	}
	raw, _ := json.Marshal(map[string]any{
		"chosen": cfg.Port,
		"prev":   json.RawMessage(input.Data),
	})
	return core.NewNodeOutput(raw, cfg.Port), nil
}

type slowCancellableNode struct{}

func (slowCancellableNode) Metadata() core.NodeMetadata {
	return testMeta("slow", []string{core.DefaultHandle})
}

func (slowCancellableNode) ValidateConfig(_ json.RawMessage) error { return nil }

func (slowCancellableNode) Execute(ctx context.Context, nodeCtx core.NodeContext, input core.NodeInput) (core.NodeOutput, error) {
	var cfg struct {
		MS int `json:"ms"`
	}
	_ = json.Unmarshal(nodeCtx.Config, &cfg)
	if cfg.MS <= 0 {
		cfg.MS = 5000
	}

	timer := time.NewTimer(time.Duration(cfg.MS) * time.Millisecond)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return core.NodeOutput{}, core.ErrCancelled
	case <-timer.C:
		return core.NewDefaultNodeOutput(input.Data), nil
	}
}

type failNode struct{}

func (failNode) Metadata() core.NodeMetadata {
	return testMeta("fail", []string{core.DefaultHandle})
}

func (failNode) ValidateConfig(_ json.RawMessage) error { return nil }

func (failNode) Execute(ctx context.Context, nodeCtx core.NodeContext, _ core.NodeInput) (core.NodeOutput, error) {
	var cfg struct {
		DelayMS int `json:"delay_ms"`
	}
	_ = json.Unmarshal(nodeCtx.Config, &cfg)
	if cfg.DelayMS <= 0 {
		cfg.DelayMS = 10
	}

	timer := time.NewTimer(time.Duration(cfg.DelayMS) * time.Millisecond)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return core.NodeOutput{}, core.ErrCancelled
	case <-timer.C:
		return core.NodeOutput{}, core.NewExecutionFailedError("boom")
	}
}

type panicNode struct{}

func (panicNode) Metadata() core.NodeMetadata {
	return testMeta("panic", []string{core.DefaultHandle})
}

func (panicNode) ValidateConfig(_ json.RawMessage) error { return nil }

func (panicNode) Execute(_ context.Context, _ core.NodeContext, _ core.NodeInput) (core.NodeOutput, error) {
	panic("unexpected crash")
}

func testMeta(nodeType string, ports []string) core.NodeMetadata {
	return core.NodeMetadata{
		NodeType:     nodeType,
		DisplayName:  nodeType,
		Category:     "test",
		OutputPorts:  ports,
		ConfigSchema: json.RawMessage(`{}`),
	}
}

type fakeResolver struct {
	executors map[string]core.NodeExecutor
}

func newFakeResolver(barrierCount int) *fakeResolver {
	return &fakeResolver{
		executors: map[string]core.NodeExecutor{
			core.ManualTriggerType: fakeTriggerNode{},
			"append":               appendNode{},
			"branch":               branchNode{},
			"slow":                 slowCancellableNode{},
			"fail":                 failNode{},
			"panic":                panicNode{},
			"barrier":              newBarrierNode(barrierCount),
		},
	}
}

func (r *fakeResolver) Get(nodeType string) (core.NodeExecutor, bool) {
	exec, ok := r.executors[nodeType]
	return exec, ok
}

func (r *fakeResolver) ListMetadata() []core.NodeMetadata {
	keys := slices.Sorted(maps.Keys(r.executors))
	out := make([]core.NodeMetadata, 0, len(keys))
	for _, k := range keys {
		out = append(out, r.executors[k].Metadata())
	}
	return out
}

func collectEvents(ch <-chan core.ExecutionEvent) []core.ExecutionEvent {
	var events []core.ExecutionEvent
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				return events
			}
			events = append(events, ev)
		default:
			return events
		}
	}
}

func assertContiguousEventSeq(t *testing.T, events []core.ExecutionEvent, expectedTerminal core.ExecutionEventType) {
	t.Helper()
	if len(events) == 0 {
		t.Fatal("expected at least one event")
	}
	for idx, ev := range events {
		want := uint64(idx + 1)
		if ev.EventSeq != want {
			t.Fatalf("event[%d].EventSeq = %d, want %d", idx, ev.EventSeq, want)
		}
	}
	last := events[len(events)-1]
	if last.EventType != expectedTerminal {
		t.Fatalf("last event type = %s, want %s", last.EventType, expectedTerminal)
	}
	// Ensure node_started.input and node_completed.output serialize as raw JSON values,
	// not base64-encoded []byte strings.
	for _, ev := range events {
		payload := decodeJSONMap(t, ev.Payload)
		switch ev.EventType {
		case core.EventNodeStarted:
			if _, ok := payload["input"].(map[string]any); !ok {
				t.Fatalf("node_started payload.input is %T (%v), want JSON object", payload["input"], payload["input"])
			}
		case core.EventNodeCompleted:
			if _, ok := payload["output"].(map[string]any); !ok {
				t.Fatalf("node_completed payload.output is %T (%v), want JSON object", payload["output"], payload["output"])
			}
		}
	}
}

func decodeJSONMap(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal json %s: %v", string(raw), err)
	}
	return m
}

func TestExecutesLinearWorkflowAndPassesData(t *testing.T) {
	engine := core.NewExecutionEngine(newFakeResolver(1))
	wf := core.NewWorkflow(
		"Linear",
		"",
		[]core.WorkflowNode{
			core.NewWorkflowNode("t1", core.ManualTriggerType, "Start", json.RawMessage(`{}`)),
			core.NewWorkflowNode("a", "append", "Step A", json.RawMessage(`{"tag":"step_a"}`)),
			core.NewWorkflowNode("b", "append", "Step B", json.RawMessage(`{"tag":"step_b"}`)),
		},
		[]core.WorkflowEdge{
			core.NewWorkflowEdge("e1", "t1", "a"),
			core.NewWorkflowEdge("e2", "a", "b"),
		},
	)

	eventCh := make(chan core.ExecutionEvent, 64)
	summary, err := engine.Execute(
		context.Background(),
		uuid.New(),
		wf,
		json.RawMessage(`{"user":"an"}`),
		eventCh,
	)
	if err != nil {
		t.Fatalf("execute linear workflow: %v", err)
	}

	if summary.Status != core.ExecutionStatusCompleted {
		t.Fatalf("status = %s, want completed", summary.Status)
	}

	bOut := decodeJSONMap(t, summary.Outputs["b"])
	if bOut["tag"] != "step_b" {
		t.Fatalf("b.tag = %v, want step_b", bOut["tag"])
	}
	prev := bOut["prev"].(map[string]any)
	if prev["tag"] != "step_a" {
		t.Fatalf("b.prev.tag = %v, want step_a", prev["tag"])
	}
	if prev["prev"].(map[string]any)["started_with"].(map[string]any)["user"] != "an" {
		t.Fatalf("unexpected trigger payload propagation: %v", prev["prev"])
	}
	if bOut["seen_nodes"] != float64(2) {
		t.Fatalf("b.seen_nodes = %v, want 2", bOut["seen_nodes"])
	}

	events := collectEvents(eventCh)
	assertContiguousEventSeq(t, events, core.EventExecutionCompleted)
}

func TestExecutesIndependentBranchesInParallelAndMerges(t *testing.T) {
	engine := core.NewExecutionEngine(newFakeResolver(2))
	wf := core.NewWorkflow(
		"Parallel Fanout Join",
		"",
		[]core.WorkflowNode{
			core.NewWorkflowNode("t1", core.ManualTriggerType, "Start", json.RawMessage(`{}`)),
			core.NewWorkflowNode("p1", "barrier", "Parallel 1", json.RawMessage(`{}`)),
			core.NewWorkflowNode("p2", "barrier", "Parallel 2", json.RawMessage(`{}`)),
			core.NewWorkflowNode("join", "append", "Join", json.RawMessage(`{"tag":"joined"}`)),
		},
		[]core.WorkflowEdge{
			core.NewWorkflowEdge("e1", "t1", "p1"),
			core.NewWorkflowEdge("e2", "t1", "p2"),
			core.NewWorkflowEdge("e3", "p1", "join"),
			core.NewWorkflowEdge("e4", "p2", "join"),
		},
	)

	eventCh := make(chan core.ExecutionEvent, 64)
	summary, err := engine.Execute(
		context.Background(),
		uuid.New(),
		wf,
		json.RawMessage(`{}`),
		eventCh,
	)
	if err != nil {
		t.Fatalf("execute parallel workflow: %v", err)
	}

	if summary.Status != core.ExecutionStatusCompleted {
		t.Fatalf("status = %s, want completed", summary.Status)
	}
	joinOut := decodeJSONMap(t, summary.Outputs["join"])
	prev := joinOut["prev"].(map[string]any)
	if prev["p1"].(map[string]any)["from"] != "p1" {
		t.Fatalf("missing p1 output in join input: %v", prev)
	}
	if prev["p2"].(map[string]any)["from"] != "p2" {
		t.Fatalf("missing p2 output in join input: %v", prev)
	}

	events := collectEvents(eventCh)
	assertContiguousEventSeq(t, events, core.EventExecutionCompleted)
}

func TestConditionBranchingCascadesSkippedOnInactiveBranch(t *testing.T) {
	engine := core.NewExecutionEngine(newFakeResolver(1))
	wf := core.NewWorkflow(
		"Branching Cascade",
		"",
		[]core.WorkflowNode{
			core.NewWorkflowNode("t1", core.ManualTriggerType, "Start", json.RawMessage(`{}`)),
			core.NewWorkflowNode("c1", "branch", "Cond", json.RawMessage(`{"port":"true"}`)),
			core.NewWorkflowNode("a1", "append", "True 1", json.RawMessage(`{"tag":"a1"}`)),
			core.NewWorkflowNode("b1", "append", "False 1", json.RawMessage(`{"tag":"b1"}`)),
			core.NewWorkflowNode("b2", "append", "False 2", json.RawMessage(`{"tag":"b2"}`)),
		},
		[]core.WorkflowEdge{
			core.NewWorkflowEdge("e1", "t1", "c1"),
			core.NewWorkflowEdge("e2", "c1", "a1").WithSourceHandle("true"),
			core.NewWorkflowEdge("e3", "c1", "b1").WithSourceHandle("false"),
			core.NewWorkflowEdge("e4", "b1", "b2"),
		},
	)

	eventCh := make(chan core.ExecutionEvent, 64)
	summary, err := engine.Execute(
		context.Background(),
		uuid.New(),
		wf,
		json.RawMessage(`{}`),
		eventCh,
	)
	if err != nil {
		t.Fatalf("execute branching workflow: %v", err)
	}

	if summary.Status != core.ExecutionStatusCompleted {
		t.Fatalf("status = %s, want completed", summary.Status)
	}
	if summary.NodeStatuses["a1"] != core.NodeExecutionStatusCompleted {
		t.Fatalf("a1 status = %s, want completed", summary.NodeStatuses["a1"])
	}
	if summary.NodeStatuses["b1"] != core.NodeExecutionStatusSkipped {
		t.Fatalf("b1 status = %s, want skipped", summary.NodeStatuses["b1"])
	}
	if summary.NodeStatuses["b2"] != core.NodeExecutionStatusSkipped {
		t.Fatalf("b2 status = %s, want skipped", summary.NodeStatuses["b2"])
	}

	events := collectEvents(eventCh)
	assertContiguousEventSeq(t, events, core.EventExecutionCompleted)
}

func TestDiamondMergeAfterConditionRunsWithWinningBranchInput(t *testing.T) {
	engine := core.NewExecutionEngine(newFakeResolver(1))
	wf := core.NewWorkflow(
		"Diamond Merge",
		"",
		[]core.WorkflowNode{
			core.NewWorkflowNode("t1", core.ManualTriggerType, "Start", json.RawMessage(`{}`)),
			core.NewWorkflowNode("c1", "branch", "Cond", json.RawMessage(`{"port":"false"}`)),
			core.NewWorkflowNode("a", "append", "True Branch", json.RawMessage(`{"tag":"from_true"}`)),
			core.NewWorkflowNode("b", "append", "False Branch", json.RawMessage(`{"tag":"from_false"}`)),
			core.NewWorkflowNode("merge", "append", "Merge", json.RawMessage(`{"tag":"merged"}`)),
		},
		[]core.WorkflowEdge{
			core.NewWorkflowEdge("e1", "t1", "c1"),
			core.NewWorkflowEdge("e2", "c1", "a").WithSourceHandle("true"),
			core.NewWorkflowEdge("e3", "c1", "b").WithSourceHandle("false"),
			core.NewWorkflowEdge("e4", "a", "merge"),
			core.NewWorkflowEdge("e5", "b", "merge"),
		},
	)

	eventCh := make(chan core.ExecutionEvent, 64)
	summary, err := engine.Execute(
		context.Background(),
		uuid.New(),
		wf,
		json.RawMessage(`{}`),
		eventCh,
	)
	if err != nil {
		t.Fatalf("execute diamond merge: %v", err)
	}

	if summary.Status != core.ExecutionStatusCompleted {
		t.Fatalf("status = %s, want completed", summary.Status)
	}
	if summary.NodeStatuses["a"] != core.NodeExecutionStatusSkipped {
		t.Fatalf("a status = %s, want skipped", summary.NodeStatuses["a"])
	}
	if summary.NodeStatuses["b"] != core.NodeExecutionStatusCompleted {
		t.Fatalf("b status = %s, want completed", summary.NodeStatuses["b"])
	}
	if summary.NodeStatuses["merge"] != core.NodeExecutionStatusCompleted {
		t.Fatalf("merge status = %s, want completed", summary.NodeStatuses["merge"])
	}

	// Single active parent ("b") is passed directly as input.data, not wrapped in a map.
	mergeOut := decodeJSONMap(t, summary.Outputs["merge"])
	if mergeOut["prev"].(map[string]any)["tag"] != "from_false" {
		t.Fatalf("merge.prev.tag = %v, want from_false", mergeOut["prev"])
	}

	events := collectEvents(eventCh)
	assertContiguousEventSeq(t, events, core.EventExecutionCompleted)
}

func TestFailFastCancelsParallelAndDownstreamNodes(t *testing.T) {
	engine := core.NewExecutionEngine(newFakeResolver(1))
	wf := core.NewWorkflow(
		"Fail Fast",
		"",
		[]core.WorkflowNode{
			core.NewWorkflowNode("t1", core.ManualTriggerType, "Start", json.RawMessage(`{}`)),
			core.NewWorkflowNode("bad", "fail", "Fails", json.RawMessage(`{"delay_ms":15}`)),
			core.NewWorkflowNode("slow", "slow", "Slow Sibling", json.RawMessage(`{"ms":5000}`)),
			core.NewWorkflowNode("after", "append", "After Slow", json.RawMessage(`{}`)),
		},
		[]core.WorkflowEdge{
			core.NewWorkflowEdge("e1", "t1", "bad"),
			core.NewWorkflowEdge("e2", "t1", "slow"),
			core.NewWorkflowEdge("e3", "slow", "after"),
		},
	)

	eventCh := make(chan core.ExecutionEvent, 64)
	summary, err := engine.Execute(
		context.Background(),
		uuid.New(),
		wf,
		json.RawMessage(`{}`),
		eventCh,
	)
	if err != nil {
		t.Fatalf("execute fail-fast workflow: %v", err)
	}

	if summary.Status != core.ExecutionStatusFailed {
		t.Fatalf("status = %s, want failed", summary.Status)
	}
	if summary.ErrorMessage == nil || !contains(*summary.ErrorMessage, "boom") {
		t.Fatalf("error_message = %v, want containing 'boom'", summary.ErrorMessage)
	}
	if summary.NodeStatuses["bad"] != core.NodeExecutionStatusFailed {
		t.Fatalf("bad status = %s, want failed", summary.NodeStatuses["bad"])
	}
	if summary.NodeStatuses["slow"] != core.NodeExecutionStatusCancelled {
		t.Fatalf("slow status = %s, want cancelled", summary.NodeStatuses["slow"])
	}
	if summary.NodeStatuses["after"] != core.NodeExecutionStatusCancelled {
		t.Fatalf("after status = %s, want cancelled", summary.NodeStatuses["after"])
	}

	events := collectEvents(eventCh)
	assertContiguousEventSeq(t, events, core.EventExecutionFailed)
}

func TestExternalCancellationStopsRunningAndPendingNodes(t *testing.T) {
	engine := core.NewExecutionEngine(newFakeResolver(1))
	wf := core.NewWorkflow(
		"External Cancel",
		"",
		[]core.WorkflowNode{
			core.NewWorkflowNode("t1", core.ManualTriggerType, "Start", json.RawMessage(`{}`)),
			core.NewWorkflowNode("slow", "slow", "Long Wait", json.RawMessage(`{"ms":5000}`)),
			core.NewWorkflowNode("after", "append", "Never Runs", json.RawMessage(`{}`)),
		},
		[]core.WorkflowEdge{
			core.NewWorkflowEdge("e1", "t1", "slow"),
			core.NewWorkflowEdge("e2", "slow", "after"),
		},
	)

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(25 * time.Millisecond)
		cancel()
	}()

	eventCh := make(chan core.ExecutionEvent, 64)
	summary, err := engine.Execute(ctx, uuid.New(), wf, json.RawMessage(`{}`), eventCh)
	if err != nil {
		t.Fatalf("execute cancelled workflow: %v", err)
	}

	if summary.Status != core.ExecutionStatusCancelled {
		t.Fatalf("status = %s, want cancelled", summary.Status)
	}
	if summary.NodeStatuses["t1"] != core.NodeExecutionStatusCompleted {
		t.Fatalf("t1 status = %s, want completed", summary.NodeStatuses["t1"])
	}
	if summary.NodeStatuses["slow"] != core.NodeExecutionStatusCancelled {
		t.Fatalf("slow status = %s, want cancelled", summary.NodeStatuses["slow"])
	}
	if summary.NodeStatuses["after"] != core.NodeExecutionStatusCancelled {
		t.Fatalf("after status = %s, want cancelled", summary.NodeStatuses["after"])
	}

	events := collectEvents(eventCh)
	assertContiguousEventSeq(t, events, core.EventExecutionCancelled)
}

func TestPreCancelledContextCancelsImmediately(t *testing.T) {
	engine := core.NewExecutionEngine(newFakeResolver(1))
	wf := core.NewWorkflow(
		"PreCancelled",
		"",
		[]core.WorkflowNode{
			core.NewWorkflowNode("t1", core.ManualTriggerType, "Start", json.RawMessage(`{}`)),
			core.NewWorkflowNode("a", "append", "A", json.RawMessage(`{}`)),
		},
		[]core.WorkflowEdge{
			core.NewWorkflowEdge("e1", "t1", "a"),
		},
	)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	eventCh := make(chan core.ExecutionEvent, 64)
	summary, err := engine.Execute(ctx, uuid.New(), wf, json.RawMessage(`{}`), eventCh)
	if err != nil {
		t.Fatalf("execute pre-cancelled workflow: %v", err)
	}
	if summary.Status != core.ExecutionStatusCancelled {
		t.Fatalf("status = %s, want cancelled", summary.Status)
	}
	if summary.NodeStatuses["t1"] != core.NodeExecutionStatusCancelled || summary.NodeStatuses["a"] != core.NodeExecutionStatusCancelled {
		t.Fatalf("expected all nodes cancelled, got %+v", summary.NodeStatuses)
	}

	events := collectEvents(eventCh)
	assertContiguousEventSeq(t, events, core.EventExecutionCancelled)
}

func TestPanicInsideNodeTriggersFailFast(t *testing.T) {
	engine := core.NewExecutionEngine(newFakeResolver(1))
	wf := core.NewWorkflow(
		"Panic Recovery",
		"",
		[]core.WorkflowNode{
			core.NewWorkflowNode("t1", core.ManualTriggerType, "Start", json.RawMessage(`{}`)),
			core.NewWorkflowNode("p", "panic", "Panics", json.RawMessage(`{}`)),
		},
		[]core.WorkflowEdge{
			core.NewWorkflowEdge("e1", "t1", "p"),
		},
	)

	eventCh := make(chan core.ExecutionEvent, 64)
	summary, err := engine.Execute(context.Background(), uuid.New(), wf, json.RawMessage(`{}`), eventCh)
	if err != nil {
		t.Fatalf("expected panic to be captured as failed execution, got err: %v", err)
	}
	if summary.Status != core.ExecutionStatusFailed {
		t.Fatalf("status = %s, want failed", summary.Status)
	}
	if summary.NodeStatuses["p"] != core.NodeExecutionStatusFailed {
		t.Fatalf("p status = %s, want failed", summary.NodeStatuses["p"])
	}
	events := collectEvents(eventCh)
	assertContiguousEventSeq(t, events, core.EventExecutionFailed)
}

func TestClosedEventChannelReturnsErrEventChannelClosed(t *testing.T) {
	engine := core.NewExecutionEngine(newFakeResolver(1))
	wf := core.NewWorkflow(
		"Closed Channel",
		"",
		[]core.WorkflowNode{
			core.NewWorkflowNode("t1", core.ManualTriggerType, "Start", json.RawMessage(`{}`)),
		},
		nil,
	)

	eventCh := make(chan core.ExecutionEvent)
	close(eventCh)

	_, err := engine.Execute(context.Background(), uuid.New(), wf, json.RawMessage(`{}`), eventCh)
	if !errors.Is(err, core.ErrEventChannelClosed) {
		t.Fatalf("expected ErrEventChannelClosed, got %v", err)
	}
}

func contains(s, substr string) bool {
	for i := 0; i+len(substr) <= len(s); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
