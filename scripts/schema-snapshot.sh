#!/usr/bin/env bash
# scripts/schema-snapshot.sh
# Sinh db/schema.sql từ Prisma migrations bằng cách REPLAY chúng vào một
# Postgres tạm rồi pg_dump.
#
# TUYỆT ĐỐI KHÔNG dùng `prisma migrate diff --to-schema-datamodel`: nó sinh DDL
# từ schema.prisma và bỏ mất toàn bộ phần viết tay — cột GENERATED
# catalog.product_view.search_vector, partition của search.search_log, plpgsql
# uuid_generate_v7(), catalog.immutable_unaccent(), partial unique index
# ux_product_images_main, 18 CHECK constraint, REVOKE trên inventory_ledger.
# Thiếu search_vector là sqlc generate fail ở query FTS.
set -euo pipefail

NEST=${NEST:-/home/ddevtk/code/flash-sale}
OUT=${OUT:-db/schema.sql}
CT=sqlc-schema-snapshot
PORT=55432

cleanup() { docker rm -f "$CT" >/dev/null 2>&1 || true; }
trap cleanup EXIT
cleanup

# Pin CỨNG bản minor — cùng lý do R-24 pin sqlc. Tag trôi `postgres:16` sẽ tự
# nhảy sang 16.x mới trên runner CI (luôn pull), trong khi máy dev giữ image
# cũ: output pg_dump đổi giữa hai nơi dù schema không đổi. Định dạng dump CÓ
# đổi giữa các bản minor — dòng `\restrict` chen vào từ 16.15. Chỉ nâng bản
# này CÙNG LÚC với một commit sinh lại db/schema.sql.
PG_IMAGE=postgres:16.15

docker run -d --name "$CT" -p "$PORT:5432" \
  -e POSTGRES_USER=root -e POSTGRES_PASSWORD=password -e POSTGRES_DB=flashsale \
  "$PG_IMAGE" >/dev/null

# Chờ có biên: 60s. Job CI treo vô hạn tệ hơn job CI đỏ với thông báo rõ ràng.
for i in $(seq 1 60); do
  docker exec "$CT" pg_isready -U root -d flashsale >/dev/null 2>&1 && break
  if [ "$i" -eq 60 ]; then
    echo "Postgres tạm không sẵn sàng sau 60s — bỏ cuộc" >&2
    exit 1
  fi
  sleep 1
done

URL="postgresql://root:password@localhost:$PORT/flashsale"
( cd "$NEST/backend" && DATABASE_URL="$URL" DIRECT_URL="$URL" pnpm exec prisma migrate deploy )

# `-n public -e unaccent` (R-42): schema public chứa extension unaccent (mà
# catalog.immutable_unaccent() gọi) và hàm plpgsql uuid_generate_v7() (DEFAULT
# của 34 cột uuid). Thiếu chúng thì db/schema.sql không nạp được vào DB trắng,
# và drift gate MÙ với mọi thay đổi ở public. `-n public` một mình KHÔNG sinh
# CREATE EXTENSION — phải có `-e`.
# `-T public._prisma_migrations`: sổ sách nội bộ của Prisma, không phải schema
# nghiệp vụ; giữ lại thì sqlc sinh thêm một model thừa.
docker exec "$CT" pg_dump -U root -d flashsale -s \
  -n iam -n catalog -n trading -n marketing -n platform -n search \
  -n public -e unaccent -T public._prisma_migrations \
  > /tmp/schema.raw.sql

# Bỏ các statement sqlc không cần và có thể làm parser sặc.
# Mỗi pattern bỏ đi đều có lý do ghi tại đây — đừng thêm pattern mới mà không ghi.
#   SET / SELECT pg_catalog.set_config : chỉ là session setup của pg_dump
#   ALTER ... OWNER TO / GRANT / REVOKE : phân quyền, không ảnh hưởng kiểu dữ liệu
#   \restrict / \unrestrict          : psql meta-command pg_dump 16.15+ tự chèn để
#     khoá việc thực thi meta-command khi restore (hardening sau CVE liên quan tới
#     dump/restore). Token theo sau là random MỖI LẦN chạy pg_dump — giữ lại sẽ làm
#     db/schema.sql khác nhau giữa hai lần chạy dù schema thật không đổi, phá luôn
#     mục tiêu "deterministic" mà Task 12 cần để làm CI drift-check.
#   -- Dumped from/by ... version      : comment ghi bản minor Postgres, kể cả hậu
#     tố build Debian ("16.15-1.pgdg13+2"). Không mang thông tin schema nào; giữ
#     lại thì image đổi bản build là drift gate ĐỎ GIẢ (R-42).
#   CREATE SCHEMA public;             : mọi database trắng đều đã có schema public,
#     nên dòng này làm việc nạp file lỗi "schema "public" already exists" (R-42).
awk '
  /^SET /                           {next}
  /^SELECT pg_catalog\.set_config/  {next}
  /OWNER TO /                       {next}
  /^GRANT /                         {next}
  /^REVOKE /                        {next}
  /^\\restrict /                    {next}
  /^\\unrestrict /                  {next}
  /^-- Dumped (from database|by pg_dump) version / {next}
  /^CREATE SCHEMA public;$/         {next}
  {print}
' /tmp/schema.raw.sql > "$OUT"

echo "wrote $OUT ($(wc -l < "$OUT") dòng)"
