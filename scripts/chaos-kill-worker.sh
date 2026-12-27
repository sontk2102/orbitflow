#!/usr/bin/env bash
# Chaos test: kill worker giữa task bằng Docker Compose, đo thời gian
# thu hồi lease + hoàn thành bởi worker còn lại. Xem BENCHMARKS.md.
#
# Cách chạy (từ thư mục gốc project):
#   ORBITFLOW_PASSWORD=<mật khẩu demo local trong README> ./scripts/chaos-kill-worker.sh
#
# Script tự: bật stack với 2 worker, dựng map hostname->container từ
# `docker ps`, rồi chạy cmd/chaos (binary /app/chaos trong image api,
# nên máy không cần cài Go; docker kill chạy từ host nên script gọi
# bản chaos trên host nếu có Go, không thì hướng dẫn chạy tay).
set -euo pipefail
cd "$(dirname "$0")/.."

: "${ORBITFLOW_PASSWORD:?Đặt ORBITFLOW_PASSWORD (tài khoản demo local xem README)}"
export ORBITFLOW_PASSWORD

echo "==> Bật stack với 2 worker (LEASE_SECONDS mặc định compose = 15s)"
docker compose up -d --build --scale worker=2

echo "==> Chờ API sẵn sàng"
for _ in $(seq 1 60); do
  if curl -fsS http://localhost:8080/healthz >/dev/null 2>&1; then break; fi
  sleep 2
done
curl -fsS http://localhost:8080/healthz >/dev/null

# lease_owner của worker trong container là "<hostname>-<random>",
# hostname mặc định = 12 ký tự đầu container ID. Dựng map prefix=container.
MAP=""
for cid in $(docker compose ps -q worker); do
  name="$(docker inspect -f '{{.Name}}' "$cid" | sed 's#^/##')"
  host="$(docker inspect -f '{{.Config.Hostname}}' "$cid")"
  MAP="${MAP:+$MAP,}${host}=${name}"
done
echo "==> Worker map: $MAP"

if command -v go >/dev/null 2>&1; then
  go run ./cmd/chaos -base http://localhost:8080 -container-map "$MAP" -delay-ms 30000
else
  echo "Máy không có Go: chạy chaos tool trong container api rồi kill tay container được in ra."
  echo "Hoặc cài Go rồi chạy lại script này."
  exit 1
fi

echo "==> Xong. Stack vẫn đang chạy (1 worker đã bị kill); bật lại: docker compose up -d --scale worker=2"
