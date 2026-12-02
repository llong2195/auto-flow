//! Structural DAG validation for [`Workflow`] definitions.

use std::collections::{HashMap, HashSet, VecDeque};

use crate::error::{ValidationError, ValidationErrorCode, ValidationIssue};
use crate::model::{MANUAL_TRIGGER_TYPE, Workflow, WorkflowEdge, WorkflowNode};
use crate::node::NodeResolver;

/// Validates the graph structure of a [`Workflow`] without requiring a [`NodeResolver`].
///
/// Checks performed:
/// 1. Workflow must contain at least one node.
/// 2. Node IDs and edge IDs must be non-empty and unique.
/// 3. Edges must reference existing distinct nodes (no self-loops or dangling endpoints).
/// 4. Workflow must contain at least one `manual_trigger` node with zero incoming edges.
/// 5. All non-trigger root nodes (`in_degree == 0`) are flagged as orphan roots.
/// 6. Graph must be acyclic (verified with Kahn's algorithm).
pub fn validate_workflow_structure(workflow: &Workflow) -> Result<(), ValidationError> {
    let mut issues = Vec::new();
    let (node_map, valid_edges) = validate_structure_into(workflow, &mut issues);
    let _ = (node_map, valid_edges);

    if issues.is_empty() {
        Ok(())
    } else {
        Err(ValidationError::new(issues))
    }
}

/// Validates both the DAG structure of a [`Workflow`] and every node's type, configuration,
/// and outgoing edge handles against the provided [`NodeResolver`].
pub fn validate_workflow_with_resolver(
    workflow: &Workflow,
    resolver: &dyn NodeResolver,
) -> Result<(), ValidationError> {
    let mut issues = Vec::new();
    let (node_map, valid_edges) = validate_structure_into(workflow, &mut issues);

    validate_nodes_and_handles(&node_map, &valid_edges, resolver, &mut issues);

    if issues.is_empty() {
        Ok(())
    } else {
        Err(ValidationError::new(issues))
    }
}

fn validate_structure_into<'a>(
    workflow: &'a Workflow,
    issues: &mut Vec<ValidationIssue>,
) -> (HashMap<&'a str, &'a WorkflowNode>, Vec<&'a WorkflowEdge>) {
    if workflow.nodes.is_empty() {
        issues.push(ValidationIssue::new(
            ValidationErrorCode::EmptyWorkflow,
            None::<String>,
            "workflow must contain at least one node",
        ));
        return (HashMap::new(), Vec::new());
    }

    let node_map = collect_unique_nodes(&workflow.nodes, issues);
    let valid_edges = collect_valid_edges(&workflow.edges, &node_map, issues);

    check_trigger_and_dag(&node_map, &valid_edges, issues);
    (node_map, valid_edges)
}

fn validate_nodes_and_handles(
    node_map: &HashMap<&str, &WorkflowNode>,
    valid_edges: &[&WorkflowEdge],
    resolver: &dyn NodeResolver,
    issues: &mut Vec<ValidationIssue>,
) {
    // Cache resolved metadata per node_type to avoid repeated allocations while checking edges.
    let mut ports_by_node: HashMap<&str, Vec<String>> = HashMap::with_capacity(node_map.len());

    for (&id, &node) in node_map {
        let Some(executor) = resolver.get(&node.node_type) else {
            issues.push(ValidationIssue::new(
                ValidationErrorCode::UnknownNodeType,
                Some(id),
                format!("unknown node type '{}'", node.node_type),
            ));
            continue;
        };

        if let Err(err) = executor.validate_config(&node.config) {
            issues.push(ValidationIssue::new(
                ValidationErrorCode::InvalidNodeConfig,
                Some(id),
                err.to_string(),
            ));
        }

        ports_by_node.insert(id, executor.metadata().output_ports);
    }

    for edge in valid_edges {
        if let Some(ports) = ports_by_node.get(edge.source_node_id.as_str())
            && !ports.iter().any(|p| p == &edge.source_handle)
        {
            issues.push(ValidationIssue::new(
                ValidationErrorCode::InvalidSourceHandle,
                Some(edge.source_node_id.as_str()),
                format!(
                    "edge '{}' uses invalid source_handle '{}' for node '{}' (allowed: {})",
                    edge.id,
                    edge.source_handle,
                    edge.source_node_id,
                    ports.join(", ")
                ),
            ));
        }
    }
}

fn collect_unique_nodes<'a>(
    nodes: &'a [WorkflowNode],
    issues: &mut Vec<ValidationIssue>,
) -> HashMap<&'a str, &'a WorkflowNode> {
    let mut node_map = HashMap::with_capacity(nodes.len());

    for node in nodes {
        let id = node.id.as_str();
        if id.trim().is_empty() {
            issues.push(ValidationIssue::new(
                ValidationErrorCode::EmptyNodeId,
                None::<String>,
                "node id must not be empty",
            ));
            continue;
        }

        if node_map.insert(id, node).is_some() {
            issues.push(ValidationIssue::new(
                ValidationErrorCode::DuplicateNodeId,
                Some(id),
                format!("duplicate node id '{id}'"),
            ));
        }
    }

    node_map
}

fn collect_valid_edges<'a>(
    edges: &'a [WorkflowEdge],
    node_map: &HashMap<&'a str, &'a WorkflowNode>,
    issues: &mut Vec<ValidationIssue>,
) -> Vec<&'a WorkflowEdge> {
    let mut seen_edge_ids = HashSet::with_capacity(edges.len());
    let mut valid_edges = Vec::with_capacity(edges.len());

    for edge in edges {
        let edge_id = edge.id.as_str();
        if edge_id.trim().is_empty() {
            issues.push(ValidationIssue::new(
                ValidationErrorCode::EmptyEdgeId,
                None::<String>,
                "edge id must not be empty",
            ));
        } else if !seen_edge_ids.insert(edge_id) {
            issues.push(ValidationIssue::new(
                ValidationErrorCode::DuplicateEdgeId,
                None::<String>,
                format!("duplicate edge id '{edge_id}'"),
            ));
        }

        let source_exists = node_map.contains_key(edge.source_node_id.as_str());
        let target_exists = node_map.contains_key(edge.target_node_id.as_str());

        if !source_exists || !target_exists {
            issues.push(ValidationIssue::new(
                ValidationErrorCode::UnknownEdgeNode,
                None::<String>,
                format!(
                    "edge '{edge_id}' references unknown node(s): '{}' -> '{}'",
                    edge.source_node_id, edge.target_node_id
                ),
            ));
            continue;
        }

        if edge.source_node_id == edge.target_node_id {
            issues.push(ValidationIssue::new(
                ValidationErrorCode::SelfLoop,
                Some(edge.source_node_id.as_str()),
                format!(
                    "edge '{edge_id}' creates a self-loop on node '{}'",
                    edge.source_node_id
                ),
            ));
            continue;
        }

        valid_edges.push(edge);
    }

    valid_edges
}

fn check_trigger_and_dag<'a>(
    node_map: &HashMap<&'a str, &'a WorkflowNode>,
    valid_edges: &[&'a WorkflowEdge],
    issues: &mut Vec<ValidationIssue>,
) {
    let mut in_degree: HashMap<&'a str, usize> = node_map.keys().map(|&id| (id, 0usize)).collect();
    let mut adjacency: HashMap<&'a str, Vec<&'a str>> = HashMap::new();

    for edge in valid_edges {
        let src = edge.source_node_id.as_str();
        let dst = edge.target_node_id.as_str();
        if let Some(deg) = in_degree.get_mut(dst) {
            *deg += 1;
        }
        adjacency.entry(src).or_default().push(dst);
    }

    // Verify manual_trigger entry points and detect orphan roots.
    let mut trigger_count = 0usize;
    for (&id, &node) in node_map {
        let deg = in_degree.get(id).copied().unwrap_or(0);
        if node.node_type == MANUAL_TRIGGER_TYPE {
            trigger_count += 1;
            if deg > 0 {
                issues.push(ValidationIssue::new(
                    ValidationErrorCode::TriggerHasIncomingEdge,
                    Some(id),
                    format!("manual_trigger node '{id}' must not have incoming edges"),
                ));
            }
        } else if deg == 0 {
            issues.push(ValidationIssue::new(
                ValidationErrorCode::OrphanRootNode,
                Some(id),
                format!("node '{id}' has no incoming edges and is not a manual_trigger"),
            ));
        }
    }

    if trigger_count == 0 {
        issues.push(ValidationIssue::new(
            ValidationErrorCode::MissingTrigger,
            None::<String>,
            "workflow must contain at least one 'manual_trigger' node",
        ));
    }

    // Kahn's algorithm: peel nodes with in_degree == 0 until none remain.
    let mut queue: VecDeque<&'a str> = in_degree
        .iter()
        .filter_map(|(&id, &deg)| (deg == 0).then_some(id))
        .collect();
    let mut visited = 0usize;

    while let Some(node_id) = queue.pop_front() {
        visited += 1;
        if let Some(neighbors) = adjacency.get(node_id) {
            for &next in neighbors {
                if let Some(deg) = in_degree.get_mut(next) {
                    *deg -= 1;
                    if *deg == 0 {
                        queue.push_back(next);
                    }
                }
            }
        }
    }

    if visited < node_map.len() {
        let mut cycle_nodes: Vec<&str> = in_degree
            .into_iter()
            .filter_map(|(id, deg)| (deg > 0).then_some(id))
            .collect();
        cycle_nodes.sort_unstable();

        issues.push(ValidationIssue::new(
            ValidationErrorCode::CycleDetected,
            None::<String>,
            format!(
                "workflow contains a cycle involving node(s): {}",
                cycle_nodes.join(", ")
            ),
        ));
    }
}

#[cfg(test)]
mod tests {
    use serde_json::json;

    use super::*;

    fn node(id: &str, node_type: &str) -> WorkflowNode {
        WorkflowNode::new(id, node_type, id, json!({}))
    }

    fn workflow(nodes: Vec<WorkflowNode>, edges: Vec<WorkflowEdge>) -> Workflow {
        Workflow::new("Test", "", nodes, edges)
    }

    fn has_code(err: &ValidationError, code: ValidationErrorCode) -> bool {
        err.issues.iter().any(|issue| issue.code == code)
    }

    #[test]
    fn valid_linear_workflow_passes() {
        let wf = workflow(
            vec![
                node("t1", MANUAL_TRIGGER_TYPE),
                node("n1", "http_request"),
                node("n2", "log"),
            ],
            vec![
                WorkflowEdge::new("e1", "t1", "n1"),
                WorkflowEdge::new("e2", "n1", "n2"),
            ],
        );

        assert!(validate_workflow_structure(&wf).is_ok());
    }

    #[test]
    fn valid_diamond_dag_passes() {
        let wf = workflow(
            vec![
                node("t1", MANUAL_TRIGGER_TYPE),
                node("c1", "condition"),
                node("a", "delay"),
                node("b", "http_request"),
                node("m", "log"),
            ],
            vec![
                WorkflowEdge::new("e1", "t1", "c1"),
                WorkflowEdge::new("e2", "c1", "a").with_source_handle("true"),
                WorkflowEdge::new("e3", "c1", "b").with_source_handle("false"),
                WorkflowEdge::new("e4", "a", "m"),
                WorkflowEdge::new("e5", "b", "m"),
            ],
        );

        assert!(validate_workflow_structure(&wf).is_ok());
    }

    #[test]
    fn empty_workflow_fails() {
        let wf = workflow(vec![], vec![]);
        let err = validate_workflow_structure(&wf).unwrap_err();
        assert!(has_code(&err, ValidationErrorCode::EmptyWorkflow));
    }

    #[test]
    fn duplicate_node_and_edge_ids_fail() {
        let wf = workflow(
            vec![
                node("t1", MANUAL_TRIGGER_TYPE),
                node("n1", "log"),
                node("n1", "delay"),
            ],
            vec![
                WorkflowEdge::new("e1", "t1", "n1"),
                WorkflowEdge::new("e1", "t1", "n1"),
            ],
        );

        let err = validate_workflow_structure(&wf).unwrap_err();
        assert!(has_code(&err, ValidationErrorCode::DuplicateNodeId));
        assert!(has_code(&err, ValidationErrorCode::DuplicateEdgeId));
    }

    #[test]
    fn self_loop_fails() {
        let wf = workflow(
            vec![node("t1", MANUAL_TRIGGER_TYPE), node("n1", "log")],
            vec![
                WorkflowEdge::new("e1", "t1", "n1"),
                WorkflowEdge::new("e2", "n1", "n1"),
            ],
        );

        let err = validate_workflow_structure(&wf).unwrap_err();
        assert!(has_code(&err, ValidationErrorCode::SelfLoop));
    }

    #[test]
    fn cycle_detected_for_two_and_three_nodes() {
        let two_node_cycle = workflow(
            vec![
                node("t1", MANUAL_TRIGGER_TYPE),
                node("a", "delay"),
                node("b", "log"),
            ],
            vec![
                WorkflowEdge::new("e1", "t1", "a"),
                WorkflowEdge::new("e2", "a", "b"),
                WorkflowEdge::new("e3", "b", "a"),
            ],
        );
        let err2 = validate_workflow_structure(&two_node_cycle).unwrap_err();
        assert!(has_code(&err2, ValidationErrorCode::CycleDetected));

        let three_node_cycle = workflow(
            vec![
                node("t1", MANUAL_TRIGGER_TYPE),
                node("a", "delay"),
                node("b", "http_request"),
                node("c", "log"),
            ],
            vec![
                WorkflowEdge::new("e1", "t1", "a"),
                WorkflowEdge::new("e2", "a", "b"),
                WorkflowEdge::new("e3", "b", "c"),
                WorkflowEdge::new("e4", "c", "a"),
            ],
        );
        let err3 = validate_workflow_structure(&three_node_cycle).unwrap_err();
        assert!(has_code(&err3, ValidationErrorCode::CycleDetected));
    }

    #[test]
    fn unknown_edge_endpoint_fails() {
        let wf = workflow(
            vec![node("t1", MANUAL_TRIGGER_TYPE)],
            vec![WorkflowEdge::new("e1", "t1", "missing")],
        );

        let err = validate_workflow_structure(&wf).unwrap_err();
        assert!(has_code(&err, ValidationErrorCode::UnknownEdgeNode));
    }

    #[test]
    fn missing_trigger_and_orphan_root_fail() {
        let wf = workflow(
            vec![node("a", "http_request"), node("b", "log")],
            vec![WorkflowEdge::new("e1", "a", "b")],
        );

        let err = validate_workflow_structure(&wf).unwrap_err();
        assert!(has_code(&err, ValidationErrorCode::MissingTrigger));
        assert!(has_code(&err, ValidationErrorCode::OrphanRootNode));
    }

    #[test]
    fn trigger_with_incoming_edge_fails() {
        let wf = workflow(
            vec![node("a", "log"), node("t1", MANUAL_TRIGGER_TYPE)],
            vec![WorkflowEdge::new("e1", "a", "t1")],
        );

        let err = validate_workflow_structure(&wf).unwrap_err();
        assert!(has_code(&err, ValidationErrorCode::TriggerHasIncomingEdge));
        assert!(has_code(&err, ValidationErrorCode::OrphanRootNode));
    }

    mod resolver_tests {
        use std::sync::Arc;

        use async_trait::async_trait;
        use serde_json::Value;

        use super::*;
        use crate::node::{
            NodeContext, NodeError, NodeExecutor, NodeInput, NodeMetadata, NodeOutput,
        };

        struct StubExecutor {
            node_type: &'static str,
            ports: Vec<&'static str>,
            require_message: bool,
        }

        #[async_trait]
        impl NodeExecutor for StubExecutor {
            fn metadata(&self) -> NodeMetadata {
                NodeMetadata {
                    node_type: self.node_type.to_string(),
                    display_name: self.node_type.to_string(),
                    description: String::new(),
                    category: "test".to_string(),
                    output_ports: self.ports.iter().map(|p| (*p).to_string()).collect(),
                    config_schema: json!({}),
                }
            }

            fn validate_config(&self, config: &Value) -> Result<(), NodeError> {
                if self.require_message
                    && config
                        .get("message")
                        .and_then(Value::as_str)
                        .unwrap_or("")
                        .is_empty()
                {
                    return Err(NodeError::InvalidConfig("missing message".to_string()));
                }
                Ok(())
            }

            async fn execute(
                &self,
                _ctx: NodeContext,
                input: NodeInput,
            ) -> Result<NodeOutput, NodeError> {
                Ok(NodeOutput::default_port(input.data))
            }
        }

        struct StubResolver;

        impl NodeResolver for StubResolver {
            fn get(&self, node_type: &str) -> Option<Arc<dyn NodeExecutor>> {
                match node_type {
                    "manual_trigger" => Some(Arc::new(StubExecutor {
                        node_type: "manual_trigger",
                        ports: vec!["default"],
                        require_message: false,
                    })),
                    "condition" => Some(Arc::new(StubExecutor {
                        node_type: "condition",
                        ports: vec!["true", "false"],
                        require_message: false,
                    })),
                    "log" => Some(Arc::new(StubExecutor {
                        node_type: "log",
                        ports: vec!["default"],
                        require_message: true,
                    })),
                    _ => None,
                }
            }

            fn list_metadata(&self) -> Vec<NodeMetadata> {
                Vec::new()
            }
        }

        #[test]
        fn resolver_validation_accepts_valid_workflow() {
            let wf = workflow(
                vec![
                    node("t1", "manual_trigger"),
                    node("c1", "condition"),
                    WorkflowNode::new("l1", "log", "Log", json!({ "message": "ok" })),
                ],
                vec![
                    WorkflowEdge::new("e1", "t1", "c1"),
                    WorkflowEdge::new("e2", "c1", "l1").with_source_handle("true"),
                ],
            );

            assert!(validate_workflow_with_resolver(&wf, &StubResolver).is_ok());
        }

        #[test]
        fn resolver_validation_reports_unknown_type_invalid_config_and_bad_handle() {
            let wf = workflow(
                vec![
                    node("t1", "manual_trigger"),
                    node("c1", "condition"),
                    node("l1", "log"), // missing message
                    node("x1", "nonexistent"),
                ],
                vec![
                    WorkflowEdge::new("e1", "t1", "c1"),
                    WorkflowEdge::new("e2", "c1", "l1").with_source_handle("maybe"),
                    WorkflowEdge::new("e3", "c1", "x1").with_source_handle("false"),
                ],
            );

            let err = validate_workflow_with_resolver(&wf, &StubResolver).unwrap_err();
            assert!(has_code(&err, ValidationErrorCode::UnknownNodeType));
            assert!(has_code(&err, ValidationErrorCode::InvalidNodeConfig));
            assert!(has_code(&err, ValidationErrorCode::InvalidSourceHandle));
        }
    }
}
