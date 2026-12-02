//! Execution trigger, history, detail, and cancellation route handlers.

use autoflow_core::{Execution, ExecutionStatus, NodeExecution, validate_workflow_with_resolver};
use axum::Json;
use axum::body::Bytes;
use axum::extract::{Path, Query, State};
use axum::http::StatusCode;
use chrono::{DateTime, Utc};
use serde::{Deserialize, Serialize};
use serde_json::Value;
use uuid::Uuid;

use crate::error::ApiError;
use crate::runner;
use crate::state::AppState;

#[derive(Debug, Default, Deserialize)]
pub struct ExecuteWorkflowRequest {
    #[serde(default)]
    pub payload: Option<Value>,
}

#[derive(Debug, Serialize)]
pub struct ExecuteWorkflowResponse {
    pub execution_id: Uuid,
    pub workflow_id: Uuid,
    pub status: ExecutionStatus,
    pub created_at: DateTime<Utc>,
}

#[derive(Debug, Deserialize)]
pub struct ListExecutionsQuery {
    pub limit: Option<i64>,
    pub offset: Option<i64>,
}

#[derive(Debug, Serialize)]
pub struct ListExecutionsResponse {
    pub executions: Vec<Execution>,
}

#[derive(Debug, Serialize)]
pub struct ExecutionDetailResponse {
    pub id: Uuid,
    pub workflow_id: Uuid,
    pub status: ExecutionStatus,
    pub trigger_payload: Option<Value>,
    pub error_message: Option<String>,
    pub started_at: Option<DateTime<Utc>>,
    pub finished_at: Option<DateTime<Utc>>,
    pub created_at: DateTime<Utc>,
    pub node_executions: Vec<NodeExecution>,
}

#[derive(Debug, Serialize)]
pub struct CancelExecutionResponse {
    pub execution_id: Uuid,
    pub status: &'static str,
}

/// `POST /api/workflows/{id}/execute`
pub async fn execute_workflow(
    State(state): State<AppState>,
    Path(id): Path<Uuid>,
    body: Bytes,
) -> Result<(StatusCode, Json<ExecuteWorkflowResponse>), ApiError> {
    let req: ExecuteWorkflowRequest = if body.iter().all(|b| b.is_ascii_whitespace()) {
        ExecuteWorkflowRequest::default()
    } else {
        serde_json::from_slice(&body)
            .map_err(|e| ApiError::BadRequest(format!("invalid JSON body: {e}")))?
    };

    let Some(workflow) = state.storage.workflows().get_by_id(id).await? else {
        return Err(ApiError::NotFound(format!("workflow not found: {id}")));
    };

    validate_workflow_with_resolver(&workflow, state.registry.as_ref())?;

    let execution = runner::spawn_execution(&state, workflow, req.payload).await?;

    Ok((
        StatusCode::ACCEPTED,
        Json(ExecuteWorkflowResponse {
            execution_id: execution.id,
            workflow_id: execution.workflow_id,
            status: execution.status,
            created_at: execution.created_at,
        }),
    ))
}

/// `GET /api/workflows/{id}/executions`
pub async fn list_workflow_executions(
    State(state): State<AppState>,
    Path(id): Path<Uuid>,
    Query(query): Query<ListExecutionsQuery>,
) -> Result<Json<ListExecutionsResponse>, ApiError> {
    if state.storage.workflows().get_by_id(id).await?.is_none() {
        return Err(ApiError::NotFound(format!("workflow not found: {id}")));
    }

    let limit = query.limit.unwrap_or(20).clamp(1, 100);
    let offset = query.offset.unwrap_or(0).max(0);
    let executions = state
        .storage
        .executions()
        .list_by_workflow(id, limit, offset)
        .await?;

    Ok(Json(ListExecutionsResponse { executions }))
}

/// `GET /api/executions/{id}`
pub async fn get_execution_detail(
    State(state): State<AppState>,
    Path(id): Path<Uuid>,
) -> Result<Json<ExecutionDetailResponse>, ApiError> {
    let Some(detail) = state.storage.executions().get_detail(id).await? else {
        return Err(ApiError::NotFound(format!("execution not found: {id}")));
    };

    let exec = detail.execution;
    Ok(Json(ExecutionDetailResponse {
        id: exec.id,
        workflow_id: exec.workflow_id,
        status: exec.status,
        trigger_payload: exec.trigger_payload,
        error_message: exec.error_message,
        started_at: exec.started_at,
        finished_at: exec.finished_at,
        created_at: exec.created_at,
        node_executions: detail.node_executions,
    }))
}

/// `POST /api/executions/{id}/cancel`
pub async fn cancel_execution(
    State(state): State<AppState>,
    Path(id): Path<Uuid>,
) -> Result<(StatusCode, Json<CancelExecutionResponse>), ApiError> {
    let Some(exec) = state.storage.executions().get_execution(id).await? else {
        return Err(ApiError::NotFound(format!("execution not found: {id}")));
    };

    if exec.status.is_terminal() {
        return Err(ApiError::Conflict(format!(
            "execution '{id}' already finished with status '{}'",
            exec.status
        )));
    }

    let Some(token) = state.cancel_token(id) else {
        return Err(ApiError::Conflict(format!(
            "execution '{id}' is no longer active"
        )));
    };

    token.cancel();

    Ok((
        StatusCode::ACCEPTED,
        Json(CancelExecutionResponse {
            execution_id: id,
            status: "cancelling",
        }),
    ))
}
