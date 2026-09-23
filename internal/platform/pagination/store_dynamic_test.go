package pagination

import (
	"regexp"
	"strings"
	"testing"
)

// Test này không import squirrel (luật L6-squirrel áp cả _test.go): chỉ gọi
// ToSql() qua interface sq.Sqlizer mà KeysetPrisma trả.

// khoiKeysetPrisma cắt mệnh đề keyset khỏi câu Prisma nguyên văn (giữa
// `deleted_at IS NULL AND ` và `) ORDER BY` — dấu `)` đó đóng WHERE), rồi
// đổi tham số `($n)` thành `(?::text::uuid)`: đó đúng là chữ Go phải phát.
func khoiKeysetPrisma(t *testing.T, sql string) string {
	t.Helper()
	const dau = `"catalog"."product_reviews"."deleted_at" IS NULL AND `
	i, j := strings.Index(sql, dau), strings.LastIndex(sql, ") ORDER BY")
	if i < 0 || j < i {
		t.Fatalf("không tìm thấy khối keyset trong câu Prisma")
	}
	return regexp.MustCompile(`\(\$\d+\)`).ReplaceAllString(sql[i+len(dau):j], "(?::text::uuid)")
}

// Chữ SQL trùng từng ký tự với khối keyset của Prisma cho cả 4 thứ tự của
// reviews (chỉ khác chỗ tham số), số bind bằng Prisma (3 với 2 cột, 6 với 3
// cột), mọi bind là id cursor nguyên văn.
func TestKeysetPrisma_TrungChuPrisma(t *testing.T) {
	const cid = "5B1C0000-0000-7000-8000-000000000003"
	for _, sort := range cacSort {
		t.Run(sort, func(t *testing.T) {
			sql, args, err := KeysetPrisma(bangReview, thuTuReviews[sort], cid).ToSql()
			if err != nil {
				t.Fatalf("ToSql: %v", err)
			}
			if want := khoiKeysetPrisma(t, prismaCoCursor[sort]); sql != want {
				t.Errorf("chữ SQL lệch Prisma:\n got %s\nwant %s", sql, want)
			}
			n := len(thuTuReviews[sort])
			if len(args) != n*(n+1)/2 || strings.Count(sql, "?") != len(args) {
				t.Errorf("%d bind, %d dấu ?, muốn %d", len(args), strings.Count(sql, "?"), n*(n+1)/2)
			}
			for _, a := range args {
				if a != cid {
					t.Errorf("bind %v, muốn id cursor nguyên văn %q", a, cid)
				}
			}
		})
	}
}

// Chữ SQL không phụ thuộc id cursor: pgx cache mô tả câu lệnh theo nguyên văn
// SQL (LRU 512 mục mỗi connection, spec §12.2), nên mỗi thứ tự chỉ được sinh
// đúng một chữ.
func TestKeysetPrisma_ChuKhongDoiTheoCursor(t *testing.T) {
	a, _, _ := KeysetPrisma(bangReview, thuTuReviews["helpful"], "x").ToSql()
	b, args, _ := KeysetPrisma(bangReview, thuTuReviews["helpful"], "5b1c0000-0000-7000-8000-000000000001").ToSql()
	if a != b || args[0] != "5b1c0000-0000-7000-8000-000000000001" {
		t.Errorf("chữ SQL đổi theo cursor:\n%s\n%s", a, b)
	}
}

// Cột cuối ASC dùng >=, cột khác ASC dùng > (quy luật của Prisma, suy từ
// nhánh `rating >` của sort lowest); định danh đi qua pg.IdentQuote nên dấu "
// được nhân đôi.
func TestKeysetPrisma_ASCVaQuoteDinhDanh(t *testing.T) {
	sql, _, _ := KeysetPrisma(`s"x.b`, []CotSapXep{{`c"1`, false}, {"id", false}}, "i").ToSql()
	moc := func(cot string) string {
		return `(SELECT "s""x"."b".` + cot + ` FROM "s""x"."b" WHERE ("s""x"."b"."id") = (?::text::uuid))`
	}
	want := `(("s""x"."b"."c""1" = ` + moc(`"c""1"`) + ` AND "s""x"."b"."id" >= ` + moc(`"id"`) +
		`) OR ("s""x"."b"."c""1" > ` + moc(`"c""1"`) + `))`
	if sql != want {
		t.Errorf("\n got %s\nwant %s", sql, want)
	}
}

// Bảng và thứ tự là hằng của bên gọi: dạng sai là lỗi lập trình ⇒ panic, không
// phát SQL sai.
func TestKeysetPrisma_PanicKhiDauVaoSai(t *testing.T) {
	cac := []struct {
		ten   string
		bang  string
		thuTu []CotSapXep
	}{
		{"bảng thiếu schema", "product_reviews", thuTuReviews["recent"]},
		{"bảng ba phần", "a.b.c", thuTuReviews["recent"]},
		{"schema rỗng", ".b", thuTuReviews["recent"]},
		{"bảng rỗng", "a.", thuTuReviews["recent"]},
		{"thứ tự rỗng", bangReview, nil},
		{"cột cuối không phải id", bangReview, []CotSapXep{{"id", true}, {"created_at", true}}},
	}
	for _, ca := range cac {
		t.Run(ca.ten, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Errorf("KeysetPrisma(%q, %v) không panic", ca.bang, ca.thuTu)
				}
			}()
			KeysetPrisma(ca.bang, ca.thuTu, "x")
		})
	}
}
