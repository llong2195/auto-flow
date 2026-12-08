package nodes

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/autoflow/autoflow-go/internal/core"
)

var _ core.NodeExecutor = (*HttpRequestNode)(nil)

const defaultHTTPTimeoutMS int64 = 30_000

type httpRequestConfig struct {
	Method    string            `json:"method"`
	URL       string            `json:"url"`
	Headers   map[string]string `json:"headers"`
	Body      json.RawMessage   `json:"body"`
	TimeoutMS *int64            `json:"timeout_ms"`
}

// HttpRequestNode sends an HTTP request using a shared *http.Client connection pool
// and returns { status, headers, body } as JSON output.
type HttpRequestNode struct {
	// Shared across concurrent node executions to reuse underlying HTTP connections.
	client *http.Client
}

// NewHttpRequestNode creates an HttpRequestNode backed by a shared *http.Client.
func NewHttpRequestNode() *HttpRequestNode {
	return &HttpRequestNode{
		client: &http.Client{},
	}
}

// Metadata returns the NodeMetadata describing http_request.
func (n *HttpRequestNode) Metadata() core.NodeMetadata {
	return core.NodeMetadata{
		NodeType:    "http_request",
		DisplayName: "HTTP Request",
		Description: "Gửi HTTP Request và trả về status, headers, body",
		Category:    "action",
		OutputPorts: []string{core.DefaultHandle},
		ConfigSchema: json.RawMessage(`{
			"type": "object",
			"required": ["method", "url"],
			"properties": {
				"method": {
					"type": "string",
					"enum": ["GET", "POST", "PUT", "PATCH", "DELETE"],
					"default": "GET"
				},
				"url": {
					"type": "string",
					"description": "URL đích (hỗ trợ nội suy {{input.*}} / {{nodes.*}})"
				},
				"headers": {
					"type": "object",
					"additionalProperties": { "type": "string" }
				},
				"body": {
					"description": "JSON request body tùy chọn"
				},
				"timeout_ms": {
					"type": "integer",
					"minimum": 1,
					"default": 30000
				}
			}
		}`),
	}
}

// ValidateConfig validates method, url, headers, body, and timeout_ms.
func (n *HttpRequestNode) ValidateConfig(config json.RawMessage) error {
	_, err := parseHTTPRequestConfig(config)
	return err
}

// Execute performs the HTTP request with template interpolation, per-request timeout,
// and parent context cancellation support. Non-2xx responses are returned cleanly in output.
func (n *HttpRequestNode) Execute(ctx context.Context, nodeCtx core.NodeContext, input core.NodeInput) (core.NodeOutput, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return core.NodeOutput{}, core.ErrCancelled
	}

	cfg, err := parseHTTPRequestConfig(nodeCtx.Config)
	if err != nil {
		return core.NodeOutput{}, err
	}

	resolvedURL := ResolveTemplate(cfg.URL, input)
	if strings.TrimSpace(resolvedURL) == "" {
		return core.NodeOutput{}, core.NewExecutionFailedError("http_request resolved 'url' must not be empty")
	}

	reqBody, hasBody, err := resolveHTTPBody(cfg.Body, input)
	if err != nil {
		return core.NodeOutput{}, core.NewExecutionFailedError(fmt.Sprintf("failed to resolve http_request body templates: %v", err))
	}

	timeoutMS := defaultHTTPTimeoutMS
	if cfg.TimeoutMS != nil {
		timeoutMS = *cfg.TimeoutMS
	}

	// Derive a child timeout context so per-node timeout_ms triggers fail-fast
	// (ErrExecutionFailed) while parent ctx cancellation yields core.ErrCancelled.
	reqCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMS)*time.Millisecond)
	defer cancel()

	var bodyReader io.Reader
	if hasBody {
		bodyReader = bytes.NewReader(reqBody)
	}

	req, err := http.NewRequestWithContext(reqCtx, cfg.Method, resolvedURL, bodyReader)
	if err != nil {
		if ctx.Err() != nil {
			return core.NodeOutput{}, core.ErrCancelled
		}
		return core.NodeOutput{}, core.NewExecutionFailedError(fmt.Sprintf("invalid http request: %v", err))
	}

	if hasBody {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range cfg.Headers {
		resolvedVal := ResolveTemplate(v, input)
		if strings.EqualFold(k, "Host") {
			req.Host = resolvedVal
		} else {
			req.Header.Set(k, resolvedVal)
		}
	}

	resp, err := n.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return core.NodeOutput{}, core.ErrCancelled
		}
		return core.NodeOutput{}, core.NewExecutionFailedError(fmt.Sprintf("http request failed: %v", err))
	}
	defer resp.Body.Close()

	rawBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		if ctx.Err() != nil {
			return core.NodeOutput{}, core.ErrCancelled
		}
		return core.NodeOutput{}, core.NewExecutionFailedError(fmt.Sprintf("failed reading response body: %v", err))
	}
	if ctx.Err() != nil {
		return core.NodeOutput{}, core.ErrCancelled
	}

	respHeaders := make(map[string]string, len(resp.Header))
	for name, vals := range resp.Header {
		respHeaders[strings.ToLower(name)] = strings.Join(vals, ", ")
	}

	parsedBody, err := parseResponseBody(rawBytes)
	if err != nil {
		return core.NodeOutput{}, core.NewExecutionFailedError(fmt.Sprintf("failed encoding response body: %v", err))
	}

	outBytes, err := marshalJSONNoEscape(struct {
		Status  int               `json:"status"`
		Headers map[string]string `json:"headers"`
		Body    json.RawMessage   `json:"body"`
	}{
		Status:  resp.StatusCode,
		Headers: respHeaders,
		Body:    parsedBody,
	})
	if err != nil {
		return core.NodeOutput{}, core.NewExecutionFailedError(fmt.Sprintf("failed serializing http_request output: %v", err))
	}

	return core.NewDefaultNodeOutput(outBytes), nil
}

func parseHTTPRequestConfig(config json.RawMessage) (httpRequestConfig, error) {
	trimmed := bytes.TrimSpace(config)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return httpRequestConfig{}, core.NewInvalidConfigError("invalid http_request config: expected JSON object")
	}

	var cfg httpRequestConfig
	if err := json.Unmarshal(trimmed, &cfg); err != nil {
		return httpRequestConfig{}, core.NewInvalidConfigError(fmt.Sprintf("invalid http_request config: %v", err))
	}

	switch cfg.Method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		return httpRequestConfig{}, core.NewInvalidConfigError(fmt.Sprintf("invalid http_request method %q (expected GET, POST, PUT, PATCH, or DELETE)", cfg.Method))
	}

	if strings.TrimSpace(cfg.URL) == "" {
		return httpRequestConfig{}, core.NewInvalidConfigError("http_request 'url' must not be empty")
	}

	if cfg.TimeoutMS != nil && *cfg.TimeoutMS <= 0 {
		return httpRequestConfig{}, core.NewInvalidConfigError("http_request 'timeout_ms' must be greater than 0")
	}

	return cfg, nil
}

func resolveHTTPBody(raw json.RawMessage, input core.NodeInput) (json.RawMessage, bool, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, false, nil
	}
	resolved, err := ResolveJSONTemplates(trimmed, input)
	if err != nil {
		return nil, false, err
	}
	return resolved, true, nil
}

func parseResponseBody(rawBytes []byte) (json.RawMessage, error) {
	if len(rawBytes) == 0 {
		return json.RawMessage("null"), nil
	}
	trimmed := bytes.TrimSpace(rawBytes)
	if len(trimmed) > 0 && json.Valid(trimmed) {
		return json.RawMessage(bytes.Clone(trimmed)), nil
	}
	return marshalJSONNoEscape(strings.ToValidUTF8(string(rawBytes), "\ufffd"))
}
