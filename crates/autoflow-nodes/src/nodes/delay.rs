//! `delay` node — pauses execution for a configured duration with cancellation support.

use std::time::Duration;

use async_trait::async_trait;
use autoflow_core::{
    DEFAULT_HANDLE, NodeContext, NodeError, NodeExecutor, NodeInput, NodeMetadata, NodeOutput,
};
use serde::Deserialize;
use serde_json::{Value, json};

/// Upper bound (5 minutes) to guard against accidental infinite sleeps in MVP workflows.
const MAX_DELAY_MS: u64 = 300_000;

#[derive(Debug, Deserialize)]
struct DelayConfig {
    duration_ms: u64,
}

/// Pauses the current branch for `duration_ms` milliseconds while respecting cancellation.
#[derive(Debug, Default)]
pub struct DelayNode;

impl DelayNode {
    pub fn new() -> Self {
        Self
    }
}

fn parse_and_validate(config: &Value) -> Result<DelayConfig, NodeError> {
    let cfg: DelayConfig = serde_json::from_value(config.clone())
        .map_err(|e| NodeError::InvalidConfig(format!("invalid delay config: {e}")))?;

    if cfg.duration_ms > MAX_DELAY_MS {
        return Err(NodeError::InvalidConfig(format!(
            "duration_ms must be <= {MAX_DELAY_MS} ms (got {})",
            cfg.duration_ms
        )));
    }

    Ok(cfg)
}

#[async_trait]
impl NodeExecutor for DelayNode {
    fn metadata(&self) -> NodeMetadata {
        NodeMetadata {
            node_type: "delay".to_string(),
            display_name: "Delay".to_string(),
            description: "Tạm dừng luồng thực thi trong một khoảng thời gian (ms)".to_string(),
            category: "utility".to_string(),
            output_ports: vec![DEFAULT_HANDLE.to_string()],
            config_schema: json!({
                "type": "object",
                "required": ["duration_ms"],
                "properties": {
                    "duration_ms": {
                        "type": "integer",
                        "minimum": 0,
                        "maximum": MAX_DELAY_MS,
                        "description": "Thời gian chờ tính bằng millisecond"
                    }
                }
            }),
        }
    }

    fn validate_config(&self, config: &Value) -> Result<(), NodeError> {
        parse_and_validate(config).map(|_| ())
    }

    async fn execute(&self, ctx: NodeContext, input: NodeInput) -> Result<NodeOutput, NodeError> {
        let cfg = parse_and_validate(&ctx.config)?;

        // Race the timer against cancellation so a cancelled workflow aborts immediately.
        tokio::select! {
            biased;
            _ = ctx.cancel_token.cancelled() => Err(NodeError::Cancelled),
            _ = tokio::time::sleep(Duration::from_millis(cfg.duration_ms)) => {
                Ok(NodeOutput::default_port(input.data))
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use std::collections::HashMap;

    use tokio_util::sync::CancellationToken;
    use uuid::Uuid;

    use super::*;

    fn ctx(config: Value, cancel_token: CancellationToken) -> NodeContext {
        NodeContext {
            execution_id: Uuid::new_v4(),
            node_id: "delay_1".to_string(),
            config,
            cancel_token,
        }
    }

    #[tokio::test]
    async fn completes_after_short_delay_and_forwards_input() {
        let node = DelayNode::new();
        let input = NodeInput {
            data: json!({ "step": 1 }),
            upstream_outputs: HashMap::new(),
        };

        let out = node
            .execute(
                ctx(json!({ "duration_ms": 15 }), CancellationToken::new()),
                input,
            )
            .await
            .unwrap();

        assert_eq!(out.active_port, DEFAULT_HANDLE);
        assert_eq!(out.data, json!({ "step": 1 }));
    }

    #[tokio::test]
    async fn aborts_immediately_when_cancelled() {
        let node = DelayNode::new();
        let token = CancellationToken::new();
        let trigger = token.clone();

        tokio::spawn(async move {
            tokio::time::sleep(Duration::from_millis(15)).await;
            trigger.cancel();
        });

        let start = tokio::time::Instant::now();
        let err = node
            .execute(
                ctx(json!({ "duration_ms": 5_000 }), token),
                NodeInput::default(),
            )
            .await
            .unwrap_err();

        assert_eq!(err, NodeError::Cancelled);
        assert!(start.elapsed() < Duration::from_secs(1));
    }

    #[test]
    fn rejects_excessive_duration() {
        let node = DelayNode::new();
        assert!(
            node.validate_config(&json!({ "duration_ms": 999_999 }))
                .is_err()
        );
        assert!(node.validate_config(&json!({})).is_err());
    }
}
