# ROADMAP.md — Lộ trình triển khai AutoFlow

> **Phân biệt tài liệu**: Đây là **kế hoạch triển khai tương lai** cho giai đoạn lập trình. Để xem trạng thái thực tế đã hoàn thành, xem [PROJECT-STATUS.md](file:///home/llong2195/Desktop/dev/auto-flow/PROJECT-STATUS.md).

---

## 1. Tổng quan lộ trình 6 Milestone

AutoFlow được xây dựng theo cách tiếp cận **Bottom-Up kết hợp Vertical Slice**: đi từ tầng lõi Domain không phụ thuộc I/O (`M1`–`M3`), lên tầng Persistence & HTTP API (`M4`), tới giao diện React (`M5`), và khép kín vòng lặp Realtime End-to-End (`M6`).

```mermaid
flowchart LR
    M1["M1: Workspace & Domain Models"] --> M2["M2: Node Runtime & Registry"]
    M1 --> M3["M3: DAG Execution Engine"]
    M2 --> M3
    M3 --> M4["M4: REST API & SQLite Persistence"]
    M4 --> M5["M5: React Workflow Editor"]
    M4 --> M6["M6: Realtime SSE & Finalization"]
    M5 --> M6
```

---

## 2. Bảng tóm tắt các Milestone

| Milestone | Tên | Mục tiêu chính | Thành phần trọng tâm | Chi tiết |
| :--- | :--- | :--- | :--- | :--- |
| **M1** | Rust Workspace và Domain Models | Khởi tạo Cargo Workspace 4 crates; cài đặt Domain Models, Errors và DAG Validator. | `Cargo.toml`, `autoflow-core` (`model`, `error`, `validation`) | [MILESTONE-01.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/plans/MILESTONE-01.md) |
| **M2** | Node Runtime và Registry | Định nghĩa Node Contract và cài đặt `NodeRegistry` + 5 MVP Nodes. | `autoflow-core::node`, `autoflow-nodes` | [MILESTONE-02.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/plans/MILESTONE-02.md) |
| **M3** | DAG Execution Engine | Xây dựng `ExecutionEngine` chạy song song trên Tokio, hỗ trợ rẽ nhánh, lỗi và hủy. | `autoflow-core::engine` | [MILESTONE-03.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/plans/MILESTONE-03.md) |
| **M4** | REST API và SQLite Persistence | Lưu trữ SQLite qua SQLx, xây dựng `AppState`, background runner và REST API. | `autoflow-storage`, `autoflow-server` (REST) | [MILESTONE-04.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/plans/MILESTONE-04.md) |
| **M5** | React Workflow Editor | Xây dựng giao diện kéo thả React Flow, Inspector và Execution History qua REST API. | `frontend/` (React, TS, Vite, React Flow) | [MILESTONE-05.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/plans/MILESTONE-05.md) |
| **M6** | Realtime Integration và Finalization | Tích hợp SSE realtime từ Backend lên Frontend, kiểm thử E2E và hoàn thiện tài liệu. | `autoflow-server` (SSE), `frontend/` (EventSource), E2E | [MILESTONE-06.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/plans/MILESTONE-06.md) |

---

## 3. Nguyên tắc chuyển giao giữa các Milestone

1. Chỉ làm **1 Milestone** tại một thời điểm theo đúng thứ tự `M1 -> M2 -> M3 -> M4 -> M5 -> M6`.
2. Mỗi Milestone phải kết thúc bằng bộ kiểm tra xanh (`cargo fmt --check`, `cargo clippy --workspace --all-targets -- -D warnings`, `cargo test --workspace`, và frontend check từ `M5`).
3. Sau mỗi Milestone, AI bắt buộc cập nhật `PROJECT-STATUS.md`, `CHANGELOG.md`, `docs/learning/CODE-WALKTHROUGH.md`, `docs/learning/RUST-CONCEPTS.md` và giải thích source code cho người dùng bằng tiếng Việt trước khi chuyển sang Milestone tiếp theo.
