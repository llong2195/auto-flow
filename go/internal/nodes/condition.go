package nodes

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/autoflow/autoflow-go/internal/core"
)

var _ core.NodeExecutor = (*ConditionNode)(nil)

const (
	// TruePort is the active output port emitted when a condition evaluates to true.
	TruePort = "true"
	// FalsePort is the active output port emitted when a condition evaluates to false.
	FalsePort = "false"
)

type conditionConfig struct {
	Field    string          `json:"field"`
	Operator string          `json:"operator"`
	Value    json.RawMessage `json:"value"`
}

// ConditionNode evaluates a predicate against input.Data and activates either the
// "true" or "false" output port.
type ConditionNode struct{}

// NewConditionNode creates a ConditionNode instance.
func NewConditionNode() *ConditionNode {
	return &ConditionNode{}
}

// Metadata returns the NodeMetadata describing condition.
func (n *ConditionNode) Metadata() core.NodeMetadata {
	return core.NodeMetadata{
		NodeType:    "condition",
		DisplayName: "Condition",
		Description: "Kiểm tra điều kiện trên dữ liệu đầu vào và rẽ nhánh true/false",
		Category:    "logic",
		OutputPorts: []string{TruePort, FalsePort},
		ConfigSchema: json.RawMessage(`{
			"type": "object",
			"required": ["field", "operator"],
			"properties": {
				"field": {
					"type": "string",
					"description": "Đường dẫn trường trong input (vd: status, body.ok)"
				},
				"operator": {
					"type": "string",
					"enum": ["equals", "not_equals", "contains", "gt", "lt", "exists", "is_truthy"]
				},
				"value": {
					"description": "Giá trị so sánh (bắt buộc với equals, not_equals, contains, gt, lt)"
				}
			}
		}`),
	}
}

// ValidateConfig checks field, operator, and whether a comparison value is required.
func (n *ConditionNode) ValidateConfig(config json.RawMessage) error {
	_, _, err := parseConditionConfig(config)
	return err
}

// Execute extracts cfg.Field from input.Data, evaluates the predicate, and returns
// { "matched": bool, "branch": "true"|"false", "data": <input.Data> } with ActivePort set.
func (n *ConditionNode) Execute(ctx context.Context, nodeCtx core.NodeContext, input core.NodeInput) (core.NodeOutput, error) {
	if ctx != nil && ctx.Err() != nil {
		return core.NodeOutput{}, core.ErrCancelled
	}

	cfg, expectedVal, err := parseConditionConfig(nodeCtx.Config)
	if err != nil {
		return core.NodeOutput{}, err
	}

	inputVal, err := decodeJSONWithNumbers(input.Data)
	if err != nil {
		return core.NodeOutput{}, core.NewExecutionFailedError(fmt.Sprintf("failed to decode condition input data: %v", err))
	}

	actual, actualExists := ExtractPath(inputVal, cfg.Field)
	hasExpected := len(bytes.TrimSpace(cfg.Value)) > 0 && !bytes.Equal(bytes.TrimSpace(cfg.Value), []byte("null"))
	matched := evaluateCondition(actual, actualExists, cfg.Operator, expectedVal, hasExpected)

	branch := FalsePort
	if matched {
		branch = TruePort
	}

	forwardedData := bytes.Clone(bytes.TrimSpace(input.Data))
	if len(forwardedData) == 0 {
		forwardedData = json.RawMessage("null")
	}

	outBytes, err := marshalJSONNoEscape(struct {
		Matched bool            `json:"matched"`
		Branch  string          `json:"branch"`
		Data    json.RawMessage `json:"data"`
	}{
		Matched: matched,
		Branch:  branch,
		Data:    forwardedData,
	})
	if err != nil {
		return core.NodeOutput{}, core.NewExecutionFailedError(fmt.Sprintf("failed to serialize condition output: %v", err))
	}

	return core.NewNodeOutput(outBytes, branch), nil
}

func parseConditionConfig(config json.RawMessage) (conditionConfig, any, error) {
	trimmed := bytes.TrimSpace(config)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return conditionConfig{}, nil, core.NewInvalidConfigError("invalid condition config: expected JSON object")
	}

	var cfg conditionConfig
	if err := json.Unmarshal(trimmed, &cfg); err != nil {
		return conditionConfig{}, nil, core.NewInvalidConfigError(fmt.Sprintf("invalid condition config: %v", err))
	}

	if strings.TrimSpace(cfg.Field) == "" {
		return conditionConfig{}, nil, core.NewInvalidConfigError("condition 'field' must not be empty")
	}

	requiresValue, validOp := conditionOperatorRequiresValue(cfg.Operator)
	if !validOp {
		return conditionConfig{}, nil, core.NewInvalidConfigError(fmt.Sprintf("invalid condition operator %q", cfg.Operator))
	}

	valTrimmed := bytes.TrimSpace(cfg.Value)
	hasValue := len(valTrimmed) > 0 && !bytes.Equal(valTrimmed, []byte("null"))
	if requiresValue && !hasValue {
		return conditionConfig{}, nil, core.NewInvalidConfigError(fmt.Sprintf("condition operator %q requires 'value'", cfg.Operator))
	}

	var expectedVal any
	if hasValue {
		var err error
		expectedVal, err = decodeJSONWithNumbers(valTrimmed)
		if err != nil {
			return conditionConfig{}, nil, core.NewInvalidConfigError(fmt.Sprintf("invalid condition 'value': %v", err))
		}
	}

	return cfg, expectedVal, nil
}

func conditionOperatorRequiresValue(op string) (requiresValue bool, valid bool) {
	switch op {
	case "equals", "not_equals", "contains", "gt", "lt":
		return true, true
	case "exists", "is_truthy":
		return false, true
	default:
		return false, false
	}
}

func evaluateCondition(actual any, actualExists bool, operator string, expected any, expectedExists bool) bool {
	switch operator {
	case "exists":
		return actualExists && actual != nil
	case "is_truthy":
		return actualExists && isJSONTruthy(actual)
	case "equals":
		return actualExists && expectedExists && jsonValuesEqual(actual, expected)
	case "not_equals":
		if !expectedExists {
			return false
		}
		if !actualExists {
			return true
		}
		return !jsonValuesEqual(actual, expected)
	case "contains":
		if !actualExists || !expectedExists {
			return false
		}
		switch container := actual.(type) {
		case string:
			needle, ok := expected.(string)
			return ok && strings.Contains(container, needle)
		case []any:
			for _, item := range container {
				if jsonValuesEqual(item, expected) {
					return true
				}
			}
			return false
		default:
			return false
		}
	case "gt":
		return compareNumbers(actual, actualExists, expected, expectedExists, func(a, b float64) bool { return a > b })
	case "lt":
		return compareNumbers(actual, actualExists, expected, expectedExists, func(a, b float64) bool { return a < b })
	default:
		return false
	}
}

func isJSONTruthy(val any) bool {
	switch v := val.(type) {
	case nil:
		return false
	case bool:
		return v
	case json.Number:
		f, err := v.Float64()
		return err == nil && f != 0
	case float64:
		return v != 0
	case int:
		return v != 0
	case int64:
		return v != 0
	case string:
		return len(v) > 0
	case []any:
		return len(v) > 0
	case map[string]any:
		return len(v) > 0
	default:
		return false
	}
}

func compareNumbers(
	actual any,
	actualExists bool,
	expected any,
	expectedExists bool,
	cmp func(a, b float64) bool,
) bool {
	if !actualExists || !expectedExists {
		return false
	}
	a, okA := toFloat64(actual)
	b, okB := toFloat64(expected)
	if !okA || !okB || math.IsNaN(a) || math.IsNaN(b) {
		return false
	}
	return cmp(a, b)
}

func toFloat64(val any) (float64, bool) {
	switch v := val.(type) {
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case uint64:
		return float64(v), true
	default:
		return 0, false
	}
}

func jsonValuesEqual(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}

	if na, okA := a.(json.Number); okA {
		nb, okB := b.(json.Number)
		if !okB {
			return false
		}
		if ia, errA := na.Int64(); errA == nil {
			if ib, errB := nb.Int64(); errB == nil {
				return ia == ib
			}
		}
		fa, errA := na.Float64()
		fb, errB := nb.Float64()
		return errA == nil && errB == nil && fa == fb
	}

	switch va := a.(type) {
	case bool:
		vb, ok := b.(bool)
		return ok && va == vb
	case string:
		vb, ok := b.(string)
		return ok && va == vb
	case []any:
		vb, ok := b.([]any)
		if !ok || len(va) != len(vb) {
			return false
		}
		for i := range va {
			if !jsonValuesEqual(va[i], vb[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		vb, ok := b.(map[string]any)
		if !ok || len(va) != len(vb) {
			return false
		}
		for k, itemA := range va {
			itemB, exists := vb[k]
			if !exists || !jsonValuesEqual(itemA, itemB) {
				return false
			}
		}
		return true
	default:
		return false
	}
}
