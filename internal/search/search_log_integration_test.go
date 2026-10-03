package search

// Integration của search_log trên Postgres THẬT (spec SP1 §13.B "search_log";
// S46; KS1d Sr §6, C5, Pp P8): database trắng riêng của test (test/testdb)
// dựng từ db/schema.sql, pool dựng bằng CHÍNH pg.New của production.
// db/schema.sql chỉ có partition 2026_05 và 2026_06 (không có DEFAULT), như DB
// dev: test tự tạo partition tháng hiện tại khi cần (taoPartitionThang, DDL
// trong file _test.go được miễn L6-sql). `make test-int` phủ ./internal/...;
// skip khi -short (testdb).

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// cauPrismaSearchLog là câu Prisma gửi cho searchLog.create (KS1d Sr §6,
// PROBE-PRISMA), nguyên văn kể cả RETURNING.
const cauPrismaSearchLog = `INSERT INTO "search"."search_log" ("user_id","session_id","query","filters_hash","result_count","source","created_at") VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING "search"."search_log"."id", "search"."search_log"."created_at", "search"."search_log"."user_id", "search"."search_log"."session_id", "search"."search_log"."query", "search"."search_log"."filters_hash", "search"."search_log"."result_count", "search"."search_log"."clicked_product_id", "search"."search_log"."source"`

// dongDB là một dòng search.search_log đọc lại, mọi cột trừ id; con trỏ nil là
// NULL. createdAt là giờ treo tường của cột timestamp(6) (pgx quét ra UTC).
type dongDB struct {
	userID, sessionID, clicked *string
	query                      string
	filtersHash, source        *string
	resultCount                int32
	createdAt                  time.Time
}

func docDongSearchLog(t *testing.T, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, where string, args ...any) []dongDB {
	t.Helper()
	rows, err := q.Query(context.Background(), `SELECT user_id::text, session_id, clicked_product_id::text, query,
		filters_hash, source, result_count, created_at FROM search.search_log `+where+` ORDER BY created_at, query`, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ds []dongDB
	for rows.Next() {
		var d dongDB
		if err := rows.Scan(&d.userID, &d.sessionID, &d.clicked, &d.query, &d.filtersHash, &d.source, &d.resultCount, &d.createdAt); err != nil {
			t.Fatal(err)
		}
		ds = append(ds, d)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return ds
}

func (d dongDB) String() string {
	s := func(p *string) string {
		if p == nil {
			return "NULL"
		}
		return fmt.Sprintf("%q", *p)
	}
	return fmt.Sprintf("{user_id %s, session_id %s, clicked %s, query %q, filters_hash %s, source %s, result_count %d, created_at %s}",
		s(d.userID), s(d.sessionID), s(d.clicked), d.query, s(d.filtersHash), s(d.source), d.resultCount,
		d.createdAt.Format(time.RFC3339Nano))
}

func bangDong(a, b dongDB) bool {
	eq := func(x, y *string) bool { return (x == nil) == (y == nil) && (x == nil || *x == *y) }
	return eq(a.userID, b.userID) && eq(a.sessionID, b.sessionID) && eq(a.clicked, b.clicked) && a.query == b.query &&
		eq(a.filtersHash, b.filtersHash) && eq(a.source, b.source) && a.resultCount == b.resultCount && a.createdAt.Equal(b.createdAt)
}

// poolKhongPartition: database trắng như DB dev — chỉ partition 2026_05,
// 2026_06 của db/schema.sql, không partition cho tháng hiện tại.
func poolKhongPartition(t *testing.T) *pgxpool.Pool {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// ghiThat: bộ ghi trên store production (poolCoHan, hạn lấy kết nối
// pg.HanLayKetNoi), log JSON vào bộ đệm. gio nil ⇒ đồng hồ thật.
func ghiThat(pool *pgxpool.Pool, gio func() time.Time) (*ghiSearchLog, *bytes.Buffer) {
	var buf bytes.Buffer
	g := moiGhiSearchLog(storeHan(pool, pg.HanLayKetNoi), slog.New(slog.NewJSONHandler(&buf, nil)))
	if gio != nil {
		g.gio = gio
	}
	return g, &buf
}

// Câu sqlc của Go và câu Prisma nguyên văn, cùng giá trị như Prisma gửi
// (created_at dạng chữ 'YYYY-MM-DD HH:MM:SS.mmm' giờ UTC; KS1d Sr §6), ghi ra
// hai dòng giống hệt nhau trừ id (DB sinh, khác nhau).
func TestStore_ThemSearchLog_KhopCauPrisma(t *testing.T) {
	pool, _ := poolPopular(t)
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	createdAt := time.Now().UTC().Truncate(time.Millisecond)
	d := dongSearchLog{query: "  sản phẩm  ", filtersHash: filtersHashMacDinh, resultCount: 24, source: "search-bar", createdAt: createdAt}
	if err := newStore(giaoDich{tx}).themSearchLog(ctx, d); err != nil {
		t.Fatalf("câu Go: %v", err)
	}
	var idNest string
	if err := tx.QueryRow(ctx, cauPrismaSearchLog, nil, nil, d.query, d.filtersHash, 24, "search-bar",
		createdAt.Format("2006-01-02 15:04:05.000")).Scan(&idNest, new(any), new(any), new(any), new(any), new(any), new(any), new(any), new(any)); err != nil {
		t.Fatalf("câu Prisma: %v", err)
	}
	ds := docDongSearchLog(t, tx, "")
	if len(ds) != 2 || !bangDong(ds[0], ds[1]) {
		t.Fatalf("hai dòng (Go, Prisma) = %v, muốn giống nhau trừ id", ds)
	}
	var soID int
	if err := tx.QueryRow(ctx, `SELECT count(DISTINCT id) FROM search.search_log WHERE id IS NOT NULL`).Scan(&soID); err != nil || soID != 2 {
		t.Errorf("id khác nhau = %d (%v), muốn 2 (DB sinh)", soID, err)
	}
	u := ds[0]
	if u.userID != nil || u.sessionID != nil || u.clicked != nil || u.source == nil || *u.source != "search-bar" ||
		u.filtersHash == nil || *u.filtersHash != filtersHashMacDinh || u.resultCount != 24 || !u.createdAt.Equal(createdAt) {
		t.Errorf("dòng Go = %v", u)
	}
}

// ghi trên pool thật có partition tháng hiện tại: mỗi dòng đúng q nguyên văn
// (kể cả 100 × U+1D400 = 200 đơn vị UTF-16: Nest slice(0, 200) không cắt),
// filters_hash, result_count, source; user_id, session_id, clicked NULL;
// created_at = giờ UTC của đồng hồ app cắt về mili giây (đồng hồ giả ở +07,
// phần nano 987654321 ⇒ .987000). Đồng hồ thật: created_at trong khoảng chạy,
// không có phần dưới mili giây.
func TestGhiSearchLog_ThatVaoPartition(t *testing.T) {
	pool, _ := poolPopular(t)
	now := time.Now().UTC()
	gioGia := time.Date(now.Year(), now.Month(), now.Day(), now.Hour(), 0, 0, 987654321, time.UTC).In(time.FixedZone("ICT", 7*3600))
	g, buf := ghiThat(pool, func() time.Time { return gioGia })

	chuDam := strings.Repeat(string(rune(0x1D400)), 100)
	u2028 := string(rune(0x2028))
	ca := []struct {
		d      timKiemDTO
		soItem int
	}{
		{timKiemDTO{Q: "soap", Sort: "relevance", Limit: 24}, 24},
		{timKiemDTO{Q: chuDam, Sort: "relevance", Limit: 24}, 0},
		{timKiemDTO{Q: "a" + u2028 + "b", Category: conTro(`"<&>` + u2028), MinPrice: conTro(0.0), Rating: conTro(4.0), Sort: "rating", Limit: 10001}, 6},
	}
	for _, c := range ca {
		g.ghi(context.Background(), c.d, c.soItem)
	}
	choXong(t, g)
	if buf.Len() != 0 {
		t.Fatalf("có log: %s", buf.String())
	}

	createdAt := gioGia.UTC().Truncate(time.Millisecond)
	if createdAt.Nanosecond() != 987000000 {
		t.Fatalf("đồng hồ giả sai: %v", createdAt)
	}
	nguon := "search-bar"
	muon := map[string]dongDB{}
	for _, c := range ca {
		h := filtersHash(c.d)
		muon[c.d.Q] = dongDB{query: c.d.Q, filtersHash: &h, source: &nguon, resultCount: int32(c.soItem), createdAt: createdAt}
	}
	ds := docDongSearchLog(t, pool, "")
	if len(ds) != len(ca) {
		t.Fatalf("có %d dòng, muốn %d: %v", len(ds), len(ca), ds)
	}
	for _, d := range ds {
		if m, co := muon[d.query]; !co || !bangDong(d, m) {
			t.Errorf("dòng %v, muốn %v", d, m)
		}
	}

	g2, buf2 := ghiThat(pool, nil)
	truoc := time.Now().UTC().Truncate(time.Millisecond)
	g2.ghi(context.Background(), timKiemDTO{Q: "dong-ho-that", Sort: "relevance", Limit: 24}, 1)
	choXong(t, g2)
	sau := time.Now().UTC()
	ds = docDongSearchLog(t, pool, "WHERE query = $1", "dong-ho-that")
	if buf2.Len() != 0 || len(ds) != 1 {
		t.Fatalf("đồng hồ thật: %d dòng, log %q", len(ds), buf2.String())
	}
	if c := ds[0].createdAt; c.Before(truoc) || c.After(sau) || c.Nanosecond()%1000000 != 0 {
		t.Errorf("đồng hồ thật: created_at = %v, muốn trong [%v, %v] và chẵn mili giây", c, truoc, sau)
	}
}

// Chưa có partition cho tháng của created_at (DB dev tới khi cron của Nest tạo
// search_log_2026_10): INSERT lỗi 23514, bộ ghi nuốt lỗi và log đúng một warn
// như Nest; không dòng nào được ghi, không panic.
func TestGhiSearchLog_ThieuPartition_NuotLoiVaCanhBao(t *testing.T) {
	const muon = `Failed to write search_log: ERROR: no partition of relation "search_log" found for row (SQLSTATE 23514)`
	for _, ca := range []struct {
		ten  string
		pool func(t *testing.T) *pgxpool.Pool
		gio  func() time.Time
	}{
		{"DB như dev, đồng hồ thật", poolKhongPartition, nil},
		{"có partition tháng này, created_at tháng 1/2031", func(t *testing.T) *pgxpool.Pool { p, _ := poolPopular(t); return p },
			func() time.Time { return time.Date(2031, 1, 15, 0, 0, 0, 0, time.UTC) }},
	} {
		t.Run(ca.ten, func(t *testing.T) {
			pool := ca.pool(t)
			g, buf := ghiThat(pool, ca.gio)
			g.ghi(context.Background(), timKiemDTO{Q: "soap", Sort: "relevance", Limit: 24}, 3)
			choXong(t, g)
			if got := canhBao(t, buf); len(got) != 1 || got[0] != muon {
				t.Errorf("warn = %q, muốn [%q]", got, muon)
			}
			if ds := docDongSearchLog(t, pool, ""); len(ds) != 0 {
				t.Errorf("có %d dòng, muốn 0", len(ds))
			}
		})
	}
}

// Pool cạn (kết nối duy nhất bị giữ): lần ghi chờ tới hết hạn của nó rồi log
// warn `Failed to write search_log: context deadline exceeded` (hạn 5 s bọc cả
// lấy kết nối; test rút còn 300 ms). Nhả kết nối ⇒ lần ghi sau vào DB.
func TestGhiSearchLog_PoolCan_HetHan(t *testing.T) {
	pool, nha := poolCan(t)
	g, buf := ghiThat(pool, nil)
	g.han = 300 * time.Millisecond

	_, troi := trongTran(t, 3*time.Second, func() struct{} {
		g.ghi(context.Background(), timKiemDTO{Q: "pool-can", Sort: "relevance", Limit: 24}, 1)
		choXong(t, g)
		return struct{}{}
	})
	const muon = "Failed to write search_log: context deadline exceeded"
	if got := canhBao(t, buf); len(got) != 1 || got[0] != muon {
		t.Errorf("warn = %q, muốn [%q]", got, muon)
	}
	if troi < g.han || troi > 2*time.Second {
		t.Errorf("cho trả sau %v, muốn khoảng %v", troi, g.han)
	}

	nha()
	g.ghi(context.Background(), timKiemDTO{Q: "sau-khi-nha", Sort: "relevance", Limit: 24}, 1)
	choXong(t, g)
	if ds := docDongSearchLog(t, pool, "WHERE query IN ('pool-can', 'sau-khi-nha')"); len(ds) != 1 || ds[0].query != "sau-khi-nha" {
		t.Errorf("dòng = %v, muốn đúng một dòng sau-khi-nha", ds)
	}
}
