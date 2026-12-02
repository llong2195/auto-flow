//! Abstract node execution contracts and resolver traits.
//!
//! Defining [`NodeExecutor`] and [`NodeResolver`] inside `autoflow-core` enforces
//! dependency inversion: `autoflow-nodes` implements these traits while the core
//! crate remains completely decoupled from concrete node dependencies (such as `reqwest`).

use std::collections::HashMap;
use std::sync::Arc;

use async_trait::async_trait;
use serde::{Deserialize, Serialize};
use serde_json::Value;
use thiserror::Error;
use tokio_util::sync::CancellationToken;
use uuid::Uuid;

use crate::model::DEFAULT_HANDLE;

/// Descriptive metadata for a registered node type, exposed to validation and the UI catalog.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct NodeMetadata {
    pub node_type: String,
    pub display_name: String,
    pub description: String,
    pub category: String,
    pub output_ports: Vec<String>,
    pub config_schema: Value,
}

/// Data passed into a node at execution time.
#[derive(Debug, Clone, PartialEq, Default)]
pub struct NodeInput {
    /// Primary input payload from the active parent node (or trigger payload for root nodes).
    pub data: Value,
    /// Outputs from all previously completed upstream nodes keyed by `node_id`.
    pub upstream_outputs: HashMap<String, Value>,
}

/// Runtime context provided to each [`NodeExecutor::execute`] invocation.
#[derive(Debug, Clone)]
pub struct NodeContext {
    pub execution_id: Uuid,
    pub node_id: String,
    pub config: Value,
    pub cancel_token: CancellationToken,
}

/// Result produced by a successful node execution.
#[derive(Debug, Clone, PartialEq)]
pub struct NodeOutput {
    pub data: Value,
    /// Name of the output handle activated by this execution (`"default"`, `"true"`, or `"false"`).
    pub active_port: String,
}

impl NodeOutput {
    /// Wraps `data` on the standard `"default"` output handle.
    pub fn default_port(data: Value) -> Self {
        Self {
            data,
            active_port: DEFAULT_HANDLE.to_string(),
        }
    }

    /// Wraps `data` on a specific output handle (e.g. `"true"` or `"false"`).
    pub fn with_port(data: Value, port: impl Into<String>) -> Self {
        Self {
            data,
            active_port: port.into(),
        }
    }
}

/// Errors returned by node configuration validation or node execution.
#[derive(Debug, Clone, PartialEq, Eq, Error)]
pub enum NodeError {
    #[error("invalid node configuration: {0}")]
    InvalidConfig(String),

    #[error("node execution cancelled")]
    Cancelled,

    #[error("node execution failed: {0}")]
    ExecutionFailed(String),
}

/// Execution contract implemented by every AutoFlow node type.
///
/// Uses `#[async_trait]` so `dyn NodeExecutor` is dyn-compatible and can be stored
/// heterogeneously inside [`NodeResolver`] implementations as `Arc<dyn NodeExecutor>`.
#[async_trait]
pub trait NodeExecutor: Send + Sync {
    /// Returns static metadata describing this node type and its configuration schema.
    fn metadata(&self) -> NodeMetadata;

    /// Validates a node's JSON configuration prior to execution.
    fn validate_config(&self, config: &Value) -> Result<(), NodeError>;

    /// Executes the node asynchronously, respecting `ctx.cancel_token`.
    async fn execute(&self, ctx: NodeContext, input: NodeInput) -> Result<NodeOutput, NodeError>;
}

/// Port trait allowing `autoflow-core` to look up registered node executors without
/// depending on `autoflow-nodes`.
pub trait NodeResolver: Send + Sync {
    /// Looks up a node executor by its unique `node_type` identifier.
    fn get(&self, node_type: &str) -> Option<Arc<dyn NodeExecutor>>;

    /// Lists metadata for all registered node types.
    fn list_metadata(&self) -> Vec<NodeMetadata>;
}
