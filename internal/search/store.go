// internal/search/store.go
//
// Bọc code sqlc sinh của context search (internal/search/internal/searchdb;
// ADR-004 §5 "store.go"; bảng bố cục spec SP1 §13.2): ListPopularQueries cho
// route popular (lát 1d.1), InsertSearchLog cho /search (lát 1d.2). Service
// không thấy kiểu dòng của sqlc: store đổi sang kiểu của module.
package search

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/search/internal/searchdb"
)

// store chạy câu trên kết nối do nguon cấp: poolCoHan ở production
// (module.go), pgx.Tx ở test (so câu Go với câu Nest trong cùng giao dịch,
// dưới plan đã đặt).
type store struct{ nguon nguonKetNoi }

func newStore(n nguonKetNoi) *store { return &store{nguon: n} }

// nguonKetNoi cấp kết nối cho một lần chạy câu và hàm nhả kết nối đó sau khi
// đọc xong — interface nhỏ không export (ADR-004 §5).
type nguonKetNoi interface {
	layKetNoi(ctx context.Context) (searchdb.DBTX, func(), error)
}

// poolCoHan lấy kết nối từ pool, chờ tối đa han (pg.HanLayKetNoi ở
// production): như pg.Pool{connectionTimeoutMillis: 10_000} của Nest
// (prisma.service.ts:14-19), pg-pool áp hạn cho cả chờ pool cạn lẫn mở kết
// nối mới — Acquire của pgxpool trả về khi ctx hết hạn, việc mở kết nối dở
// chạy tiếp ở nền dưới ConnectTimeout của pool. Service popular chạy dưới
// context.WithoutCancel (S53) nên đây là hạn DUY NHẤT của việc lấy kết nối.
// Hạn chỉ bọc Acquire: câu truy vấn chạy dưới ctx gốc, không hạn (spec SP1
// §13.A2).
type poolCoHan struct {
	pool *pgxpool.Pool
	han  time.Duration
}

func (p poolCoHan) layKetNoi(ctx context.Context) (searchdb.DBTX, func(), error) {
	ctxHan, cancel := context.WithTimeout(ctx, p.han)
	defer cancel()
	c, err := p.pool.Acquire(ctxHan)
	if err != nil {
		return nil, nil, err
	}
	return c, c.Release, nil
}

// topPopular chạy ListPopularQueries (câu Nest nguyên văn của refreshPopular,
// db/query/search/search_popular.sql) và giữ nguyên thứ tự dòng PG trả. 0
// dòng ⇒ mảng rỗng KHÁC nil: sqlc trả nil slice (KS1d Pp P9), mà json của nil
// là `null` — `null` trong key v1 làm Nest trả 500 (NB-027). Lỗi DB, kể cả hết
// hạn lấy kết nối (context.DeadlineExceeded), trả nguyên cho service quyết
// định (nuốt như Nest, S15).
func (s *store) topPopular(ctx context.Context) ([]mucPopular, error) {
	db, nha, err := s.nguon.layKetNoi(ctx)
	if err != nil {
		return nil, err
	}
	defer nha()
	rows, err := searchdb.New(db).ListPopularQueries(ctx)
	if err != nil {
		return nil, err
	}
	ds := make([]mucPopular, 0, len(rows))
	for _, r := range rows {
		ds = append(ds, mucPopular{Query: r.Query, SearchCount: r.SearchCount})
	}
	return ds, nil
}

// themSearchLog chạy InsertSearchLog (db/query/search/search_log.sql: cùng cột
// với câu Prisma của SearchLogService.log) cho một dòng của /search. user_id và
// session_id là NULL (NB-014). Hạn do bên gọi đặt: ghiSearchLog bọc cả việc
// lấy kết nối (poolCoHan, tối đa pg.HanLayKetNoi) lẫn câu trong 5 s. Lỗi trả
// nguyên, bên gọi nuốt như Nest.
func (s *store) themSearchLog(ctx context.Context, d dongSearchLog) error {
	db, nha, err := s.nguon.layKetNoi(ctx)
	if err != nil {
		return err
	}
	defer nha()
	return searchdb.New(db).InsertSearchLog(ctx, searchdb.InsertSearchLogParams{
		Query:       d.query,
		FiltersHash: &d.filtersHash,
		ResultCount: d.resultCount,
		Source:      &d.source,
		CreatedAt:   d.createdAt,
	})
}

// dsPartition chạy ListSearchLogPartitions (câu pg_inherits của
// dropPartitionsOlderThan, db/query/search/partition.sql): tên partition con
// của search_log theo đúng thứ tự Postgres trả.
func (s *store) dsPartition(ctx context.Context) ([]string, error) {
	db, nha, err := s.nguon.layKetNoi(ctx)
	if err != nil {
		return nil, err
	}
	defer nha()
	return searchdb.New(db).ListSearchLogPartitions(ctx)
}

// ── DDL partition (cron search-log-partition) ──────────────────────────────
//
// DDL không bind được tham số, mà luật kiến trúc cấm cả hai đường dựng câu ở
// Go: ngoài store_dynamic.go chữ SQL ở sink phải là hằng (L6-sql), còn SQL
// động của store_dynamic.go chỉ được đọc/ghi dữ liệu — DDL "đi bằng migration
// hay code riêng" (so-huu-dong, timLenhCam). Nên chữ câu là HẰNG: tên và hai
// mốc đi bằng tham số bind vào biến phiên cục bộ của tx (set_config(…, true),
// mất khi tx kết thúc), rồi khối DO dựng câu phía Postgres bằng format() —
// %I quote định danh (như pg.IdentQuote: nháy kép khi cần, nhân đôi nháy kép
// bên trong), %L quote literal. Câu Postgres thực thi cùng nghĩa với câu Nest
// ($executeRawUnsafe): tên viết thường không cần nháy nên %I bỏ nháy, phần
// còn lại trùng chữ. NOTICE "already exists, skipping" và lỗi (42P17 khi
// khoảng chồng partition khác) đi ra y như câu ở cấp trên cùng.

// cauDatTenPartition gán tên partition và hai mốc 'YYYY-MM-DD' cho khối DO
// của cùng tx.
const cauDatTenPartition = `SELECT set_config('flashsale.partition_ten', $1::text, true),
  set_config('flashsale.partition_tu', $2::text, true), set_config('flashsale.partition_den', $3::text, true)`

// cauTaoPartition: ensureNextMonthPartition (search-log-partition.service.ts:45-49)
// — `CREATE TABLE IF NOT EXISTS "search"."<tên>" PARTITION OF "search"."search_log"
// FOR VALUES FROM ('<từ>') TO ('<đến>');`.
const cauTaoPartition = `DO $$ BEGIN
  EXECUTE format('CREATE TABLE IF NOT EXISTS %I.%I PARTITION OF %I.%I FOR VALUES FROM (%L) TO (%L);',
    'search', current_setting('flashsale.partition_ten'), 'search', 'search_log',
    current_setting('flashsale.partition_tu'), current_setting('flashsale.partition_den'));
END $$`

// cauXoaPartition: dropPartitionsOlderThan (:93-94) — `DROP TABLE IF EXISTS
// "search"."<tên>"`.
const cauXoaPartition = `DO $$ BEGIN
  EXECUTE format('DROP TABLE IF EXISTS %I.%I', 'search', current_setting('flashsale.partition_ten'));
END $$`

// batDauTx: *pgxpool.Conn (production) và pgx.Tx (test, savepoint) đều mở
// được tx con.
type batDauTx interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// taoPartition chạy CREATE TABLE IF NOT EXISTS partition ten cho [tu, den)
// (mốc dạng toISOString().slice(0, 10)).
func (s *store) taoPartition(ctx context.Context, ten string, tu, den time.Time) error {
	return s.chayDDL(ctx, ten, tu.UTC().Format(time.DateOnly), den.UTC().Format(time.DateOnly), func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, cauTaoPartition)
		return err
	})
}

// xoaPartition chạy DROP TABLE IF EXISTS partition ten.
func (s *store) xoaPartition(ctx context.Context, ten string) error {
	return s.chayDDL(ctx, ten, "", "", func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, cauXoaPartition)
		return err
	})
}

// chayDDL: một tx trên kết nối của nguon (pool: chờ tối đa pg.HanLayKetNoi):
// gán biến phiên rồi chạy khối DO (ddl, chữ câu là hằng ở sink). Câu không
// hạn, như Prisma.
func (s *store) chayDDL(ctx context.Context, ten, tu, den string, ddl func(pgx.Tx) error) error {
	db, nha, err := s.nguon.layKetNoi(ctx)
	if err != nil {
		return err
	}
	defer nha()
	b, ok := db.(batDauTx)
	if !ok {
		return errors.New("search: kết nối không mở được tx cho DDL partition")
	}
	return pgx.BeginFunc(ctx, b, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, cauDatTenPartition, ten, tu, den); err != nil {
			return err
		}
		return ddl(tx)
	})
}
