package core

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
)

// NodeMetadata describes a registered node type for validation and the UI node catalog.
type NodeMetadata struct {
	NodeType     string          `json:"node_type"`
	DisplayName  string          `json:"display_name"`
	Description  string          `json:"description"`
	Category     string          `json:"category"`
	OutputPorts  []string        `json:"output_ports"`
	ConfigSchema json.RawMessage `json:"config_schema"`
}

// NodeInput holds runtime input payloads passed to a NodeExecutor.
type NodeInput struct {
	// Data is the payload from the active parent node (or trigger payload for root nodes).
	Data json.RawMessage `json:"data"`
	// UpstreamOutputs maps completed upstream node IDs to their output JSON payloads.
	UpstreamOutputs map[string]json.RawMessage `json:"upstream_outputs"`
}

// NodeContext holds execution-scoped metadata and configuration for a single node run.
type NodeContext struct {
	ExecutionID uuid.UUID       `json:"execution_id"`
	NodeID      string          `json:"node_id"`
	Config      json.RawMessage `json:"config"`
}

// NodeOutput holds the JSON data produced by a successful node execution and its active output handle.
type NodeOutput struct {
	Data       json.RawMessage `json:"data"`
	ActivePort string          `json:"active_port"`
}

// NewDefaultNodeOutput wraps data on the standard "default" output handle.
func NewDefaultNodeOutput(data json.RawMessage) NodeOutput {
	if len(data) == 0 {
		data = json.RawMessage("null")
	}
	return NodeOutput{
		Data:       data,
		ActivePort: DefaultHandle,
	}
}

// NewNodeOutput wraps data on a specific output handle (e.g. "true" or "false").
func NewNodeOutput(data json.RawMessage, port string) NodeOutput {
	if len(data) == 0 {
		data = json.RawMessage("null")
	}
	return NodeOutput{
		Data:       data,
		ActivePort: port,
	}
}

// NodeExecutor is the execution contract implemented by every AutoFlow node type.
//
// Defining this interface inside core enforces dependency inversion so concrete
// node packages implement it without core importing HTTP or database libraries.
type NodeExecutor interface {
	Metadata() NodeMetadata
	ValidateConfig(config json.RawMessage) error
	Execute(ctx context.Context, nodeCtx NodeContext, input NodeInput) (NodeOutput, error)
}

// NodeResolver allows core to look up registered NodeExecutor instances by node_type
// without depending on concrete node registries.
type NodeResolver interface {
	Get(nodeType string) (NodeExecutor, bool)
	ListMetadata() []NodeMetadata
}
