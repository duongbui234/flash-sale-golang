package review

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Test này không import squirrel (luật L6-squirrel áp cả _test.go): chỉ gọi
// ToSql() của builder mà cauDanhSach trả.

// cotBoQua: bốn cột Prisma đọc mà mapper không dùng — Go không SELECT.
var cotBoQua = []string{
	`"catalog"."product_reviews"."order_id"`, `"catalog"."product_reviews"."profanity_hits"`,
	`"catalog"."product_reviews"."updated_at"`, `"catalog"."product_reviews"."deleted_at"`,
}

// reEpText: chỗ Go bind kèm `::text::uuid` (productId, id cursor); Prisma
// bind trơn và để Postgres suy kiểu từ cột — cùng đường uuid_in.
var reEpText = regexp.MustCompile(`(\$\d+)::text::uuid`)

// cauGoCua dựng câu Go cho một mục của probe, với đúng productId, bộ lọc và
// cursor của mục đó.
func cauGoCua(t *testing.T, b bienThePrisma) (string, []any) {
	t.Helper()
	sql, args, err := cauDanhSach(truyVan{
		productID: probePID, boLoc: b.boLoc, coCursor: b.coCursor, cursorID: b.cursorID,
		lay: int64(b.boLoc.Limit) + 1,
	}, sortAllowlist[b.boLoc.Sort]).ToSql()
	if err != nil {
		t.Fatalf("ToSql: %v", err)
	}
	return sql, args
}

// Cả 13 mục của p-reviews-sql.mjs: câu Go trùng TỪNG KÝ TỰ câu Prisma nguyên văn,
// chỉ khác (1) danh sách SELECT bỏ bốn cột mapper không dùng, (2) `::text::uuid`
// sau tham số productId và id cursor. Tham số trùng giá trị và thứ tự
// (so dạng chuỗi: node-pg gửi số dưới dạng chuỗi).
func TestCauDanhSach_TrungChuPrismaNguyenVan(t *testing.T) {
	if len(cacBienThePrisma) != 13 {
		t.Fatalf("prisma_test.go có %d mục, muốn 13", len(cacBienThePrisma))
	}
	for _, b := range cacBienThePrisma {
		t.Run(b.ten, func(t *testing.T) {
			sql, args := cauGoCua(t, b)
			dauP, duoiP, ok := strings.Cut(strings.TrimPrefix(b.sql, "SELECT "), " FROM ")
			if !ok {
				t.Fatalf("câu Prisma không có FROM")
			}
			cot := slices.DeleteFunc(strings.Split(dauP, ", "), func(c string) bool { return slices.Contains(cotBoQua, c) })
			if len(cot) != 17 {
				t.Fatalf("Prisma còn %d cột sau khi bỏ %d, muốn 17", len(cot), len(cotBoQua))
			}
			want := "SELECT " + strings.Join(cot, ", ") + " FROM " + duoiP
			if got := reEpText.ReplaceAllString(sql, "$1"); got != want {
				t.Errorf("chữ SQL lệch Prisma:\n got %s\nwant %s", got, want)
			}
			if len(args) != len(b.params) {
				t.Fatalf("%d tham số, Prisma %d", len(args), len(b.params))
			}
			for i := range args {
				if fmt.Sprint(args[i]) != fmt.Sprint(b.params[i]) {
					t.Errorf("tham số $%d = %#v, Prisma %#v", i+1, args[i], b.params[i])
				}
			}
		})
	}
}

// Chữ SQL chỉ phụ thuộc HÌNH DẠNG bộ lọc, không phụ thuộc giá trị (productId,
// rating, cursor, limit đều là bind): 4 sort × 2³ filter × có/không cursor =
// 64 câu khác nhau — dưới 512 mục cache describe mỗi connection của pgx
// (spec §12.2).
func TestCauDanhSach_ChuChiTheoHinhDang(t *testing.T) {
	cacCau := map[string]bool{}
	for sort, thuTu := range sortAllowlist {
		for mask := range 16 {
			var sqls []string
			for _, gt := range []struct {
				pid, cursor string
				rating      int
				lay         int64
			}{{probePID, probeCID, 5, 21}, {"x", "", 1, 2}} {
				tv := truyVan{productID: gt.pid, boLoc: BoLoc{Sort: sort}, lay: gt.lay}
				if mask&1 != 0 {
					tv.boLoc.Rating = gt.rating
				}
				tv.boLoc.HasMedia = mask&2 != 0
				tv.boLoc.HasReply = mask&4 != 0
				if mask&8 != 0 {
					tv.coCursor, tv.cursorID = true, gt.cursor
				}
				sql, _, err := cauDanhSach(tv, thuTu).ToSql()
				if err != nil {
					t.Fatalf("ToSql: %v", err)
				}
				sqls = append(sqls, sql)
			}
			if sqls[0] != sqls[1] {
				t.Errorf("sort %s, mask %04b: chữ SQL đổi theo giá trị:\n%s\n%s", sort, mask, sqls[0], sqls[1])
			}
			cacCau[sqls[0]] = true
		}
	}
	if len(cacCau) != 64 {
		t.Errorf("%d chữ SQL khác nhau, muốn 64", len(cacCau))
	}
}

// Thứ tự sort chỉ đến từ sortAllowlist: bốn khoá của schemaBoLoc, không hơn.
func TestSortAllowlist_DungBonGiaTriCuaSchema(t *testing.T) {
	var khoa []string
	for k := range sortAllowlist {
		khoa = append(khoa, k)
	}
	slices.Sort(khoa)
	if want := []string{"helpful", "highest", "lowest", "recent"}; !slices.Equal(khoa, want) {
		t.Errorf("sortAllowlist có %v, muốn %v", khoa, want)
	}
}
