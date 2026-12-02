# DATA-MODEL.md — Thiết kế Mô hình Dữ liệu & SQLite Schema

## 1. Tổng quan thực thể (Entities)

AutoFlow sử dụng 6 thực thể cốt lõi được ánh xạ nhất quán giữa Domain Models (`autoflow-core`), SQLite tables (`autoflow-storage`) và API JSON DTOs (`autoflow-server`).

```mermaid
erDiagram
    workflows ||--o{ workflow_nodes : "has"
    workflows ||--o{ workflow_edges : "has"
    workflows ||--o{ executions : "runs as"
    workflow_nodes ||--o{ workflow_edges : "source"
    workflow_nodes ||--o{ workflow_edges : "target"
    executions ||--o{ node_executions : "contains"
    executions ||--o{ execution_events : "emits"

    workflows {
        TEXT id PK
        TEXT name
        TEXT description
        TEXT created_at
        TEXT updated_at
    }

    workflow_nodes {
        TEXT id PK
        TEXT workflow_id PK_FK
        TEXT node_type
        TEXT label
        REAL position_x
        REAL position_y
        TEXT config_json
    }

    workflow_edges {
        TEXT id PK
        TEXT workflow_id PK_FK
        TEXT source_node_id FK
        TEXT source_handle
        TEXT target_node_id FK
        TEXT target_handle
    }

    executions {
        TEXT id PK
        TEXT workflow_id FK
        TEXT status
        TEXT trigger_payload_json
        TEXT error_message
        TEXT started_at
        TEXT finished_at
        TEXT created_at
    }

    node_executions {
        TEXT id PK
        TEXT execution_id FK
        TEXT node_id
        TEXT node_type
        TEXT node_label
        TEXT status
        TEXT input_json
        TEXT output_json
        TEXT error_message
        TEXT started_at
        TEXT finished_at
    }

    execution_events {
        INTEGER id PK
        TEXT execution_id FK
        INTEGER event_seq
        TEXT event_type
        TEXT node_id
        TEXT payload_json
        TEXT created_at
    }
```

---

## 2. Chi tiết từng Entity

### 2.1. `Workflow` (`workflows`)
- `id`: UUID v4 dạng chuỗi (`TEXT`, PK).
- `name`: Tên workflow (không rỗng).
- `description`: Mô tả tùy chọn (mặc định chuỗi rỗng `""`).
- `created_at`, `updated_at`: Timestamp chuẩn RFC 3339 / ISO-8601 UTC (`TEXT`, ví dụ `"2026-12-02T10:00:00Z"`).

### 2.2. `WorkflowNode` (`workflow_nodes`)
- `id`: ID của node trong phạm vi một workflow (ví dụ `"node_1"` hoặc UUID ngắn từ React Flow). Dùng khóa chính kết hợp `(workflow_id, id)` để hai workflow khác nhau có thể dùng lại tên ID ngắn như `"trigger_1"` nếu muốn, hoặc dùng UUID.
- `workflow_id`: Khóa ngoại trỏ tới `workflows(id)` (`ON DELETE CASCADE`).
- `node_type`: Tên định danh loại node trong `NodeRegistry` (`manual_trigger`, `http_request`, `condition`, `delay`, `log`).
- `label`: Tên hiển thị trên UI canvas.
- `position_x`, `position_y`: Tọa độ trên React Flow canvas (`REAL` / `f64`).
- `config_json`: Chuỗi JSON lưu cấu hình riêng của node (`serde_json::Value`).

### 2.3. `WorkflowEdge` (`workflow_edges`)
- `id`: ID của edge, khóa chính kết hợp `(workflow_id, id)`.
- `workflow_id`: Khóa ngoại trỏ tới `workflows(id)` (`ON DELETE CASCADE`).
- `source_node_id`: Node nguồn, khóa ngoại `(workflow_id, source_node_id)` trỏ tới `workflow_nodes`.
- `source_handle`: Cổng xuất của node nguồn (`"default"`, `"true"`, `"false"`).
- `target_node_id`: Node đích, khóa ngoại `(workflow_id, target_node_id)` trỏ tới `workflow_nodes`.
- `target_handle`: Cổng nhận của node đích (mặc định `"default"`).

### 2.4. `Execution` (`executions`)
- `id`: UUID v4 (`TEXT`, PK).
- `workflow_id`: Khóa ngoại trỏ tới `workflows(id)` (`ON DELETE CASCADE`).
- `status`: Trạng thái (`pending`, `running`, `completed`, `failed`, `cancelled`).
- `trigger_payload_json`: Dữ liệu JSON truyền vào khi kích hoạt thủ công (nullable hoặc mặc định `"{}"`).
- `error_message`: Thông điệp lỗi tổng quát nếu `status = 'failed'` (nullable).
- `started_at`, `finished_at`, `created_at`: Timestamp ISO-8601 UTC.

### 2.5. `NodeExecution` (`node_executions`)
- `id`: UUID v4 (`TEXT`, PK).
- `execution_id`: Khóa ngoại trỏ tới `executions(id)` (`ON DELETE CASCADE`).
- `node_id`, `node_type`, `node_label`: Lưu snapshot thông tin node tại thời điểm chạy (không đặt FK cứng vào `workflow_nodes` để nếu người dùng chỉnh sửa/xóa node trong workflow sau này, lịch sử thực thi cũ vẫn đọc được trọn vẹn).
- `status`: Trạng thái (`pending`, `running`, `completed`, `failed`, `skipped`, `cancelled`).
- `input_json`: Dữ liệu `NodeInput.data` dưới dạng JSON (nullable trước khi chạy).
- `output_json`: Dữ liệu `NodeOutput.data` dưới dạng JSON (nullable).
- `error_message`: Chi tiết lỗi nếu node `failed` (nullable).
- `started_at`, `finished_at`: Timestamp ISO-8601 UTC (nullable).

### 2.6. `ExecutionEvent` (`execution_events`)
- `id`: `INTEGER PRIMARY KEY AUTOINCREMENT`.
- `execution_id`: Khóa ngoại trỏ tới `executions(id)` (`ON DELETE CASCADE`).
- `event_seq`: Số thứ tự sự kiện trong một execution (`1, 2, 3...`), đảm bảo duy nhất theo `(execution_id, event_seq)` để SSE replay và deduplication chính xác.
- `event_type`: Loại sự kiện (`execution_started`, `node_started`, `node_completed`, `node_skipped`, `node_failed`, `node_cancelled`, `execution_completed`, `execution_failed`, `execution_cancelled`).
- `node_id`: Nullable (có giá trị với các `node_*` events).
- `payload_json`: Toàn bộ dữ liệu chi tiết của event dưới dạng JSON.
- `created_at`: Timestamp ISO-8601 UTC.

---

## 3. SQLite Schema & Indexes (DDL dự kiến)

Lưu ý: SQLite mặc định tắt kiểm tra khóa ngoại trên mỗi kết nối trừ khi bật `PRAGMA foreign_keys = ON;`. `autoflow-storage` bắt buộc phải cấu hình `foreign_keys(true)` trên `SqliteConnectOptions` của SQLx pool.

```sql
-- Migration 0001_initial_schema.sql

CREATE TABLE IF NOT EXISTS workflows (
    id TEXT PRIMARY KEY NOT NULL,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS workflow_nodes (
    workflow_id TEXT NOT NULL,
    id TEXT NOT NULL,
    node_type TEXT NOT NULL,
    label TEXT NOT NULL,
    position_x REAL NOT NULL DEFAULT 0.0,
    position_y REAL NOT NULL DEFAULT 0.0,
    config_json TEXT NOT NULL DEFAULT '{}',
    PRIMARY KEY (workflow_id, id),
    FOREIGN KEY (workflow_id) REFERENCES workflows(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS workflow_edges (
    workflow_id TEXT NOT NULL,
    id TEXT NOT NULL,
    source_node_id TEXT NOT NULL,
    source_handle TEXT NOT NULL DEFAULT 'default',
    target_node_id TEXT NOT NULL,
    target_handle TEXT NOT NULL DEFAULT 'default',
    PRIMARY KEY (workflow_id, id),
    FOREIGN KEY (workflow_id) REFERENCES workflows(id) ON DELETE CASCADE,
    FOREIGN KEY (workflow_id, source_node_id) REFERENCES workflow_nodes(workflow_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workflow_id, target_node_id) REFERENCES workflow_nodes(workflow_id, id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS executions (
    id TEXT PRIMARY KEY NOT NULL,
    workflow_id TEXT NOT NULL,
    status TEXT NOT NULL,
    trigger_payload_json TEXT,
    error_message TEXT,
    started_at TEXT,
    finished_at TEXT,
    created_at TEXT NOT NULL,
    FOREIGN KEY (workflow_id) REFERENCES workflows(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS node_executions (
    id TEXT PRIMARY KEY NOT NULL,
    execution_id TEXT NOT NULL,
    node_id TEXT NOT NULL,
    node_type TEXT NOT NULL,
    node_label TEXT NOT NULL,
    status TEXT NOT NULL,
    input_json TEXT,
    output_json TEXT,
    error_message TEXT,
    started_at TEXT,
    finished_at TEXT,
    UNIQUE (execution_id, node_id),
    FOREIGN KEY (execution_id) REFERENCES executions(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS execution_events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    execution_id TEXT NOT NULL,
    event_seq INTEGER NOT NULL,
    event_type TEXT NOT NULL,
    node_id TEXT,
    payload_json TEXT NOT NULL,
    created_at TEXT NOT NULL,
    UNIQUE (execution_id, event_seq),
    FOREIGN KEY (execution_id) REFERENCES executions(id) ON DELETE CASCADE
);

-- Indexes phục vụ truy vấn phổ biến
CREATE INDEX IF NOT EXISTS idx_workflows_updated_at ON workflows(updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_executions_workflow_id_created_at ON executions(workflow_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_executions_status ON executions(status);
CREATE INDEX IF NOT EXISTS idx_node_executions_execution_id ON node_executions(execution_id);
CREATE INDEX IF NOT EXISTS idx_execution_events_exec_seq ON execution_events(execution_id, event_seq ASC);
```

---

## 4. Lưu trữ Input/Output Data

- Dữ liệu truyền giữa các node là `serde_json::Value` tùy ý, được serialize sang `TEXT` (`input_json`, `output_json`) trong SQLite.
- Khi `autoflow-storage` đọc ra cho Domain Model / API, chuỗi JSON được parse lại thành `serde_json::Value`.
- **Giới hạn MVP**: Chưa nén hoặc cắt bớt (truncate) các HTTP response body kích thước quá lớn (ví dụ hàng chục MB); nếu cần ở phiên bản sau có thể thêm giới hạn kích thước response body trong `HttpRequestNode`.
