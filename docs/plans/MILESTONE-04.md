# MILESTONE-04: REST API và SQLite Persistence

## 1. Mục tiêu
Triển khai tầng lưu trữ bền vững bằng **SQLite (SQLx)** trong `autoflow-storage` và tầng **Application Layer + REST API (Axum)** trong `autoflow-server` (chưa bao gồm SSE stream endpoint, vốn thuộc `M6`).

---

## 2. Kết quả cần đạt
- `autoflow-storage` thực hiện migration tự động và đầy đủ CRUD cho `Workflow`, `Execution`, `NodeExecution`, `ExecutionEvent`.
- `autoflow-server` khởi chạy HTTP server, kết nối `ExecutionEngine` + `NodeRegistry` + `SqliteStorage`, hỗ trợ chạy Workflow ở background task, lưu toàn bộ lịch sử & kết quả từng Node vào SQLite, và cung cấp đầy đủ REST endpoints theo [API-SPEC.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/architecture/API-SPEC.md).

---

## 3. Phạm vi triển khai
- **Trong phạm vi**:
  - SQLite migration `0001_initial_schema.sql` khớp với [DATA-MODEL.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/architecture/DATA-MODEL.md).
  - `SqliteStorage`, `WorkflowRepository`, `ExecutionRepository` trong `autoflow-storage`.
  - Startup recovery: đánh dấu các execution kẹt ở `pending`/`running` thành `failed` khi server khởi động lại.
  - `AppState` (chứa storage, registry, engine, `active_executions` tokens, và chuẩn bị sẵn cấu trúc `event_channels` để `M6` gắn SSE stream).
  - Background Execution Runner + Event Consumer Task tiêu thụ `mpsc::Receiver<ExecutionEvent>` và persist xuống SQLite.
  - Toàn bộ REST API endpoints: `GET /api/health`, `GET /api/nodes`, CRUD `/api/workflows`, `POST /api/workflows/{id}/validate`, `POST /api/workflows/{id}/execute`, `GET /api/workflows/{id}/executions`, `GET /api/executions/{id}`, `POST /api/executions/{id}/cancel`.
  - Cấu hình `tracing-subscriber` và CORS cho phát triển Frontend ở `M5`.
- **Ngoài phạm vi**: SSE endpoint `GET /api/executions/{id}/events` (`M6`) và Frontend UI (`M5`).

---

## 4. Các công việc cụ thể
1. Thêm `sqlx`, `axum`, `tower-http`, `tracing-subscriber`, `anyhow` vào workspace / crate `Cargo.toml` tương ứng.
2. Trong `autoflow-storage`:
   - Tạo `migrations/0001_initial_schema.sql`.
   - Tạo `SqliteStorage::connect(database_url)` bật `PRAGMA foreign_keys = ON` và chạy `sqlx::migrate!()`.
   - Triển khai `WorkflowRepository` (create, list, get_by_id, update trong transaction, delete có kiểm tra running execution).
   - Triển khai `ExecutionRepository` (create_pending_execution + initial node_executions, apply_event để cập nhật `executions` + `node_executions` + insert `execution_events`, list_by_workflow, get_detail, list_events, cleanup_stale_executions).
3. Trong `autoflow-server`:
   - Tạo `src/state.rs`: `AppState`.
   - Tạo `src/error.rs`: `ApiError` implement `IntoResponse` theo chuẩn JSON error của `API-SPEC.md`.
   - Tạo `src/runner.rs`: hàm spawn `ExecutionEngine::execute` và Event Consumer Task (đồng thời có thể phát tiếp vào `broadcast::Sender` nếu có subscriber).
   - Tạo `src/routes/`: `health.rs`, `nodes.rs`, `workflows.rs`, `executions.rs`.
   - Tạo `src/main.rs`: khởi tạo logging, đọc `DATABASE_URL` / `AUTOFLOW_ADDR`, kết nối SQLite, chạy startup cleanup, dựng Axum Router + CORS layer.
4. Viết integration tests cho `autoflow-storage` (dùng SQLite `:memory:`) và `autoflow-server` (dùng `tower::ServiceExt::oneshot` hoặc test HTTP client).

---

## 5. Các file/module dự kiến tạo hoặc sửa
- `Cargo.toml` (bổ sung `sqlx`, `axum`, `tower-http`, `tracing-subscriber`, `anyhow`)
- `crates/autoflow-storage/Cargo.toml`
- `crates/autoflow-storage/migrations/0001_initial_schema.sql`
- `crates/autoflow-storage/src/lib.rs`
- `crates/autoflow-storage/src/error.rs`
- `crates/autoflow-storage/src/workflow_repo.rs`
- `crates/autoflow-storage/src/execution_repo.rs`
- `crates/autoflow-server/Cargo.toml`
- `crates/autoflow-server/src/main.rs`
- `crates/autoflow-server/src/state.rs`
- `crates/autoflow-server/src/error.rs`
- `crates/autoflow-server/src/runner.rs`
- `crates/autoflow-server/src/routes/mod.rs`
- `crates/autoflow-server/src/routes/health.rs`
- `crates/autoflow-server/src/routes/nodes.rs`
- `crates/autoflow-server/src/routes/workflows.rs`
- `crates/autoflow-server/src/routes/executions.rs`

---

## 6. Phụ thuộc
- Hoàn thành **Milestone 01**, **Milestone 02**, **Milestone 03**.

---

## 7. Tiêu chí nghiệm thu
- `cargo fmt --check`, `cargo clippy --workspace --all-targets -- -D warnings`, `cargo test --workspace` pass 100%.
- Khởi chạy được `cargo run -p autoflow-server` và gọi thử các REST endpoints bằng `curl` thành công: tạo workflow -> validate -> execute -> xem detail thấy output từng node -> cancel workflow có `delay` thành công.
- Dữ liệu vẫn còn nguyên trong file SQLite sau khi khởi động lại server.

---

## 8. Kế hoạch kiểm thử
- **Storage tests (`autoflow-storage`)**:
  - Migration chạy sạch trên `:memory:`.
  - CRUD workflow, cascade delete, transaction rollback khi dữ liệu lỗi.
  - Persist `Execution` và cập nhật qua chuỗi `ExecutionEvent`, truy vấn `get_detail` và `list_events`.
  - Test `cleanup_stale_executions` chuyển `running`/`pending` thành `failed`.
- **Server API integration tests (`autoflow-server`)**:
  - Test tất cả endpoints trong `API-SPEC.md` (trừ SSE) với cả happy path và error cases (`400`, `404`, `409`, `422`).
  - Test luồng End-to-End API: tạo workflow (`manual_trigger` -> `delay` -> `log`), execute nhận `202`, cancel nhận `202`, poll `GET /api/executions/{id}` xác nhận trạng thái `cancelled`.

---

## 9. Rủi ro
- **Rủi ro**: SQLite `SQLITE_BUSY` nếu nhiều tác vụ ghi đồng thời.
- *Giảm thiểu*: Dùng một Event Consumer Task tuần tự cho mỗi execution, bật SQLite WAL mode (`journal_mode = WAL`) và `busy_timeout` trên `SqliteConnectOptions`.

---

## 10. Kiến thức Rust liên quan
- `sqlx` (`SqlitePool`, transactions `pool.begin()`, `sqlx::query`).
- `axum` extractors (`State`, `Path`, `Query`, `Json`) và `IntoResponse`.
- `anyhow::Result` ở tầng `main.rs` kết hợp `thiserror` ở tầng storage/core.
- `Arc`, `std::sync::Mutex` / `tokio::sync::RwLock` trong `AppState`.
- `tokio::spawn` tách background execution ra khỏi HTTP request lifecycle.

---

## 11. Nội dung người dùng cần hiểu sau khi đọc source code
1. Cách `autoflow-server` đóng vai trò Composition Root kết nối 3 crate còn lại.
2. Cách chuyển lỗi Rust (`DomainError`, `StorageError`) thành JSON error chuẩn HTTP qua `IntoResponse`.
3. Cách bảo vệ SQLite bằng WAL mode, `foreign_keys = ON` và Transaction.
4. Tại sao `POST /execute` trả về `202 Accepted` ngay lập tức thay vì giữ HTTP connection chờ workflow chạy xong.
