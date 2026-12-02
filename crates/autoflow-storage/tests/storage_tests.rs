//! Integration tests for SQLite migrations and repositories using `:memory:`.

use autoflow_core::{
    Execution, ExecutionEvent, ExecutionEventType, ExecutionStatus, MANUAL_TRIGGER_TYPE,
    NodeExecutionStatus, Workflow, WorkflowEdge, WorkflowNode,
};
use autoflow_storage::SqliteStorage;
use autoflow_storage::StorageError;
use serde_json::json;
use uuid::Uuid;

fn sample_workflow(name: &str) -> Workflow {
    Workflow::new(
        name,
        "test description",
        vec![
            WorkflowNode::new("t1", MANUAL_TRIGGER_TYPE, "Start", json!({})),
            WorkflowNode::new(
                "l1",
                "log",
                "Log",
                json!({ "level": "info", "message": "hi" }),
            ),
        ],
        vec![WorkflowEdge::new("e1", "t1", "l1")],
    )
}

#[tokio::test]
async fn workflow_crud_update_and_cascade_delete() {
    let storage = SqliteStorage::connect("sqlite::memory:").await.unwrap();
    let repo = storage.workflows();

    let wf = sample_workflow("Flow 1");
    repo.create(&wf).await.unwrap();

    let list = repo.list().await.unwrap();
    assert_eq!(list.len(), 1);
    assert_eq!(list[0].node_count, 2);

    let loaded = repo.get_by_id(wf.id).await.unwrap().unwrap();
    assert_eq!(loaded.nodes.len(), 2);
    assert_eq!(loaded.edges.len(), 1);

    // Update workflow with 3 nodes and 2 edges
    let mut updated = loaded.clone();
    updated.name = "Flow 1 Updated".to_string();
    updated.nodes.push(WorkflowNode::new(
        "d1",
        "delay",
        "Wait",
        json!({ "duration_ms": 10 }),
    ));
    updated.edges = vec![
        WorkflowEdge::new("e1", "t1", "d1"),
        WorkflowEdge::new("e2", "d1", "l1"),
    ];
    repo.update(&updated).await.unwrap();

    let reloaded = repo.get_by_id(wf.id).await.unwrap().unwrap();
    assert_eq!(reloaded.name, "Flow 1 Updated");
    assert_eq!(reloaded.nodes.len(), 3);
    assert_eq!(reloaded.edges.len(), 2);

    repo.delete(wf.id).await.unwrap();
    assert!(repo.get_by_id(wf.id).await.unwrap().is_none());
}

#[tokio::test]
async fn workflow_create_rolls_back_on_invalid_foreign_key_edge() {
    let storage = SqliteStorage::connect("sqlite::memory:").await.unwrap();
    let repo = storage.workflows();

    let broken = Workflow::new(
        "Broken",
        "",
        vec![WorkflowNode::new(
            "t1",
            MANUAL_TRIGGER_TYPE,
            "Start",
            json!({}),
        )],
        vec![WorkflowEdge::new("e1", "t1", "missing_node")],
    );

    let err = repo.create(&broken).await.unwrap_err();
    assert!(matches!(err, StorageError::Database(_)));
    // Transaction rolled back: no partial workflow header remains.
    assert!(repo.list().await.unwrap().is_empty());
}

#[tokio::test]
async fn execution_lifecycle_events_detail_and_delete_conflict() {
    let storage = SqliteStorage::connect("sqlite::memory:").await.unwrap();
    let wf = sample_workflow("Exec Flow");
    storage.workflows().create(&wf).await.unwrap();

    let exec = Execution::new(wf.id, Some(json!({ "user": "an" })));
    let exec_repo = storage.executions();
    exec_repo.create_pending(&wf, &exec).await.unwrap();

    // Deleting a workflow with a pending/running execution must return Conflict.
    let del_err = storage.workflows().delete(wf.id).await.unwrap_err();
    assert!(matches!(del_err, StorageError::Conflict(_)));

    let events = vec![
        ExecutionEvent::new(
            exec.id,
            1,
            ExecutionEventType::ExecutionStarted,
            None,
            json!({ "workflow_id": wf.id }),
        ),
        ExecutionEvent::new(
            exec.id,
            2,
            ExecutionEventType::NodeStarted,
            Some("t1".to_string()),
            json!({ "input": { "user": "an" } }),
        ),
        ExecutionEvent::new(
            exec.id,
            3,
            ExecutionEventType::NodeCompleted,
            Some("t1".to_string()),
            json!({ "output": { "payload": { "user": "an" } }, "active_port": "default" }),
        ),
        ExecutionEvent::new(
            exec.id,
            4,
            ExecutionEventType::NodeSkipped,
            Some("l1".to_string()),
            json!({ "reason": "skipped" }),
        ),
        ExecutionEvent::new(
            exec.id,
            5,
            ExecutionEventType::ExecutionCompleted,
            None,
            json!({}),
        ),
    ];

    for ev in &events {
        exec_repo.apply_event(ev).await.unwrap();
    }

    let detail = exec_repo.get_detail(exec.id).await.unwrap().unwrap();
    assert_eq!(detail.execution.status, ExecutionStatus::Completed);
    assert_eq!(detail.node_executions.len(), 2);
    assert_eq!(
        detail.node_executions[0].status,
        NodeExecutionStatus::Completed
    );
    assert_eq!(
        detail.node_executions[0].output,
        Some(json!({ "payload": { "user": "an" } }))
    );
    assert_eq!(
        detail.node_executions[1].status,
        NodeExecutionStatus::Skipped
    );

    let persisted_events = exec_repo.list_events(exec.id).await.unwrap();
    assert_eq!(persisted_events.len(), 5);
    assert_eq!(persisted_events[0].event_seq, 1);
    assert_eq!(persisted_events[4].event_seq, 5);

    // Once completed, deleting workflow succeeds and cascades execution records.
    storage.workflows().delete(wf.id).await.unwrap();
    assert!(exec_repo.get_detail(exec.id).await.unwrap().is_none());
}

#[tokio::test]
async fn cleanup_stale_executions_marks_running_as_failed() {
    let storage = SqliteStorage::connect("sqlite::memory:").await.unwrap();
    let wf = sample_workflow("Stale Flow");
    storage.workflows().create(&wf).await.unwrap();

    let exec = Execution::new(wf.id, None);
    let exec_repo = storage.executions();
    exec_repo.create_pending(&wf, &exec).await.unwrap();
    exec_repo
        .apply_event(&ExecutionEvent::new(
            exec.id,
            1,
            ExecutionEventType::ExecutionStarted,
            None,
            json!({}),
        ))
        .await
        .unwrap();

    let affected = exec_repo.cleanup_stale_executions().await.unwrap();
    assert_eq!(affected, 1);

    let detail = exec_repo.get_detail(exec.id).await.unwrap().unwrap();
    assert_eq!(detail.execution.status, ExecutionStatus::Failed);
    assert!(
        detail
            .execution
            .error_message
            .as_deref()
            .unwrap_or("")
            .contains("server restart")
    );
    assert!(
        detail
            .node_executions
            .iter()
            .all(|n| n.status == NodeExecutionStatus::Cancelled)
    );
    assert!(
        exec_repo
            .list_by_workflow(wf.id, 10, 0)
            .await
            .unwrap()
            .len()
            == 1
    );
    assert!(
        exec_repo
            .get_execution(Uuid::new_v4())
            .await
            .unwrap()
            .is_none()
    );
}
