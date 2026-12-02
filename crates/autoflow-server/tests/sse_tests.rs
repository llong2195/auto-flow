//! SSE streaming and 5-node End-to-End integration tests for `autoflow-server`.

use std::net::SocketAddr;
use std::time::Duration;

use autoflow_core::ExecutionEvent;
use autoflow_server::{AppState, build_router};
use autoflow_storage::SqliteStorage;
use axum::Router;
use axum::body::Body;
use axum::http::{Method, Request, StatusCode};
use http_body_util::BodyExt;
use serde_json::{Value, json};
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::net::TcpListener;
use tower::ServiceExt;
use uuid::Uuid;

async fn test_app() -> Router {
    let storage = SqliteStorage::connect("sqlite::memory:").await.unwrap();
    build_router(AppState::new(storage))
}

async fn send_json(
    app: &Router,
    method: Method,
    uri: &str,
    body: Option<Value>,
) -> (StatusCode, Value) {
    let builder = Request::builder().method(method).uri(uri);
    let req = match body {
        Some(val) => builder
            .header("content-type", "application/json")
            .body(Body::from(val.to_string()))
            .unwrap(),
        None => builder.body(Body::empty()).unwrap(),
    };

    let resp = app.clone().oneshot(req).await.unwrap();
    let status = resp.status();
    let bytes = resp.into_body().collect().await.unwrap().to_bytes();
    let parsed = if bytes.is_empty() {
        Value::Null
    } else {
        serde_json::from_slice(&bytes).unwrap()
    };
    (status, parsed)
}

fn parse_sse_events(raw: &str) -> Vec<ExecutionEvent> {
    let mut events = Vec::new();
    for line in raw.lines() {
        if let Some(json_str) = line.strip_prefix("data:") {
            let trimmed = json_str.trim();
            if !trimmed.is_empty()
                && let Ok(ev) = serde_json::from_str::<ExecutionEvent>(trimmed)
            {
                events.push(ev);
            }
        }
    }
    events
}

fn assert_contiguous_no_dups(events: &[ExecutionEvent]) {
    assert!(!events.is_empty());
    for (idx, ev) in events.iter().enumerate() {
        assert_eq!(
            ev.event_seq,
            (idx + 1) as u64,
            "expected contiguous event_seq {}, got {}",
            idx + 1,
            ev.event_seq
        );
    }
}

async fn spawn_mock_http(response: &'static [u8]) -> SocketAddr {
    let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
    let addr = listener.local_addr().unwrap();
    tokio::spawn(async move {
        if let Ok((mut sock, _)) = listener.accept().await {
            let mut buf = [0u8; 1024];
            let _ = sock.read(&mut buf).await;
            let _ = sock.write_all(response).await;
        }
    });
    addr
}

#[tokio::test]
async fn sse_returns_404_for_missing_execution() {
    let app = test_app().await;
    let resp = app
        .oneshot(
            Request::builder()
                .method(Method::GET)
                .uri(format!("/api/executions/{}/events", Uuid::new_v4()))
                .body(Body::empty())
                .unwrap(),
        )
        .await
        .unwrap();

    assert_eq!(resp.status(), StatusCode::NOT_FOUND);
}

#[tokio::test]
async fn sse_streams_live_events_for_running_delay_workflow() {
    let app = test_app().await;

    let (_, created) = send_json(
        &app,
        Method::POST,
        "/api/workflows",
        Some(json!({
            "name": "Live Delay",
            "nodes": [
                { "id": "t1", "node_type": "manual_trigger", "label": "Start", "config": {} },
                { "id": "d1", "node_type": "delay", "label": "Wait", "config": { "duration_ms": 60 } },
                { "id": "l1", "node_type": "log", "label": "Log", "config": { "message": "finished" } }
            ],
            "edges": [
                { "id": "e1", "source_node_id": "t1", "target_node_id": "d1" },
                { "id": "e2", "source_node_id": "d1", "target_node_id": "l1" }
            ]
        })),
    )
    .await;
    let wf_id = created["id"].as_str().unwrap();

    let (_, exec_resp) = send_json(
        &app,
        Method::POST,
        &format!("/api/workflows/{wf_id}/execute"),
        None,
    )
    .await;
    let exec_id = exec_resp["execution_id"].as_str().unwrap();

    let resp = app
        .clone()
        .oneshot(
            Request::builder()
                .method(Method::GET)
                .uri(format!("/api/executions/{exec_id}/events"))
                .body(Body::empty())
                .unwrap(),
        )
        .await
        .unwrap();
    assert_eq!(resp.status(), StatusCode::OK);
    assert!(
        resp.headers()
            .get("content-type")
            .unwrap()
            .to_str()
            .unwrap()
            .contains("text/event-stream")
    );

    let body = tokio::time::timeout(Duration::from_secs(3), resp.into_body().collect())
        .await
        .expect("SSE stream should close after terminal event")
        .unwrap()
        .to_bytes();

    let text = String::from_utf8_lossy(&body);
    let events = parse_sse_events(&text);
    assert_contiguous_no_dups(&events);
    assert_eq!(
        events.first().unwrap().event_type.as_str(),
        "execution_started"
    );
    assert_eq!(
        events.last().unwrap().event_type.as_str(),
        "execution_completed"
    );
}

#[tokio::test]
async fn sse_replays_events_after_execution_already_completed() {
    let app = test_app().await;

    let (_, created) = send_json(
        &app,
        Method::POST,
        "/api/workflows",
        Some(json!({
            "name": "Replay Flow",
            "nodes": [
                { "id": "t1", "node_type": "manual_trigger", "label": "Start", "config": {} },
                { "id": "l1", "node_type": "log", "label": "Log", "config": { "message": "fast" } }
            ],
            "edges": [
                { "id": "e1", "source_node_id": "t1", "target_node_id": "l1" }
            ]
        })),
    )
    .await;
    let wf_id = created["id"].as_str().unwrap();

    let (_, exec_resp) = send_json(
        &app,
        Method::POST,
        &format!("/api/workflows/{wf_id}/execute"),
        None,
    )
    .await;
    let exec_id = exec_resp["execution_id"].as_str().unwrap();

    // Wait until execution finishes completely before opening SSE.
    for _ in 0..40 {
        let (_, detail) = send_json(
            &app,
            Method::GET,
            &format!("/api/executions/{exec_id}"),
            None,
        )
        .await;
        if detail["status"] == "completed" {
            break;
        }
        tokio::time::sleep(Duration::from_millis(10)).await;
    }

    let resp = app
        .clone()
        .oneshot(
            Request::builder()
                .method(Method::GET)
                .uri(format!("/api/executions/{exec_id}/events"))
                .body(Body::empty())
                .unwrap(),
        )
        .await
        .unwrap();
    assert_eq!(resp.status(), StatusCode::OK);

    let body = tokio::time::timeout(Duration::from_secs(2), resp.into_body().collect())
        .await
        .expect("Replay SSE stream should close immediately")
        .unwrap()
        .to_bytes();

    let events = parse_sse_events(&String::from_utf8_lossy(&body));
    assert_contiguous_no_dups(&events);
    assert_eq!(
        events.last().unwrap().event_type.as_str(),
        "execution_completed"
    );
}

#[tokio::test]
async fn sse_end_to_end_five_mvp_nodes_flow() {
    let app = test_app().await;
    let addr = spawn_mock_http(
        b"HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 11\r\n\r\n{\"ok\":true}",
    )
    .await;

    let (_, created) = send_json(
        &app,
        Method::POST,
        "/api/workflows",
        Some(json!({
            "name": "Full 5-Node E2E",
            "nodes": [
                { "id": "t1", "node_type": "manual_trigger", "label": "Start", "config": {} },
                { "id": "h1", "node_type": "http_request", "label": "Fetch", "config": { "method": "GET", "url": format!("http://{addr}/check") } },
                { "id": "c1", "node_type": "condition", "label": "Is 200", "config": { "field": "status", "operator": "equals", "value": 200 } },
                { "id": "d1", "node_type": "delay", "label": "Wait", "config": { "duration_ms": 20 } },
                { "id": "l_true", "node_type": "log", "label": "Log OK", "config": { "message": "HTTP 200 OK" } },
                { "id": "l_false", "node_type": "log", "label": "Log Err", "config": { "message": "HTTP failed" } }
            ],
            "edges": [
                { "id": "e1", "source_node_id": "t1", "target_node_id": "h1" },
                { "id": "e2", "source_node_id": "h1", "target_node_id": "c1" },
                { "id": "e3", "source_node_id": "c1", "source_handle": "true", "target_node_id": "d1" },
                { "id": "e4", "source_node_id": "d1", "target_node_id": "l_true" },
                { "id": "e5", "source_node_id": "c1", "source_handle": "false", "target_node_id": "l_false" }
            ]
        })),
    )
    .await;
    let wf_id = created["id"].as_str().unwrap();

    let (_, exec_resp) = send_json(
        &app,
        Method::POST,
        &format!("/api/workflows/{wf_id}/execute"),
        None,
    )
    .await;
    let exec_id = exec_resp["execution_id"].as_str().unwrap();

    let resp = app
        .clone()
        .oneshot(
            Request::builder()
                .method(Method::GET)
                .uri(format!("/api/executions/{exec_id}/events"))
                .body(Body::empty())
                .unwrap(),
        )
        .await
        .unwrap();
    let body = tokio::time::timeout(Duration::from_secs(3), resp.into_body().collect())
        .await
        .unwrap()
        .unwrap()
        .to_bytes();

    let events = parse_sse_events(&String::from_utf8_lossy(&body));
    assert_contiguous_no_dups(&events);
    assert!(events.iter().any(
        |e| e.node_id.as_deref() == Some("l_false") && e.event_type.as_str() == "node_skipped"
    ));
    assert!(events.iter().any(
        |e| e.node_id.as_deref() == Some("l_true") && e.event_type.as_str() == "node_completed"
    ));
    assert_eq!(
        events.last().unwrap().event_type.as_str(),
        "execution_completed"
    );
}

#[tokio::test]
async fn sse_streams_live_cancellation_and_http_failure() {
    let app = test_app().await;

    // 1. Live cancel during delay
    let (_, created) = send_json(
        &app,
        Method::POST,
        "/api/workflows",
        Some(json!({
            "name": "SSE Cancel",
            "nodes": [
                { "id": "t1", "node_type": "manual_trigger", "label": "Start", "config": {} },
                { "id": "d1", "node_type": "delay", "label": "Wait", "config": { "duration_ms": 5000 } }
            ],
            "edges": [
                { "id": "e1", "source_node_id": "t1", "target_node_id": "d1" }
            ]
        })),
    )
    .await;
    let wf_id = created["id"].as_str().unwrap();

    let (_, exec_resp) = send_json(
        &app,
        Method::POST,
        &format!("/api/workflows/{wf_id}/execute"),
        None,
    )
    .await;
    let exec_id = exec_resp["execution_id"].as_str().unwrap().to_string();

    let app_for_cancel = app.clone();
    let exec_id_for_cancel = exec_id.clone();
    tokio::spawn(async move {
        tokio::time::sleep(Duration::from_millis(25)).await;
        let _ = send_json(
            &app_for_cancel,
            Method::POST,
            &format!("/api/executions/{exec_id_for_cancel}/cancel"),
            None,
        )
        .await;
    });

    let resp = app
        .clone()
        .oneshot(
            Request::builder()
                .method(Method::GET)
                .uri(format!("/api/executions/{exec_id}/events"))
                .body(Body::empty())
                .unwrap(),
        )
        .await
        .unwrap();
    let body = tokio::time::timeout(Duration::from_secs(2), resp.into_body().collect())
        .await
        .unwrap()
        .unwrap()
        .to_bytes();
    let events = parse_sse_events(&String::from_utf8_lossy(&body));
    assert_contiguous_no_dups(&events);
    assert_eq!(
        events.last().unwrap().event_type.as_str(),
        "execution_cancelled"
    );

    // 2. HTTP failure -> node_failed + execution_failed
    let (_, bad_wf) = send_json(
        &app,
        Method::POST,
        "/api/workflows",
        Some(json!({
            "name": "SSE Fail",
            "nodes": [
                { "id": "t1", "node_type": "manual_trigger", "label": "Start", "config": {} },
                { "id": "h1", "node_type": "http_request", "label": "Bad HTTP", "config": { "method": "GET", "url": "http://127.0.0.1:1/unreachable", "timeout_ms": 500 } }
            ],
            "edges": [
                { "id": "e1", "source_node_id": "t1", "target_node_id": "h1" }
            ]
        })),
    )
    .await;
    let bad_wf_id = bad_wf["id"].as_str().unwrap();

    let (_, fail_exec) = send_json(
        &app,
        Method::POST,
        &format!("/api/workflows/{bad_wf_id}/execute"),
        None,
    )
    .await;
    let fail_exec_id = fail_exec["execution_id"].as_str().unwrap();

    let resp = app
        .oneshot(
            Request::builder()
                .method(Method::GET)
                .uri(format!("/api/executions/{fail_exec_id}/events"))
                .body(Body::empty())
                .unwrap(),
        )
        .await
        .unwrap();
    let body = tokio::time::timeout(Duration::from_secs(3), resp.into_body().collect())
        .await
        .unwrap()
        .unwrap()
        .to_bytes();
    let fail_events = parse_sse_events(&String::from_utf8_lossy(&body));
    assert_contiguous_no_dups(&fail_events);
    assert!(
        fail_events
            .iter()
            .any(|e| e.event_type.as_str() == "node_failed")
    );
    assert_eq!(
        fail_events.last().unwrap().event_type.as_str(),
        "execution_failed"
    );
}
