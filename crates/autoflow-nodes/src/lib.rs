//! Concrete MVP node implementations and [`NodeRegistry`] for AutoFlow.
//!
//! This crate depends only on `autoflow-core`'s node contracts and domain types,
//! keeping every node completely independent of the DAG `ExecutionEngine`.

#![deny(unsafe_code)]

pub mod nodes;
pub mod registry;
pub mod template;

pub use autoflow_core;
pub use registry::NodeRegistry;

/// Retained for Milestone 01 workspace wiring compatibility.
pub const CRATE_NAME: &str = "autoflow-nodes";
