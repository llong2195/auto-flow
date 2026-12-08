# AutoFlow Go (`autoflow-go`)

**AutoFlow Go** (`github.com/autoflow/autoflow-go`) là phiên bản viết lại hoàn chỉnh phần Backend của **AutoFlow** bằng ngôn ngữ **Go (stdlib-first)** (`go1.27.4`), giữ nguyên 100% hợp đồng dữ liệu và API ([API-SPEC.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/architecture/API-SPEC.md), [DATA-MODEL.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/architecture/DATA-MODEL.md)) để kết nối trực tiếp với giao diện React tại `frontend/`, đồng thời đóng vai trò một codebase đối chiếu song song giúp người học chuyển từ **Rust** sang **Go idiomatic**.

---

## 1. Kiến trúc Modular Monolith

Giống phiên bản Rust trong `crates/`, AutoFlow Go chạy trong một tiến trình duy nhất và chia làm 4 packages nội bộ nằm dưới `internal/` (cộng với entrypoint ở `cmd/server/`):

```text
go/
├── go.mod                                      # Module github.com/autoflow/autoflow-go (go 1.27.4)
├── go.sum
├── README.md                                   # Tài liệu này
├── cmd/
│   └── server/
│       ├── main.go                             # Composition Root, env config, stale cleanup, graceful shutdown
│       └── main_test.go                        # Test DSN normalization & shutdown lifecycle
└── internal/
    ├── core/                                   # Domain models, errors, Node contracts, Kahn validator, ExecutionEngine
    │   ├── model.go / model_test.go
    │   ├── error.go
    │   ├── node.go
    │   ├── validation.go / validation_test.go
    │   └── engine.go / engine_test.go
    ├── nodes/                                  # NodeRegistry + 5 MVP nodes + Template Engine
    │   ├── template.go / template_test.go
    │   ├── registry.go / registry_test.go
    │   ├── manual_trigger.go
    │   ├── http_request.go
    │   ├── condition.go
    │   ├── delay.go
    │   ├── log.go
    │   └── nodes_test.go
    ├── storage/                                # SQLite persistence (database/sql + modernc.org/sqlite + embed.FS)
    │   ├── migrations/0001_initial_schema.sql
    │   ├── error.go
    │   ├── sqlite.go
    │   ├── workflow_repo.go
    │   ├── execution_repo.go
    │   └── storage_test.go
    └── server/                                 # net/http Go 1.22+ REST router, background runner, SSE hub & replay
        ├── state.go
        ├── error.go
        ├── runner.go
        ├── router.go
        ├── handlers_workflow.go
        ├── handlers_execution.go
        ├── handlers_sse.go
        ├── server_test.go
        └── sse_test.go
```

### Hướng phụ thuộc một chiều (Dependency Direction)

```text
cmd/server
   └──▶ internal/server
           ├──▶ internal/nodes   ──▶ internal/core
           ├──▶ internal/storage ──▶ internal/core
           └──▶ internal/core
```

- `internal/core` **không** import `internal/nodes`, `internal/storage`, `internal/server` hay bất kỳ gói HTTP/SQLite nào.
- Nhờ cơ chế `internal/` và quy tắc cấm circular import của trình biên dịch Go, ranh giới kiến trúc được bảo vệ ngay lúc biên dịch.

---

## 2. Công nghệ & Triết lý Go Idiomatic

Phiên bản Go ưu tiên tối đa **thư viện chuẩn (stdlib)** và chỉ dùng 2 phụ thuộc trực tiếp trong [go.mod](file:///home/llong2195/Desktop/dev/auto-flow/go/go.mod) (`github.com/google/uuid` và `modernc.org/sqlite`):

- **HTTP Router & Server (`net/http` — Go 1.22+)**: Định tuyến method + path parameter (`GET /api/workflows/{id}`), CORS middleware, `http.MaxBytesReader`, và **SSE (`text/event-stream`)** qua `http.Flusher` mà không cần web framework ngoài.
- **Concurrency (`goroutines`, `channels`, `context.Context`, `select`)**: Single-owner event loop trong [engine.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/core/engine.go) chạy song song các nhánh DAG độc lập, fail-fast bằng child context, hủy ngang an toàn từ HTTP `POST /cancel`, và `eventHub` fan-out cho SSE.
- **SQLite Persistence (`database/sql` + `modernc.org/sqlite`)**: Driver SQLite thuần Go (**không cần CGO** khi build binary production), tự động gắn `PRAGMA foreign_keys = ON`, `busy_timeout(5000)`, `_txlock=immediate` trên DSN, `WAL` mode cho file DB, kết hợp `//go:embed migrations/*.sql` ([sqlite.go](file:///home/llong2195/Desktop/dev/auto-flow/go/internal/storage/sqlite.go)).
- **5 MVP Nodes**: Đầy đủ `manual_trigger`, `http_request` (hủy theo `context.Context`), `condition` (phân nhánh `true`/`false`), `delay` (`time.NewTimer` + `ctx.Done()`), và `log` (`log/slog`).

---

## 3. Cài đặt, Kiểm thử & Chạy

### Yêu cầu môi trường
- **Go toolchain** 1.22+ (đã phát triển & kiểm chứng trên `go1.27.4 linux/amd64`).
- **Node.js (LTS)** & `npm` (nếu chạy kèm giao diện React tại `frontend/`).

### 1. Kiểm thử toàn bộ workspace Go (kèm Race Detector)

```bash
cd go

# Kiểm tra format và phân tích tĩnh
gofmt -l .
go vet ./...

# Chạy toàn bộ 63 top-level tests trên 5 packages kèm Dynamic Race Detector
go test -race -count=1 ./...
```

### 2. Khởi động Backend Go (`cmd/server`)

[cmd/server/main.go](file:///home/llong2195/Desktop/dev/auto-flow/go/cmd/server/main.go) hỗ trợ các biến môi trường sau:
- `DATABASE_URL`: Đường dẫn SQLite (mặc định `autoflow-go.db`; hỗ trợ cả dạng `sqlite://autoflow.db?mode=rwc` hoặc `sqlite::memory:` tương thích với bản Rust).
- `AUTOFLOW_ADDR`: Địa chỉ bind HTTP server (mặc định `127.0.0.1:3000`).
- `LOG_LEVEL`: Mức log cho `log/slog` (`debug`, `info`, `warn`, `error`; mặc định `info`).

```bash
cd go

# Chạy trực tiếp (mặc định tạo autoflow-go.db và lắng nghe tại 127.0.0.1:3000)
go run ./cmd/server

# Hoặc build binary thuần Go (không cần CGO) rồi chạy
CGO_ENABLED=0 go build -o autoflow-server ./cmd/server
./autoflow-server
```

### 3. Kết nối với Frontend React (`frontend/`)

Vì Go server mặc định lắng nghe ở `127.0.0.1:3000` (khớp proxy `/api` trong [frontend/vite.config.ts](file:///home/llong2195/Desktop/dev/auto-flow/frontend/vite.config.ts)), bạn chỉ cần chạy Frontend như bình thường ở một terminal khác:

```bash
cd frontend
npm install
npm run dev
```

Mở trình duyệt tại `http://localhost:5173`.

---

## 4. Tài liệu học Go qua AutoFlow

- [GO-CONCEPTS.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/learning/GO-CONCEPTS.md) — Giải thích 12 khái niệm Go cốt lõi trong AutoFlow kèm liên kết source code thực tế và bảng đối chiếu trực tiếp với Rust.
- [GO-WALKTHROUGH.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/learning/GO-WALKTHROUGH.md) — Bản đồ đọc source code Go theo từng tầng kiến trúc (`core` $\to$ `nodes` $\to$ `storage` $\to$ `server`).
- Tài liệu gốc của dự án để đối chiếu:
  - [SYSTEM-DESIGN.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/architecture/SYSTEM-DESIGN.md)
  - [API-SPEC.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/architecture/API-SPEC.md)
  - [DATA-MODEL.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/architecture/DATA-MODEL.md)
  - [RUST-CONCEPTS.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/learning/RUST-CONCEPTS.md)
  - [CODE-WALKTHROUGH.md](file:///home/llong2195/Desktop/dev/auto-flow/docs/learning/CODE-WALKTHROUGH.md)
