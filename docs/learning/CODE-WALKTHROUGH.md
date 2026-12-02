# CODE-WALKTHROUGH.md — Hướng dẫn đọc Source Code theo Milestone

Tài liệu này là bản đồ dẫn đường dành cho bạn để đọc, hiểu và học Rust từ source code thực tế của AutoFlow.

> **Trạng thái hiện tại**: Đã hoàn thành toàn bộ **6/6 Milestones** của AutoFlow MVP (Rust Backend + React Frontend + SSE Realtime). Dưới đây là bản đồ đọc toàn bộ codebase từ Domain cốt lõi đến Giao diện.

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

## Milestone 03: DAG Execution Engine `[ĐÃ TRIỂN KHAI]`

- **Mục tiêu đọc hiểu**: Hiểu trái tim bất đồng bộ của AutoFlow — cách `ExecutionEngine` dùng `JoinSet`, Kahn's ready-queue, `CancellationToken` cha/con và `mpsc` channel để điều phối toàn bộ DAG thuần túy trong bộ nhớ.

### Thứ tự đọc file khuyến nghị
1. [crates/autoflow-core/src/error.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/error.rs) — `EngineError` (tách riêng lỗi trước/ngoài runtime như `Validation`, `EventChannelClosed` với lỗi thực thi của từng Node).
2. [crates/autoflow-core/src/engine.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/engine.rs) — Đọc theo thứ tự từ trên xuống dưới:
   - `ExecutionEngine::execute` (validate $\rightarrow$ khởi tạo `ExecutionRuntime` $\rightarrow$ `runtime.run`).
   - `ExecutionRuntime::run` (vòng lặp `tokio::select!` giữa `external_cancel.cancelled()` và `join_set.join_next()`).
   - `on_node_completed` + `propagate_skips_and_find_ready` (phân giải cạnh `Activated`/`Deactivated` và lan truyền `Skipped`).
   - `spawn_node` + `build_node_input` (chuẩn bị dữ liệu 1 cha / nhiều cha fan-in và spawn vào `JoinSet`).
   - `drain_inflight_tasks` + `cancel_remaining_nodes` (dọn sạch các task đang chạy khi bị fail-fast hoặc cancel).
3. [crates/autoflow-core/tests/engine_tests.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/tests/engine_tests.rs) — 6 integration tests với các fake nodes (`BarrierNode` chứng minh chạy song song thực sự, `BranchNode`, `FailNode`, `SlowCancellableNode`).

### Giải thích chi tiết cho người đọc code
- **Ownership & `async move` khi spawn vào `JoinSet`**:
  - Mỗi task trong `JoinSet::spawn` có thể chạy độc lập trên các worker thread khác nhau của Tokio, do đó closure `async move` bắt buộc phải sở hữu dữ liệu (`'static`): `executor` (`Arc<dyn NodeExecutor>` được clone rẻ), `ctx` (`NodeContext`), `input` (`NodeInput`), và `owned_node_id` (`String`).
  - Bảng `ExecutionRuntime` không bị chia sẻ qua `Mutex` giữa các task; thay vào đó, mỗi task chỉ trả về `(node_id, Result<NodeOutput, NodeError>)` khi xong, và duy nhất vòng lặp chính trong `run()` cập nhật `node_statuses`, `outputs`, `edge_states` và phát `ExecutionEvent` tuần tự! Cách thiết kế **single-owner event loop** này loại bỏ hoàn toàn race condition.
- **Tách biệt External Cancel và Fail-Fast bằng `child_token()`**:
  - `active_cancel = external_cancel.child_token()`.
  - Khi user hủy từ bên ngoài (`external_cancel.cancel()`), cả hai token cùng bật.
  - Khi một node lỗi (`first_error`), Engine chỉ gọi `active_cancel.cancel()` để dừng các nhánh song song khác mà **không** làm `external_cancel.is_cancelled()` trở thành `true`. Nhờ đó lúc kết thúc, Engine biết chính xác phải trả `ExecutionStatus::Failed` chứ không nhầm thành `Cancelled`.
- **Ranh giới sạch với DB/HTTP**:
  - `ExecutionEngine` chỉ gọi `event_tx.send(event).await`. Ở Milestone 04, `autoflow-server` sẽ lắng nghe đầu `mpsc::Receiver` để ghi xuống SQLite và broadcast lên SSE.

---

## Milestone 04: REST API và SQLite Persistence `[ĐÃ TRIỂN KHAI]`

- **Mục tiêu đọc hiểu**: Hiểu cách SQLx giao tiếp an toàn với SQLite qua Transaction, cách `autoflow-server` đóng vai trò Composition Root kết nối 3 crates kia, cách xử lý lỗi thống nhất qua `IntoResponse` và cách chạy nền bằng `tokio::spawn`.

### Thứ tự đọc file khuyến nghị
1. [crates/autoflow-storage/migrations/0001_initial_schema.sql](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-storage/migrations/0001_initial_schema.sql) — 6 bảng SQLite với `ON DELETE CASCADE` và indexes.
2. [crates/autoflow-storage/src/error.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-storage/src/error.rs) và [lib.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-storage/src/lib.rs) — `SqliteStorage::connect` cấu hình `foreign_keys(true)`, WAL mode, và embedded `sqlx::migrate!()`.
3. [crates/autoflow-storage/src/workflow_repo.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-storage/src/workflow_repo.rs) — `WorkflowRepository` CRUD trong transaction và chặn xóa workflow đang có execution chạy.
4. [crates/autoflow-storage/src/execution_repo.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-storage/src/execution_repo.rs) — `ExecutionRepository::apply_event` chiếu các `ExecutionEvent` vào `executions`/`node_executions` và `cleanup_stale_executions`.
5. [crates/autoflow-server/src/state.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/state.rs) & [error.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/error.rs) — `AppState` (`Mutex` cho `active_executions` & `event_channels`) và `ApiError` implement `IntoResponse`.
6. [crates/autoflow-server/src/runner.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/runner.rs) — `spawn_execution` tách 2 background tasks: Engine Task và Event Consumer Task.
7. `crates/autoflow-server/src/routes/`: [mod.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/routes/mod.rs), [health.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/routes/health.rs), [nodes.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/routes/nodes.rs), [workflows.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/routes/workflows.rs), [executions.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/routes/executions.rs).
8. [crates/autoflow-server/src/main.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/main.rs) — Composition Root, startup cleanup, graceful shutdown.
9. Integration tests: [storage_tests.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-storage/tests/storage_tests.rs) và [api_tests.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/tests/api_tests.rs).

### Giải thích chi tiết cho người đọc code
- **SQLite an toàn trong môi trường Async (`autoflow-storage`)**:
  - `SqliteStorage::connect` bật `foreign_keys(true)` (mặc định SQLite tắt!) và `SqliteJournalMode::Wal` + `busy_timeout(5s)` để đọc/ghi song song mượt mà hơn. Với `:memory:`, `max_connections = 1` vì mỗi connection in-memory trong SQLite là một DB riêng biệt.
  - Mọi cập nhật nhiều bảng (`create`, `update`, `create_pending`, `apply_event`) đều gói trong `sqlx::Transaction`, tự rollback nếu gặp lỗi khóa ngoại hoặc JSON.
- **`std::sync::Mutex` trong Async Code (`AppState`)**:
  - `active_executions` và `event_channels` dùng `std::sync::Mutex` bọc trong helper ngắn (`insert_active`, `remove_active`, `cancel_token`). Vì guard được nhả ngay sau thao tác `HashMap` đồng bộ và **không bao giờ giữ qua `.await`**, dùng `std::sync::Mutex` nhanh và gọn hơn `tokio::sync::Mutex`.
- **Tại sao `POST /execute` trả `202 Accepted` ngay lập tức**:
  - Handler chỉ ghi bản ghi `pending` xuống SQLite, đăng ký `CancellationToken` vào `AppState`, rồi dùng `tokio::spawn` tách Engine Task và Event Consumer Task chạy nền. Nhờ đó HTTP request không bị timeout dù Workflow có `delay` dài hay nhiều `http_request` nối tiếp.
  - Event Consumer Task đọc từng event theo thứ tự `event_seq` từ `mpsc::Receiver`, ghi xuống SQLite tuần tự (tránh tranh chấp ghi DB giữa các node song song) rồi đẩy tiếp vào `broadcast_tx` (sẵn sàng cho SSE ở Milestone 06).

---

## Milestone 05: React Workflow Editor `[ĐÃ TRIỂN KHAI]`

- **Mục tiêu đọc hiểu**: Hiểu cách Frontend TypeScript ánh xạ 1-1 với JSON DTOs của Rust backend, cách tách Server State (TanStack Query) khỏi Editor UI State (Zustand), và cách React Flow biểu diễn node/handle (`true`/`false`).

### Thứ tự đọc file khuyến nghị
1. [frontend/vite.config.ts](file:///home/llong2195/Desktop/dev/auto-flow/frontend/vite.config.ts) & [package.json](file:///home/llong2195/Desktop/dev/auto-flow/frontend/package.json) — Cấu hình Vite proxy `/api` trỏ tới `http://127.0.0.1:3000`.
2. [frontend/src/types/autoflow.ts](file:///home/llong2195/Desktop/dev/auto-flow/frontend/src/types/autoflow.ts) — Interface TypeScript khớp 1-1 với Serde structs trong `autoflow-core`/`autoflow-server`.
3. [frontend/src/utils/flowAdapter.ts](file:///home/llong2195/Desktop/dev/auto-flow/frontend/src/utils/flowAdapter.ts) — Adapter thuần túy chuyển đổi qua lại giữa `WorkflowNode`/`WorkflowEdge` và React Flow `Node`/`Edge`.
4. [frontend/src/api/client.ts](file:///home/llong2195/Desktop/dev/auto-flow/frontend/src/api/client.ts) & [hooks.ts](file:///home/llong2195/Desktop/dev/auto-flow/frontend/src/api/hooks.ts) — REST fetch wrapper + `ApiClientError` và TanStack Query hooks.
5. [frontend/src/store/editorStore.ts](file:///home/llong2195/Desktop/dev/auto-flow/frontend/src/store/editorStore.ts) — Zustand store quản lý `nodes`, `edges`, `selectedNodeId`, `dirty`, `validationIssues`.
6. Components UI: [WorkflowSidebar.tsx](file:///home/llong2195/Desktop/dev/auto-flow/frontend/src/components/WorkflowSidebar.tsx), [NodePalette.tsx](file:///home/llong2195/Desktop/dev/auto-flow/frontend/src/components/NodePalette.tsx), [CustomNode.tsx](file:///home/llong2195/Desktop/dev/auto-flow/frontend/src/components/CustomNode.tsx), [WorkflowCanvas.tsx](file:///home/llong2195/Desktop/dev/auto-flow/frontend/src/components/WorkflowCanvas.tsx), [NodeInspector.tsx](file:///home/llong2195/Desktop/dev/auto-flow/frontend/src/components/NodeInspector.tsx), [ExecutionPanel.tsx](file:///home/llong2195/Desktop/dev/auto-flow/frontend/src/components/ExecutionPanel.tsx) và [App.tsx](file:///home/llong2195/Desktop/dev/auto-flow/frontend/src/App.tsx).

### Giải thích chi tiết cho người đọc code
- **Phân tách Server State vs Editor State**:
  - **TanStack Query** (`hooks.ts`) giữ cache dữ liệu từ SQLite (`/api/workflows`, `/api/nodes`, `/api/executions/*`). Khi tạo/sửa/xóa/execute thành công, `invalidateQueries` tự động làm mới danh sách.
  - **Zustand** (`editorStore.ts`) giữ bản nháp đang kéo thả trên canvas (`dirty = true`) để thao tác mượt 60fps mà không gửi HTTP request sau từng pixel kéo chuột. Khi bấm **Save**, **Validate** hoặc **Execute**, `flowAdapter` chuyển đổi `nodes`/`edges` từ React Flow thành `UpsertWorkflowRequest` gửi lên Rust backend.
- **Dynamic Node Catalog**:
  - `NodePalette` và `CustomNode` không hardcode danh sách node; cả hai đọc từ `useNodeCatalog()` (`GET /api/nodes`) để biết `category`, `display_name`, `description` và `output_ports` (`["true", "false"]` cho `condition`).

---

## Milestone 06: Realtime Integration và Finalization `[ĐÃ TRIỂN KHAI]`

- **Mục tiêu đọc hiểu**: Hiểu cơ chế kết hợp `tokio::sync::broadcast` + DB Replay để stream SSE đáng tin cậy từ Rust Backend lên React Flow UI mà không mất hay lặp sự kiện.

### Thứ tự đọc file khuyến nghị
1. [crates/autoflow-server/src/state.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/state.rs) & [runner.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/runner.rs) — Xem cách `subscribe_events` lấy `broadcast::Receiver` từ `event_channels`, và Event Consumer đẩy sự kiện vào `broadcast_tx` ngay sau khi persist SQLite.
2. [crates/autoflow-server/src/routes/events.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/routes/events.rs) — Trái tim SSE: `stream_execution_events`, `SseStreamState`, `next_sse_event` (`stream::unfold`), `load_missed_events_from_db`.
3. [crates/autoflow-server/tests/sse_tests.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/tests/sse_tests.rs) — 5 integration tests kiểm chứng live stream, replay sau khi hoàn thành, E2E 5-Node, live cancel và HTTP failure.
4. [frontend/src/hooks/useExecutionEvents.ts](file:///home/llong2195/Desktop/dev/auto-flow/frontend/src/hooks/useExecutionEvents.ts) — `EventSource` lắng nghe 9 event types và đóng kết nối sạch sẽ khi nhận terminal event.
5. [frontend/src/store/editorStore.ts](file:///home/llong2195/Desktop/dev/auto-flow/frontend/src/store/editorStore.ts), [CustomNode.tsx](file:///home/llong2195/Desktop/dev/auto-flow/frontend/src/components/CustomNode.tsx) và [ExecutionPanel.tsx](file:///home/llong2195/Desktop/dev/auto-flow/frontend/src/components/ExecutionPanel.tsx) — Cập nhật màu viền/badge trực tiếp trên từng Node và Live Event Timeline.

### Giải thích chi tiết cho người đọc code
- **Phân biệt `mpsc` vs `broadcast` trong AutoFlow**:
  - `mpsc` (*Multi-Producer, Single-Consumer*): Dùng giữa `ExecutionEngine` $\rightarrow$ Event Consumer Task (`runner.rs`) vì chỉ có 1 consumer duy nhất được phép ghi tuần tự xuống SQLite.
  - `broadcast` (*Multi-Producer, Multi-Consumer*): Dùng giữa Event Consumer Task $\rightarrow$ các kết nối SSE (`events.rs`) để nhiều client/tab trình duyệt cùng theo dõi đồng thời một Execution.
- **Kỹ thuật "Subscribe before Replay + Deduplicate by `event_seq`"**:
  - Handler gọi `state.subscribe_events(id)` **trước** khi query `list_events(id)` từ SQLite.
  - Mọi sự kiện lịch sử trong DB được đẩy qua `pending_replay` trước; khi đọc tiếp từ `broadcast_rx`, các event có `event_seq <= last_sent_seq` bị bỏ qua (chống trùng lặp).
  - Nếu `broadcast_rx.recv()` gặp `RecvError::Lagged` hoặc `RecvError::Closed`, `load_missed_events_from_db` truy vấn bù phần `event_seq > last_sent_seq` từ SQLite để bảo đảm không bao giờ mất terminal event.
- **`stream::unfold` & `Infallible`**:
  - `futures_util::stream::unfold` biến hàm `async fn next_sse_event(SseStreamState)` thành một async `Stream<Item = Result<Event, Infallible>>` không cần spawn thêm task phụ nào cho mỗi client; khi client ngắt kết nối, Axum drop `Stream` và `broadcast::Receiver` tự hủy theo quy tắc Ownership.
