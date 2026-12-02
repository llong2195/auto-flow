# CODE-WALKTHROUGH.md — Hướng dẫn đọc Source Code theo Milestone

Tài liệu này là bản đồ dẫn đường dành cho bạn để đọc, hiểu và học Rust từ source code thực tế của AutoFlow.

> **Trạng thái hiện tại**: Source code chưa được triển khai (đang ở Giai đoạn 0). Dưới đây là **khung kế hoạch đọc code** cho 6 Milestone. Sau khi AI hoàn thành và kiểm thử xong từng Milestone, mục tương ứng sẽ được cập nhật chi tiết với đường dẫn file thật, giải thích từng `struct`/`trait`/`fn`, luồng chạy, Ownership và Async thực tế.

---

## Cách sử dụng tài liệu này sau mỗi Milestone

1. Mở mục Milestone vừa hoàn thành bên dưới.
2. Đọc các file đúng theo **thứ tự khuyến nghị** (thường đi từ dữ liệu/model $\rightarrow$ logic cốt lõi $\rightarrow$ test kiểm chứng).
3. Khi gặp từ khóa hoặc pattern Rust mới, đối chiếu nhanh với [RUST-CONCEPTS.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/learning/RUST-CONCEPTS.md) và [GLOSSARY.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/learning/GLOSSARY.md).

---

## Milestone 01: Rust Workspace và Domain Models `[CHƯA TRIỂN KHAI]`

- **Mục tiêu đọc hiểu**: Hiểu cách tổ chức Cargo Workspace 4 crates và cách mô hình hóa DAG Workflow + Execution bằng `struct`, `enum`, `thiserror` và thuật toán kiểm tra đồ thị.
- **Danh sách file dự kiến**:
  1. `Cargo.toml` (workspace config & shared dependencies)
  2. `crates/autoflow-core/Cargo.toml` và `src/lib.rs`
  3. `crates/autoflow-core/src/error.rs`
  4. `crates/autoflow-core/src/model/` (`workflow.rs`, `execution.rs`, `event.rs`)
  5. `crates/autoflow-core/src/validation.rs` (Kahn's cycle detection & graph rules)
  6. Unit tests trong `autoflow-core`
- **Các điểm trọng tâm sẽ được AI giải thích sau M1**:
  - Vì sao dùng `enum` cho `ExecutionStatus` / `NodeExecutionStatus`.
  - Cách `Borrowing` (`&Workflow`) giúp `WorkflowValidator` kiểm tra đồ thị mà không copy dữ liệu.
  - Cách viết unit tests idiomatic trong Rust (`#[cfg(test)] mod tests`).

---

## Milestone 02: Node Runtime và Registry `[CHƯA TRIỂN KHAI]`

- **Mục tiêu đọc hiểu**: Hiểu cách tách Node khỏi Engine thông qua Traits và Trait Objects (`Arc<dyn NodeExecutor>`), và cách viết async Node đầu tiên (`http_request`, `delay`).
- **Danh sách file dự kiến**:
  1. `crates/autoflow-core/src/node.rs` (`NodeExecutor`, `NodeResolver`, `NodeInput`, `NodeOutput`, `NodeContext`)
  2. `crates/autoflow-nodes/src/lib.rs` và `registry.rs`
  3. `crates/autoflow-nodes/src/template.rs`
  4. `crates/autoflow-nodes/src/nodes/` (`manual_trigger.rs`, `http_request.rs`, `condition.rs`, `delay.rs`, `log.rs`)
  5. Tests cho từng Node và `NodeRegistry`
- **Các điểm trọng tâm sẽ được AI giải thích sau M2**:
  - Dynamic dispatch với `Arc<dyn NodeExecutor>` và lý do dùng `#[async_trait]`.
  - Dùng `tokio::select!` để hủy `sleep` và HTTP request khi nhận `CancellationToken`.
  - Cách deserializing `serde_json::Value` thành typed config struct bên trong mỗi Node.

---

## Milestone 03: DAG Execution Engine `[CHƯA TRIỂN KHAI]`

- **Mục tiêu đọc hiểu**: Hiểu trái tim bất đồng bộ của AutoFlow — cách `ExecutionEngine` điều phối chạy song song các node sẵn sàng, rẽ nhánh `condition`, truyền dữ liệu và xử lý lỗi/hủy.
- **Danh sách file dự kiến**:
  1. `crates/autoflow-core/src/engine.rs` (hoặc `engine/` submodules)
  2. Integration tests của `ExecutionEngine` dùng mock/fake `NodeExecutor`
- **Các điểm trọng tâm sẽ được AI giải thích sau M3**:
  - Ownership khi chuyển `NodeContext`, `NodeInput` và `Arc<dyn NodeExecutor>` vào `JoinSet::spawn`.
  - Cách giữ ranh giới sạch: Engine chỉ đẩy `ExecutionEvent` qua `mpsc::Sender` mà không chạm tới DB hay HTTP.
  - Luồng Fail-Fast và lan truyền trạng thái `Skipped` trên nhánh chết.

---

## Milestone 04: REST API và SQLite Persistence `[CHƯA TRIỂN KHAI]`

- **Mục tiêu đọc hiểu**: Hiểu cách dùng SQLx làm việc với SQLite transaction, cách cấu trúc Axum Router, `AppState`, và kết nối các crates tại Composition Root.
- **Danh sách file dự kiến**:
  1. `crates/autoflow-storage/migrations/0001_initial_schema.sql`
  2. `crates/autoflow-storage/src/` (`lib.rs`, `workflow_repo.rs`, `execution_repo.rs`)
  3. `crates/autoflow-server/src/` (`main.rs`, `state.rs`, `error.rs`, `runner.rs`, `routes/`)
  4. Integration tests API & SQLite (`:memory:` hoặc temp DB)
- **Các điểm trọng tâm sẽ được AI giải thích sau M4**:
  - `AppState` với `Arc`, `Mutex`/`RwLock` an toàn trong async context.
  - Chuyển đổi từ `DomainError` / `sqlx::Error` sang HTTP response qua `IntoResponse`.
  - Vòng đời background task chạy Execution và lưu event vào SQLite.

---

## Milestone 05: React Workflow Editor `[CHƯA TRIỂN KHAI]`

- **Mục tiêu đọc hiểu**: Hiểu cấu trúc Frontend TypeScript kết nối với REST API của Rust backend, cách React Flow biểu diễn nodes/edges và cách sync với Zustand + TanStack Query.
- **Danh sách file dự kiến**:
  1. `frontend/package.json` và `src/types/`
  2. `src/api/` (REST client & TanStack Query hooks)
  3. `src/store/` (Zustand store cho editor)
  4. `src/components/` (Canvas, Node Palette, Inspector, Execution History panel)

---

## Milestone 06: Realtime Integration và Finalization `[CHƯA TRIỂN KHAI]`

- **Mục tiêu đọc hiểu**: Hiểu cơ chế kết hợp replay lịch sử DB + `tokio::sync::broadcast` để xây dựng SSE đáng tin cậy từ Backend lên React Flow UI.
- **Danh sách file dự kiến**:
  1. `crates/autoflow-server/src/routes/events.rs` (SSE handler)
  2. `frontend/src/hooks/useExecutionEvents.ts` (`EventSource` hook)
  3. End-to-end tests và tài liệu hoàn thiện
- **Các điểm trọng tâm sẽ được AI giải thích sau M6**:
  - Xử lý race condition khi client mở SSE trễ hơn thời điểm execution bắt đầu.
  - Khử trùng lặp event theo `event_seq` và đóng stream sạch sẽ tại terminal states.
