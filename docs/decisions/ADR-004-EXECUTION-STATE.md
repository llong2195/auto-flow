# ADR-004: Quản lý Trạng thái Execution (Execution State Management)

- **Trạng thái**: Accepted
- **Ngày**: 2026-12-02

## 1. Bối cảnh
Khi một Workflow được kích hoạt (`POST /api/workflows/{id}/execute`), quá trình thực thi diễn ra bất đồng bộ ở nền. Hệ thống cần:
- Theo dõi trạng thái của Execution và từng NodeExecution.
- Lưu lịch sử bền vững vào SQLite để xem lại sau này.
- Hỗ trợ hủy Execution đang chạy (`CancellationToken`).

## 2. Vấn đề cần giải quyết
Ai là người giữ trạng thái nguồn (Source of Truth), đồng bộ trạng thái giữa Engine trong bộ nhớ và SQLite như thế nào, và xử lý ra sao nếu server tắt giữa chừng?

## 3. Các phương án xem xét
1. **Engine tự gọi trực tiếp SQLite repo tại mỗi bước**:
   - *Nhược điểm*: Ép `autoflow-core` phụ thuộc vào `autoflow-storage` và `sqlx`, phá vỡ nguyên tắc Core độc lập với Database.
2. **Engine giữ State Machine nội bộ và phát `ExecutionEvent` qua `mpsc` channel; Application Layer (`autoflow-server`) tiêu thụ event để persist vào SQLite**:
   - `ExecutionEngine` hoàn toàn thuần trong bộ nhớ (`autoflow-core`).
   - `autoflow-server` chạy một Event Consumer Task ghi nhận trạng thái vào `executions`, `node_executions`, `execution_events` theo đúng thứ tự `event_seq`.
   - `AppState` giữ map `active_executions: HashMap<Uuid, CancellationToken>` cho các phiên đang chạy.
3. **Event Sourcing thuần túy (chỉ lưu `execution_events`, không có bảng `executions`/`node_executions`)**:
   - *Nhược điểm*: Mỗi lần gọi `GET /executions` hoặc `GET /executions/{id}` phải replay lại toàn bộ events, làm chậm và phức tạp hóa truy vấn ở `autoflow-storage`.

## 4. Quyết định được chọn
Chọn **Phương án 2: Engine phát `ExecutionEvent` có thứ tự (`event_seq`) qua `mpsc`; `autoflow-server` cập nhật đồng thời bảng trạng thái (`executions`, `node_executions`) và log sự kiện (`execution_events`) trong SQLite**.

## 5. Lý do lựa chọn
- Giữ `autoflow-core` thuần khiết, không phụ thuộc DB, test engine chỉ cần đọc `mpsc::Receiver`.
- Truy vấn lịch sử và chi tiết Execution từ SQLite luôn nhanh (`O(1)` theo index), không phải replay event khi xem history.
- Vẫn có bảng `execution_events` phục vụ SSE replay chính xác khi Frontend kết nối trễ.

## 6. Ưu điểm
- Tách bạch hoàn toàn Domain State Machine và Persistence.
- Đảm bảo thứ tự cập nhật DB tuần tự theo `event_seq` thông qua một consumer duy nhất cho mỗi execution (không bị race condition ghi DB giữa các node chạy song song).

## 7. Nhược điểm
- Tốn thêm một bước ánh xạ event -> DB update ở `autoflow-server`.
- Nếu tiến trình server bị kill đột ngột (`SIGKILL`), các execution đang `running` trong DB sẽ bị kẹt ở trạng thái `running`.

## 8. Hệ quả và Giới hạn
- **Startup Recovery**: Khi `autoflow-server` khởi động, cần chạy một truy vấn cleanup đánh dấu mọi execution còn kẹt ở `pending`/`running` (từ lần chạy trước đã tắt) thành `failed` với thông điệp `"Execution interrupted due to server restart"`.
- Trong MVP, chưa hỗ trợ phục hồi chạy tiếp (resume) sau khi server khởi động lại.
