# ADR-001: Kiến trúc Modular Monolith cho AutoFlow

- **Trạng thái**: Accepted
- **Ngày**: 2026-12-02

## 1. Bối cảnh
AutoFlow là một Workflow Automation Engine ở giai đoạn MVP với mục tiêu kép: vừa hoạt động ổn định cho người dùng thiết kế/thực thi quy trình kéo thả, vừa có cấu trúc codebase rõ ràng để người dùng đọc và học Rust idiomatic.

## 2. Vấn đề cần giải quyết
Cần lựa chọn kiến trúc tổ chức hệ thống Backend sao cho vừa tách bạch trách nhiệm (Domain, Nodes, Storage, HTTP Server), vừa giữ quy trình chạy/debug/triển khai đơn giản nhất cho MVP.

## 3. Các phương án xem xét
1. **Single Crate Monolith**: Toàn bộ code đặt trong một crate duy nhất với các thư mục/module.
   - *Nhược điểm*: Trình biên dịch không ngăn được việc code ở Engine vô tình gọi trực tiếp SQLx hay Axum; dễ dẫn tới ranh giới bị mờ nhạt khi code phình to.
2. **Modular Monolith (Cargo Workspace 4 Crates trong 1 tiến trình)**: Tách thành `autoflow-core`, `autoflow-nodes`, `autoflow-storage`, `autoflow-server`, biên dịch chung thành một binary duy nhất.
3. **Microservices / Distributed Workers**: Tách API server và Worker execution thành nhiều tiến trình giao tiếp qua Redis/RabbitMQ.
   - *Nhược điểm*: Quá phức tạp cho MVP, phát sinh bài toán distributed locking, serialization qua queue, retry broker, không phù hợp với mục tiêu học tập cốt lõi.

## 4. Quyết định được chọn
Chọn **Phương án 2: Modular Monolith với Cargo Workspace gồm 4 crates (`autoflow-core`, `autoflow-nodes`, `autoflow-storage`, `autoflow-server`) chạy trên một tiến trình duy nhất**, kết hợp SQLite nhúng.

## 5. Lý do lựa chọn
- Cargo Workspace ép buộc **Dependency Direction** ở cấp trình biên dịch: `autoflow-core` không thể phụ thuộc vào `sqlx` hay `axum`.
- Vẫn giữ toàn bộ sự đơn giản của một tiến trình: `cargo test --workspace` và `cargo run -p autoflow-server` chạy ngay không cần Docker, Redis hay broker ngoài.
- Dễ đọc theo từng crate: người học Rust có thể đọc xong `autoflow-core` trước khi đụng tới database hoặc web framework.

## 6. Ưu điểm
- Ranh giới kiến trúc sạch sẽ, khả năng unit test logic lõi không cần I/O.
- Không có network latency giữa Engine, Storage và Server.
- Triển khai chỉ cần 1 file binary + 1 file SQLite.

## 7. Nhược điểm
- Chưa hỗ trợ scale theo chiều ngang (horizontal scaling) nhiều worker nodes.
- Nếu cần thêm crate mới phải quản lý phụ thuộc giữa các `Cargo.toml` trong workspace.

## 8. Hệ quả và Giới hạn
- Trong MVP chỉ chạy tối đa trên 1 server instance; tất cả execution diễn ra qua Tokio tasks trong bộ nhớ tiến trình này.
- Nếu trong tương lai cần tách worker riêng, `autoflow-core` và `autoflow-nodes` đã sẵn sàng để được nhúng vào một binary worker mà không cần viết lại domain logic.
