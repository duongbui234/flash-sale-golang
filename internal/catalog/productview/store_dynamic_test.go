package productview

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Test này không import squirrel (luật L6-squirrel áp cả _test.go): chỉ gọi
// ToSql() của builder mà cauDanhSach trả.

var (
	// reEpText: chỗ Go bind kèm `::text::uuid` (categoryId, shopId, id
	// cursor); Prisma bind trơn và để Postgres suy kiểu từ cột — cùng đường
	// uuid_in.
	reEpText = regexp.MustCompile(`(\$\d+)::text(?:\[\])?::uuid(?:\[\])?`)
	// reFlash: vị từ is_flash_sale của Prisma (bind); Go in literal.
	reFlash = regexp.MustCompile(`"catalog"\."product_view"\."is_flash_sale" = \$(\d+)`)
	// reThamSo: chỗ đặt tham số, kể cả `$?` của khuôn CTE.
	reThamSo = regexp.MustCompile(`\$(\d+|\?)`)
)

const (
	cotID  = `"catalog"."product_view"."id"`
	bangPQ = `"catalog"."product_view"`
)

// danhSoLai đánh số lại chỗ đặt tham số thành $1, $2… theo thứ tự xuất hiện.
func danhSoLai(sql string) string {
	n := 0
	return reThamSo.ReplaceAllStringFunc(sql, func(string) string {
		n++
		return "$" + strconv.Itoa(n)
	})
}

// laCatBoNho: mục thuộc nhánh Prisma cắt trong bộ nhớ — có cursor và thứ tự
// có cột nhận NULL (popular, price_*).
func laCatBoNho(b BoLocDanhSach) bool {
	return b.CursorID != nil && coCotNull(sortAllowlist[b.SapXep])
}

// cauMongDoi dựng chữ SQL và tham số (dạng chuỗi) mà Go PHẢI phát cho mục b,
// từ câu Prisma nguyên văn:
//  1. `is_flash_sale = $k` ⇒ literal của tham số $k, bỏ tham số đó;
//  2. nhánh cắt trong bộ nhớ: câu Prisma `SELECT <cột> FROM <bảng> WHERE <X>
//     ORDER BY <Y> OFFSET $k` thành khuôn CTE của spec §12.B với đúng <X>,
//     <Y>, <cột>; tham số bỏ OFFSET, thêm id cursor hai lần và take;
//  3. đánh số lại tham số theo thứ tự xuất hiện.
func cauMongDoi(t *testing.T, b bienThePrisma) (string, []string) {
	t.Helper()
	sql := b.sql
	var params []string
	for _, p := range b.params {
		params = append(params, fmt.Sprint(p))
	}
	if m := reFlash.FindStringSubmatchIndex(sql); m != nil {
		k, _ := strconv.Atoi(sql[m[2]:m[3]])
		sql = sql[:m[2]-1] + params[k-1] + sql[m[3]:]
		params = slices.Delete(params, k-1, k)
	}
	if laCatBoNho(b.boLoc) {
		dau, duoi, ok1 := strings.Cut(sql, " FROM "+bangPQ+" WHERE ")
		where, sau, ok2 := strings.Cut(duoi, " ORDER BY ")
		order, _, ok3 := strings.Cut(sau, " OFFSET $")
		if !ok1 || !ok2 || !ok3 || strings.Contains(sql, " LIMIT ") {
			t.Fatalf("câu Prisma cắt trong bộ nhớ không đúng dạng SELECT … WHERE … ORDER BY … OFFSET: %s", sql)
		}
		sql = "WITH o AS MATERIALIZED (SELECT " + cotID + ", row_number() OVER (ORDER BY " + order + ") AS rn FROM " +
			bangPQ + " WHERE " + where + ") SELECT " + strings.TrimPrefix(dau, "SELECT ") + " FROM o JOIN " + bangPQ +
			" ON " + cotID + " = o.id WHERE o.rn > (SELECT o.rn FROM o WHERE o.id::text = $?) AND o.rn <= " +
			"(SELECT o.rn FROM o WHERE o.id::text = $?) + $? ORDER BY o.rn"
		params = append(params[:len(params)-1], *b.boLoc.CursorID, *b.boLoc.CursorID, strconv.Itoa(b.boLoc.Take))
	}
	return danhSoLai(sql), params
}

// cauGoCua dựng câu Go cho bộ lọc b.
func cauGoCua(t *testing.T, b BoLocDanhSach) (string, []any) {
	t.Helper()
	sql, args, err := cauDanhSach(b, sortAllowlist[b.SapXep], cotView).ToSql()
	if err != nil {
		t.Fatalf("ToSql: %v", err)
	}
	return sql, args
}

// Cả 51 mục của p-products-sql.mjs: câu Go trùng TỪNG KÝ TỰ câu Prisma
// nguyên văn — cùng 25 cột, cùng WHERE theo đúng thứ tự, cùng khối cursor
// (keyset của recent; dạng có NULL của popular/price_*), cùng ORDER BY —,
// chỉ khác (1) is_flash_sale literal, (2) `::text::uuid` sau categoryId,
// shopId và id cursor, (3) nhánh cắt trong bộ nhớ thành khuôn CTE
// MATERIALIZED của spec §12.B bọc đúng WHERE và ORDER BY của Prisma. Tham số
// trùng giá trị và thứ tự (so dạng chuỗi: node-pg gửi số dưới dạng chuỗi);
// giá bind đúng chuỗi của new Prisma.Decimal (1e21, 1e400, 5e-324…).
func TestCauDanhSach_TrungChuPrismaNguyenVan(t *testing.T) {
	if len(cacBienThePrisma) != 51 {
		t.Fatalf("prisma_test.go có %d mục, muốn 51", len(cacBienThePrisma))
	}
	soCTE := 0
	for _, b := range cacBienThePrisma {
		t.Run(b.ten, func(t *testing.T) {
			want, wantArgs := cauMongDoi(t, b)
			sql, args := cauGoCua(t, b.boLoc)
			if strings.HasPrefix(sql, "WITH ") {
				soCTE++
			}
			if got := reEpText.ReplaceAllString(sql, "$1"); got != want {
				t.Errorf("chữ SQL lệch Prisma:\n got %s\nwant %s", got, want)
			}
			if len(args) != len(wantArgs) {
				t.Fatalf("%d tham số %v, muốn %d %v", len(args), args, len(wantArgs), wantArgs)
			}
			for i := range args {
				if fmt.Sprint(args[i]) != wantArgs[i] {
					t.Errorf("tham số $%d = %#v, muốn %q", i+1, args[i], wantArgs[i])
				}
			}
		})
	}
	// popular/price_* có cursor: 3 sort × 2 (không/đủ filter) + 5 mục filter
	// đơn + 4 cursor biên của popular + limit=1.
	if soCTE != 16 {
		t.Errorf("%d mục ra câu CTE, muốn 16", soCTE)
	}
}

// Chữ SQL chỉ phụ thuộc HÌNH DẠNG bộ lọc, không phụ thuộc giá trị (id, giá,
// cursor, take đều là bind; is_flash_sale literal là một phần hình dạng):
// 4 sort × 2⁴ filter × 3 trạng thái is_flash_sale × có/không cursor = 384 câu
// khác nhau — cộng 64 câu của reviews và các câu sqlc, dưới 512 mục cache
// describe mỗi connection của pgx (spec §12.2). Khuôn CTE chỉ ở popular/
// price_* có cursor, và luôn MATERIALIZED.
func TestCauDanhSach_ChuChiTheoHinhDang(t *testing.T) {
	cacCau := map[string]bool{}
	type giaTri struct {
		cat, shop, cursor string
		min, max          float64
		take              int
	}
	hai := []giaTri{
		{probeCat, probeShop, probeCID, 1000.5, 5000.25, 21},
		{"X", "Y", "abc", math.Inf(1), 1e21, 2},
	}
	for sx := range sortAllowlist {
		for mask := range 16 {
			for _, flash := range []*bool{nil, ptr(true), ptr(false)} {
				for _, coCursor := range []bool{false, true} {
					var sqls []string
					for _, gt := range hai {
						b := BoLocDanhSach{SapXep: sx, IsFlashSale: flash, Take: gt.take}
						if mask&1 != 0 {
							b.CategoryID = ptr(gt.cat)
						}
						if mask&2 != 0 {
							b.ShopID = ptr(gt.shop)
						}
						if mask&4 != 0 {
							b.MinPrice = ptr(gt.min)
						}
						if mask&8 != 0 {
							b.MaxPrice = ptr(gt.max)
						}
						if coCursor {
							b.CursorID = ptr(gt.cursor)
						}
						sql, _ := cauGoCua(t, b)
						sqls = append(sqls, sql)
					}
					if sqls[0] != sqls[1] {
						t.Errorf("sort %s, mask %04b, flash %v, cursor %v: chữ SQL đổi theo giá trị:\n%s\n%s",
							sx, mask, flash, coCursor, sqls[0], sqls[1])
					}
					laCTE := strings.HasPrefix(sqls[0], "WITH o AS MATERIALIZED (")
					if laCTE != (coCursor && sx != SapXepRecent) {
						t.Errorf("sort %s, cursor %v: câu CTE = %v", sx, coCursor, laCTE)
					}
					cacCau[sqls[0]] = true
				}
			}
		}
	}
	if len(cacCau) != 384 {
		t.Errorf("%d chữ SQL khác nhau, muốn 384", len(cacCau))
	}
}

// Tham số giá là chuỗi thập phân của new Prisma.Decimal (Number() → toString
// ngắn nhất → không mũ): trùng tham số mà Prisma gửi ở mọi mục có minPrice/
// maxPrice, kể cả 1e21, 1e400 (= Infinity), 5e-324, 1.7976931348623157e308.
func TestChuSo_TrungThamSoPrisma(t *testing.T) {
	so := 0
	for _, b := range cacBienThePrisma {
		for _, f := range []*float64{b.boLoc.MinPrice, b.boLoc.MaxPrice} {
			if f == nil {
				continue
			}
			so++
			if chu := chuSo(*f); !slices.Contains(b.params, any(chu)) {
				t.Errorf("%s: chuSo(%v) = %q, không có trong tham số Prisma %v", b.ten, *f, chu, b.params)
			}
		}
	}
	// 8 mục đủ 5 filter × 2 giá + 4 mục filter giá đơn + 12 mục giá biên.
	if so != 32 {
		t.Errorf("%d giá được so, muốn 32", so)
	}
	for _, ca := range []struct {
		f    float64
		want string
	}{{math.Inf(1), "Infinity"}, {math.Inf(-1), "-Infinity"}, {math.NaN(), "NaN"}, {1e21, "1000000000000000000000"}} {
		if got := chuSo(ca.f); got != ca.want {
			t.Errorf("chuSo(%v) = %q, muốn %q", ca.f, got, ca.want)
		}
	}
}

// Thứ tự sort chỉ đến từ sortAllowlist: đúng bốn giá trị của enum, mỗi thứ tự
// kết thúc bằng id (toàn phần, S31); cột nhận NULL đúng như db/schema.sql.
func TestSortAllowlist_BonGiaTriVaCotNull(t *testing.T) {
	var khoa []string
	for k, thuTu := range sortAllowlist {
		khoa = append(khoa, string(k))
		if thuTu[len(thuTu)-1].Cot != "id" || !thuTu[len(thuTu)-1].Giam {
			t.Errorf("%s: thứ tự không kết thúc bằng id DESC: %v", k, thuTu)
		}
	}
	slices.Sort(khoa)
	if want := []string{"popular", "price_asc", "price_desc", "recent"}; !slices.Equal(khoa, want) {
		t.Errorf("sortAllowlist có %v, muốn %v", khoa, want)
	}
	for _, c := range []string{"created_at", "review_count", "id"} {
		if coNull(c) {
			t.Errorf("coNull(%q) = true, cột NOT NULL", c)
		}
	}
	for _, c := range []string{"min_price", "avg_rating"} {
		if !coNull(c) {
			t.Errorf("coNull(%q) = false, cột nhận NULL", c)
		}
	}
}

// Sort ngoài allowlist là lỗi lập trình của bên gọi: báo lỗi, không chạm DB
// (Reader rỗng không có pool).
func TestFindAllCursor_SortLa_LoiKhongChamDB(t *testing.T) {
	_, err := (&Reader{}).FindAllCursor(context.Background(), BoLocDanhSach{SapXep: "helpful", Take: 21})
	if err == nil || !strings.Contains(err.Error(), `sort "helpful" ngoài sortAllowlist`) {
		t.Errorf("err = %v, muốn lỗi sort ngoài allowlist", err)
	}
}
