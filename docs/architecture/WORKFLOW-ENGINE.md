# WORKFLOW-ENGINE.md — Thiết kế Execution Engine & Xử lý DAG

## 1. Mô hình DAG (Directed Acyclic Graph)

Trong AutoFlow, một Workflow được biểu diễn bằng đồ thị có hướng không chu trình $G = (V, E)$:
- **Đỉnh ($V$)**: Tập hợp các `WorkflowNode`, mỗi node có `id` duy nhất trong workflow, `node_type` (tham chiếu tới `NodeRegistry`), `label`, tọa độ UI (`position_x`, `position_y`) và `config` (JSON).
- **Cạnh ($E$)**: Tập hợp các `WorkflowEdge` nối từ `(source_node_id, source_handle)` tới `(target_node_id, target_handle)`.
  - Với các node thông thường (`manual_trigger`, `http_request`, `delay`, `log`), `source_handle` mặc định là `"default"`.
  - Với node `condition`, `source_handle` là `"true"` hoặc `"false"`.
  - `target_handle` mặc định là `"default"`.

---

## 2. Kiểm tra tính hợp lệ của Workflow (Validation)

Trước khi thực thi (hoặc khi người dùng gọi API Validate), `WorkflowValidator` thực hiện kiểm tra theo các bước sau và gom toàn bộ lỗi phát hiện được:

1. **Đồ thị không rỗng**: Workflow phải có ít nhất 1 node.
2. **Tính duy nhất của ID**: Không được có 2 node hoặc 2 edge trùng `id`.
3. **Tính hợp lệ của Edge**:
   - `source_node_id` và `target_node_id` phải tồn tại trong danh sách nodes.
   - Không cho phép tự nối chính mình (`source_node_id == target_node_id`).
   - `source_handle` phải hợp lệ với loại node nguồn (ví dụ `condition` chỉ nhận `"true"` hoặc `"false"`; các node khác chỉ nhận `"default"`).
4. **Phát hiện chu trình (Cycle Detection)**:
   - Dùng **thuật toán Kahn (Kahn's Algorithm)** đếm bậc vào (`in_degree`) của từng node.
   - Đưa tất cả node có `in_degree == 0` vào hàng đợi. Lần lượt lấy node ra và giảm `in_degree` của các node kề.
   - Nếu số node đã duyệt nhỏ hơn tổng số node, đồ thị chứa chu trình $\rightarrow$ trả về lỗi `ValidationError::CycleDetected`.
5. **Điểm bắt đầu hợp lệ (Entry Point)**:
   - Trong MVP, Workflow phải có đúng 1 node `manual_trigger` (hoặc ít nhất 1 `manual_trigger` có `in_degree == 0` và không được phép có edge đi vào `manual_trigger`).
   - Mọi node khác không phải `manual_trigger` nên có đường đi tới từ trigger; nếu có node có `in_degree == 0` mà không phải trigger, trả về lỗi cảnh báo node cô lập (`OrphanRootNode`) để tránh hành vi khó hiểu khi thực thi.
6. **Kiểm tra Node Type & Config**:
   - Tra cứu từng `node_type` qua `NodeResolver`. Nếu không tồn tại $\rightarrow$ `UnknownNodeType`.
   - Gọi `executor.validate_config(&node.config)` để phát hiện thiếu trường bắt buộc (ví dụ `http_request` thiếu `url`, `delay` có `duration_ms` âm).

---

## 3. Thuật toán lập lịch thực thi (Scheduling Algorithm)

AutoFlow sử dụng biến thể đơn giản của **Kahn's Topological Scheduling** kết hợp **Tokio `JoinSet`** để vừa tôn trọng phụ thuộc dữ liệu, vừa chạy song song các nhánh độc lập.

```mermaid
flowchart TD
    Start["Khởi tạo trạng thái các Node = Pending"] --> FindRoots["Tìm các Node có in_degree == 0 (manual_trigger)"]
    FindRoots --> Spawn["Spawn các Node sẵn sàng vào JoinSet"]
    Spawn --> WaitNext{"Chờ 1 Node trong JoinSet xong<br/>HOẶC CancellationToken kích hoạt"}
    WaitNext -- "Cancelled" --> CancelAll["Hủy toàn bộ task đang chạy,<br/>đánh dấu Pending -> Cancelled"]
    WaitNext -- "Node Failed" --> FailFast["Đánh dấu Execution = Failed,<br/>kích hoạt CancellationToken"]
    WaitNext -- "Node Completed(output)" --> Propagate["Cập nhật kết quả & phân giải Edge đầu ra"]
    Propagate --> CheckNext["Kiểm tra các Node đích: sẵn sàng chạy hay bị Skip?"]
    CheckNext --> HasMore{"Còn Node nào có thể chạy<br/>hoặc đang chạy?"}
    HasMore -- "Có" --> Spawn
    HasMore -- "Không" --> Finish["Execution = Completed"]
```

### 3.1. Cơ chế kích hoạt nhánh và lan truyền `Skipped`
Để hỗ trợ node `condition` (rẽ nhánh) mà không làm treo DAG, mỗi cạnh `edge` trong phiên chạy có một trạng thái nội bộ:
- `Unresolved`: Node nguồn chưa hoàn thành.
- `Activated`: Node nguồn đã hoàn thành và `edge.source_handle` khớp với cổng kích hoạt của node nguồn (với node thường luôn là `"default"`, với `condition` là `"true"` hoặc `"false"`).
- `Deactivated`: Node nguồn đã bị `Skipped`, hoặc node nguồn hoàn thành nhưng `edge.source_handle` thuộc nhánh không được chọn.

Khi tất cả các cạnh đi vào của một node $u$ đều không còn ở trạng thái `Unresolved`:
- Nếu **có ít nhất 1 cạnh** `Activated`: Node $u$ trở thành **Ready** và được spawn để thực thi.
- Nếu **tất cả các cạnh** đều là `Deactivated`: Node $u$ được chuyển thẳng sang trạng thái **`Skipped`** (không thực thi), đồng thời tất cả các cạnh đi ra từ $u$ được đánh dấu là `Deactivated` để lan truyền xuống các node kế tiếp (hình thành hiệu ứng thác đổ sạch sẽ trên nhánh chết).

> **Ghi chú thiết kế (Hội tụ nhánh / Fan-in)**: Quy tắc "chỉ cần ít nhất 1 cạnh vào `Activated` và không còn cạnh `Unresolved`" cho phép hai nhánh từ một `condition` có thể hội tụ lại vào một node `log` phía sau nếu muốn, mà không bị deadlock chờ nhánh không được chọn.

---

## 4. Truyền dữ liệu giữa các Node

Mỗi node hoàn thành trả về một `NodeOutput` chứa:
- `data: serde_json::Value` — dữ liệu JSON đầu ra chính của node.
- `active_port: String` — tên cổng đầu ra được kích hoạt (`"default"`, `"true"`, hoặc `"false"`).

`ExecutionEngine` duy trì một bảng kết quả trong phiên chạy:
```text
outputs: HashMap<NodeId, serde_json::Value>
```

Khi chuẩn bị `NodeInput` cho node $u$:
1. Tìm tất cả các cạnh đi vào $u$ có trạng thái `Activated`.
2. Nếu có đúng 1 cha active: `input.data` chính là `outputs[parent_id]` (dùng trực tiếp, rất trực quan).
3. Nếu có nhiều cha active (fan-in): `input.data` là một JSON object gộp hoặc map theo `parent_id` (`{ "<parent_id>": <output> }`), đồng thời `input.upstream_outputs` luôn chứa đầy đủ map `HashMap<NodeId, Value>` của tất cả các node đã hoàn thành trước đó.
4. Nếu là node gốc (`manual_trigger`, 0 cạnh vào): `input.data` là `trigger_payload` do người dùng gửi khi kích hoạt execution.

Nhờ có `input.data` và `input.upstream_outputs`, các node như `http_request` hoặc `log` có thể đọc dữ liệu trực tiếp qua biểu thức đơn giản `{{input.user_id}}` hoặc `{{nodes.http_1.body.id}}`.

---

## 5. Xử lý lỗi (Failure Handling)

Trong phạm vi MVP, Execution Engine áp dụng chiến lược **Fail-Fast (Dừng nhanh khi gặp lỗi)**:
- Nếu bất kỳ node nào trả về `Err(NodeError)` (ví dụ HTTP 500, timeout, sai JSON path khi cấu hình lỗi, hoặc lỗi nội bộ):
  1. Node đó được ghi nhận trạng thái `Failed` kèm `error_message`.
  2. Engine phát sự kiện `NodeFailed`.
  3. Engine kích hoạt `CancellationToken` nội bộ để hủy các node khác đang chạy song song trong `JoinSet`.
  4. Các node chưa chạy còn ở trạng thái `Pending` được đánh dấu `Cancelled` (hoặc giữ thông tin dừng do fail-fast).
  5. Toàn bộ Execution chuyển sang trạng thái `Failed` và phát sự kiện `ExecutionFailed`.

*Lý do chọn Fail-Fast cho MVP*: Dễ suy luận, tránh lãng phí tài nguyên cho nhánh chạy ngầm khi quy trình đã hỏng, và phù hợp khi chưa có cơ chế retry/error-branch trong MVP.

---

## 6. Cơ chế hủy thực thi (Cancellation)

AutoFlow sử dụng `tokio_util::sync::CancellationToken`:
- Mỗi lần chạy `Execution` tạo một `CancellationToken` gốc, lưu vào `AppState` theo `execution_id`.
- Engine truyền `child_token` (hoặc clone của token) vào `NodeContext` cho từng node.
- Các node có thao tác I/O hoặc chờ đợi kéo dài (`http_request`, `delay`) sử dụng `tokio::select!` để lắng nghe `ctx.cancel_token.cancelled()` song song với future công việc.
- Khi người dùng gọi `POST /api/executions/{id}/cancel`, server gọi `token.cancel()`.
- Engine phát hiện hủy tại `tokio::select!` ở vòng lặp `JoinSet`: chờ các task đang dở thoát gọn (graceful abort/join), cập nhật các node đang `Running`/`Pending` sang `Cancelled`, đánh dấu `Execution` là `Cancelled` và phát sự kiện `ExecutionCancelled`.

---

## 7. Độ đồng thời và Giới hạn MVP

- **Song song nội tại (In-process concurrency)**: Các nhánh độc lập chạy đồng thời trên Tokio multi-threaded runtime thông qua `JoinSet`.
- **Giới hạn cho MVP**:
  - Chưa giới hạn số node chạy song song tối đa (concurrency limit) vì đồ thị MVP quy mô nhỏ; có thể bổ sung `tokio::sync::Semaphore` rất dễ dàng nếu cần.
  - Không hỗ trợ vòng lặp (`for`/`while` loop) trong đồ thị để đảm bảo đồ thị luôn là DAG thuần túy.
  - Không hỗ trợ `Pause/Resume` hay lưu checkpoint giữa chừng để chạy lại từ một node.
