//! Node catalog endpoint exposing registered [`NodeMetadata`].

use autoflow_core::{NodeMetadata, NodeResolver};
use axum::Json;
use axum::extract::State;
use serde::Serialize;

use crate::state::AppState;

#[derive(Serialize)]
pub struct NodesResponse {
    nodes: Vec<NodeMetadata>,
}

/// `GET /api/nodes`
pub async fn list_nodes(State(state): State<AppState>) -> Json<NodesResponse> {
    Json(NodesResponse {
        nodes: state.registry.list_metadata(),
    })
}
