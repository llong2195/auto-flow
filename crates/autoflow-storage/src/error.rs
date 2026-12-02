//! Storage-layer errors for SQLite persistence.

use thiserror::Error;

/// Errors returned by [`crate::SqliteStorage`] and its repositories.
#[derive(Debug, Error)]
pub enum StorageError {
    #[error("database error: {0}")]
    Database(#[from] sqlx::Error),

    #[error("database migration error: {0}")]
    Migration(#[from] sqlx::migrate::MigrateError),

    #[error("json serialization error: {0}")]
    Serialization(#[from] serde_json::Error),

    #[error("{entity} not found: {id}")]
    NotFound { entity: &'static str, id: String },

    #[error("conflict: {0}")]
    Conflict(String),

    #[error("corrupted stored data: {0}")]
    InvalidStoredData(String),
}
