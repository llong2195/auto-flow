# SYSTEM-DESIGN.md — Thiết kế kiến trúc tổng thể AutoFlow

## 1. Tổng quan kiến trúc

AutoFlow được thiết kế theo mô hình **Modular Monolith** (khối đơn nhất có cấu trúc module rõ ràng), chạy trên một tiến trình hệ điều hành duy nhất. Toàn bộ Backend được biên dịch thành một binary Rust duy nhất (`autoflow-server`) sử dụng Tokio asynchronous runtime và giao tiếp với Frontend React thông qua REST API và Server-Sent Events (SSE).

Lựa chọn này giúp:
- Loại bỏ độ phức tạp vận hành của Microservices, Message Broker (Redis/RabbitMQ) hay Distributed Workers trong giai đoạn MVP.
- Tận dụng tính an toàn kiểu dữ liệu (type safety) và khả năng xử lý đồng thời nhẹ của Rust/Tokio.
- Giữ ranh giới module đủ sạch để dễ đọc, dễ kiểm thử độc lập từng tầng, và có thể tách thành dịch vụ riêng trong tương lai nếu cần.

---

## 2. Sơ đồ kiến trúc tổng quan

```mermaid
flowchart TB
    subgraph Client["Frontend (React + TypeScript + Vite)"]
        UI_Editor["React Flow Canvas & Inspector"]
        UI_Query["TanStack Query (REST Client)"]
        UI_Store["Zustand Store (UI & Live State)"]
        UI_SSE["EventSource (SSE Client)"]
    end

    subgraph Process["Backend Process (autoflow-server - Tokio Runtime)"]
        subgraph ServerCrate["autoflow-server (HTTP & Application Layer)"]
            API["Axum REST Handlers"]
            SSE["Axum SSE Handler"]
            AppState["AppState (Engine, Registry, Storage, ActiveTokens, EventHub)"]
        end

        subgraph CoreCrate["autoflow-core (Domain & Engine)"]
            Domain["Domain Models (Workflow, Execution, Event)"]
            Validator["DAG Validator"]
            Engine["Execution Engine (Kahn + JoinSet)"]
            Ports["Port Traits (NodeExecutor, NodeResolver)"]
        end

        subgraph NodesCrate["autoflow-nodes (Node System)"]
            Registry["NodeRegistry (implements NodeResolver)"]
            Nodes["5 MVP Nodes (Manual, HTTP, Condition, Delay, Log)"]
        end

        subgraph StorageCrate["autoflow-storage (Persistence)"]
            SQLx["SQLx Repositories"]
            DB[("SQLite Database")]
        end
    end

    UI_Query -- "HTTP JSON (REST)" --> API
    UI_SSE <-- "text/event-stream (SSE)" --> SSE
    UI_Editor --> UI_Store
    UI_SSE --> UI_Store

    API --> AppState
    SSE --> AppState
    AppState --> Engine
    AppState --> Validator
    AppState --> Registry
    AppState --> SQLx

    Engine --> Ports
    Registry -. "implements" .-> Ports
    Nodes -. "implements" .-> Ports
    Nodes --> Registry
    SQLx --> Domain
    SQLx --> DB
```

---

## 3. Cấu trúc Modular Monolith và Trách nhiệm từng Crate

Backend được tổ chức thành một **Cargo Workspace** gồm 4 crates nằm trong thư mục `crates/`:

### 3.1. `autoflow-core` (Domain & Execution Engine)
- **Vai trò**: Trái tim nghiệp vụ của AutoFlow.
- **Thành phần chính**:
  - `model`: `Workflow`, `WorkflowNode`, `WorkflowEdge`, `Execution`, `NodeExecution`, `ExecutionEvent`, các enum trạng thái (`ExecutionStatus`, `NodeExecutionStatus`).
  - `error`: `DomainError`, `ValidationError`, `EngineError`, `NodeError` (dùng `thiserror`).
  - `validation`: Kiểm tra tính hợp lệ của DAG (chu trình, edge trỏ sai node, `manual_trigger` hợp lệ, đồ thị rỗng).
  - `node`: Định nghĩa contract trừu tượng (`NodeExecutor` trait, `NodeResolver` trait, `NodeMetadata`, `NodeInput`, `NodeOutput`, `NodeContext`).
  - `engine`: `ExecutionEngine` điều phối thực thi DAG, quản lý chuyển trạng thái, nhánh điều kiện, cancellation và phát sự kiện (`ExecutionEvent`).
- **Giới hạn phụ thuộc**: Tuyệt đối **không** phụ thuộc vào `autoflow-server`, `autoflow-storage`, `autoflow-nodes`, Axum, SQLx hay Reqwest.

### 3.2. `autoflow-nodes` (Node Implementations & Registry)
- **Vai trò**: Cung cấp hiện thực cụ thể cho các loại Node và cơ chế đăng ký/tra cứu.
- **Thành phần chính**:
  - `registry`: `NodeRegistry` quản lý ánh xạ `node_type -> Arc<dyn NodeExecutor>`, triển khai trait `NodeResolver` của `autoflow-core`.
  - `template`: Tiện ích nội suy chuỗi đơn giản `{{input.field}}` / `{{nodes.<id>.field}}` cho cấu hình Node.
  - `nodes/`: 5 Node MVP (`manual_trigger`, `http_request`, `condition`, `delay`, `log`).
- **Giới hạn phụ thuộc**: Chỉ phụ thuộc `autoflow-core` (ở tầng contract và domain types) và `reqwest` (cho `http_request`). Hoàn toàn không biết đến thuật toán DAG hay chi tiết `ExecutionEngine`.

### 3.3. `autoflow-storage` (Database & Persistence)
- **Vai trò**: Đóng gói toàn bộ thao tác lưu trữ dữ liệu vào SQLite bằng `sqlx`.
- **Thành phần chính**:
  - `migrations/`: Các file SQL khởi tạo schema SQLite.
  - `SqliteStorage` / Repositories: `WorkflowRepository` và `ExecutionRepository` thực hiện CRUD và ghi lịch sử chạy (`executions`, `node_executions`, `execution_events`).
- **Giới hạn phụ thuộc**: Phụ thuộc `autoflow-core` (để ánh xạ qua lại giữa DB rows và Domain Models) và `sqlx`. Không chứa business logic điều phối workflow.

### 3.4. `autoflow-server` (HTTP API & Application Layer)
- **Vai trò**: Entry point (`main.rs`), lắp ráp dependency (Composition Root), điều phối luồng ứng dụng và giao tiếp HTTP/SSE.
- **Thành phần chính**:
  - `state`: `AppState` giữ `SqliteStorage`, `Arc<NodeRegistry>`, `ExecutionEngine`, map các `CancellationToken` của execution đang chạy, và map `tokio::sync::broadcast::Sender<ExecutionEvent>` cho SSE.
  - `service` / `runner`: Khởi chạy `ExecutionEngine` trên `tokio::spawn`, nhận sự kiện từ engine để vừa lưu vào SQLite vừa phát lên `broadcast` channel.
  - `routes`: Các Axum handlers cho REST API (`/api/workflows`, `/api/executions`, `/api/nodes`, `/api/health`) và SSE (`/api/executions/{id}/events`).
  - `error`: Ánh xạ lỗi nghiệp vụ sang HTTP Status Code và JSON error payload nhất quán.

### 3.5. `frontend/` (React Workflow Editor & Monitoring)
- **Vai trò**: Giao diện người dùng trên trình duyệt.
- **Thành phần chính**:
  - Quản lý danh sách Workflow, canvas kéo thả Node/Edge bằng **React Flow**.
  - Form cấu hình Node động dựa trên metadata lấy từ `GET /api/nodes`.
  - Theo dõi tiến trình thực thi realtime bằng `EventSource` (SSE) và hiển thị log/input/output của từng Node.

---

## 4. Hướng phụ thuộc (Dependency Direction)

AutoFlow tuân thủ **Dependency Inversion Principle** (nguyên lý đảo ngược phụ thuộc) ở mức crate:

```mermaid
flowchart LR
    Server["autoflow-server"] --> Core["autoflow-core"]
    Server --> Nodes["autoflow-nodes"]
    Server --> Storage["autoflow-storage"]
    Nodes --> Core
    Storage --> Core
```

- **Không có phụ thuộc vòng (No Circular Dependencies)**.
- `autoflow-core` nằm ở tâm, không phụ thuộc crate nội bộ nào khác.
- Để `ExecutionEngine` (trong `autoflow-core`) gọi được Node cụ thể (trong `autoflow-nodes`), `autoflow-core` định nghĩa trait `NodeExecutor` và `NodeResolver`; `autoflow-nodes` triển khai các trait này; `autoflow-server` truyền `Arc<NodeRegistry>` vào `ExecutionEngine`.

---

## 5. Luồng xử lý chính

### 5.1. Luồng tạo và kiểm tra Workflow
1. Người dùng kéo thả các Node và nối Edge trên React Flow canvas, nhấn **Save**.
2. Frontend gửi `POST /api/workflows` (hoặc `PUT /api/workflows/{id}`) kèm danh sách `nodes` và `edges`.
3. `autoflow-server` chuyển payload thành domain model `Workflow` và lưu qua `autoflow-storage` vào SQLite trong một transaction (`workflows`, `workflow_nodes`, `workflow_edges`).
4. Khi người dùng nhấn **Validate** (hoặc ngay trước khi chạy), `autoflow-server` gọi `WorkflowValidator::validate(&workflow, &registry)` để kiểm tra chu trình DAG, node types có tồn tại trong `NodeRegistry` không, cấu hình từng node có hợp lệ không, và trả về danh sách lỗi chi tiết (nếu có).

### 5.2. Luồng thực thi Workflow và theo dõi Realtime
1. Người dùng nhấn **Execute** trên Frontend (`POST /api/workflows/{id}/execute` kèm `trigger_payload` tùy chọn).
2. `autoflow-server` nạp `Workflow` từ `autoflow-storage`, chạy lại validation. Nếu hợp lệ:
   - Tạo bản ghi `Execution` trạng thái `Pending` và các bản ghi `NodeExecution` ban đầu trong SQLite.
   - Tạo `CancellationToken` lưu vào `AppState.active_executions` và tạo `broadcast::Sender<ExecutionEvent>` lưu vào `AppState.event_channels`.
   - Spawn một background Tokio task để chạy `ExecutionEngine::execute(...)` và trả về ngay `202 Accepted` với `execution_id`.
3. Frontend nhận `execution_id`, mở kết nối SSE tới `GET /api/executions/{id}/events`.
4. `autoflow-server` gửi các event lịch sử đã có trong DB (tránh mất sự kiện nếu execution chạy quá nhanh) rồi stream tiếp các `ExecutionEvent` mới từ `broadcast::Receiver`.
5. Trong quá trình chạy, mỗi khi một Node bắt đầu, hoàn thành, bị bỏ qua (`Skipped`), lỗi hoặc bị hủy, `ExecutionEngine` gửi `ExecutionEvent` qua `mpsc::Sender` về task quản lý của `autoflow-server`. Task này:
   - Cập nhật trạng thái xuống `autoflow-storage` (SQLite).
   - Phát event qua `broadcast::Sender` tới tất cả SSE clients đang lắng nghe.
6. Khi Execution kết thúc (`Completed` / `Failed` / `Cancelled`), `autoflow-server` dọn dẹp `CancellationToken` khỏi `active_executions` và đóng luồng SSE một cách an toàn.

---

## 6. Các nguyên tắc thiết kế cốt lõi

1. **Tách biệt Domain, Application và Infrastructure**: Logic DAG và state machine nằm thuần trong `autoflow-core`, có thể unit test hoàn toàn trong bộ nhớ mà không cần mở file SQLite hay cổng HTTP.
2. **Đơn giản hơn tối ưu sớm**: Không dùng actor framework phức tạp; dùng trực tiếp `tokio::task::JoinSet`, `tokio::sync::mpsc`, `tokio::sync::broadcast` và `CancellationToken` chuẩn của hệ sinh thái Tokio.
3. **Fail-safe & Explicit Errors**: Không dùng `unwrap()` trong luồng chạy chính; mọi lỗi cấu hình, lỗi mạng HTTP, lỗi DB đều được phân loại rõ ràng để UI hiển thị chính xác node nào gặp sự cố.
4. **Dễ mở rộng Node**: Thêm một Node mới chỉ cần tạo struct triển khai `NodeExecutor` trong `autoflow-nodes` và đăng ký vào `NodeRegistry::with_default_nodes()`. Không cần sửa `ExecutionEngine` hay schema DB.
