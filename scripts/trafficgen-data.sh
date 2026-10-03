#!/usr/bin/env bash
# scripts/trafficgen-data.sh > du-lieu.json
#
# In ra stdout file JSON cho cờ -data của test/shadow/trafficgen (spec SP1
# §11.1 "Dữ liệu cho trafficgen"). trafficgen không đọc DB: runbook chạy
# script này trước phiên shadow của các route lát 1b.1, route detail lát 1b.2,
# route reviews lát 1c.1, route listing lát 1c.2, route suggest lát 1d.1 và
# route search lát 1d.2:
#   ./scripts/trafficgen-data.sh > /tmp/du-lieu.json
#   go run ./test/shadow/trafficgen -data /tmp/du-lieu.json -route shops-id ...
#
# CHỈ ĐỌC: một câu SELECT qua docker exec vào container ĐANG CHẠY, phiên psql
# đặt default_transaction_read_only=on và statement_timeout=60s (DB dev không
# có timeout nào, spec §12.2). Không khởi động hay dừng container.
# Biến môi trường: PG_CONTAINER (mặc định flashsale_postgres), PG_USER (root),
# PG_DB (flashsale).
#
# Cấu trúc (test/shadow/trafficgen/dulieu.go đọc chặt, trường lạ là lỗi):
#   {"categories": [...], "shops": [...], "products": [...],
#    "detail": {"ids": [...], "slugs": [...]}, "reviews": {"products": [...]},
#    "listing": {"categories": [...], "shops": [...]},
#    "search": {"prefixes": [...], "words": [...]},
#    "seed": {"categories": [...], "shops": [...], "products": [...], "detail": [...],
#             "reviews": {"products": [...], "cursors": [...]},
#             "listing": {"shops": [...], "cursors": [...]},
#             "search": {"categories": [...], "shops": [...]}}}
#   - Nhóm ngoài "seed": id THẬT, không mang tiền tố seed. categories: mọi
#     category (dev có 18). shops: 200 shop, products: 300 sản phẩm, chọn theo
#     md5(id) — trải đều trên bảng, và cùng DB thì cùng file.
#   - "detail" (route products/{idOrSlug}, spec §11.B): id và slug của CÙNG
#     300 dòng catalog.product_view còn sống (status=1, deleted=0), chọn theo
#     md5(id). Lấy từ view chứ không từ catalog.products, vì detail tra view.
#     View chưa rebuild (scripts/rebuild-product-view.sh) thì nhóm này rỗng:
#     cảnh báo ra stderr, và trafficgen từ chối kịch bản products-detail.
#   - "reviews" (route products/{productId}/reviews, spec §12.A): 20
#     catalog.products thật KHÔNG có review nào (trang luôn rỗng), chọn theo
#     md5(id).
#   - "listing" (route GET /products, spec §12.B): "categories" = mọi category
#     thật có sản phẩm hiện (status=1, deleted=0) trong catalog.product_view,
#     theo id; "shops" = 3 shop thật có nhiều sản phẩm hiện nhất (kịch bản nối
#     trang trên chúng). View chưa rebuild thì nhóm rỗng: cảnh báo, và
#     trafficgen từ chối kịch bản products-list.
#   - "search" (route GET /search/suggest và GET /search, spec §13.1, §13.A,
#     §13.B): "prefixes" = mọi tiền tố 2–5 ký tự (chữ thường ASCII) của từ đầu
#     tên sản phẩm thật còn hiện (status=1, deleted=0) trong
#     catalog.product_view — từ vựng faker Handcrafted/Elegant/Soft… —, không
#     trùng, xếp theo md5 (trải đều trên các từ, cùng DB thì cùng file);
#     "words" = chính các từ đầu đó (chữ thường ASCII, 2–50 ký tự), không
#     trùng, xếp theo md5 — q của kịch bản search. View chưa rebuild thì nhóm
#     rỗng: cảnh báo, và trafficgen từ chối kịch bản search-suggest và search.
#   - "seed": id seed biên của scripts/seed-sp1b.sql (tiền tố
#     5b1b0000-0000-7000-8000-). Seed chưa chạy thì các nhóm này rỗng: script
#     vẫn in JSON nhưng cảnh báo ra stderr, và trafficgen từ chối kịch bản
#     thiếu seed. "seed.detail": mọi id seed thuộc dải …0201–…0208 có trong
#     catalog.product_view HOẶC catalog.products (product đã xoá vẫn có thể
#     còn dòng view, và ngược lại view chỉ có sau khi rebuild).
#     "seed.reviews" (seed lát 1c, spec §12.1): "products" = product seed có
#     review PUBLISHED chưa xoá, nhiều review như vậy nhất đứng đầu (…0209 rồi
#     …0205); "cursors" = id review seed làm cursor biên: …7063 (HIDDEN),
#     …7065 (REMOVED, đã xoá), …7066 (PUBLISHED, đã xoá), …7101 (của …0205).
#     Seed lát 1c chưa nạp thì hai nhóm này rỗng: cảnh báo, và trafficgen từ
#     chối kịch bản products-reviews.
#     "seed.listing": "shops" = shop seed có sản phẩm hiện trong
#     catalog.product_view (…0104); "cursors" = MỌI id seed có dòng view thuộc
#     các shop đó, kể cả dòng bị lọc (…0201 deleted=1, …0202 status=0, …0208
#     deleted=2) — kịch bản dùng làm cursor biên. Trống thì trafficgen từ chối
#     kịch bản products-list.
#     "seed.search" (route GET /search, spec §13.1, §13.B): "categories" =
#     category tổ tiên GỐC của dòng seed còn hiện trong catalog.product_view,
#     tức phần tử đầu của category_path khi path dài hơn một (…0403, tổ tiên
#     của …0406); "shops" = shop seed có dòng seed còn hiện (…0104). Trống thì
#     trafficgen từ chối kịch bản search.
# Tóm tắt số id theo nhóm in ra stderr, để stdout chỉ có JSON.
set -euo pipefail

PG_CONTAINER=${PG_CONTAINER:-flashsale_postgres}
PG_USER=${PG_USER:-root}
PG_DB=${PG_DB:-flashsale}

json=$(docker exec -i -e PGOPTIONS='-c default_transaction_read_only=on -c statement_timeout=60s' "$PG_CONTAINER" \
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
  'reviews', (SELECT json_build_object('products', coalesce(json_agg(id ORDER BY k), '[]'))
              FROM (SELECT id, md5(id::text) AS k FROM catalog.products p
                    WHERE id::text NOT LIKE :'seed'
                      AND NOT EXISTS (SELECT 1 FROM catalog.product_reviews r WHERE r.product_id = p.id)
                    ORDER BY k LIMIT 20) r),
  'listing', json_build_object(
    'categories', (SELECT coalesce(json_agg(category_id ORDER BY category_id), '[]')
                   FROM (SELECT DISTINCT category_id FROM catalog.product_view
                         WHERE status = 1 AND deleted = 0 AND category_id IS NOT NULL
                           AND category_id::text NOT LIKE :'seed') c),
    'shops', (SELECT coalesce(json_agg(shop_id ORDER BY n DESC, shop_id), '[]')
              FROM (SELECT shop_id, count(*) AS n FROM catalog.product_view
                    WHERE status = 1 AND deleted = 0 AND shop_id::text NOT LIKE :'seed'
                    GROUP BY shop_id ORDER BY n DESC, shop_id LIMIT 3) s)),
  'search', json_build_object(
    'prefixes', (SELECT coalesce(json_agg(p ORDER BY md5(p)), '[]')
                 FROM (SELECT DISTINCT lower(left(split_part(name, ' ', 1), n)) AS p
                       FROM catalog.product_view CROSS JOIN generate_series(2, 5) AS n
                       WHERE status = 1 AND deleted = 0 AND id::text NOT LIKE :'seed'
                         AND char_length(split_part(name, ' ', 1)) >= n) t
                 WHERE p ~ '^[a-z0-9]+$'),
    'words', (SELECT coalesce(json_agg(w ORDER BY md5(w)), '[]')
              FROM (SELECT DISTINCT lower(split_part(name, ' ', 1)) AS w
                    FROM catalog.product_view
                    WHERE status = 1 AND deleted = 0 AND id::text NOT LIKE :'seed') t
              WHERE w ~ '^[a-z0-9]{2,50}$')),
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
               WHERE right(id::text, 12) BETWEEN '000000000201' AND '000000000208'),
    'reviews', json_build_object(
      'products', (SELECT coalesce(json_agg(product_id ORDER BY n DESC, product_id), '[]')
                   FROM (SELECT product_id, count(*) AS n FROM catalog.product_reviews
                         WHERE id::text LIKE :'seed' AND product_id::text LIKE :'seed'
                           AND status = 'PUBLISHED' AND deleted_at IS NULL
                         GROUP BY product_id) s),
      'cursors', (SELECT coalesce(json_agg(id ORDER BY id), '[]')
                  FROM catalog.product_reviews
                  WHERE id::text LIKE :'seed'
                    AND right(id::text, 12) IN ('000000007063', '000000007065', '000000007066', '000000007101'))),
    'listing', json_build_object(
      'shops', (SELECT coalesce(json_agg(shop_id ORDER BY n DESC, shop_id), '[]')
                FROM (SELECT shop_id, count(*) AS n FROM catalog.product_view
                      WHERE status = 1 AND deleted = 0 AND shop_id::text LIKE :'seed'
                      GROUP BY shop_id) s),
      'cursors', (SELECT coalesce(json_agg(id ORDER BY id), '[]')
                  FROM catalog.product_view
                  WHERE id::text LIKE :'seed'
                    AND shop_id IN (SELECT shop_id FROM catalog.product_view
                                    WHERE status = 1 AND deleted = 0 AND shop_id::text LIKE :'seed'))),
    'search', json_build_object(
      'categories', (SELECT coalesce(json_agg(c ORDER BY c), '[]')
                     FROM (SELECT DISTINCT category_path[1] AS c FROM catalog.product_view
                           WHERE status = 1 AND deleted = 0 AND id::text LIKE :'seed'
                             AND cardinality(category_path) > 1 AND category_path[1]::text LIKE :'seed') s),
      'shops', (SELECT coalesce(json_agg(shop_id ORDER BY shop_id), '[]')
                FROM (SELECT DISTINCT shop_id FROM catalog.product_view
                      WHERE status = 1 AND deleted = 0 AND id::text LIKE :'seed'
                        AND shop_id::text LIKE :'seed') s))));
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
      + f' reviews={len(d["reviews"]["products"])}'
      + f' listing={len(d["listing"]["categories"])}category/{len(d["listing"]["shops"])}shop'
      + f' search={len(d["search"]["prefixes"])}prefix/{len(d["search"]["words"])}word'
      + ' | seed: ' + ' '.join(f'{k}={len(d["seed"][k])}' for k in nhom_seed)
      + f' reviews={len(d["seed"]["reviews"]["products"])}product/{len(d["seed"]["reviews"]["cursors"])}cursor'
      + f' listing={len(d["seed"]["listing"]["shops"])}shop/{len(d["seed"]["listing"]["cursors"])}cursor'
      + f' search={len(d["seed"]["search"]["categories"])}category/{len(d["seed"]["search"]["shops"])}shop')
thieu = [k for k in nhom_seed if not d['seed'][k]]
if thieu:
    print(f'CẢNH BÁO: chưa có id seed cho {", ".join(thieu)} — chạy scripts/seed-sp1b.sql '
          '(spec §11.1); trafficgen từ chối kịch bản thiếu seed.')
if not d['detail']['ids']:
    print('CẢNH BÁO: catalog.product_view chưa có dòng status=1, deleted=0 — chạy '
          'scripts/rebuild-product-view.sh (spec §11.1); trafficgen từ chối kịch bản products-detail.')
if not d['seed']['reviews']['products'] or not d['seed']['reviews']['cursors']:
    print('CẢNH BÁO: chưa có review seed lát 1c (seed.reviews rỗng) — chạy scripts/seed-sp1b.sql '
          '(spec §12.1); trafficgen từ chối kịch bản products-reviews.')
if not d['reviews']['products']:
    print('CẢNH BÁO: không có product thật nào không có review — trafficgen từ chối kịch bản products-reviews.')
if not d['listing']['categories'] or not d['listing']['shops']:
    print('CẢNH BÁO: catalog.product_view chưa có category/shop thật nào có sản phẩm hiện — chạy '
          'scripts/rebuild-product-view.sh (spec §11.1); trafficgen từ chối kịch bản products-list.')
if not d['search']['prefixes'] or not d['search']['words']:
    print('CẢNH BÁO: catalog.product_view chưa có tên sản phẩm thật nào còn hiện (search.prefixes hay search.words '
          'rỗng) — chạy scripts/rebuild-product-view.sh (spec §11.1); trafficgen từ chối kịch bản search-suggest '
          'và search.')
if not d['seed']['listing']['shops'] or not d['seed']['listing']['cursors']:
    print('CẢNH BÁO: catalog.product_view chưa có dòng seed hiện nào (shop …0104) — chạy scripts/seed-sp1b.sql '
          'rồi scripts/rebuild-product-view.sh (spec §11.1, §12.1); trafficgen từ chối kịch bản products-list.')
if not d['seed']['search']['categories'] or not d['seed']['search']['shops']:
    print('CẢNH BÁO: catalog.product_view chưa có dòng seed hiện nào có category tổ tiên (…0205 thuộc …0406 dưới '
          '…0403) — chạy scripts/seed-sp1b.sql rồi scripts/rebuild-product-view.sh (spec §11.1); trafficgen từ '
          'chối kịch bản search.')
PY
