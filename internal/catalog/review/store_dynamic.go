package review

// store_dynamic.go là file DUY NHẤT của module được import squirrel (luật
// L6-squirrel, ADR-004 §5 luật 6). Chữ SQL chỉ ghép từ hằng, pg.IdentQuote và
// hàm không export trả chữ SQL (văn phạm xuất xứ của L6-sql, spec SP1 §12.2);
// mọi giá trị (productId, filter, id cursor, LIMIT, OFFSET) là tham số bind.
// Module là chủ catalog.product_reviews (db/ownership.yaml) và route không đọc
// bảng nào khác, nên không có comment cross-read; luật so-huu-dong nhận ra bảng
// qua hằng bangReview.

import (
	"context"
	"fmt"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ddevtk/flash-sale-golang/internal/platform/pagination"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pg"
)

const (
	schemaReview  = "catalog"
	tenBangReview = "product_reviews"
	// bangReview dạng "schema.bảng" cho pagination.KeysetPrisma.
	bangReview = schemaReview + "." + tenBangReview
)

// sortAllowlist: bốn thứ tự của runCursorQuery (review.service.ts:436-447;
// spec SP1 §12.A). Không NULLS (mọi cột NOT NULL); mọi thứ tự kết thúc bằng id
// nên toàn phần (S31). Khoá lạ không bao giờ tới đây: schemaBoLoc chỉ nhận
// bốn giá trị này.
var sortAllowlist = map[string][]pagination.CotSapXep{
	"recent":  {{Cot: "created_at", Giam: true}, {Cot: "id", Giam: true}},
	"helpful": {{Cot: "helpful_count", Giam: true}, {Cot: "created_at", Giam: true}, {Cot: "id", Giam: true}},
	"highest": {{Cot: "rating", Giam: true}, {Cot: "created_at", Giam: true}, {Cot: "id", Giam: true}},
	"lowest":  {{Cot: "rating", Giam: false}, {Cot: "created_at", Giam: true}, {Cot: "id", Giam: true}},
}

// truyVan là một lần findMany: productId (chuỗi NGUYÊN từ path), bộ lọc,
// cursor đã giải (coCursor = false ⇒ trang 1) và take = limit + 1.
type truyVan struct {
	// cheDo chọn where của findMany (mặc định theoSanPham = listByProduct).
	cheDo     cheDo
	productID string
	userID    string      // theoUser: chuỗi NGUYÊN của JWT
	shopIDs   []uuid.UUID // theoShop: `shopId: { in }`
	boLoc     BoLoc
	coCursor  bool
	cursorID  string
	lay       int64
}

// cheDo là where của từng caller của runCursorQuery / listFlagged.
type cheDo uint8

const (
	theoSanPham cheDo = iota // listByProduct: product, PUBLISHED, deleted_at, filter
	theoUser                 // listByUser: { userId, deletedAt: null }
	theoShop                 // listByShopOwner: { shopId: { in }, deletedAt: null }
	hangCho                  // listFlagged: { status: FLAGGED, deletedAt: null }
)

// dongReview là một dòng của 17 cột mà mapper dùng, theo thứ tự SELECT.
type dongReview struct {
	ID            uuid.UUID
	ProductID     uuid.UUID
	OrderItemID   uuid.UUID
	UserID        uuid.UUID
	ShopID        uuid.UUID
	Rating        int32
	Comment       *string
	Images        []byte // jsonb NOT NULL; có thể là jsonb `null`
	VideoURL      *string
	Status        string
	IsVerified    bool
	SellerReply   *string
	SellerReplyAt *time.Time
	HelpfulCount  int32
	EditedAt      *time.Time
	EditCount     int32
	CreatedAt     time.Time
}

type storeDong struct{ db *pgxpool.Pool }

func newStoreDong(db *pgxpool.Pool) *storeDong { return &storeDong{db: db} }

// danhSach chạy MỘT câu SELECT cùng dạng Prisma phát (cauDanhSach) và trả các
// dòng theo đúng thứ tự Postgres trả. Lỗi của Postgres đi lên nguyên: id cursor
// hỏng ⇒ 22P02, có NUL ⇒ 22021, hết hạn context ⇒ pgx gửi CancelRequest.
func (s *storeDong) danhSach(ctx context.Context, tv truyVan) ([]dongReview, error) {
	thuTu, co := sortAllowlist[tv.boLoc.Sort]
	if tv.cheDo == hangCho {
		// listFlagged bỏ qua sort: luôn createdAt desc, id desc.
		thuTu, co = sortAllowlist["recent"], true
	}
	if !co {
		return nil, fmt.Errorf("sort %q ngoài sortAllowlist", tv.boLoc.Sort)
	}
	sql, args, err := cauDanhSach(tv, thuTu).ToSql()
	if err != nil {
		return nil, fmt.Errorf("dựng SQL: %w", err)
	}
	rows, err := s.db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ra []dongReview
	for rows.Next() {
		var d dongReview
		if err := rows.Scan(&d.ID, &d.ProductID, &d.OrderItemID, &d.UserID, &d.ShopID, &d.Rating, &d.Comment,
			&d.Images, &d.VideoURL, &d.Status, &d.IsVerified, &d.SellerReply, &d.SellerReplyAt,
			&d.HelpfulCount, &d.EditedAt, &d.EditCount, &d.CreatedAt); err != nil {
			return nil, err
		}
		ra = append(ra, d)
	}
	return ra, rows.Err()
}

// cauDanhSach dựng câu mà Prisma 7.8 phát cho findMany của
// ReviewService.runCursorQuery với where của listByProduct (KS1c mảng reviews
// §2; bản chụp nguyên văn ở prisma_test.go). Khác Prisma đúng ba chỗ, không
// đổi kết quả:
//   - SELECT 17 cột mapper dùng thay vì 21 (bỏ order_id, profanity_hits,
//     updated_at, deleted_at);
//   - productId bind `?::text::uuid`, và id cursor `(?::text::uuid)` trong
//     KeysetPrisma: Postgres tự parse như khi node-pg gửi chuỗi (chữ HOA,
//     {uuid}, 32 hex liền đều nhận; chuỗi hỏng ⇒ 22P02);
//   - tham số là giá trị Go (int, int64) thay vì chuỗi của node-pg.
//
// WHERE theo thứ tự của Prisma: product, status (bind "PUBLISHED"), deleted_at,
// rồi rating, hasMedia, hasReply khi TRUTHY, rồi keyset khi có cursor. Quirk
// hasMedia giữ nguyên: jsonb `null` khác '[]' nên được tính là có media, dù
// item trả images []. LIMIT/OFFSET là bind (không .Limit()/.Offset() của
// squirrel: in literal, spec §12.2), nên chữ SQL chỉ phụ thuộc hình dạng bộ
// lọc: 4 sort × 2³ filter × có/không cursor = 64 câu, dưới 512 mục cache
// describe của pgx mỗi connection.
func cauDanhSach(tv truyVan, thuTu []pagination.CotSapXep) sq.SelectBuilder {
	var dk sq.And
	switch tv.cheDo {
	case theoUser:
		dk = sq.And{sq.Expr(cot("user_id")+" = ?::text::uuid", tv.userID), sq.Expr(cot("deleted_at") + " IS NULL")}
	case theoShop:
		dk = sq.And{sq.Eq{cot("shop_id"): tv.shopIDs}, sq.Expr(cot("deleted_at") + " IS NULL")}
	case hangCho:
		dk = sq.And{
			sq.Expr(cot("status")+` = CAST(?::text AS "catalog"."ReviewStatus")`, "FLAGGED"),
			sq.Expr(cot("deleted_at") + " IS NULL"),
		}
	default:
		dk = sq.And{
			sq.Expr(cot("product_id")+" = ?::text::uuid", tv.productID),
			sq.Expr(cot("status")+` = CAST(?::text AS "catalog"."ReviewStatus")`, "PUBLISHED"),
			sq.Expr(cot("deleted_at") + " IS NULL"),
		}
		if tv.boLoc.Rating != 0 {
			dk = append(dk, sq.Expr(cot("rating")+" = ?", tv.boLoc.Rating))
		}
		if tv.boLoc.HasMedia {
			dk = append(dk, sq.Expr("("+cot("video_url")+" IS NOT NULL OR (NOT "+cot("images")+"::jsonb = ?))", "[]"))
		}
		if tv.boLoc.HasReply {
			dk = append(dk, sq.Expr(cot("seller_reply")+" IS NOT NULL"))
		}
	}
	var boQua int64
	if tv.coCursor {
		dk = append(dk, pagination.KeysetPrisma(bangReview, thuTu, tv.cursorID))
		boQua = 1
	}
	return sq.StatementBuilder.PlaceholderFormat(sq.Dollar).
		Select(cotChon()...).
		From(pg.IdentQuote(schemaReview, tenBangReview)).
		Where(dk).
		OrderBy(orderBy(thuTu)...).
		Suffix("LIMIT ? OFFSET ?", tv.lay, boQua)
}

// cotChon: 17 cột theo thứ tự dongReview (= thứ tự key của item), viết đủ
// bảng như Prisma; status đọc dạng text như Prisma (`::text`).
func cotChon() []string {
	return []string{
		cot("id"), cot("product_id"), cot("order_item_id"), cot("user_id"), cot("shop_id"), cot("rating"),
		cot("comment"), cot("images"), cot("video_url"), cot("status") + "::text", cot("is_verified"),
		cot("seller_reply"), cot("seller_reply_at"), cot("helpful_count"), cot("edited_at"), cot("edit_count"),
		cot("created_at"),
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

func huong(giam bool) string {
	if giam {
		return " DESC"
	}
	return " ASC"
}

// cot trả tên cột đủ bảng: "catalog"."product_reviews"."<ten>".
func cot(ten string) string {
	return pg.IdentQuote(schemaReview, tenBangReview, ten)
}
