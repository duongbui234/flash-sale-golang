package productview

// Integration test của FindAllCursor trên Postgres THẬT (không mock): database
// trắng riêng của test (test/testdb) dựng từ db/schema.sql, pool dựng bằng
// CHÍNH pg.New của production (CacheDescribe, codec uuid/decimal). `make
// test-int` phủ ./internal/...; skip khi -short.
//
// Mốc so sánh là câu Prisma NGUYÊN VĂN (prisma_test.go, sinh bằng script từ
// output của scripts/probe/p-products-sql.mjs) chạy trên cùng dữ liệu với đúng
// tham số node-pg gửi, cộng phép cắt trong bộ nhớ của Prisma ở nhánh
// popular/price_* có cursor: findIndex(r.id === cursor.id) rồi
// slice(i + 1, i + 1 + take); không thấy ⇒ [] (spec §12.B, KS1c mảng listing
// §2).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/config"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
	"github.com/ddevtk/flash-sale-golang/test/testdb"
)

// Dữ liệu listing tự chèn: mọi id product có dạng 5b1d0000-0000-7000-8000-<12
// chữ số>.
const tienToPV = "5b1d0000-0000-7000-8000-"

func idPV(n int) string { return fmt.Sprintf("%s%012d", tienToPV, n) }

// maPV: id của dữ liệu listing → mã n (dễ đọc khi báo lệch); id khác giữ nguyên.
func maPV(id string) string {
	if s, ok := strings.CutPrefix(id, tienToPV); ok {
		if n, err := strconv.Atoi(s); err == nil {
			return strconv.Itoa(n)
		}
	}
	return id
}

const (
	shopA   = tienToPV + "00000000a001"
	shopB   = tienToPV + "00000000a002"
	shopNil = "00000000-0000-0000-0000-000000000000" // UUID nil: IsUUIDAll nhận
	catA    = tienToPV + "00000000c001"
	catB    = tienToPV + "00000000c002"
	catMax  = "ffffffff-ffff-ffff-ffff-ffffffffffff" // UUID max: IsUUIDAll nhận

	// Mốc created_at (TIMESTAMP(3)); t3 có nhiều dòng trùng.
	t0 = "2026-09-20 10:00:00"
	t1 = "2026-09-20 10:00:01.5"
	t2 = "2026-09-20 10:00:02.25"
	t3 = "2026-09-20 10:00:03"
	t4 = "2026-09-20 10:00:04.999"
)

// dongPV là một dòng catalog.product_view của dữ liệu listing; chuỗi rỗng ⇒
// NULL.
type dongPV struct {
	n               int
	shop, cat       string
	status, deleted int
	gia, diem       string // min_price, avg_rating
	soDanhGia       int    // review_count
	flash           bool
	luc             string // created_at
}

// dsDong: giá NULL, rating NULL, trùng created_at, trùng avg_rating khác
// review_count, trùng mọi khoá sort trừ id, dòng bị lọc (status 0/2, deleted
// 1/2), dòng flash sale, category NULL, UUID nil/max, giá lớn nhất của
// numeric(19,4).
var dsDong = []dongPV{
	// shopA/catA/flash: mọi filter của bộ giá trị 1 (100 ≤ giá ≤ 250.5).
	{11, shopA, catA, 1, 0, "100", "", 0, true, t3},
	{12, shopA, catA, 1, 0, "100", "", 0, true, t3}, // trùng giá và created_at với 11
	{13, shopA, catA, 1, 0, "250.5", "4.50", 2, true, t2},
	{14, shopA, catA, 1, 0, "180", "4.50", 5, true, t3}, // trùng avg_rating với 13, khác review_count
	{15, shopA, catA, 1, 0, "180", "4.50", 5, true, t1}, // trùng (avg_rating, review_count, giá) với 14
	{16, shopA, catA, 1, 0, "250.5", "", 3, true, t2},
	{17, shopA, catA, 0, 0, "150", "4.00", 1, true, t3}, // ẩn
	{18, shopA, catA, 1, 1, "150", "4.00", 1, true, t3}, // xoá mềm
	{19, shopA, catA, 1, 0, "", "3.00", 1, true, t2},    // giá NULL
	// shopA khác.
	{21, shopA, catA, 1, 0, "99.99", "", 0, false, t4},
	{22, shopA, catB, 1, 0, "", "4.50", 2, false, t3},
	{23, shopA, "", 1, 0, "300", "2.00", 7, false, t2}, // category NULL
	{24, shopA, catB, 2, 2, "", "", 0, false, t1},      // bị lọc
	{25, shopA, catA, 1, 0, "120", "", 0, false, t3},
	// shopB/catB không flash: bộ giá trị 3.
	{31, shopB, catB, 1, 0, "0.0001", "1.00", 1, false, t0},
	{32, shopB, catB, 1, 0, "999999999999999.9999", "", 0, false, t0},
	{33, shopB, catB, 1, 0, "500", "3.68", 62, false, t1},
	{34, shopB, catB, 1, 0, "500", "3.68", 62, false, t1}, // trùng mọi khoá sort trừ id với 33
	{35, shopB, catB, 1, 0, "", "3.68", 10, false, t2},
	{36, shopB, catB, 0, 0, "500", "", 0, false, t2}, // ẩn
	{37, shopB, catA, 1, 0, "200", "", 10, true, t0},
	// UUID nil/max: bộ giá trị 2.
	{41, shopNil, catMax, 1, 0, "150", "5.00", 1, false, t1},
	{42, shopNil, catMax, 1, 0, "", "", 0, false, t1},
	{43, shopB, catMax, 1, 0, "150", "3.68", 62, true, t4},
	{44, shopNil, catMax, 1, 1, "150", "5.00", 1, false, t4}, // xoá mềm
}

var cacSapXep = []SapXep{SapXepRecent, SapXepPopular, SapXepPriceAsc, SapXepPriceDesc}

func rongLaNull(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// dbTrang: database trắng và pool của production trên nó.
func dbTrang(t *testing.T) (*pgxpool.Pool, *testdb.DB) {
	t.Helper()
	db := testdb.TaoDatabaseCoSchema(t)
	pool, err := pg.New(context.Background(), &config.Config{DatabaseURL: db.URL})
	if err != nil {
		t.Fatalf("pg.New(%s): %v", db.Ten, err)
	}
	// Đăng ký SAU cleanup DROP của testdb ⇒ chạy TRƯỚC nó: đóng pool rồi mới xoá DB.
	t.Cleanup(pool.Close)
	return pool, db
}

// categoryPathCua: category_path của dòng (closure, root → chính nó). Cây
// thử: catB là con của catA, nên lọc catA (Nest 475ac71, commit f238617) lấy
// cả dòng catB. Dòng 31 để mảng rỗng như dòng dựng trước khi có
// category_path: chỉ nhánh category_id của OR khớp nó.
func categoryPathCua(d dongPV) []string {
	switch {
	case d.n == 31:
		return []string{}
	case d.cat == catB:
		return []string{catA, catB}
	case d.cat == "":
		return []string{}
	}
	return []string{d.cat}
}

// dbDanhSach: database trắng + dsDong.
func dbDanhSach(t *testing.T) (*pgxpool.Pool, *testdb.DB) {
	t.Helper()
	pool, db := dbTrang(t)
	for _, d := range dsDong {
		if _, err := pool.Exec(context.Background(), `INSERT INTO catalog.product_view
			(id, name, status, deleted, shop_id, shop_name, category_id, min_price, avg_rating, review_count,
			 is_flash_sale, created_at, updated_at, category_path)
			VALUES ($1, $2, $3, $4, $5, 'Shop', $6, $7::numeric, $8::numeric, $9, $10, $11::timestamp, $11::timestamp,
			 $12::text[]::uuid[])`,
			idPV(d.n), "SP "+strconv.Itoa(d.n), d.status, d.deleted, d.shop, rongLaNull(d.cat), rongLaNull(d.gia),
			rongLaNull(d.diem), d.soDanhGia, d.flash, d.luc, categoryPathCua(d)); err != nil {
			t.Fatalf("chèn dòng %d: %v", d.n, err)
		}
	}
	return pool, db
}

// ketQua là dãy mã id theo thứ tự trả về (nil khi rỗng), hoặc SQLSTATE khi
// câu lỗi.
type ketQua struct {
	ids []string
	ma  string
}

func (k ketQua) String() string {
	if k.ma != "" {
		return "lỗi " + k.ma
	}
	return "[" + strings.Join(k.ids, " ") + "]"
}

func maLoi(t *testing.T, err error) string {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		t.Fatalf("lỗi không phải của Postgres: %v", err)
	}
	return pgErr.Code
}

func maCua(ids []string) []string {
	var ra []string
	for _, id := range ids {
		ra = append(ra, maPV(id))
	}
	return ra
}

// boGiaTri: giá trị test thay cho giá trị của probe trong một mục.
type boGiaTri struct {
	cat, shop      string
	flash          bool
	min, max       float64
	minChu, maxChu string // chuỗi mà new Prisma.Decimal gửi cho cùng số
}

var cacBoGiaTri = []boGiaTri{
	{catA, shopA, true, 100, 250.5, "100", "250.5"},
	// UUID HOA/nil qua IsUUIDAll; Infinity (minPrice ⇒ không dòng nào).
	{strings.ToUpper(catMax), shopNil, false, math.Inf(1), math.Inf(1), "Infinity", "Infinity"},
	{catB, shopB, false, 1e-7, 1e21, "0.0000001", "1000000000000000000000"},
}

var (
	giaProbeMin = jsquery.ToNumber(probeMin)
	giaProbeMax = jsquery.ToNumber(probeMax)
)

// coLocThay: mục có filter mang giá trị của probe (thay được bằng boGiaTri).
func coLocThay(b BoLocDanhSach) bool {
	return (b.CategoryID != nil && *b.CategoryID == probeCat) || (b.ShopID != nil && *b.ShopID == probeShop) ||
		b.IsFlashSale != nil || (b.MinPrice != nil && *b.MinPrice == giaProbeMin) ||
		(b.MaxPrice != nil && *b.MaxPrice == giaProbeMax)
}

// thayCursor đổi id cursor của probe (thường, HOA, {uuid}) sang cid ở cùng
// dạng; giá trị khác ("abc", "") giữ nguyên và trả false.
func thayCursor(v, cid string) (string, bool) {
	switch v {
	case probeCID:
		return cid, true
	case strings.ToUpper(probeCID):
		return strings.ToUpper(cid), true
	case "{" + probeCID + "}":
		return "{" + cid + "}", true
	}
	return v, false
}

// thayThamSo: tham số node-pg của mục b với giá trị của ca đang chạy.
func thayThamSo(b bienThePrisma, gt boGiaTri, cid string, take int) []any {
	args := make([]any, len(b.params))
	for i, v := range b.params {
		switch x := v.(type) {
		case []string: // category_path @> [categoryId] (Nest 475ac71)
			if len(x) == 1 && x[0] == probeCat {
				v = []string{gt.cat}
			}
		case bool:
			v = gt.flash
		case string:
			if c, ok := thayCursor(x, cid); ok {
				v = c
				break
			}
			switch x {
			case probeCat:
				v = gt.cat
			case probeShop:
				v = gt.shop
			case probeMin:
				v = gt.minChu
			case probeMax:
				v = gt.maxChu
			case strconv.Itoa(b.boLoc.Take):
				v = strconv.Itoa(take)
			}
		}
		args[i] = v
	}
	return args
}

// thayBoLoc: bộ lọc phía Go của mục với giá trị của ca đang chạy.
func thayBoLoc(b BoLocDanhSach, gt boGiaTri, cid string, take int) BoLocDanhSach {
	if b.CategoryID != nil && *b.CategoryID == probeCat {
		b.CategoryID = &gt.cat
	}
	if b.ShopID != nil && *b.ShopID == probeShop {
		b.ShopID = &gt.shop
	}
	if b.IsFlashSale != nil {
		b.IsFlashSale = &gt.flash
	}
	if b.MinPrice != nil && *b.MinPrice == giaProbeMin {
		b.MinPrice = &gt.min
	}
	if b.MaxPrice != nil && *b.MaxPrice == giaProbeMax {
		b.MaxPrice = &gt.max
	}
	if b.CursorID != nil {
		c, _ := thayCursor(*b.CursorID, cid)
		b.CursorID = &c
	}
	b.Take = take
	return b
}

// mucPrisma: mục của prisma_test.go theo tên.
func mucPrisma(t *testing.T, ten string) bienThePrisma {
	t.Helper()
	for _, b := range cacBienThePrisma {
		if b.ten == ten {
			return b
		}
	}
	t.Fatalf("prisma_test.go không có mục %q", ten)
	return bienThePrisma{}
}

// chayPrisma chạy câu Prisma nguyên văn của mục b với tham số args, rồi ở
// nhánh cắt trong bộ nhớ làm tiếp đúng phép của Prisma trên loc (id cursor so
// chuỗi `===`, take).
func chayPrisma(t *testing.T, pool *pgxpool.Pool, b bienThePrisma, args []any, loc BoLocDanhSach) ketQua {
	t.Helper()
	var ids []string
	rows, err := pool.Query(context.Background(), b.sql, args...)
	if err == nil {
		for rows.Next() {
			vals, err := rows.Values()
			if err != nil {
				t.Fatalf("đọc dòng: %v", err)
			}
			id, ok := vals[0].(uuid.UUID)
			if !ok {
				t.Fatalf("cột id kiểu %T", vals[0])
			}
			ids = append(ids, id.String())
		}
		rows.Close()
		err = rows.Err()
	}
	if err != nil {
		return ketQua{ma: maLoi(t, err)}
	}
	if laCatBoNho(loc) {
		i := slices.Index(ids, *loc.CursorID)
		if i < 0 {
			return ketQua{}
		}
		ids = ids[i+1 : min(i+1+loc.Take, len(ids))]
	}
	return ketQua{ids: maCua(ids)}
}

// chayGo chạy FindAllCursor với loc.
func chayGo(t *testing.T, r *Reader, loc BoLocDanhSach) ketQua {
	t.Helper()
	vs, err := r.FindAllCursor(context.Background(), loc)
	if err != nil {
		return ketQua{ma: maLoi(t, err)}
	}
	if vs == nil {
		t.Fatalf("FindAllCursor trả slice nil, muốn slice rỗng khi không có dòng")
	}
	var ids []string
	for _, v := range vs {
		ids = append(ids, v.ID.String())
	}
	return ketQua{ids: maCua(ids)}
}

// Cả 51 mục của p-products-sql.mjs trên dsDong: dãy id của Go trùng câu Prisma
// nguyên văn (cộng phép cắt trong bộ nhớ), hoặc cùng SQLSTATE. Mục có filter
// chạy với ba bộ giá trị (UUID thường/HOA/nil; flash true/false; giá 1e-7,
// 100, 250.5, 1e21, Infinity); mục có cursor chạy với MỌI dòng làm cursor —
// dòng hiện, dòng bị lọc (status 0/2, deleted 1/2), giá NULL, rating NULL, dòng
// cuối của từng sort — cộng một id không tồn tại, ở đúng dạng của mục
// (thường, HOA, {uuid}); mọi mục chạy với take của mục, 2 và 4. Mục "abc" và
// chuỗi rỗng ra 22P02 ở cả hai phía.
func TestFindAllCursor_KhopPrismaNguyenVan_51BienThe(t *testing.T) {
	pool, _ := dbDanhSach(t)
	r := NewReader(pool)
	cursors := []string{idPV(9999)}
	for _, d := range dsDong {
		cursors = append(cursors, idPV(d.n))
	}

	var soCa, soCoDong, soLoi, soCatBoNhoCoDong int
	for _, b := range cacBienThePrisma {
		gts := cacBoGiaTri[:1]
		if coLocThay(b.boLoc) {
			gts = cacBoGiaTri
		}
		cids := []string{probeCID} // mục không cursor, hay cursor cố định ("abc", "")
		if b.boLoc.CursorID != nil {
			if _, ok := thayCursor(*b.boLoc.CursorID, ""); ok {
				cids = cursors
			}
		}
		takes := []int{b.boLoc.Take}
		for _, k := range []int{2, 4} {
			if !slices.Contains(takes, k) {
				takes = append(takes, k)
			}
		}
		for i, gt := range gts {
			for _, cid := range cids {
				for _, take := range takes {
					loc := thayBoLoc(b.boLoc, gt, cid, take)
					p := chayPrisma(t, pool, b, thayThamSo(b, gt, cid, take), loc)
					g := chayGo(t, r, loc)
					soCa++
					if len(g.ids) > 0 {
						soCoDong++
						if laCatBoNho(loc) {
							soCatBoNhoCoDong++
						}
					}
					if g.ma != "" {
						soLoi++
					}
					if !slices.Equal(p.ids, g.ids) || p.ma != g.ma {
						t.Errorf("%s, bộ giá trị %d, cursor %s, take %d:\n Go     %v\n Prisma %v",
							b.ten, i+1, maPV(cid), take, g, p)
					}
				}
			}
		}
	}
	t.Logf("%d ca, %d ca Go có dòng (%d ở nhánh CTE), %d ca lỗi Postgres", soCa, soCoDong, soCatBoNhoCoDong, soLoi)
	if soCa != 3172 || soCoDong != 1349 || soCatBoNhoCoDong != 686 || soLoi != 12 {
		t.Errorf("phủ khác lần chạy mốc: %d ca, %d có dòng, %d có dòng ở nhánh CTE, %d lỗi", soCa, soCoDong,
			soCatBoNhoCoDong, soLoi)
	}
}

// Cursor do sort A phát (id của item cuối trang 1, limit 3) dùng cho sort B:
// Nest chỉ lấy id làm mỏ neo (createdAt bị bỏ qua), nên trang sau là các dòng
// đứng sau dòng đó theo thứ tự của B. Go khớp câu Prisma nguyên văn ở cả 16
// cặp (A, B).
func TestFindAllCursor_CursorCuaSortKhac_KhopPrisma(t *testing.T) {
	pool, _ := dbDanhSach(t)
	r := NewReader(pool)
	soCheoCoDong := 0
	for _, a := range cacSapXep {
		trang1, err := r.FindAllCursor(context.Background(), BoLocDanhSach{SapXep: a, Take: 4})
		if err != nil || len(trang1) != 4 {
			t.Fatalf("trang 1 của %s: %d dòng, err %v", a, len(trang1), err)
		}
		neo := trang1[2].ID.String()
		for _, b := range cacSapXep {
			mau := mucPrisma(t, "sort="+string(b)+", co cursor")
			loc := BoLocDanhSach{SapXep: b, CursorID: &neo, Take: 4}
			p := chayPrisma(t, pool, mau, thayThamSo(mau, cacBoGiaTri[0], neo, 4), loc)
			g := chayGo(t, r, loc)
			if !slices.Equal(p.ids, g.ids) || p.ma != g.ma {
				t.Errorf("cursor %s của %s dùng cho %s:\n Go     %v\n Prisma %v", maPV(neo), a, b, g, p)
			}
			if a != b && len(g.ids) > 0 {
				soCheoCoDong++
			}
		}
	}
	if soCheoCoDong < 10 {
		t.Errorf("chỉ %d/12 cặp sort khác nhau có dòng — dữ liệu không phủ ca mỏ neo", soCheoCoDong)
	}
}

// Dòng cursor bị lọc hay bị xoá SAU khi cursor được phát (consumer đổi view
// giữa hai trang): recent vẫn lấy dòng đó làm mốc và OFFSET 1 nuốt đúng MỘT
// dòng hợp lệ (trang sau bắt đầu từ dòng thứ hai của trang cũ); popular/price_*
// không còn thấy dòng cursor trong danh sách ⇒ []; dòng bị xoá hẳn ⇒ mốc NULL
// ⇒ [] ở mọi sort. Mọi ca khớp câu Prisma nguyên văn (KS1c mảng listing §4, E2).
func TestFindAllCursor_DongCursorBiLocHayXoaSauKhiPhat(t *testing.T) {
	pool, _ := dbDanhSach(t)
	r := NewReader(pool)
	ctx := context.Background()
	for _, sx := range cacSapXep {
		t.Run(string(sx), func(t *testing.T) {
			trang1, err := r.FindAllCursor(ctx, BoLocDanhSach{SapXep: sx, Take: 4})
			if err != nil || len(trang1) != 4 {
				t.Fatalf("trang 1: %d dòng, err %v", len(trang1), err)
			}
			neo := trang1[2].ID.String()
			loc := BoLocDanhSach{SapXep: sx, CursorID: &neo, Take: 4}
			truoc := chayGo(t, r, loc)
			if len(truoc.ids) < 2 {
				t.Fatalf("trang 2 trước khi đổi: %v, muốn ≥ 2 dòng", truoc)
			}
			mau := mucPrisma(t, "sort="+string(sx)+", co cursor")
			for _, doi := range []struct{ ten, lam, hoan string }{
				{"bị ẩn", "UPDATE catalog.product_view SET status = 0 WHERE id = $1",
					"UPDATE catalog.product_view SET status = 1 WHERE id = $1"},
				{"bị xoá mềm", "UPDATE catalog.product_view SET deleted = 1 WHERE id = $1",
					"UPDATE catalog.product_view SET deleted = 0 WHERE id = $1"},
				{"bị xoá hẳn", "DELETE FROM catalog.product_view WHERE id = $1", ""},
			} {
				if _, err := pool.Exec(ctx, doi.lam, neo); err != nil {
					t.Fatal(err)
				}
				g := chayGo(t, r, loc)
				p := chayPrisma(t, pool, mau, thayThamSo(mau, cacBoGiaTri[0], neo, 4), loc)
				if !slices.Equal(p.ids, g.ids) || p.ma != g.ma {
					t.Errorf("%s:\n Go     %v\n Prisma %v", doi.ten, g, p)
				}
				switch {
				case sx == SapXepRecent && doi.hoan != "":
					if len(g.ids) == 0 || g.ids[0] != truoc.ids[1] {
						t.Errorf("%s: trang sau %v, muốn bắt đầu từ %s (nuốt %s)", doi.ten, g, truoc.ids[1], truoc.ids[0])
					}
				case len(g.ids) != 0:
					t.Errorf("%s: trang sau %v, muốn []", doi.ten, g)
				}
				if doi.hoan != "" {
					if _, err := pool.Exec(ctx, doi.hoan, neo); err != nil {
						t.Fatal(err)
					}
				}
			}
		})
	}
}

// minPrice/maxPrice rất lớn — 1e21, 1e400 (Number() ⇒ Infinity), Infinity —
// đi dạng text mà numeric của Postgres nhận: minPrice ⇒ không dòng nào,
// maxPrice ⇒ mọi dòng hiện có giá (giá NULL bị loại), ở cả bốn sort, trang 1
// lẫn có cursor (nhánh CTE). Năm mục giá biên của probe khớp câu Prisma
// nguyên văn.
func TestFindAllCursor_GiaRatLon(t *testing.T) {
	pool, _ := dbDanhSach(t)
	r := NewReader(pool)
	var coGia []string
	for _, d := range dsDong {
		if d.status == 1 && d.deleted == 0 && d.gia != "" {
			coGia = append(coGia, strconv.Itoa(d.n))
		}
	}
	for _, sx := range cacSapXep {
		for _, src := range []string{"1e21", "1e400", "Infinity"} {
			f := jsquery.ToNumber(src)
			if g := chayGo(t, r, BoLocDanhSach{SapXep: sx, MinPrice: &f, Take: 100}); len(g.ids) != 0 || g.ma != "" {
				t.Errorf("%s, minPrice=%s: %v, muốn []", sx, src, g)
			}
			g := chayGo(t, r, BoLocDanhSach{SapXep: sx, MaxPrice: &f, Take: 100})
			ids := slices.Clone(g.ids)
			slices.SortFunc(ids, func(a, b string) int { x, _ := strconv.Atoi(a); y, _ := strconv.Atoi(b); return x - y })
			if !slices.Equal(ids, coGia) {
				t.Errorf("%s, maxPrice=%s: %v, muốn đúng các dòng có giá %v", sx, src, g, coGia)
			}
			if len(g.ids) > 1 {
				neo := idPV(mustAtoi(t, g.ids[0]))
				sau := chayGo(t, r, BoLocDanhSach{SapXep: sx, MaxPrice: &f, CursorID: &neo, Take: 100})
				if !slices.Equal(sau.ids, g.ids[1:]) {
					t.Errorf("%s, maxPrice=%s, cursor %s: %v, muốn %v", sx, src, g.ids[0], sau, g.ids[1:])
				}
			}
		}
	}
	for _, ten := range []string{`minPrice="1e21"`, `minPrice="1e400"`, `minPrice="Infinity"`,
		`maxPrice="Infinity"`, `maxPrice="1e21"`} {
		b := mucPrisma(t, ten)
		loc := thayBoLoc(b.boLoc, cacBoGiaTri[0], "", 100)
		p := chayPrisma(t, pool, b, thayThamSo(b, cacBoGiaTri[0], "", 100), loc)
		g := chayGo(t, r, loc)
		if !slices.Equal(p.ids, g.ids) || p.ma != g.ma {
			t.Errorf("%s:\n Go     %v\n Prisma %v", ten, g, p)
		}
		if muon := len(coGia) * boolInt(strings.HasPrefix(ten, "max")); len(g.ids) != muon {
			t.Errorf("%s: %d dòng, muốn %d", ten, len(g.ids), muon)
		}
	}
}

func mustAtoi(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// categoryId/shopId đã qua IsUUIDAll — viết HOA, UUID nil, UUID max — so như
// uuid phía Postgres (`?::text::uuid`), như Prisma bind chuỗi cho cột uuid:
// chữ HOA khớp dòng lưu chữ thường, nil/max là UUID bình thường. Mỗi ca khớp
// câu Prisma nguyên văn (mục "categoryId, …" / "shopId, …" của probe).
func TestFindAllCursor_UUIDHoaNilMax(t *testing.T) {
	pool, _ := dbDanhSach(t)
	r := NewReader(pool)
	// catA gồm cả cây con catB qua category_path (Nest 475ac71): thêm 22, 32–35
	// (31 có category_path rỗng nên không vào; 24, 36 bị lọc).
	catAHien := []string{"11", "12", "13", "14", "15", "16", "19", "21", "22", "25", "32", "33", "34", "35", "37"}
	for _, ca := range []struct {
		ten      string
		cat      bool // true: categoryId; false: shopId
		giaTri   string
		muonTang []string
	}{
		{"categoryId max", true, catMax, []string{"41", "42", "43"}},
		{"categoryId max HOA", true, strings.ToUpper(catMax), []string{"41", "42", "43"}},
		{"categoryId nil", true, shopNil, nil},
		{"categoryId HOA", true, strings.ToUpper(catA), catAHien},
		{"shopId nil", false, shopNil, []string{"41", "42"}},
		{"shopId max", false, catMax, nil},
		{"shopId HOA", false, strings.ToUpper(shopB), []string{"31", "32", "33", "34", "35", "37", "43"}},
	} {
		for _, sx := range cacSapXep {
			loc := BoLocDanhSach{SapXep: sx, Take: 100}
			ten := "shopId, sort=popular, trang 1"
			gt := cacBoGiaTri[0]
			if ca.cat {
				loc.CategoryID, ten, gt.cat = &ca.giaTri, "categoryId, sort=recent, trang 1", ca.giaTri
			} else {
				loc.ShopID, gt.shop = &ca.giaTri, ca.giaTri
			}
			g := chayGo(t, r, loc)
			ids := slices.Clone(g.ids)
			slices.Sort(ids)
			if !slices.Equal(ids, ca.muonTang) {
				t.Errorf("%s, %s: %v, muốn các dòng %v", ca.ten, sx, g, ca.muonTang)
			}
			if b := mucPrisma(t, ten); b.boLoc.SapXep == sx {
				p := chayPrisma(t, pool, b, thayThamSo(b, gt, "", 100), loc)
				if !slices.Equal(p.ids, g.ids) || p.ma != g.ma {
					t.Errorf("%s, %s:\n Go     %v\n Prisma %v", ca.ten, sx, g, p)
				}
			}
		}
	}
}

// Id cursor ở dạng Postgres nhận mà không phải chuỗi chữ thường — HOA, {uuid},
// 32 hex liền: recent (keyset trong DB) chạy như id chữ thường; popular/
// price_* so chuỗi như `===` của findIndex ⇒ [] (KS1c mảng listing §4, E3).
func TestFindAllCursor_CursorHoaNgoacLien(t *testing.T) {
	pool, _ := dbDanhSach(t)
	r := NewReader(pool)
	id := idPV(13)
	for _, sx := range cacSapXep {
		thuong := chayGo(t, r, BoLocDanhSach{SapXep: sx, CursorID: &id, Take: 4})
		if len(thuong.ids) == 0 {
			t.Fatalf("%s: cursor chữ thường ra [], dữ liệu không phủ ca này", sx)
		}
		for _, dang := range []string{strings.ToUpper(id), "{" + id + "}", strings.ReplaceAll(id, "-", "")} {
			g := chayGo(t, r, BoLocDanhSach{SapXep: sx, CursorID: &dang, Take: 4})
			muon := thuong
			if sx != SapXepRecent {
				muon = ketQua{}
			}
			if !slices.Equal(g.ids, muon.ids) || g.ma != "" {
				t.Errorf("%s, cursor %q: %v, muốn %v", sx, dang, g, muon)
			}
		}
	}
}

// Id cursor mà uuid_in từ chối ("abc", chuỗi rỗng) ⇒ 22P02, có NUL ⇒ 22021, ở
// cả bốn sort (nhánh CTE cũng parse id trong khối cursor của Prisma); lỗi đi
// lên nguyên để thành 500 `Internal server error` như Prisma.
func TestFindAllCursor_IDCursorHong_LoiPostgres(t *testing.T) {
	pool, _ := dbDanhSach(t)
	r := NewReader(pool)
	for _, sx := range cacSapXep {
		for _, ca := range []struct{ id, ma string }{{"abc", "22P02"}, {"", "22P02"}, {idPV(11) + "\x00", "22021"}} {
			_, err := r.FindAllCursor(context.Background(), BoLocDanhSach{SapXep: sx, CursorID: &ca.id, Take: 21})
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != ca.ma {
				t.Errorf("%s, cursor %q: err = %v, muốn SQLSTATE %s", sx, ca.id, err, ca.ma)
				continue
			}
			if status, msg := httpx.StatusFor(err); status != http.StatusInternalServerError || msg != "Internal server error" {
				t.Errorf("%s, cursor %q: StatusFor = %d %q, muốn 500", sx, ca.id, status, msg)
			}
		}
	}
}

// View của FindAllCursor trùng từng field View của ByID cho cùng id (cùng 25
// cột, cùng thứ tự Scan, cùng codec), ở mọi sort và cả nhánh CTE — kể cả dòng
// đủ mọi cột của chenHaiView (numeric giữ scale, jsonb thô, uuid[] đúng thứ
// tự) và dòng nhiều cột NULL.
func TestFindAllCursor_ViewTrungByID(t *testing.T) {
	pool, _ := dbDanhSach(t)
	chenHaiView(t, pool)
	r := NewReader(pool)
	ctx := context.Background()
	for _, sx := range cacSapXep {
		trang1, err := r.FindAllCursor(ctx, BoLocDanhSach{SapXep: sx, Take: 100})
		if err != nil {
			t.Fatal(err)
		}
		neo := trang1[0].ID.String()
		sau, err := r.FindAllCursor(ctx, BoLocDanhSach{SapXep: sx, CursorID: &neo, Take: 100})
		if err != nil {
			t.Fatal(err)
		}
		if len(trang1) != 21 || len(sau) != 20 {
			t.Fatalf("%s: %d dòng trang 1, %d dòng sau cursor; muốn 21 và 20", sx, len(trang1), len(sau))
		}
		coDu := false
		for _, v := range append(trang1, sau...) {
			w, found, err := r.ByID(ctx, v.ID.String())
			if err != nil || !found {
				t.Fatalf("ByID(%s): found=%v err=%v", v.ID, found, err)
			}
			if !reflect.DeepEqual(v, w) {
				t.Errorf("%s: id %s\n FindAllCursor %+v\n ByID          %+v", sx, v.ID, v, w)
			}
			coDu = coDu || v.ID.String() == idDu
		}
		if !coDu {
			t.Errorf("%s: không thấy dòng đủ cột %s", sx, idDu)
		}
	}
}

// dbLon: database trắng + 20 000 dòng hiện (1 dòng flash sale mỗi 1 000, giá
// NULL mỗi 97, rating 4.5 mỗi 7, created_at 10 giá trị), rồi ANALYZE — đủ lớn
// để planner chọn index như trên dev (50 008 dòng).
func dbLon(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, _ := dbTrang(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO catalog.product_view (id, name, status, deleted, shop_id, shop_name,
		min_price, avg_rating, review_count, is_flash_sale, created_at, updated_at)
		SELECT ('5b1e0000-0000-7000-8000-' || lpad(i::text, 12, '0'))::uuid, 'SP ' || i, 1, 0, $1::uuid, 'Shop',
			CASE WHEN i % 97 = 0 THEN NULL ELSE i % 5000 END, CASE WHEN i % 7 = 0 THEN 4.5 END, i % 13,
			i % 1000 = 0, timestamp '2026-09-20 10:00:00' + (i % 10) * interval '1 second',
			timestamp '2026-09-20 10:00:00'
		FROM generate_series(1, 20000) i`, shopA); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "ANALYZE catalog.product_view"); err != nil {
		t.Fatal(err)
	}
	return pool
}

// idLonFlash: dòng flash sale của dbLon (i = 1000).
const idLonFlash = "5b1e0000-0000-7000-8000-000000001000"

// nutKeHoach là một nút của EXPLAIN (FORMAT JSON).
type nutKeHoach struct {
	Loai       string       `json:"Node Type"`
	Index      string       `json:"Index Name"`
	Bang       string       `json:"Relation Name"`
	CTE        string       `json:"CTE Name"`
	QuanHe     string       `json:"Parent Relationship"`
	TenSubplan string       `json:"Subplan Name"`
	Con        []nutKeHoach `json:"Plans"`
}

// duyet gọi f trên n và mọi nút con; f trả false thì không đi xuống con.
func (n nutKeHoach) duyet(f func(nutKeHoach) bool) {
	if !f(n) {
		return
	}
	for _, c := range n.Con {
		c.duyet(f)
	}
}

func docKeHoach(t *testing.T, raw []byte) nutKeHoach {
	t.Helper()
	var ds []struct {
		Plan nutKeHoach `json:"Plan"`
	}
	if err := json.Unmarshal(raw, &ds); err != nil || len(ds) != 1 {
		t.Fatalf("đọc EXPLAIN: %v (%d kế hoạch)", err, len(ds))
	}
	return ds[0].Plan
}

// keHoach: EXPLAIN (FORMAT JSON) của câu sql với tham số args qua pool của
// pg.New — unnamed statement nên là custom plan, đường thật của app.
func keHoach(t *testing.T, pool *pgxpool.Pool, sql string, args []any) nutKeHoach {
	t.Helper()
	var raw []byte
	if err := pool.QueryRow(context.Background(), "EXPLAIN (FORMAT JSON) "+sql, args...).Scan(&raw); err != nil {
		t.Fatalf("EXPLAIN: %v", err)
	}
	return docKeHoach(t, raw)
}

// keHoachGeneric: EXPLAIN (GENERIC_PLAN, FORMAT JSON) (Postgres 16) — kế hoạch
// không biết giá trị tham số, như khi câu chạy bằng named statement sau 5 lần
// (plan_cache_mode auto) hay force_generic_plan.
func keHoachGeneric(t *testing.T, pool *pgxpool.Pool, sql string) nutKeHoach {
	t.Helper()
	c, err := pool.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Release()
	res, err := c.Conn().PgConn().Exec(context.Background(), "EXPLAIN (GENERIC_PLAN, FORMAT JSON) "+sql).ReadAll()
	if err != nil || len(res) != 1 || len(res[0].Rows) != 1 {
		t.Fatalf("EXPLAIN (GENERIC_PLAN): %v", err)
	}
	return docKeHoach(t, res[0].Rows[0][0])
}

func dungIndex(goc nutKeHoach, ten string) bool {
	co := false
	goc.duyet(func(n nutKeHoach) bool {
		co = co || n.Index == ten
		return true
	})
	return co
}

// Nhánh CTE (popular/price_* có cursor) trên 20 000 dòng: kế hoạch của CHÍNH
// câu ToSql() của Go có CTE o vật chất hoá (nút "CTE o", đọc lại bằng CTE
// Scan), hai subquery vô hướng trên o là InitPlan (chạy một lần) chứ không
// phải SubPlan tương quan chạy lại mỗi dòng, và ngoài CTE không nút nào quét
// tuần tự product_view — 25 cột chỉ đọc cho ≤ take dòng qua khoá chính. Biến
// thể không MATERIALIZED từng chạy quá 3 phút (KS1c, spec §12.B).
func TestFindAllCursor_Explain_CTEVatChatHoaVaSubqueryVoHuong(t *testing.T) {
	pool := dbLon(t)
	for _, sx := range []SapXep{SapXepPopular, SapXepPriceAsc, SapXepPriceDesc} {
		for _, flash := range []*bool{nil, ptr(true)} {
			sql, args := cauGoCua(t, BoLocDanhSach{SapXep: sx, IsFlashSale: flash, CursorID: ptr(idLonFlash), Take: 21})
			goc := keHoach(t, pool, sql, args)
			var soCTE, soInitPlanTrenO, soSubPlan, soQuetNgoai, soPkeyNgoai int
			var trongCTE nutKeHoach
			goc.duyet(func(n nutKeHoach) bool {
				switch {
				case n.TenSubplan == "CTE o":
					soCTE++
					trongCTE = n
					return false
				case n.QuanHe == "SubPlan":
					soSubPlan++
				case n.QuanHe == "InitPlan" && n.Loai == "CTE Scan" && n.CTE == "o":
					soInitPlanTrenO++
				case n.Loai == "Seq Scan" && n.Bang == "product_view":
					soQuetNgoai++
				case n.Index == "product_view_pkey":
					soPkeyNgoai++
				}
				return true
			})
			trongCTE.duyet(func(n nutKeHoach) bool {
				if n.QuanHe == "SubPlan" {
					soSubPlan++
				}
				return true
			})
			ten := fmt.Sprintf("%s, flash %v", sx, flash != nil)
			if soCTE != 1 || soInitPlanTrenO != 2 || soSubPlan != 0 || soQuetNgoai != 0 || soPkeyNgoai != 1 {
				t.Errorf("%s: CTE o %d, InitPlan trên o %d, SubPlan %d, Seq Scan product_view ngoài CTE %d, "+
					"product_view_pkey ngoài CTE %d; muốn 1, 2, 0, 0, 1", ten, soCTE, soInitPlanTrenO, soSubPlan,
					soQuetNgoai, soPkeyNgoai)
			}
			if flash != nil && !dungIndex(trongCTE, "idx_pv_flash") {
				t.Errorf("%s: CTE o không dùng idx_pv_flash", ten)
			}
		}
	}
}

// is_flash_sale là literal: partial index idx_pv_flash (WHERE is_flash_sale =
// true) được dùng ở mọi sort, trang 1 lẫn có cursor (cả trong CTE), dưới
// custom plan (đường thật: CacheDescribe ⇒ unnamed statement) VÀ generic plan.
// Đối chứng: câu Prisma nguyên văn (is_flash_sale bind) dùng được idx_pv_flash
// dưới custom plan nhưng không dưới generic plan — Go chuyển sang bind thì
// test này đỏ.
func TestFindAllCursor_Explain_FlashDungIdxPvFlash(t *testing.T) {
	pool := dbLon(t)
	for _, sx := range cacSapXep {
		for _, cursor := range []*string{nil, ptr(idLonFlash)} {
			sql, args := cauGoCua(t, BoLocDanhSach{SapXep: sx, IsFlashSale: ptr(true), CursorID: cursor, Take: 21})
			ten := fmt.Sprintf("%s, cursor %v", sx, cursor != nil)
			if !dungIndex(keHoach(t, pool, sql, args), "idx_pv_flash") {
				t.Errorf("%s: custom plan không dùng idx_pv_flash", ten)
			}
			if !dungIndex(keHoachGeneric(t, pool, sql), "idx_pv_flash") {
				t.Errorf("%s: generic plan không dùng idx_pv_flash", ten)
			}
		}
	}
	mau := mucPrisma(t, "isFlashSale=true, sort=price_asc, trang 1")
	if !dungIndex(keHoach(t, pool, mau.sql, mau.params), "idx_pv_flash") {
		t.Errorf("đối chứng: câu Prisma (bind true) dưới custom plan không dùng idx_pv_flash")
	}
	if dungIndex(keHoachGeneric(t, pool, mau.sql), "idx_pv_flash") {
		t.Errorf("đối chứng: câu Prisma (bind) dưới generic plan vẫn dùng idx_pv_flash — phép thử generic không phân biệt được literal với bind")
	}
}

// Hết hạn context giữa lúc Postgres đang chạy câu, ở nhánh câu phẳng lẫn nhánh
// CTE: pgx trả lỗi hết hạn ngay (⇒ 500) và gửi CancelRequest, nên backend thôi
// chờ, không treo tới khi xong câu (spec §12.2, S30; ID-015). Câu bị giữ bằng
// một khoá ACCESS EXCLUSIVE trên bảng từ connection khác.
func TestStore_HetHan_HuyTruyVanPhiaPostgres(t *testing.T) {
	pool, db := dbDanhSach(t)
	r := NewReader(pool)
	ctx := context.Background()
	if _, err := r.FindAllCursor(ctx, BoLocDanhSach{SapXep: SapXepRecent, Take: 21}); err != nil { // mở sẵn connection
		t.Fatal(err)
	}
	tx, err := db.Conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "LOCK TABLE catalog.product_view IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}

	for _, b := range []BoLocDanhSach{
		{SapXep: SapXepRecent, Take: 21},
		{SapXep: SapXepPopular, CursorID: ptr(idPV(13)), Take: 21},
	} {
		han, huy := context.WithTimeout(ctx, 300*time.Millisecond)
		batDau := time.Now()
		_, err = r.FindAllCursor(han, b)
		huy()
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("%s: err = %v, muốn context.DeadlineExceeded", b.SapXep, err)
		}
		if d := time.Since(batDau); d > 3*time.Second {
			t.Errorf("%s: trả lỗi sau %v, muốn ngay khi hết hạn 300ms", b.SapXep, d)
		}
		if status, _ := httpx.StatusFor(err); status != http.StatusInternalServerError {
			t.Errorf("%s: StatusFor = %d, muốn 500", b.SapXep, status)
		}
	}
	var cho int
	for i := 0; i < 50; i++ {
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&cho); err != nil {
			t.Fatal(err)
		}
		if cho == 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if cho != 0 {
		t.Errorf("sau 5 giây vẫn còn %d backend chờ khoá: câu không bị huỷ phía Postgres", cho)
	}
}
