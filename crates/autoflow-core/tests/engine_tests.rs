//! Integration tests for [`ExecutionEngine`] using deterministic fake [`NodeExecutor`]s.

use std::collections::HashMap;
use std::sync::Arc;
use std::time::Duration;

use async_trait::async_trait;
use autoflow_core::{
    DEFAULT_HANDLE, ExecutionEngine, ExecutionEvent, ExecutionEventType, ExecutionStatus,
    MANUAL_TRIGGER_TYPE, NodeContext, NodeError, NodeExecutionStatus, NodeExecutor, NodeInput,
    NodeMetadata, NodeOutput, NodeResolver, Workflow, WorkflowEdge, WorkflowNode,
};
use serde_json::{Value, json};
use tokio::sync::{Barrier, mpsc};
use tokio_util::sync::CancellationToken;
use uuid::Uuid;

struct FakeTrigger;

#[async_trait]
impl NodeExecutor for FakeTrigger {
    fn metadata(&self) -> NodeMetadata {
        meta(MANUAL_TRIGGER_TYPE, &[DEFAULT_HANDLE])
    }

    fn validate_config(&self, _config: &Value) -> Result<(), NodeError> {
        Ok(())
    }

    async fn execute(&self, _ctx: NodeContext, input: NodeInput) -> Result<NodeOutput, NodeError> {
        Ok(NodeOutput::default_port(
            json!({ "started_with": input.data }),
        ))
    }
}

struct AppendNode;

#[async_trait]
impl NodeExecutor for AppendNode {
    fn metadata(&self) -> NodeMetadata {
        meta("append", &[DEFAULT_HANDLE])
    }

    fn validate_config(&self, _config: &Value) -> Result<(), NodeError> {
        Ok(())
    }

    async fn execute(&self, ctx: NodeContext, input: NodeInput) -> Result<NodeOutput, NodeError> {
        let tag = ctx.config["tag"].as_str().unwrap_or(&ctx.node_id);
        Ok(NodeOutput::default_port(json!({
            "tag": tag,
            "prev": input.data,
            "seen_nodes": input.upstream_outputs.len(),
        })))
    }
}

struct BarrierNode {
    barrier: Arc<Barrier>,
}

#[async_trait]
impl NodeExecutor for BarrierNode {
    fn metadata(&self) -> NodeMetadata {
        meta("barrier", &[DEFAULT_HANDLE])
    }

    fn validate_config(&self, _config: &Value) -> Result<(), NodeError> {
        Ok(())
    }

    async fn execute(&self, ctx: NodeContext, _input: NodeInput) -> Result<NodeOutput, NodeError> {
        // Both parallel branches must reach this barrier simultaneously or the test times out.
        tokio::time::timeout(Duration::from_secs(2), self.barrier.wait())
            .await
            .map_err(|_| NodeError::ExecutionFailed("parallel barrier timed out".to_string()))?;
        Ok(NodeOutput::default_port(json!({ "from": ctx.node_id })))
    }
}

struct BranchNode;

#[async_trait]
impl NodeExecutor for BranchNode {
    fn metadata(&self) -> NodeMetadata {
        meta("branch", &["true", "false"])
    }

    fn validate_config(&self, _config: &Value) -> Result<(), NodeError> {
        Ok(())
    }

    async fn execute(&self, ctx: NodeContext, input: NodeInput) -> Result<NodeOutput, NodeError> {
        let port = ctx.config["port"].as_str().unwrap_or("true");
        Ok(NodeOutput::with_port(
            json!({ "chosen": port, "prev": input.data }),
            port,
        ))
    }
}

struct SlowCancellableNode;

#[async_trait]
impl NodeExecutor for SlowCancellableNode {
    fn metadata(&self) -> NodeMetadata {
        meta("slow", &[DEFAULT_HANDLE])
    }

    fn validate_config(&self, _config: &Value) -> Result<(), NodeError> {
        Ok(())
    }

    async fn execute(&self, ctx: NodeContext, input: NodeInput) -> Result<NodeOutput, NodeError> {
        let ms = ctx.config["ms"].as_u64().unwrap_or(5_000);
        tokio::select! {
            biased;
            _ = ctx.cancel_token.cancelled() => Err(NodeError::Cancelled),
            _ = tokio::time::sleep(Duration::from_millis(ms)) => {
                Ok(NodeOutput::default_port(input.data))
            }
        }
    }
}

struct FailNode;

#[async_trait]
impl NodeExecutor for FailNode {
    fn metadata(&self) -> NodeMetadata {
        meta("fail", &[DEFAULT_HANDLE])
    }

    fn validate_config(&self, _config: &Value) -> Result<(), NodeError> {
        Ok(())
    }

    async fn execute(&self, ctx: NodeContext, _input: NodeInput) -> Result<NodeOutput, NodeError> {
        let delay_ms = ctx.config["delay_ms"].as_u64().unwrap_or(10);
        tokio::time::sleep(Duration::from_millis(delay_ms)).await;
        Err(NodeError::ExecutionFailed("boom".to_string()))
    }
}

fn meta(node_type: &str, ports: &[&str]) -> NodeMetadata {
    NodeMetadata {
        node_type: node_type.to_string(),
        display_name: node_type.to_string(),
        description: String::new(),
        category: "test".to_string(),
        output_ports: ports.iter().map(|p| (*p).to_string()).collect(),
        config_schema: json!({}),
    }
}

struct FakeResolver {
    executors: HashMap<String, Arc<dyn NodeExecutor>>,
}

impl FakeResolver {
    fn with_barrier(barrier_count: usize) -> Arc<Self> {
        let mut executors: HashMap<String, Arc<dyn NodeExecutor>> = HashMap::new();
        executors.insert(MANUAL_TRIGGER_TYPE.to_string(), Arc::new(FakeTrigger));
        executors.insert("append".to_string(), Arc::new(AppendNode));
        executors.insert("branch".to_string(), Arc::new(BranchNode));
        executors.insert("slow".to_string(), Arc::new(SlowCancellableNode));
        executors.insert("fail".to_string(), Arc::new(FailNode));
        executors.insert(
            "barrier".to_string(),
            Arc::new(BarrierNode {
                barrier: Arc::new(Barrier::new(barrier_count)),
            }),
        );
        Arc::new(Self { executors })
    }
}

impl NodeResolver for FakeResolver {
    fn get(&self, node_type: &str) -> Option<Arc<dyn NodeExecutor>> {
        self.executors.get(node_type).cloned()
    }

    fn list_metadata(&self) -> Vec<NodeMetadata> {
        self.executors.values().map(|e| e.metadata()).collect()
    }
}

fn collect_events(mut rx: mpsc::Receiver<ExecutionEvent>) -> Vec<ExecutionEvent> {
    let mut events = Vec::new();
    while let Ok(ev) = rx.try_recv() {
        events.push(ev);
    }
    events
}

fn assert_contiguous_event_seq(events: &[ExecutionEvent], expected_terminal: ExecutionEventType) {
    assert!(!events.is_empty());
    for (idx, ev) in events.iter().enumerate() {
        assert_eq!(ev.event_seq, (idx + 1) as u64, "gap at event {idx}");
    }
    assert_eq!(events.last().unwrap().event_type, expected_terminal);
}

#[tokio::test]
async fn executes_linear_workflow_and_passes_data() {
    let engine = ExecutionEngine::new(FakeResolver::with_barrier(1));
    let wf = Workflow::new(
        "Linear",
        "",
        vec![
            WorkflowNode::new("t1", MANUAL_TRIGGER_TYPE, "Start", json!({})),
            WorkflowNode::new("a", "append", "Step A", json!({ "tag": "step_a" })),
            WorkflowNode::new("b", "append", "Step B", json!({ "tag": "step_b" })),
        ],
        vec![
            WorkflowEdge::new("e1", "t1", "a"),
            WorkflowEdge::new("e2", "a", "b"),
        ],
    );

    let (tx, rx) = mpsc::channel(64);
    let summary = engine
        .execute(
            Uuid::new_v4(),
            &wf,
            json!({ "user": "an" }),
            CancellationToken::new(),
            tx,
        )
        .await
        .unwrap();

    assert_eq!(summary.status, ExecutionStatus::Completed);
    assert_eq!(summary.outputs["b"]["tag"], "step_b");
    assert_eq!(summary.outputs["b"]["prev"]["tag"], "step_a");
    assert_eq!(summary.outputs["b"]["seen_nodes"], 2);

    let events = collect_events(rx);
    assert_contiguous_event_seq(&events, ExecutionEventType::ExecutionCompleted);
}

#[tokio::test]
async fn executes_independent_branches_in_parallel_and_merges() {
    let engine = ExecutionEngine::new(FakeResolver::with_barrier(2));
    let wf = Workflow::new(
        "Parallel Fanout Join",
        "",
        vec![
            WorkflowNode::new("t1", MANUAL_TRIGGER_TYPE, "Start", json!({})),
            WorkflowNode::new("p1", "barrier", "Parallel 1", json!({})),
            WorkflowNode::new("p2", "barrier", "Parallel 2", json!({})),
            WorkflowNode::new("join", "append", "Join", json!({ "tag": "joined" })),
        ],
        vec![
            WorkflowEdge::new("e1", "t1", "p1"),
            WorkflowEdge::new("e2", "t1", "p2"),
            WorkflowEdge::new("e3", "p1", "join"),
            WorkflowEdge::new("e4", "p2", "join"),
        ],
    );

    let (tx, rx) = mpsc::channel(64);
    let summary = engine
        .execute(Uuid::new_v4(), &wf, json!({}), CancellationToken::new(), tx)
        .await
        .unwrap();

    assert_eq!(summary.status, ExecutionStatus::Completed);
    assert_eq!(summary.outputs["join"]["prev"]["p1"]["from"], "p1");
    assert_eq!(summary.outputs["join"]["prev"]["p2"]["from"], "p2");

    let events = collect_events(rx);
    assert_contiguous_event_seq(&events, ExecutionEventType::ExecutionCompleted);
}

#[tokio::test]
async fn condition_branching_cascades_skipped_on_inactive_branch() {
    let engine = ExecutionEngine::new(FakeResolver::with_barrier(1));
    let wf = Workflow::new(
        "Branching Cascade",
        "",
        vec![
            WorkflowNode::new("t1", MANUAL_TRIGGER_TYPE, "Start", json!({})),
            WorkflowNode::new("c1", "branch", "Cond", json!({ "port": "true" })),
            WorkflowNode::new("a1", "append", "True 1", json!({ "tag": "a1" })),
            WorkflowNode::new("b1", "append", "False 1", json!({ "tag": "b1" })),
            WorkflowNode::new("b2", "append", "False 2", json!({ "tag": "b2" })),
        ],
        vec![
            WorkflowEdge::new("e1", "t1", "c1"),
            WorkflowEdge::new("e2", "c1", "a1").with_source_handle("true"),
            WorkflowEdge::new("e3", "c1", "b1").with_source_handle("false"),
            WorkflowEdge::new("e4", "b1", "b2"),
        ],
    );

    let (tx, rx) = mpsc::channel(64);
    let summary = engine
        .execute(Uuid::new_v4(), &wf, json!({}), CancellationToken::new(), tx)
        .await
        .unwrap();

    assert_eq!(summary.status, ExecutionStatus::Completed);
    assert_eq!(summary.node_statuses["a1"], NodeExecutionStatus::Completed);
    assert_eq!(summary.node_statuses["b1"], NodeExecutionStatus::Skipped);
    assert_eq!(summary.node_statuses["b2"], NodeExecutionStatus::Skipped);

    let events = collect_events(rx);
    assert_contiguous_event_seq(&events, ExecutionEventType::ExecutionCompleted);
}

#[tokio::test]
async fn diamond_merge_after_condition_runs_with_winning_branch_input() {
    let engine = ExecutionEngine::new(FakeResolver::with_barrier(1));
    let wf = Workflow::new(
        "Diamond Merge",
        "",
        vec![
            WorkflowNode::new("t1", MANUAL_TRIGGER_TYPE, "Start", json!({})),
            WorkflowNode::new("c1", "branch", "Cond", json!({ "port": "false" })),
            WorkflowNode::new("a", "append", "True Branch", json!({ "tag": "from_true" })),
            WorkflowNode::new(
                "b",
                "append",
                "False Branch",
                json!({ "tag": "from_false" }),
            ),
            WorkflowNode::new("merge", "append", "Merge", json!({ "tag": "merged" })),
        ],
        vec![
            WorkflowEdge::new("e1", "t1", "c1"),
            WorkflowEdge::new("e2", "c1", "a").with_source_handle("true"),
            WorkflowEdge::new("e3", "c1", "b").with_source_handle("false"),
            WorkflowEdge::new("e4", "a", "merge"),
            WorkflowEdge::new("e5", "b", "merge"),
        ],
    );

    let (tx, rx) = mpsc::channel(64);
    let summary = engine
        .execute(Uuid::new_v4(), &wf, json!({}), CancellationToken::new(), tx)
        .await
        .unwrap();

    assert_eq!(summary.status, ExecutionStatus::Completed);
    assert_eq!(summary.node_statuses["a"], NodeExecutionStatus::Skipped);
    assert_eq!(summary.node_statuses["b"], NodeExecutionStatus::Completed);
    assert_eq!(
        summary.node_statuses["merge"],
        NodeExecutionStatus::Completed
    );
    // Single active parent ("b") is passed directly as input.data, not wrapped in a map.
    assert_eq!(summary.outputs["merge"]["prev"]["tag"], "from_false");

    let events = collect_events(rx);
    assert_contiguous_event_seq(&events, ExecutionEventType::ExecutionCompleted);
}

#[tokio::test]
async fn fail_fast_cancels_parallel_and_downstream_nodes() {
    let engine = ExecutionEngine::new(FakeResolver::with_barrier(1));
    let wf = Workflow::new(
        "Fail Fast",
        "",
        vec![
            WorkflowNode::new("t1", MANUAL_TRIGGER_TYPE, "Start", json!({})),
            WorkflowNode::new("bad", "fail", "Fails", json!({ "delay_ms": 15 })),
            WorkflowNode::new("slow", "slow", "Slow Sibling", json!({ "ms": 5_000 })),
            WorkflowNode::new("after", "append", "After Slow", json!({})),
        ],
        vec![
            WorkflowEdge::new("e1", "t1", "bad"),
            WorkflowEdge::new("e2", "t1", "slow"),
            WorkflowEdge::new("e3", "slow", "after"),
        ],
    );

    let (tx, rx) = mpsc::channel(64);
    let summary = engine
        .execute(Uuid::new_v4(), &wf, json!({}), CancellationToken::new(), tx)
        .await
        .unwrap();

    assert_eq!(summary.status, ExecutionStatus::Failed);
    assert!(
        summary
            .error_message
            .as_deref()
            .unwrap_or("")
            .contains("boom")
    );
    assert_eq!(summary.node_statuses["bad"], NodeExecutionStatus::Failed);
    assert_eq!(
        summary.node_statuses["slow"],
        NodeExecutionStatus::Cancelled
    );
    assert_eq!(
        summary.node_statuses["after"],
        NodeExecutionStatus::Cancelled
    );

    let events = collect_events(rx);
    assert_contiguous_event_seq(&events, ExecutionEventType::ExecutionFailed);
}

#[tokio::test]
async fn external_cancellation_stops_running_and_pending_nodes() {
    let engine = ExecutionEngine::new(FakeResolver::with_barrier(1));
    let wf = Workflow::new(
        "External Cancel",
        "",
        vec![
            WorkflowNode::new("t1", MANUAL_TRIGGER_TYPE, "Start", json!({})),
            WorkflowNode::new("slow", "slow", "Long Wait", json!({ "ms": 5_000 })),
            WorkflowNode::new("after", "append", "Never Runs", json!({})),
        ],
        vec![
            WorkflowEdge::new("e1", "t1", "slow"),
            WorkflowEdge::new("e2", "slow", "after"),
        ],
    );

    let token = CancellationToken::new();
    let cancel_handle = token.clone();
    tokio::spawn(async move {
        tokio::time::sleep(Duration::from_millis(25)).await;
        cancel_handle.cancel();
    });

    let (tx, rx) = mpsc::channel(64);
    let summary = engine
        .execute(Uuid::new_v4(), &wf, json!({}), token, tx)
        .await
        .unwrap();

    assert_eq!(summary.status, ExecutionStatus::Cancelled);
    assert_eq!(summary.node_statuses["t1"], NodeExecutionStatus::Completed);
    assert_eq!(
        summary.node_statuses["slow"],
        NodeExecutionStatus::Cancelled
    );
    assert_eq!(
        summary.node_statuses["after"],
        NodeExecutionStatus::Cancelled
    );

    let events = collect_events(rx);
    assert_contiguous_event_seq(&events, ExecutionEventType::ExecutionCancelled);
}
