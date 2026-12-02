//! Domain and validation error types for `autoflow-core`.

use std::fmt;

use serde::{Deserialize, Serialize};
use thiserror::Error;

/// Machine-readable error codes returned during workflow validation.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "SCREAMING_SNAKE_CASE")]
pub enum ValidationErrorCode {
    /// Workflow has no nodes.
    EmptyWorkflow,
    /// A node has an empty or whitespace-only ID.
    EmptyNodeId,
    /// Two or more nodes share the same ID within a workflow.
    DuplicateNodeId,
    /// An edge has an empty or whitespace-only ID.
    EmptyEdgeId,
    /// Two or more edges share the same ID within a workflow.
    DuplicateEdgeId,
    /// An edge references a source or target node ID that does not exist.
    UnknownEdgeNode,
    /// An edge connects a node directly to itself.
    SelfLoop,
    /// The workflow graph contains at least one cycle (not a DAG).
    CycleDetected,
    /// The workflow does not contain a `manual_trigger` entry node.
    MissingTrigger,
    /// A `manual_trigger` node has one or more incoming edges.
    TriggerHasIncomingEdge,
    /// A non-trigger node has zero incoming edges and would be an orphan root.
    OrphanRootNode,
    /// The referenced `node_type` is not registered in the `NodeResolver` (Milestone 02).
    UnknownNodeType,
    /// An edge uses a `source_handle` not declared by the source node (Milestone 02).
    InvalidSourceHandle,
    /// A node's JSON configuration failed validation (Milestone 02).
    InvalidNodeConfig,
}

/// A single validation issue discovered in a workflow definition.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct ValidationIssue {
    pub code: ValidationErrorCode,
    pub node_id: Option<String>,
    pub message: String,
}

impl ValidationIssue {
    /// Creates a new validation issue optionally tied to a specific node ID.
    pub fn new(
        code: ValidationErrorCode,
        node_id: Option<impl Into<String>>,
        message: impl Into<String>,
    ) -> Self {
        Self {
            code,
            node_id: node_id.map(Into::into),
            message: message.into(),
        }
    }
}

/// Error returned when a workflow fails structural or configuration validation.
///
/// Aggregates all discovered [`ValidationIssue`] items so callers (and UI)
/// can display every problem in a single pass instead of one-by-one.
#[derive(Debug, Clone, PartialEq, Eq, Error)]
pub struct ValidationError {
    pub issues: Vec<ValidationIssue>,
}

impl ValidationError {
    /// Wraps a list of validation issues into a [`ValidationError`].
    pub fn new(issues: Vec<ValidationIssue>) -> Self {
        Self { issues }
    }
}

impl fmt::Display for ValidationError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self.issues.as_slice() {
            [] => write!(f, "workflow validation failed"),
            [single] => write!(f, "workflow validation failed: {}", single.message),
            [first, rest @ ..] => write!(
                f,
                "workflow validation failed ({} issues): {}; (+{} more)",
                rest.len() + 1,
                first.message,
                rest.len()
            ),
        }
    }
}

/// Top-level domain errors across `autoflow-core`.
#[derive(Debug, Error)]
pub enum DomainError {
    #[error("workflow name must not be empty")]
    EmptyWorkflowName,

    #[error(transparent)]
    Validation(#[from] ValidationError),

    #[error("{entity} not found: {id}")]
    NotFound { entity: &'static str, id: String },
}

/// Errors returned by [`crate::engine::ExecutionEngine`] when an execution cannot start
/// or loses its event consumer channel.
#[derive(Debug, Error)]
pub enum EngineError {
    #[error(transparent)]
    Validation(#[from] ValidationError),

    #[error("no executor registered for node type '{0}'")]
    ExecutorNotFound(String),

    #[error("execution event channel closed unexpectedly")]
    EventChannelClosed,
}
