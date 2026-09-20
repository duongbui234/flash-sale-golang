#!/usr/bin/env bash
# scripts/trafficgen-data.sh > du-lieu.json
#
# In ra stdout file JSON cho cờ -data của test/shadow/trafficgen (spec SP1
# §11.1 "Dữ liệu cho trafficgen"). trafficgen không đọc DB: runbook chạy
# script này trước phiên shadow của các route lát 1b.1:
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
#    "seed": {"categories": [...], "shops": [...], "products": [...]}}
#   - Nhóm ngoài "seed": id THẬT, không mang tiền tố seed. categories: mọi
#     category (dev có 18). shops: 200 shop, products: 300 sản phẩm, chọn theo
#     md5(id) — trải đều trên bảng, và cùng DB thì cùng file.
#   - "seed": id seed biên của scripts/seed-sp1b.sql (tiền tố
#     5b1b0000-0000-7000-8000-). Seed chưa chạy thì các nhóm này rỗng: script
#     vẫn in JSON nhưng cảnh báo ra stderr, và trafficgen từ chối kịch bản
#     thiếu seed.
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
  'seed', json_build_object(
    'categories', (SELECT coalesce(json_agg(id ORDER BY id), '[]')
                   FROM catalog.categories WHERE id::text LIKE :'seed'),
    'shops', (SELECT coalesce(json_agg(id ORDER BY id), '[]')
              FROM catalog.shops WHERE id::text LIKE :'seed'),
    'products', (SELECT coalesce(json_agg(id ORDER BY id), '[]')
                 FROM catalog.products WHERE id::text LIKE :'seed')));
SQL
)
printf '%s\n' "$json"

python3 - "$json" <<'PY' >&2
import json
import sys

d = json.loads(sys.argv[1])
nhom = ('categories', 'shops', 'products')
print('trafficgen-data: ' + ' '.join(f'{k}={len(d[k])}' for k in nhom)
      + ' | seed: ' + ' '.join(f'{k}={len(d["seed"][k])}' for k in nhom))
thieu = [k for k in nhom if not d['seed'][k]]
if thieu:
    print(f'CẢNH BÁO: chưa có id seed cho {", ".join(thieu)} — chạy scripts/seed-sp1b.sql '
          '(spec §11.1); trafficgen từ chối kịch bản thiếu seed.')
PY
