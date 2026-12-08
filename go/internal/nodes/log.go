package nodes

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/autoflow/autoflow-go/internal/core"
)

var _ core.NodeExecutor = (*LogNode)(nil)

type logConfig struct {
	Level   *string `json:"level"`
	Message string  `json:"message"`
}

// LogNode interpolates a message template, writes a structured log via log/slog,
// and forwards input.Data in its JSON output.
type LogNode struct{}

// NewLogNode creates a LogNode instance.
func NewLogNode() *LogNode {
	return &LogNode{}
}

// Metadata returns the NodeMetadata describing log.
func (n *LogNode) Metadata() core.NodeMetadata {
	return core.NodeMetadata{
		NodeType:    "log",
		DisplayName: "Log",
		Description: "Ghi nhận thông điệp thực thi ra log và chuyển tiếp dữ liệu",
		Category:    "utility",
		OutputPorts: []string{core.DefaultHandle},
		ConfigSchema: json.RawMessage(`{
			"type": "object",
			"required": ["message"],
			"properties": {
				"level": {
					"type": "string",
					"enum": ["debug", "info", "warn", "error"],
					"default": "info"
				},
				"message": {
					"type": "string",
					"description": "Nội dung log (hỗ trợ {{input.*}} và {{nodes.*}})"
				}
			}
		}`),
	}
}

// ValidateConfig checks that message is non-empty and level (if set) is one of debug/info/warn/error.
func (n *LogNode) ValidateConfig(config json.RawMessage) error {
	_, _, err := parseLogConfig(config)
	return err
}

// Execute interpolates message, emits a structured slog record, and returns
// { "logged": true, "level": ..., "message": ..., "data": <input.Data> }.
func (n *LogNode) Execute(ctx context.Context, nodeCtx core.NodeContext, input core.NodeInput) (core.NodeOutput, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return core.NodeOutput{}, core.ErrCancelled
	}

	cfg, level, err := parseLogConfig(nodeCtx.Config)
	if err != nil {
		return core.NodeOutput{}, err
	}

	rendered := ResolveTemplate(cfg.Message, input)
	attrs := []any{
		"execution_id", nodeCtx.ExecutionID.String(),
		"node_id", nodeCtx.NodeID,
	}

	switch level {
	case "debug":
		slog.DebugContext(ctx, rendered, attrs...)
	case "info":
		slog.InfoContext(ctx, rendered, attrs...)
	case "warn":
		slog.WarnContext(ctx, rendered, attrs...)
	case "error":
		slog.ErrorContext(ctx, rendered, attrs...)
	}

	dataField := bytes.Clone(bytes.TrimSpace(input.Data))
	if len(dataField) == 0 {
		dataField = json.RawMessage("null")
	}

	outBytes, err := marshalJSONNoEscape(struct {
		Logged  bool            `json:"logged"`
		Level   string          `json:"level"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}{
		Logged:  true,
		Level:   level,
		Message: rendered,
		Data:    dataField,
	})
	if err != nil {
		return core.NodeOutput{}, core.NewExecutionFailedError(fmt.Sprintf("failed to serialize log output: %v", err))
	}

	return core.NewDefaultNodeOutput(outBytes), nil
}

func parseLogConfig(config json.RawMessage) (logConfig, string, error) {
	trimmed := bytes.TrimSpace(config)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return logConfig{}, "", core.NewInvalidConfigError("invalid log config: expected JSON object")
	}

	var cfg logConfig
	if err := json.Unmarshal(trimmed, &cfg); err != nil {
		return logConfig{}, "", core.NewInvalidConfigError(fmt.Sprintf("invalid log config: %v", err))
	}

	level := "info"
	if cfg.Level != nil {
		switch *cfg.Level {
		case "debug", "info", "warn", "error":
			level = *cfg.Level
		default:
			return logConfig{}, "", core.NewInvalidConfigError(fmt.Sprintf("invalid log level %q (expected debug, info, warn, or error)", *cfg.Level))
		}
	}

	if strings.TrimSpace(cfg.Message) == "" {
		return logConfig{}, "", core.NewInvalidConfigError("log 'message' must not be empty")
	}

	return cfg, level, nil
}
