// internal/search/store.go
//
// Bọc code sqlc sinh của context search (internal/search/internal/searchdb;
// ADR-004 §5 "store.go"; bảng bố cục spec SP1 §13.2): ListPopularQueries cho
// route popular (lát 1d.1), InsertSearchLog cho /search (lát 1d.2). Service
// không thấy kiểu dòng của sqlc: store đổi sang kiểu của module.
package search

import (
	"context"

	"github.com/ddevtk/flash-sale-golang/internal/search/internal/searchdb"
)

// store dùng một searchdb.DBTX: pool ở production (module.go), pgx.Tx ở test
// (so câu Go với câu Nest trong cùng giao dịch, dưới plan đã đặt).
type store struct{ q *searchdb.Queries }

func newStore(db searchdb.DBTX) *store { return &store{q: searchdb.New(db)} }

// topPopular chạy ListPopularQueries (câu Nest nguyên văn của refreshPopular,
// db/query/search/search_popular.sql) và giữ nguyên thứ tự dòng PG trả. 0
// dòng ⇒ mảng rỗng KHÁC nil: sqlc trả nil slice (KS1d Pp P9), mà json của nil
// là `null` — `null` trong key v1 làm Nest trả 500 (NB-027). Lỗi DB trả
// nguyên cho service quyết định (nuốt như Nest, S15).
func (s *store) topPopular(ctx context.Context) ([]mucPopular, error) {
	rows, err := s.q.ListPopularQueries(ctx)
	if err != nil {
		return nil, err
	}
	ds := make([]mucPopular, 0, len(rows))
	for _, r := range rows {
		ds = append(ds, mucPopular{Query: r.Query, SearchCount: r.SearchCount})
	}
	return ds, nil
}
