# AutoFlow

**AutoFlow** là một **Workflow Automation Engine** (hệ thống tự động hóa quy trình) cho phép người dùng thiết kế và thực thi các quy trình tự động hóa dưới dạng đồ thị có hướng không chu trình (**DAG — Directed Acyclic Graph**) thông qua giao diện kéo thả trực quan.

Dự án được xây dựng với mục tiêu kép: tạo ra một sản phẩm thực tế chạy trên một tiến trình duy nhất (**Modular Monolith**) bằng **Rust** (Backend) + **React** (Frontend), đồng thời đóng vai trò một codebase mẫu rõ ràng, chuẩn Rust idiomatic để người dùng đọc, phân tích và học Rust từ thực tế.

> **Trạng thái hiện tại**: Đã hoàn thành **Milestone 01** (Cargo Workspace + Domain Models & DAG Validation trong `autoflow-core`). Các phần Node Runtime, Execution Engine, REST API, SQLite và Frontend vẫn đang chờ triển khai ở các Milestone tiếp theo. Xem chi tiết tiến độ thực tế tại [PROJECT-STATUS.md](file:///home/llong2195/Desktop/dev/auto-flow/PROJECT-STATUS.md).

---

## Mục tiêu và Định hướng

- **Sản phẩm thực tế, vừa tầm MVP**: Tập trung vào các chức năng cốt lõi của một Workflow Engine thay vì phân tán nguồn lực vào hạ tầng phân tán phức tạp.
- **Học Rust qua source code thực tế**: Code được AI thiết kế, lập trình và kiểm thử theo chuẩn Rust idiomatic (tránh over-engineering, hạn chế `unsafe`, xử lý lỗi tường minh) kèm tài liệu giải thích luồng xử lý và khái niệm Rust cho người đọc.
- **Dễ đọc, dễ mở rộng**: Tách biệt rõ ràng Domain Logic, Node Implementations, Database Persistence và HTTP/SSE Server để có thể thêm Node mới mà không phải sửa Execution Engine.

---

## Phạm vi tính năng MVP

Các tính năng được thiết kế cho phiên bản MVP (chưa triển khai thành code):

- Quản lý Workflow (Tạo, Xem danh sách, Xem chi tiết, Cập nhật, Xóa).
- Thiết kế Workflow bằng giao diện kéo thả trên canvas (React Flow).
- Kiểm tra tính hợp lệ của DAG (phát hiện chu trình, node cô lập, cấu hình node, điểm bắt đầu hợp lệ).
- Hệ thống **Node Registry** cho phép đăng ký và tra cứu Node độc lập với Execution Engine.
- **Execution Engine** thực thi DAG (tuần tự theo dependency và song song trên các nhánh độc lập), hỗ trợ phân nhánh điều kiện, truyền dữ liệu giữa các Node, xử lý lỗi và **Cancellation**.
- Lưu trữ định nghĩa Workflow và lịch sử Execution bằng **SQLite**.
- Theo dõi tiến trình thực thi theo thời gian thực qua **Server-Sent Events (SSE)**.

### 5 loại Node trong MVP

| Loại Node (`node_type`) | Vai trò |
| :--- | :--- |
| `manual_trigger` | Điểm khởi đầu của Workflow khi người dùng kích hoạt thủ công (kèm payload đầu vào tùy chọn). |
| `http_request` | Gửi HTTP Request (`GET`, `POST`, `PUT`, `PATCH`, `DELETE`) tới dịch vụ bên ngoài và trả về status/headers/body. |
| `condition` | Kiểm tra điều kiện trên dữ liệu đầu vào và phân nhánh thực thi theo cổng `true` hoặc `false`. |
| `delay` | Tạm dừng luồng thực thi hiện tại trong một khoảng thời gian cấu hình, hỗ trợ hủy ngang (cancellation). |
| `log` | Ghi nhận thông tin thực thi ra hệ thống log (`tracing`) và chuyển tiếp dữ liệu cho Node kế tiếp. |

### Những gì KHÔNG nằm trong MVP

Để giữ kiến trúc đơn giản và tập trung vào cốt lõi, MVP chủ động loại trừ: Redis, RabbitMQ, Distributed Workers, Microservices, Kubernetes, Authentication & Multi-tenancy, Marketplace, Cron/Webhook Trigger, và Pause/Resume Workflow.

---

## Công nghệ sử dụng

### Backend (Rust)
- **Tokio**: Asynchronous runtime cho thực thi bất đồng bộ và đồng thời.
- **Axum**: HTTP server và router xử lý REST API + SSE.
- **SQLx + SQLite**: Truy cập cơ sở dữ liệu quan hệ nhẹ, nhúng trực tiếp, kiểm tra truy vấn an toàn.
- **Serde (`serde`, `serde_json`)**: Tuần tự hóa / giải tuần tự hóa dữ liệu JSON cho API, cấu hình Node và DB.
- **Reqwest**: HTTP client bất đồng bộ cho `http_request` node.
- **thiserror / anyhow**: Định nghĩa lỗi có cấu trúc ở domain/library và tổng hợp lỗi ở tầng server.
- **tracing**: Ghi log có cấu trúc và diagnostics theo ngữ cảnh thực thi.
- **tokio-util**: Cung cấp `CancellationToken` để hủy tác vụ an toàn.

### Frontend (TypeScript / React)
- **React + TypeScript + Vite**: Nền tảng giao diện nhanh, an toàn kiểu dữ liệu.
- **React Flow**: Trình chỉnh sửa đồ thị kéo thả Node và Edge.
- **Zustand**: Quản lý state cục bộ của editor và trạng thái thực thi realtime.
- **TanStack Query**: Quản lý gọi API, cache dữ liệu server và đồng bộ trạng thái.

### Giao tiếp
- **REST API** (JSON over HTTP) cho các thao tác quản lý và kích hoạt Workflow.
- **Server-Sent Events (SSE)** cho luồng sự kiện trạng thái thực thi một chiều từ Backend lên Frontend.

---

## Kiến trúc tổng quan

AutoFlow sử dụng kiến trúc **Modular Monolith** chạy trong một tiến trình duy nhất, tách thành 4 Rust crates với hướng phụ thuộc một chiều:

```text
autoflow-server  (HTTP API, SSE, App Layer, Wiring)
   ├──▶ autoflow-nodes   (5 Node Implementations + NodeRegistry)
   ├──▶ autoflow-storage (SQLite Persistence via SQLx)
   └──▶ autoflow-core    (Domain Models, DAG Validator, Execution Engine, Traits)
           ▲
           └──── autoflow-nodes & autoflow-storage chỉ phụ thuộc vào autoflow-core
```

- **`autoflow-core`**: Trái tim domain của hệ thống. Không phụ thuộc vào HTTP Server (Axum) hay Database (SQLx).
- **`autoflow-nodes`**: Triển khai `NodeExecutor` cho từng loại Node và cung cấp `NodeRegistry`. Độc lập với `ExecutionEngine`.
- **`autoflow-storage`**: Lưu trữ và truy vấn Workflow, Execution, NodeExecution, ExecutionEvent trong SQLite.
- **`autoflow-server`**: Khởi tạo tài nguyên, kết nối các crate, phục vụ REST API và SSE cho Frontend.
- **`frontend/`**: Giao diện thiết kế Workflow và theo dõi Execution trực quan.

---

## Cấu trúc thư mục

```text
auto-flow/
├── AGENTS.md                       # Quy tắc làm việc cho AI trong suốt dự án
├── README.md                       # Tổng quan dự án (tài liệu này)
├── PROJECT-STATUS.md               # Trạng thái thực tế của dự án
├── CHANGELOG.md                    # Lịch sử thay đổi theo phiên bản/Milestone
└── docs/
    ├── architecture/               # Tài liệu thiết kế kiến trúc chi tiết
    │   ├── SYSTEM-DESIGN.md
    │   ├── WORKFLOW-ENGINE.md
    │   ├── NODE-SYSTEM.md
    │   ├── EXECUTION-LIFECYCLE.md
    │   ├── DATA-MODEL.md
    │   └── API-SPEC.md
    ├── learning/                   # Tài liệu học Rust qua codebase thực tế
    │   ├── RUST-CONCEPTS.md
    │   ├── CODE-WALKTHROUGH.md
    │   └── GLOSSARY.md
    ├── plans/                      # Lộ trình và chi tiết 6 Milestones
    │   ├── ROADMAP.md
    │   └── MILESTONE-01.md .. MILESTONE-06.md
    └── decisions/                  # Architecture Decision Records (ADR)
        ├── ADR-001-ARCHITECTURE.md
        ├── ADR-002-DAG-STRATEGY.md
        ├── ADR-003-NODE-REGISTRY.md
        ├── ADR-004-EXECUTION-STATE.md
        └── ADR-005-EVENT-TRANSPORT.md
```

*(Các thư mục `crates/`, `frontend/`, `Cargo.toml` sẽ được khởi tạo dần từ Milestone 01 trở đi.)*

---

## Hướng dẫn cài đặt và chạy (Khi đã có source code)

> **Lưu ý**: Hiện tại source code chưa được triển khai. Các lệnh dưới đây là quy trình chuẩn dự kiến sau khi hoàn thành các Milestone triển khai.

### Yêu cầu môi trường (Dự kiến)
- Rust toolchain bản `stable` (cùng `cargo`, `rustfmt`, `clippy`).
- Node.js (LTS) và `npm` (cho `frontend/`).

### Chạy Backend (Từ Milestone 04 trở đi)
```bash
# Kiểm tra và chạy tests toàn workspace
cargo test --workspace

# Chạy HTTP & SSE server (sử dụng SQLite file cục bộ)
DATABASE_URL="sqlite://autoflow.db?mode=rwc" cargo run -p autoflow-server
```

### Chạy Frontend (Từ Milestone 05 trở đi)
```bash
cd frontend
npm install
npm run dev
```

---

## Lộ trình phát triển (Roadmap)

Dự án được chia thành **6 Milestone** triển khai tuần tự (xem chi tiết tại [ROADMAP.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/plans/ROADMAP.md)):

1. **Milestone 01**: Rust Workspace và Domain Models
2. **Milestone 02**: Node Runtime và Registry
3. **Milestone 03**: DAG Execution Engine
4. **Milestone 04**: REST API và SQLite Persistence
5. **Milestone 05**: React Workflow Editor
6. **Milestone 06**: Realtime Integration và Finalization

---

## Liên kết tài liệu

### Kiến trúc hệ thống
- [SYSTEM-DESIGN.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/architecture/SYSTEM-DESIGN.md) — Kiến trúc Modular Monolith và luồng xử lý tổng thể
- [WORKFLOW-ENGINE.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/architecture/WORKFLOW-ENGINE.md) — Thiết kế DAG, Validation, Scheduling và Branching
- [NODE-SYSTEM.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/architecture/NODE-SYSTEM.md) — Thiết kế `NodeExecutor`, Registry và mở rộng Node
- [EXECUTION-LIFECYCLE.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/architecture/EXECUTION-LIFECYCLE.md) — Vòng đời thực thi, State Machine, Cancellation và SSE Events
- [DATA-MODEL.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/architecture/DATA-MODEL.md) — Entity models và SQLite Schema
- [API-SPEC.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/architecture/API-SPEC.md) — Đặc tả REST API và SSE endpoints

### Định hướng học tập qua source code
Sau mỗi Milestone, bạn có thể học Rust bằng cách đọc code theo lộ trình sau:
1. Đọc [CODE-WALKTHROUGH.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/learning/CODE-WALKTHROUGH.md) để biết thứ tự mở file và luồng chạy của Milestone mới.
2. Tra cứu các khái niệm Rust xuất hiện trong codebase tại [RUST-CONCEPTS.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/learning/RUST-CONCEPTS.md).
3. Tra nhanh thuật ngữ Anh–Việt tại [GLOSSARY.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/learning/GLOSSARY.md).
4. Xem lý do đằng sau các lựa chọn thiết kế trong [docs/decisions/](file:///home/llong2195/Desktop/dev/auto-flow/docs/decisions/ADR-001-ARCHITECTURE.md).
