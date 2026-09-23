#!/usr/bin/env bash
# scripts/dump-fixture.sh <file-ra> <mục>...
#
# Dump DATA (không schema) cho golden kèm fixture (spec SP1 §10.1, §11.6).
# scripts/capture-golden.sh gọi script này ngay TRƯỚC khi chụp mục có
# `fixture`, trong cùng một lượt, để dữ liệu trong fixture là dữ liệu NestJS
# vừa đọc. Chạy riêng được để thử (chỉ đọc):
#   ./scripts/dump-fixture.sh /tmp/thu.sql catalog.categories
#   ./scripts/dump-fixture.sh /tmp/thu.sql "catalog.shops WHERE id = '…'"
#   ./scripts/dump-fixture.sh /tmp/thu.sql "catalog.product_skus WHERE product_id = '…' ORDER BY status, ctid"
#
# Mỗi <mục> có một trong ba dạng:
#   "<schema.bảng>"                    : nguyên bảng, bằng pg_dump (bảng nhỏ).
#   "<schema.bảng> WHERE <điều kiện>"  : chỉ các dòng thoả <điều kiện> (bảng
#     lớn: products 46 MB, product_images 33 MB... không commit nguyên bảng
#     được). <điều kiện> là SQL của mệnh đề WHERE, trên một dòng, không có
#     ";" (mỗi mục đúng một câu SELECT). Dòng sắp theo khoá chính.
#   "<schema.bảng> WHERE <điều kiện> ORDER BY <định danh>[, <định danh>…]" :
#     như trên, nhưng dòng sắp theo ĐÚNG danh sách đó, rồi KHOÁ CHÍNH NỐI SAU
#     làm tie-break (lát 1b.2) — xem "Dạng ORDER BY" dưới. Bảng không có khoá
#     chính thì chỉ danh sách đó. Định danh dạng [a-z_][a-z0-9_]* — tên cột, hoặc cột hệ thống
#     ctid (thứ tự vật lý); cách nhau bằng ", "; không ASC/DESC, không biểu thức.
#     Dùng khi route trả dòng KHÔNG ORDER BY (detail: skus), nên thứ tự chèn
#     trong DB fixture phải trùng thứ tự Nest đã trả — xem "Dạng ORDER BY" dưới.
# Mỗi bảng chỉ khai một lần trong một lượt: khai hai lần là trùng dòng, nạp
# fixture sẽ vỡ khoá chính. test/golden (docYeuCauChup) kiểm cùng các luật
# này trên requests.yaml, ngay ở `make test`.
#
# CHỈ ĐỌC, trên container ĐANG CHẠY (docker exec). Không khởi động hay dừng
# container nào. Biến môi trường: PG_CONTAINER (mặc định flashsale_postgres),
# PG_USER (root), PG_DB (flashsale), DUMP_TIMEOUT (60s).
#
# Hạn chờ (DUMP_TIMEOUT, dạng <số><ms|s|min>): DB dev không đặt timeout nào,
# nên một khoá ACCESS EXCLUSIVE đang giữ bảng sẽ làm lượt capture treo vô
# hạn giữa dump và chụp. psql_doc chạy với statement_timeout = DUMP_TIMEOUT;
# pg_dump thì tự `SET statement_timeout = 0` khi nối, nên hạn đi qua
# --lock-wait-timeout (chờ khoá bảng — chỗ treo được; đã giữ khoá ACCESS
# SHARE rồi thì đọc dữ liệu không bị ai chặn).
#
# Dạng nguyên bảng — cờ pg_dump và lý do:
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
# Mọi mục nguyên bảng đi chung MỘT lần pg_dump, nên fixture chỉ gồm bảng nhỏ
# giữ đúng từng byte như trước khi có dạng WHERE.
#
# Dạng WHERE — một câu SELECT chỉ đọc sinh ra, cho mỗi dòng:
#   INSERT INTO s.t (<cột>) SELECT <cột> FROM json_populate_record(NULL::s.t, '<row_to_json>');
#   - row_to_json giữ nguyên mili giây của timestamp(3), literal của numeric
#     (2376120.0000) và jsonb; json_populate_record đọc ngược lại đúng kiểu.
#   - <cột> chỉ gồm cột is_generated='NEVER': cột GENERATED ALWAYS (vd
#     product_view.search_vector) không INSERT được, DB trắng tự tính lại.
#   - JSON null KHÁC SQL NULL (lát 1c.1): row_to_json in cả hai thành null, và
#     json_populate_record đọc null thành SQL NULL — nạp vỡ NOT NULL, hay lặng
#     lẽ đổi giá trị. Dòng có cột json/jsonb mang giá trị JSON null (vd images
#     của review seed 7027) thay cột đó trong danh sách SELECT bằng
#     'null'::<kiểu>; dòng khác giữ nguyên dạng trên, nên fixture cũ không đổi
#     byte.
#   - ORDER BY theo khoá chính: fixture ổn định giữa hai lần chụp. Bảng không
#     có khoá chính là lỗi (trừ khi mục tự khai ORDER BY).
#   - Bọc bằng ALTER TABLE ... DISABLE/ENABLE TRIGGER ALL như --disable-triggers:
#     tập con thường thiếu dòng cha (FK tới shops, categories...).
#   - Mọi phiên psql chạy với default_transaction_read_only=on: <điều kiện> có
#     gọi hàm ghi (nextval...) cũng bị Postgres từ chối.
# Các khối WHERE nối SAU phần pg_dump, theo đúng thứ tự khai, mở đầu bằng
# `SET search_path = public;`: phần pg_dump đặt search_path rỗng cho cả phiên
# nạp, trong khi cột GENERATED của product_view gọi
# catalog.immutable_unaccent → unaccent() không kèm schema (nằm ở public).
#
# Dạng ORDER BY — cùng câu SELECT, chỉ khác mệnh đề sắp:
#   - Mỗi định danh thành `_dong.<định danh>` (sau dấu chấm Postgres nhận mọi
#     từ khoá làm tên cột, nên "position" không cần nháy; ctid là cột hệ thống
#     của alias). Khoá chính, nếu có, nối SAU danh sách làm tie-break, để danh
#     sách chưa đủ phân biệt (vd chỉ "status") vẫn cho fixture ổn định.
#   - Vì sao cần: INSERT theo thứ tự nào thì heap của DB fixture theo thứ tự
#     đó. Với "status, ctid", thứ tự chèn vừa là thứ tự heap (seq scan) vừa là
#     thứ tự index (product_id, status, TID) của DB fixture, nên Go trả cùng
#     một thứ tự dù planner chọn plan nào.
#   - GIỚI HẠN: đó là thứ tự index scan của NGUỒN chỉ khi không dòng nào bị HOT
#     update vượt qua dòng khác cùng status — mục index giữ TID gốc, còn ctid
#     là vị trí bản sống. test/integration/dump_fixture_test.go khoá cả hai
#     điều này. Golden phải chọn sản phẩm mà hai thứ tự trùng nhau trên DB dev.
#
# Lọc output pg_dump (cùng lý do với awk của scripts/schema-snapshot.sh):
#   \restrict / \unrestrict : meta-command của psql (pg_dump 16.10+), token
#     ngẫu nhiên mỗi lần — pgx không chạy được, và làm fixture đổi byte giữa
#     hai lần chụp dù data không đổi.
#   -- Dumped from/by ... version : bản minor của Postgres, không phải data.
set -euo pipefail

# `[[ =~ ]]` của bash dùng regcomp của glibc, nên dải `[a-z]` của ba biểu thức
# dưới đây đi theo collation của locale: dưới en_US.UTF-8, "catalog.é" hay
# "ORDER BY é" LỌT, trong khi RE2 của Go (tachFixture) so theo byte và từ chối.
# Locale C làm hai bên cùng một luật — đó là điều comment của cả hai file
# khẳng định, và test/golden/golden_test.go (TestRegexFixture_KhopVoiDumpFixtureSh)
# khoá. psql chạy trong container nên không bị ảnh hưởng.
export LC_ALL=C

if [ "$#" -lt 2 ]; then
  echo "dùng: $0 <file-ra> <schema.bảng>|\"<schema.bảng> WHERE <điều kiện>[ ORDER BY <định danh>[, <định danh>…]]\"..." >&2
  exit 2
fi
OUT=$1
shift

PG_CONTAINER=${PG_CONTAINER:-flashsale_postgres}
PG_USER=${PG_USER:-root}
PG_DB=${PG_DB:-flashsale}
DUMP_TIMEOUT=${DUMP_TIMEOUT:-60s}
# Giá trị đi thẳng vào PGOPTIONS và cờ pg_dump: chỉ nhận số + đơn vị.
if ! [[ $DUMP_TIMEOUT =~ ^[1-9][0-9]*(ms|s|min)$ ]]; then
  echo "LỖI: DUMP_TIMEOUT=\"$DUMP_TIMEOUT\" sai dạng (muốn <số><ms|s|min>, vd 60s)" >&2
  exit 2
fi

# Cùng ba biểu thức với mauFixture, mauSapFixture, mauSapSaiFixture trong
# test/golden/golden.go (tachFixture) — xem giải thích ở đó.
MAU='^([a-z_][a-z0-9_]*)\.([a-z_][a-z0-9_]*)( WHERE (.+))?$'
MAU_SAP='^(.+) ORDER BY ([a-z_][a-z0-9_]*(, [a-z_][a-z0-9_]*)*)$'
MAU_SAP_SAI='(^|[[:space:]])[Oo][Rr][Dd][Ee][Rr][[:space:]]+[Bb][Yy]([[:space:]][^()]*)?$'

# tach_muc <mục>: đặt SCH, BANG, CO_WHERE (1 nếu là dạng WHERE), DK (điều kiện)
# và SAP (danh sách định danh của ORDER BY, rỗng nếu không khai). Mục sai dạng:
# in lỗi, exit 2 — trước khi chạm Postgres.
tach_muc() {
  local muc=$1
  if [[ $muc == *$'\n'* || $muc == *$'\r'* ]] || ! [[ $muc =~ $MAU ]]; then
    echo "LỖI: mục fixture sai dạng: \"$muc\" (muốn \"<schema.bảng>\", \"<schema.bảng> WHERE <điều kiện>\" hoặc \"<schema.bảng> WHERE <điều kiện> ORDER BY <định danh>[, <định danh>…]\", một dòng)" >&2
    exit 2
  fi
  SCH=${BASH_REMATCH[1]}
  BANG=${BASH_REMATCH[2]}
  CO_WHERE=
  DK=
  SAP=
  if [[ -z ${BASH_REMATCH[3]} ]]; then
    return 0
  fi
  CO_WHERE=1
  DK=${BASH_REMATCH[4]}
  if [[ $DK =~ $MAU_SAP ]]; then
    DK=${BASH_REMATCH[1]}
    SAP=${BASH_REMATCH[2]}
  elif [[ $DK =~ $MAU_SAP_SAI ]]; then
    echo "LỖI: mục fixture \"$muc\": ORDER BY sai dạng (muốn \" ORDER BY <định danh>[, <định danh>…]\" ở cuối, định danh dạng [a-z_][a-z0-9_]*, cách nhau bằng \", \"; không ASC/DESC, không biểu thức)" >&2
    exit 2
  fi
  if [[ -z ${DK//[[:space:]]/} ]]; then
    echo "LỖI: mục fixture \"$muc\": điều kiện WHERE rỗng" >&2
    exit 2
  fi
  if [[ $DK == *';'* ]]; then
    echo "LỖI: mục fixture \"$muc\": điều kiện không được chứa ';'" >&2
    exit 2
  fi
}

NGUYEN=() # mục nguyên bảng → một lần pg_dump
LOC=()    # mục WHERE, giữ thứ tự khai
declare -A DA_KHAI=()
for muc in "$@"; do
  tach_muc "$muc"
  if [[ -n ${DA_KHAI[$SCH.$BANG]:-} ]]; then
    echo "LỖI: bảng $SCH.$BANG khai hơn một lần — gộp điều kiện bằng OR" >&2
    exit 2
  fi
  DA_KHAI[$SCH.$BANG]=1
  if [[ -z $CO_WHERE ]]; then
    NGUYEN+=("$SCH.$BANG")
  else
    LOC+=("$muc")
  fi
done

loi=$(mktemp)
tho=$(mktemp)
ra=$(mktemp)
trap 'rm -f "$loi" "$tho" "$ra"' EXIT

if [ "${#NGUYEN[@]}" -gt 0 ]; then
  TFLAGS=()
  for t in "${NGUYEN[@]}"; do TFLAGS+=(-t "$t"); done
  if ! docker exec "$PG_CONTAINER" pg_dump -U "$PG_USER" -d "$PG_DB" \
    --lock-wait-timeout="$DUMP_TIMEOUT" --data-only --column-inserts --disable-triggers --strict-names "${TFLAGS[@]}" \
    > "$tho" 2> "$loi"; then
    cat "$loi" >&2
    echo "LỖI: pg_dump fixture thất bại (${NGUYEN[*]})" >&2
    exit 1
  fi
  awk '
    /^\\restrict /                    {next}
    /^\\unrestrict /                  {next}
    /^-- Dumped (from database|by pg_dump) version / {next}
    {print}
  ' "$tho" > "$ra"
fi

# psql_doc: psql trong container, không đọc psqlrc, dừng ở lỗi đầu tiên, mọi
# giao dịch chỉ đọc và mọi câu có hạn DUMP_TIMEOUT. SQL đọc từ stdin; -v
# truyền tham số (psql tự quote).
psql_doc() {
  docker exec -i -e PGOPTIONS="-c default_transaction_read_only=on -c statement_timeout=$DUMP_TIMEOUT" "$PG_CONTAINER" \
    psql -X -q -At -v ON_ERROR_STOP=1 -U "$PG_USER" -d "$PG_DB" "$@"
}

if [ "${#LOC[@]}" -gt 0 ]; then
  printf 'SET search_path = public;\n\n' >> "$ra"
fi
for muc in "${LOC[@]}"; do
  tach_muc "$muc"
  sch=$SCH
  bang=$BANG
  dk=$DK

  # Cột khoá chính, theo thứ tự trong khoá. ::regclass báo lỗi khi bảng
  # không tồn tại (tương đương --strict-names).
  if ! pk=$(psql_doc -v sch="$sch" -v bang="$bang" <<'SQL'
SELECT coalesce(string_agg(format('_dong.%I', a.attname), ', ' ORDER BY k.ord), '')
FROM pg_catalog.pg_index i
CROSS JOIN LATERAL unnest(i.indkey) WITH ORDINALITY AS k(attnum, ord)
JOIN pg_catalog.pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = k.attnum
WHERE i.indrelid = format('%I.%I', :'sch', :'bang')::regclass AND i.indisprimary;
SQL
  ); then
    echo "LỖI: fixture \"$muc\": không đọc được khoá chính" >&2
    exit 1
  fi
  # Mệnh đề sắp: danh sách ORDER BY của mục (mỗi định danh thành _dong.<tên>),
  # rồi khoá chính làm tie-break; không khai ORDER BY thì chỉ khoá chính.
  sap=
  if [ -n "$SAP" ]; then
    IFS=',' read -ra cot <<< "${SAP// /}"
    for c in "${cot[@]}"; do sap+="${sap:+, }_dong.$c"; done
  elif [ -z "$pk" ]; then
    echo "LỖI: fixture \"$muc\": bảng $sch.$bang không có khoá chính — không sắp được dòng (khai ORDER BY trong mục)" >&2
    exit 1
  fi
  if [ -n "$pk" ]; then
    sap+="${sap:+, }$pk"
  fi
  # Cột json/jsonb của bảng: mỗi cột thành một biểu thức trả TÊN cột khi giá
  # trị của dòng là JSON null (jsonb_typeof = 'null'; SQL NULL cho NULL). Tên
  # đi qua format(%I, %L) của Postgres, nên chèn thô vào ARRAY[...] được.
  if ! jn=$(psql_doc -v sch="$sch" -v bang="$bang" <<'SQL'
SELECT coalesce(string_agg(format('CASE WHEN jsonb_typeof(_dong.%I::jsonb) = %L THEN %L END', column_name, 'null', column_name),
                           ', ' ORDER BY ordinal_position), '')
FROM information_schema.columns
WHERE table_schema = :'sch' AND table_name = :'bang' AND is_generated = 'NEVER' AND data_type IN ('json', 'jsonb');
SQL
  ); then
    echo "LỖI: fixture \"$muc\": không đọc được cột json/jsonb" >&2
    exit 1
  fi

  printf -- '--\n-- Lọc: %s\n--\n\n' "$muc" >> "$ra"
  if ! psql_doc -v sch="$sch" -v bang="$bang" -v dk="$dk" -v sap="$sap" -v jn="$jn" >> "$ra" <<'SQL'
SELECT format('ALTER TABLE %I.%I DISABLE TRIGGER ALL;', :'sch', :'bang');
WITH cot AS (
  SELECT string_agg(quote_ident(column_name), ', ' ORDER BY ordinal_position) AS ds
  FROM information_schema.columns
  WHERE table_schema = :'sch' AND table_name = :'bang' AND is_generated = 'NEVER'
)
SELECT format('INSERT INTO %I.%I (%s) SELECT %s FROM json_populate_record(NULL::%I.%I, %L);',
              :'sch', :'bang', cot.ds,
              CASE WHEN cardinality(_jn._cot_json_null) = 0 THEN cot.ds ELSE (
                SELECT string_agg(CASE WHEN c.column_name = ANY (_jn._cot_json_null)
                                       THEN format('%L::%s', 'null', c.data_type)
                                       ELSE quote_ident(c.column_name) END, ', ' ORDER BY c.ordinal_position)
                FROM information_schema.columns c
                WHERE c.table_schema = :'sch' AND c.table_name = :'bang' AND c.is_generated = 'NEVER') END,
              :'sch', :'bang', row_to_json(_dong)::text)
FROM :"sch".:"bang" AS _dong, cot,
     LATERAL (SELECT array_remove(ARRAY[:jn]::text[], NULL) AS _cot_json_null) AS _jn
WHERE :dk
ORDER BY :sap;
SELECT format('ALTER TABLE %I.%I ENABLE TRIGGER ALL;', :'sch', :'bang');
SQL
  then
    echo "LỖI: fixture \"$muc\": SELECT sinh INSERT thất bại" >&2
    exit 1
  fi
  printf '\n' >> "$ra"
done

mkdir -p "$(dirname "$OUT")"
cat "$ra" > "$OUT"
echo "fixture $OUT ($(grep -c '^INSERT ' "$OUT") dòng INSERT: $*)"
