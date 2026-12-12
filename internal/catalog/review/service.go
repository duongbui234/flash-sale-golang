// internal/catalog/review/service.go
package review

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
	"github.com/ddevtk/flash-sale-golang/internal/platform/jsjson"
	"github.com/ddevtk/flash-sale-golang/internal/platform/pagination"
)

// store là phần của storeDong mà service dùng — interface nhỏ không export
// (ADR-004 §5), để unit test thay bằng store giả không cần Postgres.
type store interface {
	danhSach(ctx context.Context, tv truyVan) ([]dongReview, error)
	shopCuaChu(ctx context.Context, ownerID string) ([]uuid.UUID, error)
}

type service struct{ q store }

func newService(q store) *service { return &service{q: q} }

// List port ReviewService.listByProduct + runCursorQuery (review.service.ts:
// 182-192, 432-461) cùng toReviewResponse (review.mapper.ts):
//
//  1. `filter.cursor ? decodeCursor(filter.cursor) : null`: pagination.Decode;
//     không giải được ⇒ trang 1, không bao giờ 400. Chỉ id của cursor được
//     dùng, nguyên văn: Postgres quyết định id hợp lệ (22P02 ⇒ 500 như Nest).
//  2. MỘT câu SELECT với take = limit + 1 (storeDong.danhSach), cursor thì
//     thêm keyset và OFFSET 1.
//  3. Có limit + 1 dòng ⇒ cắt còn limit, nextCursor = cursor của ITEM CUỐI
//     trang; ngược lại null (kể cả trang cuối đầy).
//  4. Map từng dòng như toReviewResponse (tuDong).
//
// Không kiểm product tồn tại (Nest cũng không, KS1c C7): product lạ ⇒ items [].
// Lỗi nào cũng đi lên nguyên (bọc %w) ⇒ 500, như Prisma ném lỗi thô; hết hạn
// context do handler đặt (pg.TimeoutTruyVanDong) cũng vậy.
func (s *service) List(ctx context.Context, productID string, b BoLoc) (*Trang, error) {
	return s.chay(ctx, truyVan{productID: productID}, b)
}

// ListUser = listByUser (GET /reviews/me): { userId, deletedAt: null } với sort.
func (s *service) ListUser(ctx context.Context, userID string, b BoLoc) (*Trang, error) {
	return s.chay(ctx, truyVan{cheDo: theoUser, userID: userID}, b)
}

// ListShop = listByShopOwner (GET /seller/reviews): shop của chủ (deleted = 0)
// rỗng ⇒ {items: [], nextCursor: null} không chạy findMany.
func (s *service) ListShop(ctx context.Context, ownerID string, b BoLoc) (*Trang, error) {
	ids, err := s.q.shopCuaChu(ctx, ownerID)
	if err != nil {
		return nil, fmt.Errorf("seller reviews: shop: %w", err)
	}
	if len(ids) == 0 {
		return &Trang{Items: []Review{}}, nil
	}
	return s.chay(ctx, truyVan{cheDo: theoShop, shopIDs: ids}, b)
}

// Queue = ReviewAdminService.listFlagged: sort bị bỏ qua.
func (s *service) Queue(ctx context.Context, b BoLoc) (*Trang, error) {
	return s.chay(ctx, truyVan{cheDo: hangCho}, b)
}

func (s *service) chay(ctx context.Context, tv truyVan, b BoLoc) (*Trang, error) {
	tv.boLoc, tv.lay = b, int64(b.Limit)+1
	if c, ok := pagination.Decode(b.Cursor); ok {
		tv.coCursor, tv.cursorID = true, c.ID
	}
	rows, err := s.q.danhSach(ctx, tv)
	if err != nil {
		return nil, fmt.Errorf("product reviews: %w", err)
	}
	coTrangSau := len(rows) > b.Limit
	if coTrangSau {
		rows = rows[:b.Limit]
	}
	trang := &Trang{Items: make([]Review, 0, len(rows))}
	for _, r := range rows {
		item, err := tuDong(r)
		if err != nil {
			return nil, err
		}
		trang.Items = append(trang.Items, item)
	}
	if coTrangSau && len(rows) > 0 {
		cuoi := rows[len(rows)-1]
		c := pagination.Encode(cuoi.ID.String(), cuoi.CreatedAt)
		trang.NextCursor = &c
	}
	return trang, nil
}

// tuDong port toReviewResponse: images `(row.images as string[]) ?? []` —
// jsonb đi qua jsjson.Normalize (JSON.parse rồi JSON.stringify), jsonb `null`
// ⇒ [] (mapper không kiểm phần tử); thời gian NULL ⇒ null.
func tuDong(r dongReview) (Review, error) {
	anh, err := jsjson.Normalize(r.Images)
	if err != nil {
		return Review{}, fmt.Errorf("product reviews: images của review %s: %w", r.ID, err)
	}
	if string(anh) == "null" {
		anh = json.RawMessage("[]")
	}
	return Review{
		ID: r.ID, ProductID: r.ProductID, OrderItemID: r.OrderItemID, UserID: r.UserID, ShopID: r.ShopID,
		Rating: r.Rating, Comment: r.Comment, Images: anh, VideoURL: r.VideoURL, Status: r.Status,
		IsVerified: r.IsVerified, SellerReply: r.SellerReply, SellerReplyAt: thoiGian(r.SellerReplyAt),
		HelpfulCount: r.HelpfulCount, EditedAt: thoiGian(r.EditedAt), EditCount: r.EditCount,
		CreatedAt: httpx.NewTime(r.CreatedAt),
	}, nil
}

func thoiGian(t *time.Time) *httpx.Time {
	if t == nil {
		return nil
	}
	x := httpx.NewTime(*t)
	return &x
}
