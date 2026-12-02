# MILESTONE-02: Node Runtime và Registry

## 1. Mục tiêu
Xây dựng hợp đồng trừu tượng cho hệ thống Node trong `autoflow-core` và triển khai đầy đủ `NodeRegistry` cùng **5 loại Node MVP** trong `autoflow-nodes`.

---

## 2. Kết quả cần đạt
- `autoflow-core` định nghĩa xong `NodeExecutor`, `NodeResolver`, `NodeMetadata`, `NodeInput`, `NodeOutput`, `NodeContext`, `NodeError`.
- `WorkflowValidator` được bổ sung bước kiểm tra `node_type` và `validate_config` thông qua `&dyn NodeResolver`.
- `autoflow-nodes` cung cấp `NodeRegistry` và 5 nodes hoạt động độc lập: `manual_trigger`, `http_request`, `condition`, `delay`, `log`.

---

## 3. Phạm vi triển khai
- **Trong phạm vi**:
  - Module `autoflow_core::node` (traits & DTOs cho node execution).
  - Mở rộng `autoflow_core::validation` để kiểm tra thêm `NodeResolver` (tồn tại `node_type`, `source_handle` hợp lệ theo `output_ports`, và `validate_config`).
  - Triển khai `NodeRegistry` trong `autoflow-nodes`.
  - Triển khai helper nội suy chuỗi `{{input.*}}` và `{{nodes.<id>.*}}`.
  - Triển khai 5 nodes trong `crates/autoflow-nodes/src/nodes/`.
- **Ngoài phạm vi**: Vòng lặp điều phối DAG `ExecutionEngine` (`M3`), SQLite (`M4`), Axum API (`M4`).

---

## 4. Các công việc cụ thể
1. Thêm `async-trait` vào workspace dependencies và `autoflow-core`, `autoflow-nodes`; thêm `reqwest` vào `autoflow-nodes`.
2. Trong `autoflow-core/src/node.rs`:
   - Định nghĩa `NodeMetadata`, `NodeInput`, `NodeContext`, `NodeOutput`, `NodeError`.
   - Định nghĩa `#[async_trait] pub trait NodeExecutor: Send + Sync` và `pub trait NodeResolver: Send + Sync`.
3. Cập nhật `autoflow-core/src/validation.rs`: thêm `validate_workflow_with_resolver(&Workflow, &dyn NodeResolver)` kiểm tra `node_type`, `source_handle` (dựa vào `metadata().output_ports`) và `executor.validate_config(&node.config)`.
4. Trong `autoflow-nodes`:
   - Tạo `src/template.rs`: helper nội suy `{{...}}` trên chuỗi và trích xuất giá trị theo đường dẫn chấm (`a.b.c`) từ `serde_json::Value`.
   - Tạo `src/nodes/manual_trigger.rs`.
   - Tạo `src/nodes/http_request.rs` (dùng `reqwest::Client` chia sẻ và `tokio::select!` với `cancel_token`).
   - Tạo `src/nodes/condition.rs` (hỗ trợ `equals`, `not_equals`, `contains`, `gt`, `lt`, `exists`, `is_truthy`; trả về `active_port` là `"true"` hoặc `"false"`).
   - Tạo `src/nodes/delay.rs` (`tokio::time::sleep` + `tokio::select!` với `cancel_token`).
   - Tạo `src/nodes/log.rs` (`tracing` logs + pass-through output).
   - Tạo `src/registry.rs`: `NodeRegistry::new()`, `register()`, `with_default_nodes()`, triển khai `NodeResolver`.
5. Viết unit tests & async tests cho từng Node, template helper, validation với resolver, và `NodeRegistry`.

---

## 5. Các file/module dự kiến tạo hoặc sửa
- `Cargo.toml` (thêm `async-trait`, `reqwest` nếu chưa có)
- `crates/autoflow-core/src/node.rs` (mới)
- `crates/autoflow-core/src/lib.rs`, `error.rs`, `validation.rs` (cập nhật)
- `crates/autoflow-nodes/Cargo.toml`
- `crates/autoflow-nodes/src/lib.rs`
- `crates/autoflow-nodes/src/registry.rs`
- `crates/autoflow-nodes/src/template.rs`
- `crates/autoflow-nodes/src/nodes/mod.rs`
- `crates/autoflow-nodes/src/nodes/manual_trigger.rs`
- `crates/autoflow-nodes/src/nodes/http_request.rs`
- `crates/autoflow-nodes/src/nodes/condition.rs`
- `crates/autoflow-nodes/src/nodes/delay.rs`
- `crates/autoflow-nodes/src/nodes/log.rs`

---

## 6. Phụ thuộc
- Hoàn thành **Milestone 01**.

---

## 7. Tiêu chí nghiệm thu
- `cargo fmt --check`, `cargo clippy --workspace --all-targets -- -D warnings`, `cargo test --workspace` pass 100%.
- `autoflow-nodes` không có bất kỳ phụ thuộc nào vào `ExecutionEngine`, `autoflow-storage` hay `autoflow-server`.
- Thêm một fake node trong unit test và đăng ký vào `NodeRegistry` hoạt động trơn tru không cần sửa code khác.
- `delay` và `http_request` hủy được ngay lập tức khi gọi `cancel_token.cancel()`.

---

## 8. Kế hoạch kiểm thử
- **Registry tests**: Đăng ký đủ 5 node mặc định, tra cứu node tồn tại / không tồn tại, `list_metadata()`.
- **Template tests**: Nội suy `{{input.name}}`, `{{nodes.n1.body.id}}`, đường dẫn không tồn tại.
- **Node unit tests**:
  - `manual_trigger`: có payload và không có payload.
  - `condition`: kiểm thử các operator, các nhánh `"true"` / `"false"`, config lỗi.
  - `delay`: hoàn tất đúng thời gian ngắn (ví dụ 20ms) và bị hủy sớm khi `cancel_token.cancel()`.
  - `log`: verify output và validation khi thiếu `message`.
  - `http_request`: dùng một local mock HTTP listener (`tokio::net::TcpListener` hoặc `axum`/minimal test server trong `dev-dependencies`) để test GET/POST thật qua localhost và test cancellation/timeout mà không phụ thuộc internet ngoài!

---

## 9. Rủi ro
- **Rủi ro**: Test `http_request` gọi internet thật sẽ flaky khi offline.
- *Giảm thiểu*: Dùng local loopback mock HTTP server (`tokio::net::TcpListener` trong `dev-dependencies`) để unit test hoàn toàn deterministic và offline.

---

## 10. Kiến thức Rust liên quan
- `trait` và Trait Objects (`Arc<dyn NodeExecutor>`).
- `#[async_trait]` và bản chất `Pin<Box<dyn Future + Send>>`.
- `Send + Sync` bounds cho đa luồng Tokio.
- `tokio::select!` và `CancellationToken`.
- `serde_json::from_value::<Config>` để chuyển JSON động thành strongly-typed config.

---

## 11. Nội dung người dùng cần hiểu sau khi đọc source code
1. Tại sao dùng `Arc<dyn NodeExecutor>` thay vì `enum` hay generics thuần (Dependency Inversion).
2. Cách `#[async_trait]` giúp trait bất đồng bộ trở thành dyn-compatible.
3. Cách `tokio::select!` đua giữa tác vụ I/O/timer và tín hiệu hủy `CancellationToken`.
4. Cách giữ `autoflow-nodes` hoàn toàn độc lập với Engine.
