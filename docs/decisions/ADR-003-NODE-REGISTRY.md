# ADR-003: Thiết kế Node Registry và Sử dụng Trait Objects

- **Trạng thái**: Accepted
- **Ngày**: 2026-12-02

## 1. Bối cảnh
AutoFlow có 5 loại Node trong MVP và yêu cầu kiến trúc phải cho phép thêm Node mới trong `autoflow-nodes` mà không phải sửa `ExecutionEngine` trong `autoflow-core`.

## 2. Vấn đề cần giải quyết
Làm thế nào để `ExecutionEngine` (`autoflow-core`) gọi thực thi các Node đa dạng kiểu dữ liệu (`autoflow-nodes`) trong một tập hợp động tại runtime mà vẫn giữ Rust idiomatic và không tạo phụ thuộc vòng giữa các crate?

## 3. Các phương án xem xét
1. **Enum khép kín (`enum NodeKind { Manual, Http, Condition, Delay, Log }`) đặt trong `autoflow-core`**:
   - *Nhược điểm*: `autoflow-core` phải biết mọi Node implementation (kéo theo phụ thuộc `reqwest` vào core), vi phạm nguyên tắc Node độc lập với Engine và khó mở rộng.
2. **Trait Objects (`Arc<dyn NodeExecutor>`) lưu trong `NodeRegistry` (`HashMap<String, Arc<dyn NodeExecutor>>`)**:
   - `autoflow-core` định nghĩa trait `NodeExecutor` (dùng `#[async_trait]`) và trait `NodeResolver`.
   - `autoflow-nodes` triển khai `NodeExecutor` cho từng Node và triển khai `NodeResolver` trên `NodeRegistry`.
3. **Pure Static Generics không dùng `dyn`**:
   - *Nhược điểm*: Không thể chứa nhiều kiểu Node khác nhau trong cùng một `HashMap` nếu không tự viết enum/type-erasure thủ công.

## 4. Quyết định được chọn
Chọn **Phương án 2: Trait Objects với `Arc<dyn NodeExecutor>` và `NodeResolver` port trait** (dùng `async-trait` để `NodeExecutor` là dyn-compatible).

## 5. Lý do lựa chọn
- Đảm bảo **Dependency Inversion** chuẩn mực: `autoflow-core` hoàn toàn không biết đến `autoflow-nodes` hay `reqwest`.
- Lưu trữ hỗn hợp mọi loại Node trong một `HashMap<String, Arc<dyn NodeExecutor>>` rất tự nhiên.
- `Arc` cho phép chia sẻ instance Node (kèm connection pool như `reqwest::Client`) qua các Tokio tasks với chi phí clone bằng một phép tăng atomic counter.
- Dùng `#[async_trait]` giúp chữ ký hàm sạch sẽ hơn rất nhiều so với viết tay `Pin<Box<dyn Future<Output = ...> + Send + '_>>`.

## 6. Ưu điểm
- Thêm Node mới hoàn toàn không đụng tới `autoflow-core` hay `ExecutionEngine`.
- Chi phí vtable dynamic dispatch không đáng kể so với chi phí I/O (HTTP, sleep, DB).
- Tạo điều kiện viết unit tests cho `ExecutionEngine` cực dễ bằng các Fake/Mock `NodeExecutor`.

## 7. Nhược điểm
- Cần thêm crate `async-trait` (một macro nhỏ, rất phổ biến) hoặc boxing future thủ công vì `async fn` thuần trong trait của Rust chưa trực tiếp hỗ trợ `dyn Trait` một cách thuận tiện.
- Cấu hình từng Node đi qua ranh giới `serde_json::Value` thay vì static type tại Engine, nên lỗi sai field cấu hình được kiểm tra tại `validate_config` và lúc deserialize.

## 8. Hệ quả và Giới hạn
- Tất cả Node implementations phải `Send + Sync` để an toàn khi dùng trong `Arc` trên Tokio multi-threaded runtime.
- `NodeRegistry` khởi tạo một lần lúc server startup (`with_default_nodes()`) và dùng ở chế độ chỉ đọc trong suốt vòng đời server (chưa cần hot-reload plugin động tại runtime).
