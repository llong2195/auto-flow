//! Background execution launcher and ordered event persistence consumer.

use autoflow_core::{Execution, ExecutionEvent, Workflow};
use serde_json::Value;
use tokio::sync::{broadcast, mpsc};
use tokio_util::sync::CancellationToken;
use tracing::{error, info};

use crate::error::ApiError;
use crate::state::AppState;

const EVENT_CHANNEL_CAPACITY: usize = 128;

/// Persists a `pending` [`Execution`] and spawns both the engine task and its SQLite
/// event consumer task in the background, returning immediately for `202 Accepted`.
pub async fn spawn_execution(
    state: &AppState,
    workflow: Workflow,
    trigger_payload: Option<Value>,
) -> Result<Execution, ApiError> {
    let execution = Execution::new(workflow.id, trigger_payload.clone());
    state
        .storage
        .executions()
        .create_pending(&workflow, &execution)
        .await?;

    let cancel_token = CancellationToken::new();
    let (broadcast_tx, _) = broadcast::channel::<ExecutionEvent>(EVENT_CHANNEL_CAPACITY);
    let (event_tx, mut event_rx) = mpsc::channel::<ExecutionEvent>(EVENT_CHANNEL_CAPACITY);

    // Register token and broadcast hub BEFORE spawning so fast cancel/SSE calls see them.
    state.insert_active(execution.id, cancel_token.clone(), broadcast_tx.clone());

    let consumer_state = state.clone();
    let exec_id = execution.id;
    tokio::spawn(async move {
        while let Some(event) = event_rx.recv().await {
            if let Err(err) = consumer_state
                .storage
                .executions()
                .apply_event(&event)
                .await
            {
                error!(
                    execution_id = %exec_id,
                    event_seq = event.event_seq,
                    error = %err,
                    "failed to persist execution event"
                );
            }
            // Ignore SendError when no SSE subscribers are connected.
            let _ = broadcast_tx.send(event);
        }

        consumer_state.remove_active(exec_id);
    });

    let engine = state.engine.clone();
    let payload = trigger_payload.unwrap_or(Value::Null);
    tokio::spawn(async move {
        match engine
            .execute(exec_id, &workflow, payload, cancel_token, event_tx)
            .await
        {
            Ok(summary) => {
                info!(
                    execution_id = %summary.execution_id,
                    status = %summary.status,
                    "workflow execution finished"
                );
            }
            Err(err) => {
                error!(execution_id = %exec_id, error = %err, "execution engine aborted");
            }
        }
    });

    Ok(execution)
}
