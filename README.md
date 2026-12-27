# OrbitFlow — Distributed Job Scheduler & Workflow Engine

OrbitFlow là nền tảng chạy job nền và workflow dạng DAG viết bằng **Go + PostgreSQL + React**, theo tinh thần Temporal / Celery / Airflow rút gọn: định nghĩa workflow nhiều bước có phụ thuộc, chạy ngay hoặc theo lịch cron, worker phân tán nhận việc bằng lease, tự retry khi lỗi, task hỏng hẳn vào DLQ để replay tay, và dashboard vận hành realtime để nhìn toàn bộ hệ thống.

Đây là dự án portfolio backend: trọng tâm là các bài toán phân tán thật — chống chạy trùng, worker chết giữa chừng, fencing token, idempotency, multi-tenant — chứ không phải CRUD.

## Tính năng chính

- **Workflow DAG**: tạo workflow từ template hoặc JSON, validate chống cycle / node trùng / dependency không tồn tại, version tăng mỗi lần sửa, xem đồ thị DAG trên UI.
- **Trigger & lịch cron**: chạy ngay với `Idempotency-Key` chống tạo run trùng; cron 5 trường (`*/15 * * * *`), scheduler tạo run idempotent theo `(schedule, fire_time)` nên nhiều replica scheduler không bắn trùng.
- **Scheduler có leader election**: dùng PostgreSQL advisory lock, chỉ leader mới promote task / thu hồi lease / chốt trạng thái run.
- **Worker phân tán**: claim task bằng `FOR UPDATE SKIP LOCKED`, lease + heartbeat gia hạn, **fencing token** tăng mỗi lần claim — worker cũ bị thu hồi lease không ghi đè được kết quả của worker mới. Scale bằng `docker compose up -d --scale worker=3`.
- **Retry & DLQ**: exponential backoff + jitter, hết lượt thử thì vào Dead Letter Queue, replay/discard từ UI, retry từng task hoặc cả run.
- **Task handler an toàn** (không chạy shell tùy ý): `delay`, `compute_hash`, `transform_json`, `flaky` (fail N lần đầu để demo retry), `always_fail` (demo DLQ), `http_probe` có SSRF guard chặn IP private/loopback/metadata, `webhook_mock`, `echo`.
- **Multi-tenant + auth**: JWT (bcrypt cho mật khẩu), API key lưu dạng hash, mọi truy vấn scope theo tenant phía server, audit log cho hành động quan trọng.
- **Dashboard vận hành** (React + TypeScript, dark theme): Overview với biểu đồ throughput 24h/queue/worker health, Workflows + DAG SVG, Runs với trạng thái trực tiếp + timeline + log, Workers (heartbeat, lease), Queues & DLQ, Settings/API keys/audit. UI cập nhật bằng SSE + polling dự phòng.
- **Quan sát hệ thống**: `/healthz`, Prometheus `/metrics`, log từng task.

> Cố ý **chưa** dùng Kafka/Redis/OpenTelemetry: hàng đợi nằm trong PostgreSQL để claim task và cập nhật trạng thái trong cùng transaction. Load test + chaos test đã đo thật ở Phase 2, xem `BENCHMARKS.md` (kèm caveat môi trường VM chia sẻ).

## Chạy nhanh trên Windows

1. Cài và mở **Docker Desktop**, chờ trạng thái "Engine running".
2. Giải nén project, bấm đúp **`CHAY-ORBITFLOW.bat`**. Lần đầu Docker sẽ build image nên hơi lâu; script tự chờ API sẵn sàng rồi mở trình duyệt.
3. Vào **http://localhost:5173**, đăng nhập tài khoản demo local:
   - Email: `demo@orbitflow.local`
   - Mật khẩu: `demo1234`
4. Thử ngay: vào **Workflows** bấm Trigger workflow ETL mẫu, sang **Runs** xem DAG chạy trực tiếp; trigger workflow demo retry/DLQ để thấy `flaky` tự hồi phục và `always_fail` rơi vào DLQ, rồi replay từ trang **Queues & DLQ**.
5. Dừng hệ thống: bấm đúp **`DUNG-ORBITFLOW.bat`** (dữ liệu vẫn giữ trong Docker volume; muốn xóa sạch demo: `docker compose down -v`).

## Chạy bằng Docker Compose (mọi hệ điều hành)

```bash
docker compose up --build -d
# UI:  http://localhost:5173
# API: http://localhost:8080/healthz
docker compose up -d --scale worker=3   # thêm worker
docker compose down                      # dừng, giữ dữ liệu
```

Các service: `postgres` (16), `api` (:8080), `scheduler`, `worker`, `frontend` (nginx, :5173, proxy `/api` sang api).

## Chạy dev không Docker

Cần PostgreSQL chạy sẵn và Go 1.23+ / Node 22+:

```bash
createdb orbitflow   # hoặc tạo DB bằng công cụ của bạn
export DATABASE_URL=postgres://orbitflow:orbitflow@localhost:5432/orbitflow?sslmode=disable
go run ./cmd/api          # terminal 1 — tự chạy migration + seed demo
go run ./cmd/scheduler    # terminal 2
go run ./cmd/worker       # terminal 3 (mở thêm terminal để thêm worker)
cd frontend && npm install && npm run dev   # terminal 4 — http://localhost:5173
```

## Cấu trúc project

```
orbitflow/
├── cmd/
│   ├── api/            # HTTP API + SSE + /metrics
│   ├── scheduler/      # leader election, cron, promote task, thu hồi lease
│   ├── worker/         # claim task, heartbeat, chạy handler
│   ├── loadtest/       # đo trigger throughput/latency, fan-out, idempotency
│   └── chaos/          # kill worker giữa task, đo thu hồi lease + fencing
├── internal/
│   ├── api/            # HTTP layer: server/router, middleware, helpers,
│   │                   #   handlers_<nhóm>.go (auth/workflows/runs/queues/…)
│   ├── store/          # PostgreSQL: runs_create/query/actions, claim,
│   │                   #   scheduler_tick, leader, workers, overview, seed…
│   ├── domain/         # DAG validation, cron, retry backoff (thuần, dễ test)
│   ├── engine/         # scheduler/worker loop + handlers_<nhóm>.go + SSRF guard
│   ├── auth/           # JWT + API key
│   ├── apiclient/      # HTTP client dùng chung cho loadtest/chaos
│   └── config/         # đọc cấu hình từ env
├── frontend/src/       # React + Vite + TypeScript dashboard
│   ├── pages/          # mỗi trang một file (workflows/ tách list/detail/editor)
│   ├── components/     # Badge, DagGraph, ThroughputChart, Icon, ToastStack…
│   ├── hooks/          # useData
│   └── lib/            # api client, format helpers, types, templates
├── docker-compose.yml
├── Dockerfile          # build 3 binary Go
├── CHAY-ORBITFLOW.bat  # bấm đúp chạy trên Windows
├── ARCHITECTURE.md     # thiết kế chi tiết + trade-off
├── BENCHMARKS.md       # số đo load/chaos thật + cách chạy lại
└── INTERVIEW.md        # pitch + câu hỏi phỏng vấn + giới hạn thật
```

Ba binary dùng chung `internal/` — tách process để scale độc lập (thêm worker/scheduler replica) mà không tách microservice rỗng.

## API tóm tắt

Mọi endpoint `/api/*` cần `Authorization: Bearer <JWT>` hoặc header `X-API-Key`. Lỗi trả `{"error": "..."}`, danh sách trả `{"items": [...]}`.

| Nhóm | Endpoint |
|---|---|
| Auth | `POST /api/auth/login`, `GET /api/me` |
| Tổng quan | `GET /api/overview`, `GET /api/events` (SSE), `GET /healthz`, `GET /metrics` |
| Workflows | `GET/POST /api/workflows`, `GET/PUT/DELETE /api/workflows/{id}`, `POST /api/workflows/{id}/trigger` |
| Schedules | `GET/POST /api/schedules`, `PATCH/DELETE /api/schedules/{id}` |
| Runs | `GET /api/runs`, `GET /api/runs/{id}`, `POST /api/runs/{id}/cancel`, `POST /api/runs/{id}/retry-failed`, `POST /api/tasks/{id}/retry` |
| Workers/DLQ | `GET /api/workers`, `GET /api/dlq`, `POST /api/dlq/{taskId}/replay`, `POST /api/dlq/{taskId}/discard` |
| Quản trị | `GET /api/audit`, `GET/POST /api/api-keys`, `DELETE /api/api-keys/{id}` |

Ví dụ tạo workflow bằng JSON:

```json
{
  "name": "ETL báo cáo ngày",
  "description": "Lấy dữ liệu, xử lý song song, tổng hợp, gửi webhook",
  "definition": {
    "nodes": [
      {"id": "extract", "type": "transform_json", "label": "Lấy dữ liệu",
       "config": {"input": {"rows": 1200, "source": "orders"}, "pick": ["rows"]},
       "depends_on": [], "max_attempts": 3, "timeout_seconds": 30, "priority": 5},
      {"id": "hash", "type": "compute_hash", "label": "Băm kiểm chứng",
       "config": {"input": "orbitflow", "iterations": 50000},
       "depends_on": ["extract"], "max_attempts": 3, "timeout_seconds": 30, "priority": 5},
      {"id": "notify", "type": "webhook_mock", "label": "Báo hoàn tất",
       "config": {"payload": {"status": "done"}},
       "depends_on": ["hash"], "max_attempts": 3, "timeout_seconds": 10, "priority": 1}
    ]
  }
}
```

## Cấu hình (biến môi trường)

| Biến | Mặc định | Ý nghĩa |
|---|---|---|
| `DATABASE_URL` | `postgres://orbitflow:orbitflow@localhost:5432/orbitflow?sslmode=disable` | Kết nối PostgreSQL |
| `API_ADDR` | `:8080` | Địa chỉ API lắng nghe |
| `JWT_SECRET` | giá trị dev trong compose | Khóa ký JWT — **đổi khi deploy thật** |
| `WORKER_CONCURRENCY` | `4` | Số task chạy song song mỗi worker |
| `WORKER_NAME` | hostname | Tên worker hiển thị trên UI |
| `LEASE_SECONDS` | `15` | Thời hạn lease trước khi scheduler thu hồi |
| `SCHEDULER_INTERVAL_MS` | `1000` | Chu kỳ tick của scheduler |

## Kiểm chứng

```bash
gofmt -l cmd internal
go vet ./...
go test ./...            # DAG cycle, cron next, backoff/jitter, fencing, SSRF guard, JWT
cd frontend && npm run build
docker compose config    # validate compose
```

CI (`.github/workflows/ci.yml`) chạy đúng các bước trên: gofmt, vet, test, build frontend, validate compose.

Load test và chaos test tái lập được bằng `cmd/loadtest` / `cmd/chaos`
(binary cũng có trong image backend tại `/app/loadtest`, `/app/chaos`);
kết quả đo thật và hướng dẫn chạy lại ở `BENCHMARKS.md`, script chaos
Docker ở `scripts/chaos-kill-worker.sh`.

## Roadmap tiếp theo (nói rõ để không hứa lố)

- Kafka cho event/audit stream + OpenTelemetry tracing xuyên API → scheduler → worker, dashboard Grafana từ `/metrics`.
- Fairness theo tenant (quota concurrency/priority queue riêng) để một tenant không chiếm hết worker; hiện tại mới có priority toàn cục.
- ~~Load test + chaos kill worker/scheduler~~ — đã làm ở Phase 2 bằng `cmd/loadtest`/`cmd/chaos`, số thật trong `BENCHMARKS.md`. Còn thiếu: soak test dài hạn, đo trên phần cứng thật/nhiều máy, p99 dispatch tách riêng.
- gRPC nội bộ nếu tách service thật; Kubernetes manifests + HPA cho worker.
- Webhook thật có ký HMAC + retry (hiện là `webhook_mock`), workflow versioning đầy đủ với rollback.

Chi tiết thiết kế: `ARCHITECTURE.md`. Cách kể dự án khi phỏng vấn: `INTERVIEW.md`.
