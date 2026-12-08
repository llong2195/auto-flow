package nodes

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/autoflow/autoflow-go/internal/core"
)

var _ core.NodeExecutor = (*ManualTriggerNode)(nil)

type manualTriggerConfig struct {
	DefaultPayload json.RawMessage `json:"default_payload"`
}

// ManualTriggerNode starts a workflow when triggered manually via the API or UI.
type ManualTriggerNode struct{}

// NewManualTriggerNode creates a ManualTriggerNode instance.
func NewManualTriggerNode() *ManualTriggerNode {
	return &ManualTriggerNode{}
}

// Metadata returns the NodeMetadata describing manual_trigger.
func (n *ManualTriggerNode) Metadata() core.NodeMetadata {
	return core.NodeMetadata{
		NodeType:    core.ManualTriggerType,
		DisplayName: "Manual Trigger",
		Description: "Bắt đầu workflow thủ công với payload đầu vào tùy chọn",
		Category:    "trigger",
		OutputPorts: []string{core.DefaultHandle},
		ConfigSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"default_payload": {
					"type": "object",
					"description": "Payload mặc định khi chạy không truyền dữ liệu"
				}
			}
		}`),
	}
}

// ValidateConfig checks that config is null, empty, or a valid JSON object matching manual_trigger.
func (n *ManualTriggerNode) ValidateConfig(config json.RawMessage) error {
	_, err := parseManualTriggerConfig(config)
	return err
}

// Execute emits { "triggered_at": RFC3339, "payload": ... } using input.Data or fallback default_payload.
func (n *ManualTriggerNode) Execute(ctx context.Context, nodeCtx core.NodeContext, input core.NodeInput) (core.NodeOutput, error) {
	if ctx != nil && ctx.Err() != nil {
		return core.NodeOutput{}, core.ErrCancelled
	}

	cfg, err := parseManualTriggerConfig(nodeCtx.Config)
	if err != nil {
		return core.NodeOutput{}, err
	}

	payload := selectTriggerPayload(input.Data, cfg.DefaultPayload)
	outBytes, err := marshalJSONNoEscape(struct {
		TriggeredAt string          `json:"triggered_at"`
		Payload     json.RawMessage `json:"payload"`
	}{
		TriggeredAt: time.Now().UTC().Format(time.RFC3339),
		Payload:     payload,
	})
	if err != nil {
		return core.NodeOutput{}, core.NewExecutionFailedError(fmt.Sprintf("failed to serialize manual_trigger output: %v", err))
	}

	return core.NewDefaultNodeOutput(outBytes), nil
}

func parseManualTriggerConfig(config json.RawMessage) (manualTriggerConfig, error) {
	trimmed := bytes.TrimSpace(config)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return manualTriggerConfig{}, nil
	}

	var cfg manualTriggerConfig
	if err := json.Unmarshal(trimmed, &cfg); err != nil {
		return manualTriggerConfig{}, core.NewInvalidConfigError(fmt.Sprintf("invalid manual_trigger config: %v", err))
	}
	return cfg, nil
}

func selectTriggerPayload(inputData, defaultPayload json.RawMessage) json.RawMessage {
	if trimmed := bytes.TrimSpace(inputData); len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		return bytes.Clone(trimmed)
	}
	if trimmed := bytes.TrimSpace(defaultPayload); len(trimmed) > 0 {
		return bytes.Clone(trimmed)
	}
	return json.RawMessage("null")
}
