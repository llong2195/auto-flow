//! HTTP REST/SSE server and composition root for AutoFlow.

#![deny(unsafe_code)]

pub mod error;
pub mod routes;
pub mod runner;
pub mod state;

pub use routes::build_router;
pub use state::AppState;
