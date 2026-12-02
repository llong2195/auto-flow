# MILESTONE-01: Rust Workspace và Domain Models

## 1. Mục tiêu
Khởi tạo cấu trúc **Cargo Workspace** chuẩn Modular Monolith gồm 4 crates, đồng thời triển khai đầy đủ tầng **Domain Models**, **Domain Errors** và **DAG Validator** trong `autoflow-core` (chưa chứa `ExecutionEngine` hay Node cụ thể).

---

## 2. Kết quả cần đạt
- Toàn bộ Cargo Workspace biên dịch sạch, không warning, kiểm soát đúng hướng phụ thuộc.
- `autoflow-core` có đầy đủ models (`Workflow`, `WorkflowNode`, `WorkflowEdge`, `Execution`, `NodeExecution`, `ExecutionEvent`, các enum trạng thái) khớp với [DATA-MODEL.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/architecture/DATA-MODEL.md).
- `WorkflowValidator` kiểm tra được đồ thị rỗng, trùng ID, edge trỏ sai node, tự nối chính mình, cycle (Kahn's algorithm), điểm bắt đầu `manual_trigger` và node cô lập.

---

## 3. Phạm vi triển khai
- **Trong phạm vi**:
  - Tạo root `Cargo.toml` với `[workspace.dependencies]` và cấu hình workspace lints.
  - Tạo skeleton tối thiểu cho `autoflow-nodes`, `autoflow-storage`, `autoflow-server` để `cargo test --workspace` chạy được ngay.
  - Triển khai đầy đủ `error.rs`, `model/`, `validation.rs` trong `autoflow-core`.
  - Lưu ý: Tại M1, `WorkflowValidator` chỉ kiểm tra cấu trúc đồ thị (chưa gọi `NodeResolver` để validate `node_type`/`config` vì `NodeResolver` thuộc M2 — hoặc cung cấp hàm `validate_structure(&workflow)` độc lập, M2 sẽ bổ sung bước kiểm tra qua `NodeResolver`).
- **Ngoài phạm vi**: Node traits/implementations (`M2`), Execution Engine (`M3`), SQLite/Axum (`M4`), Frontend (`M5`).

---

## 4. Các công việc cụ thể
1. Tạo `Cargo.toml` gốc định nghĩa 4 workspace members và các shared dependencies (`serde`, `serde_json`, `thiserror`, `uuid`, `chrono`, `tokio`, `tokio-util`, `tracing`).
2. Tạo file `.gitignore` chuẩn cho Rust (`target/`, `*.db`, `node_modules/`).
3. Khởi tạo `crates/autoflow-nodes`, `crates/autoflow-storage`, `crates/autoflow-server` ở mức skeleton tối thiểu (`Cargo.toml` + `src/lib.rs` / `src/main.rs`).
4. Trong `autoflow-core`:
   - Tạo `src/error.rs`: `DomainError`, `ValidationError`, `ValidationIssue`.
   - Tạo `src/model/workflow.rs`: `Workflow`, `WorkflowNode`, `WorkflowEdge`.
   - Tạo `src/model/execution.rs`: `Execution`, `NodeExecution`, `ExecutionStatus`, `NodeExecutionStatus`.
   - Tạo `src/model/event.rs`: `ExecutionEvent`, `ExecutionEventType`.
   - Tạo `src/validation.rs`: `validate_workflow_structure(&Workflow)` dùng Kahn's algorithm để phát hiện cycle, kiểm tra ID duy nhất, edge hợp lệ, root `manual_trigger` và orphan nodes.
5. Viết bộ unit tests toàn diện cho serialization JSON và các ca validation hợp lệ / bất hợp lệ.

---

## 5. Các file/module dự kiến tạo hoặc sửa
- `.gitignore`
- `Cargo.toml`
- `crates/autoflow-core/Cargo.toml`
- `crates/autoflow-core/src/lib.rs`
- `crates/autoflow-core/src/error.rs`
- `crates/autoflow-core/src/model/mod.rs`
- `crates/autoflow-core/src/model/workflow.rs`
- `crates/autoflow-core/src/model/execution.rs`
- `crates/autoflow-core/src/model/event.rs`
- `crates/autoflow-core/src/validation.rs`
- Skeleton `Cargo.toml` + `src/lib.rs` cho `autoflow-nodes`, `autoflow-storage` và `src/main.rs` cho `autoflow-server`.

---

## 6. Phụ thuộc
- Giai đoạn 0 (bộ tài liệu kiến trúc và `DATA-MODEL.md`, `WORKFLOW-ENGINE.md`) đã hoàn tất.

---

## 7. Tiêu chí nghiệm thu
- `cargo fmt --check` pass.
- `cargo clippy --workspace --all-targets -- -D warnings` pass (0 warnings).
- `cargo test --workspace` pass 100% các unit test của `autoflow-core`.
- `autoflow-core/Cargo.toml` không chứa `axum`, `sqlx`, `reqwest` hay tham chiếu tới 3 crate còn lại.
- Không sử dụng `unsafe` và không dùng `.unwrap()`/`.expect()` trong production code của `autoflow-core`.

---

## 8. Kế hoạch kiểm thử
Unit tests trong `autoflow-core`:
- Serialize/Deserialize `Workflow`, `ExecutionStatus`, `NodeExecutionStatus`, `ExecutionEvent` sang JSON và ngược lại.
- DAG hợp lệ (tuyến tính, rẽ nhánh kim cương diamond DAG).
- DAG lỗi: đồ thị rỗng, trùng node ID, trùng edge ID, self-loop (`A -> A`), chu trình 2 hoặc 3 node (`A -> B -> C -> A`), edge trỏ tới node không tồn tại, thiếu `manual_trigger`, có edge đi vào `manual_trigger`, có node cô lập `in_degree == 0` không phải trigger.

---

## 9. Rủi ro
- **Rủi ro nhẹ**: Định nghĩa trường JSON khác với `API-SPEC.md` hoặc `DATA-MODEL.md`.
- *Giảm thiểu*: Đối chiếu trực tiếp tên field (`snake_case`) với `API-SPEC.md` và `DATA-MODEL.md` trước khi chốt structs.

---

## 10. Kiến thức Rust liên quan
- Cargo Workspace & `[workspace.dependencies]`.
- Module system (`mod`, `pub`, `pub mod`).
- `struct`, `enum`, `#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]`.
- `#[serde(rename_all = "snake_case")]`.
- `thiserror` và `Result<T, E>` với toán tử `?`.
- Collections: `HashMap`, `HashSet`, `VecDeque` cho Kahn's algorithm.
- Borrowing (`&Workflow`, `&[WorkflowEdge]`) và Iterators.

---

## 11. Nội dung người dùng cần hiểu sau khi đọc source code
1. Cách Cargo Workspace ngăn phụ thuộc vòng giữa các crates.
2. Tại sao biểu diễn trạng thái bằng `enum` an toàn hơn `String`.
3. Cách Kahn's algorithm vừa kiểm tra chu trình DAG vừa xác định được các node gốc (`in_degree == 0`).
4. Cách `#[cfg(test)] mod tests` hoạt động trong Rust.
