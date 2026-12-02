# MILESTONE-03: DAG Execution Engine

## 1. Mục tiêu
Triển khai `ExecutionEngine` trong `autoflow-core` để thực thi hoàn chỉnh một Workflow DAG trong bộ nhớ: lập lịch theo phụ thuộc, chạy song song các nhánh độc lập, rẽ nhánh `condition`, lan truyền `Skipped`, truyền dữ liệu giữa các Node, xử lý lỗi Fail-Fast, hủy bằng `CancellationToken` và phát `ExecutionEvent` có thứ tự.

---

## 2. Kết quả cần đạt
- `ExecutionEngine` chạy được bất kỳ Workflow DAG hợp lệ nào với bất kỳ `Arc<dyn NodeResolver>` nào.
- Phát ra chuỗi `ExecutionEvent` nhất quán (`event_seq` tăng dần từ 1) qua `tokio::sync::mpsc::Sender<ExecutionEvent>`.
- Đạt độ phủ kiểm thử cao cho các kịch bản phức tạp (song song, rẽ nhánh, hội tụ nhánh, lỗi giữa chừng, hủy giữa chừng).

---

## 3. Phạm vi triển khai
- **Trong phạm vi**:
  - Module `autoflow_core::engine` (`ExecutionEngine`, `ExecutionResult`, internal graph & edge state tracking).
  - Integration tests trong `autoflow-core/tests/` dùng Fake/Mock `NodeExecutor` và `NodeRegistry` thực tế (hoặc mock resolver trong `autoflow-core` + integration test kết hợp `autoflow-nodes` nếu đặt ở workspace test — lưu ý giữ `autoflow-core` không phụ thuộc `autoflow-nodes` ở `[dependencies]`, chỉ dùng fake nodes ngay trong tests của `autoflow-core`!).
- **Ngoài phạm vi**: SQLite persistence (`M4`), REST API (`M4`), SSE (`M6`), Frontend (`M5`).

---

## 4. Các công việc cụ thể
1. Thiết kế cấu trúc `ExecutionEngine` trong `crates/autoflow-core/src/engine.rs` (hoặc `engine/`):
   - Constructor nhận `resolver: Arc<dyn NodeResolver>`.
   - Method `pub async fn execute(&self, execution_id: Uuid, workflow: &Workflow, trigger_payload: serde_json::Value, cancel_token: CancellationToken, event_tx: mpsc::Sender<ExecutionEvent>) -> Result<ExecutionSummary, EngineError>`.
2. Xây dựng internal state cho một lần chạy:
   - Validate workflow với `self.resolver` trước khi chạy.
   - Bảng trạng thái edge: `Unresolved`, `Activated`, `Deactivated`.
   - Bảng trạng thái node: `Pending`, `Running`, `Completed`, `Failed`, `Skipped`, `Cancelled`.
   - Bảng `outputs: HashMap<String, serde_json::Value>` lưu kết quả các node đã hoàn thành.
   - Bộ đếm `event_seq: u64` phát `ExecutionEvent` qua `event_tx`.
3. Triển khai vòng lặp điều phối bằng `tokio::task::JoinSet`:
   - Spawn tất cả node gốc (`manual_trigger`, in-degree == 0) vào `JoinSet`.
   - Dùng `tokio::select!` chờ task tiếp theo hoàn thành từ `JoinSet` HOẶC `cancel_token.cancelled()`.
   - Khi node xong `Ok(output)`: lưu output, kích hoạt edges có `source_handle == output.active_port`, hủy kích hoạt edges còn lại; kiểm tra các node đích: nếu đủ điều kiện thì spawn, nếu tất cả incoming edges đều `Deactivated` thì đánh dấu `Skipped` và lan truyền đệ quy/queue `Skipped`.
   - Khi node xong `Err(NodeError)`: nếu không phải do cancel, ghi nhận `first_error`, phát `NodeFailed`, kích hoạt `internal_cancel_token.cancel()`, chờ dọn các task còn lại và kết thúc với `ExecutionFailed`.
   - Khi bị cancel: `join_set.abort_all()` hoặc chờ tasks thoát sau cancel signal, chuyển các node `Pending`/`Running` sang `Cancelled`, phát `NodeCancelled` & `ExecutionCancelled`.
4. Viết bộ tests phong phú kiểm chứng mọi trường hợp biên.

---

## 5. Các file/module dự kiến tạo hoặc sửa
- `crates/autoflow-core/src/engine.rs` (hoặc `src/engine/mod.rs` + submodules nếu cần tách nhỏ cho dễ đọc)
- `crates/autoflow-core/src/lib.rs` (export `engine`)
- `crates/autoflow-core/src/error.rs` (bổ sung `EngineError` nếu cần)
- `crates/autoflow-core/tests/engine_tests.rs` (integration tests trong `autoflow-core` dùng fake `NodeExecutor`)

---

## 6. Phụ thuộc
- Hoàn thành **Milestone 01** và **Milestone 02**.

---

## 7. Tiêu chí nghiệm thu
- `cargo fmt --check`, `cargo clippy --workspace --all-targets -- -D warnings`, `cargo test --workspace` pass 100%.
- `autoflow-core` vẫn hoàn toàn không phụ thuộc `sqlx`, `axum`, `reqwest`, hay `autoflow-nodes`.
- Tất cả kịch bản sau đều có test pass:
  - Tuyến tính `Trigger -> A -> B`.
  - Song song `Trigger -> [A, B] -> Join`.
  - Rẽ nhánh `Condition` chọn `"true"` -> nhánh `"false"` bị `Skipped`.
  - Hội tụ sau `Condition`: `Condition` -> (`true`: `A`, `false`: `B`) -> `Merge` (chỉ 1 nhánh chạy, `Merge` vẫn chạy bình thường với input từ nhánh thắng).
  - Fail-Fast: 1 nhánh lỗi -> nhánh chạy song song khác bị cancel -> `Execution` kết thúc `Failed` với lỗi của node gây lỗi gốc.
  - External Cancel: hủy execution khi có node đang chờ -> các node đang chạy và pending chuyển `Cancelled`, `Execution` kết thúc `Cancelled`.

---

## 8. Kế hoạch kiểm thử
- Sử dụng các Fake `NodeExecutor` xác định được hành vi trong `engine_tests.rs` (ví dụ `EchoNode`, `SlowCancellableNode`, `BranchNode`, `FailNode`, `BarrierNode` kiểm tra 2 node thực sự chạy song song!).
- Kiểm tra thứ tự `event_seq` liên tục (1, 2, ..., N) và terminal event luôn là sự kiện cuối cùng.

---

## 9. Rủi ro
- **Rủi ro**: Logic lan truyền `Skipped` trên đồ thị nhiều tầng hoặc hội tụ nhánh dễ bị sót trạng thái, khiến vòng lặp thoát sớm hoặc kẹt vô hạn.
- *Giảm thiểu*: Viết thuật toán `propagate_skips_and_find_ready()` tách thành hàm nhỏ thuần túy, dùng `VecDeque` duyệt lan truyền và viết test riêng cho đồ thị diamond + multi-level condition.

---

## 10. Kiến thức Rust liên quan
- `tokio::task::JoinSet` và xử lý `JoinError`.
- `tokio::select!` giữa nhiều nguồn bất đồng bộ.
- `tokio::sync::mpsc::Sender` truyền sự kiện ra khỏi engine.
- `tokio_util::sync::CancellationToken` (parent/child token).
- Ownership & `Arc` khi di chuyển dữ liệu vào async task closures (`async move`).

---

## 11. Nội dung người dùng cần hiểu sau khi đọc source code
1. Tại sao `ExecutionEngine` không lưu DB trực tiếp mà lại đẩy `ExecutionEvent` qua `mpsc` channel.
2. Cách `JoinSet` quản lý nhiều node chạy đồng thời và thu gom kết quả ngay khi từng node xong.
3. Cơ chế truyền dữ liệu từ `NodeOutput` của cha sang `NodeInput` của con.
4. Cách `CancellationToken` và `Skipped` propagation giữ state machine luôn nhất quán không bị treo.
