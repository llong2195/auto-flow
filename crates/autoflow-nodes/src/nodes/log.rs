//! `log` node — interpolates a message, writes structured logs via `tracing`, and passes data through.

use async_trait::async_trait;
use autoflow_core::{
    DEFAULT_HANDLE, NodeContext, NodeError, NodeExecutor, NodeInput, NodeMetadata, NodeOutput,
};
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use tracing::{debug, error, info, warn};

use crate::template::resolve_template;

#[derive(Debug, Default, Clone, Copy, PartialEq, Eq, Deserialize, Serialize)]
#[serde(rename_all = "lowercase")]
enum LogLevel {
    Debug,
    #[default]
    Info,
    Warn,
    Error,
}

impl LogLevel {
    fn as_str(self) -> &'static str {
        match self {
            Self::Debug => "debug",
            Self::Info => "info",
            Self::Warn => "warn",
            Self::Error => "error",
        }
    }
}

#[derive(Debug, Deserialize)]
struct LogConfig {
    #[serde(default)]
    level: LogLevel,
    message: String,
}

/// Logs an interpolated message to `tracing` and outputs structured metadata plus upstream data.
#[derive(Debug, Default)]
pub struct LogNode;

impl LogNode {
    pub fn new() -> Self {
        Self
    }
}

fn parse_and_validate(config: &Value) -> Result<LogConfig, NodeError> {
    let cfg: LogConfig = serde_json::from_value(config.clone())
        .map_err(|e| NodeError::InvalidConfig(format!("invalid log config: {e}")))?;

    if cfg.message.trim().is_empty() {
        return Err(NodeError::InvalidConfig(
            "log 'message' must not be empty".to_string(),
        ));
    }

    Ok(cfg)
}

#[async_trait]
impl NodeExecutor for LogNode {
    fn metadata(&self) -> NodeMetadata {
        NodeMetadata {
            node_type: "log".to_string(),
            display_name: "Log".to_string(),
            description: "Ghi nhận thông điệp thực thi ra log và chuyển tiếp dữ liệu".to_string(),
            category: "utility".to_string(),
            output_ports: vec![DEFAULT_HANDLE.to_string()],
            config_schema: json!({
                "type": "object",
                "required": ["message"],
                "properties": {
                    "level": {
                        "type": "string",
                        "enum": ["debug", "info", "warn", "error"],
                        "default": "info"
                    },
                    "message": {
                        "type": "string",
                        "description": "Nội dung log (hỗ trợ {{input.*}} và {{nodes.*}})"
                    }
                }
            }),
        }
    }

    fn validate_config(&self, config: &Value) -> Result<(), NodeError> {
        parse_and_validate(config).map(|_| ())
    }

    async fn execute(&self, ctx: NodeContext, input: NodeInput) -> Result<NodeOutput, NodeError> {
        if ctx.cancel_token.is_cancelled() {
            return Err(NodeError::Cancelled);
        }

        let cfg = parse_and_validate(&ctx.config)?;
        let rendered = resolve_template(&cfg.message, &input);

        match cfg.level {
            LogLevel::Debug => debug!(
                execution_id = %ctx.execution_id,
                node_id = %ctx.node_id,
                "{rendered}"
            ),
            LogLevel::Info => info!(
                execution_id = %ctx.execution_id,
                node_id = %ctx.node_id,
                "{rendered}"
            ),
            LogLevel::Warn => warn!(
                execution_id = %ctx.execution_id,
                node_id = %ctx.node_id,
                "{rendered}"
            ),
            LogLevel::Error => error!(
                execution_id = %ctx.execution_id,
                node_id = %ctx.node_id,
                "{rendered}"
            ),
        }

        Ok(NodeOutput::default_port(json!({
            "logged": true,
            "level": cfg.level.as_str(),
            "message": rendered,
            "data": input.data,
        })))
    }
}

#[cfg(test)]
mod tests {
    use std::collections::HashMap;

    use tokio_util::sync::CancellationToken;
    use uuid::Uuid;

    use super::*;

    #[tokio::test]
    async fn renders_message_and_preserves_input_data() {
        let node = LogNode::new();
        let ctx = NodeContext {
            execution_id: Uuid::new_v4(),
            node_id: "log_1".to_string(),
            config: json!({ "level": "warn", "message": "Status={{input.status}}" }),
            cancel_token: CancellationToken::new(),
        };
        let input = NodeInput {
            data: json!({ "status": 201 }),
            upstream_outputs: HashMap::new(),
        };

        let out = node.execute(ctx, input).await.unwrap();
        assert_eq!(out.data["logged"], true);
        assert_eq!(out.data["level"], "warn");
        assert_eq!(out.data["message"], "Status=201");
        assert_eq!(out.data["data"], json!({ "status": 201 }));
    }

    #[test]
    fn rejects_missing_or_empty_message() {
        let node = LogNode::new();
        assert!(node.validate_config(&json!({ "level": "info" })).is_err());
        assert!(node.validate_config(&json!({ "message": "   " })).is_err());
    }
}
