# ADR-005: Giao tiếp REST API và Server-Sent Events (SSE)

- **Trạng thái**: Accepted
- **Ngày**: 2026-12-02

## 1. Bối cảnh
Frontend React cần giao tiếp với Backend Rust cho hai nhóm tác vụ:
1. Thao tác quản lý CRUD, Validate, Execute, Cancel, lấy lịch sử.
2. Cập nhật trực tiếp tiến trình từng Node lên React Flow canvas khi Workflow đang chạy.

## 2. Vấn đề cần giải quyết
Lựa chọn giao thức truyền tải realtime phù hợp nhất cho MVP: SSE, WebSocket hay Short Polling? Và xử lý thế nào để Frontend không bị mất sự kiện đầu tiên khi vừa bấm Execute?

## 3. Các phương án xem xét
1. **Short Polling (`setInterval` gọi `GET /api/executions/{id}` mỗi 500ms)**:
   - *Nhược điểm*: Trễ cập nhật, tạo nhiều request dư thừa lên server/SQLite ngay cả khi node `delay` đang ngủ 10 giây.
2. **WebSocket hai chiều**:
   - *Nhược điểm*: Dư thừa vì trình duyệt không cần đẩy luồng sự kiện ngược lại qua socket (lệnh Execute và Cancel đã dùng REST API rõ ràng hơn), phức tạp hơn khi quản lý reconnect/protocol framing.
3. **REST API + Server-Sent Events (SSE)**:
   - REST cho CRUD, Validate, Execute, Cancel, History.
   - SSE (`GET /api/executions/{id}/events`) dùng chuẩn HTTP `text/event-stream` có sẵn `EventSource` trên trình duyệt và `axum::response::Sse` ở Backend.

## 4. Quyết định được chọn
Chọn **Phương án 3: REST API cho điều khiển/truy vấn + Server-Sent Events (SSE) cho cập nhật realtime một chiều**, kết hợp **DB Replay + `tokio::sync::broadcast`** để chống mất sự kiện.

## 5. Lý do lựa chọn
- Luồng cập nhật trạng thái thực thi về bản chất là **một chiều** (Server $\rightarrow$ Client). SSE sinh ra đúng cho bài toán này.
- Axum hỗ trợ SSE trực tiếp (`axum::response::Sse`) không cần thêm thư viện ngoài.
- Kết hợp đọc `execution_events` từ SQLite trước khi nối vào `broadcast::Receiver` (khử trùng lặp theo `event_seq`) giải quyết triệt để race condition khi workflow ngắn kết thúc trước lúc trình duyệt mở kết nối SSE.

## 6. Ưu điểm
- Giao thức chuẩn HTTP, dễ debug bằng `curl` hoặc DevTools Network tab.
- Giảm tải hoàn toàn so với Polling và đơn giản hơn nhiều so với WebSocket.
- Nhiều tab trình duyệt có thể cùng theo dõi một Execution qua `broadcast` channel.

## 7. Nhược điểm
- Trình duyệt giới hạn số kết nối HTTP/1.1 đồng thời trên cùng origin (khoảng 6 kết nối), nên Frontend chỉ nên mở SSE cho Execution đang được xem tích cực và đóng ngay khi kết thúc hoặc chuyển trang.
- `EventSource` mặc định chỉ hỗ trợ `GET` và không dễ gắn custom headers (không thành vấn đề trong MVP vì không có Authentication).

## 8. Hệ quả và Giới hạn
- Backend duy trì `broadcast::Sender<ExecutionEvent>` theo `execution_id` trong `AppState` khi execution đang chạy và dọn dẹp sau khi execution kết thúc (các kết nối sau đó chỉ cần replay từ SQLite rồi đóng stream ngay).
- Payload SSE mang JSON hoàn chỉnh của `ExecutionEvent` để Frontend cập nhật ngay store Zustand mà không cần fetch lại toàn bộ execution sau mỗi event.
