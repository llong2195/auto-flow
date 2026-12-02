//! `condition` node — evaluates a predicate on `input.data` and routes to `"true"` or `"false"`.

use async_trait::async_trait;
use autoflow_core::{NodeContext, NodeError, NodeExecutor, NodeInput, NodeMetadata, NodeOutput};
use serde::Deserialize;
use serde_json::{Value, json};

use crate::template::extract_path;

pub const TRUE_PORT: &str = "true";
pub const FALSE_PORT: &str = "false";

#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "snake_case")]
enum ConditionOperator {
    Equals,
    NotEquals,
    Contains,
    Gt,
    Lt,
    Exists,
    IsTruthy,
}

impl ConditionOperator {
    fn requires_value(self) -> bool {
        matches!(
            self,
            Self::Equals | Self::NotEquals | Self::Contains | Self::Gt | Self::Lt
        )
    }
}

#[derive(Debug, Deserialize)]
struct ConditionConfig {
    field: String,
    operator: ConditionOperator,
    #[serde(default)]
    value: Option<Value>,
}

/// Evaluates a field against an operator and selects the `"true"` or `"false"` output handle.
#[derive(Debug, Default)]
pub struct ConditionNode;

impl ConditionNode {
    pub fn new() -> Self {
        Self
    }
}

fn parse_and_validate(config: &Value) -> Result<ConditionConfig, NodeError> {
    let cfg: ConditionConfig = serde_json::from_value(config.clone())
        .map_err(|e| NodeError::InvalidConfig(format!("invalid condition config: {e}")))?;

    if cfg.field.trim().is_empty() {
        return Err(NodeError::InvalidConfig(
            "condition 'field' must not be empty".to_string(),
        ));
    }

    if cfg.operator.requires_value() && cfg.value.is_none() {
        return Err(NodeError::InvalidConfig(format!(
            "condition operator '{:?}' requires 'value'",
            cfg.operator
        )));
    }

    Ok(cfg)
}

fn evaluate(actual: Option<&Value>, operator: ConditionOperator, expected: Option<&Value>) -> bool {
    match operator {
        ConditionOperator::Exists => actual.is_some_and(|v| !v.is_null()),
        ConditionOperator::IsTruthy => actual.is_some_and(is_json_truthy),
        ConditionOperator::Equals => match (actual, expected) {
            (Some(a), Some(b)) => a == b,
            _ => false,
        },
        ConditionOperator::NotEquals => match (actual, expected) {
            (Some(a), Some(b)) => a != b,
            (None, Some(_)) => true,
            _ => false,
        },
        ConditionOperator::Contains => match (actual, expected) {
            (Some(Value::String(haystack)), Some(Value::String(needle))) => {
                haystack.contains(needle.as_str())
            }
            (Some(Value::Array(items)), Some(target)) => items.contains(target),
            _ => false,
        },
        ConditionOperator::Gt => compare_numbers(actual, expected, |a, b| a > b),
        ConditionOperator::Lt => compare_numbers(actual, expected, |a, b| a < b),
    }
}

fn is_json_truthy(val: &Value) -> bool {
    match val {
        Value::Null => false,
        Value::Bool(b) => *b,
        Value::Number(n) => n.as_f64().is_some_and(|f| f != 0.0),
        Value::String(s) => !s.is_empty(),
        Value::Array(arr) => !arr.is_empty(),
        Value::Object(map) => !map.is_empty(),
    }
}

fn compare_numbers(
    actual: Option<&Value>,
    expected: Option<&Value>,
    cmp: impl FnOnce(f64, f64) -> bool,
) -> bool {
    match (
        actual.and_then(Value::as_f64),
        expected.and_then(Value::as_f64),
    ) {
        (Some(a), Some(b)) => cmp(a, b),
        _ => false,
    }
}

#[async_trait]
impl NodeExecutor for ConditionNode {
    fn metadata(&self) -> NodeMetadata {
        NodeMetadata {
            node_type: "condition".to_string(),
            display_name: "Condition".to_string(),
            description: "Kiểm tra điều kiện trên dữ liệu đầu vào và rẽ nhánh true/false"
                .to_string(),
            category: "logic".to_string(),
            output_ports: vec![TRUE_PORT.to_string(), FALSE_PORT.to_string()],
            config_schema: json!({
                "type": "object",
                "required": ["field", "operator"],
                "properties": {
                    "field": {
                        "type": "string",
                        "description": "Đường dẫn trường trong input (vd: status, body.ok)"
                    },
                    "operator": {
                        "type": "string",
                        "enum": ["equals", "not_equals", "contains", "gt", "lt", "exists", "is_truthy"]
                    },
                    "value": {
                        "description": "Giá trị so sánh (bắt buộc với equals, not_equals, contains, gt, lt)"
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
        let actual = extract_path(&input.data, &cfg.field);
        let matched = evaluate(actual, cfg.operator, cfg.value.as_ref());
        let branch = if matched { TRUE_PORT } else { FALSE_PORT };

        Ok(NodeOutput::with_port(
            json!({
                "matched": matched,
                "branch": branch,
                "data": input.data,
            }),
            branch,
        ))
    }
}

#[cfg(test)]
mod tests {
    use std::collections::HashMap;

    use tokio_util::sync::CancellationToken;
    use uuid::Uuid;

    use super::*;

    async fn run_condition(config: Value, data: Value) -> NodeOutput {
        let node = ConditionNode::new();
        let ctx = NodeContext {
            execution_id: Uuid::new_v4(),
            node_id: "cond_1".to_string(),
            config,
            cancel_token: CancellationToken::new(),
        };
        let input = NodeInput {
            data,
            upstream_outputs: HashMap::new(),
        };
        node.execute(ctx, input).await.unwrap()
    }

    #[tokio::test]
    async fn evaluates_equals_gt_contains_exists_and_truthy() {
        let out_eq = run_condition(
            json!({ "field": "status", "operator": "equals", "value": 200 }),
            json!({ "status": 200 }),
        )
        .await;
        assert_eq!(out_eq.active_port, TRUE_PORT);
        assert_eq!(out_eq.data["matched"], true);

        let out_gt = run_condition(
            json!({ "field": "count", "operator": "gt", "value": 10 }),
            json!({ "count": 5 }),
        )
        .await;
        assert_eq!(out_gt.active_port, FALSE_PORT);

        let out_contains = run_condition(
            json!({ "field": "body.message", "operator": "contains", "value": "ok" }),
            json!({ "body": { "message": "all ok now" } }),
        )
        .await;
        assert_eq!(out_contains.active_port, TRUE_PORT);

        let out_exists = run_condition(
            json!({ "field": "body.error", "operator": "exists" }),
            json!({ "body": {} }),
        )
        .await;
        assert_eq!(out_exists.active_port, FALSE_PORT);

        let out_truthy = run_condition(
            json!({ "field": "active", "operator": "is_truthy" }),
            json!({ "active": true }),
        )
        .await;
        assert_eq!(out_truthy.active_port, TRUE_PORT);
    }

    #[test]
    fn rejects_invalid_condition_configs() {
        let node = ConditionNode::new();
        assert!(
            node.validate_config(&json!({ "field": "", "operator": "exists" }))
                .is_err()
        );
        assert!(
            node.validate_config(&json!({ "field": "status", "operator": "equals" }))
                .is_err()
        );
        assert!(
            node.validate_config(&json!({ "field": "status", "operator": "exists" }))
                .is_ok()
        );
    }
}
