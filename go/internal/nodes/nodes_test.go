package nodes_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/autoflow/autoflow-go/internal/core"
	"github.com/autoflow/autoflow-go/internal/nodes"
	"github.com/google/uuid"
)

func makeNodeCtx(nodeID string, configJSON string) core.NodeContext {
	return core.NodeContext{
		ExecutionID: uuid.New(),
		NodeID:      nodeID,
		Config:      json.RawMessage(configJSON),
	}
}

func TestManualTriggerNode(t *testing.T) {
	node := nodes.NewManualTriggerNode()

	// Runtime payload takes precedence over default_payload.
	out, err := node.Execute(
		context.Background(),
		makeNodeCtx("t1", `{"default_payload":{"fallback":true}}`),
		core.NodeInput{Data: json.RawMessage(`{"user_id":99}`)},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.ActivePort != core.DefaultHandle {
		t.Fatalf("expected active port %q, got %q", core.DefaultHandle, out.ActivePort)
	}

	var decoded struct {
		TriggeredAt string         `json:"triggered_at"`
		Payload     map[string]any `json:"payload"`
	}
	if err := json.Unmarshal(out.Data, &decoded); err != nil {
		t.Fatalf("unmarshal output: %v", err)
	}
	if _, err := time.Parse(time.RFC3339, decoded.TriggeredAt); err != nil {
		t.Fatalf("expected RFC3339 triggered_at, got %q (%v)", decoded.TriggeredAt, err)
	}
	if decoded.Payload["user_id"] != float64(99) {
		t.Fatalf("expected runtime payload user_id=99, got %#v", decoded.Payload)
	}

	// Null runtime input falls back to default_payload.
	outFallback, err := node.Execute(
		context.Background(),
		makeNodeCtx("t1", `{"default_payload":{"env":"dev"}}`),
		core.NodeInput{Data: json.RawMessage("null")},
	)
	if err != nil {
		t.Fatalf("unexpected fallback error: %v", err)
	}
	if err := json.Unmarshal(outFallback.Data, &decoded); err != nil {
		t.Fatalf("unmarshal fallback output: %v", err)
	}
	if decoded.Payload["env"] != "dev" {
		t.Fatalf("expected default_payload env=dev, got %#v", decoded.Payload)
	}

	// Validation checks.
	if err := node.ValidateConfig(json.RawMessage(`{}`)); err != nil {
		t.Fatalf("expected empty object config to be valid, got %v", err)
	}
	if err := node.ValidateConfig(json.RawMessage(`null`)); err != nil {
		t.Fatalf("expected null config to be valid, got %v", err)
	}
	if err := node.ValidateConfig(json.RawMessage(`[]`)); !errors.Is(err, core.ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for array config, got %v", err)
	}

	// Cancelled context returns ErrCancelled.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := node.Execute(ctx, makeNodeCtx("t1", `{}`), core.NodeInput{}); !errors.Is(err, core.ErrCancelled) {
		t.Fatalf("expected ErrCancelled, got %v", err)
	}
}

func TestHttpRequestNodeGetPostNon2xxAndInterpolation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/items/7":
			if r.Method != http.MethodGet {
				t.Errorf("expected GET, got %s", r.Method)
			}
			if r.Header.Get("Authorization") != "Bearer tok-1" {
				t.Errorf("unexpected auth header: %q", r.Header.Get("Authorization"))
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true,"id":7}`))
		case "/submit":
			if r.Method != http.MethodPost {
				t.Errorf("expected POST, got %s", r.Method)
			}
			bodyBytes, _ := io.ReadAll(r.Body)
			var payload map[string]any
			if err := json.Unmarshal(bodyBytes, &payload); err != nil {
				t.Errorf("expected valid JSON body, got %s (%v)", bodyBytes, err)
			}
			if payload["user"] != "Binh" || payload["count"] != float64(3) {
				t.Errorf("unexpected interpolated body: %#v", payload)
			}
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("busy"))
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srv.Close()

	node := nodes.NewHttpRequestNode()

	// 1. GET with URL and header interpolation + JSON response parsing.
	outGet, err := node.Execute(
		context.Background(),
		makeNodeCtx("http_1", `{
			"method": "GET",
			"url": "`+srv.URL+`/items/{{input.id}}",
			"headers": {"Authorization": "Bearer {{nodes.auth.token}}"}
		}`),
		core.NodeInput{
			Data:            json.RawMessage(`{"id":7}`),
			UpstreamOutputs: map[string]json.RawMessage{"auth": json.RawMessage(`{"token":"tok-1"}`)},
		},
	)
	if err != nil {
		t.Fatalf("GET failed: %v", err)
	}
	var respGet struct {
		Status  int               `json:"status"`
		Headers map[string]string `json:"headers"`
		Body    map[string]any    `json:"body"`
	}
	if err := json.Unmarshal(outGet.Data, &respGet); err != nil {
		t.Fatalf("unmarshal GET output: %v", err)
	}
	if respGet.Status != http.StatusOK || respGet.Body["ok"] != true {
		t.Fatalf("unexpected GET output: %+v", respGet)
	}
	if respGet.Headers["content-type"] != "application/json" {
		t.Fatalf("expected lowercase content-type header, got %#v", respGet.Headers)
	}

	// 2. POST with JSON body interpolation and non-2xx status returned cleanly.
	outPost, err := node.Execute(
		context.Background(),
		makeNodeCtx("http_2", `{
			"method": "POST",
			"url": "`+srv.URL+`/submit",
			"body": {"user": "{{input.name}}", "count": 3}
		}`),
		core.NodeInput{Data: json.RawMessage(`{"name":"Binh"}`)},
	)
	if err != nil {
		t.Fatalf("expected non-2xx response to return cleanly without error, got %v", err)
	}
	var respPost struct {
		Status int    `json:"status"`
		Body   string `json:"body"`
	}
	if err := json.Unmarshal(outPost.Data, &respPost); err != nil {
		t.Fatalf("unmarshal POST output: %v", err)
	}
	if respPost.Status != http.StatusServiceUnavailable || respPost.Body != "busy" {
		t.Fatalf("unexpected POST output: %+v", respPost)
	}

	// 3. Empty 204 body becomes JSON null.
	outEmpty, err := node.Execute(
		context.Background(),
		makeNodeCtx("http_3", `{"method":"DELETE","url":"`+srv.URL+`/empty"}`),
		core.NodeInput{},
	)
	if err != nil {
		t.Fatalf("DELETE failed: %v", err)
	}
	var respEmpty struct {
		Status int `json:"status"`
		Body   any `json:"body"`
	}
	if err := json.Unmarshal(outEmpty.Data, &respEmpty); err != nil {
		t.Fatalf("unmarshal DELETE output: %v", err)
	}
	if respEmpty.Status != http.StatusNoContent || respEmpty.Body != nil {
		t.Fatalf("expected 204 with null body, got %+v", respEmpty)
	}
}

func TestHttpRequestNodeCancellationTimeoutAndConcurrency(t *testing.T) {
	release := make(chan struct{})
	defer close(release)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fast" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"fast":true}`))
			return
		}
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer srv.Close()

	node := nodes.NewHttpRequestNode()

	// Cancellation via parent context yields core.ErrCancelled promptly.
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	_, err := node.Execute(
		ctx,
		makeNodeCtx("http_cancel", `{"method":"GET","url":"`+srv.URL+`/slow"}`),
		core.NodeInput{},
	)
	if !errors.Is(err, core.ErrCancelled) {
		t.Fatalf("expected core.ErrCancelled, got %v", err)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("cancellation took too long: %v", time.Since(start))
	}

	// Internal timeout_ms expiration yields core.ErrExecutionFailed (NOT ErrCancelled).
	_, err = node.Execute(
		context.Background(),
		makeNodeCtx("http_timeout", `{"method":"GET","url":"`+srv.URL+`/slow","timeout_ms":25}`),
		core.NodeInput{},
	)
	if !errors.Is(err, core.ErrExecutionFailed) || errors.Is(err, core.ErrCancelled) {
		t.Fatalf("expected ErrExecutionFailed (non-cancelled) on timeout, got %v", err)
	}

	// Concurrent reuse of shared *http.Client under -race.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out, execErr := node.Execute(
				context.Background(),
				makeNodeCtx("http_fast", `{"method":"GET","url":"`+srv.URL+`/fast"}`),
				core.NodeInput{},
			)
			if execErr != nil {
				t.Errorf("concurrent http request failed: %v", execErr)
				return
			}
			if out.ActivePort != core.DefaultHandle {
				t.Errorf("unexpected active port: %s", out.ActivePort)
			}
		}()
	}
	wg.Wait()

	// Config validation checks.
	invalidConfigs := []string{
		`{}`,
		`null`,
		`{"method":"GET","url":""}`,
		`{"method":"FETCH","url":"http://localhost"}`,
		`{"method":"get","url":"http://localhost"}`,
		`{"method":"GET","url":"http://localhost","timeout_ms":0}`,
		`{"method":"GET","url":"http://localhost","timeout_ms":-5}`,
	}
	for _, cfg := range invalidConfigs {
		if err := node.ValidateConfig(json.RawMessage(cfg)); !errors.Is(err, core.ErrInvalidConfig) {
			t.Fatalf("expected ErrInvalidConfig for %s, got %v", cfg, err)
		}
	}
	for _, method := range []string{"GET", "POST", "PUT", "PATCH", "DELETE"} {
		cfg := `{"method":"` + method + `","url":"http://localhost"}`
		if err := node.ValidateConfig(json.RawMessage(cfg)); err != nil {
			t.Fatalf("expected valid config for %s, got %v", method, err)
		}
	}
}

func TestConditionNodeAllOperatorsAndValidation(t *testing.T) {
	node := nodes.NewConditionNode()

	cases := []struct {
		name     string
		cfg      string
		data     string
		wantPort string
	}{
		{"equals_true", `{"field":"status","operator":"equals","value":200}`, `{"status":200}`, nodes.TruePort},
		{"equals_false_type_mismatch", `{"field":"status","operator":"equals","value":"200"}`, `{"status":200}`, nodes.FalsePort},
		{"not_equals_missing", `{"field":"err","operator":"not_equals","value":"ok"}`, `{}`, nodes.TruePort},
		{"not_equals_same", `{"field":"status","operator":"not_equals","value":200}`, `{"status":200}`, nodes.FalsePort},
		{"contains_string", `{"field":"body.msg","operator":"contains","value":"ok"}`, `{"body":{"msg":"all ok now"}}`, nodes.TruePort},
		{"contains_array", `{"field":"tags","operator":"contains","value":"go"}`, `{"tags":["rust","go"]}`, nodes.TruePort},
		{"gt_false", `{"field":"count","operator":"gt","value":10}`, `{"count":5}`, nodes.FalsePort},
		{"gt_true", `{"field":"count","operator":"gt","value":10}`, `{"count":15}`, nodes.TruePort},
		{"lt_true", `{"field":"count","operator":"lt","value":10}`, `{"count":5.5}`, nodes.TruePort},
		{"exists_missing", `{"field":"body.err","operator":"exists"}`, `{"body":{}}`, nodes.FalsePort},
		{"exists_null", `{"field":"body.err","operator":"exists"}`, `{"body":{"err":null}}`, nodes.FalsePort},
		{"exists_present", `{"field":"body.err","operator":"exists"}`, `{"body":{"err":""}}`, nodes.TruePort},
		{"is_truthy_true", `{"field":"active","operator":"is_truthy"}`, `{"active":true}`, nodes.TruePort},
		{"is_truthy_zero", `{"field":"count","operator":"is_truthy"}`, `{"count":0}`, nodes.FalsePort},
		{"is_truthy_nonempty_str", `{"field":"name","operator":"is_truthy"}`, `{"name":"hi"}`, nodes.TruePort},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := node.Execute(
				context.Background(),
				makeNodeCtx("cond_1", tc.cfg),
				core.NodeInput{Data: json.RawMessage(tc.data)},
			)
			if err != nil {
				t.Fatalf("Execute error: %v", err)
			}
			if out.ActivePort != tc.wantPort {
				t.Fatalf("ActivePort = %q, want %q", out.ActivePort, tc.wantPort)
			}
			var decoded struct {
				Matched bool            `json:"matched"`
				Branch  string          `json:"branch"`
				Data    json.RawMessage `json:"data"`
			}
			if err := json.Unmarshal(out.Data, &decoded); err != nil {
				t.Fatalf("unmarshal condition output: %v", err)
			}
			if decoded.Branch != tc.wantPort || decoded.Matched != (tc.wantPort == nodes.TruePort) {
				t.Fatalf("unexpected condition payload: %+v", decoded)
			}
			if string(decoded.Data) != tc.data {
				t.Fatalf("expected forwarded data %s, got %s", tc.data, decoded.Data)
			}
		})
	}

	invalid := []string{
		`{"field":"","operator":"exists"}`,
		`{"field":"status","operator":"equals"}`,
		`{"field":"status","operator":"bogus"}`,
		`null`,
	}
	for _, cfg := range invalid {
		if err := node.ValidateConfig(json.RawMessage(cfg)); !errors.Is(err, core.ErrInvalidConfig) {
			t.Fatalf("expected ErrInvalidConfig for %s, got %v", cfg, err)
		}
	}
}

func TestDelayNodeWaitCancelAndValidation(t *testing.T) {
	node := nodes.NewDelayNode()

	// Normal short delay forwards input.Data.
	out, err := node.Execute(
		context.Background(),
		makeNodeCtx("delay_1", `{"duration_ms":15}`),
		core.NodeInput{Data: json.RawMessage(`{"step":1}`)},
	)
	if err != nil {
		t.Fatalf("delay failed: %v", err)
	}
	if out.ActivePort != core.DefaultHandle || string(out.Data) != `{"step":1}` {
		t.Fatalf("unexpected delay output: port=%q data=%s", out.ActivePort, out.Data)
	}

	// Context cancellation aborts immediately instead of waiting 5 seconds.
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(15 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	_, err = node.Execute(ctx, makeNodeCtx("delay_2", `{"duration_ms":5000}`), core.NodeInput{})
	if !errors.Is(err, core.ErrCancelled) {
		t.Fatalf("expected ErrCancelled, got %v", err)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("delay cancellation took too long: %v", time.Since(start))
	}

	// Config validation bounds.
	for _, validCfg := range []string{`{"duration_ms":0}`, `{"duration_ms":300000}`} {
		if err := node.ValidateConfig(json.RawMessage(validCfg)); err != nil {
			t.Fatalf("expected %s to be valid, got %v", validCfg, err)
		}
	}
	for _, invalidCfg := range []string{`{}`, `{"duration_ms":-1}`, `{"duration_ms":300001}`, `{"duration_ms":1.5}`, `{"duration_ms":"10"}`} {
		if err := node.ValidateConfig(json.RawMessage(invalidCfg)); !errors.Is(err, core.ErrInvalidConfig) {
			t.Fatalf("expected ErrInvalidConfig for %s, got %v", invalidCfg, err)
		}
	}
}

func TestLogNodeLevelsInterpolationAndValidation(t *testing.T) {
	prev := slog.Default()
	handler := &captureSlogHandler{}
	slog.SetDefault(slog.New(handler))
	t.Cleanup(func() { slog.SetDefault(prev) })

	node := nodes.NewLogNode()
	execID := uuid.New()

	for _, tc := range []struct {
		cfg       string
		wantLevel string
		slogLevel slog.Level
	}{
		{`{"message":"Status={{input.status}}"}`, "info", slog.LevelInfo},
		{`{"level":"debug","message":"Status={{input.status}}"}`, "debug", slog.LevelDebug},
		{`{"level":"warn","message":"Status={{input.status}}"}`, "warn", slog.LevelWarn},
		{`{"level":"error","message":"Status={{input.status}}"}`, "error", slog.LevelError},
	} {
		out, err := node.Execute(
			context.Background(),
			core.NodeContext{
				ExecutionID: execID,
				NodeID:      "log_1",
				Config:      json.RawMessage(tc.cfg),
			},
			core.NodeInput{Data: json.RawMessage(`{"status":201}`)},
		)
		if err != nil {
			t.Fatalf("log execute error (%s): %v", tc.cfg, err)
		}
		var decoded struct {
			Logged  bool            `json:"logged"`
			Level   string          `json:"level"`
			Message string          `json:"message"`
			Data    json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(out.Data, &decoded); err != nil {
			t.Fatalf("unmarshal log output: %v", err)
		}
		if !decoded.Logged || decoded.Level != tc.wantLevel || decoded.Message != "Status=201" || string(decoded.Data) != `{"status":201}` {
			t.Fatalf("unexpected log output: %+v", decoded)
		}
	}

	records := handler.snapshot()
	if len(records) != 4 {
		t.Fatalf("expected 4 slog records, got %d", len(records))
	}
	if records[0].Attrs["execution_id"] != execID.String() || records[0].Attrs["node_id"] != "log_1" {
		t.Fatalf("expected execution_id and node_id attrs, got %#v", records[0].Attrs)
	}

	for _, invalidCfg := range []string{`{"level":"info"}`, `{"message":"   "}`, `{"level":"fatal","message":"ok"}`} {
		if err := node.ValidateConfig(json.RawMessage(invalidCfg)); !errors.Is(err, core.ErrInvalidConfig) {
			t.Fatalf("expected ErrInvalidConfig for %s, got %v", invalidCfg, err)
		}
	}
}

func TestRegistryValidatesCompleteFiveNodeWorkflow(t *testing.T) {
	reg := nodes.NewDefaultRegistry()

	wf := core.NewWorkflow(
		"MVP 5-Node Flow",
		"End-to-end validation test",
		[]core.WorkflowNode{
			core.NewWorkflowNode("t1", core.ManualTriggerType, "Start", json.RawMessage(`{}`)),
			core.NewWorkflowNode("http1", "http_request", "Fetch", json.RawMessage(`{"method":"GET","url":"http://127.0.0.1:8080/health"}`)),
			core.NewWorkflowNode("cond1", "condition", "Check 200", json.RawMessage(`{"field":"status","operator":"equals","value":200}`)),
			core.NewWorkflowNode("delay1", "delay", "Wait", json.RawMessage(`{"duration_ms":50}`)),
			core.NewWorkflowNode("log1", "log", "Log OK", json.RawMessage(`{"level":"info","message":"Done"}`)),
		},
		[]core.WorkflowEdge{
			core.NewWorkflowEdge("e1", "t1", "http1"),
			core.NewWorkflowEdge("e2", "http1", "cond1"),
			core.NewWorkflowEdge("e3", "cond1", "delay1").WithSourceHandle("true"),
			core.NewWorkflowEdge("e4", "delay1", "log1"),
			core.NewWorkflowEdge("e5", "cond1", "log1").WithSourceHandle("false"),
		},
	)

	if err := core.ValidateWorkflowWithResolver(wf, reg); err != nil {
		t.Fatalf("expected 5-node workflow validation to pass, got %v", err)
	}
}

func TestRegistryCatchesInvalidNodeConfigAndHandle(t *testing.T) {
	reg := nodes.NewDefaultRegistry()

	wf := core.NewWorkflow(
		"Invalid Flow",
		"",
		[]core.WorkflowNode{
			core.NewWorkflowNode("t1", core.ManualTriggerType, "Start", json.RawMessage(`{}`)),
			core.NewWorkflowNode("http1", "http_request", "Bad HTTP", json.RawMessage(`{"method":"GET","url":""}`)),
		},
		[]core.WorkflowEdge{
			core.NewWorkflowEdge("e1", "t1", "http1").WithSourceHandle("true"),
		},
	)

	err := core.ValidateWorkflowWithResolver(wf, reg)
	var valErr *core.ValidationError
	if !errors.As(err, &valErr) {
		t.Fatalf("expected *core.ValidationError, got %v", err)
	}
	if !valErr.HasCode(core.ValidationInvalidNodeConfig) {
		t.Fatalf("expected INVALID_NODE_CONFIG in %+v", valErr.Issues)
	}
	if !valErr.HasCode(core.ValidationInvalidSourceHandle) {
		t.Fatalf("expected INVALID_SOURCE_HANDLE in %+v", valErr.Issues)
	}
}

func TestExecutionEngineRunsAllFiveNodesEndToEnd(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	reg := nodes.NewDefaultRegistry()
	engine := core.NewExecutionEngine(reg)

	wf := core.NewWorkflow(
		"E2E 5-Node Flow",
		"Integration test with ExecutionEngine",
		[]core.WorkflowNode{
			core.NewWorkflowNode("t1", core.ManualTriggerType, "Start", json.RawMessage(`{"default_payload":{"item":"42"}}`)),
			core.NewWorkflowNode("http1", "http_request", "Fetch", json.RawMessage(`{"method":"GET","url":"`+srv.URL+`/items/{{input.payload.item}}"}`)),
			core.NewWorkflowNode("cond1", "condition", "Check 200", json.RawMessage(`{"field":"status","operator":"equals","value":200}`)),
			core.NewWorkflowNode("delay1", "delay", "Wait", json.RawMessage(`{"duration_ms":5}`)),
			core.NewWorkflowNode("log_ok", "log", "Log OK", json.RawMessage(`{"level":"info","message":"HTTP={{nodes.http1.status}}"}`)),
			core.NewWorkflowNode("log_fail", "log", "Log Fail", json.RawMessage(`{"level":"error","message":"Failed"}`)),
		},
		[]core.WorkflowEdge{
			core.NewWorkflowEdge("e1", "t1", "http1"),
			core.NewWorkflowEdge("e2", "http1", "cond1"),
			core.NewWorkflowEdge("e3", "cond1", "delay1").WithSourceHandle("true"),
			core.NewWorkflowEdge("e4", "delay1", "log_ok"),
			core.NewWorkflowEdge("e5", "cond1", "log_fail").WithSourceHandle("false"),
		},
	)

	eventCh := make(chan core.ExecutionEvent, 32)
	summary, err := engine.Execute(context.Background(), uuid.New(), wf, nil, eventCh)
	close(eventCh)
	if err != nil {
		t.Fatalf("engine execute failed: %v", err)
	}
	if summary.Status != core.ExecutionStatusCompleted {
		t.Fatalf("expected completed execution, got %s (%v)", summary.Status, summary.ErrorMessage)
	}
	if summary.NodeStatuses["log_ok"] != core.NodeExecutionStatusCompleted {
		t.Fatalf("expected log_ok completed, got %s", summary.NodeStatuses["log_ok"])
	}
	if summary.NodeStatuses["log_fail"] != core.NodeExecutionStatusSkipped {
		t.Fatalf("expected log_fail skipped, got %s", summary.NodeStatuses["log_fail"])
	}

	var logOut struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(summary.Outputs["log_ok"], &logOut); err != nil {
		t.Fatalf("unmarshal log_ok output: %v", err)
	}
	if logOut.Message != "HTTP=200" {
		t.Fatalf("expected interpolated log message 'HTTP=200', got %q", logOut.Message)
	}
}
