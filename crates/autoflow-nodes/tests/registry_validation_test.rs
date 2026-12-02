//! Integration test verifying `autoflow-core` workflow validation against `NodeRegistry`.

use autoflow_core::{
    MANUAL_TRIGGER_TYPE, ValidationErrorCode, Workflow, WorkflowEdge, WorkflowNode,
    validate_workflow_with_resolver,
};
use autoflow_nodes::NodeRegistry;
use serde_json::json;

#[test]
fn registry_validates_complete_five_node_workflow() {
    let registry = NodeRegistry::with_default_nodes();

    let wf = Workflow::new(
        "MVP 5-Node Flow",
        "End-to-end validation test",
        vec![
            WorkflowNode::new("t1", MANUAL_TRIGGER_TYPE, "Start", json!({})),
            WorkflowNode::new(
                "http1",
                "http_request",
                "Fetch",
                json!({ "method": "GET", "url": "http://127.0.0.1:8080/health" }),
            ),
            WorkflowNode::new(
                "cond1",
                "condition",
                "Check 200",
                json!({ "field": "status", "operator": "equals", "value": 200 }),
            ),
            WorkflowNode::new("delay1", "delay", "Wait", json!({ "duration_ms": 50 })),
            WorkflowNode::new(
                "log1",
                "log",
                "Log OK",
                json!({ "level": "info", "message": "Done" }),
            ),
        ],
        vec![
            WorkflowEdge::new("e1", "t1", "http1"),
            WorkflowEdge::new("e2", "http1", "cond1"),
            WorkflowEdge::new("e3", "cond1", "delay1").with_source_handle("true"),
            WorkflowEdge::new("e4", "delay1", "log1"),
            WorkflowEdge::new("e5", "cond1", "log1").with_source_handle("false"),
        ],
    );

    assert!(validate_workflow_with_resolver(&wf, &registry).is_ok());
}

#[test]
fn registry_catches_invalid_node_config_and_handle() {
    let registry = NodeRegistry::with_default_nodes();

    let wf = Workflow::new(
        "Invalid Flow",
        "",
        vec![
            WorkflowNode::new("t1", MANUAL_TRIGGER_TYPE, "Start", json!({})),
            WorkflowNode::new(
                "http1",
                "http_request",
                "Bad HTTP",
                json!({ "method": "GET", "url": "" }),
            ),
        ],
        vec![WorkflowEdge::new("e1", "t1", "http1").with_source_handle("true")],
    );

    let err = validate_workflow_with_resolver(&wf, &registry).unwrap_err();
    assert!(
        err.issues
            .iter()
            .any(|i| i.code == ValidationErrorCode::InvalidNodeConfig)
    );
    assert!(
        err.issues
            .iter()
            .any(|i| i.code == ValidationErrorCode::InvalidSourceHandle)
    );
}
