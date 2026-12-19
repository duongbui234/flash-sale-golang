# PostgreSQL: Schema, Index, Query Optimization và nội tại

## Đọc file này để làm gì

JD yêu cầu "có kinh nghiệm thiết kế, phát triển và tối ưu cơ sở dữ liệu PostgreSQL: Schema, Index, Query Optimization". File này đi từ nền tảng (junior) tới nội tại và vận hành (senior), và mỗi khái niệm đều được neo vào schema thật của dự án flash-sale-golang ([db/schema.sql](../../db/schema.sql), 2897 dòng, snapshot `pg_dump` do Prisma sở hữu DDL) cùng các số đo EXPLAIN thật trong [khảo sát SP1c](../superpowers/research/2026-09-21-sp1c-khao-sat.md).

Mục tiêu khi đọc xong:

- Junior: giải thích được kiểu dữ liệu, khoá, ràng buộc, index B-tree, `EXPLAIN` vs `EXPLAIN ANALYZE`, vì sao tham số bind chống SQL injection.
- Middle: thiết kế index nhiều cột đúng thứ tự, đọc được plan, sửa phân trang OFFSET bằng keyset, chọn mức isolation và khoá dòng hợp lý, hiểu PgBouncer transaction mode phá vỡ gì.
- Senior: nói được MVCC, VACUUM, HOT, wraparound, generic vs custom plan, migration không downtime, partitioning, và vị trí của PostgreSQL trong kiến trúc EDR (PG giữ dữ liệu quan hệ, telemetry đi ClickHouse/Elasticsearch).

Cách dùng: đọc lần lượt, mỗi mục có "Câu hỏi nhanh tự kiểm" (đáp án ẩn trong `<details>`), làm thử trước khi mở. Các thí nghiệm EXPLAIN ở mục 12 nên chạy thật trên máy để có số liệu của chính mình khi phỏng vấn.

Quy ước trong file:

- "Đã đo" nghĩa là số liệu có trong tài liệu khảo sát của repo (đo trên DB dev, 50 005 dòng `product_view`). "Đề xuất" nghĩa là chưa làm, chưa đo.
- Tính năng phụ thuộc phiên bản luôn ghi phiên bản, ví dụ "(PG18+)". CI dự án chạy PostgreSQL 16.15, nên mọi tính năng PG17+ là kiến thức, không phải thứ dự án đang dùng.
- "spec §x" là [spec tổng của cuộc migrate](../superpowers/specs/2026-09-12-flash-sale-go-migration-design.md); "khảo sát dòng N" là số dòng trong [khảo sát SP1c](../superpowers/research/2026-09-21-sp1c-khao-sat.md); "dòng N" khi nói về index, bảng, constraint là số dòng trong `db/schema.sql`.
- "(chưa xác minh)" nghĩa là research notes chưa đọc được nguồn chính thức cho điểm đó; khi nói trong phỏng vấn, giữ đúng mức độ chắc chắn này.

Liên quan: [Kiến thức Go](02-kien-thuc-go.md), [Concurrency, mạng, TLS](04-concurrency-network-tls.md), [MQ và search](06-mq-search.md), [API, Auth, OWASP](07-api-auth-owasp.md), câu hỏi theo cấp ở [10-cau-hoi-junior.md](10-cau-hoi-junior.md), [11-cau-hoi-middle.md](11-cau-hoi-middle.md), [12-cau-hoi-senior.md](12-cau-hoi-senior.md).

## Mục lục

1. [Phiên bản PostgreSQL: 16, 17, 18, 19](#1-phiên-bản-postgresql-16-17-18-19)
2. [Thiết kế schema](#2-thiết-kế-schema)
3. [Index](#3-index)
4. [Query planner và EXPLAIN](#4-query-planner-và-explain)
5. [Các vấn đề tối ưu hay gặp và cách sửa](#5-các-vấn-đề-tối-ưu-hay-gặp-và-cách-sửa)
6. [Full-text search trong PostgreSQL](#6-full-text-search-trong-postgresql)
7. [Nội tại: MVCC, VACUUM, HOT, WAL, replication, TOAST](#7-nội-tại-mvcc-vacuum-hot-wal-replication-toast)
8. [Transaction và đồng thời](#8-transaction-và-đồng-thời)
9. [Partitioning](#9-partitioning)
10. [Kết nối và pool](#10-kết-nối-và-pool)
11. [Mở rộng và vị trí của PG trong kiến trúc EDR](#11-mở-rộng-và-vị-trí-của-pg-trong-kiến-trúc-edr)
12. [Phân tích schema dự án và 10 thí nghiệm EXPLAIN](#12-phân-tích-schema-dự-án-và-10-thí-nghiệm-explain)

---

## 1. Phiên bản PostgreSQL: 16, 17, 18, 19

### 1.1 Mốc thời gian (tính tới 19/12/2026)

| Bản | Phát hành | Ghi chú |
|---|---|---|
| PG16 | 2023 | CI dự án chạy `postgres:16.15` ([ci.yml](../../.github/workflows/ci.yml) dòng 54) |
| PG17 | 26/09/2024 | vacuum dùng ít bộ nhớ hơn tới 20x, `JSON_TABLE`, `MERGE ... RETURNING` |
| PG18 | 25/09/2025 | async I/O, B-tree skip scan, `uuidv7()`, virtual generated column mặc định |
| PG19 | 19/11/2026 | bản mới nhất, `docs/current` trên postgresql.org hiện là PG19 |

Điểm cần nói đúng khi phỏng vấn: "PostgreSQL mới nhất là 19, ra ngày 19/11/2026". Nhiều tài liệu cũ vẫn coi PG18 là bản hiện hành. PG19 bị trễ so với lịch thường lệ (tháng 9) và có khoảng 53 lần revert trong beta; một bài blog kỹ thuật (thứ cấp, 16/09/2026) khuyên PG18 là đích nâng cấp an toàn. Với một hệ thống EDR mới, chọn PG18 (đã có nhiều bản vá, ví dụ 18.6) hoặc PG19 sau vài bản vá nhỏ là lập luận hợp lý.

### 1.2 PG19 (11/2026): những gì đáng nhớ

- `REPACK` và `REPACK (CONCURRENTLY)`: lấy lại chỗ phình (bloat) và có thể sắp xếp lại bảng theo index mà không chặn đọc/ghi. Đây là thay thế cho `VACUUM FULL` và `CLUSTER` (hai lệnh cũ vẫn còn). Trước PG19, cộng đồng dùng extension `pg_repack` cho việc này.
- Autovacuum vacuum index song song (`autovacuum_max_parallel_workers`), hệ thống chấm điểm ưu tiên bảng (`pg_stat_autovacuum_scores`). Truy vấn thường có thể tự đặt cờ all-visible trên visibility map khi chạy, giúp index-only scan hiệu quả sớm hơn.
- Planner: tự đổi `NOT IN` thành anti-join khi chứng minh được không có NULL; eager aggregation (gộp trước khi join); extension `pg_plan_advice` (ngôn ngữ "plan advice") và `pg_stash_advice` (gắn advice theo query id, sửa plan chậm mà không phải sửa app).
- JIT tắt mặc định, vì ước lượng chi phí của JIT không đáng tin với nhiều workload.
- `INSERT ... ON CONFLICT DO SELECT ... RETURNING`: "get or create" trong một câu, trả dòng đã tồn tại.
- `WAIT FOR LSN` trên standby (hỗ trợ read-your-writes); bật logical replication không cần restart (`effective_wal_level`); `CREATE PUBLICATION ... FOR ALL SEQUENCES`, `EXCEPT`.
- `io_min_workers`/`io_max_workers` thay `io_workers`; `EXPLAIN (ANALYZE, IO)`; view `pg_stat_lock`, `pg_stat_recovery`; kiểm tra FK nhanh gần 2x khi bulk insert; LISTEN/NOTIFY scale tốt hơn; SNI phía server (`pg_hosts.conf`); bỏ RADIUS; cảnh báo sau khi xác thực md5.
- Không có kiểu index mới.
- Các tính năng bị revert khỏi PG19 (theo blog thứ cấp): SQL/PGQ (property graph), `ALTER TABLE MERGE/SPLIT PARTITION`, `UPDATE/DELETE FOR PORTION OF`, `GROUP BY ALL`, nested tracking trong `pg_stat_statements`, online data checksums.
- Mâu thuẫn nguồn cần biết: blog thứ cấp (16/09) nói "default TOAST compression lz4" đã bị revert, nhưng thông báo phát hành chính thức PG19 (19/11) liệt kê "TOAST mặc định nén lz4 khi build có LZ4". Ưu tiên thông báo chính thức, nhưng nếu bị hỏi thì nói thật là có hai nguồn khác nhau và cách chắc nhất là chạy `SHOW default_toast_compression;` trên máy thật.

### 1.3 PG18 (09/2025)

- Async I/O: `io_method` = `worker` | `io_uring` | `sync`, áp dụng cho seq scan, bitmap heap scan, vacuum; "tới 3x" trong một số kịch bản; thêm `io_combine_limit`, `io_max_combine_limit`. Thông báo PG19 nói `worker` là mặc định (notes chưa xác minh được giá trị mặc định trên trang release notes PG18).
- B-tree skip scan: index nhiều cột dùng được cả khi cột đầu không có điều kiện (hoặc chỉ có điều kiện không phải `=`), miễn có điều kiện hữu ích trên cột sau. Có lợi khi cột đầu có ít giá trị phân biệt (mục 3.3).
- Biến `OR` trên cùng cột thành mảng `= ANY` để quét index nhanh hơn; đổi một số `IN (VALUES ...)` thành `= ANY`; tự loại self-join thừa (`enable_self_join_elimination`); merge join dùng incremental sort; hash join nhanh hơn; tạo GIN song song (trước đó chỉ B-tree và BRIN).
- `uuidv7()` built-in và alias `uuidv4()` = `gen_random_uuid()`.
- Virtual generated column, và VIRTUAL là mặc định (muốn lưu phải ghi `STORED`); stored generated column được logical replicate.
- `RETURNING` có `OLD`/`NEW` cho INSERT/UPDATE/DELETE/MERGE.
- Temporal constraint: `WITHOUT OVERLAPS` cho PRIMARY KEY/UNIQUE, `PERIOD` cho FK.
- NOT NULL được lưu trong `pg_constraint` và có tên; `ALTER TABLE` đặt được `NOT VALID` cho NOT NULL; FK `NOT VALID` trên bảng partitioned.
- `EXPLAIN ANALYZE` tự kèm `BUFFERS`; `pg_upgrade` giữ planner statistics; data checksums bật mặc định ở `initdb`; md5 deprecated; OAuth 2.0 qua extension.
- Vacuum: eager freezing (`vacuum_max_eager_freeze_failure_rate`), `autovacuum_worker_slots`, `autovacuum_vacuum_max_threshold`.
- Không tương thích cần biết: `VACUUM`/`ANALYZE` mặc định xử lý cả bảng con kế thừa (dùng `ONLY` để giữ hành vi cũ); thay đổi cách xử lý viết tắt múi giờ.

### 1.4 PG17 (09/2024)

Vacuum dùng cấu trúc bộ nhớ mới, ít hơn tới 20x; truy vấn `IN` trên B-tree nhanh hơn; streaming I/O cho seq scan và ANALYZE; ghi WAL nhanh tới 2x khi đồng thời cao; tạo BRIN song song; `JSON_TABLE`; `MERGE ... RETURNING`; `COPY ... ON_ERROR`; incremental backup (`pg_basebackup` + `pg_combinebackup`); `pg_createsubscriber`; `sslnegotiation` (TLS trực tiếp với ALPN); role `pg_maintain`; `EXPLAIN (SERIALIZE, MEMORY)`; view `pg_wait_events`. `transaction_timeout` ra đời ở PG17 (chưa xác minh trên trang release notes, notes trích từ kiến thức nền).

### 1.5 PG16 (2023)

View `pg_stat_io`; parallel FULL/RIGHT hash join; SIMD cho xử lý ASCII/JSON; libpq `load_balance_hosts`; logical replication từ standby; cho phép HOT update khi chỉ cột có index BRIN thay đổi (chưa xác minh trên trang release notes, notes trích từ kiến thức nền).

### 1.6 Trong dự án

- CI: `image: postgres:16.15` ([ci.yml](../../.github/workflows/ci.yml) dòng 54). Job `integration` dựng schema thẳng từ `db/schema.sql` (spec §7.2).
- Hàm `public.uuid_generate_v7()` viết bằng plpgsql ([schema.sql](../../db/schema.sql) dòng 380-407), có comment "Replace với uuidv7() built-in khi nâng Postgres 18+" (dòng 415).
- Nói trong phỏng vấn: "Dự án em chạy PG16. Em biết PG18 có skip scan, uuidv7 built-in, async I/O; PG19 vừa ra tháng 11 có REPACK CONCURRENTLY, JIT tắt mặc định và ON CONFLICT DO SELECT. Nếu nâng cấp, em sẽ thay hàm uuid_generate_v7 tự viết bằng uuidv7() và kiểm lại các index nhiều cột có thể hưởng skip scan."

### Câu hỏi nhanh tự kiểm

1. PostgreSQL bản mới nhất tính tới 12/2026 là bản nào, ra ngày nào?
2. Kể ba tính năng PG18 có thể áp dụng ngay cho schema dự án.
3. Vì sao không nên khẳng định chắc "PG19 nén TOAST bằng lz4 mặc định"?
4. Lệnh nào thay `VACUUM FULL` mà không chặn ghi trong PG19?

<details><summary>Đáp án</summary>

1. PG19, phát hành 19/11/2026.
2. `uuidv7()` thay hàm plpgsql `uuid_generate_v7()`; skip scan cho các index như `notif_user_unread_idx (user_id, is_read, created_at DESC)` hay index bắt đầu bằng `status`; `EXPLAIN ANALYZE` tự có BUFFERS; GIN tạo song song cho `idx_pv_search_vector`.
3. Vì blog thứ cấp nói đã revert, còn thông báo chính thức liệt kê là có; cách chắc chắn là `SHOW default_toast_compression` trên server thật.
4. `REPACK (CONCURRENTLY)`.
</details>

Nguồn:
- https://postgresql.org/about/news/postgresql-19-released-3449
- https://postgresql.org/about/news/postgresql-18-released-3142/
- https://www.postgresql.org/docs/release/18/
- https://www.postgresql.org/docs/release/18.6/
- https://www.postgresql.org/about/press/presskit17/en
- https://www.postgresql.org/docs/release/17/
- https://www.postgresql.org/docs/release/16/
- https://www.snowflake.com/en/blog/engineering/postgresql-19-release-delay-feature-reverts/ (thứ cấp)

---

## 2. Thiết kế schema

### 2.1 Chuẩn hoá (normalization) từ 1NF tới BCNF

Chuẩn hoá là loại bỏ dư thừa để mỗi sự thật chỉ nằm ở một chỗ, nhờ đó tránh "update anomaly" (sửa chỗ này quên chỗ kia). Lấy ví dụ bảng đơn hàng "phẳng" ban đầu:

```
orders_flat(order_id, user_email, user_name, items, shop_id, shop_name, sku, qty, price)
-- items = "SKU1:2, SKU2:1"   (nhóm lặp trong một ô)
```

- **1NF** (First Normal Form): mỗi ô là giá trị nguyên tử, không có nhóm lặp. Ô `items = "SKU1:2, SKU2:1"` vi phạm 1NF. Tách thành một dòng cho mỗi item: `order_items(order_id, sku, qty, price)`.
- **2NF**: đã 1NF và không có phụ thuộc bộ phận vào một phần của khoá ghép. Nếu khoá của `order_items` là `(order_id, sku)` mà bảng còn chứa `product_name` (chỉ phụ thuộc `sku`), thì `product_name` phụ thuộc bộ phận. Đưa `product_name` sang bảng sản phẩm/SKU.
- **3NF**: đã 2NF và không có phụ thuộc bắc cầu qua cột không phải khoá. `orders(order_id, shop_id, shop_name)`: `shop_name` phụ thuộc `shop_id`, còn `shop_id` phụ thuộc `order_id`, nên `shop_name` phụ thuộc bắc cầu. Đưa `shop_name` về `shops`.
- **BCNF** (Boyce-Codd): mọi định thức (vế trái của một phụ thuộc hàm) phải là siêu khoá. Khác biệt với 3NF chỉ lộ ra khi có nhiều khoá ứng viên chồng nhau. Ví dụ kinh điển: `teaching(student, course, teacher)`, mỗi giáo viên chỉ dạy một môn (`teacher -> course`), nhưng `teacher` không phải siêu khoá, nên bảng ở 3NF mà chưa BCNF; tách thành `teacher_course(teacher, course)` và `student_teacher(student, teacher)`.

Quy tắc thực dụng: bảng ghi (source of truth) chuẩn hoá tới 3NF/BCNF; đường đọc nóng thì denormalize có chủ đích thành read model và chấp nhận đồng bộ trễ.

### 2.2 Khi nào denormalize: read model `catalog.product_view`

Dự án có ví dụ rất đẹp: `catalog.product_view` ([schema.sql](../../db/schema.sql) dòng 606-633) gom vào một dòng những thứ vốn nằm ở nhiều bảng: `shop_name` (từ shops), `min_price`/`max_price` (tổng hợp từ SKU), `total_stock`, `sku_count`, `avg_rating`, `review_count`, `sold_count`, thông tin flash sale, `category_path uuid[]` (danh sách tổ tiên của danh mục), `sku_attributes jsonb`, và `search_vector tsvector` sinh tự động.

Vì sao làm vậy: listing sản phẩm là đường đọc nhiều nhất; nếu mỗi trang phải JOIN products, shops, product_skus, inventories, reviews rồi GROUP BY để tính giá min và rating, chi phí mỗi request rất lớn. Read model biến listing thành một lần quét index trên một bảng.

Cái giá phải trả:

1. **Đồng bộ**: phía Nest có consumer `rebuild` cập nhật `product_view` qua RabbitMQ khi product thay đổi. Dữ liệu trễ vài trăm mili giây là chấp nhận được với listing, nhưng không chấp nhận được với tồn kho lúc checkout, nên checkout phải đọc bảng gốc.
2. **Chi phí ghi**: `product_view` có 12 index (10 index `idx_pv_*`, unique `product_view_slug_key`, và PK `product_view_pkey`). Mỗi lần cập nhật cột "nóng" như `sold_count` hay `avg_rating` phải ghi lại entry ở nhiều index (mục 7.4 về HOT).
3. **Drift**: spec §7.7 ghi rõ drift giữa rebuild và backfill chính là failure mode, nên chỉ giữ một câu `RebuildProductView`.

Câu nói gọn khi phỏng vấn: "Bảng ghi chuẩn hoá, read model denormalize cho đường đọc nóng, đồng bộ bằng sự kiện qua outbox và MQ; chỗ nào cần nhất quán mạnh thì đọc bảng gốc."

### 2.3 Khoá: natural vs surrogate, UUIDv4 vs UUIDv7 vs bigint identity

**Natural key** là khoá có nghĩa nghiệp vụ (email, mã SKU, số đơn hàng). **Surrogate key** là khoá vô nghĩa do hệ thống sinh (id số hoặc UUID). Thực tế nên dùng surrogate làm PK (không đổi khi nghiệp vụ đổi, FK gọn), và đặt UNIQUE trên natural key để giữ ràng buộc nghiệp vụ. Dự án làm đúng như vậy: PK là uuid, còn `users_email_key`, `products_slug_key`, `product_skus_sku_key`, `orders_order_number_key` là UNIQUE.

So sánh ba lựa chọn cho surrogate key:

| | bigint identity | UUIDv4 | UUIDv7 |
|---|---|---|---|
| Kích thước | 8 byte | 16 byte | 16 byte |
| Thứ tự | tăng dần | ngẫu nhiên | tăng theo thời gian (48 bit ms đầu) |
| Locality B-tree | tốt nhất, luôn chèn vào trang lá phải cùng | tệ, chèn rải rác | gần như bigint |
| Sinh ở app trước INSERT | khó (phải hỏi DB) | dễ | dễ |
| Lộ thông tin | lộ số lượng, đoán được id kế | không | lộ thời điểm tạo |
| Gộp dữ liệu nhiều nguồn | dễ đụng | không đụng | không đụng |

Vì sao UUIDv4 làm chậm B-tree: khoá ngẫu nhiên khiến mỗi INSERT rơi vào một trang lá bất kỳ, nên working set của index là toàn bộ index (không vừa cache), nhiều page split, và sau mỗi checkpoint lần chạm đầu tiên vào một trang phải ghi full-page image vào WAL. Khoá tăng dần luôn chèn vào trang lá ngoài cùng bên phải, chỉ vài trang "nóng" nằm trong cache. PG18 nêu lý do thêm `uuidv7()` là "better indexing and caching".

Identity column: dùng `GENERATED ALWAYS AS IDENTITY` (PG10+) thay `serial`; wiki "Don't Do This" khuyên vậy vì `serial` là sequence rời, quyền và ownership dễ rối.

```sql
CREATE TABLE audit_events (
  id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  agent_id   uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
```

**Trong dự án:**

- Đa số PK là `uuid DEFAULT public.uuid_generate_v7()` (34 cột có `DEFAULT public.uuid_generate_v7()`). Hàm plpgsql ([schema.sql](../../db/schema.sql) dòng 380-407) lấy 16 byte ngẫu nhiên của `gen_random_uuid()`, ghi đè 6 byte đầu bằng Unix ms từ `clock_timestamp()`, rồi đặt bit version 7 và variant. Đúng định dạng RFC 9562, nhưng trong cùng một mili giây thứ tự giữa các id là ngẫu nhiên (không đơn điệu tuyệt đối), vẫn đủ tốt cho locality.
- Go có package tự viết [internal/platform/uuidv7](../../internal/platform/uuidv7/uuidv7.go), port `v7()` của package npm `uuid` 14.0.0 mà ProductService của Nest dùng cho id sản phẩm: có trạng thái đơn điệu toàn tiến trình (msecs, seq), nên trong một tiến trình thì id tăng ngặt. Lý do không dùng `google/uuid` `NewV7`: cách đếm khác, sẽ làm lệch so với Nest.
- `platform.outbox_events.id`, `catalog.inventory_ledger.id`, `iam.permissions.id`, `iam.role_permissions.id` là bigint sequence (dòng 1447-1468).
- Ngoại lệ đáng chú ý: `search.search_log.id uuid DEFAULT gen_random_uuid()` (UUIDv4, dòng 1178), với PK `(id, created_at)` (dòng 1748). Bảng ghi nhiều nhất lại dùng khoá ngẫu nhiên đứng đầu PK, nên mỗi INSERT chèn ngẫu nhiên vào index PK của partition. Đây là điểm em nêu được khi bị hỏi "schema dự án có gì chưa tốt".

### 2.4 Kiểu dữ liệu

**Tiền: `numeric` chứ không phải `float`.** `real`/`double precision` là số dấu phẩy động IEEE 754, không biểu diễn chính xác được 0.1, cộng dồn sai số. `numeric(p,s)` chính xác tuyệt đối. Không dùng kiểu `money` (phụ thuộc locale `lc_monetary`, không lưu loại tiền tệ).

```sql
SELECT 0.1::float8 + 0.2::float8;      -- 0.30000000000000004
SELECT 0.1::numeric + 0.2::numeric;    -- 0.3
```

Dự án: `numeric(19,4)` cho mọi cột tiền; Go đọc bằng `shopspring/decimal` (đăng ký `pgxdecimal.Register` trong [pool.go](../../internal/platform/pg/pool.go) dòng 98). Self-test lúc boot kiểm `12345.6789::numeric(19,4)` phải round-trip đúng `"12345.6789"` ([selftest.go](../../internal/platform/pg/selftest.go)), vì sai codec chỉ biểu hiện trên một số connection, ngẫu nhiên, giữa lúc chạy.

**Thời điểm: `timestamptz` chứ không phải `timestamp`.** Đây là phần quan trọng nhất của mục kiểu dữ liệu với dự án này.

- `timestamp without time zone` là "ảnh chụp mặt đồng hồ": `2026-12-19 10:00:00` không nói đó là 10 giờ ở đâu. Nếu app lưu UTC vào đó, DB không hề biết đó là UTC.
- `timestamptz` lưu nội bộ là UTC (một thời điểm tuyệt đối), hiển thị theo `TimeZone` của phiên. Không tốn thêm byte (cả hai đều 8 byte).
- Chuyển đổi ngầm giữa hai kiểu dùng `TimeZone` của phiên. Ví dụ: `now()` trả `timestamptz`; so `cot_timestamp >= now() - interval '7 days'` khiến PG đổi cột `timestamp` sang `timestamptz` theo `TimeZone` phiên. Phiên đặt `Asia/Ho_Chi_Minh` thì cửa sổ lệch 7 giờ, không có lỗi nào báo.
- Tránh `timestamp(0)` vì làm tròn (có thể ra thời điểm tương lai nửa giây); tránh `BETWEEN` với thời gian, dùng `>= đầu AND < cuối`.

Dự án: **84 cột `timestamp(3) without time zone`, 0 cột `timestamptz`** (đếm bằng grep trên schema.sql), thêm `search.search_log.created_at timestamp(6) without time zone DEFAULT now()` (dòng 1186, cộng hai dòng tương ứng của hai partition). Nguyên nhân: Prisma map `DateTime` thành `timestamp(3)` mặc định trên PostgreSQL. Rủi ro: một backend ghi giờ local thay vì UTC là hỏng dữ liệu dùng chung với Nest. Dự án chặn bằng ba lớp:

1. [pg/selftest.go](../../internal/platform/pg/selftest.go): từ chối boot nếu `current_setting('TimeZone')` không phải `UTC` hoặc `Etc/UTC`, và kiểm `timestamp(3)` đọc về Go phải có `Location() == time.UTC`. Comment trong code nêu đúng ví dụ cửa sổ 7 ngày của `/search/popular` (NB-019).
2. [scripts/lint-no-time-now.sh](../../scripts/lint-no-time-now.sh): CI cấm `time.Now()` ngoài `internal/platform/clock`; code dùng `clock.NowUTC`.
3. Runbook yêu cầu container Go cùng TZ với Nest.

Sửa triệt để là chuyển sang `timestamptz` (mục 2.10 về expand-contract), nhưng đó là migration rewrite toàn bảng và Prisma phải đổi `@db.Timestamptz(3)`, nên để sau cutover.

**Chuỗi: `text` chứ không phải `varchar(n)`.** Trong PG, `varchar(n)` không nhanh hơn `text`; giới hạn tuỳ tiện chỉ gây lỗi production khi dữ liệu dài hơn dự kiến. `char(n)` đệm khoảng trắng, gần như không bao giờ nên dùng. Muốn giới hạn thì dùng `CHECK (length(x) <= n)` (đổi được mà không rewrite). Dự án phần lớn dùng `text`, riêng `search_log` dùng `character varying(200)`, `(64)`, `(20)`.

**`jsonb` vs `json`.** `json` lưu nguyên văn (giữ khoảng trắng, thứ tự key, key trùng), mỗi lần truy vấn phải parse lại. `jsonb` lưu dạng nhị phân đã phân rã: ghi chậm hơn chút, đọc và xử lý nhanh hơn nhiều, hỗ trợ GIN index, bỏ key trùng (giữ key cuối) và không giữ thứ tự key. Dự án dùng `jsonb` cho `product_view.sku_attributes`, `outbox_events.payload`, `idempotency_keys.response_body`. Lưu ý thú vị trong [idempotency.sql](../../db/query/platform/idempotency.sql): đọc `response_body::text` để dựng lại JSON đúng thứ tự key mà jsonb trả (vì Prisma cũng thấy thứ tự đó).

**Mảng.** `uuid[]` tiện cho denormalize và có GIN index, nhưng không có FK cho phần tử. Dự án: `product_view.category_path uuid[] DEFAULT ARRAY[]::uuid[] NOT NULL` + GIN `idx_pv_category_path`, truy vấn kiểu `category_path @> ARRAY[$1]::uuid[]`.

**Enum vs lookup table.**

| | `CREATE TYPE ... AS ENUM` | Bảng tra cứu + FK |
|---|---|---|
| Kích thước | 4 byte | tuỳ kiểu khoá |
| Thêm giá trị | `ALTER TYPE ... ADD VALUE` | INSERT |
| Xoá/đổi tên giá trị | không xoá được; đổi tên được | dễ |
| Metadata (mô tả, thứ tự hiển thị) | không | có cột tuỳ ý |
| Kiểm tra ở DB | có | có (FK) |

Dự án có 21 enum do Prisma tạo, tên quoted giữ hoa thường (ví dụ `platform."OutboxStatus"` với `'PENDING','PUBLISHED','FAILED'`, dòng 237-241). Hệ quả thực tế ở Go: pgx phải `LoadType` từng enum theo tên đã quote, vì PG fold identifier không quote về chữ thường; không quote thì luôn "does not exist" ([pool.go](../../internal/platform/pg/pool.go) dòng 100-110). OID enum khác nhau giữa môi trường nên phải tra theo tên trên từng connection.

**Generated column.** Cột tính từ cột khác, chỉ dùng hàm IMMUTABLE, không subquery. PG12-17 chỉ có `STORED`; PG18+ có `VIRTUAL` và VIRTUAL là mặc định. Giới hạn của VIRTUAL: không index được, không logical replicate được, biểu thức chỉ được dùng hàm và kiểu built-in. Có báo cáo lỗi kết quả sai với virtual column trên v18 (BUG #19812). Dự án: `search_vector tsvector GENERATED ALWAYS AS (to_tsvector('simple', immutable_unaccent(coalesce(name,'')) || ' ' || immutable_unaccent(coalesce(shop_name,'')))) STORED` (dòng 626). Cột này BẮT BUỘC là STORED: nó dùng hàm do người dùng định nghĩa (`catalog.immutable_unaccent`) và cần GIN index, hai thứ virtual column không cho.

### 2.5 Ràng buộc (constraints)

| Loại | Tác dụng | Ghi chú |
|---|---|---|
| PRIMARY KEY | duy nhất + NOT NULL, tự tạo unique B-tree | mỗi bảng một PK |
| UNIQUE | duy nhất, tự tạo unique index | NULL mặc định coi là khác nhau; PG15+ `NULLS NOT DISTINCT` |
| FOREIGN KEY | toàn vẹn tham chiếu | PG KHÔNG tự tạo index cho cột phía con |
| CHECK | biểu thức trên một dòng phải đúng | không deferrable |
| NOT NULL | cấm NULL | PG18 có tên trong `pg_constraint` |
| EXCLUDE | không có hai dòng nào thoả toán tử với nhau | ví dụ chống trùng khoảng thời gian |

CHECK constraint là "lưới an toàn cuối" cho bất biến nghiệp vụ: dù code ở Nest hay Go có bug, DB vẫn từ chối dữ liệu sai. Dự án có 18 CHECK viết tay (spec §7.2), ví dụ:

```sql
-- catalog.product_reviews (dòng 579)
CONSTRAINT product_reviews_rating_check CHECK (((rating >= 1) AND (rating <= 5)))

-- marketing.coupons (dòng 854-855)
CONSTRAINT chk_shipping_no_shop CHECK ((NOT ((kind = 'SHIPPING') AND (shop_id IS NOT NULL))))
CONSTRAINT chk_usage_count_lte_limit CHECK (((usage_limit = 0) OR (usage_count <= usage_limit)))

-- marketing.flash_sale_campaigns (dòng 877-880)
CONSTRAINT flash_sale_campaigns_time_range_chk CHECK ((start_time < end_time))

-- marketing.flash_sale_items (dòng 898-901): chống bán vượt ở tầng DB
CONSTRAINT flash_sale_items_allocated_stock_nonneg_chk CHECK ((allocated_stock >= 0))
CONSTRAINT flash_sale_items_sold_count_nonneg_chk CHECK ((sold_count >= 0))
CONSTRAINT flash_sale_items_sold_le_allocated_chk CHECK ((sold_count <= allocated_stock))

-- trading.payments (dòng 1371-1373)
CONSTRAINT chk_payment_refunded_lte_amount CHECK ((refunded_amount <= amount))

-- platform.feature_flags (dòng 998-999)
CONSTRAINT feature_flags_name_format_check CHECK (((name)::text ~ '^[a-z][a-z0-9_]{2,63}$'))
CONSTRAINT feature_flags_rollout_percentage_check CHECK (((rollout_percentage >= 0) AND (rollout_percentage <= 100)))
```

Một quan sát phản biện: bảng `catalog.inventories` (dòng 468) có `total_stock`, `reserved_stock`, `flash_sale_stock`, `flash_sale_reserved`, `flash_sale_sold` nhưng không có CHECK nào (ví dụ `reserved_stock <= total_stock`, các cột `>= 0`). Bất biến tồn kho hiện chỉ dựa vào code (CAS `UPDATE ... WHERE ... RETURNING`). Đây là ứng viên thêm CHECK bằng `NOT VALID` rồi `VALIDATE` (mục 2.10).

**EXCLUDE**: ví dụ chống đặt phòng trùng giờ:

```sql
CREATE EXTENSION IF NOT EXISTS btree_gist;  -- cần cho toán tử = trên cột thường trong GiST
CREATE TABLE bookings (
  room_id int NOT NULL,
  during  tstzrange NOT NULL,
  EXCLUDE USING gist (room_id WITH =, during WITH &&)
);
```

PG18 thêm cú pháp `WITHOUT OVERLAPS` cho PK/UNIQUE làm việc này gọn hơn.

**DEFERRABLE**: `UNIQUE`, `PRIMARY KEY`, `FOREIGN KEY`, `EXCLUDE` có thể khai `DEFERRABLE INITIALLY DEFERRED` để kiểm ở COMMIT thay vì sau mỗi câu. CHECK và NOT NULL thì không deferrable. Dùng khi phải đổi chỗ hai giá trị unique (ví dụ hoán đổi `position` của hai ảnh) hoặc chèn hai bảng tham chiếu vòng nhau trong một tx.

```sql
ALTER TABLE product_images
  ADD CONSTRAINT uq_img_pos UNIQUE (product_id, position) DEFERRABLE INITIALLY IMMEDIATE;

BEGIN;
SET CONSTRAINTS uq_img_pos DEFERRED;
UPDATE product_images SET position = 2 WHERE id = 'a';
UPDATE product_images SET position = 1 WHERE id = 'b';
COMMIT;  -- kiểm unique ở đây
```

Lưu ý: unique deferrable không dùng làm conflict target cho `ON CONFLICT` được.

### 2.6 Soft delete

Dự án dùng `deleted integer DEFAULT 0 NOT NULL` (0/1) trên `product_view`, `products`, `shops`, `users`, `campaigns`, `coupons`, `file_references` (dòng 610, 648, 701, 809, 827, 847, 1058). Các index listing đặt `deleted` ở vị trí thứ hai (`idx_pv_listing (status, deleted, created_at DESC, id DESC)`) hoặc dùng partial `WHERE status = 1 AND deleted = 0` (`idx_pv_sold_count`).

Mẫu chuẩn cần biết:

```sql
-- Partial index chỉ chứa dòng còn sống: nhỏ hơn, nhanh hơn
CREATE INDEX ON catalog.products (shop_id, created_at DESC) WHERE deleted = 0;

-- Partial UNIQUE: cho phép "tạo lại" slug sau khi xoá mềm
CREATE UNIQUE INDEX ux_products_slug_alive ON catalog.products (slug) WHERE deleted = 0;
```

Dự án hiện dùng UNIQUE không partial (`products_slug_key`, `users_email_key`, `shops_owner_id_key`), nên bản ghi đã xoá mềm vẫn giữ slug/email. Có thể đó là ý đồ nghiệp vụ (không cho dùng lại email), nên khi nói thì nêu như một câu hỏi thiết kế, không phải lỗi chắc chắn.

Nhược điểm soft delete: mọi truy vấn phải nhớ `deleted = 0` (quên là lộ dữ liệu đã xoá); FK không biết dòng cha đã "xoá"; bảng phình. Thay thế: bảng archive, hoặc cột `deleted_at timestamptz` (biết lúc xoá, partial index `WHERE deleted_at IS NULL`).

Vì sao dự án không dùng GORM mà dùng sqlc + pgx: spec §3 (D5) ghi GORM gãy do zero-value skipping, nghĩa là GORM bỏ qua field có giá trị 0 khi build WHERE từ struct, nên `deleted = 0`, `status = 1`... rất dễ bị bỏ mất. Đây là câu chuyện hay để nói khi bị hỏi "sao không dùng ORM".

### 2.7 Dữ liệu phân cấp (cây)

| Mô hình | Lưu | Đọc con cháu | Di chuyển nhánh | Ghi chú |
|---|---|---|---|---|
| Adjacency list | `parent_id` | recursive CTE | sửa 1 dòng | đơn giản, đọc sâu đắt |
| Closure table | mọi cặp (tổ tiên, con cháu, depth) | 1 câu WHERE | xoá/chèn nhiều dòng | đọc rất nhanh, tốn chỗ O(n*depth) |
| Materialized path / `ltree` | đường dẫn `a.b.c` | `<@` với GiST | sửa đường dẫn cả nhánh | gọn, cần extension |
| Nested set | left/right | range | đánh số lại nhiều | gần như không dùng cho cây hay đổi |

Recursive CTE trên adjacency list:

```sql
WITH RECURSIVE sub AS (
  SELECT id, parent_id, 0 AS depth FROM catalog.categories WHERE id = $1
  UNION ALL
  SELECT c.id, c.parent_id, s.depth + 1
  FROM catalog.categories c JOIN sub s ON c.parent_id = s.id
)
SELECT * FROM sub;
```

`ltree`:

```sql
CREATE EXTENSION ltree;
CREATE TABLE cats (id serial PRIMARY KEY, path ltree NOT NULL);
CREATE INDEX ON cats USING gist (path);
SELECT * FROM cats WHERE path <@ 'electronics.phones';   -- mọi con cháu
```

**Trong dự án: dùng cả hai.** `catalog.categories.parent_id` (adjacency, index `categories_parent_id_position_idx`) và closure table `catalog.category_closures(ancestor_id, descendant_id, depth)` với PK `(ancestor_id, descendant_id)` (dòng 1492) và index `category_closures_descendant_id_depth_idx (descendant_id, depth)` (dòng 1864). Hai index phục vụ hai chiều đọc:

- Con cháu của X: `WHERE ancestor_id = $1 AND depth > 0 ORDER BY depth` dùng PK (cột đầu là `ancestor_id`).
- Breadcrumb của X: `WHERE descendant_id = $1 ORDER BY depth DESC` dùng index `(descendant_id, depth)`, quét ngược là ra đúng thứ tự.

Các câu ghi trong [db/query/catalog/category.sql](../../db/query/catalog/category.sql):

- Chèn node mới (dòng 75-85): tự trỏ depth 0, rồi chép closure của cha với `depth + 1`.
- Di chuyển nhánh (dòng 114-131): xoá các cặp "tổ tiên ngoài nhánh, con cháu trong nhánh", rồi chèn `CROSS JOIN` giữa tổ tiên của cha mới và con cháu của node, `depth = super.depth + sub.depth + 1`.
- Khoá cây bằng `pg_advisory_xact_lock(hashtext(...))` ([pg/lock.go](../../internal/platform/pg/lock.go), mục 8.6) để hai lần move đồng thời không làm hỏng closure.

Hai điểm phản biện nhỏ trong file này, dùng được khi bị hỏi sâu: `MoveDeleteOuterClosures` dùng `NOT IN (subquery)` (an toàn vì cột là NOT NULL, nhưng trước PG19 không được đổi thành anti-join, mục 5.1), và `MoveRecomputeLevels` (dòng 133-146) GROUP BY trên toàn bộ closure table mỗi lần move, chi phí tăng theo kích thước cả cây chứ không chỉ nhánh bị move.

### 2.8 Multi-tenancy (liên quan EDR)

Sản phẩm EDR thường phục vụ nhiều khách hàng (tenant), hoặc bản on-premise một tenant. Ba phương án:

| | Chung bảng + `tenant_id` | Schema per tenant | Database per tenant |
|---|---|---|---|
| Cách ly | logic (RLS) | trung bình | mạnh |
| Số tenant | rất nhiều | vài trăm (catalog phình) | ít |
| Migration | một lần | N lần | N lần |
| Truy vấn chéo tenant | dễ | khó | rất khó |
| Rủi ro | quên lọc `tenant_id` là rò dữ liệu | search_path sai | vận hành nặng |

Row Level Security (RLS):

```sql
ALTER TABLE agents ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON agents
  USING (tenant_id = current_setting('app.tenant_id')::uuid);

-- Trong mỗi transaction của request:
BEGIN;
SELECT set_config('app.tenant_id', $1, true);   -- true = chỉ trong tx, tương đương SET LOCAL
SELECT * FROM agents;                            -- tự lọc theo tenant
COMMIT;
```

Bẫy quan trọng: qua PgBouncer transaction mode, `SET app.tenant_id = ...` cấp phiên bị cấm (phiên server có thể thuộc client khác ở tx sau), nên phải dùng `SET LOCAL` hoặc `set_config(..., true)` bên trong tx. Ngoài ra role sở hữu bảng mặc định bỏ qua RLS (cần `FORCE ROW LEVEL SECURITY` nếu app chạy bằng owner). Mọi index nên có `tenant_id` làm cột đầu. Khi tenant rất nhiều và dữ liệu lớn, Citus phân tán theo `tenant_id` (distribution column).

Dự án flash-sale không có multi-tenancy (một marketplace), nên đây là kiến thức, không phải kinh nghiệm dự án.

### 2.9 Migration an toàn

Câu hỏi senior kinh điển: "Đổi schema bảng 100 triệu dòng đang chạy production thế nào?"

**Lock level của các lệnh DDL hay gặp:**

| Lệnh | Lock bảng | Rewrite? |
|---|---|---|
| `ADD COLUMN` nullable, không default | ACCESS EXCLUSIVE (rất ngắn) | không |
| `ADD COLUMN ... DEFAULT <hằng hoặc STABLE>` (PG11+) | ACCESS EXCLUSIVE (ngắn) | không (fast default) |
| `ADD COLUMN ... DEFAULT clock_timestamp()` (volatile) | ACCESS EXCLUSIVE | có |
| `ALTER COLUMN TYPE` | ACCESS EXCLUSIVE | thường có (trừ binary-coercible, ví dụ tăng `varchar(n)`) |
| `SET NOT NULL` | ACCESS EXCLUSIVE | không, nhưng quét bảng (trừ khi đã có CHECK `IS NOT NULL` hợp lệ, PG12+) |
| `ADD CONSTRAINT ... CHECK/FK NOT VALID` | ngắn | không quét |
| `VALIDATE CONSTRAINT` | SHARE UPDATE EXCLUSIVE (không chặn ghi) | quét |
| `ADD FOREIGN KEY` | SHARE ROW EXCLUSIVE | quét (nếu không NOT VALID) |
| `CREATE INDEX` | SHARE (chặn ghi) | build |
| `CREATE INDEX CONCURRENTLY` | SHARE UPDATE EXCLUSIVE | build 2 lần quét |

Bẫy hay hỏi: "Thêm cột `NOT NULL DEFAULT now()` vào bảng 100 triệu dòng có khoá lâu không?" Không: `now()` là STABLE (cùng giá trị trong một tx), nên PG11+ lưu giá trị mặc định trong catalog (fast default), không rewrite. Đổi thành `clock_timestamp()` (volatile) thì rewrite toàn bảng.

**Hàng đợi lock (lock queue):** một lệnh đang chờ ACCESS EXCLUSIVE sẽ chặn mọi lệnh đến sau, kể cả SELECT thường. Nếu bảng đang có một tx dài giữ ACCESS SHARE, lệnh `ALTER TABLE` (dù chỉ cần lock vài mili giây) xếp hàng, và toàn bộ traffic xếp hàng sau nó: sự cố "migration nhỏ làm sập API". Luôn đặt `lock_timeout` ngắn và retry:

```sql
SET lock_timeout = '3s';
ALTER TABLE trading.orders ADD COLUMN note text;   -- fail nhanh nếu không lấy được lock, retry sau
```

**Thêm NOT NULL không quét bảng dưới khoá nặng:**

```sql
ALTER TABLE t ADD CONSTRAINT t_col_nn CHECK (col IS NOT NULL) NOT VALID;  -- tức thì
ALTER TABLE t VALIDATE CONSTRAINT t_col_nn;    -- quét, nhưng chỉ SHARE UPDATE EXCLUSIVE
ALTER TABLE t ALTER COLUMN col SET NOT NULL;   -- PG12+ thấy CHECK hợp lệ nên không quét lại
ALTER TABLE t DROP CONSTRAINT t_col_nn;
```

**Index không chặn ghi:**

```sql
SET lock_timeout = '5s';
CREATE INDEX CONCURRENTLY idx_refund_order ON trading.refund_requests (order_id);
-- Kiểm hợp lệ:
SELECT indexrelid::regclass, indisvalid FROM pg_index WHERE indexrelid = 'idx_refund_order'::regclass;
-- Nếu fail: index INVALID vẫn nằm đó và vẫn tốn chi phí ghi
DROP INDEX CONCURRENTLY idx_refund_order;
```

`CREATE INDEX CONCURRENTLY` không chạy được trong transaction block, quét bảng hai lần, và phải chờ mọi tx có snapshot cũ kết thúc: một tx dài làm nó treo. Theo dõi tiến độ bằng `pg_stat_progress_create_index`. `REINDEX CONCURRENTLY` có từ PG12.

**Expand-contract** cho đổi tên cột hoặc đổi kiểu (ví dụ `timestamp` sang `timestamptz`):

1. Expand: thêm cột mới nullable `created_at_tz timestamptz`.
2. Code mới ghi cả hai cột (hoặc trigger đồng bộ).
3. Backfill theo lô nhỏ, mỗi lô một tx ngắn:
   ```sql
   UPDATE trading.orders SET created_at_tz = created_at AT TIME ZONE 'UTC'
   WHERE id IN (SELECT id FROM trading.orders WHERE created_at_tz IS NULL LIMIT 5000);
   ```
4. Code đọc cột mới.
5. Ngừng ghi cột cũ.
6. Contract: drop cột cũ (và đổi tên nếu cần).

Mỗi bước tương thích ngược với bản code đang chạy. Đây chính là tinh thần strangler mà dự án làm ở tầng HTTP: Nest và Go chạy song song trên cùng một DB, nên mọi thay đổi schema phải tương thích cả hai backend.

**Trong dự án:** Prisma sở hữu DDL, Go không chạy migration. CI có pipeline snapshot: dựng PG 16.15 tạm, `prisma migrate deploy`, `pg_dump -s`, lọc, so `git diff --exit-code db/schema.sql`, rồi `make sqlc-drift` ([ADR-002](../adr/002-pipeline-snapshot-ddl.md), spec §7.2). Nest thêm migration mà chưa chạy pipeline thì build Go đỏ. Spec cũng cảnh báo không dùng `prisma migrate diff --from-empty` vì nó bỏ mất toàn bộ phần viết tay: `search_vector`, partition `search_log`, `uuid_generate_v7()`, `immutable_unaccent`, partial unique `ux_product_images_main`, 18 CHECK.

### Câu hỏi nhanh tự kiểm

1. Bảng `orders(id, shop_id, shop_name)` vi phạm dạng chuẩn nào, vì sao?
2. Vì sao UUIDv4 làm PK khiến INSERT chậm dần khi bảng lớn?
3. Dự án có bao nhiêu cột `timestamptz`? Rủi ro cụ thể là gì và đã chặn bằng gì?
4. Vì sao `search_vector` của `product_view` không thể là virtual generated column?
5. Thêm cột `NOT NULL DEFAULT now()` vào bảng lớn có rewrite không? Còn `DEFAULT gen_random_uuid()`?
6. Một lệnh `ALTER TABLE` chỉ cần lock 10 ms làm API treo 2 phút. Giải thích.

<details><summary>Đáp án</summary>

1. 3NF: `shop_name` phụ thuộc bắc cầu `id -> shop_id -> shop_name`.
2. Khoá ngẫu nhiên chèn vào trang lá bất kỳ: working set index không vừa cache, nhiều page split, nhiều full-page image trong WAL sau checkpoint.
3. 0 cột (84 cột `timestamp(3)` không múi giờ). Rủi ro: phiên có TimeZone khác UTC làm so sánh với `now()` lệch offset, hoặc một backend ghi giờ local. Chặn bằng `pg.SelfTest` (TimeZone phải UTC, timestamp đọc về phải UTC), lint cấm `time.Now()`, runbook TZ container.
4. Vì nó dùng hàm do người dùng định nghĩa (`immutable_unaccent`) và cần GIN index; virtual column không cho cả hai.
5. `now()` là STABLE nên PG11+ dùng fast default, không rewrite. `gen_random_uuid()` volatile nên rewrite.
6. Lock queue: `ALTER` chờ ACCESS EXCLUSIVE sau một tx dài, mọi câu đến sau (kể cả SELECT) xếp hàng sau `ALTER`. Sửa: `lock_timeout` ngắn + retry, tìm và xử lý tx dài trước.
</details>

Nguồn:
- https://en.wikipedia.org/wiki/Database_normalization (thứ cấp)
- https://wiki.postgresql.org/wiki/Don't_Do_This
- https://www.postgresql.org/docs/current/sql-createtable.html
- https://www.rfc-editor.org/rfc/rfc9562
- https://www.postgresql.org/docs/current/datatype-uuid.html
- https://www.postgresql.org/docs/current/datatype-numeric.html
- https://www.postgresql.org/docs/current/datatype-datetime.html
- https://www.postgresql.org/docs/current/datatype-character.html
- https://www.postgresql.org/docs/current/datatype-json.html
- https://www.postgresql.org/docs/current/datatype-enum.html
- https://www.postgresql.org/docs/current/arrays.html
- https://www.postgresql.org/docs/current/ddl-generated-columns.html
- https://www.postgresql.org/docs/current/ddl-constraints.html
- https://www.postgresql.org/docs/current/indexes-partial.html
- https://www.postgresql.org/docs/current/queries-with.html
- https://www.postgresql.org/docs/current/ltree.html
- https://www.postgresql.org/docs/current/ddl-rowsecurity.html
- https://www.pgbouncer.org/features.html
- https://www.postgresql.org/docs/current/sql-altertable.html
- https://www.postgresql.org/docs/current/sql-createindex.html#SQL-CREATEINDEX-CONCURRENTLY
- https://www.postgresql.org/docs/current/explicit-locking.html
- https://www.prisma.io/docs/orm/reference/prisma-schema-reference

---

## 3. Index

### 3.1 Index là gì và khi nào không giúp

Index là cấu trúc dữ liệu phụ giúp tìm dòng mà không phải đọc cả bảng (heap). Đổi lại: tốn đĩa, tốn RAM cache, và mọi INSERT/UPDATE/DELETE phải cập nhật index. PG có các loại: B-tree (mặc định), Hash, GiST, SP-GiST, GIN, BRIN, cộng extension `bloom`.

Index KHÔNG giúp (hoặc planner cố ý không dùng) khi:

- Bảng nhỏ (vài trang): seq scan đọc tuần tự rẻ hơn nhảy qua index.
- Độ chọn lọc thấp: điều kiện khớp phần lớn bảng (ví dụ `enabled = true` khi 95% dòng là true). Lúc đó seq scan đúng là rẻ hơn, planner chọn seq scan là đúng chứ không phải lỗi.
- Có hàm hoặc ép kiểu trên cột (`lower(email) = ...`, `date(created_at) = ...`) mà không có expression index.
- `LIKE '%abc'` (wildcard đầu) với B-tree.
- Thứ tự cột index không khớp điều kiện (mục 3.3).
- Statistics cũ khiến planner ước lượng sai.

### 3.2 B-tree bên trong

B-tree của PG là biến thể Lehman-Yao của B+tree:

```
                 [root: 50 | 120]
               /        |         \
     [10|25|40]    [60|80|100]    [130|...]      <- trang nội (internal)
       /  |  \  
 [leaf: (10,tid) (11,tid) ... ] <-> [leaf ...] <-> [leaf ...]   <- trang lá nối 2 chiều
```

- Mỗi trang 8 kB. Trang lá chứa cặp (khoá, TID), TID (tuple identifier) trỏ tới vị trí dòng trong heap (số trang, số slot).
- Các trang lá nối với nhau hai chiều, nên quét range và quét ngược (`ORDER BY ... DESC` trên index ASC) đều được.
- **fillfactor**: B-tree mặc định 90 (chừa 10% mỗi trang lá cho chèn sau, giảm page split), heap mặc định 100. Index trên khoá tăng dần có thể để fillfactor cao; index trên cột cập nhật lung tung có thể hạ.
- **Deduplication** (PG13+): nhiều entry cùng khoá được gộp thành một "posting list" (khoá một lần + danh sách TID), giảm mạnh kích thước index có nhiều giá trị trùng (ví dụ `status`, `deleted`). **Bottom-up deletion** (PG14) giảm phình index do "version churn" (UPDATE không HOT tạo entry mới liên tục).
- Độ sâu cây thường 3-4 tầng cho hàng chục triệu dòng, nên một lần tìm là vài lần đọc trang.

B-tree phục vụ: `=`, `<`, `<=`, `>`, `>=`, `BETWEEN`, `IN`, `IS NULL`, `IS NOT NULL`, `ORDER BY` khớp thứ tự, `LIKE 'abc%'` (chỉ khi collation C hoặc opclass `text_pattern_ops`).

### 3.3 Index nhiều cột, leftmost prefix và skip scan (PG18)

Index `(a, b, c)` được sắp theo a, rồi b trong cùng a, rồi c trong cùng (a, b). Giống danh bạ sắp theo (họ, tên, đệm).

Quy tắc leftmost prefix: index phục vụ tốt khi có điều kiện trên các cột đầu. Cụ thể, điều kiện `=` trên các cột đầu cộng một điều kiện bất đẳng thức (range) trên cột đầu tiên không có `=` sẽ giới hạn phần index phải quét. Các điều kiện trên cột sau cột range chỉ được kiểm trong lúc quét (không thu hẹp vùng quét).

| Điều kiện trên index `(status, deleted, created_at DESC, id DESC)` | Dùng tốt? |
|---|---|
| `status = 1 AND deleted = 0 ORDER BY created_at DESC, id DESC LIMIT 21` | rất tốt, không cần sort, dừng sớm sau 21 dòng |
| `status = 1 AND deleted = 0 AND created_at < $1` | tốt (range trên cột thứ 3) |
| `status = 1 AND created_at < $1` | được một phần: thu hẹp theo status, `created_at` lọc trong lúc quét (PG18 skip scan có thể nhảy qua từng giá trị deleted) |
| `created_at < $1` (không có status) | trước PG18: thường không dùng; PG18: skip scan nếu `status` ít giá trị |
| `deleted = 0` | tương tự, cần skip scan |

Quy tắc thiết kế index nhiều cột (thực dụng):

1. Cột so sánh `=` có trong hầu hết truy vấn đứng trước.
2. Rồi tới cột ORDER BY, đúng chiều.
3. Cột range đặt cuối.
4. Thêm tie-breaker duy nhất (`id`) nếu dùng keyset pagination, để thứ tự toàn phần và index phục vụ trọn ORDER BY.
5. `INCLUDE` các cột hiển thị nếu muốn index-only scan.

"Equality trước, range sau" là quy tắc của use-the-index-luke (Markus Winand). Một index phục vụ cả WHERE lẫn ORDER BY giúp tránh sort và cho phép top-N dừng sớm.

**Skip scan (PG18+)**: index `(a, b)` dùng được cho `WHERE b = 5` bằng cách "nhảy" xuống cây một lần cho mỗi giá trị phân biệt của `a`. Chỉ có lợi khi `a` có ít giá trị phân biệt (mỗi giá trị là một lần nhảy). Nếu `a` là `user_id` với một triệu giá trị thì skip scan không cứu được. Không được hiểu skip scan là "từ nay không cần quan tâm thứ tự cột".

**Trong dự án:** `idx_pv_listing ON catalog.product_view (status, deleted, created_at DESC, id DESC)` ([schema.sql](../../db/schema.sql) dòng 1892) đúng mẫu: hai cột `=`, rồi cột sort, rồi tie-breaker `id`. Đã đo: trang 1 sort recent là Index Scan 21 dòng, 0,07 ms ([khảo sát](../superpowers/research/2026-09-21-sp1c-khao-sat.md) dòng 560).

Ngược lại, `idx_pv_category (category_id, status, deleted, created_at DESC)` (dòng 1871), `idx_pv_shop (shop_id, status, deleted, created_at DESC)` (dòng 1920), `idx_pv_price (status, deleted, min_price)` (dòng 1906) và `idx_pv_popular (status, deleted, avg_rating DESC, review_count DESC)` (dòng 1899) đều thiếu tie-breaker `id`, trong khi mọi ORDER BY của listing kết thúc bằng `id DESC`. Hệ quả đã đo: price_asc trang 1 là "Index Scan idx_pv_price + Incremental Sort" (0,37 ms, dòng 1345 của khảo sát) thay vì Index Scan thuần.

### 3.4 ASC/DESC, NULLS FIRST/LAST

- Mặc định index là `ASC NULLS LAST`. Khai `DESC` thì mặc định thành `NULLS FIRST`.
- B-tree quét được hai chiều, nên index `(a)` phục vụ cả `ORDER BY a` và `ORDER BY a DESC`. Khai `DESC` chỉ cần khi trộn chiều, ví dụ `ORDER BY a ASC, b DESC` cần index `(a ASC, b DESC)` (hoặc `(a DESC, b ASC)` quét ngược).
- `NULLS` phải khớp: `ORDER BY avg_rating DESC NULLS LAST` không dùng được index `(avg_rating DESC)` (vốn NULLS FIRST) để tránh sort.

**Bug thật trong dự án: `idx_pv_popular` và NULL đứng đầu.** Sort "popular" là `avg_rating DESC, review_count DESC, id DESC` không có mệnh đề NULLS. `avg_rating numeric(3,2)` nullable, và `DESC` mặc định NULLS FIRST, nên sản phẩm chưa có đánh giá nào (rating NULL) lại đứng ĐẦU danh sách "phổ biến". Khảo sát xác nhận ("Không có mệnh đề NULLS nên sản phẩm chưa có rating đứng ĐẦU", dòng 621). Tệ hơn về hiệu năng: trên dev 50 007/50 008 dòng có rating NULL, nên mọi dòng có cùng tiền tố `(NULL, 0)`; index không có `id` nên Incremental Sort phải đọc trọn một "nhóm" 50 005 dòng để lấy top 21: popular trang 1 mất 29,3 ms (dòng 563) so với 0,07 ms của recent. Vì hợp đồng đóng băng (port nguyên), Go giữ đúng thứ tự này. Sửa sau cutover: index `(status, deleted, avg_rating DESC NULLS LAST, review_count DESC, id DESC)` và ORDER BY cùng NULLS LAST, hoặc `avg_rating NOT NULL DEFAULT 0`.

### 3.5 Index-only scan, visibility map và INCLUDE

Index scan thường: tìm trong index ra TID, rồi đọc heap để lấy cột còn lại và kiểm tra dòng có "nhìn thấy được" với snapshot hiện tại không (MVCC, mục 7.1). Index-only scan bỏ được bước đọc heap khi:

1. Mọi cột truy vấn cần đều nằm trong index, và
2. Trang heap tương ứng được đánh dấu all-visible trong **visibility map** (một bản đồ bit mỗi trang heap, VACUUM cập nhật). Nếu trang chưa all-visible, PG vẫn phải đọc heap để kiểm visibility; EXPLAIN hiện `Heap Fetches: N`.

```sql
CREATE INDEX idx_orders_user_cover ON trading.orders (user_id, created_at DESC)
  INCLUDE (status, total_amount);
-- SELECT status, total_amount FROM trading.orders WHERE user_id = $1 ORDER BY created_at DESC LIMIT 20
-- có thể thành Index Only Scan
```

`INCLUDE` (PG11+) thêm cột "payload" vào trang lá: không dùng để tìm, không tham gia ràng buộc unique, không làm cây sâu thêm ở trang nội. Dùng khi muốn index-only scan mà không muốn đưa cột vào khoá.

Heap Fetches cao trên bảng hay cập nhật nghĩa là vacuum chưa theo kịp. PG19: truy vấn thường có thể tự đặt cờ all-visible, giúp index-only scan hiệu quả sớm hơn.

### 3.6 Partial index

Partial index chỉ chứa các dòng thoả một `WHERE`. Nhỏ hơn, cập nhật rẻ hơn (dòng không thoả không cần entry), và hợp với dữ liệu lệch (ví dụ chỉ 1% đơn PENDING).

Planner chỉ dùng partial index khi chứng minh được điều kiện truy vấn suy ra predicate của index. Phép chứng minh gần như so khớp nguyên văn, và tham số bind trong generic plan có thể làm planner không chứng minh được.

**Trong dự án (đều có trong [schema.sql](../../db/schema.sql)):**

| Index | Dòng | Ý nghĩa |
|---|---|---|
| `idx_pv_flash (status, deleted, created_at DESC) WHERE is_flash_sale = true` | 1885 | listing flash sale, đã đo 0,03-0,05 ms |
| `idx_pv_sold_count (sold_count DESC) WHERE status = 1 AND deleted = 0` | 1934 | top bán chạy, chỉ sản phẩm còn sống |
| `outbox_pending_idx (created_at) WHERE status = 'PENDING'` | 2368 | hàng đợi outbox: index chỉ chứa việc còn tồn, nhỏ dù bảng lớn |
| `idx_coupons_platform_kind (kind, campaign_id) WHERE shop_id IS NULL` | 2179 | coupon của sàn |
| `idx_coupons_shop_kind (shop_id, kind) WHERE shop_id IS NOT NULL` | 2186 | coupon của shop |
| `idx_search_log_zero (created_at) WHERE result_count = 0` | 2375 | phân tích truy vấn không ra kết quả |

**Câu chuyện thật về partial index và kiểu plan** (khảo sát dòng 574, 911, 984): với `plan_cache_mode = force_generic_plan`, điều kiện `is_flash_sale = $3` KHÔNG dùng được `idx_pv_flash` (rơi về `idx_pv_listing` + Filter), vì lúc lập generic plan planner không biết `$3` là true. Custom plan thì dùng được. Viết literal `is_flash_sale = true` thì dùng được ở cả hai chế độ. Vì vậy Go viết literal true/false (tập giá trị đóng, không phải input tự do) trong [productview/store_dynamic.go](../../internal/catalog/productview/store_dynamic.go) (comment ở dòng 131-132 nói rõ lý do). Pool Go dùng `QueryExecModeCacheDescribe` (unnamed statement, luôn custom plan) nên thực tế bind `$3` cũng dùng được index, nhưng literal làm hành vi không phụ thuộc chế độ plan.

### 3.7 Partial UNIQUE: bất biến nghiệp vụ trong DB

```sql
-- schema.sql dòng 2081: mỗi sản phẩm tối đa một ảnh chính
CREATE UNIQUE INDEX ux_product_images_main ON catalog.product_images (product_id) WHERE (is_main = true);

-- schema.sql dòng 2585: mỗi nhóm thanh toán tối đa một payment PENDING
CREATE UNIQUE INDEX uq_one_pending_payment_per_group ON trading.payments (group_id)
  WHERE (status = 'PENDING'::trading."PaymentStatus");
```

Đây là cách mạnh nhất để chặn race "hai request cùng đặt ảnh chính" hoặc "tạo hai payment pending": dù code có bug hay hai backend chạy song song, DB trả lỗi `23505 unique_violation` cho dòng thứ hai. Không cần khoá ứng dụng.

Một điểm đáng hỏi lại: `uniq_refund_request_active ON trading.refund_requests (order_id, status)` (dòng 2578) có tên "active" nhưng KHÔNG partial. Hệ quả: một đơn không thể có hai yêu cầu hoàn tiền cùng trạng thái `REJECTED` (hay `CANCELLED`). Nếu ý đồ là "mỗi đơn chỉ một yêu cầu đang mở" thì đúng ra phải là `UNIQUE (order_id) WHERE status = 'PENDING'`. Cần hỏi lại nghiệp vụ trước khi kết luận là lỗi.

### 3.8 Expression index

```sql
CREATE INDEX idx_users_email_lower ON iam.users (lower(email));
-- Truy vấn phải dùng ĐÚNG biểu thức:
SELECT * FROM iam.users WHERE lower(email) = lower($1);
```

Hàm trong expression index phải IMMUTABLE (cùng input luôn cùng output, không phụ thuộc cấu hình hay dữ liệu khác). Planner cũng thu statistics riêng cho biểu thức sau ANALYZE. Ví dụ jsonb: `CREATE INDEX ON catalog.product_view ((sku_attributes->>'color'));` phục vụ `WHERE sku_attributes->>'color' = 'red'` (GIN `jsonb_ops` không phục vụ toán tử `->>`).

### 3.9 Hash index

Chỉ phục vụ `=`. Từ PG10 được ghi WAL và an toàn khi crash (trước đó không nên dùng). Có thể nhỏ hơn B-tree với khoá dài (lưu hash 4 byte), nhưng không unique được, không sort, không range, không index-only scan. Thực tế hiếm khi đáng chọn thay B-tree.

### 3.10 GIN: inverted index

GIN (Generalized Inverted Index) dành cho giá trị "nhiều phần tử": mỗi phần tử (từ trong tsvector, phần tử mảng, key/value trong jsonb) trỏ tới danh sách dòng chứa nó, giống mục lục cuối sách.

| Kiểu | Toán tử | Opclass |
|---|---|---|
| `tsvector` | `@@` | `tsvector_ops` |
| mảng | `@>`, `<@`, `&&`, `=` | `array_ops` |
| `jsonb` | `?`, `?|`, `?&`, `@>`, `@?`, `@@` | `jsonb_ops` (mặc định) |
| `jsonb` | `@>`, `@?`, `@@` | `jsonb_path_ops` (nhỏ và nhanh hơn, ít toán tử hơn) |
| text với pg_trgm | `LIKE`, `ILIKE`, `%`, `~` | `gin_trgm_ops` |

**fastupdate** (mặc định bật): chèn vào GIN đắt vì một dòng có thể sinh hàng chục entry, nên GIN gom các chèn mới vào "pending list" (giới hạn `gin_pending_list_limit`, mặc định 4 MB) rồi gộp vào cây chính khi vacuum hoặc khi list đầy. Đổi lại: tìm kiếm phải quét thêm pending list, và có lúc một INSERT "xui" phải flush cả list, tạo độ trễ đột biến. Bảng ghi liên tục mà cần độ trễ ổn định có thể tắt `fastupdate`. PG18 tạo GIN song song.

**Trong dự án** (ba GIN trên `product_view`):

```sql
CREATE INDEX idx_pv_search_vector ON catalog.product_view USING gin (search_vector);   -- dòng 1913, FTS
CREATE INDEX idx_pv_category_path ON catalog.product_view USING gin (category_path);   -- dòng 1878, uuid[]
CREATE INDEX idx_pv_sku_attributes ON catalog.product_view USING gin (sku_attributes); -- dòng 1927, jsonb_ops
```

Lưu ý dùng đúng toán tử: `category_path @> ARRAY[$1]::uuid[]` dùng được GIN; `$1 = ANY(category_path)` thì KHÔNG (toán tử `= ANY` không thuộc opclass GIN của mảng). Tương tự `sku_attributes @> '{"color":"red"}'` dùng GIN, còn `sku_attributes->>'color' = 'red'` thì không.

### 3.11 GiST và SP-GiST

GiST (Generalized Search Tree) là khung cây cân bằng tổng quát: hình học (PostGIS), range type, tìm láng giềng gần nhất (kNN, `ORDER BY location <-> point LIMIT 10`), và là nền của EXCLUDE constraint. GiST cho tsvector là lossy (phải recheck). SP-GiST (space-partitioned) cho cấu trúc không cân bằng như quadtree, k-d tree, radix tree (ví dụ địa chỉ IP với `inet`, tiền tố chuỗi).

Liên hệ EDR: cột `inet`/`cidr` để tra "IP này thuộc dải nào" (IoC dạng dải mạng) có thể dùng GiST/SP-GiST với toán tử `>>=`, `<<=` (chưa thử trong dự án).

### 3.12 BRIN: index tóm tắt cho dữ liệu chuỗi thời gian

BRIN (Block Range INdex) lưu tóm tắt (mặc định min/max) cho mỗi dải `pages_per_range` trang (mặc định 128 trang = 1 MB). Kích thước cực nhỏ (một index BRIN cho bảng hàng trăm GB có thể chỉ vài trăm kB).

Chỉ hiệu quả khi giá trị cột tương quan với vị trí vật lý, điển hình là bảng append-only ghi theo thời gian: dòng mới luôn nằm cuối bảng với `created_at` lớn nhất. Truy vấn `WHERE created_at >= now() - interval '1 hour'` chỉ đọc vài dải trang cuối. Nếu dữ liệu bị cập nhật/xoá lung tung khiến min/max mỗi dải phủ rộng, BRIN mất tác dụng. `minmax-multi` (PG14) chịu được ngoại lệ tốt hơn. PG17 build BRIN song song.

```sql
CREATE INDEX idx_events_created_brin ON agent_events USING brin (created_at) WITH (pages_per_range = 64);
```

Liên hệ EDR: nếu giữ một phần event/audit trong PG (append-only theo thời gian), BRIN trên `created_at` thay vì B-tree tiết kiệm rất nhiều chỗ và chi phí ghi. Với dự án: `search.search_log` (append-only) là ứng viên BRIN `(created_at)` thay B-tree cho truy vấn theo thời gian (đề xuất, chưa đo).

### 3.13 Bloom (extension)

Một index bloom phục vụ `=` trên tổ hợp bất kỳ của nhiều cột (ví dụ 8 cột lọc tuỳ chọn), có false positive nên luôn recheck. Dùng khi không thể tạo index cho mọi tổ hợp cột. Hiếm dùng trong OLTP thông thường.

### 3.14 Chi phí của index và HOT

Mỗi index là một khoản thuế ghi:

- INSERT phải chèn entry vào MỌI index của bảng.
- UPDATE không phải HOT (mục 7.4) cũng phải chèn entry mới vào MỌI index, kể cả index trên cột không đổi, vì dòng mới có TID mới.
- Thêm WAL, thêm việc cho vacuum, thêm RAM cache.

**HOT (Heap-Only Tuple)** chỉ xảy ra khi UPDATE không đổi cột nào có index (kể cả cột trong predicate của partial index và cột mà biểu thức index phụ thuộc) VÀ trang heap còn chỗ cho phiên bản mới. Khi HOT, không có entry index mới nào.

**`product_view` có 12 index:** 10 index `idx_pv_*` (dòng 1871-1934), `product_view_slug_key` (dòng 2032), `product_view_pkey` (dòng 1548). Các cột được index gồm `status`, `deleted`, `created_at`, `id`, `category_id`, `shop_id`, `avg_rating`, `review_count`, `min_price`, `sold_count`, `is_flash_sale`, `slug`, `search_vector` (phụ thuộc `name`, `shop_name`), `category_path`, `sku_attributes`. Như vậy cập nhật "đếm nóng" như `sold_count` (sau mỗi đơn), `avg_rating`/`review_count` (sau mỗi review), `min_price` (sau đổi giá) đều KHÔNG thể HOT: mỗi lần ghi khoảng 12 entry index + WAL. Cột không index như `total_stock`, `viewed_at`, `updated_at` thì có thể HOT nếu trang còn chỗ, nhưng heap đang để fillfactor mặc định 100 nên trang thường đầy.

Hướng cải thiện (đề xuất, chưa đo): tách cột đếm nóng sang bảng phụ một-một không index các cột đó; bỏ bớt index ít dùng (đo `idx_scan` trước); hạ `fillfactor` heap xuống 85-90 để chừa chỗ cho HOT; theo dõi tỉ lệ `n_tup_hot_upd / n_tup_upd` trong `pg_stat_user_tables`.

### 3.15 Tìm index không dùng, trùng, phình

```sql
-- Index ít được dùng (số liệu tính từ lần reset stats, và CHỈ cho node này;
-- replica có số liệu riêng)
SELECT s.schemaname, s.relname AS bang, s.indexrelname AS index, s.idx_scan,
       pg_size_pretty(pg_relation_size(s.indexrelid)) AS kich_thuoc,
       i.indisunique
FROM pg_stat_user_indexes s
JOIN pg_index i ON i.indexrelid = s.indexrelid
ORDER BY s.idx_scan ASC, pg_relation_size(s.indexrelid) DESC
LIMIT 30;
```

Lưu ý: index phục vụ UNIQUE/PK vẫn cần dù `idx_scan = 0` (nó giữ ràng buộc). Và một index không được scan nhưng phục vụ FK (chặn seq scan khi xoá dòng cha) cũng có thể cần.

```sql
-- Index trùng hoàn toàn (cùng bảng, cùng danh sách cột, cùng predicate)
SELECT indrelid::regclass AS bang,
       array_agg(indexrelid::regclass) AS cac_index
FROM pg_index
GROUP BY indrelid, indkey::text, COALESCE(indexprs::text, ''), COALESCE(indpred::text, '')
HAVING count(*) > 1;

-- FK chưa có index nào bắt đầu bằng cột FK (chỉ xét FK một cột)
SELECT c.conrelid::regclass AS bang, c.conname, a.attname AS cot
FROM pg_constraint c
JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = c.conkey[1]
WHERE c.contype = 'f' AND array_length(c.conkey, 1) = 1
  AND NOT EXISTS (
    SELECT 1 FROM pg_index i
    WHERE i.indrelid = c.conrelid AND i.indkey[0] = c.conkey[1]
  );
```

Đo bloat chính xác: extension `pgstattuple` (`pgstatindex('ten_index')` cho `avg_leaf_density`, `leaf_fragmentation`).

**Phát hiện trong schema dự án** (đọc tay danh sách index dòng 1843-2585 và 32 FK dòng 2642-2890):

| Vấn đề | Chi tiết | Đề xuất |
|---|---|---|
| Trùng hoàn toàn | `file_objects_checksum_idx (checksum)` (dòng 2263) và `file_objects_checksum_key` UNIQUE `(checksum)` (dòng 2270) | bỏ index thường; unique đã phục vụ mọi tra cứu |
| Thừa theo leftmost prefix | `cart_items_cart_id_idx (cart_id)` (dòng 2417) bị bao bởi `cart_items_cart_id_sku_id_idx (cart_id, sku_id)` (dòng 2424) | bỏ index một cột |
| Thừa theo leftmost prefix | `flash_sale_items_campaign_id_idx (campaign_id)` (dòng 2158) bị bao bởi UNIQUE `flash_sale_items_campaign_id_sku_id_key (campaign_id, sku_id)` (dòng 2165) | bỏ index một cột |
| FK thiếu index | `marketing.voucher_wallets.coupon_id` (FK `ON DELETE CASCADE`, dòng 2794): hai index của bảng đều bắt đầu bằng `user_id` | thêm `(coupon_id)` |
| FK thiếu index | `marketing.flash_sale_campaigns.created_by` (FK `ON DELETE SET NULL`, dòng 2770) | thêm `(created_by)` nếu có xoá user |
| Độ chọn lọc thấp | `feature_flags_enabled_idx (enabled)` (boolean, dòng 2249), `file_objects_status_idx (status)` (dòng 2284) | đổi thành partial hoặc bỏ |

Đính chính so với research notes: notes ghi `trading.refund_requests` không có index nào cho FK. Đọc kỹ schema thì danh sách index kéo dài tới dòng 2585 và bảng này có `refund_requests_user_id_created_at_idx (user_id, created_at DESC)` (dòng 2557) phủ FK `user_id`, và `uniq_refund_request_active (order_id, status)` (dòng 2578) phủ FK `order_id`. Nên refund_requests KHÔNG thiếu index FK; hai FK thực sự thiếu là `voucher_wallets.coupon_id` và `flash_sale_campaigns.created_by`. FK `coupons.shop_id` chỉ có partial `idx_coupons_shop_kind ... WHERE shop_id IS NOT NULL`: về lý thuyết planner dùng được (phép `=` là strict nên suy ra `shop_id IS NOT NULL`), nhưng nên kiểm bằng EXPLAIN.

Vì sao FK thiếu index nguy hiểm: PG không tự tạo index phía con. Khi xoá một coupon, PG phải tìm mọi `voucher_wallets` có `coupon_id` đó để CASCADE; không có index thì seq scan cả bảng voucher_wallets cho MỖI coupon bị xoá, trong lúc giữ lock.

Cách xoá index an toàn: `DROP INDEX CONCURRENTLY platform.file_objects_checksum_idx;`. Nhưng vì Prisma sở hữu DDL, phải sửa `schema.prisma` (bỏ `@@index([checksum])`) để migration sau không tạo lại, và để pipeline snapshot không báo drift.

### Câu hỏi nhanh tự kiểm

1. Index `(status, deleted, created_at DESC, id DESC)` có phục vụ `WHERE created_at > $1` (không lọc status) trên PG16 không? Trên PG18?
2. Vì sao index-only scan vẫn có thể đọc heap?
3. Vì sao `is_flash_sale = $3` không dùng được `idx_pv_flash` dưới generic plan, và dự án xử lý thế nào?
4. `$1 = ANY(category_path)` có dùng GIN `idx_pv_category_path` không? Viết lại thế nào?
5. Kể hai index thừa và hai FK thiếu index trong schema dự án.
6. Vì sao cập nhật `sold_count` trên `product_view` đắt hơn cập nhật `total_stock`?

<details><summary>Đáp án</summary>

1. PG16: gần như không (cột đầu không có điều kiện). PG18: skip scan có thể dùng vì `status` và `deleted` ít giá trị phân biệt, mỗi tổ hợp một lần nhảy.
2. Vì trang heap chưa all-visible trong visibility map (vacuum chưa chạy sau thay đổi), phải đọc heap để kiểm visibility (`Heap Fetches`).
3. Generic plan lập kế hoạch khi chưa biết `$3`, nên không chứng minh được `is_flash_sale = true`. Dự án viết literal true/false trong SQL động, và pool dùng `QueryExecModeCacheDescribe` (unnamed statement, luôn custom plan).
4. Không. Viết `category_path @> ARRAY[$1]::uuid[]`.
5. Thừa: `file_objects_checksum_idx` (trùng unique), `cart_items_cart_id_idx`, `flash_sale_items_campaign_id_idx`. FK thiếu: `voucher_wallets.coupon_id`, `flash_sale_campaigns.created_by`.
6. `sold_count` nằm trong `idx_pv_sold_count` nên UPDATE không thể HOT: phải chèn entry mới vào cả 12 index. `total_stock` không được index nên có thể HOT nếu trang còn chỗ.
</details>

Nguồn:
- https://www.postgresql.org/docs/current/indexes-types.html
- https://www.postgresql.org/docs/current/indexes-intro.html
- https://www.postgresql.org/docs/current/btree.html
- https://www.postgresql.org/docs/current/btree.html#BTREE-DEDUPLICATION
- https://www.postgresql.org/docs/current/sql-createindex.html#SQL-CREATEINDEX-STORAGE-PARAMETERS
- https://www.postgresql.org/docs/current/indexes-multicolumn.html
- https://www.postgresql.org/docs/current/indexes-ordering.html
- https://www.postgresql.org/docs/current/indexes-index-only-scans.html
- https://www.postgresql.org/docs/current/indexes-partial.html
- https://www.postgresql.org/docs/current/indexes-expressional.html
- https://www.postgresql.org/docs/current/hash-index.html
- https://www.postgresql.org/docs/current/gin.html
- https://www.postgresql.org/docs/current/datatype-json.html#JSON-INDEXING
- https://www.postgresql.org/docs/current/gist.html
- https://www.postgresql.org/docs/current/spgist.html
- https://www.postgresql.org/docs/current/brin.html
- https://www.postgresql.org/docs/current/bloom.html
- https://www.postgresql.org/docs/current/storage-hot.html
- https://www.postgresql.org/docs/current/monitoring-stats.html
- https://wiki.postgresql.org/wiki/Index_Maintenance
- https://www.postgresql.org/docs/current/pgstattuple.html
- https://use-the-index-luke.com/ (thứ cấp)

---

## 4. Query planner và EXPLAIN

### 4.1 Vòng đời một truy vấn

```
client gửi SQL
   |
   v
[Parser]     kiểm cú pháp, dựng parse tree
   |
   v
[Analyzer]   phân giải tên bảng/cột/kiểu (lỗi 42P01, 42703 ở đây)
   |
   v
[Rewriter]   áp rule, mở rộng view thành subquery, áp RLS policy
   |
   v
[Planner]    sinh nhiều đường (path), ước lượng chi phí, chọn plan rẻ nhất
   |
   v
[Executor]   chạy cây node theo mô hình "kéo" (mỗi node gọi node con lấy từng dòng)
```

Với extended protocol (pgx dùng mặc định): Parse (gửi SQL có `$1`), Bind (gửi giá trị), Execute. Câu đã Parse có thể được giữ lại thành prepared statement và tái dùng plan (mục 5.11).

### 4.2 Mô hình chi phí (cost model)

Chi phí là đơn vị tuỳ ý, quy về "đọc một trang tuần tự = 1.0":

| Tham số | Mặc định | Ý nghĩa |
|---|---|---|
| `seq_page_cost` | 1.0 | đọc một trang tuần tự |
| `random_page_cost` | 4.0 | đọc một trang ngẫu nhiên (ổ quay); SSD thường hạ ~1.1 (quy ước cộng đồng, không phải số chính thức) |
| `cpu_tuple_cost` | 0.01 | xử lý một dòng |
| `cpu_index_tuple_cost` | 0.005 | xử lý một entry index |
| `cpu_operator_cost` | 0.0025 | một phép toán/hàm |
| `effective_cache_size` | gợi ý RAM cache có sẵn | lớn thì planner ưa index scan hơn |

Chi phí một seq scan xấp xỉ `số_trang * seq_page_cost + số_dòng * cpu_tuple_cost`. Index scan tốn `random_page_cost` cho mỗi trang heap nhảy tới, nên khi điều kiện khớp nhiều dòng, seq scan thắng. `random_page_cost = 4` trên SSD làm planner quá "sợ" index scan.

Join nhiều bảng: thứ tự join được tìm vét cạn tới ngưỡng; vượt `geqo_threshold` (mặc định 12 bảng) thì dùng thuật toán di truyền GEQO; `join_collapse_limit`/`from_collapse_limit` (mặc định 8) giới hạn việc sắp xếp lại join viết tường minh.

### 4.3 Statistics: planner biết gì về dữ liệu

`ANALYZE` (autovacuum tự chạy) lấy mẫu `300 * default_statistics_target` dòng (mặc định target 100, tức 30 000 dòng) và lưu vào `pg_statistic`, xem qua view `pg_stats`:

| Cột trong `pg_stats` | Ý nghĩa |
|---|---|
| `null_frac` | tỉ lệ NULL |
| `n_distinct` | số giá trị phân biệt (số âm = tỉ lệ so với số dòng, ví dụ -1 là duy nhất) |
| `most_common_vals` / `most_common_freqs` (MCV) | các giá trị phổ biến nhất và tần suất |
| `histogram_bounds` | biên các "xô" chia đều phần dữ liệu ngoài MCV |
| `correlation` | tương quan giữa thứ tự vật lý và thứ tự logic (gần 1 hoặc -1 thì index scan range rẻ, và BRIN hiệu quả) |

```sql
SELECT attname, null_frac, n_distinct, most_common_vals, most_common_freqs, correlation
FROM pg_stats
WHERE schemaname = 'catalog' AND tablename = 'product_view'
  AND attname IN ('status', 'deleted', 'avg_rating', 'created_at', 'is_flash_sale');
```

Ước lượng: `WHERE status = 1` tra MCV; `WHERE created_at > X` nội suy trên histogram. Với nhiều điều kiện, planner mặc định coi các cột ĐỘC LẬP và nhân selectivity. Khi cột tương quan (thành phố và mã bưu chính; `status` và `deleted` thường đi cặp), ước lượng thấp hơn thực tế nhiều lần, dẫn tới chọn nested loop sai.

**Extended statistics** (PG10+, `mcv` từ PG12):

```sql
CREATE STATISTICS st_pv_status_deleted (dependencies, ndistinct, mcv)
  ON status, deleted FROM catalog.product_view;
ANALYZE catalog.product_view;
SELECT * FROM pg_stats_ext WHERE statistics_name = 'st_pv_status_deleted';
```

- `dependencies`: phụ thuộc hàm giữa cột (biết `deleted` gần như quyết định bởi `status`).
- `ndistinct`: số tổ hợp phân biệt (giúp GROUP BY nhiều cột).
- `mcv`: các tổ hợp phổ biến nhất.

Tăng độ chi tiết cho một cột lệch: `ALTER TABLE t ALTER COLUMN c SET STATISTICS 1000; ANALYZE t;`. PG18 `pg_upgrade` giữ statistics, không phải chờ ANALYZE lại sau nâng cấp.

Dữ liệu dev của dự án là ví dụ tốt về statistics "lạ": `created_at` chỉ 18 giá trị khác nhau trên 50 008 dòng (seed theo lô 5 000 dòng), `avg_rating` NULL ở 50 007 dòng, `is_flash_sale = true` 0 dòng (khảo sát dòng 1337). Plan đo trên dữ liệu như vậy không đại diện cho production; khi phỏng vấn nên nói rõ điều này.

### 4.4 Đọc EXPLAIN: các tuỳ chọn

- `EXPLAIN` chỉ ước lượng, không chạy.
- `EXPLAIN ANALYZE` CHẠY THẬT câu lệnh. Với INSERT/UPDATE/DELETE là ghi thật, nên bọc trong tx rồi ROLLBACK:
  ```sql
  BEGIN;
  EXPLAIN (ANALYZE, BUFFERS) DELETE FROM trading.carts WHERE expires_at < now();
  ROLLBACK;
  ```
- `BUFFERS`: `shared hit` (trang có sẵn trong shared_buffers), `shared read` (đọc từ OS/đĩa), `dirtied`, `written`, `temp read/written` (tràn đĩa). PG18 tự bật BUFFERS khi có ANALYZE.
- Khác: `VERBOSE` (cột output, tên schema), `SETTINGS` (tham số khác mặc định), `WAL`, `FORMAT JSON`, `GENERIC_PLAN` (PG16, xem plan generic cho câu có `$1` mà không cần giá trị), `SERIALIZE` và `MEMORY` (PG17), `IO` (PG19).

### 4.5 Đọc từng node: một plan có chú thích

Plan dưới đây là MINH HOẠ, dựng lại theo số đo trong khảo sát (dòng 562: "recent, cursor giữa bảng: cùng plan nhưng Filter bỏ 29 599 dòng, 22,6 ms"), không phải output nguyên văn. Chi phí và buffers là số giả định để minh hoạ cách đọc.

```
Limit  (cost=1.37..2104.55 rows=21 width=527) (actual time=22.48..22.55 rows=21 loops=1)      -- (5)
  Buffers: shared hit=3110
  InitPlan 1                                                                                   -- (1)
    ->  Index Scan using product_view_pkey on product_view p1  (cost=0.29..8.31 rows=1 width=8)
          (actual time=0.010..0.011 rows=1 loops=1)
          Index Cond: (id = '0193...'::uuid)
  InitPlan 2 ...  InitPlan 3 ...                                                               -- (1)
  ->  Index Scan using idx_pv_listing on product_view  (cost=0.29..4.1e5 rows=4100 width=527)  -- (2)
        (actual time=22.40..22.52 rows=22 loops=1)
        Index Cond: ((status = 1) AND (deleted = 0))                                           -- (3)
        Filter: ((created_at < (InitPlan 2).col1) OR ((created_at = (InitPlan 2).col1) AND (id <= (InitPlan 3).col1)))
        Rows Removed by Filter: 29599                                                          -- (4)
Planning Time: 0.4 ms
Execution Time: 22.6 ms
```

Cách đọc:

1. **Đọc từ trong ra ngoài, từ dưới lên.** Node thụt sâu nhất chạy trước và đẩy dòng lên cha. `InitPlan` là subquery không phụ thuộc dòng ngoài, chạy một lần (ở đây Prisma lấy `created_at` và `id` của dòng cursor bằng 3 subselect theo PK).
2. **Mỗi node**: `cost=startup..total` (startup là chi phí trước khi trả dòng đầu tiên; quan trọng với LIMIT), `rows` ước lượng, `width` byte trung bình mỗi dòng. Với ANALYZE: `actual time=đầu..cuối` (ms), `rows` thực tế, `loops`.
3. **`Index Cond` vs `Filter`**: `Index Cond` là điều kiện thu hẹp vùng quét trong index (rẻ). `Filter` là điều kiện kiểm SAU khi đã lấy dòng (đọc rồi vứt). Ở đây keyset nằm ở `Filter`, nên index chỉ thu hẹp theo `status, deleted`, rồi phải đọc tuần tự từ đầu danh sách và vứt dòng.
4. **`Rows Removed by Filter: 29599`** là dấu hiệu rõ nhất: đọc gần 30 nghìn dòng để trả 21. Đó là lý do trang giữa mất 22,6 ms trong khi trang 1 mất 0,07 ms. Cách sửa ở mục 5.5.
5. **`Limit`** ở trên cùng: nhờ index đã đúng thứ tự, Limit dừng ngay khi đủ dòng (không cần Sort).

Quy tắc quan trọng: `rows` và `actual time` của node con là **trung bình mỗi loop**. Node bên trong một Nested Loop có `loops=1000` và `actual time=0.05` nghĩa là tổng khoảng 50 ms. Luôn nhân với `loops`.

### 4.6 Ước lượng vs thực tế

So `rows` ước lượng với `actual rows` (sau khi nhân loops). Lệch hơn 10 lần là đầu mối chính: planner chọn join/scan dựa trên ước lượng. Ví dụ ước lượng 1 dòng nhưng thực tế 50 000 thì planner chọn Nested Loop (tốt cho ít dòng) và chạy 50 000 lần node bên trong. Nguyên nhân thường gặp: statistics cũ (chạy ANALYZE), cột tương quan (extended statistics), hàm trên cột (không có statistics cho biểu thức trừ khi có expression index), tham số generic plan, CTE/hàm trả số dòng mặc định.

Bảng "đọc EXPLAIN trong 30 giây" để nói khi phỏng vấn:

1. Đọc từ node trong cùng ra ngoài.
2. So `rows` ước lượng với `actual rows * loops`; lệch lớn là đầu mối.
3. Tìm `Rows Removed by Filter` lớn: index không lọc đủ.
4. `Heap Fetches` cao ở Index Only Scan: cần VACUUM.
5. `Sort Method: external merge Disk` hoặc Hash `Batches > 1`: thiếu `work_mem` hoặc truy vấn kéo quá nhiều dòng.
6. `shared read` lớn: dữ liệu không nằm trong cache.
7. Node nào chiếm phần lớn `actual time` (trừ thời gian của con) là chỗ cần sửa. Công cụ trực quan như explain.depesz.com (thứ cấp) tô màu node lệch.

### 4.7 Các node quét

| Node | Khi nào | Dấu hiệu |
|---|---|---|
| Seq Scan | đọc cả bảng | bình thường với bảng nhỏ hoặc điều kiện kém chọn lọc |
| Index Scan | tìm trong index rồi nhảy sang heap, theo thứ tự index | tốt cho ít dòng, hoặc cần thứ tự |
| Index Only Scan | mọi cột trong index, trang all-visible | `Heap Fetches` thấp là tốt |
| Bitmap Index Scan + Bitmap Heap Scan | gom TID từ index thành bitmap theo trang, đọc heap theo thứ tự vật lý | tốt cho số dòng trung bình; `Recheck Cond`; "lossy" khi bitmap vượt `work_mem` |
| BitmapAnd / BitmapOr | kết hợp nhiều index cho AND/OR | thường gặp với OR giữa hai cột khác nhau |

### 4.8 Thuật toán join

| Join | Cách chạy | Tốt khi | Chi phí |
|---|---|---|---|
| Nested Loop | với mỗi dòng ngoài, tìm dòng khớp bên trong | bên ngoài ít dòng VÀ bên trong có index trên khoá join | O(N * chi phí tra), thảm hoạ nếu ước lượng sai |
| Hash Join | build hash table từ bảng nhỏ hơn, quét bảng kia và tra | join `=` giữa hai tập lớn, không có thứ tự | bộ nhớ `work_mem * hash_mem_multiplier`; `Batches > 1` là tràn đĩa |
| Merge Join | hai đầu đã sắp theo khoá join, đi song song | cả hai đã có thứ tự (index) hoặc đằng nào cũng cần sắp | sort nếu chưa có thứ tự |

Memoize (PG14): cache kết quả node bên trong của Nested Loop theo giá trị tham số, hữu ích khi khoá join bên ngoài lặp lại nhiều. PG16 thêm parallel FULL/RIGHT hash join; PG18 hash join nhanh hơn và merge join dùng incremental sort.

Ví dụ: "danh sách 20 đơn mới nhất của user kèm items" thì Nested Loop là đúng (20 dòng ngoài, `order_items_order_id_idx` bên trong). "Tổng doanh thu theo shop trong tháng" join orders với order_items trên hàng triệu dòng thì Hash Join.

### 4.9 Sort và aggregate

- `Sort Method: quicksort  Memory: 120kB`: sort trong RAM.
- `Sort Method: external merge  Disk: 25000kB`: tràn đĩa vì vượt `work_mem` (mặc định 4 MB).
- `Sort Method: top-N heapsort`: có LIMIT, chỉ giữ N dòng tốt nhất.
- `Incremental Sort` (PG13): dữ liệu đã sắp theo tiền tố của khoá sort (ví dụ index cho `avg_rating, review_count` nhưng ORDER BY thêm `id`), chỉ sắp trong từng nhóm cùng tiền tố. Nếu một nhóm khổng lồ (như 50 005 dòng cùng `(NULL, 0)` của dự án) thì vẫn phải đọc và sắp cả nhóm.
- Aggregate: `HashAggregate` (hash theo khoá GROUP BY), `GroupAggregate` (dữ liệu đã sắp), `MixedAggregate` (GROUPING SETS).

`work_mem` áp dụng cho MỖI node sort/hash, và mỗi kết nối, nên một truy vấn có 3 node sort với 30 kết nối có thể dùng tới 90 lần `work_mem`.

### 4.10 Parallel query

Planner có thể chia seq scan, index scan, join, aggregate cho nhiều worker process. Plan có `Gather` hoặc `Gather Merge` (giữ thứ tự), `Parallel Seq Scan`, và với ANALYZE hiện `Workers Planned: 2  Workers Launched: 2`. Giới hạn bởi `max_parallel_workers_per_gather` (mặc định 2), `max_parallel_workers`, `max_worker_processes`. Chỉ đáng khi bảng đủ lớn (`min_parallel_table_scan_size`). Với OLTP nhiều kết nối, parallel ít giúp và còn cạnh tranh CPU.

Ví dụ thật: price_asc trang 2 của dự án dùng `Parallel Seq Scan (2 worker) + Sort external merge + Gather Merge`, 41,5 ms, trả 49 986 dòng (khảo sát dòng 1346): parallel làm câu "nhanh hơn", nhưng gốc rễ là câu không có LIMIT (mục 5.5).

### 4.11 JIT

JIT (Just-In-Time compilation, dùng LLVM) biên dịch biểu thức và deform tuple cho truy vấn có chi phí vượt `jit_above_cost`. Bật mặc định từ PG12 tới PG18; với truy vấn OLTP ngắn, thời gian biên dịch (vài chục ms) thường lớn hơn lợi ích, gây đột biến độ trễ khó hiểu. PG19 tắt JIT mặc định vì ước lượng chi phí không đáng tin. DB dev của dự án đang `jit=on` (khảo sát dòng 1337). Khi thấy `JIT:` trong EXPLAIN ANALYZE với `Timing: Generation ... Total ...` chiếm phần lớn thời gian, cân nhắc `SET jit = off` cho workload OLTP.

### Câu hỏi nhanh tự kiểm

1. `actual time=0.05..0.06 rows=3 loops=2000` nghĩa là node này tốn tổng bao lâu và trả tổng bao nhiêu dòng?
2. Khác biệt giữa `Index Cond` và `Filter`?
3. Vì sao planner coi điều kiện nhiều cột là độc lập lại gây plan tệ? Sửa bằng gì?
4. Khi nào Nested Loop là lựa chọn đúng, khi nào là thảm hoạ?
5. EXPLAIN ANALYZE một câu DELETE có nguy hiểm không?

<details><summary>Đáp án</summary>

1. Khoảng 0.06 * 2000 = 120 ms và 3 * 2000 = 6000 dòng.
2. `Index Cond` thu hẹp vùng quét trong index; `Filter` kiểm sau khi đã đọc dòng, dòng không thoả bị vứt (`Rows Removed by Filter`).
3. Vì nhân selectivity cho ra ước lượng quá thấp khi cột tương quan, dẫn tới chọn Nested Loop hoặc index sai. Sửa bằng `CREATE STATISTICS (dependencies, mcv)` rồi ANALYZE.
4. Đúng khi bên ngoài ít dòng và bên trong có index trên khoá join. Thảm hoạ khi ước lượng bên ngoài 1 dòng nhưng thực tế hàng chục nghìn.
5. Có, nó xoá thật. Bọc `BEGIN; ... ROLLBACK;`.
</details>

Nguồn:
- https://www.postgresql.org/docs/current/query-path.html
- https://www.postgresql.org/docs/current/planner-optimizer.html
- https://www.postgresql.org/docs/current/runtime-config-query.html
- https://www.postgresql.org/docs/current/planner-stats.html
- https://www.postgresql.org/docs/current/view-pg-stats.html
- https://www.postgresql.org/docs/current/sql-analyze.html
- https://www.postgresql.org/docs/current/sql-createstatistics.html
- https://www.postgresql.org/docs/current/multivariate-statistics-examples.html
- https://www.postgresql.org/docs/current/using-explain.html
- https://www.postgresql.org/docs/current/sql-explain.html
- https://www.postgresql.org/docs/current/runtime-config-resource.html
- https://www.postgresql.org/docs/current/parallel-query.html
- https://www.postgresql.org/docs/current/jit.html
- https://explain.depesz.com/ (thứ cấp)

---

## 5. Các vấn đề tối ưu hay gặp và cách sửa

Quy trình chung (nói được câu này là ghi điểm): đo trước, đừng đoán. Tìm câu tốn TỔNG thời gian nhiều nhất (pg_stat_statements), lấy plan thật với tham số thật (`EXPLAIN (ANALYZE, BUFFERS)`), sửa một thứ (index, statistics, cách viết SQL, cấu hình), đo lại.

### 5.1 Hàm hoặc phép tính trên cột có index

```sql
-- TRƯỚC: index trên created_at không dùng được vì cột bị bọc trong hàm
SELECT * FROM trading.orders WHERE date(created_at) = '2026-12-19';
SELECT * FROM iam.users WHERE lower(email) = 'a@b.vn';
SELECT * FROM trading.orders WHERE created_at + interval '1 day' > now();

-- SAU: viết thành range trên cột trần (dùng index created_at)
SELECT * FROM trading.orders
WHERE created_at >= '2026-12-19' AND created_at < '2026-12-20';
-- hoặc tạo expression index khớp đúng biểu thức
CREATE INDEX ON iam.users (lower(email));
-- chuyển phép tính sang phía hằng
SELECT * FROM trading.orders WHERE created_at > now() - interval '1 day';
```

Lưu ý cột `timestamp` không múi giờ của dự án: `now() - interval '1 day'` là `timestamptz`, nên phép so với cột `timestamp` là so chéo kiểu, và PG quy đổi theo `TimeZone` của phiên. Về hiệu năng, họ toán tử B-tree cho ngày giờ có toán tử chéo kiểu nên index thường vẫn dùng được (kiến thức nền, chưa kiểm plan trên dự án); vấn đề thật là ngữ nghĩa phụ thuộc cấu hình phiên. An toàn nhất là truyền mốc thời gian từ app dưới dạng `timestamp` UTC, như dự án làm (`clock.NowUTC`, tham số `sqlc.arg(luc)::timestamp` trong [category.sql](../../db/query/catalog/category.sql)).

### 5.2 Ép kiểu ngầm định sai phía

Nguyên tắc: ép kiểu ở phía tham số/hằng, không ép ở phía cột.

```sql
-- TRƯỚC: ép cột uuid sang text => không dùng được index trên id
SELECT * FROM catalog.products WHERE id::text = $1;

-- SAU: ép tham số sang uuid
SELECT * FROM catalog.products WHERE id = $1::uuid;
```

Dự án dùng mẫu `sqlc.arg(id)::text::uuid` khắp nơi (ví dụ `WHERE id = sqlc.arg(id)::text::uuid` trong [review.sql](../../db/query/catalog/review.sql) dòng 116): tham số đi dạng text rồi PG tự parse sang uuid. Lý do không phải hiệu năng mà là tương thích: PG `uuid_in` quyết định chuỗi nào hợp lệ (chữ HOA, `{...}`, 32 hex liền đều nhận; `"abc"` thì lỗi `22P02`) giống hệt Prisma, nên lỗi 500 xảy ra đúng những ca như Nest. Phép ép nằm ở phía tham số nên index trên `id` vẫn dùng bình thường.

Một trường hợp ép ở phía cột có chủ đích: nhánh CTE của listing so `o.id::text = $c` ([productview/store_dynamic.go](../../internal/catalog/productview/store_dynamic.go) dòng 201) để tái hiện phép so chuỗi `===` của `findIndex` trong Nest (cursor viết HOA không khớp). Ở đây CTE chỉ có vài nghìn tới vài chục nghìn dòng đã vật chất hoá nên không cần index.

### 5.3 OR giữa các cột: UNION hoặc ANY

```sql
-- TRƯỚC: OR giữa hai cột khác nhau, có thể ra Seq Scan hoặc BitmapOr
SELECT * FROM trading.orders WHERE user_id = $1 OR shop_id = $2;

-- SAU: tách thành UNION, mỗi nhánh dùng index riêng
SELECT * FROM trading.orders WHERE user_id = $1
UNION
SELECT * FROM trading.orders WHERE shop_id = $2;

-- OR trên CÙNG cột: viết bằng ANY (PG18 tự làm việc này)
SELECT * FROM trading.orders WHERE status = ANY(ARRAY['PENDING','PAID']::trading."OrderStatus"[]);
```

Mẫu `($1 IS NULL OR col = $1)` cho filter tuỳ chọn là một dạng OR nguy hiểm: dưới generic plan planner không biết `$1` có NULL không, nên không dùng được index/partial index. Spec §7.1 (điều kiện 2) nêu chính xác lý do dự án dựng SQL động bằng squirrel thay vì dùng `sqlc.narg`: "predicate khuyết phải thật sự khuyết để dùng partial index".

### 5.4 LIKE '%x%' và pg_trgm

```sql
-- B-tree chỉ phục vụ tiền tố, và chỉ khi collation C hoặc opclass text_pattern_ops
CREATE INDEX ON catalog.products (name text_pattern_ops);
SELECT * FROM catalog.products WHERE name LIKE 'iphone%';      -- dùng được

-- Wildcard đầu: cần trigram
CREATE EXTENSION pg_trgm;
CREATE INDEX idx_products_name_trgm ON catalog.products USING gin (name gin_trgm_ops);
SELECT * FROM catalog.products WHERE name ILIKE '%pro max%';  -- dùng được GIN trigram
```

Trigram chia chuỗi thành các bộ ba ký tự; tìm kiếm cần ít nhất một trigram đủ chọn lọc (chuỗi tìm quá ngắn như `'%a%'` thì vô ích). Dự án chỉ cài extension `unaccent` ([schema.sql](../../db/schema.sql) dòng 74), không có pg_trgm; tìm kiếm chính đi Elasticsearch, fallback là FTS (mục 6).

### 5.5 OFFSET vs keyset pagination (câu chuyện chính của dự án)

**Vì sao OFFSET chậm:** `LIMIT 20 OFFSET 100000` buộc PG đọc và vứt 100 000 dòng đầu. Trang càng sâu càng chậm, và kết quả trôi khi có dòng mới chèn (người dùng thấy lặp hoặc sót dòng).

**Keyset (seek) pagination:** nhớ giá trị sort của dòng cuối trang trước, trang sau bắt đầu ngay sau nó:

```sql
SELECT ... FROM catalog.product_view
WHERE status = 1 AND deleted = 0
  AND (created_at, id) < ($1::timestamp, $2::uuid)
ORDER BY created_at DESC, id DESC
LIMIT 21;
```

Row-value comparison `(a, b) < (x, y)` là so sánh từ điển chuẩn SQL (tương đương `a < x OR (a = x AND b < y)`) và B-tree dùng được làm `Index Cond`, nên thời gian không phụ thuộc độ sâu trang. Cần tie-breaker duy nhất (`id`) để thứ tự toàn phần. Nhược điểm: không nhảy thẳng tới trang 50 được, và cột sort nullable cần xử lý riêng.

**Số đo thật của dự án** (EXPLAIN ANALYZE BUFFERS trên dev, 50 005 dòng, [khảo sát](../superpowers/research/2026-09-21-sp1c-khao-sat.md) dòng 557-570):

| Câu | Plan | Thời gian |
|---|---|---|
| recent trang 1 | Index Scan `idx_pv_listing`, 21 dòng | 0,07 ms |
| recent trang 2 (cursor gần đầu) | `idx_pv_listing` + Filter bỏ 9 dòng, 3 InitPlan qua `product_view_pkey` | 0,11 ms |
| recent, cursor giữa bảng | cùng plan nhưng **Filter bỏ 29 599 dòng** | **22,6 ms** |
| popular trang 2 | `idx_pv_popular` 50 005 dòng, **external merge 25 MB temp**, trả 50 005 dòng | 68,2 ms |
| price_asc/desc trang 2 | Parallel Seq Scan + Gather Merge, external merge ~25 MB, trả ~49 997 dòng | 43,2 / 43,0 ms |

Có hai vấn đề khác nhau:

**(a) Keyset của Prisma nằm ở Filter, không ở Index Cond (sort recent).** Prisma phát điều kiện cursor dạng OR qua 3 subselect theo id (InitPlan), planner không biến được nó thành Index Cond trên `idx_pv_listing`, nên đọc từ đầu và vứt dòng. Cursor càng sâu càng chậm: 0,11 ms ở gần đầu, 22,6 ms ở giữa bảng.

```sql
-- TRƯỚC (dạng Prisma phát, rút gọn): điều kiện cursor là OR qua subselect
WHERE deleted = 0 AND status = 1
  AND ((created_at = (SELECT created_at FROM product_view WHERE id = $c)
        AND id <= (SELECT id FROM product_view WHERE id = $c))
       OR created_at < (SELECT created_at FROM product_view WHERE id = $c))
ORDER BY created_at DESC, id DESC LIMIT $n OFFSET 1

-- SAU (đề xuất, sửa sau cutover): row comparison khớp index, không OFFSET
WHERE status = 1 AND deleted = 0
  AND (created_at, id) < ($1::timestamp, $2::uuid)
ORDER BY created_at DESC, id DESC LIMIT 21
```

Kỳ vọng sau khi sửa: `Index Cond: ((status = 1) AND (deleted = 0) AND (ROW(created_at, id) < ROW($1, $2)))`, thời gian gần như hằng số. Kỳ vọng này là suy luận từ cơ chế, CHƯA đo trên dự án (thí nghiệm 1, mục 12.3).

**(b) Bug `cursor + skip: 1` của Nest.** Prisma "cursor pagination" lấy dòng cursor làm mốc rồi `OFFSET 1` để bỏ chính nó. Spec §7.8 (Rổ 2) ghi: 11/13 endpoint dùng `cursor + skip:1` và sai thật ở route mà cột ORDER BY dẫn đầu không phải `id` (có thể bỏ sót và lặp dòng). Khảo sát xác nhận ca cụ thể: nếu dòng cursor bị WHERE lọc mất (ví dụ sản phẩm vừa bị ẩn), `OFFSET 1` vẫn "nuốt" một dòng hợp lệ (C4, dòng 623). Dự án chọn **port nguyên** (hợp đồng đóng băng) và sửa sau như một thay đổi có version. Đây là một quyết định đáng kể trong phỏng vấn: "em biết nó sai, em vẫn port nguyên để parallel replay so được 0 diff, và ghi vào backlog".

**(c) Popular/price có cursor: câu KHÔNG LIMIT.** Với cột sort nullable (`avg_rating`, `min_price`), Prisma phát điều kiện "tập cha" có xét NULL, không LIMIT, rồi `findIndex` + `slice` trong bộ nhớ Node. Kết quả: PG trả ~50 000 dòng x 25 cột (31,9 MB text trên dây), sort tràn đĩa 25 MB vì vượt `work_mem` 4 MB, Nest mất 276-370 ms mỗi request trang 2-3 (so với ~5 ms trang 1). Khảo sát kết luận phần lớn thời gian là chuyển và giải mã dòng trong Node, PG chỉ chiếm 43-68 ms.

Nếu port nguyên sang Go: +221 MB cấp phát, 3,09 triệu malloc, 16 chu kỳ GC và 47 MB heap sống cho MỖI request; 8 request đồng thời đẩy HeapSys lên 662 MB (khảo sát dòng 1388, 1438). Go chọn cách khác, cùng kết quả quan sát được: một câu `WITH o AS MATERIALIZED (SELECT id, row_number() OVER (ORDER BY ...) AS rn FROM product_view WHERE <điều kiện Prisma>)` rồi chỉ JOIN lấy 25 cột cho tối đa `take` dòng sau vị trí cursor ([productview/store_dynamic.go](../../internal/catalog/productview/store_dynamic.go) dòng 198-230): 67-72 ms, +0,1 MB cấp phát, đã kiểm 168 ca 0 khác biệt và khớp 21 id của Prisma thật (khảo sát dòng 1472). Đây là ví dụ "hợp đồng đóng băng, nội tại tự do" (spec §7.8).

### 5.6 N+1 và cách gom: JOIN, `= ANY`, json_agg, LATERAL

N+1: một câu lấy N dòng cha, rồi N câu lấy con cho từng dòng. 20 đơn hàng là 21 round trip; mỗi round trip qua PgBouncer tốn vài trăm micro giây tới mili giây.

```sql
-- TRƯỚC (N+1): lặp trong code
--   orders := SELECT * FROM trading.orders WHERE user_id = $1 ORDER BY created_at DESC LIMIT 20
--   for each o: SELECT * FROM trading.order_items WHERE order_id = o.id

-- SAU 1: hai câu + ghép map trong Go (spec §7.7 chọn cho order + items, cart + items)
SELECT * FROM trading.order_items WHERE order_id = ANY($1::uuid[]);

-- SAU 2: json_agg một câu, hợp chỗ lồng sâu và chỉ đọc (spec §7.7: voucher -> campaign + shop)
SELECT o.id, o.order_number,
       COALESCE(json_agg(json_build_object('sku_id', i.sku_id, 'qty', i.quantity)
                ORDER BY i.id) FILTER (WHERE i.id IS NOT NULL), '[]') AS items
FROM trading.orders o
LEFT JOIN trading.order_items i ON i.order_id = o.id
WHERE o.user_id = $1
GROUP BY o.id
ORDER BY o.created_at DESC
LIMIT 20;

-- SAU 3: LATERAL cho "top N mỗi nhóm": 3 review mới nhất của mỗi sản phẩm trong trang
SELECT p.id, r.*
FROM unnest($1::uuid[]) AS p(id)
CROSS JOIN LATERAL (
  SELECT id, rating, created_at FROM catalog.product_reviews
  WHERE product_id = p.id AND status = 'PUBLISHED'
  ORDER BY created_at DESC LIMIT 3
) r;
```

(`order_items.quantity` và giá trị `'PUBLISHED'` của `catalog."ReviewStatus"` có trong schema; câu json_agg và LATERAL là mẫu minh hoạ, dự án chưa có câu này.)

LATERAL cho phép subquery trong FROM tham chiếu cột của bảng đứng trước, mỗi dòng ngoài chạy một subquery có LIMIT và dùng index `(product_id, status, created_at DESC)`.

Spec §7.7 gọi việc thay 65 chỗ `include:` của Prisma là "khối việc lớn nhất của cuộc port", quyết định theo từng chỗ: hai query + map, json_agg, hoặc JOIN phẳng. Ngoài ra pgx hỗ trợ pipelining (`pgx.Batch`, `:batchexec` của sqlc) để gửi nhiều câu trong một round trip; spec §7.8 Rổ 1 dự định dùng cho vòng lặp per-item ở checkout (chưa làm, thuộc SP4).

### 5.7 SELECT *

`SELECT *` kéo mọi cột: chặn index-only scan, kéo cột lớn bị TOAST (phải detoast, tốn I/O), dễ vỡ khi schema thêm cột. Với sqlc, `SELECT *`/`RETURNING *` sinh struct theo đúng cột hiện tại, nên thêm cột là struct đổi theo. Dự án hầu hết liệt kê cột tường minh, nhưng [review.sql](../../db/query/catalog/review.sql) dòng 59, 78, 84, 91 dùng `RETURNING *`. Không sai, nhưng là điểm chú ý khi Prisma thêm cột (sqlc drift gate sẽ bắt).

### 5.8 CTE: inline từ PG12 và MATERIALIZED

Trước PG12, mọi CTE là "optimization fence": luôn tính riêng và vật chất hoá, điều kiện bên ngoài không đẩy vào được. Từ PG12, CTE không đệ quy, không có side effect, chỉ tham chiếu một lần thì được inline như subquery.

```sql
-- PG12+: được inline, điều kiện id = $1 đẩy vào trong, dùng index
WITH x AS (SELECT * FROM catalog.product_view WHERE status = 1)
SELECT * FROM x WHERE id = $1;

-- Ép vật chất hoá khi muốn tính một lần rồi dùng nhiều lần, hoặc chặn planner chọn plan tệ
WITH o AS MATERIALIZED (SELECT id, row_number() OVER (ORDER BY created_at DESC, id DESC) AS rn
                        FROM catalog.product_view WHERE status = 1 AND deleted = 0)
SELECT ... FROM o WHERE o.rn > (SELECT rn FROM o WHERE id::text = $1) ...;

-- Ép inline
WITH x AS NOT MATERIALIZED (...) SELECT ...;
```

Dự án dùng `MATERIALIZED` có chủ đích trong câu CTE của listing (`moCTE = "WITH o AS MATERIALIZED (?)"`, [productview/store_dynamic.go](../../internal/catalog/productview/store_dynamic.go) dòng 198-203): CTE được tham chiếu nhiều lần (hai subselect tìm `rn` của cursor), giữ chỉ `id` và `rn` (nhẹ), và cả câu chạy trên một snapshot. Khảo sát ghi một biến thể viết sai từng cho plan chạy quá 3 phút (dòng 1472), lý do có integration test EXPLAIN và hạn `TimeoutTruyVanDong`.

### 5.9 `IN ($1, ..., $n)` vs `= ANY($1::uuid[])` và plan cache

`IN ($1,$2,$3)` với 3 phần tử và `IN ($1,...,$50)` với 50 phần tử là hai câu SQL khác nhau. Hệ quả: mỗi độ dài sinh một prepared statement/mục cache riêng (thrash cache), `pg_stat_statements` bị loãng thành hàng trăm dòng cho cùng một truy vấn, và mỗi câu phải parse/plan lại. `= ANY($1::uuid[])` là một câu duy nhất cho mọi độ dài mảng.

```sql
-- TRƯỚC (Prisma phát { in: [...] })
SELECT ... FROM catalog.categories WHERE id IN ($1, $2, $3, $4);
-- SAU (dự án)
SELECT ... FROM catalog.categories WHERE id = ANY($1::uuid[]);
```

Trong Go với pgx, truyền thẳng `[]uuid.UUID` cho `$1`. Dự án áp dụng ở [category.sql](../../db/query/catalog/category.sql) dòng 45 và [product.sql](../../db/query/catalog/product.sql) dòng 56, 67; spec §7.8 xếp vào Rổ 1 (nội tại thuần, làm ngay).

### 5.10 NOT IN vs NOT EXISTS

```sql
-- TRƯỚC: nếu subquery trả một NULL thì cả NOT IN thành NULL => 0 dòng, và thường chậm
SELECT * FROM iam.users WHERE id NOT IN (SELECT user_id FROM trading.orders);

-- SAU: anti-join đúng ngữ nghĩa và planner tối ưu tốt
SELECT * FROM iam.users u
WHERE NOT EXISTS (SELECT 1 FROM trading.orders o WHERE o.user_id = u.id);
```

`orders.user_id` nullable (FK `ON DELETE SET NULL`), nên ví dụ trên trả 0 dòng nếu có một đơn của user đã bị xoá. PG19 tự đổi `NOT IN` thành anti-join khi chứng minh được không có NULL.

### 5.11 Prepared statement: generic plan vs custom plan

Với prepared statement (named), PG dùng **custom plan** (lập kế hoạch với giá trị tham số thật) cho 5 lần thực thi đầu, sau đó tính chi phí trung bình và so với **generic plan** (một plan dùng cho mọi giá trị, lập khi chưa biết tham số). Nếu generic không đắt hơn đáng kể, PG chuyển hẳn sang generic để khỏi plan lại.

Rủi ro của generic plan:

- Dữ liệu lệch (skew): `status = 'PENDING'` (1% dòng) và `status = 'DONE'` (99%) cần hai plan khác nhau; generic chọn một plan "trung bình" tệ cho cả hai.
- Không chứng minh được predicate của partial index (ví dụ `is_flash_sale = $3`), không pruning partition lúc lập plan (pruning chuyển sang lúc chạy).

Điều khiển bằng `plan_cache_mode` (PG12+): `auto` (mặc định), `force_custom_plan`, `force_generic_plan`. Có thể đặt cho từng phiên/tx (`SET LOCAL`) hoặc theo role/database.

**Trong dự án:** pgx mặc định `QueryExecModeCacheStatement` (named prepared statement). Dự án đặt `QueryExecModeCacheDescribe` ([pool.go](../../internal/platform/pg/pool.go) dòng 80-83) vì PgBouncer transaction mode (mục 10.3). CacheDescribe gửi câu qua **unnamed statement**, mà unnamed statement luôn được plan với giá trị thật, tức luôn custom plan. Khảo sát đã kiểm qua cả cổng 5432 và PgBouncer 6432: `idx_pv_flash` được dùng khi bind `$3`, plan ổn định qua 7 lần lặp (C1, dòng 1138). Khảo sát cũng ghi một bất biến ngầm: ai đổi sang CacheStatement, hoặc bật `max_prepared_statements` ở PgBouncer rồi dùng named statement, thì sau 5 lần các câu dạng `narg` có thể rơi về generic plan và mất partial index (dòng 1200).

### 5.12 work_mem và tràn đĩa

```sql
-- Chẩn đoán trong phiên, không đổi cấu hình server
SET work_mem = '64MB';
EXPLAIN (ANALYZE, BUFFERS) <câu popular trang 2>;
-- Sort Method đổi từ "external merge Disk: ~25MB" sang "quicksort Memory"
RESET work_mem;
```

Nhưng tăng `work_mem` chỉ chữa triệu chứng: câu popular trang 2 vẫn đọc và trả 50 000 dòng. Gốc rễ là thiếu LIMIT trong SQL. Và `work_mem` nhân theo node và theo kết nối: 30 kết nối x vài node sort x 64 MB có thể làm server OOM. Nếu cần, tăng cho riêng một role/truy vấn báo cáo (`SET LOCAL work_mem` trong tx), không tăng toàn cục. Theo dõi tràn đĩa qua `temp_blks_written` trong `pg_stat_statements` hoặc `log_temp_files`.

### 5.13 count(*) chậm

Vì MVCC, PG không giữ một con số "số dòng" chính xác: `count(*)` phải kiểm visibility từng dòng (index-only scan nhanh hơn chỉ khi visibility map mới). Các cách:

```sql
-- Ước lượng nhanh (từ lần ANALYZE/VACUUM gần nhất)
SELECT reltuples::bigint FROM pg_class WHERE oid = 'catalog.product_view'::regclass;

-- "Có ít nhất một?" thì dùng EXISTS, không count
SELECT EXISTS (SELECT 1 FROM marketing.voucher_wallets WHERE user_id = $1 AND coupon_id = $2);

-- Cần đếm chính xác thường xuyên: bảng đếm cập nhật trong cùng tx, hoặc bỏ "tổng số trang" khỏi UI
```

Listing của dự án trả `{items, nextCursor, hasMore}` không có `total` (C5 của khảo sát), đúng tinh thần này: `hasMore` lấy bằng cách xin `limit + 1` dòng.

### 5.14 Quy trình quan sát: pg_stat_statements, auto_explain, log

```sql
-- postgresql.conf: shared_preload_libraries = 'pg_stat_statements,auto_explain'
CREATE EXTENSION pg_stat_statements;

-- Top câu theo TỔNG thời gian (không phải trung bình): chỗ đáng tối ưu nhất
SELECT queryid, calls,
       round(total_exec_time::numeric, 1) AS tong_ms,
       round(mean_exec_time::numeric, 2)  AS tb_ms,
       rows,
       shared_blks_hit, shared_blks_read, temp_blks_written,
       left(query, 120) AS cau
FROM pg_stat_statements
ORDER BY total_exec_time DESC
LIMIT 20;
```

- `pg_stat_statements` gom theo `queryid` (câu đã chuẩn hoá, hằng thành `$n`). PG18 thêm cột parallel, `wal_buffers_full`, và tham số hoá giá trị `SET`.
- `auto_explain`: ghi plan vào log cho câu vượt `auto_explain.log_min_duration` (có `log_analyze`, `log_buffers`; `log_analyze` tốn overhead đo thời gian).
- `log_min_duration_statement = 500ms`: ghi câu chậm (không có plan).
- `pg_stat_activity`: câu đang chạy, `state`, `wait_event`, `xact_start` (tìm tx dài).
- `pg_stat_user_tables`/`pg_stat_user_indexes`: seq scan vs index scan, HOT, dead tuple.

Quy trình em sẽ nói: "Bật pg_stat_statements, lấy top 10 theo total time; với mỗi câu, lấy tham số thật từ log hoặc auto_explain, chạy EXPLAIN (ANALYZE, BUFFERS) trên bản sao dữ liệu; sửa; so lại số liệu trong pg_stat_statements sau khi reset."

### 5.15 Timeout: chặn câu xấu chạy vô hạn

DB và PgBouncer dev của dự án không đặt timeout nào: `statement_timeout = 0`, `idle_in_transaction_session_timeout = 0`, PgBouncer `query_timeout = 0` (khảo sát dòng 1357-1359), và khảo sát từng gặp một câu chạy quá 3 phút giữ một slot PgBouncer. Go thêm hạn phía client: `TimeoutTruyVanDong = 8s` cho mọi truy vấn động và `HanLayKetNoi = 10s` cho việc lấy/mở kết nối ([pg/timeout.go](../../internal/platform/pg/timeout.go)). Khi `context` hết hạn, pgx gửi CancelRequest cho PG để huỷ câu phía server. Nest không có hạn này, nên đây là một sai khác có chủ đích đã đăng ký (ID-015 trong [intentional-diffs.md](../intentional-diffs.md)).

### Câu hỏi nhanh tự kiểm

1. Viết lại `WHERE date(created_at) = $1` để dùng index.
2. Vì sao trang giữa của listing recent mất 22,6 ms trong khi trang 1 mất 0,07 ms? Sửa thế nào?
3. Bug `cursor + skip:1` là gì? Dự án xử lý ra sao và vì sao?
4. Vì sao `= ANY($1::uuid[])` tốt hơn `IN ($1,...,$n)`?
5. Tăng `work_mem` có sửa được câu popular trang 2 không?
6. Vì sao CacheDescribe giữ được custom plan?

<details><summary>Đáp án</summary>

1. `WHERE created_at >= $1::date AND created_at < $1::date + 1` (hoặc truyền hai mốc từ app).
2. Điều kiện keyset của Prisma nằm ở Filter (OR qua subselect), index chỉ thu hẹp theo status/deleted nên đọc và vứt 29 599 dòng. Sửa bằng row comparison `(created_at, id) < ($1, $2)` khớp `idx_pv_listing` để thành Index Cond, bỏ OFFSET.
3. Prisma lấy dòng cursor làm mốc rồi OFFSET 1; khi dòng cursor bị WHERE lọc hoặc cột sort dẫn đầu không phải id, có thể nuốt hoặc lặp dòng. Dự án port nguyên để parallel replay 0 diff, ghi backlog sửa sau cutover như thay đổi có version.
4. Một câu cho mọi độ dài: không thrash cache prepared/describe, pg_stat_statements gọn, không parse/plan lại.
5. Chỉ bớt tràn đĩa; vẫn đọc và trả 50 000 dòng. Gốc rễ là câu không LIMIT; Go thay bằng CTE MATERIALIZED + row_number lấy đúng `take` dòng.
6. Vì nó dùng unnamed statement; PG plan unnamed statement với giá trị tham số thật ở mỗi lần Bind.
</details>

Nguồn:
- https://www.postgresql.org/docs/current/indexes-expressional.html
- https://www.postgresql.org/docs/current/indexes-opclass.html
- https://www.postgresql.org/docs/current/pgtrgm.html
- https://www.postgresql.org/docs/current/functions-comparisons.html#ROW-WISE-COMPARISON
- https://www.postgresql.org/docs/current/functions-comparisons.html
- https://use-the-index-luke.com/no-offset (thứ cấp)
- https://www.postgresql.org/docs/current/queries-with.html#QUERIES-WITH-CTE-MATERIALIZATION
- https://www.postgresql.org/docs/current/queries-table-expressions.html#QUERIES-LATERAL
- https://www.postgresql.org/docs/current/sql-prepare.html
- https://www.postgresql.org/docs/current/ddl-partitioning.html#DDL-PARTITION-PRUNING
- https://www.postgresql.org/docs/current/storage-toast.html
- https://www.postgresql.org/docs/current/catalog-pg-class.html
- https://www.postgresql.org/docs/current/pgstatstatements.html
- https://www.postgresql.org/docs/current/auto-explain.html
- https://www.postgresql.org/docs/current/runtime-config-logging.html
- https://www.postgresql.org/docs/current/runtime-config-client.html
- https://wiki.postgresql.org/wiki/Don't_Do_This
- https://pkg.go.dev/github.com/jackc/pgx/v5

---

## 6. Full-text search trong PostgreSQL

### 6.1 tsvector và tsquery

- `tsvector`: văn bản đã tách thành **lexeme** (từ đã chuẩn hoá) kèm vị trí. `to_tsvector('simple', 'Điện thoại Samsung')` cho `'samsung':3 'thoại':2 'điện':1` (config `simple` chỉ hạ chữ thường, không stemming).
- `tsquery`: biểu thức tìm kiếm với toán tử `&` (và), `|` (hoặc), `!` (phủ định), `<->` (đứng liền nhau), `:*` (khớp tiền tố).
- Toán tử khớp: `tsvector @@ tsquery`.

```sql
SELECT to_tsvector('simple', 'dien thoai samsung') @@ to_tsquery('simple', 'dien:* & sam:*');  -- true
```

Các hàm dựng tsquery:

| Hàm | Đầu vào | Lỗi cú pháp? |
|---|---|---|
| `to_tsquery` | cú pháp toán tử đầy đủ (`a & b:*`) | có: input người dùng thô dễ gây lỗi (thành 500) |
| `plainto_tsquery` | chữ thường, AND mọi từ | không |
| `phraseto_tsquery` | cụm từ, dùng `<->` | không |
| `websearch_to_tsquery` (PG11+) | kiểu Google: `"cụm từ"`, `or`, `-loại` | không |

Với input của người dùng, `websearch_to_tsquery` là lựa chọn an toàn. Dự án vẫn dùng `to_tsquery` vì phải giữ đúng câu Nest phát (port nguyên), nhưng làm sạch input trước (mục 6.4).

### 6.2 Xếp hạng: ts_rank

`ts_rank(tsvector, tsquery)` tính điểm theo tần suất từ khớp; `ts_rank_cd` tính thêm độ gần (cover density). Không dùng thống kê toàn bộ corpus kiểu IDF hay BM25, nên chất lượng xếp hạng kém hơn Elasticsearch. Về hiệu năng: xếp hạng phải đọc tsvector của MỌI dòng khớp rồi mới sort và LIMIT. Từ khoá phổ biến khớp hàng chục nghìn dòng thì `ORDER BY ts_rank(...) LIMIT 24` vẫn phải tính rank cho cả hàng chục nghìn dòng đó.

### 6.3 unaccent và hàm IMMUTABLE

Tiếng Việt cần bỏ dấu để "dien thoai" khớp "điện thoại". Extension `unaccent` làm việc đó, nhưng hàm `unaccent(text)` là STABLE (phụ thuộc từ điển cấu hình qua search_path), nên không dùng trực tiếp được trong index hay generated column (cả hai đòi IMMUTABLE). Mẫu phổ biến: bọc thành hàm IMMUTABLE chỉ định rõ từ điển.

Dự án ([schema.sql](../../db/schema.sql) dòng 370-372):

```sql
CREATE FUNCTION catalog.immutable_unaccent(text) RETURNS text
    LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE
    AS $_$ SELECT unaccent('public.unaccent', $1) $_$;
```

và cột sinh tự động trên read model (dòng 626):

```sql
search_vector tsvector GENERATED ALWAYS AS (
  to_tsvector('simple'::regconfig,
    catalog.immutable_unaccent(COALESCE(name, '')) || ' ' ||
    catalog.immutable_unaccent(COALESCE(shop_name, '')))
) STORED
```

cộng GIN `idx_pv_search_vector` (dòng 1913).

Câu hỏi sâu hay gặp: "hàm này có thật sự IMMUTABLE không?" Không hẳn: nó "hứa" với PG là bất biến, nhưng nếu ai đổi file từ điển unaccent thì giá trị đã lưu trong cột STORED và index không tự cập nhật, chỉ đúng lại sau khi rebuild (UPDATE lại cột hoặc REINDEX). Đó là đánh đổi có ý thức. Ngoài ra config `simple` không có stemming hay từ đồng nghĩa; PG không có stemmer tiếng Việt sẵn, nên `simple` + unaccent là lựa chọn hợp lý.

Bug đã biết NB-008 ([nest-bugs.md](../nest-bugs.md)): tsquery KHÔNG unaccent trong khi `search_vector` thì có, nên khi ES sập và rơi về FTS, truy vấn có dấu như "sản phẩm" ra 0 kết quả (ES ra 53). Port nguyên, ghi backlog.

### 6.4 Câu FTS fallback của dự án và các lớp chống SQL injection

Khi Elasticsearch lỗi hoặc circuit breaker mở, `GET /api/v1/search` rơi về FTS trên PG ([internal/search/store_dynamic.go](../../internal/search/store_dynamic.go)). Câu dựng ra có dạng (comment dòng 152-157):

```sql
SELECT "id", "shop_id", ..., "is_flash_sale" FROM "catalog"."product_view"
WHERE "deleted" = 0 AND "status" = 1 AND "search_vector" @@ to_tsquery('simple', $1)
  [AND "category_id" = $n::uuid] [AND "shop_id" = $n::uuid] [AND "is_flash_sale" = $n]
  [AND "min_price" >= $n] [AND "min_price" <= $n] [AND "avg_rating" >= $n]
ORDER BY ts_rank("search_vector", to_tsquery('simple', $k)) DESC, "id" ASC
LIMIT $m
```

Các lớp phòng thủ (nói được từng lớp là điểm cộng lớn ở câu OWASP Injection):

1. **Mọi giá trị là tham số bind.** tsquery, id filter, cờ flash sale, giá, rating, LIMIT đều đi qua `$n`. Squirrel với `PlaceholderFormat(sq.Dollar)` (dòng 168) đánh số `$n` tự động; tsquery bind hai lần (WHERE và ORDER BY) nên đếm `$n` bằng tay là chỗ dễ sai nhất, spec §7.6 nêu đây là lý do cụ thể chọn squirrel.
2. **LIMIT cũng là bind** qua `Suffix("LIMIT ?", ...)` (dòng 194), không dùng `.Limit()` của squirrel (in literal vào SQL). Nhờ vậy chữ SQL chỉ phụ thuộc tập filter có mặt: 2^6 = 64 câu khác nhau, cache describe của pgx (LRU 512 mục mỗi connection trong pgx v5.11.0, khảo sát dòng 926 và 1157) không phình.
3. **Định danh đi qua một cửa duy nhất**: `pg.IdentQuote` ([pg/ident.go](../../internal/platform/pg/ident.go)) bọc `pgx.Identifier(...).Sanitize()`: bọc nháy kép, nhân đôi nháy kép bên trong, bỏ NUL. Chuỗi lạ chỉ thành một tên không tồn tại (lỗi 42703/42P01), không bao giờ thành SQL khác.
4. **Sort allowlist**: endpoint listing chỉ map 4 giá trị sort của API sang danh sách cột cố định (`sortAllowlist` trong [productview/store_dynamic.go](../../internal/catalog/productview/store_dynamic.go) dòng 54-63); giá trị ngoài map trả lỗi, không bao giờ nối chuỗi người dùng vào ORDER BY. Câu FTS có ORDER BY cố định (`ts_rank DESC, id ASC`).
5. **Làm sạch tsquery**: `toTsQuery` (dòng 131-145) tách từ theo khoảng trắng kiểu V8, bỏ mọi ký tự không phải chữ/số, gắn `:*`, nối bằng `&`. Ví dụ `"rustic-granite, x.y"` thành `"rusticgranite:* & xy:*"`. Người dùng không thể chèn toán tử tsquery (`|`, `!`, `(`), nên `to_tsquery` không lỗi cú pháp. Rỗng thì trả kết quả rỗng mà không chạy câu nào.
6. **Luật kiến trúc trong CI**: chỉ file `store_dynamic.go` được import squirrel; đối số chữ SQL của mọi sink DB khác phải là hằng biên dịch (luật L6-sql, test/arch, nhắc trong comment [selftest.go](../../internal/platform/pg/selftest.go)).
7. **Hạn truy vấn**: câu FTS chạy dưới `TimeoutTruyVanDong` 8 giây tính từ lúc có kết nối (mục 5.15).

### 6.5 PG FTS vs Elasticsearch

| Tiêu chí | PostgreSQL FTS | Elasticsearch/OpenSearch |
|---|---|---|
| Xếp hạng | `ts_rank` theo tần suất, không IDF | BM25 mặc định, tinh chỉnh boost |
| Phân tích ngôn ngữ | config có sẵn, không có tiếng Việt | analyzer, tokenizer, plugin ngôn ngữ, synonym |
| Fuzzy, gõ sai | không (cần pg_trgm riêng) | có (fuzziness) |
| Aggregation/facet | GROUP BY, chậm khi lớn | aggregation phân tán, nhanh |
| Nhất quán | cùng transaction với dữ liệu | near-real-time (refresh), đồng bộ qua pipeline |
| Scale | một node (hoặc replica đọc) | shard và replica ngang |
| Vận hành | không thêm hệ thống | thêm cluster, mapping, reindex |

Dự án dùng ES làm chính, PG FTS làm fallback có circuit breaker: lúc ES sập vẫn trả được kết quả "kém hơn nhưng có". Với EDR, tìm kiếm telemetry cho threat hunting cần ES/OpenSearch hoặc ClickHouse, không phải PG FTS (xem [MQ và search](06-mq-search.md)).

### Câu hỏi nhanh tự kiểm

1. Vì sao không dùng trực tiếp `unaccent()` trong generated column?
2. `to_tsquery` với input người dùng thô có rủi ro gì? Dự án chặn thế nào?
3. Vì sao LIMIT trong câu FTS là tham số bind chứ không phải literal?
4. Vì sao `ORDER BY ts_rank ... LIMIT 24` có thể chậm dù có GIN?
5. NB-008 là gì?

<details><summary>Đáp án</summary>

1. `unaccent` là STABLE, generated column và index đòi IMMUTABLE; dự án bọc thành `catalog.immutable_unaccent` chỉ định rõ từ điển.
2. Lỗi cú pháp (500) và người dùng chèn toán tử thay đổi ngữ nghĩa. Dự án lọc chỉ giữ chữ/số mỗi token, gắn `:*`, nối `&`, và bind như tham số.
3. Để số biến thể SQL chỉ phụ thuộc tập filter (64 câu), không nhân với mọi giá trị LIMIT, giữ cache describe gọn và pg_stat_statements sạch.
4. Phải tính rank cho mọi dòng khớp rồi mới sort/LIMIT; GIN chỉ giúp tìm dòng khớp.
5. tsquery không unaccent trong khi search_vector đã unaccent, nên truy vấn có dấu ra 0 kết quả khi rơi về FTS.
</details>

Nguồn:
- https://www.postgresql.org/docs/current/textsearch-controls.html
- https://www.postgresql.org/docs/current/textsearch-controls.html#TEXTSEARCH-RANKING
- https://www.postgresql.org/docs/current/textsearch-indexes.html
- https://www.postgresql.org/docs/current/unaccent.html
- https://www.postgresql.org/docs/release/18/
- https://www.elastic.co/guide/en/elasticsearch/reference/current/index-modules-similarity.html (thứ cấp)

---

## 7. Nội tại: MVCC, VACUUM, HOT, WAL, replication, TOAST

### 7.1 MVCC: nhiều phiên bản dòng

PostgreSQL không ghi đè dòng khi UPDATE. Nó ghi một **phiên bản mới** (tuple mới) và đánh dấu phiên bản cũ là đã hết hạn. Mỗi tuple có các cột hệ thống:

- `xmin`: ID của transaction đã tạo phiên bản này.
- `xmax`: ID của transaction đã xoá/cập nhật (hoặc đang khoá) phiên bản này; 0 nếu chưa.
- `ctid`: vị trí vật lý (trang, slot).

```sql
CREATE TEMP TABLE demo (id int PRIMARY KEY, v int);
INSERT INTO demo VALUES (1, 10);
SELECT xmin, xmax, ctid, * FROM demo;   -- xmin = X1, xmax = 0, ctid = (0,1)
UPDATE demo SET v = 11 WHERE id = 1;
SELECT xmin, xmax, ctid, * FROM demo;   -- xmin = X2, ctid = (0,2): một tuple MỚI
-- tuple (0,1) vẫn nằm trên trang với xmax = X2 cho tới khi được dọn
```

**Snapshot** quyết định phiên bản nào "nhìn thấy được": khi bắt đầu (một câu lệnh ở Read Committed, hoặc cả transaction ở Repeatable Read), PG chụp: transaction nào đã commit, transaction nào đang chạy. Một tuple nhìn thấy được nếu `xmin` đã commit trước snapshot và `xmax` chưa commit (hoặc bằng 0) tại snapshot.

Hệ quả:

- Đọc không chặn ghi và ghi không chặn đọc (khác với khoá đọc/ghi của DB dùng lock-based).
- UPDATE = INSERT phiên bản mới + đánh dấu bản cũ, nên bảng UPDATE nhiều sinh nhiều **dead tuple** (phiên bản không còn ai nhìn thấy).
- So sánh: MySQL InnoDB và Oracle giữ dòng mới tại chỗ và đưa bản cũ vào undo log; PG giữ cả hai trong heap. Đổi lại PG rollback rất rẻ (chỉ đánh dấu transaction aborted), nhưng cần VACUUM.

### 7.2 VACUUM và autovacuum

VACUUM thường (không FULL):

- Đánh dấu chỗ của dead tuple là tái sử dụng được (free space map), không trả đĩa cho OS (trừ các trang trống ở cuối bảng).
- Xoá entry index trỏ tới dead tuple.
- Cập nhật visibility map (trang all-visible giúp index-only scan và vacuum lần sau bỏ qua trang).
- Freeze tuple cũ (mục 7.4).
- Không chặn đọc/ghi (lock SHARE UPDATE EXCLUSIVE).

`VACUUM FULL` viết lại toàn bộ bảng thành bản gọn, trả đĩa cho OS, nhưng giữ ACCESS EXCLUSIVE suốt quá trình (chặn cả SELECT). PG19 có `REPACK (CONCURRENTLY)` làm việc tương tự mà không chặn; trước đó dùng extension `pg_repack`.

**Autovacuum** chạy VACUUM cho bảng khi số dead tuple vượt:

```
autovacuum_vacuum_threshold + autovacuum_vacuum_scale_factor * reltuples
        (mặc định 50)                 (mặc định 0.2)
```

ANALYZE tự động dùng scale 0.1. Từ PG13 có thêm ngưỡng theo số lần INSERT (để bảng chỉ insert cũng được vacuum/freeze). PG18 thêm `autovacuum_vacuum_max_threshold` để bảng rất lớn không phải chờ tới 20% dead tuple.

Với bảng 100 triệu dòng, 20% là 20 triệu dead tuple mới vacuum: quá muộn. Chỉnh per-table:

```sql
-- Bảng hàng đợi churn cao như outbox: vacuum sớm và thường xuyên
ALTER TABLE platform.outbox_events SET (
  autovacuum_vacuum_scale_factor = 0.01,
  autovacuum_vacuum_threshold = 1000,
  autovacuum_analyze_scale_factor = 0.02
);
```

Tham số toàn cục hay chỉnh: `autovacuum_max_workers`, `autovacuum_vacuum_cost_limit` (tăng để vacuum chạy nhanh hơn, mặc định khá dè dặt), `autovacuum_naptime`. PG19 có vacuum index song song cho autovacuum và bảng điểm ưu tiên `pg_stat_autovacuum_scores`.

**Kẻ thù của vacuum**: vacuum chỉ dọn được tuple mà KHÔNG transaction nào còn có thể nhìn thấy. Bất kỳ thứ gì giữ một snapshot cũ đều chặn dọn dẹp trên TOÀN cluster:

- Transaction mở lâu, đặc biệt `idle in transaction` (app BEGIN rồi quên COMMIT, hoặc giữ tx trong lúc gọi HTTP/AMQP).
- Replication slot không được tiêu thụ (consumer logical replication chết).
- Replica bật `hot_standby_feedback` chạy truy vấn dài.
- Prepared transaction (2PC) bỏ quên.

```sql
-- Tìm transaction dài
SELECT pid, state, now() - xact_start AS tuoi_tx, wait_event, left(query, 80)
FROM pg_stat_activity
WHERE xact_start IS NOT NULL
ORDER BY xact_start
LIMIT 10;

-- Slot treo
SELECT slot_name, active, restart_lsn FROM pg_replication_slots;
```

Đặt `idle_in_transaction_session_timeout` để tự cắt phiên idle in transaction. PG18 có thể tự drop slot idle quá lâu.

Liên hệ dự án: spec §7.8 chỉ ra outbox publisher của Nest giữ tới 100 row lock xuyên suốt 100 lần publish AMQP trong một tx. Ngoài giữ lock, đó là một tx dài giữ snapshot, cản vacuum và giữ một connection PgBouncer. Mẫu sửa ở mục 8.9.

### 7.3 Bloat

Bloat là phần không gian chiếm bởi dead tuple và chỗ trống không tái dùng hiệu quả. Hậu quả: seq scan đọc nhiều trang hơn, cache kém hiệu quả, index phình. Đo: `pgstattuple('bang')` (chính xác, tốn I/O) hoặc truy vấn ước lượng trên wiki; theo dõi `n_dead_tup` trong `pg_stat_user_tables`. Xử lý: vacuum thường xuyên hơn để ngăn; đã phình nặng thì `REPACK (CONCURRENTLY)` (PG19), `pg_repack`, hoặc `VACUUM FULL` trong cửa sổ bảo trì; index phình thì `REINDEX CONCURRENTLY` (PG12+).

### 7.4 XID wraparound và freezing

Transaction ID là số 32 bit (khoảng 4 tỷ giá trị), so sánh theo vòng tròn: với mỗi XID, khoảng 2 tỷ giá trị là "quá khứ" và 2 tỷ là "tương lai". Nếu một tuple không được xử lý và XID tiến thêm hơn 2 tỷ, tuple cũ bỗng trở thành "của tương lai" và biến mất khỏi mọi snapshot: mất dữ liệu.

Phòng chống: VACUUM **freeze** tuple đủ cũ (đánh dấu "thấy được với mọi transaction", không còn phụ thuộc XID). `autovacuum_freeze_max_age` (mặc định 200 triệu) buộc một lần vacuum chống wraparound chạy dù bảng không có dead tuple. `vacuum_failsafe_age` (PG14) bỏ qua giới hạn cost để vacuum chạy hết tốc lực khi nguy hiểm. Khi gần giới hạn, server cảnh báo trong log rồi cuối cùng từ chối cấp XID mới (từ chối mọi câu ghi) để bảo vệ dữ liệu. PG18 có eager freezing để freeze dần, tránh một lần vacuum chống wraparound khổng lồ.

```sql
-- Theo dõi tuổi XID
SELECT datname, age(datfrozenxid) FROM pg_database ORDER BY 2 DESC;
SELECT c.oid::regclass, age(c.relfrozenxid)
FROM pg_class c WHERE c.relkind = 'r' ORDER BY 2 DESC LIMIT 10;
```

Cảnh báo khi `age(datfrozenxid)` vượt, ví dụ, 50% của 2 tỷ là thực hành tốt. Bảng chỉ INSERT khổng lồ (như log, event) là nơi hay gặp vấn đề này.

### 7.5 HOT update (Heap-Only Tuple)

Khi UPDATE không đổi cột nào có index và trang heap còn chỗ, phiên bản mới nằm cùng trang, nối với bản cũ bằng chuỗi HOT, và KHÔNG thêm entry index nào (index vẫn trỏ tới tuple gốc, PG đi theo chuỗi). Dead HOT tuple được dọn bằng "page pruning" ngay khi truy cập trang, không cần chờ vacuum.

```sql
SELECT relname, n_tup_upd, n_tup_hot_upd,
       round(100.0 * n_tup_hot_upd / NULLIF(n_tup_upd, 0), 1) AS hot_pct
FROM pg_stat_user_tables
WHERE schemaname IN ('catalog', 'platform', 'trading')
ORDER BY n_tup_upd DESC
LIMIT 10;
```

Tăng tỉ lệ HOT: hạ `fillfactor` của bảng (ví dụ 80-90) để chừa chỗ trên mỗi trang; tránh index cột hay cập nhật; tách cột cập nhật thường xuyên sang bảng riêng. Phân tích `product_view` ở mục 3.14.

### 7.6 WAL và checkpoint

**WAL (Write-Ahead Log)**: mọi thay đổi được ghi vào log tuần tự trước khi trang dữ liệu được ghi xuống đĩa. COMMIT chỉ cần flush WAL (ghi tuần tự, nhanh), trang dữ liệu bẩn có thể nằm trong shared_buffers và được ghi sau. Khi crash, PG replay WAL từ checkpoint gần nhất.

**Checkpoint**: định kỳ (`checkpoint_timeout`, hoặc khi WAL vượt `max_wal_size`) ghi mọi trang bẩn xuống đĩa, sau đó WAL cũ hơn checkpoint có thể tái chế. Sau mỗi checkpoint, lần sửa đầu tiên trên một trang ghi cả trang (full-page image) vào WAL để chống ghi dở trang (torn page). Checkpoint quá thường xuyên thì nhiều full-page image (WAL phình); quá thưa thì khôi phục sau crash lâu.

`synchronous_commit = off`: COMMIT trả về trước khi WAL được flush. Nếu crash có thể mất vài transaction cuối (vài trăm mili giây), nhưng không hỏng dữ liệu. Có thể đặt cho từng transaction (ví dụ ghi log ít quan trọng), không nên cho tiền bạc.

### 7.7 Replication: streaming vs logical

| | Streaming (vật lý) | Logical |
|---|---|---|
| Gửi gì | luồng WAL nhị phân | thay đổi theo dòng đã giải mã (publication/subscription) |
| Phạm vi | toàn cluster | chọn bảng |
| Replica | hot standby chỉ đọc, giống hệt primary | bảng ghi được, schema có thể khác |
| Khác major version | không | được (dùng cho nâng cấp gần zero downtime) |
| Dùng cho | HA, failover, đọc mở rộng | nâng cấp, CDC, đồng bộ sang hệ khác |

Streaming có thể đồng bộ (`synchronous_standby_names`, COMMIT chờ replica xác nhận, không mất dữ liệu khi failover nhưng tăng độ trễ) hoặc bất đồng bộ (nhanh, có replication lag). Replication slot giữ WAL cho tới khi replica nhận, nên slot của replica chết làm đầy đĩa primary và cản vacuum.

PG19: `WAIT FOR LSN` trên standby giúp đọc-sau-ghi (app ghi xong lấy LSN, đọc replica thì chờ replica tới LSN đó), và bật logical replication không cần restart.

Liên hệ EDR: CDC qua logical decoding (ví dụ Debezium) là một cách đẩy thay đổi từ PG sang Kafka; outbox pattern là cách khác, chủ động hơn (dự án dùng outbox).

### 7.8 TOAST

Một tuple phải nằm vừa một trang 8 kB. Giá trị lớn (khi tuple vượt khoảng 2 kB) được nén và/hoặc tách sang bảng TOAST riêng, tuple chính chỉ giữ con trỏ. Nén bằng `pglz` hoặc `lz4` (PG14+). Hệ quả thực tế:

- `SELECT *` kéo cột TOAST phải đọc thêm bảng TOAST và giải nén, tốn I/O dù app không dùng cột đó.
- UPDATE một cột nhỏ không viết lại giá trị TOAST không đổi, nhưng UPDATE một jsonb lớn (dù đổi một key) ghi lại TOÀN BỘ giá trị TOAST.
- Bố cục trang: page header, mảng line pointer, tuple xếp từ cuối trang lên; mỗi tuple có header khoảng 23 byte, nên bảng nhiều dòng nhỏ tốn đáng kể cho header (lý do telemetry không hợp PG, mục 11.4).

Về `default_toast_compression` mặc định lz4 ở PG19: xem mâu thuẫn nguồn ở mục 1.2.

### Câu hỏi nhanh tự kiểm

1. UPDATE một dòng trong PG thực chất làm gì trên đĩa?
2. Một service mở transaction, gọi API bên ngoài 30 giây rồi mới COMMIT. Ảnh hưởng tới vacuum thế nào?
3. Vì sao bảng chỉ INSERT vẫn cần vacuum?
4. Điều kiện để UPDATE là HOT?
5. `synchronous_commit = off` có thể làm hỏng dữ liệu không?
6. Khác biệt chính giữa streaming và logical replication?

<details><summary>Đáp án</summary>

1. Ghi tuple mới (xmin = tx hiện tại), đặt xmax của tuple cũ; nếu không HOT thì chèn entry mới vào mọi index.
2. Snapshot của tx đó chặn vacuum dọn mọi dead tuple sinh ra sau khi nó bắt đầu, trên toàn cluster; còn giữ một connection và có thể giữ lock.
3. Để freeze tuple chống XID wraparound và cập nhật visibility map (index-only scan); PG13+ có ngưỡng autovacuum theo số INSERT.
4. Không đổi cột nào có index (kể cả cột trong biểu thức/predicate của index) và trang còn chỗ.
5. Không hỏng; chỉ có thể mất vài transaction đã báo COMMIT ngay trước khi crash.
6. Streaming gửi WAL vật lý, replica giống hệt và chỉ đọc, không khác major version; logical gửi thay đổi theo dòng cho bảng chọn lọc, khác version được, dùng cho nâng cấp/CDC.
</details>

Nguồn:
- https://www.postgresql.org/docs/current/mvcc-intro.html
- https://www.postgresql.org/docs/current/ddl-system-columns.html
- https://www.postgresql.org/docs/current/routine-vacuuming.html
- https://www.postgresql.org/docs/current/routine-vacuuming.html#AUTOVACUUM
- https://www.postgresql.org/docs/current/runtime-config-autovacuum.html
- https://www.postgresql.org/docs/current/routine-vacuuming.html#VACUUM-FOR-WRAPAROUND
- https://www.postgresql.org/docs/current/runtime-config-vacuum.html
- https://www.postgresql.org/docs/current/storage-hot.html
- https://www.postgresql.org/docs/current/wal-intro.html
- https://www.postgresql.org/docs/current/wal-configuration.html
- https://www.postgresql.org/docs/current/wal-async-commit.html
- https://www.postgresql.org/docs/current/warm-standby.html
- https://www.postgresql.org/docs/current/logical-replication.html
- https://www.postgresql.org/docs/current/storage-toast.html
- https://www.postgresql.org/docs/current/storage-page-layout.html
- https://postgresql.org/about/news/postgresql-19-released-3449

---

## 8. Transaction và đồng thời

### 8.1 Isolation level và các anomaly

Các hiện tượng (anomaly) cần phân biệt:

- **Dirty read**: đọc dữ liệu tx khác chưa commit.
- **Non-repeatable read**: đọc cùng một dòng hai lần trong một tx, lần hai thấy giá trị khác (tx khác vừa commit UPDATE).
- **Phantom read**: chạy cùng một truy vấn điều kiện hai lần, lần hai thấy thêm/bớt dòng (tx khác vừa INSERT/DELETE).
- **Lost update**: hai tx cùng đọc giá trị, cùng tính toán ở app, cùng ghi; bản ghi sau đè mất bản trước.
- **Write skew**: hai tx đọc cùng một tập dữ liệu, mỗi tx ghi vào chỗ KHÁC nhau dựa trên điều đã đọc, kết quả chung vi phạm bất biến (ví dụ hai bác sĩ trực cùng xin nghỉ vì "vẫn còn người kia trực").

Bảng theo tài liệu PG (Table 13.1) cộng hai anomaly hay hỏi:

| Mức | Dirty read | Non-repeatable | Phantom | Lost update (read-modify-write ở app) | Write skew |
|---|---|---|---|---|---|
| Read Uncommitted | không (PG coi như RC) | có thể | có thể | có thể | có thể |
| Read Committed (mặc định) | không | có thể | có thể | có thể | có thể |
| Repeatable Read | không | không | không (PG mạnh hơn chuẩn SQL) | không: tx sau lỗi 40001 | có thể |
| Serializable (SSI) | không | không | không | không | không: một tx lỗi 40001 |

Hai cột cuối là suy luận từ mô tả hành vi trong tài liệu, không nằm trong Table 13.1.

**Read Committed**: mỗi CÂU LỆNH thấy snapshot tại lúc câu bắt đầu. Điểm quan trọng nhất: khi UPDATE gặp một dòng đang bị tx khác sửa, nó CHỜ tx kia kết thúc, rồi **đánh giá lại WHERE trên phiên bản mới nhất** (cơ chế EvalPlanQual). Vì vậy câu này an toàn dưới RC, không lost update, không bán âm:

```sql
UPDATE marketing.flash_sale_items
SET sold_count = sold_count + $2
WHERE id = $1 AND sold_count + $2 <= allocated_stock
RETURNING sold_count;
-- 0 dòng trả về = hết hàng
```

Còn mẫu "SELECT ra app, tính, rồi UPDATE giá trị tuyệt đối" thì lost update dưới RC:

```sql
-- tx A và tx B cùng đọc sold_count = 9 (allocated = 10)
SELECT sold_count FROM marketing.flash_sale_items WHERE id = $1;   -- 9
-- app kiểm 9 < 10, cả hai đều "còn hàng"
UPDATE marketing.flash_sale_items SET sold_count = 10 WHERE id = $1;  -- cả hai ghi 10: bán 2, chỉ đếm 1
```

**Repeatable Read**: cả TRANSACTION dùng một snapshot (chụp ở câu đầu tiên). Nếu tx cố UPDATE/DELETE một dòng đã bị tx khác commit thay đổi sau snapshot, PG báo `ERROR: could not serialize access due to concurrent update` (SQLSTATE `40001`). App phải chạy lại cả tx.

**Serializable**: PG dùng SSI (Serializable Snapshot Isolation): như RR nhưng theo dõi phụ thuộc đọc-ghi bằng "predicate lock" (không chặn ai, chỉ ghi nhận) và huỷ một tx khi phát hiện vòng phụ thuộc có thể gây kết quả không tuần tự hoá được. Chặn được write skew. Cái giá: app phải sẵn sàng retry MỌI tx khi gặp 40001, và tỉ lệ huỷ tăng khi tranh chấp cao. Khai `READ ONLY` khi có thể để giảm huỷ.

Write skew ví dụ thật: "mỗi user nhận tối đa N voucher". Hai tx cùng đếm `SELECT count(*) FROM voucher_wallets WHERE user_id = $1` thấy N-1, cùng INSERT, thành N+1. Cả RC lẫn RR đều không chặn (hai tx chèn hai dòng khác nhau). Cách chặn: (1) ràng buộc DB, như `voucher_wallets_user_id_coupon_id_key UNIQUE (user_id, coupon_id)` của dự án (dòng 2207) cho bất biến "mỗi coupon một lần"; (2) khoá một dòng cha chung (`SELECT ... FROM iam.users WHERE id = $1 FOR UPDATE`) để tuần tự hoá; (3) Serializable + retry.

### 8.2 Retry 40001 và 40P01 trong Go

Quy tắc: retry phải chạy lại TOÀN BỘ closure của tx (đọc lại dữ liệu), không chỉ câu bị lỗi; và chỉ retry các mã lỗi tạm thời.

```go
package pgretry

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// coTheThuLai: 40001 serialization_failure, 40P01 deadlock_detected.
func coTheThuLai(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && (pgErr.Code == "40001" || pgErr.Code == "40P01")
}

// ChayTx chạy f trong một transaction, chạy lại cả f khi gặp lỗi tạm thời.
// f phải idempotent ở phía app (không gửi email, không gọi API ngoài bên trong).
func ChayTx(ctx context.Context, pool *pgxpool.Pool, opts pgx.TxOptions, f func(pgx.Tx) error) error {
	const toiDa = 5
	for lan := 1; ; lan++ {
		err := pgx.BeginTxFunc(ctx, pool, opts, f)
		if err == nil || !coTheThuLai(err) || lan == toiDa {
			return err
		}
		cho := time.Duration(lan*lan) * 10 * time.Millisecond // 10, 40, 90, 160 ms
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(cho):
		}
	}
}
```

Gọi: `pgretry.ChayTx(ctx, pool, pgx.TxOptions{IsoLevel: pgx.Serializable}, func(tx pgx.Tx) error { ... })`. Nên thêm jitter ngẫu nhiên vào thời gian chờ để các tx không retry đồng loạt. Dự án hiện chưa dùng Serializable ở đâu: `pg.BatDauTxHan` mở tx READ COMMITTED mặc định như Prisma ([pg/txhan.go](../../internal/platform/pg/txhan.go) dòng 68-77), và nhận diện lỗi PG bằng `errors.As(err, &pe)` với `*pgconn.PgError` trong [pg/loi.go](../../internal/platform/pg/loi.go).

### 8.3 Khoá dòng (row-level lock)

| Khoá | Ai lấy | Xung đột với |
|---|---|---|
| `FOR KEY SHARE` | kiểm tra FK phía con | `FOR UPDATE` |
| `FOR SHARE` | đọc và cấm người khác sửa | `FOR NO KEY UPDATE`, `FOR UPDATE` |
| `FOR NO KEY UPDATE` | UPDATE thường (không đổi cột khoá) | `FOR SHARE`, `FOR NO KEY UPDATE`, `FOR UPDATE` |
| `FOR UPDATE` | DELETE, UPDATE đổi cột khoá, hoặc khai báo tường minh | tất cả |

Vì UPDATE thường chỉ lấy `FOR NO KEY UPDATE`, nó không xung đột với `FOR KEY SHARE` mà kiểm tra FK lấy: chèn `order_items` tham chiếu `orders` không bị chặn bởi một UPDATE `orders.status` đang chạy.

Tuỳ chọn khi gặp dòng đang bị khoá:

- Mặc định: chờ.
- `NOWAIT`: báo lỗi ngay (`55P03 lock_not_available`).
- `SKIP LOCKED`: bỏ qua dòng đang bị khoá, chỉ lấy dòng còn rảnh. Dành cho hàng đợi; cho cái nhìn không nhất quán nên không dùng cho truy vấn nghiệp vụ thông thường.

Dự án: vote review khoá dòng review trước khi đọc/ghi vote: `SELECT id FROM catalog.product_reviews WHERE id = sqlc.arg(id)::text::uuid FOR UPDATE;` ([review.sql](../../db/query/catalog/review.sql) dòng 116, port `review-vote.service.ts:43,66`). Hai request vote cùng review được tuần tự hoá, tránh đếm sai `helpful_count`.

### 8.4 Khoá bảng: tóm tắt xung đột

| Mode | Lệnh tiêu biểu | Xung đột với |
|---|---|---|
| ACCESS SHARE | SELECT | ACCESS EXCLUSIVE |
| ROW SHARE | SELECT FOR UPDATE/SHARE | EXCLUSIVE, ACCESS EXCLUSIVE |
| ROW EXCLUSIVE | INSERT, UPDATE, DELETE, MERGE | SHARE, SHARE ROW EXCLUSIVE, EXCLUSIVE, ACCESS EXCLUSIVE |
| SHARE UPDATE EXCLUSIVE | VACUUM, ANALYZE, CREATE INDEX CONCURRENTLY, VALIDATE CONSTRAINT | chính nó, SHARE, SHARE ROW EXCLUSIVE, EXCLUSIVE, ACCESS EXCLUSIVE |
| SHARE | CREATE INDEX (thường) | ROW EXCLUSIVE, SHARE UPDATE EXCLUSIVE, SHARE ROW EXCLUSIVE, EXCLUSIVE, ACCESS EXCLUSIVE |
| SHARE ROW EXCLUSIVE | CREATE TRIGGER, ADD FOREIGN KEY | mọi mode trừ ACCESS SHARE, ROW SHARE |
| EXCLUSIVE | REFRESH MATERIALIZED VIEW CONCURRENTLY | mọi mode trừ ACCESS SHARE |
| ACCESS EXCLUSIVE | DROP, TRUNCATE, phần lớn ALTER TABLE, VACUUM FULL, CLUSTER, LOCK TABLE | tất cả |

Ba điều cần nhớ: (1) SELECT chỉ bị chặn bởi ACCESS EXCLUSIVE; (2) `CREATE INDEX` thường chặn ghi, `CONCURRENTLY` thì không; (3) lock queue (mục 2.9).

### 8.5 Deadlock

```
tx A: UPDATE accounts SET bal = bal - 100 WHERE id = 1;   -- khoá dòng 1
tx B: UPDATE accounts SET bal = bal - 50  WHERE id = 2;   -- khoá dòng 2
tx A: UPDATE accounts SET bal = bal + 100 WHERE id = 2;   -- chờ B
tx B: UPDATE accounts SET bal = bal + 50  WHERE id = 1;   -- chờ A  => vòng chờ
```

PG không phát hiện ngay: một tx chờ khoá quá `deadlock_timeout` (mặc định 1 giây) thì PG kiểm đồ thị chờ; có vòng thì huỷ một tx với `40P01 deadlock_detected`. Log ghi chi tiết hai câu.

Phòng tránh:

1. **Khoá theo thứ tự nhất quán**: luôn khoá id nhỏ trước. Với nhiều dòng:
   ```sql
   SELECT id FROM catalog.inventories WHERE sku_id = ANY($1::uuid[]) ORDER BY sku_id FOR UPDATE;
   ```
   Checkout giỏ hàng nhiều SKU là chỗ deadlock kinh điển nếu hai giỏ chứa cùng SKU theo thứ tự khác nhau.
2. Tx ngắn, không gọi I/O bên ngoài trong tx.
3. Retry tx bị huỷ (40P01 nằm trong danh sách retry ở mục 8.2).

Một loại "deadlock" không phải của PG mà của pool: spec §7.5 ② kể `AuditService.log` của Nest lấy connection THỨ HAI từ pool trong khi tx đang giữ connection thứ nhất. Dưới tải cao, mọi connection đều đang giữ tx và chờ connection thứ hai, pool cạn, tất cả treo. PG không phát hiện được vì không có vòng chờ khoá nào trong DB. Mục 10.5.

### 8.6 Advisory lock

Advisory lock là khoá theo một số nguyên do app tự định nghĩa ý nghĩa, PG chỉ đảm bảo loại trừ lẫn nhau.

| Hàm | Phạm vi | Chờ? |
|---|---|---|
| `pg_advisory_lock(key)` | phiên, phải `pg_advisory_unlock` | chờ |
| `pg_try_advisory_lock(key)` | phiên | không chờ, trả bool |
| `pg_advisory_xact_lock(key)` | transaction, tự nhả khi COMMIT/ROLLBACK | chờ |
| `pg_try_advisory_xact_lock(key)` | transaction | không chờ |

Dùng cho: chỉ một instance chạy cron, tuần tự hoá thao tác trên một thực thể không có dòng để khoá (ví dụ cây danh mục), leader election đơn giản.

Qua PgBouncer transaction mode, **session-level advisory lock không dùng được** (connection server có thể thuộc client khác ở tx sau, khoá "rò" sang client khác hoặc được nhả nhầm). Phải dùng bản `xact`.

**Trong dự án** ([pg/lock.go](../../internal/platform/pg/lock.go)):

```go
func TryAdvisoryXactLock(ctx context.Context, tx pgx.Tx, key string) (bool, error) {
	var locked bool
	err := tx.QueryRow(ctx,
		`SELECT pg_try_advisory_xact_lock(hashtext($1)) AS locked`, key).Scan(&locked)
	return locked, err
}
```

Có hai điểm thiết kế đáng nói:

1. **Xact lock**, vì PgBouncer transaction mode; mọi câu sau đó phải đi trên CÙNG tx.
2. **Hash phía server bằng `hashtext($1)`**, với đúng chuỗi literal mà Nest dùng (`outbox-cleanup.service.ts:36`, `idempotency-cleanup.service.ts:23`). Vì sao không hash trong Go (ví dụ FNV, xxhash) rồi truyền số? Vì khoá chỉ loại trừ nhau khi hai bên tính ra CÙNG một số nguyên. Nest gọi `hashtext('...')` trên server; nếu Go tự hash bằng thuật toán khác thì cùng chuỗi `"outbox-cleanup"` ra hai số khác nhau, Go và Nest cầm hai khoá khác nhau, không loại trừ nhau, và cron chạy đôi (spec §6.5 nguy cơ #1). Muốn hash trong Go thì phải tái hiện chính xác thuật toán nội bộ của `hashtext` (không được tài liệu chính thức mô tả; chưa xác minh tính ổn định giữa các major version), quá rủi ro. Để server làm thì luôn khớp vì cả hai backend nói chuyện với cùng một server.

Khoá cây danh mục dùng bản chờ `AdvisoryXactLock` (`pg_advisory_xact_lock(hashtext($1))`) để hai thao tác move không chạy chồng. Kết hợp với `TxHan.Chay` (ctx có hạn), câu đang chờ advisory lock cũng bị huỷ đúng hạn ([pg/txhan.go](../../internal/platform/pg/txhan.go) dòng 141-157).

Lưu ý: `hashtext` trả int4, nên không gian khoá nhỏ hơn bigint và có thể đụng giữa hai chuỗi khác nhau (hai việc khác nhau vô tình loại trừ nhau, ảnh hưởng hiệu năng chứ không sai đúng). Có thể dùng dạng hai tham số `pg_advisory_xact_lock(int4, int4)` để tách "không gian tên".

### 8.7 Timeout

| Tham số | Tác dụng |
|---|---|
| `statement_timeout` | huỷ câu lệnh chạy quá lâu |
| `lock_timeout` | huỷ câu nếu chờ khoá quá lâu (quan trọng cho migration) |
| `idle_in_transaction_session_timeout` | cắt phiên idle trong tx quá lâu (bảo vệ vacuum) |
| `idle_session_timeout` (PG14) | cắt phiên idle ngoài tx |
| `transaction_timeout` (PG17, chưa xác minh trên release notes) | giới hạn tổng thời gian một tx |
| `deadlock_timeout` | bao lâu thì kiểm deadlock (mặc định 1s) |

Đặt theo role/database (`ALTER ROLE app SET statement_timeout = '10s'`) hoặc `SET LOCAL` trong tx (an toàn qua PgBouncer).

Dự án: DB dev không đặt timeout nào (mục 5.15). Go tự giới hạn ở phía client: `TimeoutTruyVanDong` 8s, `HanLayKetNoi` 10s ([pg/timeout.go](../../internal/platform/pg/timeout.go)), và `HanTx` tái hiện `maxWait`/`timeout` của interactive transaction Prisma (production: chờ lấy kết nối 2s, tổng tx 5s; môi trường khác 10s/300s) với bộ hẹn giờ tự ROLLBACK khi quá hạn ([pg/txhan.go](../../internal/platform/pg/txhan.go) dòng 17-32, 100-118). Hạn phía client không thay được hạn phía server: client chết mà câu vẫn chạy (khảo sát dòng 1429 ghi lại đúng chuyện này: backend PG vẫn chạy sau khi client bị dừng, phải `pg_cancel_backend`).

### 8.8 Optimistic locking

Không khoá khi đọc; khi ghi thì kiểm "dữ liệu chưa bị ai đổi kể từ lúc mình đọc" bằng cột `version`:

```sql
UPDATE marketing.coupons
SET discount_value = $3, version = version + 1, updated_at = $4
WHERE id = $1 AND version = $2
RETURNING version;
-- 0 dòng => có người sửa trước => trả 409 hoặc đọc lại và thử lại
```

Dự án có cột `version` ở `marketing.coupons`, `platform.feature_flags`, `trading.cart_items`, `trading.orders`, `trading.payments` ([schema.sql](../../db/schema.sql) dòng 853, 993, 1243, 1319, 1368). Spec §7.4 ghi hợp đồng: CAS trên `coupons.version` dùng annotation `:execrows` của sqlc, `0` nghĩa là mất race, trả 409.

Biến thể thường tốt hơn cho bộ đếm: **guard nghiệp vụ** thay vì version, vì không cần đọc trước:

```sql
UPDATE marketing.coupons
SET usage_count = usage_count + 1
WHERE id = $1 AND (usage_limit = 0 OR usage_count < usage_limit)
RETURNING usage_count;
-- CHECK chk_usage_count_lte_limit là lưới an toàn cuối
```

Spec §3.1 ghi codebase Nest đã thoát khỏi Prisma 63 lần trong 21 file, và tính đúng đắn nằm chính ở các câu như `UPDATE ... WHERE guard RETURNING`, `FOR UPDATE SKIP LOCKED`, `pg_try_advisory_xact_lock`, `ON CONFLICT DO NOTHING RETURNING`, nơi ORM không giúp gì. Đó là một lý do chọn sqlc + pgx: trong Go với sqlc, viết SQL thẳng là cách tự nhiên.

Một điểm tinh tế trong sqlc (spec §7.4): annotation quyết định ý nghĩa của "0 dòng". `:one` trả `pgx.ErrNoRows` khi 0 dòng (dùng làm tín hiệu "hết hàng"), `:many` trả slice rỗng. Nhầm hai cái là đảo ngược tín hiệu nghiệp vụ (hết hàng thành công). Dự án viết header hợp đồng annotation trong từng file `.sql` và có integration test trên PG thật cho mỗi câu.

### 8.9 INSERT ... ON CONFLICT và idempotency

```sql
INSERT INTO t (...) VALUES (...)
ON CONFLICT (cot_unique) DO NOTHING;                       -- bỏ qua nếu trùng
ON CONFLICT (cot_unique) DO UPDATE SET x = EXCLUDED.x;     -- upsert
ON CONFLICT ON CONSTRAINT ten_constraint DO ...;
ON CONFLICT DO NOTHING;                                    -- KHÔNG target: nuốt MỌI vi phạm unique/exclusion
```

`ON CONFLICT` nguyên tử với truy cập đồng thời: hai INSERT cùng khoá thì một thắng, một rơi vào nhánh conflict (nếu tx đầu chưa commit, tx sau CHỜ tới khi tx đầu commit hoặc rollback rồi mới quyết định). `DO UPDATE` cần conflict target là unique index/constraint (không deferrable). PG19 thêm `DO SELECT ... RETURNING` để lấy luôn dòng đã tồn tại. `MERGE` có từ PG15, `MERGE ... RETURNING` từ PG17.

**Idempotency key của dự án** ([idempotency.go](../../internal/platform/idempotency/idempotency.go), [idempotency.sql](../../db/query/platform/idempotency.sql)), port từ Nest, kiểu Stripe, dùng cho review write (lát 3g):

1. Trong một tx (`pg.BatDauTxHan`): `INSERT INTO platform.idempotency_keys (...) VALUES (..., 'IN_PROGRESS', ...) ON CONFLICT DO NOTHING RETURNING key` (idempotency.sql dòng 7-17).
2. Có dòng trả về: lần đầu, chạy handler.
3. Không có dòng: đọc dòng cũ theo PK `(user_id, endpoint, key)`:
   - hash SHA-256 của body khác: 422 (khoá bị dùng lại với body khác);
   - `COMPLETED`: phát lại status và body đã lưu;
   - `IN_PROGRESS` và khoá dưới 30 giây: 409 (đang xử lý);
   - khoá cũ hơn 30 giây: chiếm lại (`UPDATE ... SET locked_at = now`), chạy như lần đầu.
4. Handler thành công: `UPDATE ... SET status = 'COMPLETED', status_code, response_body`. Lỗi: `DELETE` dòng (release). TTL 24 giờ.

Rủi ro của `ON CONFLICT DO NOTHING` không target, cả ở `idempotency_keys` lẫn `platform.processed_events` (spec §7.4): nó nuốt MỌI vi phạm unique/exclusion, không chỉ vi phạm trên khoá mình nghĩ. Hiện `idempotency_keys` chỉ có PK (dòng 1708), nên chỉ PK có thể xung đột. Nhưng nếu sau này ai thêm một UNIQUE khác (ví dụ trên `request_hash`), một INSERT vi phạm unique mới sẽ im lặng thành "đã tồn tại", rồi bước đọc theo PK không thấy dòng nào. Code Go đã có nhánh cho tình huống này: không thấy dòng thì trả 409 "Idempotency key state inconsistent, please retry" (`errKhongNhat`, idempotency.go dòng 158-160) thay vì giả định sai. Spec yêu cầu giữ dạng không target để khớp Nest; khi viết mới, em sẽ luôn ghi rõ target `ON CONFLICT (user_id, endpoint, key)`.

### 8.10 Hàng đợi bằng bảng với SKIP LOCKED (outbox publisher)

Dự án ghi outbox trong cùng tx với nghiệp vụ (Go: `outbox.Ghi(ctx, tx, ...)`, [outbox.go](../../internal/platform/outbox/outbox.go), câu INSERT ở [outbox.sql](../../db/query/platform/outbox.sql)), nhưng publisher vẫn ở Nest (SP4 sẽ port). Publisher của Nest dùng `FOR UPDATE SKIP LOCKED` (an toàn khi chạy nhiều instance) nhưng giữ tới 100 row lock xuyên suốt 100 lần publish AMQP trong một tx (spec §7.8 Rổ 1 nêu cần sửa).

Mẫu đúng: tx ngắn để claim, publish ngoài tx, tx ngắn để đánh dấu. Enum `platform."OutboxStatus"` hiện chỉ có `'PENDING','PUBLISHED','FAILED'` (dòng 237-241), không có trạng thái "đang xử lý". Một cách không cần thêm enum (đề xuất, chưa làm): dùng `next_retry_at` làm "lease" (hạn thuê), vì bảng đã có index `outbox_events_status_next_retry_at_idx (status, next_retry_at)` (dòng 2361):

```sql
-- tx ngắn 1: claim một lô, đặt lease 30 giây
WITH c AS (
  SELECT id FROM platform.outbox_events
  WHERE status = 'PENDING' AND (next_retry_at IS NULL OR next_retry_at <= $1)
  ORDER BY created_at
  LIMIT 100
  FOR UPDATE SKIP LOCKED
)
UPDATE platform.outbox_events o
SET next_retry_at = $1 + interval '30 seconds'
FROM c WHERE o.id = c.id
RETURNING o.id, o.event_type, o.payload;
-- COMMIT ngay: lock nhả, các worker khác thấy lease chưa hết hạn nên bỏ qua

-- ngoài tx: publish lên RabbitMQ, chờ publisher confirm

-- tx ngắn 2: đánh dấu đã gửi, gộp một câu
UPDATE platform.outbox_events SET status = 'PUBLISHED', published_at = $2
WHERE id = ANY($1::bigint[]);
-- Lỗi: tăng retry_count, đặt next_retry_at theo backoff, quá max_retries thì FAILED
```

`$1` là mốc thời gian UTC do app gửi (cột là `timestamp` không múi giờ). Đánh đổi:

- At-least-once: worker chết sau khi publish nhưng trước tx 2 thì lease hết hạn và sự kiện được gửi lại. Consumer phải idempotent (dự án có `platform.processed_events (event_id, consumer)` làm inbox dedup).
- SKIP LOCKED và nhiều worker phá thứ tự toàn cục. Nếu cần thứ tự theo aggregate, khoá theo `aggregate_id` (advisory lock `hashtext(aggregate_id)`) hoặc dùng partition key/consistent hash ở tầng MQ.
- Partial index `outbox_pending_idx (created_at) WHERE status = 'PENDING'` giữ index nhỏ, nhưng entry chết vẫn tích tới khi vacuum: bảng churn cao cần autovacuum per-table (mục 7.2).

Chi tiết RabbitMQ (publisher confirm, consumer ack, dedup) ở [MQ và search](06-mq-search.md).

### 8.11 Chống bán vượt (oversell) cho flash sale

Ba tầng, từ đơn giản tới chịu tải cao:

**(1) UPDATE có điều kiện nguyên tử** (đủ cho phần lớn trường hợp):

```sql
UPDATE marketing.flash_sale_items
SET sold_count = sold_count + $2, updated_at = $3
WHERE id = $1 AND sold_count + $2 <= allocated_stock
RETURNING sold_count, allocated_stock;
```

Một câu, RC đánh giá lại WHERE sau khi chờ khoá, không cần SELECT trước, không cần Serializable. 0 dòng = hết hàng (sqlc `:one` trả `pgx.ErrNoRows`). Spec §7.4 ghi các câu reserve/release/confirmSold tồn kho dạng CAS + `RETURNING` với `:one`, `ErrNoRows` nghĩa là `OUT_OF_STOCK`/`INSUFFICIENT_RESERVED` thành 409. Các câu này thuộc SP4/SP5, Go CHƯA port.

**(2) CHECK constraint làm lưới an toàn**: `flash_sale_items_sold_le_allocated_chk CHECK (sold_count <= allocated_stock)` (dòng 901) và `allocated_stock >= 0`, `sold_count >= 0`. Dù code ở đâu viết sai (quên điều kiện, chạy song song Nest/Go), DB từ chối với `23514 check_violation`. Như đã nêu ở mục 2.5, `catalog.inventories` chưa có CHECK tương đương.

**(3) Redis Lua khi tải đỉnh**: hàng chục nghìn request/giây vào CÙNG một dòng PG bị tuần tự hoá bởi row lock: mỗi tx phải chờ tx trước commit (gồm cả flush WAL), throughput một dòng bị chặn ở mức vài nghìn tx/giây tuỳ phần cứng, và hàng đợi khoá kéo theo connection pool cạn. Nest dùng hai script Lua chạy nguyên tử trên Redis (`flash_purchase.lua`, `flash_compensate.lua`): kiểm và trừ tồn trong RAM một bước, rồi đẩy đơn vào hàng đợi để ghi PG bất đồng bộ, có đối soát (reconcile) về PG. Go chưa port (SP5). Đánh đổi: Redis không bền bằng PG (mất dữ liệu khi failover nếu chưa persist), nên PG vẫn là nguồn sự thật và CHECK vẫn giữ; cần job đối soát.

Các cách khác cho "dòng nóng": chia tồn kho thành nhiều bucket (N dòng, mỗi dòng giữ một phần, chọn ngẫu nhiên), hoặc hàng đợi tuần tự một consumer.

### Câu hỏi nhanh tự kiểm

1. Vì sao `UPDATE ... SET stock = stock - 1 WHERE id = $1 AND stock > 0` an toàn dưới Read Committed?
2. Repeatable Read của PG có phantom không? Có write skew không?
3. Vì sao advisory lock trong dự án phải hash bằng `hashtext` phía server?
4. Vì sao session advisory lock không dùng được qua PgBouncer transaction mode?
5. `ON CONFLICT DO NOTHING` không target có rủi ro gì? Code Go phòng thế nào?
6. Vì sao publisher outbox không nên publish AMQP trong lúc giữ `FOR UPDATE`?
7. Kể ba tầng chống oversell.

<details><summary>Đáp án</summary>

1. UPDATE chờ tx đang giữ dòng, rồi đánh giá lại WHERE trên phiên bản mới nhất (EvalPlanQual); nếu `stock` đã về 0 thì không cập nhật.
2. Không phantom (PG mạnh hơn chuẩn). Có write skew; chỉ Serializable chặn.
3. Để Go và Nest tính cùng một key từ cùng chuỗi; hash trong Go bằng thuật toán khác ra key khác, hai backend không loại trừ nhau, cron chạy đôi.
4. Khoá gắn với phiên server; ở transaction mode phiên server được chia cho client khác sau mỗi tx, khoá rò hoặc nhả nhầm. Dùng bản xact.
5. Nuốt mọi vi phạm unique/exclusion, kể cả trên constraint khác PK. Go đọc lại theo PK; không thấy dòng thì trả 409 "state inconsistent" thay vì giả định.
6. Tx dài: giữ lock, giữ snapshot cản vacuum, giữ connection PgBouncer; publish chậm làm chậm cả hệ thống. Tách claim, publish, mark thành hai tx ngắn và một bước ngoài tx.
7. UPDATE có điều kiện nguyên tử; CHECK constraint lưới an toàn; Redis Lua cho tải đỉnh + đối soát về PG.
</details>

Nguồn:
- https://www.postgresql.org/docs/current/transaction-iso.html
- https://www.postgresql.org/docs/current/transaction-iso.html#XACT-READ-COMMITTED
- https://www.postgresql.org/docs/current/transaction-iso.html#XACT-REPEATABLE-READ
- https://www.postgresql.org/docs/current/transaction-iso.html#XACT-SERIALIZABLE
- https://www.postgresql.org/docs/current/errcodes-appendix.html
- https://www.postgresql.org/docs/current/explicit-locking.html#LOCKING-ROWS
- https://www.postgresql.org/docs/current/explicit-locking.html#LOCKING-TABLES
- https://www.postgresql.org/docs/current/explicit-locking.html#LOCKING-DEADLOCKS
- https://www.postgresql.org/docs/current/explicit-locking.html#ADVISORY-LOCKS
- https://www.postgresql.org/docs/current/sql-select.html#SQL-FOR-UPDATE-SHARE
- https://www.postgresql.org/docs/current/functions-admin.html#FUNCTIONS-ADVISORY-LOCKS
- https://www.postgresql.org/docs/current/runtime-config-locks.html
- https://www.postgresql.org/docs/current/runtime-config-client.html
- https://www.postgresql.org/docs/current/sql-insert.html#SQL-ON-CONFLICT
- https://www.postgresql.org/docs/current/sql-merge.html
- https://www.pgbouncer.org/features.html
- https://pkg.go.dev/github.com/jackc/pgx/v5

---

## 9. Partitioning

### 9.1 Khái niệm

Declarative partitioning (PG10+): một bảng "cha" logic, dữ liệu thật nằm ở các bảng con (partition) chia theo một khoá phân vùng.

| Kiểu | Chia theo | Ví dụ |
|---|---|---|
| RANGE | khoảng giá trị | theo tháng của `created_at` |
| LIST | danh sách giá trị | theo `region` hay `tenant_tier` |
| HASH (PG11+) | `hash(key) mod N` | chia đều theo `agent_id` khi không có trục thời gian |

```sql
CREATE TABLE audit_logs (
  id uuid NOT NULL,
  created_at timestamptz NOT NULL,
  actor_id uuid,
  action text NOT NULL,
  PRIMARY KEY (id, created_at)            -- PK/UNIQUE phải chứa khoá phân vùng
) PARTITION BY RANGE (created_at);

CREATE TABLE audit_logs_2026_12 PARTITION OF audit_logs
  FOR VALUES FROM ('2026-12-01') TO ('2027-01-01');
CREATE TABLE audit_logs_default PARTITION OF audit_logs DEFAULT;  -- PG11+: lưới an toàn
```

Lợi ích:

- **Xoá dữ liệu cũ tức thì**: `DETACH` rồi `DROP` một partition là thao tác O(1), không sinh dead tuple, không cần vacuum. So với `DELETE FROM ... WHERE created_at < ...` trên hàng trăm triệu dòng (chậm, sinh bloat, giữ lock lâu).
- **Partition pruning**: truy vấn có điều kiện trên khoá phân vùng chỉ đọc partition liên quan.
- Mỗi partition có index nhỏ hơn, vacuum từng phần, có thể đặt tablespace khác cho dữ liệu cũ.

Cái giá:

- PK/UNIQUE phải chứa mọi cột khoá phân vùng (không có unique toàn cục chỉ trên `id`).
- Phải tạo trước partition cho dữ liệu tương lai (hoặc có DEFAULT).
- Quá nhiều partition (hàng nghìn) làm planning chậm và tốn bộ nhớ.
- Truy vấn không có điều kiện khoá phân vùng phải quét mọi partition.

### 9.2 Partition pruning

- Lúc lập plan: điều kiện là hằng (`created_at >= '2026-06-01'`), planner loại partition ngay; EXPLAIN chỉ liệt kê partition còn lại.
- Lúc chạy (PG11+): điều kiện là tham số của generic plan, hoặc giá trị từ subquery/join; EXPLAIN ANALYZE hiện `Subplans Removed: N`.
- `enable_partition_pruning` (mặc định on).

Bẫy: bọc hàm quanh khoá phân vùng (`date_trunc('month', created_at) = ...`) làm mất pruning, giống như mất index.

### 9.3 Index trên bảng partitioned

`CREATE INDEX` trên bảng cha tự tạo index trên mọi partition (và partition tạo sau), nhưng nó khoá ghi mọi partition trong lúc build và KHÔNG hỗ trợ `CONCURRENTLY` trên bảng cha. Mẫu không chặn ghi:

```sql
-- 1. Index "vỏ" trên riêng bảng cha: tức thì, trạng thái INVALID
CREATE INDEX idx_search_log_zero ON ONLY search.search_log (created_at) WHERE result_count = 0;
-- 2. Từng partition, CONCURRENTLY
CREATE INDEX CONCURRENTLY search_log_2026_06_created_at_idx
  ON search.search_log_2026_06 (created_at) WHERE result_count = 0;
-- 3. Gắn vào index cha; khi mọi partition đã gắn, index cha thành VALID
ALTER INDEX search.idx_search_log_zero ATTACH PARTITION search.search_log_2026_06_created_at_idx;
```

**Trong dự án** đúng mẫu này: `search.search_log PARTITION BY RANGE (created_at)` ([schema.sql](../../db/schema.sql) dòng 1177-1188), partition `search_log_2026_05` và `search_log_2026_06` (dòng 1196, 1214, gắn ở dòng 1433, 1440), PK `(id, created_at)` (dòng 1748), index `ON ONLY` trên bảng cha (`idx_search_log_zero` dòng 2375, `search_log_query_created_at_idx` dòng 2389), index từng partition (dòng 2382-2410) và `ALTER INDEX ... ATTACH PARTITION` (dòng 2599-2634).

### 9.4 Retention và tạo trước partition: bài học NB-015

```sql
-- Retention không khoá nặng (PG14+)
ALTER TABLE search.search_log DETACH PARTITION search.search_log_2026_05 CONCURRENTLY;
DROP TABLE search.search_log_2026_05;
```

Bài học thật của dự án, NB-015 ([nest-bugs.md](../nest-bugs.md)): cron của Nest chỉ tạo partition tháng kế tiếp khoảng 6 giờ trước khi cần. Lỡ một lần (máy suspend, timer trễ qua 00:00Z thì còn tạo nhầm tháng) là mọi INSERT vào `search_log` lỗi suốt tháng thiếu partition (`ERROR: no partition of relation "search_log" found for row`, SQLSTATE 23514), và vì INSERT bị nuốt, `/search/popular` và suggestions rỗng dần mà không ai thấy, chỉ lộ qua cặp ERROR + STATEMENT trong log Postgres. NB-015 ghi tháng 07-09 đã lỡ. Snapshot schema chỉ có partition tháng 05 và 06/2026 và KHÔNG có partition DEFAULT.

Go ghi `search_log` bằng goroutine nền với hạn 5 giây ([search_log.go](../../internal/search/search_log.go)), lỗi thì warn rồi nuốt như Nest (test `TestGhiSearchLog_ThieuPartition_NuotLoiVaCanhBao`). Cron tạo partition vẫn ở Nest tới SP4. Spec §7.1 (điều kiện 3) nêu `CREATE/DROP TABLE ... PARTITION OF` cần nội suy identifier nên phải qua `identQuote()`, và §7.6 yêu cầu phép tính tháng retention có unit test riêng: lệch một tháng là `DROP TABLE` xoá dữ liệu còn trong hạn.

Cách làm đúng (đề xuất trong NB-015):

1. Tạo trước 2-3 tháng, cron chạy hằng ngày và idempotent (`CREATE TABLE IF NOT EXISTS ... PARTITION OF`).
2. Có partition DEFAULT làm lưới an toàn. Lưu ý: khi đã có DEFAULT, tạo partition mới phải quét DEFAULT để chắc không có dòng nào thuộc khoảng mới (nếu có thì lệnh lỗi, phải chuyển dòng ra trước); giữ DEFAULT gần như rỗng và cảnh báo khi có dòng rơi vào.
3. Giám sát: cảnh báo khi số partition tương lai < N (`pg_inherits`), INSERT lỗi thì cảnh báo chứ không nuốt im.
4. Hoặc dùng extension pg_partman (thứ cấp) để tự động hoá.

### 9.5 Liên hệ EDR

Nếu giữ trong PG những bảng ghi theo thời gian khối lượng vừa phải (audit log, lịch sử lệnh từ xa, alert đã gom), partition theo tháng/tuần giúp retention theo chính sách (ví dụ giữ audit 1 năm) chỉ bằng DROP partition, và truy vấn "30 ngày gần nhất" chỉ chạm vài partition. BRIN trên `created_at` hợp với từng partition append-only. Còn telemetry thô (hàng trăm nghìn event/giây) không nên ở PG dù có partition: mục 11.4.

### Câu hỏi nhanh tự kiểm

1. Vì sao PK của `search.search_log` là `(id, created_at)` chứ không chỉ `id`?
2. Tạo index trên bảng partitioned lớn mà không chặn ghi thế nào?
3. NB-015 là gì? Cách sửa?
4. Vì sao `DROP` partition tốt hơn `DELETE` để xoá dữ liệu cũ?
5. Có DEFAULT partition thì việc tạo partition mới tốn gì thêm?

<details><summary>Đáp án</summary>

1. PK/UNIQUE trên bảng partitioned phải chứa mọi cột khoá phân vùng (`created_at`).
2. `CREATE INDEX ... ON ONLY cha` (INVALID), `CREATE INDEX CONCURRENTLY` từng partition, rồi `ALTER INDEX cha ATTACH PARTITION con`.
3. Cron tạo partition tháng sau chỉ ~6 giờ trước, lỡ là mất ghi log cả tháng, lỗi bị nuốt. Sửa: tạo trước nhiều tháng, DEFAULT partition, cảnh báo, cron idempotent hằng ngày.
4. O(1), không dead tuple, không bloat, không vacuum, không giữ lock lâu.
5. Phải quét DEFAULT để kiểm không có dòng thuộc khoảng mới; DEFAULT có dữ liệu thì lệnh chậm hoặc lỗi.
</details>

Nguồn:
- https://www.postgresql.org/docs/current/ddl-partitioning.html
- https://www.postgresql.org/docs/current/ddl-partitioning.html#DDL-PARTITION-PRUNING
- https://www.postgresql.org/docs/current/sql-altertable.html
- https://github.com/pgpartman/pg_partman (thứ cấp)
- https://www.snowflake.com/en/blog/engineering/postgresql-19-release-delay-feature-reverts/ (thứ cấp, MERGE/SPLIT PARTITION bị revert khỏi PG19)

---

## 10. Kết nối và pool

### 10.1 Process-per-connection

PostgreSQL dùng mô hình "một process cho mỗi kết nối": postmaster fork một backend process riêng cho mỗi client. Hệ quả:

- Mỗi kết nối tốn bộ nhớ riêng (vài MB trở lên, cộng `work_mem` khi sort/hash), và chi phí fork + xác thực khi mở.
- Hàng nghìn kết nối active gây tranh chấp CPU, lock nội bộ, cache; throughput giảm thay vì tăng.
- `max_connections` mặc định 100.

So với Go: một goroutine giá vài KB, nên app Go dễ "mở" hàng nghìn việc đồng thời, nhưng DB không chịu được hàng nghìn kết nối. Pool là chỗ chặn: số việc đồng thời chạm DB = số kết nối trong pool.

### 10.2 PgBouncer: ba chế độ

| Chế độ | Connection server được trả về pool khi | Tương thích |
|---|---|---|
| session | client ngắt kết nối | mọi tính năng, nhưng ít tiết kiệm |
| transaction | kết thúc mỗi transaction | phổ biến nhất cho app web; mất trạng thái cấp phiên |
| statement | kết thúc mỗi câu | cấm transaction nhiều câu; hiếm dùng |

Ở **transaction mode**, hai transaction liên tiếp của cùng một client có thể chạy trên hai connection server khác nhau. Vì vậy mọi thứ gắn với PHIÊN đều hỏng:

| Không tương thích | Tương thích |
|---|---|
| `SET`/`RESET` cấp phiên (dùng `SET LOCAL` trong tx) | `NOTIFY` |
| `LISTEN` | cursor không `WITH HOLD` |
| cursor `WITH HOLD` | temp table `ON COMMIT DROP` |
| `PREPARE`/`DEALLOCATE` bằng SQL | prepared statement cấp protocol, khi PgBouncer >= 1.21 và `max_prepared_statements > 0` |
| temp table `PRESERVE/DELETE ROWS` | |
| `LOAD` | |
| session-level advisory lock | xact advisory lock |

**PgBouncer dev của dự án** (khảo sát dòng 1142, 1357): phiên bản 1.22.1, `pool_mode=transaction`, `default_pool_size=20`, `reserve_pool_size=5`, `max_client_conn=1000`, `max_prepared_statements=0`, `query_timeout=0`, `query_wait_timeout=120`, `server_reset_query=DISCARD ALL`. `DATABASE_URL` của Go trỏ PgBouncer cổng 6432 ([pool.go](../../internal/platform/pg/pool.go) dòng 127).

### 10.3 pgx QueryExecMode và lựa chọn của dự án

| Mode | Cách chạy | Qua PgBouncer transaction mode |
|---|---|---|
| `QueryExecModeCacheStatement` (mặc định) | named prepared statement cấp protocol, cache theo SQL | chỉ khi PgBouncer >= 1.21 và `max_prepared_statements > 0` |
| `QueryExecModeCacheDescribe` | cache mô tả kiểu tham số/kết quả phía client, chạy qua unnamed statement | được |
| `QueryExecModeDescribeExec` | Describe rồi Execute mỗi lần | KHÔNG dùng: Describe và Execute có thể sang hai connection server khác nhau |
| `QueryExecModeExec` | extended protocol, không cache | được |
| `QueryExecModeSimpleProtocol` | simple protocol, client tự nội suy tham số | được, nhưng tài liệu pgx khuyên ưu tiên `Exec` |

Dự án đặt `cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeCacheDescribe` ([pool.go](../../internal/platform/pg/pool.go) dòng 80-83), comment: "PgBouncer transaction mode: connection bị trả về pool sau mỗi tx, nên prepared statement không sống qua tx. CacheDescribe cache metadata mô tả kiểu chứ không cache statement phía server, an toàn qua bouncer." Hệ quả phụ có lợi: unnamed statement luôn custom plan (mục 5.11). Prisma cũng dùng unnamed statement (`query.name = null`), nên Nest và Go cùng cơ chế plan (khảo sát dòng 911).

Rủi ro cần biết (suy luận, chưa gặp trong dự án): cache mô tả nằm phía client, nên nếu DDL đổi kiểu cột trong khi app đang chạy, mô tả cũ có thể làm decode sai/lỗi cho tới khi cache được làm mới. Với dự án, DDL do Prisma migration và có pipeline drift, nên đổi kiểu cột là sự kiện có kế hoạch (restart sau migration).

`AfterConnect` chạy mỗi khi pool mở kết nối mới: đăng ký codec decimal và uuid, nạp 21 enum theo tên đã quote (dòng 97-112). Self-test lúc boot bắt lỗi codec sớm (mục 2.4).

### 10.4 Kích thước pool: MaxConns 30 và vì sao không phải "càng to càng tốt"

[pool.go](../../internal/platform/pg/pool.go) dòng 50-56: `SoKetNoiToiDa = 30`, dùng khi `DATABASE_URL` không đặt `pool_max_conns`. Lý do ghi trong code: khớp `pg.Pool{max: 30}` mà Nest dựng cho `@prisma/adapter-pg`; mặc định của pgxpool là `max(4, NumCPU)` (trên máy dev lúc khảo sát là 20, khảo sát dòng 1358), quá nhỏ khi FTS của `/search`, mọi route mode go và các goroutine ghi `search_log` dùng chung một pool. Code còn xử lý một chi tiết: `pgxpool.ParseConfig` xoá `pool_max_conns` khỏi tham số sau khi đọc, nên phải parse lại chuỗi để biết người dùng có đặt hay không (dòng 64-78).

Lập luận cần nói khi phỏng vấn:

1. **Giới hạn thật nằm ở PgBouncer**: dev có `default_pool_size = 20` (+5 reserve) connection server. Nest (pool 30) và Go (pool 30) cùng đi qua đó. Tổng 60 client connection cho 25 server connection: phần dư chỉ xếp hàng trong PgBouncer (tối đa `query_wait_timeout` 120 giây). Pool phía app to hơn pool phía PgBouncer không tăng throughput, chỉ dời chỗ xếp hàng.
2. **Little's law**: số kết nối cần ≈ throughput x thời gian trung bình mỗi truy vấn/tx. 2 000 truy vấn/giây x 5 ms = 10 kết nối bận trung bình. Tx dài (giữ connection trong lúc gọi I/O ngoài) làm con số này phình nhanh.
3. Công thức kinh điển (thứ cấp, wiki HikariCP) `connections = core_count * 2 + effective_spindle_count` gợi ý pool nhỏ hơn nhiều người nghĩ.
4. Khi chạy strangler, tổng kết nối tới DB = (số instance Go x 30) + (số instance Nest x 30) qua PgBouncer; phải tính cả hai backend.
5. Đo thay vì đoán: `pgxpool.Stat()` (`AcquireCount`, `AcquireDuration`, `EmptyAcquireCount`), PgBouncer `SHOW POOLS` (`cl_waiting`, `maxwait`). Khảo sát đề xuất ngưỡng: `cl_waiting > 0` hoặc `maxwait >= 1s` là dấu hiệu pool cạn (dòng 1473).

### 10.5 Kỷ luật transaction: một tx, một connection

Câu chuyện thật (spec §7.5) cho thấy vì sao kiến trúc tầng dữ liệu quan trọng hơn cú pháp:

- **① Voucher auto-claim sống sót qua rollback**: trong Nest, `checkout` truyền `tx` vào `voucher.consume(tx, ...)`, nhưng bên trong gọi `validateAndCompute` không nhận `tx`, rồi `claim()` dùng `this.prisma` (connection khác). Hệ quả: re-validate không thấy tồn kho vừa reserve chưa commit, và bản ghi `voucher_wallets` do auto-claim tạo vẫn còn sau khi tx checkout rollback. Comment trong code nói "inside tx", thực tế không.
- **② Audit lấy connection thứ hai trong tx**: `AuditService.log` dùng `this.prisma.auditLog.create(...)` fire-and-forget từ bên trong tx đang mở. Dưới PgBouncer transaction mode với pool hữu hạn, khi tải cao mọi connection đều giữ tx và cùng chờ connection thứ hai: deadlock pool (PG không phát hiện được vì không có vòng khoá trong DB). Spec định hướng cho Go: gom audit entry vào `context` và flush SAU commit.
- **③ Bốn chỗ `tx ?? this.prisma`**: hàm chạy trong tx nếu được truyền, không thì chạy ngoài; rất dễ vô tình chạy ngoài tx.

Quy tắc của dự án: **store method tham gia transaction nghiệp vụ nhận `pgx.Tx`, không bao giờ nhận `*pgxpool.Pool`**; truy cập pool chỉ qua một kiểu riêng có tên tường minh. Khi đó ba lỗi trên "không viết ra được": hàm cần tx thì chữ ký bắt buộc truyền tx; biến thể không tx là hàm riêng, tên khác.

```go
// Mẫu: store method nhận pgx.Tx, không thể vô tình lấy connection thứ hai.
func (s *Store) GiuTonKho(ctx context.Context, tx pgx.Tx, skuID uuid.UUID, soLuong int32) error {
	q := catalogdb.New(tx) // sqlc: New(DBTX), truyền tx thì mọi câu đi trên tx
	_, err := q.GiuTonKho(ctx, catalogdb.GiuTonKhoParams{SkuID: skuID, SoLuong: soLuong})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrHetHang // ":one" + 0 dòng = hết hàng (spec §7.4)
	}
	return err
}
```

(Hàm `GiuTonKho` là minh hoạ cho mẫu; câu reserve tồn kho thuộc SP4, chưa có trong `db/query`.)

Trong code hiện có, `pg.TxHan.Chay` đưa `pgx.Tx` thật cho closure để dựng `catalogdb.New(tx)`, và cấm closure giữ tx sau khi trả về ([pg/txhan.go](../../internal/platform/pg/txhan.go) dòng 141-157); idempotency claim chạy trọn trong `t.Chay(...)` ([idempotency.go](../../internal/platform/idempotency/idempotency.go) dòng 134-201). Audit trong Go hiện ghi fire-and-forget bằng goroutine riêng có hạn 5 giây ([audit.go](../../internal/platform/audit/audit.go)), riêng audit của anonymize ghi thẳng trong transaction; em chưa kiểm hết các chỗ gọi audit để khẳng định không có chỗ nào gọi từ bên trong một tx đang mở, nên khi nói về "flush sau commit" em nói đó là định hướng của spec.

### Câu hỏi nhanh tự kiểm

1. Vì sao không đặt pool Go 500 kết nối cho "nhanh"?
2. Kể bốn thứ không dùng được qua PgBouncer transaction mode.
3. Vì sao dự án chọn `QueryExecModeCacheDescribe`? Lợi ích phụ là gì?
4. Vì sao không dùng `QueryExecModeDescribeExec` với PgBouncer?
5. "Deadlock pool" khác deadlock của PG thế nào? Quy tắc nào của dự án ngăn nó?

<details><summary>Đáp án</summary>

1. Mỗi kết nối PG là một process; giới hạn thật ở PgBouncer (20+5 server conn trên dev) và ở CPU/IO của DB; pool to chỉ dời chỗ xếp hàng và làm DB quá tải khi đi thẳng.
2. `SET` cấp phiên, `LISTEN`, session advisory lock, `PREPARE` SQL, cursor `WITH HOLD`, temp table giữ qua tx.
3. Vì PgBouncer transaction mode với `max_prepared_statements=0` không giữ được named prepared statement qua tx; CacheDescribe dùng unnamed statement. Lợi ích phụ: luôn custom plan, partial index với tham số bind vẫn dùng được.
4. Describe và Execute là hai lượt riêng, có thể rơi vào hai connection server khác nhau.
5. Deadlock PG là vòng chờ khoá trong DB, PG tự phát hiện và huỷ. Deadlock pool là mọi connection đều giữ tx và chờ connection thứ hai từ pool, PG không thấy. Quy tắc: store tham gia tx nhận `pgx.Tx`, không nhận pool.
</details>

Nguồn:
- https://www.postgresql.org/docs/current/tutorial-arch.html
- https://www.postgresql.org/docs/current/connect-estab.html
- https://www.postgresql.org/docs/current/runtime-config-connection.html
- https://www.pgbouncer.org/features.html
- https://pkg.go.dev/github.com/jackc/pgx/v5
- https://github.com/brettwooldridge/HikariCP/wiki/About-Pool-Sizing (thứ cấp)

---

## 11. Mở rộng và vị trí của PG trong kiến trúc EDR

### 11.1 Scale đọc: read replica và replication lag

Streaming replica là hot standby chỉ đọc. Đẩy truy vấn đọc (báo cáo, listing, dashboard) sang replica giảm tải primary. Vấn đề chính là **replication lag**: replica bất đồng bộ trễ vài mili giây tới vài giây (hoặc lâu hơn khi primary ghi dồn dập hoặc replica chạy truy vấn dài). Hệ quả: người dùng vừa sửa xong, đọc lại thấy dữ liệu cũ (read-your-writes bị vỡ).

Cách xử lý:

- Đọc ngay sau ghi thì đi primary (ví dụ trong N giây sau khi user ghi, hoặc với các endpoint "của tôi").
- PG19 `WAIT FOR LSN`: sau khi ghi, app lấy LSN hiện tại (`pg_current_wal_lsn()`), lúc đọc replica thì chờ replica replay tới LSN đó.
- Không đọc replica cho dữ liệu quyết định (tồn kho lúc checkout, quyền truy cập).
- Theo dõi lag: `pg_stat_replication` trên primary (`replay_lag`), `pg_last_xact_replay_timestamp()` trên replica.

Truy vấn dài trên replica có thể bị huỷ vì xung đột với WAL replay (dòng nó đang đọc đã bị vacuum trên primary); bật `hot_standby_feedback` thì tránh huỷ nhưng lại cản vacuum trên primary (mục 7.2).

### 11.2 Cache và read model

- **Cache ứng dụng** (Redis): dự án cache kết quả search trên Redis (`internal/search/cache.go`) và cache quyền theo role (`perms:<role>`). Vấn đề kinh điển: invalidation (feature flag của dự án dùng cache L1 + Redis Pub/Sub `feature-flags:invalidate`), cache stampede (nhiều request cùng miss một lúc).
- **Read model denormalize**: `product_view` (mục 2.2), cập nhật bằng sự kiện.
- **Materialized view**: lưu kết quả một truy vấn, làm mới bằng `REFRESH MATERIALIZED VIEW`. Bản thường khoá ACCESS EXCLUSIVE (chặn đọc); `REFRESH MATERIALIZED VIEW CONCURRENTLY` không chặn đọc nhưng cần một unique index trên view và chậm hơn (so sánh và chỉ ghi khác biệt). Hợp cho thống kê làm mới theo chu kỳ (ví dụ "top IoC tuần này"), không hợp cho dữ liệu cần mới từng giây.

### 11.3 Scale ghi: partition, rồi sharding

- Partition (mục 9) giúp quản lý dữ liệu lớn trên một node, không tăng khả năng ghi vượt một máy.
- **Citus** (extension): phân tán bảng theo distribution column (thường là `tenant_id` hay `agent_id`) ra nhiều node worker; truy vấn có điều kiện trên distribution column đi thẳng một node, truy vấn tổng hợp chạy song song. Hợp với SaaS nhiều tenant.
- **TimescaleDB** (extension): hypertable tự partition theo thời gian (chunk), nén dạng cột cho chunk cũ, continuous aggregate. Là lựa chọn "chuỗi thời gian mà vẫn là PG" cho khối lượng vừa.
- Sharding tự làm ở tầng app (route theo hash khoá): linh hoạt nhưng mất JOIN/transaction xuyên shard, vận hành nặng. Chỉ làm khi thật cần.

### 11.4 Vì sao telemetry EDR đi ClickHouse/Elasticsearch, còn PG giữ phần quan hệ

Lập luận để nói khi phỏng vấn (suy luận từ cơ chế; notes không có nguồn chính thức so sánh trực tiếp chi phí lưu trữ PG và ClickHouse cho telemetry EDR, nên không đưa con số tỉ lệ nén):

1. **Tốc độ ghi**: telemetry (process, network, file, registry event) có thể tới hàng trăm nghìn event/giây. Ở PG, mỗi dòng đi qua WAL, mỗi index cộng write amplification, và mỗi dòng có header tuple khoảng 23 byte + thông tin MVCC.
2. **Lưu trữ**: PG lưu theo dòng, không nén cột. ClickHouse là CSDL cột (engine MergeTree), nén theo cột rất hiệu quả với dữ liệu lặp nhiều (tên process, hostname).
3. **Kiểu truy vấn**: threat hunting kiểu "đếm số host chạy `powershell.exe` với tham số base64 trong 30 ngày, nhóm theo parent process" là quét vài cột trên hàng tỉ dòng rồi aggregate: sở trường của ClickHouse. Tìm kiếm linh hoạt theo field/full-text trên log: sở trường của Elasticsearch/OpenSearch.
4. **Retention**: xoá theo ngày bằng TTL hoặc drop partition là tự nhiên ở ClickHouse/ES.
5. **Vận hành PG**: bảng insert khổng lồ kéo theo gánh vacuum, freeze chống wraparound, bloat index.

PG vẫn hợp (và nên là nguồn sự thật) cho dữ liệu cần ràng buộc, transaction và FK:

- Agent (đăng ký, chứng chỉ mTLS, phiên bản, nhóm), host group, policy và phiên bản policy, gán policy.
- Lệnh từ xa (isolate, kill process, thu file, cập nhật agent) với trạng thái, idempotency và hàng đợi.
- IoC (nguồn sự thật, phiên bản để phát xuống agent/detection engine), license.
- Incident, trạng thái điều tra, người phụ trách (cần transaction, optimistic locking).
- User, RBAC, audit log (partition theo tháng, append-only).

Mẫu luồng dữ liệu (đề xuất):

```
 Agent (Windows/Linux) --mTLS--> Gateway (Go) --> MQ (Kafka/RabbitMQ) --> chuẩn hoá/làm giàu --> ClickHouse / OpenSearch
                                     ^                                       |
                                     |                                       v
                         lệnh/policy |                               detection engine --> incidents (PG)
                                     |
 Console/API (Go) --> PG (agents, policies, commands, iocs, incidents, audit) --outbox--> MQ --> Gateway
```

Outbox trong PG đảm bảo "ghi lệnh vào DB" và "phát lệnh lên MQ" không lệch nhau khi một trong hai lỗi, đúng mẫu dự án đang dùng cho product write (mục 8.10). Chi tiết MQ, ClickHouse, OpenSearch ở [MQ và search](06-mq-search.md); TLS/mTLS ở [Concurrency, mạng, TLS](04-concurrency-network-tls.md).

### 11.5 Phác thảo schema lõi EDR trong PG (đề xuất, chưa làm)

Đây là bản phác thảo để thảo luận thiết kế trong phỏng vấn, không có trong dự án. Viết cho PG18+ (`uuidv7()` built-in); trên PG16 thay bằng hàm như `public.uuid_generate_v7()` của dự án. Dùng `timestamptz` cho mọi thời điểm (rút kinh nghiệm từ dự án).

```sql
-- Nhóm máy, dạng cây (adjacency list; cây nông nên recursive CTE là đủ)
CREATE TABLE host_groups (
  id         uuid PRIMARY KEY DEFAULT uuidv7(),
  parent_id  uuid REFERENCES host_groups(id) ON DELETE RESTRICT,
  name       text NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
  created_at timestamptz NOT NULL DEFAULT now()
);
-- Tên duy nhất trong cùng một cha, kể cả ở gốc (parent_id NULL): PG15+
CREATE UNIQUE INDEX ux_host_groups_parent_name ON host_groups (parent_id, name) NULLS NOT DISTINCT;

CREATE TYPE agent_os AS ENUM ('windows', 'linux');

CREATE TABLE agents (
  id                uuid PRIMARY KEY DEFAULT uuidv7(),
  hostname          text NOT NULL,
  os                agent_os NOT NULL,
  agent_version     text NOT NULL,
  cert_fingerprint  bytea NOT NULL CHECK (octet_length(cert_fingerprint) = 32), -- SHA-256 cert client mTLS
  group_id          uuid REFERENCES host_groups(id) ON DELETE SET NULL,
  status            text NOT NULL DEFAULT 'active'
                    CHECK (status IN ('pending', 'active', 'isolated', 'decommissioned')),
  enrolled_at       timestamptz NOT NULL DEFAULT now(),
  decommissioned_at timestamptz,
  CHECK ((status = 'decommissioned') = (decommissioned_at IS NOT NULL))
);
-- Một chứng chỉ chỉ gắn với một agent còn hoạt động
CREATE UNIQUE INDEX ux_agents_cert_alive ON agents (cert_fingerprint) WHERE status <> 'decommissioned';
CREATE INDEX idx_agents_group ON agents (group_id) WHERE status <> 'decommissioned';

-- Heartbeat tách bảng riêng: cập nhật liên tục, KHÔNG index last_seen_at => HOT update,
-- fillfactor thấp để trang còn chỗ cho phiên bản mới
CREATE TABLE agent_heartbeats (
  agent_id     uuid PRIMARY KEY REFERENCES agents(id) ON DELETE CASCADE,
  last_seen_at timestamptz NOT NULL,
  last_ip      inet
) WITH (fillfactor = 70);

-- Policy có phiên bản bất biến
CREATE TABLE policies (
  id              uuid PRIMARY KEY DEFAULT uuidv7(),
  name            text NOT NULL UNIQUE,
  current_version int,
  created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE policy_versions (
  policy_id  uuid NOT NULL REFERENCES policies(id) ON DELETE CASCADE,
  version    int  NOT NULL CHECK (version > 0),
  body       jsonb NOT NULL,
  sha256     bytea NOT NULL,
  created_by uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (policy_id, version)
);
-- Tham chiếu vòng: policies -> phiên bản hiện tại; DEFERRABLE để tạo policy + version đầu trong một tx
ALTER TABLE policies ADD CONSTRAINT fk_policies_current
  FOREIGN KEY (id, current_version) REFERENCES policy_versions (policy_id, version)
  DEFERRABLE INITIALLY DEFERRED;

CREATE TABLE policy_assignments (
  group_id  uuid NOT NULL REFERENCES host_groups(id) ON DELETE CASCADE,
  policy_id uuid NOT NULL REFERENCES policies(id) ON DELETE CASCADE,
  priority  int  NOT NULL DEFAULT 100,
  PRIMARY KEY (group_id, policy_id)
);
CREATE INDEX idx_policy_assignments_policy ON policy_assignments (policy_id);   -- index cho FK phía con

-- Lệnh từ xa: hàng đợi theo agent, idempotent
CREATE TYPE command_status AS ENUM ('queued', 'sent', 'acked', 'succeeded', 'failed', 'expired', 'cancelled');
CREATE TABLE commands (
  id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  agent_id        uuid NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
  kind            text NOT NULL,             -- isolate, kill_process, collect_file, update_agent
  args            jsonb NOT NULL DEFAULT '{}',
  status          command_status NOT NULL DEFAULT 'queued',
  idempotency_key text NOT NULL,
  requested_by    uuid NOT NULL,
  created_at      timestamptz NOT NULL DEFAULT now(),
  expires_at      timestamptz NOT NULL,
  sent_at         timestamptz,
  finished_at     timestamptz,
  result          jsonb,
  CHECK (expires_at > created_at),
  UNIQUE (agent_id, idempotency_key)
);
-- Partial index chỉ chứa lệnh đang chờ: nhỏ dù bảng lịch sử lớn
CREATE INDEX idx_commands_queued ON commands (agent_id, created_at) WHERE status = 'queued';

-- IoC: nguồn sự thật; so khớp telemetry chạy ở detection engine/ClickHouse, không ở PG
CREATE TYPE ioc_type AS ENUM ('sha256', 'md5', 'domain', 'ip', 'url');
CREATE TABLE iocs (
  id          uuid PRIMARY KEY DEFAULT uuidv7(),
  type        ioc_type NOT NULL,
  value       text NOT NULL,
  severity    smallint NOT NULL CHECK (severity BETWEEN 1 AND 5),
  source      text NOT NULL,
  active      boolean NOT NULL DEFAULT true,
  valid_until timestamptz,
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX ux_iocs_active ON iocs (type, value) WHERE active;

-- Incident: cần transaction, optimistic locking
CREATE TYPE incident_status AS ENUM ('new', 'investigating', 'contained', 'resolved', 'false_positive');
CREATE TABLE incidents (
  id            uuid PRIMARY KEY DEFAULT uuidv7(),
  title         text NOT NULL,
  severity      smallint NOT NULL CHECK (severity BETWEEN 1 AND 5),
  status        incident_status NOT NULL DEFAULT 'new',
  assignee_id   uuid,
  first_seen_at timestamptz NOT NULL,
  last_seen_at  timestamptz NOT NULL,
  version       int NOT NULL DEFAULT 0,
  CHECK (last_seen_at >= first_seen_at)
);
CREATE INDEX idx_incidents_open ON incidents (severity DESC, last_seen_at DESC)
  WHERE status IN ('new', 'investigating');
CREATE TABLE incident_agents (
  incident_id uuid NOT NULL REFERENCES incidents(id) ON DELETE CASCADE,
  agent_id    uuid NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
  PRIMARY KEY (incident_id, agent_id)
);
CREATE INDEX idx_incident_agents_agent ON incident_agents (agent_id);

-- Audit log: append-only, partition theo tháng, BRIN cho trục thời gian
CREATE TABLE audit_logs (
  id          uuid NOT NULL DEFAULT uuidv7(),
  created_at  timestamptz NOT NULL DEFAULT now(),
  actor_id    uuid,
  action      text NOT NULL,
  target_type text NOT NULL,
  target_id   text,
  ip          inet,
  detail      jsonb,
  PRIMARY KEY (id, created_at)
) PARTITION BY RANGE (created_at);
CREATE INDEX idx_audit_logs_created_brin ON audit_logs USING brin (created_at);
CREATE INDEX idx_audit_logs_actor ON audit_logs (actor_id, created_at DESC);
```

Các quyết định đáng giải thích khi bị hỏi:

- `status` của agents dùng `text + CHECK` thay vì enum để minh hoạ phương án thứ hai (bỏ giá trị dễ hơn enum); commands và incidents dùng enum vì tập trạng thái ổn định. Cả hai đều chấp nhận được, quan trọng là nói được đánh đổi (mục 2.4).
- `agent_heartbeats` tách riêng để UPDATE heartbeat được HOT và không làm phình index của `agents`. Câu "agent nào offline quá 5 phút" quét bảng này (một dòng mỗi agent, vài trăm nghìn dòng là chấp nhận được) hoặc chạy theo chu kỳ; nếu cần nhanh hơn thì giữ heartbeat ở Redis và ghi lô về PG.
- Lệnh lấy theo agent khi agent kết nối: `SELECT ... FROM commands WHERE agent_id = $1 AND status = 'queued' AND expires_at > now() ORDER BY created_at LIMIT 20 FOR UPDATE SKIP LOCKED`, rồi đánh dấu `sent` trong cùng tx ngắn; agent ack thì cập nhật trạng thái. `UNIQUE (agent_id, idempotency_key)` chặn lệnh trùng khi console bấm hai lần (cùng ý tưởng với `idempotency_keys` của dự án).
- Audit log nên thu quyền UPDATE/DELETE của role ứng dụng (append-only). Dự án có tiền lệ: migration của Nest có `REVOKE UPDATE, DELETE ON catalog.inventory_ledger FROM PUBLIC` cho sổ cái tồn kho (spec §7.2; lệnh REVOKE bị script lọc khỏi `db/schema.sql`).
- Nếu sản phẩm đa tenant: thêm `tenant_id` làm cột đầu của mọi PK/index và bật RLS (mục 2.8).

### Câu hỏi nhanh tự kiểm

1. User sửa hồ sơ xong đọc lại thấy dữ liệu cũ. Nguyên nhân có thể? Sửa thế nào?
2. Khi nào dùng `REFRESH MATERIALIZED VIEW CONCURRENTLY`, điều kiện là gì?
3. Kể ba lý do không lưu telemetry EDR thô trong PG.
4. Vì sao tách `agent_heartbeats` khỏi `agents`?
5. Vì sao `policies` tham chiếu `policy_versions` cần FK DEFERRABLE?

<details><summary>Đáp án</summary>

1. Đọc từ replica bất đồng bộ bị lag. Đọc primary sau khi ghi (theo phiên/thời gian), hoặc PG19 `WAIT FOR LSN`.
2. Khi không được chặn đọc trong lúc làm mới; view phải có unique index.
3. Tốc độ ghi (WAL, write amplification index), lưu theo dòng không nén cột (header ~23 byte/dòng), truy vấn hunting là quét cột + aggregate hợp ClickHouse; còn gánh vacuum/wraparound, retention.
4. Heartbeat cập nhật liên tục; tách riêng, không index `last_seen_at`, fillfactor thấp thì UPDATE là HOT và không làm phình index của bảng agents.
5. Tham chiếu vòng: tạo policy cần version tồn tại và ngược lại; DEFERRABLE INITIALLY DEFERRED kiểm FK ở COMMIT nên tạo cả hai trong một tx được.
</details>

Nguồn:
- https://www.postgresql.org/docs/current/hot-standby.html
- https://postgresql.org/about/news/postgresql-19-released-3449
- https://www.postgresql.org/docs/current/sql-refreshmaterializedview.html
- https://docs.citusdata.com/en/stable/ (thứ cấp)
- https://docs.timescale.com/ (thứ cấp)
- https://clickhouse.com/docs/engines/table-engines/mergetree-family/mergetree
- https://clickhouse.com/docs/intro
- https://www.postgresql.org/docs/current/indexes-unique.html
- https://www.postgresql.org/docs/current/ddl-constraints.html

---

## 12. Phân tích schema dự án và 10 thí nghiệm EXPLAIN

Mục này gom lại thành một bản "review schema" để nói trong phỏng vấn khi được hỏi "schema dự án của em có gì tốt, có gì chưa tốt". Mọi tên index và số dòng đều đã kiểm trên [db/schema.sql](../../db/schema.sql) ngày 19/12/2026. Lưu ý bối cảnh: dự án đang port nguyên hành vi Nest (hợp đồng đóng băng), Prisma sở hữu DDL, nên các sửa đổi dưới đây là đề xuất sau cutover, không phải việc đã làm.

### 12.1 Những lựa chọn tốt

| Điểm | Ở đâu | Vì sao tốt |
|---|---|---|
| PK UUIDv7 | 34 cột `DEFAULT public.uuid_generate_v7()`, hàm dòng 380-407 | locality B-tree gần bigint, vẫn sinh được ở app (Go `internal/platform/uuidv7`) |
| Tiền `numeric(19,4)` | mọi cột tiền | chính xác tuyệt đối; Go dùng shopspring/decimal + self-test round-trip |
| 18 CHECK nghiệp vụ | ví dụ dòng 579, 854-855, 877-880, 898-901, 998-999, 1371-1373 | bất biến giữ ở DB dù hai backend chạy song song |
| Keyset index đúng mẫu | `idx_pv_listing (status, deleted, created_at DESC, id DESC)` dòng 1892 | trang 1 recent 0,07 ms |
| Partial index cho tập nhỏ | `idx_pv_flash` 1885, `idx_pv_sold_count` 1934, `outbox_pending_idx` 2368, `idx_coupons_platform_kind` 2179, `idx_coupons_shop_kind` 2186, `idx_search_log_zero` 2375 | index nhỏ, chỉ chứa dòng cần |
| Partial UNIQUE làm bất biến | `ux_product_images_main` 2081, `uq_one_pending_payment_per_group` 2585 | chặn race ở tầng DB, không cần khoá app |
| UNIQUE nghiệp vụ / idempotency | `orders_idempotency_key_key` 2480, `inventory_ledger_idempotency_key_key` 1948, `payments_provider_txn_id_key` 2529, `voucher_wallets_user_id_coupon_id_key` 2207, `uniq_review_vote` 2074, `notifications_event_id_user_id_key` 2347 | chống xử lý trùng ở mức DB |
| GIN đúng chỗ | `idx_pv_search_vector` 1913, `idx_pv_category_path` 1878, `idx_pv_sku_attributes` 1927 | FTS fallback, lọc theo cây danh mục, thuộc tính SKU |
| Closure table + adjacency | `category_closures_pkey (ancestor_id, descendant_id)` 1492, `category_closures_descendant_id_depth_idx` 1864 | hai index phục vụ hai chiều đọc (con cháu, breadcrumb) |
| Read model denormalize | `catalog.product_view` dòng 606-633 | listing một bảng, một index |
| Partition theo tháng đúng mẫu tài liệu | `search.search_log` 1177-1188, index `ON ONLY` + `ATTACH PARTITION` 2375-2634 | retention O(1), index tạo không chặn ghi |
| Generated column STORED + hàm IMMUTABLE bọc unaccent | dòng 370-372, 626 | tìm kiếm không dấu cho tiếng Việt |
| Sequence bigint cho bảng append/queue | `outbox_events`, `inventory_ledger` (dòng 1447, 1468) | khoá gọn, tăng dần |

### 12.2 Những điểm có vấn đề (kèm đề xuất)

| # | Vấn đề | Chi tiết (dòng) | Đề xuất |
|---|---|---|---|
| 1 | Thời gian không múi giờ | 84 cột `timestamp(3) without time zone`, 0 cột `timestamptz`; 37 cột `DEFAULT CURRENT_TIMESTAMP` (một `timestamptz`) trên cột `timestamp`, nên giá trị mặc định phụ thuộc `TimeZone` phiên; `search_log.created_at ... DEFAULT now()` dòng 1186 | giữ `pg.SelfTest` + lint `time.Now`; lộ trình expand-contract sang `timestamptz` |
| 2 | Index trùng hoàn toàn | `file_objects_checksum_idx` 2263 trùng `file_objects_checksum_key` 2270 | bỏ index thường (sửa `schema.prisma`) |
| 3 | Index thừa theo leftmost prefix | `cart_items_cart_id_idx` 2417 (bao bởi 2424), `flash_sale_items_campaign_id_idx` 2158 (bao bởi unique 2165) | bỏ, sau khi kiểm `idx_scan` |
| 4 | FK thiếu index phía con | `voucher_wallets.coupon_id` (FK dòng 2794, `ON DELETE CASCADE`), `flash_sale_campaigns.created_by` (FK dòng 2770, `ON DELETE SET NULL`) | `CREATE INDEX CONCURRENTLY` |
| 5 | Index độ chọn lọc thấp | `feature_flags_enabled_idx` 2249 (boolean), `file_objects_status_idx` 2284 | partial hoặc bỏ |
| 6 | Index listing thiếu tie-breaker `id` | `idx_pv_category` 1871, `idx_pv_shop` 1920, `idx_pv_price` 1906, `idx_pv_popular` 1899 | thêm `id DESC` cuối, khớp ORDER BY |
| 7 | NULL đứng đầu sort popular | `avg_rating numeric(3,2)` nullable + `DESC` mặc định NULLS FIRST (khảo sát dòng 621) | `NULLS LAST` ở cả ORDER BY và index, hoặc `NOT NULL DEFAULT 0` |
| 8 | Keyset nằm ở Filter | cursor Prisma qua 3 InitPlan, giữa bảng Filter bỏ 29 599 dòng, 22,6 ms (khảo sát dòng 562) | row comparison `(created_at, id) < ($1, $2)` |
| 9 | Câu không LIMIT ở trang 2 popular/price | external merge 25 MB, trả ~50 000 dòng (khảo sát dòng 564, 566) | Go đã thay bằng CTE MATERIALIZED + row_number (67-72 ms, +0,1 MB) |
| 10 | Read model quá nhiều index chặn HOT | `product_view` 12 index, nhiều cột "đếm nóng" được index | tách cột đếm nóng, giảm index, hạ fillfactor, đo HOT ratio |
| 11 | Khoá ngẫu nhiên trên bảng ghi nhiều | `search_log.id DEFAULT gen_random_uuid()` dòng 1178, đứng đầu PK `(id, created_at)` dòng 1748 | uuidv7 hoặc đổi thứ tự PK `(created_at, id)`; cân nhắc BRIN `(created_at)` |
| 12 | Partition không có DEFAULT, tạo sát giờ | chỉ có 2026_05, 2026_06 (dòng 1433, 1440); NB-015 | tạo trước nhiều tháng, DEFAULT, cảnh báo |
| 13 | Thiếu CHECK trên tồn kho | `catalog.inventories` dòng 468 không có CHECK nào | `CHECK (reserved_stock BETWEEN 0 AND total_stock)` qua `NOT VALID` rồi `VALIDATE` |
| 14 | Unique "active" không partial | `uniq_refund_request_active (order_id, status)` dòng 2578 | hỏi lại nghiệp vụ; có thể cần `UNIQUE (order_id) WHERE status = 'PENDING'` |
| 15 | UNIQUE không partial với soft delete | `products_slug_key` 2053, `users_email_key` 2116, `shops_owner_id_key` 2060 | nếu cần dùng lại slug/email sau xoá mềm: partial `WHERE deleted = 0` |
| 16 | `ON CONFLICT DO NOTHING` không target | `idempotency_keys` (idempotency.sql dòng 16), `processed_events` | giữ để khớp Nest; khi viết mới luôn ghi target |
| 17 | Không có timeout phía server | dev `statement_timeout=0`, PgBouncer `query_timeout=0` | đặt theo role; Go đã có hạn phía client |
| 18 | `RETURNING *` gắn chặt DDL | [review.sql](../../db/query/catalog/review.sql) dòng 59, 78, 84, 91 | liệt kê cột; drift gate đang bắt thay đổi |
| 19 | `MoveRecomputeLevels` GROUP BY toàn closure | [category.sql](../../db/query/catalog/category.sql) dòng 133-146 | giới hạn subquery vào nhánh bị move |

Cách nói một câu khi phỏng vấn: "Schema có nền tốt: UUIDv7, numeric cho tiền, CHECK và partial unique giữ bất biến ở DB, keyset index đúng mẫu. Những điểm em sẽ sửa sau cutover là thời gian không múi giờ, vài index trùng và FK thiếu index, index listing thiếu tie-breaker gây sort thêm, và read model quá nhiều index làm UPDATE không HOT. Em có số đo EXPLAIN thật cho phân trang: 0,07 ms trang đầu, 22,6 ms ở giữa bảng vì keyset nằm ở Filter."

### 12.3 Mười thí nghiệm EXPLAIN chạy trên máy (CHƯA chạy)

Các thí nghiệm dưới đây CHƯA được chạy trong bối cảnh viết tài liệu này; phần "kỳ vọng" là suy luận từ cơ chế (riêng thí nghiệm 6 có kết quả tương ứng trong khảo sát). Chạy xong thì ghi số của chính mình để dùng khi phỏng vấn. Không chạy trên DB dev dùng chung; dùng container riêng.

**Chuẩn bị (một lần)**, cùng cách CI nạp schema ([ci.yml](../../.github/workflows/ci.yml) dòng 96-100):

```bash
docker run -d --name pglab -e POSTGRES_USER=root -e POSTGRES_PASSWORD=lab \
  -e POSTGRES_DB=flashsale -p 55432:5432 postgres:16.15
sleep 5
docker exec -i -e PGOPTIONS='-c check_function_bodies=off' pglab \
  psql -v ON_ERROR_STOP=1 -q -U root -d flashsale < db/schema.sql
docker exec -it pglab psql -U root -d flashsale
```

Seed 200 000 dòng `product_view` (bảng này không có FK; `search_vector` tự sinh):

```sql
INSERT INTO catalog.product_view
  (id, name, status, deleted, shop_id, shop_name, category_id, min_price, max_price,
   avg_rating, review_count, is_flash_sale, created_at, updated_at, sold_count, category_path, slug)
SELECT public.uuid_generate_v7(),
       'San pham ' || g || CASE WHEN g % 10 = 0 THEN ' dien thoai' ELSE ' ao thun' END,
       1,
       CASE WHEN g % 50 = 0 THEN 1 ELSE 0 END,
       ('00000000-0000-7000-8000-' || lpad((g % 40)::text, 12, '0'))::uuid,
       'Shop ' || (g % 40),
       ('00000000-0000-7000-9000-' || lpad((g % 15)::text, 12, '0'))::uuid,
       round((10 + random() * 990)::numeric, 4),
       round((1000 + random() * 1000)::numeric, 4),
       CASE WHEN g % 3 = 0 THEN NULL ELSE round((1 + random() * 4)::numeric, 2) END,
       (random() * 200)::int,
       g % 100 = 0,
       timestamp '2026-01-01' + g * interval '1 minute',
       timestamp '2026-01-01' + g * interval '1 minute',
       (random() * 500)::int,
       ARRAY[('00000000-0000-7000-9000-' || lpad((g % 15)::text, 12, '0'))::uuid],
       'sp-' || g
FROM generate_series(1, 200000) AS g;
ANALYZE catalog.product_view;
```

Dữ liệu seed khác dữ liệu dev (dev có 18 giá trị `created_at`, gần như toàn NULL rating), nên số liệu sẽ khác khảo sát; đó là điều nên nói rõ.

**Thí nghiệm 1. Keyset kiểu Prisma vs row comparison.**

```sql
-- Lấy một cursor ở giữa bảng vào biến psql
SELECT id AS cid, created_at AS cts FROM catalog.product_view
WHERE status = 1 AND deleted = 0
ORDER BY created_at DESC, id DESC OFFSET 100000 LIMIT 1 \gset

-- Dạng Prisma (rút gọn): điều kiện cursor là OR qua subselect, OFFSET 1
EXPLAIN (ANALYZE, BUFFERS)
SELECT id, created_at FROM catalog.product_view
WHERE deleted = 0 AND status = 1
  AND ((created_at = (SELECT created_at FROM catalog.product_view WHERE id = :'cid')
        AND id <= (SELECT id FROM catalog.product_view WHERE id = :'cid'))
       OR created_at < (SELECT created_at FROM catalog.product_view WHERE id = :'cid'))
ORDER BY created_at DESC, id DESC
LIMIT 21 OFFSET 1;

-- Row comparison
EXPLAIN (ANALYZE, BUFFERS)
SELECT id, created_at FROM catalog.product_view
WHERE status = 1 AND deleted = 0
  AND (created_at, id) < (:'cts'::timestamp, :'cid'::uuid)
ORDER BY created_at DESC, id DESC
LIMIT 21;
```

Kỳ vọng: bản Prisma có `Filter` với `Rows Removed by Filter` khoảng 100 000; bản row comparison có điều kiện ROW trong `Index Cond` của `idx_pv_listing`, buffers nhỏ, thời gian gần bằng trang 1. So `shared hit` của hai bản.

**Thí nghiệm 2. Index trùng và index planner chọn.**

```sql
-- Index trùng hoàn toàn
SELECT indrelid::regclass AS bang, array_agg(indexrelid::regclass) AS cac_index
FROM pg_index
GROUP BY indrelid, indkey::text, COALESCE(indexprs::text, ''), COALESCE(indpred::text, '')
HAVING count(*) > 1;

EXPLAIN SELECT id FROM platform.file_objects WHERE checksum = 'abc';

-- Sau khi chạy một workload, xem index không được dùng
SELECT indexrelid::regclass, idx_scan, pg_size_pretty(pg_relation_size(indexrelid))
FROM pg_stat_user_indexes WHERE schemaname IN ('platform', 'trading', 'marketing')
ORDER BY idx_scan, pg_relation_size(indexrelid) DESC;
```

Kỳ vọng: truy vấn đầu trả cặp `file_objects_checksum_idx` / `file_objects_checksum_key`; EXPLAIN dùng một trong hai, cái kia là thừa.

**Thí nghiệm 3. FK thiếu index: `voucher_wallets.coupon_id`.**

```sql
SET session_replication_role = replica;  -- CHỈ trên DB lab: tắt trigger FK để seed dòng mồ côi cho nhanh
INSERT INTO marketing.voucher_wallets (user_id, coupon_id, claimed_at, expires_at)
SELECT gen_random_uuid(),
       ('00000000-0000-7000-a000-' || lpad((g % 1000)::text, 12, '0'))::uuid,
       timestamp '2026-12-01', timestamp '2027-01-01'
FROM generate_series(1, 200000) AS g;
SET session_replication_role = DEFAULT;
ANALYZE marketing.voucher_wallets;

EXPLAIN (ANALYZE, BUFFERS)
SELECT 1 FROM marketing.voucher_wallets WHERE coupon_id = '00000000-0000-7000-a000-000000000007';

CREATE INDEX CONCURRENTLY idx_vw_coupon ON marketing.voucher_wallets (coupon_id);
-- chạy lại EXPLAIN
```

Kỳ vọng: trước là Seq Scan trên 200 000 dòng (đây cũng là việc PG phải làm cho MỖI coupon bị xoá vì `ON DELETE CASCADE`); sau là Index Scan/Bitmap Index Scan.

**Thí nghiệm 4. Skip scan (cần PG18).** Chạy cùng câu trên container `postgres:16.15` và một container PG18 (nạp cùng schema và seed):

```sql
EXPLAIN (ANALYZE, BUFFERS)
SELECT id FROM catalog.product_view
WHERE created_at >= timestamp '2026-03-01' AND created_at < timestamp '2026-03-02';
```

Kỳ vọng: PG16 thường Seq Scan (không index nào bắt đầu bằng `created_at`); PG18 có thể dùng `idx_pv_listing` bằng skip scan vì `status` và `deleted` có ít giá trị, và EXPLAIN ANALYZE của PG18 hiện số lần tìm index ("Index Searches", theo notes). Nếu planner vẫn chọn Seq Scan thì cũng là bài học: skip scan không phải lúc nào cũng rẻ hơn.

**Thí nghiệm 5. work_mem, tràn đĩa và NULL đứng đầu.**

```sql
SET work_mem = '4MB';
EXPLAIN (ANALYZE, BUFFERS)
SELECT * FROM catalog.product_view
WHERE status = 1 AND deleted = 0
ORDER BY avg_rating DESC, review_count DESC, id DESC;   -- không LIMIT, như câu Prisma trang 2

SET work_mem = '64MB';
-- chạy lại câu trên
RESET work_mem;

SELECT id, avg_rating FROM catalog.product_view
WHERE status = 1 AND deleted = 0
ORDER BY avg_rating DESC, review_count DESC, id DESC LIMIT 5;
```

Kỳ vọng: 4 MB cho `Sort Method: external merge  Disk: ...`, 64 MB cho `quicksort  Memory: ...`; nhưng cả hai đều đọc và trả toàn bộ tập, chứng minh gốc rễ là thiếu LIMIT. Câu cuối trả các dòng `avg_rating` NULL trước (NULLS FIRST), tái hiện bug sort popular.

**Thí nghiệm 6. Generic plan và partial index.**

```sql
PREPARE q(boolean) AS
  SELECT id FROM catalog.product_view
  WHERE status = 1 AND deleted = 0 AND is_flash_sale = $1
  ORDER BY created_at DESC LIMIT 21;

SET plan_cache_mode = force_custom_plan;
EXPLAIN EXECUTE q(true);
SET plan_cache_mode = force_generic_plan;
EXPLAIN EXECUTE q(true);
RESET plan_cache_mode;
DEALLOCATE q;
```

Kỳ vọng (khớp khảo sát dòng 574, 984): custom plan dùng `idx_pv_flash`; generic plan dùng `idx_pv_listing` với `Filter: (is_flash_sale = $1)`. Thử thêm bản literal `is_flash_sale = true` dưới `force_generic_plan`: vẫn dùng `idx_pv_flash`.

**Thí nghiệm 7. HOT update và fillfactor.**

```sql
SELECT pg_stat_reset_single_table_counters('catalog.product_view'::regclass);
UPDATE catalog.product_view SET total_stock = total_stock + 1
WHERE id IN (SELECT id FROM catalog.product_view ORDER BY id LIMIT 5000);
SELECT pg_stat_force_next_flush();   -- PG15+: đẩy số liệu thống kê ngay
SELECT n_tup_upd, n_tup_hot_upd FROM pg_stat_user_tables WHERE relid = 'catalog.product_view'::regclass;

SELECT pg_stat_reset_single_table_counters('catalog.product_view'::regclass);
UPDATE catalog.product_view SET sold_count = sold_count + 1
WHERE id IN (SELECT id FROM catalog.product_view ORDER BY id LIMIT 5000);
SELECT pg_stat_force_next_flush();
SELECT n_tup_upd, n_tup_hot_upd FROM pg_stat_user_tables WHERE relid = 'catalog.product_view'::regclass;
```

Kỳ vọng: `sold_count` (có index `idx_pv_sold_count`) cho `n_tup_hot_upd` gần 0. `total_stock` (không index) có thể HOT, nhưng ngay sau seed với fillfactor 100 các trang đầy nên tỉ lệ HOT có thể thấp; thử `ALTER TABLE catalog.product_view SET (fillfactor = 85); VACUUM FULL catalog.product_view;` (chỉ trên lab) rồi đo lại để thấy khác biệt.

**Thí nghiệm 8. GIN trên mảng: `@>` vs `= ANY`.**

```sql
EXPLAIN (ANALYZE, BUFFERS)
SELECT id FROM catalog.product_view
WHERE category_path @> ARRAY['00000000-0000-7000-9000-000000000003']::uuid[];

EXPLAIN (ANALYZE, BUFFERS)
SELECT id FROM catalog.product_view
WHERE '00000000-0000-7000-9000-000000000003'::uuid = ANY(category_path);
```

Kỳ vọng: câu đầu dùng `Bitmap Index Scan on idx_pv_category_path`; câu sau Seq Scan. (Với 15 danh mục mỗi danh mục khoảng 1/15 bảng, planner có thể vẫn chọn Seq Scan cho câu đầu; thử danh mục hiếm hơn bằng cách seed lệch.)

**Thí nghiệm 9. Chi phí `ts_rank` với từ phổ biến vs hiếm.**

```sql
EXPLAIN (ANALYZE, BUFFERS)
SELECT id FROM catalog.product_view
WHERE deleted = 0 AND status = 1 AND search_vector @@ to_tsquery('simple', 'ao:* & thun:*')
ORDER BY ts_rank(search_vector, to_tsquery('simple', 'ao:* & thun:*')) DESC, id ASC
LIMIT 24;

EXPLAIN (ANALYZE, BUFFERS)
SELECT id FROM catalog.product_view
WHERE deleted = 0 AND status = 1 AND search_vector @@ to_tsquery('simple', 'dien:* & thoai:*')
ORDER BY ts_rank(search_vector, to_tsquery('simple', 'dien:* & thoai:*')) DESC, id ASC
LIMIT 24;
```

Kỳ vọng: "ao thun" khớp khoảng 90% bảng nên phải tính rank cho khoảng 180 000 dòng trước khi LIMIT (planner có thể bỏ GIN và Seq Scan); "dien thoai" khớp 10% thì Bitmap Index Scan trên `idx_pv_search_vector` + top-N heapsort. Đây là câu mô phỏng dạng câu FTS fallback của [store_dynamic.go](../../internal/search/store_dynamic.go).

**Thí nghiệm 10. Partition pruning và bài học NB-015.**

```sql
EXPLAIN SELECT count(*) FROM search.search_log
WHERE created_at >= timestamp '2026-06-01' AND created_at < timestamp '2026-07-01';

BEGIN;
INSERT INTO search.search_log (query, result_count, created_at)
VALUES ('test', 0, timestamp '2026-12-19 10:00:00');
ROLLBACK;
```

Kỳ vọng: EXPLAIN chỉ quét `search_log_2026_06`; INSERT lỗi `no partition of relation "search_log" found for row` (SQLSTATE 23514) vì snapshot chỉ có partition tháng 05 và 06 và không có DEFAULT, tái hiện đúng hậu quả của NB-015. Thử tạo DEFAULT partition rồi INSERT lại, sau đó thử tạo partition tháng 12 khi DEFAULT đã có dòng tháng 12 để thấy lệnh tạo partition bị từ chối.

Dọn dẹp: `docker rm -f pglab`.

### Câu hỏi nhanh tự kiểm

1. Kể ba lựa chọn tốt và ba vấn đề của schema dự án, có tên index cụ thể.
2. Research notes nói `refund_requests` thiếu index FK; kiểm lại thì sao?
3. Vì sao các thí nghiệm phải ghi rõ "dữ liệu seed khác dữ liệu dev"?
4. Thí nghiệm nào tái hiện NB-015, kỳ vọng thấy gì?

<details><summary>Đáp án</summary>

1. Tốt: `idx_pv_listing` đúng mẫu keyset, partial unique `ux_product_images_main`, CHECK `flash_sale_items_sold_le_allocated_chk`. Vấn đề: `file_objects_checksum_idx` trùng unique, `voucher_wallets.coupon_id` thiếu index FK, `idx_pv_popular` thiếu `id` và NULL đứng đầu.
2. Không thiếu: `refund_requests_user_id_created_at_idx` phủ `user_id`, `uniq_refund_request_active (order_id, status)` phủ `order_id`. Hai FK thiếu thật là `voucher_wallets.coupon_id` và `flash_sale_campaigns.created_by`.
3. Vì plan phụ thuộc statistics; phân bố dữ liệu khác thì plan và thời gian khác, không được đem số lab nói như số production.
4. Thí nghiệm 10: INSERT vào tháng không có partition lỗi 23514 vì không có DEFAULT.
</details>

Nguồn:
- https://www.postgresql.org/docs/current/using-explain.html
- https://www.postgresql.org/docs/current/monitoring-stats.html
- https://www.postgresql.org/docs/current/sql-prepare.html
- https://www.postgresql.org/docs/current/storage-hot.html
- https://www.postgresql.org/docs/current/ddl-partitioning.html
- https://www.postgresql.org/docs/release/18/
- https://wiki.postgresql.org/wiki/Index_Maintenance

---

## Phụ lục: ghi chú về độ chắc chắn

- Các điểm "chưa xác minh" giữ nguyên từ research notes: `transaction_timeout` thuộc PG17, HOT với BRIN thuộc PG16, giá trị mặc định `io_method` trên trang release notes PG18, TOAST mặc định lz4 ở PG19 (hai nguồn mâu thuẫn), tên tham số PgBouncer `track_extra_parameters`.
- Số đo EXPLAIN và RAM trong file đều lấy từ [khảo sát SP1c](../superpowers/research/2026-09-21-sp1c-khao-sat.md) (DB dev, 50 005 dòng, PG dev `work_mem=4MB`, `jit=on`). Dự án CHƯA benchmark Nest vs Go; không được nói Go nhanh hơn bao nhiêu lần.
- Đính chính so với research notes khi đối chiếu schema: `product_view` có 12 index (không phải 13); `trading.refund_requests` không thiếu index FK; enum `platform."OutboxStatus"` không có giá trị `PROCESSING`.
- Mẫu SQL minh hoạ (outbox lease, json_agg, LATERAL, schema EDR, hàm `GiuTonKho`) là đề xuất, không có trong code.
