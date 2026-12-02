//! Core domain models, error types, node contracts, and DAG validation for AutoFlow.
//!
//! This crate intentionally has no dependencies on HTTP frameworks (Axum),
//! databases (SQLx), or concrete node implementations (`autoflow-nodes`).

#![deny(unsafe_code)]

pub mod error;
pub mod model;
pub mod node;
pub mod validation;

pub use error::{DomainError, ValidationError, ValidationErrorCode, ValidationIssue};
pub use model::{
    DEFAULT_HANDLE, Execution, ExecutionEvent, ExecutionEventType, ExecutionStatus,
    MANUAL_TRIGGER_TYPE, NodeExecution, NodeExecutionStatus, Workflow, WorkflowEdge, WorkflowNode,
};
pub use node::{
    NodeContext, NodeError, NodeExecutor, NodeInput, NodeMetadata, NodeOutput, NodeResolver,
};
pub use validation::{validate_workflow_structure, validate_workflow_with_resolver};
