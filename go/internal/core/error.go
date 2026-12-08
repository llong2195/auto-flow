package core

import (
	"errors"
	"fmt"
)

// ValidationErrorCode is a machine-readable error code returned during workflow validation.
type ValidationErrorCode string

const (
	ValidationEmptyWorkflow          ValidationErrorCode = "EMPTY_WORKFLOW"
	ValidationEmptyNodeID            ValidationErrorCode = "EMPTY_NODE_ID"
	ValidationDuplicateNodeID        ValidationErrorCode = "DUPLICATE_NODE_ID"
	ValidationEmptyEdgeID            ValidationErrorCode = "EMPTY_EDGE_ID"
	ValidationDuplicateEdgeID        ValidationErrorCode = "DUPLICATE_EDGE_ID"
	ValidationUnknownEdgeNode        ValidationErrorCode = "UNKNOWN_EDGE_NODE"
	ValidationSelfLoop               ValidationErrorCode = "SELF_LOOP"
	ValidationCycleDetected          ValidationErrorCode = "CYCLE_DETECTED"
	ValidationMissingTrigger         ValidationErrorCode = "MISSING_TRIGGER"
	ValidationTriggerHasIncomingEdge ValidationErrorCode = "TRIGGER_HAS_INCOMING_EDGE"
	ValidationOrphanRootNode         ValidationErrorCode = "ORPHAN_ROOT_NODE"
	ValidationUnknownNodeType        ValidationErrorCode = "UNKNOWN_NODE_TYPE"
	ValidationInvalidSourceHandle    ValidationErrorCode = "INVALID_SOURCE_HANDLE"
	ValidationInvalidNodeConfig      ValidationErrorCode = "INVALID_NODE_CONFIG"
)

// ValidationIssue describes a single problem discovered during workflow validation.
type ValidationIssue struct {
	Code    ValidationErrorCode `json:"code"`
	NodeID  *string             `json:"node_id"`
	Message string              `json:"message"`
}

// NewValidationIssue creates a ValidationIssue optionally associated with a specific node ID.
func NewValidationIssue(code ValidationErrorCode, nodeID *string, message string) ValidationIssue {
	return ValidationIssue{
		Code:    code,
		NodeID:  nodeID,
		Message: message,
	}
}

// ValidationError aggregates all validation issues discovered in a workflow definition
// so callers and the UI can inspect every problem in one pass.
type ValidationError struct {
	Issues []ValidationIssue `json:"issues"`
}

// NewValidationError wraps a list of validation issues into a *ValidationError.
func NewValidationError(issues []ValidationIssue) *ValidationError {
	if issues == nil {
		issues = []ValidationIssue{}
	}
	return &ValidationError{Issues: issues}
}

// Error implements the error interface.
func (e *ValidationError) Error() string {
	if e == nil || len(e.Issues) == 0 {
		return "workflow validation failed"
	}
	if len(e.Issues) == 1 {
		return fmt.Sprintf("workflow validation failed: %s", e.Issues[0].Message)
	}
	return fmt.Sprintf(
		"workflow validation failed (%d issues): %s; (+%d more)",
		len(e.Issues),
		e.Issues[0].Message,
		len(e.Issues)-1,
	)
}

// HasCode reports whether any issue in the error matches code.
func (e *ValidationError) HasCode(code ValidationErrorCode) bool {
	if e == nil {
		return false
	}
	for _, issue := range e.Issues {
		if issue.Code == code {
			return true
		}
	}
	return false
}

// DomainError sentinel values across core.
var (
	// ErrEmptyWorkflowName indicates a workflow was created or updated with an empty name.
	ErrEmptyWorkflowName = errors.New("workflow name must not be empty")
	// ErrNotFound indicates a requested domain entity could not be found.
	ErrNotFound = errors.New("not found")
)

// NotFoundError wraps ErrNotFound with entity and identifier context.
type NotFoundError struct {
	Entity string
	ID     string
}

// NewNotFoundError creates a NotFoundError wrapping ErrNotFound.
func NewNotFoundError(entity, id string) *NotFoundError {
	return &NotFoundError{Entity: entity, ID: id}
}

func (e *NotFoundError) Error() string {
	if e == nil {
		return ErrNotFound.Error()
	}
	return fmt.Sprintf("%s not found: %s", e.Entity, e.ID)
}

func (e *NotFoundError) Unwrap() error {
	return ErrNotFound
}

// EngineError sentinel values returned when ExecutionEngine cannot start or loses its event consumer.
var (
	// ErrExecutorNotFound indicates no NodeExecutor is registered for a workflow node's type.
	ErrExecutorNotFound = errors.New("no executor registered for node type")
	// ErrEventChannelClosed indicates the ExecutionEvent consumer channel closed prematurely.
	ErrEventChannelClosed = errors.New("execution event channel closed unexpectedly")
)

// ExecutorNotFoundError wraps ErrExecutorNotFound with the missing node type.
type ExecutorNotFoundError struct {
	NodeType string
}

// NewExecutorNotFoundError creates an ExecutorNotFoundError wrapping ErrExecutorNotFound.
func NewExecutorNotFoundError(nodeType string) *ExecutorNotFoundError {
	return &ExecutorNotFoundError{NodeType: nodeType}
}

func (e *ExecutorNotFoundError) Error() string {
	if e == nil {
		return ErrExecutorNotFound.Error()
	}
	return fmt.Sprintf("no executor registered for node type '%s'", e.NodeType)
}

func (e *ExecutorNotFoundError) Unwrap() error {
	return ErrExecutorNotFound
}

// NodeError sentinel values returned by NodeExecutor validation or execution.
var (
	// ErrInvalidConfig indicates a node's JSON configuration is malformed or invalid.
	ErrInvalidConfig = errors.New("invalid node configuration")
	// ErrCancelled indicates a node execution was cancelled via context.
	ErrCancelled = errors.New("node execution cancelled")
	// ErrExecutionFailed indicates a node failed during execution.
	ErrExecutionFailed = errors.New("node execution failed")
)

// NodeError pairs a NodeError sentinel kind with a descriptive message.
type NodeError struct {
	Kind    error
	Message string
}

// NewInvalidConfigError creates a NodeError wrapping ErrInvalidConfig.
func NewInvalidConfigError(message string) *NodeError {
	return &NodeError{Kind: ErrInvalidConfig, Message: message}
}

// NewExecutionFailedError creates a NodeError wrapping ErrExecutionFailed.
func NewExecutionFailedError(message string) *NodeError {
	return &NodeError{Kind: ErrExecutionFailed, Message: message}
}

func (e *NodeError) Error() string {
	if e == nil || e.Kind == nil {
		return "node error"
	}
	if e.Message == "" {
		return e.Kind.Error()
	}
	return fmt.Sprintf("%s: %s", e.Kind.Error(), e.Message)
}

func (e *NodeError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Kind
}
