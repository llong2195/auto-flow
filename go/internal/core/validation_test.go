package core_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/autoflow/autoflow-go/internal/core"
)

func makeNode(id, nodeType string) core.WorkflowNode {
	return core.NewWorkflowNode(id, nodeType, id, json.RawMessage(`{}`))
}

func makeWorkflow(nodes []core.WorkflowNode, edges []core.WorkflowEdge) core.Workflow {
	return core.NewWorkflow("Test", "", nodes, edges)
}

func assertValidationCode(t *testing.T, err error, code core.ValidationErrorCode) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected ValidationError containing %s, got nil", code)
	}
	var valErr *core.ValidationError
	if !errors.As(err, &valErr) {
		t.Fatalf("expected *core.ValidationError, got %T (%v)", err, err)
	}
	if !valErr.HasCode(code) {
		t.Fatalf("expected validation issue %s, got %+v", code, valErr.Issues)
	}
}

func TestValidLinearWorkflowPasses(t *testing.T) {
	wf := makeWorkflow(
		[]core.WorkflowNode{
			makeNode("t1", core.ManualTriggerType),
			makeNode("n1", "http_request"),
			makeNode("n2", "log"),
		},
		[]core.WorkflowEdge{
			core.NewWorkflowEdge("e1", "t1", "n1"),
			core.NewWorkflowEdge("e2", "n1", "n2"),
		},
	)

	if err := core.ValidateWorkflowStructure(wf); err != nil {
		t.Fatalf("expected valid linear workflow to pass, got %v", err)
	}
}

func TestValidDiamondDAGPasses(t *testing.T) {
	wf := makeWorkflow(
		[]core.WorkflowNode{
			makeNode("t1", core.ManualTriggerType),
			makeNode("c1", "condition"),
			makeNode("a", "delay"),
			makeNode("b", "http_request"),
			makeNode("m", "log"),
		},
		[]core.WorkflowEdge{
			core.NewWorkflowEdge("e1", "t1", "c1"),
			core.NewWorkflowEdge("e2", "c1", "a").WithSourceHandle("true"),
			core.NewWorkflowEdge("e3", "c1", "b").WithSourceHandle("false"),
			core.NewWorkflowEdge("e4", "a", "m"),
			core.NewWorkflowEdge("e5", "b", "m"),
		},
	)

	if err := core.ValidateWorkflowStructure(wf); err != nil {
		t.Fatalf("expected valid diamond DAG to pass, got %v", err)
	}
}

func TestEmptyWorkflowFails(t *testing.T) {
	wf := makeWorkflow(nil, nil)
	err := core.ValidateWorkflowStructure(wf)
	assertValidationCode(t, err, core.ValidationEmptyWorkflow)
}

func TestEmptyNodeAndEdgeIDsFail(t *testing.T) {
	wf := makeWorkflow(
		[]core.WorkflowNode{
			makeNode("t1", core.ManualTriggerType),
			makeNode("   ", "log"),
		},
		[]core.WorkflowEdge{
			core.NewWorkflowEdge("", "t1", "t1"),
		},
	)

	err := core.ValidateWorkflowStructure(wf)
	assertValidationCode(t, err, core.ValidationEmptyNodeID)
	assertValidationCode(t, err, core.ValidationEmptyEdgeID)
	assertValidationCode(t, err, core.ValidationSelfLoop)
}

func TestDuplicateNodeAndEdgeIDsFail(t *testing.T) {
	wf := makeWorkflow(
		[]core.WorkflowNode{
			makeNode("t1", core.ManualTriggerType),
			makeNode("n1", "log"),
			makeNode("n1", "delay"),
		},
		[]core.WorkflowEdge{
			core.NewWorkflowEdge("e1", "t1", "n1"),
			core.NewWorkflowEdge("e1", "t1", "n1"),
		},
	)

	err := core.ValidateWorkflowStructure(wf)
	assertValidationCode(t, err, core.ValidationDuplicateNodeID)
	assertValidationCode(t, err, core.ValidationDuplicateEdgeID)
}

func TestSelfLoopFails(t *testing.T) {
	wf := makeWorkflow(
		[]core.WorkflowNode{
			makeNode("t1", core.ManualTriggerType),
			makeNode("n1", "log"),
		},
		[]core.WorkflowEdge{
			core.NewWorkflowEdge("e1", "t1", "n1"),
			core.NewWorkflowEdge("e2", "n1", "n1"),
		},
	)

	err := core.ValidateWorkflowStructure(wf)
	assertValidationCode(t, err, core.ValidationSelfLoop)
}

func TestCycleDetectedForTwoAndThreeNodes(t *testing.T) {
	twoNodeCycle := makeWorkflow(
		[]core.WorkflowNode{
			makeNode("t1", core.ManualTriggerType),
			makeNode("a", "delay"),
			makeNode("b", "log"),
		},
		[]core.WorkflowEdge{
			core.NewWorkflowEdge("e1", "t1", "a"),
			core.NewWorkflowEdge("e2", "a", "b"),
			core.NewWorkflowEdge("e3", "b", "a"),
		},
	)
	assertValidationCode(t, core.ValidateWorkflowStructure(twoNodeCycle), core.ValidationCycleDetected)

	threeNodeCycle := makeWorkflow(
		[]core.WorkflowNode{
			makeNode("t1", core.ManualTriggerType),
			makeNode("a", "delay"),
			makeNode("b", "http_request"),
			makeNode("c", "log"),
		},
		[]core.WorkflowEdge{
			core.NewWorkflowEdge("e1", "t1", "a"),
			core.NewWorkflowEdge("e2", "a", "b"),
			core.NewWorkflowEdge("e3", "b", "c"),
			core.NewWorkflowEdge("e4", "c", "a"),
		},
	)
	assertValidationCode(t, core.ValidateWorkflowStructure(threeNodeCycle), core.ValidationCycleDetected)
}

func TestUnknownEdgeEndpointFails(t *testing.T) {
	wf := makeWorkflow(
		[]core.WorkflowNode{makeNode("t1", core.ManualTriggerType)},
		[]core.WorkflowEdge{core.NewWorkflowEdge("e1", "t1", "missing")},
	)

	assertValidationCode(t, core.ValidateWorkflowStructure(wf), core.ValidationUnknownEdgeNode)
}

func TestMissingTriggerAndOrphanRootFail(t *testing.T) {
	wf := makeWorkflow(
		[]core.WorkflowNode{makeNode("a", "http_request"), makeNode("b", "log")},
		[]core.WorkflowEdge{core.NewWorkflowEdge("e1", "a", "b")},
	)

	err := core.ValidateWorkflowStructure(wf)
	assertValidationCode(t, err, core.ValidationMissingTrigger)
	assertValidationCode(t, err, core.ValidationOrphanRootNode)
}

func TestTriggerWithIncomingEdgeFails(t *testing.T) {
	wf := makeWorkflow(
		[]core.WorkflowNode{makeNode("a", "log"), makeNode("t1", core.ManualTriggerType)},
		[]core.WorkflowEdge{core.NewWorkflowEdge("e1", "a", "t1")},
	)

	err := core.ValidateWorkflowStructure(wf)
	assertValidationCode(t, err, core.ValidationTriggerHasIncomingEdge)
	assertValidationCode(t, err, core.ValidationOrphanRootNode)
}

type stubExecutor struct {
	nodeType       string
	ports          []string
	requireMessage bool
}

func (s stubExecutor) Metadata() core.NodeMetadata {
	return core.NodeMetadata{
		NodeType:     s.nodeType,
		DisplayName:  s.nodeType,
		Category:     "test",
		OutputPorts:  s.ports,
		ConfigSchema: json.RawMessage(`{}`),
	}
}

func (s stubExecutor) ValidateConfig(config json.RawMessage) error {
	if !s.requireMessage {
		return nil
	}
	var cfg struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(config, &cfg); err != nil || cfg.Message == "" {
		return core.NewInvalidConfigError("missing message")
	}
	return nil
}

func (s stubExecutor) Execute(_ context.Context, _ core.NodeContext, input core.NodeInput) (core.NodeOutput, error) {
	return core.NewDefaultNodeOutput(input.Data), nil
}

type stubResolver struct{}

func (stubResolver) Get(nodeType string) (core.NodeExecutor, bool) {
	switch nodeType {
	case core.ManualTriggerType:
		return stubExecutor{nodeType: core.ManualTriggerType, ports: []string{core.DefaultHandle}}, true
	case "condition":
		return stubExecutor{nodeType: "condition", ports: []string{"true", "false"}}, true
	case "log":
		return stubExecutor{nodeType: "log", ports: []string{core.DefaultHandle}, requireMessage: true}, true
	default:
		return nil, false
	}
}

func (stubResolver) ListMetadata() []core.NodeMetadata {
	return nil
}

func TestResolverValidationAcceptsValidWorkflow(t *testing.T) {
	wf := makeWorkflow(
		[]core.WorkflowNode{
			makeNode("t1", core.ManualTriggerType),
			makeNode("c1", "condition"),
			core.NewWorkflowNode("l1", "log", "Log", json.RawMessage(`{"message":"ok"}`)),
		},
		[]core.WorkflowEdge{
			core.NewWorkflowEdge("e1", "t1", "c1"),
			core.NewWorkflowEdge("e2", "c1", "l1").WithSourceHandle("true"),
		},
	)

	if err := core.ValidateWorkflowWithResolver(wf, stubResolver{}); err != nil {
		t.Fatalf("expected resolver validation to succeed, got %v", err)
	}
}

func TestResolverValidationReportsUnknownTypeInvalidConfigAndBadHandle(t *testing.T) {
	wf := makeWorkflow(
		[]core.WorkflowNode{
			makeNode("t1", core.ManualTriggerType),
			makeNode("c1", "condition"),
			makeNode("l1", "log"), // missing message
			makeNode("x1", "nonexistent"),
		},
		[]core.WorkflowEdge{
			core.NewWorkflowEdge("e1", "t1", "c1"),
			core.NewWorkflowEdge("e2", "c1", "l1").WithSourceHandle("maybe"),
			core.NewWorkflowEdge("e3", "c1", "x1").WithSourceHandle("false"),
		},
	)

	err := core.ValidateWorkflowWithResolver(wf, stubResolver{})
	assertValidationCode(t, err, core.ValidationUnknownNodeType)
	assertValidationCode(t, err, core.ValidationInvalidNodeConfig)
	assertValidationCode(t, err, core.ValidationInvalidSourceHandle)
}
