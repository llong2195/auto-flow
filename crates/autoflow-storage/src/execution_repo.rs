//! Repository for persisting [`Execution`], [`NodeExecution`], and [`ExecutionEvent`] logs.

use autoflow_core::{
    Execution, ExecutionEvent, ExecutionEventType, ExecutionStatus, NodeExecution,
    NodeExecutionStatus, Workflow,
};
use chrono::Utc;
use serde::{Deserialize, Serialize};
use serde_json::Value;
use sqlx::{FromRow, Sqlite, SqlitePool, Transaction};
use uuid::Uuid;

use crate::error::StorageError;
use crate::{parse_datetime, parse_optional_datetime, parse_optional_json, parse_uuid};

/// Combined execution metadata and per-node records returned by `GET /api/executions/{id}`.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct ExecutionDetail {
    pub execution: Execution,
    pub node_executions: Vec<NodeExecution>,
}

#[derive(FromRow)]
struct ExecutionRow {
    id: String,
    workflow_id: String,
    status: String,
    trigger_payload_json: Option<String>,
    error_message: Option<String>,
    started_at: Option<String>,
    finished_at: Option<String>,
    created_at: String,
}

#[derive(FromRow)]
struct NodeExecutionRow {
    id: String,
    execution_id: String,
    node_id: String,
    node_type: String,
    node_label: String,
    status: String,
    input_json: Option<String>,
    output_json: Option<String>,
    error_message: Option<String>,
    started_at: Option<String>,
    finished_at: Option<String>,
}

#[derive(FromRow)]
struct ExecutionEventRow {
    execution_id: String,
    event_seq: i64,
    event_type: String,
    node_id: Option<String>,
    payload_json: String,
    created_at: String,
}

/// SQLite-backed repository for execution history, state transitions, and event logs.
#[derive(Clone)]
pub struct ExecutionRepository {
    pool: SqlitePool,
}

impl ExecutionRepository {
    pub(crate) fn new(pool: SqlitePool) -> Self {
        Self { pool }
    }

    /// Creates a `pending` [`Execution`] and initial `pending` [`NodeExecution`] snapshots.
    pub async fn create_pending(
        &self,
        workflow: &Workflow,
        execution: &Execution,
    ) -> Result<(), StorageError> {
        let mut tx = self.pool.begin().await?;

        let trigger_payload_json = execution
            .trigger_payload
            .as_ref()
            .map(serde_json::to_string)
            .transpose()?;

        sqlx::query(
            "INSERT INTO executions (id, workflow_id, status, trigger_payload_json, error_message, started_at, finished_at, created_at)
             VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
        )
        .bind(execution.id.to_string())
        .bind(execution.workflow_id.to_string())
        .bind(execution.status.as_str())
        .bind(trigger_payload_json)
        .bind(&execution.error_message)
        .bind(execution.started_at.map(|dt| dt.to_rfc3339()))
        .bind(execution.finished_at.map(|dt| dt.to_rfc3339()))
        .bind(execution.created_at.to_rfc3339())
        .execute(&mut *tx)
        .await?;

        for node in &workflow.nodes {
            let node_exec = NodeExecution::from_workflow_node(execution.id, node);
            sqlx::query(
                "INSERT INTO node_executions (id, execution_id, node_id, node_type, node_label, status)
                 VALUES (?, ?, ?, ?, ?, ?)",
            )
            .bind(node_exec.id.to_string())
            .bind(node_exec.execution_id.to_string())
            .bind(&node_exec.node_id)
            .bind(&node_exec.node_type)
            .bind(&node_exec.node_label)
            .bind(node_exec.status.as_str())
            .execute(&mut *tx)
            .await?;
        }

        tx.commit().await?;
        Ok(())
    }

    /// Appends an [`ExecutionEvent`] and updates `executions` / `node_executions` atomically.
    pub async fn apply_event(&self, event: &ExecutionEvent) -> Result<(), StorageError> {
        let mut tx = self.pool.begin().await?;
        let exec_id = event.execution_id.to_string();
        let payload_json = serde_json::to_string(&event.payload)?;
        let ts = event.created_at.to_rfc3339();
        let seq = i64::try_from(event.event_seq).map_err(|_| {
            StorageError::InvalidStoredData("event_seq exceeds SQLite i64 range".to_string())
        })?;

        sqlx::query(
            "INSERT INTO execution_events (execution_id, event_seq, event_type, node_id, payload_json, created_at)
             VALUES (?, ?, ?, ?, ?, ?)",
        )
        .bind(&exec_id)
        .bind(seq)
        .bind(event.event_type.as_str())
        .bind(&event.node_id)
        .bind(payload_json)
        .bind(&ts)
        .execute(&mut *tx)
        .await?;

        apply_state_projection(&mut tx, event, &exec_id, &ts).await?;
        tx.commit().await?;
        Ok(())
    }

    /// Lists executions for a given workflow ordered newest-first.
    pub async fn list_by_workflow(
        &self,
        workflow_id: Uuid,
        limit: i64,
        offset: i64,
    ) -> Result<Vec<Execution>, StorageError> {
        let rows: Vec<ExecutionRow> = sqlx::query_as(
            "SELECT id, workflow_id, status, trigger_payload_json, error_message, started_at, finished_at, created_at
             FROM executions
             WHERE workflow_id = ?
             ORDER BY created_at DESC
             LIMIT ? OFFSET ?",
        )
        .bind(workflow_id.to_string())
        .bind(limit)
        .bind(offset)
        .fetch_all(&self.pool)
        .await?;

        rows.into_iter().map(row_to_execution).collect()
    }

    /// Fetches an execution record without its node details.
    pub async fn get_execution(
        &self,
        execution_id: Uuid,
    ) -> Result<Option<Execution>, StorageError> {
        let row: Option<ExecutionRow> = sqlx::query_as(
            "SELECT id, workflow_id, status, trigger_payload_json, error_message, started_at, finished_at, created_at
             FROM executions
             WHERE id = ?",
        )
        .bind(execution_id.to_string())
        .fetch_optional(&self.pool)
        .await?;

        row.map(row_to_execution).transpose()
    }

    /// Fetches full execution metadata along with all [`NodeExecution`] records.
    pub async fn get_detail(
        &self,
        execution_id: Uuid,
    ) -> Result<Option<ExecutionDetail>, StorageError> {
        let Some(execution) = self.get_execution(execution_id).await? else {
            return Ok(None);
        };

        let node_rows: Vec<NodeExecutionRow> = sqlx::query_as(
            "SELECT id, execution_id, node_id, node_type, node_label, status, input_json, output_json, error_message, started_at, finished_at
             FROM node_executions
             WHERE execution_id = ?
             ORDER BY rowid ASC",
        )
        .bind(execution_id.to_string())
        .fetch_all(&self.pool)
        .await?;

        let node_executions = node_rows
            .into_iter()
            .map(row_to_node_execution)
            .collect::<Result<Vec<_>, StorageError>>()?;

        Ok(Some(ExecutionDetail {
            execution,
            node_executions,
        }))
    }

    /// Lists persisted [`ExecutionEvent`] items ordered by `event_seq ASC` (used for SSE replay).
    pub async fn list_events(
        &self,
        execution_id: Uuid,
    ) -> Result<Vec<ExecutionEvent>, StorageError> {
        let rows: Vec<ExecutionEventRow> = sqlx::query_as(
            "SELECT execution_id, event_seq, event_type, node_id, payload_json, created_at
             FROM execution_events
             WHERE execution_id = ?
             ORDER BY event_seq ASC",
        )
        .bind(execution_id.to_string())
        .fetch_all(&self.pool)
        .await?;

        rows.into_iter().map(row_to_event).collect()
    }

    /// Marks executions stuck in `pending` or `running` after an ungraceful shutdown as `failed`.
    pub async fn cleanup_stale_executions(&self) -> Result<u64, StorageError> {
        let mut tx = self.pool.begin().await?;
        let now = Utc::now().to_rfc3339();
        let reason = "Execution interrupted due to server restart";

        let res = sqlx::query(
            "UPDATE executions
             SET status = ?, error_message = COALESCE(error_message, ?), finished_at = COALESCE(finished_at, ?)
             WHERE status IN ('pending', 'running')",
        )
        .bind(ExecutionStatus::Failed.as_str())
        .bind(reason)
        .bind(&now)
        .execute(&mut *tx)
        .await?;

        sqlx::query(
            "UPDATE node_executions
             SET status = ?, finished_at = COALESCE(finished_at, ?)
             WHERE status IN ('pending', 'running')
               AND execution_id IN (SELECT id FROM executions WHERE status = ? AND error_message = ?)",
        )
        .bind(NodeExecutionStatus::Cancelled.as_str())
        .bind(&now)
        .bind(ExecutionStatus::Failed.as_str())
        .bind(reason)
        .execute(&mut *tx)
        .await?;

        tx.commit().await?;
        Ok(res.rows_affected())
    }
}

async fn apply_state_projection(
    tx: &mut Transaction<'_, Sqlite>,
    event: &ExecutionEvent,
    exec_id: &str,
    ts: &str,
) -> Result<(), StorageError> {
    match event.event_type {
        ExecutionEventType::ExecutionStarted => {
            sqlx::query("UPDATE executions SET status = ?, started_at = ? WHERE id = ?")
                .bind(ExecutionStatus::Running.as_str())
                .bind(ts)
                .bind(exec_id)
                .execute(&mut **tx)
                .await?;
        }
        ExecutionEventType::ExecutionCompleted => {
            sqlx::query("UPDATE executions SET status = ?, finished_at = ? WHERE id = ?")
                .bind(ExecutionStatus::Completed.as_str())
                .bind(ts)
                .bind(exec_id)
                .execute(&mut **tx)
                .await?;
        }
        ExecutionEventType::ExecutionFailed => {
            let err = event
                .payload
                .get("error")
                .and_then(Value::as_str)
                .unwrap_or("execution failed");
            sqlx::query(
                "UPDATE executions SET status = ?, error_message = ?, finished_at = ? WHERE id = ?",
            )
            .bind(ExecutionStatus::Failed.as_str())
            .bind(err)
            .bind(ts)
            .bind(exec_id)
            .execute(&mut **tx)
            .await?;
        }
        ExecutionEventType::ExecutionCancelled => {
            sqlx::query("UPDATE executions SET status = ?, finished_at = ? WHERE id = ?")
                .bind(ExecutionStatus::Cancelled.as_str())
                .bind(ts)
                .bind(exec_id)
                .execute(&mut **tx)
                .await?;
        }
        ExecutionEventType::NodeStarted => {
            let Some(node_id) = event.node_id.as_deref() else {
                return Ok(());
            };
            let input_json = event
                .payload
                .get("input")
                .map(serde_json::to_string)
                .transpose()?;
            sqlx::query(
                "UPDATE node_executions SET status = ?, input_json = ?, started_at = ?
                 WHERE execution_id = ? AND node_id = ?",
            )
            .bind(NodeExecutionStatus::Running.as_str())
            .bind(input_json)
            .bind(ts)
            .bind(exec_id)
            .bind(node_id)
            .execute(&mut **tx)
            .await?;
        }
        ExecutionEventType::NodeCompleted => {
            let Some(node_id) = event.node_id.as_deref() else {
                return Ok(());
            };
            let output_json = event
                .payload
                .get("output")
                .map(serde_json::to_string)
                .transpose()?;
            sqlx::query(
                "UPDATE node_executions SET status = ?, output_json = ?, finished_at = ?
                 WHERE execution_id = ? AND node_id = ?",
            )
            .bind(NodeExecutionStatus::Completed.as_str())
            .bind(output_json)
            .bind(ts)
            .bind(exec_id)
            .bind(node_id)
            .execute(&mut **tx)
            .await?;
        }
        ExecutionEventType::NodeSkipped => {
            let Some(node_id) = event.node_id.as_deref() else {
                return Ok(());
            };
            sqlx::query(
                "UPDATE node_executions SET status = ?, finished_at = ?
                 WHERE execution_id = ? AND node_id = ?",
            )
            .bind(NodeExecutionStatus::Skipped.as_str())
            .bind(ts)
            .bind(exec_id)
            .bind(node_id)
            .execute(&mut **tx)
            .await?;
        }
        ExecutionEventType::NodeFailed => {
            let Some(node_id) = event.node_id.as_deref() else {
                return Ok(());
            };
            let err = event
                .payload
                .get("error")
                .and_then(Value::as_str)
                .unwrap_or("node execution failed");
            sqlx::query(
                "UPDATE node_executions SET status = ?, error_message = ?, finished_at = ?
                 WHERE execution_id = ? AND node_id = ?",
            )
            .bind(NodeExecutionStatus::Failed.as_str())
            .bind(err)
            .bind(ts)
            .bind(exec_id)
            .bind(node_id)
            .execute(&mut **tx)
            .await?;
        }
        ExecutionEventType::NodeCancelled => {
            let Some(node_id) = event.node_id.as_deref() else {
                return Ok(());
            };
            sqlx::query(
                "UPDATE node_executions SET status = ?, finished_at = ?
                 WHERE execution_id = ? AND node_id = ?",
            )
            .bind(NodeExecutionStatus::Cancelled.as_str())
            .bind(ts)
            .bind(exec_id)
            .bind(node_id)
            .execute(&mut **tx)
            .await?;
        }
    }

    Ok(())
}

fn row_to_execution(row: ExecutionRow) -> Result<Execution, StorageError> {
    let status = row
        .status
        .parse::<ExecutionStatus>()
        .map_err(StorageError::InvalidStoredData)?;

    Ok(Execution {
        id: parse_uuid(&row.id, "executions.id")?,
        workflow_id: parse_uuid(&row.workflow_id, "executions.workflow_id")?,
        status,
        trigger_payload: parse_optional_json(row.trigger_payload_json)?,
        error_message: row.error_message,
        started_at: parse_optional_datetime(row.started_at, "executions.started_at")?,
        finished_at: parse_optional_datetime(row.finished_at, "executions.finished_at")?,
        created_at: parse_datetime(&row.created_at, "executions.created_at")?,
    })
}

fn row_to_node_execution(row: NodeExecutionRow) -> Result<NodeExecution, StorageError> {
    let status = row
        .status
        .parse::<NodeExecutionStatus>()
        .map_err(StorageError::InvalidStoredData)?;

    Ok(NodeExecution {
        id: parse_uuid(&row.id, "node_executions.id")?,
        execution_id: parse_uuid(&row.execution_id, "node_executions.execution_id")?,
        node_id: row.node_id,
        node_type: row.node_type,
        node_label: row.node_label,
        status,
        input: parse_optional_json(row.input_json)?,
        output: parse_optional_json(row.output_json)?,
        error_message: row.error_message,
        started_at: parse_optional_datetime(row.started_at, "node_executions.started_at")?,
        finished_at: parse_optional_datetime(row.finished_at, "node_executions.finished_at")?,
    })
}

fn row_to_event(row: ExecutionEventRow) -> Result<ExecutionEvent, StorageError> {
    let event_type = row
        .event_type
        .parse::<ExecutionEventType>()
        .map_err(StorageError::InvalidStoredData)?;
    let event_seq = u64::try_from(row.event_seq)
        .map_err(|_| StorageError::InvalidStoredData("negative event_seq in DB".to_string()))?;

    Ok(ExecutionEvent {
        execution_id: parse_uuid(&row.execution_id, "execution_events.execution_id")?,
        event_seq,
        event_type,
        node_id: row.node_id,
        payload: serde_json::from_str(&row.payload_json)?,
        created_at: parse_datetime(&row.created_at, "execution_events.created_at")?,
    })
}
