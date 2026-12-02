//! Central [`NodeRegistry`] mapping `node_type` identifiers to [`NodeExecutor`] instances.

use std::collections::HashMap;
use std::sync::Arc;

use autoflow_core::{NodeExecutor, NodeMetadata, NodeResolver};

use crate::nodes::{ConditionNode, DelayNode, HttpRequestNode, LogNode, ManualTriggerNode};

/// Thread-safe registry storing heterogeneous node implementations via `Arc<dyn NodeExecutor>`.
#[derive(Default)]
pub struct NodeRegistry {
    executors: HashMap<String, Arc<dyn NodeExecutor>>,
}

impl NodeRegistry {
    /// Creates an empty [`NodeRegistry`].
    pub fn new() -> Self {
        Self::default()
    }

    /// Creates a [`NodeRegistry`] pre-populated with all 5 MVP node types.
    pub fn with_default_nodes() -> Self {
        let mut registry = Self::new();
        registry.register(Arc::new(ManualTriggerNode::new()));
        registry.register(Arc::new(HttpRequestNode::new()));
        registry.register(Arc::new(ConditionNode::new()));
        registry.register(Arc::new(DelayNode::new()));
        registry.register(Arc::new(LogNode::new()));
        registry
    }

    /// Registers (or replaces) a node executor under its declared `metadata().node_type`.
    pub fn register(&mut self, executor: Arc<dyn NodeExecutor>) {
        let node_type = executor.metadata().node_type;
        self.executors.insert(node_type, executor);
    }
}

impl NodeResolver for NodeRegistry {
    fn get(&self, node_type: &str) -> Option<Arc<dyn NodeExecutor>> {
        self.executors.get(node_type).cloned()
    }

    fn list_metadata(&self) -> Vec<NodeMetadata> {
        let mut items: Vec<NodeMetadata> = self
            .executors
            .values()
            .map(|executor| executor.metadata())
            .collect();
        // Sort deterministically so `GET /api/nodes` returns a stable order across runs.
        items.sort_by(|a, b| a.node_type.cmp(&b.node_type));
        items
    }
}

#[cfg(test)]
mod tests {
    use async_trait::async_trait;
    use autoflow_core::{NodeContext, NodeError, NodeInput, NodeOutput};
    use serde_json::{Value, json};

    use super::*;

    struct CustomTestNode;

    #[async_trait]
    impl NodeExecutor for CustomTestNode {
        fn metadata(&self) -> NodeMetadata {
            NodeMetadata {
                node_type: "custom_echo".to_string(),
                display_name: "Custom Echo".to_string(),
                description: "Test extension node".to_string(),
                category: "utility".to_string(),
                output_ports: vec!["default".to_string()],
                config_schema: json!({}),
            }
        }

        fn validate_config(&self, _config: &Value) -> Result<(), NodeError> {
            Ok(())
        }

        async fn execute(
            &self,
            _ctx: NodeContext,
            input: NodeInput,
        ) -> Result<NodeOutput, NodeError> {
            Ok(NodeOutput::default_port(input.data))
        }
    }

    #[test]
    fn default_registry_contains_five_mvp_nodes() {
        let registry = NodeRegistry::with_default_nodes();
        let meta = registry.list_metadata();
        assert_eq!(meta.len(), 5);

        for expected in [
            "manual_trigger",
            "http_request",
            "condition",
            "delay",
            "log",
        ] {
            assert!(registry.get(expected).is_some(), "missing node {expected}");
        }
        assert!(registry.get("unknown").is_none());
    }

    #[test]
    fn custom_node_can_be_registered_without_modifying_core() {
        let mut registry = NodeRegistry::with_default_nodes();
        registry.register(Arc::new(CustomTestNode));

        assert_eq!(registry.list_metadata().len(), 6);
        assert!(registry.get("custom_echo").is_some());
    }
}
