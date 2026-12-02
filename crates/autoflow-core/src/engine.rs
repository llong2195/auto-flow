//! Asynchronous DAG execution engine driven by Kahn's ready-queue and Tokio `JoinSet`.

use std::collections::{HashMap, HashSet, VecDeque};
use std::sync::Arc;
use std::time::Duration;

use chrono::Utc;
use serde_json::{Map, Value, json};
use tokio::sync::mpsc;
use tokio::task::JoinSet;
use tokio_util::sync::CancellationToken;
use tracing::{debug, warn};
use uuid::Uuid;

use crate::error::EngineError;
use crate::model::{
    ExecutionEvent, ExecutionEventType, ExecutionStatus, NodeExecutionStatus, Workflow,
    WorkflowEdge, WorkflowNode,
};
use crate::node::{NodeContext, NodeError, NodeInput, NodeOutput, NodeResolver};
use crate::validation::validate_workflow_with_resolver;

/// Maximum grace period to wait for in-flight tasks to observe cancellation before aborting.
const CANCEL_GRACE_PERIOD: Duration = Duration::from_secs(2);

/// Final summary returned when [`ExecutionEngine::execute`] reaches a terminal state.
#[derive(Debug, Clone)]
pub struct ExecutionSummary {
    pub execution_id: Uuid,
    pub workflow_id: Uuid,
    pub status: ExecutionStatus,
    pub node_statuses: HashMap<String, NodeExecutionStatus>,
    pub outputs: HashMap<String, Value>,
    pub error_message: Option<String>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum EdgeState {
    Unresolved,
    Activated,
    Deactivated,
}

/// Executes validated [`Workflow`] DAGs concurrently using a [`NodeResolver`].
///
/// The engine contains no database or HTTP code; every state transition is emitted
/// as an ordered [`ExecutionEvent`] over an `mpsc` channel.
#[derive(Clone)]
pub struct ExecutionEngine {
    resolver: Arc<dyn NodeResolver>,
}

impl ExecutionEngine {
    /// Creates a new [`ExecutionEngine`] backed by the given [`NodeResolver`].
    pub fn new(resolver: Arc<dyn NodeResolver>) -> Self {
        Self { resolver }
    }

    /// Runs a workflow DAG to completion, failure (fail-fast), or cancellation.
    pub async fn execute(
        &self,
        execution_id: Uuid,
        workflow: &Workflow,
        trigger_payload: Value,
        cancel_token: CancellationToken,
        event_tx: mpsc::Sender<ExecutionEvent>,
    ) -> Result<ExecutionSummary, EngineError> {
        validate_workflow_with_resolver(workflow, self.resolver.as_ref())?;

        let mut runtime = ExecutionRuntime::new(
            execution_id,
            workflow,
            trigger_payload,
            cancel_token,
            event_tx,
        );

        runtime.run(self.resolver.as_ref()).await
    }
}

struct ExecutionRuntime<'a> {
    execution_id: Uuid,
    workflow: &'a Workflow,
    trigger_payload: Value,
    external_cancel: CancellationToken,
    /// Child token triggered on either external cancellation or internal fail-fast error.
    active_cancel: CancellationToken,
    event_tx: mpsc::Sender<ExecutionEvent>,
    event_seq: u64,

    nodes_by_id: HashMap<&'a str, &'a WorkflowNode>,
    incoming_edges: HashMap<&'a str, Vec<usize>>,
    outgoing_edges: HashMap<&'a str, Vec<usize>>,
    edge_states: Vec<EdgeState>,

    node_statuses: HashMap<String, NodeExecutionStatus>,
    outputs: HashMap<String, Value>,
    first_error: Option<String>,
}

type NodeTaskResult = (String, Result<NodeOutput, NodeError>);

impl<'a> ExecutionRuntime<'a> {
    fn new(
        execution_id: Uuid,
        workflow: &'a Workflow,
        trigger_payload: Value,
        external_cancel: CancellationToken,
        event_tx: mpsc::Sender<ExecutionEvent>,
    ) -> Self {
        let mut nodes_by_id = HashMap::with_capacity(workflow.nodes.len());
        let mut incoming_edges: HashMap<&'a str, Vec<usize>> =
            HashMap::with_capacity(workflow.nodes.len());
        let mut outgoing_edges: HashMap<&'a str, Vec<usize>> =
            HashMap::with_capacity(workflow.nodes.len());
        let mut node_statuses = HashMap::with_capacity(workflow.nodes.len());

        for node in &workflow.nodes {
            let id = node.id.as_str();
            nodes_by_id.insert(id, node);
            incoming_edges.insert(id, Vec::new());
            outgoing_edges.insert(id, Vec::new());
            node_statuses.insert(node.id.clone(), NodeExecutionStatus::Pending);
        }

        for (idx, edge) in workflow.edges.iter().enumerate() {
            if let Some(list) = outgoing_edges.get_mut(edge.source_node_id.as_str()) {
                list.push(idx);
            }
            if let Some(list) = incoming_edges.get_mut(edge.target_node_id.as_str()) {
                list.push(idx);
            }
        }

        let active_cancel = external_cancel.child_token();

        Self {
            execution_id,
            workflow,
            trigger_payload,
            external_cancel,
            active_cancel,
            event_tx,
            event_seq: 0,
            nodes_by_id,
            incoming_edges,
            outgoing_edges,
            edge_states: vec![EdgeState::Unresolved; workflow.edges.len()],
            node_statuses,
            outputs: HashMap::new(),
            first_error: None,
        }
    }

    async fn emit(
        &mut self,
        event_type: ExecutionEventType,
        node_id: Option<String>,
        payload: Value,
    ) -> Result<(), EngineError> {
        self.event_seq += 1;
        let event = ExecutionEvent::new(
            self.execution_id,
            self.event_seq,
            event_type,
            node_id,
            payload,
        );
        self.event_tx
            .send(event)
            .await
            .map_err(|_| EngineError::EventChannelClosed)
    }

    async fn run(&mut self, resolver: &dyn NodeResolver) -> Result<ExecutionSummary, EngineError> {
        if self.external_cancel.is_cancelled() {
            self.cancel_remaining_nodes().await?;
            return self.finish_cancelled().await;
        }

        self.emit(
            ExecutionEventType::ExecutionStarted,
            None,
            json!({
                "workflow_id": self.workflow.id,
                "started_at": Utc::now().to_rfc3339(),
            }),
        )
        .await?;

        let mut join_set: JoinSet<NodeTaskResult> = JoinSet::new();

        // Root nodes (manual_trigger) have zero incoming edges and are ready immediately.
        let roots: Vec<String> = self
            .workflow
            .nodes
            .iter()
            .filter(|n| {
                self.incoming_edges
                    .get(n.id.as_str())
                    .is_some_and(Vec::is_empty)
            })
            .map(|n| n.id.clone())
            .collect();

        for root_id in roots {
            self.spawn_node(&root_id, resolver, &mut join_set).await?;
        }

        while !join_set.is_empty() {
            let next_result = tokio::select! {
                biased;
                _ = self.external_cancel.cancelled() => {
                    debug!(execution_id = %self.execution_id, "external cancellation requested");
                    self.active_cancel.cancel();
                    break;
                }
                res = join_set.join_next() => res,
            };

            let Some(join_res) = next_result else {
                break;
            };

            self.handle_join_result(join_res, resolver, &mut join_set)
                .await?;

            if self.active_cancel.is_cancelled() {
                break;
            }
        }

        // Drain any sibling tasks that are exiting due to fail-fast or external cancellation.
        if !join_set.is_empty() {
            self.drain_inflight_tasks(&mut join_set).await?;
        }

        if let Some(err_msg) = self.first_error.clone() {
            self.cancel_remaining_nodes().await?;
            self.emit(
                ExecutionEventType::ExecutionFailed,
                None,
                json!({
                    "error": err_msg,
                    "finished_at": Utc::now().to_rfc3339(),
                }),
            )
            .await?;

            return Ok(self.build_summary(ExecutionStatus::Failed, Some(err_msg)));
        }

        if self.external_cancel.is_cancelled() {
            self.cancel_remaining_nodes().await?;
            return self.finish_cancelled().await;
        }

        self.emit(
            ExecutionEventType::ExecutionCompleted,
            None,
            json!({ "finished_at": Utc::now().to_rfc3339() }),
        )
        .await?;

        Ok(self.build_summary(ExecutionStatus::Completed, None))
    }

    async fn handle_join_result(
        &mut self,
        join_res: Result<NodeTaskResult, tokio::task::JoinError>,
        resolver: &dyn NodeResolver,
        join_set: &mut JoinSet<NodeTaskResult>,
    ) -> Result<(), EngineError> {
        let (node_id, exec_res) = match join_res {
            Ok(pair) => pair,
            Err(join_err) => {
                // Aborted tasks are expected only after cancellation; panics fail the execution.
                if !join_err.is_cancelled() && self.first_error.is_none() {
                    let msg = format!("node task panicked: {join_err}");
                    self.first_error = Some(msg);
                    self.active_cancel.cancel();
                }
                return Ok(());
            }
        };

        match exec_res {
            Ok(output) => {
                self.on_node_completed(&node_id, output, resolver, join_set)
                    .await?;
            }
            Err(NodeError::Cancelled) => {
                self.mark_node_cancelled(&node_id).await?;
            }
            Err(err) => {
                let err_msg = err.to_string();
                self.node_statuses
                    .insert(node_id.clone(), NodeExecutionStatus::Failed);
                self.emit(
                    ExecutionEventType::NodeFailed,
                    Some(node_id),
                    json!({
                        "error": err_msg,
                        "finished_at": Utc::now().to_rfc3339(),
                    }),
                )
                .await?;

                // Fail-fast: record only the root error and cancel sibling running branches.
                if self.first_error.is_none() {
                    self.first_error = Some(err_msg);
                    self.active_cancel.cancel();
                }
            }
        }

        Ok(())
    }

    async fn on_node_completed(
        &mut self,
        node_id: &str,
        output: NodeOutput,
        resolver: &dyn NodeResolver,
        join_set: &mut JoinSet<NodeTaskResult>,
    ) -> Result<(), EngineError> {
        self.node_statuses
            .insert(node_id.to_string(), NodeExecutionStatus::Completed);
        self.outputs
            .insert(node_id.to_string(), output.data.clone());

        self.emit(
            ExecutionEventType::NodeCompleted,
            Some(node_id.to_string()),
            json!({
                "output": output.data,
                "active_port": output.active_port,
                "finished_at": Utc::now().to_rfc3339(),
            }),
        )
        .await?;

        // Resolve all outgoing edges based on whether their source_handle matches active_port.
        let mut candidate_targets = Vec::new();
        if let Some(out_indices) = self.outgoing_edges.get(node_id) {
            for &edge_idx in out_indices {
                let edge = &self.workflow.edges[edge_idx];
                self.edge_states[edge_idx] = if edge.source_handle == output.active_port {
                    EdgeState::Activated
                } else {
                    EdgeState::Deactivated
                };
                candidate_targets.push(edge.target_node_id.as_str());
            }
        }

        let ready_nodes = self
            .propagate_skips_and_find_ready(candidate_targets)
            .await?;

        if !self.active_cancel.is_cancelled() {
            for target_id in ready_nodes {
                self.spawn_node(&target_id, resolver, join_set).await?;
            }
        }

        Ok(())
    }

    /// Evaluates downstream nodes after edge updates:
    /// - Nodes with all incoming edges `Deactivated` become `Skipped` and cascade downward.
    /// - Nodes with all incoming edges resolved and >= 1 `Activated` edge are returned as ready.
    async fn propagate_skips_and_find_ready(
        &mut self,
        initial_candidates: Vec<&'a str>,
    ) -> Result<Vec<String>, EngineError> {
        let mut inspect_queue: VecDeque<&'a str> = VecDeque::new();
        let mut queued = HashSet::new();
        for target in initial_candidates {
            if queued.insert(target) {
                inspect_queue.push_back(target);
            }
        }

        let mut ready_nodes = Vec::new();

        while let Some(node_id) = inspect_queue.pop_front() {
            if self.node_statuses.get(node_id).copied() != Some(NodeExecutionStatus::Pending) {
                continue;
            }

            let Some(in_indices) = self.incoming_edges.get(node_id) else {
                continue;
            };

            let any_unresolved = in_indices
                .iter()
                .any(|&idx| self.edge_states[idx] == EdgeState::Unresolved);
            if any_unresolved {
                continue;
            }

            let any_activated = in_indices
                .iter()
                .any(|&idx| self.edge_states[idx] == EdgeState::Activated);

            if any_activated {
                ready_nodes.push(node_id.to_string());
                continue;
            }

            // Every incoming edge was deactivated -> mark node Skipped and cascade downstream.
            self.node_statuses
                .insert(node_id.to_string(), NodeExecutionStatus::Skipped);
            self.emit(
                ExecutionEventType::NodeSkipped,
                Some(node_id.to_string()),
                json!({ "reason": "all incoming branches deactivated" }),
            )
            .await?;

            if let Some(out_indices) = self.outgoing_edges.get(node_id) {
                for &out_idx in out_indices {
                    self.edge_states[out_idx] = EdgeState::Deactivated;
                    let next_target = self.workflow.edges[out_idx].target_node_id.as_str();
                    if queued.insert(next_target) {
                        inspect_queue.push_back(next_target);
                    }
                }
            }
        }

        Ok(ready_nodes)
    }

    async fn spawn_node(
        &mut self,
        node_id: &str,
        resolver: &dyn NodeResolver,
        join_set: &mut JoinSet<NodeTaskResult>,
    ) -> Result<(), EngineError> {
        let Some(&node) = self.nodes_by_id.get(node_id) else {
            return Ok(());
        };

        let Some(executor) = resolver.get(&node.node_type) else {
            return Err(EngineError::ExecutorNotFound(node.node_type.clone()));
        };

        let input = self.build_node_input(node_id);
        self.node_statuses
            .insert(node.id.clone(), NodeExecutionStatus::Running);

        self.emit(
            ExecutionEventType::NodeStarted,
            Some(node.id.clone()),
            json!({
                "node_type": node.node_type,
                "input": input.data,
                "started_at": Utc::now().to_rfc3339(),
            }),
        )
        .await?;

        let ctx = NodeContext {
            execution_id: self.execution_id,
            node_id: node.id.clone(),
            config: node.config.clone(),
            cancel_token: self.active_cancel.child_token(),
        };
        let owned_node_id = node.id.clone();

        join_set.spawn(async move {
            let res = executor.execute(ctx, input).await;
            (owned_node_id, res)
        });

        Ok(())
    }

    fn build_node_input(&self, node_id: &str) -> NodeInput {
        let active_parents: Vec<&WorkflowEdge> = self
            .incoming_edges
            .get(node_id)
            .into_iter()
            .flatten()
            .filter_map(|&idx| {
                (self.edge_states[idx] == EdgeState::Activated).then_some(&self.workflow.edges[idx])
            })
            .collect();

        let data = match active_parents.as_slice() {
            [] => self.trigger_payload.clone(),
            [single] => self
                .outputs
                .get(&single.source_node_id)
                .cloned()
                .unwrap_or(Value::Null),
            many => {
                let mut merged = Map::new();
                for edge in many {
                    if let Some(val) = self.outputs.get(&edge.source_node_id) {
                        merged.insert(edge.source_node_id.clone(), val.clone());
                    }
                }
                Value::Object(merged)
            }
        };

        NodeInput {
            data,
            upstream_outputs: self.outputs.clone(),
        }
    }

    async fn drain_inflight_tasks(
        &mut self,
        join_set: &mut JoinSet<NodeTaskResult>,
    ) -> Result<(), EngineError> {
        let drain_result = tokio::time::timeout(CANCEL_GRACE_PERIOD, async {
            while let Some(join_res) = join_set.join_next().await {
                match join_res {
                    Ok((node_id, Err(NodeError::Cancelled))) => {
                        self.mark_node_cancelled(&node_id).await?;
                    }
                    Ok((node_id, Ok(output))) => {
                        // A sibling task finished right before observing cancellation.
                        self.node_statuses
                            .insert(node_id.clone(), NodeExecutionStatus::Completed);
                        self.outputs.insert(node_id.clone(), output.data.clone());
                        self.emit(
                            ExecutionEventType::NodeCompleted,
                            Some(node_id),
                            json!({
                                "output": output.data,
                                "active_port": output.active_port,
                                "finished_at": Utc::now().to_rfc3339(),
                            }),
                        )
                        .await?;
                    }
                    Ok((node_id, Err(err))) => {
                        let msg = err.to_string();
                        self.node_statuses
                            .insert(node_id.clone(), NodeExecutionStatus::Failed);
                        self.emit(
                            ExecutionEventType::NodeFailed,
                            Some(node_id),
                            json!({
                                "error": msg,
                                "finished_at": Utc::now().to_rfc3339(),
                            }),
                        )
                        .await?;
                    }
                    Err(join_err) => {
                        if !join_err.is_cancelled() {
                            warn!(error = %join_err, "task panicked during cancellation drain");
                        }
                    }
                }
            }
            Ok::<(), EngineError>(())
        })
        .await;

        match drain_result {
            Ok(inner) => inner?,
            Err(_) => {
                warn!(
                    execution_id = %self.execution_id,
                    "grace period elapsed while cancelling nodes; aborting remaining tasks"
                );
                join_set.abort_all();
                while let Some(res) = join_set.join_next().await {
                    let _ = res;
                }
            }
        }

        Ok(())
    }

    async fn cancel_remaining_nodes(&mut self) -> Result<(), EngineError> {
        // Iterate in workflow order so emitted cancellation events are deterministic.
        let remaining: Vec<String> = self
            .workflow
            .nodes
            .iter()
            .filter(|n| {
                self.node_statuses
                    .get(&n.id)
                    .is_some_and(|s| !s.is_terminal())
            })
            .map(|n| n.id.clone())
            .collect();

        for node_id in remaining {
            self.mark_node_cancelled(&node_id).await?;
        }

        Ok(())
    }

    async fn mark_node_cancelled(&mut self, node_id: &str) -> Result<(), EngineError> {
        self.node_statuses
            .insert(node_id.to_string(), NodeExecutionStatus::Cancelled);
        self.emit(
            ExecutionEventType::NodeCancelled,
            Some(node_id.to_string()),
            json!({ "finished_at": Utc::now().to_rfc3339() }),
        )
        .await
    }

    async fn finish_cancelled(&mut self) -> Result<ExecutionSummary, EngineError> {
        self.emit(
            ExecutionEventType::ExecutionCancelled,
            None,
            json!({ "finished_at": Utc::now().to_rfc3339() }),
        )
        .await?;

        Ok(self.build_summary(ExecutionStatus::Cancelled, None))
    }

    fn build_summary(
        &self,
        status: ExecutionStatus,
        error_message: Option<String>,
    ) -> ExecutionSummary {
        ExecutionSummary {
            execution_id: self.execution_id,
            workflow_id: self.workflow.id,
            status,
            node_statuses: self.node_statuses.clone(),
            outputs: self.outputs.clone(),
            error_message,
        }
    }
}
