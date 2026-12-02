//! Core domain data models for workflows, executions, and realtime events.

pub mod event;
pub mod execution;
pub mod workflow;

pub use event::{ExecutionEvent, ExecutionEventType};
pub use execution::{Execution, ExecutionStatus, NodeExecution, NodeExecutionStatus};
pub use workflow::{DEFAULT_HANDLE, MANUAL_TRIGGER_TYPE, Workflow, WorkflowEdge, WorkflowNode};

#[cfg(test)]
mod tests {
    use serde_json::json;
    use uuid::Uuid;

    use super::*;

    #[test]
    fn workflow_json_roundtrip() {
        let trigger = WorkflowNode::new("n1", MANUAL_TRIGGER_TYPE, "Start", json!({}));
        let log = WorkflowNode::new(
            "n2",
            "log",
            "Log Output",
            json!({ "level": "info", "message": "done" }),
        );
        let edge = WorkflowEdge::new("e1", "n1", "n2");
        let wf = Workflow::new("Test Flow", "Demo workflow", vec![trigger, log], vec![edge]);

        let serialized = serde_json::to_string(&wf).unwrap();
        let deserialized: Workflow = serde_json::from_str(&serialized).unwrap();
        assert_eq!(wf, deserialized);
    }

    #[test]
    fn execution_and_node_status_serialize_as_snake_case() {
        assert_eq!(
            serde_json::to_string(&ExecutionStatus::Pending).unwrap(),
            "\"pending\""
        );
        assert_eq!(
            serde_json::to_string(&ExecutionStatus::Cancelled).unwrap(),
            "\"cancelled\""
        );
        assert_eq!(
            serde_json::to_string(&NodeExecutionStatus::Skipped).unwrap(),
            "\"skipped\""
        );
        assert_eq!(
            "running".parse::<ExecutionStatus>().unwrap(),
            ExecutionStatus::Running
        );
        assert_eq!(
            "failed".parse::<NodeExecutionStatus>().unwrap(),
            NodeExecutionStatus::Failed
        );
        assert!(ExecutionStatus::Completed.is_terminal());
        assert!(!ExecutionStatus::Running.is_terminal());
        assert!(NodeExecutionStatus::Skipped.is_terminal());
    }

    #[test]
    fn execution_event_json_roundtrip() {
        let exec_id = Uuid::new_v4();
        let event = ExecutionEvent::new(
            exec_id,
            1,
            ExecutionEventType::NodeCompleted,
            Some("n1".to_string()),
            json!({ "active_port": "default" }),
        );

        let raw = serde_json::to_value(&event).unwrap();
        assert_eq!(raw["event_type"], "node_completed");
        assert_eq!(raw["event_seq"], 1);

        let decoded: ExecutionEvent = serde_json::from_value(raw).unwrap();
        assert_eq!(event, decoded);
        assert!(ExecutionEventType::ExecutionCompleted.is_terminal_execution_event());
        assert!(!ExecutionEventType::NodeStarted.is_terminal_execution_event());
    }
}
