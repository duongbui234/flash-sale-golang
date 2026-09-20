// internal/catalog/productimage/service.go
package productimage

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ddevtk/flash-sale-golang/internal/catalog/internal/catalogdb"
	"github.com/ddevtk/flash-sale-golang/internal/platform/httpx"
)

// store là phần của catalogdb.Queries mà service dùng — interface nhỏ không
// export (ADR-004 §5), để unit test thay bằng store giả không cần Postgres.
// Cả hai method sinh từ db/query/catalog/productimage.sql (luật (c)); Q1 đọc
// chéo catalog.products qua header `-- cross-read` của file đó.
type store interface {
	GetProductIDForImages(ctx context.Context, productID string) (uuid.UUID, error)
	ListProductImages(ctx context.Context, productID uuid.UUID) ([]catalogdb.CatalogProductImage, error)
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

// errKhongTimThaySanPham: NotFoundException của ensureProductExists
// (product-image.service.ts:120; KS1b mảng images §2, đã probe).
const errKhongTimThaySanPham = loiKhongTimThay("Không tìm thấy sản phẩm")

// List port ProductImageService.list (product-image.service.ts:35-41): hai
// query riêng lẻ, KHÔNG bọc transaction (Nest cũng không).
//   - Q1 (ensureProductExists, :115-121): productID là chuỗi NGUYÊN (đã decode
//     một lần bởi DecodePathParams) — PG uuid_in quyết định hợp lệ, id rác ra
//     22P02 ⇒ 500 như Nest (spec §11.A — không uuid.Parse). Không có dòng
//     id + deleted = 0 ⇒ 404 nguyên văn; KHÔNG xét status (KS1b bản sửa C1).
//   - Q2: ảnh theo position, created_at, giữ nguyên thứ tự PG trả (không sort
//     ở Go, không tie-break). Không có ảnh ⇒ [] (không phải null).
func (s *service) List(ctx context.Context, productID string) ([]Image, error) {
	id, err := s.q.GetProductIDForImages(ctx, productID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errKhongTimThaySanPham
	}
	if err != nil {
		return nil, fmt.Errorf("product images: kiểm sản phẩm: %w", err)
	}
	rows, err := s.q.ListProductImages(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("product images: danh sách ảnh: %w", err)
	}
	imgs := make([]Image, 0, len(rows))
	for _, r := range rows {
		imgs = append(imgs, Image{
			ID: r.ID, ProductID: r.ProductID, URL: r.Url, Alt: r.Alt, Position: r.Position, IsMain: r.IsMain,
			CreatedAt: httpx.NewTime(r.CreatedAt), UpdatedAt: httpx.NewTime(r.UpdatedAt),
		})
	}
	return imgs, nil
}
