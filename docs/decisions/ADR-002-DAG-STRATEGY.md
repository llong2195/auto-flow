# ADR-002: Chiến lược thực thi DAG (DAG Execution Strategy)

- **Trạng thái**: Accepted
- **Ngày**: 2026-12-02

## 1. Bối cảnh
Workflow của AutoFlow là đồ thị có hướng không chu trình (DAG), trong đó có node `condition` tạo rẽ nhánh (`true`/`false`), có thể có nhiều nhánh chạy song song (ví dụ 2 HTTP requests chạy đồng thời sau Trigger), và có nhu cầu hủy ngang (Cancellation).

## 2. Vấn đề cần giải quyết
Cần chọn thuật toán kiểm tra tính hợp lệ (Validation) và lập lịch thực thi (Scheduling) đủ đơn giản để người học dễ đọc, nhưng xử lý đúng thứ tự phụ thuộc, thực thi song song các nhánh độc lập và lan truyền bỏ qua (`Skipped`) trên nhánh điều kiện không được chọn.

## 3. Các phương án xem xét
1. **Static Topological Sort + Chạy tuần tự 100% (`for node in topo_order`)**:
   - *Ưu điểm*: Code cực ngắn.
   - *Nhược điểm*: Các nhánh song song bị ép chạy tuần tự, node `delay` ở một nhánh sẽ làm tắc nghẽn nhánh khác không liên quan; khó tận dụng sức mạnh async của Tokio.
2. **Kahn's Algorithm (Dynamic Ready-Queue) + `tokio::task::JoinSet`**:
   - Duy trì trạng thái từng Edge (`Unresolved`, `Activated`, `Deactivated`).
   - Những node có toàn bộ incoming edges đã phân giải và ít nhất 1 edge `Activated` được đưa vào `JoinSet` để chạy đồng thời.
   - Node có toàn bộ incoming edges là `Deactivated` được đánh dấu `Skipped` và lan truyền `Deactivated` ra các edge đầu ra.
3. **Actor-based Dataflow Graph (mỗi Node là một Actor chạy sẵn với channels)**:
   - *Nhược điểm*: Quản lý vòng đời hàng loạt actor và deadlock/shutdown phức tạp quá mức cho MVP.

## 4. Quyết định được chọn
Chọn **Phương án 2: Kahn's Algorithm (Dynamic Ready-Queue) kết hợp `tokio::task::JoinSet` và `CancellationToken`**.

## 5. Lý do lựa chọn
- Cùng một mô hình tư duy (Kahn's in-degree) phục vụ cả Validation lẫn Execution Scheduling.
- Xử lý tự nhiên các nhánh song song (`JoinSet`) và nhánh điều kiện `condition` (`Activated`/`Deactivated` edges).
- Giữ toàn bộ điều phối tập trung ở một vòng lặp điều khiển rõ ràng trong `ExecutionEngine`, cực kỳ trực quan để đọc và debug.

## 6. Ưu điểm
- Các nhánh độc lập tự động chạy song song nhờ Tokio.
- Hỗ trợ hội tụ nhánh (fan-in) sạch sẽ mà không bị deadlock khi một trong hai nhánh `condition` không chạy.
- Dễ kết hợp `tokio::select!` với `CancellationToken` để hủy tức thời.

## 7. Nhược điểm
- Cần quản lý cẩn thận bảng trạng thái edge và in-degree trong vòng lặp Engine để tránh bỏ sót trường hợp biên (như đồ thị rẽ nhánh rồi hội tụ).

## 8. Hệ quả và Giới hạn
- Chiến lược xử lý lỗi mặc định là **Fail-Fast**: một node lỗi sẽ kích hoạt `CancellationToken` cho toàn bộ các task đang chạy song song.
- Chưa giới hạn số task chạy đồng thời (`Semaphore`) và chưa hỗ trợ vòng lặp (`Loop`) hoặc `Pause/Resume` trong MVP.
