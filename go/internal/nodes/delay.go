package nodes

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/autoflow/autoflow-go/internal/core"
)

var _ core.NodeExecutor = (*DelayNode)(nil)

// MaxDelayMS caps delay duration at 5 minutes to prevent accidental infinite waits in MVP workflows.
const MaxDelayMS int64 = 300_000

type delayConfig struct {
	DurationMS *int64 `json:"duration_ms"`
}

// DelayNode pauses the current execution branch for duration_ms milliseconds
// while respecting context cancellation and forwarding input.Data.
type DelayNode struct{}

// NewDelayNode creates a DelayNode instance.
func NewDelayNode() *DelayNode {
	return &DelayNode{}
}

// Metadata returns the NodeMetadata describing delay.
func (n *DelayNode) Metadata() core.NodeMetadata {
	return core.NodeMetadata{
		NodeType:    "delay",
		DisplayName: "Delay",
		Description: "Tạm dừng luồng thực thi trong một khoảng thời gian (ms)",
		Category:    "utility",
		OutputPorts: []string{core.DefaultHandle},
		ConfigSchema: json.RawMessage(`{
			"type": "object",
			"required": ["duration_ms"],
			"properties": {
				"duration_ms": {
					"type": "integer",
					"minimum": 0,
					"maximum": 300000,
					"description": "Thời gian chờ tính bằng millisecond"
				}
			}
		}`),
	}
}

// ValidateConfig checks that duration_ms is provided and within [0, MaxDelayMS].
func (n *DelayNode) ValidateConfig(config json.RawMessage) error {
	_, err := parseDelayConfig(config)
	return err
}

// Execute waits for duration_ms using time.NewTimer or returns core.ErrCancelled
// immediately if ctx is cancelled.
func (n *DelayNode) Execute(ctx context.Context, nodeCtx core.NodeContext, input core.NodeInput) (core.NodeOutput, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return core.NodeOutput{}, core.ErrCancelled
	}

	cfg, err := parseDelayConfig(nodeCtx.Config)
	if err != nil {
		return core.NodeOutput{}, err
	}

	timer := time.NewTimer(time.Duration(*cfg.DurationMS) * time.Millisecond)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return core.NodeOutput{}, core.ErrCancelled
	case <-timer.C:
		// Re-check cancellation in case timer expiry and ctx cancellation raced simultaneously.
		if ctx.Err() != nil {
			return core.NodeOutput{}, core.ErrCancelled
		}
		return core.NewDefaultNodeOutput(bytes.Clone(input.Data)), nil
	}
}

func parseDelayConfig(config json.RawMessage) (delayConfig, error) {
	trimmed := bytes.TrimSpace(config)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return delayConfig{}, core.NewInvalidConfigError("invalid delay config: expected JSON object")
	}

	var cfg delayConfig
	if err := json.Unmarshal(trimmed, &cfg); err != nil {
		return delayConfig{}, core.NewInvalidConfigError(fmt.Sprintf("invalid delay config: %v", err))
	}

	if cfg.DurationMS == nil {
		return delayConfig{}, core.NewInvalidConfigError("delay 'duration_ms' is required")
	}
	if *cfg.DurationMS < 0 {
		return delayConfig{}, core.NewInvalidConfigError("delay 'duration_ms' must be >= 0")
	}
	if *cfg.DurationMS > MaxDelayMS {
		return delayConfig{}, core.NewInvalidConfigError(fmt.Sprintf("duration_ms must be <= %d ms (got %d)", MaxDelayMS, *cfg.DurationMS))
	}

	return cfg, nil
}
