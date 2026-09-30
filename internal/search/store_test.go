package search

// Câu SQL của route popular (spec SP1 §13.A2 "SQL"; KS1d Pp §3.1, P2): câu
// trong db/query/search/search_popular.sql — nguồn của code sqlc sinh — phải
// là câu Nest NGUYÊN VĂN (search-popular.service.ts:49-57), chỉ khác khoảng
// trắng. Test chạy trong -short, không cần Postgres.

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/internal/search/internal/searchdb"
)

// cauNestPopular là ĐÚNG byte mà Prisma gửi cho `$queryRaw` của
// refreshPopular (params [], rowMode array): template string của Nest, mỗi
// dòng thụt 16 dấu cách, `\n` + 12 dấu cách ở cuối (PROBE-PRISMA của KS1d,
// probe-popular.out ca A). store_integration_test.go chạy chính chuỗi này
// cạnh câu của Go trên cùng database.
const cauNestPopular = "\n" +
	"                SELECT query, COUNT(*)::int AS \"searchCount\"\n" +
	"                FROM search.search_log\n" +
	"                WHERE created_at > NOW() - INTERVAL '7 days'\n" +
	"                  AND result_count > 0\n" +
	"                GROUP BY query\n" +
	"                ORDER BY COUNT(*) DESC\n" +
	"                LIMIT 20\n" +
	"            "

// search_popular.sql có đúng một query `-- name: ListPopularQueries :many`;
// bỏ các dòng chú thích (sqlc chuyển thành doc comment của method) và dấu `;`
// cuối (sqlc bỏ khi sinh hằng của query), phần còn lại là câu Nest: cùng dãy
// token.
func TestCauPopular_TrungCauNest(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "db", "query", "search", "search_popular.sql"))
	if err != nil {
		t.Fatalf("đọc file query: %v", err)
	}
	var cau []string
	soTen := 0
	for _, d := range strings.Split(string(raw), "\n") {
		switch {
		case d == "-- name: ListPopularQueries :many":
			soTen++
		case strings.HasPrefix(d, "--"):
		default:
			cau = append(cau, d)
		}
	}
	if soTen != 1 {
		t.Errorf("file có %d dòng `-- name: ListPopularQueries :many`, muốn 1", soTen)
	}
	got := strings.Fields(strings.TrimSuffix(strings.TrimSpace(strings.Join(cau, "\n")), ";"))
	if muon := strings.Fields(cauNestPopular); !slices.Equal(got, muon) {
		t.Errorf("câu Go:\n%s\nkhác câu Nest:\n%s", strings.Join(got, " "), strings.Join(muon, " "))
	}
}

// storeHan: store trên pool, chờ lấy kết nối tối đa han (production:
// pg.HanLayKetNoi; test rút ngắn).
func storeHan(pool *pgxpool.Pool, han time.Duration) *store {
	return newStore(poolCoHan{pool: pool, han: han})
}

// giaoDich là nguonKetNoi của test: trả thẳng pgx.Tx của test, nhả là không
// làm gì (test tự Rollback).
type giaoDich struct{ tx pgx.Tx }

func (g giaoDich) layKetNoi(context.Context) (searchdb.DBTX, func(), error) {
	return g.tx, func() {}, nil
}

// trongTran chạy f, chờ tối đa tran: quá trần ⇒ Fatal "treo" (test đỏ nhanh
// thay vì treo cả suite). Trả thời gian f chạy.
func trongTran[T any](t *testing.T, tran time.Duration, f func() T) (T, time.Duration) {
	t.Helper()
	xong := make(chan T, 1)
	batDau := time.Now()
	go func() { xong <- f() }()
	select {
	case v := <-xong:
		return v, time.Since(batDau)
	case <-time.After(tran):
		t.Fatalf("treo quá %v", tran)
		panic("không tới")
	}
}

// PgBouncer nhận TCP nhưng không trả lời bắt tay (không byte nào): pool đang
// mở kết nối mới thì store vẫn trả context.DeadlineExceeded sau khoảng han —
// Acquire của pgxpool trả về khi ctx hết hạn, việc mở kết nối chạy tiếp ở nền
// dưới ConnectTimeout của pool (pg.HanLayKetNoi). Không cần Postgres: pool
// dựng bằng pg.New của production, không nối lúc dựng.
func TestStore_TopPopular_BouncerKhongTraLoi_HetHan(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var conns []net.Conn
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, c)
			mu.Unlock()
			go func() { _, _ = io.Copy(io.Discard, c) }()
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range conns {
			_ = c.Close()
		}
	})
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: "postgresql://u:p@" + ln.Addr().String() + "/flashsale"})
	if err != nil {
		t.Fatal(err)
	}
	// Đăng ký SAU cleanup của listener ⇒ chạy TRƯỚC: Close huỷ việc mở kết nối
	// đang dở.
	t.Cleanup(pool.Close)

	const han = 300 * time.Millisecond
	s := storeHan(pool, han)
	err, troi := trongTran(t, 3*time.Second, func() error { _, err := s.topPopular(context.Background()); return err })
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("lỗi = %v, muốn context.DeadlineExceeded", err)
	}
	if troi < han || troi > 2*time.Second {
		t.Errorf("trả sau %v, muốn khoảng %v", troi, han)
	}
}
