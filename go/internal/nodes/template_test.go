package nodes_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/autoflow/autoflow-go/internal/core"
	"github.com/autoflow/autoflow-go/internal/nodes"
)

type capturedLogRecord struct {
	Level   slog.Level
	Message string
	Attrs   map[string]any
}

type captureSlogHandler struct {
	mu      sync.Mutex
	records []capturedLogRecord
}

func (h *captureSlogHandler) Enabled(_ context.Context, _ slog.Level) bool {
	return true
}

func (h *captureSlogHandler) Handle(_ context.Context, r slog.Record) error {
	attrs := make(map[string]any)
	r.Attrs(func(a slog.Attr) bool {
		attrs[a.Key] = a.Value.Any()
		return true
	})

	h.mu.Lock()
	h.records = append(h.records, capturedLogRecord{
		Level:   r.Level,
		Message: r.Message,
		Attrs:   attrs,
	})
	h.mu.Unlock()
	return nil
}

func (h *captureSlogHandler) WithAttrs(_ []slog.Attr) slog.Handler { return h }
func (h *captureSlogHandler) WithGroup(_ string) slog.Handler      { return h }

func (h *captureSlogHandler) snapshot() []capturedLogRecord {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]capturedLogRecord, len(h.records))
	copy(out, h.records)
	return out
}

func TestExtractPathObjectsArraysAndEdgeCases(t *testing.T) {
	root := map[string]any{
		"body": map[string]any{
			"id":   json.Number("42"),
			"null": nil,
			"tags": []any{"go", "dag"},
		},
	}

	if v, ok := nodes.ExtractPath(root, ""); !ok || v == nil {
		t.Fatalf("empty path should return root, got (%v, %v)", v, ok)
	}
	if v, ok := nodes.ExtractPath(root, "  body.tags.1  "); !ok || v != "dag" {
		t.Fatalf("expected 'dag', got (%v, %v)", v, ok)
	}
	if v, ok := nodes.ExtractPath(root, "body.null"); !ok || v != nil {
		t.Fatalf("expected (nil, true) for explicit null key, got (%v, %v)", v, ok)
	}
	if _, ok := nodes.ExtractPath(root, "body.missing"); ok {
		t.Fatal("expected missing key to return ok=false")
	}
	if _, ok := nodes.ExtractPath(root, "body.tags.2"); ok {
		t.Fatal("expected out-of-bounds index to return ok=false")
	}
	if _, ok := nodes.ExtractPath(root, "body.tags.-1"); ok {
		t.Fatal("expected negative index to return ok=false")
	}
	if _, ok := nodes.ExtractPath(root, "body.tags.abc"); ok {
		t.Fatal("expected non-numeric index to return ok=false")
	}
	if _, ok := nodes.ExtractPath(root, "body.id.nested"); ok {
		t.Fatal("expected traversal through scalar to return ok=false")
	}
}

func TestResolveTemplateInputUpstreamAndNumbers(t *testing.T) {
	input := core.NodeInput{
		Data: json.RawMessage(`{"user":{"name":"An"},"big":1000000,"flag":true,"empty":null}`),
		UpstreamOutputs: map[string]json.RawMessage{
			"http_1": json.RawMessage(`{"status":200,"body":{"id":42,"tags":["rust","dag"]}}`),
		},
	}

	got := nodes.ResolveTemplate(
		"User={{input.user.name}}, big={{input.big}}, flag={{input.flag}}, empty={{input.empty}}, id={{nodes.http_1.body.id}}, tag={{ nodes.http_1.body.tags.0 }}",
		input,
	)
	want := "User=An, big=1000000, flag=true, empty=, id=42, tag=rust"
	if got != want {
		t.Fatalf("ResolveTemplate mismatch:\ngot:  %q\nwant: %q", got, want)
	}

	fullNode := nodes.ResolveTemplate("node={{nodes.http_1}}", input)
	if !strings.Contains(fullNode, `"status":200`) {
		t.Fatalf("expected {{nodes.http_1}} to serialize JSON object, got %q", fullNode)
	}

	fullInput := nodes.ResolveTemplate("in={{input}}", core.NodeInput{Data: json.RawMessage(`{"ok":true}`)})
	if fullInput != `in={"ok":true}` {
		t.Fatalf("expected {{input}} to serialize JSON object, got %q", fullInput)
	}
}

func TestResolveTemplateMissingPathLogsWarningAndPreservesUnclosed(t *testing.T) {
	prev := slog.Default()
	handler := &captureSlogHandler{}
	slog.SetDefault(slog.New(handler))
	t.Cleanup(func() { slog.SetDefault(prev) })

	input := core.NodeInput{
		Data:            json.RawMessage(`{"token":"abc"}`),
		UpstreamOutputs: map[string]json.RawMessage{},
	}

	got := nodes.ResolveTemplate("a={{input.missing}} b={{nodes.unknown.id}} c={{unclosed", input)
	if got != "a= b= c={{unclosed" {
		t.Fatalf("unexpected template result: %q", got)
	}

	records := handler.snapshot()
	if len(records) != 2 {
		t.Fatalf("expected 2 warning logs for missing paths, got %d (%+v)", len(records), records)
	}
	for _, rec := range records {
		if rec.Level != slog.LevelWarn {
			t.Fatalf("expected WARN level, got %v", rec.Level)
		}
	}
}

func TestResolveJSONTemplatesPreservesTypesAndNoHTMLEscape(t *testing.T) {
	input := core.NodeInput{
		Data: json.RawMessage(`{"token":"abc","id":7}`),
	}

	raw := json.RawMessage(`{
		"auth": "Bearer {{input.token}}",
		"url": "https://example.com?a=1&id={{input.id}}",
		"items": ["{{input.token}}", 123, false, null],
		"nested": {"x": "{{input.id}}"}
	}`)

	resolved, err := nodes.ResolveJSONTemplates(raw, input)
	if err != nil {
		t.Fatalf("ResolveJSONTemplates error: %v", err)
	}

	if bytes.Contains(resolved, []byte(`\u0026`)) {
		t.Fatalf("expected no HTML escaping of '&', got %s", resolved)
	}

	var decoded map[string]any
	if err := json.Unmarshal(resolved, &decoded); err != nil {
		t.Fatalf("unmarshal resolved json: %v", err)
	}
	if decoded["auth"] != "Bearer abc" {
		t.Fatalf("unexpected auth: %v", decoded["auth"])
	}
	if decoded["url"] != "https://example.com?a=1&id=7" {
		t.Fatalf("unexpected url: %v", decoded["url"])
	}

	items := decoded["items"].([]any)
	if items[0] != "abc" || items[1] != float64(123) || items[2] != false || items[3] != nil {
		t.Fatalf("unexpected items: %#v", items)
	}

	if _, err := nodes.ResolveJSONTemplates(json.RawMessage(`{bad`), input); err == nil {
		t.Fatal("expected error for invalid JSON")
	}
	if _, err := nodes.ResolveJSONTemplates(nil, input); err == nil {
		t.Fatal("expected error for empty JSON")
	}
}
