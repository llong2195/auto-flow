//! Repository for persisting and querying [`Workflow`] definitions in SQLite.

use autoflow_core::{Workflow, WorkflowEdge, WorkflowNode};
use chrono::{DateTime, Utc};
use serde::{Deserialize, Serialize};
use sqlx::{FromRow, Sqlite, SqlitePool, Transaction};
use uuid::Uuid;

use crate::error::StorageError;
use crate::{parse_datetime, parse_uuid};

/// Lightweight workflow projection returned by `GET /api/workflows`.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct WorkflowSummary {
    pub id: Uuid,
    pub name: String,
    pub description: String,
    pub node_count: usize,
    pub created_at: DateTime<Utc>,
    pub updated_at: DateTime<Utc>,
}

#[derive(FromRow)]
struct WorkflowRow {
    id: String,
    name: String,
    description: String,
    created_at: String,
    updated_at: String,
}

#[derive(FromRow)]
struct WorkflowSummaryRow {
    id: String,
    name: String,
    description: String,
    node_count: i64,
    created_at: String,
    updated_at: String,
}

#[derive(FromRow)]
struct WorkflowNodeRow {
    id: String,
    node_type: String,
    label: String,
    position_x: f64,
    position_y: f64,
    config_json: String,
}

#[derive(FromRow)]
struct WorkflowEdgeRow {
    id: String,
    source_node_id: String,
    source_handle: String,
    target_node_id: String,
    target_handle: String,
}

/// SQLite-backed CRUD repository for [`Workflow`] graphs.
#[derive(Clone)]
pub struct WorkflowRepository {
    pool: SqlitePool,
}

impl WorkflowRepository {
    pub(crate) fn new(pool: SqlitePool) -> Self {
        Self { pool }
    }

    /// Inserts a new [`Workflow`] along with all its nodes and edges in a single transaction.
    pub async fn create(&self, workflow: &Workflow) -> Result<Workflow, StorageError> {
        let mut tx = self.pool.begin().await?;

        sqlx::query(
            "INSERT INTO workflows (id, name, description, created_at, updated_at)
             VALUES (?, ?, ?, ?, ?)",
        )
        .bind(workflow.id.to_string())
        .bind(&workflow.name)
        .bind(&workflow.description)
        .bind(workflow.created_at.to_rfc3339())
        .bind(workflow.updated_at.to_rfc3339())
        .execute(&mut *tx)
        .await?;

        insert_nodes_and_edges(&mut tx, workflow).await?;
        tx.commit().await?;

        Ok(workflow.clone())
    }

    /// Lists all workflows ordered by `updated_at DESC`.
    pub async fn list(&self) -> Result<Vec<WorkflowSummary>, StorageError> {
        let rows: Vec<WorkflowSummaryRow> = sqlx::query_as(
            "SELECT w.id, w.name, w.description, COUNT(n.id) AS node_count, w.created_at, w.updated_at
             FROM workflows w
             LEFT JOIN workflow_nodes n ON n.workflow_id = w.id
             GROUP BY w.id
             ORDER BY w.updated_at DESC",
        )
        .fetch_all(&self.pool)
        .await?;

        rows.into_iter()
            .map(|r| {
                Ok(WorkflowSummary {
                    id: parse_uuid(&r.id, "workflows.id")?,
                    name: r.name,
                    description: r.description,
                    node_count: usize::try_from(r.node_count).unwrap_or(0),
                    created_at: parse_datetime(&r.created_at, "workflows.created_at")?,
                    updated_at: parse_datetime(&r.updated_at, "workflows.updated_at")?,
                })
            })
            .collect()
    }

    /// Loads a full [`Workflow`] with its nodes and edges, returning `None` if absent.
    pub async fn get_by_id(&self, id: Uuid) -> Result<Option<Workflow>, StorageError> {
        let id_str = id.to_string();
        let row: Option<WorkflowRow> = sqlx::query_as(
            "SELECT id, name, description, created_at, updated_at
             FROM workflows
             WHERE id = ?",
        )
        .bind(&id_str)
        .fetch_optional(&self.pool)
        .await?;

        let Some(wf_row) = row else {
            return Ok(None);
        };

        let node_rows: Vec<WorkflowNodeRow> = sqlx::query_as(
            "SELECT id, node_type, label, position_x, position_y, config_json
             FROM workflow_nodes
             WHERE workflow_id = ?
             ORDER BY rowid ASC",
        )
        .bind(&id_str)
        .fetch_all(&self.pool)
        .await?;

        let edge_rows: Vec<WorkflowEdgeRow> = sqlx::query_as(
            "SELECT id, source_node_id, source_handle, target_node_id, target_handle
             FROM workflow_edges
             WHERE workflow_id = ?
             ORDER BY rowid ASC",
        )
        .bind(&id_str)
        .fetch_all(&self.pool)
        .await?;

        let nodes = node_rows
            .into_iter()
            .map(|n| {
                Ok(WorkflowNode {
                    id: n.id,
                    node_type: n.node_type,
                    label: n.label,
                    position_x: n.position_x,
                    position_y: n.position_y,
                    config: serde_json::from_str(&n.config_json)?,
                })
            })
            .collect::<Result<Vec<_>, StorageError>>()?;

        let edges = edge_rows
            .into_iter()
            .map(|e| WorkflowEdge {
                id: e.id,
                source_node_id: e.source_node_id,
                source_handle: e.source_handle,
                target_node_id: e.target_node_id,
                target_handle: e.target_handle,
            })
            .collect();

        Ok(Some(Workflow {
            id: parse_uuid(&wf_row.id, "workflows.id")?,
            name: wf_row.name,
            description: wf_row.description,
            nodes,
            edges,
            created_at: parse_datetime(&wf_row.created_at, "workflows.created_at")?,
            updated_at: parse_datetime(&wf_row.updated_at, "workflows.updated_at")?,
        }))
    }

    /// Atomically replaces a workflow's metadata, nodes, and edges inside a transaction.
    pub async fn update(&self, workflow: &Workflow) -> Result<Workflow, StorageError> {
        let mut tx = self.pool.begin().await?;
        let id_str = workflow.id.to_string();

        let existing: Option<(String,)> =
            sqlx::query_as("SELECT created_at FROM workflows WHERE id = ?")
                .bind(&id_str)
                .fetch_optional(&mut *tx)
                .await?;

        let Some((created_at_str,)) = existing else {
            return Err(StorageError::NotFound {
                entity: "workflow",
                id: id_str,
            });
        };

        sqlx::query("UPDATE workflows SET name = ?, description = ?, updated_at = ? WHERE id = ?")
            .bind(&workflow.name)
            .bind(&workflow.description)
            .bind(workflow.updated_at.to_rfc3339())
            .bind(&id_str)
            .execute(&mut *tx)
            .await?;

        // Delete edges before nodes to satisfy foreign-key constraints cleanly.
        sqlx::query("DELETE FROM workflow_edges WHERE workflow_id = ?")
            .bind(&id_str)
            .execute(&mut *tx)
            .await?;
        sqlx::query("DELETE FROM workflow_nodes WHERE workflow_id = ?")
            .bind(&id_str)
            .execute(&mut *tx)
            .await?;

        insert_nodes_and_edges(&mut tx, workflow).await?;
        tx.commit().await?;

        let mut updated = workflow.clone();
        updated.created_at = parse_datetime(&created_at_str, "workflows.created_at")?;
        Ok(updated)
    }

    /// Deletes a workflow unless it has an active (`pending` or `running`) execution.
    pub async fn delete(&self, id: Uuid) -> Result<(), StorageError> {
        let mut tx = self.pool.begin().await?;
        let id_str = id.to_string();

        let active_count: (i64,) = sqlx::query_as(
            "SELECT COUNT(*) FROM executions
             WHERE workflow_id = ? AND status IN ('pending', 'running')",
        )
        .bind(&id_str)
        .fetch_one(&mut *tx)
        .await?;

        if active_count.0 > 0 {
            return Err(StorageError::Conflict(
                "cannot delete workflow while an execution is running".to_string(),
            ));
        }

        let result = sqlx::query("DELETE FROM workflows WHERE id = ?")
            .bind(&id_str)
            .execute(&mut *tx)
            .await?;

        if result.rows_affected() == 0 {
            return Err(StorageError::NotFound {
                entity: "workflow",
                id: id_str,
            });
        }

        tx.commit().await?;
        Ok(())
    }
}

async fn insert_nodes_and_edges(
    tx: &mut Transaction<'_, Sqlite>,
    workflow: &Workflow,
) -> Result<(), StorageError> {
    let wf_id = workflow.id.to_string();

    for node in &workflow.nodes {
        let config_json = serde_json::to_string(&node.config)?;
        sqlx::query(
            "INSERT INTO workflow_nodes (workflow_id, id, node_type, label, position_x, position_y, config_json)
             VALUES (?, ?, ?, ?, ?, ?, ?)",
        )
        .bind(&wf_id)
        .bind(&node.id)
        .bind(&node.node_type)
        .bind(&node.label)
        .bind(node.position_x)
        .bind(node.position_y)
        .bind(config_json)
        .execute(&mut **tx)
        .await?;
    }

    for edge in &workflow.edges {
        sqlx::query(
            "INSERT INTO workflow_edges (workflow_id, id, source_node_id, source_handle, target_node_id, target_handle)
             VALUES (?, ?, ?, ?, ?, ?)",
        )
        .bind(&wf_id)
        .bind(&edge.id)
        .bind(&edge.source_node_id)
        .bind(&edge.source_handle)
        .bind(&edge.target_node_id)
        .bind(&edge.target_handle)
        .execute(&mut **tx)
        .await?;
    }

    Ok(())
}
