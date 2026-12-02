# CHANGELOG.md

Tất cả các thay đổi quan trọng của dự án **AutoFlow** sẽ được ghi nhận tại đây. Cấu trúc tài liệu tham khảo theo chuẩn [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

> **Lưu ý**: Chỉ ghi nhận những phần việc đã thực sự được tạo hoặc hoàn thành trong repository. Các tính năng thuộc kế hoạch tương lai được theo dõi tại [ROADMAP.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/plans/ROADMAP.md).

---

## [0.1.0] - 2026-12-02

### Added
- **Milestone 06 — Realtime Integration & Finalization**:
  - Triển khai SSE endpoint `GET /api/executions/{id}/events` ([events.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/routes/events.rs)) kết hợp subscribe-before-replay, `tokio::sync::broadcast`, khử trùng lặp theo `event_seq`, catch-up khi lag/close và tự đóng stream tại terminal event.
  - Bổ sung 5 integration tests SSE & E2E 5-Node ([sse_tests.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/tests/sse_tests.rs)) bao gồm chạy live, replay sau khi hoàn thành, hủy ngang và HTTP fail.
  - Triển khai hook [useExecutionEvents.ts](file:///home/llong2195/Desktop/dev/auto-flow/frontend/src/hooks/useExecutionEvents.ts) dùng `EventSource`, cập nhật live node status & event timeline trên `CustomNode` và `ExecutionPanel` (loại bỏ polling tạm của M5).
  - Hoàn thiện tài liệu tổng kết (`README.md`, `PROJECT-STATUS.md`, `CODE-WALKTHROUGH.md`, `RUST-CONCEPTS.md`).
- **Milestone 05 — React Workflow Editor**:
  - Khởi tạo ứng dụng `frontend/` với Vite, React, TypeScript, `@xyflow/react` (React Flow v12), Zustand và TanStack Query, cấu hình proxy `/api` tại [vite.config.ts](file:///home/llong2195/Desktop/dev/auto-flow/frontend/vite.config.ts).
  - Tạo [autoflow.ts](file:///home/llong2195/Desktop/dev/auto-flow/frontend/src/types/autoflow.ts), [flowAdapter.ts](file:///home/llong2195/Desktop/dev/auto-flow/frontend/src/utils/flowAdapter.ts), REST client ([client.ts](file:///home/llong2195/Desktop/dev/auto-flow/frontend/src/api/client.ts)), query hooks ([hooks.ts](file:///home/llong2195/Desktop/dev/auto-flow/frontend/src/api/hooks.ts)) và [editorStore.ts](file:///home/llong2195/Desktop/dev/auto-flow/frontend/src/store/editorStore.ts).
  - Triển khai giao diện đầy đủ: `WorkflowSidebar`, `NodePalette` (kéo thả & click-to-add từ `GET /api/nodes`), `CustomNode` (hỗ trợ 2 cổng `true`/`false` cho `condition` và đánh dấu lỗi validation), `WorkflowCanvas`, `NodeInspector` (form cho cả 5 MVP nodes) và `ExecutionPanel` (trigger payload, history, node input/output, cancel).
- **Milestone 04 — REST API & SQLite Persistence**:
  - Tạo migration [0001_initial_schema.sql](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-storage/migrations/0001_initial_schema.sql) và `SqliteStorage` ([lib.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-storage/src/lib.rs)) bật WAL mode & `foreign_keys = ON`.
  - Triển khai [WorkflowRepository](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-storage/src/workflow_repo.rs) (CRUD giao dịch, kiểm tra xung đột xóa khi có execution đang chạy) và [ExecutionRepository](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-storage/src/execution_repo.rs) (`create_pending`, `apply_event`, `get_detail`, `list_events`, `cleanup_stale_executions`).
  - Triển khai [autoflow-server](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/src/main.rs): `AppState`, `ApiError`, background `runner`, và toàn bộ REST endpoints (`/api/health`, `/api/nodes`, `/api/workflows*`, `/api/executions*`).
  - Bổ sung 8 integration tests ([storage_tests.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-storage/tests/storage_tests.rs), [api_tests.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-server/tests/api_tests.rs)).
- **Milestone 03 — DAG Execution Engine**:
  - Triển khai [engine.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/engine.rs) (`ExecutionEngine`, `ExecutionSummary`) điều phối DAG bất đồng bộ bằng `tokio::task::JoinSet`, hỗ trợ thực thi song song các nhánh độc lập, rẽ nhánh + lan truyền `Skipped`, truyền dữ liệu đơn/fan-in, Fail-Fast, hủy qua `CancellationToken` và phát `ExecutionEvent` có `event_seq` qua `mpsc`.
  - Bổ sung `EngineError` trong [error.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/error.rs).
  - Bổ sung 6 integration tests trong [engine_tests.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/tests/engine_tests.rs) (bao gồm `Barrier` xác minh chạy song song thực sự, diamond merge, fail-fast và external cancel).
- **Milestone 02 — Node Runtime & Registry**:
  - Định nghĩa Node Contracts (`NodeExecutor`, `NodeResolver`, `NodeMetadata`, `NodeInput`, `NodeOutput`, `NodeContext`, `NodeError`) trong [node.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/node.rs).
  - Bổ sung `validate_workflow_with_resolver` trong [validation.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/validation.rs) để kiểm tra `node_type`, `validate_config` và `source_handle`.
  - Triển khai [NodeRegistry](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-nodes/src/registry.rs), helper nội suy `{{...}}` ([template.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-nodes/src/template.rs)), và 5 MVP Nodes (`manual_trigger`, `http_request`, `condition`, `delay`, `log`) trong `crates/autoflow-nodes/src/nodes/`.
  - Bổ sung 21 tests mới (14 tests trong `autoflow-core`, 17 unit tests + 2 integration tests trong `autoflow-nodes`).
- **Milestone 01 — Rust Workspace & Domain Models**:
  - Khởi tạo `.gitignore` và Cargo Workspace (`Cargo.toml`) gồm 4 crates: `autoflow-core`, `autoflow-nodes`, `autoflow-storage`, `autoflow-server`.
  - Triển khai tầng lỗi domain và validation (`DomainError`, `ValidationError`, `ValidationErrorCode`, `ValidationIssue`) trong [error.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/error.rs).
  - Triển khai Domain Models (`Workflow`, `WorkflowNode`, `WorkflowEdge`, `Execution`, `NodeExecution`, `ExecutionStatus`, `NodeExecutionStatus`, `ExecutionEvent`, `ExecutionEventType`) trong `crates/autoflow-core/src/model/`.
  - Triển khai kiểm tra cấu trúc DAG `validate_workflow_structure` bằng thuật toán Kahn trong [validation.rs](file:///home/llong2195/Desktop/dev/auto-flow/crates/autoflow-core/src/validation.rs).
  - Bổ sung 12 unit tests kiểm thử JSON roundtrip và các kịch bản DAG hợp lệ/bất hợp lệ.
- Khởi tạo bộ tài liệu nền tảng và quy chuẩn phát triển cho AutoFlow:
  - Quy tắc làm việc cho AI tại [AGENTS.md](file:///home/llong2195/Desktop/dev/auto-flow/AGENTS.md).
  - Tài liệu tổng quan [README.md](file:///home/llong2195/Desktop/dev/auto-flow/README.md) và theo dõi trạng thái [PROJECT-STATUS.md](file:///home/llong2195/Desktop/dev/auto-flow/PROJECT-STATUS.md).
  - Bộ tài liệu thiết kế kiến trúc trong `docs/architecture/` (`SYSTEM-DESIGN.md`, `WORKFLOW-ENGINE.md`, `NODE-SYSTEM.md`, `EXECUTION-LIFECYCLE.md`, `DATA-MODEL.md`, `API-SPEC.md`).
  - Bộ tài liệu học Rust theo codebase thực tế trong `docs/learning/` (`RUST-CONCEPTS.md`, `CODE-WALKTHROUGH.md`, `GLOSSARY.md`).
  - Bộ 5 Architecture Decision Records trong `docs/decisions/` (`ADR-001` đến `ADR-005`).
  - Lộ trình 6 Milestones triển khai trong `docs/plans/` (`ROADMAP.md` và `MILESTONE-01.md` đến `MILESTONE-06.md`).
