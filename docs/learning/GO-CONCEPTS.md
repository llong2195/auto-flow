# GO-CONCEPTS.md — Các khái niệm Go trong dự án AutoFlow (Đối chiếu từ Rust)

Tài liệu này giúp bạn học **Go idiomatic** trực tiếp thông qua ngữ cảnh thực tế của **AutoFlow**, dành riêng cho người đã đọc và hiểu phiên bản Rust ([RUST-CONCEPTS.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/learning/RUST-CONCEPTS.md) và [CODE-WALKTHROUGH.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/learning/CODE-WALKTHROUGH.md)). Thay vì giải thích lý thuyết chung chung, mỗi khái niệm đều đặt cạnh cách giải quyết tương ứng trong hệ sinh thái Rust của AutoFlow và dẫn link trực tiếp tới source code trong `go/`.

> **Trạng thái hiện tại (`[ĐÃ TRIỂN KHAI]`)**: Toàn bộ backend AutoFlow Go (`go1.27.4`) gồm 5 packages (`internal/core`, `internal/nodes`, `internal/storage`, `internal/server`, `cmd/server`) đã hoàn tất và pass kiểm tra `gofmt`, `go vet ./...`, và `go test -race -count=1 ./...` trên toàn bộ 63 top-level test functions. Tất cả 12 nhóm khái niệm bên dưới đều đã liên kết trực tiếp tới source code thực tế.

---

## Bảng đối chiếu tổng quan Rust $\leftrightarrow$ Go trong AutoFlow

| Thành phần / Khái niệm AutoFlow | Phiên bản Rust (`crates/`) | Phiên bản Go (`go/`) | Điểm khác biệt cốt lõi | Vị trí trong Go |
| :--- | :--- | :--- | :--- | :--- |
| **Tổ chức mã nguồn & ranh giới** | Cargo Workspace 4 crates (`autoflow-core`, `autoflow-nodes`, `autoflow-storage`, `autoflow-server`) | 1 Go Module (`go.mod`) + `internal/{core,nodes,storage,server}` + `cmd/server` | Go dùng thư mục `internal/` và cấm circular import ở cấp package; visibility chỉ cần viết hoa/thường | [go.mod](file:///home/llong2195/Desktop/dev/auto-flow/go/go.mod), [main.go](file:///home/llong2195/Desktop/dev/auto-flow/go/cmd/server/main.go) |
| **Domain Models & JSON** | `struct`, `enum` (sum types) + `#[derive(Serialize, Deserialize)]` | `struct`, typed `const` strings, `*T`, `json.RawMessage`, custom `UnmarshalJSON`, struct embedding | Go không có algebraic `enum`; dùng `json.RawMessage` (cẩn thận phân biệt với `[]byte`) và custom `UnmarshalJSON` để tránh `nil` slice | [model.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/model.go), [execution_repo.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/storage/execution_repo.go) |
| **Quản lý bộ nhớ** | Ownership, Borrowing (`&T`, `&mut T`), Lifetimes (`'a`, `'static`) | Garbage Collector (GC) + Escape Analysis + `bytes.Clone` / `maps.Clone` | Không còn borrow checker hay `'static` khi spawn goroutine; vẫn cần clone slice/map khi tách sở hữu giữa goroutines | [engine.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/engine.go) |
| **Đa hình Node Contract** | `trait NodeExecutor` + `#[async_trait]` + `Arc<dyn NodeExecutor>` | `type NodeExecutor interface` (implicit satisfaction) + `var _ NodeExecutor = (*T)(nil)` | Struct chỉ cần có đủ method là tự thỏa interface, không cần `impl Trait` hay `Arc<dyn ...>` | [node.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/node.go), [registry.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/nodes/registry.go) |
| **Xử lý lỗi** | `Result<T, E>`, toán tử `?`, `thiserror`, `anyhow` | Multiple return `(T, error)`, sentinel errors, `Unwrap() error` / `[]error`, `errors.Is` / `errors.As` | Lỗi là giá trị tường minh (`if err != nil`); kiểm tra chuỗi lỗi wrap bằng `errors.Is`/`errors.As` | [error.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/error.go), [storage/error.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/storage/error.go), [server/error.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/error.go) |
| **Thực thi đồng thời DAG** | `tokio::task::JoinSet` + `async/await` + `tokio::spawn` | Goroutines (`go func()`) + buffered `resCh` + `sync.WaitGroup` + `sync.Mutex`/`RWMutex` | Go không có `async/await` hay màu hàm (*function coloring*); runtime M:N tự park/resume goroutine khi I/O | [engine.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/engine.go), [state.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/state.go) |
| **Truyền sự kiện (`ExecutionEvent`)** | `tokio::sync::mpsc` (Engine $\to$ DB) + `tokio::sync::broadcast` (DB $\to$ SSE) | Buffered `chan<- ExecutionEvent` (Engine $\to$ DB) + `eventHub` fan-out (`sub.ch` + `sub.lagCh`) | Go không có `broadcast` channel chuẩn; viết `eventHub` với `sync.Mutex` + non-blocking send + `lagCh` | [runner.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/runner.go), [state.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/state.go) |
| **Hủy ngang & Timeout** | `tokio_util::sync::CancellationToken` (`child_token()` cho fail-fast) | `context.Context` (`context.WithCancel`, `activeCtx` con cho fail-fast, `context.WithTimeout`) | Chuẩn chung xuyên suốt HTTP request, Engine, `DelayNode`, `HttpRequestNode`, SQLite và shutdown | [engine.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/engine.go), [http_request.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/nodes/http_request.go) |
| **Đua đa luồng sự kiện** | Macro `tokio::select! { biased; ... }` | Câu lệnh `select { case ...: default: }` | `select` của Go chọn **ngẫu nhiên đồng đều** khi nhiều nhánh sẵn sàng; dùng `if ctx.Err() != nil` khi cần ưu tiên | [engine.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/engine.go), [delay.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/nodes/delay.go), [handlers_sse.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/handlers_sse.go) |
| **SQLite Persistence** | `SQLx` (`SqlitePool`, `Transaction`, compile-time checked macros) | `database/sql` + Pure-Go `modernc.org/sqlite` + `withTx` (`defer tx.Rollback()`) | Tách interface chuẩn (`database/sql`) khỏi driver; gắn PRAGMA trực tiếp trên DSN để mọi connection kế thừa | [sqlite.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/storage/sqlite.go), [workflow_repo.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/storage/workflow_repo.go) |
| **Schema Migrations** | Macro `sqlx::migrate!("./migrations")` | `//go:embed migrations/*.sql` (`embed.FS`) + bảng `schema_migrations` | Nhúng file SQL trực tiếp vào binary bằng stdlib `embed`, tự chạy idempotent trong transaction | [sqlite.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/storage/sqlite.go), [0001_initial_schema.sql](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/storage/migrations/0001_initial_schema.sql) |
| **HTTP Server & SSE** | `Axum` (Tower layers, generic extractors, `stream::unfold`) | `net/http` stdlib (`http.ServeMux` Go 1.22+ `{id}`, `corsMiddleware`, `http.Flusher`) | Không cần framework ngoài: routing `"GET /api/workflows/{id}"` và SSE `Flusher` có sẵn trong stdlib | [router.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/router.go), [handlers_sse.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/handlers_sse.go) |
| **Kiểm thử & An toàn đồng thời** | `cargo test` (`#[tokio::test]`) + kiểm tra data race lúc biên dịch | `go test -race ./...` (table-driven tests, `httptest`, Dynamic Race Detector) | Borrow checker Rust chặn data race lúc compile; Go dựa vào thiết kế channel/mutex + `-race` lúc chạy test | [engine_test.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/engine_test.go), [sse_test.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/sse_test.go) |

---

## Tổng quan trạng thái các khái niệm

| # | Khái niệm Go | Trạng thái | Tầng áp dụng thực tế |
| :-: | :--- | :--- | :--- |
| 1 | Go Modules, Packages & `internal/` | `[ĐÃ TRIỂN KHAI]` | [go.mod](file:///home/llong2195/Desktop/dev/auto-flow/go/go.mod), `internal/*`, [cmd/server](file:///home/llong2195/Desktop/dev/auto-flow/go/cmd/server/main.go) |
| 2 | Structs, Embedding, Zero Values & JSON Tags | `[ĐÃ TRIỂN KHAI]` | [model.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/model.go), [engine.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/engine.go), [execution_repo.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/storage/execution_repo.go) |
| 3 | Interfaces & Duck Typing vs Rust Traits/`dyn` | `[ĐÃ TRIỂN KHAI]` | [node.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/node.go), [registry.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/nodes/registry.go), [execution_repo.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/storage/execution_repo.go) |
| 4 | Error Values, `errors.Is` / `errors.As` vs `Result`/`thiserror` | `[ĐÃ TRIỂN KHAI]` | [core/error.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/error.go), [storage/error.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/storage/error.go), [server/error.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/error.go) |
| 5 | Goroutines & `sync` vs Tokio `JoinSet` | `[ĐÃ TRIỂN KHAI]` | [engine.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/engine.go), [state.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/state.go), [runner.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/runner.go) |
| 6 | Channels vs `mpsc` / `broadcast` | `[ĐÃ TRIỂN KHAI]` | [engine.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/engine.go), [state.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/state.go), [runner.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/runner.go) |
| 7 | `context.Context` vs `CancellationToken` | `[ĐÃ TRIỂN KHAI]` | [engine.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/engine.go), [delay.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/nodes/delay.go), [http_request.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/nodes/http_request.go), [runner.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/runner.go) |
| 8 | `select` vs `tokio::select!` | `[ĐÃ TRIỂN KHAI]` | [engine.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/engine.go), [delay.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/nodes/delay.go), [handlers_sse.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/handlers_sse.go), [main.go](file:///home/llong2195/Desktop/dev/auto-flow/go/cmd/server/main.go) |
| 9 | `database/sql` + `modernc.org/sqlite` vs `SQLx` | `[ĐÃ TRIỂN KHAI]` | [sqlite.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/storage/sqlite.go), [workflow_repo.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/storage/workflow_repo.go), [execution_repo.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/storage/execution_repo.go) |
| 10 | `net/http` Stdlib Router & SSE vs `Axum` | `[ĐÃ TRIỂN KHAI]` | [router.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/router.go), [handlers_workflow.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/handlers_workflow.go), [handlers_execution.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/handlers_execution.go), [handlers_sse.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/handlers_sse.go) |
| 11 | `embed.FS` Migrations vs `sqlx::migrate!` | `[ĐÃ TRIỂN KHAI]` | [sqlite.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/storage/sqlite.go), [0001_initial_schema.sql](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/storage/migrations/0001_initial_schema.sql) |
| 12 | `testing`, `httptest` & `-race` Detector | `[ĐÃ TRIỂN KHAI]` | Tất cả 10 file `*_test.go` trong `go/` |

---

## 1. Go Modules, Packages và `internal/` `[ĐÃ TRIỂN KHAI]`

- **Khái niệm**:
  - **Go Module (`go.mod`)**: Đơn vị quản lý phiên bản và phụ thuộc của cả dự án (tương tự `Cargo.toml` workspace).
  - **Package**: Mỗi thư mục chứa các file `.go` cùng khai báo `package <tên>` ở dòng đầu. Tất cả file trong cùng một thư mục tự động thuộc cùng một package và nhìn thấy mọi symbol viết thường (*package-private*) của nhau mà không cần `mod.rs` hay `lib.rs`.
  - **Visibility**: Go không có `pub` hay `pub(crate)`. Ký hiệu bắt đầu bằng **chữ hoa** (`Workflow`, `NewExecutionEngine`) là exported; bắt đầu bằng **chữ thường** (`edgeState`, `collectUniqueNodes`) là ẩn trong package.
  - **Thư mục `internal/`**: Quy tắc do trình biên dịch Go cưỡng chế — mọi package nằm dưới `go/internal/...` chỉ có thể được import bởi code nằm cùng module `github.com/autoflow/autoflow-go`.
- **Đối chiếu với Rust trong AutoFlow**:
  - Phiên bản Rust dùng Cargo Workspace ([Cargo.toml](file:///home/llong2195/Desktop/dev/auto-flow/Cargo.toml)) gồm 4 crates (`autoflow-core`, `autoflow-nodes`, `autoflow-storage`, `autoflow-server`).
  - Phiên bản Go giữ nguyên kiến trúc **Modular Monolith 4 tầng** từ [SYSTEM-DESIGN.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/architecture/SYSTEM-DESIGN.md) với 4 packages nội bộ (`core`, `nodes`, `storage`, `server`) và binary entrypoint tại `go/cmd/server`.
  - Trình biên dịch Go **cấm tuyệt đối import vòng** (circular import) giữa các packages, giúp hướng phụ thuộc một chiều (`server -> core, nodes, storage`; `nodes -> core`; `storage -> core`) được đảm bảo cứng ngay lúc build.
- **Ví dụ thực tế từ AutoFlow Go**:
  ```go
  // go/go.mod
  module github.com/autoflow/autoflow-go

  go 1.27.4

  require (
      github.com/google/uuid v1.6.0
      modernc.org/sqlite v1.64.0
  )
  ```
- **Vị trí thực tế trong AutoFlow Go**:
  - [go/go.mod](file:///home/llong2195/Desktop/dev/auto-flow/go/go.mod) (khai báo module tối giản chỉ với `uuid` và `modernc.org/sqlite`, không kéo web framework hay ORM).
  - Ranh giới package lõi: [model.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/model.go) (`package core` không import HTTP/SQLite/nodes).
  - Entrypoint binary: [cmd/server/main.go](file:///home/llong2195/Desktop/dev/auto-flow/go/cmd/server/main.go) (`package main` kết nối `storage` và `server`).
- **Những điểm cần chú ý**:
  - Tên package nên ngắn, viết thường, một từ (`core`, `nodes`, `storage`, `server`).
  - Không đặt code tái sử dụng chung vào package `util`; đặt vào đúng package sở hữu trách nhiệm (`cloneRawJSON` nằm ngay trong `core`, `marshalJSONNoEscape` nằm trong `nodes`).

---

## 2. Structs, Embedding, Zero Values và JSON Tags `[ĐÃ TRIỂN KHAI]`

- **Khái niệm**:
  - **Struct Tags**: Chuỗi metadata như `` `json:"node_type"` `` chỉ dẫn cho `encoding/json` khớp tên trường `snake_case` của [API-SPEC.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/architecture/API-SPEC.md).
  - **Typed Constants thay Algebraic Enum**: Go không có `enum` sum-type như Rust ([execution.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/model/execution.rs)). Thay vào đó, Go tạo kiểu mới (`type ExecutionStatus string`) + nhóm `const (...)` + các method (`String()`, `IsTerminal()`, `IsValid()`) + `UnmarshalJSON` để kiểm tra giá trị hợp lệ khi decode JSON.
  - **`json.RawMessage`**: Kiểu tương ứng `[]byte` cho phép giữ nguyên JSON thô chưa giải mã cho các field động (`WorkflowNode.Config`, `NodeContext.Config`, `NodeInput.Data`, `ExecutionEvent.Payload`).
  - **Struct Embedding**: Nhúng trực tiếp một struct vào struct khác để tái sử dụng các trường và JSON serialization phẳng (flat JSON).
- **Đối chiếu với Rust trong AutoFlow**:
  - Ở Rust ([workflow.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/model/workflow.rs)), Serde xử lý mặc định với `#[serde(default)]` và `Option<T>`.
  - Ở Go, `Workflow`, `WorkflowNode` và `WorkflowEdge` trong [model.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/model.go) tự cài đặt `UnmarshalJSON` để:
    - Chuyển `nil` slice thành `[]WorkflowNode{}` / `[]WorkflowEdge{}` (tránh encode thành JSON `null` gây lỗi cho Frontend TypeScript).
    - Mặc định `WorkflowNode.Config` thành `{}` nếu bị bỏ qua.
    - Dùng `*string` tạm trong `WorkflowEdge.UnmarshalJSON` để phân biệt field bị bỏ qua (gán `"default"`) với chuỗi được truyền tường minh.
  - Ở [execution_repo.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/storage/execution_repo.go), `ExecutionDetail` nhúng trực tiếp `core.Execution` (`type ExecutionDetail struct { core.Execution; NodeExecutions []core.NodeExecution ... }`) để `GET /api/executions/{id}` trả ra cấu trúc JSON phẳng khớp 100% với Rust `ExecutionDetail` (`#[serde(flatten)]`).
- **Ví dụ thực tế từ AutoFlow Go**:
  ```go
  // Trích từ go/internal/storage/execution_repo.go
  type ExecutionDetail struct {
      core.Execution // Struct embedding -> các field id, workflow_id, status... xuất hiện ở top-level JSON
      NodeExecutions []core.NodeExecution `json:"node_executions"`
  }

  // Trích từ go/internal/core/model.go: strip monotonic clock khi tạo timestamp giúp JSON round-trip khớp reflect.DeepEqual
  now := time.Now().UTC().Round(0)
  ```
- **Vị trí thực tế trong AutoFlow Go**:
  - Domain models & custom `UnmarshalJSON`: [model.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/model.go).
  - Node contracts (`NodeMetadata`, `NodeInput`, `NodeContext`, `NodeOutput`): [node.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/node.go).
  - Struct embedding cho `ExecutionDetail`: [execution_repo.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/storage/execution_repo.go).
  - `dec.UseNumber()` và `enc.SetEscapeHTML(false)` khi xử lý JSON động: [template.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/nodes/template.go).
- **Cạm bẫy thực tế đã gặp trong AutoFlow (`[]byte` vs `json.RawMessage`)**:
  - Dù `type RawMessage []byte` có kiểu nền là `[]byte`, hàm `bytes.Clone(output.Data)` trả về **`[]byte`**, KHÔNG phải `json.RawMessage`!
  - Khi đưa biến kiểu `[]byte` vào `map[string]any{"output": outData}`, `encoding/json` sẽ encode thành **chuỗi base64** thay vì JSON object! Bug này thực sự đã xảy ra trong quá trình tích hợp `server` và được sửa ngay bằng helper `cloneRawJSON` ép kiểu về `json.RawMessage(bytes.Clone(raw))` trong [engine.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/engine.go).
  - Ngoài ra, đừng quên `time.Now().UTC().Round(0)` để xóa monotonic clock reading khỏi `time.Time` trước khi so sánh bằng `reflect.DeepEqual` sau JSON roundtrip.

---

## 3. Interfaces và Duck Typing vs Rust Traits / `dyn Trait` `[ĐÃ TRIỂN KHAI]`

- **Khái niệm**:
  - Trong Go, `interface` định nghĩa tập chữ ký method. Bất kỳ kiểu nào có đủ các method đó sẽ **tự động thỏa mãn interface** (*implicit satisfaction* — duck typing được kiểm tra tĩnh lúc biên dịch), không cần `implements` hay `impl Trait for Type`.
  - Một giá trị interface ở Go thực chất là cặp `(type, value)`, nên tự thân nó đã hỗ trợ đa hình động tương đương `dyn Trait`, không cần `Arc` hay `Box`.
  - **Compile-time assertion**: Để trình biên dịch báo lỗi ngay nếu viết thiếu hoặc sai chữ ký method, Go dùng idiom `var _ InterfaceName = (*ConcreteType)(nil)`.
- **Đối chiếu với Rust trong AutoFlow**:
  - Trong [crates/autoflow-core/src/node.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/node.rs), Rust cần `#[async_trait]` và `HashMap<String, Arc<dyn NodeExecutor>>` tại [registry.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-nodes/src/registry.rs).
  - Trong Go, `NodeExecutor` và `NodeResolver` tại [node.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/node.go) dùng method bình thường với `ctx context.Context`, và `NodeRegistry` tại [nodes/registry.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/nodes/registry.go) lưu trực tiếp `map[string]core.NodeExecutor`.
  - Ngoài ra, `internal/storage` cũng tận dụng interface nhỏ gọn ngay tại nơi dùng: `type rowScanner interface { Scan(dest ...any) error }` trong [execution_repo.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/storage/execution_repo.go) giúp cả `*sql.Row` lẫn `*sql.Rows` dùng chung hàm `scanExecutionRow`.
- **Ví dụ thực tế từ AutoFlow Go**:
  ```go
  // Compile-time check trong go/internal/nodes/registry.go & delay.go
  var _ core.NodeResolver = (*NodeRegistry)(nil)
  var _ core.NodeExecutor = (*DelayNode)(nil)
  ```
- **Vị trí thực tế trong AutoFlow Go**:
  - `NodeExecutor` và `NodeResolver`: [node.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/node.go).
  - Implement `NodeResolver`: [registry.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/nodes/registry.go).
  - 5 implementations của `NodeExecutor`: [manual_trigger.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/nodes/manual_trigger.go), [http_request.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/nodes/http_request.go), [condition.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/nodes/condition.go), [delay.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/nodes/delay.go), [log.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/nodes/log.go).
  - Interface nội bộ `rowScanner`: [execution_repo.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/storage/execution_repo.go).
- **Những điểm cần chú ý**:
  - **Rule of thumb**: *"Accept interfaces, return structs"* — `NewExecutionEngine(resolver NodeResolver)` nhận interface, trong khi `NewDefaultRegistry()` trả về `*NodeRegistry`.
  - **Cạm bẫy "Typed Nil Interface"**: Nếu trả về con trỏ nil kiểu `*ValidationError` cho kiểu trả về `error`, `err != nil` sẽ là `true`! Luôn `return nil` tường minh khi không có lỗi (như trong [validation.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/validation.go)).

---

## 4. Error Values, `errors.Is` / `errors.As` vs `Result` / `thiserror` `[ĐÃ TRIỂN KHAI]`

- **Khái niệm**:
  - Lỗi trong Go là một giá trị bình thường cài đặt interface `type error interface { Error() string }`.
  - Kết hợp **sentinel errors** (`errors.New`), typed structs cài đặt `Unwrap() error` (hoặc `Unwrap() []error` từ Go 1.20+ để giữ nhiều nguyên nhân song song), **`errors.Is`** (kiểm tra sentinel) và **`errors.As`** (trích xuất struct lỗi có cấu trúc).
- **Đối chiếu với Rust trong AutoFlow**:
  - Trong [crates/autoflow-core/src/error.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/error.rs), Rust dùng `thiserror` để định nghĩa `ValidationError`, `DomainError`, `EngineError`, `NodeError`.
  - Trong Go:
    - [core/error.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/error.go) định nghĩa `ValidationError` (chứa `Issues []ValidationIssue`), các sentinels (`ErrEmptyWorkflowName`, `ErrNotFound`, `ErrExecutorNotFound`, `ErrEventChannelClosed`, `ErrInvalidConfig`, `ErrCancelled`, `ErrExecutionFailed`), và các wrapper structs (`NotFoundError`, `ExecutorNotFoundError`, `NodeError`) với `Unwrap() error`.
    - [storage/error.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/storage/error.go) định nghĩa `StorageError` cài `Unwrap() []error` trả về cả `Kind` (`ErrNotFound = core.ErrNotFound`, `ErrConflict`, `ErrDatabase`...) lẫn nguyên nhân gốc `Err` (`core.NewNotFoundError(...)` hoặc lỗi SQLite). Nhờ vậy caller kiểm tra `errors.Is(err, storage.ErrNotFound)` hay `errors.Is(err, core.ErrNotFound)` đều khớp!
    - [server/error.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/error.go) ánh xạ tập trung qua `writeDomainError(w, err)`: dùng `errors.As(err, &valErr)` để trả HTTP `422 VALIDATION_ERROR` kèm mảng `details`, và `errors.Is` cho `400` / `404` / `409` / `500` theo [API-SPEC.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/architecture/API-SPEC.md).
- **Ví dụ thực tế từ AutoFlow Go**:
  ```go
  // Trích từ go/internal/server/error.go
  var valErr *core.ValidationError
  if errors.As(err, &valErr) {
      writeError(w, http.StatusUnprocessableEntity, errCodeValidationError, valErr.Error(), valErr.Issues...)
      return
  }
  switch {
  case errors.Is(err, core.ErrEmptyWorkflowName):
      writeError(w, http.StatusBadRequest, errCodeBadRequest, err.Error())
  case errors.Is(err, storage.ErrNotFound):
      writeError(w, http.StatusNotFound, errCodeNotFound, err.Error())
  case errors.Is(err, storage.ErrConflict):
      writeError(w, http.StatusConflict, errCodeConflict, err.Error())
  }
  ```
- **Vị trí thực tế trong AutoFlow Go**:
  - Domain, Engine & Node errors: [core/error.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/error.go).
  - Storage multi-unwrap errors: [storage/error.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/storage/error.go).
  - HTTP API error mapping: [server/error.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/error.go).
- **Những điểm cần chú ý**:
  - Luôn dùng `errors.Is` / `errors.As` thay vì so sánh `==` hay kiểm tra chuỗi `err.Error()`, vì lỗi thường được wrap thêm ngữ cảnh qua `fmt.Errorf("...: %w", err)` hoặc `StorageError`.

---

## 5. Goroutines & `sync` (`WaitGroup`, `Mutex`, `RWMutex`) vs Tokio `JoinSet` `[ĐÃ TRIỂN KHAI]`

- **Khái niệm**:
  - **Goroutine**: Green thread nhẹ do Go runtime M:N quản lý, khởi chạy bằng `go func(...) { ... }(...)`. Không phân biệt `sync` vs `async` (*no function coloring*).
  - **`sync.WaitGroup`**: Đếm số lượng goroutine nền đang chạy để chờ tất cả kết thúc sạch sẽ trước khi shutdown (`Add`, `defer Done()`, `Wait()`).
  - **`sync.Mutex` / `sync.RWMutex`**: Bảo vệ vùng nhớ chia sẻ nhiều goroutine (map `activeCancels`, `eventHubs`, `NodeRegistry.executors`).
- **Đối chiếu với Rust trong AutoFlow**:
  - Ở Rust ([engine.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/engine.rs)), `ExecutionEngine` dùng `tokio::task::JoinSet` và `join_set.join_next()`.
  - Trong Go ([core/engine.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/engine.go)), `ExecutionEngine` duy trì kiến trúc **Single-Owner Event Loop**:
    - Goroutine chính (`executionRuntime.run`) sở hữu độc quyền `nodeStatuses`, `outputs`, `edgeStates`, `eventSeq` — nên **không cần bất kỳ `Mutex` nào** bên trong `executionRuntime`!
    - Mỗi node sẵn sàng được spawn bằng `go func(executor NodeExecutor, nc NodeContext, in NodeInput) { ... }(exec, nodeCtx, input)` kèm `defer recover()` (để panic trong node không làm sập toàn bộ server mà chuyển thành fail-fast error!) và gửi kết quả về buffered `resCh`.
    - Các slice/map đưa vào worker (`NodeContext.Config`, `NodeInput.Data`, `NodeInput.UpstreamOutputs`) đều được copy qua `bytes.Clone` để cô lập bộ nhớ.
  - Ở tầng server ([state.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/state.go)):
    - `AppState` dùng `sync.Mutex` cho `activeCancels` và `eventHubs`, cùng `sync.WaitGroup` (`state.wg`) theo dõi 2 goroutine nền của mỗi `SpawnExecution`.
    - Áp dụng mẫu **snapshot-then-unlock**: `CancelAll()` copy danh sách `CancelFunc` ra slice cục bộ rồi mới `s.mu.Unlock()`, sau đó mới gọi `cancel()`; `subscribeEvents()` lấy con trỏ `hub` rồi `s.mu.Unlock()` trước khi khóa `hub.mu` — loại bỏ hoàn toàn nguy cơ deadlock lồng mutex!
    - [registry.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/nodes/registry.go) dùng `sync.RWMutex` (`RLock()` cho `Get`/`ListMetadata` đọc song song, `Lock()` cho `Register`).
- **Ví dụ thực tế từ AutoFlow Go**:
  ```go
  // Trích từ go/internal/server/state.go
  func (s *AppState) subscribeEvents(executionID uuid.UUID) *eventSubscriber {
      // Snapshot con trỏ hub dưới s.mu và nhả khóa ngay trước khi gọi hub.subscribe()
      s.mu.Lock()
      hub := s.eventHubs[executionID]
      s.mu.Unlock()
      if hub == nil {
          return nil
      }
      return hub.subscribe()
  }
  ```
- **Vị trí thực tế trong AutoFlow Go**:
  - Single-owner runtime & panic recovery: [engine.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/engine.go).
  - `AppState` (`sync.Mutex`, `sync.WaitGroup`) & `eventHub`: [state.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/state.go).
  - `NodeRegistry` (`sync.RWMutex`): [registry.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/nodes/registry.go).
- **Những điểm cần chú ý**:
  - `resCh := make(chan nodeTaskResult, len(r.workflow.Nodes))` được cấp buffer đúng bằng số node trong workflow để đảm bảo nếu `drainInflightTasks` hết `cancelGracePeriod` (2s) và thoát sớm, các goroutine node bị treo vẫn có chỗ gửi vào `resCh` mà không bị goroutine leak.

---

## 6. Channels vs `mpsc` / `broadcast` `[ĐÃ TRIỂN KHAI]`

- **Khái niệm**:
  - **Channel (`chan T`)**: Đường ống giao tiếp FIFO an toàn giữa các goroutine, hỗ trợ thu hẹp chiều ở signature (`chan<- T` chỉ-gửi, `<-chan T` chỉ-nhận).
  - **`close(ch)` & `for ev := range ch`**: Chỉ bên gửi đóng channel khi kết thúc; bên nhận dùng `for ... range` hoặc kiểm tra `, open := <-ch` để biết channel đã đóng.
- **Đối chiếu với Rust trong AutoFlow**:
  - **Engine $\to$ Event Consumer (`mpsc`)**:
    - [runner.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/runner.go) tạo `eventCh := make(chan core.ExecutionEvent, 128)`.
    - Engine goroutine nhận `eventCh chan<- core.ExecutionEvent` và chịu trách nhiệm `defer close(eventCh)` khi `Execute` kết thúc. Trong `engineRuntime.emit`, một `defer recover()` bảo vệ phòng trường hợp caller đóng `eventCh` bất thường (trả về `ErrEventChannelClosed`).
    - Event consumer goroutine đọc tuần tự `for ev := range eventCh`, ghi xuống SQLite qua `ApplyEvent` rồi gọi `hub.publish(ev)`.
  - **Event Consumer $\to$ Nhiều SSE Clients (`broadcast`)**:
    - Vì Go không có `tokio::sync::broadcast` sẵn, [state.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/state.go) cài đặt `eventHub`: mỗi subscriber có `ch` (buffered 128) và `lagCh` (buffered 1).
    - Khi `hub.publish(ev)` chạy, nó nhân bản event bằng `cloneEvent(ev)` rồi gửi non-blocking (`select { case sub.ch <- cloneEvent(ev): default: ... }`). Nếu client chậm làm đầy buffer, hub báo tín hiệu vào `sub.lagCh` để SSE handler tự truy vấn bù các sự kiện bị lỡ từ SQLite!
- **Ví dụ thực tế từ AutoFlow Go**:
  ```go
  // Trích từ go/internal/server/state.go
  for _, sub := range h.subscribers {
      select {
      case sub.ch <- cloneEvent(ev):
      default:
          // Báo lag non-blocking để SSE reader tự catch up từ SQLite
          select {
          case sub.lagCh <- struct{}{}:
          default:
          }
      }
  }
  ```
- **Vị trí thực tế trong AutoFlow Go**:
  - Gửi `ExecutionEvent` & guard channel đóng: [engine.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/engine.go).
  - Tạo channel, đóng `eventCh` và consumer loop: [runner.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/runner.go).
  - `eventHub` & `eventSubscriber`: [state.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/state.go).
- **Những điểm cần chú ý**:
  - `hub.close()` đóng toàn bộ `sub.ch` sau khi `eventCh` đóng (`runner.go` dòng 71), giúp các SSE client biết đã hết luồng live và chạy một lượt DB catch-up cuối trước khi đóng HTTP stream.

---

## 7. `context.Context` vs `CancellationToken` `[ĐÃ TRIỂN KHAI]`

- **Khái niệm**:
  - `context.Context` là chuẩn thống nhất của Go để truyền tín hiệu hủy, timeout/deadline và gắn vào tham số đầu tiên của hàm.
  - Cây context có tính kế thừa một chiều: hủy cha tự động hủy con, nhưng hủy con **không** làm hủy cha.
- **Đối chiếu với Rust trong AutoFlow**:
  - **Tách External Cancel vs Fail-Fast** (tương đương `external_cancel.child_token()` trong Rust):
    - Trong [engine.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/engine.go), `executionRuntime.run(parentCtx)` tạo `activeCtx, activeCancel := context.WithCancel(parentCtx)`.
    - Khi một node gặp lỗi (`firstError`), Engine gọi `activeCancel()` để hủy các nhánh song song khác mà **không** làm `parentCtx.Err()` khác `nil`. Cuối hàm, Engine kiểm tra `r.firstError != nil` trước `parentCtx.Err() != nil` để trả đúng `failed` thay vì `cancelled`.
  - **Tách Timeout nội bộ Node với Cancel Execution**:
    - Trong [http_request.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/nodes/http_request.go), `reqCtx, cancel := context.WithTimeout(ctx, ...)` bao lấy `http.NewRequestWithContext(reqCtx, ...)`. Nếu hết `timeout_ms` của node, `reqCtx` báo `DeadlineExceeded` nhưng `ctx.Err()` vẫn là `nil` $\implies$ trả `ErrExecutionFailed` (fail-fast). Nếu parent `ctx` bị hủy $\implies$ trả `core.ErrCancelled`.
    - Tương tự, `isNodeCancelledErr(err, activeCtx)` trong [engine.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/engine.go) chỉ coi `context.Canceled` là hủy khi `activeCtx.Err() != nil`.
  - **Tách Context của HTTP `POST /execute` khỏi Background Run**:
    - Trong [runner.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/runner.go), `SpawnExecution` dùng `r.Context()` cho thao tác DB `CreatePending`, nhưng tạo `execCtx, cancel := context.WithCancel(context.Background())` cho goroutine nền! Nếu dùng nhầm `r.Context()` cho Engine, ngay khi server trả `202 Accepted` thì execution sẽ bị hủy theo HTTP request!
- **Ví dụ thực tế từ AutoFlow Go**:
  ```go
  // Trích từ go/internal/nodes/delay.go
  timer := time.NewTimer(time.Duration(*cfg.DurationMS) * time.Millisecond)
  defer timer.Stop()

  select {
  case <-ctx.Done():
      return core.NodeOutput{}, core.ErrCancelled
  case <-timer.C:
      if ctx.Err() != nil {
          return core.NodeOutput{}, core.ErrCancelled
      }
      return core.NewDefaultNodeOutput(bytes.Clone(input.Data)), nil
  }
  ```
- **Vị trí thực tế trong AutoFlow Go**:
  - `activeCtx` vs `parentCtx` và `isNodeCancelledErr`: [engine.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/engine.go).
  - `DelayNode` timer + cancel: [delay.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/nodes/delay.go).
  - `HttpRequestNode` child timeout + cancel: [http_request.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/nodes/http_request.go).
  - `SpawnExecution` detached background context: [runner.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/runner.go).
  - `r.Context()` hủy SSE stream khi client đóng tab: [handlers_sse.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/handlers_sse.go).
- **Những điểm cần chú ý**:
  - Luôn gọi `defer cancel()` / `defer timer.Stop()` để giải phóng tài nguyên ngay khi thoát nhánh.

---

## 8. `select` vs `tokio::select!` `[ĐÃ TRIỂN KHAI]`

- **Khái niệm**:
  - `select` là câu lệnh ngôn ngữ cho phép chờ đồng thời nhiều channel (`<-ctx.Done()`, `<-resCh`, `<-ticker.C`, `<-sub.lagCh`).
  - Khác với `tokio::select! { biased; }`, Go chọn **ngẫu nhiên đồng đều** khi nhiều nhánh cùng sẵn sàng.
- **Đối chiếu với Rust trong AutoFlow**:
  - Vì `select` của Go không có từ khóa `biased`, cả [engine.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/engine.go) và [delay.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/nodes/delay.go) đều kiểm tra thêm `if parentCtx.Err() != nil` / `if ctx.Err() != nil` trước hoặc ngay sau nhánh hoàn thành để đảm bảo tính xác định (*deterministic*) khi tín hiệu hủy và kết quả đua nhau cùng lúc.
  - Ở [handlers_sse.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/handlers_sse.go), một vòng lặp `for { select { ... } }` duy nhất xử lý gọn cả 4 sự kiện: client disconnect (`<-ctx.Done()`), lag catch-up (`<-sub.lagCh`), live event/channel close (`ev, open := <-sub.ch`), và keepalive 15s (`<-ticker.C`).
  - Ở [cmd/server/main.go](file:///home/llong2195/Desktop/dev/auto-flow/go/cmd/server/main.go), `select` đua giữa lỗi server (`<-serveErrCh`) và tín hiệu hệ điều hành (`<-sigCtx.Done()`).
- **Ví dụ thực tế từ AutoFlow Go**:
  ```go
  // Trích từ go/internal/core/engine.go
  for r.inFlight > 0 {
      // Ưu tiên phát hiện external cancellation trước nếu cả parentCtx.Done() và resCh cùng sẵn sàng.
      if parentCtx.Err() != nil {
          activeCancel()
          break
      }
      select {
      case <-parentCtx.Done():
          activeCancel()
      case res := <-resCh:
          r.inFlight--
          if err := r.handleTaskResult(activeCtx, activeCancel, res, resCh); err != nil {
              return ExecutionSummary{}, err
          }
      }
      if activeCtx.Err() != nil {
          break
      }
  }
  ```
- **Vị trí thực tế trong AutoFlow Go**:
  - Engine loop & drain timeout: [engine.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/engine.go).
  - Delay select: [delay.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/nodes/delay.go).
  - SSE multiplex loop: [handlers_sse.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/handlers_sse.go).
  - Server lifecycle & shutdown select: [cmd/server/main.go](file:///home/llong2195/Desktop/dev/auto-flow/go/cmd/server/main.go).

---

## 9. `database/sql` + `modernc.org/sqlite` vs `SQLx` `[ĐÃ TRIỂN KHAI]`

- **Khái niệm**:
  - `database/sql` cung cấp pool (`*sql.DB`), transaction (`*sql.Tx`), và quét kết quả (`*sql.Rows`, `*sql.Row`).
  - `modernc.org/sqlite` là driver SQLite viết bằng Pure Go, đăng ký qua `_ "modernc.org/sqlite"` và mở bằng `sql.Open("sqlite", dsn)`.
- **Đối chiếu với Rust trong AutoFlow**:
  - Ở Rust ([autoflow-storage/src/lib.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-storage/src/lib.rs)), `SqliteConnectOptions` gắn các PRAGMA lên mỗi connection trong pool.
  - Ở Go ([storage/sqlite.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/storage/sqlite.go)), `prepareDSN` tự động nối `_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_txlock=immediate` vào query string của DSN để **mọi connection mới sinh ra trong `*sql.DB` pool đều tự động kế thừa**!
  - Với `:memory:` (dùng trong tests), `Open` khóa `db.SetMaxOpenConns(1)` và `SetMaxIdleConns(1)` (vì mỗi connection in-memory là một DB độc lập); với file DB, dùng `SetMaxOpenConns(5)` và bật `PRAGMA journal_mode = WAL`.
  - Mọi thao tác ghi nhiều bảng đều dùng helper `withTx(ctx, db, fn)` kết hợp `defer func() { _ = tx.Rollback() }()` (nếu `tx.Commit()` đã chạy thì `Rollback` chỉ trả về `sql.ErrTxDone` và được bỏ qua an toàn).
- **Ví dụ thực tế từ AutoFlow Go**:
  ```go
  // Trích từ go/internal/storage/sqlite.go
  func withTx(ctx context.Context, db *sql.DB, fn func(tx *sql.Tx) error) error {
      tx, err := db.BeginTx(ctx, nil)
      if err != nil {
          return wrapDBErr("begin transaction", err)
      }
      defer func() {
          // An toàn sau Commit vì sql.ErrTxDone được bỏ qua.
          _ = tx.Rollback()
      }()
      if err := fn(tx); err != nil {
          return err
      }
      return wrapDBErr("commit transaction", tx.Commit())
  }
  ```
- **Vị trí thực tế trong AutoFlow Go**:
  - Connection pool, PRAGMAs, DSN & helpers (`sql.NullString`, `parseUUID`): [sqlite.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/storage/sqlite.go).
  - Workflow CRUD & conflict check: [workflow_repo.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/storage/workflow_repo.go).
  - Execution projection (`ApplyEvent`) & startup recovery (`CleanupStaleExecutions`): [execution_repo.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/storage/execution_repo.go).
- **Những điểm cần chú ý**:
  - Trong [workflow_repo.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/storage/workflow_repo.go), khi `Update`, bắt buộc phải `DELETE FROM workflow_edges` **trước** `DELETE FROM workflow_nodes` vì bảng `workflow_edges` có khóa ngoại trỏ tới `workflow_nodes` và `PRAGMA foreign_keys = ON` đang bật!

---

## 10. `net/http` Stdlib Router & SSE vs `Axum` `[ĐÃ TRIỂN KHAI]`

- **Khái niệm**:
  - Từ **Go 1.22+**, `http.ServeMux` hỗ trợ routing trực tiếp theo HTTP Method + Path Parameter (`"GET /api/workflows/{id}"`, đọc qua `r.PathValue("id")`).
  - Middleware là hàm `func(http.Handler) http.Handler`, SSE dùng `http.Flusher` ngay trên `http.ResponseWriter`.
- **Đối chiếu với Rust trong AutoFlow**:
  - Thay vì Axum + Tower + `stream::unfold` ([events.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/routes/events.rs)), `internal/server` sử dụng **100% thư viện chuẩn `net/http`**!
  - Các handler được viết theo dạng **dependency-injected closures** (`func handleGetWorkflow(state *AppState) http.HandlerFunc`), nhận `*AppState` một lần lúc khởi tạo router ([router.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/router.go)).
  - Bảo vệ body quá lớn bằng `http.MaxBytesReader(w, r.Body, 10<<20)` trong [handlers_workflow.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/handlers_workflow.go), và hỗ trợ graceful shutdown qua `signal.NotifyContext` + `srv.Shutdown` trong [cmd/server/main.go](file:///home/llong2195/Desktop/dev/auto-flow/go/cmd/server/main.go).
- **Ví dụ thực tế từ AutoFlow Go**:
  ```go
  // Trích từ go/internal/server/router.go
  mux := http.NewServeMux()
  mux.HandleFunc("GET /api/health", handleHealth)
  mux.HandleFunc("GET /api/nodes", handleListNodes(state))
  mux.HandleFunc("POST /api/workflows", handleCreateWorkflow(state))
  mux.HandleFunc("GET /api/workflows/{id}", handleGetWorkflow(state))
  mux.HandleFunc("GET /api/executions/{id}/events", handleStreamExecutionEvents(state))
  return corsMiddleware(mux)
  ```
- **Vị trí thực tế trong AutoFlow Go**:
  - Router & CORS middleware & `/api/health`, `/api/nodes`: [router.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/router.go).
  - Workflow REST endpoints: [handlers_workflow.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/handlers_workflow.go).
  - Execution & Cancel endpoints: [handlers_execution.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/handlers_execution.go).
  - SSE streaming & DB catch-up: [handlers_sse.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/handlers_sse.go).
  - Server entrypoint & graceful shutdown: [cmd/server/main.go](file:///home/llong2195/Desktop/dev/auto-flow/go/cmd/server/main.go).
- **Những điểm cần chú ý**:
  - Trong `cmd/server/main.go`, `http.Server` chỉ đặt `ReadHeaderTimeout: 10 * time.Second` (không đặt `WriteTimeout` ngắn toàn cục) để các kết nối SSE chạy dài không bị cắt ngang! Khi nhận `SIGINT`/`SIGTERM`, server gọi `state.CancelAll()` **trước** `srv.Shutdown(shutdownCtx)` để các luồng SSE đang mở nhận terminal event và đóng ngay, tránh treo `srv.Shutdown`.

---

## 11. `embed.FS` Migrations vs `sqlx::migrate!` `[ĐÃ TRIỂN KHAI]`

- **Khái niệm**:
  - Chỉ thị `//go:embed migrations/*.sql` nhúng nguyên thư mục SQL vào biến `embed.FS` lúc biên dịch, giúp binary Go chạy độc lập ở bất kỳ thư mục nào mà không cần mang theo file `.sql` rời.
- **Đối chiếu với Rust trong AutoFlow**:
  - Tương đương macro `sqlx::migrate!("./migrations")` trong [autoflow-storage/src/lib.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-storage/src/lib.rs).
  - Trong [sqlite.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/storage/sqlite.go), hàm `runMigrations` tạo bảng `schema_migrations`, đọc và sắp xếp tên file từ `migrationsFS` (`0001_initial_schema.sql`), rồi chạy từng migration chưa áp dụng bên trong `withTx`.
- **Ví dụ thực tế từ AutoFlow Go**:
  ```go
  // Trích từ go/internal/storage/sqlite.go
  //go:embed migrations/*.sql
  var migrationsFS embed.FS
  ```
- **Vị trí thực tế trong AutoFlow Go**:
  - Directive & migration runner: [sqlite.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/storage/sqlite.go).
  - Schema DDL 6 bảng + 5 indexes: [0001_initial_schema.sql](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/storage/migrations/0001_initial_schema.sql).

---

## 12. `testing`, `httptest` và Race Detector (`-race`) `[ĐÃ TRIỂN KHAI]`

- **Khái niệm**:
  - Gói `testing` chuẩn hỗ trợ **table-driven tests** (`t.Run`), **`t.Helper()`**, **`t.Cleanup(...)`**, **`t.TempDir()`**.
  - Gói `net/http/httptest` cung cấp `httptest.NewServer` (mock HTTP endpoint thật trên loopback port ngẫu nhiên) và `httptest.NewRecorder` (test handler trực tiếp không cần mở socket).
  - Cờ **`go test -race`** kích hoạt Dynamic Race Detector để bắt mọi truy cập đọc/ghi đồng thời không đồng bộ giữa các goroutines.
- **Đối chiếu với Rust trong AutoFlow**:
  - Rust kiểm tra data race ngay khi biên dịch; Go dùng GC kết hợp kiến trúc tách biệt dữ liệu (channel / mutex) và xác minh lại bằng `go test -race -count=1 ./...` (`-count=1` tắt cache để luôn chạy thật).
- **Vị trí thực tế trong AutoFlow Go (63 top-level `Test*` functions)**:
  - `internal/core`: [model_test.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/model_test.go), [validation_test.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/validation_test.go), [engine_test.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/engine_test.go) (bao gồm concurrent barrier test, panic fail-fast, channel closed).
  - `internal/nodes`: [template_test.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/nodes/template_test.go), [registry_test.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/nodes/registry_test.go), [nodes_test.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/nodes/nodes_test.go) (dùng `httptest.NewServer` test timeout, cancel, concurrent HTTP calls và chạy end-to-end 5 nodes qua `ExecutionEngine`).
  - `internal/storage`: [storage_test.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/storage/storage_test.go) (test `:memory:`, file WAL, rollback FK, cascade delete, concurrent access dưới `-race`).
  - `internal/server`: [server_test.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/server_test.go), [sse_test.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/server/sse_test.go) (test full REST API, live SSE stream, replay, multi-subscriber, keepalive).
  - `cmd/server`: [main_test.go](file:///home/llong2195/Desktop/dev/auto-flow/go/cmd/server/main_test.go) (test `normalizeDatabaseDSN`, startup cleanup và graceful shutdown).
