package search

// Câu SQL của route popular (spec SP1 §13.A2 "SQL"; KS1d Pp §3.1, P2): câu
// trong db/query/search/search_popular.sql — nguồn của code sqlc sinh — phải
// là câu Nest NGUYÊN VĂN (search-popular.service.ts:49-57), chỉ khác khoảng
// trắng. Test chạy trong -short, không cần Postgres.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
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
