//! Server-Sent Events (SSE) handler for streaming realtime execution updates.

use std::collections::VecDeque;
use std::convert::Infallible;
use std::time::Duration;

use autoflow_core::ExecutionEvent;
use axum::extract::{Path, State};
use axum::response::sse::{Event, KeepAlive, Sse};
use futures_util::stream::{self, Stream};
use tokio::sync::broadcast;
use tokio::sync::broadcast::error::RecvError;
use uuid::Uuid;

use crate::error::ApiError;
use crate::state::AppState;

struct SseStreamState {
    execution_id: Uuid,
    state: AppState,
    pending_replay: VecDeque<ExecutionEvent>,
    broadcast_rx: Option<broadcast::Receiver<ExecutionEvent>>,
    last_sent_seq: u64,
    finished: bool,
}

/// `GET /api/executions/{id}/events`
///
/// Subscribes to the live `broadcast` channel *before* querying persisted SQLite events,
/// replays any historical events, deduplicates by `event_seq`, and closes cleanly after
/// emitting the terminal execution event.
pub async fn stream_execution_events(
    State(state): State<AppState>,
    Path(id): Path<Uuid>,
) -> Result<Sse<impl Stream<Item = Result<Event, Infallible>>>, ApiError> {
    if state
        .storage
        .executions()
        .get_execution(id)
        .await?
        .is_none()
    {
        return Err(ApiError::NotFound(format!("execution not found: {id}")));
    }

    // Subscribe BEFORE querying SQLite so no event is missed across the replay boundary.
    let broadcast_rx = state.subscribe_events(id);
    let replayed = state.storage.executions().list_events(id).await?;

    let initial = SseStreamState {
        execution_id: id,
        state,
        pending_replay: VecDeque::from(replayed),
        broadcast_rx,
        last_sent_seq: 0,
        finished: false,
    };

    let event_stream = stream::unfold(initial, next_sse_event);

    Ok(Sse::new(event_stream).keep_alive(
        KeepAlive::new()
            .interval(Duration::from_secs(15))
            .text("keepalive"),
    ))
}

async fn next_sse_event(
    mut st: SseStreamState,
) -> Option<(Result<Event, Infallible>, SseStreamState)> {
    loop {
        if let Some(ev) = st.pending_replay.pop_front() {
            if ev.event_seq <= st.last_sent_seq {
                continue;
            }
            st.last_sent_seq = ev.event_seq;
            if ev.event_type.is_terminal_execution_event() {
                st.finished = true;
            }
            return Some((Ok(to_axum_event(&ev)), st));
        }

        if st.finished {
            return None;
        }

        let rx = st.broadcast_rx.as_mut()?;

        match rx.recv().await {
            Ok(ev) => {
                if ev.event_seq <= st.last_sent_seq {
                    continue;
                }
                st.last_sent_seq = ev.event_seq;
                if ev.event_type.is_terminal_execution_event() {
                    st.finished = true;
                }
                return Some((Ok(to_axum_event(&ev)), st));
            }
            Err(RecvError::Lagged(_)) => {
                load_missed_events_from_db(&mut st).await;
            }
            Err(RecvError::Closed) => {
                // Execution completed while we transitioned from DB replay to live stream:
                // perform one final DB catch-up query before closing.
                st.broadcast_rx = None;
                load_missed_events_from_db(&mut st).await;
                if st.pending_replay.is_empty() {
                    return None;
                }
            }
        }
    }
}

async fn load_missed_events_from_db(st: &mut SseStreamState) {
    if let Ok(all) = st
        .state
        .storage
        .executions()
        .list_events(st.execution_id)
        .await
    {
        for ev in all {
            if ev.event_seq > st.last_sent_seq {
                st.pending_replay.push_back(ev);
            }
        }
    }
}

fn to_axum_event(ev: &ExecutionEvent) -> Event {
    let data = serde_json::to_string(ev).unwrap_or_else(|_| "{}".to_string());
    Event::default()
        .id(ev.event_seq.to_string())
        .event(ev.event_type.as_str())
        .data(data)
}
