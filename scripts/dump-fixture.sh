#!/usr/bin/env bash
# scripts/dump-fixture.sh <file-ra> <schema.bảng>...
#
# Dump DATA (không schema) của các bảng cho golden kèm fixture (spec SP1
# §10.1). scripts/capture-golden.sh gọi script này ngay TRƯỚC khi chụp mục có
# `fixture`, trong cùng một lượt, để dữ liệu trong fixture là dữ liệu NestJS
# vừa đọc. Chạy riêng được để thử (chỉ đọc):
#   ./scripts/dump-fixture.sh /tmp/thu.sql catalog.categories
#
# CHỈ ĐỌC, trên container ĐANG CHẠY (docker exec). Không khởi động hay dừng
# container nào.
#
# Cờ pg_dump và lý do:
#   --data-only --column-inserts : SQL thuần (INSERT kèm tên cột), pgx Exec
#     được (không cần COPY FROM stdin), và không lệ thuộc thứ tự cột.
#   --disable-triggers : catalog.categories có FK tự tham chiếu (parent_id);
#     dump data-only xếp hàng theo thứ tự vật lý, con có thể đứng trước cha
#     ⇒ nạp lỗi FK. Cờ này bọc INSERT bằng ALTER TABLE ... DISABLE/ENABLE
#     TRIGGER ALL (cần superuser khi nạp — root ở dev và CI đều là superuser).
#     pg_dump vẫn in cảnh báo "circular foreign-key constraints" ra stderr:
#     đó là cảnh báo đã xử lý, script chỉ in stderr khi pg_dump lỗi.
#   --strict-names : mỗi -t phải khớp ít nhất một bảng — gõ sai tên bảng là
#     lỗi, không phải một fixture rỗng.
#
# Lọc (cùng lý do với awk của scripts/schema-snapshot.sh):
#   \restrict / \unrestrict : meta-command của psql (pg_dump 16.10+), token
#     ngẫu nhiên mỗi lần — pgx không chạy được, và làm fixture đổi byte giữa
#     hai lần chụp dù data không đổi.
#   -- Dumped from/by ... version : bản minor của Postgres, không phải data.
set -euo pipefail

if [ "$#" -lt 2 ]; then
  echo "dùng: $0 <file-ra> <schema.bảng>..." >&2
  exit 2
fi
OUT=$1
shift

PG_CONTAINER=${PG_CONTAINER:-flashsale_postgres}
PG_USER=${PG_USER:-root}
PG_DB=${PG_DB:-flashsale}

TFLAGS=()
for t in "$@"; do TFLAGS+=(-t "$t"); done

loi=$(mktemp)
tho=$(mktemp)
trap 'rm -f "$loi" "$tho"' EXIT

if ! docker exec "$PG_CONTAINER" pg_dump -U "$PG_USER" -d "$PG_DB" \
  --data-only --column-inserts --disable-triggers --strict-names "${TFLAGS[@]}" \
  > "$tho" 2> "$loi"; then
  cat "$loi" >&2
  echo "LỖI: pg_dump fixture thất bại ($*)" >&2
  exit 1
fi

mkdir -p "$(dirname "$OUT")"
awk '
  /^\\restrict /                    {next}
  /^\\unrestrict /                  {next}
  /^-- Dumped (from database|by pg_dump) version / {next}
  {print}
' "$tho" > "$OUT"
echo "fixture $OUT ($(grep -c '^INSERT ' "$OUT") dòng INSERT: $*)"
