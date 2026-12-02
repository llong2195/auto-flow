# PROJECT-STATUS.md — Trạng thái thực tế dự án AutoFlow

> **Phân biệt tài liệu**: File này phản ánh **trạng thái thực tế đã kiểm chứng** tại thời điểm hiện tại. Kế hoạch triển khai tương lai nằm tại [docs/plans/ROADMAP.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/plans/ROADMAP.md). Không đánh dấu bất kỳ hạng mục nào là `COMPLETED` nếu chưa có sản phẩm thực tế và kết quả kiểm tra xác nhận.

---

## 1. Tổng quan trạng thái

- **Giai đoạn hiện tại**: Hoàn thành toàn bộ MVP (Milestones 01–06).
- **Milestone triển khai hiện tại**: Đã hoàn thành **Milestone 06** (Realtime Integration và Finalization).
- **Trạng thái tổng thể**: `COMPLETED` (toàn bộ 6 Milestones MVP đã triển khai và kiểm thử thành công).

### Quy ước trạng thái
- `NOT_STARTED`: Chưa bắt đầu thực hiện.
- `IN_PROGRESS`: Đang triển khai.
- `COMPLETED`: Đã hoàn thành đầy đủ và vượt qua kiểm tra/nghiệm thu.
- `BLOCKED`: Đang bị chặn bởi vấn đề kỹ thuật hoặc phụ thuộc chưa được giải quyết.

---

## 2. Tiến độ từng Milestone

| Milestone | Tên Milestone | Trạng thái | Ghi chú thực tế |
| :--- | :--- | :--- | :--- |
| **Giai đoạn 0** | Tài liệu nền tảng & Thiết kế kiến trúc | `COMPLETED` | Đã hoàn thiện và kiểm tra toàn bộ 25 file tài liệu (`AGENTS.md`, `README.md`, `docs/*`). |
| **Milestone 01** | Rust Workspace và Domain Models | `COMPLETED` | Đã khởi tạo Cargo Workspace 4 crates, Domain Models, Errors, DAG Validation (`autoflow-core`) với 12/12 unit tests pass. |
| **Milestone 02** | Node Runtime và Registry | `COMPLETED` | Đã triển khai `NodeExecutor`/`NodeResolver` trong `autoflow-core`, `validate_workflow_with_resolver`, `NodeRegistry`, template `{{...}}` và 5 MVP Nodes (`autoflow-nodes`) với 33 tests toàn workspace pass. |
| **Milestone 03** | DAG Execution Engine | `COMPLETED` | Đã triển khai `ExecutionEngine` (`JoinSet`, rẽ nhánh + `Skipped` cascade, Fail-Fast, `CancellationToken`, `mpsc` events) với 6 integration tests (`engine_tests.rs`) và 39/39 tests toàn workspace pass. |
| **Milestone 04** | REST API và SQLite Persistence | `COMPLETED` | Đã triển khai SQLite schema/repositories (`autoflow-storage`), `AppState`, runner & REST API (`autoflow-server`) với 47/47 tests toàn workspace pass + smoke test thực tế qua `curl` & restart. |
| **Milestone 05** | React Workflow Editor | `COMPLETED` | Đã triển khai `frontend/` (React, TypeScript, Vite, `@xyflow/react`, Zustand, TanStack Query); `npm run build` pass 0 lỗi và kiểm thử Vite `/api` proxy tới `autoflow-server` thành công. |
| **Milestone 06** | Realtime Integration và Finalization | `COMPLETED` | Đã triển khai SSE endpoint (`GET /api/executions/{id}/events` với subscribe-before-replay + deduplication), hook `EventSource` & live UI trên `CustomNode` / `ExecutionPanel`, 52/52 Rust tests + `npm run build` + live SSE proxy smoke test pass. |

---

## 3. Công việc đã hoàn thành, đang thực hiện và tiếp theo

### Đã hoàn thành
- Khởi tạo repository git ban đầu cho `auto-flow`.
- Xác định phạm vi MVP (5 loại Node, Modular Monolith, SQLite, REST + SSE, React Flow).
- Hoàn thiện toàn bộ 25 tài liệu nền tảng, kiến trúc (`docs/architecture/`), học Rust (`docs/learning/`), ADR (`docs/decisions/`) và kế hoạch 6 Milestones (`docs/plans/`).
- **Milestone 01**: Khởi tạo Cargo Workspace 4 crates (`autoflow-core`, `autoflow-nodes`, `autoflow-storage`, `autoflow-server`), `.gitignore`, Domain Models (`Workflow`, `WorkflowNode`, `WorkflowEdge`, `Execution`, `NodeExecution`, `ExecutionEvent`), Errors (`thiserror`) và DAG Validator (`validate_workflow_structure` với Kahn's algorithm) cùng 12 unit tests pass.
- **Milestone 02**: Triển khai Node Contracts (`NodeExecutor`, `NodeResolver`, `NodeMetadata`, `NodeInput`, `NodeOutput`, `NodeContext`, `NodeError`) và `validate_workflow_with_resolver` trong `autoflow-core`; triển khai `NodeRegistry`, template interpolation `{{...}}` và 5 MVP Nodes (`manual_trigger`, `http_request`, `condition`, `delay`, `log`) trong `autoflow-nodes` (tổng 33 tests pass toàn workspace).
- **Milestone 03**: Triển khai `ExecutionEngine` & `ExecutionSummary` trong `autoflow-core::engine` (chạy song song các nhánh sẵn sàng qua `JoinSet`, rẽ nhánh `condition` + lan truyền `Skipped`, Fail-Fast bằng `child_token()`, `CancellationToken`, phát `ExecutionEvent` có `event_seq` tăng dần qua `mpsc`) cùng 6 integration tests (`engine_tests.rs`, tổng 39 tests pass toàn workspace).
- **Milestone 04**: Triển khai `autoflow-storage` (SQLite migration `0001_initial_schema.sql`, `SqliteStorage` với WAL + `foreign_keys(true)`, `WorkflowRepository`, `ExecutionRepository` kèm `cleanup_stale_executions`) và `autoflow-server` (`AppState`, `ApiError`, background `runner`, Axum REST API cho toàn bộ endpoints trừ SSE) với 8 integration tests mới (`storage_tests.rs` + `api_tests.rs`, tổng 47 tests pass toàn workspace).
- **Milestone 05**: Khởi tạo ứng dụng React + TypeScript + Vite trong `frontend/`, ánh xạ DTO tại `types/autoflow.ts` + `utils/flowAdapter.ts`, REST client + TanStack Query hooks, Zustand `editorStore`, và các UI components (`WorkflowSidebar`, `NodePalette`, `CustomNode`, `WorkflowCanvas`, `NodeInspector`, `ExecutionPanel`).
- **Milestone 06**: Triển khai SSE endpoint (`crates/autoflow-server/src/routes/events.rs`) với cơ chế subscribe-before-replay, `futures_util::stream::unfold`, `RecvError::Lagged`/`Closed` recovery và auto-close tại terminal event; tích hợp `useExecutionEvents` (`EventSource`), live node badges và live event timeline trên `frontend/`; bổ sung 5 SSE & 5-node E2E tests (`sse_tests.rs`, tổng 52 tests pass toàn workspace).

### Đang thực hiện
- Không còn hạng mục đang dở dang trong phạm vi MVP.

### Công việc tiếp theo
- Dự án đã hoàn thành toàn bộ phạm vi MVP (6/6 Milestones). Các mở rộng ngoài MVP (nếu cần sau này) như Cron/Webhook triggers, Authentication hoặc Node mới có thể xây dựng trực tiếp trên kiến trúc Modular Monolith hiện có.

---

## 4. Các quyết định kiến trúc quan trọng đã chốt

| ADR | Quyết định | Tóm tắt |
| :--- | :--- | :--- |
| [ADR-001](file:///home/llong2195/Desktop/dev/auto-flow/docs/decisions/ADR-001-ARCHITECTURE.md) | Modular Monolith | 1 tiến trình duy nhất gồm 4 Rust crates (`autoflow-core`, `autoflow-nodes`, `autoflow-storage`, `autoflow-server`) và `frontend/`. |
| [ADR-002](file:///home/llong2195/Desktop/dev/auto-flow/docs/decisions/ADR-002-DAG-STRATEGY.md) | DAG Execution Strategy | Dùng Kahn's algorithm để validate chu trình và điều phối thực thi song song các node sẵn sàng bằng `tokio::task::JoinSet`. |
| [ADR-003](file:///home/llong2195/Desktop/dev/auto-flow/docs/decisions/ADR-003-NODE-REGISTRY.md) | Node Registry & Trait Objects | Dùng `Arc<dyn NodeExecutor>` lưu trong `HashMap` của `NodeRegistry`, truy xuất qua trait `NodeResolver` để giữ Node độc lập Engine. |
| [ADR-004](file:///home/llong2195/Desktop/dev/auto-flow/docs/decisions/ADR-004-EXECUTION-STATE.md) | Execution State Management | Quản lý state trong `ExecutionEngine` kèm persist đồng bộ/bất đồng bộ xuống SQLite và `CancellationToken` trong `AppState`. |
| [ADR-005](file:///home/llong2195/Desktop/dev/auto-flow/docs/decisions/ADR-005-EVENT-TRANSPORT.md) | REST API & SSE Transport | REST API cho điều khiển/CRUD; SSE (`tokio::sync::broadcast` + replay DB) cho cập nhật realtime một chiều. |

---

## 5. Vấn đề và Rủi ro hiện tại

| ID | Vấn đề / Rủi ro | Mức độ | Hướng xử lý dự kiến |
| :--- | :--- | :--- | :--- |
| `R-01` | Mất đồng bộ nếu sửa Workflow đang có Execution cũ | Thấp | Lưu snapshot `node_id`, `node_type`, `node_label` trên bảng `node_executions` để không làm hỏng lịch sử thực thi. |
| `R-02` | Client SSE kết nối trễ có thể bỏ lỡ sự kiện đầu của Execution chạy nhanh | Trung bình | Khi client mở kết nối SSE, replay các bản ghi từ `execution_events` trước rồi mới stream tiếp từ `broadcast::Receiver` (kèm khử trùng lặp theo `event_seq`). |
| `R-03` | Xung đột trạng thái khi ứng dụng tắt đột ngột giữa chừng một Execution | Thấp | Trong MVP, khi server khởi động lại, các execution còn trạng thái `Running`/`Pending` có thể được đánh dấu `Failed` (server restarted) trong startup cleanup ở Milestone 04/06. |

---

## 6. Kiến thức Rust đã xuất hiện trong source code

*(Mục này được AI cập nhật liên tục sau mỗi Milestone khi code thực tế được viết.)*

- **Đã triển khai (Milestone 01)**:
  - Cargo Workspace & `[workspace.dependencies]` ([Cargo.toml](file:///home/llong2195/Desktop/dev/auto-flow/Cargo.toml))
  - Module & Crate visibility, `#![deny(unsafe_code)]` ([lib.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/lib.rs))
  - `struct`, `enum`, Pattern Matching (`match`, `let ... else`, `matches!`) ([execution.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/model/execution.rs), [event.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/model/event.rs))
  - Error Handling với `Result`, `Option`, `thiserror` ([error.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/error.rs))
  - Serialization với `serde` / `serde_json` (`#[serde(rename_all = "snake_case")]`, `#[serde(default)]`) ([workflow.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/model/workflow.rs))
  - Borrowing (`&Workflow`, `HashMap<&str, &WorkflowNode>`) & Lifetime elision trong Kahn's algorithm ([validation.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/validation.rs))
- **Đã triển khai (Milestone 02)**:
  - Traits (`NodeExecutor`, `NodeResolver`) & Trait Objects (`Arc<dyn NodeExecutor>`, `&dyn NodeResolver`) ([node.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/node.rs), [registry.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-nodes/src/registry.rs))
  - `#[async_trait]` và `Send + Sync` bounds ([node.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/node.rs))
  - `tokio::select!` (nhánh `biased`) & `CancellationToken` ([delay.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-nodes/src/nodes/delay.rs), [http_request.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-nodes/src/nodes/http_request.rs))
  - Deserialization strongly-typed config từ `serde_json::Value` ([condition.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-nodes/src/nodes/condition.rs), [log.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-nodes/src/nodes/log.rs))
- **Đã triển khai (Milestone 03)**:
  - Ownership (`async move`) qua `JoinSet::spawn` boundaries ([engine.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/engine.rs))
  - `tokio::task::JoinSet`, `JoinError` handling, `tokio::time::timeout` cancellation drain ([engine.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/engine.rs))
  - `tokio::sync::mpsc::Sender` cho `ExecutionEvent` ([engine.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/engine.rs))
  - Child `CancellationToken` tách biệt external cancel với fail-fast cancel ([engine.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/engine.rs))
- **Đã triển khai (Milestone 04)**:
  - SQLx `SqlitePool`, WAL mode, `foreign_keys = ON`, transactions & embedded migrations ([lib.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-storage/src/lib.rs), [workflow_repo.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-storage/src/workflow_repo.rs), [execution_repo.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-storage/src/execution_repo.rs))
  - Axum `Router`, Generic extractors (`State`, `Path`, `Query`, `Json`, `Bytes`) và `IntoResponse` ([routes/mod.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/routes/mod.rs), [error.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/error.rs))
  - `std::sync::Mutex` (không giữ guard qua `.await`), `tokio::spawn` background tasks & `broadcast::Sender` hub ([state.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/state.rs), [runner.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/runner.rs))
  - `#[tokio::main]` và `anyhow::Result` tại Composition Root ([main.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/main.rs))
- **Đã triển khai (Milestone 06)**:
  - `axum::response::sse::{Sse, Event, KeepAlive}` & `std::convert::Infallible` ([events.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/routes/events.rs))
  - `futures_util::stream::unfold` async stream & `broadcast::Receiver` (`RecvError::Lagged` / `RecvError::Closed` catch-up) ([events.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/routes/events.rs), [state.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/state.rs))
- **Tổng kết**: Toàn bộ 17 nhóm khái niệm Rust cốt lõi trong [RUST-CONCEPTS.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/learning/RUST-CONCEPTS.md) đều đã xuất hiện và được liên kết tới code thực tế.

---

## 7. Lịch sử cập nhật

| Ngày | Phiên bản / Mốc | Nội dung cập nhật |
| :--- | :--- | :--- |
| 2026-12-02 | Giai đoạn 0 | Khởi tạo `PROJECT-STATUS.md` và toàn bộ hệ thống tài liệu nền tảng cho AutoFlow (chưa triển khai source code). |
| 2026-12-02 | Milestone 01 | Hoàn thành Rust Workspace 4 crates và Domain Models + DAG Validation trong `autoflow-core` (12/12 unit tests pass). |
| 2026-12-02 | Milestone 02 | Hoàn thành `NodeExecutor`/`NodeResolver`, `NodeRegistry` và 5 MVP Nodes trong `autoflow-nodes` (33/33 tests toàn workspace pass). |
| 2026-12-02 | Milestone 03 | Hoàn thành `ExecutionEngine` trong `autoflow-core` với 6 integration tests (`engine_tests.rs`, 39/39 tests toàn workspace pass). |
| 2026-12-02 | Milestone 04 | Hoàn thành SQLite Persistence (`autoflow-storage`) và REST API + Runner (`autoflow-server`), 47/47 tests pass. |
| 2026-12-02 | Milestone 05 | Hoàn thành React Workflow Editor trong `frontend/` (`tsc -b && vite build` pass 0 lỗi, verified dev proxy tới `autoflow-server`). |
| 2026-12-02 | Milestone 06 | Hoàn thành SSE Realtime Integration & Finalization (52/52 Rust tests + Frontend build + live SSE E2E pass), MVP `COMPLETED`. |
