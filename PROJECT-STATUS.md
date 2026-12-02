# PROJECT-STATUS.md — Trạng thái thực tế dự án AutoFlow

> **Phân biệt tài liệu**: File này phản ánh **trạng thái thực tế đã kiểm chứng** tại thời điểm hiện tại. Kế hoạch triển khai tương lai nằm tại [docs/plans/ROADMAP.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/plans/ROADMAP.md). Không đánh dấu bất kỳ hạng mục nào là `COMPLETED` nếu chưa có sản phẩm thực tế và kết quả kiểm tra xác nhận.

---

## 1. Tổng quan trạng thái

- **Giai đoạn hiện tại**: Hoàn tất Giai đoạn 0 — Tài liệu nền tảng & Thiết kế kiến trúc (sẵn sàng chuyển sang Milestone 01).
- **Milestone triển khai hiện tại**: Chưa bắt đầu triển khai code (chuẩn bị bước vào Milestone 01).
- **Trạng thái tổng thể**: `NOT_STARTED` cho phần triển khai source code (`COMPLETED` cho Giai đoạn 0 tài liệu thiết kế).

### Quy ước trạng thái
- `NOT_STARTED`: Chưa bắt đầu thực hiện.
- `IN_PROGRESS`: Đang triển khai.
- `COMPLETED`: Đã hoàn thành đầy đủ và vượt qua kiểm tra/nghiệm thu.
- `BLOCKED`: Đang bị chặn bởi vấn đề kỹ thuật hoặc phụ thuộc chưa được giải quyết.

---

## 2. Tiến độ từng Milestone

| Milestone | Tên Milestone | Trạng thái | Ghi chú thực tế |
| :--- | :--- | :--- | :--- |
| **Giai đoạn 0** | Tài liệu nền tảng & Thiết kế kiến trúc | `COMPLETED` | Đã hoàn thiện và kiểm tra toàn bộ 25 file tài liệu (`AGENTS.md`, `README.md`, `docs/*`). |
| **Milestone 01** | Rust Workspace và Domain Models | `NOT_STARTED` | Chưa khởi tạo `Cargo.toml` và các crate. |
| **Milestone 02** | Node Runtime và Registry | `NOT_STARTED` | Phụ thuộc Milestone 01. |
| **Milestone 03** | DAG Execution Engine | `NOT_STARTED` | Phụ thuộc Milestone 01, 02. |
| **Milestone 04** | REST API và SQLite Persistence | `NOT_STARTED` | Phụ thuộc Milestone 01, 02, 03. |
| **Milestone 05** | React Workflow Editor | `NOT_STARTED` | Phụ thuộc Milestone 04 (khung API). |
| **Milestone 06** | Realtime Integration và Finalization | `NOT_STARTED` | Phụ thuộc Milestone 03, 04, 05. |

---

## 3. Công việc đã hoàn thành, đang thực hiện và tiếp theo

### Đã hoàn thành
- Khởi tạo repository git ban đầu cho `auto-flow`.
- Xác định phạm vi MVP (5 loại Node, Modular Monolith, SQLite, REST + SSE, React Flow).
- Hoàn thiện toàn bộ 25 tài liệu nền tảng, kiến trúc (`docs/architecture/`), học Rust (`docs/learning/`), ADR (`docs/decisions/`) và kế hoạch 6 Milestones (`docs/plans/`).

### Đang thực hiện
- Chưa có (đang chờ bắt đầu Milestone 01).

### Công việc tiếp theo
1. Rà soát và nghiệm thu bộ tài liệu thiết kế kiến trúc của Giai đoạn 0.
2. Chuyển sang thực hiện **Milestone 01**: Khởi tạo Cargo Workspace và triển khai Domain Models + DAG Validation trong `autoflow-core`.

---

## 4. Các quyết định kiến trúc quan trọng đã chốt

| ADR | Quyết định | Tóm tắt |
| :--- | :--- | :--- |
| [ADR-001](file:///home/llong2195/Desktop/dev/auto-flow/docs/decisions/ADR-001-ARCHITECTURE.md) | Modular Monolith | 1 tiến trình duy nhất gồm 4 Rust crates (`autoflow-core`, `autoflow-nodes`, `autoflow-storage`, `autoflow-server`) và `frontend/`. |
| [ADR-002](file:///home/llong2195/Desktop/dev/auto-flow/docs/decisions/ADR-002-DAG-STRATEGY.md) | DAG Execution Strategy | Dùng Kahn's algorithm để validate chu trình và điều phối thực thi song song các node sẵn sàng bằng `tokio::task::JoinSet`. |
| [ADR-003](file:///home/llong2195/Desktop/dev/auto-flow/docs/decisions/ADR-003-NODE-REGISTRY.md) | Node Registry & Trait Objects | Dùng `Arc<dyn NodeExecutor>` lưu trong `HashMap` của `NodeRegistry`, truy xuất qua trait `NodeResolver` để giữ Node độc lập Engine. |
| [ADR-004](file:///home/llong2195/Desktop/dev/auto-flow/docs/decisions/ADR-004-EXECUTION-STATE.md) | Execution State Management | Quản lý state trong `ExecutionEngine` kèm persist đồng bộ/bất đồng bộ xuống SQLite và `CancellationToken` trong `AppState`. |
| [ADR-005](file:///home/llong2195/Desktop/dev/auto-flow/docs/decisions/ADR-005-EVENT-TRANSPORT.md) | REST API & SSE Transport | REST API cho điều khiển/CRUD; SSE (`tokio::sync::broadcast` + replay DB) cho cập nhật realtime một chiều. |

---

## 5. Vấn đề và Rủi ro hiện tại

| ID | Vấn đề / Rủi ro | Mức độ | Hướng xử lý dự kiến |
| :--- | :--- | :--- | :--- |
| `R-01` | Mất đồng bộ nếu sửa Workflow đang có Execution cũ | Thấp | Lưu snapshot `node_id`, `node_type`, `node_label` trên bảng `node_executions` để không làm hỏng lịch sử thực thi. |
| `R-02` | Client SSE kết nối trễ có thể bỏ lỡ sự kiện đầu của Execution chạy nhanh | Trung bình | Khi client mở kết nối SSE, replay các bản ghi từ `execution_events` trước rồi mới stream tiếp từ `broadcast::Receiver` (kèm khử trùng lặp theo `event_seq`). |
| `R-03` | Xung đột trạng thái khi ứng dụng tắt đột ngột giữa chừng một Execution | Thấp | Trong MVP, khi server khởi động lại, các execution còn trạng thái `Running`/`Pending` có thể được đánh dấu `Failed` (server restarted) trong startup cleanup ở Milestone 04/06. |

---

## 6. Kiến thức Rust đã xuất hiện trong source code

*(Hiện tại chưa có source code Rust được triển khai. Mục này sẽ được AI cập nhật sau mỗi Milestone khi code thực tế được viết.)*

- **Đã triển khai**: Chưa có.
- **Dự kiến xuất hiện ở Milestone 01**: Cargo Workspace, `struct`, `enum`, Pattern Matching, `Result`/`Option`, `thiserror`, `serde` (`Serialize`, `Deserialize`), `uuid`, `chrono`, `HashMap`/`HashSet`/`VecDeque`.

---

## 7. Lịch sử cập nhật

| Ngày | Phiên bản / Mốc | Nội dung cập nhật |
| :--- | :--- | :--- |
| 2026-12-02 | Giai đoạn 0 | Khởi tạo `PROJECT-STATUS.md` và toàn bộ hệ thống tài liệu nền tảng cho AutoFlow (chưa triển khai source code). |
