//! Core domain models, error types, and DAG validation for AutoFlow.
//!
//! This crate intentionally has no dependencies on HTTP frameworks (Axum),
//! databases (SQLx), or concrete node implementations (`autoflow-nodes`).

#![deny(unsafe_code)]

pub mod error;
pub mod model;
pub mod validation;

pub use error::{DomainError, ValidationError, ValidationErrorCode, ValidationIssue};
pub use model::{
    DEFAULT_HANDLE, Execution, ExecutionEvent, ExecutionEventType, ExecutionStatus,
    MANUAL_TRIGGER_TYPE, NodeExecution, NodeExecutionStatus, Workflow, WorkflowEdge, WorkflowNode,
};
pub use validation::validate_workflow_structure;
