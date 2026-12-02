//! AutoFlow HTTP server entrypoint (Composition Root).

use std::net::SocketAddr;

use anyhow::Context;
use autoflow_server::{AppState, build_router};
use autoflow_storage::SqliteStorage;
use tracing::info;
use tracing_subscriber::EnvFilter;

#[tokio::main]
async fn main() -> anyhow::Result<()> {
    tracing_subscriber::fmt()
        .with_env_filter(
            EnvFilter::try_from_default_env().unwrap_or_else(|_| EnvFilter::new("info")),
        )
        .init();

    let database_url = std::env::var("DATABASE_URL")
        .unwrap_or_else(|_| "sqlite://autoflow.db?mode=rwc".to_string());
    let bind_addr = std::env::var("AUTOFLOW_ADDR").unwrap_or_else(|_| "127.0.0.1:3000".to_string());

    let storage = SqliteStorage::connect(&database_url)
        .await
        .with_context(|| format!("failed to connect sqlite at '{database_url}'"))?;

    let cleaned = storage
        .executions()
        .cleanup_stale_executions()
        .await
        .context("failed to cleanup stale executions on startup")?;
    if cleaned > 0 {
        info!(
            cleaned,
            "marked interrupted executions as failed on startup"
        );
    }

    let state = AppState::new(storage);
    let app = build_router(state);

    let addr: SocketAddr = bind_addr
        .parse()
        .with_context(|| format!("invalid AUTOFLOW_ADDR '{bind_addr}'"))?;
    let listener = tokio::net::TcpListener::bind(addr)
        .await
        .with_context(|| format!("failed to bind {addr}"))?;

    info!(%addr, "autoflow-server listening");

    axum::serve(listener, app)
        .with_graceful_shutdown(shutdown_signal())
        .await
        .context("server error")?;

    Ok(())
}

async fn shutdown_signal() {
    let _ = tokio::signal::ctrl_c().await;
    info!("shutdown signal received, stopping autoflow-server");
}
