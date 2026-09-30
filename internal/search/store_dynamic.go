// cross-read: catalog.product_view (chủ: catalog/productview)

// internal/search/store_dynamic.go
//
// Nhánh FTS của GET /api/v1/search (spec SP1 §13.B "FTS"; S45; KS1d Sr §5,
// C6): port SearchFallbackService.search (search-fallback.service.ts:31-124),
// phần đọc DB. Đây là file DUY NHẤT của module được import squirrel (luật
// L6-squirrel, ADR-004 §5 luật 6). Chữ SQL chỉ ghép từ hằng và pg.IdentQuote
// (văn phạm xuất xứ của L6-sql, spec SP1 §12.2); mọi giá trị (tsquery, id
// filter, isFlashSale, giá, rating, LIMIT) là tham số bind. Module search
// ĐỌC CHÉO catalog.product_view như Nest đọc thẳng bằng Prisma
// (db/ownership.yaml: readers [search]), không import catalog/productview;
// luật so-huu-dong nhận bảng qua From và comment cross-read ở đầu file.
package search

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsquery"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

const (
	schemaFTS = "catalog"
	bangFTS   = "product_view"
	// tranLimitFTS: LIMIT = Math.min(dto.limit ?? 24, 24) (:63).
	tranLimitFTS = 24
)

// itemFTS là một dòng của câu FTS, theo thứ tự SELECT (cacCotFTS). Numeric
// quét vào pgtype.Numeric (giữ được NaN, như Prisma.Decimal); duLieuFTS đổi
// sang số như toNumber của Nest.
type itemFTS struct {
	ID           uuid.UUID
	ShopID       uuid.UUID
	Name         string
	Slug         *string
	ThumbnailURL *string
	SoldCount    int32
	MinPrice     pgtype.Numeric
	MaxPrice     pgtype.Numeric
	AvgRating    pgtype.Numeric
	ReviewCount  int32
	IsFlashSale  bool
}

// storeFTS chạy câu FTS. nguon cấp kết nối (production: poolCoHan chờ tối đa
// pg.HanLayKetNoi như connectionTimeoutMillis 10 000 của pool Prisma; test:
// giao dịch hay pool có hạn ngắn). han là hạn của CÂU TRUY VẤN (S30, mở rộng
// ID-015): Nest không có hạn nào.
type storeFTS struct {
	nguon nguonKetNoi
	han   time.Duration
}

// newStoreFTS: store FTS của production trên pool — lấy kết nối chờ tối đa
// pg.HanLayKetNoi (10 s), câu truy vấn hạn pg.TimeoutTruyVanDong (8 s).
func newStoreFTS(pool *pgxpool.Pool) *storeFTS {
	return &storeFTS{nguon: poolCoHan{pool: pool, han: pg.HanLayKetNoi}, han: pg.TimeoutTruyVanDong}
}

// timFTS chạy MỘT câu cùng dạng câu Prisma phát (cauFTS) và trả các dòng theo
// đúng thứ tự Postgres trả; 0 dòng ⇒ slice rỗng khác nil.
//
// toTsQuery(q) rỗng (q chỉ gồm dấu câu hay khoảng trắng) ⇒ emptyResult của
// Nest: KHÔNG lấy kết nối, không chạy câu nào, nên không thể lỗi — kể cả khi
// shopId không phải UUID.
//
// Lỗi của Postgres đi lên nguyên (errors.As *pgconn.PgError): category/shopId
// không phải UUID ⇒ 22P02 (NB-009), có NUL ⇒ 22021 — service trả 500 như
// Nest. Câu chạy dưới hạn s.han tính từ lúc có kết nối: hết hạn ⇒ pgx gửi
// CancelRequest, lỗi khớp context.DeadlineExceeded. ctx của service không
// huỷ (context.WithoutCancel, S53), nên hạn lấy kết nối và s.han là hai hạn
// duy nhất.
func (s *storeFTS) timFTS(ctx context.Context, d timKiemDTO) ([]itemFTS, error) {
	tsq := toTsQuery(d.Q)
	if tsq == "" {
		return []itemFTS{}, nil
	}
	sql, args, err := cauFTS(d, tsq).ToSql()
	if err != nil {
		return nil, fmt.Errorf("FTS: dựng SQL: %w", err)
	}
	db, nha, err := s.nguon.layKetNoi(ctx)
	if err != nil {
		return nil, fmt.Errorf("FTS: lấy kết nối: %w", err)
	}
	defer nha()
	ctxHan, huy := context.WithTimeout(ctx, s.han)
	defer huy()
	rows, err := db.Query(ctxHan, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("FTS: %w", err)
	}
	defer rows.Close()
	ra := []itemFTS{}
	for rows.Next() {
		var it itemFTS
		if err := rows.Scan(&it.ID, &it.ShopID, &it.Name, &it.Slug, &it.ThumbnailURL, &it.SoldCount,
			&it.MinPrice, &it.MaxPrice, &it.AvgRating, &it.ReviewCount, &it.IsFlashSale); err != nil {
			return nil, fmt.Errorf("FTS: %w", err)
		}
		ra = append(ra, it)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("FTS: %w", err)
	}
	return ra, nil
}

// toTsQuery port toTsQuery của Nest (:131-140): q.trim().split(/\s+/)
// .filter(Boolean) (jsquery.TachTuJS, khoảng trắng của V8), mỗi token bỏ mọi
// ký tự không thuộc [\p{L}\p{N}] của V8 (jsquery.ChuHoacSoJS — bảng sinh từ
// V8, không phải unicode của Go, S37), bỏ token rỗng, gắn ":*", nối bằng
// " & ". Rỗng ⇔ Nest trả null ⇒ emptyResult.
//
//	"rustic-granite, x.y" ⇒ "rusticgranite:* & xy:*"; "sản phẩm" ⇒ "sản:* & phẩm:*"
//
// Không unaccent (NB-008): search_vector đã unaccent nên từ có dấu ra 0 dòng.
func toTsQuery(q string) string {
	var ra []string
	for _, w := range jsquery.TachTuJS(q) {
		t := strings.Map(func(r rune) rune {
			if jsquery.ChuHoacSoJS(r) {
				return r
			}
			return -1
		}, w)
		if t != "" {
			ra = append(ra, t+":*")
		}
	}
	return strings.Join(ra, " & ")
}

// cauFTS dựng câu mà Prisma 7.8 phát cho $queryRaw của search (:37-96; bản
// chụp nguyên văn ở testdata/fts-prisma.jsonl): cùng dãy token, khác Prisma
// đúng ở khoảng trắng và kiểu Go của tham số (int64 cho LIMIT, bool cho
// isFlashSale thay vì chuỗi node-pg — cùng giá trị sau khi Postgres suy kiểu).
//
//	SELECT "id", "shop_id", …, "is_flash_sale" FROM "catalog"."product_view"
//	WHERE "deleted" = 0 AND "status" = 1 AND "search_vector" @@ to_tsquery('simple', $1)
//	  [AND "category_id" = $n::uuid] [AND "shop_id" = $n::uuid] [AND "is_flash_sale" = $n]
//	  [AND "min_price" >= $n] [AND "min_price" <= $n] [AND "avg_rating" >= $n]
//	ORDER BY ts_rank("search_vector", to_tsquery('simple', $k)) DESC, "id" ASC
//	LIMIT $m
//
// Filter theo đúng điều kiện của Nest: category/shopId khi truthy (chuỗi
// khác rỗng), bind CHUỖI rồi ::uuid để Postgres tự parse (HOA, {uuid}, 32 hex
// liền đều nhận; chuỗi hỏng ⇒ 22P02); isFlashSale khi có mặt (kể cả false);
// giá và rating khi có mặt (kể cả 0), bind chuỗi String(n) của JS như node-pg
// gửi (chuSoFTS), Postgres suy kiểu numeric; maxPrice so min_price (NB-006).
// tsquery bind hai lần. LIMIT là bind qua Suffix (không .Limit() của
// squirrel: in literal, spec §12.2), nên chữ SQL chỉ phụ thuộc tập filter có
// mặt: 2⁶ = 64 câu.
func cauFTS(d timKiemDTO, tsq string) sq.SelectBuilder {
	b := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).
		Select(cacCotFTS()...).
		From(pg.IdentQuote(schemaFTS, bangFTS)).
		Where(cotFTS("deleted")+" = 0").
		Where(cotFTS("status")+" = 1").
		Where(cotFTS("search_vector")+" @@ to_tsquery('simple', ?)", tsq)
	if d.Category != nil && *d.Category != "" {
		b = b.Where(cotFTS("category_id")+" = ?::uuid", *d.Category)
	}
	if d.ShopID != nil && *d.ShopID != "" {
		b = b.Where(cotFTS("shop_id")+" = ?::uuid", *d.ShopID)
	}
	if d.IsFlashSale != nil {
		b = b.Where(cotFTS("is_flash_sale")+" = ?", *d.IsFlashSale)
	}
	if d.MinPrice != nil {
		b = b.Where(cotFTS("min_price")+" >= ?", chuSoFTS(*d.MinPrice))
	}
	if d.MaxPrice != nil {
		b = b.Where(cotFTS("min_price")+" <= ?", chuSoFTS(*d.MaxPrice))
	}
	if d.Rating != nil {
		b = b.Where(cotFTS("avg_rating")+" >= ?", chuSoFTS(*d.Rating))
	}
	return b.OrderByClause("ts_rank("+cotFTS("search_vector")+", to_tsquery('simple', ?)) DESC", tsq).
		OrderBy(cotFTS("id")+" ASC").
		Suffix("LIMIT ?", int64(min(d.Limit, tranLimitFTS)))
}

// cacCotFTS: 11 cột theo thứ tự Prisma chọn (= thứ tự Scan của itemFTS).
func cacCotFTS() []string {
	return []string{
		cotFTS("id"), cotFTS("shop_id"), cotFTS("name"), cotFTS("slug"), cotFTS("thumbnail_url"),
		cotFTS("sold_count"), cotFTS("min_price"), cotFTS("max_price"), cotFTS("avg_rating"),
		cotFTS("review_count"), cotFTS("is_flash_sale"),
	}
}

// cotFTS: tên cột quote như template của Nest ("id"), không kèm bảng.
func cotFTS(ten string) string { return pg.IdentQuote(ten) }

// chuSoFTS: String(n) của JS — chữ node-pg gửi cho tham số là số JS
// (prepareValue: value.toString()): 1e21 ⇒ "1e+21", 2⁶³ ⇒
// "9223372036854776000", -0 ⇒ "0". Số hữu hạn in theo Number::toString
// (jsjson.Normalize trên chữ 'g' ngắn nhất của strconv, đọc lại đúng double);
// NaN/±Infinity không tới được đây (IsInt của DTO) nhưng vẫn in như JS.
func chuSoFTS(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	}
	chu := strconv.AppendFloat(nil, f, 'g', -1, 64)
	if b, err := jsjson.Normalize(chu); err == nil {
		return string(b)
	}
	return string(chu)
}
