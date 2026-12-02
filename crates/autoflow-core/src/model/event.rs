//! Realtime and persisted execution event models.

use std::fmt;
use std::str::FromStr;

use chrono::{DateTime, Utc};
use serde::{Deserialize, Serialize};
use serde_json::Value;
use uuid::Uuid;

/// Discriminator for lifecycle events emitted by the execution engine.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum ExecutionEventType {
    ExecutionStarted,
    NodeStarted,
    NodeCompleted,
    NodeSkipped,
    NodeFailed,
    NodeCancelled,
    ExecutionCompleted,
    ExecutionFailed,
    ExecutionCancelled,
}

impl ExecutionEventType {
    /// Returns the canonical snake_case event name used in SSE and SQLite.
    pub fn as_str(self) -> &'static str {
        match self {
            Self::ExecutionStarted => "execution_started",
            Self::NodeStarted => "node_started",
            Self::NodeCompleted => "node_completed",
            Self::NodeSkipped => "node_skipped",
            Self::NodeFailed => "node_failed",
            Self::NodeCancelled => "node_cancelled",
            Self::ExecutionCompleted => "execution_completed",
            Self::ExecutionFailed => "execution_failed",
            Self::ExecutionCancelled => "execution_cancelled",
        }
    }

    /// Returns `true` if this event concludes the entire execution stream.
    pub fn is_terminal_execution_event(self) -> bool {
        matches!(
            self,
            Self::ExecutionCompleted | Self::ExecutionFailed | Self::ExecutionCancelled
        )
    }
}

impl fmt::Display for ExecutionEventType {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

impl FromStr for ExecutionEventType {
    type Err = String;

    fn from_str(s: &str) -> Result<Self, Self::Err> {
        match s {
            "execution_started" => Ok(Self::ExecutionStarted),
            "node_started" => Ok(Self::NodeStarted),
            "node_completed" => Ok(Self::NodeCompleted),
            "node_skipped" => Ok(Self::NodeSkipped),
            "node_failed" => Ok(Self::NodeFailed),
            "node_cancelled" => Ok(Self::NodeCancelled),
            "execution_completed" => Ok(Self::ExecutionCompleted),
            "execution_failed" => Ok(Self::ExecutionFailed),
            "execution_cancelled" => Ok(Self::ExecutionCancelled),
            other => Err(format!("unknown execution event type: {other}")),
        }
    }
}

/// Ordered event emitted during a workflow execution for persistence and SSE streaming.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct ExecutionEvent {
    pub execution_id: Uuid,
    /// Strictly increasing per-execution sequence number starting at 1.
    pub event_seq: u64,
    pub event_type: ExecutionEventType,
    pub node_id: Option<String>,
    pub payload: Value,
    pub created_at: DateTime<Utc>,
}

impl ExecutionEvent {
    /// Creates a new [`ExecutionEvent`] stamped with the current UTC time.
    pub fn new(
        execution_id: Uuid,
        event_seq: u64,
        event_type: ExecutionEventType,
        node_id: Option<String>,
        payload: Value,
    ) -> Self {
        Self {
            execution_id,
            event_seq,
            event_type,
            node_id,
            payload,
            created_at: Utc::now(),
        }
    }
}
