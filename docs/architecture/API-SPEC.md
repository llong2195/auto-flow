# API-SPEC.md — Đặc tả REST API và SSE Endpoints

## 1. Quy ước chung

- **Base URL**: `/api`
- **Content-Type**: `application/json` (trừ endpoint SSE dùng `text/event-stream`).
- **Syntax Path Parameter**: Tài liệu dùng chuẩn Axum 0.8 `{id}` (ví dụ `/api/workflows/{id}`).
- **Timestamp**: Chuẩn ISO-8601 / RFC 3339 UTC (ví dụ `"2026-12-02T10:00:00Z"`).

### Định dạng lỗi thống nhất (Error Response)
Mọi phản hồi lỗi HTTP `4xx` / `5xx` trả về cấu trúc JSON thống nhất:

```json
{
  "error": {
    "code": "VALIDATION_ERROR",
    "message": "Workflow contains a cycle",
    "details": [
      {
        "code": "CYCLE_DETECTED",
        "node_id": null,
        "message": "Detected cycle involving nodes: n1 -> n2 -> n1"
      }
    ]
  }
}
```

Các `code` phổ biến: `BAD_REQUEST`, `NOT_FOUND`, `VALIDATION_ERROR`, `CONFLICT`, `INTERNAL_ERROR`.

---

## 2. Node Catalog & Health Check

### 2.1. Health Check
- **Method & Endpoint**: `GET /api/health`
- **Response (`200 OK`)**:
  ```json
  { "status": "ok" }
  ```

### 2.2. Lấy danh sách Node Definitions
Trả về metadata của tất cả Node đã đăng ký trong `NodeRegistry` để Frontend dựng Node Palette và form cấu hình.
- **Method & Endpoint**: `GET /api/nodes`
- **Response (`200 OK`)**:
  ```json
  {
    "nodes": [
      {
        "node_type": "manual_trigger",
        "display_name": "Manual Trigger",
        "description": "Khởi động workflow thủ công",
        "category": "trigger",
        "output_ports": ["default"],
        "config_schema": { "type": "object", "properties": {} }
      }
    ]
  }
  ```

---

## 3. Quản lý Workflow (CRUD & Validation)

### 3.1. Tạo Workflow
- **Method & Endpoint**: `POST /api/workflows`
- **Request Body**:
  ```json
  {
    "name": "Fetch User & Log",
    "description": "Gọi API và ghi log kết quả",
    "nodes": [
      {
        "id": "n1",
        "node_type": "manual_trigger",
        "label": "Start",
        "position_x": 100.0,
        "position_y": 100.0,
        "config": {}
      },
      {
        "id": "n2",
        "node_type": "log",
        "label": "Log Payload",
        "position_x": 350.0,
        "position_y": 100.0,
        "config": { "level": "info", "message": "Hello {{input.payload.name}}" }
      }
    ],
    "edges": [
      {
        "id": "e1",
        "source_node_id": "n1",
        "source_handle": "default",
        "target_node_id": "n2",
        "target_handle": "default"
      }
    ]
  }
  ```
- **Response (`201 Created`)**: Trả về đối tượng `Workflow` đầy đủ kèm `id`, `created_at`, `updated_at`.
- **Error Cases**:
  - `400 Bad Request`: JSON không hợp lệ hoặc `name` rỗng.
  - `422 Unprocessable Entity`: Edge tham chiếu node không tồn tại hoặc dữ liệu cấu trúc không nhất quán.

### 3.2. Lấy danh sách Workflow
- **Method & Endpoint**: `GET /api/workflows`
- **Response (`200 OK`)**:
  ```json
  {
    "workflows": [
      {
        "id": "550e8400-e29b-41d4-a716-446655440000",
        "name": "Fetch User & Log",
        "description": "Gọi API và ghi log kết quả",
        "node_count": 2,
        "created_at": "2026-12-02T10:00:00Z",
        "updated_at": "2026-12-02T10:00:00Z"
      }
    ]
  }
  ```

### 3.3. Xem chi tiết Workflow
- **Method & Endpoint**: `GET /api/workflows/{id}`
- **Response (`200 OK`)**: Đối tượng `Workflow` đầy đủ gồm `id`, `name`, `description`, `nodes`, `edges`, `created_at`, `updated_at`.
- **Error Cases**:
  - `404 Not Found`: Không tìm thấy workflow với `id` đã cho.

### 3.4. Cập nhật Workflow
- **Method & Endpoint**: `PUT /api/workflows/{id}`
- **Request Body**: Giống `POST /api/workflows` (`name`, `description`, `nodes`, `edges`). Thực hiện thay thế đồng bộ danh sách nodes/edges của workflow trong một DB transaction.
- **Response (`200 OK`)**: Đối tượng `Workflow` đã cập nhật.
- **Error Cases**:
  - `400 Bad Request`: Dữ liệu đầu vào không hợp lệ (`name` rỗng, JSON sai).
  - `404 Not Found`: Không tìm thấy workflow.
  - `422 Unprocessable Entity`: Dữ liệu đồ thị không nhất quán (trùng node ID, edge trỏ node không tồn tại).

### 3.5. Xóa Workflow
- **Method & Endpoint**: `DELETE /api/workflows/{id}`
- **Response (`204 No Content`)**: Xóa thành công (cascade xóa `workflow_nodes`, `workflow_edges`, `executions`).
- **Error Cases**:
  - `404 Not Found`: Không tìm thấy workflow.
  - `409 Conflict`: Workflow đang có execution ở trạng thái `running` (nên hủy trước khi xóa).

### 3.6. Validate Workflow
Kiểm tra tính hợp lệ của DAG và cấu hình từng Node trước khi chạy.
- **Method & Endpoint**: `POST /api/workflows/{id}/validate`
- **Request Body**: Rỗng (lấy workflow đã lưu trong DB) hoặc tùy chọn gửi payload draft cần kiểm tra. (Trong MVP: kiểm tra trực tiếp workflow đã lưu theo `{id}`.)
- **Response (`200 OK`)**:
  - Khi hợp lệ:
    ```json
    {
      "valid": true,
      "errors": []
    }
    ```
  - Khi không hợp lệ:
    ```json
    {
      "valid": false,
      "errors": [
        {
          "code": "CYCLE_DETECTED",
          "node_id": null,
          "message": "Workflow contains a cycle"
        }
      ]
    }
    ```
- **Error Cases**:
  - `404 Not Found`: Không tìm thấy workflow.

---

## 4. Thực thi & Lịch sử Execution

### 4.1. Execute Workflow
Kích hoạt chạy workflow bất đồng bộ ở background.
- **Method & Endpoint**: `POST /api/workflows/{id}/execute`
- **Request Body** (tùy chọn):
  ```json
  {
    "payload": { "user_id": 42 }
  }
  ```
- **Response (`202 Accepted`)**:
  ```json
  {
    "execution_id": "7c9e6679-7425-40de-944b-e07fc1f90ae7",
    "workflow_id": "550e8400-e29b-41d4-a716-446655440000",
    "status": "pending",
    "created_at": "2026-12-02T10:05:00Z"
  }
  ```
- **Error Cases**:
  - `404 Not Found`: Không tìm thấy workflow.
  - `422 Unprocessable Entity`: Workflow không vượt qua bước Validation (trả về danh sách `ValidationError`).

### 4.2. Xem Execution History của một Workflow
- **Method & Endpoint**: `GET /api/workflows/{id}/executions`
- **Query Params** (tùy chọn): `limit` (mặc định `20`, tối đa `100`), `offset` (mặc định `0`).
- **Response (`200 OK`)**:
  ```json
  {
    "executions": [
      {
        "id": "7c9e6679-7425-40de-944b-e07fc1f90ae7",
        "workflow_id": "550e8400-e29b-41d4-a716-446655440000",
        "status": "completed",
        "error_message": null,
        "started_at": "2026-12-02T10:05:00Z",
        "finished_at": "2026-12-02T10:05:01Z",
        "created_at": "2026-12-02T10:05:00Z"
      }
    ]
  }
  ```
- **Error Cases**:
  - `404 Not Found`: Không tìm thấy workflow.

### 4.3. Xem Execution Detail
Trả về thông tin chi tiết của một lần chạy kèm trạng thái, input, output, lỗi của từng Node.
- **Method & Endpoint**: `GET /api/executions/{id}`
- **Response (`200 OK`)**:
  ```json
  {
    "id": "7c9e6679-7425-40de-944b-e07fc1f90ae7",
    "workflow_id": "550e8400-e29b-41d4-a716-446655440000",
    "status": "completed",
    "trigger_payload": { "user_id": 42 },
    "error_message": null,
    "started_at": "2026-12-02T10:05:00Z",
    "finished_at": "2026-12-02T10:05:01Z",
    "created_at": "2026-12-02T10:05:00Z",
    "node_executions": [
      {
        "id": "a1b2c3d4-...",
        "node_id": "n1",
        "node_type": "manual_trigger",
        "node_label": "Start",
        "status": "completed",
        "input": { "user_id": 42 },
        "output": { "triggered_at": "2026-12-02T10:05:00Z", "payload": { "user_id": 42 } },
        "error_message": null,
        "started_at": "2026-12-02T10:05:00Z",
        "finished_at": "2026-12-02T10:05:00Z"
      }
    ]
  }
  ```
- **Error Cases**:
  - `404 Not Found`: Không tìm thấy execution.

### 4.4. Hủy Execution đang chạy
- **Method & Endpoint**: `POST /api/executions/{id}/cancel`
- **Response (`202 Accepted`)**:
  ```json
  {
    "execution_id": "7c9e6679-7425-40de-944b-e07fc1f90ae7",
    "status": "cancelling"
  }
  ```
- **Error Cases**:
  - `404 Not Found`: Không tìm thấy execution.
  - `409 Conflict`: Execution đã ở trạng thái kết thúc (`completed`, `failed`, `cancelled`).

---

## 5. Theo dõi Realtime qua Server-Sent Events (SSE)

### 5.1. Stream Execution Events
- **Method & Endpoint**: `GET /api/executions/{id}/events`
- **Response Headers**:
  - `Content-Type: text/event-stream`
  - `Cache-Control: no-cache`
- **Định dạng từng SSE message**:
  - `id`: `event_seq` (số nguyên tăng dần)
  - `event`: tên loại sự kiện (`execution_started`, `node_started`, `node_completed`, `node_skipped`, `node_failed`, `node_cancelled`, `execution_completed`, `execution_failed`, `execution_cancelled`)
  - `data`: JSON string của `ExecutionEvent`

Ví dụ luồng SSE:
```text
id: 1
event: execution_started
data: {"execution_id":"7c9e6679-...","event_seq":1,"event_type":"execution_started","node_id":null,"payload":{"workflow_id":"550e8400-..."},"created_at":"2026-12-02T10:05:00Z"}

id: 2
event: node_started
data: {"execution_id":"7c9e6679-...","event_seq":2,"event_type":"node_started","node_id":"n1","payload":{"node_type":"manual_trigger"},"created_at":"2026-12-02T10:05:00Z"}

id: 3
event: node_completed
data: {"execution_id":"7c9e6679-...","event_seq":3,"event_type":"node_completed","node_id":"n1","payload":{"active_port":"default","output":{"triggered_at":"...","payload":{"user_id":42}}},"created_at":"2026-12-02T10:05:00Z"}
```

- **Error Cases**:
  - `404 Not Found`: Không tìm thấy `execution_id` trong DB.
- **Đóng kết nối**: Server tự động đóng stream sau khi đã gửi terminal event (`execution_completed`, `execution_failed`, hoặc `execution_cancelled`).
