//! End-to-end REST API integration tests using Axum + in-memory SQLite.

use std::time::Duration;

use autoflow_server::{AppState, build_router};
use autoflow_storage::SqliteStorage;
use axum::Router;
use axum::body::Body;
use axum::http::{Method, Request, StatusCode};
use http_body_util::BodyExt;
use serde_json::{Value, json};
use tower::ServiceExt;
use uuid::Uuid;

async fn test_app() -> Router {
    let storage = SqliteStorage::connect("sqlite::memory:").await.unwrap();
    let state = AppState::new(storage);
    build_router(state)
}

async fn send_json(
    app: &Router,
    method: Method,
    uri: &str,
    body: Option<Value>,
) -> (StatusCode, Value) {
    let req_builder = Request::builder()
        .method(method)
        .uri(uri)
        .header("content-type", "application/json");

    let req = match body {
        Some(val) => req_builder.body(Body::from(val.to_string())).unwrap(),
        None => req_builder.body(Body::empty()).unwrap(),
    };

    let resp = app.clone().oneshot(req).await.unwrap();
    let status = resp.status();
    let bytes = resp.into_body().collect().await.unwrap().to_bytes();
    let json = if bytes.is_empty() {
        Value::Null
    } else {
        serde_json::from_slice(&bytes).unwrap()
    };

    (status, json)
}

#[tokio::test]
async fn health_and_node_catalog_endpoints_work() {
    let app = test_app().await;

    let (status, health) = send_json(&app, Method::GET, "/api/health", None).await;
    assert_eq!(status, StatusCode::OK);
    assert_eq!(health["status"], "ok");

    let (status, nodes) = send_json(&app, Method::GET, "/api/nodes", None).await;
    assert_eq!(status, StatusCode::OK);
    assert_eq!(nodes["nodes"].as_array().unwrap().len(), 5);
}

#[tokio::test]
async fn workflow_crud_validate_and_error_cases() {
    let app = test_app().await;

    // 400 Bad Request on empty name
    let (status, err) = send_json(
        &app,
        Method::POST,
        "/api/workflows",
        Some(json!({ "name": "   ", "nodes": [], "edges": [] })),
    )
    .await;
    assert_eq!(status, StatusCode::BAD_REQUEST);
    assert_eq!(err["error"]["code"], "BAD_REQUEST");

    // 422 on unknown edge node
    let (status, err) = send_json(
        &app,
        Method::POST,
        "/api/workflows",
        Some(json!({
            "name": "Bad Graph",
            "nodes": [{ "id": "t1", "node_type": "manual_trigger", "label": "Start", "config": {} }],
            "edges": [{ "id": "e1", "source_node_id": "t1", "target_node_id": "missing" }]
        })),
    )
    .await;
    assert_eq!(status, StatusCode::UNPROCESSABLE_ENTITY);
    assert_eq!(err["error"]["code"], "VALIDATION_ERROR");

    // 201 Created (invalid cycle saved as draft to test /validate)
    let (status, created) = send_json(
        &app,
        Method::POST,
        "/api/workflows",
        Some(json!({
            "name": "Cycle Draft",
            "description": "draft",
            "nodes": [
                { "id": "t1", "node_type": "manual_trigger", "label": "Start", "config": {} },
                { "id": "a", "node_type": "delay", "label": "A", "config": { "duration_ms": 1 } },
                { "id": "b", "node_type": "log", "label": "B", "config": { "message": "hi" } }
            ],
            "edges": [
                { "id": "e1", "source_node_id": "t1", "target_node_id": "a" },
                { "id": "e2", "source_node_id": "a", "target_node_id": "b" },
                { "id": "e3", "source_node_id": "b", "target_node_id": "a" }
            ]
        })),
    )
    .await;
    assert_eq!(status, StatusCode::CREATED);
    let wf_id = created["id"].as_str().unwrap();

    // Validate catches cycle
    let (status, val_resp) = send_json(
        &app,
        Method::POST,
        &format!("/api/workflows/{wf_id}/validate"),
        None,
    )
    .await;
    assert_eq!(status, StatusCode::OK);
    assert_eq!(val_resp["valid"], false);
    assert_eq!(val_resp["errors"][0]["code"], "CYCLE_DETECTED");

    // Execute rejects invalid workflow with 422
    let (status, _) = send_json(
        &app,
        Method::POST,
        &format!("/api/workflows/{wf_id}/execute"),
        None,
    )
    .await;
    assert_eq!(status, StatusCode::UNPROCESSABLE_ENTITY);

    // Update fixes cycle
    let (status, updated) = send_json(
        &app,
        Method::PUT,
        &format!("/api/workflows/{wf_id}"),
        Some(json!({
            "name": "Fixed Flow",
            "description": "fixed",
            "nodes": [
                { "id": "t1", "node_type": "manual_trigger", "label": "Start", "config": {} },
                { "id": "b", "node_type": "log", "label": "B", "config": { "message": "hi {{input.payload.name}}" } }
            ],
            "edges": [
                { "id": "e1", "source_node_id": "t1", "target_node_id": "b" }
            ]
        })),
    )
    .await;
    assert_eq!(status, StatusCode::OK);
    assert_eq!(updated["name"], "Fixed Flow");

    let (status, list) = send_json(&app, Method::GET, "/api/workflows", None).await;
    assert_eq!(status, StatusCode::OK);
    assert_eq!(list["workflows"].as_array().unwrap().len(), 1);

    let (status, fetched) =
        send_json(&app, Method::GET, &format!("/api/workflows/{wf_id}"), None).await;
    assert_eq!(status, StatusCode::OK);
    assert_eq!(fetched["nodes"].as_array().unwrap().len(), 2);

    let (status, _) = send_json(
        &app,
        Method::DELETE,
        &format!("/api/workflows/{wf_id}"),
        None,
    )
    .await;
    assert_eq!(status, StatusCode::NO_CONTENT);

    // 404 after delete
    let (status, _) = send_json(&app, Method::GET, &format!("/api/workflows/{wf_id}"), None).await;
    assert_eq!(status, StatusCode::NOT_FOUND);
}

#[tokio::test]
async fn execute_workflow_persists_node_outputs_and_history() {
    let app = test_app().await;

    let (status, created) = send_json(
        &app,
        Method::POST,
        "/api/workflows",
        Some(json!({
            "name": "Condition Flow",
            "nodes": [
                { "id": "t1", "node_type": "manual_trigger", "label": "Start", "config": {} },
                {
                    "id": "c1",
                    "node_type": "condition",
                    "label": "Is Admin",
                    "config": { "field": "payload.role", "operator": "equals", "value": "admin" }
                },
                { "id": "l_true", "node_type": "log", "label": "Log Admin", "config": { "message": "admin!" } },
                { "id": "l_false", "node_type": "log", "label": "Log Guest", "config": { "message": "guest!" } }
            ],
            "edges": [
                { "id": "e1", "source_node_id": "t1", "target_node_id": "c1" },
                { "id": "e2", "source_node_id": "c1", "source_handle": "true", "target_node_id": "l_true" },
                { "id": "e3", "source_node_id": "c1", "source_handle": "false", "target_node_id": "l_false" }
            ]
        })),
    )
    .await;
    assert_eq!(status, StatusCode::CREATED);
    let wf_id = created["id"].as_str().unwrap();

    let (status, exec_resp) = send_json(
        &app,
        Method::POST,
        &format!("/api/workflows/{wf_id}/execute"),
        Some(json!({ "payload": { "role": "admin" } })),
    )
    .await;
    assert_eq!(status, StatusCode::ACCEPTED);
    let exec_id = exec_resp["execution_id"].as_str().unwrap();

    // Poll until background runner completes
    let mut detail = Value::Null;
    for _ in 0..40 {
        let (st, body) = send_json(
            &app,
            Method::GET,
            &format!("/api/executions/{exec_id}"),
            None,
        )
        .await;
        assert_eq!(st, StatusCode::OK);
        if body["status"] == "completed" {
            detail = body;
            break;
        }
        tokio::time::sleep(Duration::from_millis(15)).await;
    }

    assert_eq!(detail["status"], "completed");
    let nodes = detail["node_executions"].as_array().unwrap();
    assert_eq!(nodes.len(), 4);

    let true_node = nodes.iter().find(|n| n["node_id"] == "l_true").unwrap();
    let false_node = nodes.iter().find(|n| n["node_id"] == "l_false").unwrap();
    assert_eq!(true_node["status"], "completed");
    assert_eq!(true_node["output"]["message"], "admin!");
    assert_eq!(false_node["status"], "skipped");

    // Check workflow execution history
    let (status, hist) = send_json(
        &app,
        Method::GET,
        &format!("/api/workflows/{wf_id}/executions?limit=10&offset=0"),
        None,
    )
    .await;
    assert_eq!(status, StatusCode::OK);
    assert_eq!(hist["executions"].as_array().unwrap().len(), 1);

    // Cancelling an already completed execution returns 409 Conflict
    let (status, _) = send_json(
        &app,
        Method::POST,
        &format!("/api/executions/{exec_id}/cancel"),
        None,
    )
    .await;
    assert_eq!(status, StatusCode::CONFLICT);
}

#[tokio::test]
async fn execute_and_cancel_delay_workflow() {
    let app = test_app().await;

    let (status, created) = send_json(
        &app,
        Method::POST,
        "/api/workflows",
        Some(json!({
            "name": "Cancellable Flow",
            "nodes": [
                { "id": "t1", "node_type": "manual_trigger", "label": "Start", "config": {} },
                { "id": "d1", "node_type": "delay", "label": "Long Wait", "config": { "duration_ms": 5000 } },
                { "id": "l1", "node_type": "log", "label": "Done", "config": { "message": "done" } }
            ],
            "edges": [
                { "id": "e1", "source_node_id": "t1", "target_node_id": "d1" },
                { "id": "e2", "source_node_id": "d1", "target_node_id": "l1" }
            ]
        })),
    )
    .await;
    assert_eq!(status, StatusCode::CREATED);
    let wf_id = created["id"].as_str().unwrap();

    let (status, exec_resp) = send_json(
        &app,
        Method::POST,
        &format!("/api/workflows/{wf_id}/execute"),
        None,
    )
    .await;
    assert_eq!(status, StatusCode::ACCEPTED);
    let exec_id = exec_resp["execution_id"].as_str().unwrap();

    // Wait briefly so DelayNode starts running
    tokio::time::sleep(Duration::from_millis(25)).await;

    let (status, cancel_resp) = send_json(
        &app,
        Method::POST,
        &format!("/api/executions/{exec_id}/cancel"),
        None,
    )
    .await;
    assert_eq!(status, StatusCode::ACCEPTED);
    assert_eq!(cancel_resp["status"], "cancelling");

    let mut detail = Value::Null;
    for _ in 0..40 {
        let (_, body) = send_json(
            &app,
            Method::GET,
            &format!("/api/executions/{exec_id}"),
            None,
        )
        .await;
        if body["status"] == "cancelled" {
            detail = body;
            break;
        }
        tokio::time::sleep(Duration::from_millis(15)).await;
    }

    assert_eq!(detail["status"], "cancelled");

    // 404 on unknown execution id
    let missing_id = Uuid::new_v4();
    let (status, _) = send_json(
        &app,
        Method::GET,
        &format!("/api/executions/{missing_id}"),
        None,
    )
    .await;
    assert_eq!(status, StatusCode::NOT_FOUND);
}
