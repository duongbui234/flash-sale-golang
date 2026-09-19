// internal/catalog/shop/service.go
package shop

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// store là phần của catalogdb.Queries mà service dùng — interface nhỏ không
// export (ADR-004 §5), để unit test thay bằng store giả không cần Postgres.
type store interface {
	GetPublicShop(ctx context.Context, id string) (catalogdb.CatalogShop, error)
}

type service struct{ q store }

func newService(q store) *service { return &service{q: q} }

// loiKhongTimThay là NotFoundException của Nest kèm nguyên văn message: Is
// cho StatusFor ra 404, UserMessage thay câu chung (mẫu validationErr của
// httpx/decode.go).
type loiKhongTimThay string

func (e loiKhongTimThay) Error() string        { return string(e) }
func (e loiKhongTimThay) Is(target error) bool { return target == httpx.ErrNotFound }
func (e loiKhongTimThay) UserMessage() string  { return string(e) }

// errShopKhongTonTai: NotFoundException của shop.service.ts:127 (KS1b mảng
// shops §3.2, đã probe).
const errShopKhongTonTai = loiKhongTimThay("Shop không tồn tại hoặc đã ngừng hoạt động")

// GetPublic port ShopService.getPublicShop (shop.service.ts:125-129) trên
// findPublicById (shop.repository.ts:30-34):
//   - id là chuỗi NGUYÊN (đã decode một lần bởi DecodePathParams): PG uuid_in
//     quyết định hợp lệ, id rác ra 22P02 ⇒ 500 như Nest (spec §11.A — không
//     uuid.Parse).
//   - Không có dòng id + status = 1 (không tồn tại, status 0/-1/khác) ⇒ 404
//     nguyên văn. Shop status = 1 mà deleted = 1 vẫn 200: Nest không lọc
//     deleted (KS1b mảng shops, bản sửa C2).
func (s *service) GetPublic(ctx context.Context, id string) (*Shop, error) {
	r, err := s.q.GetPublicShop(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errShopKhongTonTai
	}
	if err != nil {
		return nil, fmt.Errorf("shop public: %w", err)
	}
	return &Shop{
		ID: r.ID, OwnerID: r.OwnerID, Name: r.Name, Description: r.Description, LogoURL: r.LogoUrl,
		Status: r.Status, Deleted: r.Deleted,
		CreatedAt: httpx.NewTime(r.CreatedAt), UpdatedAt: httpx.NewTime(r.UpdatedAt),
	}, nil
}
