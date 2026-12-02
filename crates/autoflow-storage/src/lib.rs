//! SQLite persistence crate backed by `sqlx`.

#![deny(unsafe_code)]

pub mod error;
pub mod execution_repo;
pub mod workflow_repo;

use std::str::FromStr;
use std::time::Duration;

use chrono::{DateTime, Utc};
use sqlx::SqlitePool;
use sqlx::sqlite::{SqliteConnectOptions, SqliteJournalMode, SqlitePoolOptions};
use uuid::Uuid;

pub use autoflow_core;
pub use error::StorageError;
pub use execution_repo::{ExecutionDetail, ExecutionRepository};
pub use workflow_repo::{WorkflowRepository, WorkflowSummary};

/// Retained for Milestone 01 workspace wiring compatibility.
pub const CRATE_NAME: &str = "autoflow-storage";

/// Entry point for accessing AutoFlow's SQLite database pool and repositories.
#[derive(Clone)]
pub struct SqliteStorage {
    pool: SqlitePool,
}

impl SqliteStorage {
    /// Connects to a SQLite database (creating the file if missing), enables foreign keys
    /// and WAL mode, and runs embedded migrations.
    pub async fn connect(database_url: &str) -> Result<Self, StorageError> {
        let is_memory = database_url == ":memory:" || database_url == "sqlite::memory:";

        let options = SqliteConnectOptions::from_str(database_url)?
            .create_if_missing(true)
            .foreign_keys(true)
            .journal_mode(SqliteJournalMode::Wal)
            .busy_timeout(Duration::from_secs(5));

        // SQLite `:memory:` creates an isolated DB per connection, so keep 1 connection in-memory.
        let max_conns = if is_memory { 1 } else { 5 };
        let pool = SqlitePoolOptions::new()
            .max_connections(max_conns)
            .connect_with(options)
            .await?;

        sqlx::migrate!("./migrations").run(&pool).await?;

        Ok(Self { pool })
    }

    /// Returns a repository for managing [`autoflow_core::Workflow`] records.
    pub fn workflows(&self) -> WorkflowRepository {
        WorkflowRepository::new(self.pool.clone())
    }

    /// Returns a repository for managing executions, node executions, and event logs.
    pub fn executions(&self) -> ExecutionRepository {
        ExecutionRepository::new(self.pool.clone())
    }
}

pub(crate) fn parse_uuid(raw: &str, field: &str) -> Result<Uuid, StorageError> {
    Uuid::parse_str(raw)
        .map_err(|e| StorageError::InvalidStoredData(format!("invalid uuid in '{field}': {e}")))
}

pub(crate) fn parse_datetime(raw: &str, field: &str) -> Result<DateTime<Utc>, StorageError> {
    DateTime::parse_from_rfc3339(raw)
        .map(|dt| dt.with_timezone(&Utc))
        .map_err(|e| {
            StorageError::InvalidStoredData(format!("invalid timestamp in '{field}': {e}"))
        })
}

pub(crate) fn parse_optional_datetime(
    raw: Option<String>,
    field: &str,
) -> Result<Option<DateTime<Utc>>, StorageError> {
    raw.map(|s| parse_datetime(&s, field)).transpose()
}

pub(crate) fn parse_optional_json(
    raw: Option<String>,
) -> Result<Option<serde_json::Value>, StorageError> {
    raw.map(|s| serde_json::from_str(&s).map_err(StorageError::from))
        .transpose()
}
