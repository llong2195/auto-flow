//! Shared application state wiring Core, Nodes, Storage, and active execution controls.

use std::collections::HashMap;
use std::sync::{Arc, Mutex};

use autoflow_core::{ExecutionEngine, ExecutionEvent};
use autoflow_nodes::NodeRegistry;
use autoflow_storage::SqliteStorage;
use tokio::sync::broadcast;
use tokio_util::sync::CancellationToken;
use uuid::Uuid;

/// Shared state cloned cheaply across Axum request handlers and background tasks.
#[derive(Clone)]
pub struct AppState {
    pub storage: SqliteStorage,
    pub registry: Arc<NodeRegistry>,
    pub engine: ExecutionEngine,
    /// Cancellation handles for currently running executions.
    pub active_executions: Arc<Mutex<HashMap<Uuid, CancellationToken>>>,
    /// Broadcast channels for live execution events (consumed by SSE in Milestone 06).
    pub event_channels: Arc<Mutex<HashMap<Uuid, broadcast::Sender<ExecutionEvent>>>>,
}

impl AppState {
    /// Creates [`AppState`] with the default [`NodeRegistry`] and [`ExecutionEngine`].
    pub fn new(storage: SqliteStorage) -> Self {
        let registry = Arc::new(NodeRegistry::with_default_nodes());
        let engine = ExecutionEngine::new(registry.clone());

        Self {
            storage,
            registry,
            engine,
            active_executions: Arc::new(Mutex::new(HashMap::new())),
            event_channels: Arc::new(Mutex::new(HashMap::new())),
        }
    }

    pub(crate) fn insert_active(
        &self,
        execution_id: Uuid,
        cancel_token: CancellationToken,
        event_tx: broadcast::Sender<ExecutionEvent>,
    ) {
        self.active_executions
            .lock()
            .unwrap_or_else(|e| e.into_inner())
            .insert(execution_id, cancel_token);
        self.event_channels
            .lock()
            .unwrap_or_else(|e| e.into_inner())
            .insert(execution_id, event_tx);
    }

    pub(crate) fn remove_active(&self, execution_id: Uuid) {
        self.active_executions
            .lock()
            .unwrap_or_else(|e| e.into_inner())
            .remove(&execution_id);
        self.event_channels
            .lock()
            .unwrap_or_else(|e| e.into_inner())
            .remove(&execution_id);
    }

    pub(crate) fn cancel_token(&self, execution_id: Uuid) -> Option<CancellationToken> {
        self.active_executions
            .lock()
            .unwrap_or_else(|e| e.into_inner())
            .get(&execution_id)
            .cloned()
    }

    pub(crate) fn subscribe_events(
        &self,
        execution_id: Uuid,
    ) -> Option<broadcast::Receiver<ExecutionEvent>> {
        self.event_channels
            .lock()
            .unwrap_or_else(|e| e.into_inner())
            .get(&execution_id)
            .map(|tx| tx.subscribe())
    }
}
