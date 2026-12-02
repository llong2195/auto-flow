//! Axum router composition for REST API routes.

pub mod events;
pub mod executions;
pub mod health;
pub mod nodes;
pub mod workflows;

use axum::Router;
use axum::routing::{get, post};
use tower_http::cors::{Any, CorsLayer};

use crate::state::AppState;

/// Builds the full Axum [`Router`] wired with [`AppState`] and permissive dev CORS.
pub fn build_router(state: AppState) -> Router {
    let cors = CorsLayer::new()
        .allow_origin(Any)
        .allow_methods(Any)
        .allow_headers(Any);

    Router::new()
        .route("/api/health", get(health::health_check))
        .route("/api/nodes", get(nodes::list_nodes))
        .route(
            "/api/workflows",
            post(workflows::create_workflow).get(workflows::list_workflows),
        )
        .route(
            "/api/workflows/{id}",
            get(workflows::get_workflow)
                .put(workflows::update_workflow)
                .delete(workflows::delete_workflow),
        )
        .route(
            "/api/workflows/{id}/validate",
            post(workflows::validate_workflow),
        )
        .route(
            "/api/workflows/{id}/execute",
            post(executions::execute_workflow),
        )
        .route(
            "/api/workflows/{id}/executions",
            get(executions::list_workflow_executions),
        )
        .route(
            "/api/executions/{id}",
            get(executions::get_execution_detail),
        )
        .route(
            "/api/executions/{id}/cancel",
            post(executions::cancel_execution),
        )
        .route(
            "/api/executions/{id}/events",
            get(events::stream_execution_events),
        )
        .layer(cors)
        .with_state(state)
}
