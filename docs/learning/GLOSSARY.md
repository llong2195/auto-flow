# GLOSSARY.md — Từ điển thuật ngữ kỹ thuật AutoFlow (Anh – Việt)

Tài liệu tra cứu nhanh các thuật ngữ tiếng Anh xuất hiện xuyên suốt tài liệu thiết kế và source code AutoFlow.

---

## A. Rust & Lập trình hệ thống

| Thuật ngữ | Giải thích ngắn gọn |
| :--- | :--- |
| **Ownership** | Quy tắc mỗi giá trị trong Rust chỉ có một biến làm chủ sở hữu tại một thời điểm; hết scope giá trị tự động được giải phóng. |
| **Borrowing** | Cơ chế mượn tạm quyền truy cập dữ liệu qua tham chiếu đọc (`&T`) hoặc tham chiếu ghi (`&mut T`) mà không chuyển quyền sở hữu. |
| **Lifetime** | Phạm vi thời gian mà một tham chiếu (`&'a T`) còn hợp lệ, được trình biên dịch kiểm tra để chống trỏ tới vùng nhớ đã giải phóng. |
| **Trait** | Hợp đồng định nghĩa các phương thức mà một kiểu dữ liệu có thể triển khai (tương tự interface). |
| **Trait Object (`dyn Trait`)** | Con trỏ tới một giá trị bất kỳ triển khai `Trait`, gọi phương thức thông qua bảng hàm ảo (*vtable*) lúc chạy (*dynamic dispatch*). |
| **Monomorphization** | Quá trình trình biên dịch sinh bản sao code riêng cho từng kiểu cụ thể khi dùng Generics (*static dispatch*). |
| **Smart Pointer** | Cấu trúc dữ liệu hoạt động như con trỏ nhưng có thêm metadata/quyền quản lý bộ nhớ, ví dụ `Box<T>`, `Arc<T>`. |
| **`Arc<T>`** | *Atomically Reference Counted* — con trỏ thông minh cho phép nhiều luồng/task cùng sở hữu một dữ liệu bất biến an toàn. |
| **`Mutex<T>` / `RwLock<T>`** | Cơ chế khóa đồng bộ hóa để sửa đổi dữ liệu được chia sẻ giữa nhiều task mà không gây *data race*. |
| **`Result<T, E>` / `Option<T>`** | Hai enum chuẩn của Rust để biểu diễn kết quả có thể lỗi (`Ok`/`Err`) hoặc giá trị có thể vắng mặt (`Some`/`None`). |
| **`thiserror` / `anyhow`** | Hai crate phổ biến cho xử lý lỗi: `thiserror` tạo enum lỗi tường minh cho library; `anyhow` gói lỗi linh hoạt cho tầng ứng dụng. |
| **Crate** | Đơn vị biên dịch độc lập trong Rust (một thư viện `lib` hoặc một chương trình thực thi `bin`). |
| **Cargo Workspace** | Cơ chế gom nhiều crate liên quan vào chung một repository, dùng chung `Cargo.lock` và thư mục build `target/`. |
| **Rust Idiomatic** | Cách viết code tự nhiên, tận dụng đúng thế mạnh và quy ước chuẩn của cộng đồng Rust (ví dụ pattern matching, `?`, iterator, type safety). |

---

## B. Async & Concurrency (Tokio)

| Thuật ngữ | Giải thích ngắn gọn |
| :--- | :--- |
| **Future** | Giá trị đại diện cho một phép tính bất đồng bộ sẽ hoàn thành trong tương lai khi được runtime poll. |
| **Async Runtime (Tokio)** | Môi trường thực thi các `Future`, điều phối tác vụ trên các OS thread và xử lý I/O không chặn (*non-blocking I/O*). |
| **`tokio::spawn`** | Đưa một async task độc lập lên Tokio runtime để chạy đồng thời ở nền. |
| **`JoinSet`** | Tập hợp quản lý nhiều async task được spawn động và thu nhận kết quả ngay khi từng task hoàn tất. |
| **`tokio::select!`** | Macro chờ đồng thời nhiều nhánh `Future` và thực thi nhánh nào hoàn thành trước tiên. |
| **Channel (`mpsc`, `broadcast`)** | Kênh truyền thông điệp an toàn giữa các task: `mpsc` (nhiều gửi – 1 nhận), `broadcast` (nhiều gửi – nhiều nhận). |
| **`CancellationToken`** | Đối tượng tín hiệu (từ `tokio-util`) cho phép báo hủy một cách có kiểm soát tới một hoặc nhiều task đang chạy. |

---

## C. Workflow Automation, DAG & Kiến trúc

| Thuật ngữ | Giải thích ngắn gọn |
| :--- | :--- |
| **Workflow** | Quy trình tự động hóa gồm tập các bước (Node) và đường nối luồng xử lý (Edge). |
| **DAG (Directed Acyclic Graph)** | Đồ thị có hướng không chu trình — đảm bảo luồng chạy luôn đi xuôi, không lặp vô tận. |
| **Node** | Một bước xử lý đơn lẻ trong Workflow (ví dụ: `manual_trigger`, `http_request`, `condition`, `delay`, `log`). |
| **Edge** | Đường nối có hướng từ cổng xuất (`source_handle`) của một Node tới cổng nhận (`target_handle`) của Node khác. |
| **Topological Ordering** | Thứ tự sắp xếp các đỉnh của DAG sao cho với mọi cạnh $u \to v$, đỉnh $u$ luôn đứng trước đỉnh $v$. |
| **Kahn's Algorithm** | Thuật toán duyệt DAG dựa trên bậc vào (*in-degree*), vừa dùng để phát hiện chu trình vừa dùng để lập lịch chạy các Node sẵn sàng. |
| **Node Registry** | Bảng đăng ký trung tâm lưu trữ ánh xạ từ `node_type` tới `NodeExecutor` tương ứng. |
| **Execution** | Một phiên thực thi cụ thể của một Workflow tại một thời điểm. |
| **Execution Context** | Ngữ cảnh truyền cho Node khi chạy (chứa `execution_id`, `node_id`, `config`, `cancel_token`). |
| **State Machine** | Mô hình máy trạng thái hữu hạn quy định các trạng thái hợp lệ và luật chuyển trạng thái của Execution/Node. |
| **Fail-Fast** | Chiến lược dừng ngay toàn bộ phiên chạy khi có một Node gặp lỗi để tránh chạy tiếp vô ích. |
| **Modular Monolith** | Kiến trúc chạy trong một tiến trình duy nhất nhưng mã nguồn được tách thành các module/crate độc lập có ranh giới rõ ràng. |
| **Dependency Inversion** | Nguyên lý đảo ngược phụ thuộc: tầng lõi (`autoflow-core`) định nghĩa trait giao tiếp, các tầng chi tiết (`autoflow-nodes`) triển khai trait đó. |

---

## D. Database & API

| Thuật ngữ | Giải thích ngắn gọn |
| :--- | :--- |
| **SQLx** | Thư viện truy cập SQL bất đồng bộ cho Rust hỗ trợ kiểm tra truy vấn và chạy migrations. |
| **Migration** | Tập lệnh SQL đánh số tuần tự dùng để tạo và nâng cấp cấu trúc bảng cơ sở dữ liệu một cách có kiểm soát. |
| **REST API** | Giao thức giao tiếp qua HTTP dùng tài nguyên (Workflow, Execution) và các phương thức chuẩn (`GET`, `POST`, `PUT`, `DELETE`). |
| **SSE (Server-Sent Events)** | Chuẩn truyền dữ liệu thời gian thực một chiều từ Server xuống trình duyệt qua kết nối HTTP mở liên tục (`text/event-stream`). |
| **DTO (Data Transfer Object)** | Struct đại diện riêng cho dữ liệu vào/ra của HTTP API, tách khỏi chi tiết nội bộ của Database hay Domain. |
| **ADR (Architecture Decision Record)** | Tài liệu ngắn ghi lại bối cảnh, các lựa chọn và lý do của một quyết định kiến trúc quan trọng. |
