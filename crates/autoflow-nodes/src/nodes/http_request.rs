//! `http_request` node — executes an HTTP request using a shared `reqwest::Client`.

use std::collections::HashMap;
use std::time::Duration;

use async_trait::async_trait;
use autoflow_core::{
    DEFAULT_HANDLE, NodeContext, NodeError, NodeExecutor, NodeInput, NodeMetadata, NodeOutput,
};
use reqwest::{Client, Method};
use serde::Deserialize;
use serde_json::{Map, Value, json};

use crate::template::{resolve_json_templates, resolve_template};

const DEFAULT_TIMEOUT_MS: u64 = 30_000;

#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "UPPERCASE")]
enum HttpMethod {
    Get,
    Post,
    Put,
    Patch,
    Delete,
}

impl HttpMethod {
    fn into_reqwest(self) -> Method {
        match self {
            Self::Get => Method::GET,
            Self::Post => Method::POST,
            Self::Put => Method::PUT,
            Self::Patch => Method::PATCH,
            Self::Delete => Method::DELETE,
        }
    }
}

#[derive(Debug, Deserialize)]
struct HttpRequestConfig {
    method: HttpMethod,
    url: String,
    #[serde(default)]
    headers: Option<HashMap<String, String>>,
    #[serde(default)]
    body: Option<Value>,
    #[serde(default)]
    timeout_ms: Option<u64>,
}

/// Sends an HTTP request and returns `{ status, headers, body }` as JSON output.
#[derive(Debug, Clone)]
pub struct HttpRequestNode {
    /// Shared across concurrent node executions to reuse the underlying connection pool.
    client: Client,
}

impl Default for HttpRequestNode {
    fn default() -> Self {
        Self::new()
    }
}

impl HttpRequestNode {
    pub fn new() -> Self {
        Self {
            client: Client::new(),
        }
    }
}

fn parse_and_validate(config: &Value) -> Result<HttpRequestConfig, NodeError> {
    let cfg: HttpRequestConfig = serde_json::from_value(config.clone())
        .map_err(|e| NodeError::InvalidConfig(format!("invalid http_request config: {e}")))?;

    if cfg.url.trim().is_empty() {
        return Err(NodeError::InvalidConfig(
            "http_request 'url' must not be empty".to_string(),
        ));
    }

    if let Some(timeout) = cfg.timeout_ms
        && timeout == 0
    {
        return Err(NodeError::InvalidConfig(
            "http_request 'timeout_ms' must be greater than 0".to_string(),
        ));
    }

    Ok(cfg)
}

#[async_trait]
impl NodeExecutor for HttpRequestNode {
    fn metadata(&self) -> NodeMetadata {
        NodeMetadata {
            node_type: "http_request".to_string(),
            display_name: "HTTP Request".to_string(),
            description: "Gửi HTTP Request và trả về status, headers, body".to_string(),
            category: "action".to_string(),
            output_ports: vec![DEFAULT_HANDLE.to_string()],
            config_schema: json!({
                "type": "object",
                "required": ["method", "url"],
                "properties": {
                    "method": {
                        "type": "string",
                        "enum": ["GET", "POST", "PUT", "PATCH", "DELETE"],
                        "default": "GET"
                    },
                    "url": {
                        "type": "string",
                        "description": "URL đích (hỗ trợ nội suy {{input.*}} / {{nodes.*}})"
                    },
                    "headers": {
                        "type": "object",
                        "additionalProperties": { "type": "string" }
                    },
                    "body": {
                        "description": "JSON request body tùy chọn"
                    },
                    "timeout_ms": {
                        "type": "integer",
                        "minimum": 1,
                        "default": DEFAULT_TIMEOUT_MS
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
        let url = resolve_template(&cfg.url, &input);
        let timeout = Duration::from_millis(cfg.timeout_ms.unwrap_or(DEFAULT_TIMEOUT_MS));

        let mut req = self
            .client
            .request(cfg.method.into_reqwest(), &url)
            .timeout(timeout);

        if let Some(headers) = &cfg.headers {
            for (k, v) in headers {
                req = req.header(k, resolve_template(v, &input));
            }
        }

        if let Some(body) = &cfg.body {
            let resolved_body = resolve_json_templates(body, &input);
            req = req.json(&resolved_body);
        }

        let response = tokio::select! {
            biased;
            _ = ctx.cancel_token.cancelled() => return Err(NodeError::Cancelled),
            res = req.send() => {
                res.map_err(|e| NodeError::ExecutionFailed(format!("http request failed: {e}")))?
            }
        };

        let status = response.status().as_u16();
        let mut resp_headers = Map::new();
        for (name, val) in response.headers() {
            if let Ok(s) = val.to_str() {
                resp_headers.insert(name.as_str().to_string(), Value::String(s.to_string()));
            }
        }

        let raw_bytes = tokio::select! {
            biased;
            _ = ctx.cancel_token.cancelled() => return Err(NodeError::Cancelled),
            res = response.bytes() => {
                res.map_err(|e| NodeError::ExecutionFailed(format!("failed reading response body: {e}")))?
            }
        };

        let parsed_body = if raw_bytes.is_empty() {
            Value::Null
        } else if let Ok(json_val) = serde_json::from_slice::<Value>(&raw_bytes) {
            json_val
        } else {
            Value::String(String::from_utf8_lossy(&raw_bytes).into_owned())
        };

        Ok(NodeOutput::default_port(json!({
            "status": status,
            "headers": Value::Object(resp_headers),
            "body": parsed_body,
        })))
    }
}

#[cfg(test)]
mod tests {
    use std::net::SocketAddr;

    use tokio::io::{AsyncReadExt, AsyncWriteExt};
    use tokio::net::TcpListener;
    use tokio_util::sync::CancellationToken;
    use uuid::Uuid;

    use super::*;

    async fn spawn_mock_server(
        response_bytes: &'static [u8],
        delay: Option<Duration>,
    ) -> SocketAddr {
        let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
        let addr = listener.local_addr().unwrap();

        tokio::spawn(async move {
            if let Ok((mut socket, _)) = listener.accept().await {
                let mut buf = [0u8; 2048];
                let _ = socket.read(&mut buf).await;
                if let Some(d) = delay {
                    tokio::time::sleep(d).await;
                }
                let _ = socket.write_all(response_bytes).await;
            }
        });

        addr
    }

    #[tokio::test]
    async fn executes_get_and_parses_json_response() {
        let addr = spawn_mock_server(
            b"HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 11\r\n\r\n{\"ok\":true}",
            None,
        )
        .await;

        let node = HttpRequestNode::new();
        let ctx = NodeContext {
            execution_id: Uuid::new_v4(),
            node_id: "http_1".to_string(),
            config: json!({
                "method": "GET",
                "url": format!("http://{addr}/items/{{{{input.id}}}}")
            }),
            cancel_token: CancellationToken::new(),
        };
        let input = NodeInput {
            data: json!({ "id": 7 }),
            upstream_outputs: HashMap::new(),
        };

        let out = node.execute(ctx, input).await.unwrap();
        assert_eq!(out.data["status"], 200);
        assert_eq!(out.data["body"], json!({ "ok": true }));
    }

    #[tokio::test]
    async fn returns_non_2xx_status_in_output_for_downstream_condition() {
        let addr = spawn_mock_server(
            b"HTTP/1.1 503 Service Unavailable\r\nContent-Length: 4\r\n\r\nbusy",
            None,
        )
        .await;

        let node = HttpRequestNode::new();
        let ctx = NodeContext {
            execution_id: Uuid::new_v4(),
            node_id: "http_2".to_string(),
            config: json!({
                "method": "POST",
                "url": format!("http://{addr}/submit"),
                "body": { "user": "{{input.name}}" }
            }),
            cancel_token: CancellationToken::new(),
        };
        let input = NodeInput {
            data: json!({ "name": "Binh" }),
            upstream_outputs: HashMap::new(),
        };

        let out = node.execute(ctx, input).await.unwrap();
        assert_eq!(out.data["status"], 503);
        assert_eq!(out.data["body"], "busy");
    }

    #[tokio::test]
    async fn cancels_inflight_http_request_via_token() {
        let addr = spawn_mock_server(
            b"HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok",
            Some(Duration::from_secs(5)),
        )
        .await;

        let token = CancellationToken::new();
        let cancel_trigger = token.clone();
        tokio::spawn(async move {
            tokio::time::sleep(Duration::from_millis(20)).await;
            cancel_trigger.cancel();
        });

        let node = HttpRequestNode::new();
        let ctx = NodeContext {
            execution_id: Uuid::new_v4(),
            node_id: "http_3".to_string(),
            config: json!({
                "method": "GET",
                "url": format!("http://{addr}/slow")
            }),
            cancel_token: token,
        };

        let err = node.execute(ctx, NodeInput::default()).await.unwrap_err();
        assert_eq!(err, NodeError::Cancelled);
    }

    #[test]
    fn validates_http_config() {
        let node = HttpRequestNode::new();
        assert!(
            node.validate_config(&json!({ "method": "GET", "url": "" }))
                .is_err()
        );
        assert!(
            node.validate_config(
                &json!({ "method": "GET", "url": "http://localhost", "timeout_ms": 0 })
            )
            .is_err()
        );
        assert!(
            node.validate_config(&json!({ "method": "POST", "url": "http://localhost" }))
                .is_ok()
        );
    }
}
