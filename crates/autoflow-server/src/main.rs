//! HTTP/SSE server and composition root for AutoFlow (implemented in Milestone 04 & 06).

fn main() {
    println!(
        "autoflow-server skeleton ready (core={}, nodes={}, storage={})",
        autoflow_core::MANUAL_TRIGGER_TYPE,
        autoflow_nodes::CRATE_NAME,
        autoflow_storage::CRATE_NAME,
    );
}
