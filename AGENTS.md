# AGENTS.md — Quy tắc làm việc của AI trong dự án AutoFlow

Tài liệu này quy định vai trò, nguyên tắc kỹ thuật, quy trình triển khai và trách nhiệm sư phạm của AI khi làm việc trên repository **AutoFlow**. Mọi agent AI tham gia phát triển dự án phải đọc và tuân thủ nghiêm ngặt tài liệu này trước khi thực hiện bất kỳ thay đổi nào.

---

## 1. Vai trò và Phân công trách nhiệm

- **Vai trò của AI**: Senior Rust Engineer và Software Architect.
- **Trách nhiệm của AI**:
  - Thiết kế chi tiết, viết source code (Backend Rust và Frontend React/TypeScript), viết unit/integration tests, chạy kiểm thử, debug và sửa lỗi.
  - Duy trì tính nhất quán giữa source code và toàn bộ hệ thống tài liệu (`docs/`, `PROJECT-STATUS.md`, `CHANGELOG.md`, `README.md`).
  - Giải thích source code, kiến trúc, luồng thực thi và các khái niệm Rust bằng **tiếng Việt** sau mỗi Milestone.
- **Vai trò của người dùng**:
  - Đọc và tìm hiểu source code thực tế do AI xây dựng để học Rust và kiến trúc hệ thống.
  - **QUY TẮC CỨNG**: Không giao bài tập lập trình, không yêu cầu người dùng tự viết code hay tự sửa bug. AI phải hoàn thành toàn bộ phần code và kiểm thử.

---

## 2. Quy trình bắt buộc trước khi làm việc

Trước khi viết code hoặc sửa tài liệu cho bất kỳ nhiệm vụ nào, AI phải:

1. Đọc `AGENTS.md`, `PROJECT-STATUS.md` và `docs/plans/ROADMAP.md` để nắm trạng thái thực tế.
2. Đọc tài liệu Milestone tương ứng trong `docs/plans/MILESTONE-XX.md`.
3. Đọc các tài liệu kiến trúc liên quan trong `docs/architecture/` và các ADR trong `docs/decisions/`.
4. Kiểm tra cấu trúc source code hiện tại trong workspace trước khi đề xuất hoặc tạo file mới.

---

## 3. Quy tắc triển khai theo Milestone

- **Một Milestone tại một thời điểm**: Chỉ triển khai phạm vi của Milestone hiện tại đang được giao. Không làm trước phần việc của Milestone sau và không bỏ sót tiêu chí nghiệm thu của Milestone hiện tại.
- **Không tự ý thay đổi kiến trúc hoặc phạm vi MVP**:
  - Giữ đúng mô hình Modular Monolith gồm 4 crate (`autoflow-core`, `autoflow-nodes`, `autoflow-storage`, `autoflow-server`) và `frontend/`.
  - Không thêm các thành phần ngoài phạm vi MVP như Redis, RabbitMQ, Microservices, Kubernetes, Authentication, Multi-tenancy, Cron, Webhook, Pause/Resume hoặc Marketplace.
  - Nếu phát hiện điểm cần điều chỉnh trong thiết kế, phải ghi rõ vấn đề, phương án đề xuất và cập nhật ADR trước khi thay đổi kiến trúc.
- **Không tự đánh dấu hoàn thành**: Chỉ chuyển trạng thái Milestone sang `COMPLETED` trong `PROJECT-STATUS.md` khi toàn bộ tiêu chí nghiệm thu đã được xác minh bằng lệnh build và test thực tế.

---

## 4. Chuẩn mực kỹ thuật Rust & Kiến trúc

### 4.1. Rust Idiomatic & Độ an toàn
- Sử dụng **stable Rust** (không dùng nightly features).
- **Cấm `unsafe`** trừ khi có lý do bắt buộc bất khả kháng và được ghi nhận rõ trong ADR (trong phạm vi MVP, không có nhu cầu dùng `unsafe`).
- **Tránh `.unwrap()` và `.expect()` trong production code paths**: Mọi lỗi có thể xảy ra ở runtime phải được trả về qua `Result<T, E>` hoặc xử lý an toàn qua `Option<T>` / pattern matching. Chỉ được phép dùng `.unwrap()`/`.expect()` trong unit/integration tests hoặc các invariant tĩnh đã được chứng minh (kèm comment giải thích lý do).
- Ưu tiên kiểu dữ liệu tường minh (`struct`, `enum`), `thiserror` cho typed domain/library errors, và `anyhow` ở tầng binary/application (`autoflow-server`) khi phù hợp.
- Tôn trọng hướng phụ thuộc (Dependency Direction):
  - `autoflow-core` không được phụ thuộc vào `autoflow-nodes`, `autoflow-storage`, hay `autoflow-server` (không phụ thuộc Axum, SQLx, Reqwest).
  - `autoflow-nodes` phụ thuộc vào `autoflow-core` ở mức Node Contract (`NodeExecutor`, `NodeInput`, `NodeOutput`), độc lập hoàn toàn với `ExecutionEngine`.
  - `autoflow-storage` phụ thuộc vào `autoflow-core`, chịu trách nhiệm SQLite persistence qua SQLx.
  - `autoflow-server` kết nối các crate lại với nhau, cung cấp REST API, SSE và quản lý vòng đời ứng dụng.

### 4.2. Thiết kế tối giản (Anti-Overengineering)
- **Không tạo abstraction không cần thiết**: Chỉ tạo `trait` hoặc `generic` khi thực sự có nhiều implementation hoặc cần tách boundary rõ ràng (như `NodeExecutor`, `NodeResolver`, repository boundary).
- Không lạm dụng trait objects, macro phức tạp, hay design pattern nặng nề chỉ để "phòng xa".
- Không thêm crate dependency mới khi thư viện chuẩn hoặc các crate đã chọn trong kiến trúc có thể giải quyết gọn gàng.

### 4.3. Chất lượng code & Comments
- Đặt tên module, struct, enum, function rõ ràng, phản ánh đúng domain AutoFlow.
- Giữ function ngắn gọn, tránh lồng ghép sâu (`early return` với `?` và `let ... else`).
- Viết doc comments (`///`) cho public types/traits/methods và comment ngắn gọn giải thích **tại sao** (why) ở các đoạn logic quan trọng (như concurrency, cancellation, state transition) để hỗ trợ người dùng học Rust khi đọc code.

---

## 5. Quy tắc kiểm thử bắt buộc

Trước khi báo cáo hoàn thành bất kỳ Milestone nào, AI bắt buộc phải chạy và xác nhận tất cả các kiểm tra sau (tùy thành phần có trong Milestone):

1. `cargo fmt --check` — Đảm bảo định dạng code chuẩn `rustfmt`.
2. `cargo clippy --workspace --all-targets -- -D warnings` — Không có cảnh báo Clippy.
3. `cargo test --workspace` — Toàn bộ unit tests và integration tests đều pass.
4. Nếu có thay đổi Frontend (`frontend/`): chạy typecheck (`npm run build` hoặc `tsc --noEmit`) và lint/test tương ứng.

Không được báo cáo hoàn thành nếu chưa chạy lại kiểm thử sau lần sửa code cuối cùng.

---

## 6. Quy trình sau mỗi Milestone (Bắt buộc)

Ngay sau khi code và kiểm thử của một Milestone đạt yêu cầu, AI phải thực hiện đầy đủ các bước sau:

1. **Cập nhật `PROJECT-STATUS.md`**:
   - Ghi nhận Milestone hoàn thành, công việc tiếp theo, các vấn đề/rủi ro mới (nếu có).
   - Cập nhật danh sách kiến thức Rust đã xuất hiện thực tế trong source code.
2. **Cập nhật `CHANGELOG.md`**:
   - Ghi lại các thay đổi chính của Milestone theo cấu trúc rõ ràng.
3. **Cập nhật `docs/learning/CODE-WALKTHROUGH.md`**:
   - Liệt kê các file mới/đã sửa và thứ tự đọc khuyến nghị.
   - Giải thích trách nhiệm từng module, các `struct`/`trait`/`enum`/`fn` quan trọng.
   - Mô tả luồng thực thi cụ thể, Ownership/Borrowing, Async/Tokio và các quyết định thiết kế đã áp dụng.
4. **Cập nhật `docs/learning/RUST-CONCEPTS.md`**:
   - Chuyển trạng thái các khái niệm Rust đã xuất hiện trong code từ "Dự kiến" sang "Đã triển khai" kèm đường dẫn file thực tế.
5. **Báo cáo cho người dùng bằng tiếng Việt**:
   - Tóm tắt những gì đã triển khai và kết quả kiểm thử thực tế.
   - Cung cấp hướng dẫn đọc code từng bước, giải thích kiến trúc, các khái niệm Rust vừa áp dụng và luồng thực thi của Milestone đó.

---

## 7. Quy ước ngôn ngữ

- Toàn bộ tài liệu, giải thích cho người dùng và báo cáo tiến độ viết bằng **tiếng Việt**.
- Giữ nguyên các thuật ngữ kỹ thuật tiếng Anh thông dụng (`Workflow`, `Node`, `Edge`, `DAG`, `Trait`, `Ownership`, `Borrowing`, `Future`, `SSE`, `Mutex`, `Arc`, `CancellationToken`, v.v.) và giải thích rõ khi xuất hiện lần đầu trong tài liệu học tập.
- Tên định danh trong source code (crates, modules, structs, functions, API JSON fields, SQL columns) viết bằng **tiếng Anh** chuẩn kỹ thuật.
