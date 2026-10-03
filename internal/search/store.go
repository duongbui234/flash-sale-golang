// internal/search/store.go
//
// Bọc code sqlc sinh của context search (internal/search/internal/searchdb;
// ADR-004 §5 "store.go"; bảng bố cục spec SP1 §13.2): ListPopularQueries cho
// route popular (lát 1d.1), InsertSearchLog cho /search (lát 1d.2). Service
// không thấy kiểu dòng của sqlc: store đổi sang kiểu của module.
package search

import (
	"context"
	"time"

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
