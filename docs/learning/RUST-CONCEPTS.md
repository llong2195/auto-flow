# RUST-CONCEPTS.md — Các khái niệm Rust trong dự án AutoFlow

Tài liệu này được thiết kế để bạn học Rust trực tiếp thông qua ngữ cảnh thực tế của AutoFlow, không phải giáo trình lý thuyết chung chung.

> **Trạng thái hiện tại**: Đã hoàn thành **Milestones 01–04** (toàn bộ Backend Rust). Toàn bộ các nhóm khái niệm Rust cốt lõi của Backend — bao gồm `Generics` (Axum extractors), `Mutex`, `anyhow`, `#[tokio::main]`, `tokio::spawn` và `broadcast` hub — đã chuyển sang **`[ĐÃ TRIỂN KHAI]`** kèm liên kết tới file thật; phần SSE stream (`axum::response::Sse`) sẽ hoàn thiện ở Milestone 06.

---

## Tổng quan trạng thái áp dụng

| Khái niệm | Trạng thái | Milestone áp dụng |
| :--- | :--- | :--- |
| Cargo Workspace, Module & Crate | `[ĐÃ TRIỂN KHAI]` | Milestone 01–04 |
| Struct, Enum & Pattern Matching | `[ĐÃ TRIỂN KHAI]` | Milestone 01–04 |
| Ownership, Borrowing & Lifetime | `[ĐÃ TRIỂN KHAI]` | Milestone 01–04 |
| Error Handling (`Result`, `Option`, `thiserror`, `anyhow`) | `[ĐÃ TRIỂN KHAI]` | Milestone 01–04 |
| Serialization với Serde | `[ĐÃ TRIỂN KHAI]` | Milestone 01–04 |
| Traits, Generics & Trait Objects (`dyn`) | `[ĐÃ TRIỂN KHAI]` | Milestone 02–04 |
| Smart Pointers (`Box`, `Arc`, `Mutex`) | `[ĐÃ TRIỂN KHAI]` | Milestone 02–04 |
| Async/Await, Tokio Runtime, `JoinSet`, `tokio::spawn`, `select!` | `[ĐÃ TRIỂN KHAI]` | Milestone 02–04 |
| Channels (`mpsc` ở M3–M4; `broadcast` hub ở M4, SSE stream ở M6) | `[ĐÃ TRIỂN KHAI - M3/M4]` | Milestone 03, 04, 06 |

---

## 1. Ownership (Quyền sở hữu) `[ĐÃ TRIỂN KHAI - M3]`

- **Khái niệm**: Mỗi giá trị trong Rust có đúng một biến làm chủ sở hữu (*owner*) tại một thời điểm. Khi owner ra khỏi scope, giá trị tự động được giải phóng (*drop*).
- **Vấn đề giải quyết**: Quản lý bộ nhớ an toàn không cần Garbage Collector (GC) và tránh lỗi *double-free* hay *use-after-free*.
- **Khi nào sử dụng**: Luôn hiện diện; đặc biệt khi truyền dữ liệu qua lại giữa các tầng hoặc đưa vào closure `tokio::spawn` (yêu cầu `'static` ownership).
- **Ví dụ Rust ngắn**:
  ```rust
  let payload = serde_json::json!({ "user": "an" });
  // Chuyển ownership của `payload` vào NodeInput (move semantics)
  let input = NodeInput { data: payload, upstream_outputs: Default::default() };
  // Không thể dùng lại biến `payload` ở đây vì đã bị move
  ```
- **Vị trí thực tế trong AutoFlow (M3)**: Di chuyển `executor`, `ctx`, `input`, `owned_node_id` vào closure `async move` của `join_set.spawn(...)` trong [engine.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/engine.rs), và chuyển ownership `ExecutionEvent` vào `event_tx.send(event)`.
- **Những điểm cần chú ý**: Khi spawn task bằng Tokio (`JoinSet::spawn` hoặc `tokio::spawn`), task có thể sống lâu hơn hàm gọi nó, nên dữ liệu truyền vào phải là *owned* (hoặc bọc `Arc`), không được truyền reference mượn tạm từ stack.

---

## 2. Borrowing (Mượn tham chiếu) `[ĐÃ TRIỂN KHAI - M1]`

- **Khái niệm**: Cho phép hàm đọc (`&T` - shared reference) hoặc sửa (`&mut T` - mutable reference) dữ liệu mà không lấy mất quyền sở hữu. Tại một thời điểm, hoặc có nhiều `&T`, hoặc chỉ có đúng một `&mut T`.
- **Vấn đề giải quyết**: Tránh clone dữ liệu tốn kém khi chỉ cần đọc/kiểm tra, đồng thời ngăn chặn *data race* ngay lúc biên dịch.
- **Khi nào sử dụng**: Các hàm đọc/kiểm tra dữ liệu như `WorkflowValidator::validate(&workflow, resolver)` hoặc `validate_config(&config)`.
- **Ví dụ Rust ngắn**:
  ```rust
  fn count_nodes(workflow: &Workflow) -> usize {
      workflow.nodes.len() // Chỉ mượn đọc, không sở hữu Workflow
  }
  ```
- **Vị trí thực tế trong AutoFlow (M1)**: `validate_workflow_structure(workflow: &Workflow)` và các helper `collect_unique_nodes`, `collect_valid_edges`, `check_trigger_and_dag` trong [validation.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/validation.rs); `NodeExecution::from_workflow_node` trong [execution.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/model/execution.rs). (Dự kiến mở rộng thêm ở `NodeExecutor::validate_config` tại M2.)
- **Những điểm cần chú ý**: Không giữ một `&mut` tham chiếu tới `HashMap` trong lúc đang duyệt một `&` tham chiếu khác của chính `HashMap` đó (ví dụ khi cập nhật bảng trạng thái node trong `ExecutionEngine`).

---

## 3. Lifetime (Vòng đời tham chiếu) `[DỰ KIẾN]`

- **Khái niệm**: Nhãn (`'a`, `'static`) giúp trình biên dịch kiểm chứng mọi tham chiếu luôn hợp lệ, không trỏ tới vùng nhớ đã bị giải phóng (*dangling pointer*).
- **Vấn đề giải quyết**: Đảm bảo an toàn bộ nhớ tuyệt đối cho references mà không cần runtime check.
- **Khi nào sử dụng**: Phần lớn Rust tự suy luận (*lifetime elision*). Ta gặp rõ nhất với `'static` trong `tokio::spawn` hoặc khi `#[async_trait]` mở rộng async method trên `&self`.
- **Ví dụ Rust ngắn**:
  ```rust
  // `node_id` có thể mượn từ `workflow` có vòng đời `'a`
  fn find_node<'a>(workflow: &'a Workflow, id: &str) -> Option<&'a WorkflowNode> {
      workflow.nodes.iter().find(|n| n.id == id)
  }
  ```
- **Dự kiến xuất hiện ở đâu trong AutoFlow**: Các helper tìm node/edge trong `autoflow-core`, hoặc ràng buộc `Send + Sync + 'static` khi spawn `Arc<dyn NodeExecutor>` vào Tokio tasks.
- **Những điểm cần chú ý**: Khi mới học Rust, ưu tiên trả về dữ liệu *owned* (`String`, `Workflow`) ở ranh giới module/async task để tránh rối lifetime, chỉ dùng lifetime khi mượn cục bộ trong synchronous helpers.

---

## 4. Struct và Enum `[ĐÃ TRIỂN KHAI - M1]`

- **Khái niệm**: `struct` nhóm các trường dữ liệu liên quan; `enum` biểu diễn một giá trị có thể thuộc một trong nhiều biến thể (*algebraic data types*), có thể mang dữ liệu kèm theo.
- **Vấn đề giải quyết**: Mô hình hóa chính xác domain để các trạng thái bất hợp lệ không thể biểu diễn được (*make invalid states unrepresentable*).
- **Khi nào sử dụng**: Toàn bộ Domain Models (`Workflow`, `ExecutionStatus`, `ExecutionEvent`, `ValidationError`).
- **Ví dụ Rust ngắn**:
  ```rust
  #[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
  #[serde(rename_all = "snake_case")]
  pub enum ExecutionStatus {
      Pending,
      Running,
      Completed,
      Failed,
      Cancelled,
  }
  ```
- **Vị trí thực tế trong AutoFlow (M1)**: `Workflow`, `WorkflowNode`, `WorkflowEdge` tại [workflow.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/model/workflow.rs); `ExecutionStatus`, `NodeExecutionStatus`, `Execution`, `NodeExecution` tại [execution.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/model/execution.rs); `ExecutionEventType`, `ExecutionEvent` tại [event.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/model/event.rs); `ValidationErrorCode`, `ValidationIssue` tại [error.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/error.rs).
- **Những điểm cần chú ý**: Dùng `enum` cho tập giá trị đóng (status, operator của `condition`, loại event) thay vì `String` thô để trình biên dịch ép kiểm tra đủ mọi nhánh.

---

## 5. Pattern Matching (`match`, `if let`, `let ... else`) `[ĐÃ TRIỂN KHAI - M1]`

- **Khái niệm**: Cơ chế rẽ nhánh và giải cấu trúc (*destructuring*) dựa trên hình dạng của `enum`, `Option`, `Result`, hoặc tuple, với tính chất **exhaustive** (bắt buộc xử lý hết mọi trường hợp).
- **Vấn đề giải quyết**: Tránh quên xử lý một trạng thái enum hoặc giá trị `None`/`Err`.
- **Khi nào sử dụng**: Xử lý kết quả từ `JoinSet`, đánh giá `ConditionOperator`, phân loại `ExecutionEvent` ở `autoflow-server`.
- **Ví dụ Rust ngắn**:
  ```rust
  let Some(executor) = self.resolver.get(&node.node_type) else {
      return Err(EngineError::UnknownNodeType(node.node_type.clone()));
  };
  ```
- **Vị trí thực tế trong AutoFlow (M1)**: `match` và `matches!` trong [execution.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/model/execution.rs) (`is_terminal`, `as_str`, `FromStr`), [event.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/model/event.rs), slice pattern `[single]` / `[first, rest @ ..]` trong [error.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/error.rs), và `while let Some(node_id) = queue.pop_front()` trong [validation.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/validation.rs). (Sẽ tiếp tục mở rộng trong `ExecutionEngine` tại M3 và `autoflow-server` tại M4.)
- **Những điểm cần chú ý**: `let ... else` giúp giảm lồng ghép `match`/`if` rất hiệu quả (early return).

---

## 6. Traits `[ĐÃ TRIỂN KHAI - M2]`

- **Khái niệm**: Định nghĩa một tập hành vi dùng chung (tương tự *interface* trong các ngôn ngữ khác nhưng mạnh hơn, hỗ trợ default methods và associated types).
- **Vấn đề giải quyết**: Tách biệt hợp đồng (contract) khỏi hiện thực cụ thể (Dependency Inversion).
- **Khi nào sử dụng**: Khi có nhiều kiểu dữ liệu cần hành vi giống nhau, hoặc cần đảo ngược phụ thuộc giữa 2 crates.
- **Ví dụ Rust ngắn**:
  ```rust
  pub trait NodeResolver: Send + Sync {
      fn get(&self, node_type: &str) -> Option<Arc<dyn NodeExecutor>>;
      fn list_metadata(&self) -> Vec<NodeMetadata>;
  }
  ```
- **Vị trí thực tế trong AutoFlow (M2)**: `NodeExecutor` và `NodeResolver` trong [node.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/node.rs), được triển khai bởi `NodeRegistry` ([registry.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-nodes/src/registry.rs)) và 5 MVP Nodes trong `crates/autoflow-nodes/src/nodes/`. Ngoài ra còn dùng standard traits `Default`, `Clone`, `Debug`, `FromStr`, `Display`.
- **Những điểm cần chú ý**: Tránh tạo trait cho mọi struct nếu chỉ có đúng 1 implementation và không có ranh giới crate cần đảo ngược phụ thuộc.

---

## 7. Generics `[ĐÃ TRIỂN KHAI - M4]`

- **Khái niệm**: Tham số hóa kiểu dữ liệu (`fn foo<T: Trait>(x: T)`) để viết code tái sử dụng mà vẫn kiểm tra kiểu tĩnh và tối ưu hóa (*monomorphization*).
- **Vấn đề giải quyết**: Viết logic chung an toàn kiểu mà không phải lặp code cho từng kiểu cụ thể.
- **Khi nào sử dụng**: Trong AutoFlow dùng tiết chế ở các helper nhỏ (như `extract_field` hoặc `Option`/`Result` combinators) hoặc kết hợp với Axum extractors (`State<AppState>`, `Json<T>`).
- **Ví dụ Rust ngắn**:
  ```rust
  // Axum handler sử dụng generic extractors `State<T>` và `Json<T>`
  async fn create_workflow(
      State(state): State<AppState>,
      Json(req): Json<CreateWorkflowRequest>,
  ) -> Result<impl IntoResponse, ApiError> { /* ... */ }
  ```
- **Vị trí thực tế trong AutoFlow (M2–M4)**: Axum generic extractors (`State<AppState>`, `Path<Uuid>`, `Query<ListExecutionsQuery>`, `Json<UpsertWorkflowRequest>`) trong [workflows.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/routes/workflows.rs) và [executions.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/routes/executions.rs), cùng `serde_json::from_value::<T>` trong các Nodes (M2).
- **Những điểm cần chú ý**: Không lạm dụng generics lồng nhau phức tạp cho `ExecutionEngine` để giữ signature dễ đọc.

---

## 8. Trait Objects (`dyn Trait`) `[ĐÃ TRIỂN KHAI - M2]`

- **Khái niệm**: Cho phép lưu trữ và gọi các kiểu khác nhau nhưng cùng implement một trait thông qua con trỏ và bảng hàm ảo (*vtable* — dynamic dispatch).
- **Vấn đề giải quyết**: Lưu tập hợp hỗn hợp các loại Node (`ManualTriggerNode`, `HttpRequestNode`, `DelayNode`...) trong cùng một `HashMap`.
- **Khi nào sử dụng**: Tại `NodeRegistry` (`HashMap<String, Arc<dyn NodeExecutor>>`) và `ExecutionEngine` (`Arc<dyn NodeResolver>`).
- **Ví dụ Rust ngắn**:
  ```rust
  pub struct NodeRegistry {
      executors: HashMap<String, Arc<dyn NodeExecutor>>,
  }
  ```
- **Vị trí thực tế trong AutoFlow (M2)**: `Arc<dyn NodeExecutor>` và `&dyn NodeResolver` trong [node.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/node.rs), [validation.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/validation.rs) (`validate_workflow_with_resolver`) và `HashMap<String, Arc<dyn NodeExecutor>>` trong [registry.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-nodes/src/registry.rs).
- **Những điểm cần chú ý**: Trait muốn dùng làm `dyn Trait` phải thỏa *dyn-compatibility* (object safety). Vì `async fn` thuần trong trait chưa trực tiếp dyn-compatible ổn định cho mọi trường hợp, AutoFlow dùng `#[async_trait]` (desugar thành `Pin<Box<dyn Future + Send>>`).

---

## 9. Smart Pointers (`Box`, `Arc`, `Mutex`, `RwLock`) `[ĐÃ TRIỂN KHAI - M2/M4]`

- **Khái niệm**:
  - `Box<T>`: Sở hữu duy nhất trên heap (dùng cho future trả về bởi `async_trait` hoặc recursive types).
  - `Arc<T>` (*Atomic Reference Counting*): Chia sẻ quyền sở hữu bất biến một cách an toàn giữa nhiều thread/Tokio task.
  - `Mutex<T>` / `RwLock<T>`: Cung cấp *interior mutability* an toàn giữa các task đồng thời (`RwLock` cho phép nhiều reader hoặc 1 writer).
- **Vấn đề giải quyết**: Chia sẻ state hoặc `NodeExecutor` across async tasks (`tokio::spawn`) trong môi trường multi-thread.
- **Khi nào sử dụng**:
  - `Arc<NodeRegistry>`, `Arc<dyn NodeExecutor>`, `AppState` (chứa các `Arc` bên trong để `Clone` rẻ).
  - `Arc<tokio::sync::RwLock<HashMap<Uuid, CancellationToken>>>` hoặc `std::sync::Mutex` (khi lock ngắn không giữ qua `.await`) cho `active_executions` và `event_channels`.
- **Ví dụ Rust ngắn**:
  ```rust
  // `std::sync::Mutex` phù hợp nếu chỉ insert/remove nhanh trong HashMap, KHÔNG giữ guard qua `.await`
  type ActiveTokens = Arc<std::sync::Mutex<HashMap<Uuid, CancellationToken>>>;
  ```
- **Vị trí thực tế trong AutoFlow (M2 & M4)**: `Arc<dyn NodeExecutor>` ([node.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/node.rs), [registry.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-nodes/src/registry.rs)), `Pin<Box<dyn Future>>` (`#[async_trait]`), và `Arc<Mutex<HashMap<Uuid, ...>>>` trong `AppState` ([state.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/state.rs)).
- **Những điểm cần chú ý**: **Không bao giờ giữ `std::sync::MutexGuard` qua điểm `.await`** vì sẽ gây deadlock hoặc lỗi `!Send`; nếu cần lock qua `.await`, dùng `tokio::sync::RwLock`/`Mutex`, còn nếu chỉ thao tác `HashMap` đồng bộ rồi nhả lock ngay thì `std::sync::Mutex` nhanh và đơn giản hơn.

---

## 10. Error Handling (`Result`, `Option`, `thiserror`, `anyhow`) `[ĐÃ TRIỂN KHAI - M1/M4]`

- **Khái niệm**:
  - `Option<T>`: Có giá trị (`Some`) hoặc không có (`None`).
  - `Result<T, E>`: Thành công (`Ok`) hoặc thất bại (`Err`), kết hợp toán tử `?` để lan truyền lỗi gọn gàng.
  - `thiserror`: Macro derive `std::error::Error` cho các enum lỗi có cấu trúc trong thư viện (`autoflow-core`, `autoflow-nodes`, `autoflow-storage`).
  - `anyhow`: Kiểu lỗi động tiện lợi ở tầng ứng dụng/binary (`autoflow-server` startup, CLI/main).
- **Vấn đề giải quyết**: Không dùng exception ẩn; ép lập trình viên xử lý mọi trường hợp lỗi một cách tường minh.
- **Khi nào sử dụng**: Toàn bộ codebase; tuyệt đối không `unwrap()` trong production paths.
- **Ví dụ Rust ngắn**:
  ```rust
  #[derive(Debug, thiserror::Error)]
  pub enum NodeError {
      #[error("invalid node config: {0}")]
      InvalidConfig(String),
      #[error("node execution cancelled")]
      Cancelled,
      #[error("execution failed: {0}")]
      ExecutionFailed(String),
  }
  ```
- **Vị trí thực tế trong AutoFlow (M1 & M4)**: `ValidationError` / `DomainError` / `EngineError` (`thiserror`) trong [error.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/error.rs), `StorageError` trong [autoflow-storage/src/error.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-storage/src/error.rs), `ApiError` (`IntoResponse`) trong [autoflow-server/src/error.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/error.rs), và `anyhow::Result` + `.with_context(...)` trong [main.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/main.rs).
- **Những điểm cần chú ý**: Phân biệt rạch ròi `NodeError::Cancelled` với các lỗi thực thi khác để Engine không ghi nhầm node bị hủy thành `Failed`.

---

## 11. Async/Await `[ĐÃ TRIỂN KHAI - M2]`

- **Khái niệm**: Cú pháp viết code bất đồng bộ trông như code tuần tự. Một `async fn` không chạy ngay mà trả về một `Future` lười (*lazy*), chỉ tiến triển khi được `.await` (được runtime poll).
- **Vấn đề giải quyết**: Thực thi hàng loạt thao tác I/O (HTTP requests, SQLite queries, delay timers, SSE streams) mà không block OS thread.
- **Khi nào sử dụng**: `NodeExecutor::execute`, `ExecutionEngine::execute`, SQLx queries, Axum handlers.
- **Ví dụ Rust ngắn**:
  ```rust
  tokio::select! {
      _ = tokio::time::sleep(Duration::from_millis(duration_ms)) => Ok(output),
      _ = ctx.cancel_token.cancelled() => Err(NodeError::Cancelled),
  }
  ```
- **Vị trí thực tế trong AutoFlow (M2)**: `NodeExecutor::execute` trong [node.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/node.rs), `DelayNode` ([delay.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-nodes/src/nodes/delay.rs)), `HttpRequestNode` ([http_request.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-nodes/src/nodes/http_request.rs)), và các `#[tokio::test]` async tests trong `autoflow-nodes`. (Sẽ mở rộng sang `ExecutionEngine` ở M3 và SQLx/Axum ở M4.)
- **Những điểm cần chú ý**: Không chạy tác vụ CPU nặng hoặc blocking I/O (như `std::thread::sleep`) trực tiếp trong async task vì sẽ làm tắc nghẽn worker thread của Tokio.

---

## 12. Tokio Runtime `[ĐÃ TRIỂN KHAI - M4]`

- **Khái niệm**: Runtime thực thi các `Future` trong Rust, cung cấp bộ lập lịch đa luồng (*work-stealing scheduler*), timer (`tokio::time`), I/O reactor và công cụ đồng bộ hóa.
- **Vấn đề giải quyết**: Rust chuẩn chỉ có từ khóa `async/await` và trait `Future`, không kèm sẵn runtime.
- **Khi nào sử dụng**: Macro `#[tokio::main]` tại `autoflow-server/src/main.rs` và `#[tokio::test]` trong async tests.
- **Ví dụ Rust ngắn**:
  ```rust
  #[tokio::main]
  async fn main() -> anyhow::Result<()> {
      // Khởi tạo SQLite pool, NodeRegistry, Axum router và chạy server
      Ok(())
  }
  ```
- **Vị trí thực tế trong AutoFlow (M2–M4)**: `#[tokio::main]` và `tokio::signal::ctrl_c()` trong [main.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/main.rs), `tokio::spawn` trong [runner.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/runner.rs), và `#[tokio::test]` trên toàn bộ workspace tests.
- **Những điểm cần chú ý**: Kích hoạt đúng các feature cần thiết của `tokio` (ví dụ `rt-multi-thread`, `macros`, `sync`, `time`, `signal`).

---

## 13. Concurrency (`tokio::spawn`, `JoinSet`, `select!`, `CancellationToken`) `[ĐÃ TRIỂN KHAI - M2/M3]`

- **Khái niệm**: Chạy nhiều tác vụ đan xen/song song trong một tiến trình. `JoinSet` quản lý một tập các task động sinh ra trong runtime và thu hoạch kết quả khi từng task xong. `tokio::select!` đua nhiều `Future` và phản ứng với nhánh hoàn thành trước.
- **Vấn đề giải quyết**: Cho phép các nhánh độc lập trong DAG chạy song song và cho phép hủy tức thời mọi node đang chạy.
- **Khi nào sử dụng**: Vòng lặp điều phối của `ExecutionEngine`, chạy background execution trong `autoflow-server`.
- **Ví dụ Rust ngắn**:
  ```rust
  let mut join_set = tokio::task::JoinSet::new();
  join_set.spawn(async move { executor.execute(ctx, input).await });
  tokio::select! {
      Some(res) = join_set.join_next() => { /* xử lý kết quả node vừa xong */ }
      _ = cancel_token.cancelled() => { join_set.abort_all(); }
  }
  ```
- **Vị trí thực tế & dự kiến trong AutoFlow**: `JoinSet`, `tokio::select!`, `child_token()` và `tokio::time::timeout` đã triển khai trong [engine.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/engine.rs) (M3), cùng `tokio::select!` trong [delay.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-nodes/src/nodes/delay.rs) và [http_request.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-nodes/src/nodes/http_request.rs) (M2). `tokio::spawn` background runner sẽ triển khai ở `autoflow-server` (M4).
- **Những điểm cần chú ý**: Chú ý xử lý `JoinError` (khi task panic hoặc bị abort) khi đọc kết quả từ `JoinSet::join_next()`.

---

## 14. Channels (`mpsc`, `broadcast`) `[ĐÃ TRIỂN KHAI - M3/M4: mpsc & broadcast hub; M6: SSE subscriber]`

- **Khái niệm**: Cơ chế giao tiếp truyền thông điệp giữa các tác vụ bất đồng bộ thay vì chia sẻ bộ nhớ phức tạp ("Do not communicate by sharing memory; share memory by communicating"):
  - `tokio::sync::mpsc`: Nhiều người gửi, một người nhận (*Multi-Producer, Single-Consumer*).
  - `tokio::sync::broadcast`: Nhiều người gửi, nhiều người nhận (*Multi-Producer, Multi-Consumer* — mỗi subscriber nhận bản sao của event).
- **Vấn đề giải quyết**: Tách Engine khỏi DB/SSE; đẩy sự kiện realtime tới nhiều tab trình duyệt đang xem cùng một Execution.
- **Khi nào sử dụng**:
  - `mpsc`: `ExecutionEngine` gửi `ExecutionEvent` về `autoflow-server` Event Consumer Task.
  - `broadcast`: `autoflow-server` phát `ExecutionEvent` tới các kết nối SSE.
- **Ví dụ Rust ngắn**:
  ```rust
  let (tx, mut rx) = tokio::sync::mpsc::channel::<ExecutionEvent>(128);
  // Engine gọi `tx.send(event).await`; Consumer đọc `while let Some(ev) = rx.recv().await`
  ```
- **Vị trí thực tế & dự kiến trong AutoFlow**: `mpsc::Sender<ExecutionEvent>` trong [engine.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/engine.rs) (M3), Event Consumer & `broadcast::Sender<ExecutionEvent>` hub trong [runner.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/runner.rs) & [state.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/state.rs) (M4). SSE endpoint đăng ký `broadcast::Receiver` sẽ hoàn thiện tại M6.
- **Những điểm cần chú ý**: `broadcast` yêu cầu kiểu event implement `Clone` và có buffer giới hạn; cần xử lý `RecvError::Lagged` và replay từ SQLite để SSE client không mất sự kiện.

---

## 15. Serialization với Serde `[ĐÃ TRIỂN KHAI - M1]`

- **Khái niệm**: Framework chuyển đổi tự động giữa Rust structs/enums và các định dạng dữ liệu như JSON (`serde_json`) thông qua derive macros `#[derive(Serialize, Deserialize)]`.
- **Vấn đề giải quyết**: Loại bỏ boilerplate parse/stringify JSON thủ công và kiểm tra kiểu dữ liệu ngay khi deserialize.
- **Khi nào sử dụng**: REST API DTOs, Domain Models, lưu/đọc `config_json` / `input_json` / `output_json` trong SQLite, parse config từng Node.
- **Ví dụ Rust ngắn**:
  ```rust
  #[derive(Debug, Deserialize)]
  struct DelayConfig {
      duration_ms: u64,
  }
  let cfg: DelayConfig = serde_json::from_value(ctx.config)?;
  ```
- **Vị trí thực tế trong AutoFlow (M1)**: Toàn bộ Domain Models và Error codes trong [workflow.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/model/workflow.rs), [execution.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/model/execution.rs), [event.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/model/event.rs), [error.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/error.rs). (Sẽ dùng thêm cho Node configs ở M2 và API DTOs / SQLite JSON ở M4.)
- **Những điểm cần chú ý**: Dùng `#[serde(rename_all = "snake_case")]` cho enum và `#[serde(default)]` cho các trường tùy chọn để JSON API gọn và ít lỗi thiếu field.

---

## 16. Module và Crate `[ĐÃ TRIỂN KHAI - M1]`

- **Khái niệm**:
  - **Module (`mod`)**: Đơn vị tổ chức code và kiểm soát tầm nhìn (*visibility*: `pub`, `pub(crate)`, private) bên trong một crate.
  - **Crate**: Đơn vị biên dịch của Rust (library crate `lib.rs` hoặc binary crate `main.rs`).
- **Vấn đề giải quyết**: Đóng gói chi tiết cài đặt, ép ranh giới kiến trúc ngay từ trình biên dịch.
- **Khi nào sử dụng**: Tổ chức các module `model`, `validation`, `node`, `engine`, `error` trong `autoflow-core`, các node trong `autoflow-nodes/src/nodes/`, v.v.
- **Ví dụ Rust ngắn**:
  ```rust
  // crates/autoflow-core/src/lib.rs
  pub mod engine;
  pub mod error;
  pub mod model;
  pub mod node;
  pub mod validation;
  ```
- **Vị trí thực tế trong AutoFlow (M1)**: Phân tách `error`, `model` (`workflow`, `execution`, `event`) và `validation` trong [crates/autoflow-core/src/lib.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/lib.rs) và [model/mod.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/model/mod.rs); cùng skeleton của 3 crates còn lại.
- **Những điểm cần chú ý**: Chỉ `pub` những gì tầng ngoài thực sự cần dùng; các helper nội bộ giữ private hoặc `pub(crate)`.

---

## 17. Cargo Workspace `[ĐÃ TRIỂN KHAI - M1]`

- **Khái niệm**: Tập hợp nhiều crate liên quan nằm chung trong một repository, dùng chung `Cargo.lock`, chung thư mục `target/` và chia sẻ phiên bản dependencies qua `[workspace.dependencies]`.
- **Vấn đề giải quyết**: Quản lý kiến trúc Modular Monolith rõ ràng: trình biên dịch trực tiếp ngăn chặn phụ thuộc vòng giữa `autoflow-core`, `autoflow-nodes`, `autoflow-storage` và `autoflow-server`.
- **Khi nào sử dụng**: File `Cargo.toml` ở thư mục gốc của AutoFlow.
- **Ví dụ Rust ngắn**:
  ```toml
  [workspace]
  resolver = "2"
  members = [
      "crates/autoflow-core",
      "crates/autoflow-nodes",
      "crates/autoflow-storage",
      "crates/autoflow-server",
  ]
  ```
- **Vị trí thực tế trong AutoFlow (M1)**: Root [Cargo.toml](file:///home/llong2195/Desktop/dev/auto-flow/Cargo.toml) quản lý 4 members (`autoflow-core`, `autoflow-nodes`, `autoflow-storage`, `autoflow-server`) và `[workspace.dependencies]`.
- **Những điểm cần chú ý**: Dùng `[workspace.dependencies]` để đồng bộ phiên bản `tokio`, `serde`, `thiserror`, `uuid`, `chrono` giữa các crates, tránh xung đột version.
