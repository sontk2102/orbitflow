# Kể OrbitFlow khi phỏng vấn

Mục tiêu: biến dự án thành câu chuyện kỹ thuật có chiều sâu, trung thực về giới hạn. Đừng bịa số liệu — số dưới đây đã đo thật ở Phase 2 (`BENCHMARKS.md`), luôn kèm caveat môi trường VM chia sẻ ~1,5 core + PostgreSQL nhúng qua socket.

## Pitch 30 giây

"OrbitFlow là workflow engine phân tán em viết bằng Go và PostgreSQL, kiểu Temporal/Celery rút gọn. User định nghĩa workflow DAG, chạy ngay hoặc theo cron; scheduler có leader election promote task khi đủ dependency; worker claim task bằng SKIP LOCKED kèm lease, heartbeat và fencing token nên worker chết giữa chừng hệ thống tự hồi phục mà worker cũ không ghi đè được kết quả. Task lỗi retry exponential backoff có jitter, hỏng hẳn vào DLQ để replay. Có dashboard React xem DAG chạy realtime, multi-tenant, API key và audit log."

## Pitch 2 phút (theo mạch vấn đề → thiết kế → đánh đổi)

1. **Vấn đề**: mọi hệ thống đều có job nền — ETL, báo cáo, gửi thông báo, đồng bộ dữ liệu. Viết cron + script rời rạc thì không ai biết job nào đang chạy, lỗi ở đâu, chạy trùng hay mất job khi máy chết.
2. **Thiết kế**: ba process Go dùng chung module — api, scheduler, worker — PostgreSQL là nguồn sự thật. Workflow là DAG JSONB có validate cycle; run/task là bảng quan hệ để claim bằng `FOR UPDATE SKIP LOCKED` trong cùng transaction với đổi trạng thái.
3. **Độ tin cậy**: ba lớp chống trùng — idempotency key ở trigger, unique `(schedule, fire_time)` cho cron, lease + fencing token cho worker. Retry backoff + jitter, DLQ + replay. Scheduler leader election bằng advisory lock, leader chết replica khác tự lên.
4. **Vận hành**: dashboard DAG realtime qua SSE, worker heartbeat, queue/DLQ, audit log, Prometheus `/metrics`.
5. **Đánh đổi có chủ đích**: chưa Kafka/Redis vì hàng đợi trong Postgres cho tính transaction và vận hành đơn giản ở quy mô này; Kafka để dành cho event stream sau. Em thà nói rõ chưa làm gì còn hơn gắn công nghệ không chạy thật.
6. **Số đo thật**: trên VM chia sẻ ~1,5 core, 3 worker xả ~488 task echo/giây, trigger 699–784 req/s (p99 ~96–99 ms); scale delay workload 1→3 worker nhanh 2,91×, còn hash CPU-bound không nhanh hơn vì CPU máy đo đã bão hòa. Kill -9 worker giữa task: lease thu hồi sau 6,0 s, worker khác hoàn thành đúng một lần, fencing token tăng 1→3.

## Câu hỏi đào sâu và hướng trả lời

**Worker chết giữa task thì sao?**
Lease hết hạn, scheduler thu hồi task về ready và tăng fencing token. Worker khác claim chạy lại. Nếu worker cũ chỉ treo chứ chưa chết rồi tỉnh dậy ghi kết quả, fencing token không khớp nên ghi bị từ chối. Nhấn mạnh: lease chỉ là thỏa thuận thời gian, fencing mới là cơ chế chặn ghi.

**Vậy là exactly-once?**
Không — và không hệ thống nào hứa exactly-once cho hiệu ứng bên ngoài được. OrbitFlow đảm bảo at-least-once execution + đúng một kết quả được ghi nhận. Handler có hiệu ứng ngoài (gọi API, gửi mail) phải idempotent phía nhận, ví dụ gửi kèm idempotency key suy từ task ID. Trả lời thẳng câu này thường ăn điểm hơn hứa exactly-once.

**Hai scheduler cùng bắn một lịch cron?**
Leader election advisory lock giảm tranh chấp gần như bằng không, nhưng lưới an toàn thật là unique index `(schedule_id, fire_time)`: replica thua bị chặn ở DB và bỏ qua. Thiết kế đúng là không dựa vào một cơ chế duy nhất.

**Client trigger run rồi timeout, retry thì tạo hai run?**
`Idempotency-Key` + unique `(tenant_id, idempotency_key)`: lần retry trả lại run cũ. Kể thêm: key do client sinh theo ý định nghiệp vụ, không phải theo request.

**Poison task fail mãi thì sao?**
Backoff mũ + jitter giãn nhịp, hết max attempts vào DLQ, downstream bị skipped, run failed. Người vận hành xem lỗi trên UI rồi replay sau khi sửa nguyên nhân, hoặc discard. Jitter để tránh nhiều task cùng retry dồn một thời điểm khi dependency chung hồi phục.

**Một tenant spam job chiếm hết worker?**
Hiện tại có priority toàn cục nhưng chưa fairness theo tenant — nói thật. Hướng xử lý Phase 2: quota concurrency theo tenant khi claim, hoặc hàng đợi riêng + weighted fair queuing; claim query thêm điều kiện đếm task đang chạy của tenant. Biết giới hạn và đường sửa quan trọng hơn giả vờ đã xong.

**Sao không dùng Kafka làm hàng đợi?**
Claim task cần transaction với trạng thái trong DB; tách broker tạo bài toán dual-write (đã xử lý bằng Outbox ở GearForge Microservices). Postgres SKIP LOCKED đủ cho quy mô mục tiêu, vận hành một hệ thống thay vì hai. Kafka sẽ vào Phase 2 cho event/audit stream nhiều consumer. Liên hệ được sang dự án cũ là điểm cộng lớn.

**Cron bị lỡ khi scheduler down 1 tiếng?**
Misfire policy Phase 1: bắn một lần cho mốc gần nhất rồi nhảy tới mốc tương lai, không bắn dồn 60 lần. Nếu nghiệp vụ cần bắt kịp từng mốc (ví dụ xuất hóa đơn theo giờ) thì policy phải khác — nêu được là policy phụ thuộc nghiệp vụ.

**Multi-tenant cách ly thế nào?**
Tenant lấy từ token phía server, mọi query scope `tenant_id`, test bằng cách dùng token tenant A gọi ID của tenant B phải nhận 404. API key lưu hash, audit log mọi hành động nhạy cảm.

**http_probe có bị SSRF không?**
Có guard: chỉ http/https, resolve DNS chặn IP private/loopback/link-local/metadata, kiểm tra redirect, timeout và giới hạn body. Nêu thêm giới hạn: DNS rebinding TOCTOU vẫn là rủi ro còn lại nếu không pin IP khi kết nối — biết tên rủi ro là đủ sâu cho Phase 1.

**Scale lên 10x thì nghẽn ở đâu trước?**
Bảng tasks và claim query, nhưng số đo Phase 2 cho thấy trần hiện tại là tổng số lần ghi DB mỗi task (claim, log, heartbeat, complete) trên CPU chia sẻ: ~488 task echo/s với 3 worker. Tối ưu đầu tiên là giảm ghi phụ (log/heartbeat), sau đó index một phần cho task ready, partition theo thời gian, tách log. Scale delay 1→3 worker đạt 2,91× nên claim SKIP LOCKED chưa phải nút thắt ở quy mô này; hash CPU-bound thì 1,00× vì hết CPU — phân biệt được hai loại bottleneck này bằng số đo là điểm chính.

## Kịch bản demo 5 phút

1. Mở dashboard Overview: chỉ throughput, queue, worker online.
2. Trigger workflow ETL: sang Runs xem DAG chuyển màu realtime, mở timeline/log một task.
3. Trigger workflow demo retry/DLQ: `flaky` fail rồi tự thành công; `always_fail` rơi vào DLQ; replay từ trang Queues & DLQ.
4. Mở terminal `docker compose up -d --scale worker=3`, trang Workers thấy worker mới; chạy `scripts/chaos-kill-worker.sh` (hoặc kill một worker giữa task delay), chỉ lease hết hạn và task được worker khác nhận lại — bản đo thật: thu hồi 6,0 s với lease 6 s, fencing tăng, đúng một lần complete.
5. Đặt cron `*/1 * * * *` cho một workflow, chờ run tự sinh; tắt schedule.
6. Settings: tạo API key, gọi thử bằng curl; xem audit log ghi lại các hành động vừa làm.

## Bullet CV (số thật từ BENCHMARKS.md, kèm caveat môi trường)

- Xây dựng workflow engine phân tán bằng Go/PostgreSQL: DAG scheduling, cron, leader election bằng advisory lock, worker claim bằng SKIP LOCKED với lease/heartbeat/fencing token, retry backoff + jitter và DLQ replay.
- Thiết kế chống chạy trùng ba lớp (idempotency key, unique schedule fire-time, fencing) đảm bảo at-least-once execution và đúng một kết quả ghi nhận khi worker crash.
- Dashboard vận hành React/TypeScript realtime (SSE) hiển thị DAG, queue, worker health; multi-tenant auth JWT/API key, audit log, Prometheus metrics.
- Đo tải thật bằng harness tự viết qua REST API: ~488 task/giây và trigger 699–784 req/s (p99 96–99 ms) với 3 worker trên VM chia sẻ ~1,5 core; scale I/O-bound 1→3 worker đạt 2,91×, phân tích bottleneck CPU-bound bằng số liệu.
- Chaos test kill -9 worker/scheduler: lease thu hồi 6,0 s, fencing chặn ghi trùng, standby scheduler giành leadership 0,15 s và cron bắn đúng một lần.

## Giới hạn thật (nói trước khi bị hỏi)

- Chưa Kafka/Redis/OpenTelemetry/gRPC/Kubernetes — Phase 2, có lý do thiết kế chứ không phải quên.
- Chưa fairness/rate-limit theo tenant; priority mới ở mức toàn cục.
- Webhook mới là mock; chưa ký HMAC/gửi thật.
- Đã load/chaos test nhưng trên VM chia sẻ + PostgreSQL nhúng qua socket, burst ngắn, một tenant; chưa soak test, chưa đo phần cứng thật/nhiều máy, chưa tách p99 dispatch khỏi E2E — không dùng số này làm cam kết capacity.
- JWT chưa refresh/rotation; SSE truyền token qua query string, cần HTTPS khi deploy thật.
- Một PostgreSQL là điểm phụ thuộc trung tâm; HA cho DB nằm ngoài phạm vi Phase 1.
