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
# đổi giữa các bản minor — cặp dòng `\restrict` chen vào từ 16.10 (kéo theo 2
# dòng trống mà awk không lọc; review R-42 đo: 16.9 lệch 2 dòng). Chỉ nâng bản
# này CÙNG LÚC với một commit sinh lại db/schema.sql.
PG_IMAGE=postgres:16.15

docker run -d --name "$CT" -p "$PORT:5432" \
  -e POSTGRES_USER=root -e POSTGRES_PASSWORD=password -e POSTGRES_DB=flashsale \
  "$PG_IMAGE" >/dev/null

# Chờ có biên: 60s. Job CI treo vô hạn tệ hơn job CI đỏ với thông báo rõ ràng.
# `-h 127.0.0.1`: qua Unix socket, pg_isready báo sẵn sàng cả khi entrypoint
# đang chạy server TẠM lúc init (review R-42); TCP chỉ server thật phục vụ.
for i in $(seq 1 60); do
  docker exec "$CT" pg_isready -h 127.0.0.1 -U root -d flashsale >/dev/null 2>&1 && break
  if [ "$i" -eq 60 ]; then
    echo "Postgres tạm không sẵn sàng sau 60s — bỏ cuộc" >&2
    exit 1
  fi
  sleep 1
done

URL="postgresql://root:password@localhost:$PORT/flashsale"
( cd "$NEST/backend" && DATABASE_URL="$URL" DIRECT_URL="$URL" pnpm exec prisma migrate deploy )

# `-n public -e '*'` (R-42): schema public chứa extension unaccent (mà
# catalog.immutable_unaccent() gọi) và hàm plpgsql uuid_generate_v7() (DEFAULT
# của 34 cột uuid). Thiếu chúng thì db/schema.sql không nạp được vào DB trắng,
# và drift gate MÙ với mọi thay đổi ở public. `-n public` một mình KHÔNG sinh
# CREATE EXTENSION — phải có `-e`. Và `-e` là ALLOWLIST khi đã có `-n`, nên
# dùng `'*'` (mọi extension, ở bất kỳ schema nào) chứ không liệt kê tên: một
# extension mới do migration thêm phải hiện ra trong diff. Extension built-in
# (plpgsql) không bị dump nên `'*'` không kéo theo nhiễu.
# `-T public._prisma_migrations`: sổ sách nội bộ của Prisma, không phải schema
# nghiệp vụ; giữ lại thì sqlc sinh thêm một model thừa.
#
# SCHEMAS là nguồn DUY NHẤT của danh sách `-n` — bước tự kiểm extension bên
# dưới dùng lại chính biến này, để hai nơi không bao giờ lệch nhau.
SCHEMAS="iam catalog trading marketing platform search public"
NFLAGS=""
for s in $SCHEMAS; do NFLAGS="$NFLAGS -n $s"; done
# shellcheck disable=SC2086  # NFLAGS cố ý tách thành nhiều đối số
docker exec "$CT" pg_dump -U root -d flashsale -s $NFLAGS \
  -e '*' -T public._prisma_migrations \
  > /tmp/schema.raw.sql

# Bỏ các statement sqlc không cần và có thể làm parser sặc.
# Mỗi pattern bỏ đi đều có lý do ghi tại đây — đừng thêm pattern mới mà không ghi.
#   SET / SELECT pg_catalog.set_config : chỉ là session setup của pg_dump. Từ R-42
#     file này còn được THỰC THI (CI integration, testdb.NapSchema trong test) — nơi nạp
#     phải tự đặt lại check_function_bodies=off, vì pg_dump mặc định xếp hàm
#     trước bảng (thân `AS $$…$$` là chuỗi, không tạo dependency).
#   ALTER ... OWNER TO / GRANT / REVOKE : phân quyền, không ảnh hưởng kiểu dữ liệu.
#     Hiện pg_dump không sinh dòng GRANT/REVOKE nào (REVOKE ... FROM PUBLIC trên
#     inventory_ledger là no-op). Với một GRANT/REVOKE CÓ hiệu lực trong tương
#     lai: lần ĐẦU TIÊN trên một object để lại header `-- Name: …; Type: ACL`
#     (awk không lọc header) nên gate ĐỎ nhưng diff không cho biết quyền gì;
#     mọi thay đổi quyền SAU ĐÓ trên object đã có ACL thì gate mù hoàn toàn.
#   \restrict / \unrestrict          : psql meta-command pg_dump 16.10+ tự chèn để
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

# Tự kiểm extension (review R-42). Khi đã có `-n`, pg_dump chỉ dump extension
# khớp `-e` — tức `-e` là một ALLOWLIST. Một migration thêm extension ngoài
# allowlist đó sẽ không làm $OUT đổi byte nào: drift gate XANH, còn $OUT không
# còn phản ánh đúng DB — và mất tính tự đủ ngay khi có object dùng tới
# extension đó (index gin_trgm_ops nạp lỗi; hàm chỉ gọi nó trong thân nạp được
# nhưng hỏng lúc chạy, không ai phát hiện). Vì vậy so trực tiếp với DB vừa
# dựng từ migrations. "Built-in" theo đúng luật của pg_dump: OID <
# FirstNormalObjectId (16384) — vd plpgsql, do initdb tạo, không bao giờ dump.
#
# (1) Mỗi extension phải có ĐÚNG dòng mà pg_dump sinh cho nó. Postgres tự dựng
#     dòng mong đợi bằng quote_ident (cùng luật quote với fmtId của pg_dump),
#     rồi so KHỚP CẢ DÒNG (grep -x): một chuỗi trùng nằm trong comment hay thân
#     hàm không đánh lừa được bước kiểm (review R-42 đã phá được bản so chuỗi con).
thieu=$(docker exec "$CT" psql -U root -d flashsale -Atc \
  "SELECT format('CREATE EXTENSION IF NOT EXISTS %s WITH SCHEMA %s;', quote_ident(e.extname), quote_ident(n.nspname))
     FROM pg_extension e JOIN pg_namespace n ON n.oid = e.extnamespace
    WHERE e.oid >= 16384 ORDER BY 1" |
  while IFS= read -r dong; do grep -qxF -- "$dong" "$OUT" || printf '  %s\n' "$dong"; done)
if [ -n "$thieu" ]; then
  printf 'LỖI: extension có trong DB dựng từ migrations nhưng THIẾU trong %s:\n%s\n' "$OUT" "$thieu" >&2
  echo "  Cờ -e của pg_dump đang bỏ sót chúng — drift gate sẽ mù với chúng." >&2
  exit 1
fi
# (2) Extension nằm trong schema KHÔNG thuộc danh sách -n: pg_dump vẫn in
#     CREATE EXTENSION ... WITH SCHEMA <x> nhưng không in CREATE SCHEMA <x>,
#     nên $OUT không nạp được vào DB trắng. pg_catalog có sẵn ở mọi DB.
ngoai=$(docker exec "$CT" psql -U root -d flashsale -Atc \
  "SELECT e.extname || ' (schema ' || n.nspname || ')'
     FROM pg_extension e JOIN pg_namespace n ON n.oid = e.extnamespace
    WHERE e.oid >= 16384
      AND n.nspname <> ALL (string_to_array('$SCHEMAS pg_catalog', ' '))
    ORDER BY 1")
if [ -n "$ngoai" ]; then
  echo "LỖI: extension nằm trong schema không có trong SCHEMAS của script: $ngoai" >&2
  echo "  Thêm schema đó vào SCHEMAS — nếu không, $OUT không nạp được vào DB trắng." >&2
  exit 1
fi

echo "wrote $OUT ($(wc -l < "$OUT") dòng)"
