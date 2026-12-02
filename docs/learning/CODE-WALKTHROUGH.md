# CODE-WALKTHROUGH.md — Hướng dẫn đọc Source Code theo Milestone

Tài liệu này là bản đồ dẫn đường dành cho bạn để đọc, hiểu và học Rust từ source code thực tế của AutoFlow.

> **Trạng thái hiện tại**: Đã hoàn thành **Milestone 01** (`autoflow-core` models/validation) và **Milestone 02** (`autoflow-core::node` + `autoflow-nodes`). Các Milestone 03–06 vẫn ở trạng thái khung kế hoạch. Sau mỗi Milestone tiếp theo, AI sẽ tiếp tục cập nhật hướng dẫn đọc code chi tiết vào tài liệu này.

---

## Cách sử dụng tài liệu này sau mỗi Milestone

1. Mở mục Milestone vừa hoàn thành bên dưới.
2. Đọc các file đúng theo **thứ tự khuyến nghị** (thường đi từ dữ liệu/model $\rightarrow$ logic cốt lõi $\rightarrow$ test kiểm chứng).
3. Khi gặp từ khóa hoặc pattern Rust mới, đối chiếu nhanh với [RUST-CONCEPTS.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/learning/RUST-CONCEPTS.md) và [GLOSSARY.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/learning/GLOSSARY.md).

---

## Milestone 01: Rust Workspace và Domain Models `[ĐÃ TRIỂN KHAI]`

- **Mục tiêu đọc hiểu**: Hiểu cách tổ chức Cargo Workspace 4 crates (tách dependency một chiều) và cách mô hình hóa DAG Workflow, Execution State, Error và Kahn's Validation trong `autoflow-core`.

### Thứ tự đọc file khuyến nghị
1. [Cargo.toml](file:///home/llong2195/Desktop/dev/auto-flow/Cargo.toml) — Cấu hình Cargo Workspace (`edition = "2024"`, `[workspace.dependencies]`).
2. [crates/autoflow-core/Cargo.toml](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/Cargo.toml) và [lib.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/lib.rs) — Ranh giới crate lõi (`#![deny(unsafe_code)]`, hoàn toàn không phụ thuộc Axum/SQLx/Reqwest).
3. [crates/autoflow-core/src/error.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/error.rs) — `ValidationErrorCode`, `ValidationIssue`, `ValidationError`, `DomainError` với `thiserror`.
4. [crates/autoflow-core/src/model/workflow.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/model/workflow.rs) — `Workflow`, `WorkflowNode`, `WorkflowEdge` và các serde defaults.
5. [crates/autoflow-core/src/model/execution.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/model/execution.rs) — `ExecutionStatus`, `NodeExecutionStatus` (và helper `is_terminal`, `FromStr`, `Display`), `Execution`, `NodeExecution`.
6. [crates/autoflow-core/src/model/event.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/model/event.rs) — `ExecutionEventType` và `ExecutionEvent` (`event_seq`).
7. [crates/autoflow-core/src/model/mod.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/model/mod.rs) — Re-exports và unit tests JSON roundtrip.
8. [crates/autoflow-core/src/validation.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/validation.rs) — `validate_workflow_structure(&Workflow)` + 9 unit tests cho DAG hợp lệ và các ca lỗi.
9. Skeleton wiring tại [autoflow-nodes/src/lib.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-nodes/src/lib.rs), [autoflow-storage/src/lib.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-storage/src/lib.rs), [autoflow-server/src/main.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/main.rs).

### Giải thích chi tiết cho người đọc code
- **Trách nhiệm từng module**:
  - `model/*`: Biểu diễn thuần túy dữ liệu miền nghiệp vụ (`Workflow`, `Execution`, `ExecutionEvent`), không chứa I/O hay logic runtime.
  - `error.rs`: Chuẩn hóa lỗi ở tầng thư viện bằng `thiserror` (`ValidationError` gom nhiều `ValidationIssue` cùng lúc thay vì dừng ở lỗi đầu tiên).
  - `validation.rs`: Kiểm tra đồ thị có phải DAG hợp lệ với điểm bắt đầu `manual_trigger` hay không.
- **Luồng thực thi của `validate_workflow_structure(workflow: &Workflow)`**:
  1. Kiểm tra rỗng (`workflow.nodes.is_empty()`) $\rightarrow$ trả về ngay `EmptyWorkflow`.
  2. `collect_unique_nodes` duyệt `&workflow.nodes`, tạo `HashMap<&str, &WorkflowNode>` (phát hiện ID rỗng và ID trùng).
  3. `collect_valid_edges` kiểm tra ID cạnh, kiểm tra node đầu/cuối tồn tại, phát hiện `SelfLoop`.
  4. `check_trigger_and_dag` tính `in_degree` và danh sách kề (`adjacency`), kiểm tra có ít nhất 1 `manual_trigger` có `in_degree == 0` và không có `OrphanRootNode`, rồi chạy vòng lặp **Kahn's algorithm** với `VecDeque`: nếu số đỉnh duyệt được `< node_map.len()`, thu thập các đỉnh còn `in_degree > 0` và báo `CycleDetected`.
- **Ownership & Borrowing trong M1**:
  - Hàm `validate_workflow_structure(workflow: &Workflow)` chỉ **mượn đọc** (`&Workflow`). Tất cả `HashMap<&'a str, &'a WorkflowNode>` và `Vec<&'a WorkflowEdge>` bên trong các helper đều mượn trực tiếp string slices từ `workflow`, **không cấp phát hay clone `String` nào** trong suốt quá trình kiểm tra đồ thị!
  - Các constructor như `Workflow::new` và `ValidationIssue::new` nhận `impl Into<String>` để caller truyền `&str` hay `String` đều gọn.
- **Quyết định thiết kế đã áp dụng**:
  - Tách `validate_workflow_structure` (M1) khỏi kiểm tra `NodeResolver` (M2) giúp giữ `autoflow-core` ở M1 tối giản nhất có thể.
  - Dùng `#[serde(rename_all = "snake_case")]` cho các status/event enums và `#[serde(rename_all = "SCREAMING_SNAKE_CASE")]` cho `ValidationErrorCode` để khớp 100% hợp đồng JSON tại `API-SPEC.md`.
  - Lưu `node_type` và `node_label` dạng snapshot trên `NodeExecution` để lịch sử chạy không bị mất thông tin nếu workflow bị chỉnh sửa sau đó.

---

## Milestone 02: Node Runtime và Registry `[ĐÃ TRIỂN KHAI]`

- **Mục tiêu đọc hiểu**: Hiểu cách tách rời Node Implementations khỏi `ExecutionEngine` bằng Dependency Inversion (`NodeExecutor`, `NodeResolver`, `Arc<dyn NodeExecutor>`), cách chuyển JSON động thành typed config, và cách xử lý hủy ngang (`CancellationToken` + `tokio::select!`).

### Thứ tự đọc file khuyến nghị
1. [crates/autoflow-core/src/node.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/node.rs) — Hợp đồng cốt lõi: `NodeMetadata`, `NodeInput`, `NodeContext`, `NodeOutput`, `NodeError`, `NodeExecutor`, `NodeResolver`.
2. [crates/autoflow-core/src/validation.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/validation.rs) — Xem cách `validate_workflow_with_resolver` tái sử dụng `validate_structure_into` và kiểm tra thêm `node_type`, `validate_config`, `source_handle`.
3. [crates/autoflow-nodes/Cargo.toml](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-nodes/Cargo.toml) & [lib.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-nodes/src/lib.rs) — Xác nhận `autoflow-nodes` không chứa bất kỳ tham chiếu nào tới `ExecutionEngine`, SQLite hay Axum.
4. [crates/autoflow-nodes/src/template.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-nodes/src/template.rs) — Hàm `extract_path` và `resolve_template` / `resolve_json_templates`.
5. [crates/autoflow-nodes/src/registry.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-nodes/src/registry.rs) — `NodeRegistry` lưu `HashMap<String, Arc<dyn NodeExecutor>>` và triển khai `NodeResolver`.
6. Các Node từ đơn giản tới bất đồng bộ phức tạp hơn:
   - [manual_trigger.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-nodes/src/nodes/manual_trigger.rs)
   - [log.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-nodes/src/nodes/log.rs)
   - [condition.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-nodes/src/nodes/condition.rs)
   - [delay.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-nodes/src/nodes/delay.rs)
   - [http_request.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-nodes/src/nodes/http_request.rs)
7. [crates/autoflow-nodes/tests/registry_validation_test.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-nodes/tests/registry_validation_test.rs) — Integration test kiểm tra workflow 5 nodes qua `NodeRegistry`.

### Giải thích chi tiết cho người đọc code
- **Dependency Inversion & Trait Objects**:
  - `autoflow-core` không biết `HttpRequestNode` hay `reqwest` tồn tại; nó chỉ biết `NodeExecutor` và `NodeResolver` trong `node.rs`.
  - `NodeRegistry` dùng `HashMap<String, Arc<dyn NodeExecutor>>` để chứa đồng thời 5 kiểu struct khác nhau và chia sẻ chúng qua nhiều Tokio task mà không cần clone struct (chỉ tăng atomic refcount của `Arc`, giữ nguyên connection pool của `reqwest::Client`).
  - `#[async_trait]` biến hàm `async fn execute(&self, ...)` thành hàm trả về `Pin<Box<dyn Future<Output = Result<NodeOutput, NodeError>> + Send + '_>>`, giúp `NodeExecutor` dùng được như `dyn NodeExecutor`.
- **Ownership & Async trong từng Node**:
  - `NodeContext` và `NodeInput` được truyền theo giá trị (*owned*) vì khi sang M3, `ExecutionEngine` sẽ spawn mỗi node vào một Tokio task riêng (`JoinSet::spawn` đòi hỏi `'static`).
  - Trong `DelayNode` và `HttpRequestNode`, `tokio::select! { biased; _ = ctx.cancel_token.cancelled() => ..., _ = work => ... }` đua giữa tín hiệu hủy và tác vụ ngủ/mạng; từ khóa `biased` ưu tiên kiểm tra nhánh cancel trước nếu cả hai cùng sẵn sàng.
- **Typed Config từ JSON động**:
  - Mỗi Node định nghĩa struct config riêng (`DelayConfig`, `ConditionConfig`, `HttpRequestConfig`, `LogConfig`, `ManualTriggerConfig`) và dùng `serde_json::from_value` trong một hàm `parse_and_validate` dùng chung cho cả `validate_config` và `execute`, tránh lặp code kiểm tra.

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
