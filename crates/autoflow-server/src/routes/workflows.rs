//! Workflow CRUD and validation route handlers.

use std::collections::HashSet;

use autoflow_core::{
    ValidationError, ValidationErrorCode, ValidationIssue, Workflow, WorkflowEdge, WorkflowNode,
    validate_workflow_with_resolver,
};
use autoflow_storage::WorkflowSummary;
use axum::Json;
use axum::extract::{Path, State};
use axum::http::StatusCode;
use chrono::Utc;
use serde::{Deserialize, Serialize};
use uuid::Uuid;

use crate::error::ApiError;
use crate::state::AppState;

#[derive(Debug, Deserialize)]
pub struct UpsertWorkflowRequest {
    pub name: String,
    #[serde(default)]
    pub description: String,
    #[serde(default)]
    pub nodes: Vec<WorkflowNode>,
    #[serde(default)]
    pub edges: Vec<WorkflowEdge>,
}

#[derive(Debug, Serialize)]
pub struct ListWorkflowsResponse {
    pub workflows: Vec<WorkflowSummary>,
}

#[derive(Debug, Serialize)]
pub struct ValidateWorkflowResponse {
    pub valid: bool,
    pub errors: Vec<ValidationIssue>,
}

/// `POST /api/workflows`
pub async fn create_workflow(
    State(state): State<AppState>,
    Json(req): Json<UpsertWorkflowRequest>,
) -> Result<(StatusCode, Json<Workflow>), ApiError> {
    validate_upsert_payload(&req)?;

    let workflow = Workflow::new(req.name.trim(), req.description, req.nodes, req.edges);
    let created = state.storage.workflows().create(&workflow).await?;
    Ok((StatusCode::CREATED, Json(created)))
}

/// `GET /api/workflows`
pub async fn list_workflows(
    State(state): State<AppState>,
) -> Result<Json<ListWorkflowsResponse>, ApiError> {
    let workflows = state.storage.workflows().list().await?;
    Ok(Json(ListWorkflowsResponse { workflows }))
}

/// `GET /api/workflows/{id}`
pub async fn get_workflow(
    State(state): State<AppState>,
    Path(id): Path<Uuid>,
) -> Result<Json<Workflow>, ApiError> {
    let Some(wf) = state.storage.workflows().get_by_id(id).await? else {
        return Err(ApiError::NotFound(format!("workflow not found: {id}")));
    };
    Ok(Json(wf))
}

/// `PUT /api/workflows/{id}`
pub async fn update_workflow(
    State(state): State<AppState>,
    Path(id): Path<Uuid>,
    Json(req): Json<UpsertWorkflowRequest>,
) -> Result<Json<Workflow>, ApiError> {
    validate_upsert_payload(&req)?;

    let now = Utc::now();
    let workflow = Workflow {
        id,
        name: req.name.trim().to_string(),
        description: req.description,
        nodes: req.nodes,
        edges: req.edges,
        created_at: now,
        updated_at: now,
    };

    let updated = state.storage.workflows().update(&workflow).await?;
    Ok(Json(updated))
}

/// `DELETE /api/workflows/{id}`
pub async fn delete_workflow(
    State(state): State<AppState>,
    Path(id): Path<Uuid>,
) -> Result<StatusCode, ApiError> {
    state.storage.workflows().delete(id).await?;
    Ok(StatusCode::NO_CONTENT)
}

/// `POST /api/workflows/{id}/validate`
pub async fn validate_workflow(
    State(state): State<AppState>,
    Path(id): Path<Uuid>,
) -> Result<Json<ValidateWorkflowResponse>, ApiError> {
    let Some(wf) = state.storage.workflows().get_by_id(id).await? else {
        return Err(ApiError::NotFound(format!("workflow not found: {id}")));
    };

    let response = match validate_workflow_with_resolver(&wf, state.registry.as_ref()) {
        Ok(()) => ValidateWorkflowResponse {
            valid: true,
            errors: Vec::new(),
        },
        Err(err) => ValidateWorkflowResponse {
            valid: false,
            errors: err.issues,
        },
    };

    Ok(Json(response))
}

/// Validates basic structural integrity on save so drafts can still be persisted
/// before adding triggers/configs, while preventing broken foreign keys or duplicate IDs.
fn validate_upsert_payload(req: &UpsertWorkflowRequest) -> Result<(), ApiError> {
    if req.name.trim().is_empty() {
        return Err(ApiError::BadRequest(
            "workflow 'name' must not be empty".to_string(),
        ));
    }

    let mut issues = Vec::new();
    let mut node_ids = HashSet::with_capacity(req.nodes.len());

    for node in &req.nodes {
        if node.id.trim().is_empty() {
            issues.push(ValidationIssue::new(
                ValidationErrorCode::EmptyNodeId,
                None::<String>,
                "node id must not be empty",
            ));
        } else if !node_ids.insert(node.id.as_str()) {
            issues.push(ValidationIssue::new(
                ValidationErrorCode::DuplicateNodeId,
                Some(node.id.as_str()),
                format!("duplicate node id '{}'", node.id),
            ));
        }
    }

    let mut edge_ids = HashSet::with_capacity(req.edges.len());
    for edge in &req.edges {
        if edge.id.trim().is_empty() {
            issues.push(ValidationIssue::new(
                ValidationErrorCode::EmptyEdgeId,
                None::<String>,
                "edge id must not be empty",
            ));
        } else if !edge_ids.insert(edge.id.as_str()) {
            issues.push(ValidationIssue::new(
                ValidationErrorCode::DuplicateEdgeId,
                None::<String>,
                format!("duplicate edge id '{}'", edge.id),
            ));
        }

        if !node_ids.contains(edge.source_node_id.as_str())
            || !node_ids.contains(edge.target_node_id.as_str())
        {
            issues.push(ValidationIssue::new(
                ValidationErrorCode::UnknownEdgeNode,
                None::<String>,
                format!(
                    "edge '{}' references unknown node(s): '{}' -> '{}'",
                    edge.id, edge.source_node_id, edge.target_node_id
                ),
            ));
        } else if edge.source_node_id == edge.target_node_id {
            issues.push(ValidationIssue::new(
                ValidationErrorCode::SelfLoop,
                Some(edge.source_node_id.as_str()),
                format!(
                    "edge '{}' creates a self-loop on node '{}'",
                    edge.id, edge.source_node_id
                ),
            ));
        }
    }

    if issues.is_empty() {
        Ok(())
    } else {
        Err(ApiError::Validation(ValidationError::new(issues)))
    }
}
