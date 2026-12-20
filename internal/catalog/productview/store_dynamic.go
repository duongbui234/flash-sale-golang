package productview

// store_dynamic.go là file DUY NHẤT của module được import squirrel (luật
// L6-squirrel, ADR-004 §5 luật 6). Chữ SQL chỉ ghép từ hằng, pg.IdentQuote và
// hàm không export khai trong file này (văn phạm xuất xứ của L6-sql, spec SP1
// §12.2). Mọi giá trị (id filter, giá, id cursor, LIMIT, OFFSET) là tham số
// bind; riêng is_flash_sale là literal true/false (tập đóng, spec §12.B).
// Module là chủ catalog.product_view (db/ownership.yaml) nên không có comment
// cross-read. Mọi tên bảng viết đủ schema; tên không schema duy nhất là CTE o,
// khai trong hằng moCTE của chính file này (luật so-huu-dong).

import (
	"context"
	"fmt"
	"math"
	"strconv"

	sq "github.com/Masterminds/squirrel"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ddevtk/flash-sale-golang/internal/platform/pagination"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

const (
	schemaPV  = "catalog"
	tenBangPV = "product_view"
	// bangPV dạng "schema.bảng" cho pagination.KeysetPrisma.
	bangPV = schemaPV + "." + tenBangPV
)

// SapXep là giá trị đã qua IsEnum của query sort.
type SapXep string

const (
	SapXepRecent    SapXep = "recent"
	SapXepPopular   SapXep = "popular"
	SapXepPriceAsc  SapXep = "price_asc"
	SapXepPriceDesc SapXep = "price_desc"
)

// BoLocDanhSach là query đã qua jsquery của GET /products, ở dạng store dùng.
type BoLocDanhSach struct {
	CategoryID  *string // đã qua IsUUIDAll; nil = không lọc
	ShopID      *string
	IsFlashSale *bool    // Boolean() của JS; false vẫn LỌC
	MinPrice    *float64 // Number() của JS, > 0; +Inf được
	MaxPrice    *float64 // so với min_price (không phải max_price)
	SapXep      SapXep
	CursorID    *string // id của cursor đã Decode; nil = trang 1
	Take        int     // limit + 1
	// BaoGomAn: includeHidden của findAllCursor — bỏ điều kiện status = 1
	// (backfill/reindex của search lấy cả dòng ẩn). GET /products luôn false.
	BaoGomAn bool
}

// sortAllowlist: bốn orderBy của findAllCursor (product-view.repository.ts:
// 42-53; spec §12.B). Không NULLS: DESC xếp NULL đầu, ASC xếp NULL cuối. Mọi
// thứ tự kết thúc bằng id nên toàn phần (S31). Khoá lạ không bao giờ tới đây:
// schema query của route chỉ nhận bốn giá trị này.
var sortAllowlist = map[SapXep][]pagination.CotSapXep{
	SapXepRecent:    {{Cot: "created_at", Giam: true}, {Cot: "id", Giam: true}},
	SapXepPopular:   {{Cot: "avg_rating", Giam: true}, {Cot: "review_count", Giam: true}, {Cot: "id", Giam: true}},
	SapXepPriceAsc:  {{Cot: "min_price", Giam: false}, {Cot: "id", Giam: true}},
	SapXepPriceDesc: {{Cot: "min_price", Giam: true}, {Cot: "id", Giam: true}},
}

// coNull: cột sort nhận NULL (db/schema.sql: min_price numeric(19,4),
// avg_rating numeric(3,2)); created_at, review_count, id là NOT NULL.
func coNull(cot string) bool { return cot == "min_price" || cot == "avg_rating" }

// coCotNull: thứ tự có cột nhận NULL. Prisma phát cursor trên thứ tự đó bằng
// câu KHÔNG LIMIT rồi cắt trong bộ nhớ (KS1c mảng listing §2, C1).
func coCotNull(thuTu []pagination.CotSapXep) bool {
	for _, c := range thuTu {
		if coNull(c.Cot) {
			return true
		}
	}
	return false
}

// FindAllCursor port ProductViewRepository.findAllCursor
// (product-view.repository.ts:22-66) phần đọc DB, cùng kết quả mà Prisma trả
// cho findMany({where, orderBy, take: b.Take, cursor, skip: 1}):
//   - trang 1 (b.CursorID nil): tối đa b.Take dòng đầu;
//   - recent có cursor: keyset của Prisma, OFFSET 1 — dòng cursor bị WHERE
//     loại vẫn làm mốc và nuốt một dòng hợp lệ (KS-R8, port nguyên);
//   - popular/price_* có cursor: tối đa b.Take dòng ĐỨNG SAU dòng có
//     id::text == *b.CursorID (so chuỗi như `===` của findIndex) trong danh
//     sách mà câu Prisma trả; không thấy dòng đó ⇒ không dòng nào.
//
// Id cursor đi nguyên văn tới Postgres (::text::uuid): chuỗi mà uuid_in từ
// chối ⇒ 22P02, có NUL ⇒ 22021 — lỗi đi lên để thành 500 như Prisma. Hạn của
// ctx do handler đặt (pg.TimeoutTruyVanDong); hết hạn ⇒ pgx huỷ câu phía
// Postgres. Không có dòng ⇒ slice rỗng (không nil).
func (r *Reader) FindAllCursor(ctx context.Context, b BoLocDanhSach) ([]View, error) {
	thuTu, co := sortAllowlist[b.SapXep]
	if !co {
		return nil, fmt.Errorf("product view danh sách: sort %q ngoài sortAllowlist", b.SapXep)
	}
	sql, args, err := cauDanhSach(b, thuTu, cotView).ToSql()
	if err != nil {
		return nil, fmt.Errorf("product view danh sách: dựng SQL: %w", err)
	}
	rows, err := r.db.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("product view danh sách: %w", err)
	}
	defer rows.Close()
	ra := []View{}
	for rows.Next() {
		var v View
		if err := rows.Scan(&v.ID, &v.Name, &v.Status, &v.Deleted, &v.ShopID, &v.ShopName, &v.CategoryID,
			&v.MinPrice, &v.MaxPrice, &v.TotalStock, &v.SkuCount, &v.AvgRating, &v.ReviewCount,
			&v.IsFlashSale, &v.FlashSalePrice, &v.FlashSaleStock, &v.Slug, &v.Description, &v.ThumbnailURL,
			&v.SoldCount, &v.SkuAttributes, &v.CategoryPath, &v.CreatedAt, &v.UpdatedAt, &v.ViewedAt); err != nil {
			return nil, fmt.Errorf("product view danh sách: %w", err)
		}
		if v.CategoryPath == nil {
			v.CategoryPath = []uuid.UUID{}
		}
		ra = append(ra, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("product view danh sách: %w", err)
	}
	return ra, nil
}

// ChoIndexTheoID port findById (product-view.repository.ts:68-70) mà
// SearchSyncService.upsertProduct gọi, chỉ các cột của ViewChoIndex. id đi
// nguyên văn tới Postgres (::text::uuid) như Prisma: chữ HOA, {uuid}, 32 hex
// liền đều tìm được; chuỗi uuid_in từ chối ⇒ 22P02 đi lên. found=false khi
// không có dòng.
func (r *Reader) ChoIndexTheoID(ctx context.Context, id string) (v ViewChoIndex, found bool, err error) {
	sql, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).
		Select(cotChonIndex()...).
		From(pg.IdentQuote(schemaPV, tenBangPV)).
		Where(sq.Expr(cot("id")+" = ?::text::uuid", id)).
		Suffix("LIMIT ?", int64(1)).ToSql()
	if err != nil {
		return v, false, fmt.Errorf("product view cho index: dựng SQL: %w", err)
	}
	rows, err := r.db.Query(ctx, sql, args...)
	if err != nil {
		return v, false, fmt.Errorf("product view cho index: %w", err)
	}
	vs, err := quetChoIndex(rows)
	if err != nil || len(vs) == 0 {
		return v, false, err
	}
	return vs[0], true, nil
}

// FindAllCursorChoIndex là FindAllCursor (cùng câu, cùng tập dòng và thứ tự)
// chỉ chọn cột của ViewChoIndex: findAllCursor mà
// SearchBackfillService.reindexCategoryBatch gọi (BaoGomAn true).
func (r *Reader) FindAllCursorChoIndex(ctx context.Context, b BoLocDanhSach) ([]ViewChoIndex, error) {
	thuTu, co := sortAllowlist[b.SapXep]
	if !co {
		return nil, fmt.Errorf("product view cho index: sort %q ngoài sortAllowlist", b.SapXep)
	}
	sql, args, err := cauDanhSach(b, thuTu, cotIndex).ToSql()
	if err != nil {
		return nil, fmt.Errorf("product view cho index: dựng SQL: %w", err)
	}
	rows, err := r.db.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("product view cho index: %w", err)
	}
	return quetChoIndex(rows)
}

// quetChoIndex đọc hết rows theo cotChonIndex (đóng rows). Không dòng ⇒ slice
// rỗng.
func quetChoIndex(rows pgx.Rows) ([]ViewChoIndex, error) {
	defer rows.Close()
	ra := []ViewChoIndex{}
	for rows.Next() {
		var v ViewChoIndex
		if err := rows.Scan(&v.ID, &v.ShopID, &v.CategoryID, &v.Name, &v.Status, &v.Deleted, &v.MinPrice,
			&v.MaxPrice, &v.AvgRating, &v.ReviewCount, &v.IsFlashSale, &v.Slug, &v.Description, &v.ThumbnailURL,
			&v.SoldCount, &v.SkuAttributes, &v.CategoryPath, &v.CreatedAt, &v.UpdatedAt); err != nil {
			return nil, fmt.Errorf("product view cho index: %w", err)
		}
		if v.CategoryPath == nil {
			v.CategoryPath = []string{}
		}
		ra = append(ra, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("product view cho index: %w", err)
	}
	return ra, nil
}

// cauDanhSach dựng MỘT câu cho b với thứ tự thuTu, cùng dạng câu Prisma 7.8
// phát cho findAllCursor (bản chụp nguyên văn ở prisma_test.go). Khác Prisma,
// không đổi kết quả:
//   - is_flash_sale là literal true/false thay vì bind, để partial index
//     idx_pv_flash dùng được cả dưới generic plan (KS1c mảng listing §5);
//   - categoryId, shopId, id cursor bind `?::text::uuid` (mảng category_path:
//     `?::text[]::uuid[]`): Postgres tự parse như
//     khi node-pg gửi chuỗi (chữ HOA, {uuid}, 32 hex liền đều nhận);
//   - tham số là giá trị Go (int, int64) thay vì chuỗi của node-pg; giá bind
//     dạng text đúng chuỗi của new Prisma.Decimal (chuSo);
//   - popular/price_* có cursor: Prisma phát câu KHÔNG LIMIT rồi findIndex +
//     slice trong bộ nhớ; Go phát cauCTE (spec §12.B, S27).
//
// WHERE theo thứ tự của Prisma: deleted, status, category_id, shop_id,
// is_flash_sale, min_price >= (minPrice), min_price <= (maxPrice), rồi khối
// cursor. LIMIT/OFFSET là bind (không .Limit()/.Offset() của squirrel: in
// literal, spec §12.2), nên chữ SQL chỉ phụ thuộc hình dạng bộ lọc: 4 sort ×
// 2⁴ filter × 3 trạng thái is_flash_sale × có/không cursor = 384 câu, cộng 64
// câu của reviews và các câu sqlc, dưới 512 mục cache describe mỗi connection
// của pgx. Worker search (SP4a Task 11) thêm 4 câu (cotIndex, recent, không
// status, có/không categoryId × có/không cursor) và câu của ChoIndexTheoID.
//
// k chọn danh sách cột (cotChon cho GET /products, cotChonIndex cho search),
// chỉ đổi SELECT, không đổi tập dòng hay thứ tự.
func cauDanhSach(b BoLocDanhSach, thuTu []pagination.CotSapXep, k loaiCot) sq.SelectBuilder {
	dk := dieuKien(b)
	switch {
	case b.CursorID == nil:
		return cauPhang(dk, thuTu, k).Suffix("LIMIT ? OFFSET ?", int64(b.Take), int64(0))
	case !coCotNull(thuTu):
		dk = append(dk, pagination.KeysetPrisma(bangPV, thuTu, *b.CursorID))
		return cauPhang(dk, thuTu, k).Suffix("LIMIT ? OFFSET ?", int64(b.Take), int64(1))
	default:
		dk = append(dk, khoiCursorCoNull(thuTu, *b.CursorID))
		return cauCTE(dk, thuTu, *b.CursorID, int64(b.Take), k)
	}
}

// dieuKien: WHERE của Prisma trước khối cursor, predicate khuyết thì thật sự
// khuyết (product-view.repository.ts:26-40); includeHidden bỏ status.
func dieuKien(b BoLocDanhSach) sq.And {
	dk := sq.And{sq.Expr(cot("deleted")+" = ?", 0)}
	if !b.BaoGomAn {
		dk = append(dk, sq.Expr(cot("status")+" = ?", 1))
	}
	if b.CategoryID != nil {
		// Nest 475ac71 (commit f238617): lấy cả danh mục con qua category_path
		// (mọi ancestor kể cả chính nó, GIN idx_pv_category_path); giữ nhánh
		// category_id cho dòng dựng trước khi có category_path.
		dk = append(dk, sq.Expr("("+cot("category_id")+" = ?::text::uuid OR "+cot("category_path")+" @> ?::text[]::uuid[])",
			*b.CategoryID, []string{*b.CategoryID}))
	}
	if b.ShopID != nil {
		dk = append(dk, sq.Expr(cot("shop_id")+" = ?::text::uuid", *b.ShopID))
	}
	if b.IsFlashSale != nil {
		dk = append(dk, sq.Expr(cot("is_flash_sale")+" = "+chuBool(*b.IsFlashSale)))
	}
	if b.MinPrice != nil {
		dk = append(dk, sq.Expr(cot("min_price")+" >= ?", chuSo(*b.MinPrice)))
	}
	if b.MaxPrice != nil {
		dk = append(dk, sq.Expr(cot("min_price")+" <= ?", chuSo(*b.MaxPrice)))
	}
	return dk
}

// cauPhang: câu Prisma một tầng — trang 1 mọi sort, và recent có cursor.
func cauPhang(dk sq.And, thuTu []pagination.CotSapXep, k loaiCot) sq.SelectBuilder {
	return sq.StatementBuilder.PlaceholderFormat(sq.Dollar).
		Select(cotTheo(k)...).
		From(pg.IdentQuote(schemaPV, tenBangPV)).
		Where(dk).
		OrderBy(orderBy(thuTu)...)
}

// Hằng của cauCTE. o là tên CTE duy nhất của file; mọi chỗ đọc o nằm trong
// các hằng này.
const (
	moCTE     = "WITH o AS MATERIALIZED (?)"
	sauCursor = "o.rn > (SELECT o.rn FROM o WHERE o.id::text = ?)"
	toiTake   = "o.rn <= (SELECT o.rn FROM o WHERE o.id::text = ?) + ?"
)

// cauCTE thay câu không LIMIT + findIndex/slice trong bộ nhớ của Prisma
// (spec §12.B, S27) bằng MỘT câu:
//
//	WITH o AS MATERIALIZED (SELECT <id>, row_number() OVER (ORDER BY <thứ tự>) AS rn
//	  FROM "catalog"."product_view" WHERE (<WHERE của Prisma, kể cả khối cursor>))
//	SELECT <25 cột> FROM o JOIN "catalog"."product_view" ON <id> = o.id
//	WHERE o.rn > (SELECT o.rn FROM o WHERE o.id::text = $c)
//	  AND o.rn <= (SELECT o.rn FROM o WHERE o.id::text = $c) + $take
//	ORDER BY o.rn
//
// Thứ tự kết thúc bằng id nên rn là đúng vị trí của dòng trong danh sách mà
// câu Prisma trả; `o.id::text = $c` so chuỗi chữ thường như `===` của
// findIndex (cursor HOA hay {uuid} không khớp ⇒ không dòng nào, như Prisma);
// một câu ⇒ một snapshot như câu của Prisma. CTE vật chất hoá chỉ giữ id và
// rn, rồi đọc 25 cột của tối đa take dòng (KS1c: 67–72 ms, 0,1 MB cấp phát,
// thay vì 221 MB khi port nguyên).
func cauCTE(dk sq.And, thuTu []pagination.CotSapXep, cursorID string, take int64, k loaiCot) sq.SelectBuilder {
	trong := sq.Select(cot("id"), "row_number() OVER (ORDER BY "+noiOrderBy(thuTu)+") AS rn").
		From(pg.IdentQuote(schemaPV, tenBangPV)).
		Where(dk)
	return sq.StatementBuilder.PlaceholderFormat(sq.Dollar).
		Select(cotTheo(k)...).
		PrefixExpr(sq.Expr(moCTE, trong)).
		From("o").
		Join(pg.IdentQuote(schemaPV, tenBangPV) + " ON " + cot("id") + " = o.id").
		Where(sq.Expr(sauCursor, cursorID)).
		Where(sq.Expr(toiTake, cursorID, take)).
		OrderBy("o.rn")
}

// khoiCursorCoNull dựng khối cursor ĐÚNG DẠNG Prisma 7.8 phát khi thứ tự có
// cột nhận NULL (prisma_test.go, mục popular/price_* "co cursor"):
//
//	((c1 ≐ M(c1) AND … AND id <= M(id)) OR (c1 ≐ M(c1) AND c2 ⋖ M(c2)) OR … OR (c1 ⋖ M(c1)))
//
// như pagination.KeysetPrisma, trừ hai phép trên cột nhận NULL:
//   - bằng (≐): (c = M(c) OR M(c) IS NULL OR c IS NULL);
//   - vượt (⋖): (c < M(c) OR c IS NULL OR M(c) IS NULL), > khi ASC.
//
// Mỗi M(c) là một subselect riêng (moc), bind id cursor một lần. Khối này là
// điều kiện TẬP CHA: mọi dòng đứng sau cursor theo thuTu đều thoả, còn dòng
// đứng trước có thể thoả (mốc NULL làm cả nhánh đúng). Vì vậy nó không dùng
// được với OFFSET 1: Prisma cắt trong bộ nhớ, Go cắt theo rn (cauCTE).
func khoiCursorCoNull(thuTu []pagination.CotSapXep, cursorID string) sq.Sqlizer {
	cuoi := len(thuTu) - 1
	hoac := make(sq.Or, 0, len(thuTu))
	for k := cuoi; k >= 0; k-- {
		va := make(sq.And, 0, k+1)
		for i := 0; i < k; i++ {
			va = append(va, soVoiMoc(thuTu[i], soBang, cursorID))
		}
		phep := soVuot
		if k == cuoi {
			phep = soVuotHoacBang
		}
		va = append(va, soVoiMoc(thuTu[k], phep, cursorID))
		hoac = append(hoac, va)
	}
	return hoac
}

// phepSo là phép so một cột với mốc của nó.
type phepSo int

const (
	soBang         phepSo = iota // =
	soVuot                       // < khi DESC, > khi ASC
	soVuotHoacBang               // <= khi DESC, >= khi ASC — chỉ cột cuối (id)
)

// toanTu trả toán tử (hằng) của phép so p trên cột c.
func toanTu(c pagination.CotSapXep, p phepSo) string {
	switch {
	case p == soBang:
		return " = "
	case p == soVuot && c.Giam:
		return " < "
	case p == soVuot:
		return " > "
	case c.Giam:
		return " <= "
	default:
		return " >= "
	}
}

// soVoiMoc: `<c> <op> M(c)`; cột nhận NULL thì thêm hai nhánh NULL theo đúng
// thứ tự Prisma viết (phép bằng: mốc trước, cột sau; phép vượt: cột trước,
// mốc sau).
func soVoiMoc(c pagination.CotSapXep, p phepSo, cursorID string) sq.Sqlizer {
	op := toanTu(c, p)
	switch {
	case !coNull(c.Cot):
		return sq.Expr(cot(c.Cot)+op+moc(c.Cot), cursorID)
	case p == soBang:
		return sq.Expr("("+cot(c.Cot)+op+moc(c.Cot)+" OR "+moc(c.Cot)+" IS NULL OR "+cot(c.Cot)+" IS NULL)",
			cursorID, cursorID)
	default:
		return sq.Expr("("+cot(c.Cot)+op+moc(c.Cot)+" OR "+cot(c.Cot)+" IS NULL OR "+moc(c.Cot)+" IS NULL)",
			cursorID, cursorID)
	}
}

// moc: mốc M(c) = `(SELECT <c> FROM "catalog"."product_view" WHERE (<id>) =
// (?::text::uuid))`. Không mang WHERE ngoài (như Prisma, KS-R8): dòng cursor
// bị lọc vẫn cho mốc. Phần sau cột nằm trong ngoặc để FROM và tên bảng đủ
// schema thuộc CÙNG một hằng gập được (luật so-huu-dong).
func moc(c string) string {
	return "(SELECT " + cot(c) + (" FROM " + pg.IdentQuote(schemaPV, tenBangPV) + " WHERE (" + cot("id") +
		") = (?::text::uuid))")
}

// chuBool: literal của is_flash_sale — tập đóng {true, false}, không phải
// input tự do, nên in thẳng vào chữ SQL (spec §12.B).
func chuBool(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// chuSo: tham số text của minPrice/maxPrice, đúng chuỗi mà new
// Prisma.Decimal(n) gửi cho node-pg (KS1c mảng "Nền Go cho SQL động" §1.2):
// biểu diễn thập phân ngắn nhất, không mũ (1e21 ⇒ "1000000000000000000000",
// 1e-7 ⇒ "0.0000001"); ±Inf ⇒ "Infinity"/"-Infinity" (FormatFloat in "+Inf"),
// NaN ⇒ "NaN" — numeric của Postgres ≥ 14 nhận cả ba. Không qua shopspring
// (không biểu diễn được Infinity), không bind float8 (Postgres ép float8 →
// numeric còn 15 chữ số).
func chuSo(f float64) string {
	switch {
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// cotChon: 25 cột theo thứ tự View (= thứ tự model Prisma), viết đủ bảng như
// Prisma.
func cotChon() []string {
	return []string{
		cot("id"), cot("name"), cot("status"), cot("deleted"), cot("shop_id"), cot("shop_name"),
		cot("category_id"), cot("min_price"), cot("max_price"), cot("total_stock"), cot("sku_count"),
		cot("avg_rating"), cot("review_count"), cot("is_flash_sale"), cot("flash_sale_price"),
		cot("flash_sale_stock"), cot("slug"), cot("description"), cot("thumbnail_url"), cot("sold_count"),
		cot("sku_attributes"), cot("category_path"), cot("created_at"), cot("updated_at"), cot("viewed_at"),
	}
}

// loaiCot chọn danh sách cột của câu danh sách.
type loaiCot int

const (
	cotView  loaiCot = iota // 25 cột của View (cotChon)
	cotIndex                // cột của ViewChoIndex (cotChonIndex)
)

// cotTheo trả danh sách cột của k.
func cotTheo(k loaiCot) []string {
	if k == cotIndex {
		return cotChonIndex()
	}
	return cotChon()
}

// cotChonIndex: cột của ViewChoIndex theo đúng thứ tự quetChoIndex; uuid,
// numeric và uuid[] ép ::text phía server.
func cotChonIndex() []string {
	return []string{
		cot("id") + "::text", cot("shop_id") + "::text", cot("category_id") + "::text", cot("name"),
		cot("status"), cot("deleted"), cot("min_price") + "::text", cot("max_price") + "::text",
		cot("avg_rating") + "::text", cot("review_count"), cot("is_flash_sale"), cot("slug"), cot("description"),
		cot("thumbnail_url"), cot("sold_count"), cot("sku_attributes"), cot("category_path") + "::text[]",
		cot("created_at"), cot("updated_at"),
	}
}

// orderBy: ORDER BY của thứ tự thuTu, như Prisma (`<cột> DESC|ASC`).
func orderBy(thuTu []pagination.CotSapXep) []string {
	ra := make([]string, 0, len(thuTu))
	for _, c := range thuTu {
		ra = append(ra, cot(c.Cot)+huong(c.Giam))
	}
	return ra
}

// noiOrderBy: orderBy(thuTu) nối bằng ", " — đúng chữ squirrel in cho
// OrderBy(orderBy(thuTu)...), dùng trong OVER (ORDER BY …) của cauCTE.
func noiOrderBy(thuTu []pagination.CotSapXep) string {
	ra := ""
	for i, c := range thuTu {
		if i > 0 {
			ra += ", "
		}
		ra += cot(c.Cot) + huong(c.Giam)
	}
	return ra
}

func huong(giam bool) string {
	if giam {
		return " DESC"
	}
	return " ASC"
}

// cot trả tên cột đủ bảng: "catalog"."product_view"."<ten>".
func cot(ten string) string {
	return pg.IdentQuote(schemaPV, tenBangPV, ten)
}
