# Kiến trúc OrbitFlow

Tài liệu này ghi lại thiết kế Phase 1, lý do chọn, và giới hạn thật. Nguyên tắc: **code thật chạy được quan trọng hơn số lượng service** — ba process Go dùng chung một module, PostgreSQL là nguồn sự thật duy nhất.

## Tổng quan thành phần

```
                ┌────────────┐   /api (REST + SSE)   ┌─────────────┐
  Trình duyệt ──│  frontend  │──────────────────────▶│     api     │
                │ React/nginx│                       │  Go :8080   │
                └────────────┘                       └──────┬──────┘
                                                            │
  ┌────────────┐   advisory lock (leader)    ┌─────────────▼─────────────┐
  │ scheduler  │────────────────────────────▶│        PostgreSQL         │
  │  (n replica)│  cron, promote, thu hồi lease│ workflows, runs, tasks,  │
  └────────────┘                              │ schedules, workers, audit │
  ┌────────────┐   SKIP LOCKED claim          └─────────────▲─────────────┘
  │   worker   │────────────────────────────────────────────┘
  │  (n replica)│  lease + heartbeat + fencing token
  └────────────┘
```

- **api**: REST API, auth JWT/API key, SSE cho UI, `/metrics` Prometheus, chạy migration + seed khi khởi động.
- **scheduler**: vòng lặp tick; chỉ replica giữ được advisory lock mới làm việc (leader), replica còn lại chờ và tự lên leader khi leader chết.
- **worker**: đăng ký vào bảng `workers`, heartbeat, claim task và chạy handler với concurrency cấu hình được. Thêm worker = thêm process, không đổi code.
- **frontend**: React SPA, gọi API tương đối `/api`, nginx proxy sang api (kèm tắt buffering cho SSE).

## Mô hình dữ liệu

| Bảng | Vai trò |
|---|---|
| `tenants`, `users` | Multi-tenant; mật khẩu bcrypt; mọi bản ghi nghiệp vụ mang `tenant_id` |
| `api_keys` | Lưu SHA-256 hash + prefix hiển thị, key gốc chỉ hiện một lần |
| `workflows` | Định nghĩa DAG dạng JSONB + `version` tăng khi sửa |
| `schedules` | Cron expr, `next_run_at`, `last_fired_at`, bật/tắt |
| `runs` | Một lần chạy workflow; unique `(tenant_id, idempotency_key)` và `(schedule_id, fire_time)` chống trùng |
| `tasks` | Một node trong một run: status, attempt, lease owner/expiry, fencing token, output/error |
| `task_logs` | Log theo task cho UI timeline |
| `workers` | Worker đăng ký + heartbeat + số task đang chạy |
| `audit_logs` | Ai làm gì, lúc nào (login, trigger, cancel, replay, API key...) |

Định nghĩa workflow lưu JSONB vì DAG là tài liệu có cấu trúc lồng nhau, đọc/ghi nguyên khối; trạng thái chạy (runs/tasks) tách bảng quan hệ vì cần claim/lock/truy vấn theo status — đúng chỗ nào cần tính chất nào thì dùng kiểu dữ liệu đó.

## Vòng đời trạng thái

Run: `pending → running → succeeded | failed | cancelled`

Task:

```
pending ──(mọi dependency succeeded)──▶ ready ──(worker claim)──▶ running
   │                                        ▲                        │
   │ dependency chết/hủy                    │ lease hết hạn          ├─▶ succeeded
   ▼                                        │ (fencing token +1)     ├─▶ retry_wait ─(đến giờ)─▶ ready
 skipped                                    └────────────────────────┤
                                                                     └─▶ dead_letter (hết attempt)
cancel run: pending/ready/retry_wait ─▶ cancelled        DLQ: replay ─▶ ready, discard ─▶ discarded
```

Scheduler chốt run khi mọi task ở trạng thái kết thúc: tất cả `succeeded` (hoặc `discarded`) thì run `succeeded`, còn `dead_letter`/`skipped` thì run `failed`.

## Ba cơ chế chống chạy trùng (trái tim của hệ thống)

### 1. Claim nguyên tử bằng SKIP LOCKED

Worker claim task bằng một câu UPDATE duy nhất, chọn task `ready`/`retry_wait` đã đến giờ, run chưa bị hủy, ưu tiên `priority` cao và chờ lâu nhất, khóa dòng bằng `FOR UPDATE SKIP LOCKED`. Hai worker không bao giờ claim trúng một task; worker không phải chờ nhau. Hàng đợi nằm trong PostgreSQL nên claim + đổi trạng thái là một transaction — không có cảnh "đã lấy khỏi queue nhưng chưa kịp ghi DB" như khi dùng broker riêng.

### 2. Lease + heartbeat + fencing token

Claim xong, task mang `lease_owner`, `lease_expires_at` và `fencing_token` tăng dần. Worker heartbeat gia hạn lease trong lúc chạy. Nếu worker chết hoặc treo quá lease, scheduler thu hồi task về `ready` và **tăng fencing token**. Khi worker cũ tỉnh dậy và cố ghi kết quả, điều kiện `WHERE fencing_token = ? AND lease_owner = ? AND status = 'running'` không khớp nữa nên ghi bị từ chối — đây là khác biệt giữa "lease" (chỉ là thỏa thuận thời gian) và "fencing" (chặn ghi thật). Hệ quả: task có thể chạy **at-least-once**, nhưng chỉ một kết quả được ghi nhận; handler cần idempotent ở phía hiệu ứng bên ngoài (ghi rõ trong INTERVIEW.md).

### 3. Idempotency ở cửa vào

- Trigger run: client gửi `Idempotency-Key`; unique index `(tenant_id, idempotency_key)` đảm bảo retry mạng không tạo run thứ hai, API trả lại run cũ.
- Cron: unique `(schedule_id, fire_time)`; scheduler replica nào bắn trước thắng, replica còn lại bị unique index chặn và bỏ qua. Kết hợp advisory-lock leader election thì gần như không bao giờ tranh nhau, unique index là lưới an toàn cuối.

## Scheduler leader election

Mỗi replica scheduler giữ một connection riêng và thử `pg_try_advisory_lock`. Chỉ leader tick: bắn schedule đến hạn, promote task đủ dependency, đánh dấu `skipped` khi dependency chết, thu hồi lease hết hạn, chốt run, đánh dấu worker offline. Leader chết → connection đóng → lock tự nhả → replica khác lên thay trong vòng một tick. Không cần etcd/ZooKeeper cho quy mô này; đánh đổi là leader election phụ thuộc PostgreSQL (vốn đã là điểm phụ thuộc trung tâm của Phase 1).

Cron parser tự viết (5 trường: phút giờ ngày tháng thứ; hỗ trợ `*`, `*/n`, `a-b`, `a,b`, `a-b/n`) và tính `next_run_at` theo phút. Nếu scheduler ngừng một thời gian rồi chạy lại (misfire), Phase 1 bắn một lần cho mốc đến hạn gần nhất rồi nhảy tới mốc tương lai kế tiếp — không bắn dồn mọi mốc đã lỡ. Đây là lựa chọn có chủ đích, ghi rõ để phỏng vấn hỏi thì trả lời được.

## Retry, backoff, DLQ

Task fail: nếu còn attempt, về `retry_wait` với `available_at = now + min(cap, base × 2^attempt) + jitter`. Jitter tránh thundering herd khi nhiều task cùng fail vì một dependency chung. Hết attempt → `dead_letter`: không tự chạy nữa, nằm ở trang Queues & DLQ để người vận hành xem lỗi, replay (reset attempt, run failed được đưa về running) hoặc discard. `flaky` và `always_fail` là handler demo cố ý để trình diễn hai đường này.

## Bảo mật

- **Tenant isolation phía server**: `tenant_id` lấy từ JWT/API key, không tin client gửi; mọi query nghiệp vụ đều scope theo tenant. Biết ID của tenant khác cũng không đọc/sửa được.
- **API key**: chỉ lưu hash, so khớp bằng hash của key trình diện; key gốc hiện đúng một lần khi tạo.
- **SSRF guard cho `http_probe`**: chỉ `http/https`, resolve DNS và chặn mọi IP private/loopback/link-local/metadata (169.254.169.254), kiểm tra cả redirect, timeout ngắn, giới hạn kích thước body. Không có handler chạy shell — bề mặt tấn công cố ý giữ nhỏ.
- **JWT HS256** với secret từ biến môi trường; giá trị mặc định trong compose chỉ cho demo local.
- Audit log cho hành động nhạy cảm.

Giới hạn đã biết: chưa có refresh token/rotation, chưa rate-limit theo tenant ở API (Phase 2), SSE dùng token qua query string (đánh đổi thực dụng cho EventSource, chỉ nên dùng sau HTTPS).

## Vì sao chưa Kafka/Redis?

GearForge Microservices đã chứng minh Saga/Outbox/Kafka. OrbitFlow cố ý chọn hướng khác để kể câu chuyện khác: **PostgreSQL làm hàng đợi** cho tính nhất quán transaction giữa claim và trạng thái, vận hành đơn giản, đo thật đạt ~488 task echo/giây với 3 worker trên VM chia sẻ ~1,5 core (BENCHMARKS.md), trần hiện tại là số lần ghi DB mỗi task chứ chưa phải claim query. Kafka hợp khi cần event stream cho nhiều consumer độc lập và throughput rất cao; Redis hợp cho queue nhẹ nhưng mất tính transaction với DB chính. Phase 2 sẽ thêm Kafka cho event/audit stream (không thay hàng đợi), OpenTelemetry tracing, và fairness theo tenant. Nói "chưa dùng" rõ ràng tốt hơn gắn logo công nghệ không chạy thật.

## Đường scale tiếp theo

1. Thêm worker replica (đã hỗ trợ) và tách hàng đợi theo priority/tenant để chống noisy neighbor.
2. Partition bảng `tasks`/`task_logs` theo thời gian, chính sách lưu trữ log; index một phần cho task `ready`.
3. ~~Load test + chaos kill worker/scheduler~~ đã làm (cmd/loadtest, cmd/chaos, BENCHMARKS.md); tiếp theo là soak test và đo trên phần cứng thật trước khi tối ưu sâu.
4. Webhook thật ký HMAC, workflow versioning + rollback, gRPC nếu tách service, Kubernetes + HPA theo độ sâu hàng đợi.
