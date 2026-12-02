//! `manual_trigger` node — entry point for manually triggered workflows.

use async_trait::async_trait;
use autoflow_core::{
    DEFAULT_HANDLE, MANUAL_TRIGGER_TYPE, NodeContext, NodeError, NodeExecutor, NodeInput,
    NodeMetadata, NodeOutput,
};
use chrono::Utc;
use serde::Deserialize;
use serde_json::{Value, json};

/// Configuration for [`ManualTriggerNode`].
#[derive(Debug, Default, Deserialize)]
struct ManualTriggerConfig {
    #[serde(default)]
    default_payload: Option<Value>,
}

/// Starts a workflow when triggered manually via the API or UI.
#[derive(Debug, Default)]
pub struct ManualTriggerNode;

impl ManualTriggerNode {
    pub fn new() -> Self {
        Self
    }
}

fn parse_config(config: &Value) -> Result<ManualTriggerConfig, NodeError> {
    if config.is_null() {
        return Ok(ManualTriggerConfig::default());
    }
    serde_json::from_value(config.clone())
        .map_err(|e| NodeError::InvalidConfig(format!("invalid manual_trigger config: {e}")))
}

#[async_trait]
impl NodeExecutor for ManualTriggerNode {
    fn metadata(&self) -> NodeMetadata {
        NodeMetadata {
            node_type: MANUAL_TRIGGER_TYPE.to_string(),
            display_name: "Manual Trigger".to_string(),
            description: "Bắt đầu workflow thủ công với payload đầu vào tùy chọn".to_string(),
            category: "trigger".to_string(),
            output_ports: vec![DEFAULT_HANDLE.to_string()],
            config_schema: json!({
                "type": "object",
                "properties": {
                    "default_payload": {
                        "type": "object",
                        "description": "Payload mặc định khi chạy không truyền dữ liệu"
                    }
                }
            }),
        }
    }

    fn validate_config(&self, config: &Value) -> Result<(), NodeError> {
        parse_config(config).map(|_| ())
    }

    async fn execute(&self, ctx: NodeContext, input: NodeInput) -> Result<NodeOutput, NodeError> {
        if ctx.cancel_token.is_cancelled() {
            return Err(NodeError::Cancelled);
        }

        let cfg = parse_config(&ctx.config)?;
        let payload = if !input.data.is_null() {
            input.data
        } else {
            cfg.default_payload.unwrap_or(Value::Null)
        };

        Ok(NodeOutput::default_port(json!({
            "triggered_at": Utc::now().to_rfc3339(),
            "payload": payload,
        })))
    }
}

#[cfg(test)]
mod tests {
    use std::collections::HashMap;

    use tokio_util::sync::CancellationToken;
    use uuid::Uuid;

    use super::*;

    fn ctx(config: Value) -> NodeContext {
        NodeContext {
            execution_id: Uuid::new_v4(),
            node_id: "trigger_1".to_string(),
            config,
            cancel_token: CancellationToken::new(),
        }
    }

    #[tokio::test]
    async fn uses_runtime_payload_when_provided() {
        let node = ManualTriggerNode::new();
        let out = node
            .execute(
                ctx(json!({ "default_payload": { "fallback": true } })),
                NodeInput {
                    data: json!({ "user_id": 99 }),
                    upstream_outputs: HashMap::new(),
                },
            )
            .await
            .unwrap();

        assert_eq!(out.active_port, DEFAULT_HANDLE);
        assert_eq!(out.data["payload"], json!({ "user_id": 99 }));
        assert!(out.data["triggered_at"].is_string());
    }

    #[tokio::test]
    async fn falls_back_to_default_payload_when_input_is_null() {
        let node = ManualTriggerNode::new();
        let out = node
            .execute(
                ctx(json!({ "default_payload": { "env": "dev" } })),
                NodeInput::default(),
            )
            .await
            .unwrap();

        assert_eq!(out.data["payload"], json!({ "env": "dev" }));
    }
}
