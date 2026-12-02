# MILESTONE-05: React Workflow Editor

## 1. Mục tiêu
Xây dựng toàn bộ giao diện người dùng **Frontend** bằng **React, TypeScript, Vite, React Flow, Zustand và TanStack Query**, cho phép người dùng tạo, chỉnh sửa kéo thả Workflow, kiểm tra lỗi, kích hoạt chạy và xem lịch sử thực thi qua REST API.

---

## 2. Kết quả cần đạt
- Ứng dụng Web tại `frontend/` chạy mượt qua `npm run dev` và build sạch với `npm run build`.
- Người dùng có thể kéo thả 5 loại Node lên canvas, nối dây (bao gồm 2 cổng `true`/`false` trên node `condition`), cấu hình thông số cho từng Node, lưu Workflow, Validate hiển thị lỗi trực quan, nhấn Execute và xem Execution History + Execution Detail.

---

## 3. Phạm vi triển khai
- **Trong phạm vi**:
  - Khởi tạo project Vite + React + TypeScript trong `frontend/`.
  - Thiết lập API client (`fetch`) và TanStack Query hooks cho toàn bộ REST endpoints từ `M4`.
  - Zustand store quản lý state editor (nodes, edges, selectedNodeId, dirty state, validation errors).
  - Giao diện Workflow List / Switcher (tạo mới, chọn, xóa workflow).
  - Giao diện Workflow Canvas dùng **React Flow**:
    - Custom Node Components hiển thị icon/badge loại node, label, các cổng ra (`default` hoặc `true`/`false`).
    - Node Palette (lấy từ `GET /api/nodes`) để thêm/kéo thả node vào canvas.
    - Node Inspector (bên phải) render form cấu hình phù hợp cho 5 loại node (`manual_trigger`, `http_request`, `condition`, `delay`, `log`).
    - Thanh công cụ: Save, Validate, Execute (có modal/input truyền JSON trigger payload tùy chọn), Cancel.
  - Panel Execution History & Detail (hiển thị input/output/error của từng node bằng REST API `GET /api/executions/{id}`).
- **Ngoài phạm vi**: Kết nối SSE realtime (`EventSource`) và tự động tô màu trạng thái node chạy trực tiếp theo từng sự kiện (`M6`).

---

## 4. Các công việc cụ thể
1. Khởi tạo `frontend/` với Vite React-TS template và cài đặt `reactflow` (`@xyflow/react`), `zustand`, `@tanstack/react-query`.
2. Cấu hình Vite proxy `/api` trỏ tới `http://127.0.0.1:3000` (hoặc port cấu hình của `autoflow-server`) để tránh phiền toái CORS khi dev.
3. Định nghĩa TypeScript types khớp hoàn toàn với `API-SPEC.md` (`src/types/autoflow.ts`).
4. Viết REST API client và TanStack Query hooks (`src/api/client.ts`, `src/api/hooks.ts`).
5. Xây dựng Zustand editor store (`src/store/editorStore.ts`).
6. Xây dựng các components UI:
   - `WorkflowSidebar`: Danh sách workflows, tạo mới, xóa.
   - `NodePalette`: 5 node types từ `GET /api/nodes`.
   - `WorkflowCanvas`: React Flow canvas hỗ trợ kéo thả, nối edge (kèm gán `sourceHandle` đúng cho `condition`), xóa node/edge.
   - `NodeInspector`: Form chỉnh sửa label & config cho từng loại node.
   - `ExecutionPanel`: Xem lịch sử chạy, kích hoạt chạy với payload JSON, xem chi tiết kết quả từng node và nút Cancel.
7. Kiểm tra build TypeScript và chạy thử tương tác trực tiếp với `autoflow-server`.

---

## 5. Các file/module dự kiến tạo hoặc sửa
- `frontend/package.json`, `tsconfig.json`, `vite.config.ts`, `index.html`
- `frontend/src/types/autoflow.ts`
- `frontend/src/api/client.ts`
- `frontend/src/api/hooks.ts`
- `frontend/src/store/editorStore.ts`
- `frontend/src/components/WorkflowSidebar.tsx`
- `frontend/src/components/NodePalette.tsx`
- `frontend/src/components/WorkflowCanvas.tsx`
- `frontend/src/components/CustomNode.tsx`
- `frontend/src/components/NodeInspector.tsx`
- `frontend/src/components/ExecutionPanel.tsx`
- `frontend/src/App.tsx`

---

## 6. Phụ thuộc
- Hoàn thành **Milestone 04** (REST API sẵn sàng phục vụ).

---

## 7. Tiêu chí nghiệm thu
- `npm run build` (`tsc` + `vite build`) thành công với 0 lỗi TypeScript.
- Thao tác hoàn chỉnh từ trình duyệt mà không cần dùng `curl`: tạo workflow mới, kéo thả node, nối nhánh `condition` (`true` -> `log`, `false` -> `delay` -> `log`), lưu xuống SQLite, bấm Validate thấy kết quả, bấm Execute và mở Execution Detail xem output JSON từng node.

---

## 8. Kế hoạch kiểm thử
- Typecheck & production build check (`npm run build`).
- Kiểm thử tích hợp thủ công/UI flow với `autoflow-server` chạy thật:
  - Tạo, sửa, reload trang xác nhận dữ liệu persist từ SQLite.
  - Tạo chu trình để kiểm tra hiển thị lỗi `CYCLE_DETECTED` từ API Validate.
  - Thực thi workflow và xác nhận Execution History cập nhật danh sách.

---

## 9. Rủi ro
- **Rủi ro**: Dữ liệu `position` và `handles` giữa React Flow và `WorkflowNode`/`WorkflowEdge` của Backend lệch format.
- *Giảm thiểu*: Viết adapter chuyển đổi thuần túy (`toReactFlowNodes` / `fromReactFlowNodes`) ở một module riêng và đồng bộ khớp với `API-SPEC.md`.

---

## 10. Kiến thức Rust liên quan
*(Milestone này tập trung vào Frontend TypeScript/React, không viết thêm code Rust mới; tuy nhiên giúp người học thấy cách Rust Serde JSON DTOs ánh xạ 1-1 sang TypeScript interfaces.)*

---

## 11. Nội dung người dùng cần hiểu sau khi đọc source code
1. Cách chuyển đổi qua lại giữa mô hình đồ thị của React Flow và Domain DTO của Rust backend.
2. Vai trò phân tách state: TanStack Query quản lý Server State, Zustand quản lý Editor UI State.
3. Cách Node Metadata từ `GET /api/nodes` giúp Frontend không phải hardcode danh sách node.
