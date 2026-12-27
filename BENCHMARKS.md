# OrbitFlow — Load test & chaos test (số đo thật)

Tài liệu này ghi kết quả đo Phase 2 chạy ngày **2026-12-27** bằng chính
công cụ trong repo (`cmd/loadtest`, `cmd/chaos`) qua REST API công khai —
tức là số liệu đã gồm auth, tenant scoping, JSON và audit log, không phải
SQL trần. Mọi con số dưới đây đều đo được; chỗ nào chưa đo thì ghi rõ
chưa đo.

## Môi trường đo (quan trọng: đây là VM chia sẻ, không phải máy thật)

- Máy ảo Muse: CPU chia sẻ khoảng **1,5 core** (`nproc` báo 4, host
  AMD EPYC 9D25), RAM 8 GB nhưng phần lớn đang bị tiến trình khác chiếm
  lúc đo. Client load test, API, scheduler, worker và PostgreSQL chạy
  **cùng một VM** nên tranh CPU với nhau.
- PostgreSQL **16.2 nhúng** (pgserver) qua Unix socket, không phải Docker
  và không qua TCP — socket nhanh hơn mạng thật, số liệu vì thế lạc quan
  hơn một chút so với deploy tách máy.
- Cấu hình khi đo: `SCHEDULER_INTERVAL_MS=250` (Docker Compose mặc định
  1000), `LEASE_SECONDS=6` (Compose mặc định 15), pool pgx tối đa
  10 connection/process. 2 scheduler (1 leader + 1 standby) trong mọi
  kịch bản.
- Percentile theo phương pháp nearest-rank. E2E latency = từ lúc client
  bắt đầu gửi trigger tới `finished_at` của run trong DB (cùng đồng hồ
  vì cùng máy). Tasks/s = tổng task kỳ vọng / (trigger đầu tiên → run
  cuối cùng finished).
- Trước khi đo có warmup 50 run echo (không tính vào kết quả).

## 1. Trigger throughput — workflow 1 task `echo`

3 worker × concurrency 4, client 32 luồng, 600 run/lần, chạy 2 lần:

| Lần | Trigger req/s | p50 | p95 | p99 | Tasks/s hoàn thành | E2E p50 | E2E p95 | E2E p99 |
|---|---|---|---|---|---|---|---|---|
| 1 | 699 | 23,9 ms | 93,9 ms | 99,0 ms | 488 | 495 ms | 696 ms | 773 ms |
| 2 | 784 | 21,6 ms | 90,6 ms | 96,0 ms | 487 | 538 ms | 739 ms | 819 ms |

Cả 1.200 run đều `succeeded`, 0 lỗi trigger, 0 run trùng, 0 run mất.
E2E p50 ~0,5 s không phải do một task chậm mà do xếp hàng: 600 run dồn
vào cùng lúc trong khi hệ thống xả ~488 task/s, run ở giữa hàng đợi chờ
khoảng nửa giây. Trigger p95 ~90 ms ở concurrency 32 trong lúc worker
đang bão hòa — pool API 10 connection và CPU chia sẻ là nút thắt; khi
worker chưa bão hòa (kịch bản scaling bên dưới, trigger chạy trước
workload delay) trigger p50 chỉ ~9 ms và đạt 1.500–3.100 req/s.

## 2. DAG fan-out/fan-in — 1 → 10 song song → 1

60 run, mỗi run 12 task (root echo → 10 branch `delay 50ms` → join echo),
3 worker × concurrency 4, client 16 luồng:

- Tổng 720 task, hoàn thành trong **3,58 s** → **201 task/s**.
- Trigger: 1.019 req/s, p50 13,1 ms, p99 30,2 ms, 0 lỗi.
- E2E mỗi run: p50 **3,31 s**, p99 3,53 s.

Diễn giải: 600 branch task × 50 ms trên 12 slot chạy song song cần tối
thiểu 2,5 s nếu xếp lịch hoàn hảo; cộng thời gian trigger, hai nhịp
promote của scheduler (tick 250 ms lượng tử hóa độ trễ chuyển tầng DAG)
và finalize run thì 3,58 s là hợp lý. Giảm `SCHEDULER_INTERVAL_MS` hoặc
dùng LISTEN/NOTIFY sẽ cắt phần độ trễ chuyển tầng này.

## 3. Worker scaling — cùng workload, 1 worker so với 3 worker

Concurrency mỗi worker giữ nguyên = 2, client 32 luồng:

| Workload | 1 worker (2 slot) | 3 worker (6 slot) | Speedup |
|---|---|---|---|
| 240 run `delay 100ms` (I/O-bound) | 12,68 s — 18,9 task/s | 4,35 s — 55,1 task/s | **2,91×** |
| 90 run `compute_hash` 150k vòng (CPU-bound) | 1,72 s — 52,4 task/s | 1,72 s — 52,5 task/s | **1,00×** |

- Delay: gần tuyến tính (lý thuyết 12,0 s → 4,0 s). Claim bằng
  `SKIP LOCKED` không thành nút thắt ở quy mô này.
- Hash: thêm worker không nhanh hơn chút nào vì CPU VM chia sẻ ~1,5 core
  đã bão hòa ngay từ 2 slot đầu tiên. Đây là giới hạn của máy đo, không
  phải của kiến trúc — nhưng cũng là bài học thật: scale worker chỉ có
  tác dụng khi còn CPU/máy để chạy. Muốn chứng minh scaling CPU-bound
  phải đo trên nhiều máy thật, phần đó **chưa đo**.

## 4. Tính đúng đắn dưới tải

- **Idempotency đồng thời**: 50 request trigger cùng một
  `Idempotency-Key` bắn cùng lúc (concurrency 50) → đúng **1 run** được
  tạo (1 response 201, 49 response 200 trả run cũ), 0 lỗi.
- **Không trùng complete**: sau toàn bộ kịch bản load, đếm trực tiếp
  trong DB: **2.631 task succeeded** của các workflow loadtest và đúng
  **2.631 dòng log hoàn thành**, 0 task ở trạng thái khác. Một task =
  đúng một lần ghi nhận kết quả, kể cả dưới tải.

## 5. Chaos: kill -9 worker giữa task

2 worker × concurrency 1, `LEASE_SECONDS=6`, task `delay 12s`. Chờ worker
A claim xong (attempt 1, fencing token 1) rồi `kill -9` đúng process A:

| Mốc | Thời gian từ lúc kill |
|---|---|
| Lease hết hạn, scheduler thu hồi task | **6,02 s** |
| Worker B chạy lại xong, run `succeeded` | **18,25 s** |

Attempt tăng 1 → 2, fencing token tăng 1 → 3 (thu hồi +1, claim lại +1),
đúng **1 lần** complete được ghi nhận, không mất task. 18,25 s ≈ 6 s chờ
lease + 12 s chạy lại toàn bộ task — hệ thống không checkpoint giữa
task, đó là đánh đổi đã biết. Lease ngắn hơn thì hồi phục nhanh hơn
nhưng dễ thu hồi nhầm worker đang sống mà chậm heartbeat.

## 6. Chaos: kill -9 scheduler leader

2 scheduler, tick 250 ms. Tạo schedule cron hiếm (`0 0 1 1 *`) rồi dời
`next_run_at` tới +10 s để mô phỏng một mốc đến hạn (tránh chờ ranh giới
phút), kill -9 leader:

- Standby giành leadership sau **0,15 s** (advisory lock của leader chết
  tự biến mất cùng connection; standby poll mỗi tick 250 ms).
- Mốc đến hạn bắn đúng **1 run** duy nhất — không double-fire.
  (Một lần chạy trước với cron `*/1 * * * *` cho ra 2 run vì mốc phút kế
  tiếp đến hạn hợp lệ trong cửa sổ quan sát; đó là lý do lần đo chính
  thức dùng cron hiếm để phân biệt double-fire thật.)

## Nút thắt rút ra từ số liệu

1. **Mỗi task tốn nhiều lần ghi DB**: claim, 2 dòng log, heartbeat cập
   nhật worker, complete, cộng transaction trigger + audit. ~488 task/s
   echo trên VM 1,5 core là trần của tổng thể này, chưa phải trần của
   riêng claim query. Tối ưu đầu tiên nếu cần: gộp/bỏ log bắt đầu task,
   giảm heartbeat ghi DB, tăng pool.
2. **Tick scheduler lượng tử hóa độ trễ DAG** (250 ms khi đo, 1 s mặc
   định Compose): run nhiều tầng trả giá theo số tầng. LISTEN/NOTIFY
   hoặc promote ngay khi task complete là hướng sửa.
3. **CPU là trần cứng cho task CPU-bound** trên máy đo; scaling worker
   chỉ thắng với task I/O-bound hoặc nhiều máy.
4. Chưa đo: nhiều tenant tranh nhau (fairness), PostgreSQL qua mạng/Docker,
   chạy dài hạn (soak), p99 dispatch tách riêng khỏi E2E, và bất cứ thứ
   gì trên phần cứng thật. Không dùng số ở đây làm cam kết capacity
   production.

## Cách chạy lại

Không Docker (cần PostgreSQL + Go):

```bash
export DATABASE_URL=postgres://orbitflow:orbitflow@localhost:5432/orbitflow?sslmode=disable
go run ./cmd/api & go run ./cmd/scheduler &
WORKER_NAME=worker-1 go run ./cmd/worker &
WORKER_NAME=worker-2 go run ./cmd/worker &
export ORBITFLOW_PASSWORD=<mật khẩu demo local trong README>
go run ./cmd/loadtest -scenario single -task echo -runs 600 -concurrency 32
go run ./cmd/loadtest -scenario fanout -task delay -delay-ms 50 -fanout 10 -runs 60
go run ./cmd/loadtest -scenario idem -runs 50 -concurrency 50
go run ./cmd/chaos -pid-map worker-1=<pid>,worker-2=<pid> -delay-ms 12000
```

Với Docker Compose trên Windows/mọi hệ điều hành (binary loadtest/chaos
đã nằm trong image backend):

```bash
docker compose up -d --build --scale worker=3
docker compose exec -e ORBITFLOW_PASSWORD=<mật khẩu demo> api \
  /app/loadtest -base http://localhost:8080 -scenario single -runs 600 -concurrency 32
# Chaos kill worker (cần bash + Go trên host để docker kill đúng container):
ORBITFLOW_PASSWORD=<mật khẩu demo> ./scripts/chaos-kill-worker.sh
```

Lưu ý khi so số: Compose mặc định `LEASE_SECONDS=15` và
`SCHEDULER_INTERVAL_MS=1000` nên chaos reclaim sẽ ~15 s thay vì 6 s, và
độ trễ chuyển tầng DAG lớn hơn; CPU máy thật cũng khác VM chia sẻ ở đây.
