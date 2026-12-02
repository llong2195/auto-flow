//! Workflow, node, and edge domain models.

use chrono::{DateTime, Utc};
use serde::{Deserialize, Serialize};
use serde_json::Value;
use uuid::Uuid;

/// Default port/handle name used by single-output and single-input nodes.
pub const DEFAULT_HANDLE: &str = "default";

/// Node type identifier for the MVP manual entry point node.
pub const MANUAL_TRIGGER_TYPE: &str = "manual_trigger";

fn default_handle() -> String {
    DEFAULT_HANDLE.to_string()
}

fn default_config() -> Value {
    Value::Object(serde_json::Map::new())
}

/// A workflow definition represented as a Directed Acyclic Graph (DAG).
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct Workflow {
    pub id: Uuid,
    pub name: String,
    #[serde(default)]
    pub description: String,
    pub nodes: Vec<WorkflowNode>,
    pub edges: Vec<WorkflowEdge>,
    pub created_at: DateTime<Utc>,
    pub updated_at: DateTime<Utc>,
}

impl Workflow {
    /// Creates a new workflow with a generated UUID and current UTC timestamps.
    pub fn new(
        name: impl Into<String>,
        description: impl Into<String>,
        nodes: Vec<WorkflowNode>,
        edges: Vec<WorkflowEdge>,
    ) -> Self {
        let now = Utc::now();
        Self {
            id: Uuid::new_v4(),
            name: name.into(),
            description: description.into(),
            nodes,
            edges,
            created_at: now,
            updated_at: now,
        }
    }
}

/// A single processing step (vertex) inside a [`Workflow`].
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct WorkflowNode {
    pub id: String,
    pub node_type: String,
    pub label: String,
    #[serde(default)]
    pub position_x: f64,
    #[serde(default)]
    pub position_y: f64,
    /// Dynamic JSON configuration validated and parsed by the node implementation.
    #[serde(default = "default_config")]
    pub config: Value,
}

impl WorkflowNode {
    /// Creates a new [`WorkflowNode`] at position `(0.0, 0.0)`.
    pub fn new(
        id: impl Into<String>,
        node_type: impl Into<String>,
        label: impl Into<String>,
        config: Value,
    ) -> Self {
        Self {
            id: id.into(),
            node_type: node_type.into(),
            label: label.into(),
            position_x: 0.0,
            position_y: 0.0,
            config,
        }
    }
}

/// A directed connection (edge) from a source node's output handle to a target node's input handle.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct WorkflowEdge {
    pub id: String,
    pub source_node_id: String,
    #[serde(default = "default_handle")]
    pub source_handle: String,
    pub target_node_id: String,
    #[serde(default = "default_handle")]
    pub target_handle: String,
}

impl WorkflowEdge {
    /// Creates a directed edge using `"default"` handles on both ends.
    pub fn new(
        id: impl Into<String>,
        source_node_id: impl Into<String>,
        target_node_id: impl Into<String>,
    ) -> Self {
        Self {
            id: id.into(),
            source_node_id: source_node_id.into(),
            source_handle: DEFAULT_HANDLE.to_string(),
            target_node_id: target_node_id.into(),
            target_handle: DEFAULT_HANDLE.to_string(),
        }
    }

    /// Overrides the source output handle (e.g. `"true"` or `"false"` for condition nodes).
    pub fn with_source_handle(mut self, handle: impl Into<String>) -> Self {
        self.source_handle = handle.into();
        self
    }
}
