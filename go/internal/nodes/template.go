// Package nodes provides AutoFlow's concrete MVP node implementations,
// template interpolation helpers, and the thread-safe NodeRegistry.
//
// It depends only on internal/core contracts so node implementations stay
// decoupled from the DAG ExecutionEngine, storage, and HTTP server.
package nodes

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"strings"

	"github.com/autoflow/autoflow-go/internal/core"
)

// ExtractPath traverses a decoded JSON value (maps and slices) along a
// dot-separated path such as "body.user.id" or "items.0.name".
//
// An empty or whitespace-only path returns root itself with ok=true.
// If any segment is missing or encounters a non-container value, it returns (nil, false).
func ExtractPath(root any, path string) (any, bool) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return root, true
	}

	current := root
	for _, segment := range strings.Split(trimmed, ".") {
		switch container := current.(type) {
		case map[string]any:
			val, ok := container[segment]
			if !ok {
				return nil, false
			}
			current = val
		case []any:
			idx, err := strconv.ParseUint(segment, 10, 64)
			if err != nil || idx >= uint64(len(container)) {
				return nil, false
			}
			current = container[int(idx)]
		default:
			return nil, false
		}
	}

	return current, true
}

// ResolveTemplate replaces {{input}}, {{input.*}}, {{nodes.<id>}}, and
// {{nodes.<id>.*}} placeholders inside tmpl using values from input.
//
// Unclosed "{{" markers are left untouched as literal text. Missing paths
// resolve to "" and emit a warning via log/slog so optional fields do not fail workflows.
func ResolveTemplate(tmpl string, input core.NodeInput) string {
	if !strings.Contains(tmpl, "{{") {
		return tmpl
	}
	res := newTemplateResolver(input)
	return res.resolveString(tmpl)
}

// ResolveJSONTemplates recursively interpolates {{...}} placeholders inside all
// string values of raw JSON while preserving non-string JSON types and numbers.
func ResolveJSONTemplates(raw json.RawMessage, input core.NodeInput) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, errors.New("empty JSON payload")
	}

	val, err := decodeJSONWithNumbers(trimmed)
	if err != nil {
		return nil, err
	}

	res := newTemplateResolver(input)
	resolved := res.resolveValue(val)
	return marshalJSONNoEscape(resolved)
}

type decodedJSONEntry struct {
	val   any
	valid bool
}

// templateResolver lazily decodes input.Data and upstream outputs once per
// ResolveTemplate/ResolveJSONTemplates invocation to avoid repeated unmarshaling.
type templateResolver struct {
	input        core.NodeInput
	dataEntry    *decodedJSONEntry
	upstreamVals map[string]decodedJSONEntry
}

func newTemplateResolver(input core.NodeInput) *templateResolver {
	return &templateResolver{input: input}
}

func (r *templateResolver) resolveValue(val any) any {
	switch v := val.(type) {
	case string:
		return r.resolveString(v)
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = r.resolveValue(item)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, item := range v {
			out[k] = r.resolveValue(item)
		}
		return out
	default:
		return val
	}
}

func (r *templateResolver) resolveString(tmpl string) string {
	if !strings.Contains(tmpl, "{{") {
		return tmpl
	}

	var out strings.Builder
	out.Grow(len(tmpl))
	rest := tmpl

	for {
		start := strings.Index(rest, "{{")
		if start < 0 {
			out.WriteString(rest)
			return out.String()
		}

		out.WriteString(rest[:start])
		afterOpen := rest[start+2:]
		end := strings.Index(afterOpen, "}}")
		if end < 0 {
			// Unclosed placeholder: copy remaining literal text as-is.
			out.WriteString(rest[start:])
			return out.String()
		}

		expr := strings.TrimSpace(afterOpen[:end])
		out.WriteString(r.lookupExpression(expr))
		rest = afterOpen[end+2:]
	}
}

func (r *templateResolver) lookupExpression(expr string) string {
	val, ok := r.resolveExpression(expr)
	if !ok {
		slog.Warn("template expression path not found", "expression", expr)
		return ""
	}
	return valueToString(val)
}

func (r *templateResolver) resolveExpression(expr string) (any, bool) {
	if expr == "input" {
		data, ok := r.decodedInputData()
		if !ok {
			return nil, false
		}
		return data, true
	}

	if path, ok := strings.CutPrefix(expr, "input."); ok {
		data, dataOK := r.decodedInputData()
		if !dataOK {
			return nil, false
		}
		return ExtractPath(data, path)
	}

	if nodeExpr, ok := strings.CutPrefix(expr, "nodes."); ok {
		nodeID, path, hasDot := strings.Cut(nodeExpr, ".")
		nodeVal, nodeOK := r.decodedUpstream(nodeID)
		if !nodeOK {
			return nil, false
		}
		if !hasDot {
			return nodeVal, true
		}
		return ExtractPath(nodeVal, path)
	}

	return nil, false
}

func (r *templateResolver) decodedInputData() (any, bool) {
	if r.dataEntry == nil {
		val, err := decodeJSONWithNumbers(r.input.Data)
		r.dataEntry = &decodedJSONEntry{val: val, valid: err == nil}
	}
	return r.dataEntry.val, r.dataEntry.valid
}

func (r *templateResolver) decodedUpstream(nodeID string) (any, bool) {
	if r.upstreamVals != nil {
		if entry, ok := r.upstreamVals[nodeID]; ok {
			return entry.val, entry.valid
		}
	}

	raw, exists := r.input.UpstreamOutputs[nodeID]
	if !exists {
		return nil, false
	}

	val, err := decodeJSONWithNumbers(raw)
	entry := decodedJSONEntry{val: val, valid: err == nil}
	if r.upstreamVals == nil {
		r.upstreamVals = make(map[string]decodedJSONEntry)
	}
	r.upstreamVals[nodeID] = entry
	return entry.val, entry.valid
}

// decodeJSONWithNumbers decodes JSON into Go primitives while preserving numeric
// formatting via json.Number so large integers do not turn into scientific notation.
func decodeJSONWithNumbers(raw json.RawMessage) (any, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, nil
	}

	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()

	var val any
	if err := dec.Decode(&val); err != nil {
		return nil, err
	}

	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, errors.New("unexpected trailing JSON content")
	}

	return val, nil
}

// marshalJSONNoEscape serializes v without HTML-escaping characters like '&' or '<'
// inside URLs and templates.
func marshalJSONNoEscape(v any) (json.RawMessage, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return json.RawMessage(bytes.TrimSuffix(buf.Bytes(), []byte("\n"))), nil
}

func valueToString(v any) string {
	switch val := v.(type) {
	case nil:
		return ""
	case string:
		return val
	case bool:
		return strconv.FormatBool(val)
	case json.Number:
		return val.String()
	case float64:
		return strconv.FormatFloat(val, 'g', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(val), 'g', -1, 32)
	case int:
		return strconv.Itoa(val)
	case int64:
		return strconv.FormatInt(val, 10)
	case uint64:
		return strconv.FormatUint(val, 10)
	default:
		raw, err := marshalJSONNoEscape(val)
		if err != nil {
			return fmt.Sprint(val)
		}
		return string(raw)
	}
}
