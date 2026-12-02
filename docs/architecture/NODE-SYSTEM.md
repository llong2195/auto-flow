# NODE-SYSTEM.md — Thiết kế hệ thống Node và Node Registry

## 1. Mục tiêu thiết kế

Hệ thống Node của AutoFlow phải thỏa mãn 2 nguyên tắc kiến trúc:
1. **Node độc lập với Execution Engine**: Một Node chỉ cần biết input đầu vào, cấu hình của chính nó và trả về output (hoặc lỗi). Node không biết về DAG, SQLite, HTTP server hay các Node khác.
2. **Mở rộng dễ dàng (Open-Closed Principle)**: Khi thêm Node thứ 6 (ví dụ `email_sender` hoặc `transform_json`), chỉ cần viết implementation mới trong `autoflow-nodes` và đăng ký vào `NodeRegistry` — **không sửa một dòng code nào trong `autoflow-core` (`ExecutionEngine`)**.

---

## 2. Cấu trúc phân lớp giữa `autoflow-core` và `autoflow-nodes`

```mermaid
classDiagram
    class NodeExecutor {
        <<trait in autoflow-core>>
        +metadata() NodeMetadata
        +validate_config(config: &Value) Result~(), NodeError~
        +execute(ctx: NodeContext, input: NodeInput) BoxFuture~Result~NodeOutput, NodeError~~
    }

    class NodeResolver {
        <<trait in autoflow-core>>
        +get(node_type: &str) Option~Arc~dyn NodeExecutor~~
        +list_metadata() Vec~NodeMetadata~
    }

    class ExecutionEngine {
        <<struct in autoflow-core>>
        -resolver: Arc~dyn NodeResolver~
        +execute(workflow, payload, cancel_token, event_tx)
    }

    class NodeRegistry {
        <<struct in autoflow-nodes>>
        -executors: HashMap~String, Arc~dyn NodeExecutor~~
        +new() Self
        +with_default_nodes() Self
        +register(executor: Arc~dyn NodeExecutor~)
    }

    class ManualTriggerNode
    class HttpRequestNode
    class ConditionNode
    class DelayNode
    class LogNode

    ExecutionEngine --> NodeResolver : sử dụng
    NodeRegistry ..|> NodeResolver : triển khai
    NodeRegistry o-- NodeExecutor : lưu trữ Arc
    ManualTriggerNode ..|> NodeExecutor
    HttpRequestNode ..|> NodeExecutor
    ConditionNode ..|> NodeExecutor
    DelayNode ..|> NodeExecutor
    LogNode ..|> NodeExecutor
```

---

## 3. Contract của Node (trong `autoflow-core::node`)

### 3.1. Node Definition & Metadata (`NodeMetadata`)
Dùng để mô tả loại Node cho cả Validation lẫn Frontend (sinh danh sách kéo thả và form cấu hình):

```rust
// Rust pseudocode minh họa contract trong autoflow-core
pub struct NodeMetadata {
    pub node_type: String,         // vd: "http_request"
    pub display_name: String,      // vd: "HTTP Request"
    pub description: String,       // Mô tả ngắn chức năng
    pub category: String,          // "trigger" | "action" | "logic" | "utility"
    pub output_ports: Vec<String>, // vd: ["default"] hoặc ["true", "false"]
    pub config_schema: serde_json::Value, // JSON Schema mô tả cấu hình cho UI
}
```

### 3.2. Node Configuration (`config: serde_json::Value`)
Mỗi `WorkflowNode` mang một `config: serde_json::Value`.
- Lưu ở dạng JSON động trong `WorkflowNode` giúp `autoflow-core` không bị ràng buộc vào struct cấu hình cụ thể của từng loại Node.
- Khi vào bên trong một Node cụ thể (ví dụ `HttpRequestNode`), Node đó sẽ giải tuần tự hóa (`serde_json::from_value::<HttpRequestConfig>(config)`) thành struct strongly-typed của riêng mình để xử lý an toàn.

### 3.3. Node Input, Context và Output

```rust
// Rust pseudocode minh họa Input / Context / Output
pub struct NodeInput {
    /// Dữ liệu từ node cha trực tiếp (hoặc trigger payload nếu là root node)
    pub data: serde_json::Value,
    /// Bản đồ output của các node đã hoàn thành trước đó (node_id -> output)
    pub upstream_outputs: std::collections::HashMap<String, serde_json::Value>,
}

pub struct NodeContext {
    pub execution_id: uuid::Uuid,
    pub node_id: String,
    pub config: serde_json::Value,
    pub cancel_token: tokio_util::sync::CancellationToken,
}

pub struct NodeOutput {
    pub data: serde_json::Value,
    /// Cổng đầu ra được kích hoạt: "default", hoặc "true"/"false" đối với Condition
    pub active_port: String,
}
```

### 3.4. Trait `NodeExecutor` và lựa chọn Trait Objects vs Generics

Trong `autoflow-core`, `NodeExecutor` được thiết kế tương thích với **Trait Object (`dyn NodeExecutor`)**:

```rust
// Rust pseudocode: dùng trait async_trait (hoặc Pin<Box<dyn Future>>) để object-safe
#[async_trait::async_trait]
pub trait NodeExecutor: Send + Sync {
    fn metadata(&self) -> NodeMetadata;

    fn validate_config(&self, config: &serde_json::Value) -> Result<(), NodeError>;

    async fn execute(
        &self,
        ctx: NodeContext,
        input: NodeInput,
    ) -> Result<NodeOutput, NodeError>;
}
```

**Tại sao chọn Trait Objects (`Arc<dyn NodeExecutor>`) thay vì Generics hoặc Enum tĩnh?**
- **So với Generics (`ExecutionEngine<N: NodeExecutor>`)**: Một Workflow chứa nhiều loại Node khác nhau trong cùng một `HashMap` / `Vec`. Generics yêu cầu kiểu đồng nhất tại compile-time nên không thể lưu hỗn hợp nhiều Node khác kiểu trong cùng một Registry nếu không bọc wrapper.
- **So với Enum khép kín (`enum BuiltinNode { Http(...), Delay(...) }`)**: Enum ép `autoflow-core` phải biết tất cả các Node cụ thể, vi phạm nguyên tắc tách biệt giữa Core và Node Implementations; mỗi lần thêm Node mới đều phải sửa `autoflow-core`.
- **Với `Arc<dyn NodeExecutor>`**:
  - `NodeRegistry` chỉ là một `HashMap<String, Arc<dyn NodeExecutor>>`.
  - Chi phí dynamic dispatch (vtable lookup) là không đáng kể (vài nanosecond) so với thời gian thực thi I/O của một Node (hàng millisecond trở lên).
  - `Arc` cho phép chia sẻ instance Node giữa nhiều concurrent tasks trong `tokio::spawn` mà không phải clone dữ liệu nặng (ví dụ `HttpRequestNode` có thể dùng chung một `reqwest::Client` connection pool bên trong!).

*(Xem thêm phân tích chi tiết tại [ADR-003-NODE-REGISTRY.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/decisions/ADR-003-NODE-REGISTRY.md)).*

---

## 4. Đặc tả 5 loại Node trong MVP

### 4.1. `manual_trigger` (Manual Trigger)
- **Category**: `trigger`
- **Output ports**: `["default"]`
- **Config**: `{}` (hoặc tùy chọn `default_payload?: Value` dùng khi API execute không truyền payload).
- **Hành vi**: Lấy `input.data` (hoặc `default_payload` nếu `input.data` là `null`), gắn thêm timestamp kích hoạt và trả về:
  ```json
  {
    "triggered_at": "2026-12-02T10:00:00Z",
    "payload": { ... }
  }
  ```

### 4.2. `http_request` (HTTP Request)
- **Category**: `action`
- **Output ports**: `["default"]`
- **Config**:
  - `method`: `"GET" | "POST" | "PUT" | "PATCH" | "DELETE"` (bắt buộc)
  - `url`: `String` (bắt buộc, hỗ trợ nội suy `{{...}}`)
  - `headers`: `Option<HashMap<String, String>>`
  - `body`: `Option<serde_json::Value>`
  - `timeout_ms`: `Option<u64>` (mặc định `30000`)
- **Hành vi**: Dùng `reqwest::Client` (khởi tạo 1 lần trong struct `HttpRequestNode` để tái sử dụng connection pool) gửi request bên trong `tokio::select!` với `ctx.cancel_token.cancelled()`. Parse response body dưới dạng JSON nếu có thể, nếu không thì trả về string.
- **Output**:
  ```json
  {
    "status": 200,
    "headers": { "content-type": "application/json" },
    "body": { ... }
  }
  ```
- **Xử lý lỗi**: URL rỗng/sai định dạng, timeout, lỗi kết nối mạng, hoặc bị cancel $\rightarrow$ trả về `Err(NodeError)`. (Lưu ý: HTTP status `4xx`/`5xx` có thể trả về trong output hoặc cấu hình tùy chọn `fail_on_error_status`; trong MVP mặc định trả về output kèm `status` để node `condition` phía sau có thể rẽ nhánh theo `status`!).

### 4.3. `condition` (Condition)
- **Category**: `logic`
- **Output ports**: `["true", "false"]`
- **Config**:
  - `field`: `String` — đường dẫn trường trên `input.data`, ví dụ `"status"` hoặc `"body.ok"` (dùng dấu `.` phân tách các cấp).
  - `operator`: `"equals" | "not_equals" | "contains" | "gt" | "lt" | "exists" | "is_truthy"`
  - `value`: `Option<serde_json::Value>` — giá trị so sánh (bắt buộc với `equals`, `not_equals`, `contains`, `gt`, `lt`).
- **Hành vi**: Trích xuất giá trị tại `field` từ `input.data`, đánh giá theo `operator`.
- **Output**:
  - `active_port`: `"true"` hoặc `"false"`.
  - `data`: truyền tiếp `input.data` (hoặc object `{ "matched": bool, "data": input.data }` — trong MVP truyền tiếp `{ "matched": true/false, "input": <input.data> }` hoặc giữ nguyên `input.data`? Chọn `{ "matched": bool, "branch": "true"|"false", "data": <input.data> }` để node sau vừa thấy kết quả rẽ nhánh vừa truy cập được `{{input.data.*}}`).

### 4.4. `delay` (Delay)
- **Category**: `utility`
- **Output ports**: `["default"]`
- **Config**:
  - `duration_ms`: `u64` (bắt buộc, giới hạn hợp lý ví dụ `<= 300_000` ms trong MVP để tránh treo vô hạn ngoài ý muốn).
- **Hành vi**:
  ```rust
  tokio::select! {
      _ = tokio::time::sleep(Duration::from_millis(cfg.duration_ms)) => {}
      _ = ctx.cancel_token.cancelled() => {
          return Err(NodeError::Cancelled);
      }
  }
  ```
- **Output**: Truyền tiếp `input.data` (kèm thông tin `delayed_ms` hoặc trả nguyên `input.data`? Trả về `input.data` trực tiếp để `delay` hoạt động trong suốt như một bộ đệm thời gian giữa 2 node!).

### 4.5. `log` (Log)
- **Category**: `utility`
- **Output ports**: `["default"]`
- **Config**:
  - `level`: `"debug" | "info" | "warn" | "error"` (mặc định `"info"`)
  - `message`: `String` (bắt buộc, hỗ trợ nội suy `{{...}}`)
- **Hành vi**: Nội suy `message` từ `input`, ghi log qua macro `tracing::info!` / `warn!` / `error!` / `debug!` kèm `execution_id` và `node_id`.
- **Output**:
  ```json
  {
    "logged": true,
    "level": "info",
    "message": "Đã nhận status 200",
    "data": { ... }
  }
  ```

---

## 5. Nội suy dữ liệu đơn giản (Template Interpolation)

Để truyền dữ liệu linh hoạt mà không cần tích hợp script engine (như Lua hay Rhai) trong MVP, `autoflow-nodes` cung cấp một helper nhỏ (~40-60 dòng code) thay thế các placeholder `{{...}}` trong chuỗi:
- `{{input.foo.bar}}`: Truy cập đường dẫn `foo.bar` trong `input.data`.
- `{{nodes.node_1.body.id}}`: Truy cập đường dẫn `body.id` trong `input.upstream_outputs["node_1"]`.
- Nếu đường dẫn không tồn tại: thay bằng chuỗi rỗng `""` (hoặc giữ nguyên tùy cấu hình; trong MVP thay bằng chuỗi rỗng và log warning để tránh crash).

---

## 6. Cách thêm một Node mới vào AutoFlow

Quy trình mở rộng chỉ gồm 3 bước gọn nhẹ trong `autoflow-nodes`:

1. Tạo file mới `crates/autoflow-nodes/src/nodes/my_new_node.rs`.
2. Định nghĩa struct `MyNewNode` + struct config `MyNewNodeConfig` (derive `serde::Deserialize`), triển khai trait `NodeExecutor` (`metadata`, `validate_config`, `execute`).
3. Đăng ký thêm 1 dòng trong `NodeRegistry::with_default_nodes()`:
   ```rust
   registry.register(Arc::new(MyNewNode::new()));
   ```

**Không cần chỉnh sửa**: `autoflow-core`, `ExecutionEngine`, `autoflow-storage`, SQLite schema, hay `autoflow-server` handlers. Frontend tự động nhận biết Node mới qua endpoint `GET /api/nodes`.
