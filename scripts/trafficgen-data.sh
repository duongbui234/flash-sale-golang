#!/usr/bin/env bash
# scripts/trafficgen-data.sh > du-lieu.json
#
# In ra stdout file JSON cho cờ -data của test/shadow/trafficgen (spec SP1
# §11.1 "Dữ liệu cho trafficgen"). trafficgen không đọc DB: runbook chạy
# script này trước phiên shadow của các route lát 1b.1 và route detail lát 1b.2:
#   ./scripts/trafficgen-data.sh > /tmp/du-lieu.json
#   go run ./test/shadow/trafficgen -data /tmp/du-lieu.json -route shops-id ...
#
# CHỈ ĐỌC: một câu SELECT qua docker exec vào container ĐANG CHẠY, phiên psql
# đặt default_transaction_read_only=on. Không khởi động hay dừng container.
# Biến môi trường: PG_CONTAINER (mặc định flashsale_postgres), PG_USER (root),
# PG_DB (flashsale).
#
# Cấu trúc (test/shadow/trafficgen/dulieu.go đọc chặt, trường lạ là lỗi):
#   {"categories": [...], "shops": [...], "products": [...],
#    "detail": {"ids": [...], "slugs": [...]},
#    "seed": {"categories": [...], "shops": [...], "products": [...], "detail": [...]}}
#   - Nhóm ngoài "seed": id THẬT, không mang tiền tố seed. categories: mọi
#     category (dev có 18). shops: 200 shop, products: 300 sản phẩm, chọn theo
#     md5(id) — trải đều trên bảng, và cùng DB thì cùng file.
#   - "detail" (route products/{idOrSlug}, spec §11.B): id và slug của CÙNG
#     300 dòng catalog.product_view còn sống (status=1, deleted=0), chọn theo
#     md5(id). Lấy từ view chứ không từ catalog.products, vì detail tra view.
#     View chưa rebuild (scripts/rebuild-product-view.sh) thì nhóm này rỗng:
#     cảnh báo ra stderr, và trafficgen từ chối kịch bản products-detail.
#   - "seed": id seed biên của scripts/seed-sp1b.sql (tiền tố
#     5b1b0000-0000-7000-8000-). Seed chưa chạy thì các nhóm này rỗng: script
#     vẫn in JSON nhưng cảnh báo ra stderr, và trafficgen từ chối kịch bản
#     thiếu seed. "seed.detail": mọi id seed thuộc dải …0201–…0208 có trong
#     catalog.product_view HOẶC catalog.products (product đã xoá vẫn có thể
#     còn dòng view, và ngược lại view chỉ có sau khi rebuild).
# Tóm tắt số id theo nhóm in ra stderr, để stdout chỉ có JSON.
set -euo pipefail

PG_CONTAINER=${PG_CONTAINER:-flashsale_postgres}
PG_USER=${PG_USER:-root}
PG_DB=${PG_DB:-flashsale}

json=$(docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on' "$PG_CONTAINER" \
  psql -X -q -At -v ON_ERROR_STOP=1 -U "$PG_USER" -d "$PG_DB" -v seed='5b1b0000-0000-7000-8000-%' <<'SQL'
SELECT json_build_object(
  'categories', (SELECT coalesce(json_agg(id ORDER BY id), '[]')
                 FROM catalog.categories WHERE id::text NOT LIKE :'seed'),
  'shops', (SELECT coalesce(json_agg(id ORDER BY k), '[]')
            FROM (SELECT id, md5(id::text) AS k FROM catalog.shops
                  WHERE id::text NOT LIKE :'seed' ORDER BY k LIMIT 200) s),
  'products', (SELECT coalesce(json_agg(id ORDER BY k), '[]')
               FROM (SELECT id, md5(id::text) AS k FROM catalog.products
                     WHERE id::text NOT LIKE :'seed' ORDER BY k LIMIT 300) p),
  'detail', (SELECT json_build_object(
               'ids', coalesce(json_agg(id ORDER BY k), '[]'),
               'slugs', coalesce(json_agg(slug ORDER BY k) FILTER (WHERE slug IS NOT NULL), '[]'))
             FROM (SELECT id, slug, md5(id::text) AS k FROM catalog.product_view
                   WHERE id::text NOT LIKE :'seed' AND status = 1 AND deleted = 0
                   ORDER BY k LIMIT 300) v),
  'seed', json_build_object(
    'categories', (SELECT coalesce(json_agg(id ORDER BY id), '[]')
                   FROM catalog.categories WHERE id::text LIKE :'seed'),
    'shops', (SELECT coalesce(json_agg(id ORDER BY id), '[]')
              FROM catalog.shops WHERE id::text LIKE :'seed'),
    'products', (SELECT coalesce(json_agg(id ORDER BY id), '[]')
                 FROM catalog.products WHERE id::text LIKE :'seed'),
    'detail', (SELECT coalesce(json_agg(id ORDER BY id), '[]')
               FROM (SELECT id FROM catalog.product_view WHERE id::text LIKE :'seed'
                     UNION
                     SELECT id FROM catalog.products WHERE id::text LIKE :'seed') s
               WHERE right(id::text, 12) BETWEEN '000000000201' AND '000000000208')));
SQL
)
printf '%s\n' "$json"

python3 - "$json" <<'PY' >&2
import json
import sys

d = json.loads(sys.argv[1])
nhom = ('categories', 'shops', 'products')
nhom_seed = nhom + ('detail',)
print('trafficgen-data: ' + ' '.join(f'{k}={len(d[k])}' for k in nhom)
      + f' detail={len(d["detail"]["ids"])}id/{len(d["detail"]["slugs"])}slug'
      + ' | seed: ' + ' '.join(f'{k}={len(d["seed"][k])}' for k in nhom_seed))
thieu = [k for k in nhom_seed if not d['seed'][k]]
if thieu:
    print(f'CẢNH BÁO: chưa có id seed cho {", ".join(thieu)} — chạy scripts/seed-sp1b.sql '
          '(spec §11.1); trafficgen từ chối kịch bản thiếu seed.')
if not d['detail']['ids']:
    print('CẢNH BÁO: catalog.product_view chưa có dòng status=1, deleted=0 — chạy '
          'scripts/rebuild-product-view.sh (spec §11.1); trafficgen từ chối kịch bản products-detail.')
PY
