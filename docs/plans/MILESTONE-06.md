# MILESTONE-06: Realtime Integration và Finalization

## 1. Mục tiêu
Hoàn thiện kết nối **Server-Sent Events (SSE)** hai đầu Backend–Frontend để hiển thị tiến trình thực thi Workflow theo thời gian thực ngay trên React Flow canvas, kiểm thử End-to-End toàn bộ hệ thống và hoàn thiện toàn bộ tài liệu tổng kết.

---

## 2. Kết quả cần đạt
- Endpoint `GET /api/executions/{id}/events` hoạt động ổn định, không mất sự kiện khi kết nối trễ và không trùng lặp sự kiện.
- Giao diện React Flow tô sáng trạng thái từng Node theo thời gian thực (`pending`, `running`, `completed`, `skipped`, `failed`, `cancelled`) và cập nhật live event log + nút Cancel tức thời.
- Toàn bộ Workspace Rust + Frontend pass kiểm thử, toàn bộ tài liệu (`PROJECT-STATUS.md`, `CHANGELOG.md`, `CODE-WALKTHROUGH.md`, `RUST-CONCEPTS.md`, `README.md`) được cập nhật phản ánh đúng sản phẩm hoàn chỉnh.

---

## 3. Phạm vi triển khai
- **Trong phạm vi**:
  - Endpoint SSE `GET /api/executions/{id}/events` trong `autoflow-server` (kết hợp DB replay từ `execution_events` + `tokio::sync::broadcast::Receiver` + khử trùng lặp `event_seq` + auto-close khi gặp terminal event).
  - Hook `useExecutionEvents` trong `frontend/` dùng `EventSource` cập nhật Zustand store theo từng SSE event.
  - Hiển thị trạng thái realtime trực tiếp trên `CustomNode` (màu viền, spinner khi `running`, badge `completed`/`skipped`/`failed`/`cancelled`) và drawer Event Timeline.
  - Kiểm thử End-to-End toàn diện các kịch bản MVP.
  - Finalization tài liệu (cập nhật hướng dẫn chạy, trạng thái `COMPLETED`, walkthrough M6).
- **Ngoài phạm vi**: Các tính năng ngoài MVP (Auth, Cron, Webhook, Pause/Resume, Redis).

---

## 4. Các công việc cụ thể
1. Trong `autoflow-server/src/routes/executions.rs` (hoặc `events.rs`):
   - Triển khai `stream_execution_events` trả về `Sse<impl Stream<Item = Result<Event, Infallible>>>`.
   - Đọc lịch sử từ `execution_events` (DB) + subscribe `broadcast::Sender` trong `AppState` theo đúng thứ tự an toàn chống race condition.
   - Đảm bảo đóng stream ngay sau khi phát terminal event (`execution_completed`, `execution_failed`, `execution_cancelled`) và xử lý dọn dẹp `broadcast::Sender` sau khi execution kết thúc.
2. Viết integration test kiểm tra SSE endpoint ở `autoflow-server` (gồm cả kịch bản kết nối trong lúc đang chạy và kết nối sau khi đã chạy xong để test DB replay).
3. Trong `frontend/`:
   - Tạo `src/hooks/useExecutionEvents.ts` quản lý `EventSource` lifecycle (mở khi execute hoặc khi chọn một running execution, tự đóng khi nhận terminal event hoặc unmount).
   - Cập nhật `editorStore` và `CustomNode` để hiển thị live node status và live output/error ngay trên canvas & ExecutionPanel.
4. Chạy bộ kiểm thử toàn diện Backend + Frontend + End-to-End với 5 loại Node thực tế.
5. Cập nhật `README.md`, `PROJECT-STATUS.md`, `CHANGELOG.md`, `docs/learning/CODE-WALKTHROUGH.md`, `docs/learning/RUST-CONCEPTS.md`.

---

## 5. Các file/module dự kiến tạo hoặc sửa
- `crates/autoflow-server/src/routes/events.rs` (hoặc cập nhật `executions.rs`)
- `crates/autoflow-server/src/runner.rs`, `state.rs` (tinh chỉnh lifecycle của `broadcast` channel)
- `crates/autoflow-server/tests/` (SSE & E2E integration tests)
- `frontend/src/hooks/useExecutionEvents.ts`
- `frontend/src/store/editorStore.ts`
- `frontend/src/components/CustomNode.tsx`
- `frontend/src/components/ExecutionPanel.tsx`
- `README.md`, `PROJECT-STATUS.md`, `CHANGELOG.md`, `docs/learning/CODE-WALKTHROUGH.md`, `docs/learning/RUST-CONCEPTS.md`

---

## 6. Phụ thuộc
- Hoàn thành **Milestone 04** và **Milestone 05**.

---

## 7. Tiêu chí nghiệm thu
- `cargo fmt --check`, `cargo clippy --workspace --all-targets -- -D warnings`, `cargo test --workspace` pass 100%.
- `frontend`: `npm run build` pass 0 lỗi.
- Khi chạy một workflow mẫu gồm `manual_trigger` -> `http_request` -> `condition` -> (`true`: `delay` 2s -> `log`, `false`: `log`):
  - Canvas hiển thị từng node chuyển `running` -> `completed` theo đúng thời gian thực; nhánh không đi qua hiện `skipped`.
  - Bấm **Cancel** trong lúc `delay` 5s đang chạy: node chuyển ngay sang `cancelled` và UI cập nhật tức thì qua SSE.
  - Reload lại trang và mở lại execution cũ: SSE replay (hoặc REST detail) vẫn hiển thị đúng kết quả cuối cùng.

---

## 8. Kế hoạch kiểm thử
- **Backend SSE tests**:
  - Streaming sự kiện realtime từ một workflow có `delay`.
  - Replay sự kiện cho một workflow đã `completed` trước khi client mở SSE.
  - Kiểm tra không trùng `event_seq` giữa replay và live stream.
- **End-to-End Verification**:
  - Kịch bản thành công (5 nodes hoạt động phối hợp).
  - Kịch bản HTTP fail -> Fail-Fast + hiển thị node lỗi trên UI.
  - Kịch bản Cancel giữa chừng.

---

## 9. Rủi ro
- **Rủi ro**: Mất sự kiện nằm đúng ranh giới giữa lúc truy vấn DB replay và lúc đăng ký `broadcast::Receiver`.
- *Giảm thiểu*: Luôn gọi `subscribe()` trên `broadcast::Sender` **trước** khi query `execution_events` từ SQLite, sau đó đọc DB replay và bỏ qua mọi message từ `Receiver` có `event_seq <= last_replayed_seq`.

---

## 10. Kiến thức Rust liên quan
- `axum::response::sse::{Sse, Event, KeepAlive}`.
- `tokio::sync::broadcast` (`Sender`, `Receiver`, xử lý `RecvError::Lagged` và `RecvError::Closed`).
- Async Streams (`tokio_stream` hoặc `async_stream` / `futures::stream::unfold` — ưu tiên cách ít dependency nhất, ví dụ `futures_util` hoặc `tokio_stream` đã có gián tiếp hoặc `async_stream` chỉ khi cần).
- `Infallible` error type trong Rust type system.

---

## 11. Nội dung người dùng cần hiểu sau khi đọc source code
1. Sự khác nhau giữa `mpsc` (Engine -> Consumer) và `broadcast` (Server -> nhiều SSE clients).
2. Kỹ thuật "Subscribe before Replay + Deduplicate by sequence number" để chống mất dữ liệu trong hệ thống realtime.
3. Cách Axum chuyển một async `Stream` thành HTTP `text/event-stream`.
4. Bức tranh toàn cảnh Modular Monolith của AutoFlow từ UI React -> Axum -> SQLite -> ExecutionEngine -> NodeExecutor.
