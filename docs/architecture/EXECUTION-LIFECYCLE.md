# EXECUTION-LIFECYCLE.md — Vòng đời thực thi và Cập nhật Realtime

## 1. Tổng quan vòng đời Execution

Một lần thực thi Workflow (`Execution`) là một **state machine** (máy trạng thái hữu hạn) có vòng đời từ khi nhận yêu cầu `POST /api/workflows/{id}/execute` cho đến khi toàn bộ các nhánh trong DAG kết thúc hoặc bị dừng/hủy.

---

## 2. Trạng thái và Chuyển trạng thái (State Machine)

### 2.1. Trạng thái của Workflow Execution (`ExecutionStatus`)

| Trạng thái | Ý nghĩa |
| :--- | :--- |
| `pending` | Execution đã được khởi tạo trong DB, chuẩn bị chạy trên Tokio runtime. |
| `running` | Execution Engine đang điều phối thực thi các Node trong DAG. |
| `completed` | Tất cả các Node trên nhánh hợp lệ đã hoàn thành (hoặc được `skipped` hợp lệ). |
| `failed` | Có ít nhất một Node gặp lỗi nghiêm trọng (fail-fast) hoặc lỗi hệ thống không thể phục hồi. |
| `cancelled` | Người dùng đã gửi yêu cầu hủy và quá trình dừng hoàn tất. |

```mermaid
stateDiagram-v2
    [*] --> pending : Tạo Execution record
    pending --> running : Engine bắt đầu chạy
    pending --> cancelled : Hủy trước khi Engine chạy
    running --> completed : Tất cả nhánh kết thúc thành công
    running --> failed : Một Node thất bại (Fail-Fast)
    running --> cancelled : Nhận tín hiệu CancellationToken
    completed --> [*]
    failed --> [*]
    cancelled --> [*]
```

*(Lưu ý: Các trạng thái `completed`, `failed`, `cancelled` là **terminal states** — không bao giờ chuyển ngược lại `running` hay `pending` trong MVP vì không hỗ trợ Pause/Resume.)*

### 2.2. Trạng thái của Node Execution (`NodeExecutionStatus`)

| Trạng thái | Ý nghĩa |
| :--- | :--- |
| `pending` | Node chưa đủ điều kiện chạy (đang chờ các Node cha hoàn thành). |
| `running` | Node đang được thực thi bên trong `NodeExecutor::execute`. |
| `completed` | Node hoàn thành thành công và sinh ra `NodeOutput`. |
| `failed` | Node trả về lỗi (`NodeError`). |
| `skipped` | Node nằm trên nhánh không được chọn bởi `condition` (tất cả edge đi vào đều `Deactivated`). |
| `cancelled` | Node đang chạy hoặc đang chờ thì bị hủy (do user cancel hoặc do fail-fast từ node khác). |

```mermaid
stateDiagram-v2
    [*] --> pending : Khởi tạo khi Execution bắt đầu
    pending --> running : Đủ điều kiện (ít nhất 1 edge Activated)
    pending --> skipped : Tất cả edge đi vào đều Deactivated
    pending --> cancelled : Execution bị hủy hoặc Fail-Fast từ nhánh khác
    running --> completed : Trả về Ok(NodeOutput)
    running --> failed : Trả về Err(NodeError)
    running --> cancelled : CancellationToken kích hoạt khi đang chạy
    completed --> [*]
    failed --> [*]
    skipped --> [*]
    cancelled --> [*]
```

---

## 3. Execution Context và Event Publishing

### 3.1. Phân tách `ExecutionEngine` và Lưu trữ/SSE
Để `autoflow-core` không phụ thuộc SQLite hay Axum, `ExecutionEngine` giao tiếp với bên ngoài thông qua một `tokio::sync::mpsc::Sender<ExecutionEvent>`:
- Mỗi khi chuyển trạng thái (bắt đầu execution, node bắt đầu, node xong, node skip, node lỗi, hoàn thành/hủy), `ExecutionEngine` phát một `ExecutionEvent` có `event_seq` tăng dần (1, 2, 3...) vào `mpsc::Sender`.
- Tại `autoflow-server`, một **Event Consumer Task** chạy song song với Engine để nhận từng `ExecutionEvent`:
  1. Cập nhật trạng thái tương ứng vào SQLite (`executions`, `node_executions`) và append vào bảng `execution_events`.
  2. Đẩy sự kiện vào `tokio::sync::broadcast::Sender<ExecutionEvent>` của `execution_id` đó để các client SSE nhận ngay lập tức.

### 3.2. Danh sách các loại `ExecutionEvent`

| `event_type` | Payload chính | Thời điểm phát |
| :--- | :--- | :--- |
| `execution_started` | `execution_id`, `workflow_id`, `started_at` | Engine bắt đầu chạy DAG. |
| `node_started` | `node_id`, `node_type`, `input`, `started_at` | Trước khi gọi `executor.execute(...)`. |
| `node_completed` | `node_id`, `output`, `active_port`, `finished_at` | Khi `executor.execute` trả về `Ok`. |
| `node_skipped` | `node_id`, `reason` | Khi tất cả incoming edges đều `Deactivated`. |
| `node_failed` | `node_id`, `error`, `finished_at` | Khi `executor.execute` trả về `Err` (khác Cancelled). |
| `node_cancelled` | `node_id`, `finished_at` | Khi Node bị hủy giữa chừng hoặc hủy từ `pending`. |
| `execution_completed` | `execution_id`, `finished_at` | Toàn bộ DAG hoàn tất không lỗi. |
| `execution_failed` | `execution_id`, `error`, `finished_at` | Execution dừng do một Node thất bại. |
| `execution_cancelled` | `execution_id`, `finished_at` | Execution dừng do người dùng hủy. |

---

## 4. Luồng xử lý Cancellation & Error Propagation

```mermaid
sequenceDiagram
    actor User
    participant API as autoflow-server (API)
    participant State as AppState
    participant Engine as ExecutionEngine (core)
    participant Node as HttpRequestNode / DelayNode
    participant Storage as autoflow-storage (SQLite)
    participant SSE as Frontend (EventSource)

    User->>API: POST /api/executions/{id}/cancel
    API->>State: Tìm CancellationToken theo execution_id
    API-->>User: 202 Accepted (Cancellation requested)
    State->>Engine: token.cancel()

    par Hủy các Node đang chạy
        Engine->>Node: child_token cancelled
        Node-->>Engine: Err(NodeError::Cancelled)
    end

    Engine->>Engine: Đánh dấu các node Pending -> Cancelled
    Engine->>API: Gửi node_cancelled & execution_cancelled (mpsc)
    API->>Storage: Cập nhật DB (executions, node_executions, execution_events)
    API->>SSE: Broadcast execution_cancelled
    API->>State: Xóa token khỏi active_executions
```

### Quy tắc lan truyền lỗi (Error Propagation)
- Nếu `Node A` lỗi trong khi `Node B` đang chạy song song trên nhánh khác:
  1. Engine ghi nhận nguyên nhân lỗi gốc (`first_error`) từ `Node A` và phát `node_failed` cho `Node A`.
  2. Engine kích hoạt `internal_cancel_token.cancel()` để dừng `Node B` và không spawn thêm node mới.
  3. Các node đang chạy bị dừng sẽ phát `node_cancelled` (không ghi đè thành `node_failed` để người dùng biết chính xác node nào gây lỗi gốc!).
  4. Cuối cùng Engine phát `execution_failed` với `error = first_error`.

---

## 5. Realtime Updates qua SSE (Xử lý kết nối trễ & Mất kết nối)

Vì HTTP `POST /execute` và mở `EventSource` (`GET /api/executions/{id}/events`) là hai request tách biệt, có thể xảy ra trường hợp một workflow ngắn chạy xong **trước khi** trình duyệt kịp mở kết nối SSE.

Cơ chế xử lý trong `autoflow-server`:
1. Khi nhận kết nối SSE cho `execution_id`, handler **đăng ký `broadcast::Receiver` trước**, đồng thời truy vấn các bản ghi đã lưu trong `execution_events` từ SQLite (theo `event_seq ASC`).
2. Gửi toàn bộ event lịch sử ra stream trước, ghi nhớ `last_sent_seq`.
3. Đọc tiếp từ `broadcast::Receiver`: bỏ qua bất kỳ event nào có `event_seq <= last_sent_seq` (khử trùng lặp an toàn).
4. Nếu Execution đã ở terminal state (`completed` / `failed` / `cancelled`) sau khi replay xong lịch sử, gửi event cuối cùng và đóng stream gọn gàng.
5. Nếu `broadcast::Receiver` bị `RecvError::Lagged` (client đọc quá chậm), server có thể truy vấn bổ sung từ `execution_events WHERE event_seq > last_sent_seq` để đảm bảo không sót trạng thái.
