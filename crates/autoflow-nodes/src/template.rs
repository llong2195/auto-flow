//! Lightweight `{{...}}` template interpolation and JSON dot-path lookup.

use autoflow_core::NodeInput;
use serde_json::Value;
use tracing::warn;

/// Traverses a JSON [`Value`] along a dot-separated path (e.g. `"body.user.id"`).
///
/// Supports both object keys and numeric array indices (`"items.0.name"`).
pub fn extract_path<'a>(root: &'a Value, path: &str) -> Option<&'a Value> {
    let trimmed = path.trim();
    if trimmed.is_empty() {
        return Some(root);
    }

    let mut current = root;
    for segment in trimmed.split('.') {
        match current {
            Value::Object(map) => {
                current = map.get(segment)?;
            }
            Value::Array(items) => {
                let idx: usize = segment.parse().ok()?;
                current = items.get(idx)?;
            }
            _ => return None,
        }
    }

    Some(current)
}

/// Replaces `{{input.*}}` and `{{nodes.<node_id>.*}}` placeholders inside `template`.
///
/// Missing paths resolve to an empty string and emit a warning so workflows
/// do not panic on optional fields.
pub fn resolve_template(template: &str, input: &NodeInput) -> String {
    let mut output = String::with_capacity(template.len());
    let mut rest = template;

    while let Some(start) = rest.find("{{") {
        output.push_str(&rest[..start]);
        let after_open = &rest[start + 2..];

        let Some(end) = after_open.find("}}") else {
            // Unclosed placeholder: copy remaining literal text as-is.
            output.push_str(&rest[start..]);
            return output;
        };

        let expr = after_open[..end].trim();
        output.push_str(&lookup_expression(expr, input));
        rest = &after_open[end + 2..];
    }

    output.push_str(rest);
    output
}

/// Recursively resolves `{{...}}` placeholders inside any string values of a JSON tree.
pub fn resolve_json_templates(value: &Value, input: &NodeInput) -> Value {
    match value {
        Value::String(s) => Value::String(resolve_template(s, input)),
        Value::Array(items) => Value::Array(
            items
                .iter()
                .map(|v| resolve_json_templates(v, input))
                .collect(),
        ),
        Value::Object(map) => {
            let resolved = map
                .iter()
                .map(|(k, v)| (k.clone(), resolve_json_templates(v, input)))
                .collect();
            Value::Object(resolved)
        }
        other => other.clone(),
    }
}

fn lookup_expression(expr: &str, input: &NodeInput) -> String {
    let resolved = if expr == "input" {
        Some(&input.data)
    } else if let Some(path) = expr.strip_prefix("input.") {
        extract_path(&input.data, path)
    } else if let Some(node_expr) = expr.strip_prefix("nodes.") {
        let (node_id, path) = match node_expr.split_once('.') {
            Some((id, p)) => (id, Some(p)),
            None => (node_expr, None),
        };

        input
            .upstream_outputs
            .get(node_id)
            .and_then(|node_val| match path {
                Some(p) => extract_path(node_val, p),
                None => Some(node_val),
            })
    } else {
        None
    };

    match resolved {
        Some(val) => value_to_string(val),
        None => {
            warn!(expression = expr, "template expression path not found");
            String::new()
        }
    }
}

fn value_to_string(value: &Value) -> String {
    match value {
        Value::Null => String::new(),
        Value::String(s) => s.clone(),
        Value::Bool(b) => b.to_string(),
        Value::Number(n) => n.to_string(),
        Value::Array(_) | Value::Object(_) => value.to_string(),
    }
}

#[cfg(test)]
mod tests {
    use std::collections::HashMap;

    use serde_json::json;

    use super::*;

    #[test]
    fn resolves_input_and_upstream_node_paths() {
        let mut upstream = HashMap::new();
        upstream.insert(
            "http_1".to_string(),
            json!({ "status": 200, "body": { "id": 42, "tags": ["rust", "dag"] } }),
        );

        let input = NodeInput {
            data: json!({ "user": { "name": "An" } }),
            upstream_outputs: upstream,
        };

        let rendered = resolve_template(
            "User={{input.user.name}}, id={{nodes.http_1.body.id}}, tag={{nodes.http_1.body.tags.0}}, missing={{input.none}}",
            &input,
        );

        assert_eq!(rendered, "User=An, id=42, tag=rust, missing=");
    }

    #[test]
    fn preserves_unclosed_braces_and_resolves_nested_json() {
        let input = NodeInput {
            data: json!({ "token": "abc" }),
            upstream_outputs: HashMap::new(),
        };

        assert_eq!(
            resolve_template("literal {{unclosed", &input),
            "literal {{unclosed"
        );

        let body = json!({
            "auth": "Bearer {{input.token}}",
            "items": ["{{input.token}}", 123]
        });
        assert_eq!(
            resolve_json_templates(&body, &input),
            json!({ "auth": "Bearer abc", "items": ["abc", 123] })
        );
    }
}
